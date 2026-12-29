package store

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strings"
)

// GetStudentProfile 返回阶段 2 使用的学生完整三年档案（含中考入学成绩、变动事件、往届复读前溯与历次考试表现）。
func (s *Store) GetStudentProfile(ctx context.Context, studentID int64) (StudentProfile, error) {
	st, err := s.GetStudent(ctx, 0, studentID)
	if err != nil {
		return StudentProfile{}, err
	}
	cohort, err := s.GetCohort(ctx, st.CohortID)
	if err != nil {
		return StudentProfile{}, err
	}
	profile := StudentProfile{
		Student: st,
		Cohort:  cohort,
	}

	visited := map[int64]bool{studentID: true}
	var chain []DataStudent
	cur := st
	for cur.PreviousStudentID != nil && *cur.PreviousStudentID > 0 {
		prevID := *cur.PreviousStudentID
		if visited[prevID] {
			break
		}
		visited[prevID] = true
		prevSt, pErr := s.GetStudent(ctx, 0, prevID)
		if pErr != nil {
			if errors.Is(pErr, ErrNotFound) {
				break
			}
			return StudentProfile{}, pErr
		}
		if profile.PreviousStudent == nil {
			copySt := prevSt
			profile.PreviousStudent = &copySt
			prevCoh, cErr := s.GetCohort(ctx, prevSt.CohortID)
			if cErr != nil {
				if !errors.Is(cErr, ErrNotFound) {
					return StudentProfile{}, cErr
				}
			} else {
				profile.PreviousCohort = &prevCoh
			}
		}
		chain = append(chain, prevSt)
		cur = prevSt
	}

	// 入学基数各科成绩。
	esRows, err := s.db.Query(ctx, `SELECT subject, score, COALESCE(import_run_id, 0), source_sheet, source_row
		FROM student_entry_scores WHERE student_id = ? ORDER BY subject`, studentID)
	if err != nil {
		return StudentProfile{}, err
	}
	for _, r := range esRows.Values {
		profile.EntryScores = append(profile.EntryScores, StudentEntryScore{
			Subject:     stringValue(r[0]),
			Score:       floatValue(r[1]),
			ImportRunID: intValue(r[2]),
			SourceSheet: stringValue(r[3]),
			SourceRow:   int(intValue(r[4])),
		})
	}

	// 学籍与变动时间线。
	evRows, err := s.db.Query(ctx, `SELECT id, student_id, cohort_id, phase, event_type,
		from_value_json, to_value_json, exam_id, note, occurred_at
		FROM student_events WHERE student_id = ? ORDER BY occurred_at ASC, id ASC`, studentID)
	if err != nil {
		return StudentProfile{}, err
	}
	for _, r := range evRows.Values {
		t, err := parseTime(r[9])
		if err != nil {
			return StudentProfile{}, err
		}
		var exID *int64
		if v, ok := nullableInt64(r[7]); ok {
			exID = &v
		}
		profile.Events = append(profile.Events, StudentEvent{
			ID:            intValue(r[0]),
			StudentID:     intValue(r[1]),
			CohortID:      intValue(r[2]),
			Phase:         stringValue(r[3]),
			EventType:     stringValue(r[4]),
			FromValueJSON: stringValue(r[5]),
			ToValueJSON:   stringValue(r[6]),
			ExamID:        exID,
			Note:          stringValue(r[8]),
			OccurredAt:    t,
		})
	}

	var allExams []StudentTrackPoint
	for i := len(chain) - 1; i >= 0; i-- {
		anc := chain[i]
		ancTrack, err := s.QueryStudentTracking(ctx, anc.CohortID, anc.ID, anc.StudentNo)
		if err != nil {
			return StudentProfile{}, err
		}
		allExams = append(allExams, ancTrack.Points...)
	}
	track, err := s.QueryStudentTracking(ctx, st.CohortID, studentID, st.StudentNo)
	if err != nil {
		return StudentProfile{}, err
	}
	allExams = append(allExams, track.Points...)
	sort.SliceStable(allExams, func(i, j int) bool {
		if allExams[i].AcademicYear != allExams[j].AcademicYear {
			return allExams[i].AcademicYear < allExams[j].AcademicYear
		}
		ti, tj := termSortOrder(allExams[i].Semester), termSortOrder(allExams[j].Semester)
		if ti != tj {
			return ti < tj
		}
		if allExams[i].ExamDate != allExams[j].ExamDate {
			return allExams[i].ExamDate < allExams[j].ExamDate
		}
		return allExams[i].ExamID < allExams[j].ExamID
	})
	profile.Exams = allExams
	return profile, nil
}

