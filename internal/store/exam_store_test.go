package store_test

import (
	"context"
	"errors"
	"math"
	"path/filepath"
	"testing"

	"tally/internal/store"
)

type examFixture struct {
	Store    *store.Store
	Path     string
	CohortID int64
	StageID  int64
	ExamID   int64
}

func newExamFixture(t *testing.T) examFixture {
	t.Helper()
	ctx := context.Background()
	s, path := openCohortStorePath(t)
	t.Cleanup(func() { s.Close() })
	if _, err := s.EnsureDefaultPlan(ctx); err != nil {
		t.Fatal(err)
	}
	cohort, err := s.CreateCohort(ctx, 2026, 2026)
	if err != nil {
		t.Fatal(err)
	}
	stage, err := s.GetCohortStage(ctx, cohort.ID, 2026)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Dir(path)
	roster := store.ImportReport{
		FileHash: "roster", Path: "roster.xlsx",
		StoredPath: filepath.Join(dir, "files", "roster.xlsx"),
		RowCount:   2,
		Sheets:     []store.ImportSheet{{Name: "学生名单", Role: "students", HeaderRow: 1, Rows: 2}},
	}
	if _, err := s.MergeStageRoster(ctx, cohort.ID, stage.ID, store.ImportData{
		Students: []store.ImportStudent{
			{StudentNo: "001", Name: "甲", ClassName: "1班", Track: "physics", Status: "active", SourceSheet: "学生名单", SourceRow: 2},
			{StudentNo: "002", Name: "乙", ClassName: "1班", Track: "history", Status: "active", SourceSheet: "学生名单", SourceRow: 3},
		},
	}, roster); err != nil {
		t.Fatal(err)
	}
	assignments := store.ImportReport{
		FileHash: "assignments", Path: "assignments.xlsx",
		StoredPath: filepath.Join(dir, "files", "assignments.xlsx"),
		RowCount:   2,
		Sheets:     []store.ImportSheet{{Name: "任课教师", Role: "teachers", HeaderRow: 1, Rows: 2}},
	}
	if _, err := s.MergeStageAssignments(ctx, cohort.ID, stage.ID, store.ImportData{
		Assignments: []store.ImportAssignment{
			{ClassName: "1班", Subject: "chinese", TeacherName: "张老师", SourceSheet: "任课教师", SourceRow: 2},
			{ClassName: "1班", Subject: "math", TeacherName: "李老师", SourceSheet: "任课教师", SourceRow: 3},
		},
	}, assignments); err != nil {
		t.Fatal(err)
	}
	exam, err := s.CreateExam(ctx, store.CreateExamInput{
		AcademicYearStart: 2026, Term: store.ExamTermFirst, ExamType: store.ExamMidterm,
		Name: "期中考试", ExamDate: "2026-11-10", CohortIDs: []int64{cohort.ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	return examFixture{Store: s, Path: path, CohortID: cohort.ID, StageID: stage.ID, ExamID: exam.ID}
}

func (f examFixture) assessment(t *testing.T) store.Assessment {
	t.Helper()
	examCohort, err := f.Store.GetExamCohort(context.Background(), f.ExamID, f.CohortID)
	if err != nil {
		t.Fatal(err)
	}
	assessment, err := f.Store.AssessmentForExamCohort(context.Background(), examCohort.ID)
	if err != nil {
		t.Fatal(err)
	}
	return assessment
}

func TestCreateExamWritesDefaultPlanVersionAndSubjectMarks(t *testing.T) {
	ctx := context.Background()
	s, _ := openCohortStorePath(t)
	t.Cleanup(func() { s.Close() })
	cohort, err := s.CreateCohort(ctx, 2026, 2026)
	if err != nil {
		t.Fatal(err)
	}
	defaultVersion, err := s.EnsureDefaultPlan(ctx)
	if err != nil {
		t.Fatal(err)
	}
	exam, err := s.CreateExam(ctx, store.CreateExamInput{
		AcademicYearStart: 2026, Term: store.ExamTermFirst, ExamType: store.ExamFinal,
		Name: "期末考试", ExamDate: "2026-12-20", CohortIDs: []int64{cohort.ID},
		SubjectMarks: map[int64]map[string]float64{
			cohort.ID: {"chinese": 160, "math": 120},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	examCohort, err := s.GetExamCohort(ctx, exam.ID, cohort.ID)
	if err != nil {
		t.Fatal(err)
	}
	assessment, err := s.AssessmentForExamCohort(ctx, examCohort.ID)
	if err != nil {
		t.Fatal(err)
	}
	if assessment.PlanVersion != defaultVersion.ID {
		t.Fatalf("plan version = %d, want %d", assessment.PlanVersion, defaultVersion.ID)
	}
	subjects, err := s.ListExamSubjects(ctx, exam.ID, cohort.ID)
	if err != nil {
		t.Fatal(err)
	}
	marks := map[string]float64{}
	for _, subject := range subjects {
		marks[subject.Subject] = subject.FullMark
	}
	if marks["chinese"] != 160 || marks["math"] != 120 {
		t.Fatalf("subject marks = %+v", marks)
	}
}

func TestExamRosterScoresAndQuality(t *testing.T) {
	ctx := context.Background()
	f := newExamFixture(t)
	summary, err := f.Store.GenerateExamRoster(ctx, f.ExamID, f.CohortID, "")
	if err != nil {
		t.Fatal(err)
	}
	if summary.Inserted != 2 {
		t.Fatalf("roster summary = %+v", summary)
	}
	tracks, err := f.Store.ListTracks(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(tracks) == 0 {
		t.Fatal("no tracks")
	}
	assessment := f.assessment(t)
	tier := defaultTierKey(t, f.Store, assessment)
	target := 4.0
	groups, err := f.Store.ListTeachingGroups(ctx, f.StageID, "chinese")
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) == 0 {
		t.Fatal("no chinese teaching group")
	}
	classes, err := f.Store.ListClasses(ctx, f.CohortID, f.StageID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Store.SaveStatGroup(ctx, store.StatGroupInput{
		AssessmentID: assessment.ID, Subject: "chinese", Name: "语文合并组",
		LeadClassID: classes[0].ID, Target: &target,
		MemberGroupIDs: []int64{groups[0].ID},
	}); err != nil {
		t.Fatal(err)
	}
	if err := f.Store.SetClassTarget(ctx, assessment.ID, classes[0].ID, tier, 4); err != nil {
		t.Fatal(err)
	}
	report := store.ImportReport{
		FileHash: "scores", Path: "scores.xlsx", RowCount: 2,
		Sheets: []store.ImportSheet{{Name: "成绩", Role: "scores", HeaderRow: 1, Rows: 2}},
	}
	_, err = f.Store.ApplyExamImport(ctx, store.ExamImportRequest{
		ExamID: f.ExamID, CohortID: f.CohortID, Kind: store.ExamImportScores,
		Report: report,
		Data: store.ImportData{Students: []store.ImportStudent{
			{StudentNo: "001", Scores: map[string]float64{"chinese": 90}, Flags: map[string]string{}},
			{StudentNo: "002", Scores: map[string]float64{"chinese": 200}, Flags: map[string]string{}},
		}},
	})
	if !errors.Is(err, store.ErrImportBlocked) {
		t.Fatalf("apply error = %v", err)
	}
	target = 4
	imported, err := f.Store.ApplyExamImport(ctx, store.ExamImportRequest{
		ExamID: f.ExamID, CohortID: f.CohortID, Kind: store.ExamImportScores,
		Report: report,
		Data: store.ImportData{Students: []store.ImportStudent{
			{StudentNo: "001", Scores: map[string]float64{"chinese": 90}, Flags: map[string]string{}},
			{StudentNo: "002", Scores: map[string]float64{"chinese": 88}, Flags: map[string]string{}},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if imported.Inserted != 2 {
		t.Fatalf("score summary = %+v", imported)
	}
	bands, err := f.Store.ExamScoreBands(ctx, f.ExamID, f.CohortID)
	if err != nil {
		t.Fatal(err)
	}
	if len(bands) == 0 {
		t.Fatal("no score bands")
	}
	averages, err := f.Store.ExamClassAverages(ctx, f.ExamID, f.CohortID)
	if err != nil {
		t.Fatal(err)
	}
	if len(averages) != 1 || averages[0].Count != 2 {
		t.Fatalf("class averages = %+v", averages)
	}
	runs, err := f.Store.ListExamImportRuns(ctx, assessment.ExamCohortID)
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != 1 || len(runs[0].Sheets) != 1 {
		t.Fatalf("runs = %+v", runs)
	}
	detail, err := f.Store.GetImportRun(ctx, runs[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(detail.Run.Sheets) != 1 || detail.Run.Sheets[0].Name != "成绩" {
		t.Fatalf("detail = %+v", detail.Run)
	}
}

func defaultTierKey(t *testing.T, s *store.Store, assessment store.Assessment) string {
	t.Helper()
	keys, err := s.AssessmentTierKeys(context.Background(), assessment.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(keys) == 0 {
		t.Fatal("no tier keys")
	}
	return keys[0]
}

func TestStatGroupAndTargetStayInsideAssessment(t *testing.T) {
	ctx := context.Background()
	f := newExamFixture(t)
	assessment := f.assessment(t)
	classes, err := f.Store.ListClasses(ctx, f.CohortID, f.StageID)
	if err != nil {
		t.Fatal(err)
	}
	groups, err := f.Store.ListTeachingGroups(ctx, f.StageID, "math")
	if err != nil {
		t.Fatal(err)
	}
	target := 3.0
	firstID, err := f.Store.SaveStatGroup(ctx, store.StatGroupInput{
		AssessmentID: assessment.ID, Subject: "math", Name: "数学合并组",
		LeadClassID: classes[0].ID, Target: &target,
		MemberGroupIDs: []int64{groups[0].ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	other, otherCohortID, otherStageID := f.assessmentOther(t)
	otherClasses, err := f.Store.ListClasses(ctx, otherCohortID, otherStageID)
	if err != nil {
		t.Fatal(err)
	}
	otherGroups, err := f.Store.ListTeachingGroups(ctx, otherStageID, "math")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Store.SaveStatGroup(ctx, store.StatGroupInput{
		ID: firstID, AssessmentID: other.ID, Subject: "math", Name: "数学合并组",
		LeadClassID: otherClasses[0].ID, Target: &target,
		MemberGroupIDs: []int64{otherGroups[0].ID},
	}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("cross assessment save error = %v", err)
	}
	if err := f.Store.DeleteStatGroup(ctx, other.ID, firstID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("cross assessment delete error = %v", err)
	}
	if _, err := f.Store.SaveStatGroup(ctx, store.StatGroupInput{
		AssessmentID: other.ID, Subject: "math", Name: "数学合并组",
		LeadClassID: otherClasses[0].ID, Target: &target,
		MemberGroupIDs: []int64{otherGroups[0].ID},
	}); err != nil {
		t.Fatalf("independent group in another assessment: %v", err)
	}
}

func TestExamImportRecordsIssuesAndSourceRows(t *testing.T) {
	ctx := context.Background()
	f := newExamFixture(t)
	dir := filepath.Dir(f.Path)
	studentImport := store.ImportReport{
		FileHash: "stage-roster", Path: "students.xlsx",
		StoredPath: filepath.Join(dir, "files", "students.xlsx"),
		RowCount:   1,
		Sheets:     []store.ImportSheet{{Name: "学生名单", Role: "students", HeaderRow: 1, Rows: 1}},
	}
	if _, err := f.Store.MergeStageRoster(ctx, f.CohortID, f.StageID, store.ImportData{
		Students: []store.ImportStudent{
			{StudentNo: "003", Name: "丙", ClassName: "1班", Status: "active", SourceSheet: "学生名单", SourceRow: 2},
		},
	}, studentImport); err != nil {
		t.Fatal(err)
	}
	first := store.ImportReport{
		FileHash: "roster-a", Path: "roster-a.xlsx",
		StoredPath: filepath.Join(dir, "files", "roster-a.xlsx"),
		RowCount:   2,
		Sheets:     []store.ImportSheet{{Name: "报名名单", Role: "roster", HeaderRow: 1, Rows: 2}},
	}
	request := store.ExamImportRequest{
		ExamID: f.ExamID, CohortID: f.CohortID, Kind: store.ExamImportRoster,
		Report: first,
		Data: store.ImportData{Roster: []store.ImportRoster{
			{StudentNo: "001", Name: "甲", ClassName: "1班", Track: "physics",
				SourceSheet: "报名名单", SourceRow: 2},
			{StudentNo: "003", Name: "丙", ClassName: "1班",
				SourceSheet: "报名名单", SourceRow: 3},
		}},
	}
	if _, err := f.Store.ApplyExamImport(ctx, request); err != nil {
		t.Fatal(err)
	}
	entries, _, err := f.Store.ListExamRoster(ctx, store.ExamRosterFilter{ExamID: f.ExamID, CohortID: f.CohortID})
	if err != nil {
		t.Fatal(err)
	}
	sources := map[string]store.ExamRosterEntry{}
	for _, entry := range entries {
		sources[entry.StudentNo] = entry
	}
	if sources["003"].SourceSheet != "报名名单" || sources["003"].SourceRow != 3 {
		t.Fatalf("roster source = %+v", sources["003"])
	}
	runs, err := f.Store.ListExamImportRuns(ctx, f.assessment(t).ExamCohortID)
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != 1 {
		t.Fatalf("runs = %+v", runs)
	}
	issues, err := f.Store.ListImportIssues(ctx, runs[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(issues) != 1 || issues[0].Code != "missing_track" || issues[0].Row != 3 ||
		len(issues[0].Args) != 1 || issues[0].Args[0] != "003" {
		t.Fatalf("issues = %+v", issues)
	}
	if _, err := f.Store.ApplyExamImport(ctx, request); !errors.Is(err, store.ErrDuplicateImport) {
		t.Fatalf("duplicate import error = %v", err)
	}
	second := store.ImportReport{
		FileHash: "roster-b", Path: "roster-b.xlsx",
		StoredPath: filepath.Join(dir, "files", "roster-b.xlsx"),
		RowCount:   2,
		Sheets:     []store.ImportSheet{{Name: "核对名单", Role: "roster", HeaderRow: 1, Rows: 2}},
	}
	request.Report = second
	request.Data.Roster[1].SourceSheet = "核对名单"
	request.Data.Roster[1].SourceRow = 9
	if _, err := f.Store.ApplyExamImport(ctx, request); err != nil {
		t.Fatal(err)
	}
	entries, _, err = f.Store.ListExamRoster(ctx, store.ExamRosterFilter{ExamID: f.ExamID, CohortID: f.CohortID})
	if err != nil {
		t.Fatal(err)
	}
	sources = map[string]store.ExamRosterEntry{}
	for _, entry := range entries {
		sources[entry.StudentNo] = entry
	}
	if sources["003"].SourceSheet != "核对名单" || sources["003"].SourceRow != 9 {
		t.Fatalf("roster source after second import = %+v", sources["003"])
	}
	runs, err = f.Store.ListExamImportRuns(ctx, f.assessment(t).ExamCohortID)
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != 2 {
		t.Fatalf("runs after second import = %+v", runs)
	}
	issues, err = f.Store.ListImportIssues(ctx, runs[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(issues) != 1 || issues[0].Row != 9 {
		t.Fatalf("latest issues = %+v", issues)
	}
	scoreReport := store.ImportReport{
		FileHash: "scores-a", Path: "scores-a.xlsx",
		StoredPath: filepath.Join(dir, "files", "scores-a.xlsx"),
		RowCount:   1,
		Sheets:     []store.ImportSheet{{Name: "成绩单", Role: "scores", HeaderRow: 1, Rows: 1}},
	}
	if _, err := f.Store.ApplyExamImport(ctx, store.ExamImportRequest{
		ExamID: f.ExamID, CohortID: f.CohortID, Kind: store.ExamImportScores,
		Report: scoreReport,
		Data: store.ImportData{Students: []store.ImportStudent{
			{StudentNo: "001", Scores: map[string]float64{"chinese": 105},
				Flags: map[string]string{}, SourceSheet: "成绩单", SourceRow: 7},
		}},
	}); err != nil {
		t.Fatal(err)
	}
	scores, _, err := f.Store.ListExamScores(ctx, store.ExamScoreFilter{ExamID: f.ExamID, CohortID: f.CohortID})
	if err != nil {
		t.Fatal(err)
	}
	if len(scores) != 1 || scores[0].SourceSheet != "成绩单" || scores[0].SourceRow != 7 {
		t.Fatalf("scores = %+v", scores)
	}
}

func (f examFixture) assessmentOther(t *testing.T) (store.Assessment, int64, int64) {
	t.Helper()
	ctx := context.Background()
	cohort, err := f.Store.CreateCohort(ctx, 2025, 2026)
	if err != nil {
		t.Fatal(err)
	}
	stage, err := f.Store.GetCohortStage(ctx, cohort.ID, 2026)
	if err != nil {
		t.Fatal(err)
	}
	roster := store.ImportReport{
		FileHash: "other-roster", Path: "other-roster.xlsx",
		StoredPath: filepath.Join("files", "other-roster.xlsx"),
		RowCount:   1,
		Sheets:     []store.ImportSheet{{Name: "学生名单", Role: "students", HeaderRow: 1, Rows: 1}},
	}
	if _, err := f.Store.MergeStageRoster(ctx, cohort.ID, stage.ID, store.ImportData{
		Students: []store.ImportStudent{
			{StudentNo: "101", Name: "丙", ClassName: "1班", Status: "active", SourceSheet: "学生名单", SourceRow: 2},
		},
	}, roster); err != nil {
		t.Fatal(err)
	}
	assignments := store.ImportReport{
		FileHash: "other-assignments", Path: "other-assignments.xlsx",
		StoredPath: filepath.Join("files", "other-assignments.xlsx"),
		RowCount:   1,
		Sheets:     []store.ImportSheet{{Name: "任课教师", Role: "teachers", HeaderRow: 1, Rows: 1}},
	}
	if _, err := f.Store.MergeStageAssignments(ctx, cohort.ID, stage.ID, store.ImportData{
		Assignments: []store.ImportAssignment{
			{ClassName: "1班", Subject: "math", TeacherName: "王老师", SourceSheet: "任课教师", SourceRow: 2},
		},
	}, assignments); err != nil {
		t.Fatal(err)
	}
	exam, err := f.Store.CreateExam(ctx, store.CreateExamInput{
		AcademicYearStart: 2026, Term: store.ExamTermSecond, ExamType: store.ExamFinal,
		Name: "期末考试", ExamDate: "2027-01-10", CohortIDs: []int64{cohort.ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	examCohort, err := f.Store.GetExamCohort(ctx, exam.ID, cohort.ID)
	if err != nil {
		t.Fatal(err)
	}
	assessment, err := f.Store.AssessmentForExamCohort(ctx, examCohort.ID)
	if err != nil {
		t.Fatal(err)
	}
	return assessment, cohort.ID, stage.ID
}

func TestStage3MonthlyOnDemandAssessmentAndRosterSync(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()

	cohort, err := s.CreateCohort(ctx, 2026, 2026)
	if err != nil {
		t.Fatal(err)
	}
	stage, err := s.GetCohortStage(ctx, cohort.ID, 2026)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.MergeStageRoster(ctx, cohort.ID, stage.ID, store.ImportData{
		Students: []store.ImportStudent{
			{StudentNo: "2026001", Name: "张三", ClassName: "1班", Track: "physics", Elective: "物化生", CandidateCode: "C001", Status: "active", SourceSheet: "学生名单", SourceRow: 2},
			{StudentNo: "2026002", Name: "李四", ClassName: "1班", Track: "physics", Elective: "物化生", CandidateCode: "C002", Status: "active", SourceSheet: "学生名单", SourceRow: 3},
		},
	}, store.ImportReport{FileHash: "s3-roster-sync-1", Path: "students.xlsx"}); err != nil {
		t.Fatal(err)
	}

	// 新建月考（默认不创建考核记录，且只读查找应返回 false）。
	monthly, err := s.CreateExam(ctx, store.CreateExamInput{
		AcademicYearStart: 2026, Term: store.ExamTermFirst, ExamType: store.ExamMonthly,
		Name: "10月月考", ExamDate: "2026-10-18", CohortIDs: []int64{cohort.ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	if monthly.Status != "draft" {
		t.Fatalf("monthly initial status = %q, want draft", monthly.Status)
	}
	ec, err := s.GetExamCohort(ctx, monthly.ID, cohort.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, err := s.FindAssessmentForExamCohort(ctx, ec.ID); err != nil || ok {
		t.Fatalf("FindAssessmentForExamCohort = (%v, %v), want (false, nil)", ok, err)
	}

	// 导入带有班级与选科异动的参考名单，并导入纯记分成绩。
	if _, err := s.ApplyExamImport(ctx, store.ExamImportRequest{
		ExamID: monthly.ID, CohortID: cohort.ID, Kind: store.ExamImportRoster,
		Data: store.ImportData{Roster: []store.ImportRoster{
			{StudentNo: "2026001", Name: "张三", ClassName: "2班", Track: "history", Elective: "历政地", CandidateNo: "260101", SourceRow: 2},
			{StudentNo: "2026002", Name: "李四", ClassName: "1班", Track: "physics", Elective: "物化生", CandidateNo: "260102", SourceRow: 3},
		}},
		Report: store.ImportReport{FileHash: "s3-monthly-roster", Path: "monthly_roster.xlsx"},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ApplyExamImport(ctx, store.ExamImportRequest{
		ExamID: monthly.ID, CohortID: cohort.ID, Kind: store.ExamImportScores,
		Data: store.ImportData{Students: []store.ImportStudent{
			{StudentNo: "2026001", Name: "张三", ClassName: "2班", Scores: map[string]float64{"chinese": 115, "math": 122}, SourceRow: 2},
			{StudentNo: "2026002", Name: "李四", ClassName: "1班", Scores: map[string]float64{"chinese": 108, "math": 110}, SourceRow: 3},
		}},
		Report: store.ImportReport{FileHash: "s3-monthly-scores", Path: "monthly_scores.xlsx"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.RecomputeExamRanks(ctx, monthly.ID, cohort.ID); err != nil {
		t.Fatal(err)
	}
	gotMonthly, err := s.GetExam(ctx, monthly.ID)
	if err != nil {
		t.Fatal(err)
	}
	if gotMonthly.Status != "scored" {
		t.Fatalf("monthly status after scores = %q, want scored", gotMonthly.Status)
	}
	if _, ok, err := s.FindAssessmentForExamCohort(ctx, ec.ID); err != nil || ok {
		t.Fatalf("FindAssessmentForExamCohort after scores = (%v, %v), want false", ok, err)
	}

	// 验证成绩无需开启考核即已自动进入学生三年成长档案。
	track, err := s.QueryStudentTracking(ctx, cohort.ID, 0, "2026001")
	if err != nil {
		t.Fatal(err)
	}
	if len(track.Points) != 1 || track.Points[0].ExamName != "10月月考" || track.Points[0].GradeRank != 1 {
		t.Fatalf("unexpected student tracking points: %+v", track.Points)
	}

	// 验证名单异动检测与一键同步到学生主档 + 异动时间线。
	drifts, err := s.ListExamRosterDrift(ctx, monthly.ID, cohort.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(drifts) != 1 || drifts[0].StudentNo != "2026001" || !drifts[0].ClassChanged || !drifts[0].TrackChanged {
		t.Fatalf("unexpected drifts: %+v", drifts)
	}
	synced, err := s.SyncExamRosterToStudents(ctx, monthly.ID, cohort.ID)
	if err != nil || synced != 1 {
		t.Fatalf("SyncExamRosterToStudents = (%d, %v), want (1, nil)", synced, err)
	}
	driftsAfter, err := s.ListExamRosterDrift(ctx, monthly.ID, cohort.ID)
	if err != nil || len(driftsAfter) != 0 {
		t.Fatalf("expected 0 drifts after sync, got %d (%v)", len(driftsAfter), err)
	}
	prof, err := s.GetStudentProfile(ctx, track.StudentID)
	if err != nil {
		t.Fatal(err)
	}
	if prof.Student.ClassName != "2班" || prof.Student.Track != "history" {
		t.Fatalf("student master not updated: %+v", prof.Student)
	}
	var classEv, trackEv bool
	for _, ev := range prof.Events {
		if ev.EventType == "class_changed" {
			classEv = true
		}
		if ev.EventType == "track_changed" {
			trackEv = true
		}
	}
	if !classEv || !trackEv {
		t.Fatalf("expected class_changed and track_changed events, got %+v", prof.Events)
	}

	// 按需开启量化考核 + 归档状态。
	enabledAssess, err := s.EnableAssessmentForExamCohort(ctx, ec.ID)
	if err != nil || enabledAssess.ID <= 0 {
		t.Fatalf("EnableAssessmentForExamCohort = (%+v, %v)", enabledAssess, err)
	}
	if err := s.ArchiveExam(ctx, monthly.ID); err != nil {
		t.Fatal(err)
	}
	archivedExam, err := s.GetExam(ctx, monthly.ID)
	if err != nil || archivedExam.Status != "archived" {
		t.Fatalf("archived status = %q, err=%v", archivedExam.Status, err)
	}
}

func TestApplyExamImportMissingRosterStudentsAtomicAndUndoable(t *testing.T) {
	ctx := context.Background()
	f := newExamFixture(t)
	ec, err := f.Store.GetExamCohort(ctx, f.ExamID, f.CohortID)
	if err != nil {
		t.Fatal(err)
	}
	req := store.ExamImportRequest{
		ExamID:   f.ExamID,
		CohortID: f.CohortID,
		Kind:     store.ExamImportScores,
		Data: store.ImportData{
			Students: []store.ImportStudent{
				{
					StudentNo:   "2026999",
					Name:        "新补录学生",
					ClassName:   "9班",
					Track:       "physics",
					Scores:      map[string]float64{"chinese": 115},
					SourceSheet: "成绩",
					SourceRow:   2,
				},
			},
		},
		Report: store.ImportReport{
			FileHash: "exam-scores-missing-student",
			Path:     "scores.xlsx",
			RowCount: 1,
			Sheets:   []store.ImportSheet{{Name: "成绩", Role: "scores", HeaderRow: 1, Rows: 1}},
		},
	}
	summary, err := f.Store.ApplyExamImport(ctx, req)
	if err != nil {
		t.Fatalf("ApplyExamImport error = %v", err)
	}
	if summary.Inserted == 0 {
		t.Fatalf("expected inserted > 0, got %+v", summary)
	}
	students, total, err := f.Store.ListStudents(ctx, store.StudentFilter{StageID: f.StageID, Query: "2026999"})
	if err != nil || total != 1 || len(students) != 1 {
		t.Fatalf("expected missing student created, total=%d err=%v", total, err)
	}
	runs, err := f.Store.ListExamImportRuns(ctx, ec.ID)
	if err != nil || len(runs) == 0 {
		t.Fatalf("ListExamImportRuns = (%+v, %v)", runs, err)
	}
	if err := f.Store.UndoImportRun(ctx, runs[0].ID); err != nil {
		t.Fatalf("UndoImportRun error = %v", err)
	}
	_, totalAfter, err := f.Store.ListStudents(ctx, store.StudentFilter{StageID: f.StageID, Query: "2026999"})
	if err != nil {
		t.Fatal(err)
	}
	if totalAfter != 0 {
		t.Fatalf("expected missing student removed after undo, got %d", totalAfter)
	}
	classes, err := f.Store.ListClasses(ctx, f.CohortID, f.StageID)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range classes {
		if c.Name == "9班" {
			t.Fatalf("expected class 9班 removed after undo, still present: %+v", c)
		}
	}
}

func TestCreateClassAutoCreatesAdminTeachingGroups(t *testing.T) {
	s, _ := openCohortStorePath(t)
	t.Cleanup(func() { s.Close() })
	ctx := context.Background()
	cohort, err := s.CreateCohort(ctx, 2026, 2026)
	if err != nil {
		t.Fatalf("CreateCohort: %v", err)
	}
	cls, err := s.CreateClass(ctx, cohort.ID, store.PhaseG1, "10班", "physics", "101", nil)
	if err != nil {
		t.Fatalf("CreateClass: %v", err)
	}
	subjects, err := s.ListSubjects(ctx)
	if err != nil {
		t.Fatalf("ListSubjects: %v", err)
	}
	enabledCount := 0
	for _, subj := range subjects {
		if subj.Enabled {
			enabledCount++
		}
	}
	groups, err := s.ListTeachingGroups(ctx, store.EncodeStageID(cohort.ID, store.PhaseG1), "")
	if err != nil {
		t.Fatalf("ListTeachingGroups: %v", err)
	}
	matched := 0
	for _, g := range groups {
		if g.AdminClassID == cls.ID && g.Kind == "admin" && g.Name == "10班" {
			matched++
		}
	}
	if matched != enabledCount {
		t.Fatalf("expected %d admin teaching groups for new class, got %d", enabledCount, matched)
	}
}

func TestUpdateExamScoreValidation(t *testing.T) {
	f := newExamFixture(t)
	ctx := context.Background()
	students, _, err := f.Store.ListStudents(ctx, store.StudentFilter{StageID: f.StageID})
	if err != nil || len(students) == 0 {
		t.Fatalf("ListStudents: %v, len=%d", err, len(students))
	}
	if _, err := f.Store.ApplyExamImport(ctx, store.ExamImportRequest{
		ExamID: f.ExamID, CohortID: f.CohortID, Kind: store.ExamImportRoster,
		Data: store.ImportData{
			Roster: []store.ImportRoster{
				{StudentNo: students[0].StudentNo, Name: students[0].Name, ClassName: "1班", Track: "physics"},
			},
		},
		Report: store.ImportReport{FileHash: "r1", Path: "r.xlsx", RowCount: 1},
	}); err != nil {
		t.Fatalf("ApplyExamImport roster: %v", err)
	}
	badNaN := math.NaN()
	if err := f.Store.UpdateExamScore(ctx, f.ExamID, f.CohortID, students[0].ID, "chinese", &badNaN, ""); err == nil {
		t.Fatal("expected error for NaN score, got nil")
	}
	badInf := math.Inf(1)
	if err := f.Store.UpdateExamScore(ctx, f.ExamID, f.CohortID, students[0].ID, "chinese", &badInf, ""); err == nil {
		t.Fatal("expected error for +Inf score, got nil")
	}
	if err := f.Store.UpdateExamScore(ctx, f.ExamID, f.CohortID, students[0].ID, "chinese", nil, "void"); err == nil {
		t.Fatal("expected error for invalid flag 'void', got nil")
	}
	if err := f.Store.UpdateExamScore(ctx, f.ExamID, f.CohortID, students[0].ID, "chinese", nil, "absent"); err != nil {
		t.Fatalf("expected valid flag 'absent' to succeed, got %v", err)
	}
}

func TestAutoEnsureAssessmentStatGroups(t *testing.T) {
	f := newExamFixture(t)
	ctx := context.Background()
	assess := f.assessment(t)
	groups, err := f.Store.ListExamStatGroups(ctx, assess.ID)
	if err != nil {
		t.Fatalf("ListExamStatGroups: %v", err)
	}
	if len(groups) == 0 {
		t.Fatal("expected default 1:1 stat groups auto-created on CreateExam, got 0")
	}
}

func TestApplyExamImportInfersClassAliasFromRoster(t *testing.T) {
	ctx := context.Background()
	s, _ := openCohortStorePath(t)
	t.Cleanup(func() { s.Close() })
	if _, err := s.EnsureDefaultPlan(ctx); err != nil {
		t.Fatalf("EnsureDefaultPlan: %v", err)
	}
	cohort, err := s.CreateCohort(ctx, 2025, 2025)
	if err != nil {
		t.Fatalf("CreateCohort: %v", err)
	}
	stage, err := s.GetCohortStage(ctx, cohort.ID, 2025)
	if err != nil {
		t.Fatalf("GetCohortStage: %v", err)
	}
	if _, err := s.MergeStageRoster(ctx, cohort.ID, stage.ID, store.ImportData{
		Students: []store.ImportStudent{
			{Name: "甲一", ClassName: "卓越", Track: "physics", Elective: "物化生", Status: "active"},
			{Name: "甲二", ClassName: "卓越", Track: "physics", Elective: "物化生", Status: "active"},
			{Name: "乙一", ClassName: "鹭宁", Track: "history", Elective: "政史地", Status: "active"},
			{Name: "乙二", ClassName: "鹭宁", Track: "history", Elective: "政史地", Status: "active"},
			{Name: "丙一", ClassName: "537", Track: "physics", Elective: "物化生", Status: "active"},
		},
	}, store.ImportReport{FileHash: "stu-alias", Path: "students.xlsx", RowCount: 5}); err != nil {
		t.Fatalf("MergeStageRoster: %v", err)
	}
	exam, err := s.CreateExam(ctx, store.CreateExamInput{
		AcademicYearStart: 2025,
		Term:              store.ExamTermSecond,
		ExamType:          store.ExamMidterm,
		Name:              "2026春期中测试",
		ExamDate:          "2026-04-21",
		CohortIDs:         []int64{cohort.ID},
	})
	if err != nil {
		t.Fatalf("CreateExam: %v", err)
	}
	if _, err := s.GenerateExamRoster(ctx, exam.ID, cohort.ID, ""); err != nil {
		t.Fatalf("GenerateExamRoster: %v", err)
	}

	req := store.ExamImportRequest{
		ExamID:   exam.ID,
		CohortID: cohort.ID,
		Kind:     store.ExamImportScores,
		Data: store.ImportData{
			Students: []store.ImportStudent{
				{StudentNo: "90080001", Name: "甲一", ClassName: "800", Scores: map[string]float64{"chinese": 110}},
				{StudentNo: "90080002", Name: "甲二", ClassName: "800", Scores: map[string]float64{"chinese": 108}},
				{StudentNo: "90090001", Name: "乙一", ClassName: "900", Scores: map[string]float64{"chinese": 115}},
				{StudentNo: "90090002", Name: "乙二", ClassName: "900", Scores: map[string]float64{"chinese": 112}},
				{StudentNo: "90053701", Name: "丙一", ClassName: "537", Scores: map[string]float64{"chinese": 105}},
			},
		},
		Report: store.ImportReport{FileHash: "scores-alias", Path: "scores.xlsx", RowCount: 5},
	}

	preview, err := s.ValidateExamImport(ctx, req)
	if err != nil {
		t.Fatalf("ValidateExamImport: %v", err)
	}
	if preview.Blocking != 0 {
		t.Fatalf("expected 0 blocking issues, got %d: %+v", preview.Blocking, preview.Issues)
	}
	inferred := map[string]string{}
	for _, iss := range preview.Issues {
		if iss.Code == "class_alias_inferred" && len(iss.Args) == 2 {
			inferred[iss.Args[0]] = iss.Args[1]
		}
	}
	if inferred["800"] != "卓越" || inferred["900"] != "鹭宁" {
		t.Fatalf("expected aliases 800->卓越 and 900->鹭宁, got %+v (issues=%+v)", inferred, preview.Issues)
	}

	if _, err := s.ApplyExamImport(ctx, req); err != nil {
		t.Fatalf("ApplyExamImport: %v", err)
	}
	classes, err := s.ListClasses(ctx, cohort.ID, stage.ID)
	if err != nil {
		t.Fatalf("ListClasses: %v", err)
	}
	if len(classes) != 3 {
		t.Fatalf("expected 3 classes (no 800/900 created), got %d: %+v", len(classes), classes)
	}
	_, totalStu, err := s.ListStudents(ctx, store.StudentFilter{CohortID: cohort.ID})
	if err != nil {
		t.Fatalf("ListStudents: %v", err)
	}
	if totalStu != 5 {
		t.Fatalf("expected 5 students (no duplicates), got %d", totalStu)
	}
}
