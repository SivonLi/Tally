package main

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
	"github.com/xuri/excelize/v2"

	"tally/internal/importer"
	"tally/internal/pipeline"
	"tally/internal/store"
	"tally/locales"
)

func TestModalBumpDoesNotReplayAnimation(t *testing.T) {
	useChineseUI(t)
	a := newChinesePopulatedTestApp(t)
	a.page = pageExams

	tt := ui.NewTester(a.view, 1280, 800)
	tt.SetLocale("zh-Hans")
	settleTester(tt)

	a.openNewExam()
	a.bump()
	tt.Frame()
	if !tt.Animating() {
		t.Fatal("expected initial open of newExamModal to animate")
	}
	drainAnimationFrames(t, tt, 60)

	// 在弹窗已打开且静止状态下修改表单项并触发 a.bump()，不应重播弹窗入场/退场动画。
	a.newExamType = 1
	a.bump()
	tt.Frame()
	if tt.Animating() {
		t.Fatal("bump while newExamModal is open should not replay DialogBase enter/exit animation")
	}
	if !tt.HasText(a.newExamAutoName()) {
		t.Fatalf("expected updated auto exam name %q inside open modal, texts=%q", a.newExamAutoName(), tt.Texts())
	}
}

func TestWizardContinueKindSyncsTitleAndResetsFile(t *testing.T) {
	useChineseUI(t)
	a := newChinesePopulatedTestApp(t)

	// 构建仅包含成绩表的临时工作簿（无分数线表）。
	dir := t.TempDir()
	path := filepath.Join(dir, "scores_only.xlsx")
	f := excelize.NewFile()
	defer f.Close()
	rows := [][]any{
		{"学号", "姓名", "班级", "语文", "数学"},
		{"2024001", "张三", "522", 110, 120},
	}
	for i, row := range rows {
		cell, _ := excelize.CoordinatesToCellName(1, i+1)
		_ = f.SetSheetRow("Sheet1", cell, &row)
	}
	if err := f.SaveAs(path); err != nil {
		t.Fatal(err)
	}
	wb, err := importer.InspectWorkbook(path, importer.Options{})
	if err != nil {
		t.Fatal(err)
	}

	a.openExamForCohort(a.exams[0].ID, 0)
	a.openDataImport(importer.KindScores, a.exam.ID, a.examCohort.CohortID)
	a.importWizard.Workbook = wb
	a.importWizard.FilePath = path
	a.importWizard.FileName = "scores_only.xlsx"
	a.importWizard.Step = wizardStepResult

	a.wizardContinueKind(importer.KindCutoffs)

	st := a.importCenterState()
	if st.modalKind != importer.KindCutoffs {
		t.Fatalf("modalKind = %q, want %q", st.modalKind, importer.KindCutoffs)
	}
	if !strings.Contains(a.importModalTitle(), importKindName(importer.KindCutoffs)) {
		t.Fatalf("importModalTitle() = %q, want to contain %q", a.importModalTitle(), importKindName(importer.KindCutoffs))
	}
	if a.importWizard.Step != wizardStepFile {
		t.Fatalf("wizard.Step = %d, want wizardStepFile (%d)", a.importWizard.Step, wizardStepFile)
	}
	if a.importWizard.Workbook != nil || a.importWizard.FileName != "" {
		t.Fatalf("expected old workbook cleared on unmatched next kind, got wb=%v file=%q", a.importWizard.Workbook != nil, a.importWizard.FileName)
	}
}

