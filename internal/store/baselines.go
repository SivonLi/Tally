package store

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/plugins/sqlite"
)

// ListCohortWalkingMerges 返回指定年级阶段当前激活分期配置的走班基数合并规则。
func (s *Store) ListCohortWalkingMerges(ctx context.Context, cohortID int64, phase string) ([]CohortWalkingMerge, error) {
	cohort, err := s.GetCohort(ctx, cohortID)
	if err != nil {
		return nil, err
	}
	resolvedPhase := resolveBaselinePhase(cohort, phase)
	rosterKey, err := s.ActiveRosterKey(ctx, cohortID, resolvedPhase)
	if err != nil {
		return nil, err
	}
	return s.ListCohortWalkingMergesForPeriod(ctx, cohortID, resolvedPhase, rosterKey)
}

// ListCohortWalkingMergesForPeriod 返回指定年级阶段及分期配置的走班基数合并规则。
func (s *Store) ListCohortWalkingMergesForPeriod(ctx context.Context, cohortID int64, phase, rosterKey string) ([]CohortWalkingMerge, error) {
	cohort, err := s.GetCohort(ctx, cohortID)
	if err != nil {
		return nil, err
	}
	resolvedPhase := resolveBaselinePhase(cohort, phase)
	if !ValidSchoolPhase(resolvedPhase) {
		return nil, fmt.Errorf("无效年级阶段 %q", phase)
	}
	rows, err := s.db.Query(ctx, `SELECT m.id, m.cohort_id, m.phase, m.roster_key, m.subject,
		m.lead_class_id, COALESCE(lc.name, ''), m.member_class_id, COALESCE(mc.name, ''),
		m.note, m.created_at
		FROM cohort_walking_merges m
		LEFT JOIN classes lc ON lc.id = m.lead_class_id
		LEFT JOIN classes mc ON mc.id = m.member_class_id
		WHERE m.cohort_id = ? AND m.phase = ? AND m.roster_key = ?
		ORDER BY m.subject, lc.name, mc.name, m.id`, cohortID, resolvedPhase, rosterKey)
	if err != nil {
		return nil, err
	}
	out := make([]CohortWalkingMerge, 0, len(rows.Values))
	for _, r := range rows.Values {
		createdAt, err := parseTime(r[10])
		if err != nil {
			createdAt = time.Time{}
		}
		out = append(out, CohortWalkingMerge{
			ID:              intValue(r[0]),
			CohortID:        intValue(r[1]),
			Phase:           stringValue(r[2]),
			RosterKey:       stringValue(r[3]),
			Subject:         stringValue(r[4]),
			LeadClassID:     intValue(r[5]),
			LeadClassName:   stringValue(r[6]),
			MemberClassID:   intValue(r[7]),
			MemberClassName: stringValue(r[8]),
			Note:            stringValue(r[9]),
			CreatedAt:       createdAt,
		})
	}
	return out, nil
}

// UpsertCohortWalkingMerge 新增或更新一条走班基数合并计算规则。
func (s *Store) UpsertCohortWalkingMerge(ctx context.Context, cohortID int64, phase, subject string, leadClassID, memberClassID int64, note string) (CohortWalkingMerge, error) {
	cohort, err := s.GetCohort(ctx, cohortID)
	if err != nil {
		return CohortWalkingMerge{}, err
	}
	if cohort.CurrentPhase == PhaseGraduated {
		return CohortWalkingMerge{}, ErrCohortGraduated
	}
	resolvedPhase := resolveBaselinePhase(cohort, phase)
	if !ValidSchoolPhase(resolvedPhase) {
		return CohortWalkingMerge{}, fmt.Errorf("无效年级阶段 %q", phase)
	}
	subject = strings.TrimSpace(subject)
	if subject == "" {
		return CohortWalkingMerge{}, fmt.Errorf("学科不能为空")
	}
	if leadClassID <= 0 || memberClassID <= 0 {
		return CohortWalkingMerge{}, fmt.Errorf("牵头班和成员班不能为空")
	}
	if leadClassID == memberClassID {
		return CohortWalkingMerge{}, fmt.Errorf("牵头班和成员班不能为同一个班级")
	}
	cRows, err := s.db.Query(ctx, `SELECT id FROM classes WHERE cohort_id = ? AND phase = ? AND id IN (?, ?)`,
		cohortID, resolvedPhase, leadClassID, memberClassID)
	if err != nil {
		return CohortWalkingMerge{}, err
	}
	if len(cRows.Values) < 2 {
		return CohortWalkingMerge{}, fmt.Errorf("牵头班或成员班不属于当前年级阶段")
	}
	now := s.now().Format(time.RFC3339Nano)
	note = strings.TrimSpace(note)
	if _, err := s.db.Transaction(ctx, []sqlite.Statement{
		{
			SQL: `INSERT INTO cohort_walking_merges(
				cohort_id, phase, roster_key, subject, lead_class_id, member_class_id, note, created_at)
				VALUES (?, ?, '', ?, ?, ?, ?, ?)
				ON CONFLICT(cohort_id, phase, roster_key, subject, lead_class_id, member_class_id) DO UPDATE SET
					note = excluded.note`,
			Args: []any{cohortID, resolvedPhase, subject, leadClassID, memberClassID, note, now},
		},
		bumpRevisionStatement(fmt.Sprintf("cohort:%d:%s", cohortID, resolvedPhase), now),
	}); err != nil {
		return CohortWalkingMerge{}, err
	}
	merges, err := s.ListCohortWalkingMerges(ctx, cohortID, resolvedPhase)
	if err != nil {
		return CohortWalkingMerge{}, err
	}
	for _, m := range merges {
		if m.Subject == subject && m.LeadClassID == leadClassID && m.MemberClassID == memberClassID {
			return m, nil
		}
	}
	return CohortWalkingMerge{}, ErrNotFound
}

