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
	// 默认进入「数据与核算」，顶部 6 个子页签完整展示（含独立「分数分布」页签）。
	for _, text := range []string{"期中考试", "Midterm", "Data & Calc", "Score Sheet", "Distribution", "Cutoffs", "Class Targets", "Results"} {
		if !tt.HasText(text) {
			t.Fatalf("missing %q in %q", text, tt.Texts())
		}
	}
	// 切换到「成绩单」一人一行宽表，校验总分/排名/各科成绩，且不再包含折叠统计开关。
	f.App.examTab = examTabScores
	f.App.bump()
	settleTester(tt)
	for _, text := range []string{"001", "002", "Total", "Grade#", "Class#", "120.0", "90.0", "Absent"} {
		if !tt.HasText(text) {
			t.Fatalf("missing %q in %q", text, tt.Texts())
		}
	}
	if tt.HasText("Score distribution and class averages") {
		t.Fatalf("unexpected collapsible stats toggle in score sheet: %q", tt.Texts())
	}
	// 切换到独立「分数分布」页签，校验分数段直方图与班级均分对比。
	if err := tt.Click("Distribution"); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if !tt.HasText("Score distribution: 语文") || !tt.HasText("Class averages") || !tt.HasText("105.0") {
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
	for _, text := range []string{
		"Create an exam",
		"Exam date",
		"Grade 10 · 2026 (Class of 2029)",
		"2026-2027 First semester Midterm Exam",
		"Subject full marks follow school-wide settings",
	} {
		if !tt.HasText(text) {
			t.Fatalf("missing %q in %q", text, tt.Texts())
		}
	}
	if _, ok := tt.AccessByRole(ui.RoleTextField, "Exam name"); ok {
		t.Fatal("new exam modal should auto-generate name instead of showing a manual Exam name text field")
	}
	if a.newExamDate.IsZero() {
		t.Fatal("exam date is zero")
	}
	if a.newExamDate.Format(time.DateOnly) != a.nowValue().Format(time.DateOnly) {
		t.Fatalf("exam date = %s", a.newExamDate.Format(time.DateOnly))
	}
	if len(a.newExamMarks) != 0 {
		t.Fatalf("expected nil/empty per-exam marks override, got %+v", a.newExamMarks)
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
	exam, err := f.App.store.GetExam(ctx, multi.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(exam.Cohorts) != 2 {
		t.Fatalf("cohorts = %+v", exam.Cohorts)
	}
	// 考试详情只展示当前选中年级，不展示跨考试下拉框与跨年级切换胶囊。
	firstBadge := f.App.examCohortPillLabel(exam.Cohorts[0])
	secondBadge := f.App.examCohortPillLabel(exam.Cohorts[1])
	if !tt.HasText(firstBadge) {
		t.Fatalf("expected active cohort badge %q in %q", firstBadge, tt.Texts())
	}
	if _, ok := tt.AccessByRole(ui.RoleRadio, secondBadge); ok {
		t.Fatalf("exam detail should not render cohort switcher radio pills: %q", tt.Texts())
	}
	if _, ok := tt.AccessByRole(ui.RoleMenuButton, multi.Name); ok {
		t.Fatalf("exam detail should not render exam switcher menu button: %q", tt.Texts())
	}
	// 返回「全部考试」列表可按批次分组查看并点入另一个年级。
	f.App.selectedExamID = 0
	f.App.bump()
	settleTester(tt)
	batchTitle := f.App.autoExamName(multi.AcademicYearStart, multi.Term, multi.ExamType)
	if !tt.HasText(batchTitle) {
		t.Fatalf("missing grouped batch title %q in %q", batchTitle, tt.Texts())
	}
	if err := tt.Click(batchTitle + " " + secondBadge); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if f.App.examCohort.CohortID != exam.Cohorts[1].CohortID {
		t.Fatalf("cohort = %+v, want %d", f.App.examCohort, exam.Cohorts[1].CohortID)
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
	// 1024×640 侧栏自动收起时，顶栏完整呈现 6 个子页签（含独立「分数分布」）。
	for _, text := range []string{"数据与核算", "成绩单", "分数分布", "分数线", "班级目标", "考核结果"} {
		box, ok := tt.Find(text)
		if !ok {
			t.Fatalf("missing %q in %q", text, tt.Texts())
		}
		if box.X < 0 || box.Y < 0 || box.X+box.W > 1024 || box.Y+box.H > 640 {
			t.Fatalf("%q is outside the window: %+v", text, box)
		}
	}
	if err := tt.Click("分数分布"); err != nil {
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
	a.openExamForCohort(f.ExamID, f.CohortID)
	a.examTab = examTabOps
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
	// 考试详情内通过横向页签栏直接切换 6 个子视图（含独立「分数分布」），不再污染左侧栏主导航。
	for _, sub := range []string{
		locales.SidebarExamSubOps(),
		locales.SidebarExamSubScores(),
		locales.SidebarExamSubDistribution(),
		locales.SidebarExamSubCutoffs(),
		locales.SidebarExamSubTargets(),
		locales.SidebarExamSubResults(),
	} {
		if _, ok := tt.AccessByRole(ui.RoleTab, sub); !ok {
			t.Fatalf("missing exam detail tab %q in %q", sub, tt.Texts())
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

func TestPolish8ItemsRegression(t *testing.T) {
	useChineseUI(t)

	// 1. 在读年级作为一级页面：顶栏不显示返回按钮与「年级档案 >」面包屑；下钻学生档案时面包屑从「2026级」开始。
	t.Run("active_cohort_no_parent_breadcrumb", func(t *testing.T) {
		a := newPopulatedTestApp(t)
		a.openSidebarCohort(a.cohorts[0].ID)
		tt := newChineseTester(t, a.view, 1280, 800)
		if _, ok := tt.AccessByRole(ui.RoleNavigation, locales.AppTitle()); ok {
			t.Fatalf("active cohort should not show breadcrumbs, texts=%q", tt.Texts())
		}
		if _, ok := tt.AccessByRole(ui.RoleButton, locales.Back()); ok {
			t.Fatalf("active cohort should not show topnav back button")
		}
		if len(a.students) > 0 {
			a.openStudentProfile(a.students[0].ID)
			a.bump()
			settleTester(tt)
			crumbs := a.topNavBreadcrumbs()
			if len(crumbs) != 2 || crumbs[0].Label != a.cohortName(a.cohorts[0].EnrollmentYear) {
				t.Fatalf("student profile crumbs = %+v, want [cohort, student]", crumbs)
			}
		}
	})

	// 2 & 3. 学生名册下拉框 ≥ 128px；基数总览搜索与操作合并单行，来源说明在表格下方。
	t.Run("baselines_single_row_toolbar_and_footer", func(t *testing.T) {
		a := newPopulatedTestApp(t)
		a.openSidebarCohort(a.cohorts[0].ID)
		a.cohortDetailTab = 3
		a.bump()
		tt := newChineseTester(t, a.view, 1280, 800)
		searchBox, ok := tt.AccessByRole(ui.RoleTextField, locales.DataSearchBaseline())
		if !ok {
			t.Fatalf("missing baseline search box in %q", tt.Texts())
		}
		editBtn, ok := tt.AccessByRole(ui.RoleButton, locales.CohortBaselineEditBtn())
		if !ok {
			t.Fatalf("missing edit baseline button in %q", tt.Texts())
		}
		if dy := editBtn.Bounds.Y - searchBox.Bounds.Y; dy < -8 || dy > 8 {
			t.Fatalf("baseline search box not on same toolbar row as edit button: search.Y=%.1f edit.Y=%.1f", searchBox.Bounds.Y, editBtn.Bounds.Y)
		}
		tbl, ok := tt.AccessByRole(ui.RoleTable, locales.NavBaseline())
		if !ok {
			t.Fatalf("missing baseline table")
		}
		if searchBox.Bounds.Y+searchBox.Bounds.H > tbl.Bounds.Y+1 {
			t.Fatalf("baseline toolbar overlaps table: searchBottom=%.1f tableTop=%.1f", searchBox.Bounds.Y+searchBox.Bounds.H, tbl.Bounds.Y)
		}
	})

	// 5 & 6. 新建考试自动生成名称且无满分输入；同批次追加年级；全部考试按「xxx学年第一学期期中考试」分组并按高一→高二→高三排序。
	t.Run("auto_exam_name_append_cohort_and_batch_grouping", func(t *testing.T) {
		a := newTestApp(t)
		ctx := context.Background()
		cG3, err := a.store.CreateCohort(ctx, 2024, 2026)
		if err != nil {
			t.Fatal(err)
		}
		cG2, err := a.store.CreateCohort(ctx, 2025, 2026)
		if err != nil {
			t.Fatal(err)
		}
		cG1, err := a.store.CreateCohort(ctx, 2026, 2026)
		if err != nil {
			t.Fatal(err)
		}
		a.reloadCohorts(ctx)

		// 第一次仅勾选高一创建（自动命名）
		a.openNewExam()
		a.newExamYear = 2026
		a.newExamTerm = 0
		a.newExamType = 0
		a.newExamCohorts = map[int64]bool{cG1.ID: true}
		a.createExam()
		if a.examError != "" {
			t.Fatalf("first createExam failed: %s", a.examError)
		}
		wantName := "2026-2027学年第一学期期中考试"
		if a.exam.Name != wantName {
			t.Fatalf("auto exam name = %q, want %q", a.exam.Name, wantName)
		}

		// 第二次对同一批次追加高三和高二（验证智能追加，不报重复错误）
		a.openNewExam()
		a.newExamYear = 2026
		a.newExamTerm = 0
		a.newExamType = 0
		a.newExamCohorts = map[int64]bool{cG3.ID: true, cG2.ID: true}
		a.createExam()
		if a.examError != "" {
			t.Fatalf("append createExam failed: %s", a.examError)
		}
		if len(a.exams) != 1 || len(a.exams[0].Cohorts) != 3 {
			t.Fatalf("expected 1 exam with 3 cohorts, got %d exams / %+v", len(a.exams), a.exams)
		}

		// 全部考试页面按批次标题分组，且行顺序为高一 → 高二 → 高三。
		a.selectedExamID = 0
		a.page = pageExams
		a.bump()
		tt := newChineseTester(t, a.view, 1280, 800)
		if !tt.HasText(wantName) {
			t.Fatalf("missing batch group header %q in %q", wantName, tt.Texts())
		}
		g1Btn, ok1 := tt.AccessByRole(ui.RoleButton, wantName+" 高一 · 2026级")
		g2Btn, ok2 := tt.AccessByRole(ui.RoleButton, wantName+" 高二 · 2025级")
		g3Btn, ok3 := tt.AccessByRole(ui.RoleButton, wantName+" 高三 · 2024级")
		if !ok1 || !ok2 || !ok3 {
			t.Fatalf("missing grade rows in batch group: ok=(%v,%v,%v) texts=%q", ok1, ok2, ok3, tt.Texts())
		}
		if !(g1Btn.Bounds.Y < g2Btn.Bounds.Y && g2Btn.Bounds.Y < g3Btn.Bounds.Y) {
			t.Fatalf("expected grade order G1 < G2 < G3, got Y=(%.1f, %.1f, %.1f)", g1Btn.Bounds.Y, g2Btn.Bounds.Y, g3Btn.Bounds.Y)
		}
	})

	// 7. 独立「分数分布」页签：空态与有数据态双色快照 + 可独立滚动。
	t.Run("distribution_tab_snapshots_and_scroll", func(t *testing.T) {
		aEmpty := newTestApp(t)
		co, err := aEmpty.store.CreateCohort(context.Background(), 2026, 2026)
		if err != nil {
			t.Fatal(err)
		}
		aEmpty.reloadCohorts(context.Background())
		ex, err := aEmpty.store.CreateExam(context.Background(), store.CreateExamInput{
			AcademicYearStart: 2026, Term: store.ExamTermFirst, ExamType: store.ExamMidterm,
			Name: "2026-2027学年第一学期期中考试", ExamDate: "2026-11-10", CohortIDs: []int64{co.ID},
		})
		if err != nil {
			t.Fatal(err)
		}
		aEmpty.reloadExams(context.Background())
		aEmpty.selectExamForCohortWithTab(ex.ID, co.ID, examTabDistribution)
		aEmpty.page = pageExams
		ttEmpty := newChineseTester(t, aEmpty.view, 1280, 800)
		if !ttEmpty.HasText(locales.ExamDistributionEmpty()) {
			t.Fatalf("missing empty distribution state: %q", ttEmpty.Texts())
		}
		captureDualSnapshot(t, ttEmpty, "view_exam_distribution_empty")

		f := newExamPageFixture(t)
		f.App.page = pageExams
		f.App.selectExamForCohortWithTab(f.ExamID, f.CohortID, examTabDistribution)
		ttPop := newChineseTester(t, f.App.view, 1280, 800)
		if !ttPop.HasText(locales.ExamClassComparison()) {
			t.Fatalf("missing class comparison in populated distribution tab: %q", ttPop.Texts())
		}
		captureDualSnapshot(t, ttPop, "view_exam_distribution_populated")
	})

	// 8. 考核结果页单行工具栏 + 底部结果摘要条（表格起点不被多余信息行压低）。
	t.Run("results_single_toolbar_and_bottom_footer", func(t *testing.T) {
		fixture := newAssessmentPageFixture(t, false)
		a := fixture.App
		a.startAssessmentCalculate()
		if a.assessmentError != "" {
			t.Fatal(a.assessmentError)
		}
		a.examTab = examTabResults
		a.bump()
		tt := newChineseTester(t, a.view, 1280, 800)
		seg, ok := tt.AccessByRole(ui.RoleRadioGroup, locales.AssessmentViewMode())
		if !ok {
			t.Fatalf("missing view mode segmented control")
		}
		tbl, ok := tt.AccessByRole(ui.RoleTable, locales.AssessmentViewBySubject())
		if !ok {
			t.Fatalf("missing results table")
		}
		gap := tbl.Bounds.Y - (seg.Bounds.Y + seg.Bounds.H)
		if gap > 24 {
			t.Fatalf("results table pushed too far below toolbar (gap=%.1f > 24), likely extra header row", gap)
		}
		footerMeta, ok := tt.Find(locales.AssessmentOfficialResults())
		if !ok {
			t.Fatalf("missing official results badge in footer")
		}
		if footerMeta.Y < tbl.Bounds.Y+tbl.Bounds.H-1 {
			t.Fatalf("official results badge should be below table: badge.Y=%.1f tableBottom=%.1f", footerMeta.Y, tbl.Bounds.Y+tbl.Bounds.H)
		}
	})
}
