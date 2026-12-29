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

	"tally/internal/school"
)

// CreateExam 新建一场考试及其覆盖的年级和考试学科设置。月考（monthly）按需创建考核，其余考试自动预建考核记录。
func (s *Store) CreateExam(ctx context.Context, input CreateExamInput) (Exam, error) {
	if input.AcademicYearStart < school.MinAcademicYear || input.AcademicYearStart > school.MaxAcademicYear {
		return Exam{}, fmt.Errorf("学年起始年份超出范围")
	}
	if input.Term != ExamTermFirst && input.Term != ExamTermSecond {
		return Exam{}, fmt.Errorf("学期类型无效 %q", input.Term)
	}
	switch input.ExamType {
	case ExamMonthly, ExamMidterm, ExamFinal, ExamMock, ExamGaokao:
	default:
		return Exam{}, fmt.Errorf("考试类型无效 %q", input.ExamType)
	}
	name := strings.TrimSpace(input.Name)
	if name == "" {
		return Exam{}, fmt.Errorf("考试名称不能为空")
	}
	if len(input.CohortIDs) == 0 {
		return Exam{}, fmt.Errorf("至少选择一个参加考试的级")
	}
	seq := input.Sequence
	if seq <= 0 {
		seq = 1
	}

	subjects, err := s.ListSubjects(ctx)
	if err != nil {
		return Exam{}, err
	}
	defaultPlan, err := s.EnsureDefaultPlan(ctx)
	if err != nil {
		return Exam{}, err
	}

	type cohortPrep struct {
		cohortID  int64
		phase     string
		rosterKey string
		subJSON   string
	}
	seenCohort := map[int64]bool{}
	var preps []cohortPrep
	for _, cid := range input.CohortIDs {
		if seenCohort[cid] {
			continue
		}
		seenCohort[cid] = true
		cohort, err := s.GetCohort(ctx, cid)
		if err != nil {
			return Exam{}, err
		}
		phase := cohort.CurrentPhase
		if idx := school.StageIndex(cohort.EnrollmentYear, input.AcademicYearStart); idx >= 1 && idx <= 3 {
			phase = school.StageKey(idx)
		} else if phase == PhaseGraduated {
			if input.ExamType == ExamGaokao {
				phase = ExamGaokao
			} else {
				phase = PhaseG3
			}
		}
		rk := RosterKeyDefault
		if input.RosterKeys != nil {
			if explicit, ok := input.RosterKeys[cid]; ok {
				rk = strings.TrimSpace(explicit)
			} else if ValidSchoolPhase(phase) {
				if activeRK, rkErr := s.ActiveRosterKey(ctx, cid, phase); rkErr == nil {
					rk = activeRK
				}
			}
		} else if ValidSchoolPhase(phase) {
			if activeRK, rkErr := s.ActiveRosterKey(ctx, cid, phase); rkErr == nil {
				rk = activeRK
			}
		}
		var list []ExamSubject
		marks := input.SubjectMarks[cid]
		for _, subj := range subjects {
			if !subj.HasExam {
				continue
			}
			if !subj.Enabled && marks == nil {
				continue
			}
			fullMark := subj.FullMark
			if override, ok := marks[subj.Key]; ok && override > 0 {
				fullMark = override
			} else if marks != nil {
				continue
			}
			list = append(list, ExamSubject{
				Subject:  subj.Key,
				FullMark: fullMark,
				Enabled:  true,
			})
		}
		rawSubs, err := json.Marshal(list)
		if err != nil {
			return Exam{}, err
		}
		preps = append(preps, cohortPrep{
			cohortID:  cid,
			phase:     phase,
			rosterKey: rk,
			subJSON:   string(rawSubs),
		})
	}

	dupRows, err := s.db.Query(ctx, `SELECT id FROM exams WHERE academic_year_start = ? AND term = ? AND exam_type = ? AND name = ?`,
		input.AcademicYearStart, input.Term, input.ExamType, name)
	if err != nil {
		return Exam{}, err
	}
	if len(dupRows.Values) > 0 {
		return Exam{}, ErrExamExists
	}

	now := s.now().Format(time.RFC3339Nano)
	res, err := s.db.Execute(ctx, `INSERT INTO exams(academic_year_start, term, exam_type, name, exam_date, sequence, status, created_at)
		VALUES (?, ?, ?, ?, ?, ?, 'draft', ?)`,
		input.AcademicYearStart, input.Term, input.ExamType, name, strings.TrimSpace(input.ExamDate), seq, now)
	if err != nil {
		return Exam{}, err
	}
	examID := res.LastInsertID

	var statements []sqlite.Statement
	for _, prep := range preps {
		statements = append(statements, sqlite.Statement{
			SQL:  `INSERT INTO exam_cohorts(exam_id, cohort_id, phase_at_exam, roster_key, subjects_json) VALUES (?, ?, ?, ?, ?)`,
			Args: []any{examID, prep.cohortID, prep.phase, prep.rosterKey, prep.subJSON},
		})
		if input.ExamType != ExamMonthly {
			statements = append(statements, sqlite.Statement{
				SQL: `INSERT INTO assessments(exam_cohort_id, plan_version_id, status, revision, created_at)
					SELECT id, ?, 'draft', 1, ? FROM exam_cohorts WHERE exam_id = ? AND cohort_id = ?`,
				Args: []any{defaultPlan.ID, now, examID, prep.cohortID},
			})
		}
	}
	statements = append(statements, bumpRevisionStatement(fmt.Sprintf("exam:%d", examID), now))
	if _, err := s.db.Transaction(ctx, statements); err != nil {
		return Exam{}, err
	}
	return s.GetExam(ctx, examID)
}

// AddExamCohorts 向已存在的考试批次追加尚未参试的级，并按全校启用学科满分自动预建考试学科与考核记录。
func (s *Store) AddExamCohorts(ctx context.Context, examID int64, cohortIDs []int64, subjectMarks map[int64]map[string]float64) (Exam, error) {
	exam, err := s.GetExam(ctx, examID)
	if err != nil {
		return Exam{}, err
	}
	existing := make(map[int64]bool, len(exam.Cohorts))
	for _, ec := range exam.Cohorts {
		existing[ec.CohortID] = true
	}
	subjects, err := s.ListSubjects(ctx)
	if err != nil {
		return Exam{}, err
	}
	defaultPlan, err := s.EnsureDefaultPlan(ctx)
	if err != nil {
		return Exam{}, err
	}

	now := s.now().Format(time.RFC3339Nano)
	seen := map[int64]bool{}
	var statements []sqlite.Statement
	for _, cid := range cohortIDs {
		if seen[cid] || existing[cid] {
			continue
		}
		seen[cid] = true
		cohort, err := s.GetCohort(ctx, cid)
		if err != nil {
			return Exam{}, err
		}
		phase := cohort.CurrentPhase
		if idx := school.StageIndex(cohort.EnrollmentYear, exam.AcademicYearStart); idx >= 1 && idx <= 3 {
			phase = school.StageKey(idx)
		} else if phase == PhaseGraduated {
			if exam.ExamType == ExamGaokao {
				phase = ExamGaokao
			} else {
				phase = PhaseG3
			}
		}
		var list []ExamSubject
		marks := subjectMarks[cid]
		for _, subj := range subjects {
			if !subj.HasExam {
				continue
			}
			if !subj.Enabled && marks == nil {
				continue
			}
			fullMark := subj.FullMark
			if override, ok := marks[subj.Key]; ok && override > 0 {
				fullMark = override
			} else if marks != nil {
				continue
			}
			list = append(list, ExamSubject{
				Subject:  subj.Key,
				FullMark: fullMark,
				Enabled:  true,
			})
		}
		rawSubs, err := json.Marshal(list)
		if err != nil {
			return Exam{}, err
		}
		rk := RosterKeyDefault
		if ValidSchoolPhase(phase) {
			if activeRK, rkErr := s.ActiveRosterKey(ctx, cid, phase); rkErr == nil {
				rk = activeRK
			}
		}
		statements = append(statements, sqlite.Statement{
			SQL:  `INSERT INTO exam_cohorts(exam_id, cohort_id, phase_at_exam, roster_key, subjects_json) VALUES (?, ?, ?, ?, ?)`,
			Args: []any{exam.ID, cid, phase, rk, string(rawSubs)},
		})
		if exam.ExamType != ExamMonthly {
			statements = append(statements, sqlite.Statement{
				SQL: `INSERT INTO assessments(exam_cohort_id, plan_version_id, status, revision, created_at)
					SELECT id, ?, 'draft', 1, ? FROM exam_cohorts WHERE exam_id = ? AND cohort_id = ?`,
				Args: []any{defaultPlan.ID, now, exam.ID, cid},
			})
		}
	}
	if len(statements) == 0 {
		return Exam{}, ErrExamExists
	}
	statements = append(statements, bumpRevisionStatement(fmt.Sprintf("exam:%d", exam.ID), now))
	if _, err := s.db.Transaction(ctx, statements); err != nil {
		return Exam{}, err
	}
	return s.GetExam(ctx, exam.ID)
}

