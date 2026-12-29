package pipeline_test

import (
	"context"
	"math"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/plugins/sqlite"

	"tally/internal/assessment"
	"tally/internal/importer"
	"tally/internal/pipeline"
	"tally/internal/store"
)

func openScenarioStore(t *testing.T) *store.Store {
	t.Helper()
	s, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "tally.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func TestG1SplitPhaseDualBaselinesVariantsAndAutoTargets(t *testing.T) {
	ctx := context.Background()
	s := openScenarioStore(t)

	// 2026级 高一（分科前，学生无选科，考九科）。
	cohort, err := s.CreateCohort(ctx, 2026, 2026)
	if err != nil {
		t.Fatal(err)
	}
	g1Stage, err := s.GetCohortStage(ctx, cohort.ID, 2026)
	if err != nil {
		t.Fatal(err)
	}

	// 导入分科前任课表（无选科列）。
	if _, err := s.ApplySchoolRosterImport(ctx, 2026, store.SchoolRosterImportRequest{
		TargetAcademicYearStart: 2026,
		TargetTerm:              store.ExamTermFirst,
		Data: store.SchoolRosterData{
			Classes: []store.SchoolRosterClass{
				{
					Grade: store.PhaseG1, ClassName: "557", HeadTeacherName: "周班",
					Assignments: []store.SchoolRosterAssignment{
						{Subject: "chinese", TeacherName: "周语", SourceRow: 2},
						{Subject: "geography", TeacherName: "周地", SourceRow: 2},
						{Subject: "physics", TeacherName: "周物", SourceRow: 2},
					},
					SourceRow: 2,
				},
				{
					Grade: store.PhaseG1, ClassName: "558", HeadTeacherName: "吴班",
					Assignments: []store.SchoolRosterAssignment{
						{Subject: "chinese", TeacherName: "吴语", SourceRow: 3},
						{Subject: "geography", TeacherName: "吴地", SourceRow: 3},
						{Subject: "physics", TeacherName: "吴物", SourceRow: 3},
					},
					SourceRow: 3,
				},
			},
		},
		Report: store.ImportReport{FileHash: "g1-pre-roster", Path: "g1_pre_roster.xlsx", RowCount: 2},
	}); err != nil {
		t.Fatalf("ApplySchoolRosterImport pre-split: %v", err)
	}

	// 导入分科前中考成绩/分班/学号（无选科列，九科齐全）。
	f650, f640, f610, f600 := 650.0, 640.0, 610.0, 600.0
	if _, err := s.ApplyStageImport(ctx, cohort.ID, g1Stage.ID, store.StageImportRequest{
		Kind: "students",
		Data: store.ImportData{
			Students: []store.ImportStudent{
				{StudentNo: "55701", Name: "甲一", ClassName: "557", TotalScore: &f650, Scores: map[string]float64{"chinese": 100, "physics": 80, "geography": 70}, SourceRow: 2},
				{StudentNo: "55702", Name: "甲二", ClassName: "557", TotalScore: &f640, Scores: map[string]float64{"chinese": 96, "physics": 76, "geography": 66}, SourceRow: 3},
				{StudentNo: "55801", Name: "乙一", ClassName: "558", TotalScore: &f610, Scores: map[string]float64{"chinese": 90, "physics": 70, "geography": 60}, SourceRow: 4},
				{StudentNo: "55802", Name: "乙二", ClassName: "558", TotalScore: &f600, Scores: map[string]float64{"chinese": 86, "physics": 66, "geography": 56}, SourceRow: 5},
			},
		},
		Report: store.ImportReport{FileHash: "g1-pre-students", Path: "g1_pre_students.xlsx", RowCount: 4},
	}); err != nil {
		t.Fatalf("ApplyStageImport pre-split students: %v", err)
	}

	// 验证分科前 6 科选考科目（物理、地理等）也能自动算出入口基数。
	preBase, err := s.ComputeCohortBaselinesForPeriod(ctx, cohort.ID, store.PhaseG1, store.RosterKeyDefault)
	if err != nil {
		t.Fatalf("ComputeCohortBaselines pre-split: %v", err)
	}
	if preBase.GradeCounts["physics"] != 4 || preBase.GradeCounts["geography"] != 4 {
		t.Fatalf("expected all 4 unsplit students in physics & geography baselines, got %+v", preBase.GradeCounts)
	}

	// 新建 2026 秋高一期中考试（分科前，roster_key=""）。
	midterm, err := s.CreateExam(ctx, store.CreateExamInput{
		AcademicYearStart: 2026, Term: store.ExamTermFirst, ExamType: store.ExamMidterm,
		Name: "2026秋高一期中", ExamDate: "2026-11-18", CohortIDs: []int64{cohort.ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	midAssess, err := s.AssessmentForExamCohort(ctx, midterm.Cohorts[0].ID)
	if err != nil {
		t.Fatal(err)
	}

	// 导入未分科成绩与单栏宽表分数线（含地理湘教 61、地理人教 60 两版）。
	t1, t2, t3, t4 := 560.0, 520.0, 480.0, 420.0
	if _, err := s.ApplyExamImport(ctx, store.ExamImportRequest{
		ExamID: midterm.ID, CohortID: cohort.ID, Kind: store.ExamImportScores,
		Data: store.ImportData{
			Students: []store.ImportStudent{
				{StudentNo: "55701", Name: "甲一", ClassName: "557", TotalScore: &t1, Scores: map[string]float64{"chinese": 100, "physics": 70, "geography": 60.5}, SourceRow: 2},
				{StudentNo: "55702", Name: "甲二", ClassName: "557", TotalScore: &t2, Scores: map[string]float64{"chinese": 92, "physics": 60, "geography": 60.5}, SourceRow: 3},
				{StudentNo: "55801", Name: "乙一", ClassName: "558", TotalScore: &t3, Scores: map[string]float64{"chinese": 88, "physics": 55, "geography": 60.5}, SourceRow: 4},
				{StudentNo: "55802", Name: "乙二", ClassName: "558", TotalScore: &t4, Scores: map[string]float64{"chinese": 80, "physics": 40, "geography": 58}, SourceRow: 5},
			},
		},
		Report: store.ImportReport{FileHash: "g1-mid-scores", Path: "scores.xlsx", RowCount: 4},
	}); err != nil {
		t.Fatalf("ApplyExamImport midterm scores: %v", err)
	}
	if _, err := s.ApplyExamImport(ctx, store.ExamImportRequest{
		ExamID: midterm.ID, CohortID: cohort.ID, Kind: store.ExamImportCutoffs,
		Data: store.ImportData{
			TierCutoffs: []store.ImportTierCutoff{
				{TierKey: "qingbei", Track: "common", Value: 550},
				{TierKey: "project985", Track: "common", Value: 510},
				{TierKey: "project211", Track: "common", Value: 490},
				{TierKey: "special_control", Track: "common", Value: 460},
				{TierKey: "undergraduate", Track: "common", Value: 400},
			},
			SubjectCutoffs: []store.ImportSubjectCutoff{
				{Subject: "chinese", TierKey: "undergraduate", Track: "common", Value: 85},
				{Subject: "physics", TierKey: "undergraduate", Track: "common", Value: 50},
				{Subject: "geography", TierKey: "undergraduate", Track: "common", Variant: "人教", Value: 60},
				{Subject: "geography", TierKey: "undergraduate", Track: "common", Variant: "湘教", Value: 61},
			},
		},
		Report: store.ImportReport{FileHash: "g1-mid-cutoffs", Path: "cutoffs.xlsx", RowCount: 9},
	}); err != nil {
		t.Fatalf("ApplyExamImport midterm cutoffs: %v", err)
	}

	// 考前质检不应因未分科报 missing_track 阻断。
	prep, _, err := s.ExamPrep(ctx, midterm.ID, cohort.ID)
	if err != nil {
		t.Fatal(err)
	}
	if prep.MissingTrack != 0 {
		t.Fatalf("expected 0 missing track for unsplit exam, got %d", prep.MissingTrack)
	}

	// 自动按中考成绩生成高一期中目标任务。
	rule := store.TargetGenRule{
		IncludeTies: true,
		Tiers: []store.TargetGenTierRule{
			{TierKey: "qingbei", Mode: "count", Value: 1},
			{TierKey: "special_control", Mode: "cumulative_ratio", Value: 0.50},
			{TierKey: "undergraduate", Mode: "cumulative_ratio", Value: 1.00},
		},
	}
	genTargets, err := s.ApplyGeneratedTargets(ctx, midAssess.ID, rule)
	if err != nil {
		t.Fatalf("ApplyGeneratedTargets: %v", err)
	}
	if len(genTargets) != 2 || genTargets[0].SingleSubject != 2 || genTargets[1].SingleSubject != 2 {
		t.Fatalf("unexpected generated targets: %+v", genTargets)
	}

	// 默认方案（SubjectVariantCutoff="single"）：地理统一用同一条线（按字典序首条「人教=60」），557 两人 60.5 都达线。
	defVer, err := s.EnsureDefaultPlan(ctx)
	if err != nil {
		t.Fatal(err)
	}
	resSingle, err := pipeline.CalculateAssessment(ctx, s, midAssess.ID, defVer.ID)
	if err != nil {
		t.Fatalf("CalculateAssessment single variant: %v", err)
	}
	passByClassSingle := map[string]int{}
	for _, row := range resSingle.Rows {
		if row.Subject == "geography" {
			passByClassSingle[row.ClassName] = row.PassCount
		}
	}
	if passByClassSingle["557"] != 2 || passByClassSingle["558"] != 1 {
		t.Fatalf("single variant geography pass counts = %+v, want 557:2 558:1", passByClassSingle)
	}

	// 开启按班级教材版本区分开关：给 557 配置地理=湘教（线61），558 保持人教（线60）-> 557 的 60.5 变为 0 人达线，558 仍为 1 人。
	classes, err := s.ListClassesForPeriod(ctx, cohort.ID, store.PhaseG1, store.RosterKeyDefault)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range classes {
		if c.Name == "557" {
			if err := s.SetClassSubjectVariants(ctx, c.ID, map[string]string{"geography": "湘教"}); err != nil {
				t.Fatal(err)
			}
		} else {
			if err := s.SetClassSubjectVariants(ctx, c.ID, map[string]string{"geography": "人教"}); err != nil {
				t.Fatal(err)
			}
		}
	}
	varCfg := defVer.Config
	varCfg.Name = "按教材版本区分分数线"
	varCfg.Data.SubjectVariantCutoff = "by_class_variant"
	varPlan, varVer, err := s.CreatePlan(ctx, store.CreatePlanInput{Name: varCfg.Name, Config: varCfg})
	if err != nil {
		t.Fatal(err)
	}
	_ = varPlan
	if _, err := s.PublishVersion(ctx, varVer.ID); err != nil {
		t.Fatal(err)
	}
	resByVar, err := pipeline.TrialAssessment(ctx, s, midAssess.ID, varVer.ID)
	if err != nil {
		t.Fatalf("TrialAssessment by_class_variant: %v", err)
	}
	passByClassVar := map[string]int{}
	for _, row := range resByVar.Rows {
		if row.Subject == "geography" {
			passByClassVar[row.ClassName] = row.PassCount
		}
	}
	if passByClassVar["557"] != 0 || passByClassVar["558"] != 1 {
		t.Fatalf("by_class_variant geography pass counts = %+v, want 557:0 558:1", passByClassVar)
	}

	// 高一期中后执行「高一分科重分班」，开启 post_split 分期并重分班（沿用 557 / 558 班号，但人员微调 + 带选科）。
	splitRes, err := s.SplitCohortPhase(ctx, cohort.ID, store.SplitPhaseInput{Label: "分科后"})
	if err != nil {
		t.Fatalf("SplitCohortPhase: %v", err)
	}
	if splitRes.ToRosterKey != store.RosterKeyPostSplit || splitRes.ArchivedClasses != 2 {
		t.Fatalf("unexpected split result: %+v", splitRes)
	}

	if _, err := s.ApplyStageImport(ctx, cohort.ID, g1Stage.ID, store.StageImportRequest{
		Kind: "students",
		Data: store.ImportData{
			Students: []store.ImportStudent{
				{StudentNo: "55701", Name: "甲一", ClassName: "557", Elective: "物化生", SourceRow: 2},
				{StudentNo: "55801", Name: "乙一", ClassName: "557", Elective: "物化生", SourceRow: 3},
				{StudentNo: "55702", Name: "甲二", ClassName: "558", Elective: "史地政", SourceRow: 4},
				{StudentNo: "55802", Name: "乙二", ClassName: "558", Elective: "史地政", SourceRow: 5},
			},
		},
		Report: store.ImportReport{FileHash: "g1-post-students", Path: "g1_post_students.xlsx", RowCount: 4},
	}); err != nil {
		t.Fatalf("ApplyStageImport post-split students: %v", err)
	}

	// 分科后基数：557 班只有物理类（甲一+乙一，物理均分 (80+70)/2=75），558 班只有历史类（甲二+乙二，地理均分 (66+56)/2=61）。
	postBase, err := s.ComputeCohortBaselines(ctx, cohort.ID, store.PhaseG1)
	if err != nil {
		t.Fatalf("ComputeCohortBaselines post-split: %v", err)
	}
	if postBase.RosterKey != store.RosterKeyPostSplit || postBase.GradeCounts["physics"] != 2 || postBase.GradeCounts["geography"] != 2 {
		t.Fatalf("post-split baselines mismatch: %+v", postBase.GradeCounts)
	}

	// 关键验收：分科后回头重算分科前期中考试，依然精准使用分科前基数与分科前老师，不受分科后重分班污染！
	recalcPre, err := pipeline.CalculateAssessment(ctx, s, midAssess.ID, defVer.ID)
	if err != nil {
		t.Fatalf("recalculate pre-split midterm after split: %v", err)
	}
	found557Phy := false
	for _, row := range recalcPre.Rows {
		if row.ClassName == "557" && row.Subject == "physics" {
			found557Phy = true
			if math.Abs(row.BaselineAverage-78.0) > 1e-6 {
				t.Fatalf("pre-split 557 physics baseline = %v, want 78.0 (pre-split 甲一80 + 甲二76)", row.BaselineAverage)
			}
			if len(row.TeacherNames) != 1 || row.TeacherNames[0] != "周物" {
				t.Fatalf("pre-split 557 physics teachers = %v, want [周物]", row.TeacherNames)
			}
		}
	}
	if !found557Phy {
		t.Fatalf("missing 557 physics row after recalculating pre-split midterm")
	}
}

func TestPerTermTeacherReplacementAndReverseChronologicalBackfill(t *testing.T) {
	ctx := context.Background()
	s := openScenarioStore(t)

	// 当前时间已是 2026-2027 学年：2024级=高三(g3)，2025级=高二(g2)。
	if err := s.SetAcademicYear(ctx, 2026); err != nil {
		t.Fatal(err)
	}
	c2024, err := s.CreateCohort(ctx, 2024, 2026)
	if err != nil {
		t.Fatal(err)
	}
	c2025, err := s.CreateCohort(ctx, 2025, 2026)
	if err != nil {
		t.Fatal(err)
	}

	// 1. 先录入 2026 秋季（高三）任课表（含「517走班」后缀）与学生。
	if _, err := s.ApplySchoolRosterImport(ctx, 2026, store.SchoolRosterImportRequest{
		TargetAcademicYearStart: 2026,
		TargetTerm:              store.ExamTermFirst,
		Data: store.SchoolRosterData{
			Classes: []store.SchoolRosterClass{
				{
					Grade: store.PhaseG3, ClassName: "517走班", ElectiveHint: "物化生",
					HeadTeacherName: "秋班主任",
					Assignments:     []store.SchoolRosterAssignment{{Subject: "chinese", TeacherName: "秋语文A", SourceRow: 2}},
					SourceRow:       2,
				},
			},
		},
		Report: store.ImportReport{FileHash: "26aut-g3-roster", Path: "26aut.xlsx", RowCount: 1},
	}); err != nil {
		t.Fatalf("ApplySchoolRosterImport 26 autumn: %v", err)
	}
	g3Classes, err := s.ListClassesForPeriod(ctx, c2024.ID, store.PhaseG3, store.RosterKeyDefault)
	if err != nil || len(g3Classes) != 1 || g3Classes[0].Name != "517" || !g3Classes[0].WalkingHint {
		t.Fatalf("expected 517走班 normalized to 517 with WalkingHint=true, got %+v (%v)", g3Classes, err)
	}

	// 录入 2024级高三当前在读学生。
	f700 := 700.0
	if _, err := s.ApplyStageImport(ctx, c2024.ID, store.EncodeStageID(c2024.ID, store.PhaseG3), store.StageImportRequest{
		Kind: "students",
		Data: store.ImportData{
			Students: []store.ImportStudent{
				{StudentNo: "51701", Name: "张三", ClassName: "517", Elective: "物化生", TotalScore: &f700, Scores: map[string]float64{"chinese": 100}, SourceRow: 2},
			},
		},
		Report: store.ImportReport{FileHash: "26aut-g3-stu", Path: "26aut_stu.xlsx", RowCount: 1},
	}); err != nil {
		t.Fatal(err)
	}

	// 同阶段同学期再次导入任课表更换老师（秋语文A -> 秋语文B），旧老师应被自动替换为 ended，不可双计，且支持 Undo。
	repSum, err := s.ApplySchoolRosterImport(ctx, 2026, store.SchoolRosterImportRequest{
		TargetAcademicYearStart: 2026,
		TargetTerm:              store.ExamTermFirst,
		Data: store.SchoolRosterData{
			Classes: []store.SchoolRosterClass{
				{
					Grade: store.PhaseG3, ClassName: "517", ElectiveHint: "物化生",
					HeadTeacherName: "秋班主任",
					Assignments:     []store.SchoolRosterAssignment{{Subject: "chinese", TeacherName: "秋语文B", SourceRow: 2}},
					SourceRow:       2,
				},
			},
		},
		Report: store.ImportReport{FileHash: "26aut-g3-roster-v2", Path: "26aut_v2.xlsx", RowCount: 1},
	})
	if err != nil {
		t.Fatalf("ApplySchoolRosterImport replace teacher: %v", err)
	}
	if repSum.AssignmentsReplaced != 1 {
		t.Fatalf("expected 1 replaced assignment, got %+v", repSum)
	}
	activeAssigns, err := s.ListCohortAssignmentsForPeriod(ctx, c2024.ID, store.PhaseG3, store.RosterKeyDefault, store.ExamTermFirst)
	if err != nil || len(activeAssigns) != 1 || activeAssigns[0].TeacherName != "秋语文B" {
		t.Fatalf("expected only 秋语文B active after replacement, got %+v (%v)", activeAssigns, err)
	}
	// 撤销替换导入后应完整恢复为 秋语文A。
	if err := s.UndoImportRun(ctx, repSum.ImportRunID); err != nil {
		t.Fatalf("UndoImportRun: %v", err)
	}
	restoredAssigns, err := s.ListCohortAssignmentsForPeriod(ctx, c2024.ID, store.PhaseG3, store.RosterKeyDefault, store.ExamTermFirst)
	if err != nil || len(restoredAssigns) != 1 || restoredAssigns[0].TeacherName != "秋语文A" {
		t.Fatalf("expected 秋语文A restored after undo, got %+v (%v)", restoredAssigns, err)
	}

	// 2. 逆序补录 2026 春季（2025-2026 学年春季）：此时 2024级当年是高二(g2)，2025级是高一(g1)！
	if _, err := s.ApplySchoolRosterImport(ctx, 2026, store.SchoolRosterImportRequest{
		TargetAcademicYearStart: 2025,
		TargetTerm:              store.ExamTermSecond,
		Data: store.SchoolRosterData{
			Classes: []store.SchoolRosterClass{
				{
					Grade: store.PhaseG2, ClassName: "517", ElectiveHint: "物化生",
					HeadTeacherName: "春高二班主任",
					Assignments:     []store.SchoolRosterAssignment{{Subject: "chinese", TeacherName: "春高二语文", SourceRow: 2}},
					SourceRow:       2,
				},
			},
		},
		Report: store.ImportReport{FileHash: "26spr-g2-roster", Path: "26spr_g2.xlsx", RowCount: 1},
	}); err != nil {
		t.Fatalf("backfill 26 spring g2 roster: %v", err)
	}

	// 验证 26 春高二任课确实落入 2024级 g2（而不是误落入当前高二的 2025级）！
	c2025G2, err := s.ListCohortAssignmentsForPeriod(ctx, c2025.ID, store.PhaseG2, store.RosterKeyDefault, store.ExamTermSecond)
	if err != nil || len(c2025G2) != 0 {
		t.Fatalf("26 spring g2 roster leaked into 2025 cohort: %+v (%v)", c2025G2, err)
	}
	c2024G2, err := s.ListCohortAssignmentsForPeriod(ctx, c2024.ID, store.PhaseG2, store.RosterKeyDefault, store.ExamTermSecond)
	if err != nil || len(c2024G2) != 1 || c2024G2[0].TeacherName != "春高二语文" {
		t.Fatalf("expected 26 spring g2 roster in 2024 cohort, got %+v (%v)", c2024G2, err)
	}

	// 补录 2024级 g2 历史学生（假设高二时在 517 班），验证不覆盖 g3 当前班级指针！
	if _, err := s.ApplyStageImport(ctx, c2024.ID, store.EncodeStageID(c2024.ID, store.PhaseG2), store.StageImportRequest{
		Kind:               "students",
		HistoricalBackfill: true,
		Data: store.ImportData{
			Students: []store.ImportStudent{
				{StudentNo: "51701", Name: "张三", ClassName: "517", Elective: "物化生", TotalScore: &f700, Scores: map[string]float64{"chinese": 100}, SourceRow: 2},
			},
		},
		Report: store.ImportReport{FileHash: "26spr-g2-stu", Path: "26spr_g2_stu.xlsx", RowCount: 1},
	}); err != nil {
		t.Fatalf("backfill 26 spring g2 students: %v", err)
	}
	// 确认学生 current_class_id 仍指向高三 g3 班级，未被历史补录倒改。
	curStudents, _, err := s.ListStudents(ctx, store.StudentFilter{CohortID: c2024.ID, Phase: store.PhaseG3})
	if err != nil || len(curStudents) != 1 || curStudents[0].ClassID != g3Classes[0].ID {
		t.Fatalf("historical backfill overwrote current g3 class! got %+v want classID=%d", curStudents, g3Classes[0].ID)
	}

	// 新建 2025-2026 春季期中考试并用软件重新核算，验证基数与老师全部命中 2024级 g2 春季！
	sprExam, err := s.CreateExam(ctx, store.CreateExamInput{
		AcademicYearStart: 2025, Term: store.ExamTermSecond, ExamType: store.ExamMidterm,
		Name: "2026春高二期中", ExamDate: "2026-04-22", CohortIDs: []int64{c2024.ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	sprAssess, err := s.AssessmentForExamCohort(ctx, sprExam.Cohorts[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	tot := 520.0
	if _, err := s.ApplyExamImport(ctx, store.ExamImportRequest{
		ExamID: sprExam.ID, CohortID: c2024.ID, Kind: store.ExamImportScores,
		Data: store.ImportData{
			Students: []store.ImportStudent{
				{StudentNo: "51701", Name: "张三", ClassName: "517", Elective: "物化生", TotalScore: &tot, Scores: map[string]float64{"chinese": 110}, SourceRow: 2},
			},
		},
		Report: store.ImportReport{FileHash: "26spr-scores", Path: "26spr_scores.xlsx", RowCount: 1},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ApplyExamImport(ctx, store.ExamImportRequest{
		ExamID: sprExam.ID, CohortID: c2024.ID, Kind: store.ExamImportCutoffs,
		Data: store.ImportData{
			TierCutoffs:    []store.ImportTierCutoff{{TierKey: "undergraduate", Track: "physics", Value: 380}},
			SubjectCutoffs: []store.ImportSubjectCutoff{{Subject: "chinese", TierKey: "undergraduate", Track: "physics", Value: 90}},
		},
		Report: store.ImportReport{FileHash: "26spr-cutoffs", Path: "26spr_cutoffs.xlsx", RowCount: 2},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ApplyGeneratedTargets(ctx, sprAssess.ID, store.TargetGenRule{
		IncludeTies: true,
		Tiers:       []store.TargetGenTierRule{{TierKey: "undergraduate", Mode: "cumulative_ratio", Value: 1.0}},
	}); err != nil {
		t.Fatal(err)
	}
	defVer, err := s.EnsureDefaultPlan(ctx)
	if err != nil {
		t.Fatal(err)
	}
	sprRes, err := pipeline.CalculateAssessment(ctx, s, sprAssess.ID, defVer.ID)
	if err != nil {
		t.Fatalf("CalculateAssessment historical 26 spring: %v", err)
	}
	if len(sprRes.Rows) != 1 || len(sprRes.Rows[0].TeacherNames) != 1 || sprRes.Rows[0].TeacherNames[0] != "春高二语文" {
		t.Fatalf("expected historical spring teacher 春高二语文, got %+v", sprRes.Rows)
	}
}

func TestCalcRulesWalkingCutoffAbsentScopeAndJapanese(t *testing.T) {
	ctx := context.Background()
	s := openScenarioStore(t)
	cohort, err := s.CreateCohort(ctx, 2025, 2025)
	if err != nil {
		t.Fatal(err)
	}
	stStage, err := s.GetCohortStage(ctx, cohort.ID, 2025)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ApplySchoolRosterImport(ctx, 2025, store.SchoolRosterImportRequest{
		Data: store.SchoolRosterData{
			Classes: []store.SchoolRosterClass{
				{
					Grade: store.PhaseG1, ClassName: "539", ElectiveHint: "物化生",
					Assignments: []store.SchoolRosterAssignment{
						{Subject: "chinese", TeacherName: "王语", SourceRow: 2},
						{Subject: "english", TeacherName: "王英", SourceRow: 2},
					},
					SourceRow: 2,
				},
			},
		},
		Report: store.ImportReport{FileHash: "walk-roster", Path: "walk_roster.xlsx", RowCount: 1},
	}); err != nil {
		t.Fatal(err)
	}
	f680 := 680.0
	if _, err := s.ApplyStageImport(ctx, cohort.ID, stStage.ID, store.StageImportRequest{
		Kind: "students",
		Data: store.ImportData{
			Students: []store.ImportStudent{
				{StudentNo: "01", Name: "物理正常", ClassName: "539", Elective: "物化生", TotalScore: &f680, Scores: map[string]float64{"chinese": 90, "english": 90}, SourceRow: 2},
				{StudentNo: "02", Name: "历史走班", ClassName: "539", Elective: "史地政", TotalScore: &f680, Scores: map[string]float64{"chinese": 90, "english": 90}, SourceRow: 3},
				{StudentNo: "03", Name: "英语缺考", ClassName: "539", Elective: "物化生", TotalScore: &f680, Scores: map[string]float64{"chinese": 90, "english": 90}, SourceRow: 4},
				{StudentNo: "04", Name: "日语生", ClassName: "539", Elective: "物化生", Japanese: true, TotalScore: &f680, Scores: map[string]float64{"chinese": 90, "english": 90}, SourceRow: 5},
			},
		},
		Report: store.ImportReport{FileHash: "walk-stu", Path: "walk_stu.xlsx", RowCount: 4},
	}); err != nil {
		t.Fatal(err)
	}

	exam, err := s.CreateExam(ctx, store.CreateExamInput{
		AcademicYearStart: 2025, Term: store.ExamTermSecond, ExamType: store.ExamMidterm,
		Name: "规则校验期中", ExamDate: "2026-04-21", CohortIDs: []int64{cohort.ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	assess, err := s.AssessmentForExamCohort(ctx, exam.Cohorts[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	t1, t2, t3, t4 := 500.0, 490.0, 400.0, 510.0
	if _, err := s.ApplyExamImport(ctx, store.ExamImportRequest{
		ExamID: exam.ID, CohortID: cohort.ID, Kind: store.ExamImportScores,
		Data: store.ImportData{
			Students: []store.ImportStudent{
				// 物理正常：语文 88（物理语文线 87 -> 达线），英语 80（物理英语线 70 -> 达线）
				{StudentNo: "01", Name: "物理正常", ClassName: "539", Elective: "物化生", TotalScore: &t1, Scores: map[string]float64{"chinese": 88, "english": 80}, SourceRow: 2},
				// 历史走班：语文 88（历史语文线 90 -> 不达线！验证走班按个人选科取线），英语 65（历史英语线 60 -> 达线！）
				{StudentNo: "02", Name: "历史走班", ClassName: "539", Elective: "史地政", TotalScore: &t2, Scores: map[string]float64{"chinese": 88, "english": 65}, SourceRow: 3},
				// 英语缺考：语文 100（正常参加），英语标记 absent（Score=NULL, Flag="absent"）
				{StudentNo: "03", Name: "英语缺考", ClassName: "539", Elective: "物化生", TotalScore: &t3, Scores: map[string]float64{"chinese": 100}, Flags: map[string]string{"english": "absent"}, SourceRow: 4},
				// 日语生：语文 96，英语列 120 但标记日语 -> 英语统计必须剔除！
				{StudentNo: "04", Name: "日语生", ClassName: "539", Elective: "物化生", Japanese: true, TotalScore: &t4, Scores: map[string]float64{"chinese": 96, "english": 120}, SourceRow: 5},
			},
		},
		Report: store.ImportReport{FileHash: "walk-scores", Path: "walk_scores.xlsx", RowCount: 4},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ApplyExamImport(ctx, store.ExamImportRequest{
		ExamID: exam.ID, CohortID: cohort.ID, Kind: store.ExamImportCutoffs,
		Data: store.ImportData{
			TierCutoffs: []store.ImportTierCutoff{
				{TierKey: "undergraduate", Track: "physics", Value: 450},
				{TierKey: "undergraduate", Track: "history", Value: 480},
			},
			SubjectCutoffs: []store.ImportSubjectCutoff{
				{Subject: "chinese", TierKey: "undergraduate", Track: "physics", Value: 87},
				{Subject: "chinese", TierKey: "undergraduate", Track: "history", Value: 90},
				{Subject: "english", TierKey: "undergraduate", Track: "physics", Value: 70},
				{Subject: "english", TierKey: "undergraduate", Track: "history", Value: 60},
			},
		},
		Report: store.ImportReport{FileHash: "walk-cutoffs", Path: "walk_cutoffs.xlsx", RowCount: 6},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ApplyGeneratedTargets(ctx, assess.ID, store.TargetGenRule{
		IncludeTies: true,
		Tiers:       []store.TargetGenTierRule{{TierKey: "undergraduate", Mode: "cumulative_ratio", Value: 1.0}},
	}); err != nil {
		t.Fatal(err)
	}

	// 1. 默认方案（AbsentScope="subject"）：
	//    - 语文实考 4 人（含英语缺考与日语生），均分 (88+88+100+96)/4=93，达线 3 人（历史走班88<90不达线）
	//    - 英语实考 2 人（剔除英语缺考与日语生），均分 (80+65)/2=72.5，达线 2 人（历史走班65>=60达线）
	defVer, err := s.EnsureDefaultPlan(ctx)
	if err != nil {
		t.Fatal(err)
	}
	resSubj, err := pipeline.CalculateAssessment(ctx, s, assess.ID, defVer.ID)
	if err != nil {
		t.Fatalf("CalculateAssessment AbsentScope=subject: %v", err)
	}
	for _, r := range resSubj.Rows {
		switch r.Subject {
		case "chinese":
			if r.ClassCount != 4 || r.PassCount != 3 || math.Abs(r.ClassAverage-93.0) > 1e-6 {
				t.Fatalf("subject-scope chinese = cnt:%d pass:%d avg:%v, want 4/3/93", r.ClassCount, r.PassCount, r.ClassAverage)
			}
		case "english":
			if r.ClassCount != 2 || r.PassCount != 2 || math.Abs(r.ClassAverage-72.5) > 1e-6 {
				t.Fatalf("subject-scope english = cnt:%d pass:%d avg:%v, want 2/2/72.5", r.ClassCount, r.PassCount, r.ClassAverage)
			}
		}
	}

	// 2. 切换方案开关（AbsentScope="exam"）：英语缺考的「03」整人被剔除，语文实考变为 3 人（88+88+96）/3 = 90.6667，达线 2 人。
	examScopeCfg := defVer.Config
	examScopeCfg.Name = "单科缺考整人剔除方案"
	examScopeCfg.Data.AbsentScope = "exam"
	_, examScopeVer, err := s.CreatePlan(ctx, store.CreatePlanInput{Name: examScopeCfg.Name, Config: examScopeCfg})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.PublishVersion(ctx, examScopeVer.ID); err != nil {
		t.Fatal(err)
	}
	resExam, err := pipeline.TrialAssessment(ctx, s, assess.ID, examScopeVer.ID)
	if err != nil {
		t.Fatalf("TrialAssessment AbsentScope=exam: %v", err)
	}
	for _, r := range resExam.Rows {
		if r.Subject == "chinese" {
			if r.ClassCount != 3 || r.PassCount != 2 {
				t.Fatalf("exam-scope chinese = cnt:%d pass:%d, want 3/2", r.ClassCount, r.PassCount)
			}
		}
	}
	_ = assessment.CurrentSchemaVersion
	_ = importer.KindCutoffs
}

func TestExistingV2DatabaseUpgradesCleanlyWithDataPreserved(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "legacy_v2.db")

	// 手工构造升级前的旧版 v2 表结构（不含 roster_key / term / variant / student_period_memberships）并写入测试数据。
	rawDB, err := sqlite.Open(ctx, dbPath, sqlite.OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	_, err = rawDB.Transaction(ctx, []sqlite.Statement{
		{SQL: `CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY, applied_at TEXT NOT NULL)`},
		{SQL: `INSERT INTO schema_migrations(version, applied_at) VALUES (2, '2026-01-01T00:00:00Z')`},
		{SQL: `CREATE TABLE cohorts (id INTEGER PRIMARY KEY AUTOINCREMENT, enrollment_year INTEGER NOT NULL UNIQUE, graduation_year INTEGER NOT NULL, current_phase TEXT NOT NULL, current_academic_year_start INTEGER NOT NULL, graduated_at TEXT, created_at TEXT NOT NULL)`},
		{SQL: `INSERT INTO cohorts(id, enrollment_year, graduation_year, current_phase, current_academic_year_start, created_at) VALUES (1, 2025, 2028, 'g1', 2025, '2026-01-01T00:00:00Z')`},
		{SQL: `CREATE TABLE classes (id INTEGER PRIMARY KEY AUTOINCREMENT, cohort_id INTEGER NOT NULL, phase TEXT NOT NULL, name TEXT NOT NULL, continued_from_class_id INTEGER, track_hint TEXT NOT NULL DEFAULT '', class_type TEXT NOT NULL DEFAULT '', elective_hint TEXT NOT NULL DEFAULT '', walking_hint INTEGER NOT NULL DEFAULT 0, room TEXT NOT NULL DEFAULT '', status TEXT NOT NULL DEFAULT 'active', import_run_id INTEGER, source_sheet TEXT NOT NULL DEFAULT '', source_row INTEGER NOT NULL DEFAULT 0, created_at TEXT NOT NULL, UNIQUE(cohort_id, phase, name))`},
		{SQL: `INSERT INTO classes(id, cohort_id, phase, name, created_at) VALUES (1, 1, 'g1', '537', '2026-01-01T00:00:00Z')`},
		{SQL: `CREATE TABLE teachers (id INTEGER PRIMARY KEY AUTOINCREMENT, teacher_no TEXT NOT NULL DEFAULT '', name TEXT NOT NULL, primary_subject TEXT NOT NULL DEFAULT '', aliases_json TEXT NOT NULL DEFAULT '[]', status TEXT NOT NULL DEFAULT 'active', note TEXT NOT NULL DEFAULT '', import_run_id INTEGER, source_sheet TEXT NOT NULL DEFAULT '', source_row INTEGER NOT NULL DEFAULT 0, created_at TEXT NOT NULL, updated_at TEXT NOT NULL)`},
		{SQL: `CREATE TABLE class_head_teachers (id INTEGER PRIMARY KEY AUTOINCREMENT, class_id INTEGER NOT NULL, teacher_id INTEGER NOT NULL, cohort_id INTEGER NOT NULL, phase TEXT NOT NULL, status TEXT NOT NULL DEFAULT 'active', started_at TEXT NOT NULL, ended_at TEXT, end_reason TEXT NOT NULL DEFAULT '')`},
		{SQL: `CREATE TABLE teaching_groups (id INTEGER PRIMARY KEY AUTOINCREMENT, cohort_id INTEGER NOT NULL, phase TEXT NOT NULL, subject TEXT NOT NULL, name TEXT NOT NULL, kind TEXT NOT NULL DEFAULT 'admin', admin_class_id INTEGER, status TEXT NOT NULL DEFAULT 'active', import_run_id INTEGER, source_sheet TEXT NOT NULL DEFAULT '', source_row INTEGER NOT NULL DEFAULT 0, created_at TEXT NOT NULL, UNIQUE(cohort_id, phase, subject, name))`},
		{SQL: `CREATE TABLE students (id INTEGER PRIMARY KEY AUTOINCREMENT, cohort_id INTEGER NOT NULL, student_no TEXT NOT NULL DEFAULT '', candidate_code TEXT NOT NULL DEFAULT '', name TEXT NOT NULL, gender TEXT NOT NULL DEFAULT '', current_class_id INTEGER, current_track TEXT NOT NULL DEFAULT '', elective_combo TEXT NOT NULL DEFAULT '', foreign_lang TEXT NOT NULL DEFAULT 'english', status TEXT NOT NULL DEFAULT 'active', entry_total_score REAL, note TEXT NOT NULL DEFAULT '', previous_student_id INTEGER, import_run_id INTEGER, source_sheet TEXT NOT NULL DEFAULT '', source_row INTEGER NOT NULL DEFAULT 0, created_at TEXT NOT NULL, updated_at TEXT NOT NULL)`},
		{SQL: `INSERT INTO students(id, cohort_id, student_no, name, current_class_id, entry_total_score, created_at, updated_at) VALUES (1, 1, '53701', '陈一', 1, 720, '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`},
		{SQL: `CREATE TABLE teaching_group_students (id INTEGER PRIMARY KEY AUTOINCREMENT, teaching_group_id INTEGER NOT NULL, student_id INTEGER NOT NULL, cohort_id INTEGER NOT NULL, phase TEXT NOT NULL, subject TEXT NOT NULL, started_at TEXT NOT NULL, ended_at TEXT, UNIQUE(teaching_group_id, student_id))`},
		{SQL: `CREATE TABLE teaching_assignments (id INTEGER PRIMARY KEY AUTOINCREMENT, teacher_id INTEGER NOT NULL, cohort_id INTEGER NOT NULL, phase TEXT NOT NULL, teaching_group_id INTEGER NOT NULL, role TEXT NOT NULL DEFAULT 'primary', status TEXT NOT NULL DEFAULT 'active', started_at TEXT NOT NULL, ended_at TEXT, end_reason TEXT NOT NULL DEFAULT '', import_run_id INTEGER, source_sheet TEXT NOT NULL DEFAULT '', source_row INTEGER NOT NULL DEFAULT 0)`},
		{SQL: `CREATE TABLE cohort_baseline_overrides (id INTEGER PRIMARY KEY AUTOINCREMENT, cohort_id INTEGER NOT NULL, phase TEXT NOT NULL DEFAULT '', scope_type TEXT NOT NULL, scope_id INTEGER NOT NULL DEFAULT 0, subject TEXT NOT NULL, average REAL NOT NULL, count INTEGER NOT NULL DEFAULT 0, ratio REAL, source_name TEXT NOT NULL DEFAULT '', import_run_id INTEGER, source_sheet TEXT NOT NULL DEFAULT '', source_row INTEGER NOT NULL DEFAULT 0, UNIQUE(cohort_id, phase, scope_type, scope_id, subject))`},
		{SQL: `CREATE TABLE cohort_walking_merges (id INTEGER PRIMARY KEY AUTOINCREMENT, cohort_id INTEGER NOT NULL, phase TEXT NOT NULL, subject TEXT NOT NULL, lead_class_id INTEGER NOT NULL, member_class_id INTEGER NOT NULL, note TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL, UNIQUE(cohort_id, phase, subject, lead_class_id, member_class_id))`},
		{SQL: `CREATE TABLE exam_cohorts (id INTEGER PRIMARY KEY AUTOINCREMENT, exam_id INTEGER NOT NULL, cohort_id INTEGER NOT NULL, phase_at_exam TEXT NOT NULL, subjects_json TEXT NOT NULL DEFAULT '[]', UNIQUE(exam_id, cohort_id))`},
		{SQL: `CREATE TABLE exam_cutoffs (id INTEGER PRIMARY KEY AUTOINCREMENT, exam_cohort_id INTEGER NOT NULL, kind TEXT NOT NULL, "key" TEXT NOT NULL, tier_key TEXT NOT NULL DEFAULT 'undergraduate', track TEXT NOT NULL, cutoff REAL NOT NULL, UNIQUE(exam_cohort_id, kind, "key", tier_key, track))`},
	})
	_ = rawDB.Close()
	if err != nil {
		t.Fatalf("seed legacy v2 db: %v", err)
	}

	s, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("store.Open upgrade v2: %v", err)
	}
	defer func() { _ = s.Close() }()

	// 验证存量数据完整保留，且 student_period_memberships 已自动回填，且可以直接执行高一分科。
	base, err := s.ComputeCohortBaselines(ctx, 1, store.PhaseG1)
	if err != nil {
		t.Fatalf("ComputeCohortBaselines after upgrade: %v", err)
	}
	if base.TotalStudents != 1 || base.ValidStudents != 1 {
		t.Fatalf("expected 1 preserved student after upgrade, got %+v", base)
	}
	if _, err := s.SplitCohortPhase(ctx, 1, store.SplitPhaseInput{Label: "分科后"}); err != nil {
		t.Fatalf("SplitCohortPhase after upgrade: %v", err)
	}
	// 验证系统默认方案已具备高档位相对特控线的分科加分推导配置
	defVer, err := s.EnsureDefaultPlan(ctx)
	if err != nil {
		t.Fatalf("EnsureDefaultPlan after upgrade: %v", err)
	}
	foundC9Offset := false
	for _, tr := range defVer.Config.Tiers {
		if tr.Key == "c9" && tr.CutoffBaseTier == "special_control" && tr.CutoffOffsetByTrack["physics"] == 140 && tr.CutoffOffsetByTrack["history"] == 100 {
			foundC9Offset = true
		}
	}
	if !foundC9Offset {
		t.Fatalf("expected upgraded default plan to have c9 cutoff offset rule, got %+v", defVer.Config.Tiers)
	}
}

func TestExamScoreWithExamTicketMatchesStudentAndHistoricalTargetsFallback(t *testing.T) {
	ctx := context.Background()
	s, err := store.Open(ctx, filepath.Join(t.TempDir(), "ticket_match.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()

	c2024, err := s.CreateCohort(ctx, 2024, 2026)
	if err != nil {
		t.Fatal(err)
	}
	// 1. 导入 2024 级高三任课表与学生档案（学号为 5 位校内学号 51801，含中考总分 760）。
	if _, err := s.ApplySchoolRosterImport(ctx, 2026, store.SchoolRosterImportRequest{
		TargetAcademicYearStart: 2026,
		TargetTerm:              store.ExamTermFirst,
		Data: store.SchoolRosterData{
			Classes: []store.SchoolRosterClass{
				{
					Grade: store.PhaseG3, ClassName: "518", ElectiveHint: "物化生",
					Assignments: []store.SchoolRosterAssignment{{Subject: "chinese", TeacherName: "高三语文", SourceRow: 2}},
					SourceRow:   2,
				},
			},
		},
		Report: store.ImportReport{FileHash: "g3-roster", Path: "g3_roster.xlsx", RowCount: 1},
	}); err != nil {
		t.Fatal(err)
	}
	g3Classes, err := s.ListClassesForPeriod(ctx, c2024.ID, store.PhaseG3, store.RosterKeyDefault)
	if err != nil || len(g3Classes) != 1 {
		t.Fatalf("ListClassesForPeriod g3: %+v (%v)", g3Classes, err)
	}
	f760 := 760.0
	if _, err := s.ApplyStageImport(ctx, c2024.ID, store.EncodeStageID(c2024.ID, store.PhaseG3), store.StageImportRequest{
		Kind: "students",
		Data: store.ImportData{
			Students: []store.ImportStudent{
				{StudentNo: "51801", Name: "林测试", ClassName: "518", Elective: "物化生", TotalScore: &f760, Scores: map[string]float64{"chinese": 105}, SourceRow: 2},
			},
		},
		Report: store.ImportReport{FileHash: "g3-students", Path: "g3_stu.xlsx", RowCount: 1},
	}); err != nil {
		t.Fatal(err)
	}

	// 2. 逆序补录 2025-2026 春季高二任课表（故意不重复导入高二学生名册）。
	if _, err := s.ApplySchoolRosterImport(ctx, 2026, store.SchoolRosterImportRequest{
		TargetAcademicYearStart: 2025,
		TargetTerm:              store.ExamTermSecond,
		Data: store.SchoolRosterData{
			Classes: []store.SchoolRosterClass{
				{
					Grade: store.PhaseG2, ClassName: "518", ElectiveHint: "物化生",
					Assignments: []store.SchoolRosterAssignment{{Subject: "chinese", TeacherName: "高二语文", SourceRow: 2}},
					SourceRow:   2,
				},
			},
		},
		Report: store.ImportReport{FileHash: "g2-roster", Path: "g2_roster.xlsx", RowCount: 1},
	}); err != nil {
		t.Fatal(err)
	}

	// 3. 新建历史高二考试并导入联考成绩表（考号为 10 位联考准考证号 5429151831，与学号 51801 不同，且包含 1 名已转出不在高三名册的历史学生）。
	histExam, err := s.CreateExam(ctx, store.CreateExamInput{
		AcademicYearStart: 2025, Term: store.ExamTermSecond, ExamType: store.ExamMidterm,
		Name: "2026春高二历史期中", ExamDate: "2026-04-20", CohortIDs: []int64{c2024.ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	tot1, tot2 := 620.0, 510.0
	if _, err := s.ApplyExamImport(ctx, store.ExamImportRequest{
		ExamID: histExam.ID, CohortID: c2024.ID, Kind: store.ExamImportScores,
		Data: store.ImportData{
			Students: []store.ImportStudent{
				{StudentNo: "5429151831", Name: "林测试", ClassName: "518", Elective: "物化生", TotalScore: &tot1, Scores: map[string]float64{"chinese": 118}, SourceRow: 2},
				{StudentNo: "5429151899", Name: "已转出历史生", ClassName: "518", Elective: "物化生", TotalScore: &tot2, Scores: map[string]float64{"chinese": 95}, SourceRow: 3},
			},
		},
		Report: store.ImportReport{FileHash: "g2-scores", Path: "g2_scores.xlsx", RowCount: 2},
	}); err != nil {
		t.Fatal(err)
	}

	// 验证林测试未被重复建档，且其 current_class_id 仍指向高三 518 班。
	allStudents, totalAll, err := s.ListStudents(ctx, store.StudentFilter{CohortID: c2024.ID, Phase: store.PhaseG3})
	if err != nil || totalAll != 2 || len(allStudents) != 2 {
		t.Fatalf("expected exactly 2 total students (1 matched + 1 historical-only), got total=%d len=%d (%v)", totalAll, len(allStudents), err)
	}
	foundLin := false
	for _, st := range allStudents {
		if st.Name == "林测试" {
			foundLin = true
			if st.StudentNo != "51801" || st.ClassID != g3Classes[0].ID {
				t.Fatalf("expected 林测试 kept student_no=51801 and g3 class %d, got %+v", g3Classes[0].ID, st)
			}
		}
	}
	if !foundLin {
		t.Fatalf("expected 林测试 in students list, got %+v", allStudents)
	}

	// 4. 在未重复导入高二学生名册的前提下，历史高二考试自动生成目标任务应通过 exam_participants 兜底命中林测试的中考总分。
	assess, err := s.AssessmentForExamCohort(ctx, histExam.Cohorts[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	preview, err := s.PreviewGeneratedTargets(ctx, assess.ID, store.DefaultTargetGenRule())
	if err != nil {
		t.Fatalf("PreviewGeneratedTargets historical g2: %v", err)
	}
	if len(preview) != 1 || preview[0].ValidEntryCount != 1 {
		t.Fatalf("expected 1 class with ValidEntryCount=1 via exam_participants fallback, got %+v", preview)
	}
	if _, err := s.ApplyGeneratedTargets(ctx, assess.ID, store.DefaultTargetGenRule()); err != nil {
		t.Fatalf("ApplyGeneratedTargets historical g2: %v", err)
	}
	// 同时验证 ComputeCohortBaselinesForPeriod 也能通过 exam_participants 兜底命中历史阶段基数（即使存在未入名册的历史转出生）。
	g2Base, err := s.ComputeCohortBaselinesForPeriod(ctx, c2024.ID, store.PhaseG2, store.RosterKeyDefault)
	if err != nil {
		t.Fatalf("ComputeCohortBaselinesForPeriod historical g2: %v", err)
	}
	if g2Base.ValidStudents != 1 || g2Base.GradeAverages["chinese"] != 105 {
		t.Fatalf("expected historical g2 baseline valid=1 chinese=105 via exam_participants fallback, got %+v", g2Base)
	}
}
