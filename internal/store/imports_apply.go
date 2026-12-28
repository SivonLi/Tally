package store

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/egoist/mygo/plugins/sqlite"
)

// MergeStageRoster 把学生名单合并写入指定年级阶段（兼容旧入口，不强制去重或写可撤销账本）。
func (s *Store) MergeStageRoster(ctx context.Context, cohortID, stageID int64, data ImportData, report ImportReport) (ImportSummary, error) {
	return s.applyStageImportInternal(ctx, cohortID, stageID, StageImportRequest{
		Kind: "students", Data: data, Report: report,
	}, false, true)
}

// MergeStageAssignments 把教师与教学班任课关系合并写入指定年级阶段。
func (s *Store) MergeStageAssignments(ctx context.Context, cohortID, stageID int64, data ImportData, report ImportReport) (ImportSummary, error) {
	return s.applyStageImportInternal(ctx, cohortID, stageID, StageImportRequest{
		Kind: "assignments", Data: data, Report: report,
	}, false, true)
}

// MergeStageBaselines 把班级与年级入口基数写入指定年级阶段。
func (s *Store) MergeStageBaselines(ctx context.Context, cohortID, stageID int64, data ImportData, report ImportReport) (ImportSummary, error) {
	return s.applyStageImportInternal(ctx, cohortID, stageID, StageImportRequest{
		Kind: "baselines", Data: data, Report: report,
	}, false, true)
}

// ApplyStageImport 校验并原子写入阶段基础数据导入，保存撤销所需的变更记录和校验问题。
func (s *Store) ApplyStageImport(ctx context.Context, cohortID, stageID int64, req StageImportRequest) (ImportSummary, error) {
	return s.applyStageImportInternal(ctx, cohortID, stageID, req, true, false)
}

func (s *Store) applyStageImportInternal(ctx context.Context, cohortID, stageID int64, req StageImportRequest, recordChanges, allowDuplicate bool) (ImportSummary, error) {
	cohort, phase, err := s.resolveCohortPhaseScope(ctx, cohortID, stageID)
	if err != nil {
		return ImportSummary{}, err
	}
	if cohort.CurrentPhase == PhaseGraduated && !req.HistoricalBackfill {
		return ImportSummary{}, ErrCohortGraduated
	}
	activeRosterKey, err := s.ActiveRosterKey(ctx, cohort.ID, phase)
	if err != nil {
		return ImportSummary{}, err
	}
	rosterKey := strings.TrimSpace(req.RosterKey)
	if rosterKey == "" && !req.HistoricalBackfill && !req.UseExplicitRosterKey {
		rosterKey = activeRosterKey
	}
	isHistoricalTarget := req.HistoricalBackfill || cohort.CurrentPhase != phase || rosterKey != activeRosterKey

	resolvedStageID := EncodeStageID(cohort.ID, phase)
	reqCopy := req
	reqCopy.RosterKey = rosterKey
	preview, err := s.ValidateStageImport(ctx, cohort.ID, resolvedStageID, reqCopy)
	if err != nil {
		return ImportSummary{}, err
	}
	if preview.Blocking > 0 {
		return ImportSummary{}, fmt.Errorf("%w: %s", ErrImportBlocked, issueCodeSummary(preview.Issues))
	}

	runID, reused, err := s.beginImportRun(ctx, "cohort", resolvedStageID, req.Kind, req.Report, req.Mapping, preview, allowDuplicate)
	if err != nil {
		return ImportSummary{}, err
	}

	var statements []sqlite.Statement
	var changes []importChange
	switch req.Kind {
	case "classes":
		statements, changes, err = s.applyClassImport(ctx, cohort.ID, phase, rosterKey, reqCopy, runID)
	case "students":
		statements, changes, err = s.applyStudentImport(ctx, cohort.ID, phase, rosterKey, isHistoricalTarget, reqCopy, runID)
	case "teachers":
		statements, changes, err = s.applyTeacherImport(ctx, reqCopy, runID)
	case "assignments":
		statements, changes, err = s.applyAssignmentImport(ctx, cohort.ID, phase, rosterKey, reqCopy, runID)
	case "baselines":
		statements, changes, err = s.applyBaselineImport(ctx, cohort.ID, phase, rosterKey, reqCopy, runID)
	default:
		err = fmt.Errorf("未知的数据项 %q", req.Kind)
	}
	if err != nil {
		if !reused {
			_ = s.deleteImportRun(ctx, runID)
		}
		return ImportSummary{}, err
	}

	now := s.now().Format(time.RFC3339Nano)
	if recordChanges {
		statements = append(statements, s.importChangeStatements(runID, changes)...)
	}
	statements = append(statements, s.importIssueStatements(runID, preview.Issues)...)
	statements = append(statements, s.importSheetStatements(runID, req.Report)...)
	statements = append(statements,
		bumpRevisionStatement(fmt.Sprintf("cohort:%d:%s", cohort.ID, phase), now),
		auditLogStatement("import_stage", "cohort", cohort.ID, map[string]any{
			"phase": phase, "roster_key": rosterKey, "term": req.Term, "kind": req.Kind, "run": runID,
		}, now),
	)
	if _, err := s.db.Transaction(ctx, statements); err != nil {
		if !reused {
			_ = s.deleteImportRun(ctx, runID)
		}
		return ImportSummary{}, err
	}
	if err := s.SyncCohortWalkingGroupsForPeriod(ctx, cohort.ID, phase, rosterKey); err != nil {
		return ImportSummary{}, err
	}

	counts, err := s.StageCountsForPeriod(ctx, cohort.ID, cohort.EnrollmentYear+PhaseIndex(phase)-1, phase, rosterKey)
	if err != nil {
		return ImportSummary{}, err
	}
	summary := ImportSummary{
		Classes:        counts.Classes,
		Students:       counts.Students,
		Teachers:       counts.Teachers,
		TeachingGroups: counts.TeachingGroups,
		Assignments:    counts.Assignments,
		Baselines:      counts.Baselines,
		Inserted:       preview.New,
		Updated:        preview.Update,
		Skipped:        preview.Skip,
	}
	for _, issue := range preview.Issues {
		if issue.Severity == "warning" {
			summary.Warnings = append(summary.Warnings, issue.Code)
		}
	}
	return summary, nil
}

