package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/plugins/sqlite"
)

// ErrAmbiguousStudentMatch 表示仅按姓名和班级匹配到多名同名同班学生，需要人工确认。
var ErrAmbiguousStudentMatch = errors.New("姓名与班级存在重名，无法唯一匹配")

// ListStudents 按条件分页查询学生名单与当前所在班级、走班归属。
func (s *Store) ListStudents(ctx context.Context, filter StudentFilter) ([]DataStudent, int, error) {
	if filter.PageSize <= 0 {
		filter.PageSize = 200
	}
	if filter.Page < 0 {
		filter.Page = 0
	}
	var cohortID int64
	var phase string
	if filter.StageID > 0 {
		cohort, ph, err := s.resolveCohortPhaseScope(ctx, filter.CohortID, filter.StageID)
		if err != nil {
			return nil, 0, err
		}
		cohortID = cohort.ID
		phase = ph
	} else if filter.CohortID > 0 {
		cohort, err := s.GetCohort(ctx, filter.CohortID)
		if err != nil {
			return nil, 0, err
		}
		cohortID = cohort.ID
		phase = filter.Phase
		if phase == "" {
			phase = cohort.CurrentPhase
			if phase == PhaseGraduated {
				phase = PhaseG3
			}
		}
	} else {
		return nil, 0, fmt.Errorf("查询学生需要指定年级或阶段")
	}

	where := []string{"st.cohort_id = ?"}
	args := []any{cohortID}
	if filter.ClassID != 0 {
		where = append(where, `(st.current_class_id = ? OR EXISTS (
			SELECT 1 FROM exam_participants ep
			JOIN exam_cohorts ec ON ec.id = ep.exam_cohort_id
			WHERE ep.student_id = st.id AND ec.cohort_id = st.cohort_id AND ec.phase_at_exam = ? AND ep.class_id = ?))`)
		args = append(args, filter.ClassID, phase, filter.ClassID)
	}
	if filter.Track != "" {
		where = append(where, "st.current_track = ?")
		args = append(args, filter.Track)
	}
	if filter.Status != "" {
		where = append(where, "st.status = ?")
		args = append(args, filter.Status)
	}
	if text := strings.TrimSpace(filter.Query); text != "" {
		where = append(where, "(st.student_no LIKE ? OR st.candidate_code LIKE ? OR st.name LIKE ?)")
		like := "%" + text + "%"
		args = append(args, like, like, like)
	}

	condition := strings.Join(where, " AND ")
	total, err := s.countQuery(ctx, `SELECT COUNT(*) FROM students st WHERE `+condition, args...)
	if err != nil {
		return nil, 0, err
	}

	queryArgs := append(append([]any{}, args...), filter.PageSize, filter.Page*filter.PageSize)
	rows, err := s.db.Query(ctx, `SELECT st.id, st.student_no, st.candidate_code, st.name, st.gender,
		st.cohort_id, COALESCE(st.current_class_id, 0), COALESCE(c.name, ''),
		st.current_track, st.elective_combo, st.foreign_lang, st.status,
		st.entry_total_score, st.previous_student_id,
		COALESCE(st.import_run_id, 0), st.source_sheet, st.source_row, st.note
		FROM students st
		LEFT JOIN classes c ON c.id = st.current_class_id
		WHERE `+condition+` ORDER BY st.student_no, st.id LIMIT ? OFFSET ?`, queryArgs...)
	if err != nil {
		return nil, 0, err
	}

	stageID := EncodeStageID(cohortID, phase)
	students := make([]DataStudent, 0, len(rows.Values))
	for _, row := range rows.Values {
		ds := dataStudentFromRow(row, stageID)
		students = append(students, ds)
	}
	if err := s.attachStudentTeachingGroups(ctx, cohortID, phase, students); err != nil {
		return nil, 0, err
	}
	if err := s.attachStudentEntryScores(ctx, students); err != nil {
		return nil, 0, err
	}
	return students, total, nil
}

// GetStudent 读取单名学生的详细档案及当前教学班归属。
func (s *Store) GetStudent(ctx context.Context, stageID, studentID int64) (DataStudent, error) {
	rows, err := s.db.Query(ctx, `SELECT st.id, st.student_no, st.candidate_code, st.name, st.gender,
		st.cohort_id, COALESCE(st.current_class_id, 0), COALESCE(c.name, ''),
		st.current_track, st.elective_combo, st.foreign_lang, st.status,
		st.entry_total_score, st.previous_student_id,
		COALESCE(st.import_run_id, 0), st.source_sheet, st.source_row, st.note
		FROM students st
		LEFT JOIN classes c ON c.id = st.current_class_id
		WHERE st.id = ?`, studentID)
	if err != nil {
		return DataStudent{}, err
	}
	if len(rows.Values) == 0 {
		return DataStudent{}, ErrNotFound
	}
	ds := dataStudentFromRow(rows.Values[0], stageID)
	phase := PhaseG1
	if _, ph, ok := DecodeStageID(stageID); ok {
		phase = ph
	} else if cohort, err := s.GetCohort(ctx, ds.CohortID); err == nil {
		phase = cohort.CurrentPhase
		if phase == PhaseGraduated {
			phase = PhaseG3
		}
		ds.StageID = EncodeStageID(ds.CohortID, phase)
	}
	slice := []DataStudent{ds}
	if err := s.attachStudentTeachingGroups(ctx, ds.CohortID, phase, slice); err != nil {
		return DataStudent{}, err
	}
	if err := s.attachStudentEntryScores(ctx, slice); err != nil {
		return DataStudent{}, err
	}
	return slice[0], nil
}