func termSortOrder(term string) int {
	switch strings.ToLower(strings.TrimSpace(term)) {
	case "autumn", "first":
		return 1
	case "spring", "second":
		return 2
	default:
		return 3
	}
}

// GetTeacherProfile 返回阶段 2 使用的教师完整档案（实时全校占用、跨届个人定量得分轨迹与按届分组的带班历史）。
func (s *Store) GetTeacherProfile(ctx context.Context, teacherID int64) (TeacherProfile, error) {
	rows, err := s.db.Query(ctx, `SELECT id, teacher_no, name, primary_subject, status, note,
		COALESCE(import_run_id, 0), source_sheet, source_row, aliases_json
		FROM teachers WHERE id = ?`, teacherID)
	if err != nil {
		return TeacherProfile{}, err
	}
	if len(rows.Values) == 0 {
		return TeacherProfile{}, ErrNotFound
	}
	r := rows.Values[0]
	occMap, err := s.teacherOccupancyByIDs(ctx, []int64{teacherID})
	if err != nil {
		return TeacherProfile{}, err
	}
	occ := occMap[teacherID]
	aliases := parseAliasesJSON(stringValue(r[9]))
	dt := DataTeacher{
		ID:            teacherID,
		TeacherNo:     stringValue(r[1]),
		Name:          stringValue(r[2]),
		Subject:       stringValue(r[3]),
		Aliases:       aliases,
		Status:        stringValue(r[4]),
		Note:          stringValue(r[5]),
		Occupancy:     occ.Status,
		ActiveSummary: formatOccupancySummary(occ),
		ImportRunID:   intValue(r[6]),
		SourceSheet:   stringValue(r[7]),
		SourceRow:     int(intValue(r[8])),
	}

	// 跨届个人量化得分轨迹。
	psRows, err := s.db.Query(ctx, `SELECT e.id, e.name, e.exam_date, e.academic_year_start, e.term, e.exam_type,
		ec.cohort_id, co.enrollment_year, co.graduation_year, co.current_phase,
		ps.phase_at_exam, a.id, ps.subject, ps.score, ps.group_points_json, rr.id
		FROM personal_scores ps
		JOIN result_runs rr ON rr.id = ps.run_id AND rr.is_official = 1
		JOIN assessments a ON a.id = rr.assessment_id AND a.current_run_id = rr.id
		JOIN exam_cohorts ec ON ec.id = a.exam_cohort_id
		JOIN exams e ON e.id = ec.exam_id
		JOIN cohorts co ON co.id = ps.cohort_id
		WHERE ps.teacher_id = ?
		ORDER BY e.academic_year_start ASC,
			CASE WHEN e.term = 'autumn' THEN 1 WHEN e.term = 'spring' THEN 2 ELSE 3 END ASC,
			e.exam_date ASC, e.sequence ASC, e.id ASC, ps.subject`, teacherID)
	if err != nil {
		return TeacherProfile{}, err
	}

	var crossScores []TeacherTrendPoint
	cohortMap := map[int64]*TeacherCohortHistory{}
	runIDSet := map[int64]bool{}
	runIDs := make([]int64, 0, len(psRows.Values))
	for _, pr := range psRows.Values {
		runID := intValue(pr[15])
		if runID > 0 && !runIDSet[runID] {
			runIDSet[runID] = true
			runIDs = append(runIDs, runID)
		}
	}
	runRowsByRun, err := s.teacherResultRowsByRuns(ctx, teacherID, runIDs)
	if err != nil {
		return TeacherProfile{}, err
	}
	ensureCohortHistory := func(cid int64, enroll, grad int, curPhase string) *TeacherCohortHistory {
		if h, ok := cohortMap[cid]; ok {
			return h
		}
		h := &TeacherCohortHistory{
			CohortID:       cid,
			EnrollmentYear: enroll,
			GraduationYear: grad,
			CurrentPhase:   curPhase,
		}
		cohortMap[cid] = h
		return h
	}

	for _, pr := range psRows.Values {
		examID := intValue(pr[0])
		examName := stringValue(pr[1])
		examDate := stringValue(pr[2])
		yearStart := int(intValue(pr[3]))
		term := stringValue(pr[4])
		examType := stringValue(pr[5])
		cid := intValue(pr[6])
		enroll := int(intValue(pr[7]))
		grad := int(intValue(pr[8]))
		curPhase := stringValue(pr[9])
		phaseAtExam := stringValue(pr[10])
		assessID := intValue(pr[11])
		subj := stringValue(pr[12])
		score := floatValue(pr[13])
		runID := intValue(pr[15])
		var gp []float64
		if rawGP := strings.TrimSpace(stringValue(pr[14])); rawGP != "" {
			if err := json.Unmarshal([]byte(rawGP), &gp); err != nil {
				return TeacherProfile{}, err
			}
		}

		var classRows []StoredResultRow
		for _, row := range runRowsByRun[runID] {
			if row.Subject == subj {
				classRows = append(classRows, row)
			}
		}

		crossScores = append(crossScores, TeacherTrendPoint{
			ExamID:            examID,
			AssessmentID:      assessID,
			ExamName:          examName,
			ExamDate:          examDate,
			AcademicYearStart: yearStart,
			Term:              term,
			ExamType:          examType,
			GradeLevel:        phaseAtExam,
			Subject:           subj,
			PersonalScore:     score,
			GroupPoints:       gp,
		})

		ch := ensureCohortHistory(cid, enroll, grad, curPhase)
		ch.Exams = append(ch.Exams, TeacherExamHistory{
			ExamID:            examID,
			AssessmentID:      assessID,
			ExamName:          examName,
			ExamType:          examType,
			AcademicYearStart: yearStart,
			Term:              term,
			ExamDate:          examDate,
			CohortID:          cid,
			EnrollmentYear:    enroll,
			PhaseAtExam:       phaseAtExam,
			Subject:           subj,
			Score:             score,
			GroupPoints:       gp,
			ClassRows:         classRows,
		})
	}

	// 补充教师历史上所有届别（含尚未出分的活跃/已结束任课关系与班主任履历）。
	histRows, err := s.db.Query(ctx, `SELECT ta.cohort_id, co.enrollment_year, co.graduation_year, co.current_phase,
		ta.phase, COALESCE(c.id, 0), COALESCE(c.name, tg.name), tg.id, tg.name, tg.subject, ta.role,
		ta.status, ta.end_reason, ta.started_at, COALESCE(ta.ended_at, '')
		FROM teaching_assignments ta
		JOIN cohorts co ON co.id = ta.cohort_id
		JOIN teaching_groups tg ON tg.id = ta.teaching_group_id
		LEFT JOIN classes c ON c.id = tg.admin_class_id
		WHERE ta.teacher_id = ?
		ORDER BY co.enrollment_year DESC, ta.phase, tg.subject, tg.name`, teacherID)
	if err != nil {
		return TeacherProfile{}, err
	}
	for _, hr := range histRows.Values {
		ch := ensureCohortHistory(intValue(hr[0]), int(intValue(hr[1])), int(intValue(hr[2])), stringValue(hr[3]))
		ch.Assignments = append(ch.Assignments, TeacherActiveAssignment{
			CohortID:          ch.CohortID,
			EnrollmentYear:    ch.EnrollmentYear,
			GraduationYear:    ch.GraduationYear,
			Phase:             stringValue(hr[4]),
			ClassID:           intValue(hr[5]),
			ClassName:         stringValue(hr[6]),
			TeachingGroupID:   intValue(hr[7]),
			TeachingGroupName: stringValue(hr[8]),
			Subject:           stringValue(hr[9]),
			Role:              stringValue(hr[10]),
			Status:            stringValue(hr[11]),
			EndReason:         stringValue(hr[12]),
			StartedAt:         stringValue(hr[13]),
			EndedAt:           stringValue(hr[14]),
		})
	}

	htRows, err := s.db.Query(ctx, `SELECT ht.cohort_id, co.enrollment_year, co.graduation_year, co.current_phase,
		ht.phase, c.id, c.name, ht.status, ht.end_reason, ht.started_at, COALESCE(ht.ended_at, '')
		FROM class_head_teachers ht
		JOIN cohorts co ON co.id = ht.cohort_id
		JOIN classes c ON c.id = ht.class_id
		WHERE ht.teacher_id = ?
		ORDER BY co.enrollment_year DESC, ht.phase, c.name`, teacherID)
	if err != nil {
		return TeacherProfile{}, err
	}
	for _, hr := range htRows.Values {
		ch := ensureCohortHistory(intValue(hr[0]), int(intValue(hr[1])), int(intValue(hr[2])), stringValue(hr[3]))
		ch.Assignments = append(ch.Assignments, TeacherActiveAssignment{
			CohortID:       ch.CohortID,
			EnrollmentYear: ch.EnrollmentYear,
			GraduationYear: ch.GraduationYear,
			Phase:          stringValue(hr[4]),
			ClassID:        intValue(hr[5]),
			ClassName:      stringValue(hr[6]),
			Role:           "head_teacher",
			Status:         stringValue(hr[7]),
			EndReason:      stringValue(hr[8]),
			StartedAt:      stringValue(hr[9]),
			EndedAt:        stringValue(hr[10]),
		})
	}

	histories := make([]TeacherCohortHistory, 0, len(cohortMap))
	for _, h := range cohortMap {
		histories = append(histories, *h)
	}
	sort.Slice(histories, func(i, j int) bool {
		return histories[i].EnrollmentYear > histories[j].EnrollmentYear
	})

	return TeacherProfile{
		Teacher:           dt,
		Aliases:           aliases,
		Occupancy:         occ,
		CrossCohortScores: crossScores,
		CohortHistories:   histories,
	}, nil
}