// GetExam 读取单场考试及其覆盖的全部级详情。
func (s *Store) GetExam(ctx context.Context, examID int64) (Exam, error) {
	rows, err := s.db.Query(ctx, `SELECT id, academic_year_start, term, exam_type, name, exam_date, sequence, status, created_at
		FROM exams WHERE id = ?`, examID)
	if err != nil {
		return Exam{}, err
	}
	if len(rows.Values) == 0 {
		return Exam{}, ErrNotFound
	}
	exam, err := examFromRow(rows.Values[0])
	if err != nil {
		return Exam{}, err
	}
	cohorts, err := s.loadExamCohorts(ctx, exam.ID, exam.AcademicYearStart)
	if err != nil {
		return Exam{}, err
	}
	exam.Cohorts = cohorts
	return exam, nil
}

// ListExams 返回全部考试列表，按学年、时间倒序排列。
func (s *Store) ListExams(ctx context.Context) ([]Exam, error) {
	rows, err := s.db.Query(ctx, `SELECT id, academic_year_start, term, exam_type, name, exam_date, sequence, status, created_at
		FROM exams ORDER BY academic_year_start DESC, exam_date DESC, id DESC`)
	if err != nil {
		return nil, err
	}
	exams := make([]Exam, 0, len(rows.Values))
	examIDs := make([]int64, 0, len(rows.Values))
	yearByExam := make(map[int64]int, len(rows.Values))
	for _, row := range rows.Values {
		exam, err := examFromRow(row)
		if err != nil {
			return nil, err
		}
		examIDs = append(examIDs, exam.ID)
		yearByExam[exam.ID] = exam.AcademicYearStart
		exams = append(exams, exam)
	}
	if len(examIDs) > 0 {
		args := make([]any, 0, len(examIDs))
		for _, id := range examIDs {
			args = append(args, id)
		}
		cRows, err := s.db.Query(ctx, `SELECT ec.id, ec.exam_id, ec.cohort_id, ec.phase_at_exam,
			c.enrollment_year, c.graduation_year, ec.subjects_json, e.academic_year_start,
			(SELECT COUNT(*) FROM exam_scores es JOIN exam_participants ep ON ep.id = es.exam_participant_id WHERE ep.exam_cohort_id = ec.id),
			COALESCE((SELECT COUNT(*) FROM assessment_class_targets act JOIN assessments a ON a.id = act.assessment_id WHERE a.exam_cohort_id = ec.id), 0),
			ec.roster_key
			FROM exam_cohorts ec
			JOIN cohorts c ON c.id = ec.cohort_id
			JOIN exams e ON e.id = ec.exam_id
			WHERE ec.exam_id IN (`+placeholders(len(examIDs))+`) ORDER BY c.enrollment_year DESC`, args...)
		if err != nil {
			return nil, err
		}
		cohortsByExam := make(map[int64][]ExamCohort, len(examIDs))
		for _, cr := range cRows.Values {
			ec, err := examCohortFromRow(cr)
			if err != nil {
				return nil, err
			}
			if ec.AcademicYearStart == 0 {
				ec.AcademicYearStart = yearByExam[ec.ExamID]
			}
			cohortsByExam[ec.ExamID] = append(cohortsByExam[ec.ExamID], ec)
		}
		for i := range exams {
			exams[i].Cohorts = cohortsByExam[exams[i].ID]
		}
	}
	return exams, nil
}

// ListExamCohorts 返回一场考试下所有参考级及其阶段与统计信息。
func (s *Store) ListExamCohorts(ctx context.Context, examID int64) ([]ExamCohort, error) {
	return s.loadExamCohorts(ctx, examID, 0)
}

// GetExamCohort 读取一场考试中指定级的考核单元配置。
func (s *Store) GetExamCohort(ctx context.Context, examID, cohortID int64) (ExamCohort, error) {
	rows, err := s.db.Query(ctx, `SELECT ec.id, ec.exam_id, ec.cohort_id, ec.phase_at_exam,
		c.enrollment_year, c.graduation_year, ec.subjects_json, e.academic_year_start,
		(SELECT COUNT(*) FROM exam_scores es JOIN exam_participants ep ON ep.id = es.exam_participant_id WHERE ep.exam_cohort_id = ec.id),
		COALESCE((SELECT COUNT(*) FROM assessment_class_targets act JOIN assessments a ON a.id = act.assessment_id WHERE a.exam_cohort_id = ec.id), 0),
		ec.roster_key
		FROM exam_cohorts ec
		JOIN cohorts c ON c.id = ec.cohort_id
		JOIN exams e ON e.id = ec.exam_id
		WHERE ec.exam_id = ? AND ec.cohort_id = ?`, examID, cohortID)
	if err != nil {
		return ExamCohort{}, err
	}
	if len(rows.Values) == 0 {
		return ExamCohort{}, ErrExamCohort
	}
	return examCohortFromRow(rows.Values[0])
}

func (s *Store) loadExamCohorts(ctx context.Context, examID int64, academicYearStart int) ([]ExamCohort, error) {
	rows, err := s.db.Query(ctx, `SELECT ec.id, ec.exam_id, ec.cohort_id, ec.phase_at_exam,
		c.enrollment_year, c.graduation_year, ec.subjects_json, e.academic_year_start,
		(SELECT COUNT(*) FROM exam_scores es JOIN exam_participants ep ON ep.id = es.exam_participant_id WHERE ep.exam_cohort_id = ec.id),
		COALESCE((SELECT COUNT(*) FROM assessment_class_targets act JOIN assessments a ON a.id = act.assessment_id WHERE a.exam_cohort_id = ec.id), 0),
		ec.roster_key
		FROM exam_cohorts ec
		JOIN cohorts c ON c.id = ec.cohort_id
		JOIN exams e ON e.id = ec.exam_id
		WHERE ec.exam_id = ? ORDER BY c.enrollment_year DESC`, examID)
	if err != nil {
		return nil, err
	}
	cohorts := make([]ExamCohort, 0, len(rows.Values))
	for _, row := range rows.Values {
		ec, err := examCohortFromRow(row)
		if err != nil {
			return nil, err
		}
		if ec.AcademicYearStart == 0 {
			ec.AcademicYearStart = academicYearStart
		}
		cohorts = append(cohorts, ec)
	}
	return cohorts, nil
}

func examFromRow(row []any) (Exam, error) {
	createdAt, err := parseTime(row[8])
	if err != nil {
		return Exam{}, err
	}
	return Exam{
		ID:                intValue(row[0]),
		AcademicYearStart: int(intValue(row[1])),
		Term:              stringValue(row[2]),
		ExamType:          stringValue(row[3]),
		Name:              stringValue(row[4]),
		ExamDate:          stringValue(row[5]),
		Sequence:          int(intValue(row[6])),
		Status:            stringValue(row[7]),
		CreatedAt:         createdAt,
	}, nil
}

func examCohortFromRow(row []any) (ExamCohort, error) {
	cohortID := intValue(row[2])
	phase := stringValue(row[3])
	enrollYear := int(intValue(row[4]))
	var subs []ExamSubject
	if rawSubs := strings.TrimSpace(stringValue(row[6])); rawSubs != "" {
		if err := json.Unmarshal([]byte(rawSubs), &subs); err != nil {
			return ExamCohort{}, err
		}
	}
	enabledCnt := 0
	for _, sub := range subs {
		if sub.Enabled {
			enabledCnt++
		}
	}
	rosterKey := ""
	if len(row) > 10 {
		rosterKey = stringValue(row[10])
	}
	return ExamCohort{
		ID:                intValue(row[0]),
		ExamID:            intValue(row[1]),
		CohortID:          cohortID,
		StageID:           EncodeStageID(cohortID, phaseForStage(phase)),
		GradeLevelAtExam:  phase,
		RosterKey:         rosterKey,
		CohortName:        formatCohortLabel(enrollYear),
		EnrollmentYear:    enrollYear,
		GraduationYear:    int(intValue(row[5])),
		AcademicYearStart: int(intValue(row[7])),
		ScoreCount:        int(intValue(row[8])),
		SubjectCount:      enabledCnt,
		ClassTargetCount:  int(intValue(row[9])),
	}, nil
}

func phaseForStage(phase string) string {
	if phase == ExamGaokao || phase == PhaseGraduated {
		return PhaseG3
	}
	return phase
}

// ListExamSubjects 返回考试下指定年级的科目及满分配置（仅包含有考试成绩的学科）。
func (s *Store) ListExamSubjects(ctx context.Context, examID, cohortID int64) ([]ExamSubject, error) {
	rows, err := s.db.Query(ctx, `SELECT subjects_json FROM exam_cohorts WHERE exam_id = ? AND cohort_id = ?`, examID, cohortID)
	if err != nil {
		return nil, err
	}
	if len(rows.Values) == 0 {
		return nil, ErrExamCohort
	}
	var subs []ExamSubject
	if err := json.Unmarshal([]byte(stringValue(rows.Values[0][0])), &subs); err != nil {
		return nil, err
	}
	allSubs, err := s.ListSubjects(ctx)
	if err != nil {
		return nil, err
	}
	nonExam := make(map[string]bool, len(allSubs))
	for _, sub := range allSubs {
		if !sub.HasExam {
			nonExam[sub.Key] = true
		}
	}
	out := make([]ExamSubject, 0, len(subs))
	for _, sub := range subs {
		if nonExam[sub.Subject] {
			continue
		}
		sub.ExamID = examID
		sub.CohortID = cohortID
		out = append(out, sub)
	}
	return out, nil
}