func TestWizardApplyWorkbookUnrecognizedShowsNotice(t *testing.T) {
	useChineseUI(t)
	a := newChinesePopulatedTestApp(t)
	a.openImportWizard(importer.KindScores)

	// 1. 无任何可读工作表时留在选文件页并报错。
	emptyWB := &importer.Workbook{Format: "xlsx"}
	a.applyWizardWorkbook(a.importWizard, "/tmp/empty.xlsx", emptyWB, nil)
	if a.importWizard.Step != wizardStepFile {
		t.Fatalf("empty workbook step = %d, want wizardStepFile", a.importWizard.Step)
	}
	if a.importWizard.Error != locales.ImportWizardEmptyWorkbook() {
		t.Fatalf("empty workbook error = %q, want %q", a.importWizard.Error, locales.ImportWizardEmptyWorkbook())
	}

	// 2. 包含无法匹配当前导入类型的工作表时，给出明确提示而非静默空下拉。
	dir := t.TempDir()
	path := filepath.Join(dir, "cutoffs_not_scores.xlsx")
	f := excelize.NewFile()
	defer f.Close()
	rows := [][]any{
		{"科目", "本科线", "特控线"},
		{"语文", 95, 110},
	}
	for i, row := range rows {
		cell, _ := excelize.CoordinatesToCellName(1, i+1)
		_ = f.SetSheetRow("Sheet1", cell, &row)
	}
	if err := f.SaveAs(path); err != nil {
		t.Fatal(err)
	}
	wb, err := importer.InspectWorkbook(path, importer.Options{})
	if err != nil {
		t.Fatal(err)
	}
	a.applyWizardWorkbook(a.importWizard, path, wb, nil)
	if a.importWizard.Sheet != "" {
		t.Fatalf("expected Sheet == empty for mismatched workbook, got %q", a.importWizard.Sheet)
	}
	if a.importWizard.Error == "" {
		t.Fatal("expected non-empty error notice when BestSheet returns empty")
	}
}

func TestImportIssueLocalizationAndScoreTotalLabel(t *testing.T) {
	useChineseUI(t)
	a := newChinesePopulatedTestApp(t)

	// teacher_cross_grade 不再透出原始键名。
	cgText := a.importIssueText(store.ImportIssue{
		Severity: "warning",
		Code:     "teacher_cross_grade",
		Args:     []string{"暴海霞", "2024级高三"},
	})
	if strings.Contains(cgText, "teacher_cross_grade") || !strings.Contains(cgText, "暴海霞") {
		t.Fatalf("unexpected teacher_cross_grade text: %q", cgText)
	}

	// no_rows_grade_mismatch 提示目标年级与表内实际年级。
	gmText := a.importIssueText(store.ImportIssue{
		Severity: "blocking",
		Code:     "no_rows_grade_mismatch",
		Args:     []string{store.PhaseG3, store.PhaseG1 + "," + store.PhaseG2},
	})
	if strings.Contains(gmText, "no_rows_grade_mismatch") || !strings.Contains(gmText, a.stageName(store.PhaseG3)) {
		t.Fatalf("unexpected no_rows_grade_mismatch text: %q", gmText)
	}

	// 空列名位置不出现尾随逗号。
	locEmpty := a.formatImportIssueLocation(53, "")
	if strings.HasSuffix(locEmpty, "，") || strings.HasSuffix(locEmpty, ",") {
		t.Fatalf("empty column location should not end with comma: %q", locEmpty)
	}

	// 考试成绩导入中 FieldTotalScore 显示为「总分」，而非「入口总分」。
	a.importWizard = &importWizardState{Kind: importer.KindScores}
	if got := a.importFieldLabel(importer.FieldTotalScore); got != locales.ColumnTotal() {
		t.Fatalf("scores FieldTotalScore label = %q, want %q", got, locales.ColumnTotal())
	}
	a.importWizard = &importWizardState{Kind: importer.KindStudents}
	if got := a.importFieldLabel(importer.FieldTotalScore); got != locales.ImportFieldTotalScore() {
		t.Fatalf("students FieldTotalScore label = %q, want %q", got, locales.ImportFieldTotalScore())
	}

	// pipeline.ValidationError 在中英文下均正确本地化学科名。
	valErr := &pipeline.ValidationError{
		Issues: []pipeline.Issue{{Kind: "missing_grade_baseline", Subject: "geography", Message: "学科 地理 缺少年级基数均分"}},
	}
	locTester := ui.NewTester(func() {}, 100, 100)
	locTester.SetLocale("zh-Hans")
	zhMsg := a.localizePipelineValidationError(valErr)
	if strings.Contains(zhMsg, "geography") || !strings.Contains(zhMsg, "地理") {
		t.Fatalf("zh validation message = %q", zhMsg)
	}

	locTester.SetLocale("en")
	i18n.SetLocaleFunc(func() string { return "en" })
	enMsg := a.localizePipelineValidationError(valErr)
	if !strings.HasPrefix(enMsg, "Pre-calculation check failed:") || strings.Contains(enMsg, "geography") || strings.Contains(enMsg, "缺少年级基数均分") {
		t.Fatalf("en validation message = %q", enMsg)
	}
	a.subjects = nil
	if fallbackEn := a.localizePipelineValidationError(valErr); !strings.Contains(fallbackEn, "Geography") {
		t.Fatalf("en fallback validation message = %q, want Geography", fallbackEn)
	}
}