// teacherResultRowsByRuns 仅按教师索引批量读取该教师在指定正式核算批次中的教学班结果行（跳过庞大的学生名单 JSON）。
func (s *Store) teacherResultRowsByRuns(ctx context.Context, teacherID int64, runIDs []int64) (map[int64][]StoredResultRow, error) {
	byRun := make(map[int64][]StoredResultRow, len(runIDs))
	if teacherID <= 0 || len(runIDs) == 0 {
		return byRun, nil
	}
	args := make([]any, 0, len(runIDs)+1)
	args = append(args, teacherID)
	for _, rid := range runIDs {
		args = append(args, rid)
	}
	rRows, err := s.db.Query(ctx, `SELECT rr.id, rr.run_id, rr.teaching_group_id, rr.teaching_group_name, rr.subject,
		COALESCE(rr.class_id, 0), rr.class_name, rr.class_count, rr.class_average, rr.grade_average,
		rr.baseline_average, rr.baseline_ratio, rr.improvement_raw, rr.improvement_score,
		rr.pass_count, rr.pass_target, rr.pass_raw, rr.pass_score,
		rr.completion_actual, rr.completion_base, rr.completion_raw, rr.completion_participate, rr.completion_score,
		rr.total_score, rr.rank, rr.tier_index, rr.points
		FROM result_row_teachers rrt
		JOIN result_rows rr ON rr.id = rrt.result_row_id
		WHERE rrt.teacher_id = ? AND rr.run_id IN (`+placeholders(len(runIDs))+`)
		ORDER BY rr.subject, rr.rank, rr.teaching_group_name`, args...)
	if err != nil {
		return nil, err
	}
	if len(rRows.Values) == 0 {
		return byRun, nil
	}

	rowIDs := make([]any, 0, len(rRows.Values))
	seenRow := make(map[int64]bool, len(rRows.Values))
	for _, r := range rRows.Values {
		rrID := intValue(r[0])
		if !seenRow[rrID] {
			seenRow[rrID] = true
			rowIDs = append(rowIDs, rrID)
		}
	}
	tRows, err := s.db.Query(ctx, `SELECT result_row_id, teacher_id, teacher_name_snapshot
		FROM result_row_teachers
		WHERE result_row_id IN (`+placeholders(len(rowIDs))+`)
		ORDER BY teacher_name_snapshot`, rowIDs...)
	if err != nil {
		return nil, err
	}
	rowTeacherIDs := make(map[int64][]int64, len(rowIDs))
	rowTeacherNames := make(map[int64][]string, len(rowIDs))
	for _, tr := range tRows.Values {
		rrID := intValue(tr[0])
		rowTeacherIDs[rrID] = append(rowTeacherIDs[rrID], intValue(tr[1]))
		rowTeacherNames[rrID] = append(rowTeacherNames[rrID], stringValue(tr[2]))
	}

	for _, r := range rRows.Values {
		rrID := intValue(r[0])
		runID := intValue(r[1])
		names := append([]string(nil), rowTeacherNames[rrID]...)
		sort.Strings(names)
		tJSON := "[]"
		if len(names) > 0 {
			encoded, mErr := json.Marshal(names)
			if mErr != nil {
				return nil, mErr
			}
			tJSON = string(encoded)
		}
		byRun[runID] = append(byRun[runID], StoredResultRow{
			ID:                    rrID,
			TeachingGroupID:       intValue(r[2]),
			TeachingGroupName:     stringValue(r[3]),
			Subject:               stringValue(r[4]),
			ClassID:               intValue(r[5]),
			ClassName:             stringValue(r[6]),
			TeacherNames:          tJSON,
			TeacherIDs:            rowTeacherIDs[rrID],
			ClassCount:            int(intValue(r[7])),
			ClassAverage:          floatValue(r[8]),
			GradeAverage:          floatValue(r[9]),
			BaselineAverage:       floatValue(r[10]),
			BaselineRatio:         floatValue(r[11]),
			ImprovementRaw:        floatValue(r[12]),
			ImprovementScore:      floatValue(r[13]),
			PassCount:             int(intValue(r[14])),
			PassTarget:            floatValue(r[15]),
			PassRaw:               floatValue(r[16]),
			PassScore:             floatValue(r[17]),
			CompletionActual:      floatValue(r[18]),
			CompletionBase:        floatValue(r[19]),
			CompletionRaw:         floatValue(r[20]),
			CompletionParticipate: intValue(r[21]) != 0,
			CompletionScore:       floatValue(r[22]),
			Total:                 floatValue(r[23]),
			Rank:                  int(intValue(r[24])),
			TierIndex:             int(intValue(r[25])),
			Points:                floatValue(r[26]),
		})
	}
	return byRun, nil
}