// ListExamScoreSheet 按「一人一行」宽表结构分页查询学生总分、年级排名、选科类排名、班级排名及各科实考成绩。
func (s *Store) ListExamScoreSheet(ctx context.Context, filter ExamScoreSheetFilter) ([]ExamScoreSheetRow, int, error) {
	if filter.PageSize <= 0 {
		filter.PageSize = 100
	}
	if filter.Page < 0 {
		filter.Page = 0
	}
	ec, err := s.GetExamCohort(ctx, filter.ExamID, filter.CohortID)
	if err != nil {
		return nil, 0, err
	}
	where := []string{"ep.exam_cohort_id = ?"}
	args := []any{ec.ID}
	if tr := strings.TrimSpace(filter.Track); tr != "" {
		where = append(where, "ep.track_snapshot = ?")
		args = append(args, tr)
	}
	if filter.ClassID != 0 {
		where = append(where, "ep.class_id = ?")
		args = append(args, filter.ClassID)
	}
	if text := strings.TrimSpace(filter.Query); text != "" {
		where = append(where, "(st.student_no LIKE ? OR st.name LIKE ? OR ep.exam_no LIKE ? OR ep.candidate_no LIKE ? OR ep.class_name_snapshot LIKE ?)")
		like := "%" + text + "%"
		args = append(args, like, like, like, like, like)
	}
	if filter.Status == "abnormal" {
		where = append(where, `EXISTS (
			SELECT 1 FROM exam_scores es
			LEFT JOIN subjects subj ON subj."key" = es.subject
			WHERE es.exam_participant_id = ep.id AND COALESCE(subj.has_exam, 1) = 1
			AND (es.flag <> '' OR es.score IS NULL OR es.score <= 0)
		)`)
	}
	cond := strings.Join(where, " AND ")
	total, err := s.countQuery(ctx, `SELECT COUNT(*) FROM exam_participants ep
		JOIN students st ON st.id = ep.student_id
		WHERE `+cond, args...)
	if err != nil {
		return nil, 0, err
	}
	if total == 0 {
		return nil, 0, nil
	}
	sortDir := "DESC"
	if filter.SortAsc {
		sortDir = "ASC"
	}
	const displayNoExpr = `COALESCE(NULLIF(TRIM(ep.exam_no), ''), NULLIF(TRIM(ep.candidate_no), ''), NULLIF(TRIM(st.student_no), ''), '')`
	var orderExpr string
	var orderArgs []any
	sortBy := strings.TrimSpace(filter.SortBy)
	switch sortBy {
	case "", "total":
		orderExpr = fmt.Sprintf(`CASE WHEN ep.total_score IS NULL THEN 1 ELSE 0 END ASC, ep.total_score %s, COALESCE(ep.grade_rank, 999999) ASC, %s ASC, st.id ASC`, sortDir, displayNoExpr)
	case "student_no":
		orderExpr = fmt.Sprintf(`CASE WHEN %s = '' THEN 1 ELSE 0 END ASC, %s %s, ep.class_name_snapshot ASC, st.name ASC`, displayNoExpr, displayNoExpr, sortDir)
	case "class":
		orderExpr = fmt.Sprintf(`ep.class_name_snapshot %s, COALESCE(ep.class_rank, 999999) ASC, %s ASC`, sortDir, displayNoExpr)
	default:
		orderExpr = fmt.Sprintf(`CASE WHEN (SELECT es.score FROM exam_scores es WHERE es.exam_participant_id = ep.id AND es.subject = ?) IS NULL THEN 1 ELSE 0 END ASC,
			(SELECT es.score FROM exam_scores es WHERE es.exam_participant_id = ep.id AND es.subject = ?) %s,
			CASE WHEN ep.total_score IS NULL THEN 1 ELSE 0 END ASC, ep.total_score DESC, %s ASC`, sortDir, displayNoExpr)
		orderArgs = append(orderArgs, sortBy, sortBy)
	}
	qArgs := append(append([]any{}, args...), orderArgs...)
	qArgs = append(qArgs, filter.PageSize, filter.Page*filter.PageSize)
	rows, err := s.db.Query(ctx, `SELECT ep.id, ep.student_id, `+displayNoExpr+`, st.name,
		COALESCE(ep.class_id, 0), ep.class_name_snapshot, ep.track_snapshot,
		ep.total_score, COALESCE(ep.grade_rank, 0), COALESCE(ep.grade_total_count, 0),
		COALESCE(ep.track_rank, 0), COALESCE(ep.track_total_count, 0),
		COALESCE(ep.class_rank, 0), COALESCE(ep.class_total_count, 0)
		FROM exam_participants ep
		JOIN students st ON st.id = ep.student_id
		WHERE `+cond+` ORDER BY `+orderExpr+` LIMIT ? OFFSET ?`, qArgs...)
	if err != nil {
		return nil, 0, err
	}
	items := make([]ExamScoreSheetRow, 0, len(rows.Values))
	idxByPID := make(map[int64]int, len(rows.Values))
	pidArgs := make([]any, 0, len(rows.Values))
	placeholders := make([]string, 0, len(rows.Values))
	for _, r := range rows.Values {
		pid := intValue(r[0])
		tot, _ := nullableFloat(r[7])
		idxByPID[pid] = len(items)
		pidArgs = append(pidArgs, pid)
		placeholders = append(placeholders, "?")
		items = append(items, ExamScoreSheetRow{
			ParticipantID: pid,
			StudentID:     intValue(r[1]),
			StudentNo:     stringValue(r[2]),
			Name:          stringValue(r[3]),
			ClassID:       intValue(r[4]),
			ClassName:     stringValue(r[5]),
			Track:         stringValue(r[6]),
			TotalScore:    tot,
			GradeRank:     int(intValue(r[8])),
			GradeTotal:    int(intValue(r[9])),
			TrackRank:     int(intValue(r[10])),
			TrackTotal:    int(intValue(r[11])),
			ClassRank:     int(intValue(r[12])),
			ClassTotal:    int(intValue(r[13])),
			Scores:        map[string]*float64{},
			Flags:         map[string]string{},
		})
	}
	if len(pidArgs) > 0 {
		scRows, err := s.db.Query(ctx, `SELECT es.exam_participant_id, es.subject, es.score, es.flag
			FROM exam_scores es
			LEFT JOIN subjects subj ON subj."key" = es.subject
			WHERE es.exam_participant_id IN (`+strings.Join(placeholders, ",")+`)
			AND COALESCE(subj.has_exam, 1) = 1`, pidArgs...)
		if err != nil {
			return nil, 0, err
		}
		for _, r := range scRows.Values {
			pid := intValue(r[0])
			idx, ok := idxByPID[pid]
			if !ok {
				continue
			}
			subj := stringValue(r[1])
			sc, _ := nullableFloat(r[2])
			fl := strings.TrimSpace(stringValue(r[3]))
			items[idx].Scores[subj] = sc
			if fl != "" {
				items[idx].Flags[subj] = fl
				items[idx].HasAbnormal = true
			} else if sc == nil || *sc <= 0 {
				items[idx].HasAbnormal = true
			}
		}
	}
	return items, total, nil
}

// ListExamScores 按条件分页读取单科成绩及单科排名快照。
func (s *Store) ListExamScores(ctx context.Context, filter ExamScoreFilter) ([]ExamScoreRow, int, error) {
	if filter.PageSize <= 0 {
		filter.PageSize = 200
	}
	if filter.Page < 0 {
		filter.Page = 0
	}
	ec, err := s.GetExamCohort(ctx, filter.ExamID, filter.CohortID)
	if err != nil {
		return nil, 0, err
	}
	where := []string{"ep.exam_cohort_id = ?", "COALESCE(subj.has_exam, 1) = 1"}
	args := []any{ec.ID}
	if filter.Subject != "" {
		where = append(where, "es.subject = ?")
		args = append(args, filter.Subject)
	}
	if filter.ClassID != 0 {
		where = append(where, "ep.class_id = ?")
		args = append(args, filter.ClassID)
	}
	if text := strings.TrimSpace(filter.Query); text != "" {
		where = append(where, "(st.student_no LIKE ? OR st.name LIKE ? OR ep.class_name_snapshot LIKE ?)")
		like := "%" + text + "%"
		args = append(args, like, like, like)
	}
	cond := strings.Join(where, " AND ")
	total, err := s.countQuery(ctx, `SELECT COUNT(*) FROM exam_scores es
		JOIN exam_participants ep ON ep.id = es.exam_participant_id
		JOIN students st ON st.id = ep.student_id
		LEFT JOIN subjects subj ON subj."key" = es.subject
		WHERE `+cond, args...)
	if err != nil {
		return nil, 0, err
	}
	qArgs := append(append([]any{}, args...), filter.PageSize, filter.Page*filter.PageSize)
	rows, err := s.db.Query(ctx, `SELECT ep.student_id, st.student_no, st.name,
		COALESCE(ep.class_id, 0), ep.class_name_snapshot, es.subject, es.score, es.flag,
		es.teaching_group_id_snapshot, es.subject_grade_rank, es.subject_class_rank,
		COALESCE(es.import_run_id, 0), es.source_sheet, es.source_row
		FROM exam_scores es
		JOIN exam_participants ep ON ep.id = es.exam_participant_id
		JOIN students st ON st.id = ep.student_id
		LEFT JOIN subjects subj ON subj."key" = es.subject
		WHERE `+cond+` ORDER BY ep.class_name_snapshot, st.name, es.subject LIMIT ? OFFSET ?`, qArgs...)
	if err != nil {
		return nil, 0, err
	}
	items := make([]ExamScoreRow, 0, len(rows.Values))
	for _, r := range rows.Values {
		score, _ := nullableFloat(r[6])
		var tgID *int64
		if v, ok := nullableInt64(r[8]); ok {
			tgID = &v
		}
		items = append(items, ExamScoreRow{
			StudentID:             intValue(r[0]),
			StudentNo:             stringValue(r[1]),
			Name:                  stringValue(r[2]),
			ClassID:               intValue(r[3]),
			ClassName:             stringValue(r[4]),
			Subject:               stringValue(r[5]),
			Score:                 score,
			Flag:                  stringValue(r[7]),
			TeachingGroupSnapshot: tgID,
			SubjectGradeRank:      nullableIntPtr(r[9]),
			SubjectClassRank:      nullableIntPtr(r[10]),
			ImportRunID:           intValue(r[11]),
			SourceSheet:           stringValue(r[12]),
			SourceRow:             int(intValue(r[13])),
		})
	}
	return items, total, nil
}

