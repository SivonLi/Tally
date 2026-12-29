package store

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/plugins/sqlite"
)

// ListTeachersWithOccupancy 返回全校教师库及其基于教学班与班主任任期的实时占用状态。
func (s *Store) ListTeachersWithOccupancy(ctx context.Context, query, statusFilter, subjectFilter string) ([]TeacherOccupancy, error) {
	var where []string
	var args []any
	if text := strings.TrimSpace(query); text != "" {
		where = append(where, "(t.name LIKE ? OR t.teacher_no LIKE ? OR t.primary_subject LIKE ? OR t.aliases_json LIKE ?)")
		like := "%" + text + "%"
		args = append(args, like, like, like, like)
	}
	if strings.TrimSpace(subjectFilter) != "" {
		where = append(where, "t.primary_subject = ?")
		args = append(args, strings.TrimSpace(subjectFilter))
	}
	whereSQL := ""
	if len(where) > 0 {
		whereSQL = " WHERE " + strings.Join(where, " AND ")
	}
	rows, err := s.db.Query(ctx, `SELECT t.id FROM teachers t`+whereSQL+` ORDER BY t.name, t.teacher_no`, args...)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(rows.Values))
	for _, row := range rows.Values {
		ids = append(ids, intValue(row[0]))
	}
	if len(ids) == 0 {
		return nil, nil
	}
	occMap, err := s.teacherOccupancyByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	result := make([]TeacherOccupancy, 0, len(ids))
	for _, id := range ids {
		occ, ok := occMap[id]
		if !ok {
			continue
		}
		if statusFilter != "" && occ.Status != statusFilter {
			continue
		}
		result = append(result, occ)
	}
	return result, nil
}

// phaseAcademicYearOffset 返回年级阶段相对入学年份的学年偏移量（g1=0, g2=1, g3=2）。
func phaseAcademicYearOffset(phase string) (int, bool) {
	switch phase {
	case PhaseG1:
		return 0, true
	case PhaseG2:
		return 1, true
	case PhaseG3:
		return 2, true
	default:
		return 0, false
	}
}

// DetectCrossGradeWarnings 检测教师在其他在读年级是否已有活跃任课或班主任任职，返回非阻断提示。
func (s *Store) DetectCrossGradeWarnings(ctx context.Context, teacherID, targetCohortID int64) (*CrossGradeWarning, error) {
	cohort, err := s.GetCohort(ctx, targetCohortID)
	if err != nil {
		// 若目标年级尚未查到，退回按现行阶段全校占用检测。
		occMap, occErr := s.teacherOccupancyByIDs(ctx, []int64{teacherID})
		if occErr != nil {
			return nil, occErr
		}
		occ, ok := occMap[teacherID]
		if !ok {
			return nil, ErrNotFound
		}
		return crossGradeWarningFromAssignments(occ.TeacherID, occ.TeacherNo, occ.Name, occ.ActiveAssignments, targetCohortID), nil
	}
	return s.DetectCrossGradeWarningsForPhase(ctx, teacherID, targetCohortID, cohort.CurrentPhase)
}

// DetectCrossGradeWarningsForPhase 检测教师在目标年级与目标阶段所属的同一学年内，
// 是否在其他年级已有活跃任课或班主任任职，返回非阻断提示；历史阶段逆序补录时仅比对同一历史学年，避免跨学年误报。
func (s *Store) DetectCrossGradeWarningsForPhase(ctx context.Context, teacherID, targetCohortID int64, targetPhase string) (*CrossGradeWarning, error) {
	targetCohort, err := s.GetCohort(ctx, targetCohortID)
	if err != nil {
		return nil, err
	}
	targetOffset, ok := phaseAcademicYearOffset(targetPhase)
	if !ok {
		return nil, nil
	}
	targetAY := targetCohort.EnrollmentYear + targetOffset

	tRows, err := s.db.Query(ctx, `SELECT id, teacher_no, name FROM teachers WHERE id = ?`, teacherID)
	if err != nil {
		return nil, err
	}
	if len(tRows.Values) == 0 {
		return nil, ErrNotFound
	}
	tid := intValue(tRows.Values[0][0])
	tno := stringValue(tRows.Values[0][1])
	tname := stringValue(tRows.Values[0][2])

	phaseCaseSQL := `CASE %s WHEN 'g1' THEN 0 WHEN 'g2' THEN 1 WHEN 'g3' THEN 2 ELSE -100 END`
	var active []TeacherActiveAssignment

	taRows, err := s.db.Query(ctx, `SELECT ta.cohort_id, co.enrollment_year, co.graduation_year,
		ta.phase, COALESCE(c.id, 0), COALESCE(c.name, tg.name), tg.id, tg.name, tg.subject, ta.role
		FROM teaching_assignments ta
		JOIN cohorts co ON co.id = ta.cohort_id
		JOIN teaching_groups tg ON tg.id = ta.teaching_group_id
		LEFT JOIN classes c ON c.id = tg.admin_class_id
		WHERE ta.teacher_id = ? AND ta.cohort_id <> ? AND ta.status = 'active'
		  AND (co.enrollment_year + `+fmt.Sprintf(phaseCaseSQL, "ta.phase")+`) = ?
		ORDER BY co.enrollment_year DESC, tg.subject, tg.name`, teacherID, targetCohortID, targetAY)
	if err != nil {
		return nil, err
	}
	for _, row := range taRows.Values {
		active = append(active, TeacherActiveAssignment{
			CohortID:          intValue(row[0]),
			EnrollmentYear:    int(intValue(row[1])),
			GraduationYear:    int(intValue(row[2])),
			Phase:             stringValue(row[3]),
			ClassID:           intValue(row[4]),
			ClassName:         stringValue(row[5]),
			TeachingGroupID:   intValue(row[6]),
			TeachingGroupName: stringValue(row[7]),
			Subject:           stringValue(row[8]),
			Role:              stringValue(row[9]),
		})
	}

	htRows, err := s.db.Query(ctx, `SELECT ht.cohort_id, co.enrollment_year, co.graduation_year,
		ht.phase, c.id, c.name
		FROM class_head_teachers ht
		JOIN cohorts co ON co.id = ht.cohort_id
		JOIN classes c ON c.id = ht.class_id
		WHERE ht.teacher_id = ? AND ht.cohort_id <> ? AND ht.status = 'active'
		  AND (co.enrollment_year + `+fmt.Sprintf(phaseCaseSQL, "ht.phase")+`) = ?
		ORDER BY co.enrollment_year DESC, c.name`, teacherID, targetCohortID, targetAY)
	if err != nil {
		return nil, err
	}
	for _, row := range htRows.Values {
		active = append(active, TeacherActiveAssignment{
			CohortID:       intValue(row[0]),
			EnrollmentYear: int(intValue(row[1])),
			GraduationYear: int(intValue(row[2])),
			Phase:          stringValue(row[3]),
			ClassID:        intValue(row[4]),
			ClassName:      stringValue(row[5]),
			Role:           "head_teacher",
		})
	}

	return crossGradeWarningFromAssignments(tid, tno, tname, active, targetCohortID), nil
}