func dataStudentFromRow(row []any, stageID int64) DataStudent {
	total, _ := nullableFloat(row[12])
	var prevID *int64
	if pv, ok := nullableInt64(row[13]); ok {
		prevID = &pv
	}
	foreignLang := stringValue(row[10])
	if foreignLang == "" {
		foreignLang = "english"
	}
	note := ""
	if len(row) > 17 {
		note = stringValue(row[17])
	}
	return DataStudent{
		ID:                intValue(row[0]),
		StudentNo:         stringValue(row[1]),
		CandidateCode:     stringValue(row[2]),
		Name:              stringValue(row[3]),
		Gender:            stringValue(row[4]),
		CohortID:          intValue(row[5]),
		StageID:           stageID,
		ClassID:           intValue(row[6]),
		ClassName:         stringValue(row[7]),
		Track:             stringValue(row[8]),
		Elective:          stringValue(row[9]),
		ForeignLang:       foreignLang,
		Status:            stringValue(row[11]),
		Japanese:          foreignLang == "japanese",
		TotalScore:        total,
		Note:              note,
		PreviousStudentID: prevID,
		ImportRunID:       intValue(row[14]),
		SourceSheet:       stringValue(row[15]),
		SourceRow:         int(intValue(row[16])),
	}
}

func (s *Store) attachStudentEntryScores(ctx context.Context, students []DataStudent) error {
	if len(students) == 0 {
		return nil
	}
	ids := make([]any, len(students))
	indexByID := make(map[int64]int, len(students))
	for i, st := range students {
		ids[i] = st.ID
		indexByID[st.ID] = i
	}
	rows, err := s.db.Query(ctx, `SELECT student_id, subject, score FROM student_entry_scores
		WHERE student_id IN (`+placeholders(len(ids))+`)`, ids...)
	if err != nil {
		return err
	}
	for _, r := range rows.Values {
		sid := intValue(r[0])
		idx, ok := indexByID[sid]
		if !ok {
			continue
		}
		if students[idx].EntryScores == nil {
			students[idx].EntryScores = map[string]float64{}
		}
		students[idx].EntryScores[stringValue(r[1])] = floatValue(r[2])
	}
	return nil
}

func (s *Store) attachStudentTeachingGroups(ctx context.Context, cohortID int64, phase string, students []DataStudent) error {
	if len(students) == 0 || !ValidSchoolPhase(phase) {
		return nil
	}
	// 查询本阶段行政教学班（按 admin_class_id 索引）和学生显式走班记录。
	adminRows, err := s.db.Query(ctx, `SELECT COALESCE(admin_class_id, 0), subject, name
		FROM teaching_groups WHERE cohort_id = ? AND phase = ? AND kind = 'admin' AND admin_class_id IS NOT NULL`,
		cohortID, phase)
	if err != nil {
		return err
	}
	adminByClass := map[int64]map[string]string{}
	for _, row := range adminRows.Values {
		cid := intValue(row[0])
		if adminByClass[cid] == nil {
			adminByClass[cid] = map[string]string{}
		}
		adminByClass[cid][stringValue(row[1])] = stringValue(row[2])
	}

	ids := make([]any, len(students))
	indexByID := make(map[int64]int, len(students))
	for i, st := range students {
		ids[i] = st.ID
		indexByID[st.ID] = i
	}
	walkRows, err := s.db.Query(ctx, `SELECT tgs.student_id, g.subject, g.name
		FROM teaching_group_students tgs
		JOIN teaching_groups g ON g.id = tgs.teaching_group_id
		WHERE tgs.cohort_id = ? AND tgs.phase = ? AND tgs.ended_at IS NULL
		AND tgs.student_id IN (`+placeholders(len(ids))+`)`,
		append([]any{cohortID, phase}, ids...)...)
	if err != nil {
		return err
	}
	walkingByStudent := map[int64]map[string]string{}
	for _, row := range walkRows.Values {
		sid := intValue(row[0])
		if walkingByStudent[sid] == nil {
			walkingByStudent[sid] = map[string]string{}
		}
		walkingByStudent[sid][stringValue(row[1])] = stringValue(row[2])
	}

	for i := range students {
		merged := map[string]string{}
		if adminMap := adminByClass[students[i].ClassID]; adminMap != nil {
			for subj, name := range adminMap {
				merged[subj] = name
			}
		}
		if walkMap := walkingByStudent[students[i].ID]; walkMap != nil {
			students[i].Walking = len(walkMap) > 0
			for subj, name := range walkMap {
				merged[subj] = name
			}
		}
		if len(merged) == 0 {
			continue
		}
		subjects := make([]string, 0, len(merged))
		for subj := range merged {
			subjects = append(subjects, subj)
		}
		sort.Strings(subjects)
		groups := make([]string, 0, len(subjects))
		for _, subj := range subjects {
			groups = append(groups, subj+":"+merged[subj])
		}
		students[i].TeachingGroups = groups
	}
	return nil
}