// ExamScoreSummaries 汇总一场考试中各个科目的实考人数、缺考与均分极值。
func (s *Store) ExamScoreSummaries(ctx context.Context, examID, cohortID int64) ([]ExamScoreSummary, error) {
	ec, err := s.GetExamCohort(ctx, examID, cohortID)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `SELECT es.subject,
		COALESCE(SUM(CASE WHEN es.score IS NOT NULL AND es.score > 0 AND es.flag = '' THEN 1 ELSE 0 END), 0),
		COALESCE(SUM(CASE WHEN es.score IS NULL OR es.score <= 0 OR es.flag <> '' THEN 1 ELSE 0 END), 0),
		COALESCE(AVG(CASE WHEN es.score IS NOT NULL AND es.score > 0 AND es.flag = '' THEN es.score END), 0),
		COALESCE(MIN(CASE WHEN es.score IS NOT NULL AND es.score > 0 AND es.flag = '' THEN es.score END), 0),
		COALESCE(MAX(CASE WHEN es.score IS NOT NULL AND es.score > 0 AND es.flag = '' THEN es.score END), 0)
		FROM exam_scores es
		JOIN exam_participants ep ON ep.id = es.exam_participant_id
		LEFT JOIN subjects subj ON subj."key" = es.subject
		WHERE ep.exam_cohort_id = ? AND COALESCE(subj.has_exam, 1) = 1
		GROUP BY es.subject ORDER BY es.subject`, ec.ID)
	if err != nil {
		return nil, err
	}
	out := make([]ExamScoreSummary, 0, len(rows.Values))
	for _, r := range rows.Values {
		out = append(out, ExamScoreSummary{
			Subject: stringValue(r[0]),
			Count:   int(intValue(r[1])),
			Missing: int(intValue(r[2])),
			Average: floatValue(r[3]),
			Minimum: floatValue(r[4]),
			Maximum: floatValue(r[5]),
		})
	}
	return out, nil
}

// ExamScoreBands 统计所有已录入科目的成绩分段人数分布。
func (s *Store) ExamScoreBands(ctx context.Context, examID, cohortID int64) ([]ExamScoreBand, error) {
	ec, err := s.GetExamCohort(ctx, examID, cohortID)
	if err != nil {
		return nil, err
	}
	subs, err := s.ListExamSubjects(ctx, examID, cohortID)
	if err != nil {
		return nil, err
	}
	fullMarkMap := map[string]float64{}
	for _, sub := range subs {
		if sub.FullMark > 0 {
			fullMarkMap[sub.Subject] = sub.FullMark
		}
	}
	rows, err := s.db.Query(ctx, `SELECT es.subject, es.score FROM exam_scores es
		JOIN exam_participants ep ON ep.id = es.exam_participant_id
		LEFT JOIN subjects subj ON subj."key" = es.subject
		WHERE ep.exam_cohort_id = ? AND COALESCE(subj.has_exam, 1) = 1 AND es.score IS NOT NULL AND es.score > 0 AND es.flag = ''
		ORDER BY es.subject`, ec.ID)
	if err != nil {
		return nil, err
	}
	bySubj := map[string][]float64{}
	var subjOrder []string
	for _, r := range rows.Values {
		subj := stringValue(r[0])
		if _, exists := bySubj[subj]; !exists {
			subjOrder = append(subjOrder, subj)
		}
		bySubj[subj] = append(bySubj[subj], floatValue(r[1]))
	}
	var bands []ExamScoreBand
	for _, subj := range subjOrder {
		fullMark := 100.0
		if fm := fullMarkMap[subj]; fm > 0 {
			fullMark = fm
		}
		step := 10.0
		if fullMark >= 140 {
			step = 15.0
		}
		buckets := int(math.Ceil(fullMark / step))
		if buckets <= 0 {
			buckets = 10
		}
		counts := make([]int, buckets)
		for _, val := range bySubj[subj] {
			idx := int(val / step)
			if idx >= buckets {
				idx = buckets - 1
			}
			if idx < 0 {
				idx = 0
			}
			counts[idx]++
		}
		for i := 0; i < buckets; i++ {
			lower := float64(i) * step
			upper := math.Min(fullMark, lower+step)
			bands = append(bands, ExamScoreBand{
				Subject: subj,
				Lower:   lower,
				Upper:   upper,
				Count:   counts[i],
			})
		}
	}
	return bands, nil
}

// ExamClassAverages 返回各行政班在考试各科目的均分。
func (s *Store) ExamClassAverages(ctx context.Context, examID, cohortID int64) ([]ExamClassAverage, error) {
	ec, err := s.GetExamCohort(ctx, examID, cohortID)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `SELECT es.subject, COALESCE(ep.class_id, 0), ep.class_name_snapshot,
		COUNT(*), AVG(es.score)
		FROM exam_scores es
		JOIN exam_participants ep ON ep.id = es.exam_participant_id
		LEFT JOIN subjects subj ON subj."key" = es.subject
		WHERE ep.exam_cohort_id = ? AND COALESCE(subj.has_exam, 1) = 1 AND es.score IS NOT NULL AND es.score > 0 AND es.flag = ''
		GROUP BY es.subject, ep.class_id, ep.class_name_snapshot
		ORDER BY es.subject, ep.class_name_snapshot`, ec.ID)
	if err != nil {
		return nil, err
	}
	out := make([]ExamClassAverage, 0, len(rows.Values))
	for _, r := range rows.Values {
		out = append(out, ExamClassAverage{
			Subject:   stringValue(r[0]),
			ClassID:   intValue(r[1]),
			ClassName: stringValue(r[2]),
			Count:     int(intValue(r[3])),
			Average:   floatValue(r[4]),
		})
	}
	return out, nil
}

// ListExamSubjectCutoffs 读取考试各科各档位分数线（仅包含参与考核的学科）。
func (s *Store) ListExamSubjectCutoffs(ctx context.Context, examID, cohortID int64) ([]SubjectCutoff, error) {
	ec, err := s.GetExamCohort(ctx, examID, cohortID)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `SELECT ec."key", ec.tier_key, ec.track, ec.variant, ec.cutoff
		FROM exam_cutoffs ec
		LEFT JOIN subjects subj ON subj."key" = ec."key"
		WHERE ec.exam_cohort_id = ? AND ec.kind = 'subject' AND COALESCE(subj.assessed, 1) = 1
		ORDER BY ec."key", ec.tier_key, ec.track, ec.variant`, ec.ID)
	if err != nil {
		return nil, err
	}
	out := make([]SubjectCutoff, 0, len(rows.Values))
	for _, r := range rows.Values {
		v := floatValue(r[4])
		out = append(out, SubjectCutoff{
			Subject: stringValue(r[0]),
			TierKey: stringValue(r[1]),
			Track:   stringValue(r[2]),
			Variant: stringValue(r[3]),
			Value:   v,
			Cutoff:  v,
		})
	}
	return out, nil
}

// ListExamTierCutoffs 读取考试总分各档位分数线。
func (s *Store) ListExamTierCutoffs(ctx context.Context, examID, cohortID int64) ([]TierCutoff, error) {
	ec, err := s.GetExamCohort(ctx, examID, cohortID)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `SELECT "key", track, cutoff FROM exam_cutoffs
		WHERE exam_cohort_id = ? AND kind = 'tier' ORDER BY "key", track`, ec.ID)
	if err != nil {
		return nil, err
	}
	out := make([]TierCutoff, 0, len(rows.Values))
	for _, r := range rows.Values {
		v := floatValue(r[2])
		out = append(out, TierCutoff{
			TierKey: stringValue(r[0]),
			Track:   stringValue(r[1]),
			Value:   v,
			Cutoff:  v,
		})
	}
	return out, nil
}