func crossGradeWarningFromAssignments(tid int64, tno, tname string, assignments []TeacherActiveAssignment, targetCohortID int64) *CrossGradeWarning {
	var other []TeacherActiveAssignment
	seenOther := map[string]bool{}
	for _, item := range assignments {
		if item.CohortID == targetCohortID {
			continue
		}
		dedupKey := fmt.Sprintf("%d\x00%s", item.CohortID, item.ClassName)
		if seenOther[dedupKey] {
			continue
		}
		seenOther[dedupKey] = true
		other = append(other, item)
	}
	if len(other) == 0 {
		return nil
	}
	return &CrossGradeWarning{
		TeacherID:       tid,
		TeacherNo:       tno,
		TeacherName:     tname,
		ExistingTargets: other,
	}
}

func (s *Store) teacherOccupancyByIDs(ctx context.Context, teacherIDs []int64) (map[int64]TeacherOccupancy, error) {
	result := make(map[int64]TeacherOccupancy, len(teacherIDs))
	if len(teacherIDs) == 0 {
		return result, nil
	}
	inClause := placeholders(len(teacherIDs))
	args := make([]any, len(teacherIDs))
	for i, id := range teacherIDs {
		args[i] = id
	}

	tRows, err := s.db.Query(ctx, `SELECT id, teacher_no, name, primary_subject, status, aliases_json
		FROM teachers WHERE id IN (`+inClause+`)`, args...)
	if err != nil {
		return nil, err
	}
	accountStatus := make(map[int64]string, len(tRows.Values))
	for _, row := range tRows.Values {
		tid := intValue(row[0])
		st := stringValue(row[4])
		accountStatus[tid] = st
		occStatus := TeacherStatusIdle
		if st == TeacherStatusInactive {
			occStatus = TeacherStatusInactive
		}
		result[tid] = TeacherOccupancy{
			TeacherID:      tid,
			TeacherNo:      stringValue(row[1]),
			Name:           stringValue(row[2]),
			PrimarySubject: stringValue(row[3]),
			Aliases:        parseAliasesJSON(stringValue(row[5])),
			Status:         occStatus,
		}
	}

	// 查询活跃任课关系（所属年级未毕业且 assignment.status = 'active'）。
	taRows, err := s.db.Query(ctx, `SELECT ta.teacher_id, ta.cohort_id, co.enrollment_year, co.graduation_year,
		ta.phase, COALESCE(c.id, 0), COALESCE(c.name, tg.name), tg.id, tg.name, tg.subject, ta.role
		FROM teaching_assignments ta
		JOIN cohorts co ON co.id = ta.cohort_id
		JOIN teaching_groups tg ON tg.id = ta.teaching_group_id
		LEFT JOIN classes c ON c.id = tg.admin_class_id
		WHERE ta.teacher_id IN (`+inClause+`) AND ta.status = 'active' AND co.current_phase <> 'graduated' AND ta.phase = co.current_phase
		ORDER BY co.enrollment_year DESC, tg.subject, tg.name`, args...)
	if err != nil {
		return nil, err
	}
	cohortSets := make(map[int64]map[int64]bool, len(teacherIDs))
	for _, row := range taRows.Values {
		tid := intValue(row[0])
		occ, ok := result[tid]
		if !ok {
			continue
		}
		cid := intValue(row[1])
		occ.ActiveAssignments = append(occ.ActiveAssignments, TeacherActiveAssignment{
			CohortID:          cid,
			EnrollmentYear:    int(intValue(row[2])),
			GraduationYear:    int(intValue(row[3])),
			Phase:             stringValue(row[4]),
			ClassID:           intValue(row[5]),
			ClassName:         stringValue(row[6]),
			TeachingGroupID:   intValue(row[7]),
			TeachingGroupName: stringValue(row[8]),
			Subject:           stringValue(row[9]),
			Role:              stringValue(row[10]),
		})
		if cohortSets[tid] == nil {
			cohortSets[tid] = map[int64]bool{}
		}
		cohortSets[tid][cid] = true
		result[tid] = occ
	}

	// 查询活跃班主任任职。
	htRows, err := s.db.Query(ctx, `SELECT ht.teacher_id, ht.cohort_id, co.enrollment_year, co.graduation_year,
		ht.phase, c.id, c.name
		FROM class_head_teachers ht
		JOIN cohorts co ON co.id = ht.cohort_id
		JOIN classes c ON c.id = ht.class_id
		WHERE ht.teacher_id IN (`+inClause+`) AND ht.status = 'active' AND co.current_phase <> 'graduated' AND ht.phase = co.current_phase
		ORDER BY co.enrollment_year DESC, c.name`, args...)
	if err != nil {
		return nil, err
	}
	for _, row := range htRows.Values {
		tid := intValue(row[0])
		occ, ok := result[tid]
		if !ok {
			continue
		}
		cid := intValue(row[1])
		occ.ActiveAssignments = append(occ.ActiveAssignments, TeacherActiveAssignment{
			CohortID:       cid,
			EnrollmentYear: int(intValue(row[2])),
			GraduationYear: int(intValue(row[3])),
			Phase:          stringValue(row[4]),
			ClassID:        intValue(row[5]),
			ClassName:      stringValue(row[6]),
			Role:           "head_teacher",
		})
		if cohortSets[tid] == nil {
			cohortSets[tid] = map[int64]bool{}
		}
		cohortSets[tid][cid] = true
		result[tid] = occ
	}

	// 查询最近一次释放记录（用于全校空闲教师显示最近带班去向）。
	relRows, err := s.db.Query(ctx, `SELECT teacher_id, cohort_id, enrollment_year, phase, class_name, subject, end_reason, ended_at FROM (
		SELECT ta.teacher_id, ta.cohort_id, co.enrollment_year, ta.phase,
			COALESCE(c.name, tg.name) AS class_name, tg.subject, ta.end_reason, ta.ended_at
		FROM teaching_assignments ta
		JOIN cohorts co ON co.id = ta.cohort_id
		JOIN teaching_groups tg ON tg.id = ta.teaching_group_id
		LEFT JOIN classes c ON c.id = tg.admin_class_id
		WHERE ta.teacher_id IN (`+inClause+`) AND ta.status = 'ended' AND ta.ended_at IS NOT NULL
		UNION ALL
		SELECT ht.teacher_id, ht.cohort_id, co.enrollment_year, ht.phase,
			c.name AS class_name, '' AS subject, ht.end_reason, ht.ended_at
		FROM class_head_teachers ht
		JOIN cohorts co ON co.id = ht.cohort_id
		JOIN classes c ON c.id = ht.class_id
		WHERE ht.teacher_id IN (`+inClause+`) AND ht.status = 'ended' AND ht.ended_at IS NOT NULL
	) ORDER BY ended_at DESC`, append(append([]any(nil), args...), args...)...)
	if err != nil {
		return nil, err
	}
	for _, row := range relRows.Values {
		tid := intValue(row[0])
		occ, ok := result[tid]
		if !ok || occ.LastRelease != nil {
			continue
		}
		endedAt, err := parseTime(row[7])
		if err != nil {
			continue
		}
		occ.LastRelease = &TeacherLastRelease{
			CohortID:       intValue(row[1]),
			EnrollmentYear: int(intValue(row[2])),
			Phase:          stringValue(row[3]),
			ClassName:      stringValue(row[4]),
			Subject:        stringValue(row[5]),
			EndReason:      stringValue(row[6]),
			EndedAt:        endedAt,
		}
		result[tid] = occ
	}

	for tid, occ := range result {
		set := cohortSets[tid]
		for cid := range set {
			occ.ActiveCohorts = append(occ.ActiveCohorts, cid)
		}
		sort.Slice(occ.ActiveCohorts, func(i, j int) bool { return occ.ActiveCohorts[i] < occ.ActiveCohorts[j] })
		if accountStatus[tid] == TeacherStatusInactive {
			occ.Status = TeacherStatusInactive
		} else {
			switch len(occ.ActiveCohorts) {
			case 0:
				occ.Status = TeacherStatusIdle
			case 1:
				occ.Status = TeacherStatusActiveSingle
			default:
				occ.Status = TeacherStatusActiveMulti
			}
		}
		result[tid] = occ
	}
	return result, nil
}

