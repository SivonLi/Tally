package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/plugins/sqlite"
)

const (
	ExamImportScores  = "exam_scores"
	ExamImportCutoffs = "exam_cutoffs"
	ExamImportTargets = "exam_targets"

	ExamDataScores  = "scores"
	ExamDataCutoffs = "cutoffs"
	ExamDataTargets = "targets"
)

// ValidateExamImport 在写入前检查考试数据导入。
func (s *Store) ValidateExamImport(ctx context.Context, req ExamImportRequest) (ImportPreview, error) {
	ec, err := s.GetExamCohort(ctx, req.ExamID, req.CohortID)
	if err != nil {
		return ImportPreview{}, err
	}
	preview := ImportPreview{Kind: req.Kind}
	preview.Issues = append(preview.Issues, req.Issues...)
	switch req.Kind {
	case ExamImportScores:
		err = s.validateExamScores(ctx, ec, req, &preview)
	case ExamImportCutoffs:
		err = s.validateExamCutoffs(ctx, ec, req, &preview)
	case ExamImportTargets:
		err = s.validateExamTargets(ctx, ec, req, &preview)
	default:
		err = fmt.Errorf("未知的考试数据项 %q", req.Kind)
	}
	if err != nil {
		return ImportPreview{}, err
	}
	for _, issue := range preview.Issues {
		if issue.Severity == "blocking" {
			preview.Blocking++
		} else {
			preview.Warnings++
		}
	}
	return preview, nil
}

// ApplyExamImport 校验并原子写入考试数据（报名名单、成绩及排名预计算、分数线或班级目标），同时记录回滚账本。
func (s *Store) ApplyExamImport(ctx context.Context, req ExamImportRequest) (ImportSummary, error) {
	ec, err := s.GetExamCohort(ctx, req.ExamID, req.CohortID)
	if err != nil {
		return ImportSummary{}, err
	}
	preview, err := s.ValidateExamImport(ctx, req)
	if err != nil {
		return ImportSummary{}, err
	}
	if preview.Blocking > 0 {
		return ImportSummary{}, fmt.Errorf("%w: %s", ErrImportBlocked, issueCodeSummary(preview.Issues))
	}

	runID, reused, err := s.beginImportRun(ctx, "exam", ec.ID, req.Kind, req.Report, req.Mapping, preview, false)
	if err != nil {
		return ImportSummary{}, err
	}

	summary, statements, changes, err := s.examImportStatements(ctx, ec, req, preview, runID)
	if err != nil {
		if !reused {
			_ = s.deleteImportRun(ctx, runID)
		}
		return ImportSummary{}, err
	}

	now := s.now().Format(time.RFC3339Nano)
	statements = append(statements, s.importChangeStatements(runID, changes)...)
	statements = append(statements, s.importIssueStatements(runID, preview.Issues)...)
	statements = append(statements, s.importSheetStatements(runID, req.Report)...)
	if req.Kind == ExamImportScores {
		statements = append(statements, sqlite.Statement{
			SQL:  `UPDATE exams SET status = 'scored' WHERE id = ? AND status = 'draft'`,
			Args: []any{ec.ExamID},
		})
	}
	statements = append(statements,
		bumpRevisionStatement(fmt.Sprintf("exam:%d:%d", ec.ExamID, ec.CohortID), now),
		auditLogStatement("import_exam", "exam_cohort", ec.ID, map[string]any{
			"kind": req.Kind, "run": runID,
		}, now),
	)
	if _, err := s.db.Transaction(ctx, statements); err != nil {
		if !reused {
			_ = s.deleteImportRun(ctx, runID)
		}
		return ImportSummary{}, err
	}

	if req.Kind == ExamImportScores {
		if err := s.recomputeExamCohortRanks(ctx, ec.ID); err != nil {
			return ImportSummary{}, err
		}
	}
	if err := s.markAssessmentStale(ctx, ec.ID); err != nil {
		return ImportSummary{}, err
	}
	for _, issue := range preview.Issues {
		if issue.Severity == "warning" {
			summary.Warnings = append(summary.Warnings, issue.Code)
		}
	}
	return summary, nil
}

type incomingClassStudent struct {
	Name      string
	ClassName string
}

type inferredClassAlias struct {
	From string
	To   string
}