// MatchStudent 按 student_no > candidate_code > name+class_name 优先级在指定年级中唯一匹配学生。
func (s *Store) MatchStudent(ctx context.Context, cohortID int64, phase, studentNo, candidateCode, name, className string) (int64, string, error) {
	studentNo = strings.TrimSpace(studentNo)
	candidateCode = strings.TrimSpace(candidateCode)
	name = NormalizePersonName(name)
	normClass := normalizeClassName(className)

	if studentNo != "" {
		rows, err := s.db.Query(ctx, `SELECT id FROM students WHERE cohort_id = ? AND student_no = ? LIMIT 1`,
			cohortID, studentNo)
		if err != nil {
			return 0, "", err
		}
		if len(rows.Values) > 0 {
			return intValue(rows.Values[0][0]), "student_no", nil
		}
	}
	if candidateCode != "" {
		rows, err := s.db.Query(ctx, `SELECT id FROM students WHERE cohort_id = ? AND candidate_code = ?`,
			cohortID, candidateCode)
		if err != nil {
			return 0, "", err
		}
		if len(rows.Values) == 1 {
			return intValue(rows.Values[0][0]), "candidate_code", nil
		}
		if len(rows.Values) > 1 {
			return 0, "", fmt.Errorf("%w: 考生号 %s 存在多条记录", ErrAmbiguousStudentMatch, candidateCode)
		}
	}
	if name != "" && normClass != "" {
		matchKey := ClassNameMatchKey(normClass)
		compactName := strings.NewReplacer(" ", "", "　", "").Replace(name)
		rows, err := s.db.Query(ctx, `SELECT st.id, st.student_no, st.candidate_code, COALESCE(c.name, ''),
			COALESCE((SELECT GROUP_CONCAT(ep.class_name_snapshot, char(31))
				FROM exam_participants ep
				JOIN exam_cohorts ec ON ec.id = ep.exam_cohort_id
				WHERE ep.student_id = st.id AND ec.cohort_id = st.cohort_id
				AND (? = '' OR ec.phase_at_exam = ?)), ''),
			COALESCE((SELECT GROUP_CONCAT(mc.name, char(31))
				FROM student_period_memberships spm
				JOIN classes mc ON mc.id = spm.class_id
				WHERE spm.student_id = st.id AND spm.cohort_id = st.cohort_id
				AND (? = '' OR spm.phase = ?)), '')
			FROM students st
			LEFT JOIN classes c ON c.id = st.current_class_id
			WHERE st.cohort_id = ? AND (st.name = ? OR REPLACE(REPLACE(st.name, ' ', ''), '　', '') = ?)`,
			phase, phase, phase, phase, cohortID, name, compactName)
		if err != nil {
			return 0, "", err
		}
		var compatible []int64
		for _, row := range rows.Values {
			curClass := stringValue(row[3])
			snapClasses := stringValue(row[4])
			periodClasses := stringValue(row[5])
			classMatched := curClass != "" && ClassNameMatchKey(curClass) == matchKey
			if !classMatched && snapClasses != "" {
				for _, sc := range strings.Split(snapClasses, "\x1f") {
					if sc != "" && ClassNameMatchKey(sc) == matchKey {
						classMatched = true
						break
					}
				}
			}
			if !classMatched && periodClasses != "" {
				for _, pc := range strings.Split(periodClasses, "\x1f") {
					if pc != "" && ClassNameMatchKey(pc) == matchKey {
						classMatched = true
						break
					}
				}
			}
			if !classMatched {
				continue
			}
			existingNo := strings.TrimSpace(stringValue(row[1]))
			existingCand := strings.TrimSpace(stringValue(row[2]))
			if studentNo != "" && existingNo != "" && existingNo != studentNo {
				continue
			}
			if candidateCode != "" && existingCand != "" && existingCand != candidateCode {
				continue
			}
			compatible = append(compatible, intValue(row[0]))
		}
		if len(compatible) == 1 {
			return compatible[0], "name_class", nil
		}
		if len(compatible) > 1 {
			return 0, "", fmt.Errorf("%w: %s (%s)", ErrAmbiguousStudentMatch, name, normClass)
		}
	}
	return 0, "", ErrNotFound
}