// CreateTeacher 在全校师资库中新建一名教师。
func (s *Store) CreateTeacher(ctx context.Context, input ImportTeacher) (DataTeacher, error) {
	name := NormalizeTeacherName(input.Name)
	if name == "" {
		return DataTeacher{}, fmt.Errorf("教师姓名不能为空")
	}
	teacherNo := strings.TrimSpace(input.TeacherNo)
	subject := strings.TrimSpace(input.Subject)
	aliases := cleanAliases(input.Aliases)
	aliasesJSON := encodeAliasesJSON(aliases)
	now := s.now().Format(time.RFC3339Nano)
	res, err := s.db.Execute(ctx, `INSERT INTO teachers(
		teacher_no, name, primary_subject, aliases_json, status, note, source_sheet, source_row, created_at, updated_at)
		VALUES (?, ?, ?, ?, 'active', ?, ?, ?, ?, ?)`,
		teacherNo, name, subject, aliasesJSON,
		strings.TrimSpace(input.Note), input.SourceSheet, input.SourceRow, now, now)
	if err != nil {
		return DataTeacher{}, err
	}
	return DataTeacher{
		ID:        res.LastInsertID,
		TeacherNo: teacherNo,
		Name:      name,
		Subject:   subject,
		Aliases:   aliases,
		Status:    "active",
		Occupancy: TeacherStatusIdle,
	}, nil
}

// SetTeacherStatus 切换教师在职/停用状态（active 或 inactive）。
func (s *Store) SetTeacherStatus(ctx context.Context, teacherID int64, status string) error {
	if status != "active" && status != "inactive" {
		return fmt.Errorf("未知教师状态 %q", status)
	}
	now := s.now().Format(time.RFC3339Nano)
	_, err := s.db.Execute(ctx, `UPDATE teachers SET status = ?, updated_at = ? WHERE id = ?`, status, now, teacherID)
	return err
}

// UpdateTeacher 更新教师工号、姓名、主教学科与备注等基本信息。
func (s *Store) UpdateTeacher(ctx context.Context, teacherID int64, input ImportTeacher) (DataTeacher, error) {
	name := NormalizeTeacherName(input.Name)
	if name == "" {
		return DataTeacher{}, fmt.Errorf("教师姓名不能为空")
	}
	teacherNo := strings.TrimSpace(input.TeacherNo)
	subject := strings.TrimSpace(input.Subject)
	note := strings.TrimSpace(input.Note)
	now := s.now().Format(time.RFC3339Nano)
	var (
		changes int64
		err     error
	)
	if input.Aliases != nil {
		res, execErr := s.db.Execute(ctx, `UPDATE teachers SET teacher_no = ?, name = ?, primary_subject = ?, aliases_json = ?, note = ?, updated_at = ?
			WHERE id = ?`, teacherNo, name, subject, encodeAliasesJSON(input.Aliases), note, now, teacherID)
		changes, err = res.Changes, execErr
	} else {
		res, execErr := s.db.Execute(ctx, `UPDATE teachers SET teacher_no = ?, name = ?, primary_subject = ?, note = ?, updated_at = ?
			WHERE id = ?`, teacherNo, name, subject, note, now, teacherID)
		changes, err = res.Changes, execErr
	}
	if err != nil {
		return DataTeacher{}, err
	}
	if changes == 0 {
		return DataTeacher{}, ErrNotFound
	}
	prof, err := s.GetTeacherProfile(ctx, teacherID)
	if err != nil {
		return DataTeacher{}, err
	}
	return prof.Teacher, nil
}

// AssignTeacherToGroup 为指定教师分配教学班任课关系（默认不限定学期），若跨年级在任则返回非阻断提示。
func (s *Store) AssignTeacherToGroup(ctx context.Context, teacherID, teachingGroupID int64, role string) (*CrossGradeWarning, error) {
	return s.AssignTeacherToGroupForTerm(ctx, teacherID, teachingGroupID, "", role, false)
}

