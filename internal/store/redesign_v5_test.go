package store_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"tally/internal/pipeline"
	"tally/internal/store"
)

func TestSubjectThreeTiersAndExamPrepNoJapaneseCutoffWarning(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "tally.db")
	s, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })

	subs, err := s.ListSubjects(ctx)
	if err != nil {
		t.Fatalf("ListSubjects: %v", err)
	}
	byKey := map[string]store.Subject{}
	for _, sub := range subs {
		byKey[sub.Key] = sub
	}
	if !byKey["japanese"].HasExam || byKey["japanese"].Assessed {
		t.Fatalf("japanese want HasExam=true Assessed=false, got %+v", byKey["japanese"])
	}
	for _, k := range []string{"music", "pe", "art", "it", "tech"} {
		if byKey[k].HasExam || byKey[k].Assessed {
			t.Fatalf("%s want HasExam=false Assessed=false, got %+v", k, byKey[k])
		}
	}

	cohort, err := s.CreateCohort(ctx, 2026, 2026)
	if err != nil {
		t.Fatalf("CreateCohort: %v", err)
	}
	exam, err := s.CreateExam(ctx, store.CreateExamInput{
		AcademicYearStart: 2026, Term: store.ExamTermFirst, ExamType: store.ExamMidterm,
		Name: "高一期中测试", ExamDate: "2026-11-10", CohortIDs: []int64{cohort.ID},
	})
	if err != nil {
		t.Fatalf("CreateExam: %v", err)
	}
	examSubs, err := s.ListExamSubjects(ctx, exam.ID, cohort.ID)
	if err != nil {
		t.Fatalf("ListExamSubjects: %v", err)
	}
	hasJapanese := false
	for _, es := range examSubs {
		if es.Subject == "japanese" {
			hasJapanese = true
		}
		if es.Subject == "music" || es.Subject == "pe" || es.Subject == "art" || es.Subject == "it" || es.Subject == "tech" {
			t.Fatalf("non-exam subject %s leaked into exam subjects", es.Subject)
		}
	}
	if !hasJapanese {
		t.Fatalf("japanese should be included in exam subjects for score recording")
	}
	_, issues, err := s.ExamPrep(ctx, exam.ID, cohort.ID)
	if err != nil {
		t.Fatalf("ExamPrep: %v", err)
	}
	for _, iss := range issues {
		if iss.Code == "missing_cutoff" && iss.Subject == "japanese" {
			t.Fatalf("japanese should not trigger missing_cutoff warning")
		}
	}
}

func TestClassUnifiedSortingOrder(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "tally.db")
	s, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })

	cohort, err := s.CreateCohort(ctx, 2026, 2026)
	if err != nil {
		t.Fatalf("CreateCohort: %v", err)
	}
	req := store.SchoolRosterImportRequest{
		Data: store.SchoolRosterData{
			Classes: []store.SchoolRosterClass{
				{Grade: store.PhaseG1, ClassName: "高一10班", ClassType: "普通", TrackHint: "physics", SourceRow: 2},
				{Grade: store.PhaseG1, ClassName: "高一1班", ClassType: "小班", TrackHint: "history", SourceRow: 3},
				{Grade: store.PhaseG1, ClassName: "高一2班", ClassType: "普通", TrackHint: "physics", SourceRow: 4},
				{Grade: store.PhaseG1, ClassName: "高一5班", ClassType: "重点", TrackHint: "physics", SourceRow: 5},
				{Grade: store.PhaseG1, ClassName: "高一3班", ClassType: "精英重点", TrackHint: "physics", SourceRow: 6},
				{Grade: store.PhaseG1, ClassName: "高一4班", ClassType: "小班", TrackHint: "physics", SourceRow: 7},
				{Grade: store.PhaseG1, ClassName: "高一6班", ClassType: "普通", TrackHint: "history", SourceRow: 8},
				{Grade: store.PhaseG1, ClassName: "高一7班", ClassType: "精英", TrackHint: "history", SourceRow: 9},
			},
		},
		Report: store.ImportReport{Path: "roster.xlsx", FileHash: "sort-test-hash"},
	}
	if _, err := s.ApplySchoolRosterImport(ctx, 2026, req); err != nil {
		t.Fatalf("ApplySchoolRosterImport: %v", err)
	}
	classes, err := s.ListClasses(ctx, cohort.ID, store.EncodeStageID(cohort.ID, store.PhaseG1))
	if err != nil {
		t.Fatalf("ListClasses: %v", err)
	}
	wantOrder := []string{"高一4班", "高一3班", "高一5班", "高一2班", "高一10班", "高一1班", "高一7班", "高一6班"}
	if len(classes) != len(wantOrder) {
		t.Fatalf("len(classes)=%d, want %d", len(classes), len(wantOrder))
	}
	for i, want := range wantOrder {
		if classes[i].Name != want {
			got := make([]string, len(classes))
			for j, c := range classes {
				got[j] = c.Name + "(" + c.TrackHint + "/" + c.ClassType + ")"
			}
			t.Fatalf("class order mismatch at %d: got %v, want %v", i, got, wantOrder)
		}
	}
}