type tableIDAllocator struct {
	store *Store
	next  map[string]int64
}

func newTableIDAllocator(s *Store) *tableIDAllocator {
	return &tableIDAllocator{
		store: s,
		next:  map[string]int64{},
	}
}

// Next 为同一事务内的多表插入预分配不冲突的主键 ID。
func (a *tableIDAllocator) Next(ctx context.Context, table string) (int64, error) {
	if cur, ok := a.next[table]; ok {
		a.next[table] = cur + 1
		return cur, nil
	}
	rows, err := a.store.db.Query(ctx, fmt.Sprintf(`SELECT COALESCE(MAX(id), 0) FROM %s`, table))
	if err != nil {
		return 0, err
	}
	maxID := int64(0)
	if len(rows.Values) > 0 {
		maxID = intValue(rows.Values[0][0])
	}
	seqRows, err := a.store.db.Query(ctx, `SELECT COALESCE(MAX(seq), 0) FROM sqlite_sequence WHERE name = ?`, table)
	if err == nil && len(seqRows.Values) > 0 {
		if seq := intValue(seqRows.Values[0][0]); seq > maxID {
			maxID = seq
		}
	}
	id := maxID + 1
	a.next[table] = id + 1
	return id, nil
}

func (s *Store) ensurePhaseClassWithChange(
	ctx context.Context,
	cohortID int64,
	phase, rosterKey, rawName string,
	runID int64,
	sheet string,
	row int,
	pendingClasses map[string]int64,
	alloc *tableIDAllocator,
	statements *[]sqlite.Statement,
	changes *[]importChange,
) (int64, error) {
	cleanedRaw, isWalk := NormalizeRosterClassName(rawName)
	name := normalizeClassName(cleanedRaw)
	if name == "" {
		return 0, nil
	}
	matchKey := ClassNameMatchKey(name)
	if id, ok := pendingClasses[name]; ok {
		return id, nil
	}
	if matchKey != "" {
		if id, ok := pendingClasses[matchKey]; ok {
			pendingClasses[name] = id
			return id, nil
		}
	}
	existing, err := s.phaseClassIDMapForPeriod(ctx, cohortID, phase, rosterKey)
	if err != nil {
		return 0, err
	}
	if id := lookupClassID(existing, name); id > 0 {
		pendingClasses[name] = id
		if matchKey != "" {
			pendingClasses[matchKey] = id
		}
		return id, nil
	}
	id, err := alloc.Next(ctx, "classes")
	if err != nil {
		return 0, err
	}
	now := s.now().Format(time.RFC3339Nano)
	*statements = append(*statements, sqlite.Statement{
		SQL: `INSERT INTO classes(
			id, cohort_id, phase, roster_key, name, walking_hint, status, import_run_id, source_sheet, source_row, created_at)
			VALUES (?, ?, ?, ?, ?, ?, 'active', ?, ?, ?, ?)`,
		Args: []any{id, cohortID, phase, rosterKey, name, boolInt(isWalk), runID, sheet, row, now},
	})
	*changes = append(*changes, importChange{
		TableName: "classes",
		RowID:     id,
		Action:    "insert",
		Before:    map[string]any{"cohort_id": cohortID, "phase": phase, "roster_key": rosterKey, "name": name},
	})
	pendingClasses[name] = id
	if matchKey != "" {
		pendingClasses[matchKey] = id
	}
	return id, nil
}

func (s *Store) applyClassImport(ctx context.Context, cohortID int64, phase, rosterKey string, req StageImportRequest, runID int64) ([]sqlite.Statement, []importChange, error) {
	var statements []sqlite.Statement
	var changes []importChange
	pendingClasses := map[string]int64{}
	alloc := newTableIDAllocator(s)
	seen := map[string]bool{}
	for idx, raw := range req.Data.Classes {
		cleaned, _ := NormalizeRosterClassName(raw)
		name := normalizeClassName(cleaned)
		matchKey := ClassNameMatchKey(name)
		if name == "" || seen[matchKey] {
			continue
		}
		seen[matchKey] = true
		if _, err := s.ensurePhaseClassWithChange(ctx, cohortID, phase, rosterKey, name, runID, "", idx+2, pendingClasses, alloc, &statements, &changes); err != nil {
			return nil, nil, err
		}
	}
	return statements, changes, nil
}