// AssignTeacherToGroupForTerm 为指定教师在指定学期（""|"autumn"|"spring"）分配教学班任课关系；
// 当 replacePrimary 为 true 且 role=="primary" 时，先结束同教学班同学期其他活跃主讲教师。
func (s *Store) AssignTeacherToGroupForTerm(ctx context.Context, teacherID, teachingGroupID int64, term, role string, replacePrimary bool) (*CrossGradeWarning, error) {
	if role == "" {
		role = "primary"
	}
	term = strings.TrimSpace(term)
	gRows, err := s.db.Query(ctx, `SELECT cohort_id, phase FROM teaching_groups WHERE id = ?`, teachingGroupID)
	if err != nil {
		return nil, err
	}
	if len(gRows.Values) == 0 {
		return nil, ErrNotFound
	}
	cohortID := intValue(gRows.Values[0][0])
	phase := stringValue(gRows.Values[0][1])

	warning, err := s.DetectCrossGradeWarningsForPhase(ctx, teacherID, cohortID, phase)
	if err != nil {
		return nil, err
	}
	now := s.now().Format(time.RFC3339Nano)
	var stmts []sqlite.Statement
	if replacePrimary && role == "primary" {
		stmts = append(stmts, sqlite.Statement{
			SQL: `UPDATE teaching_assignments SET status = 'ended', ended_at = ?, end_reason = 'replaced'
				WHERE teaching_group_id = ? AND term = ? AND role = 'primary' AND status = 'active' AND teacher_id <> ?`,
			Args: []any{now, teachingGroupID, term, teacherID},
		})
	}
	stmts = append(stmts, sqlite.Statement{
		SQL: `INSERT INTO teaching_assignments(
			teacher_id, cohort_id, phase, term, teaching_group_id, role, status, started_at)
			VALUES (?, ?, ?, ?, ?, ?, 'active', ?)
			ON CONFLICT(teacher_id, teaching_group_id, term, role) WHERE status = 'active' DO NOTHING`,
		Args: []any{teacherID, cohortID, phase, term, teachingGroupID, role, now},
	})
	if _, err := s.db.Transaction(ctx, stmts); err != nil {
		return nil, err
	}
	return warning, nil
}

// CopyTermAssignments 将指定年级阶段（及分期）中源学期的任课关系复制到目标学期（跳过目标学期已有活跃任课的教学班）。
func (s *Store) CopyTermAssignments(ctx context.Context, cohortID int64, phase, rosterKey, fromTerm, toTerm string) (int, error) {
	if !ValidSchoolPhase(phase) {
		return 0, fmt.Errorf("无效阶段 %q", phase)
	}
	fromTerm = strings.TrimSpace(fromTerm)
	toTerm = strings.TrimSpace(toTerm)
	if toTerm != ExamTermFirst && toTerm != ExamTermSecond {
		return 0, fmt.Errorf("无效目标学期 %q", toTerm)
	}
	if fromTerm == toTerm {
		return 0, nil
	}
	now := s.now().Format(time.RFC3339Nano)
	res, err := s.db.Execute(ctx, `INSERT INTO teaching_assignments(
		teacher_id, cohort_id, phase, term, teaching_group_id, role, status, started_at, import_run_id, source_sheet, source_row)
		SELECT ta.teacher_id, ta.cohort_id, ta.phase, ?, ta.teaching_group_id, ta.role, 'active', ?, ta.import_run_id, ta.source_sheet, ta.source_row
		FROM teaching_assignments ta
		JOIN teaching_groups tg ON tg.id = ta.teaching_group_id
		WHERE ta.cohort_id = ? AND ta.phase = ? AND tg.roster_key = ?
		AND ta.term = ? AND ta.status = 'active'
		AND NOT EXISTS (
			SELECT 1 FROM teaching_assignments ex
			WHERE ex.teaching_group_id = ta.teaching_group_id AND ex.term = ? AND ex.role = ta.role AND ex.status = 'active'
		)
		ON CONFLICT(teacher_id, teaching_group_id, term, role) WHERE status = 'active' DO NOTHING`,
		toTerm, now, cohortID, phase, rosterKey, fromTerm, toTerm)
	if err != nil {
		return 0, err
	}
	return int(res.Changes), nil
}

// SetClassSubjectVariants 为行政班保存按学科区分的教材/试卷版本（如 {"geography":"湘教"}）。
func (s *Store) SetClassSubjectVariants(ctx context.Context, classID int64, variants map[string]string) error {
	clean := map[string]string{}
	for k, v := range variants {
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		if k != "" && v != "" {
			clean[k] = v
		}
	}
	raw, err := json.Marshal(clean)
	if err != nil {
		return err
	}
	_, err = s.db.Execute(ctx, `UPDATE classes SET subject_variants_json = ? WHERE id = ?`, string(raw), classID)
	return err
}

// EndTeachingAssignment 结束一条教学班任课关系（例如 mid_term_change 或 manual_release）。
func (s *Store) EndTeachingAssignment(ctx context.Context, assignmentID int64, reason string) error {
	if reason == "" {
		reason = "manual_release"
	}
	now := s.now().Format(time.RFC3339Nano)
	_, err := s.db.Execute(ctx, `UPDATE teaching_assignments SET status = 'ended', ended_at = ?, end_reason = ?
		WHERE id = ? AND status = 'active'`, now, reason, assignmentID)
	return err
}

// SetClassHeadTeacher 为指定班级设置当前活跃班主任（自动结束原班主任任期）。
func (s *Store) SetClassHeadTeacher(ctx context.Context, classID, teacherID int64) (*CrossGradeWarning, error) {
	cRows, err := s.db.Query(ctx, `SELECT cohort_id, phase FROM classes WHERE id = ?`, classID)
	if err != nil {
		return nil, err
	}
	if len(cRows.Values) == 0 {
		return nil, ErrNotFound
	}
	cohortID := intValue(cRows.Values[0][0])
	phase := stringValue(cRows.Values[0][1])
	warning, err := s.DetectCrossGradeWarningsForPhase(ctx, teacherID, cohortID, phase)
	if err != nil {
		return nil, err
	}
	now := s.now().Format(time.RFC3339Nano)
	_, err = s.db.Transaction(ctx, []sqlite.Statement{
		{
			SQL: `UPDATE class_head_teachers SET status = 'ended', ended_at = ?, end_reason = 'replaced'
				WHERE class_id = ? AND status = 'active'`,
			Args: []any{now, classID},
		},
		{
			SQL: `INSERT INTO class_head_teachers(class_id, teacher_id, cohort_id, phase, status, started_at)
				VALUES (?, ?, ?, ?, 'active', ?)`,
			Args: []any{classID, teacherID, cohortID, phase, now},
		},
	})
	if err != nil {
		return nil, err
	}
	return warning, nil
}

