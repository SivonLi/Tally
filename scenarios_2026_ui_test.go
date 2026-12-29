package main

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/xuri/excelize/v2"

	"tally/internal/importer"
	"tally/internal/store"
	"tally/locales"
)

func TestPlanDataSwitchesAndTierDerivedNoteUI(t *testing.T) {
	a := newTestApp(t)
	a.page = pagePlans
	tt := ui.NewTester(a.view, 1280, 820)
	tt.SetLocale("zh-Hans")
	settleTester(tt)

	for _, want := range []string{
		locales.PlanAbsentScopeLabel(),
		locales.PlanSubjectVariantCutoffLabel(),
		locales.PlanTierCutoffDerivedNote(),
	} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q on plans page; texts=%q", want, tt.Texts())
		}
	}
	if n := len(tt.OwnedWrites()); n != 0 {
		t.Fatalf("expected 0 owned writes, got %d", n)
	}
	if n := len(tt.StaticEffects()); n != 0 {
		t.Fatalf("expected 0 static effects, got %d", n)
	}

	// 验证切换到英文后完整渲染
	tt.SetLocale("en")
	settleTester(tt)
	if !tt.HasText("Single-subject absence scope") || !tt.HasText("Multi-edition subject cutoffs") {
		t.Fatalf("missing en labels on plans page; texts=%q", tt.Texts())
	}
}

func TestCohortSplitPhaseHistoricalBackfillAndTermUI(t *testing.T) {
	ctx := context.Background()
	a := newTestApp(t)
	a.academicYearStart = 2026
	a.systemAcademicYear = 2026
	if err := a.store.SetAcademicYear(ctx, 2026); err != nil {
		t.Fatal(err)
	}

	// 1. 建立 2026 级高一（未分科），并导入秋季班级与任课
	c2026, err := a.store.CreateCohort(ctx, 2026, 2026)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.store.ApplySchoolRosterImport(ctx, 2026, store.SchoolRosterImportRequest{
		TargetAcademicYearStart: 2026,
		TargetTerm:              store.ExamTermFirst,
		Data: store.SchoolRosterData{
			Classes: []store.SchoolRosterClass{
				{
					Grade: store.PhaseG1, ClassName: "557",
					Assignments: []store.SchoolRosterAssignment{{Subject: "chinese", TeacherName: "语文甲", SourceRow: 2}},
					SourceRow:   2,
				},
			},
		},
		Report: store.ImportReport{FileHash: "ui-g1-roster", Path: "g1.xlsx", RowCount: 1},
	}); err != nil {
		t.Fatal(err)
	}
	a.reloadCohorts(ctx)
	a.openCohortDetail(c2026.ID)
	a.page = pageCohorts

	tt := ui.NewTester(a.view, 1280, 820)
	tt.SetLocale("zh-Hans")
	settleTester(tt)

	// 1a. 先在任课矩阵页签验证学期筛选与「秋季任课沿用到春季」按钮（分科前活跃任课）
	a.cohortDetailTab = 1
	a.bump()
	settleTester(tt)
	if !tt.HasText(locales.CohortCopyAutumnToSpringBtn()) {
		t.Fatalf("expected copy autumn to spring button; texts=%q", tt.Texts())
	}
	tt.Click(locales.CohortCopyAutumnToSpringBtn())
	settleTester(tt)
	springRows, err := a.store.ListCohortAssignmentsForPeriod(ctx, c2026.ID, store.PhaseG1, store.RosterKeyDefault, store.ExamTermSecond)
	if err != nil || len(springRows) == 0 {
		t.Fatalf("expected spring assignments copied from autumn, got %+v err=%v", springRows, err)
	}

	// 1b. 高一应展示「分科重分班」按钮，点击弹出弹窗并落盘浅/深色快照
	a.cohortDetailTab = 0
	a.bump()
	settleTester(tt)
	if !tt.HasText(locales.CohortSplitPhaseAction()) {
		t.Fatalf("expected split phase action on g1 cohort detail; texts=%q", tt.Texts())
	}
	tt.Click(locales.CohortSplitPhaseAction())
	settleTester(tt)
	if !a.splitPhaseOpen || !tt.HasText(locales.CohortSplitPhaseTitle()) {
		t.Fatalf("expected splitPhaseModal to open; open=%v texts=%q", a.splitPhaseOpen, tt.Texts())
	}
	captureDualSnapshot(t, tt, "modal_split_g1_phase")

	// 确认开启分科后分期，分期切换器应立刻出现
	tt.SetDark(false)
	settleTester(tt)
	tt.Click(locales.CohortSplitPhaseConfirm())
	settleTester(tt)
	if a.splitPhaseOpen {
		t.Fatalf("expected splitPhaseModal to close after confirm; err=%q", a.splitPhaseError)
	}
	if a.selectedRosterKey != store.RosterKeyPostSplit {
		t.Fatalf("expected selectedRosterKey=post_split, got %q", a.selectedRosterKey)
	}
	if len(a.stageRosterPeriods) != 2 {
		t.Fatalf("expected 2 roster periods, got %d", len(a.stageRosterPeriods))
	}

	// 2. 切换至高二届别（2025级），切到其历史高一阶段验证「补录 / 编辑本阶段数据」解锁与锁定
	c2025, err := a.store.CreateCohort(ctx, 2025, 2026)
	if err != nil {
		t.Fatal(err)
	}
	a.reloadCohorts(ctx)
	a.openCohortDetail(c2025.ID)
	a.selectedStageID = store.EncodeStageID(c2025.ID, store.PhaseG1)
	a.stageBackfillUnlocked = false
	a.reloadSelectedCohort(ctx)
	a.bump()
	settleTester(tt)

	if a.stageEditable() {
		t.Fatalf("historical stage should be read-only before unlock")
	}
	if !tt.HasText(locales.StageUnlockBackfillBtn()) {
		t.Fatalf("missing unlock historical backfill button; texts=%q", tt.Texts())
	}
	tt.Click(locales.StageUnlockBackfillBtn())
	settleTester(tt)
	if !a.stageEditable() || !a.isHistoricalBackfillStage() {
		t.Fatalf("expected historical stage editable after unlock")
	}
	if !tt.HasText(locales.StageLockBackfillBtn()) {
		t.Fatalf("missing lock stage button after unlock; texts=%q", tt.Texts())
	}
	tt.Click(locales.StageLockBackfillBtn())
	settleTester(tt)
	if a.stageEditable() {
		t.Fatalf("expected historical stage locked again")
	}
}

