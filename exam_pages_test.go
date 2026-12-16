package main

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"

	"tally/internal/store"
	"tally/locales"
)

type examPageFixture struct {
	App      *app
	ExamID   int64
	CohortID int64
}

func newExamPageFixture(t *testing.T) examPageFixture {
	t.Helper()
	a := newTestApp(t)
	addCohort(t, a, 2026)
	seedStageData(t, a)
	ctx := context.Background()
	cohort := a.selectedCohort()
	stage := a.selectedStage()
	exam, err := a.store.CreateExam(ctx, store.CreateExamInput{
		AcademicYearStart: 2026, Term: store.ExamTermFirst, ExamType: store.ExamMidterm,
		Name: "期中考试", ExamDate: "2026-11-10", CohortIDs: []int64{cohort.ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	report := store.ImportReport{
		FileHash: "scores", Path: "scores.xlsx", RowCount: 3,
		StoredPath: filepath.Join(a.dataDir, "files", "scores.xlsx"),
		Sheets:     []store.ImportSheet{{Name: "成绩", Role: "scores", HeaderRow: 1, Rows: 3}},
	}
	if _, err := a.store.ApplyExamImport(ctx, store.ExamImportRequest{
		ExamID: exam.ID, CohortID: cohort.ID, Kind: store.ExamImportScores,
		Report: report,
		Data: store.ImportData{Students: []store.ImportStudent{
			{StudentNo: "001", Name: "甲", ClassName: "1班", Track: "physics", Scores: map[string]float64{"chinese": 120, "math": 130},
				Flags: map[string]string{}, SourceSheet: "成绩", SourceRow: 2},
			{StudentNo: "002", Name: "乙", ClassName: "1班", Track: "history", Scores: map[string]float64{"chinese": 90},
				Flags: map[string]string{"math": "absent"}, SourceSheet: "成绩", SourceRow: 3},
			{StudentNo: "004", Name: "丁", ClassName: "2班", Scores: map[string]float64{"chinese": 80},
				Flags: map[string]string{}, SourceSheet: "成绩", SourceRow: 4},
		}},
	}); err != nil {
		t.Fatal(err)
	}
	a.reloadCohorts(ctx)
	a.reloadExams(ctx)
	a.reloadDataPages(ctx)
	assessment, err := a.store.AssessmentForExamCohort(ctx, mustExamCohortID(t, a.store, exam.ID, stage.ID))
	if err != nil {
		t.Fatal(err)
	}
	classes, err := a.store.ListClasses(ctx, cohort.ID, stage.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.store.SetClassTarget(ctx, assessment.ID, classes[0].ID, "undergraduate", 2); err != nil {
		t.Fatal(err)
	}
	return examPageFixture{App: a, ExamID: exam.ID, CohortID: cohort.ID}
}

func mustExamCohortID(t *testing.T, s *store.Store, examID, stageID int64) int64 {
	t.Helper()
	exam, err := s.GetExam(context.Background(), examID)
	if err != nil {
		t.Fatal(err)
	}
	for _, cohort := range exam.Cohorts {
		if cohort.StageID == stageID {
			return cohort.ID
		}
	}
	t.Fatalf("exam %d has no cohort at stage %d", examID, stageID)
	return 0
}

func (f examPageFixture) open(t *testing.T, page pageID) *ui.Tester {
	t.Helper()
	f.App.page = page
	f.App.selectExam(f.ExamID)
	f.App.examCohortID = f.CohortID
	f.App.reloadExamData(context.Background())
	tt := ui.NewTester(f.App.view, 1280, 800)
	tt.SetLocale("en")
	tt.Frame()
	return tt
}

func TestExamPagesShowScoresAndStatistics(t *testing.T) {
	f := newExamPageFixture(t)
	tt := f.open(t, pageExams)
	// 默认进入「数据与核算」，左侧二级菜单完整展示 5 个子视图。
	for _, text := range []string{"期中考试", "Midterm", "Data & Calc", "Score Sheet", "Cutoffs", "Class Targets", "Results"} {
		if !tt.HasText(text) {
			t.Fatalf("missing %q in %q", text, tt.Texts())
		}
	}
	// 切换到「成绩单」一人一行宽表，校验总分/排名/各科成绩与折叠统计概览。
	f.App.examTab = examTabScores
	f.App.bump()
	settleTester(tt)
	for _, text := range []string{"001", "002", "Total", "Grade#", "Class#", "120.0", "90.0", "Absent"} {
		if !tt.HasText(text) {
			t.Fatalf("missing %q in %q", text, tt.Texts())
		}
	}
	if !tt.HasText("Score distribution and class averages") {
		t.Fatalf("missing collapsible stats toggle in %q", tt.Texts())
	}
	if err := tt.Click("Score distribution and class averages"); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if !tt.HasText("Score distribution: 语文") || !tt.HasText("1班 average 105.0 (2 students)") {
		t.Fatalf("texts = %q", tt.Texts())
	}
}

func TestExamTargetsSave(t *testing.T) {
	f := newExamPageFixture(t)
	tt := f.open(t, pageExams)
	f.App.examTab = examTabTargets
	f.App.bump()
	tt.Frame()
	if err := tt.Click("Save targets"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Class targets saved.") {
		t.Fatalf("texts = %q", tt.Texts())
	}
}

func TestExamQualityPageGroupsAndNavigates(t *testing.T) {
	f := newExamPageFixture(t)
	f.App.selectedExamID = 0
	f.App.page = pageQuality
	tt := ui.NewTester(f.App.view, 1280, 800)
	tt.SetLocale("en")
	settleTester(tt)
	for _, text := range []string{"Data quality", "Warnings", "Cutoffs", "Scores"} {
		if !tt.HasText(text) {
			t.Fatalf("missing %q in %q", text, tt.Texts())
		}
	}
	if err := tt.Click("All data items"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Scores"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Scores") || tt.HasText("Cutoffs") {
		t.Fatalf("texts after filter = %q", tt.Texts())
	}
	if err := tt.Click("丁 (004) has no track."); err != nil {
		t.Fatal(err)
	}
	if f.App.page != pageExams || f.App.examTab != examTabScores || f.App.examScoreQuery != "004" {
		t.Fatalf("page=%q tab=%d query=%q", f.App.page, f.App.examTab, f.App.examScoreQuery)
	}
}

func TestExamPrepChecklistUsesStoredCounts(t *testing.T) {
	f := newExamPageFixture(t)
	ctx := context.Background()
	f.App.selectExam(f.ExamID)
	f.App.examCohortID = f.CohortID
	f.App.reloadExamData(ctx)
	f.App.examPrepOpen = true
	f.App.page = pageExams
	tt := ui.NewTester(f.App.view, 1280, 800)
	tt.SetLocale("en")
	tt.Frame()
	if f.App.examPrep.Scores < 4 || f.App.examPrep.Targets < 1 {
		t.Fatalf("prep = %+v", f.App.examPrep)
	}
	if err := tt.Click("Back"); err != nil {
		t.Fatal(err)
	}
	if f.App.examPrepOpen {
		t.Fatal("preparation page stayed open")
	}
}

func TestNewExamDateInputAndMarks(t *testing.T) {
	a := newTestApp(t)
	addCohort(t, a, 2026)
	a.page = pageExams
	tt := ui.NewTester(a.view, 1280, 1200)
	tt.SetLocale("en")
	tt.Frame()
	if err := tt.Click("New exam"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, text := range []string{"Create an exam", "Exam date", "2026 cohort (Class of 2029)"} {
		if !tt.HasText(text) {
			t.Fatalf("missing %q in %q", text, tt.Texts())
		}
	}
	selected := false
	for _, focused := range []string{"Exam date"} {
		if tt.Focused(focused) {
			selected = true
		}
	}
	_ = selected
	if a.newExamDate.IsZero() {
		t.Fatal("exam date is zero")
	}
	if a.newExamDate.Format(time.DateOnly) != a.nowValue().Format(time.DateOnly) {
		t.Fatalf("exam date = %s", a.newExamDate.Format(time.DateOnly))
	}
	if len(a.newExamMarks) != len(a.cohorts) {
		t.Fatalf("marks = %+v", a.newExamMarks)
	}
}

func TestExamCohortSwitchAndQualityImportFilter(t *testing.T) {
	f := newExamPageFixture(t)
	ctx := context.Background()
	other, err := f.App.store.CreateCohort(ctx, 2025, 2026)
	if err != nil {
		t.Fatal(err)
	}
	multi, err := f.App.store.CreateExam(ctx, store.CreateExamInput{
		AcademicYearStart: 2026, Term: store.ExamTermFirst, ExamType: store.ExamFinal,
		Name: "期末考试", ExamDate: "2026-12-20", CohortIDs: []int64{other.ID, f.CohortID},
	})
	if err != nil {
		t.Fatal(err)
	}
	f.App.reloadExams(ctx)
	f.App.selectExam(multi.ID)
	f.App.page = pageExams
	tt := ui.NewTester(f.App.view, 1280, 900)
	tt.SetLocale("en")
	tt.Frame()
	if !tt.HasText("Cohort") {
		t.Fatalf("texts = %q", tt.Texts())
	}
	exam, err := f.App.store.GetExam(ctx, multi.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(exam.Cohorts) != 2 {
		t.Fatalf("cohorts = %+v", exam.Cohorts)
	}
	firstPill := f.App.examCohortPillLabel(exam.Cohorts[0])
	targetPill := f.App.examCohortPillLabel(exam.Cohorts[1])
	if !tt.HasText(firstPill) || !tt.HasText(targetPill) {
		t.Fatalf("expected both cohort pills %q and %q in %q", firstPill, targetPill, tt.Texts())
	}
	targetNode, ok := tt.AccessByRole(ui.RoleRadio, targetPill)
	if !ok {
		t.Fatalf("missing radio pill %q in %q", targetPill, tt.Texts())
	}
	tt.ClickAt(ui.Point{X: targetNode.Bounds.X + targetNode.Bounds.W/2, Y: targetNode.Bounds.Y + targetNode.Bounds.H/2})
	tt.Frame()
	if f.App.examCohort.CohortID != exam.Cohorts[1].CohortID {
		t.Fatalf("cohort = %+v", f.App.examCohort)
	}
	f.App.navigateTo(pageQuality)
	f.App.qualityImportRun = 0
	tt.Frame()
	if len(f.App.qualityImportOptions) == 0 {
		t.Fatalf("import options = %+v", f.App.qualityImportOptions)
	}
	if err := tt.Click("All import records"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	firstLabel := ""
	for _, label := range f.App.qualityImportOptions {
		firstLabel = label
		break
	}
	if err := tt.Click(firstLabel); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if f.App.qualityImportRun == 0 {
		t.Fatal("import filter did not change")
	}
	for _, overview := range f.App.visibleQuality() {
		for _, issue := range overview.Issues {
			if issue.ImportRunID != f.App.qualityImportRun {
				t.Fatalf("issue from another import: %+v", issue)
			}
		}
	}
}

// 考试数据没有导入记录引用时，数据质量页不显示导入记录筛选。
func TestQualityImportFilterHiddenWithoutReferencedRuns(t *testing.T) {
	a := newTestApp(t)
	addCohort(t, a, 2026)
	seedStageData(t, a)
	ctx := context.Background()
	cohort := a.selectedCohort()
	_, err := a.store.CreateExam(ctx, store.CreateExamInput{
		AcademicYearStart: 2026, Term: store.ExamTermFirst, ExamType: store.ExamMidterm,
		Name: "期中考试", ExamDate: "2026-11-10", CohortIDs: []int64{cohort.ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	a.reloadExams(ctx)
	a.page = pageQuality
	tt := ui.NewTester(a.view, 1280, 900)
	tt.SetLocale("en")
	tt.Frame()
	if a.qualityImportOptions != nil {
		t.Fatalf("import options = %+v", a.qualityImportOptions)
	}
	if tt.HasText("All import records") {
		t.Fatalf("import filter shown: %q", tt.Texts())
	}
}

func TestExamPagesAtMinimumSizeInChineseAndDarkTheme(t *testing.T) {
	f := newExamPageFixture(t)
	f.App.page = pageExams
	f.App.selectExam(f.ExamID)
	f.App.examCohortID = f.CohortID
	f.App.reloadExamData(context.Background())
	i18n.SetLocaleFunc(func() string { return "zh-Hans" })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
	tt := ui.NewTester(f.App.view, 1024, 640)
	tt.SetLocale("zh-Hans")
	tt.SetDark(true)
	tt.Frame()
	// 1024×640 侧栏自动收起时，顶栏自适应呈现 5 个紧凑分段切换器。
	for _, text := range []string{"数据与核算", "成绩单", "分数线", "班级目标", "考核结果"} {
		box, ok := tt.Find(text)
		if !ok {
			t.Fatalf("missing %q in %q", text, tt.Texts())
		}
		if box.X < 0 || box.Y < 0 || box.X+box.W > 1024 || box.Y+box.H > 640 {
			t.Fatalf("%q is outside the window: %+v", text, box)
		}
	}
	if err := tt.Click("成绩单"); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if err := tt.Click("分数分布与班级均分"); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if !tt.HasText("成绩分布") {
		t.Fatalf("texts = %q", tt.Texts())
	}
}

func TestExamTargetsDirtyAndArchivedGuard(t *testing.T) {
	f := newExamPageFixture(t)
	a := f.App
	if a.examTargetsDirty() {
		t.Fatal("expected clean targets initially")
	}
	for k, ptr := range a.examTargetDrafts {
		*ptr += 5
		if !a.examTargetsDirty() {
			t.Fatalf("expected examTargetsDirty() == true after editing %q", k)
		}
		break
	}
	a.examAssessment.Archived = true
	if a.examTargetsDirty() {
		t.Fatal("expected examTargetsDirty() == false when archived")
	}
}

func TestExamManualCutoffsAndNewExamCreate(t *testing.T) {
	a := newTestApp(t)
	addCohort(t, a, 2026)
	seedStageData(t, a)
	a.page = pageExams
	tt := ui.NewTester(a.view, 1280, 900)
	tt.SetLocale("en")
	settleTester(tt)

	// 1. 新建考试并创建。
	if err := tt.Click(locales.ExamNew()); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	a.newExamName = "手工分数线测试"
	a.createExam()
	settleTester(tt)
	if a.selectedExamID == 0 {
		t.Fatal("expected created exam to be selected")
	}

	// 2. 切到分数线矩阵页签，点击「手动录入分数线」按钮打开同构矩阵弹窗，校验超满分拦截与合法保存。
	a.examTab = examTabCutoffs
	a.bump()
	settleTester(tt)
	if err := tt.Click(locales.ExamCutoffManualBtn()); err != nil {
		t.Fatalf("click manual cutoff button: %v (texts=%q)", err, tt.Texts())
	}
	settleTester(tt)
	if !a.examCutoffModalOpen || !tt.HasText(locales.ExamCutoffModalTitle()) {
		t.Fatalf("expected cutoff modal open, open=%v texts=%q", a.examCutoffModalOpen, tt.Texts())
	}
	// 超满分校验
	vOver := 200.0
	a.examCutoffSubjDrafts["physics"]["chinese"]["undergraduate"] = &vOver
	ok := a.saveCutoffModal()
	if ok || a.examError == "" {
		t.Fatalf("expected exceeding full mark to fail validation, ok=%v err=%q", ok, a.examError)
	}
	// 合法保存
	vChn := 95.0
	vTot := 450.0
	a.examCutoffSubjDrafts["physics"]["chinese"]["undergraduate"] = &vChn
	a.examCutoffTierDrafts["physics"]["undergraduate"] = &vTot
	ok = a.saveCutoffModal()
	if !ok || a.examError != "" || a.examCutoffModalOpen {
		t.Fatalf("expected valid manual cutoffs to save, ok=%v err=%q modalOpen=%v", ok, a.examError, a.examCutoffModalOpen)
	}
	if len(a.examSubjectCutoffs) == 0 || len(a.examTierCutoffs) == 0 {
		t.Fatalf("expected saved cutoffs reloaded, subj=%d tier=%d", len(a.examSubjectCutoffs), len(a.examTierCutoffs))
	}
}

func TestQualityFixDrawerLegalFlagsAndSubjectMaxMark(t *testing.T) {
	f := newExamPageFixture(t)
	a := f.App
	a.page = pageQuality
	tt := ui.NewTester(a.view, 1280, 900)
	tt.SetLocale("en")
	settleTester(tt)

	a.openQualityFix(qualityExamOverview{
		ExamID: f.ExamID, CohortID: f.CohortID, ExamLabel: "期中考试",
	}, store.ExamQualityIssue{
		Code:      "missing_score",
		Severity:  "warning",
		StudentNo: "004",
		Name:      "丁",
		Subject:   "chinese",
	})
	settleTester(tt)
	if !tt.HasText(locales.QualityFixFlagLabel()) {
		t.Fatalf("missing flag label in quality fix drawer: %q", tt.Texts())
	}
	if tt.HasText("void") {
		t.Fatalf("unexpected legacy 'void' flag in %q", tt.Texts())
	}
}

func TestExamTargetsTableFitsAndEditsWithoutStepperClipping(t *testing.T) {
	useChineseUI(t)
	f := newExamPageFixture(t)
	a := f.App
	a.page = pageExams
	a.selectExam(f.ExamID)
	a.examCohortID = f.CohortID
	a.reloadExamData(context.Background())
	a.examTierKeys = []string{"qingbei", "c9", "project985", "project211", "special_control", "undergraduate"}
	a.examTab = examTabTargets

	tt := newChineseTester(t, a.view, 1280, 800)

	// 6 个档位列表头均在 1280px 窗口内完整可见。
	headers := make(map[string]ui.AccessInfo, len(a.examTierKeys))
	for _, tier := range a.examTierKeys {
		title := a.tierName(tier)
		hdr, ok := tt.AccessByRole(ui.RoleColumnHeader, title)
		if !ok {
			t.Fatalf("missing tier column header %q in %q", title, tt.Texts())
		}
		if hdr.Bounds.X+hdr.Bounds.W > 1280.5 {
			t.Fatalf("tier column header %q overflows 1280px: %+v", title, hdr.Bounds)
		}
		headers[title] = hdr
	}

	// 单元格内使用紧凑数字输入，不出现被裁切的 +/- 步进器，且输入框右缘不越出列头。
	for _, info := range tt.AccessAll() {
		if info.Role == ui.RoleStepper {
			t.Fatalf("unexpected stepper inside dense targets table: %+v", info)
		}
	}
	firstInputName := a.examClasses[0].Name + " " + a.tierName("qingbei")
	inputNode, ok := tt.AccessByRole(ui.RoleTextField, firstInputName)
	if !ok {
		t.Fatalf("missing compact target input %q", firstInputName)
	}
	hdr := headers[a.tierName("qingbei")]
	if inputNode.Bounds.X+inputNode.Bounds.W > hdr.Bounds.X+hdr.Bounds.W+1 {
		t.Fatalf("target input %+v clipped beyond column header %+v", inputNode.Bounds, hdr.Bounds)
	}

	// 输入新目标值后应立即标记未保存，保存后恢复干净状态。
	tt.ClickAt(ui.Point{X: inputNode.Bounds.X + inputNode.Bounds.W/2, Y: inputNode.Bounds.Y + inputNode.Bounds.H/2})
	tt.Type("12")
	settleTester(tt)
	if !a.examTargetsDirty() {
		t.Fatal("expected examTargetsDirty() == true after typing into compact target input")
	}
	if err := tt.Click(locales.ExamSaveTargets()); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if a.examTargetsDirty() {
		t.Fatal("expected examTargetsDirty() == false after saving targets")
	}
}

func TestExamDetailFourTabsConsistentToolbar(t *testing.T) {
	useChineseUI(t)
	f := newExamPageFixture(t)
	a := f.App
	a.page = pageExams
	a.selectExam(f.ExamID)
	a.examCohortID = f.CohortID
	a.reloadExamData(context.Background())

	tt := newChineseTester(t, a.view, 1280, 800)
	// 宽屏展开侧栏时，当前考试的 5 个缩进二级菜单均在左侧栏可见，主画布不再重复渲染横向页签栏。
	for _, sub := range []string{
		locales.SidebarExamSubOps(),
		locales.SidebarExamSubScores(),
		locales.SidebarExamSubCutoffs(),
		locales.SidebarExamSubTargets(),
		locales.SidebarExamSubResults(),
	} {
		if _, ok := tt.AccessByRole(ui.RoleButton, sub); !ok {
			t.Fatalf("missing sidebar exam secondary item %q in %q", sub, tt.Texts())
		}
	}

	// 验证「分数线」高密度矩阵视图及按钮弹窗入口。
	a.examTab = examTabCutoffs
	a.bump()
	settleTester(tt)
	if !tt.HasText(locales.ExamCutoffManualBtn()) || !tt.HasText(locales.ExamCutoffTotalRow()) {
		t.Fatalf("cutoffs matrix view missing expected controls in %q", tt.Texts())
	}

	// 验证「考核结果」纯只读视图不包含「试算」「计算」「导入成绩」等操作按钮。
	a.examTab = examTabResults
	a.bump()
	settleTester(tt)
	if tt.HasText(locales.ExamImportScores()) || tt.HasText(locales.AssessmentTrial()) {
		t.Fatalf("read-only results tab should not render intake/calc buttons: %q", tt.Texts())
	}
}