// SetStudentPreviousLink 为复读生/留级生关联其前一届的学生档案 ID（previous_student_id）。
func (s *Store) SetStudentPreviousLink(ctx context.Context, studentID, previousStudentID int64) error {
	if studentID <= 0 || previousStudentID <= 0 || studentID == previousStudentID {
		return ErrStudentMerge
	}
	rows, err := s.db.Query(ctx, `SELECT id, cohort_id FROM students WHERE id IN (?, ?)`, studentID, previousStudentID)
	if err != nil {
		return err
	}
	if len(rows.Values) < 2 {
		return ErrNotFound
	}
	now := s.now().Format(time.RFC3339Nano)
	cohortID := intValue(rows.Values[0][1])
	for _, r := range rows.Values {
		if intValue(r[0]) == studentID {
			cohortID = intValue(r[1])
		}
	}
	cohort, err := s.GetCohort(ctx, cohortID)
	if err != nil {
		return err
	}
	phase := cohort.CurrentPhase
	if phase == PhaseGraduated {
		phase = PhaseG3
	}
	_, err = s.db.Transaction(ctx, []sqlite.Statement{
		{
			SQL:  `UPDATE students SET previous_student_id = ?, updated_at = ? WHERE id = ?`,
			Args: []any{previousStudentID, now, studentID},
		},
		{
			SQL: `INSERT INTO student_events(student_id, cohort_id, phase, event_type, from_value_json, to_value_json, note, occurred_at)
				VALUES (?, ?, ?, 'enrolled', '{}', ?, '关联往届复读/留级前档', ?)`,
			Args: []any{studentID, cohortID, phase, fmt.Sprintf(`{"previous_student_id":%d}`, previousStudentID), now},
		},
	})
	return err
}