// inferExamImportClassAliases 按当前考试报名名单（及该阶段学生花名册）中的姓名重合度，
// 将考务表中的数字班号（如 800/900）自动匹配到已有行政班名称（如 卓越/鹭宁）。
func (s *Store) inferExamImportClassAliases(ctx context.Context, ec ExamCohort, participants participantIndex, incoming []incomingClassStudent) (map[string]string, []inferredClassAlias, error) {
	phase := phaseForStage(ec.GradeLevelAtExam)
	classMap, err := s.phaseClassIDMapForPeriod(ctx, ec.CohortID, phase, ec.RosterKey)
	if err != nil {
		return nil, nil, err
	}
	knownKeys := map[string]bool{}
	for k := range classMap {
		if mk := ClassNameMatchKey(k); mk != "" {
			knownKeys[mk] = true
		}
	}
	for mk := range participants.classNames {
		knownKeys[mk] = true
	}
	if len(knownKeys) == 0 {
		return nil, nil, nil
	}

	nameToClasses := map[string][]string{}
	for name, clsList := range participants.byName {
		nameToClasses[name] = append([]string(nil), clsList...)
	}
	if len(nameToClasses) == 0 {
		// 优先按目标阶段与分期的 student_period_memberships 反查历史/当期花名册班级，避免历史补录读到学生现行高年级班级。
		mRows, mErr := s.db.Query(ctx, `SELECT st.name, c.name
			FROM student_period_memberships m
			JOIN students st ON st.id = m.student_id
			JOIN classes c ON c.id = m.class_id
			WHERE m.cohort_id = ? AND m.phase = ? AND m.roster_key = ? AND st.status <> 'transferred_out'`,
			ec.CohortID, phase, ec.RosterKey)
		if mErr != nil {
			return nil, nil, mErr
		}
		for _, r := range mRows.Values {
			n := NormalizePersonName(stringValue(r[0]))
			cn := normalizeClassName(stringValue(r[1]))
			if n != "" && cn != "" {
				nameToClasses[n] = append(nameToClasses[n], cn)
			}
		}
	}
	if len(nameToClasses) == 0 {
		rows, qErr := s.db.Query(ctx, `SELECT st.name, c.name
			FROM students st
			JOIN classes c ON c.id = st.current_class_id
			WHERE st.cohort_id = ? AND c.phase = ? AND st.status <> 'transferred_out'`,
			ec.CohortID, phase)
		if qErr != nil {
			return nil, nil, qErr
		}
		for _, r := range rows.Values {
			n := NormalizePersonName(stringValue(r[0]))
			cn := normalizeClassName(stringValue(r[1]))
			if n != "" && cn != "" {
				nameToClasses[n] = append(nameToClasses[n], cn)
			}
		}
	}
	if len(nameToClasses) == 0 {
		return nil, nil, nil
	}

	presentKnown := map[string]bool{}
	type unknownGroup struct {
		rawName string
		names   []string
	}
	unknowns := map[string]*unknownGroup{}
	for _, item := range incoming {
		cn := normalizeClassName(item.ClassName)
		mk := ClassNameMatchKey(cn)
		if mk == "" {
			continue
		}
		if knownKeys[mk] {
			presentKnown[mk] = true
			continue
		}
		g := unknowns[mk]
		if g == nil {
			g = &unknownGroup{rawName: cn}
			unknowns[mk] = g
		}
		if n := NormalizePersonName(item.Name); n != "" {
			g.names = append(g.names, n)
		}
	}
	if len(unknowns) == 0 {
		return nil, nil, nil
	}

	keys := make([]string, 0, len(unknowns))
	for k := range unknowns {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	type candidateMatch struct {
		rawKey  string
		rawName string
		target  string
		votes   int
	}
	var candidates []candidateMatch
	targetCount := map[string]int{}
	for _, mk := range keys {
		g := unknowns[mk]
		if len(g.names) == 0 {
			continue
		}
		votes := map[string]int{}
		for _, n := range g.names {
			seenClassForStudent := map[string]bool{}
			for _, cls := range nameToClasses[n] {
				cmk := ClassNameMatchKey(cls)
				if cmk == "" || presentKnown[cmk] || seenClassForStudent[cls] {
					continue
				}
				seenClassForStudent[cls] = true
				votes[cls]++
			}
		}
		bestClass := ""
		bestVotes := 0
		secondVotes := 0
		for cls, v := range votes {
			if v > bestVotes || (v == bestVotes && cls < bestClass) {
				secondVotes = bestVotes
				bestVotes = v
				bestClass = cls
			} else if v > secondVotes {
				secondVotes = v
			}
		}
		if bestClass == "" || bestVotes <= secondVotes {
			continue
		}
		if !((bestVotes >= 2 && bestVotes*2 >= len(g.names)) || (len(g.names) == 1 && bestVotes == 1)) {
			continue
		}
		candidates = append(candidates, candidateMatch{
			rawKey: mk, rawName: g.rawName, target: bestClass, votes: bestVotes,
		})
		targetCount[bestClass]++
	}

	aliases := map[string]string{}
	var resolved []inferredClassAlias
	for _, cand := range candidates {
		if targetCount[cand.target] != 1 {
			continue
		}
		aliases[cand.rawKey] = cand.target
		resolved = append(resolved, inferredClassAlias{From: cand.rawName, To: cand.target})
	}
	return aliases, resolved, nil
}

func resolveClassAliasName(className string, aliases map[string]string) string {
	if len(aliases) == 0 {
		return className
	}
	if mk := ClassNameMatchKey(className); mk != "" {
		if mapped, ok := aliases[mk]; ok {
			return mapped
		}
	}
	return className
}

func (s *Store) validateExamScores(ctx context.Context, ec ExamCohort, req ExamImportRequest, preview *ImportPreview) error {
	phase := phaseForStage(ec.GradeLevelAtExam)
	participants, err := s.examParticipantUserIndex(ctx, ec)
	if err != nil {
		return err
	}
	subs, err := s.ListExamSubjects(ctx, ec.ExamID, ec.CohortID)
	if err != nil {
		return err
	}
	allSubs, err := s.ListSubjects(ctx)
	if err != nil {
		return err
	}
	hasExamMap := make(map[string]float64, len(allSubs))
	for _, sub := range allSubs {
		if sub.Enabled && sub.HasExam {
			hasExamMap[sub.Key] = sub.FullMark
		}
	}
	fullMarks := map[string]float64{}
	for _, sub := range subs {
		if sub.Enabled {
			if _, ok := hasExamMap[sub.Subject]; ok || len(hasExamMap) == 0 {
				fullMarks[sub.Subject] = sub.FullMark
			}
		}
	}
	// 始终允许所有已启用且有考试的学科（如日语）导入成绩。
	for k, fm := range hasExamMap {
		if _, ok := fullMarks[k]; !ok {
			fullMarks[k] = fm
		}
	}

	existingScores, err := s.existingExamScoreKeys(ctx, ec.ID)
	if err != nil {
		return err
	}

	incoming := make([]incomingClassStudent, 0, len(req.Data.Students))
	for _, student := range req.Data.Students {
		incoming = append(incoming, incomingClassStudent{Name: student.Name, ClassName: student.ClassName})
	}
	classAliases, resolvedAliases, err := s.inferExamImportClassAliases(ctx, ec, participants, incoming)
	if err != nil {
		return err
	}
	for _, al := range resolvedAliases {
		preview.Issues = append(preview.Issues, ImportIssue{
			Severity: "warning", Column: "class_name",
			Code: "class_alias_inferred", Args: []string{al.From, al.To},
		})
	}

	seen := map[string]bool{}
	for _, student := range req.Data.Students {
		studentClassName := resolveClassAliasName(student.ClassName, classAliases)
		sno := strings.TrimSpace(student.StudentNo)
		if sno == "" {
			sno = strings.TrimSpace(student.ExamNo)
		}
		name := NormalizePersonName(student.Name)
		if sno == "" && strings.TrimSpace(student.CandidateCode) == "" && name == "" {
			preview.Issues = append(preview.Issues, ImportIssue{
				Severity: "blocking", Row: student.SourceRow, Column: "student_no", Code: "missing_student_id",
			})
			continue
		}
		entry, ok := participants.findMulti(sno, student.CandidateCode, name, studentClassName)
		if !ok {
			matchedCohortStudent := false
			if _, _, mErr := s.MatchStudent(ctx, ec.CohortID, phase, sno, student.CandidateCode, name, studentClassName); mErr == nil {
				matchedCohortStudent = true
			} else if errors.Is(mErr, ErrNotFound) && sno != "" && name != "" && studentClassName != "" {
				if _, _, fbErr := s.MatchStudent(ctx, ec.CohortID, phase, "", student.CandidateCode, name, studentClassName); fbErr == nil {
					matchedCohortStudent = true
				}
			}
			if matchedCohortStudent || (name != "" && normalizeClassName(studentClassName) != "") {
				dedupeKey := sno
				if dedupeKey == "" {
					dedupeKey = strings.TrimSpace(student.CandidateCode) + "\x00" + name + "\x00" + ClassNameMatchKey(studentClassName)
				}
				if seen[dedupeKey] {
					preview.Issues = append(preview.Issues, ImportIssue{
						Severity: "warning", Row: student.SourceRow, Column: "student_no",
						Code: "duplicate_score_student", Args: []string{sno},
					})
					preview.Skip++
					continue
				}
				seen[dedupeKey] = true
				// 成绩表已匹配年级学生或包含足够建档信息，ApplyExamImport 会自动补建考试快照。
				for subj := range student.Scores {
					if maxScore, known := fullMarks[subj]; !known {
						preview.Issues = append(preview.Issues, ImportIssue{
							Severity: "blocking", Row: student.SourceRow, Column: "subject:" + subj,
							Code: "unknown_exam_subject", Args: []string{subj},
						})
					} else if student.Scores[subj] < 0 || student.Scores[subj] > maxScore {
						preview.Issues = append(preview.Issues, ImportIssue{
							Severity: "blocking", Row: student.SourceRow, Column: "subject:" + subj,
							Code: "score_out_of_range", Args: []string{sno, subj},
						})
					} else {
						preview.New++
					}
				}
				continue
			}
			preview.Issues = append(preview.Issues, ImportIssue{
				Severity: "blocking", Row: student.SourceRow, Column: "student_no",
				Code: "student_not_found", Args: []string{sno},
			})
			continue
		}
		if seen[sno] && sno != "" {
			preview.Issues = append(preview.Issues, ImportIssue{
				Severity: "warning", Row: student.SourceRow, Column: "student_no",
				Code: "duplicate_score_student", Args: []string{sno},
			})
			preview.Skip++
			continue
		}
		if sno != "" {
			seen[sno] = true
		}
		for subj, val := range student.Scores {
			maxScore, known := fullMarks[subj]
			if !known {
				preview.Issues = append(preview.Issues, ImportIssue{
					Severity: "blocking", Row: student.SourceRow, Column: "subject:" + subj,
					Code: "unknown_exam_subject", Args: []string{subj},
				})
				continue
			}
			if val < 0 || val > maxScore {
				preview.Issues = append(preview.Issues, ImportIssue{
					Severity: "blocking", Row: student.SourceRow, Column: "subject:" + subj,
					Code: "score_out_of_range", Args: []string{sno, subj},
				})
				continue
			}
			if existingScores[fmt.Sprintf("%d\x00%s", entry.ID, subj)] {
				preview.Update++
			} else {
				preview.New++
			}
		}
		for subj := range student.Flags {
			if subj == "total" {
				continue
			}
			if _, known := fullMarks[subj]; !known {
				preview.Issues = append(preview.Issues, ImportIssue{
					Severity: "blocking", Row: student.SourceRow, Column: "subject:" + subj,
					Code: "unknown_exam_subject", Args: []string{subj},
				})
				continue
			}
			if existingScores[fmt.Sprintf("%d\x00%s", entry.ID, subj)] {
				preview.Update++
			} else {
				preview.New++
			}
		}
	}
	return nil
}

func (s *Store) validateExamCutoffs(ctx context.Context, ec ExamCohort, req ExamImportRequest, preview *ImportPreview) error {
	subjects, err := s.assessedSubjectFullMarksMap(ctx)
	if err != nil {
		return err
	}
	tracks, err := s.trackKeySet(ctx)
	if err != nil {
		return err
	}
	assessment, err := s.AssessmentForExamCohort(ctx, ec.ID)
	if err != nil {
		return err
	}
	tiers, err := s.assessmentTierKeys(ctx, assessment.ID)
	if err != nil {
		return err
	}
	tierSet := make(map[string]bool, len(tiers)+1)
	for _, tk := range tiers {
		tierSet[tk] = true
	}
	tierSet["single_subject"] = true

	existingCutoffs, err := s.existingCutoffMap(ctx, ec.ID)
	if err != nil {
		return err
	}
	seenSubj := map[string]bool{}
	seenTier := map[string]bool{}

	for _, c := range req.Data.SubjectCutoffs {
		tierKey := strings.TrimSpace(c.TierKey)
		if tierKey == "" {
			tierKey = "undergraduate"
		}
		maxMark, ok := subjects[c.Subject]
		if !ok {
			preview.Issues = append(preview.Issues, ImportIssue{
				Severity: "blocking", Column: "cutoff_subject", Code: "unknown_subject", Args: []string{c.Subject},
			})
			continue
		}
		if !tracks[c.Track] {
			preview.Issues = append(preview.Issues, ImportIssue{
				Severity: "blocking", Column: "cutoff_track", Code: "unknown_track", Args: []string{c.Track},
			})
			continue
		}
		if c.Value <= 0 {
			preview.Issues = append(preview.Issues, ImportIssue{
				Severity: "blocking", Column: "cutoff_value", Code: "cutoff_not_positive", Args: []string{c.Subject, c.Track},
			})
			continue
		}
		if maxMark > 0 && c.Value > maxMark {
			preview.Issues = append(preview.Issues, ImportIssue{
				Severity: "blocking", Column: "cutoff_value", Code: "cutoff_exceeds_full_mark", Args: []string{c.Subject, c.Track},
			})
			continue
		}
		variant := strings.TrimSpace(c.Variant)
		key := "subject\x00" + c.Subject + "\x00" + tierKey + "\x00" + c.Track + "\x00" + variant
		if seenSubj[key] {
			preview.Issues = append(preview.Issues, ImportIssue{
				Severity: "blocking", Column: "cutoff_subject", Code: "duplicate_cutoff", Args: []string{c.Subject, c.Track},
			})
			continue
		}
		seenSubj[key] = true
		if _, exists := existingCutoffs[key]; exists {
			preview.Update++
		} else {
			preview.New++
		}
	}
	for _, c := range req.Data.TierCutoffs {
		if !tierSet[c.TierKey] {
			preview.Issues = append(preview.Issues, ImportIssue{
				Severity: "blocking", Column: "cutoff_tier", Code: "unknown_tier", Args: []string{c.TierKey},
			})
			continue
		}
		if !tracks[c.Track] {
			preview.Issues = append(preview.Issues, ImportIssue{
				Severity: "blocking", Column: "cutoff_track", Code: "unknown_track", Args: []string{c.Track},
			})
			continue
		}
		if c.Value <= 0 {
			preview.Issues = append(preview.Issues, ImportIssue{
				Severity: "blocking", Column: "cutoff_value", Code: "cutoff_not_positive", Args: []string{c.TierKey, c.Track},
			})
			continue
		}
		key := "tier\x00" + c.TierKey + "\x00" + c.TierKey + "\x00" + c.Track + "\x00"
		if seenTier[key] {
			preview.Issues = append(preview.Issues, ImportIssue{
				Severity: "blocking", Column: "cutoff_tier", Code: "duplicate_cutoff", Args: []string{c.TierKey, c.Track},
			})
			continue
		}
		seenTier[key] = true
		if _, exists := existingCutoffs[key]; exists {
			preview.Update++
		} else {
			preview.New++
		}
	}
	if len(req.Data.SubjectCutoffs) == 0 && len(req.Data.TierCutoffs) == 0 {
		preview.Issues = append(preview.Issues, ImportIssue{
			Severity: "blocking", Column: "cutoff_value", Code: "no_rows",
		})
	}
	// 同选科多档总分线必须按档位从低到高严格单调递增（tiers 切片顺序从高档到低档）。
	tierByTrack := map[string]map[string]float64{}
	for _, c := range req.Data.TierCutoffs {
		if c.Value <= 0 || !tierSet[c.TierKey] || !tracks[c.Track] {
			continue
		}
		if tierByTrack[c.Track] == nil {
			tierByTrack[c.Track] = map[string]float64{}
		}
		tierByTrack[c.Track][c.TierKey] = c.Value
	}
	for track, byTier := range tierByTrack {
		var prevTier string
		var prevVal float64
		for _, tk := range tiers {
			val, ok := byTier[tk]
			if !ok {
				continue
			}
			if prevTier != "" && val >= prevVal {
				preview.Issues = append(preview.Issues, ImportIssue{
					Severity: "blocking", Column: "cutoff_tier", Code: "cutoff_tier_order", Args: []string{track, prevTier, tk},
				})
				break
			}
			prevTier = tk
			prevVal = val
		}
	}
	return nil
}

func (s *Store) validateExamTargets(ctx context.Context, ec ExamCohort, req ExamImportRequest, preview *ImportPreview) error {
	phase := phaseForStage(ec.GradeLevelAtExam)
	classMap, err := s.phaseClassIDMapForPeriod(ctx, ec.CohortID, phase, ec.RosterKey)
	if err != nil {
		return err
	}
	assessment, err := s.AssessmentForExamCohort(ctx, ec.ID)
	if err != nil {
		return err
	}
	tiers, err := s.assessmentTierKeys(ctx, assessment.ID)
	if err != nil {
		return err
	}
	tierSet := make(map[string]bool, len(tiers)+1)
	for _, tk := range tiers {
		tierSet[tk] = true
	}
	tierSet["single_subject"] = true
	tRows, err := s.db.Query(ctx, `SELECT class_id, tier_key FROM assessment_class_targets WHERE assessment_id = ?`, assessment.ID)
	if err != nil {
		return err
	}
	existing := make(map[string]bool, len(tRows.Values))
	for _, r := range tRows.Values {
		existing[fmt.Sprintf("%d\x00%s", intValue(r[0]), stringValue(r[1]))] = true
	}
	seen := map[string]bool{}
	for _, t := range req.Data.ClassTargets {
		cid := lookupClassID(classMap, t.ClassName)
		if cid == 0 {
			preview.Issues = append(preview.Issues, ImportIssue{
				Severity: "blocking", Column: "class_name", Code: "unknown_class", Args: []string{t.ClassName},
			})
			continue
		}
		for tier, count := range t.Counts {
			if !tierSet[tier] {
				preview.Issues = append(preview.Issues, ImportIssue{
					Severity: "blocking", Column: "tier:" + tier, Code: "unknown_tier", Args: []string{tier},
				})
				continue
			}
			if count == nil || *count < 0 {
				preview.Issues = append(preview.Issues, ImportIssue{
					Severity: "blocking", Column: "tier:" + tier, Code: "negative_target", Args: []string{t.ClassName, tier},
				})
				continue
			}
			key := fmt.Sprintf("%d\x00%s", cid, tier)
			if seen[key] {
				preview.Issues = append(preview.Issues, ImportIssue{
					Severity: "blocking", Column: "tier:" + tier, Code: "duplicate_target", Args: []string{t.ClassName, tier},
				})
				continue
			}
			seen[key] = true
			if existing[key] {
				preview.Update++
			} else {
				preview.New++
			}
		}
	}
	return nil
}

func (s *Store) examImportStatements(ctx context.Context, ec ExamCohort, req ExamImportRequest, preview ImportPreview, runID int64) (ImportSummary, []sqlite.Statement, []importChange, error) {
	summary := ImportSummary{}
	var statements []sqlite.Statement
	var changes []importChange
	alloc := newTableIDAllocator(s)
	phase := phaseForStage(ec.GradeLevelAtExam)
	now := s.now().Format(time.RFC3339Nano)

	switch req.Kind {
	case ExamImportScores:
		participants, err := s.examParticipantUserIndex(ctx, ec)
		if err != nil {
			return summary, nil, nil, err
		}
		classes, err := s.phaseClassIDMapForPeriod(ctx, ec.CohortID, phase, ec.RosterKey)
		if err != nil {
			return summary, nil, nil, err
		}
		existingScores, err := s.existingExamScoreKeys(ctx, ec.ID)
		if err != nil {
			return summary, nil, nil, err
		}
		incomingScores := make([]incomingClassStudent, 0, len(req.Data.Students))
		for _, st := range req.Data.Students {
			incomingScores = append(incomingScores, incomingClassStudent{Name: st.Name, ClassName: st.ClassName})
		}
		scoreClassAliases, _, err := s.inferExamImportClassAliases(ctx, ec, participants, incomingScores)
		if err != nil {
			return summary, nil, nil, err
		}
		seenChange := map[string]bool{}
		for _, st := range req.Data.Students {
			st.ClassName = resolveClassAliasName(st.ClassName, scoreClassAliases)
			sno := strings.TrimSpace(st.StudentNo)
			examNo := strings.TrimSpace(st.ExamNo)
			if sno == "" && examNo != "" {
				sno = examNo
			}
			name := NormalizePersonName(st.Name)
			cname := normalizeClassName(st.ClassName)
			entry, ok := participants.findMulti(sno, st.CandidateCode, name, cname)
			if !ok {
				var ensErr error
				entry, ensErr = s.appendMissingParticipantStatements(ctx, ec, phase, st, classes, &participants, alloc, runID, now, &statements, &changes)
				if ensErr != nil {
					return summary, nil, nil, ensErr
				}
				if entry.ID == 0 {
					continue
				}
			} else {
				if examNo == "" && entry.StudentNo == "" && sno != "" {
					examNo = sno
				}
				if examNo != "" && entry.ExamNo == "" {
					statements = append(statements, sqlite.Statement{
						SQL:  `UPDATE exam_participants SET exam_no = ? WHERE id = ? AND exam_no = ''`,
						Args: []any{examNo, entry.ID},
					})
					entry.ExamNo = examNo
				}
				incTrack := normalizeTrackValue(st.Track)
				if incTrack == "" {
					incTrack = trackFromElective(st.Elective)
				}
				incElective := strings.TrimSpace(st.Elective)
				if incTrack != "" || incElective != "" || st.Japanese {
					incLang := ""
					if st.Japanese {
						incLang = "japanese"
					}
					statements = append(statements, sqlite.Statement{
						SQL: `UPDATE exam_participants SET
							track_snapshot = CASE WHEN ? <> '' THEN ? ELSE track_snapshot END,
							elective_snapshot = CASE WHEN ? <> '' THEN ? ELSE elective_snapshot END,
							foreign_lang_snapshot = CASE WHEN ? <> '' THEN ? ELSE foreign_lang_snapshot END
							WHERE id = ?`,
						Args: []any{incTrack, incTrack, incElective, incElective, incLang, incLang, entry.ID},
					})
				}
			}
			if st.TotalScore != nil {
				statements = append(statements, sqlite.Statement{
					SQL:  `UPDATE exam_participants SET total_score = ? WHERE id = ?`,
					Args: []any{*st.TotalScore, entry.ID},
				})
			}
			writeScore := func(subj string, val *float64, flag string) {
				key := fmt.Sprintf("%d\x00%s", entry.ID, subj)
				if !seenChange[key] {
					seenChange[key] = true
					if existingScores[key] {
						changes = append(changes, importChange{
							TableName: "exam_scores", Action: "update",
							Before: map[string]any{"exam_participant_id": entry.ID, "subject": subj},
						})
					} else {
						changes = append(changes, importChange{
							TableName: "exam_scores", Action: "insert",
							Before: map[string]any{"exam_participant_id": entry.ID, "subject": subj},
						})
					}
				}
				tgSnap := s.resolveStudentSubjectTeachingGroup(ctx, ec.CohortID, phase, entry.StudentID, entry.ClassID, subj)
				statements = append(statements, sqlite.Statement{
					SQL: `INSERT INTO exam_scores(
						exam_participant_id, subject, score, flag, teaching_group_id_snapshot,
						import_run_id, source_sheet, source_row)
						VALUES (?, ?, ?, ?, ?, ?, ?, ?)
						ON CONFLICT(exam_participant_id, subject) DO UPDATE SET
							score = excluded.score,
							flag = excluded.flag,
							teaching_group_id_snapshot = COALESCE(excluded.teaching_group_id_snapshot, exam_scores.teaching_group_id_snapshot),
							import_run_id = excluded.import_run_id,
							source_sheet = excluded.source_sheet,
							source_row = excluded.source_row`,
					Args: []any{entry.ID, subj, optionalFloat(val), flag, nullableID(tgSnap),
						runID, st.SourceSheet, st.SourceRow},
				})
			}
			for subj, sc := range st.Scores {
				v := sc
				writeScore(subj, &v, "")
			}
			for subj, fl := range st.Flags {
				if subj == "total" {
					continue
				}
				writeScore(subj, nil, fl)
			}
		}
		summary.Inserted = preview.New
		summary.Updated = preview.Update
		summary.Students = preview.New + preview.Update

	case ExamImportCutoffs:
		assessedSubjects, err := s.assessedSubjectFullMarksMap(ctx)
		if err != nil {
			return summary, nil, nil, err
		}
		existing, err := s.existingCutoffMap(ctx, ec.ID)
		if err != nil {
			return summary, nil, nil, err
		}
		for _, c := range req.Data.SubjectCutoffs {
			if _, ok := assessedSubjects[c.Subject]; !ok {
				continue
			}
			tierKey := strings.TrimSpace(c.TierKey)
			if tierKey == "" {
				tierKey = "undergraduate"
			}
			variant := strings.TrimSpace(c.Variant)
			key := "subject\x00" + c.Subject + "\x00" + tierKey + "\x00" + c.Track + "\x00" + variant
			if prev, ok := existing[key]; ok {
				changes = append(changes, importChange{
					TableName: "exam_cutoffs", Action: "update",
					Before: map[string]any{"exam_cohort_id": ec.ID, "kind": "subject", "key": c.Subject, "tier_key": tierKey, "track": c.Track, "variant": variant, "cutoff": prev},
				})
			} else {
				changes = append(changes, importChange{
					TableName: "exam_cutoffs", Action: "insert",
					Before: map[string]any{"exam_cohort_id": ec.ID, "kind": "subject", "key": c.Subject, "tier_key": tierKey, "track": c.Track, "variant": variant},
				})
			}
			statements = append(statements, sqlite.Statement{
				SQL: `INSERT INTO exam_cutoffs(exam_cohort_id, kind, "key", tier_key, track, variant, cutoff)
					VALUES (?, 'subject', ?, ?, ?, ?, ?)
					ON CONFLICT(exam_cohort_id, kind, "key", tier_key, track, variant) DO UPDATE SET cutoff = excluded.cutoff`,
				Args: []any{ec.ID, c.Subject, tierKey, c.Track, strings.TrimSpace(c.Variant), c.Value},
			})
			summary.SubjectCutoffs++
		}
		for _, c := range req.Data.TierCutoffs {
			key := "tier\x00" + c.TierKey + "\x00" + c.TierKey + "\x00" + c.Track + "\x00"
			if prev, ok := existing[key]; ok {
				changes = append(changes, importChange{
					TableName: "exam_cutoffs", Action: "update",
					Before: map[string]any{"exam_cohort_id": ec.ID, "kind": "tier", "key": c.TierKey, "tier_key": c.TierKey, "track": c.Track, "cutoff": prev},
				})
			} else {
				changes = append(changes, importChange{
					TableName: "exam_cutoffs", Action: "insert",
					Before: map[string]any{"exam_cohort_id": ec.ID, "kind": "tier", "key": c.TierKey, "tier_key": c.TierKey, "track": c.Track},
				})
			}
			statements = append(statements, sqlite.Statement{
				SQL: `INSERT INTO exam_cutoffs(exam_cohort_id, kind, "key", tier_key, track, variant, cutoff)
					VALUES (?, 'tier', ?, ?, ?, '', ?)
					ON CONFLICT(exam_cohort_id, kind, "key", tier_key, track, variant) DO UPDATE SET cutoff = excluded.cutoff`,
				Args: []any{ec.ID, c.TierKey, c.TierKey, c.Track, c.Value},
			})
			summary.TierCutoffs++
		}
		summary.Inserted = preview.New
		summary.Updated = preview.Update

	case ExamImportTargets:
		classes, err := s.phaseClassIDMapForPeriod(ctx, ec.CohortID, phase, ec.RosterKey)
		if err != nil {
			return summary, nil, nil, err
		}
		assessment, err := s.AssessmentForExamCohort(ctx, ec.ID)
		if err != nil {
			return summary, nil, nil, err
		}
		for _, t := range req.Data.ClassTargets {
			cid := lookupClassID(classes, t.ClassName)
			if cid == 0 {
				continue
			}
			for tier, cnt := range t.Counts {
				var actualArg any
				if ac := t.ActualCounts[tier]; ac != nil {
					actualArg = *ac
				}
				changes = append(changes, importChange{
					TableName: "assessment_class_targets", Action: "insert",
					Before: map[string]any{"assessment_id": assessment.ID, "class_id": cid, "tier_key": tier},
				})
				statements = append(statements, sqlite.Statement{
					SQL: `INSERT INTO assessment_class_targets(assessment_id, class_id, tier_key, target_count, actual_count)
						VALUES (?, ?, ?, ?, ?)
						ON CONFLICT(assessment_id, class_id, tier_key) DO UPDATE SET
							target_count = excluded.target_count,
							actual_count = COALESCE(excluded.actual_count, assessment_class_targets.actual_count)`,
					Args: []any{assessment.ID, cid, tier, optionalFloat(cnt), actualArg},
				})
				summary.ClassTargets++
			}
		}
		summary.Inserted = preview.New
		summary.Updated = preview.Update
	}
	return summary, statements, changes, nil
}

func (s *Store) existingExamScoreKeys(ctx context.Context, ecID int64) (map[string]bool, error) {
	rows, err := s.db.Query(ctx, `SELECT es.exam_participant_id, es.subject FROM exam_scores es
		JOIN exam_participants ep ON ep.id = es.exam_participant_id WHERE ep.exam_cohort_id = ?`, ecID)
	if err != nil {
		return nil, err
	}
	out := make(map[string]bool, len(rows.Values))
	for _, r := range rows.Values {
		out[fmt.Sprintf("%d\x00%s", intValue(r[0]), stringValue(r[1]))] = true
	}
	return out, nil
}

func (s *Store) existingCutoffMap(ctx context.Context, ecID int64) (map[string]float64, error) {
	rows, err := s.db.Query(ctx, `SELECT kind, "key", tier_key, track, variant, cutoff FROM exam_cutoffs WHERE exam_cohort_id = ?`, ecID)
	if err != nil {
		return nil, err
	}
	out := make(map[string]float64, len(rows.Values))
	for _, r := range rows.Values {
		out[stringValue(r[0])+"\x00"+stringValue(r[1])+"\x00"+stringValue(r[2])+"\x00"+stringValue(r[3])+"\x00"+stringValue(r[4])] = floatValue(r[5])
	}
	return out, nil
}

func (s *Store) subjectFullMarksMap(ctx context.Context) (map[string]float64, error) {
	rows, err := s.db.Query(ctx, `SELECT "key", full_mark FROM subjects WHERE enabled = 1`)
	if err != nil {
		return nil, err
	}
	out := make(map[string]float64, len(rows.Values))
	for _, r := range rows.Values {
		out[stringValue(r[0])] = floatValue(r[1])
	}
	return out, nil
}

func (s *Store) assessedSubjectFullMarksMap(ctx context.Context) (map[string]float64, error) {
	rows, err := s.db.Query(ctx, `SELECT "key", full_mark FROM subjects WHERE enabled = 1 AND assessed = 1`)
	if err != nil {
		return nil, err
	}
	out := make(map[string]float64, len(rows.Values))
	for _, r := range rows.Values {
		out[stringValue(r[0])] = floatValue(r[1])
	}
	return out, nil
}

func (s *Store) trackKeySet(ctx context.Context) (map[string]bool, error) {
	rows, err := s.db.Query(ctx, `SELECT "key" FROM tracks WHERE enabled = 1`)
	if err != nil {
		return nil, err
	}
	out := make(map[string]bool, len(rows.Values))
	for _, r := range rows.Values {
		out[stringValue(r[0])] = true
	}
	return out, nil
}

func (s *Store) appendMissingParticipantStatements(
	ctx context.Context,
	ec ExamCohort,
	phase string,
	entry ImportStudent,
	classes map[string]int64,
	participants *participantIndex,
	alloc *tableIDAllocator,
	runID int64,
	now string,
	statements *[]sqlite.Statement,
	changes *[]importChange,
) (examParticipantRef, error) {
	studentNo := strings.TrimSpace(entry.StudentNo)
	examNo := strings.TrimSpace(entry.ExamNo)
	if studentNo == "" && examNo != "" {
		studentNo = examNo
	}
	name := NormalizePersonName(entry.Name)
	className := normalizeClassName(entry.ClassName)
	if existing, ok := participants.findMulti(studentNo, entry.CandidateCode, name, className); ok {
		return existing, nil
	}

	studentID, matchVia, matchErr := s.MatchStudent(ctx, ec.CohortID, phase, studentNo, entry.CandidateCode, name, className)
	if errors.Is(matchErr, ErrNotFound) && studentNo != "" && name != "" && className != "" {
		// 考试成绩表里的“考号/学号”常为当次联考准考证号，与学校花名册学号不同；
		// 当按该号码未命中任何既有学生时，回退按“姓名+班级”唯一匹配既有学生，
		// 并将该号码记录到 exam_participants.exam_no，避免重复建档。
		if fbID, fbVia, fbErr := s.MatchStudent(ctx, ec.CohortID, phase, "", entry.CandidateCode, name, className); fbErr == nil {
			studentID, matchVia, matchErr = fbID, fbVia, nil
		}
	}
	classID := lookupClassID(classes, className)
	track := normalizeTrackValue(entry.Track)
	if track == "" {
		track = trackFromElective(entry.Elective)
	}
	fl := "english"
	if entry.Japanese {
		fl = "japanese"
	}
	status := normalizeStudentStatus(entry.Status)
	elective := strings.TrimSpace(entry.Elective)
	cand := strings.TrimSpace(entry.CandidateCode)

	if errors.Is(matchErr, ErrNotFound) {
		if name == "" || className == "" {
			return examParticipantRef{}, nil
		}
		if classID == 0 {
			var err error
			classID, err = alloc.Next(ctx, "classes")
			if err != nil {
				return examParticipantRef{}, err
			}
			classes[className] = classID
			if mk := ClassNameMatchKey(className); mk != "" {
				classes[mk] = classID
			}
			*statements = append(*statements, sqlite.Statement{
				SQL: `INSERT INTO classes(
					id, cohort_id, phase, roster_key, name, status, import_run_id, source_sheet, source_row, created_at)
					VALUES (?, ?, ?, ?, ?, 'active', ?, ?, ?, ?)`,
				Args: []any{classID, ec.CohortID, phase, ec.RosterKey, className, runID, entry.SourceSheet, entry.SourceRow, now},
			})
			*changes = append(*changes, importChange{
				TableName: "classes",
				RowID:     classID,
				Action:    "insert",
				Before:    map[string]any{"cohort_id": ec.CohortID, "phase": phase, "name": className},
			})
		}
		var err error
		studentID, err = alloc.Next(ctx, "students")
		if err != nil {
			return examParticipantRef{}, err
		}
		storedStudentNo := strings.TrimSpace(entry.StudentNo)
		*statements = append(*statements, sqlite.Statement{
			SQL: `INSERT INTO students(
				id, cohort_id, student_no, candidate_code, name, gender, current_class_id, current_track,
				elective_combo, foreign_lang, status, import_run_id, source_sheet, source_row, created_at, updated_at)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			Args: []any{
				studentID, ec.CohortID, storedStudentNo, cand, name, strings.TrimSpace(entry.Gender),
				classID, track, elective, fl, status, runID, entry.SourceSheet, entry.SourceRow, now, now,
			},
		})
		*changes = append(*changes, importChange{
			TableName: "students",
			RowID:     studentID,
			Action:    "insert",
			Before:    map[string]any{"student_no": storedStudentNo, "name": name},
		})
	} else if matchErr != nil {
		return examParticipantRef{}, nil
	} else {
		stuRows, err := s.db.Query(ctx, `SELECT COALESCE(st.current_class_id, 0), COALESCE(c.name, ''), st.current_track, st.elective_combo, st.foreign_lang, st.status, st.student_no, st.name
			FROM students st LEFT JOIN classes c ON c.id = st.current_class_id WHERE st.id = ?`, studentID)
		if err != nil {
			return examParticipantRef{}, err
		}
		if len(stuRows.Values) > 0 {
			if classID == 0 {
				classID = intValue(stuRows.Values[0][0])
			}
			if className == "" {
				className = stringValue(stuRows.Values[0][1])
			}
			if track == "" {
				track = stringValue(stuRows.Values[0][2])
			}
			if elective == "" {
				elective = stringValue(stuRows.Values[0][3])
			}
			if stringValue(stuRows.Values[0][4]) != "" {
				fl = stringValue(stuRows.Values[0][4])
			}
			if strings.TrimSpace(entry.Status) == "" {
				status = stringValue(stuRows.Values[0][5])
			}
			existingStuNo := strings.TrimSpace(stringValue(stuRows.Values[0][6]))
			if examNo == "" && (matchVia == "name_class" || existingStuNo == "") && studentNo != "" {
				examNo = studentNo
			}
			studentNo = existingStuNo
			if name == "" {
				name = NormalizePersonName(stringValue(stuRows.Values[0][7]))
			}
		}
	}

	epID, err := alloc.Next(ctx, "exam_participants")
	if err != nil {
		return examParticipantRef{}, err
	}
	*statements = append(*statements, sqlite.Statement{
		SQL: `INSERT INTO exam_participants(
			id, exam_cohort_id, student_id, class_id, class_name_snapshot,
			track_snapshot, elective_snapshot, foreign_lang_snapshot, status_snapshot, exam_no, candidate_no,
			total_score, is_valid_for_calc, import_run_id, source_sheet, source_row)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(exam_cohort_id, student_id) DO NOTHING`,
		Args: []any{
			epID, ec.ID, studentID, nullableID(classID), className, track, elective,
			fl, status, examNo, cand, optionalFloat(entry.TotalScore), boolInt(isParticipantValidStatus(status)),
			runID, entry.SourceSheet, entry.SourceRow,
		},
	})
	*changes = append(*changes, importChange{
		TableName: "exam_participants",
		RowID:     epID,
		Action:    "insert",
		Before:    map[string]any{"exam_cohort_id": ec.ID, "student_id": studentID},
	})

	created := examParticipantRef{
		ID:        epID,
		StudentID: studentID,
		StudentNo: studentNo,
		ExamNo:    examNo,
		Name:      name,
		ClassID:   classID,
		ClassName: className,
		Track:     track,
	}
	if studentNo != "" {
		participants.byStudentNo[studentNo] = created
	}
	if examNo != "" {
		participants.byExamNo[examNo] = created
	}
	if name != "" && className != "" {
		participants.byNameClass[name+"\x00"+ClassNameMatchKey(className)] = created
	}
	return created, nil
}

func mustJSONString(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "{}"
	}
	return string(b)
}