func TestExamOpsTargetSummaryIntersectsClassesAndClearsMessageOnBack(t *testing.T) {
	useChineseUI(t)
	a := newChinesePopulatedTestApp(t)
	a.openExamForCohort(a.exams[0].ID, 0)
	a.examTab = examTabOps

	// 注入一条不属于当前 examClasses 的脏目标记录，验证界面计数不超出分母。
	a.examTargets = append(a.examTargets, store.AssessmentClassTarget{ClassID: 999999, TierKey: "undergraduate", Target: 10})
	a.examMessage = "已从上一次考试复制 2 条目标"

	tt := ui.NewTester(a.view, 1280, 800)
	tt.SetLocale("zh-Hans")
	settleTester(tt)

	overText := "999999"
	if tt.HasText(overText) {
		t.Fatalf("unexpected foreign class in exam ops summary: %q", tt.Texts())
	}

	// 点击侧栏「全部考试」返回列表后，旧 examMessage 不应残留。
	if err := tt.Click(locales.SidebarExamsAll()); err != nil {
		t.Fatalf("click SidebarExamsAll: %v", err)
	}
	settleTester(tt)
	if a.examMessage != "" {
		t.Fatalf("expected examMessage cleared on navigating to all exams, got %q", a.examMessage)
	}
}

func TestAnalysisComparisonDisambiguatesLabelsAndShowsCohortBadge(t *testing.T) {
	useChineseUI(t)
	a := newChinesePopulatedTestApp(t)
	a.page = pageAnalysis
	a.analysisTabIndex = 4 // 考核对比
	a.assessments = []store.AssessmentOverview{
		{AssessmentID: 1, AcademicYearStart: 2025, Term: store.ExamTermFirst, ExamType: "midterm", CohortName: "2024级", ExamName: "2025-2026学年第一学期期中考试"},
		{AssessmentID: 2, AcademicYearStart: 2026, Term: store.ExamTermFirst, ExamType: "midterm", CohortName: "2024级", ExamName: "2026-2027学年第一学期期中考试"},
	}
	a.analysisComparisonAssessmentIDs = map[int64]bool{1: true, 2: true}
	a.analysisComparisonResult = store.AssessmentComparisonResult{
		Items: []store.AssessmentComparisonItem{
			{AssessmentID: 1, ExamName: "2025-2026学年第一学期期中考试", ExamDate: "2025-11-10", AcademicYear: "2025-2026", Semester: store.ExamTermFirst, CohortEntryYear: 2024, ParticipantCount: 500, GroupCount: 20},
			{AssessmentID: 2, ExamName: "2026-2027学年第一学期期中考试", ExamDate: "2026-11-10", AcademicYear: "2026-2027", Semester: store.ExamTermFirst, CohortEntryYear: 2025, ParticipantCount: 480, GroupCount: 18},
		},
	}

	tt := ui.NewTester(a.view, 1280, 800)
	tt.SetLocale("zh-Hans")
	settleTester(tt)

	if !tt.HasText("2025-2026") || !tt.HasText("2026-2027") {
		t.Fatalf("expected disambiguated academic years in comparison checkboxes, texts=%q", tt.Texts())
	}
	if !tt.HasText(a.cohortName(2024)) || !tt.HasText(a.cohortName(2025)) {
		t.Fatalf("expected cohort badges on comparison cards, texts=%q", tt.Texts())
	}
}

func TestSettingsSyncButtonsVisibleAboveFold(t *testing.T) {
	useChineseUI(t)
	a := newChinesePopulatedTestApp(t)
	a.settingsPageID = "sync"
	a.syncLoaded = true
	a.syncSettings.EncryptEnabled = true

	tt := ui.NewTester(a.settingsView, 800, 680)
	tt.SetLocale("zh-Hans")
	settleTester(tt)

	for _, label := range []string{locales.SettingsSaveSync(), locales.SettingsTestConnection()} {
		box, ok := tt.Find(label)
		if !ok {
			t.Fatalf("button %q not found in settings sync view", label)
		}
		if box.Y+box.H > 680 {
			t.Fatalf("button %q clipped below 680px viewport: box=%+v", label, box)
		}
	}
}