// DeleteCohortWalkingMerge 删除一条走班基数合并计算规则。
func (s *Store) DeleteCohortWalkingMerge(ctx context.Context, id int64) error {
	rows, err := s.db.Query(ctx, `SELECT cohort_id, phase FROM cohort_walking_merges WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if len(rows.Values) == 0 {
		return ErrNotFound
	}
	cohortID := intValue(rows.Values[0][0])
	phase := stringValue(rows.Values[0][1])
	cohort, err := s.GetCohort(ctx, cohortID)
	if err != nil {
		return err
	}
	if cohort.CurrentPhase == PhaseGraduated {
		return ErrCohortGraduated
	}
	now := s.now().Format(time.RFC3339Nano)
	_, err = s.db.Transaction(ctx, []sqlite.Statement{
		{SQL: `DELETE FROM cohort_walking_merges WHERE id = ?`, Args: []any{id}},
		bumpRevisionStatement(fmt.Sprintf("cohort:%d:%s", cohortID, phase), now),
	})
	return err
}

// DeleteBaselineOverride 删除单条手工或导入的入口基数覆盖，恢复为自动计算结果。
func (s *Store) DeleteBaselineOverride(ctx context.Context, cohortID int64, phase, scopeType string, scopeID int64, subject string) error {
	cohort, err := s.GetCohort(ctx, cohortID)
	if err != nil {
		return err
	}
	if cohort.CurrentPhase == PhaseGraduated {
		return ErrCohortGraduated
	}
	subject = strings.TrimSpace(subject)
	if subject == "" {
		return fmt.Errorf("学科不能为空")
	}
	if scopeType != "class" && scopeType != "grade" {
		return fmt.Errorf("无效基数作用域 %q", scopeType)
	}
	if scopeType == "grade" {
		scopeID = 0
	}
	if phase == "" {
		phase = cohort.CurrentPhase
	}
	now := s.now().Format(time.RFC3339Nano)
	_, err = s.db.Transaction(ctx, []sqlite.Statement{
		{
			SQL: `DELETE FROM cohort_baseline_overrides
				WHERE cohort_id = ? AND (phase = ? OR phase = '') AND scope_type = ? AND scope_id = ? AND subject = ?`,
			Args: []any{cohortID, phase, scopeType, scopeID, subject},
		},
		bumpRevisionStatement(fmt.Sprintf("cohort:%d:%s", cohortID, phase), now),
	})
	return err
}

// ClearCohortBaselineOverrides 清空指定年级（及可选阶段）的全部基数覆盖，全部恢复为自动计算值。
func (s *Store) ClearCohortBaselineOverrides(ctx context.Context, cohortID int64, phase string) error {
	cohort, err := s.GetCohort(ctx, cohortID)
	if err != nil {
		return err
	}
	if cohort.CurrentPhase == PhaseGraduated {
		return ErrCohortGraduated
	}
	now := s.now().Format(time.RFC3339Nano)
	var delStmt sqlite.Statement
	revKey := fmt.Sprintf("cohort:%d", cohortID)
	if strings.TrimSpace(phase) == "" {
		delStmt = sqlite.Statement{
			SQL:  `DELETE FROM cohort_baseline_overrides WHERE cohort_id = ?`,
			Args: []any{cohortID},
		}
	} else {
		delStmt = sqlite.Statement{
			SQL:  `DELETE FROM cohort_baseline_overrides WHERE cohort_id = ? AND (phase = ? OR phase = '')`,
			Args: []any{cohortID, phase},
		}
		revKey = fmt.Sprintf("cohort:%d:%s", cohortID, phase)
	}
	_, err = s.db.Transaction(ctx, []sqlite.Statement{
		delStmt,
		bumpRevisionStatement(revKey, now),
	})
	return err
}

// ComputeCohortBaselines 按选科过滤、走班合并规则与手工覆盖层统一计算年级当前激活分期与各班入口基数。
func (s *Store) ComputeCohortBaselines(ctx context.Context, cohortID int64, phase string) (CohortBaselineSummary, error) {
	cohort, err := s.GetCohort(ctx, cohortID)
	if err != nil {
		return CohortBaselineSummary{}, err
	}
	resolvedPhase := resolveBaselinePhase(cohort, phase)
	rosterKey, err := s.ActiveRosterKey(ctx, cohortID, resolvedPhase)
	if err != nil {
		return CohortBaselineSummary{}, err
	}
	summary, _, err := s.computeCohortBaselinesDetailed(ctx, cohortID, resolvedPhase, rosterKey)
	return summary, err
}

// ComputeCohortBaselinesForPeriod 按指定阶段与分班分期（如高一分科前 "" / 分科后 "post_split"）计算入口基数。
func (s *Store) ComputeCohortBaselinesForPeriod(ctx context.Context, cohortID int64, phase, rosterKey string) (CohortBaselineSummary, error) {
	summary, _, err := s.computeCohortBaselinesDetailed(ctx, cohortID, phase, rosterKey)
	return summary, err
}

type baselineMetricMeta struct {
	ImportRunID int64
	SourceSheet string
	SourceRow   int
}

func (s *Store) computeCohortBaselinesDetailed(ctx context.Context, cohortID int64, phase, rosterKey string) (CohortBaselineSummary, map[string]baselineMetricMeta, error) {
	cohort, err := s.GetCohort(ctx, cohortID)
	if err != nil {
		return CohortBaselineSummary{}, nil, err
	}
	resolvedPhase := resolveBaselinePhase(cohort, phase)
	if !ValidSchoolPhase(resolvedPhase) {
		return CohortBaselineSummary{}, nil, fmt.Errorf("无效年级阶段 %q", phase)
	}

	summary := CohortBaselineSummary{
		CohortID:      cohortID,
		Phase:         resolvedPhase,
		RosterKey:     rosterKey,
		GradeAverages: map[string]float64{},
		GradeCounts:   map[string]int{},
	}
	metaMap := map[string]baselineMetricMeta{}

	// 1. 查询阶段与分期内全部行政班及其元信息，按统一班级规则排序（物理类优先，小班 -> 精英/重点 -> 普通/平行 -> 自然班号）。
	clsRows, err := s.db.Query(ctx, `SELECT id, name, class_type, elective_hint, track_hint
		FROM classes WHERE cohort_id = ? AND phase = ? AND roster_key = ? ORDER BY name, id`, cohortID, resolvedPhase, rosterKey)
	if err != nil {
		return CohortBaselineSummary{}, nil, err
	}
	type clsRowInfo struct {
		id           int64
		name         string
		classType    string
		electiveHint string
		trackHint    string
	}
	clsList := make([]clsRowInfo, 0, len(clsRows.Values))
	for _, r := range clsRows.Values {
		clsList = append(clsList, clsRowInfo{
			id:           intValue(r[0]),
			name:         stringValue(r[1]),
			classType:    stringValue(r[2]),
			electiveHint: stringValue(r[3]),
			trackHint:    stringValue(r[4]),
		})
	}
	sort.SliceStable(clsList, func(i, j int) bool {
		return CompareClassOrder(
			clsList[i].trackHint, clsList[i].classType, clsList[i].name, clsList[i].id,
			clsList[j].trackHint, clsList[j].classType, clsList[j].name, clsList[j].id,
		) < 0
	})
	classIndexByID := make(map[int64]int, len(clsList))
	for _, item := range clsList {
		classIndexByID[item.id] = len(summary.Classes)
		summary.Classes = append(summary.Classes, BaselineClassSummary{
			ClassID:      item.id,
			ClassName:    item.name,
			ClassType:    item.classType,
			ElectiveHint: item.electiveHint,
			Metrics:      map[string]BaselineSubjectMetric{},
		})
	}

	// 2. 查询参与考核的学科（及 total）。
	subjRows, err := s.db.Query(ctx, `SELECT "key" FROM subjects WHERE enabled = 1 AND assessed = 1 ORDER BY sort_order, "key"`)
	if err != nil {
		return CohortBaselineSummary{}, nil, err
	}
	baselineSubjects := []string{"total"}
	assessedSet := map[string]bool{"total": true}
	for _, r := range subjRows.Values {
		k := stringValue(r[0])
		if k == "" || assessedSet[k] {
			continue
		}
		assessedSet[k] = true
		baselineSubjects = append(baselineSubjects, k)
	}

	hasValidEntryScore := func(values [][]any) bool {
		for _, r := range values {
			if _, ok := classIndexByID[intValue(r[2])]; !ok {
				continue
			}
			if tot, hasTot := nullableFloat(r[4]); hasTot && tot != nil && *tot > 0 {
				return true
			}
		}
		return false
	}

	// 3. 读取本阶段与分期下的在籍学生及单科入学成绩：
	//    优先读取 student_period_memberships（历史阶段、高一分科前/后均可精准还原，不因后续升学或重分班丢失）；
	//    若缺少有效中考总分，平滑回退到 students.current_class_id，再回退到该阶段考试参试快照 exam_participants。
	stuRows, err := s.db.Query(ctx, `SELECT st.id, st.name, COALESCE(spm.class_id, 0),
		spm.elective_combo, st.entry_total_score, st.note
		FROM student_period_memberships spm
		JOIN students st ON st.id = spm.student_id
		JOIN classes c ON c.id = spm.class_id
		WHERE spm.cohort_id = ? AND spm.phase = ? AND spm.roster_key = ?
		AND c.cohort_id = ? AND c.phase = ? AND c.roster_key = ?
		AND spm.status IN ('active', 'graduated')
		ORDER BY st.id`, cohortID, resolvedPhase, rosterKey, cohortID, resolvedPhase, rosterKey)
	if err != nil {
		return CohortBaselineSummary{}, nil, err
	}
	if !hasValidEntryScore(stuRows.Values) {
		curRows, curErr := s.db.Query(ctx, `SELECT st.id, st.name, COALESCE(st.current_class_id, 0),
			st.elective_combo, st.entry_total_score, st.note
			FROM students st
			JOIN classes c ON c.id = st.current_class_id
			WHERE st.cohort_id = ? AND c.cohort_id = ? AND c.phase = ? AND c.roster_key = ?
			AND st.status IN ('active', 'graduated')
			ORDER BY st.id`, cohortID, cohortID, resolvedPhase, rosterKey)
		if curErr != nil {
			return CohortBaselineSummary{}, nil, curErr
		}
		if hasValidEntryScore(curRows.Values) || len(stuRows.Values) == 0 {
			stuRows = curRows
		}
	}
	if !hasValidEntryScore(stuRows.Values) {
		epRows, epErr := s.db.Query(ctx, `SELECT st.id, st.name, COALESCE(ep.class_id, 0),
			ep.elective_snapshot, st.entry_total_score, st.note
			FROM exam_participants ep
			JOIN exam_cohorts ec ON ec.id = ep.exam_cohort_id
			JOIN students st ON st.id = ep.student_id
			JOIN classes c ON c.id = ep.class_id
			WHERE ec.cohort_id = ? AND (ec.phase_at_exam = ? OR (ec.phase_at_exam = 'gaokao' AND ? = 'g3'))
			AND ec.roster_key = ? AND c.phase = ? AND c.roster_key = ?
			AND ep.status_snapshot IN ('active', 'graduated')
			GROUP BY st.id
			ORDER BY st.id`, cohortID, resolvedPhase, resolvedPhase, rosterKey, resolvedPhase, rosterKey)
		if epErr != nil {
			return CohortBaselineSummary{}, nil, epErr
		}
		if hasValidEntryScore(epRows.Values) || len(stuRows.Values) == 0 {
			stuRows = epRows
		}
	}

	type studentEntry struct {
		id       int64
		name     string
		classID  int64
		elective string
		total    *float64
		note     string
		scores   map[string]float64
		metas    map[string]baselineMetricMeta
	}
	students := make([]studentEntry, 0, len(stuRows.Values))
	stuIndexByID := make(map[int64]int, len(stuRows.Values))
	studentsByClass := make(map[int64][]int, len(summary.Classes))

	for _, r := range stuRows.Values {
		tot, _ := nullableFloat(r[4])
		st := studentEntry{
			id:       intValue(r[0]),
			name:     stringValue(r[1]),
			classID:  intValue(r[2]),
			elective: strings.TrimSpace(stringValue(r[3])),
			total:    tot,
			note:     stringValue(r[5]),
			scores:   map[string]float64{},
			metas:    map[string]baselineMetricMeta{},
		}
		idx := len(students)
		students = append(students, st)
		stuIndexByID[st.id] = idx
		studentsByClass[st.classID] = append(studentsByClass[st.classID], idx)
	}

	esRows, err := s.db.Query(ctx, `SELECT es.student_id, es.subject, es.score,
		COALESCE(es.import_run_id, 0), es.source_sheet, es.source_row
		FROM student_entry_scores es
		JOIN students st ON st.id = es.student_id
		WHERE st.cohort_id = ?`, cohortID)
	if err != nil {
		return CohortBaselineSummary{}, nil, err
	}
	for _, r := range esRows.Values {
		sid := intValue(r[0])
		idx, ok := stuIndexByID[sid]
		if !ok {
			continue
		}
		subj := stringValue(r[1])
		sc := floatValue(r[2])
		students[idx].scores[subj] = sc
		students[idx].metas[subj] = baselineMetricMeta{
			ImportRunID: intValue(r[3]),
			SourceSheet: stringValue(r[4]),
			SourceRow:   int(intValue(r[5])),
		}
	}

	studentScore := func(st *studentEntry, subj string) (float64, bool) {
		if subj == "total" {
			if st.total != nil && *st.total > 0 {
				return *st.total, true
			}
			if v, ok := st.scores["total"]; ok && v > 0 {
				return v, true
			}
			return 0, false
		}
		v, ok := st.scores[subj]
		return v, ok && v > 0
	}

	studentHasAnyScore := func(st *studentEntry) bool {
		if _, ok := studentScore(st, "total"); ok {
			return true
		}
		for _, subj := range baselineSubjects {
			if subj == "total" {
				continue
			}
			if _, ok := studentScore(st, subj); ok {
				return true
			}
		}
		return false
	}

	// 4. 统计人数、缺考基数名单、主选科偏差警告与走班分桶。
	summary.TotalStudents = len(students)
	for clsIdx := range summary.Classes {
		cls := &summary.Classes[clsIdx]
		stuIdxs := studentsByClass[cls.ClassID]
		cls.StudentCount = len(stuIdxs)

		elecCounts := map[string]int{}
		elecLabelByKey := map[string]string{}
		for _, idx := range stuIdxs {
			st := &students[idx]
			hasScore := studentHasAnyScore(st)
			if hasScore {
				summary.ValidStudents++
			} else {
				summary.MissingEntryCount++
				cls.MissingEntryCount++
				summary.MissingStudents = append(summary.MissingStudents, BaselineMissingStudent{
					StudentID: st.id,
					Name:      st.name,
					ClassName: cls.ClassName,
					Elective:  st.elective,
					Note:      st.note,
				})
			}
			if _, hasTotal := studentScore(st, "total"); hasTotal {
				cls.ValidTotalCount++
			}
			if st.elective != "" {
				ek := canonicalElectiveKey(st.elective)
				elecCounts[ek]++
				if _, exists := elecLabelByKey[ek]; !exists {
					elecLabelByKey[ek] = st.elective
				}
			}
		}

		dominantKey := ""
		dominantCount := 0
		for ek, cnt := range elecCounts {
			if cnt > dominantCount || (cnt == dominantCount && ek < dominantKey) {
				dominantKey = ek
				dominantCount = cnt
			}
		}
		dominantLabel := elecLabelByKey[dominantKey]
		if cls.ElectiveHint != "" && dominantLabel != "" && !sameElectiveCombo(cls.ElectiveHint, dominantLabel) {
			mismatchCount := 0
			for _, idx := range stuIdxs {
				if !sameElectiveCombo(students[idx].elective, cls.ElectiveHint) {
					mismatchCount++
				}
			}
			summary.ElectiveWarnings = append(summary.ElectiveWarnings, ElectiveMismatchWarning{
				ClassID:                 cls.ClassID,
				ClassName:               cls.ClassName,
				ClassElectiveHint:       cls.ElectiveHint,
				DominantStudentElective: dominantLabel,
				MismatchCount:           mismatchCount,
				TotalCount:              len(stuIdxs),
			})
		}

		mainElective := dominantLabel
		if mainElective == "" {
			mainElective = cls.ElectiveHint
		}
		if mainElective != "" {
			mainSubjSet := map[string]bool{}
			for _, s := range electiveSubjects(mainElective) {
				mainSubjSet[s] = true
			}
			type bucketAcc struct {
				display string
				total   int
				valid   int
				missing int
				extra   []string
			}
			buckets := map[string]*bucketAcc{}
			var bucketOrder []string
			for _, idx := range stuIdxs {
				st := &students[idx]
				if st.elective == "" || sameElectiveCombo(st.elective, mainElective) {
					continue
				}
				cls.WalkingCount++
				ek := canonicalElectiveKey(st.elective)
				b, ok := buckets[ek]
				if !ok {
					var extra []string
					for _, s := range electiveSubjects(st.elective) {
						if !mainSubjSet[s] {
							extra = append(extra, s)
						}
					}
					b = &bucketAcc{display: st.elective, extra: extra}
					buckets[ek] = b
					bucketOrder = append(bucketOrder, ek)
				}
				b.total++
				if studentHasAnyScore(st) {
					b.valid++
				} else {
					b.missing++
				}
			}
			sort.Strings(bucketOrder)
			for _, ek := range bucketOrder {
				b := buckets[ek]
				summary.WalkingBuckets = append(summary.WalkingBuckets, DetectedWalkingBucket{
					ClassID:              cls.ClassID,
					ClassName:            cls.ClassName,
					MainElective:         mainElective,
					StudentElective:      b.display,
					TotalCount:           b.total,
					ValidBaselineCount:   b.valid,
					MissingBaselineCount: b.missing,
					ExtraSubjects:        b.extra,
				})
			}
		}
	}

	// 5. 选科感知的全年级均分与人数（每个学生仅计入一次，不被走班合并重复计数）。
	//    分科前（学生选科与行政班预设选科均为空）全员参加九科，不对六门选考科目做选科过滤。
	isEligibleForSubject := func(st *studentEntry, classHint, subj string) bool {
		if _, ok := studentScore(st, subj); !ok {
			return false
		}
		if !isElectiveBaselineSubject(subj) {
			return true
		}
		effElective := strings.TrimSpace(st.elective)
		if effElective == "" {
			effElective = strings.TrimSpace(classHint)
		}
		if effElective == "" {
			return true
		}
		return electiveHasSubject(effElective, subj)
	}

	computedGradeAvg := map[string]float64{}
	gradeSum := map[string]float64{}
	gradeCount := map[string]int{}
	for idx := range students {
		st := &students[idx]
		classHint := ""
		if cIdx, ok := classIndexByID[st.classID]; ok {
			classHint = summary.Classes[cIdx].ElectiveHint
		}
		for _, subj := range baselineSubjects {
			if isEligibleForSubject(st, classHint, subj) {
				sc, _ := studentScore(st, subj)
				gradeSum[subj] += sc
				gradeCount[subj]++
			}
		}
	}
	for _, subj := range baselineSubjects {
		if cnt := gradeCount[subj]; cnt > 0 {
			avg := gradeSum[subj] / float64(cnt)
			computedGradeAvg[subj] = avg
			summary.GradeAverages[subj] = avg
			summary.GradeCounts[subj] = cnt
		}
	}

	// 6. 读取走班合并规则并计算各班各科基数。
	merges, err := s.ListCohortWalkingMergesForPeriod(ctx, cohortID, resolvedPhase, rosterKey)
	if err != nil {
		return CohortBaselineSummary{}, nil, err
	}
	summary.ActiveMerges = merges
	mergesByLeadSubj := map[string][]CohortWalkingMerge{}
	for _, m := range merges {
		key := fmt.Sprintf("%d\x00%s", m.LeadClassID, m.Subject)
		mergesByLeadSubj[key] = append(mergesByLeadSubj[key], m)
	}

	for clsIdx := range summary.Classes {
		cls := &summary.Classes[clsIdx]
		for _, subj := range baselineSubjects {
			seenStu := map[int64]bool{}
			sum := 0.0
			cnt := 0
			var bestMeta baselineMetricMeta
			addClassStudents := func(cid int64, hint string) {
				for _, idx := range studentsByClass[cid] {
					st := &students[idx]
					if seenStu[st.id] || !isEligibleForSubject(st, hint, subj) {
						continue
					}
					seenStu[st.id] = true
					sc, _ := studentScore(st, subj)
					sum += sc
					cnt++
					if m, ok := st.metas[subj]; ok {
						if m.ImportRunID > bestMeta.ImportRunID {
							bestMeta.ImportRunID = m.ImportRunID
						}
						if m.SourceSheet > bestMeta.SourceSheet {
							bestMeta.SourceSheet = m.SourceSheet
						}
						if m.SourceRow > bestMeta.SourceRow {
							bestMeta.SourceRow = m.SourceRow
						}
					}
				}
			}

			addClassStudents(cls.ClassID, cls.ElectiveHint)
			var mergedFrom []string
			for _, m := range mergesByLeadSubj[fmt.Sprintf("%d\x00%s", cls.ClassID, subj)] {
				memberHint := ""
				if mIdx, ok := classIndexByID[m.MemberClassID]; ok {
					memberHint = summary.Classes[mIdx].ElectiveHint
				}
				prevCnt := cnt
				addClassStudents(m.MemberClassID, memberHint)
				if cnt > prevCnt && m.MemberClassName != "" {
					mergedFrom = append(mergedFrom, m.MemberClassName)
				} else if m.MemberClassName != "" {
					mergedFrom = append(mergedFrom, m.MemberClassName)
				}
			}
			if cnt == 0 {
				continue
			}
			avg := sum / float64(cnt)
			ratio := 0.0
			if ga := computedGradeAvg[subj]; ga > 0 {
				ratio = avg / ga
			}
			cls.Metrics[subj] = BaselineSubjectMetric{
				Subject:           subj,
				ValidCount:        cnt,
				ComputedAvg:       avg,
				ComputedRatio:     ratio,
				EffectiveAvg:      avg,
				EffectiveRatio:    ratio,
				MergedFromClasses: mergedFrom,
			}
			metaMap[fmt.Sprintf("%d\x00%s", cls.ClassID, subj)] = bestMeta
		}
	}

	// 7. 叠加 cohort_baseline_overrides（先应用 grade，再应用 class，保留 ComputedAvg/ComputedRatio 以便对照与还原）。
	classResolve, err := s.resolveCohortClassToPhaseMap(ctx, cohortID, resolvedPhase)
	if err != nil {
		return CohortBaselineSummary{}, nil, err
	}
	ovRows, err := s.db.Query(ctx, `SELECT ov.scope_type, ov.scope_id, ov.subject, ov.average, ov.ratio,
		ov.source_name, COALESCE(ov.import_run_id, 0), ov.source_sheet, ov.source_row, ov.phase, ov.roster_key
		FROM cohort_baseline_overrides ov
		LEFT JOIN subjects subj ON subj."key" = ov.subject
		WHERE ov.cohort_id = ? AND COALESCE(subj.assessed, 1) = 1
		ORDER BY ov.scope_type DESC,
			CASE ov.phase WHEN '' THEN 0 WHEN 'g1' THEN 1 WHEN 'g2' THEN 2 WHEN 'g3' THEN 3 ELSE 4 END ASC,
			ov.id ASC`, cohortID)
	if err != nil {
		return CohortBaselineSummary{}, nil, err
	}
	targetPhaseIdx := PhaseIndex(resolvedPhase)
	gradeOverridden := map[string]bool{}
	directApplied := map[string]bool{}
	overriddenClassSubj := map[string]bool{}

	for _, r := range ovRows.Values {
		ovPhase := stringValue(r[9])
		ovRosterKey := stringValue(r[10])
		if ovPhase != "" && targetPhaseIdx > 0 && PhaseIndex(ovPhase) > targetPhaseIdx {
			continue
		}
		if ovPhase == resolvedPhase && ovRosterKey != rosterKey {
			continue
		}
		scopeType := stringValue(r[0])
		origID := intValue(r[1])
		subj := stringValue(r[2])
		avg := floatValue(r[3])
		ratioPtr, hasRatio := nullableFloat(r[4])
		ovSource := strings.TrimSpace(stringValue(r[5]))
		if ovSource == "" {
			ovSource = strings.TrimSpace(stringValue(r[7]))
		}
		if ovSource == "" {
			ovSource = "override"
		}

		switch scopeType {
		case "grade":
			summary.GradeAverages[subj] = avg
			gradeOverridden[subj] = true
		case "class":
			resolvedID, ok := classResolve[origID]
			if !ok || resolvedID <= 0 {
				continue
			}
			clsIdx, ok := classIndexByID[resolvedID]
			if !ok {
				continue
			}
			key := fmt.Sprintf("%d\x00%s", resolvedID, subj)
			isDirect := origID == resolvedID
			if !isDirect && directApplied[key] {
				continue
			}
			if isDirect {
				directApplied[key] = true
			}
			metric := summary.Classes[clsIdx].Metrics[subj]
			metric.Subject = subj
			metric.EffectiveAvg = avg
			if hasRatio && ratioPtr != nil && *ratioPtr > 0 {
				metric.EffectiveRatio = *ratioPtr
			} else if ga := summary.GradeAverages[subj]; ga > 0 {
				metric.EffectiveRatio = avg / ga
			}
			metric.IsOverridden = true
			metric.OverrideSource = ovSource
			summary.Classes[clsIdx].Metrics[subj] = metric
			overriddenClassSubj[key] = true
			metaMap[key] = baselineMetricMeta{
				ImportRunID: intValue(r[6]),
				SourceSheet: stringValue(r[7]),
				SourceRow:   int(intValue(r[8])),
			}
		}
	}

	// 若年级均分被覆盖，同步重算未被单独覆盖的班级有效比值（保留 ComputedRatio 为自动计算值）。
	if len(gradeOverridden) > 0 {
		for clsIdx := range summary.Classes {
			cls := &summary.Classes[clsIdx]
			for subj, metric := range cls.Metrics {
				if !gradeOverridden[subj] || overriddenClassSubj[fmt.Sprintf("%d\x00%s", cls.ClassID, subj)] {
					continue
				}
				if ga := summary.GradeAverages[subj]; ga > 0 {
					metric.EffectiveRatio = metric.EffectiveAvg / ga
					cls.Metrics[subj] = metric
				}
			}
		}
	}

	return summary, metaMap, nil
}

// CompareComputedWithImportedBaselines 对比自动计算的班级基数与工作簿预计算基数，返回存在差异的条目。
func CompareComputedWithImportedBaselines(computed CohortBaselineSummary, imported ImportData) []BaselineComparisonDiff {
	byClassSubj := map[string]BaselineSubjectMetric{}
	for _, cls := range computed.Classes {
		ck := ClassNameMatchKey(cls.ClassName)
		for subj, m := range cls.Metrics {
			byClassSubj[ck+"\x00"+subj] = m
		}
	}
	var diffs []BaselineComparisonDiff
	for _, b := range imported.ClassBaselines {
		ck := ClassNameMatchKey(b.ClassName)
		m, ok := byClassSubj[ck+"\x00"+b.Subject]
		if !ok {
			diffs = append(diffs, BaselineComparisonDiff{
				ClassName:   b.ClassName,
				Subject:     b.Subject,
				ComputedAvg: 0,
				ImportedAvg: b.Average,
				DeltaAvg:    -b.Average,
				ComputedCnt: 0,
			})
			continue
		}
		delta := m.ComputedAvg - b.Average
		if math.Abs(delta) > 1e-6 {
			diffs = append(diffs, BaselineComparisonDiff{
				ClassName:   b.ClassName,
				Subject:     b.Subject,
				ComputedAvg: m.ComputedAvg,
				ImportedAvg: b.Average,
				DeltaAvg:    delta,
				ComputedCnt: m.ValidCount,
			})
		}
	}
	sort.Slice(diffs, func(i, j int) bool {
		if diffs[i].ClassName != diffs[j].ClassName {
			return diffs[i].ClassName < diffs[j].ClassName
		}
		return diffs[i].Subject < diffs[j].Subject
	})
	return diffs
}

// SyncCohortWalkingGroups 根据行政班主选科与学生个人选科的差异，自动维护当前激活分期的走班教学班及走班学生名单。
func (s *Store) SyncCohortWalkingGroups(ctx context.Context, cohortID int64, phase string) error {
	cohort, resolvedPhase, err := s.resolveCohortPhaseScope(ctx, cohortID, EncodeStageID(cohortID, phase))
	if err != nil {
		return err
	}
	rosterKey, err := s.ActiveRosterKey(ctx, cohort.ID, resolvedPhase)
	if err != nil {
		return err
	}
	return s.SyncCohortWalkingGroupsForPeriod(ctx, cohort.ID, resolvedPhase, rosterKey)
}

// SyncCohortWalkingGroupsForPeriod 根据指定阶段与分期的行政班主选科与学生个人选科差异，自动维护走班教学班及走班学生名单。
func (s *Store) SyncCohortWalkingGroupsForPeriod(ctx context.Context, cohortID int64, phase, rosterKey string) error {
	cohort, resolvedPhase, err := s.resolveCohortPhaseScope(ctx, cohortID, EncodeStageID(cohortID, phase))
	if err != nil {
		return err
	}
	clsRows, err := s.db.Query(ctx, `SELECT id, name, elective_hint FROM classes
		WHERE cohort_id = ? AND phase = ? AND roster_key = ?`, cohort.ID, resolvedPhase, rosterKey)
	if err != nil {
		return err
	}
	if len(clsRows.Values) == 0 {
		return nil
	}
	type classInfo struct {
		id           int64
		name         string
		electiveHint string
	}
	classes := make([]classInfo, 0, len(clsRows.Values))
	classByID := make(map[int64]classInfo, len(clsRows.Values))
	for _, r := range clsRows.Values {
		ci := classInfo{id: intValue(r[0]), name: stringValue(r[1]), electiveHint: stringValue(r[2])}
		classes = append(classes, ci)
		classByID[ci.id] = ci
	}

	subjRows, err := s.db.Query(ctx, `SELECT "key", name FROM subjects WHERE enabled = 1 AND assessed = 1`)
	if err != nil {
		return err
	}
	assessedName := make(map[string]string, len(subjRows.Values))
	for _, r := range subjRows.Values {
		assessedName[stringValue(r[0])] = stringValue(r[1])
	}

	stuRows, err := s.db.Query(ctx, `SELECT spm.student_id, COALESCE(spm.class_id, 0), spm.elective_combo
		FROM student_period_memberships spm
		WHERE spm.cohort_id = ? AND spm.phase = ? AND spm.roster_key = ?
		AND spm.class_id IS NOT NULL AND spm.status = 'active'`, cohort.ID, resolvedPhase, rosterKey)
	if err != nil {
		return err
	}
	if len(stuRows.Values) == 0 {
		stuRows, err = s.db.Query(ctx, `SELECT id, COALESCE(current_class_id, 0), elective_combo
			FROM students
			WHERE cohort_id = ? AND current_class_id IS NOT NULL AND status = 'active'`, cohort.ID)
		if err != nil {
			return err
		}
	}
	type stuInfo struct {
		id       int64
		classID  int64
		elective string
	}
	studentsByClass := map[int64][]stuInfo{}
	for _, r := range stuRows.Values {
		cid := intValue(r[1])
		if _, ok := classByID[cid]; !ok {
			continue
		}
		studentsByClass[cid] = append(studentsByClass[cid], stuInfo{
			id:       intValue(r[0]),
			classID:  cid,
			elective: strings.TrimSpace(stringValue(r[2])),
		})
	}

	// 读取已有活跃走班成员，尊重用户手动配置的跨班走班归属，不强制覆盖其他走班组。
	activeWalkRows, err := s.db.Query(ctx, `SELECT student_id, subject, teaching_group_id
		FROM teaching_group_students
		WHERE cohort_id = ? AND phase = ? AND roster_key = ? AND ended_at IS NULL`, cohort.ID, resolvedPhase, rosterKey)
	if err != nil {
		return err
	}
	existingWalkByStuSubj := make(map[string]int64, len(activeWalkRows.Values))
	for _, r := range activeWalkRows.Values {
		existingWalkByStuSubj[fmt.Sprintf("%d\x00%s", intValue(r[0]), stringValue(r[1]))] = intValue(r[2])
	}

	// 读取已有的按行政班归属的走班教学班（kind='walking' 且 admin_class_id>0）。
	walkTGRows, err := s.db.Query(ctx, `SELECT id, subject, COALESCE(admin_class_id, 0), name
		FROM teaching_groups
		WHERE cohort_id = ? AND phase = ? AND roster_key = ? AND kind = 'walking' AND admin_class_id IS NOT NULL`, cohort.ID, resolvedPhase, rosterKey)
	if err != nil {
		return err
	}
	walkTGByClassSubj := make(map[string]int64, len(walkTGRows.Values))
	for _, r := range walkTGRows.Values {
		walkTGByClassSubj[fmt.Sprintf("%d\x00%s", intValue(r[2]), stringValue(r[1]))] = intValue(r[0])
	}

	now := s.now().Format(time.RFC3339Nano)
	for _, cls := range classes {
		stus := studentsByClass[cls.id]
		if len(stus) == 0 {
			continue
		}
		elecCounts := map[string]int{}
		elecLabel := map[string]string{}
		for _, st := range stus {
			if st.elective == "" {
				continue
			}
			ek := canonicalElectiveKey(st.elective)
			elecCounts[ek]++
			if elecLabel[ek] == "" {
				elecLabel[ek] = st.elective
			}
		}
		dominantKey, dominantCount := "", 0
		for ek, cnt := range elecCounts {
			if cnt > dominantCount || (cnt == dominantCount && ek < dominantKey) {
				dominantKey = ek
				dominantCount = cnt
			}
		}
		mainElective := elecLabel[dominantKey]
		if mainElective == "" {
			mainElective = cls.electiveHint
		}
		if mainElective == "" {
			continue
		}
		mainSet := map[string]bool{}
		for _, subj := range electiveSubjects(mainElective) {
			mainSet[subj] = true
		}

		walkingBySubj := map[string][]int64{}
		for _, st := range stus {
			if st.elective == "" || sameElectiveCombo(st.elective, mainElective) {
				continue
			}
			for _, subj := range electiveSubjects(st.elective) {
				if mainSet[subj] {
					continue
				}
				if _, ok := assessedName[subj]; !ok {
					continue
				}
				walkingBySubj[subj] = append(walkingBySubj[subj], st.id)
			}
		}

		for subj, stuIDs := range walkingBySubj {
			if len(stuIDs) == 0 {
				continue
			}
			key := fmt.Sprintf("%d\x00%s", cls.id, subj)
			tgID := walkTGByClassSubj[key]
			if tgID == 0 {
				tgName := fmt.Sprintf("%s走班%s", cls.name, assessedName[subj])
				res, insErr := s.db.Execute(ctx, `INSERT INTO teaching_groups(
					cohort_id, phase, roster_key, subject, name, kind, admin_class_id, status, created_at)
					VALUES (?, ?, ?, ?, ?, 'walking', ?, 'active', ?)
					ON CONFLICT(cohort_id, phase, roster_key, subject, name) DO UPDATE SET
						kind = 'walking',
						admin_class_id = COALESCE(teaching_groups.admin_class_id, excluded.admin_class_id)`,
					cohort.ID, resolvedPhase, rosterKey, subj, tgName, cls.id, now)
				if insErr != nil {
					return insErr
				}
				tgID = res.LastInsertID
				if tgID == 0 {
					qRows, qErr := s.db.Query(ctx, `SELECT id FROM teaching_groups
						WHERE cohort_id = ? AND phase = ? AND roster_key = ? AND subject = ? AND name = ?`,
						cohort.ID, resolvedPhase, rosterKey, subj, tgName)
					if qErr != nil || len(qRows.Values) == 0 {
						if qErr != nil {
							return qErr
						}
						continue
					}
					tgID = intValue(qRows.Values[0][0])
				}
				walkTGByClassSubj[key] = tgID
			}

			var stmts []sqlite.Statement
			for _, sid := range stuIDs {
				if curTG := existingWalkByStuSubj[fmt.Sprintf("%d\x00%s", sid, subj)]; curTG > 0 {
					continue
				}
				stmts = append(stmts, sqlite.Statement{
					SQL: `INSERT INTO teaching_group_students(teaching_group_id, student_id, cohort_id, phase, roster_key, subject, started_at, ended_at)
						VALUES (?, ?, ?, ?, ?, ?, ?, NULL)
						ON CONFLICT(teaching_group_id, student_id) DO UPDATE SET ended_at = NULL, started_at = excluded.started_at`,
					Args: []any{tgID, sid, cohort.ID, resolvedPhase, rosterKey, subj, now},
				})
				existingWalkByStuSubj[fmt.Sprintf("%d\x00%s", sid, subj)] = tgID
			}
			if len(stmts) > 0 {
				if _, err := s.db.Transaction(ctx, stmts); err != nil {
					return err
				}
			}

			// 若该走班尚未分配教师，且原行政班同科常规教学班已有活跃任课教师（含各学期），自动同步绑定至该走班。
			hasTeacher, err := s.countQuery(ctx, `SELECT COUNT(*) FROM teaching_assignments
				WHERE teaching_group_id = ? AND status = 'active'`, tgID)
			if err != nil {
				return err
			}
			if hasTeacher == 0 {
				tRows, err := s.db.Query(ctx, `SELECT ta.teacher_id, ta.term, ta.role
					FROM teaching_assignments ta
					JOIN teaching_groups tg ON tg.id = ta.teaching_group_id
					WHERE tg.cohort_id = ? AND tg.phase = ? AND tg.roster_key = ? AND tg.kind = 'admin'
						AND tg.admin_class_id = ? AND tg.subject = ? AND ta.status = 'active'`,
					cohort.ID, resolvedPhase, rosterKey, cls.id, subj)
				if err != nil {
					return err
				}
				for _, tr := range tRows.Values {
					if _, err := s.db.Execute(ctx, `INSERT OR IGNORE INTO teaching_assignments(
						teacher_id, cohort_id, phase, term, teaching_group_id, role, status, started_at)
						VALUES (?, ?, ?, ?, ?, ?, 'active', ?)`,
						intValue(tr[0]), cohort.ID, resolvedPhase, stringValue(tr[1]), tgID, stringValue(tr[2]), now); err != nil {
						return err
					}
				}
			}
		}
	}
	return nil
}

func resolveBaselinePhase(cohort Cohort, phase string) string {
	p := strings.TrimSpace(phase)
	if p == "" {
		p = cohort.CurrentPhase
	}
	if p == PhaseGraduated {
		p = PhaseG3
	}
	return p
}

func isElectiveBaselineSubject(subject string) bool {
	switch subject {
	case "physics", "chemistry", "biology", "history", "geography", "politics":
		return true
	default:
		return false
	}
}

func electiveHasSubject(elective, subject string) bool {
	for _, s := range electiveSubjects(elective) {
		if s == subject {
			return true
		}
	}
	return false
}

func canonicalElectiveKey(elective string) string {
	subs := electiveSubjects(elective)
	if len(subs) == 0 {
		return strings.TrimSpace(elective)
	}
	return strings.Join(subs, ",")
}

func sameElectiveCombo(a, b string) bool {
	if strings.TrimSpace(a) == "" && strings.TrimSpace(b) == "" {
		return true
	}
	if strings.TrimSpace(a) == "" || strings.TrimSpace(b) == "" {
		return false
	}
	return canonicalElectiveKey(a) == canonicalElectiveKey(b)
}
