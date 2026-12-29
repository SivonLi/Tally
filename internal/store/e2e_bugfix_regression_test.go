package store_test

import (
	"context"
	"strconv"
	"testing"

	"tally/internal/calc"
	"tally/internal/store"
)

func TestApplyStageImportRespectsExplicitPreSplitRosterKey(t *testing.T) {
	ctx := context.Background()
	s, _ := openCohortStorePath(t)
	defer s.Close()

	cohort, err := s.CreateCohort(ctx, 2026, 2026)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SplitCohortPhase(ctx, cohort.ID, store.SplitPhaseInput{Label: "分科后"}); err != nil {
		t.Fatal(err)
	}
	stageID := store.EncodeStageID(cohort.ID, store.PhaseG1)
	_, err = s.ApplyStageImport(ctx, cohort.ID, stageID, store.StageImportRequest{
		Kind:                 "students",
		RosterKey:            store.RosterKeyDefault,
		UseExplicitRosterKey: true,
		Data: store.ImportData{
			Students: []store.ImportStudent{
				{StudentNo: "55701", Name: "林一", ClassName: "557", Status: "active", SourceSheet: "Sheet1", SourceRow: 2},
			},
		},
		Report: store.ImportReport{FileHash: "pre-split-stu", Path: "pre.xlsx", RowCount: 1},
	})
	if err != nil {
		t.Fatalf("ApplyStageImport failed: %v", err)
	}
	preCounts, err := s.StageCountsForPeriod(ctx, cohort.ID, 2026, store.PhaseG1, store.RosterKeyDefault)
	if err != nil {
		t.Fatal(err)
	}
	postCounts, err := s.StageCountsForPeriod(ctx, cohort.ID, 2026, store.PhaseG1, store.RosterKeyPostSplit)
	if err != nil {
		t.Fatal(err)
	}
	if preCounts.Classes != 1 || postCounts.Classes != 0 {
		t.Fatalf("expected 1 pre_split class and 0 post_split classes, got pre=%d post=%d", preCounts.Classes, postCounts.Classes)
	}
}

