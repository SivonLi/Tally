package pipeline_test

import (
	"context"
	"math"
	"path/filepath"
	"testing"

	"tally/internal/calc"
	"tally/internal/pipeline"
	"tally/internal/store"
)

func fp(v float64) *float64 {
	return &v
}

func setupPipelineTestAssessment(t *testing.T, class2Counts, class3Counts map[string]*float64) (*store.Store, int64, int64, map[string]int64) {
	t.Helper()
	ctx := context.Background()
	s, err := store.Open(ctx, filepath.Join(t.TempDir(), "tally.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Errorf("close store: %v", err)
		}
	})
	ver, err := s.EnsureDefaultPlan(ctx)
	if err != nil {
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
	if _, err := s.ApplyStageImport(ctx, cohort.ID, stage.ID, store.StageImportRequest{
		Kind: "students",
		Data: store.ImportData{
			Classes: []string{"1班", "2班", "3班"},
			Students: []store.ImportStudent{
				{StudentNo: "001", Name: "甲", ClassName: "1班", Track: "physics", Status: "active"},
				{StudentNo: "002", Name: "乙", ClassName: "2班", Track: "physics", Status: "active"},
				{StudentNo: "003", Name: "丙", ClassName: "3班", Track: "physics", Status: "active"},
			},
		},
		Report: store.ImportReport{FileHash: "p-stu", Path: "stu.xlsx", RowCount: 3},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ApplyStageImport(ctx, cohort.ID, stage.ID, store.StageImportRequest{
		Kind: "assignments",
		Data: store.ImportData{
			Assignments: []store.ImportAssignment{
				{ClassName: "1班", Subject: "chinese", TeacherName: "张老师"},
				{ClassName: "2班", Subject: "chinese", TeacherName: "李老师"},
				{ClassName: "3班", Subject: "chinese", TeacherName: "王老师"},
			},
		},
		Report: store.ImportReport{FileHash: "p-assign", Path: "assign.xlsx", RowCount: 3},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ApplyStageImport(ctx, cohort.ID, stage.ID, store.StageImportRequest{
		Kind: "baselines",
		Data: store.ImportData{
			ClassBaselines: []store.ImportClassBaseline{
				{ClassName: "1班", Subject: "chinese", Average: 95},
				{ClassName: "2班", Subject: "chinese", Average: 90},
				{ClassName: "3班", Subject: "chinese", Average: 85},
			},
			GradeBaselines: map[string]float64{"chinese": 90},
		},
		Report: store.ImportReport{FileHash: "p-base", Path: "base.xlsx", RowCount: 3},
	}); err != nil {
		t.Fatal(err)
	}

	exam, err := s.CreateExam(ctx, store.CreateExamInput{
		AcademicYearStart: 2026, Term: store.ExamTermFirst, ExamType: store.ExamMidterm,
		Name: "管道测试期中", ExamDate: "2026-11-10", CohortIDs: []int64{cohort.ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ApplyExamImport(ctx, store.ExamImportRequest{
		ExamID: exam.ID, CohortID: cohort.ID, Kind: store.ExamImportRoster,
		Report: store.ImportReport{FileHash: "p-roster", Path: "roster.xlsx", RowCount: 3},
		Data: store.ImportData{Roster: []store.ImportRoster{
			{StudentNo: "001", Name: "甲", ClassName: "1班", Track: "physics", TotalScore: fp(140)},
			{StudentNo: "002", Name: "乙", ClassName: "2班", Track: "physics", TotalScore: fp(120)},
			{StudentNo: "003", Name: "丙", ClassName: "3班", Track: "physics", TotalScore: fp(100)},
		}},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ApplyExamImport(ctx, store.ExamImportRequest{
		ExamID: exam.ID, CohortID: cohort.ID, Kind: store.ExamImportScores,
		Report: store.ImportReport{FileHash: "p-scores", Path: "scores.xlsx", RowCount: 3},
		Data: store.ImportData{Students: []store.ImportStudent{
			{StudentNo: "001", Scores: map[string]float64{"chinese": 100}},
			{StudentNo: "002", Scores: map[string]float64{"chinese": 90}},
			{StudentNo: "003", Scores: map[string]float64{"chinese": 80}},
		}},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ApplyExamImport(ctx, store.ExamImportRequest{
		ExamID: exam.ID, CohortID: cohort.ID, Kind: store.ExamImportCutoffs,
		Report: store.ImportReport{FileHash: "p-cutoffs", Path: "cutoffs.xlsx", RowCount: 2},
		Data: store.ImportData{
			SubjectCutoffs: []store.ImportSubjectCutoff{{Subject: "chinese", Track: "physics", Value: 60}},
			TierCutoffs: []store.ImportTierCutoff{
				{TierKey: "qingbei", Track: "physics", Value: 130},
				{TierKey: "c9", Track: "physics", Value: 120},
				{TierKey: "project985", Track: "physics", Value: 110},
				{TierKey: "project211", Track: "physics", Value: 100},
				{TierKey: "special_control", Track: "physics", Value: 90},
				{TierKey: "undergraduate", Track: "physics", Value: 1},
			},
		},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ApplyExamImport(ctx, store.ExamImportRequest{
		ExamID: exam.ID, CohortID: cohort.ID, Kind: store.ExamImportTargets,
		Report: store.ImportReport{FileHash: "p-targets", Path: "targets.xlsx", RowCount: 3},
		Data: store.ImportData{ClassTargets: []store.ImportClassTarget{
			{ClassName: "1班", Counts: map[string]*float64{
				"qingbei": fp(0), "c9": fp(0), "project985": fp(0),
				"project211": fp(1), "special_control": fp(1), "undergraduate": fp(1),
				"single_subject": fp(2),
			}},
			{ClassName: "2班", Counts: class2Counts},
			{ClassName: "3班", Counts: class3Counts},
		}},
	}); err != nil {
		t.Fatal(err)
	}

	ec, err := s.GetExamCohort(ctx, exam.ID, cohort.ID)
	if err != nil {
		t.Fatal(err)
	}
	assess, err := s.AssessmentForExamCohort(ctx, ec.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.EnsureAssessmentStatGroups(ctx, assess.ID); err != nil {
		t.Fatal(err)
	}
	classes, err := s.ListClasses(ctx, cohort.ID, stage.ID)
	if err != nil {
		t.Fatal(err)
	}
	classIDs := make(map[string]int64, len(classes))
	for _, c := range classes {
		classIDs[c.Name] = c.ID
	}
	return s, assess.ID, ver.ID, classIDs
}

func TestCalculateAssessmentConsecutiveOfficialRuns(t *testing.T) {
	ctx := context.Background()
	normalCounts := map[string]*float64{
		"qingbei": fp(0), "c9": fp(0), "project985": fp(0),
		"project211": fp(1), "special_control": fp(1), "undergraduate": fp(1),
	}
	s, assessID, verID, _ := setupPipelineTestAssessment(t, normalCounts, normalCounts)

	if _, err := pipeline.CalculateAssessment(ctx, s, assessID, verID); err != nil {
		t.Fatalf("CalculateAssessment 1: %v", err)
	}
	if _, err := pipeline.CalculateAssessment(ctx, s, assessID, verID); err != nil {
		t.Fatalf("CalculateAssessment 2: %v", err)
	}
	runs, err := s.ListAssessmentRuns(ctx, assessID)
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != 2 {
		t.Fatalf("expected 2 runs, got %+v", runs)
	}
	if !runs[0].IsOfficial || runs[1].IsOfficial {
		t.Fatalf("expected only newest run official, got %+v", runs)
	}
}

func TestCalculateAssessmentWithExcludedAndZeroUndergraduateClasses(t *testing.T) {
	ctx := context.Background()
	// 2班：非零高优目标（special_control=2）但本科目标为 0（零本科目标班级）
	class2ZeroUndergrad := map[string]*float64{
		"qingbei": fp(0), "c9": fp(0), "project985": fp(0),
		"project211": fp(0), "special_control": fp(2), "undergraduate": fp(0),
	}
	// 3班：六档全为 0，先验证走方案 zeroTargetRule 触发 ZeroTargetError，再验证排除后顺利出分。
	class3AllZero := map[string]*float64{
		"qingbei": fp(0), "c9": fp(0), "project985": fp(0),
		"project211": fp(0), "special_control": fp(0), "undergraduate": fp(0),
	}
	s, assessID, verID, classIDs := setupPipelineTestAssessment(t, class2ZeroUndergrad, class3AllZero)

	// 未排除 3班 时应交由 calc 的 zeroTargetRule 返回 *calc.ZeroTargetError，而非提前被 missing_stat_target 卡死。
	_, err := pipeline.CalculateAssessment(ctx, s, assessID, verID)
	zeroErr, ok := err.(*calc.ZeroTargetError)
	if !ok || len(zeroErr.Issues) != 1 || zeroErr.Issues[0].ClassName != "3班" {
		t.Fatalf("expected ZeroTargetError for 3班, got %T (%v)", err, err)
	}

	// 将 3班 设为不参评完成率（ExcludeAssessmentClass）后再次正式核算，应顺利出分不卡死。
	if err := s.ExcludeAssessmentClass(ctx, assessID, classIDs["3班"], "艺体班不参评"); err != nil {
		t.Fatalf("ExcludeAssessmentClass: %v", err)
	}
	res, err := pipeline.CalculateAssessment(ctx, s, assessID, verID)
	if err != nil {
		t.Fatalf("CalculateAssessment with excluded & zero-undergrad classes failed: %v", err)
	}
	if len(res.Rows) != 3 {
		t.Fatalf("expected 3 result rows, got %d", len(res.Rows))
	}
	byClass := map[string]calc.Row{}
	for _, r := range res.Rows {
		byClass[r.LeadClassName] = r
	}
	if byClass["2班"].PassScore != 0 || byClass["2班"].CompletionScore <= 0 {
		t.Fatalf("expected 2班 PassScore=0 and positive CompletionScore, got %+v", byClass["2班"])
	}
	if byClass["3班"].CompletionParticipating || byClass["3班"].CompletionScore != 0 || byClass["3班"].PassScore != 0 {
		t.Fatalf("expected 3班 excluded with CompletionScore=0 PassScore=0, got %+v", byClass["3班"])
	}
	if byClass["1班"].PassScore <= 0 || byClass["1班"].CompletionScore <= 0 {
		t.Fatalf("expected 1班 normal scores, got %+v", byClass["1班"])
	}
}

func TestBoundaryOverridesPipelineAndExportGuard(t *testing.T) {
	ctx := context.Background()
	normalCounts := map[string]*float64{
		"qingbei": fp(0), "c9": fp(0), "project985": fp(0),
		"project211": fp(1), "special_control": fp(1), "undergraduate": fp(1),
	}
	s, assessID, verID, _ := setupPipelineTestAssessment(t, normalCounts, normalCounts)

	// 1. 保存分档边界微调并正式核算
	if err := s.SaveAssessmentBoundaryOverrides(ctx, assessID, []store.AssessmentBoundaryOverride{
		{Subject: "chinese", GroupCount: 3, FirstRank: 2, SecondRank: 3, Reason: "名次接近双一档"},
	}); err != nil {
		t.Fatalf("SaveAssessmentBoundaryOverrides: %v", err)
	}
	result, err := pipeline.CalculateAssessment(ctx, s, assessID, verID)
	if err != nil {
		t.Fatalf("CalculateAssessment: %v", err)
	}
	if len(result.Boundaries) != 1 || result.Boundaries[0].Source != "override" || result.Boundaries[0].First != 2 {
		t.Fatalf("unexpected result boundaries: %+v", result.Boundaries)
	}

	// 2. 验证结果快照中保存了边界信息
	run, _, _, err := s.LatestOfficialAssessmentRun(ctx, assessID)
	if err != nil {
		t.Fatalf("LatestOfficialAssessmentRun: %v", err)
	}
	if len(run.Boundaries) != 1 || run.Boundaries[0].Source != "override" || run.Boundaries[0].Reason != "名次接近双一档" {
		t.Fatalf("unexpected stored run boundaries: %+v", run.Boundaries)
	}

	// 3. 正常导出成功
	outPath := filepath.Join(t.TempDir(), "ok.xlsx")
	if err := pipeline.ExportAssessment(ctx, s, assessID, outPath); err != nil {
		t.Fatalf("ExportAssessment: %v", err)
	}

	// 4. 恢复默认后考核变为 stale，阻断未重算导出
	if err := s.ResetAssessmentBoundaryOverride(ctx, assessID, "chinese"); err != nil {
		t.Fatalf("ResetAssessmentBoundaryOverride: %v", err)
	}
	ac, err := s.LoadAssessmentContext(ctx, assessID)
	if err != nil {
		t.Fatal(err)
	}
	if ac.Assessment.Status != "stale" {
		t.Fatalf("expected status stale after boundary reset, got %s", ac.Assessment.Status)
	}
	if err := pipeline.ExportAssessment(ctx, s, assessID, filepath.Join(t.TempDir(), "blocked.xlsx")); err == nil {
		t.Fatal("expected ExportAssessment to be blocked when boundary changed without recalculation")
	}

	// 5. 组数不匹配的微调阻断核算并返回 BoundaryStaleError
	if err := s.SaveAssessmentBoundaryOverrides(ctx, assessID, []store.AssessmentBoundaryOverride{
		{Subject: "chinese", GroupCount: 5, FirstRank: 2, SecondRank: 4, Reason: "旧组数"},
	}); err != nil {
		t.Fatal(err)
	}
	_, err = pipeline.CalculateAssessment(ctx, s, assessID, verID)
	if _, ok := err.(*calc.BoundaryStaleError); !ok {
		t.Fatalf("expected *calc.BoundaryStaleError, got %T: %v", err, err)
	}
}

func TestMissingTierCutoffExemptionAndBlocking(t *testing.T) {
	ctx := context.Background()

	setupTwoTrackExam := func(t *testing.T, tierCutoffs []store.ImportTierCutoff, counts map[string]*float64) (*store.Store, int64, int64) {
		t.Helper()
		s, err := store.Open(ctx, filepath.Join(t.TempDir(), "tally.db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := s.Close(); err != nil {
				t.Errorf("close store: %v", err)
			}
		})
		ver, err := s.EnsureDefaultPlan(ctx)
		if err != nil {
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
		if _, err := s.ApplyStageImport(ctx, cohort.ID, stage.ID, store.StageImportRequest{
			Kind: "students",
			Data: store.ImportData{
				Classes: []string{"1班", "2班"},
				Students: []store.ImportStudent{
					{StudentNo: "001", Name: "甲", ClassName: "1班", Track: "physics", Status: "active"},
					{StudentNo: "002", Name: "乙", ClassName: "2班", Track: "history", Status: "active"},
				},
			},
			Report: store.ImportReport{FileHash: "t-stu", Path: "stu.xlsx", RowCount: 2},
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := s.ApplyStageImport(ctx, cohort.ID, stage.ID, store.StageImportRequest{
			Kind: "assignments",
			Data: store.ImportData{
				Assignments: []store.ImportAssignment{
					{ClassName: "1班", Subject: "chinese", TeacherName: "张老师"},
					{ClassName: "2班", Subject: "chinese", TeacherName: "李老师"},
				},
			},
			Report: store.ImportReport{FileHash: "t-asg", Path: "asg.xlsx", RowCount: 2},
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := s.ApplyStageImport(ctx, cohort.ID, stage.ID, store.StageImportRequest{
			Kind: "baselines",
			Data: store.ImportData{
				ClassBaselines: []store.ImportClassBaseline{
					{ClassName: "1班", Subject: "chinese", Average: 95},
					{ClassName: "2班", Subject: "chinese", Average: 90},
				},
				GradeBaselines: map[string]float64{"chinese": 92.5},
			},
			Report: store.ImportReport{FileHash: "t-bas", Path: "bas.xlsx", RowCount: 2},
		}); err != nil {
			t.Fatal(err)
		}
		exam, err := s.CreateExam(ctx, store.CreateExamInput{
			AcademicYearStart: 2026, Term: store.ExamTermSecond, ExamType: store.ExamFinal,
			Name: "缺线豁免测试期末", ExamDate: "2026-07-01", CohortIDs: []int64{cohort.ID},
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.ApplyExamImport(ctx, store.ExamImportRequest{
			ExamID: exam.ID, CohortID: cohort.ID, Kind: store.ExamImportRoster,
			Report: store.ImportReport{FileHash: "t-roster", Path: "roster.xlsx", RowCount: 2},
			Data: store.ImportData{Roster: []store.ImportRoster{
				{StudentNo: "001", Name: "甲", ClassName: "1班", Track: "physics", TotalScore: fp(620)},
				{StudentNo: "002", Name: "乙", ClassName: "2班", Track: "history", TotalScore: fp(590)},
			}},
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := s.ApplyExamImport(ctx, store.ExamImportRequest{
			ExamID: exam.ID, CohortID: cohort.ID, Kind: store.ExamImportScores,
			Report: store.ImportReport{FileHash: "t-scores", Path: "scores.xlsx", RowCount: 2},
			Data: store.ImportData{Students: []store.ImportStudent{
				{StudentNo: "001", Scores: map[string]float64{"chinese": 105}},
				{StudentNo: "002", Scores: map[string]float64{"chinese": 98}},
			}},
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := s.ApplyExamImport(ctx, store.ExamImportRequest{
			ExamID: exam.ID, CohortID: cohort.ID, Kind: store.ExamImportCutoffs,
			Report: store.ImportReport{FileHash: "t-cutoffs", Path: "cutoffs.xlsx", RowCount: 2},
			Data: store.ImportData{
				SubjectCutoffs: []store.ImportSubjectCutoff{
					{Subject: "chinese", Track: "physics", Value: 90},
					{Subject: "chinese", Track: "history", Value: 90},
				},
				TierCutoffs: tierCutoffs,
			},
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := s.ApplyExamImport(ctx, store.ExamImportRequest{
			ExamID: exam.ID, CohortID: cohort.ID, Kind: store.ExamImportTargets,
			Report: store.ImportReport{FileHash: "t-targets", Path: "targets.xlsx", RowCount: 2},
			Data: store.ImportData{ClassTargets: []store.ImportClassTarget{
				{ClassName: "1班", Counts: counts},
				{ClassName: "2班", Counts: counts},
			}},
		}); err != nil {
			t.Fatal(err)
		}
		ec, err := s.GetExamCohort(ctx, exam.ID, cohort.ID)
		if err != nil {
			t.Fatal(err)
		}
		assess, err := s.AssessmentForExamCohort(ctx, ec.ID)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.EnsureAssessmentStatGroups(ctx, assess.ID); err != nil {
			t.Fatal(err)
		}
		return s, assess.ID, ver.ID
	}

	// 1. 部分档位未划定任何总分线且目标为 0（清北、C9 全未划线且目标为 0，其余四档双类均已划线）：豁免阻断
	t.Run("exempt_unlined_tier_when_other_tiers_exist", func(t *testing.T) {
		s, assessID, verID := setupTwoTrackExam(t, []store.ImportTierCutoff{
			{TierKey: "project985", Track: "physics", Value: 600},
			{TierKey: "project985", Track: "history", Value: 580},
			{TierKey: "project211", Track: "physics", Value: 560},
			{TierKey: "project211", Track: "history", Value: 540},
			{TierKey: "special_control", Track: "physics", Value: 520},
			{TierKey: "special_control", Track: "history", Value: 500},
			{TierKey: "undergraduate", Track: "physics", Value: 460},
			{TierKey: "undergraduate", Track: "history", Value: 440},
		}, map[string]*float64{
			"qingbei": fp(0), "c9": fp(0), "project985": fp(0),
			"project211": fp(0), "special_control": fp(1), "undergraduate": fp(1),
		})
		res, err := pipeline.CalculateAssessment(ctx, s, assessID, verID)
		if err != nil {
			t.Fatalf("expected unlined tier to be exempted, got error: %v", err)
		}
		if len(res.Rows) != 2 {
			t.Fatalf("expected 2 result rows, got %d", len(res.Rows))
		}
		for _, r := range res.Rows {
			// special_control(10 * 1) + undergraduate(8 * 1) = 18
			// 实际达线最高档为 project985(权重 30 * 1) = 30
			wantScore := (30.0 / 18.0) * 20.0
			if r.CompletionBase != 18 || r.CompletionActual != 30 || math.Abs(r.CompletionScore-wantScore) > 1e-6 {
				t.Fatalf("unexpected completion metrics (want base=18, actual=30, score=%.6f): got %+v", wantScore, r)
			}
		}
	})

	// 1b. 存在非零目标的档位缺少总分线：返回 missing_tier_cutoff 阻断
	t.Run("block_when_non_zero_target_tier_missing_cutoffs", func(t *testing.T) {
		s, assessID, verID := setupTwoTrackExam(t, []store.ImportTierCutoff{
			{TierKey: "project985", Track: "physics", Value: 600},
			{TierKey: "project985", Track: "history", Value: 580},
			{TierKey: "project211", Track: "physics", Value: 560},
			{TierKey: "project211", Track: "history", Value: 540},
			{TierKey: "special_control", Track: "physics", Value: 520},
			{TierKey: "special_control", Track: "history", Value: 500},
			{TierKey: "undergraduate", Track: "physics", Value: 460},
			{TierKey: "undergraduate", Track: "history", Value: 440},
		}, map[string]*float64{
			"qingbei": fp(0), "c9": fp(1), "project985": fp(0),
			"project211": fp(0), "special_control": fp(1), "undergraduate": fp(1),
		})
		_, err := pipeline.CalculateAssessment(ctx, s, assessID, verID)
		issueErr, ok := err.(*pipeline.ValidationError)
		if !ok || len(issueErr.Issues) == 0 || issueErr.Issues[0].Kind != "missing_tier_cutoff" {
			t.Fatalf("expected missing_tier_cutoff error, got %v", err)
		}
	})

	// 2. 全部档位均没有任何总分线：继续报 missing_tier_cutoff 阻断
	t.Run("block_when_all_tiers_missing_cutoffs", func(t *testing.T) {
		s, assessID, verID := setupTwoTrackExam(t, nil, map[string]*float64{
			"qingbei": fp(0), "c9": fp(1), "project985": fp(0),
			"project211": fp(0), "special_control": fp(1), "undergraduate": fp(1),
		})
		_, err := pipeline.CalculateAssessment(ctx, s, assessID, verID)
		issueErr, ok := err.(*pipeline.ValidationError)
		if !ok {
			t.Fatalf("expected *pipeline.ValidationError, got %T (%v)", err, err)
		}
		found := false
		for _, iss := range issueErr.Issues {
			if iss.Kind == "missing_tier_cutoff" {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("expected missing_tier_cutoff issue, got %+v", issueErr.Issues)
		}
	})

	// 3. 某档仅缺部分选科类别的分数线（如物理有线但历史缺线）：继续报 missing_tier_cutoff 阻断
	t.Run("block_when_tier_missing_single_track_cutoff", func(t *testing.T) {
		s, assessID, verID := setupTwoTrackExam(t, []store.ImportTierCutoff{
			{TierKey: "project985", Track: "physics", Value: 600},
			// 故意缺少 project985 history 线
			{TierKey: "project211", Track: "physics", Value: 560},
			{TierKey: "project211", Track: "history", Value: 540},
			{TierKey: "special_control", Track: "physics", Value: 520},
			{TierKey: "special_control", Track: "history", Value: 500},
			{TierKey: "undergraduate", Track: "physics", Value: 460},
			{TierKey: "undergraduate", Track: "history", Value: 440},
		}, map[string]*float64{
			"qingbei": fp(0), "c9": fp(0), "project985": fp(0),
			"project211": fp(0), "special_control": fp(1), "undergraduate": fp(1),
		})
		_, err := pipeline.CalculateAssessment(ctx, s, assessID, verID)
		issueErr, ok := err.(*pipeline.ValidationError)
		if !ok {
			t.Fatalf("expected *pipeline.ValidationError, got %T (%v)", err, err)
		}
		found := false
		for _, iss := range issueErr.Issues {
			if iss.Kind == "missing_tier_cutoff" {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("expected missing_tier_cutoff issue for partial track cutoff, got %+v", issueErr.Issues)
		}
	})
}

func TestZeroScoreConsistencyAcrossPipelineAndCalc(t *testing.T) {
	ctx := context.Background()
	normalCounts := map[string]*float64{
		"qingbei": fp(0), "c9": fp(0), "project985": fp(0),
		"project211": fp(1), "special_control": fp(1), "undergraduate": fp(1),
	}
	s, assessID, verID, _ := setupPipelineTestAssessment(t, normalCounts, normalCounts)

	// 将 1班 学生 001 的语文成绩改为 0 分（单科 0 分按未参考处理）
	// 此时 1班 统计组应因无有效参考学生而被跳过，且年级均分也不计入该 0 分
	ac, err := s.LoadAssessmentContext(ctx, assessID)
	if err != nil {
		t.Fatalf("LoadAssessmentContext: %v", err)
	}
	data, err := s.LoadAssessmentData(ctx, assessID)
	if err != nil {
		t.Fatalf("LoadAssessmentData: %v", err)
	}
	var stu1ID int64
	for _, st := range data.Students {
		if st.StudentNo == "001" {
			stu1ID = st.ID
			break
		}
	}
	if stu1ID == 0 {
		t.Fatal("student 001 not found")
	}
	if err := s.UpdateExamScore(ctx, ac.Exam.ID, ac.Cohort.ID, stu1ID, "chinese", fp(0), ""); err != nil {
		t.Fatalf("UpdateExamScore: %v", err)
	}
	res, err := pipeline.CalculateAssessment(ctx, s, assessID, verID)
	if err != nil {
		t.Fatalf("CalculateAssessment: %v", err)
	}
	if len(res.Rows) != 2 {
		t.Fatalf("expected 2 rows (1班 skipped due to 0 score), got %d", len(res.Rows))
	}
	for _, row := range res.Rows {
		if math.Abs(row.GradeAverage-85) > 1e-9 {
			t.Fatalf("expected grade average 85 ((90+80)/2), got %v", row.GradeAverage)
		}
	}
}

func TestCalculateWithNoStudentNoAndExamNoFallback(t *testing.T) {
	ctx := context.Background()
	s, err := store.Open(ctx, filepath.Join(t.TempDir(), "tally.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	ver, err := s.EnsureDefaultPlan(ctx)
	if err != nil {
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
	// 无学号花名册：3 名学生都没有 student_no，其中丙一缺考（连考号也没有）。
	if _, err := s.MergeStageRoster(ctx, cohort.ID, stage.ID, store.ImportData{
		Students: []store.ImportStudent{
			{Name: "甲一", ClassName: "1班", Track: "physics", Elective: "物化生", Status: "active"},
			{Name: "乙一", ClassName: "2班", Track: "physics", Elective: "物化生", Status: "active"},
			{Name: "丙一", ClassName: "2班", Track: "physics", Elective: "物化生", Status: "active"},
		},
	}, store.ImportReport{FileHash: "no-sno-roster", Path: "roster.xlsx", RowCount: 3}); err != nil {
		t.Fatalf("MergeStageRoster: %v", err)
	}
	if _, err := s.MergeStageAssignments(ctx, cohort.ID, stage.ID, store.ImportData{
		Assignments: []store.ImportAssignment{
			{ClassName: "1班", Subject: "chinese", TeacherName: "张老师"},
			{ClassName: "2班", Subject: "chinese", TeacherName: "李老师"},
		},
	}, store.ImportReport{FileHash: "no-sno-assign", Path: "assign.xlsx", RowCount: 2}); err != nil {
		t.Fatalf("MergeStageAssignments: %v", err)
	}
	if _, err := s.MergeStageBaselines(ctx, cohort.ID, stage.ID, store.ImportData{
		ClassBaselines: []store.ImportClassBaseline{
			{ClassName: "1班", Subject: "chinese", Average: 95},
			{ClassName: "2班", Subject: "chinese", Average: 90},
		},
		GradeBaselines: map[string]float64{"chinese": 92.5},
	}, store.ImportReport{FileHash: "no-sno-base", Path: "base.xlsx", RowCount: 2}); err != nil {
		t.Fatalf("MergeStageBaselines: %v", err)
	}
	exam, err := s.CreateExam(ctx, store.CreateExamInput{
		AcademicYearStart: 2025, Term: store.ExamTermSecond, ExamType: store.ExamMidterm,
		Name: "无学号期中测试", ExamDate: "2026-04-21", CohortIDs: []int64{cohort.ID},
	})
	if err != nil {
		t.Fatalf("CreateExam: %v", err)
	}
	if _, err := s.GenerateExamRoster(ctx, exam.ID, cohort.ID, ""); err != nil {
		t.Fatalf("GenerateExamRoster: %v", err)
	}
	// 仅甲一、乙一参加考试并带考号，丙一无学号也无考号。
	if _, err := s.ApplyExamImport(ctx, store.ExamImportRequest{
		ExamID: exam.ID, CohortID: cohort.ID, Kind: store.ExamImportScores,
		Data: store.ImportData{
			Students: []store.ImportStudent{
				{StudentNo: "EX001", Name: "甲一", ClassName: "1班", TotalScore: fp(520), Scores: map[string]float64{"chinese": 105}},
				{StudentNo: "EX002", Name: "乙一", ClassName: "2班", TotalScore: fp(480), Scores: map[string]float64{"chinese": 95}},
			},
		},
		Report: store.ImportReport{FileHash: "no-sno-scores", Path: "scores.xlsx", RowCount: 2},
	}); err != nil {
		t.Fatalf("ApplyExamImport scores: %v", err)
	}
	if _, err := s.ApplyExamImport(ctx, store.ExamImportRequest{
		ExamID: exam.ID, CohortID: cohort.ID, Kind: store.ExamImportCutoffs,
		Data: store.ImportData{
			SubjectCutoffs: []store.ImportSubjectCutoff{{Subject: "chinese", Track: "physics", Value: 90}},
			TierCutoffs: []store.ImportTierCutoff{
				{TierKey: "qingbei", Track: "physics", Value: 650},
				{TierKey: "c9", Track: "physics", Value: 620},
				{TierKey: "project985", Track: "physics", Value: 580},
				{TierKey: "project211", Track: "physics", Value: 520},
				{TierKey: "special_control", Track: "physics", Value: 480},
				{TierKey: "undergraduate", Track: "physics", Value: 370},
			},
		},
		Report: store.ImportReport{FileHash: "no-sno-cutoffs", Path: "cutoffs.xlsx", RowCount: 7},
	}); err != nil {
		t.Fatalf("ApplyExamImport cutoffs: %v", err)
	}
	if _, err := s.ApplyExamImport(ctx, store.ExamImportRequest{
		ExamID: exam.ID, CohortID: cohort.ID, Kind: store.ExamImportTargets,
		Data: store.ImportData{
			ClassTargets: []store.ImportClassTarget{
				{ClassName: "1班", Counts: map[string]*float64{"qingbei": fp(0), "c9": fp(0), "project985": fp(0), "project211": fp(1), "special_control": fp(1), "undergraduate": fp(1)}},
				{ClassName: "2班", Counts: map[string]*float64{"qingbei": fp(0), "c9": fp(0), "project985": fp(0), "project211": fp(1), "special_control": fp(1), "undergraduate": fp(1)}},
			},
		},
		Report: store.ImportReport{FileHash: "no-sno-targets", Path: "targets.xlsx", RowCount: 2},
	}); err != nil {
		t.Fatalf("ApplyExamImport targets: %v", err)
	}

	ec, err := s.GetExamCohort(ctx, exam.ID, cohort.ID)
	if err != nil {
		t.Fatalf("GetExamCohort: %v", err)
	}
	assess, err := s.AssessmentForExamCohort(ctx, ec.ID)
	if err != nil {
		t.Fatalf("AssessmentForExamCohort: %v", err)
	}
	res, err := pipeline.CalculateAssessment(ctx, s, assess.ID, ver.ID)
	if err != nil {
		t.Fatalf("CalculateAssessment failed with no-student-no roster: %v", err)
	}
	if len(res.Rows) != 2 {
		t.Fatalf("expected 2 result rows, got %d", len(res.Rows))
	}
	runID, err := s.SaveAssessmentRun(ctx, assess.ID, ver.ID, "no-sno-hash", nil, res, true)
	if err != nil {
		t.Fatalf("SaveAssessmentRun: %v", err)
	}
	_, rows, _, err := s.AssessmentRunDetail(ctx, assess.ID, runID)
	if err != nil || len(rows) != 2 {
		t.Fatalf("AssessmentRunDetail: err=%v len=%d", err, len(rows))
	}
	// 验证结果明细反查：考号正常展示且不泄露 stu: 内部前缀，且能关联到真实成绩。
	rowStudents, err := s.AssessmentRowStudents(ctx, runID, rows[0].StatGroupID, rows[0].Subject)
	if err != nil {
		t.Fatalf("AssessmentRowStudents: %v", err)
	}
	if len(rowStudents) != 1 || rowStudents[0].Score == nil || rowStudents[0].StudentID == 0 {
		t.Fatalf("unexpected row students detail: %+v", rowStudents)
	}
	if rowStudents[0].StudentNo != "EX001" && rowStudents[0].StudentNo != "EX002" {
		t.Fatalf("expected exam_no EX001/EX002 in detail, got %q", rowStudents[0].StudentNo)
	}
}