// MergeStudents 在同一年级内把重复学生档案 sourceStudentID 合并入 targetStudentID。
func (s *Store) MergeStudents(ctx context.Context, targetStudentID, sourceStudentID int64) error {
	if targetStudentID <= 0 || sourceStudentID <= 0 || targetStudentID == sourceStudentID {
		return ErrStudentMerge
	}
	tRows, err := s.db.Query(ctx, `SELECT id, cohort_id, student_no, candidate_code, name, gender, entry_total_score, previous_student_id
		FROM students WHERE id IN (?, ?)`, targetStudentID, sourceStudentID)
	if err != nil {
		return err
	}
	if len(tRows.Values) != 2 {
		return ErrNotFound
	}
	type snap struct {
		cohortID          int64
		studentNo         string
		candidateCode     string
		name              string
		gender            string
		entryTotal        *float64
		previousStudentID *int64
	}
	var target, source snap
	for _, row := range tRows.Values {
		id := intValue(row[0])
		et, _ := nullableFloat(row[6])
		var prevID *int64
		if pv, ok := nullableInt64(row[7]); ok && pv > 0 {
			prevID = &pv
		}
		item := snap{
			cohortID:          intValue(row[1]),
			studentNo:         stringValue(row[2]),
			candidateCode:     stringValue(row[3]),
			name:              stringValue(row[4]),
			gender:            stringValue(row[5]),
			entryTotal:        et,
			previousStudentID: prevID,
		}
		if id == targetStudentID {
			target = item
		} else {
			source = item
		}
	}
	if target.cohortID != source.cohortID {
		return fmt.Errorf("%w: 仅支持同一年级内的重复档案合并", ErrStudentMerge)
	}
	cohort, err := s.GetCohort(ctx, target.cohortID)
	if err != nil {
		return err
	}
	phase := cohort.CurrentPhase
	if phase == PhaseGraduated {
		phase = PhaseG3
	}
	now := s.now().Format(time.RFC3339Nano)

	var statements []sqlite.Statement
	// 1. 补齐空缺基础信息（若目标学号为空且源学号非空，先清空源学号避免唯一索引冲突）。
	newStudentNo := target.studentNo
	if newStudentNo == "" && source.studentNo != "" {
		newStudentNo = source.studentNo
		statements = append(statements, sqlite.Statement{
			SQL:  `UPDATE students SET student_no = '', updated_at = ? WHERE id = ?`,
			Args: []any{now, sourceStudentID},
		})
	}
	newCandidate := target.candidateCode
	if newCandidate == "" {
		newCandidate = source.candidateCode
	}
	newGender := target.gender
	if newGender == "" {
		newGender = source.gender
	}
	newEntryTotal := target.entryTotal
	if newEntryTotal == nil {
		newEntryTotal = source.entryTotal
	}
	newPrevStudentID := target.previousStudentID
	if newPrevStudentID == nil && source.previousStudentID != nil && *source.previousStudentID > 0 && *source.previousStudentID != targetStudentID {
		newPrevStudentID = source.previousStudentID
	}
	statements = append(statements, sqlite.Statement{
		SQL: `UPDATE students SET student_no = ?, candidate_code = ?, gender = ?, entry_total_score = ?, previous_student_id = ?, updated_at = ?
			WHERE id = ?`,
		Args: []any{newStudentNo, newCandidate, newGender, optionalFloat(newEntryTotal), nullableID(idPtrVal(newPrevStudentID)), now, targetStudentID},
	})

	// 2. 迁移入学基数成绩与事件日志。
	statements = append(statements,
		sqlite.Statement{
			SQL: `INSERT OR IGNORE INTO student_entry_scores(student_id, subject, score, import_run_id, source_sheet, source_row)
				SELECT ?, subject, score, import_run_id, source_sheet, source_row
				FROM student_entry_scores WHERE student_id = ?`,
			Args: []any{targetStudentID, sourceStudentID},
		},
		sqlite.Statement{
			SQL: `INSERT OR IGNORE INTO teaching_group_students(teaching_group_id, student_id, cohort_id, phase, subject, started_at, ended_at)
				SELECT teaching_group_id, ?, cohort_id, phase, subject, started_at, ended_at
				FROM teaching_group_students WHERE student_id = ? AND NOT EXISTS (
					SELECT 1 FROM teaching_group_students existing
					WHERE existing.student_id = ? AND existing.cohort_id = teaching_group_students.cohort_id
					AND existing.phase = teaching_group_students.phase AND existing.subject = teaching_group_students.subject
					AND existing.ended_at IS NULL
				)`,
			Args: []any{targetStudentID, sourceStudentID, targetStudentID},
		},
	)

	// 3. 处理 exam_participants：目标已参考的场次保留目标，未参考的场次改挂到目标学生。
	statements = append(statements,
		sqlite.Statement{
			SQL: `DELETE FROM exam_participants WHERE student_id = ? AND exam_cohort_id IN (
				SELECT exam_cohort_id FROM exam_participants WHERE student_id = ?
			)`,
			Args: []any{sourceStudentID, targetStudentID},
		},
		sqlite.Statement{
			SQL:  `UPDATE exam_participants SET student_id = ? WHERE student_id = ?`,
			Args: []any{targetStudentID, sourceStudentID},
		},
		sqlite.Statement{
			SQL:  `UPDATE student_events SET student_id = ? WHERE student_id = ?`,
			Args: []any{targetStudentID, sourceStudentID},
		},
		sqlite.Statement{
			SQL:  `UPDATE students SET previous_student_id = ? WHERE previous_student_id = ?`,
			Args: []any{targetStudentID, sourceStudentID},
		},
		sqlite.Statement{
			SQL: `INSERT INTO student_events(student_id, cohort_id, phase, event_type, from_value_json, to_value_json, note, occurred_at)
				VALUES (?, ?, ?, 'merged', ?, ?, '合并重复学生档案', ?)`,
			Args: []any{
				targetStudentID, target.cohortID, phase,
				mustJSON(map[string]any{"source_student_id": sourceStudentID, "student_no": source.studentNo, "name": source.name}),
				mustJSON(map[string]any{"target_student_id": targetStudentID, "student_no": newStudentNo, "name": target.name}),
				now,
			},
		},
		sqlite.Statement{
			SQL:  `DELETE FROM students WHERE id = ?`,
			Args: []any{sourceStudentID},
		},
		bumpRevisionStatement(fmt.Sprintf("cohort:%d", target.cohortID), now),
	)
	_, err = s.db.Transaction(ctx, statements)
	return err
}