// ListClasses 返回一个级在某个阶段（当前激活分期）的行政班与人数、班主任。
func (s *Store) ListClasses(ctx context.Context, cohortID, stageID int64) ([]SchoolClass, error) {
	cohort, phase, err := s.resolveCohortPhaseScope(ctx, cohortID, stageID)
	if err != nil {
		return nil, err
	}
	rosterKey, err := s.ActiveRosterKey(ctx, cohort.ID, phase)
	if err != nil {
		return nil, err
	}
	return s.ListClassesForPeriod(ctx, cohort.ID, phase, rosterKey)
}

// ListClassesForPeriod 返回指定年级、阶段与分班分期的行政班列表。
func (s *Store) ListClassesForPeriod(ctx context.Context, cohortID int64, phase, rosterKey string) ([]SchoolClass, error) {
	cohort, err := s.GetCohort(ctx, cohortID)
	if err != nil {
		return nil, err
	}
	yearStart := cohort.EnrollmentYear + PhaseIndex(phase) - 1
	rows, err := s.db.Query(ctx, `SELECT c.id, c.cohort_id, c.name, c.continued_from_class_id,
		c.track_hint, c.class_type, c.elective_hint, c.walking_hint, c.room, c.status,
		(SELECT COUNT(*) FROM student_period_memberships spm WHERE spm.class_id = c.id),
		(SELECT COUNT(*) FROM students st WHERE st.current_class_id = c.id),
		COALESCE((SELECT t.name FROM class_head_teachers ht
			JOIN teachers t ON t.id = ht.teacher_id
			WHERE ht.class_id = c.id AND ht.status = 'active' ORDER BY ht.id DESC LIMIT 1), ''),
		COALESCE((SELECT ht.teacher_id FROM class_head_teachers ht
			WHERE ht.class_id = c.id AND ht.status = 'active' ORDER BY ht.id DESC LIMIT 1), 0),
		c.roster_key, c.subject_variants_json
		FROM classes c
		WHERE c.cohort_id = ? AND c.phase = ? AND c.roster_key = ?
		ORDER BY c.name`, cohort.ID, phase, rosterKey)
	if err != nil {
		return nil, err
	}
	resolvedStageID := EncodeStageID(cohort.ID, phase)
	classes := make([]SchoolClass, 0, len(rows.Values))
	for _, row := range rows.Values {
		var continuedFrom *int64
		if cid, ok := nullableInt64(row[3]); ok {
			continuedFrom = &cid
		}
		studentCount := int(intValue(row[10]))
		if studentCount == 0 {
			studentCount = int(intValue(row[11]))
		}
		if studentCount == 0 {
			// 历史阶段班级归档后按考试快照补充人数展示。
			if snapCnt, qErr := s.countQuery(ctx, `SELECT COUNT(DISTINCT ep.student_id)
				FROM exam_participants ep WHERE ep.class_id = ?`, intValue(row[0])); qErr == nil && snapCnt > 0 {
				studentCount = snapCnt
			}
		}
		var variants map[string]string
		if rawVar := strings.TrimSpace(stringValue(row[15])); rawVar != "" && rawVar != "{}" {
			_ = json.Unmarshal([]byte(rawVar), &variants)
		}
		classes = append(classes, SchoolClass{
			ID:                   intValue(row[0]),
			CohortID:             intValue(row[1]),
			Name:                 stringValue(row[2]),
			StageID:              resolvedStageID,
			Stage:                phase,
			RosterKey:            stringValue(row[14]),
			ContinuedFromClassID: continuedFrom,
			TrackHint:            stringValue(row[4]),
			ClassType:            stringValue(row[5]),
			ElectiveHint:         stringValue(row[6]),
			WalkingHint:          intValue(row[7]) != 0,
			SubjectVariants:      variants,
			Room:                 stringValue(row[8]),
			Status:               stringValue(row[9]),
			AcademicYear:         yearStart,
			Students:             studentCount,
			HeadTeacher:          stringValue(row[12]),
			HeadTeacherID:        intValue(row[13]),
		})
	}
	SortSchoolClasses(classes)
	return classes, nil
}

// CreateClass 在指定级和阶段下手动新建行政班，并在事务内为已启用学科自动生成常规教学班。
func (s *Store) CreateClass(ctx context.Context, cohortID int64, phase, name, trackHint, room string, continuedFromClassID *int64) (SchoolClass, error) {
	cohort, err := s.GetCohort(ctx, cohortID)
	if err != nil {
		return SchoolClass{}, err
	}
	if cohort.CurrentPhase == PhaseGraduated {
		return SchoolClass{}, ErrCohortGraduated
	}
	name = normalizeClassName(name)
	if name == "" {
		return SchoolClass{}, fmt.Errorf("班级名称不能为空")
	}
	if !ValidSchoolPhase(phase) {
		return SchoolClass{}, fmt.Errorf("无效阶段 %q", phase)
	}
	subjects, err := s.ListSubjects(ctx)
	if err != nil {
		return SchoolClass{}, err
	}
	alloc := newTableIDAllocator(s)
	classID, err := alloc.Next(ctx, "classes")
	if err != nil {
		return SchoolClass{}, err
	}
	rosterKey, err := s.ActiveRosterKey(ctx, cohortID, phase)
	if err != nil {
		return SchoolClass{}, err
	}
	now := s.now().Format(time.RFC3339Nano)
	var contArg any
	if continuedFromClassID != nil && *continuedFromClassID > 0 {
		contArg = *continuedFromClassID
	}
	statements := []sqlite.Statement{
		{
			SQL: `INSERT INTO classes(
				id, cohort_id, phase, roster_key, name, continued_from_class_id, track_hint, room, status, created_at)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'active', ?)`,
			Args: []any{classID, cohortID, phase, rosterKey, name, contArg, strings.TrimSpace(trackHint), strings.TrimSpace(room), now},
		},
	}
	for _, subj := range subjects {
		if !subj.Enabled {
			continue
		}
		statements = append(statements, sqlite.Statement{
			SQL: `INSERT INTO teaching_groups(
				cohort_id, phase, roster_key, subject, name, kind, admin_class_id, status, created_at)
				VALUES (?, ?, ?, ?, ?, 'admin', ?, 'active', ?)
				ON CONFLICT(cohort_id, phase, roster_key, subject, name) DO UPDATE SET
					admin_class_id = COALESCE(teaching_groups.admin_class_id, excluded.admin_class_id)`,
			Args: []any{cohortID, phase, rosterKey, subj.Key, name, classID, now},
		})
	}
	if _, err := s.db.Transaction(ctx, statements); err != nil {
		return SchoolClass{}, err
	}
	return SchoolClass{
		ID:                   classID,
		CohortID:             cohortID,
		Name:                 name,
		StageID:              EncodeStageID(cohortID, phase),
		Stage:                phase,
		ContinuedFromClassID: continuedFromClassID,
		TrackHint:            strings.TrimSpace(trackHint),
		Room:                 strings.TrimSpace(room),
		Status:               "active",
		AcademicYear:         cohort.EnrollmentYear + PhaseIndex(phase) - 1,
	}, nil
}