// SaveExamCutoffs 原子替换一场考试指定年级的全部总分与单科各档位分数线，并标记对应考核为需重算。
func (s *Store) SaveExamCutoffs(ctx context.Context, examID, cohortID int64, subjectCutoffs []SubjectCutoff, tierCutoffs []TierCutoff) error {
	ec, err := s.GetExamCohort(ctx, examID, cohortID)
	if err != nil {
		return err
	}
	assessedSubjects, err := s.assessedSubjectFullMarksMap(ctx)
	if err != nil {
		return err
	}
	stmts := []sqlite.Statement{
		{SQL: `DELETE FROM exam_cutoffs WHERE exam_cohort_id = ?`, Args: []any{ec.ID}},
	}
	for _, c := range tierCutoffs {
		val := c.Value
		if val == 0 {
			val = c.Cutoff
		}
		if math.IsNaN(val) || math.IsInf(val, 0) || val <= 0 {
			continue
		}
		tierKey := strings.TrimSpace(c.TierKey)
		track := strings.TrimSpace(c.Track)
		if tierKey == "" || track == "" {
			continue
		}
		stmts = append(stmts, sqlite.Statement{
			SQL: `INSERT INTO exam_cutoffs(exam_cohort_id, kind, "key", tier_key, track, variant, cutoff)
				VALUES (?, 'tier', ?, ?, ?, '', ?)
				ON CONFLICT(exam_cohort_id, kind, "key", tier_key, track, variant) DO UPDATE SET cutoff = excluded.cutoff`,
			Args: []any{ec.ID, tierKey, tierKey, track, val},
		})
	}
	for _, c := range subjectCutoffs {
		val := c.Value
		if val == 0 {
			val = c.Cutoff
		}
		if math.IsNaN(val) || math.IsInf(val, 0) || val <= 0 {
			continue
		}
		subj := strings.TrimSpace(c.Subject)
		maxMark, ok := assessedSubjects[subj]
		if !ok {
			continue
		}
		if maxMark > 0 && val > maxMark {
			return fmt.Errorf("学科 %s 分数线 %.1f 超出满分 %.1f", subj, val, maxMark)
		}
		tierKey := strings.TrimSpace(c.TierKey)
		if tierKey == "" {
			tierKey = "undergraduate"
		}
		track := strings.TrimSpace(c.Track)
		if track == "" {
			continue
		}
		stmts = append(stmts, sqlite.Statement{
			SQL: `INSERT INTO exam_cutoffs(exam_cohort_id, kind, "key", tier_key, track, variant, cutoff)
				VALUES (?, 'subject', ?, ?, ?, ?, ?)
				ON CONFLICT(exam_cohort_id, kind, "key", tier_key, track, variant) DO UPDATE SET cutoff = excluded.cutoff`,
			Args: []any{ec.ID, subj, tierKey, track, strings.TrimSpace(c.Variant), val},
		})
	}
	if _, err := s.db.Transaction(ctx, stmts); err != nil {
		return err
	}
	if ac, aErr := s.AssessmentForExamCohort(ctx, ec.ID); aErr == nil && ac.ID > 0 {
		return s.markAssessmentStale(ctx, 0, ac.ID)
	}
	return nil
}

// ExamCutoffImpacts 计算总分各档位及各科各档位分数线下的达线人数与占比。
func (s *Store) ExamCutoffImpacts(ctx context.Context, examID, cohortID int64) ([]ExamCutoffImpact, error) {
	ec, err := s.GetExamCohort(ctx, examID, cohortID)
	if err != nil {
		return nil, err
	}
	tierCutoffs, err := s.ListExamTierCutoffs(ctx, examID, cohortID)
	if err != nil {
		return nil, err
	}
	subjCutoffs, err := s.ListExamSubjectCutoffs(ctx, examID, cohortID)
	if err != nil {
		return nil, err
	}
	out := make([]ExamCutoffImpact, 0, len(tierCutoffs)+len(subjCutoffs))
	for _, c := range tierCutoffs {
		trackCond := `ep.track_snapshot = ?`
		args := []any{c.Value, ec.ID, c.Track}
		if c.Track == "common" {
			trackCond = `(ep.track_snapshot = '' OR ep.track_snapshot = 'common')`
			args = []any{c.Value, ec.ID}
		}
		rows, err := s.db.Query(ctx, `SELECT
			COUNT(*),
			COALESCE(SUM(CASE WHEN ep.total_score >= ? THEN 1 ELSE 0 END), 0)
			FROM exam_participants ep
			WHERE ep.exam_cohort_id = ? AND `+trackCond+`
			AND ep.is_valid_for_calc = 1 AND ep.total_score IS NOT NULL AND ep.total_score > 0`,
			args...)
		if err != nil {
			return nil, err
		}
		rostered, reached := 0, 0
		if len(rows.Values) > 0 {
			rostered = int(intValue(rows.Values[0][0]))
			reached = int(intValue(rows.Values[0][1]))
		}
		ratio := 0.0
		if rostered > 0 {
			ratio = float64(reached) / float64(rostered)
		}
		out = append(out, ExamCutoffImpact{
			Kind:         "tier",
			Subject:      "total",
			TierKey:      c.TierKey,
			Track:        c.Track,
			Cutoff:       c.Value,
			Rostered:     rostered,
			Reached:      reached,
			ReachedRatio: ratio,
		})
	}
	for _, c := range subjCutoffs {
		trackCond := `ep.track_snapshot = ?`
		args := []any{c.Value, ec.ID, c.Subject, c.Track}
		if c.Track == "common" {
			trackCond = `(ep.track_snapshot = '' OR ep.track_snapshot = 'common')`
			args = []any{c.Value, ec.ID, c.Subject}
		}
		rows, err := s.db.Query(ctx, `SELECT
			COUNT(*),
			COALESCE(SUM(CASE WHEN es.score >= ? THEN 1 ELSE 0 END), 0)
			FROM exam_scores es
			JOIN exam_participants ep ON ep.id = es.exam_participant_id
			WHERE ep.exam_cohort_id = ? AND es.subject = ? AND `+trackCond+`
			AND ep.is_valid_for_calc = 1 AND es.score IS NOT NULL AND es.score > 0 AND es.flag = ''`,
			args...)
		if err != nil {
			return nil, err
		}
		rostered, reached := 0, 0
		if len(rows.Values) > 0 {
			rostered = int(intValue(rows.Values[0][0]))
			reached = int(intValue(rows.Values[0][1]))
		}
		ratio := 0.0
		if rostered > 0 {
			ratio = float64(reached) / float64(rostered)
		}
		out = append(out, ExamCutoffImpact{
			Kind:         "subject",
			Subject:      c.Subject,
			TierKey:      c.TierKey,
			Track:        c.Track,
			Cutoff:       c.Value,
			Rostered:     rostered,
			Reached:      reached,
			ReachedRatio: ratio,
		})
	}
	return out, nil
}

// UpdateExamParticipantTrack 修改考生在单场考试内的选科类别，并原子重算排名快照。
func (s *Store) UpdateExamParticipantTrack(ctx context.Context, examID, cohortID, studentID int64, track string) error {
	ec, err := s.GetExamCohort(ctx, examID, cohortID)
	if err != nil {
		return err
	}
	norm := normalizeTrackValue(track)
	if norm == "" {
		return fmt.Errorf("无效选科类别 %q", track)
	}
	if _, err := s.db.Execute(ctx, `UPDATE exam_participants SET track_snapshot = ?
		WHERE exam_cohort_id = ? AND student_id = ?`, norm, ec.ID, studentID); err != nil {
		return err
	}
	if err := s.recomputeExamCohortRanks(ctx, ec.ID); err != nil {
		return err
	}
	return s.markAssessmentStale(ctx, ec.ID)
}

// UpdateExamScore 修改单个考生的单科成绩或标记，并原子重算该考试的排名快照。
func (s *Store) UpdateExamScore(ctx context.Context, examID, cohortID, studentID int64, subject string, score *float64, flag string) error {
	flag = strings.TrimSpace(flag)
	switch flag {
	case "", "absent", "violation", "cheating", "invalid", "not_selected":
	default:
		return fmt.Errorf("无效成绩标记 %q", flag)
	}
	ec, err := s.GetExamCohort(ctx, examID, cohortID)
	if err != nil {
		return err
	}
	if score != nil {
		if math.IsNaN(*score) || math.IsInf(*score, 0) {
			return fmt.Errorf("成绩必须是有限数值")
		}
		fullMark := 150.0
		foundSubj := false
		if subs, sErr := s.ListExamSubjects(ctx, examID, cohortID); sErr == nil {
			for _, sub := range subs {
				if sub.Subject == subject {
					fullMark = sub.FullMark
					foundSubj = true
					break
				}
			}
		}
		if !foundSubj {
			if marks, mErr := s.assessedSubjectFullMarksMap(ctx); mErr == nil {
				if fm, ok := marks[subject]; ok {
					fullMark = fm
				}
			}
		}
		if *score < 0 || *score > fullMark {
			return fmt.Errorf("成绩 %.2f 超出学科满分 %.0f 范围", *score, fullMark)
		}
	}
	pRows, err := s.db.Query(ctx, `SELECT id, COALESCE(class_id, 0) FROM exam_participants
		WHERE exam_cohort_id = ? AND student_id = ?`, ec.ID, studentID)
	if err != nil {
		return err
	}
	if len(pRows.Values) == 0 {
		return ErrNotFound
	}
	partID := intValue(pRows.Values[0][0])
	classID := intValue(pRows.Values[0][1])
	phase := phaseForStage(ec.GradeLevelAtExam)
	tgID := s.resolveStudentSubjectTeachingGroup(ctx, cohortID, phase, studentID, classID, subject)

	if _, err := s.db.Execute(ctx, `INSERT INTO exam_scores(
		exam_participant_id, subject, score, flag, teaching_group_id_snapshot)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(exam_participant_id, subject) DO UPDATE SET
			score = excluded.score,
			flag = excluded.flag,
			teaching_group_id_snapshot = COALESCE(excluded.teaching_group_id_snapshot, exam_scores.teaching_group_id_snapshot)`,
		partID, subject, optionalFloat(score), strings.TrimSpace(flag), nullableID(tgID)); err != nil {
		return err
	}
	if err := s.recomputeExamCohortRanks(ctx, ec.ID); err != nil {
		return err
	}
	return s.markAssessmentStale(ctx, ec.ID)
}