// ListBaselines 返回按班级和学科聚合的入学/中考基数视图（复用选科感知与走班合并引擎）。
func (s *Store) ListBaselines(ctx context.Context, stageID, classID int64, query string) ([]BaselineRow, error) {
	cohort, phase, err := s.resolveCohortPhaseScope(ctx, 0, stageID)
	if err != nil {
		return nil, err
	}
	rosterKey, err := s.ActiveRosterKey(ctx, cohort.ID, phase)
	if err != nil {
		return nil, err
	}
	summary, metaMap, err := s.computeCohortBaselinesDetailed(ctx, cohort.ID, phase, rosterKey)
	if err != nil {
		return nil, err
	}
	setName := formatCohortLabel(cohort.EnrollmentYear) + "基数"
	like := strings.ToLower(strings.TrimSpace(query))
	var result []BaselineRow
	for _, cls := range summary.Classes {
		if classID != 0 && cls.ClassID != classID {
			continue
		}
		for subj, metric := range cls.Metrics {
			if subj == "total" {
				continue
			}
			if metric.ValidCount == 0 && !metric.IsOverridden {
				continue
			}
			if like != "" && !strings.Contains(strings.ToLower(cls.ClassName), like) &&
				!strings.Contains(strings.ToLower(subj), like) &&
				!strings.Contains(strings.ToLower(setName), like) {
				continue
			}
			cnt := metric.ValidCount
			if cnt == 0 && metric.IsOverridden {
				cnt = cls.StudentCount
			}
			meta := metaMap[fmt.Sprintf("%d\x00%s", cls.ClassID, subj)]
			result = append(result, BaselineRow{
				BaselineSetID:   cohort.ID,
				SetName:         setName,
				ClassID:         cls.ClassID,
				ClassName:       cls.ClassName,
				Subject:         subj,
				Average:         metric.EffectiveAvg,
				Count:           cnt,
				Ratio:           metric.EffectiveRatio,
				IsOverridden:    metric.IsOverridden,
				ComputedAverage: metric.ComputedAvg,
				ComputedRatio:   metric.ComputedRatio,
				OverrideSource:  metric.OverrideSource,
				MergedFrom:      metric.MergedFromClasses,
				ImportRunID:     meta.ImportRunID,
				SourceSheet:     meta.SourceSheet,
				SourceRow:       meta.SourceRow,
			})
		}
	}
	subjOrder := map[string]int{
		"chinese":   1,
		"math":      2,
		"english":   3,
		"physics":   4,
		"chemistry": 5,
		"biology":   6,
		"history":   7,
		"geography": 8,
		"politics":  9,
		"japanese":  10,
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].ClassName != result[j].ClassName {
			return result[i].ClassName < result[j].ClassName
		}
		oi, oj := subjOrder[result[i].Subject], subjOrder[result[j].Subject]
		if oi != 0 || oj != 0 {
			if oi == 0 {
				return false
			}
			if oj == 0 {
				return true
			}
			if oi != oj {
				return oi < oj
			}
		}
		return result[i].Subject < result[j].Subject
	})
	return result, nil
}