// DeleteClass 删除尚未关联任何学生、考试快照或衍生外键引用的空班级（同时清理未被引用的常规教学班）。
func (s *Store) DeleteClass(ctx context.Context, classID int64) error {
	for _, check := range []struct {
		query string
		label string
	}{
		{`SELECT COUNT(*) FROM students WHERE current_class_id = ?`, "学生"},
		{`SELECT COUNT(*) FROM exam_participants WHERE class_id = ?`, "考试快照"},
		{`SELECT COUNT(*) FROM classes WHERE continued_from_class_id = ?`, "后续阶段延续班级"},
		{`SELECT COUNT(*) FROM teaching_groups g WHERE g.admin_class_id = ? AND (
			EXISTS (SELECT 1 FROM teaching_assignments ta WHERE ta.teaching_group_id = g.id)
			OR EXISTS (SELECT 1 FROM teaching_group_students tgs WHERE tgs.teaching_group_id = g.id)
			OR EXISTS (SELECT 1 FROM exam_scores es WHERE es.teaching_group_id_snapshot = g.id)
		)`, "已使用的常规教学班"},
		{`SELECT COUNT(*) FROM assessment_class_targets WHERE class_id = ?`, "考核目标"},
	} {
		cnt, err := s.countQuery(ctx, check.query, classID)
		if err != nil {
			return err
		}
		if cnt > 0 {
			return fmt.Errorf("%w: 仍存在关联的%s", ErrClassNotEmpty, check.label)
		}
	}
	_, err := s.db.Transaction(ctx, []sqlite.Statement{
		{SQL: `DELETE FROM teaching_groups WHERE admin_class_id = ?`, Args: []any{classID}},
		{SQL: `DELETE FROM classes WHERE id = ?`, Args: []any{classID}},
	})
	return err
}

// ListTeachers 返回指定阶段（当 stageID > 0）或全校的教师及任课统计。
func (s *Store) ListTeachers(ctx context.Context, stageID int64, query string) ([]DataTeacher, error) {
	cohortID, phase, hasStage := DecodeStageID(stageID)
	where := []string{"1=1"}
	var args []any
	if hasStage {
		where = append(where, `EXISTS (SELECT 1 FROM teaching_assignments ta
			WHERE ta.teacher_id = t.id AND ta.cohort_id = ? AND ta.phase = ?)`)
		args = append(args, cohortID, phase)
	}
	if text := strings.TrimSpace(query); text != "" {
		where = append(where, "(t.teacher_no LIKE ? OR t.name LIKE ? OR t.primary_subject LIKE ? OR t.aliases_json LIKE ?)")
		like := "%" + text + "%"
		args = append(args, like, like, like, like)
	}
	whereSQL := strings.Join(where, " AND ")

	var groupSubquery, assignSubquery string
	var subArgs []any
	if hasStage {
		groupSubquery = `(SELECT COUNT(DISTINCT ta.teaching_group_id) FROM teaching_assignments ta
			WHERE ta.teacher_id = t.id AND ta.cohort_id = ? AND ta.phase = ?)`
		assignSubquery = `(SELECT COUNT(*) FROM teaching_assignments ta
			WHERE ta.teacher_id = t.id AND ta.cohort_id = ? AND ta.phase = ?)`
		subArgs = append(subArgs, cohortID, phase, cohortID, phase)
	} else {
		groupSubquery = `(SELECT COUNT(DISTINCT ta.teaching_group_id) FROM teaching_assignments ta
			WHERE ta.teacher_id = t.id AND ta.status = 'active')`
		assignSubquery = `(SELECT COUNT(*) FROM teaching_assignments ta
			WHERE ta.teacher_id = t.id AND ta.status = 'active')`
	}
	allArgs := append(subArgs, args...)
	rows, err := s.db.Query(ctx, `SELECT t.id, t.teacher_no, t.name, t.primary_subject, t.status, `+
		groupSubquery+`, `+assignSubquery+`, COALESCE(t.import_run_id, 0), t.source_sheet, t.source_row, t.aliases_json
		FROM teachers t WHERE `+whereSQL+` ORDER BY t.name, t.teacher_no`, allArgs...)
	if err != nil {
		return nil, err
	}
	teachers := make([]DataTeacher, 0, len(rows.Values))
	ids := make([]int64, 0, len(rows.Values))
	for _, row := range rows.Values {
		id := intValue(row[0])
		ids = append(ids, id)
		teachers = append(teachers, DataTeacher{
			ID:          id,
			TeacherNo:   stringValue(row[1]),
			Name:        stringValue(row[2]),
			Subject:     stringValue(row[3]),
			Aliases:     parseAliasesJSON(stringValue(row[10])),
			Status:      stringValue(row[4]),
			Groups:      int(intValue(row[5])),
			Assignments: int(intValue(row[6])),
			ImportRunID: intValue(row[7]),
			SourceSheet: stringValue(row[8]),
			SourceRow:   int(intValue(row[9])),
		})
	}
	if len(ids) > 0 {
		occMap, err := s.teacherOccupancyByIDs(ctx, ids)
		if err != nil {
			return nil, err
		}
		for i := range teachers {
			if occ, ok := occMap[teachers[i].ID]; ok {
				teachers[i].Occupancy = occ.Status
				teachers[i].ActiveSummary = formatOccupancySummary(occ)
				teachers[i].ActiveAssignments = occ.ActiveAssignments
				teachers[i].LastRelease = occ.LastRelease
			}
		}
	}
	return teachers, nil
}