// RecomputeExamRanks 预计算一场考试中某届的总分与全年级/全选科/全班/单科排名快照（同事务写入）。
func (s *Store) RecomputeExamRanks(ctx context.Context, examID, cohortID int64) error {
	ec, err := s.GetExamCohort(ctx, examID, cohortID)
	if err != nil {
		return err
	}
	return s.recomputeExamCohortRanks(ctx, ec.ID)
}

func (s *Store) recomputeExamCohortRanks(ctx context.Context, examCohortID int64) error {
	pRows, err := s.db.Query(ctx, `SELECT id, COALESCE(class_id, 0), track_snapshot, status_snapshot, total_score, is_valid_for_calc
		FROM exam_participants WHERE exam_cohort_id = ? ORDER BY id`, examCohortID)
	if err != nil {
		return err
	}
	if len(pRows.Values) == 0 {
		return nil
	}
	type partInfo struct {
		id       int64
		classID  int64
		track    string
		valid    bool
		total    *float64
		scoreSum float64
		scoreCnt int
	}
	parts := make(map[int64]*partInfo, len(pRows.Values))
	partOrder := make([]int64, 0, len(pRows.Values))
	for _, r := range pRows.Values {
		id := intValue(r[0])
		tot, _ := nullableFloat(r[4])
		valid := intValue(r[5]) != 0 && isParticipantValidStatus(stringValue(r[3]))
		parts[id] = &partInfo{
			id:      id,
			classID: intValue(r[1]),
			track:   stringValue(r[2]),
			valid:   valid,
			total:   tot,
		}
		partOrder = append(partOrder, id)
	}

	sRows, err := s.db.Query(ctx, `SELECT es.id, es.exam_participant_id, es.subject, es.score, es.flag
		FROM exam_scores es
		JOIN exam_participants ep ON ep.id = es.exam_participant_id
		WHERE ep.exam_cohort_id = ?`, examCohortID)
	if err != nil {
		return err
	}
	type scoreItem struct {
		id      int64
		partID  int64
		subject string
		score   float64
		classID int64
		valid   bool
	}
	var allScores []scoreItem
	var resetScores []int64
	for _, r := range sRows.Values {
		sid := intValue(r[0])
		pid := intValue(r[1])
		subj := stringValue(r[2])
		val, hasVal := nullableFloat(r[3])
		flag := stringValue(r[4])
		p := parts[pid]
		if hasVal && val != nil && *val > 0 && flag == "" && p != nil {
			p.scoreSum += *val
			p.scoreCnt++
			if p.valid {
				allScores = append(allScores, scoreItem{
					id: sid, partID: pid, subject: subj, score: *val, classID: p.classID, valid: true,
				})
				continue
			}
		}
		resetScores = append(resetScores, sid)
	}

	// 若未单独提供导入总分且已有各科成绩，按各科有效成绩累计 total_score。
	var validTotals []*partInfo
	for _, pid := range partOrder {
		p := parts[pid]
		if p.total == nil && p.scoreCnt > 0 {
			sum := p.scoreSum
			p.total = &sum
		}
		if p.valid && p.total != nil && *p.total > 0 {
			validTotals = append(validTotals, p)
		}
	}

	gradeRanks, gradeTotal := competitionRanksAny(validTotals, func(p *partInfo) int64 { return p.id }, func(p *partInfo) float64 { return *p.total })
	trackGroups := map[string][]*partInfo{}
	classGroups := map[int64][]*partInfo{}
	for _, p := range validTotals {
		if p.track != "" {
			trackGroups[p.track] = append(trackGroups[p.track], p)
		}
		if p.classID > 0 {
			classGroups[p.classID] = append(classGroups[p.classID], p)
		}
	}
	trackRanks := map[int64]int{}
	trackTotals := map[int64]int{}
	for _, group := range trackGroups {
		rMap, tot := competitionRanksAny(group, func(p *partInfo) int64 { return p.id }, func(p *partInfo) float64 { return *p.total })
		for pid, rk := range rMap {
			trackRanks[pid] = rk
			trackTotals[pid] = tot
		}
	}
	classRanks := map[int64]int{}
	classTotals := map[int64]int{}
	for _, group := range classGroups {
		rMap, tot := competitionRanksAny(group, func(p *partInfo) int64 { return p.id }, func(p *partInfo) float64 { return *p.total })
		for pid, rk := range rMap {
			classRanks[pid] = rk
			classTotals[pid] = tot
		}
	}

	var statements []sqlite.Statement
	for _, pid := range partOrder {
		p := parts[pid]
		var gr, gt, tr, tt, cr, ct any
		if rk, ok := gradeRanks[pid]; ok {
			gr, gt = rk, gradeTotal
		}
		if rk, ok := trackRanks[pid]; ok {
			tr, tt = rk, trackTotals[pid]
		}
		if rk, ok := classRanks[pid]; ok {
			cr, ct = rk, classTotals[pid]
		}
		statements = append(statements, sqlite.Statement{
			SQL: `UPDATE exam_participants
				SET total_score = ?, grade_rank = ?, grade_total_count = ?,
					track_rank = ?, track_total_count = ?, class_rank = ?, class_total_count = ?
				WHERE id = ?`,
			Args: []any{optionalFloat(p.total), gr, gt, tr, tt, cr, ct, pid},
		})
	}

	// 单科年级排名与班级排名。
	bySubject := map[string][]scoreItem{}
	for _, item := range allScores {
		bySubject[item.subject] = append(bySubject[item.subject], item)
	}
	subjGradeRank := map[int64]int{}
	subjClassRank := map[int64]int{}
	for _, group := range bySubject {
		ptrs := make([]*scoreItem, len(group))
		byClass := map[int64][]*scoreItem{}
		for i := range group {
			ptrs[i] = &group[i]
			if group[i].classID > 0 {
				byClass[group[i].classID] = append(byClass[group[i].classID], &group[i])
			}
		}
		gMap, _ := competitionRanksAny(ptrs, func(item *scoreItem) int64 { return item.id }, func(item *scoreItem) float64 { return item.score })
		for id, rk := range gMap {
			subjGradeRank[id] = rk
		}
		for _, cGroup := range byClass {
			cMap, _ := competitionRanksAny(cGroup, func(item *scoreItem) int64 { return item.id }, func(item *scoreItem) float64 { return item.score })
			for id, rk := range cMap {
				subjClassRank[id] = rk
			}
		}
	}
	for _, item := range allScores {
		var cr any
		if rk, ok := subjClassRank[item.id]; ok {
			cr = rk
		}
		statements = append(statements, sqlite.Statement{
			SQL:  `UPDATE exam_scores SET subject_grade_rank = ?, subject_class_rank = ? WHERE id = ?`,
			Args: []any{subjGradeRank[item.id], cr, item.id},
		})
	}
	for _, sid := range resetScores {
		statements = append(statements, sqlite.Statement{
			SQL:  `UPDATE exam_scores SET subject_grade_rank = NULL, subject_class_rank = NULL WHERE id = ?`,
			Args: []any{sid},
		})
	}

	if len(validTotals) > 0 || len(allScores) > 0 {
		statements = append(statements, sqlite.Statement{
			SQL: `UPDATE exams SET status = 'scored'
				WHERE id = (SELECT exam_id FROM exam_cohorts WHERE id = ?) AND status = 'draft'`,
			Args: []any{examCohortID},
		})
	}

	_, err = s.db.Transaction(ctx, statements)
	return err
}

// ArchiveExam 将考试状态更新为已归档并推进修订号。
func (s *Store) ArchiveExam(ctx context.Context, examID int64) error {
	if _, err := s.GetExam(ctx, examID); err != nil {
		return err
	}
	now := s.now().Format(time.RFC3339Nano)
	_, err := s.db.Transaction(ctx, []sqlite.Statement{
		{
			SQL:  `UPDATE exams SET status = 'archived' WHERE id = ?`,
			Args: []any{examID},
		},
		bumpRevisionStatement(fmt.Sprintf("exam:%d", examID), now),
		auditLogStatement("archive_exam", "exam", examID, map[string]any{"status": "archived"}, now),
	})
	return err
}