// CreateStudent 在指定年级下手工新增一名学生并写入初始学籍事件。
func (s *Store) CreateStudent(ctx context.Context, cohortID int64, input ImportStudent) (DataStudent, error) {
	cohort, err := s.GetCohort(ctx, cohortID)
	if err != nil {
		return DataStudent{}, err
	}
	if cohort.CurrentPhase == PhaseGraduated {
		return DataStudent{}, ErrCohortGraduated
	}
	name := NormalizePersonName(input.Name)
	if name == "" {
		return DataStudent{}, fmt.Errorf("学生姓名不能为空")
	}
	if input.TotalScore != nil {
		if math.IsNaN(*input.TotalScore) || math.IsInf(*input.TotalScore, 0) || *input.TotalScore < 0 {
			return DataStudent{}, fmt.Errorf("入口总分必须是非负有限数值")
		}
	}
	for subj, sc := range input.Scores {
		if math.IsNaN(sc) || math.IsInf(sc, 0) || sc < 0 {
			return DataStudent{}, fmt.Errorf("学科 %s 入口成绩必须是非负有限数值", subj)
		}
	}
	studentNo := strings.TrimSpace(input.StudentNo)
	var classIDArg any
	var classID int64
	className := normalizeClassName(input.ClassName)
	if className != "" {
		classMap, cErr := s.phaseClassIDMap(ctx, cohortID, cohort.CurrentPhase)
		if cErr != nil {
			return DataStudent{}, cErr
		}
		classID = lookupClassID(classMap, className)
		if classID == 0 {
			return DataStudent{}, fmt.Errorf("未找到班级 %q", className)
		}
		classIDArg = classID
	}
	track := normalizeTrackValue(input.Track)
	if track == "" {
		track = trackFromElective(input.Elective)
	}
	status := strings.TrimSpace(input.Status)
	if status == "" {
		status = "active"
	}
	note := strings.TrimSpace(input.Note)
	foreignLang := "english"
	if input.Japanese || strings.Contains(note, "日语") {
		foreignLang = "japanese"
	}
	now := s.now().Format(time.RFC3339Nano)
	res, err := s.db.Execute(ctx, `INSERT INTO students(
		cohort_id, student_no, candidate_code, name, gender, current_class_id,
		current_track, elective_combo, foreign_lang, status, entry_total_score, note,
		previous_student_id, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		cohortID, studentNo, strings.TrimSpace(input.CandidateCode), name, strings.TrimSpace(input.Gender),
		classIDArg, track, strings.TrimSpace(input.Elective), foreignLang, status,
		optionalFloat(input.TotalScore), note, nullableID(idPtrVal(input.PreviousStudentID)), now, now)
	if err != nil {
		return DataStudent{}, err
	}
	sid := res.LastInsertID
	if classID > 0 {
		activeRK, _ := s.ActiveRosterKey(ctx, cohortID, cohort.CurrentPhase)
		if _, err := s.db.Execute(ctx, `INSERT INTO student_period_memberships(
			cohort_id, phase, roster_key, student_id, class_id, track, elective_combo, foreign_lang, status, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(cohort_id, phase, roster_key, student_id) DO UPDATE SET
				class_id = excluded.class_id,
				track = excluded.track,
				elective_combo = excluded.elective_combo,
				foreign_lang = excluded.foreign_lang,
				status = excluded.status,
				updated_at = excluded.updated_at`,
			cohortID, cohort.CurrentPhase, activeRK, sid, classID, track, strings.TrimSpace(input.Elective), foreignLang, status, now); err != nil {
			return DataStudent{}, err
		}
	}
	for subj, sc := range input.Scores {
		if _, err := s.db.Execute(ctx, `INSERT INTO student_entry_scores(student_id, subject, score)
			VALUES (?, ?, ?) ON CONFLICT(student_id, subject) DO UPDATE SET score = excluded.score`,
			sid, subj, sc); err != nil {
			return DataStudent{}, err
		}
	}
	eventNote := "手工建档"
	if isTransferOrStatusNote(note) && strings.Contains(note, "转入") {
		eventNote = note
	}
	if _, err := s.db.Execute(ctx, `INSERT INTO student_events(
		student_id, cohort_id, phase, event_type, from_value_json, to_value_json, note, occurred_at)
		VALUES (?, ?, ?, 'enrolled', '{}', ?, ?, ?)`,
		sid, cohortID, cohort.CurrentPhase, mustJSON(map[string]any{"class_id": classID, "class_name": className}), eventNote, now); err != nil {
		return DataStudent{}, err
	}
	if isTransferOrStatusNote(note) && !strings.Contains(note, "转入") {
		if _, err := s.db.Execute(ctx, `INSERT INTO student_events(
			student_id, cohort_id, phase, event_type, from_value_json, to_value_json, note, occurred_at)
			VALUES (?, ?, ?, 'status_changed', '{}', ?, ?, ?)`,
			sid, cohortID, cohort.CurrentPhase, mustJSON(map[string]any{"status": status}), note, now); err != nil {
			return DataStudent{}, err
		}
	}
	if err := s.SyncCohortWalkingGroups(ctx, cohortID, cohort.CurrentPhase); err != nil {
		return DataStudent{}, err
	}
	return s.GetStudent(ctx, EncodeStageID(cohortID, cohort.CurrentPhase), sid)
}

func isTransferOrStatusNote(note string) bool {
	if note == "" {
		return false
	}
	for _, kw := range []string{"转入", "休学", "借读", "转学", "退学", "转出", "离校", "复学"} {
		if strings.Contains(note, kw) {
			return true
		}
	}
	return false
}

// UpsertBaselineOverride 新增或更新年级/班级的入口基数覆盖值。
func (s *Store) UpsertBaselineOverride(ctx context.Context, cohortID int64, phase, scopeType string, scopeID int64, subject string, average float64, ratio *float64) error {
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
	if math.IsNaN(average) || math.IsInf(average, 0) || average <= 0 {
		return fmt.Errorf("基数均分必须大于 0")
	}
	if ratio != nil && (math.IsNaN(*ratio) || math.IsInf(*ratio, 0) || *ratio < 0) {
		return fmt.Errorf("基数比值必须是非负有限数值")
	}
	if phase == "" {
		phase = cohort.CurrentPhase
	}
	var ratioArg any
	if ratio != nil && *ratio > 0 {
		ratioArg = *ratio
	}
	_, err = s.db.Execute(ctx, `INSERT INTO cohort_baseline_overrides(
		cohort_id, phase, roster_key, scope_type, scope_id, subject, average, ratio, source_name)
		VALUES (?, ?, '', ?, ?, ?, ?, ?, '手工编辑')
		ON CONFLICT(cohort_id, phase, roster_key, scope_type, scope_id, subject) DO UPDATE SET
			average = excluded.average,
			ratio = excluded.ratio,
			source_name = excluded.source_name`,
		cohortID, phase, scopeType, scopeID, subject, average, ratioArg)
	return err
}

// AddStudentEvent 为学生记录学籍、分班、选科或状态异动事件，并同步更新学生当前档案状态。
func (s *Store) AddStudentEvent(ctx context.Context, studentID int64, input AddStudentEventInput) (StudentEvent, error) {
	st, err := s.GetStudent(ctx, 0, studentID)
	if err != nil {
		return StudentEvent{}, err
	}
	cohort, err := s.GetCohort(ctx, st.CohortID)
	if err != nil {
		return StudentEvent{}, err
	}
	if cohort.CurrentPhase == PhaseGraduated {
		return StudentEvent{}, ErrCohortGraduated
	}
	phase := strings.TrimSpace(input.Phase)
	if phase == "" {
		phase = cohort.CurrentPhase
	}
	eventType := strings.TrimSpace(input.EventType)
	if eventType == "" {
		return StudentEvent{}, fmt.Errorf("异动类型不能为空")
	}
	occurredAt := s.now()
	if input.OccurredAt != nil && !input.OccurredAt.IsZero() {
		occurredAt = *input.OccurredAt
	}
	occurredStr := occurredAt.Format(time.RFC3339Nano)
	nowStr := s.now().Format(time.RFC3339Nano)
	note := strings.TrimSpace(input.Note)

	var fromJSON, toJSON string
	var statements []sqlite.Statement
	switch eventType {
	case "class_changed":
		if input.ToClassID <= 0 {
			return StudentEvent{}, fmt.Errorf("请选择目标班级")
		}
		cRows, cErr := s.db.Query(ctx, `SELECT id, name FROM classes WHERE id = ? AND cohort_id = ? LIMIT 1`,
			input.ToClassID, st.CohortID)
		if cErr != nil {
			return StudentEvent{}, cErr
		}
		if len(cRows.Values) == 0 {
			return StudentEvent{}, fmt.Errorf("目标班级不存在或不属于当前年级")
		}
		toClassName := stringValue(cRows.Values[0][1])
		fromJSON = mustJSON(map[string]any{"class_id": st.ClassID, "class_name": st.ClassName})
		toJSON = mustJSON(map[string]any{"class_id": input.ToClassID, "class_name": toClassName})
		statements = append(statements, sqlite.Statement{
			SQL:  `UPDATE students SET current_class_id = ?, updated_at = ? WHERE id = ?`,
			Args: []any{input.ToClassID, nowStr, studentID},
		})
	case "track_changed":
		toTrack := normalizeTrackValue(input.ToTrack)
		toElective := strings.TrimSpace(input.ToElective)
		toLang := strings.TrimSpace(input.ToForeignLang)
		if toLang == "" {
			toLang = st.ForeignLang
		}
		if toTrack == "" && toElective == "" && toLang == st.ForeignLang {
			return StudentEvent{}, fmt.Errorf("请选择变更后的选科方向或外语语种")
		}
		if toTrack == "" {
			toTrack = st.Track
		}
		fromJSON = mustJSON(map[string]any{"track": st.Track, "elective": st.Elective, "foreign_lang": st.ForeignLang})
		toJSON = mustJSON(map[string]any{"track": toTrack, "elective": toElective, "foreign_lang": toLang})
		statements = append(statements, sqlite.Statement{
			SQL:  `UPDATE students SET current_track = ?, elective_combo = ?, foreign_lang = ?, updated_at = ? WHERE id = ?`,
			Args: []any{toTrack, toElective, toLang, nowStr, studentID},
		})
	case "status_changed":
		toStatus := strings.TrimSpace(input.ToStatus)
		switch toStatus {
		case "active", "suspended", "transferred", "transferred_out", "borrowed", "left_school", "graduated":
		default:
			return StudentEvent{}, fmt.Errorf("未知学生状态 %q", toStatus)
		}
		fromJSON = mustJSON(map[string]any{"status": st.Status})
		toJSON = mustJSON(map[string]any{"status": toStatus})
		statements = append(statements, sqlite.Statement{
			SQL:  `UPDATE students SET status = ?, updated_at = ? WHERE id = ?`,
			Args: []any{toStatus, nowStr, studentID},
		})
	case "enrolled", "promoted", "merged", "graduated":
		fromJSON = "{}"
		toJSON = "{}"
	default:
		return StudentEvent{}, fmt.Errorf("未知异动类型 %q", eventType)
	}

	statements = append(statements,
		sqlite.Statement{
			SQL: `INSERT INTO student_events(
				student_id, cohort_id, phase, event_type, from_value_json, to_value_json, note, occurred_at)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			Args: []any{studentID, st.CohortID, phase, eventType, fromJSON, toJSON, note, occurredStr},
		},
		bumpRevisionStatement(fmt.Sprintf("cohort:%d", st.CohortID), nowStr),
	)
	if _, err := s.db.Transaction(ctx, statements); err != nil {
		return StudentEvent{}, err
	}
	evRows, err := s.db.Query(ctx, `SELECT id, student_id, cohort_id, phase, event_type,
		from_value_json, to_value_json, exam_id, note, occurred_at
		FROM student_events WHERE student_id = ? ORDER BY id DESC LIMIT 1`, studentID)
	if err != nil {
		return StudentEvent{}, err
	}
	if len(evRows.Values) == 0 {
		return StudentEvent{}, ErrNotFound
	}
	r := evRows.Values[0]
	tVal, err := parseTime(r[9])
	if err != nil {
		tVal = occurredAt
	}
	return StudentEvent{
		ID:            intValue(r[0]),
		StudentID:     intValue(r[1]),
		CohortID:      intValue(r[2]),
		Phase:         stringValue(r[3]),
		EventType:     stringValue(r[4]),
		FromValueJSON: stringValue(r[5]),
		ToValueJSON:   stringValue(r[6]),
		Note:          stringValue(r[8]),
		OccurredAt:    tVal,
	}, nil
}

func mustJSON(v any) string {
	raw, err := json.Marshal(v)
	if err != nil {
		return "{}"
	}
	return string(raw)
}