func formatOccupancySummary(occ TeacherOccupancy) string {
	if occ.Status == TeacherStatusInactive {
		return "已停用"
	}
	if len(occ.ActiveAssignments) == 0 {
		if occ.LastRelease != nil {
			return fmt.Sprintf("最近带过 %s%s", formatCohortLabel(occ.LastRelease.EnrollmentYear), occ.LastRelease.ClassName)
		}
		return "空闲待命"
	}
	parts := make([]string, 0, len(occ.ActiveAssignments))
	for _, item := range occ.ActiveAssignments {
		if item.Role == "head_teacher" {
			parts = append(parts, fmt.Sprintf("%s %s班主任", formatCohortLabel(item.EnrollmentYear), item.ClassName))
		} else {
			parts = append(parts, fmt.Sprintf("%s %s", formatCohortLabel(item.EnrollmentYear), item.TeachingGroupName))
		}
	}
	return strings.Join(parts, "、")
}

// ListTeachingGroups 返回阶段下的教学班与任课教师、学生数量。
func (s *Store) ListTeachingGroups(ctx context.Context, stageID int64, query string) ([]DataTeachingGroup, error) {
	cohort, phase, err := s.resolveCohortPhaseScope(ctx, 0, stageID)
	if err != nil {
		return nil, err
	}
	where := " WHERE g.cohort_id = ? AND g.phase = ?"
	args := []any{cohort.ID, phase}
	if text := strings.TrimSpace(query); text != "" {
		where += ` AND (g.name LIKE ? OR g.subject LIKE ? OR EXISTS (
			SELECT 1 FROM teaching_assignments ta JOIN teachers t ON t.id = ta.teacher_id
			WHERE ta.teaching_group_id = g.id AND t.name LIKE ?))`
		like := "%" + text + "%"
		args = append(args, like, like, like)
	}
	rows, err := s.db.Query(ctx, `SELECT g.id, g.cohort_id, g.phase, g.subject, g.name, g.kind, COALESCE(g.admin_class_id, 0), g.status,
		CASE
			WHEN g.kind = 'walking' THEN (SELECT COUNT(*) FROM teaching_group_students tgs WHERE tgs.teaching_group_id = g.id AND tgs.ended_at IS NULL)
			ELSE (SELECT COUNT(*) FROM students st WHERE st.current_class_id = g.admin_class_id)
		END AS student_cnt,
		COALESCE((SELECT GROUP_CONCAT(t.name, '、') FROM teaching_assignments ta
			JOIN teachers t ON t.id = ta.teacher_id
			WHERE ta.teaching_group_id = g.id AND (ta.status = 'active' OR g.status <> 'active')), ''),
		CASE
			WHEN g.kind = 'walking' THEN COALESCE((SELECT GROUP_CONCAT(DISTINCT c.name) FROM teaching_group_students tgs
				JOIN students st ON st.id = tgs.student_id
				JOIN classes c ON c.id = st.current_class_id
				WHERE tgs.teaching_group_id = g.id AND tgs.ended_at IS NULL), '')
			ELSE COALESCE((SELECT c.name FROM classes c WHERE c.id = g.admin_class_id), '')
		END AS class_names,
		COALESCE(g.import_run_id, 0), g.source_sheet, g.source_row
		FROM teaching_groups g`+where+` ORDER BY g.subject, g.name`, args...)
	if err != nil {
		return nil, err
	}
	groups := make([]DataTeachingGroup, 0, len(rows.Values))
	resolvedStageID := EncodeStageID(cohort.ID, phase)
	for _, row := range rows.Values {
		groups = append(groups, DataTeachingGroup{
			ID:           intValue(row[0]),
			CohortID:     intValue(row[1]),
			StageID:      resolvedStageID,
			Phase:        stringValue(row[2]),
			Subject:      stringValue(row[3]),
			Name:         stringValue(row[4]),
			Kind:         stringValue(row[5]),
			AdminClassID: intValue(row[6]),
			Status:       stringValue(row[7]),
			Students:     int(intValue(row[8])),
			Teachers:     stringValue(row[9]),
			ClassNames:   stringValue(row[10]),
			ImportRunID:  intValue(row[11]),
			SourceSheet:  stringValue(row[12]),
			SourceRow:    int(intValue(row[13])),
		})
	}
	return groups, nil
}

// CreateTeachingGroup 在指定级和阶段下新建教学班（admin 或 walking）。
func (s *Store) CreateTeachingGroup(ctx context.Context, cohortID int64, phase, subject, name, kind string, adminClassID int64) (DataTeachingGroup, error) {
	cohort, err := s.GetCohort(ctx, cohortID)
	if err != nil {
		return DataTeachingGroup{}, err
	}
	if cohort.CurrentPhase == PhaseGraduated {
		return DataTeachingGroup{}, ErrCohortGraduated
	}
	if !ValidSchoolPhase(phase) {
		return DataTeachingGroup{}, fmt.Errorf("无效阶段 %q", phase)
	}
	subject = strings.TrimSpace(subject)
	name = strings.TrimSpace(name)
	if subject == "" || name == "" {
		return DataTeachingGroup{}, fmt.Errorf("教学班学科和名称不能为空")
	}
	if kind == "" {
		kind = "admin"
	}
	if kind != "admin" && kind != "walking" {
		return DataTeachingGroup{}, fmt.Errorf("无效教学班类型 %q", kind)
	}
	now := s.now().Format(time.RFC3339Nano)
	res, err := s.db.Execute(ctx, `INSERT INTO teaching_groups(
		cohort_id, phase, subject, name, kind, admin_class_id, status, created_at)
		VALUES (?, ?, ?, ?, ?, ?, 'active', ?)`,
		cohortID, phase, subject, name, kind, nullableID(adminClassID), now)
	if err != nil {
		return DataTeachingGroup{}, err
	}
	return DataTeachingGroup{
		ID:           res.LastInsertID,
		CohortID:     cohortID,
		StageID:      EncodeStageID(cohortID, phase),
		Phase:        phase,
		Subject:      subject,
		Name:         name,
		Kind:         kind,
		AdminClassID: adminClassID,
		Status:       "active",
	}, nil
}