// QueryClassTrendChain 沿 classes.continued_from_class_id 串联班级高一至高三传承链，并返回整条传承链的历次考核成绩轨迹。
func (s *Store) QueryClassTrendChain(ctx context.Context, classID int64) ([]ClassChainNode, ClassTrendResult, error) {
	rows, err := s.db.Query(ctx, `SELECT id, cohort_id, phase, name, continued_from_class_id, status
		FROM classes WHERE cohort_id = (SELECT cohort_id FROM classes WHERE id = ?)`, classID)
	if err != nil {
		return nil, ClassTrendResult{}, err
	}
	if len(rows.Values) == 0 {
		return nil, ClassTrendResult{}, ErrNotFound
	}

	type clsRec struct {
		node ClassChainNode
	}
	byID := map[int64]ClassChainNode{}
	nextMap := map[int64]int64{}
	var cohortID int64
	for _, r := range rows.Values {
		cid := intValue(r[0])
		cohortID = intValue(r[1])
		var prev *int64
		if pv, ok := nullableInt64(r[4]); ok {
			prev = &pv
			nextMap[pv] = cid
		}
		htRows, err := s.db.Query(ctx, `SELECT COALESCE(t.name, '') FROM class_head_teachers ht
			JOIN teachers t ON t.id = ht.teacher_id
			WHERE ht.class_id = ? ORDER BY ht.status = 'active' DESC, ht.id DESC LIMIT 1`, cid)
		if err != nil {
			return nil, ClassTrendResult{}, err
		}
		htName := ""
		if len(htRows.Values) > 0 {
			htName = stringValue(htRows.Values[0][0])
		}
		sCnt, err := s.countQuery(ctx, `SELECT COUNT(*) FROM students WHERE current_class_id = ?`, cid)
		if err != nil {
			return nil, ClassTrendResult{}, err
		}
		if sCnt == 0 {
			sCnt, err = s.countQuery(ctx, `SELECT COUNT(DISTINCT student_id) FROM exam_participants WHERE class_id = ?`, cid)
			if err != nil {
				return nil, ClassTrendResult{}, err
			}
		}
		byID[cid] = ClassChainNode{
			ClassID:              cid,
			CohortID:             cohortID,
			Phase:                stringValue(r[2]),
			Name:                 stringValue(r[3]),
			ContinuedFromClassID: prev,
			Status:               stringValue(r[5]),
			HeadTeacher:          htName,
			StudentCount:         sCnt,
		}
	}

	// 回溯至起点节点，再顺藤摸瓜走到最末节点。
	rootID := classID
	visited := map[int64]bool{rootID: true}
	for {
		cur, ok := byID[rootID]
		if !ok || cur.ContinuedFromClassID == nil || *cur.ContinuedFromClassID <= 0 || visited[*cur.ContinuedFromClassID] {
			break
		}
		rootID = *cur.ContinuedFromClassID
		visited[rootID] = true
	}

	var chain []ClassChainNode
	var chainClassIDs []int64
	curID := rootID
	seenForward := map[int64]bool{}
	for curID > 0 && !seenForward[curID] {
		seenForward[curID] = true
		node, ok := byID[curID]
		if !ok {
			break
		}
		chain = append(chain, node)
		chainClassIDs = append(chainClassIDs, node.ClassID)
		curID = nextMap[curID]
	}

	trend, err := s.queryClassTrendsByIDs(ctx, cohortID, chainClassIDs, chain[len(chain)-1].Name, nil, true)
	if err != nil {
		return nil, ClassTrendResult{}, err
	}
	return chain, trend, nil
}
