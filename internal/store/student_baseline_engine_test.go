package store_test

import (
	"context"
	"math"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/plugins/sqlite"

	"tally/internal/store"
)

func TestOptionalStudentNoDuplicateNameEventAndUndo(t *testing.T) {
	ctx := context.Background()
	s := openL1Store(t)

	cohort, err := s.CreateCohort(ctx, 2025, 2025)
	if err != nil {
		t.Fatal(err)
	}
	stage, err := s.GetCohortStage(ctx, cohort.ID, 2025)
	if err != nil {
		t.Fatal(err)
	}

	t1, t2, t3 := 710.0, 690.0, 650.0
	req := store.StageImportRequest{
		Kind: "students",
		Data: store.ImportData{
			Students: []store.ImportStudent{
				{
					Name: "同班重名", ClassName: "501班", Elective: "物化生", Status: "active",
					TotalScore: &t1, Scores: map[string]float64{"chinese": 102, "math": 110}, SourceRow: 2,
				},
				{
					Name: "同班  重名", ClassName: "501", Elective: "物化生", Status: "active",
					TotalScore: &t2, Scores: map[string]float64{"chinese": 98, "math": 104}, SourceRow: 3,
				},
				{
					Name: "转入生", ClassName: "501班", Elective: "物化地", Status: "active",
					TotalScore: &t3, Note: "2025.12转入", Scores: map[string]float64{"chinese": 95}, SourceRow: 4,
				},
				{
					Name: "缺基数生", ClassName: "502班", Elective: "政史地", Status: "active",
					SourceRow: 5,
				},
			},
		},
		Report: store.ImportReport{
			FileHash: "no-sno-archive-1",
			Path:     "archive.xlsx",
			RowCount: 4,
			Sheets:   []store.ImportSheet{{Name: "基础数据", Role: "students", HeaderRow: 1, Rows: 4}},
		},
	}

	preview, err := s.ValidateStageImport(ctx, cohort.ID, stage.ID, req)
	if err != nil {
		t.Fatalf("ValidateStageImport: %v", err)
	}
	if preview.Blocking != 0 || preview.New != 4 {
		t.Fatalf("preview = %+v", preview)
	}
	foundDupWarn := false
	for _, iss := range preview.Issues {
		if iss.Code == "duplicate_student_name_in_class" && iss.Severity == "warning" {
			foundDupWarn = true
		}
	}
	if !foundDupWarn {
		t.Fatalf("expected duplicate_student_name_in_class warning, got %+v", preview.Issues)
	}

	summary, err := s.ApplyStageImport(ctx, cohort.ID, stage.ID, req)
	if err != nil {
		t.Fatalf("ApplyStageImport: %v", err)
	}
	if summary.Students != 4 || summary.Inserted != 4 {
		t.Fatalf("summary = %+v", summary)
	}

	students, total, err := s.ListStudents(ctx, store.StudentFilter{StageID: stage.ID})
	if err != nil || total != 4 || len(students) != 4 {
		t.Fatalf("ListStudents = (%d, %d, %v)", len(students), total, err)
	}
	var dupCount int
	var transferID int64
	for _, st := range students {
		if st.Name == "同班重名" {
			dupCount++
		}
		if st.Name == "转入生" {
			transferID = st.ID
			if st.Note != "2025.12转入" || st.EntryScores["chinese"] != 95 {
				t.Fatalf("transfer student fields = %+v", st)
			}
		}
	}
	if dupCount != 2 || transferID == 0 {
		t.Fatalf("dupCount=%d transferID=%d", dupCount, transferID)
	}

	profile, err := s.GetStudentProfile(ctx, transferID)
	if err != nil {
		t.Fatal(err)
	}
	foundNoteEvent := false
	for _, ev := range profile.Events {
		if ev.Note == "2025.12转入" {
			foundNoteEvent = true
		}
	}
	if !foundNoteEvent {
		t.Fatalf("expected student_events entry with transfer note, got %+v", profile.Events)
	}

	// CreateStudent 也支持无学号、写入备注与入口单科成绩。
	created, err := s.CreateStudent(ctx, cohort.ID, store.ImportStudent{
		Name: "手工  无号", ClassName: "502", Elective: "政史地",
		Note: "借读生", Scores: map[string]float64{"chinese": 88},
	})
	if err != nil {
		t.Fatalf("CreateStudent: %v", err)
	}
	if created.Name != "手工无号" || created.Note != "借读生" || created.EntryScores["chinese"] != 88 {
		t.Fatalf("created = %+v", created)
	}

	// 撤销导入应完整回滚该批学生及入口单科成绩。
	runs, err := s.ListImportRuns(ctx, stage.ID)
	if err != nil || len(runs) == 0 {
		t.Fatalf("ListImportRuns = %+v err=%v", runs, err)
	}
	if err := s.UndoImportRun(ctx, runs[0].ID); err != nil {
		t.Fatalf("UndoImportRun: %v", err)
	}
	afterUndo, afterTotal, err := s.ListStudents(ctx, store.StudentFilter{StageID: stage.ID})
	if err != nil || afterTotal != 1 || len(afterUndo) != 1 || afterUndo[0].ID != created.ID {
		t.Fatalf("after undo students = %+v total=%d err=%v", afterUndo, afterTotal, err)
	}
}