// AssignWalkingStudent 把学生加入走班教学班，同届同阶段同学科至多归属 1 个走班（应用层显式约束并闭合旧归属）。
func (s *Store) AssignWalkingStudent(ctx context.Context, teachingGroupID, studentID int64) error {
	gRows, err := s.db.Query(ctx, `SELECT cohort_id, phase, subject, kind FROM teaching_groups WHERE id = ?`, teachingGroupID)
	if err != nil {
		return err
	}
	if len(gRows.Values) == 0 {
		return ErrNotFound
	}
	cohortID := intValue(gRows.Values[0][0])
	phase := stringValue(gRows.Values[0][1])
	subject := stringValue(gRows.Values[0][2])
	kind := stringValue(gRows.Values[0][3])
	if kind != "walking" {
		return fmt.Errorf("仅走班教学班可显式写入 teaching_group_students")
	}
	now := s.now().Format(time.RFC3339Nano)
	_, err = s.db.Transaction(ctx, []sqlite.Statement{
		{
			SQL: `UPDATE teaching_group_students SET ended_at = ?
				WHERE student_id = ? AND cohort_id = ? AND phase = ? AND subject = ? AND ended_at IS NULL`,
			Args: []any{now, studentID, cohortID, phase, subject},
		},
		{
			SQL: `INSERT INTO teaching_group_students(teaching_group_id, student_id, cohort_id, phase, subject, started_at, ended_at)
				VALUES (?, ?, ?, ?, ?, ?, NULL)
				ON CONFLICT(teaching_group_id, student_id) DO UPDATE SET ended_at = NULL, started_at = excluded.started_at`,
			Args: []any{teachingGroupID, studentID, cohortID, phase, subject, now},
		},
	})
	return err
}

// ListCohortAssignments 返回指定年级与阶段（当前激活分期）下活跃的任课关系明细。
func (s *Store) ListCohortAssignments(ctx context.Context, cohortID int64, phase string) ([]TeachingAssignmentRow, error) {
	cohort, ph, err := s.resolveCohortPhaseScope(ctx, cohortID, EncodeStageID(cohortID, phase))
	if err != nil {
		return nil, err
	}
	rosterKey, err := s.ActiveRosterKey(ctx, cohort.ID, ph)
	if err != nil {
		return nil, err
	}
	return s.ListCohortAssignmentsForPeriod(ctx, cohort.ID, ph, rosterKey, "")
}

// ListCohortAssignmentsForPeriod 按指定年级、阶段、分期及可选学期返回任课关系明细；
// 当 term 为空时返回所有学期的活跃（或历史归档）任课；当 term 为 autumn/spring 时按该学期筛选。
func (s *Store) ListCohortAssignmentsForPeriod(ctx context.Context, cohortID int64, phase, rosterKey, term string) ([]TeachingAssignmentRow, error) {
	cohort, ph, err := s.resolveCohortPhaseScope(ctx, cohortID, EncodeStageID(cohortID, phase))
	if err != nil {
		return nil, err
	}
	where := `ta.cohort_id = ? AND ta.phase = ? AND tg.roster_key = ? AND (ta.status = 'active' OR ta.end_reason IN ('promoted','split','graduated'))`
	args := []any{cohort.ID, ph, rosterKey}
	if t := strings.TrimSpace(term); t != "" {
		where += ` AND (ta.term = ? OR ta.term = '')`
		args = append(args, t)
	}
	rows, err := s.db.Query(ctx, `SELECT ta.id, ta.cohort_id, ta.phase, ta.term, tg.roster_key, tg.id, tg.name, tg.kind,
		COALESCE(tg.admin_class_id, 0), COALESCE(c.name, tg.name), tg.subject,
		t.id, t.teacher_no, t.name, ta.role, ta.status
		FROM teaching_assignments ta
		JOIN teaching_groups tg ON tg.id = ta.teaching_group_id
		JOIN teachers t ON t.id = ta.teacher_id
		LEFT JOIN classes c ON c.id = tg.admin_class_id
		WHERE `+where+`
		ORDER BY tg.kind, c.name, tg.subject, ta.term, tg.name, t.name`, args...)
	if err != nil {
		return nil, err
	}
	out := make([]TeachingAssignmentRow, 0, len(rows.Values))
	for _, r := range rows.Values {
		out = append(out, TeachingAssignmentRow{
			ID:                intValue(r[0]),
			CohortID:          intValue(r[1]),
			Phase:             stringValue(r[2]),
			Term:              stringValue(r[3]),
			RosterKey:         stringValue(r[4]),
			TeachingGroupID:   intValue(r[5]),
			TeachingGroupName: stringValue(r[6]),
			GroupKind:         stringValue(r[7]),
			AdminClassID:      intValue(r[8]),
			ClassName:         stringValue(r[9]),
			Subject:           stringValue(r[10]),
			TeacherID:         intValue(r[11]),
			TeacherNo:         stringValue(r[12]),
			TeacherName:       stringValue(r[13]),
			Role:              stringValue(r[14]),
			Status:            stringValue(r[15]),
		})
	}
	return out, nil
}

// ListTeachingGroupStudents 返回走班教学班当前活跃在读学生列表。
func (s *Store) ListTeachingGroupStudents(ctx context.Context, teachingGroupID int64) ([]DataStudent, error) {
	rows, err := s.db.Query(ctx, `SELECT st.id, st.student_no, st.candidate_code, st.name, st.gender,
		st.cohort_id, COALESCE(st.current_class_id, 0), COALESCE(c.name, ''),
		st.current_track, st.elective_combo, st.foreign_lang, st.status,
		st.entry_total_score, st.previous_student_id,
		COALESCE(st.import_run_id, 0), st.source_sheet, st.source_row, st.note
		FROM teaching_group_students tgs
		JOIN students st ON st.id = tgs.student_id
		LEFT JOIN classes c ON c.id = st.current_class_id
		WHERE tgs.teaching_group_id = ? AND tgs.ended_at IS NULL
		ORDER BY st.student_no, st.id`, teachingGroupID)
	if err != nil {
		return nil, err
	}
	out := make([]DataStudent, 0, len(rows.Values))
	for _, r := range rows.Values {
		out = append(out, dataStudentFromRow(r, 0))
	}
	if err := s.attachStudentEntryScores(ctx, out); err != nil {
		return nil, err
	}
	return out, nil
}

// RemoveWalkingStudent 把学生从走班教学班移出（闭合当前走班映射）。
func (s *Store) RemoveWalkingStudent(ctx context.Context, teachingGroupID, studentID int64) error {
	now := s.now().Format(time.RFC3339Nano)
	_, err := s.db.Execute(ctx, `UPDATE teaching_group_students SET ended_at = ?
		WHERE teaching_group_id = ? AND student_id = ? AND ended_at IS NULL`,
		now, teachingGroupID, studentID)
	return err
}

func normalizeClassName(name string) string {
	return strings.TrimSpace(name)
}

func normalizeTrackValue(track string) string {
	switch strings.ToLower(strings.TrimSpace(track)) {
	case "physics", "物理", "物理类":
		return "physics"
	case "history", "历史", "历史类":
		return "history"
	case "common", "general", "通用", "全部", "all":
		return "common"
	default:
		return ""
	}
}