func TestHistoricalExamImportInfersClassAliasesFromPeriodMemberships(t *testing.T) {
	ctx := context.Background()
	s, _ := openCohortStorePath(t)
	defer s.Close()
	if _, err := s.EnsureDefaultPlan(ctx); err != nil {
		t.Fatal(err)
	}
	// 2025 级当前处于 2026 学年高二（g2）。
	cohort, err := s.CreateCohort(ctx, 2025, 2026)
	if err != nil {
		t.Fatal(err)
	}
	g2Stage := store.EncodeStageID(cohort.ID, store.PhaseG2)
	g1Stage := store.EncodeStageID(cohort.ID, store.PhaseG1)
	students := []store.ImportStudent{
		{StudentNo: "80001", Name: "赵甲", ClassName: "实验一班", Track: "physics", Status: "active", SourceSheet: "Sheet1", SourceRow: 2},
		{StudentNo: "80002", Name: "钱乙", ClassName: "实验一班", Track: "physics", Status: "active", SourceSheet: "Sheet1", SourceRow: 3},
		{StudentNo: "90001", Name: "孙丙", ClassName: "弘毅一班", Track: "history", Status: "active", SourceSheet: "Sheet1", SourceRow: 4},
		{StudentNo: "90002", Name: "李丁", ClassName: "弘毅一班", Track: "history", Status: "active", SourceSheet: "Sheet1", SourceRow: 5},
	}
	// 先导入现行 g2，再解锁逆序补录历史 g1。
	if _, err := s.ApplyStageImport(ctx, cohort.ID, g2Stage, store.StageImportRequest{
		Kind:   "students",
		Data:   store.ImportData{Students: students},
		Report: store.ImportReport{FileHash: "g2-stu", Path: "g2.xlsx", RowCount: len(students)},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ApplyStageImport(ctx, cohort.ID, g1Stage, store.StageImportRequest{
		Kind:               "students",
		HistoricalBackfill: true,
		Data:               store.ImportData{Students: students},
		Report:             store.ImportReport{FileHash: "g1-stu", Path: "g1.xlsx", RowCount: len(students)},
	}); err != nil {
		t.Fatal(err)
	}
	exam, err := s.CreateExam(ctx, store.CreateExamInput{
		AcademicYearStart: 2025,
		Term:              "spring",
		ExamType:          "midterm",
		Name:              "2025-2026学年第二学期期中考试",
		ExamDate:          "2026-04-22",
		CohortIDs:         []int64{cohort.ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	scoreRows := []store.ImportStudent{
		{CandidateCode: "C8001", Name: "赵甲", ClassName: "800", Scores: map[string]float64{"chinese": 110}, SourceSheet: "Sheet1", SourceRow: 2},
		{CandidateCode: "C8002", Name: "钱乙", ClassName: "800", Scores: map[string]float64{"chinese": 112}, SourceSheet: "Sheet1", SourceRow: 3},
		{CandidateCode: "C9001", Name: "孙丙", ClassName: "900", Scores: map[string]float64{"chinese": 105}, SourceSheet: "Sheet1", SourceRow: 4},
		{CandidateCode: "C9002", Name: "李丁", ClassName: "900", Scores: map[string]float64{"chinese": 108}, SourceSheet: "Sheet1", SourceRow: 5},
	}
	preview, err := s.ValidateExamImport(ctx, store.ExamImportRequest{
		ExamID: exam.ID, CohortID: cohort.ID, Kind: "exam_scores",
		Data:   store.ImportData{Students: scoreRows},
		Report: store.ImportReport{FileHash: "g1-mid-scores", Path: "mid.xlsx", RowCount: len(scoreRows)},
	})
	if err != nil {
		t.Fatal(err)
	}
	inferred := map[string]string{}
	for _, iss := range preview.Issues {
		if iss.Code == "class_alias_inferred" && len(iss.Args) == 2 {
			inferred[iss.Args[0]] = iss.Args[1]
		}
	}
	if inferred["800"] != "实验一班" || inferred["900"] != "弘毅一班" {
		t.Fatalf("expected historical g1 aliases 800->实验一班 and 900->弘毅一班, got %+v (issues=%+v)", inferred, preview.Issues)
	}
}

func TestExamCutoffImpactsCountsCommonTrackParticipants(t *testing.T) {
	ctx := context.Background()
	s, _ := openCohortStorePath(t)
	defer s.Close()
	if _, err := s.EnsureDefaultPlan(ctx); err != nil {
		t.Fatal(err)
	}
	cohort, err := s.CreateCohort(ctx, 2026, 2026)
	if err != nil {
		t.Fatal(err)
	}
	stageID := store.EncodeStageID(cohort.ID, store.PhaseG1)
	if _, err := s.ApplyStageImport(ctx, cohort.ID, stageID, store.StageImportRequest{
		Kind: "students",
		Data: store.ImportData{
			Students: []store.ImportStudent{
				{StudentNo: "55701", Name: "甲", ClassName: "557", Track: "", Status: "active", SourceSheet: "Sheet1", SourceRow: 2},
				{StudentNo: "55702", Name: "乙", ClassName: "557", Track: "", Status: "active", SourceSheet: "Sheet1", SourceRow: 3},
			},
		},
		Report: store.ImportReport{FileHash: "unsplit-stu", Path: "stu.xlsx", RowCount: 2},
	}); err != nil {
		t.Fatal(err)
	}
	exam, err := s.CreateExam(ctx, store.CreateExamInput{
		AcademicYearStart: 2026, Term: "autumn", ExamType: "midterm",
		Name: "2026秋高一期中", ExamDate: "2026-11-18", CohortIDs: []int64{cohort.ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	tot1, tot2 := 250.0, 150.0
	if _, err := s.ApplyExamImport(ctx, store.ExamImportRequest{
		ExamID: exam.ID, CohortID: cohort.ID, Kind: "exam_scores",
		Data: store.ImportData{
			Students: []store.ImportStudent{
				{StudentNo: "55701", Name: "甲", ClassName: "557", TotalScore: &tot1, Scores: map[string]float64{"chinese": 120, "math": 130}, SourceSheet: "Sheet1", SourceRow: 2},
				{StudentNo: "55702", Name: "乙", ClassName: "557", TotalScore: &tot2, Scores: map[string]float64{"chinese": 80, "math": 70}, SourceSheet: "Sheet1", SourceRow: 3},
			},
		},
		Report: store.ImportReport{FileHash: "unsplit-sc", Path: "sc.xlsx", RowCount: 2},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ApplyExamImport(ctx, store.ExamImportRequest{
		ExamID: exam.ID, CohortID: cohort.ID, Kind: "exam_cutoffs",
		Data: store.ImportData{
			TierCutoffs: []store.ImportTierCutoff{
				{TierKey: "undergraduate", Track: "common", Value: 200},
			},
			SubjectCutoffs: []store.ImportSubjectCutoff{
				{Subject: "chinese", TierKey: "undergraduate", Track: "common", Value: 100},
			},
		},
		Report: store.ImportReport{FileHash: "unsplit-cu", Path: "cu.xlsx", RowCount: 2},
	}); err != nil {
		t.Fatal(err)
	}
	impacts, err := s.ExamCutoffImpacts(ctx, exam.ID, cohort.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(impacts) != 2 {
		t.Fatalf("expected 2 impacts, got %+v", impacts)
	}
	for _, imp := range impacts {
		if imp.Rostered != 2 || imp.Reached != 1 {
			t.Fatalf("expected common impact rostered=2 reached=1, got %+v", imp)
		}
	}
}

func TestStudentProfileSortsExamsByAcademicYearAndTermBeforeDate(t *testing.T) {
	ctx := context.Background()
	s, _ := openCohortStorePath(t)
	defer s.Close()
	if _, err := s.EnsureDefaultPlan(ctx); err != nil {
		t.Fatal(err)
	}
	cohort, err := s.CreateCohort(ctx, 2024, 2026)
	if err != nil {
		t.Fatal(err)
	}
	g3Stage := store.EncodeStageID(cohort.ID, store.PhaseG3)
	if _, err := s.ApplyStageImport(ctx, cohort.ID, g3Stage, store.StageImportRequest{
		Kind: "students",
		Data: store.ImportData{
			Students: []store.ImportStudent{
				{StudentNo: "51301", Name: "成甲", ClassName: "513", Track: "physics", Status: "active", SourceSheet: "Sheet1", SourceRow: 2},
			},
		},
		Report: store.ImportReport{FileHash: "stu-sort", Path: "stu.xlsx", RowCount: 1},
	}); err != nil {
		t.Fatal(err)
	}
	// 先创建 2026 秋考试，后创建 2025 春考试，且两者使用同一默认日期 2026-12-28。
	ex2026Fall, err := s.CreateExam(ctx, store.CreateExamInput{
		AcademicYearStart: 2026, Term: "autumn", ExamType: "midterm",
		Name: "2026-2027学年第一学期期中考试", ExamDate: "2026-12-28", CohortIDs: []int64{cohort.ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	ex2025Spring, err := s.CreateExam(ctx, store.CreateExamInput{
		AcademicYearStart: 2025, Term: "spring", ExamType: "final",
		Name: "2025-2026学年第二学期期末考试", ExamDate: "2026-12-28", CohortIDs: []int64{cohort.ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	for idx, exID := range []int64{ex2026Fall.ID, ex2025Spring.ID} {
		tot := float64(100 + idx*10)
		if _, err := s.ApplyExamImport(ctx, store.ExamImportRequest{
			ExamID: exID, CohortID: cohort.ID, Kind: "exam_scores",
			Data: store.ImportData{
				Students: []store.ImportStudent{
					{StudentNo: "51301", Name: "成甲", ClassName: "513", TotalScore: &tot, Scores: map[string]float64{"chinese": tot}, SourceSheet: "Sheet1", SourceRow: 2},
				},
			},
			Report: store.ImportReport{FileHash: "sc-sort-" + string(rune('a'+idx)), Path: "sc.xlsx", RowCount: 1},
		}); err != nil {
			t.Fatal(err)
		}
	}
	students, _, err := s.ListStudents(ctx, store.StudentFilter{CohortID: cohort.ID, StageID: g3Stage, PageSize: 10})
	if err != nil || len(students) != 1 {
		t.Fatalf("ListStudents failed: %v, len=%d", err, len(students))
	}
	prof, err := s.GetStudentProfile(ctx, students[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(prof.Exams) != 2 {
		t.Fatalf("expected 2 exams, got %d", len(prof.Exams))
	}
	if prof.Exams[0].ExamID != ex2025Spring.ID || prof.Exams[1].ExamID != ex2026Fall.ID {
		t.Fatalf("expected 2025 spring before 2026 fall, got [%s, %s]", prof.Exams[0].ExamName, prof.Exams[1].ExamName)
	}
}

func TestTeacherOccupancyIgnoresHistoricalPhaseAndDeduplicatesCrossGradeWarnings(t *testing.T) {
	ctx := context.Background()
	s, _ := openCohortStorePath(t)
	defer s.Close()

	c2025, err := s.CreateCohort(ctx, 2025, 2026) // 当前高二 g2
	if err != nil {
		t.Fatal(err)
	}
	c2024, err := s.CreateCohort(ctx, 2024, 2026) // 当前高三 g3
	if err != nil {
		t.Fatal(err)
	}
	// 合成教师陈燕飞在 2025 级现行高二 537 班同时任班主任+物理，并在历史高一 537 班补录了物理任课。
	g2Stage := store.EncodeStageID(c2025.ID, store.PhaseG2)
	g1Stage := store.EncodeStageID(c2025.ID, store.PhaseG1)
	if _, err := s.ApplyStageImport(ctx, c2025.ID, g2Stage, store.StageImportRequest{
		Kind: "assignments",
		Data: store.ImportData{
			Classes:      []string{"537"},
			TeacherList:  []store.ImportTeacher{{Name: "陈燕飞", Subject: "physics", SourceSheet: "Sheet1", SourceRow: 2}},
			HeadTeachers: []store.ImportHeadTeacher{{ClassName: "537", TeacherName: "陈燕飞", SubjectHint: "physics", SourceSheet: "Sheet1", SourceRow: 2}},
			Assignments:  []store.ImportAssignment{{ClassName: "537", Subject: "physics", TeacherName: "陈燕飞", SourceSheet: "Sheet1", SourceRow: 2}},
		},
		Report: store.ImportReport{FileHash: "g2-assign", Path: "g2.xlsx", RowCount: 1},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ApplyStageImport(ctx, c2025.ID, g1Stage, store.StageImportRequest{
		Kind:               "assignments",
		HistoricalBackfill: true,
		Data: store.ImportData{
			Classes:     []string{"537"},
			TeacherList: []store.ImportTeacher{{Name: "陈燕飞", Subject: "physics", SourceSheet: "Sheet1", SourceRow: 2}},
			Assignments: []store.ImportAssignment{{ClassName: "537", Subject: "physics", TeacherName: "陈燕飞", SourceSheet: "Sheet1", SourceRow: 2}},
		},
		Report: store.ImportReport{FileHash: "g1-assign", Path: "g1.xlsx", RowCount: 1},
	}); err != nil {
		t.Fatal(err)
	}
	occs, err := s.ListTeachersWithOccupancy(ctx, "陈燕飞", "", "")
	if err != nil || len(occs) != 1 {
		t.Fatalf("expected 1 teacher occupancy, got %+v err=%v", occs, err)
	}
	for _, a := range occs[0].ActiveAssignments {
		if a.Phase != store.PhaseG2 {
			t.Fatalf("expected only current-phase (g2) active assignments, got %+v", a)
		}
	}
	warn, err := s.DetectCrossGradeWarnings(ctx, occs[0].TeacherID, c2024.ID)
	if err != nil || warn == nil {
		t.Fatalf("expected cross-grade warning, got warn=%+v err=%v", warn, err)
	}
	if len(warn.ExistingTargets) != 1 {
		t.Fatalf("expected deduplicated 1 existing target (2025级 537), got %d: %+v", len(warn.ExistingTargets), warn.ExistingTargets)
	}
}

func TestHistoricalBackfillCrossGradeWarningScopedByAcademicYear(t *testing.T) {
	ctx := context.Background()
	s, _ := openCohortStorePath(t)
	defer s.Close()

	c2026, err := s.CreateCohort(ctx, 2026, 2026) // g1 in 2026-2027
	if err != nil {
		t.Fatal(err)
	}
	c2025, err := s.CreateCohort(ctx, 2025, 2026) // g2 in 2026-2027; g1 in 2025-2026
	if err != nil {
		t.Fatal(err)
	}
	c2024, err := s.CreateCohort(ctx, 2024, 2026) // g3 in 2026-2027; g2 in 2025-2026
	if err != nil {
		t.Fatal(err)
	}

	// 教师在 2026-2027 学年的 2026 级（高一）557 班任教
	if _, err := s.ApplyStageImport(ctx, c2026.ID, store.EncodeStageID(c2026.ID, store.PhaseG1), store.StageImportRequest{
		Kind: "assignments",
		Data: store.ImportData{
			Classes:     []string{"557"},
			TeacherList: []store.ImportTeacher{{Name: "王跨年", Subject: "physics", SourceSheet: "Sheet1", SourceRow: 2}},
			Assignments: []store.ImportAssignment{{ClassName: "557", Subject: "physics", TeacherName: "王跨年", SourceSheet: "Sheet1", SourceRow: 2}},
		},
		Report: store.ImportReport{FileHash: "c2026-g1", Path: "2026.xlsx", RowCount: 1},
	}); err != nil {
		t.Fatal(err)
	}

	// 在 2025 级历史阶段高一（2025-2026 学年）补录同一名教师，不应误报与 2026-2027 学年 2026 级跨届兼任
	backfillReq2025 := store.StageImportRequest{
		Kind:               "assignments",
		HistoricalBackfill: true,
		Data: store.ImportData{
			Classes:     []string{"538"},
			TeacherList: []store.ImportTeacher{{Name: "王跨年", Subject: "physics", SourceSheet: "Sheet1", SourceRow: 2}},
			Assignments: []store.ImportAssignment{{ClassName: "538", Subject: "physics", TeacherName: "王跨年", SourceSheet: "Sheet1", SourceRow: 2}},
		},
		Report: store.ImportReport{FileHash: "c2025-g1-hist", Path: "2025_hist.xlsx", RowCount: 1},
	}
	prev2025, err := s.ValidateStageImport(ctx, c2025.ID, store.EncodeStageID(c2025.ID, store.PhaseG1), backfillReq2025)
	if err != nil {
		t.Fatal(err)
	}
	for _, iss := range prev2025.Issues {
		if iss.Code == "teacher_cross_grade" {
			t.Fatalf("unexpected cross-grade warning across different academic years: %+v", iss)
		}
	}
	if _, err := s.ApplyStageImport(ctx, c2025.ID, store.EncodeStageID(c2025.ID, store.PhaseG1), backfillReq2025); err != nil {
		t.Fatal(err)
	}

	// 同为 2025-2026 学年的 2024 级高二历史阶段补录同一名教师时，应精准检出与 2025 级 538 班同届并发兼任（且不包含 2026 级）
	prev2024, err := s.ValidateStageImport(ctx, c2024.ID, store.EncodeStageID(c2024.ID, store.PhaseG2), store.StageImportRequest{
		Kind:               "assignments",
		HistoricalBackfill: true,
		Data: store.ImportData{
			Classes:     []string{"513"},
			TeacherList: []store.ImportTeacher{{Name: "王跨年", Subject: "physics", SourceSheet: "Sheet1", SourceRow: 2}},
			Assignments: []store.ImportAssignment{{ClassName: "513", Subject: "physics", TeacherName: "王跨年", SourceSheet: "Sheet1", SourceRow: 2}},
		},
		Report: store.ImportReport{FileHash: "c2024-g2-hist", Path: "2024_hist.xlsx", RowCount: 1},
	})
	if err != nil {
		t.Fatal(err)
	}
	foundSameAY := false
	for _, iss := range prev2024.Issues {
		if iss.Code == "teacher_cross_grade" {
			foundSameAY = true
			if len(iss.Args) < 2 || iss.Args[1] != "2025级 538" {
				t.Fatalf("expected same-AY cross-grade target '2025级 538', got args=%+v", iss.Args)
			}
		}
	}
	if !foundSameAY {
		t.Fatalf("expected same-AY cross-grade warning for 2024级 g2 vs 2025级 g1, got issues=%+v", prev2024.Issues)
	}
}

func TestGetTeacherProfileIndexedBatchRowsAndCoTeachers(t *testing.T) {
	ctx := context.Background()
	s, _ := openCohortStorePath(t)
	defer s.Close()

	pv, err := s.EnsureDefaultPlan(ctx)
	if err != nil {
		t.Fatal(err)
	}
	cohort, err := s.CreateCohort(ctx, 2024, 2026)
	if err != nil {
		t.Fatal(err)
	}
	cls1, err := s.CreateClass(ctx, cohort.ID, store.PhaseG3, "513", "physics", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	cls2, err := s.CreateClass(ctx, cohort.ID, store.PhaseG3, "514", "physics", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	tMain, err := s.CreateTeacher(ctx, store.ImportTeacher{Name: "主讲师", Subject: "chinese"})
	if err != nil {
		t.Fatal(err)
	}
	tCo, err := s.CreateTeacher(ctx, store.ImportTeacher{Name: "合教老师", Subject: "chinese"})
	if err != nil {
		t.Fatal(err)
	}
	tOther, err := s.CreateTeacher(ctx, store.ImportTeacher{Name: "其他班老师", Subject: "chinese"})
	if err != nil {
		t.Fatal(err)
	}
	ex, err := s.CreateExam(ctx, store.CreateExamInput{
		AcademicYearStart: 2026, Term: "autumn", ExamType: "midterm",
		Name: "2026-2027学年第一学期期中考试", ExamDate: "2026-11-17", CohortIDs: []int64{cohort.ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	ec, err := s.GetExamCohort(ctx, ex.ID, cohort.ID)
	if err != nil {
		t.Fatal(err)
	}
	assess, err := s.AssessmentForExamCohort(ctx, ec.ID)
	if err != nil {
		t.Fatal(err)
	}

	_, err = s.SaveAssessmentRun(ctx, assess.ID, pv.ID, "batch-profile-test", nil, calc.Result{
		Rows: []calc.Row{
			{
				TeachingGroupID:   "1001",
				TeachingGroupName: "513",
				Subject:           "chinese",
				ClassName:         cls1.Name,
				TeacherIDs:        []string{strconv.FormatInt(tMain.ID, 10), strconv.FormatInt(tCo.ID, 10)},
				TeacherNames:      []string{"主讲师", "合教老师"},
				ClassCount:        50,
				ClassAverage:      98.5,
				PassScore:         36.2,
				Total:             95.4,
				Rank:              1,
				TierIndex:         1,
				Points:            70,
				Participants:      []calc.Participant{{StudentNo: "51301", Name: "占位大报文"}},
			},
			{
				TeachingGroupID:   "1002",
				TeachingGroupName: "514",
				Subject:           "chinese",
				ClassName:         cls2.Name,
				TeacherIDs:        []string{strconv.FormatInt(tOther.ID, 10)},
				TeacherNames:      []string{"其他班老师"},
				ClassCount:        50,
				ClassAverage:      90.0,
				Total:             80.0,
				Rank:              2,
				TierIndex:         2,
				Points:            67,
				Participants:      []calc.Participant{{StudentNo: "51401", Name: "其他班大报文"}},
			},
		},
		Personal: []calc.PersonalScore{
			{TeacherID: strconv.FormatInt(tMain.ID, 10), TeacherName: tMain.Name, Grade: store.PhaseG3, Subject: "chinese", GroupPoints: []float64{70}, Score: 70},
			{TeacherID: strconv.FormatInt(tOther.ID, 10), TeacherName: tOther.Name, Grade: store.PhaseG3, Subject: "chinese", GroupPoints: []float64{67}, Score: 67},
		},
	}, true)
	if err != nil {
		t.Fatal(err)
	}

	prof, err := s.GetTeacherProfile(ctx, tMain.ID)
	if err != nil {
		t.Fatalf("GetTeacherProfile: %v", err)
	}
	if len(prof.CohortHistories) != 1 || len(prof.CohortHistories[0].Exams) != 1 {
		t.Fatalf("unexpected cohort histories: %+v", prof.CohortHistories)
	}
	classRows := prof.CohortHistories[0].Exams[0].ClassRows
	if len(classRows) != 1 {
		t.Fatalf("expected only target teacher's 1 class row, got %+v", classRows)
	}
	got := classRows[0]
	if got.ClassName != "513" || got.ClassAverage != 98.5 || got.PassScore != 36.2 || got.Total != 95.4 {
		t.Fatalf("unexpected class row metrics: %+v", got)
	}
	if len(got.TeacherIDs) != 2 || got.TeacherNames != `["主讲师","合教老师"]` {
		t.Fatalf("expected both co-teachers preserved, got ids=%v names=%s", got.TeacherIDs, got.TeacherNames)
	}
	if got.ParticipantsJSON != "" {
		t.Fatalf("expected ParticipantsJSON omitted for lean teacher profile load, got %q", got.ParticipantsJSON)
	}
}