func competitionRanksAny[T any](items []T, idFn func(T) int64, scoreFn func(T) float64) (map[int64]int, int) {
	sorted := append([]T(nil), items...)
	sort.Slice(sorted, func(i, j int) bool {
		return scoreFn(sorted[i]) > scoreFn(sorted[j])
	})
	ranks := make(map[int64]int, len(sorted))
	for i, item := range sorted {
		rank := i + 1
		if i > 0 && math.Abs(scoreFn(sorted[i-1])-scoreFn(item)) < 1e-9 {
			rank = ranks[idFn(sorted[i-1])]
		}
		ranks[idFn(item)] = rank
	}
	return ranks, len(sorted)
}

// ExamQualityIssues 返回一场考试中某个年级的质量检查结果。
func (s *Store) ExamQualityIssues(ctx context.Context, examID, cohortID int64) ([]ExamQualityIssue, error) {
	_, issues, err := s.ExamPrep(ctx, examID, cohortID)
	if err != nil {
		return nil, err
	}
	return issues, nil
}

// ExamPrep 返回考试某个年级的考前就绪检查与质量问题详情。
func (s *Store) ExamPrep(ctx context.Context, examID, cohortID int64) (ExamPrepSummary, []ExamQualityIssue, error) {
	exam, err := s.GetExam(ctx, examID)
	if err != nil {
		return ExamPrepSummary{}, nil, err
	}
	ec, err := s.GetExamCohort(ctx, examID, cohortID)
	if err != nil {
		return ExamPrepSummary{}, nil, err
	}
	phase := phaseForStage(ec.GradeLevelAtExam)
	classCnt, err := s.countQuery(ctx, `SELECT COUNT(*) FROM classes WHERE cohort_id = ? AND phase = ? AND roster_key = ?`, cohortID, phase, ec.RosterKey)
	if err != nil {
		return ExamPrepSummary{}, nil, err
	}
	hasCommonCutoff, err := s.countQuery(ctx, `SELECT COUNT(*) FROM exam_cutoffs WHERE exam_cohort_id = ? AND track = 'common'`, ec.ID)
	if err != nil {
		return ExamPrepSummary{}, nil, err
	}
	splitClasses, err := s.countQuery(ctx, `SELECT COUNT(*) FROM classes WHERE cohort_id = ? AND phase = ? AND roster_key = ? AND elective_hint <> ''`, cohortID, phase, ec.RosterKey)
	if err != nil {
		return ExamPrepSummary{}, nil, err
	}
	splitParticipants, err := s.countQuery(ctx, `SELECT COUNT(*) FROM exam_participants WHERE exam_cohort_id = ? AND track_snapshot IN ('physics','history')`, ec.ID)
	if err != nil {
		return ExamPrepSummary{}, nil, err
	}
	isUnsplitExam := hasCommonCutoff > 0 || (phase == PhaseG1 && ec.RosterKey == RosterKeyDefault && splitClasses == 0 && splitParticipants == 0)
	missingTrack := 0
	if !isUnsplitExam {
		missingTrack, err = s.countQuery(ctx, `SELECT COUNT(*) FROM exam_participants WHERE exam_cohort_id = ? AND track_snapshot = ''`, ec.ID)
		if err != nil {
			return ExamPrepSummary{}, nil, err
		}
	}
	scoreCnt, err := s.countQuery(ctx, `SELECT COUNT(*) FROM exam_scores es JOIN exam_participants ep ON ep.id = es.exam_participant_id WHERE ep.exam_cohort_id = ?`, ec.ID)
	if err != nil {
		return ExamPrepSummary{}, nil, err
	}

	assessment, err := s.findAssessmentByExamCohort(ctx, ec.ID)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return ExamPrepSummary{}, nil, err
	}
	targetCnt := 0
	zeroTarget := 0
	if err == nil {
		targetCnt, err = s.countQuery(ctx, `SELECT COUNT(*) FROM assessment_class_targets WHERE assessment_id = ?`, assessment.ID)
		if err != nil {
			return ExamPrepSummary{}, nil, err
		}
		zeroTarget, err = s.countQuery(ctx, `SELECT COUNT(*) FROM assessment_class_targets act
			WHERE act.assessment_id = ? AND COALESCE(act.target_count, 0) = 0
			AND NOT EXISTS (SELECT 1 FROM assessment_target_adjustments adj
				WHERE adj.assessment_id = act.assessment_id AND adj.class_id = act.class_id AND adj.excluded = 1)`,
			assessment.ID)
		if err != nil {
			return ExamPrepSummary{}, nil, err
		}
	}

	var issues []ExamQualityIssue
	if missingTrack > 0 {
		mtRows, err := s.db.Query(ctx, `SELECT st.student_no, st.name, ep.source_row, COALESCE(ep.import_run_id, 0), ep.class_name_snapshot
			FROM exam_participants ep JOIN students st ON st.id = ep.student_id
			WHERE ep.exam_cohort_id = ? AND ep.track_snapshot = ''
			ORDER BY ep.class_name_snapshot, st.name`, ec.ID)
		if err != nil {
			return ExamPrepSummary{}, nil, err
		}
		for _, r := range mtRows.Values {
			issues = append(issues, ExamQualityIssue{
				Severity:    "blocking",
				Code:        "missing_track",
				StudentNo:   stringValue(r[0]),
				Name:        stringValue(r[1]),
				Row:         int(intValue(r[2])),
				ImportRunID: intValue(r[3]),
				ClassName:   stringValue(r[4]),
			})
		}
	}
	msRows, err := s.db.Query(ctx, `SELECT st.student_no, st.name, ep.source_row, COALESCE(ep.import_run_id, 0), ep.class_name_snapshot
		FROM exam_participants ep
		JOIN students st ON st.id = ep.student_id
		WHERE ep.exam_cohort_id = ?
		AND NOT EXISTS (SELECT 1 FROM exam_scores es WHERE es.exam_participant_id = ep.id)
		ORDER BY ep.class_name_snapshot, st.name LIMIT 200`, ec.ID)
	if err != nil {
		return ExamPrepSummary{}, nil, err
	}
	for _, r := range msRows.Values {
		issues = append(issues, ExamQualityIssue{
			Severity:    "warning",
			Code:        "missing_scores",
			StudentNo:   stringValue(r[0]),
			Name:        stringValue(r[1]),
			Row:         int(intValue(r[2])),
			ImportRunID: intValue(r[3]),
			ClassName:   stringValue(r[4]),
		})
	}
	examSubjects, err := s.ListExamSubjects(ctx, examID, cohortID)
	if err != nil {
		return ExamPrepSummary{}, nil, err
	}
	fullMarks := map[string]float64{}
	for _, sub := range examSubjects {
		if sub.Enabled {
			fullMarks[sub.Subject] = sub.FullMark
		}
	}
	if len(fullMarks) > 0 {
		scRows, err := s.db.Query(ctx, `SELECT st.student_no, st.name, es.subject, es.score, COALESCE(es.import_run_id, 0), es.source_row
			FROM exam_scores es
			JOIN exam_participants ep ON ep.id = es.exam_participant_id
			JOIN students st ON st.id = ep.student_id
			WHERE ep.exam_cohort_id = ? AND es.score IS NOT NULL
			ORDER BY st.student_no, es.subject`, ec.ID)
		if err != nil {
			return ExamPrepSummary{}, nil, err
		}
		outOfRange := 0
		for _, r := range scRows.Values {
			if outOfRange >= 200 {
				break
			}
			subj := stringValue(r[2])
			full, ok := fullMarks[subj]
			if !ok {
				continue
			}
			sc := floatValue(r[3])
			if sc < 0 || sc > full {
				outOfRange++
				issues = append(issues, ExamQualityIssue{
					Severity:    "blocking",
					Code:        "score_out_of_range",
					StudentNo:   stringValue(r[0]),
					Name:        stringValue(r[1]),
					Subject:     subj,
					Args:        []string{fmt.Sprintf("%g", sc), fmt.Sprintf("%g", full)},
					ImportRunID: intValue(r[4]),
					Row:         int(intValue(r[5])),
				})
			}
		}
	}
	if assessment.ID > 0 {
		if zeroTarget > 0 {
			ztRows, err := s.db.Query(ctx, `SELECT act.class_id, COALESCE(c.name, ''), act.tier_key
				FROM assessment_class_targets act
				LEFT JOIN classes c ON c.id = act.class_id
				WHERE act.assessment_id = ? AND COALESCE(act.target_count, 0) = 0
				AND NOT EXISTS (SELECT 1 FROM assessment_target_adjustments adj
					WHERE adj.assessment_id = act.assessment_id AND adj.class_id = act.class_id AND adj.excluded = 1)`,
				assessment.ID)
			if err != nil {
				return ExamPrepSummary{}, nil, err
			}
			for _, r := range ztRows.Values {
				issues = append(issues, ExamQualityIssue{
					Severity:  "warning",
					Code:      "zero_class_target",
					ClassID:   intValue(r[0]),
					ClassName: stringValue(r[1]),
					TierKey:   stringValue(r[2]),
				})
			}
		}
	}
	assessedSubjMap, err := s.assessedSubjectFullMarksMap(ctx)
	if err != nil {
		return ExamPrepSummary{}, nil, err
	}
	existingSubjectCutoffs := map[string]bool{}
	cutRows, err := s.db.Query(ctx, `SELECT DISTINCT "key" FROM exam_cutoffs WHERE exam_cohort_id = ? AND kind = 'subject'`, ec.ID)
	if err != nil {
		return ExamPrepSummary{}, nil, err
	}
	for _, r := range cutRows.Values {
		existingSubjectCutoffs[stringValue(r[0])] = true
	}
	for _, sub := range examSubjects {
		if !sub.Enabled {
			continue
		}
		if _, assessed := assessedSubjMap[sub.Subject]; !assessed {
			continue
		}
		if !existingSubjectCutoffs[sub.Subject] {
			issues = append(issues, ExamQualityIssue{
				Severity: "warning",
				Code:     "missing_cutoff",
				Subject:  sub.Subject,
			})
		}
	}

	cutoffCnt, err := s.countQuery(ctx, `SELECT COUNT(*) FROM exam_cutoffs WHERE exam_cohort_id = ?`, ec.ID)
	if err != nil {
		return ExamPrepSummary{}, nil, err
	}
	return ExamPrepSummary{
		ExamID:       examID,
		ExamName:     exam.Name,
		CohortID:     cohortID,
		CohortName:   ec.CohortName,
		GradeLevel:   ec.GradeLevelAtExam,
		Scores:       scoreCnt,
		Cutoffs:      cutoffCnt,
		Targets:      targetCnt,
		ClassCount:   classCnt,
		TargetCount:  targetCnt,
		SubjectCount: ec.SubjectCount,
		MissingTrack: missingTrack,
		ZeroTarget:   zeroTarget,
		Issues:       issues,
	}, issues, nil
}