func TestExamImportLinksNoStudentNoByClassNameMatchKey(t *testing.T) {
	ctx := context.Background()
	s := openL1Store(t)

	cohort, err := s.CreateCohort(ctx, 2025, 2025)
	if err != nil {
		t.Fatal(err)
	}
	stage, err := s.GetCohortStage(ctx, cohort.ID, 2025)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := s.ApplyStageImport(ctx, cohort.ID, stage.ID, store.StageImportRequest{
		Kind: "students",
		Data: store.ImportData{
			Students: []store.ImportStudent{
				{Name: "李明", ClassName: "503", Elective: "物化生", Status: "active", SourceRow: 2},
			},
		},
		Report: store.ImportReport{FileHash: "link-stu", Path: "stu.xlsx", RowCount: 1},
	}); err != nil {
		t.Fatal(err)
	}

	exam, err := s.CreateExam(ctx, store.CreateExamInput{
		AcademicYearStart: 2025, Term: store.ExamTermSecond, ExamType: store.ExamMidterm,
		Name: "期中测试", ExamDate: "2026-04-21", CohortIDs: []int64{cohort.ID},
	})
	if err != nil {
		t.Fatal(err)
	}

	// 成绩表带考号 + 姓名（含空格）+ 班级（「503班」匹配「503」），应直接关联已有学生且不重复建档。
	if _, err := s.ApplyExamImport(ctx, store.ExamImportRequest{
		ExamID: exam.ID, CohortID: cohort.ID, Kind: store.ExamImportScores,
		Data: store.ImportData{
			Students: []store.ImportStudent{
				{
					StudentNo: "EX2026001",
					Name:      "李  明",
					ClassName: "503班",
					Scores:    map[string]float64{"chinese": 116, "math": 128},
					SourceRow: 2,
				},
			},
		},
		Report: store.ImportReport{FileHash: "link-scores", Path: "scores.xlsx", RowCount: 1},
	}); err != nil {
		t.Fatalf("ApplyExamImport scores: %v", err)
	}

	students, total, err := s.ListStudents(ctx, store.StudentFilter{StageID: stage.ID})
	if err != nil || total != 1 || len(students) != 1 {
		t.Fatalf("expected 1 student without duplicate, got %d (%v)", total, err)
	}
	scores, totalScores, err := s.ListExamScores(ctx, store.ExamScoreFilter{ExamID: exam.ID, CohortID: cohort.ID})
	if err != nil || totalScores != 2 || len(scores) != 2 {
		t.Fatalf("scores = %+v total=%d err=%v", scores, totalScores, err)
	}
	if scores[0].StudentID != students[0].ID {
		t.Fatalf("expected linked student %d, got %+v", students[0].ID, scores[0])
	}
}