func (s *Store) applyStudentImport(ctx context.Context, cohortID int64, phase, rosterKey string, isHistoricalTarget bool, req StageImportRequest, runID int64) ([]sqlite.Statement, []importChange, error) {
	var statements []sqlite.Statement
	var changes []importChange
	pendingClasses := map[string]int64{}
	alloc := newTableIDAllocator(s)
	now := s.now().Format(time.RFC3339Nano)

	type entryScoreSnap struct {
		score       float64
		importRunID int64
		sourceSheet string
		sourceRow   int
	}
	existingEntryScores := map[int64]map[string]entryScoreSnap{}
	esRows, err := s.db.Query(ctx, `SELECT es.student_id, es.subject, es.score, COALESCE(es.import_run_id, 0), es.source_sheet, es.source_row
		FROM student_entry_scores es
		JOIN students st ON st.id = es.student_id
		WHERE st.cohort_id = ?`, cohortID)
	if err != nil {
		return nil, nil, err
	}
	for _, r := range esRows.Values {
		sid := intValue(r[0])
		if existingEntryScores[sid] == nil {
			existingEntryScores[sid] = map[string]entryScoreSnap{}
		}
		existingEntryScores[sid][stringValue(r[1])] = entryScoreSnap{
			score:       floatValue(r[2]),
			importRunID: intValue(r[3]),
			sourceSheet: stringValue(r[4]),
			sourceRow:   int(intValue(r[5])),
		}
	}

	seen := map[string]bool{}
	matchedExistingIDs := map[int64]bool{}
	for idx, st := range req.Data.Students {
		sno := strings.TrimSpace(st.StudentNo)
		cand := strings.TrimSpace(st.CandidateCode)
		name := NormalizePersonName(st.Name)
		cname := normalizeClassName(st.ClassName)
		if name == "" || cname == "" {
			continue
		}
		var key string
		switch {
		case sno != "":
			key = "no:" + sno
		case cand != "":
			key = "cand:" + cand
		default:
			key = fmt.Sprintf("row:%d", idx)
		}
		if seen[key] {
			continue
		}
		seen[key] = true

		classID, err := s.ensurePhaseClassWithChange(ctx, cohortID, phase, rosterKey, cname, runID, st.SourceSheet, st.SourceRow, pendingClasses, alloc, &statements, &changes)
		if err != nil {
			return nil, nil, err
		}
		track := normalizeTrackValue(st.Track)
		if track == "" {
			track = trackFromElective(st.Elective)
		}
		note := strings.TrimSpace(st.Note)
		fl := "english"
		if st.Japanese || strings.Contains(note, "日语") {
			fl = "japanese"
		}
		status := normalizeStudentStatus(st.Status)

		existingID, _, matchErr := s.MatchStudent(ctx, cohortID, phase, sno, cand, name, cname)
		if sno == "" && cand == "" {
			if (matchErr == nil && existingID > 0 && matchedExistingIDs[existingID]) || errors.Is(matchErr, ErrAmbiguousStudentMatch) {
				existingID = 0
				matchErr = ErrNotFound
			}
		}

		var studentID int64
		if matchErr == nil && existingID > 0 {
			matchedExistingIDs[existingID] = true
			studentID = existingID
			prevRows, err := s.db.Query(ctx, `SELECT COALESCE(current_class_id, 0), current_track, elective_combo, status, note
				FROM students WHERE id = ?`, existingID)
			if err != nil {
				return nil, nil, err
			}
			var oldClassID int64
			var oldTrack, oldElective, oldStatus, oldNote string
			if len(prevRows.Values) > 0 {
				oldClassID = intValue(prevRows.Values[0][0])
				oldTrack = stringValue(prevRows.Values[0][1])
				oldElective = stringValue(prevRows.Values[0][2])
				oldStatus = stringValue(prevRows.Values[0][3])
				oldNote = stringValue(prevRows.Values[0][4])
			}
			if !isHistoricalTarget || oldClassID == 0 {
				changes = append(changes, importChange{
					TableName: "students",
					RowID:     existingID,
					Action:    "update",
					Before: map[string]any{
						"class_id": oldClassID, "track": oldTrack, "elective": oldElective, "status": oldStatus, "note": oldNote,
					},
				})
				statements = append(statements, sqlite.Statement{
					SQL: `UPDATE students SET
						candidate_code = CASE WHEN ? <> '' THEN ? ELSE candidate_code END,
						name = ?,
						gender = CASE WHEN ? <> '' THEN ? ELSE gender END,
						current_class_id = ?,
						current_track = CASE WHEN ? <> '' THEN ? ELSE current_track END,
						elective_combo = CASE WHEN ? <> '' THEN ? ELSE elective_combo END,
						foreign_lang = ?,
						status = ?,
						entry_total_score = COALESCE(?, entry_total_score),
						note = CASE WHEN ? <> '' THEN ? ELSE note END,
						previous_student_id = COALESCE(?, previous_student_id),
						import_run_id = ?,
						source_sheet = ?,
						source_row = ?,
						updated_at = ?
						WHERE id = ?`,
					Args: []any{
						cand, cand, name, st.Gender, st.Gender, classID, track, track,
						strings.TrimSpace(st.Elective), strings.TrimSpace(st.Elective), fl, status,
						optionalFloat(st.TotalScore), note, note, nullableID(idPtrVal(st.PreviousStudentID)),
						runID, st.SourceSheet, st.SourceRow, now, existingID,
					},
				})
			} else {
				// 历史阶段/分科前补录：保留当前在读分班与选科，只补全空缺的基本信息与入口总分。
				statements = append(statements, sqlite.Statement{
					SQL: `UPDATE students SET
						candidate_code = CASE WHEN candidate_code = '' AND ? <> '' THEN ? ELSE candidate_code END,
						gender = CASE WHEN gender = '' AND ? <> '' THEN ? ELSE gender END,
						entry_total_score = COALESCE(entry_total_score, ?),
						updated_at = ?
						WHERE id = ?`,
					Args: []any{cand, cand, st.Gender, st.Gender, optionalFloat(st.TotalScore), now, existingID},
				})
			}
			// 记录关键属性变动事件（仅当前在读分期更新时记录）。
			if !isHistoricalTarget && oldClassID != classID {
				statements = append(statements, sqlite.Statement{
					SQL: `INSERT INTO student_events(student_id, cohort_id, phase, event_type, from_value_json, to_value_json, note, occurred_at)
						VALUES (?, ?, ?, 'class_changed', ?, ?, '名单更新调班', ?)`,
					Args: []any{
						studentID, cohortID, phase, mustJSONString(map[string]any{"class_id": oldClassID}),
						mustJSONString(map[string]any{"class_id": classID, "class_name": cname}), now,
					},
				})
			}
			if !isHistoricalTarget && oldTrack != "" && track != "" && oldTrack != track {
				statements = append(statements, sqlite.Statement{
					SQL: `INSERT INTO student_events(student_id, cohort_id, phase, event_type, from_value_json, to_value_json, note, occurred_at)
						VALUES (?, ?, ?, 'track_changed', ?, ?, '选科类别变更', ?)`,
					Args: []any{
						studentID, cohortID, phase, mustJSONString(map[string]any{"track": oldTrack}),
						mustJSONString(map[string]any{"track": track}), now,
					},
				})
			}
			if !isHistoricalTarget && oldStatus != "" && oldStatus != status {
				evNote := "学籍状态变更"
				if note != "" {
					evNote = note
				}
				statements = append(statements, sqlite.Statement{
					SQL: `INSERT INTO student_events(student_id, cohort_id, phase, event_type, from_value_json, to_value_json, note, occurred_at)
						VALUES (?, ?, ?, 'status_changed', ?, ?, ?, ?)`,
					Args: []any{
						studentID, cohortID, phase, mustJSONString(map[string]any{"status": oldStatus}),
						mustJSONString(map[string]any{"status": status}), evNote, now,
					},
				})
			} else if isTransferOrStatusNote(note) && note != oldNote {
				evType := "status_changed"
				if strings.Contains(note, "转入") {
					evType = "enrolled"
				}
				statements = append(statements, sqlite.Statement{
					SQL: `INSERT INTO student_events(student_id, cohort_id, phase, event_type, from_value_json, to_value_json, note, occurred_at)
						VALUES (?, ?, ?, ?, '{}', ?, ?, ?)`,
					Args: []any{
						studentID, cohortID, phase, evType,
						mustJSONString(map[string]any{"class_id": classID, "class_name": cname, "status": status}),
						note, now,
					},
				})
			}
		} else if errors.Is(matchErr, ErrNotFound) {
			studentID, err = alloc.Next(ctx, "students")
			if err != nil {
				return nil, nil, err
			}
			var initialCurrentClass any = classID
			if isHistoricalTarget {
				initialCurrentClass = nil
			}
			statements = append(statements, sqlite.Statement{
				SQL: `INSERT INTO students(
					id, cohort_id, student_no, candidate_code, name, gender, current_class_id,
					current_track, elective_combo, foreign_lang, status, entry_total_score, note, previous_student_id,
					import_run_id, source_sheet, source_row, created_at, updated_at)
					VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				Args: []any{
					studentID, cohortID, sno, cand, name, strings.TrimSpace(st.Gender), initialCurrentClass,
					track, strings.TrimSpace(st.Elective), fl, status, optionalFloat(st.TotalScore),
					note, nullableID(idPtrVal(st.PreviousStudentID)), runID, st.SourceSheet, st.SourceRow, now, now,
				},
			})
			changes = append(changes, importChange{
				TableName: "students",
				RowID:     studentID,
				Action:    "insert",
				Before:    map[string]any{"student_no": sno, "name": name},
			})
			enrollNote := "名册建档入籍"
			if isTransferOrStatusNote(note) && strings.Contains(note, "转入") {
				enrollNote = note
			}
			statements = append(statements, sqlite.Statement{
				SQL: `INSERT INTO student_events(student_id, cohort_id, phase, event_type, from_value_json, to_value_json, note, occurred_at)
					VALUES (?, ?, ?, 'enrolled', '{}', ?, ?, ?)`,
				Args: []any{
					studentID, cohortID, phase, mustJSONString(map[string]any{"class_id": classID, "class_name": cname, "track": track}), enrollNote, now,
				},
			})
			if isTransferOrStatusNote(note) && !strings.Contains(note, "转入") {
				statements = append(statements, sqlite.Statement{
					SQL: `INSERT INTO student_events(student_id, cohort_id, phase, event_type, from_value_json, to_value_json, note, occurred_at)
						VALUES (?, ?, ?, 'status_changed', '{}', ?, ?, ?)`,
					Args: []any{
						studentID, cohortID, phase, mustJSONString(map[string]any{"status": status}), note, now,
					},
				})
			}
		} else if matchErr != nil {
			return nil, nil, matchErr
		}

		// 始终写入该阶段与分期的 student_period_memberships 快照，保障历史阶段与分科前后基数完整保留。
		if studentID > 0 && classID > 0 {
			statements = append(statements, sqlite.Statement{
				SQL: `INSERT INTO student_period_memberships(
					cohort_id, phase, roster_key, student_id, class_id, track, elective_combo, foreign_lang, status, import_run_id, updated_at)
					VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
					ON CONFLICT(cohort_id, phase, roster_key, student_id) DO UPDATE SET
						class_id = excluded.class_id,
						track = CASE WHEN excluded.track <> '' THEN excluded.track ELSE student_period_memberships.track END,
						elective_combo = CASE WHEN excluded.elective_combo <> '' THEN excluded.elective_combo ELSE student_period_memberships.elective_combo END,
						foreign_lang = excluded.foreign_lang,
						status = excluded.status,
						import_run_id = excluded.import_run_id,
						updated_at = excluded.updated_at`,
				Args: []any{cohortID, phase, rosterKey, studentID, classID, track, strings.TrimSpace(st.Elective), fl, status, runID, now},
			})
			changes = append(changes, importChange{
				TableName: "student_period_memberships",
				RowID:     studentID,
				Action:    "insert",
				Before: map[string]any{
					"cohort_id": cohortID, "phase": phase, "roster_key": rosterKey, "student_id": studentID,
				},
			})
		}

		// 若名单中随附了单科入学/中考基数成绩，同步落入 student_entry_scores。
		if studentID > 0 && len(st.Scores) > 0 {
			prevScores := existingEntryScores[studentID]
			for subj, sc := range st.Scores {
				if math.IsNaN(sc) || math.IsInf(sc, 0) || sc < 0 {
					continue
				}
				statements = append(statements, sqlite.Statement{
					SQL: `INSERT INTO student_entry_scores(
						student_id, subject, score, import_run_id, source_sheet, source_row)
						VALUES (?, ?, ?, ?, ?, ?)
						ON CONFLICT(student_id, subject) DO UPDATE SET
							score = excluded.score, import_run_id = excluded.import_run_id,
							source_sheet = excluded.source_sheet, source_row = excluded.source_row`,
					Args: []any{studentID, subj, sc, runID, st.SourceSheet, st.SourceRow},
				})
				if prev, existed := prevScores[subj]; existed {
					changes = append(changes, importChange{
						TableName: "student_entry_scores",
						RowID:     studentID,
						Action:    "update",
						Before: map[string]any{
							"student_id":    studentID,
							"subject":       subj,
							"score":         prev.score,
							"import_run_id": prev.importRunID,
							"source_sheet":  prev.sourceSheet,
							"source_row":    prev.sourceRow,
						},
					})
				} else {
					changes = append(changes, importChange{
						TableName: "student_entry_scores",
						RowID:     studentID,
						Action:    "insert",
						Before:    map[string]any{"student_id": studentID, "subject": subj},
					})
				}
			}
		}
	}
	return statements, changes, nil
}

func (s *Store) applyTeacherImport(ctx context.Context, req StageImportRequest, runID int64) ([]sqlite.Statement, []importChange, error) {
	var statements []sqlite.Statement
	var changes []importChange
	pendingTeachers := map[string]int64{}
	alloc := newTableIDAllocator(s)
	for _, t := range req.Data.TeacherList {
		if _, err := s.ensureTeacherWithAliases(ctx, t.TeacherNo, t.Name, t.Subject, t.Aliases, t.Note, runID, t.SourceSheet, t.SourceRow, pendingTeachers, alloc, &statements, &changes); err != nil {
			return nil, nil, err
		}
	}
	return statements, changes, nil
}

func (s *Store) ensureTeacherWithChange(
	ctx context.Context,
	teacherNo, name, subject, note string,
	runID int64,
	sheet string,
	row int,
	pendingTeachers map[string]int64,
	alloc *tableIDAllocator,
	statements *[]sqlite.Statement,
	changes *[]importChange,
) (int64, error) {
	return s.ensureTeacherWithAliases(ctx, teacherNo, name, subject, nil, note, runID, sheet, row, pendingTeachers, alloc, statements, changes)
}

func (s *Store) ensureTeacherWithAliases(
	ctx context.Context,
	teacherNo, name, subject string,
	aliases []string,
	note string,
	runID int64,
	sheet string,
	row int,
	pendingTeachers map[string]int64,
	alloc *tableIDAllocator,
	statements *[]sqlite.Statement,
	changes *[]importChange,
) (int64, error) {
	teacherNo = strings.TrimSpace(teacherNo)
	name = NormalizeTeacherName(name)
	subject = strings.TrimSpace(subject)
	aliases = cleanAliases(aliases)
	if name == "" {
		return 0, fmt.Errorf("教师姓名不能为空")
	}
	teacherKey := teacherNo
	if teacherKey == "" {
		teacherKey = name + "\x00" + subject
	}
	if tid, ok := pendingTeachers[teacherKey]; ok {
		return tid, nil
	}
	now := s.now().Format(time.RFC3339Nano)
	tid := s.lookupTeacherID(ctx, teacherNo, name, subject)
	if tid > 0 {
		prevRows, err := s.db.Query(ctx, `SELECT primary_subject, aliases_json FROM teachers WHERE id = ?`, tid)
		if err != nil {
			return 0, err
		}
		if len(prevRows.Values) > 0 {
			oldSubj := stringValue(prevRows.Values[0][0])
			oldAliasesJSON := stringValue(prevRows.Values[0][1])
			newSubj := oldSubj
			if newSubj == "" && subject != "" {
				newSubj = subject
			}
			merged := mergeAliases(parseAliasesJSON(oldAliasesJSON), aliases)
			newAliasesJSON := encodeAliasesJSON(merged)
			if newSubj != oldSubj || newAliasesJSON != oldAliasesJSON {
				*changes = append(*changes, importChange{
					TableName: "teachers", RowID: tid, Action: "update",
					Before: map[string]any{"primary_subject": oldSubj, "aliases_json": oldAliasesJSON},
				})
				*statements = append(*statements, sqlite.Statement{
					SQL: `UPDATE teachers SET
						primary_subject = ?,
						aliases_json = ?,
						updated_at = ? WHERE id = ?`,
					Args: []any{newSubj, newAliasesJSON, now, tid},
				})
			}
		}
		pendingTeachers[teacherKey] = tid
		return tid, nil
	}
	tid, err := alloc.Next(ctx, "teachers")
	if err != nil {
		return 0, err
	}
	*statements = append(*statements, sqlite.Statement{
		SQL: `INSERT INTO teachers(
			id, teacher_no, name, primary_subject, aliases_json, status, note, import_run_id, source_sheet, source_row, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, 'active', ?, ?, ?, ?, ?, ?)`,
		Args: []any{tid, teacherNo, name, subject, encodeAliasesJSON(aliases), strings.TrimSpace(note), runID, sheet, row, now, now},
	})
	*changes = append(*changes, importChange{
		TableName: "teachers", RowID: tid, Action: "insert",
		Before: map[string]any{"name": name, "teacher_no": teacherNo, "primary_subject": subject},
	})
	pendingTeachers[teacherKey] = tid
	return tid, nil
}

func (s *Store) applyAssignmentImport(ctx context.Context, cohortID int64, phase, rosterKey string, req StageImportRequest, runID int64) ([]sqlite.Statement, []importChange, error) {
	var statements []sqlite.Statement
	var changes []importChange
	pendingClasses := map[string]int64{}
	pendingTeachers := map[string]int64{}
	pendingGroups := map[string]int64{}
	pendingAssignments := map[string]bool{}
	replacedGroups := map[string]bool{}
	alloc := newTableIDAllocator(s)
	now := s.now().Format(time.RFC3339Nano)
	term := strings.TrimSpace(req.Term)
	seen := map[string]bool{}
	for _, a := range req.Data.Assignments {
		cleanedClass, _ := NormalizeRosterClassName(a.ClassName)
		cname := normalizeClassName(cleanedClass)
		tname := NormalizeTeacherName(a.TeacherName)
		if cname == "" || a.Subject == "" || tname == "" {
			continue
		}
		key := a.Subject + "\x00" + ClassNameMatchKey(cname) + "\x00" + tname
		if seen[key] {
			continue
		}
		seen[key] = true

		classID, err := s.ensurePhaseClassWithChange(ctx, cohortID, phase, rosterKey, a.ClassName, runID, a.SourceSheet, a.SourceRow, pendingClasses, alloc, &statements, &changes)
		if err != nil {
			return nil, nil, err
		}
		teacherID, err := s.ensureTeacherWithChange(ctx, a.TeacherNo, tname, a.Subject, "", runID, a.SourceSheet, a.SourceRow, pendingTeachers, alloc, &statements, &changes)
		if err != nil {
			return nil, nil, err
		}

		// 查找或创建对应的学科教学班。
		tgKey := fmt.Sprintf("%s\x00%d", a.Subject, classID)
		tgID, ok := pendingGroups[tgKey]
		if !ok {
			tgRows, err := s.db.Query(ctx, `SELECT id FROM teaching_groups
				WHERE cohort_id = ? AND phase = ? AND roster_key = ? AND subject = ? AND (admin_class_id = ? OR name = ?) LIMIT 1`,
				cohortID, phase, rosterKey, a.Subject, classID, cname)
			if err != nil {
				return nil, nil, err
			}
			if len(tgRows.Values) > 0 {
				tgID = intValue(tgRows.Values[0][0])
			} else {
				tgID, err = alloc.Next(ctx, "teaching_groups")
				if err != nil {
					return nil, nil, err
				}
				statements = append(statements, sqlite.Statement{
					SQL: `INSERT INTO teaching_groups(
						id, cohort_id, phase, roster_key, subject, name, kind, admin_class_id, status, import_run_id, source_sheet, source_row, created_at)
						VALUES (?, ?, ?, ?, ?, ?, 'admin', ?, 'active', ?, ?, ?, ?)`,
					Args: []any{tgID, cohortID, phase, rosterKey, a.Subject, cname, classID, runID, a.SourceSheet, a.SourceRow, now},
				})
				changes = append(changes, importChange{
					TableName: "teaching_groups", RowID: tgID, Action: "insert",
					Before: map[string]any{"cohort_id": cohortID, "phase": phase, "roster_key": rosterKey, "subject": a.Subject, "name": cname},
				})
			}
			pendingGroups[tgKey] = tgID
		}

		role := a.Role
		if role == "" {
			role = "primary"
		}
		assignKey := fmt.Sprintf("%d\x00%d\x00%s\x00%s", teacherID, tgID, term, role)
		if pendingAssignments[assignKey] {
			continue
		}
		// 替换模式（或同教学班同学期更新 primary 任课）：先结束原活跃的不同老师，再写入新老师。
		groupRoleKey := fmt.Sprintf("%d\x00%s\x00%s", tgID, term, role)
		if req.ReplaceExistingAssignments && role == "primary" && !replacedGroups[groupRoleKey] {
			replacedGroups[groupRoleKey] = true
			oldRows, err := s.db.Query(ctx, `SELECT id, teacher_id, status, ended_at, end_reason
				FROM teaching_assignments
				WHERE teaching_group_id = ? AND term = ? AND role = ? AND status = 'active'`, tgID, term, role)
			if err != nil {
				return nil, nil, err
			}
			for _, r := range oldRows.Values {
				oldID := intValue(r[0])
				oldTID := intValue(r[1])
				if oldTID == teacherID {
					continue
				}
				changes = append(changes, importChange{
					TableName: "teaching_assignments", RowID: oldID, Action: "update",
					Before: map[string]any{
						"status":     stringValue(r[2]),
						"ended_at":   r[3],
						"end_reason": stringValue(r[4]),
					},
				})
				statements = append(statements, sqlite.Statement{
					SQL:  `UPDATE teaching_assignments SET status = 'ended', ended_at = ?, end_reason = 'replaced' WHERE id = ?`,
					Args: []any{now, oldID},
				})
			}
		}
		exAssign, err := s.db.Query(ctx, `SELECT id FROM teaching_assignments
			WHERE teacher_id = ? AND teaching_group_id = ? AND term = ? AND role = ? AND status = 'active'`,
			teacherID, tgID, term, role)
		if err != nil {
			return nil, nil, err
		}
		if len(exAssign.Values) == 0 {
			taID, err := alloc.Next(ctx, "teaching_assignments")
			if err != nil {
				return nil, nil, err
			}
			statements = append(statements, sqlite.Statement{
				SQL: `INSERT INTO teaching_assignments(
					id, teacher_id, cohort_id, phase, term, teaching_group_id, role, status, started_at,
					import_run_id, source_sheet, source_row)
					VALUES (?, ?, ?, ?, ?, ?, ?, 'active', ?, ?, ?, ?)`,
				Args: []any{taID, teacherID, cohortID, phase, term, tgID, role, now, runID, a.SourceSheet, a.SourceRow},
			})
			changes = append(changes, importChange{
				TableName: "teaching_assignments", RowID: taID, Action: "insert",
				Before: map[string]any{"teacher_id": teacherID, "teaching_group_id": tgID, "term": term},
			})
		}
		pendingAssignments[assignKey] = true
	}

	// 同步写入班主任任期（若宽表包含「班主任」列）。
	if len(req.Data.HeadTeachers) > 0 {
		// 统计本次导入中按姓名唯一命中的教师 ID，避免跨班任课班主任产生重复教师记录。
		pendingIDsByName := map[string]map[int64]bool{}
		for key, tid := range pendingTeachers {
			if idx := strings.IndexByte(key, 0); idx > 0 {
				n := key[:idx]
				if pendingIDsByName[n] == nil {
					pendingIDsByName[n] = map[int64]bool{}
				}
				pendingIDsByName[n][tid] = true
			}
		}
		seenHeadClass := map[int64]bool{}
		for _, ht := range req.Data.HeadTeachers {
			cleanedClass, _ := NormalizeRosterClassName(ht.ClassName)
			cname := normalizeClassName(cleanedClass)
			tname := NormalizeTeacherName(ht.TeacherName)
			if cname == "" || tname == "" {
				continue
			}
			classID, err := s.ensurePhaseClassWithChange(ctx, cohortID, phase, rosterKey, ht.ClassName, runID, ht.SourceSheet, ht.SourceRow, pendingClasses, alloc, &statements, &changes)
			if err != nil {
				return nil, nil, err
			}
			if seenHeadClass[classID] {
				continue
			}
			seenHeadClass[classID] = true

			var teacherID int64
			subj := strings.TrimSpace(ht.SubjectHint)
			if subj == "" {
				if ids := pendingIDsByName[tname]; len(ids) == 1 {
					for id := range ids {
						teacherID = id
					}
				}
			}
			if teacherID == 0 {
				var aliases []string
				if strings.TrimSpace(ht.Alias) != "" {
					aliases = []string{strings.TrimSpace(ht.Alias)}
				}
				teacherID, err = s.ensureTeacherWithAliases(ctx, "", tname, subj, aliases, "", runID, ht.SourceSheet, ht.SourceRow, pendingTeachers, alloc, &statements, &changes)
				if err != nil {
					return nil, nil, err
				}
			}

			htRows, err := s.db.Query(ctx, `SELECT id, teacher_id, status, ended_at, end_reason
				FROM class_head_teachers WHERE class_id = ? AND term = ? AND status = 'active' LIMIT 1`, classID, term)
			if err != nil {
				return nil, nil, err
			}
			alreadySame := false
			if len(htRows.Values) > 0 {
				prevID := intValue(htRows.Values[0][0])
				prevTID := intValue(htRows.Values[0][1])
				if prevTID == teacherID {
					alreadySame = true
				} else {
					changes = append(changes, importChange{
						TableName: "class_head_teachers", RowID: prevID, Action: "update",
						Before: map[string]any{
							"status":     stringValue(htRows.Values[0][2]),
							"ended_at":   htRows.Values[0][3],
							"end_reason": stringValue(htRows.Values[0][4]),
						},
					})
					statements = append(statements, sqlite.Statement{
						SQL:  `UPDATE class_head_teachers SET status = 'ended', ended_at = ?, end_reason = 'replaced' WHERE id = ?`,
						Args: []any{now, prevID},
					})
				}
			}
			if !alreadySame {
				htID, err := alloc.Next(ctx, "class_head_teachers")
				if err != nil {
					return nil, nil, err
				}
				statements = append(statements, sqlite.Statement{
					SQL: `INSERT INTO class_head_teachers(id, class_id, teacher_id, cohort_id, phase, term, status, started_at)
						VALUES (?, ?, ?, ?, ?, ?, 'active', ?)`,
					Args: []any{htID, classID, teacherID, cohortID, phase, term, now},
				})
				changes = append(changes, importChange{
					TableName: "class_head_teachers", RowID: htID, Action: "insert",
					Before: map[string]any{"class_id": classID, "teacher_id": teacherID, "term": term},
				})
			}
		}
	}
	return statements, changes, nil
}

func (s *Store) applyBaselineImport(ctx context.Context, cohortID int64, phase, rosterKey string, req StageImportRequest, runID int64) ([]sqlite.Statement, []importChange, error) {
	var statements []sqlite.Statement
	var changes []importChange
	alloc := newTableIDAllocator(s)
	classes, err := s.phaseClassIDMapForPeriod(ctx, cohortID, phase, rosterKey)
	if err != nil {
		return nil, nil, err
	}
	seen := map[string]bool{}
	for _, b := range req.Data.ClassBaselines {
		cname := normalizeClassName(b.ClassName)
		cid := lookupClassID(classes, cname)
		if cid == 0 {
			continue
		}
		key := fmt.Sprintf("%d\x00%s", cid, b.Subject)
		if seen[key] {
			continue
		}
		seen[key] = true

		exRows, err := s.db.Query(ctx, `SELECT id, average, ratio FROM cohort_baseline_overrides
			WHERE cohort_id = ? AND phase = ? AND roster_key = ? AND scope_type = 'class' AND scope_id = ? AND subject = ?`,
			cohortID, phase, rosterKey, cid, b.Subject)
		if err != nil {
			return nil, nil, err
		}
		if len(exRows.Values) > 0 {
			ovID := intValue(exRows.Values[0][0])
			oldRatio, _ := nullableFloat(exRows.Values[0][2])
			changes = append(changes, importChange{
				TableName: "cohort_baseline_overrides", RowID: ovID, Action: "update",
				Before: map[string]any{"average": floatValue(exRows.Values[0][1]), "ratio": oldRatio},
			})
			statements = append(statements, sqlite.Statement{
				SQL: `UPDATE cohort_baseline_overrides
					SET average = ?, ratio = ?, import_run_id = ?, source_sheet = ?, source_row = ?
					WHERE id = ?`,
				Args: []any{b.Average, optionalFloat(b.Ratio), runID, b.SourceSheet, b.SourceRow, ovID},
			})
		} else {
			ovID, err := alloc.Next(ctx, "cohort_baseline_overrides")
			if err != nil {
				return nil, nil, err
			}
			statements = append(statements, sqlite.Statement{
				SQL: `INSERT INTO cohort_baseline_overrides(
					id, cohort_id, phase, roster_key, scope_type, scope_id, subject, average, ratio, import_run_id, source_sheet, source_row)
					VALUES (?, ?, ?, ?, 'class', ?, ?, ?, ?, ?, ?, ?)`,
				Args: []any{ovID, cohortID, phase, rosterKey, cid, b.Subject, b.Average, optionalFloat(b.Ratio), runID, b.SourceSheet, b.SourceRow},
			})
			changes = append(changes, importChange{
				TableName: "cohort_baseline_overrides", RowID: ovID, Action: "insert",
				Before: map[string]any{"cohort_id": cohortID, "phase": phase, "roster_key": rosterKey, "scope_id": cid, "subject": b.Subject},
			})
		}
	}
	for subj, avg := range req.Data.GradeBaselines {
		exRows, err := s.db.Query(ctx, `SELECT id, average, ratio FROM cohort_baseline_overrides
			WHERE cohort_id = ? AND phase = ? AND roster_key = ? AND scope_type = 'grade' AND scope_id = 0 AND subject = ?`, cohortID, phase, rosterKey, subj)
		if err != nil {
			return nil, nil, err
		}
		if len(exRows.Values) > 0 {
			ovID := intValue(exRows.Values[0][0])
			changes = append(changes, importChange{
				TableName: "cohort_baseline_overrides", RowID: ovID, Action: "update",
				Before: map[string]any{"average": floatValue(exRows.Values[0][1]), "ratio": nil},
			})
			statements = append(statements, sqlite.Statement{
				SQL:  `UPDATE cohort_baseline_overrides SET average = ?, import_run_id = ? WHERE id = ?`,
				Args: []any{avg, runID, ovID},
			})
		} else {
			ovID, err := alloc.Next(ctx, "cohort_baseline_overrides")
			if err != nil {
				return nil, nil, err
			}
			statements = append(statements, sqlite.Statement{
				SQL: `INSERT INTO cohort_baseline_overrides(
					id, cohort_id, phase, roster_key, scope_type, scope_id, subject, average, import_run_id)
					VALUES (?, ?, ?, ?, 'grade', 0, ?, ?, ?)`,
				Args: []any{ovID, cohortID, phase, rosterKey, subj, avg, runID},
			})
			changes = append(changes, importChange{
				TableName: "cohort_baseline_overrides", RowID: ovID, Action: "insert",
				Before: map[string]any{"cohort_id": cohortID, "scope_type": "grade", "subject": subj},
			})
		}
	}
	return statements, changes, nil
}

func idPtrVal(ptr *int64) int64 {
	if ptr == nil {
		return 0
	}
	return *ptr
}