func TestWalkingClassAutoSyncAndRosterTargetAssessment(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "tally.db")
	s, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })

	cohort, err := s.CreateCohort(ctx, 2026, 2026)
	if err != nil {
		t.Fatalf("CreateCohort: %v", err)
	}
	// a班(物化生) 有地理老师张老师兼代走班，b班(物化地) 也是张老师代地理。
	rosterReq := store.SchoolRosterImportRequest{
		Data: store.SchoolRosterData{
			Classes: []store.SchoolRosterClass{
				{
					Grade: store.PhaseG1, ClassName: "a班", ClassType: "重点", TrackHint: "physics", ElectiveHint: "物化生",
					Assignments: []store.SchoolRosterAssignment{
						{Subject: "biology", TeacherName: "王生物", SourceRow: 2},
						{Subject: "geography", TeacherName: "张地理", SourceRow: 2},
					},
					SourceRow: 2,
				},
				{
					Grade: store.PhaseG1, ClassName: "b班", ClassType: "重点", TrackHint: "physics", ElectiveHint: "物化地",
					Assignments: []store.SchoolRosterAssignment{
						{Subject: "geography", TeacherName: "张地理", SourceRow: 3},
					},
					SourceRow: 3,
				},
			},
		},
		Report: store.ImportReport{Path: "roster.xlsx", FileHash: "walk-roster-hash"},
	}
	if _, err := s.ApplySchoolRosterImport(ctx, 2026, rosterReq); err != nil {
		t.Fatalf("ApplySchoolRosterImport: %v", err)
	}
	// a班 4名物化生 + 3名物化地(自动走班地理); b班 2名物化地。
	stageID := store.EncodeStageID(cohort.ID, store.PhaseG1)
	stuReq := store.StageImportRequest{
		Kind: "students",
		Data: store.ImportData{
			Students: []store.ImportStudent{
				{StudentNo: "A1", Name: "生1", ClassName: "a班", Track: "physics", Elective: "物化生", Scores: map[string]float64{"biology": 80}, SourceRow: 2},
				{StudentNo: "A2", Name: "生2", ClassName: "a班", Track: "physics", Elective: "物化生", Scores: map[string]float64{"biology": 82}, SourceRow: 3},
				{StudentNo: "A3", Name: "生3", ClassName: "a班", Track: "physics", Elective: "物化生", Scores: map[string]float64{"biology": 84}, SourceRow: 4},
				{StudentNo: "A4", Name: "生4", ClassName: "a班", Track: "physics", Elective: "物化生", Scores: map[string]float64{"biology": 86}, SourceRow: 5},
				{StudentNo: "W1", Name: "走1", ClassName: "a班", Track: "physics", Elective: "物化地", Scores: map[string]float64{"geography": 75}, SourceRow: 6},
				{StudentNo: "W2", Name: "走2", ClassName: "a班", Track: "physics", Elective: "物化地", Scores: map[string]float64{"geography": 80}, SourceRow: 7},
				{StudentNo: "W3", Name: "走3", ClassName: "a班", Track: "physics", Elective: "物化地", Scores: map[string]float64{"geography": 85}, SourceRow: 8},
				{StudentNo: "B1", Name: "地1", ClassName: "b班", Track: "physics", Elective: "物化地", Scores: map[string]float64{"geography": 78}, SourceRow: 9},
				{StudentNo: "B2", Name: "地2", ClassName: "b班", Track: "physics", Elective: "物化地", Scores: map[string]float64{"geography": 82}, SourceRow: 10},
			},
		},
		Report: store.ImportReport{Path: "students.xlsx", FileHash: "walk-stu-hash"},
	}
	if _, err := s.ApplyStageImport(ctx, cohort.ID, stageID, stuReq); err != nil {
		t.Fatalf("ApplyStageImport: %v", err)
	}

	groups, err := s.ListTeachingGroups(ctx, stageID, "")
	if err != nil {
		t.Fatalf("ListTeachingGroups: %v", err)
	}
	var walkGroup *store.DataTeachingGroup
	for i := range groups {
		if groups[i].Kind == "walking" && groups[i].Subject == "geography" {
			walkGroup = &groups[i]
			break
		}
	}
	if walkGroup == nil {
		t.Fatalf("expected auto-created walking geography group, got %+v", groups)
	}
	if walkGroup.Students != 3 {
		t.Fatalf("walkGroup.Students = %d, want 3", walkGroup.Students)
	}
	if walkGroup.Teachers != "张地理" {
		t.Fatalf("walkGroup.Teachers = %q, want 张地理", walkGroup.Teachers)
	}

	// 创建考试，仅 2 名走班生实考地理（W3 缺考），验证单科目标仍为分班走班在册总人数 3。
	exam, err := s.CreateExam(ctx, store.CreateExamInput{
		AcademicYearStart: 2026, Term: store.ExamTermFirst, ExamType: store.ExamMidterm,
		Name: "走班期中测试", ExamDate: "2026-11-10", CohortIDs: []int64{cohort.ID},
	})
	if err != nil {
		t.Fatalf("CreateExam: %v", err)
	}
	scoreReq := store.ExamImportRequest{
		ExamID: exam.ID, CohortID: cohort.ID, Kind: store.ExamImportScores,
		Data: store.ImportData{
			Students: []store.ImportStudent{
				{StudentNo: "W1", Name: "走1", ClassName: "a班", Track: "physics", Scores: map[string]float64{"geography": 90}, SourceRow: 2},
				{StudentNo: "W2", Name: "走2", ClassName: "a班", Track: "physics", Scores: map[string]float64{"geography": 85}, SourceRow: 3},
				{StudentNo: "W3", Name: "走3", ClassName: "a班", Track: "physics", Flags: map[string]string{"geography": "absent"}, SourceRow: 4},
				{StudentNo: "B1", Name: "地1", ClassName: "b班", Track: "physics", Scores: map[string]float64{"geography": 80}, SourceRow: 5},
				{StudentNo: "B2", Name: "地2", ClassName: "b班", Track: "physics", Scores: map[string]float64{"geography": 84}, SourceRow: 6},
			},
		},
		Report: store.ImportReport{Path: "scores.xlsx", FileHash: "walk-scores-hash"},
	}
	if _, err := s.ApplyExamImport(ctx, scoreReq); err != nil {
		t.Fatalf("ApplyExamImport scores: %v", err)
	}
	plan, err := s.EnsureDefaultPlan(ctx)
	if err != nil {
		t.Fatalf("EnsureDefaultPlan: %v", err)
	}
	var tierCutoffs []store.TierCutoff
	for idx, tier := range plan.Config.Tiers {
		tierCutoffs = append(tierCutoffs, store.TierCutoff{
			TierKey: tier.Key, Track: "physics", Value: float64(100 - idx*5),
		})
	}
	if err := s.SaveExamCutoffs(ctx, exam.ID, cohort.ID,
		[]store.SubjectCutoff{{Subject: "geography", TierKey: "undergraduate", Track: "physics", Value: 75}},
		tierCutoffs,
	); err != nil {
		t.Fatalf("SaveExamCutoffs: %v", err)
	}
	ac, err := s.AssessmentForExamCohort(ctx, exam.Cohorts[0].ID)
	if err != nil {
		t.Fatalf("AssessmentForExamCohort: %v", err)
	}
	classes, _ := s.ListClasses(ctx, cohort.ID, stageID)
	for _, cls := range classes {
		for _, tier := range plan.Config.Tiers {
			target := 0.0
			if tier.Key == "undergraduate" {
				target = 40
			}
			if err := s.SetClassTarget(ctx, ac.ID, cls.ID, tier.Key, target); err != nil {
				t.Fatalf("SetClassTarget: %v", err)
			}
		}
	}

	batchData, err := s.LoadAssessmentData(ctx, ac.ID)
	if err != nil {
		t.Fatalf("LoadAssessmentData: %v", err)
	}
	var foundWalkTG *store.TeachingGroup
	for i := range batchData.TeachingGroups {
		if batchData.TeachingGroups[i].ID == walkGroup.ID {
			foundWalkTG = &batchData.TeachingGroups[i]
			break
		}
	}
	if foundWalkTG == nil {
		t.Fatalf("walking group %d missing in LoadAssessmentData", walkGroup.ID)
	}
	if foundWalkTG.Target != 3 {
		t.Fatalf("walking group target = %v, want 3 (roster count at placement, not 40 or 2)", foundWalkTG.Target)
	}
	// 运行计算验证方式 A：地理老师名下有 b班 + 走班f 两条独立行参与量化。
	res, err := pipeline.CalculateAssessment(ctx, s, ac.ID, plan.ID)
	if err != nil {
		t.Fatalf("pipeline.CalculateAssessment: %v", err)
	}
	geoRows := 0
	for _, r := range res.Rows {
		if r.Subject == "geography" {
			geoRows++
		}
	}
	if geoRows != 2 {
		t.Fatalf("expected 2 geography rows (b班 + a班走班地理), got %d", geoRows)
	}

	// 验证手动覆盖走班单科目标。
	if err := s.SetAssessmentWalkingTarget(ctx, ac.ID, walkGroup.ID, 2); err != nil {
		t.Fatalf("SetAssessmentWalkingTarget: %v", err)
	}
	wtList, err := s.ListAssessmentWalkingTargets(ctx, ac.ID)
	if err != nil || len(wtList) != 1 || wtList[0].EffectiveTarget != 2 || wtList[0].RosterCount != 3 {
		t.Fatalf("ListAssessmentWalkingTargets = %+v, err=%v", wtList, err)
	}
}