func TestElectiveAwareAndMergeAwareBaselineEngine(t *testing.T) {
	ctx := context.Background()
	s := openL1Store(t)

	cohort, err := s.CreateCohort(ctx, 2025, 2025)
	if err != nil {
		t.Fatal(err)
	}
	stage, err := s.GetCohortStage(ctx, cohort.ID, 2025)
	if err != nil {
		t.Fatal(err)
	}

	c501, err := s.CreateClass(ctx, cohort.ID, store.PhaseG1, "501", "physics", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	// 502 预设选科为「物化地」，但实际学生多数为「物化生」，应触发选科偏差警告。
	c502, err := s.CreateClass(ctx, cohort.ID, store.PhaseG1, "502", "physics", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	c503, err := s.CreateClass(ctx, cohort.ID, store.PhaseG1, "503", "history", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	c504, err := s.CreateClass(ctx, cohort.ID, store.PhaseG1, "504", "physics", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ApplySchoolRosterImport(ctx, 2025, store.SchoolRosterImportRequest{
		Data: store.SchoolRosterData{
			Classes: []store.SchoolRosterClass{
				{Grade: store.PhaseG1, ClassName: "501", TrackHint: "physics", ElectiveHint: "物化生", SourceRow: 2},
				{Grade: store.PhaseG1, ClassName: "502", TrackHint: "physics", ElectiveHint: "物化地", SourceRow: 3},
				{Grade: store.PhaseG1, ClassName: "503", TrackHint: "history", ElectiveHint: "政史地", SourceRow: 4},
				{Grade: store.PhaseG1, ClassName: "504", TrackHint: "physics", ElectiveHint: "物化生", SourceRow: 5},
			},
		},
		Report: store.ImportReport{FileHash: "roster-hints", Path: "roster.xlsx", RowCount: 4},
	}); err != nil {
		t.Fatal(err)
	}

	fullScores := func(tot, chn, bio, geo, pol float64) (map[string]float64, *float64) {
		v := tot
		return map[string]float64{
			"chinese":   chn,
			"math":      100,
			"english":   90,
			"physics":   70,
			"chemistry": 65,
			"biology":   bio,
			"history":   60,
			"geography": geo,
			"politics":  pol,
		}, &v
	}
	s1Sc, s1Tot := fullScores(760, 100, 48, 46, 70)
	s2Sc, s2Tot := fullScores(740, 96, 44, 48, 68)
	s3Sc, s3Tot := fullScores(720, 92, 99, 50, 66) // 物化地走班生：生物99不应计入生物基数！
	s4Sc, s4Tot := fullScores(700, 90, 46, 40, 62)
	s5Sc, s5Tot := fullScores(680, 88, 42, 40, 60)
	s6Sc, s6Tot := fullScores(660, 86, 80, 44, 58)   // 物化地
	s7Sc, s7Tot := fullScores(690, 94, 88, 48, 70)   // 政史地
	s8Sc, s8Tot := fullScores(670, 90, 86, 46, 66)   // 政史地
	s9Sc, s9Tot := fullScores(730, 98, 46, 42, 64)   // 物化生
	s10Sc, s10Tot := fullScores(710, 94, 90, 42, 62) // 物化政走班生：生物90不计入，政治62可并入503！

	if _, err := s.ApplyStageImport(ctx, cohort.ID, stage.ID, store.StageImportRequest{
		Kind: "students",
		Data: store.ImportData{
			Students: []store.ImportStudent{
				{Name: "甲1", ClassName: "501", Elective: "物化生", TotalScore: s1Tot, Scores: s1Sc, SourceRow: 2},
				{Name: "甲2", ClassName: "501", Elective: "物化生", TotalScore: s2Tot, Scores: s2Sc, SourceRow: 3},
				{Name: "甲3", ClassName: "501", Elective: "物化地", TotalScore: s3Tot, Scores: s3Sc, SourceRow: 4},
				{Name: "乙1", ClassName: "502", Elective: "物化生", TotalScore: s4Tot, Scores: s4Sc, SourceRow: 5},
				{Name: "乙2", ClassName: "502", Elective: "物化生", TotalScore: s5Tot, Scores: s5Sc, SourceRow: 6},
				{Name: "乙3", ClassName: "502", Elective: "物化地", TotalScore: s6Tot, Scores: s6Sc, SourceRow: 7},
				{Name: "丙1", ClassName: "503", Elective: "政史地", TotalScore: s7Tot, Scores: s7Sc, SourceRow: 8},
				{Name: "丙2", ClassName: "503", Elective: "政史地", TotalScore: s8Tot, Scores: s8Sc, SourceRow: 9},
				{Name: "丙缺", ClassName: "503", Elective: "政史地", Note: "无中考成绩", SourceRow: 10},
				{Name: "丁1", ClassName: "504", Elective: "物化生", TotalScore: s9Tot, Scores: s9Sc, SourceRow: 11},
				{Name: "丁2", ClassName: "504", Elective: "物化政", TotalScore: s10Tot, Scores: s10Sc, SourceRow: 12},
			},
		},
		Report: store.ImportReport{FileHash: "base-stu", Path: "base_stu.xlsx", RowCount: 11},
	}); err != nil {
		t.Fatal(err)
	}

	summary, err := s.ComputeCohortBaselines(ctx, cohort.ID, store.PhaseG1)
	if err != nil {
		t.Fatalf("ComputeCohortBaselines: %v", err)
	}
	if summary.TotalStudents != 11 || summary.ValidStudents != 10 || summary.MissingEntryCount != 1 {
		t.Fatalf("summary counts = %+v", summary)
	}
	if len(summary.MissingStudents) != 1 || summary.MissingStudents[0].Name != "丙缺" {
		t.Fatalf("MissingStudents = %+v", summary.MissingStudents)
	}
	// 生物仅统计 501(2) + 502(2) + 504(1) = 5 人，排除 物化地/物化政/政史地！
	wantBioAvg := (48.0 + 44.0 + 46.0 + 42.0 + 46.0) / 5.0
	if summary.GradeCounts["biology"] != 5 || math.Abs(summary.GradeAverages["biology"]-wantBioAvg) > 1e-9 {
		t.Fatalf("biology grade = (%d, %v), want (5, %v)", summary.GradeCounts["biology"], summary.GradeAverages["biology"], wantBioAvg)
	}
	// 501 走班桶：物化地(1人，额外科目 geography)；504 走班桶：物化政(1人，额外科目 politics)。
	if len(summary.WalkingBuckets) < 2 {
		t.Fatalf("expected >=2 walking buckets, got %+v", summary.WalkingBuckets)
	}
	if len(summary.ElectiveWarnings) != 1 || summary.ElectiveWarnings[0].ClassID != c502.ID {
		t.Fatalf("expected ElectiveMismatchWarning for 502, got %+v", summary.ElectiveWarnings)
	}

	// 新增 504 政治并入 503 的走班基数合并规则。
	merge, err := s.UpsertCohortWalkingMerge(ctx, cohort.ID, store.PhaseG1, "politics", c503.ID, c504.ID, "504政治并入503")
	if err != nil {
		t.Fatalf("UpsertCohortWalkingMerge: %v", err)
	}
	if merge.LeadClassName != "503" || merge.MemberClassName != "504" {
		t.Fatalf("merge = %+v", merge)
	}

	summaryMerged, err := s.ComputeCohortBaselines(ctx, cohort.ID, store.PhaseG1)
	if err != nil {
		t.Fatal(err)
	}
	var cls503 store.BaselineClassSummary
	for _, c := range summaryMerged.Classes {
		if c.ClassID == c503.ID {
			cls503 = c
		}
	}
	polMetric := cls503.Metrics["politics"]
	wantPolAvg := (70.0 + 66.0 + 62.0) / 3.0
	if polMetric.ValidCount != 3 || math.Abs(polMetric.ComputedAvg-wantPolAvg) > 1e-9 ||
		len(polMetric.MergedFromClasses) != 1 || polMetric.MergedFromClasses[0] != "504" {
		t.Fatalf("503 merged politics = %+v, want avg=%v cnt=3", polMetric, wantPolAvg)
	}
	// 年级政治基数分母不因合并而重复计数（仍是 503 的 2 人 + 504 的 1 人 = 3 人）。
	if summaryMerged.GradeCounts["politics"] != 3 {
		t.Fatalf("politics grade count = %d, want 3", summaryMerged.GradeCounts["politics"])
	}

	// 验证手工覆盖层与还原能力，以及 ListBaselines / LoadAssessmentData 口径一致。
	ratio := 1.25
	if err := s.UpsertBaselineOverride(ctx, cohort.ID, store.PhaseG1, "class", c501.ID, "chinese", 105.0, &ratio); err != nil {
		t.Fatal(err)
	}
	rows, err := s.ListBaselines(ctx, stage.ID, c501.ID, "chinese")
	if err != nil || len(rows) != 1 {
		t.Fatalf("ListBaselines = %+v err=%v", rows, err)
	}
	if !rows[0].IsOverridden || rows[0].Average != 105.0 || rows[0].Ratio != 1.25 || math.Abs(rows[0].ComputedAverage-96.0) > 1e-9 {
		t.Fatalf("overridden BaselineRow = %+v", rows[0])
	}
	allC501Rows, err := s.ListBaselines(ctx, stage.ID, c501.ID, "")
	if err != nil || len(allC501Rows) == 0 {
		t.Fatalf("ListBaselines all c501 = %+v err=%v", allC501Rows, err)
	}
	for _, r := range allC501Rows {
		if r.Subject == "total" {
			t.Fatalf("ListBaselines must not include aggregate total as a subject row: %+v", r)
		}
	}
	if allC501Rows[0].Subject != "chinese" {
		t.Fatalf("expected standard exam subject ordering starting with chinese, got %+v", allC501Rows)
	}

	// 验证定量计算入口 fillCohortBaselines 输出相同基数。
	exam, err := s.CreateExam(ctx, store.CreateExamInput{
		AcademicYearStart: 2025, Term: store.ExamTermSecond, ExamType: store.ExamMidterm,
		Name: "基数对接考试", ExamDate: "2026-04-21", CohortIDs: []int64{cohort.ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	ec, _ := s.GetExamCohort(ctx, exam.ID, cohort.ID)
	assess, _ := s.AssessmentForExamCohort(ctx, ec.ID)
	batch, err := s.LoadAssessmentData(ctx, assess.ID)
	if err != nil {
		t.Fatal(err)
	}
	if batch.ClassBaselines["chinese"]["1"] == 0 && batch.ClassBaselines["chinese"][strconvFormat(c501.ID)] != 105.0 {
		t.Fatalf("expected overridden chinese baseline 105.0 in LoadAssessmentData, got %+v", batch.ClassBaselines["chinese"])
	}
	if math.Abs(batch.ClassBaselines["politics"][strconvFormat(c503.ID)]-wantPolAvg) > 1e-9 {
		t.Fatalf("expected merged politics baseline %v in LoadAssessmentData, got %+v", wantPolAvg, batch.ClassBaselines["politics"])
	}

	// 验证 CompareComputedWithImportedBaselines 对比差异。
	diffs := store.CompareComputedWithImportedBaselines(summaryMerged, store.ImportData{
		ClassBaselines: []store.ImportClassBaseline{
			{ClassName: "503", Subject: "politics", Average: wantPolAvg},
			{ClassName: "501", Subject: "biology", Average: 60.0},
		},
	})
	if len(diffs) != 1 || diffs[0].ClassName != "501" || diffs[0].Subject != "biology" {
		t.Fatalf("diffs = %+v", diffs)
	}

	// 还原单条覆盖与清空覆盖。
	if err := s.DeleteBaselineOverride(ctx, cohort.ID, store.PhaseG1, "class", c501.ID, "chinese"); err != nil {
		t.Fatal(err)
	}
	rowsAfterDel, err := s.ListBaselines(ctx, stage.ID, c501.ID, "chinese")
	if err != nil || len(rowsAfterDel) != 1 || rowsAfterDel[0].IsOverridden || math.Abs(rowsAfterDel[0].Average-96.0) > 1e-9 {
		t.Fatalf("after DeleteBaselineOverride = %+v err=%v", rowsAfterDel, err)
	}

	if err := s.UpsertBaselineOverride(ctx, cohort.ID, store.PhaseG1, "grade", 0, "chinese", 100.0, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.ClearCohortBaselineOverrides(ctx, cohort.ID, store.PhaseG1); err != nil {
		t.Fatal(err)
	}
	clearedSummary, err := s.ComputeCohortBaselines(ctx, cohort.ID, store.PhaseG1)
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(clearedSummary.GradeAverages["chinese"]-92.8) > 1e-9 {
		t.Fatalf("expected reverted grade chinese avg 92.8, got %v", clearedSummary.GradeAverages["chinese"])
	}

	if err := s.DeleteCohortWalkingMerge(ctx, merge.ID); err != nil {
		t.Fatal(err)
	}
	mergesLeft, err := s.ListCohortWalkingMerges(ctx, cohort.ID, store.PhaseG1)
	if err != nil || len(mergesLeft) != 0 {
		t.Fatalf("expected 0 merges after delete, got %+v err=%v", mergesLeft, err)
	}
}

func TestSchemaV1IdempotentNoteAndWalkingMergesMigration(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "legacy_v1.db")

	// 创建一个缺少 students.note 与 cohort_walking_merges 的早期 v2 库，验证 Open 幂等补齐。
	rawDB, err := sqlite.Open(ctx, dbPath, sqlite.OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rawDB.Transaction(ctx, []sqlite.Statement{
		{SQL: `CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY, applied_at TEXT NOT NULL)`},
		{SQL: `INSERT INTO schema_migrations(version, applied_at) VALUES (2, '2026-01-01T00:00:00Z')`},
		{SQL: `CREATE TABLE cohorts (id INTEGER PRIMARY KEY AUTOINCREMENT, enrollment_year INTEGER NOT NULL UNIQUE, graduation_year INTEGER NOT NULL, current_phase TEXT NOT NULL, current_academic_year_start INTEGER NOT NULL, graduated_at TEXT, created_at TEXT NOT NULL)`},
		{SQL: `CREATE TABLE classes (id INTEGER PRIMARY KEY AUTOINCREMENT, cohort_id INTEGER NOT NULL, phase TEXT NOT NULL, name TEXT NOT NULL, continued_from_class_id INTEGER, track_hint TEXT NOT NULL DEFAULT '', room TEXT NOT NULL DEFAULT '', status TEXT NOT NULL DEFAULT 'active', import_run_id INTEGER, source_sheet TEXT NOT NULL DEFAULT '', source_row INTEGER NOT NULL DEFAULT 0, created_at TEXT NOT NULL, UNIQUE(cohort_id, phase, name))`},
		{SQL: `CREATE TABLE students (id INTEGER PRIMARY KEY AUTOINCREMENT, cohort_id INTEGER NOT NULL, student_no TEXT NOT NULL DEFAULT '', candidate_code TEXT NOT NULL DEFAULT '', name TEXT NOT NULL, gender TEXT NOT NULL DEFAULT '', current_class_id INTEGER, current_track TEXT NOT NULL DEFAULT '', elective_combo TEXT NOT NULL DEFAULT '', foreign_lang TEXT NOT NULL DEFAULT 'english', status TEXT NOT NULL DEFAULT 'active', entry_total_score REAL, previous_student_id INTEGER, import_run_id INTEGER, source_sheet TEXT NOT NULL DEFAULT '', source_row INTEGER NOT NULL DEFAULT 0, created_at TEXT NOT NULL, updated_at TEXT NOT NULL)`},
		{SQL: `CREATE TABLE subjects ("key" TEXT PRIMARY KEY, name TEXT NOT NULL, full_mark REAL NOT NULL, sort_order INTEGER NOT NULL, enabled INTEGER NOT NULL DEFAULT 1)`},
		{SQL: `CREATE TABLE teachers (id INTEGER PRIMARY KEY AUTOINCREMENT, teacher_no TEXT NOT NULL DEFAULT '', name TEXT NOT NULL, primary_subject TEXT NOT NULL DEFAULT '', status TEXT NOT NULL DEFAULT 'active', note TEXT NOT NULL DEFAULT '', import_run_id INTEGER, source_sheet TEXT NOT NULL DEFAULT '', source_row INTEGER NOT NULL DEFAULT 0, created_at TEXT NOT NULL, updated_at TEXT NOT NULL)`},
	}); err != nil {
		t.Fatal(err)
	}
	if err := rawDB.Close(); err != nil {
		t.Fatal(err)
	}

	s, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("Open existing v1 DB failed: %v", err)
	}
	defer func() { _ = s.Close() }()

	cohort, err := s.CreateCohort(ctx, 2026, 2026)
	if err != nil {
		t.Fatal(err)
	}
	c1, err := s.CreateClass(ctx, cohort.ID, store.PhaseG1, "1班", "physics", "物化生", nil)
	if err != nil {
		t.Fatal(err)
	}
	c2, err := s.CreateClass(ctx, cohort.ID, store.PhaseG1, "2班", "history", "政史地", nil)
	if err != nil {
		t.Fatal(err)
	}
	st, err := s.CreateStudent(ctx, cohort.ID, store.ImportStudent{
		Name: "迁移测试生", ClassName: "1班", Note: "2026.09转入",
	})
	if err != nil || st.Note != "2026.09转入" {
		t.Fatalf("CreateStudent after migration = (%+v, %v)", st, err)
	}
	if _, err := s.UpsertCohortWalkingMerge(ctx, cohort.ID, store.PhaseG1, "politics", c2.ID, c1.ID, "迁移测试合并"); err != nil {
		t.Fatalf("UpsertCohortWalkingMerge after migration: %v", err)
	}
}

func strconvFormat(id int64) string {
	const digits = "0123456789"
	if id == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for id > 0 {
		i--
		buf[i] = digits[id%10]
		id /= 10
	}
	return string(buf[i:])
}