func TestExamAutoGenerateTargetsModalDualStateSnapshots(t *testing.T) {
	ctx := context.Background()

	// Empty state: 无中考入学总分时弹窗预览为空状态
	aEmpty := newTestApp(t)
	aEmpty.academicYearStart = 2026
	cEmpty, err := aEmpty.store.CreateCohort(ctx, 2026, 2026)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := aEmpty.store.CreateClass(ctx, cEmpty.ID, store.PhaseG1, "557", "", "", nil); err != nil {
		t.Fatal(err)
	}
	exEmpty, err := aEmpty.store.CreateExam(ctx, store.CreateExamInput{
		AcademicYearStart: 2026, Term: store.ExamTermFirst, ExamType: store.ExamMidterm,
		Name: "2026秋期中", ExamDate: "2026-11-18", CohortIDs: []int64{cEmpty.ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	aEmpty.reloadCohorts(ctx)
	aEmpty.reloadExams(ctx)
	aEmpty.page = pageExams
	aEmpty.selectExam(exEmpty.ID)
	aEmpty.examCohortID = cEmpty.ID
	aEmpty.examTab = examTabTargets
	aEmpty.reloadExamData(ctx)

	ttEmpty := ui.NewTester(aEmpty.view, 1280, 820)
	ttEmpty.SetLocale("zh-Hans")
	settleTester(ttEmpty)
	ttEmpty.Click(locales.ExamTargetsAutoGenBtn())
	settleTester(ttEmpty)
	if !aEmpty.autoTargetOpen || !ttEmpty.HasText(locales.ExamTargetsAutoGenEmptyHint()) {
		t.Fatalf("expected empty auto-target modal state; open=%v texts=%q", aEmpty.autoTargetOpen, ttEmpty.Texts())
	}
	captureDualSnapshot(t, ttEmpty, "modal_exam_auto_targets_empty")

	// Populated state: 有中考入学总分时预览各班六档目标并成功落库
	aPop := newTestApp(t)
	aPop.academicYearStart = 2026
	cPop, err := aPop.store.CreateCohort(ctx, 2026, 2026)
	if err != nil {
		t.Fatal(err)
	}
	stPop, err := aPop.store.GetCohortStage(ctx, cPop.ID, 2026)
	if err != nil {
		t.Fatal(err)
	}
	s1, s2, s3, s4 := 750.0, 720.0, 690.0, 640.0
	if _, err := aPop.store.ApplyStageImport(ctx, cPop.ID, stPop.ID, store.StageImportRequest{
		Kind: "students",
		Data: store.ImportData{
			Students: []store.ImportStudent{
				{StudentNo: "01", Name: "甲一", ClassName: "557", TotalScore: &s1, Scores: map[string]float64{"chinese": 110}, SourceRow: 2},
				{StudentNo: "02", Name: "甲二", ClassName: "557", TotalScore: &s2, Scores: map[string]float64{"chinese": 100}, SourceRow: 3},
				{StudentNo: "03", Name: "乙一", ClassName: "558", TotalScore: &s3, Scores: map[string]float64{"chinese": 95}, SourceRow: 4},
				{StudentNo: "04", Name: "乙二", ClassName: "558", TotalScore: &s4, Scores: map[string]float64{"chinese": 85}, SourceRow: 5},
			},
		},
		Report: store.ImportReport{FileHash: "auto-tg-stu", Path: "stu.xlsx", RowCount: 4},
	}); err != nil {
		t.Fatal(err)
	}
	exPop, err := aPop.store.CreateExam(ctx, store.CreateExamInput{
		AcademicYearStart: 2026, Term: store.ExamTermFirst, ExamType: store.ExamMidterm,
		Name: "2026秋期中", ExamDate: "2026-11-18", CohortIDs: []int64{cPop.ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	aPop.reloadCohorts(ctx)
	aPop.reloadExams(ctx)
	aPop.page = pageExams
	aPop.selectExam(exPop.ID)
	aPop.examCohortID = cPop.ID
	aPop.examTab = examTabTargets
	aPop.reloadExamData(ctx)

	ttPop := ui.NewTester(aPop.view, 1280, 820)
	ttPop.SetLocale("zh-Hans")
	settleTester(ttPop)
	ttPop.Click(locales.ExamTargetsAutoGenBtn())
	settleTester(ttPop)
	if !aPop.autoTargetOpen || len(aPop.autoTargetPreview) != 2 {
		t.Fatalf("expected 2 classes in auto-target preview; open=%v len=%d", aPop.autoTargetOpen, len(aPop.autoTargetPreview))
	}
	captureDualSnapshot(t, ttPop, "modal_exam_auto_targets_populated")

	ttPop.SetDark(false)
	settleTester(ttPop)
	ttPop.Click(locales.ExamTargetsAutoGenConfirm())
	settleTester(ttPop)
	if aPop.autoTargetOpen {
		t.Fatalf("expected autoTargetModal closed after apply; err=%q", aPop.autoTargetError)
	}
	savedTargets, err := aPop.store.ListClassTargets(ctx, aPop.examAssessment.ID)
	if err != nil || len(savedTargets) == 0 {
		t.Fatalf("expected generated targets saved to store, got %+v err=%v", savedTargets, err)
	}
}

func TestSchoolRosterWizardTargetYearTermPeriodUI(t *testing.T) {
	ctx := context.Background()
	a := newTestApp(t)
	a.academicYearStart = 2026
	a.systemAcademicYear = 2026
	if err := a.store.SetAcademicYear(ctx, 2026); err != nil {
		t.Fatal(err)
	}

	// 构造一份 2026 春季任课表，验证导入向导自动推断目标学年=2025、目标学期=spring，并显示学年/学期/分期选择器
	xlsxPath := filepath.Join(t.TempDir(), "2026春季任课表.xlsx")
	f := excelize.NewFile()
	sheet := f.GetSheetName(0)
	_ = f.SetSheetRow(sheet, "A1", &[]any{"2026春学期任课教师一览表"})
	_ = f.SetSheetRow(sheet, "A2", &[]any{"年级", "班级", "班主任", "语文", "数学", "英语"})
	_ = f.SetSheetRow(sheet, "A3", &[]any{"高二", "517走班", "张老师", "李老师", "王老师", "赵老师"})
	if err := f.SaveAs(xlsxPath); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()

	a.openImportWizard(importer.KindSchoolRoster)
	a.loadWizardFile(a.importWizard, xlsxPath)
	if a.importWizard.Sheet == "" {
		a.wizardChooseSheet(sheet)
	}
	a.wizardValidateSchoolRoster(a.importWizard)
	if a.importWizard.Error != "" {
		t.Fatalf("wizardValidateSchoolRoster error: %s", a.importWizard.Error)
	}
	if a.importWizard.RosterAcademicYear != 2025 || a.importWizard.RosterTerm != store.ExamTermSecond {
		t.Fatalf("expected inferred year=2025 term=spring, got year=%d term=%q",
			a.importWizard.RosterAcademicYear, a.importWizard.RosterTerm)
	}

	tt := ui.NewTester(a.view, 1280, 820)
	tt.SetLocale("zh-Hans")
	settleTester(tt)
	for _, want := range []string{
		locales.SchoolRosterTargetYearLabel(),
		locales.SchoolRosterTargetTermLabel(),
		locales.SchoolRosterTargetPeriodLabel(),
	} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in school roster preview; texts=%q", want, tt.Texts())
		}
	}
}