func TestScoreSheetAndMultiTierCutoffsAndDBTools(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	dbPath := filepath.Join(root, "tally.db")
	s, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}

	cohort, err := s.CreateCohort(ctx, 2026, 2026)
	if err != nil {
		t.Fatalf("CreateCohort: %v", err)
	}
	if _, err := s.CreateClass(ctx, cohort.ID, store.PhaseG1, "高一1班", "physics", "", nil); err != nil {
		t.Fatalf("CreateClass: %v", err)
	}
	exam, err := s.CreateExam(ctx, store.CreateExamInput{
		AcademicYearStart: 2026, Term: store.ExamTermFirst, ExamType: store.ExamMidterm,
		Name: "宽表成绩单测试", ExamDate: "2026-11-10", CohortIDs: []int64{cohort.ID},
	})
	if err != nil {
		t.Fatalf("CreateExam: %v", err)
	}
	scoreReq := store.ExamImportRequest{
		ExamID: exam.ID, CohortID: cohort.ID, Kind: store.ExamImportScores,
		Data: store.ImportData{
			Students: []store.ImportStudent{
				{StudentNo: "260101", Name: "张三", ClassName: "高一1班", Track: "physics", Scores: map[string]float64{"chinese": 120, "math": 140, "japanese": 135}, SourceRow: 2},
				{StudentNo: "260102", Name: "李四", ClassName: "高一1班", Track: "physics", Scores: map[string]float64{"chinese": 100, "math": 110}, Flags: map[string]string{"english": "absent"}, SourceRow: 3},
			},
		},
		Report: store.ImportReport{Path: "scores.xlsx", FileHash: "sheet-hash"},
	}
	if _, err := s.ApplyExamImport(ctx, scoreReq); err != nil {
		t.Fatalf("ApplyExamImport: %v", err)
	}
	rows, total, err := s.ListExamScoreSheet(ctx, store.ExamScoreSheetFilter{
		ExamID: exam.ID, CohortID: cohort.ID, SortBy: "total",
	})
	if err != nil {
		t.Fatalf("ListExamScoreSheet: %v", err)
	}
	if total != 2 || len(rows) != 2 {
		t.Fatalf("total=%d len=%d, want 2", total, len(rows))
	}
	if rows[0].Name != "张三" || rows[0].GradeRank != 1 || rows[0].Scores["japanese"] == nil || *rows[0].Scores["japanese"] != 135 {
		t.Fatalf("first row unexpected: %+v", rows[0])
	}
	if !rows[1].HasAbnormal || rows[1].Flags["english"] != "absent" {
		t.Fatalf("second row abnormal flag missing: %+v", rows[1])
	}

	// 多档位分数线保存与达线统计。
	if err := s.SaveExamCutoffs(ctx, exam.ID, cohort.ID,
		[]store.SubjectCutoff{
			{Subject: "chinese", TierKey: "special", Track: "physics", Value: 115},
			{Subject: "chinese", TierKey: "undergraduate", Track: "physics", Value: 95},
		},
		[]store.TierCutoff{
			{TierKey: "special", Track: "physics", Value: 350},
			{TierKey: "undergraduate", Track: "physics", Value: 200},
		},
	); err != nil {
		t.Fatalf("SaveExamCutoffs: %v", err)
	}
	impacts, err := s.ExamCutoffImpacts(ctx, exam.ID, cohort.ID)
	if err != nil || len(impacts) != 4 {
		t.Fatalf("ExamCutoffImpacts = %+v, err=%v", impacts, err)
	}

	// 导出、校验、替换、重置数据库。
	exportPath := filepath.Join(t.TempDir(), "exported.db")
	if err := s.ExportDatabase(ctx, exportPath); err != nil {
		t.Fatalf("ExportDatabase: %v", err)
	}
	if err := store.ValidateDatabaseFile(ctx, exportPath); err != nil {
		t.Fatalf("ValidateDatabaseFile(valid): %v", err)
	}
	badFile := filepath.Join(t.TempDir(), "bad.db")
	if err := os.WriteFile(badFile, []byte("not a sqlite file at all, just plain text padding.........................................................................."), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	if err := store.ValidateDatabaseFile(ctx, badFile); err == nil {
		t.Fatalf("ValidateDatabaseFile(bad) should fail")
	}

	if err := s.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if err := store.ResetDatabase(root); err != nil {
		t.Fatalf("ResetDatabase: %v", err)
	}
	s2, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("Open after reset: %v", err)
	}
	cohortsAfterReset, err := s2.ListCohorts(ctx)
	if err != nil || len(cohortsAfterReset) != 0 {
		t.Fatalf("expected 0 cohorts after reset, got %d err=%v", len(cohortsAfterReset), err)
	}
	if err := s2.Close(); err != nil {
		t.Fatalf("Close s2: %v", err)
	}
	if err := store.ReplaceDatabase(root, exportPath); err != nil {
		t.Fatalf("ReplaceDatabase: %v", err)
	}
	s3, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("Open after replace: %v", err)
	}
	t.Cleanup(func() { _ = s3.Close() })
	cohortsAfterImport, err := s3.ListCohorts(ctx)
	if err != nil || len(cohortsAfterImport) != 1 {
		t.Fatalf("expected 1 cohort after import, got %d err=%v", len(cohortsAfterImport), err)
	}
}