// -----------------------------------------------------------------------------
// Internal Exam Helpers
// -----------------------------------------------------------------------------

type examParticipantRef struct {
	ID          int64
	StudentID   int64
	StudentNo   string
	CandidateNo string
	ExamNo      string
	Name        string
	ClassID     int64
	ClassName   string
	Track       string
}

type participantIndex struct {
	byStudentNo map[string]examParticipantRef
	byExamNo    map[string]examParticipantRef
	byCandCode  map[string]examParticipantRef
	byNameClass map[string]examParticipantRef
	ambigName   map[string]bool
	byName      map[string][]string
	classNames  map[string]string
}

func (r participantIndex) findMulti(studentNo, candidateCode, name, className string) (examParticipantRef, bool) {
	if s := strings.TrimSpace(studentNo); s != "" {
		if e, ok := r.byStudentNo[s]; ok {
			return e, true
		}
		if e, ok := r.byExamNo[s]; ok {
			return e, true
		}
	}
	if c := strings.TrimSpace(candidateCode); c != "" {
		if e, ok := r.byCandCode[c]; ok {
			return e, true
		}
	}
	if n := NormalizePersonName(name); n != "" {
		if cn := ClassNameMatchKey(className); cn != "" {
			key := n + "\x00" + cn
			if !r.ambigName[key] {
				if e, ok := r.byNameClass[key]; ok {
					return e, true
				}
			}
		}
	}
	return examParticipantRef{}, false
}

func (s *Store) examParticipantUserIndex(ctx context.Context, ec ExamCohort) (participantIndex, error) {
	idx := participantIndex{
		byStudentNo: map[string]examParticipantRef{},
		byExamNo:    map[string]examParticipantRef{},
		byCandCode:  map[string]examParticipantRef{},
		byNameClass: map[string]examParticipantRef{},
		ambigName:   map[string]bool{},
		byName:      map[string][]string{},
		classNames:  map[string]string{},
	}
	rows, err := s.db.Query(ctx, `SELECT ep.id, ep.student_id, st.student_no, COALESCE(NULLIF(ep.candidate_no, ''), st.candidate_code), st.name,
		COALESCE(ep.class_id, 0), ep.class_name_snapshot, ep.track_snapshot, ep.exam_no
		FROM exam_participants ep
		JOIN students st ON st.id = ep.student_id
		WHERE ep.exam_cohort_id = ?`, ec.ID)
	if err != nil {
		return idx, err
	}
	for _, r := range rows.Values {
		entry := examParticipantRef{
			ID:          intValue(r[0]),
			StudentID:   intValue(r[1]),
			StudentNo:   stringValue(r[2]),
			CandidateNo: stringValue(r[3]),
			Name:        NormalizePersonName(stringValue(r[4])),
			ClassID:     intValue(r[5]),
			ClassName:   stringValue(r[6]),
			Track:       stringValue(r[7]),
			ExamNo:      stringValue(r[8]),
		}
		if entry.StudentNo != "" {
			idx.byStudentNo[entry.StudentNo] = entry
		}
		if entry.ExamNo != "" {
			idx.byExamNo[entry.ExamNo] = entry
		}
		if entry.CandidateNo != "" {
			idx.byCandCode[entry.CandidateNo] = entry
		}
		if entry.Name != "" && entry.ClassName != "" {
			classKey := ClassNameMatchKey(entry.ClassName)
			if classKey != "" {
				if _, exists := idx.classNames[classKey]; !exists {
					idx.classNames[classKey] = entry.ClassName
				}
			}
			idx.byName[entry.Name] = append(idx.byName[entry.Name], entry.ClassName)
			key := entry.Name + "\x00" + classKey
			if _, dup := idx.byNameClass[key]; dup {
				idx.ambigName[key] = true
			} else {
				idx.byNameClass[key] = entry
			}
		}
	}
	return idx, nil
}

func (s *Store) resolveStudentSubjectTeachingGroup(ctx context.Context, cohortID int64, phase string, studentID, classID int64, subject string) int64 {
	if !ValidSchoolPhase(phase) || subject == "" {
		return 0
	}
	// 优先走班归属，其次行政班常规教学班。
	if studentID > 0 {
		wRows, err := s.db.Query(ctx, `SELECT teaching_group_id FROM teaching_group_students
			WHERE student_id = ? AND cohort_id = ? AND phase = ? AND subject = ? AND ended_at IS NULL LIMIT 1`,
			studentID, cohortID, phase, subject)
		if err == nil && len(wRows.Values) > 0 {
			return intValue(wRows.Values[0][0])
		}
	}
	if classID > 0 {
		aRows, err := s.db.Query(ctx, `SELECT id FROM teaching_groups
			WHERE cohort_id = ? AND phase = ? AND subject = ? AND kind = 'admin' AND admin_class_id = ? LIMIT 1`,
			cohortID, phase, subject, classID)
		if err == nil && len(aRows.Values) > 0 {
			return intValue(aRows.Values[0][0])
		}
	}
	return 0
}

func (s *Store) phaseClassIDMap(ctx context.Context, cohortID int64, phase string) (map[string]int64, error) {
	rosterKey, err := s.ActiveRosterKey(ctx, cohortID, phase)
	if err != nil {
		return nil, err
	}
	return s.phaseClassIDMapForPeriod(ctx, cohortID, phase, rosterKey)
}

func (s *Store) phaseClassIDMapForPeriod(ctx context.Context, cohortID int64, phase, rosterKey string) (map[string]int64, error) {
	rows, err := s.db.Query(ctx, `SELECT id, name FROM classes WHERE cohort_id = ? AND phase = ? AND roster_key = ?`, cohortID, phase, rosterKey)
	if err != nil {
		return nil, err
	}
	out := make(map[string]int64, len(rows.Values)*2)
	for _, r := range rows.Values {
		id := intValue(r[0])
		norm := normalizeClassName(stringValue(r[1]))
		if norm != "" {
			out[norm] = id
		}
	}
	for _, r := range rows.Values {
		id := intValue(r[0])
		mk := ClassNameMatchKey(stringValue(r[1]))
		if mk != "" {
			if _, exists := out[mk]; !exists {
				out[mk] = id
			}
		}
	}
	return out, nil
}

func isParticipantValidStatus(status string) bool {
	switch status {
	case "", "active":
		return true
	default:
		return false
	}
}

func normalizeStudentStatus(status string) string {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "", "active", "在籍", "在读":
		return "active"
	case "transferred", "transferred_out", "转出":
		return "transferred"
	case "suspended", "休学":
		return "suspended"
	case "borrowed", "借读":
		return "borrowed"
	case "left_school", "退学", "离校":
		return "left_school"
	case "graduated", "毕业":
		return "graduated"
	default:
		return "active"
	}
}

func trackFromElective(elective string) string {
	if strings.Contains(elective, "物") {
		return "physics"
	}
	if strings.Contains(elective, "历") || strings.Contains(elective, "史") {
		return "history"
	}
	return ""
}

func electiveSubjects(elective string) []string {
	var subjects []string
	for _, item := range []struct {
		token string
		key   string
	}{
		{"物", "physics"},
		{"化", "chemistry"},
		{"生", "biology"},
		{"政", "politics"},
		{"历", "history"},
		{"史", "history"},
		{"地", "geography"},
	} {
		if strings.Contains(elective, item.token) {
			dup := false
			for _, s := range subjects {
				if s == item.key {
					dup = true
					break
				}
			}
			if !dup {
				subjects = append(subjects, item.key)
			}
		}
	}
	return subjects
}

func nullableIntPtr(v any) *int {
	if n, ok := nullableInt64(v); ok {
		iv := int(n)
		return &iv
	}
	return nil
}
