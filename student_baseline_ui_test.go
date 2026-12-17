package main

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/xuri/excelize/v2"

	"tally/internal/importer"
	"tally/internal/store"
	"tally/locales"
)

const studentUIReviewDir = "/Users/sivon/.gemini/antigravity/brain/d53385fb-3a9a-43b0-afe8-e383ae413b3f"

func saveReviewPair(t *testing.T, tt *ui.Tester, baseName string) {
	t.Helper()
	tt.SetDark(false)
	settleTester(tt)
	savePNG(t, filepath.Join(studentUIReviewDir, baseName+"_light.png"), tt.Image())

	tt.SetDark(true)
	settleTester(tt)
	savePNG(t, filepath.Join(studentUIReviewDir, baseName+"_dark.png"), tt.Image())

	tt.SetDark(false)
	settleTester(tt)
}

func writeSyntheticStudentZhongkaoWorkbook(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	wb := excelize.NewFile()
	defer wb.Close()

	const sheet = "学生花名册与中考成绩"
	if err := wb.SetSheetName("Sheet1", sheet); err != nil {
		t.Fatal(err)
	}

	rows := [][]any{
		{"2026级高一学生花名册（含中考成绩）"},
		{"姓名", "行政班", "选科", "外语语种", "状态", "备注", "中考总分", "语文", "数学", "英语", "物理", "化学", "生物", "政治", "历史", "地理"},
		// 1班（班级预设选科设为 物化地，实际主流为 物化生，用来验证不一致预警）
		{"甲一", "1班", "物化生", "", "在读", "", "660", "118", "126", "124", "86", "82", "80", "44", "45", "46"},
		{"甲二", "1班", "物化生", "", "在读", "市外转入", "", "", "", "", "", "", "", "", "", ""},
		{"甲三", "1班", "物化生", "", "在读", "", "640", "112", "120", "118", "80", "76", "74", "42", "43", "44"},
		// 同班重名（非阻断告警，均分别建档）
		{"甲三", "1班", "物化生", "", "在读", "同名确认", "630", "110", "116", "114", "78", "74", "72", "40", "41", "42"},
		// 2班（政史地主班）
		{"乙一", "2班", "政史地", "", "在读", "", "610", "114", "105", "112", "68", "66", "64", "78", "76", "74"},
		{"乙二", "2班", "政史地", "", "在读", "", "600", "110", "102", "110", "66", "64", "62", "74", "72", "70"},
		// 3班（物化地为主，其中 1 名学生选 政史地 构成政治/历史走班）
		{"丙一", "3班", "物化地", "", "在读", "", "650", "116", "124", "120", "84", "78", "70", "46", "48", "76"},
		{"丙二", "3班", "物化地", "", "在读", "", "642", "114", "122", "118", "82", "76", "68", "44", "46", "74"},
		{"丙三", "3班", "政史地", "", "在读", "走班到2班", "620", "112", "110", "114", "70", "68", "66", "80", "78", "76"},
		// 表尾备注区：触发走班合并建议、走班说明、缺考说明
		{"备注说明", "3班政治走班和2班政治合并计算"},
		{"备注说明", "3班走班：政史地1"},
		{"备注说明", "1班：1名学生没有中考成绩"},
	}
	for i, row := range rows {
		cell, err := excelize.CoordinatesToCellName(1, i+1)
		if err != nil {
			t.Fatal(err)
		}
		if err := wb.SetSheetRow(sheet, cell, &row); err != nil {
			t.Fatal(err)
		}
	}

	path := filepath.Join(dir, "students_entry.xlsx")
	if err := wb.SaveAs(path); err != nil {
		t.Fatal(err)
	}
	return path
}

func setupStudentBaselineCohort(t *testing.T) (*app, *store.Cohort, string) {
	t.Helper()
	a := newTestApp(t)
	ctx := context.Background()
	addCohort(t, a, 2026)
	cohort := a.selectedCohort()
	if cohort == nil {
		t.Fatal("expected selected cohort")
	}
	stage := a.selectedStage()
	if stage == nil {
		t.Fatal("expected selected stage")
	}
	phase := stage.GradeLevel
	// 先建 3 个行政班，并通过全校任课表同步写入 ElectiveHint（故意让 1班 hint=物化地 与实导 物化生 偏离以触发告警）
	for _, spec := range []struct {
		name  string
		track string
	}{
		{name: "1班", track: "physics"},
		{name: "2班", track: "history"},
		{name: "3班", track: "physics"},
	} {
		if _, err := a.store.CreateClass(ctx, cohort.ID, phase, spec.name, spec.track, "", nil); err != nil {
			t.Fatalf("create class %s: %v", spec.name, err)
		}
	}
	if _, err := a.store.ApplySchoolRosterImport(ctx, a.systemAcademicYear, store.SchoolRosterImportRequest{
		Data: store.SchoolRosterData{
			Classes: []store.SchoolRosterClass{
				{Grade: phase, ClassName: "1班", ClassType: "平行班", TrackHint: "physics", ElectiveHint: "物化地", SourceRow: 2},
				{Grade: phase, ClassName: "2班", ClassType: "平行班", TrackHint: "history", ElectiveHint: "政史地", SourceRow: 3},
				{Grade: phase, ClassName: "3班", ClassType: "平行班", TrackHint: "physics", ElectiveHint: "物化地", SourceRow: 4},
			},
		},
		Report: store.ImportReport{FileHash: "synthetic-roster-hints", Path: "roster.xlsx", RowCount: 3},
	}); err != nil {
		t.Fatalf("seed class elective hints: %v", err)
	}
	a.reloadCohorts(ctx)
	return a, cohort, phase
}

func TestStudentWizardNoStudentNoRemarksAndUndo(t *testing.T) {
	useChineseUI(t)
	a, cohort, phase := setupStudentBaselineCohort(t)
	xlsxPath := writeSyntheticStudentZhongkaoWorkbook(t)

	tt := newChineseTester(t, a.view, 1280, 800)

	// 1. 从年级详情「学生与基数」入口确认按钮与文案
	a.openSidebarCohort(cohort.ID)
	a.cohortDetailTab = 2
	a.cohortStudentsSubTab = 0
	a.mainToast = ""
	a.bump()
	settleTester(tt)
	if !tt.HasText(locales.ImportStudents()) {
		t.Fatalf("missing student import action %q in %q", locales.ImportStudents(), tt.Texts())
	}

	// 2. 打开学生+中考成绩导入向导，加载无学号工作簿
	a.openDataImport(importer.KindStudents, 0, cohort.ID)
	a.loadWizardFile(a.importWizard, xlsxPath)
	settleTester(tt)
	if a.importWizard.Step != wizardStepSheet {
		t.Fatalf("step = %d, want sheet", a.importWizard.Step)
	}
	if err := tt.Click(locales.Next()); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if a.importWizard.Step != wizardStepMapping {
		t.Fatalf("step = %d, want mapping", a.importWizard.Step)
	}
	// 确认缺少学号不会阻断映射，且“备注”与“<学科>中考成绩”已本地化
	if !tt.HasText(locales.ImportFieldNote()) {
		t.Fatalf("missing localized Note field label %q", locales.ImportFieldNote())
	}
	if !tt.HasText(fmt.Sprintf(locales.ImportFieldEntrySubject(), "语文")) {
		t.Fatalf("missing localized Chinese entry score label")
	}

	// 点击底部固定按钮进入预检
	if err := tt.Click(locales.ImportWizardCheck()); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if a.importWizard.Step != wizardStepValidate {
		t.Fatalf("step = %d, want validate; err=%q issues=%+v", a.importWizard.Step, a.importWizard.Error, a.importWizard.Issues)
	}
	for _, iss := range a.importWizard.Issues {
		if iss.Severity == "blocking" {
			t.Fatalf("unexpected blocking error for no-StudentNo workbook: %+v", iss)
		}
	}
	if len(a.importWizard.WorkbookRemarks.MergeSuggestions) != 1 {
		t.Fatalf("merge suggestions = %+v, want 1", a.importWizard.WorkbookRemarks.MergeSuggestions)
	}
	if !tt.HasText(locales.ImportWizardMergeSuggestionsTitle()) {
		t.Fatalf("missing merge suggestions card %q in %q", locales.ImportWizardMergeSuggestionsTitle(), tt.Texts())
	}
	if !tt.HasText(locales.ImportWizardWalkingNotesTitle()) {
		t.Fatalf("missing walking notes card %q", locales.ImportWizardWalkingNotesTitle())
	}

	// 截图：学生预检与走班合并备注建议卡片（浅色 + 深色）
	saveReviewPair(t, tt, "review_wizard_student_merge")

	// 3. 确认非阻断告警（重名/缺中考分）并执行导入
	a.importWizard.ConfirmedWarnings = true
	a.wizardApply()
	settleTester(tt)
	if a.importWizard.Step != wizardStepResult {
		t.Fatalf("step = %d, want result; err=%q", a.importWizard.Step, a.importWizard.Error)
	}
	if a.importWizard.AppliedMergesCount != 1 {
		t.Fatalf("applied merges = %d, want 1", a.importWizard.AppliedMergesCount)
	}
	if !tt.HasText(locales.ImportWizardViewStudentsAndBaselines()) {
		t.Fatalf("missing result CTA %q", locales.ImportWizardViewStudentsAndBaselines())
	}

	// 验证学生、备注与走班合并规则已写入数据库
	ctx := context.Background()
	students, total, err := a.store.ListStudents(ctx, store.StudentFilter{
		StageID:  a.selectedStage().ID,
		Page:     0,
		PageSize: 50,
	})
	if err != nil {
		t.Fatal(err)
	}
	if total != 9 || len(students) != 9 {
		t.Fatalf("students count = %d/%d, want 9", len(students), total)
	}
	merges, err := a.store.ListCohortWalkingMerges(ctx, cohort.ID, phase)
	if err != nil {
		t.Fatal(err)
	}
	if len(merges) != 1 || merges[0].Subject != "politics" || merges[0].LeadClassName != "2班" || merges[0].MemberClassName != "3班" {
		t.Fatalf("merges = %+v", merges)
	}

	// 4. 点击“查看学生与基数”直接回到年级详情 tab 2
	if err := tt.Click(locales.ImportWizardViewStudentsAndBaselines()); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if a.page != pageCohorts || a.cohortDetailTab != 2 {
		t.Fatalf("after CTA: page=%q tab=%d", a.page, a.cohortDetailTab)
	}

	// 5. 验证 UndoImportRun 可回滚本次学生导入
	runs, err := a.store.ListImportRuns(ctx, a.selectedStage().ID)
	if err != nil {
		t.Fatal(err)
	}
	var studentRunID int64
	for _, r := range runs {
		if r.DataKind == importer.KindStudents {
			studentRunID = r.ID
			break
		}
	}
	if studentRunID == 0 {
		t.Fatalf("missing KindStudents import run in %+v", runs)
	}
	if err := a.store.UndoImportRun(ctx, studentRunID); err != nil {
		t.Fatalf("undo student import: %v", err)
	}
	_, afterUndoTotal, err := a.store.ListStudents(ctx, store.StudentFilter{
		StageID:  a.selectedStage().ID,
		Page:     1,
		PageSize: 50,
	})
	if err != nil {
		t.Fatal(err)
	}
	if afterUndoTotal != 0 {
		t.Fatalf("after undo students = %d, want 0", afterUndoTotal)
	}
}

func TestStudentRosterAndAutoBaselinesSubTabsUI(t *testing.T) {
	useChineseUI(t)
	a, cohort, phase := setupStudentBaselineCohort(t)
	xlsxPath := writeSyntheticStudentZhongkaoWorkbook(t)

	// 直接导入一次作为展示与交互底稿
	a.openDataImport(importer.KindStudents, 0, cohort.ID)
	a.loadWizardFile(a.importWizard, xlsxPath)
	a.wizardValidate()
	if a.importWizard.Preview.Blocking > 0 || a.importWizard.Error != "" {
		t.Fatalf("validate failed: blocking=%d err=%q issues=%+v", a.importWizard.Preview.Blocking, a.importWizard.Error, a.importWizard.Issues)
	}
	a.importWizard.ConfirmedWarnings = true
	a.wizardApply()
	if a.importWizard.Error != "" || a.importWizard.Step != wizardStepResult {
		t.Fatalf("apply student import: step=%d err=%q blocking=%d warnings=%d issues=%+v",
			a.importWizard.Step, a.importWizard.Error, a.importWizard.Preview.Blocking, a.importWizard.Preview.Warnings, a.importWizard.Issues)
	}

	a.openSidebarCohort(cohort.ID)
	a.cohortDetailTab = 2
	a.cohortStudentsSubTab = 0
	a.mainToast = ""

	tt := newChineseTester(t, a.view, 1280, 800)

	// A. Tab 2「学生名册」：无学号时自动隐藏“学号”列，展示备注与“无中考分”徽章，不再嵌套二级基数分段
	for _, txt := range tt.Texts() {
		if txt == locales.ColumnStudentNo() {
			t.Fatalf("student roster should omit empty %q column; texts=%q", locales.ColumnStudentNo(), tt.Texts())
		}
	}
	for _, want := range []string{
		locales.CohortTabStudents(),
		locales.StudentColNote(),
		locales.StudentNoEntryScoreBadge(),
		"市外转入",
		"走班到2班",
	} {
		if !tt.HasText(want) {
			t.Fatalf("roster tab missing %q in %q", want, tt.Texts())
		}
	}
	saveReviewPair(t, tt, "review_cohort_students_roster")

	// 打开新增学生弹窗：验证“姓名”在“学号（选填）”之上
	if err := tt.Click(locales.CohortNewStudent()); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	nameBox, okName := tt.Find(locales.ColumnName())
	snoBox, okSno := tt.Find(locales.StudentNoOptional())
	if !okName || !okSno {
		t.Fatalf("newStudentModal missing fields: name=%v sno=%v", okName, okSno)
	}
	if nameBox.Y >= snoBox.Y {
		t.Fatalf("expected Name (y=%.1f) above optional StudentNo (y=%.1f)", nameBox.Y, snoBox.Y)
	}
	a.newStudentOpen = false
	settleTester(tt)

	// 打开带备注、无学号学生的个人档案页
	var transferID int64
	for _, stu := range a.students {
		if stu.Name == "丙三" {
			transferID = stu.ID
			break
		}
	}
	if transferID == 0 {
		t.Fatal("missing test student 丙三")
	}
	a.openStudentProfile(transferID)
	settleTester(tt)
	if !tt.HasText("走班到2班") || !tt.HasText("丙三") {
		t.Fatalf("student profile missing note/name: %q", tt.Texts())
	}
	if err := tt.Click(locales.Back()); err != nil {
		t.Fatal(err)
	}
	a.cohortDetailTab = 3
	a.bump()
	settleTester(tt)

	// B. 年级详情 → 「基数总览」：满高行政班矩阵表（无 raw total）、工具栏「基数提醒」弹窗入口与「独立走班」分段切换
	for _, txt := range tt.Texts() {
		if txt == "total" || txt == "Total" {
			t.Fatalf("baselines view must not display raw %q in %q", txt, tt.Texts())
		}
	}
	alertsBtnLbl := fmt.Sprintf(locales.CohortBaselineAlertsTitle(), "2")
	walkingSegLbl := fmt.Sprintf(locales.CohortBaselineScopeWalking(), "2")
	for _, want := range []string{
		locales.CohortClassViewBaselines(),
		locales.CohortClassEntryTotalLabel(),
		fmt.Sprintf(locales.CohortBaselineAutoSourceCaption(), "8"),
		locales.CohortBaselineScopeClasses(),
		walkingSegLbl,
		alertsBtnLbl,
		locales.BaselineStatusAuto(),
		fmt.Sprintf(locales.BaselineStatusMergedFrom(), "3班"),
	} {
		if !tt.HasText(want) {
			t.Fatalf("baselines view missing %q in %q", want, tt.Texts())
		}
	}
	// 警告提示已收敛进弹窗，主视图不再平铺选科偏离长文本
	if tt.HasText("预设选科（物化地）与实际学生主流选科（物化生）不一致") {
		t.Fatalf("elective mismatch warning should not render inline on main baseline view")
	}
	if a.cohortBaselineSummary.ValidStudents == 0 || len(a.baselines) == 0 {
		t.Fatal("expected computed baseline summary")
	}
	for _, b := range a.baselines {
		if b.Subject == "total" {
			t.Fatalf("ListBaselines should not return total as a subject row: %+v", b)
		}
	}
	captureDualSnapshot(t, tt, "cohort_students_baselines")
	saveReviewPair(t, tt, "review_cohort_class_baselines")

	// B1. 点击「基数提醒（2）」打开弹窗，核验预设选科偏离提示与缺中考分学生名单并生成双色快照
	if err := tt.Click(alertsBtnLbl); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if !a.cohortBaselineAlertsOpen {
		t.Fatal("baseline alerts modal did not open")
	}
	for _, want := range []string{
		"预设选科（物化地）与实际学生主流选科（物化生）不一致",
		"甲二",
		"市外转入",
	} {
		if !tt.HasText(want) {
			t.Fatalf("alerts modal missing %q in %q", want, tt.Texts())
		}
	}
	captureDualSnapshot(t, tt, "modal_cohort_baseline_alerts")
	a.cohortBaselineAlertsOpen = false
	a.bump()
	settleTester(tt)

	// B2. 打开 1班 班级详情抽屉：验证「入口总分」概要与「任课与入口基数」集成展示
	a.openCohortClassDrawer(a.classes[0].ID)
	settleTester(tt)
	for _, want := range []string{
		locales.CohortClassTeachersAndBaselines(),
		locales.CohortClassBaselineEditAction(),
	} {
		if !tt.HasText(want) {
			t.Fatalf("class detail drawer missing %q in %q", want, tt.Texts())
		}
	}
	a.cohortDangerState().classDrawerOpen = false
	a.bump()
	settleTester(tt)

	// C. 切换至「独立走班（2）」分段：验证自动识别独立走班展示，并测试删除与重新添加历史合并基数规则
	if err := tt.Click(walkingSegLbl); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	for _, want := range []string{
		locales.CohortBaselineWalkingAutoTitle(),
		locales.CohortBaselineWalkingStandaloneBadge(),
		locales.CohortBaselineWalkingLegacyMergeTitle(),
		locales.CohortWalkingMergeAddBtn(),
	} {
		if !tt.HasText(want) {
			t.Fatalf("walking baselines view missing %q in %q", want, tt.Texts())
		}
	}
	captureDualSnapshot(t, tt, "cohort_baselines_walking")

	merges, err := a.store.ListCohortWalkingMerges(context.Background(), cohort.ID, phase)
	if err != nil || len(merges) != 1 {
		t.Fatalf("merges = %+v, err=%v", merges, err)
	}
	a.deleteCohortWalkingMerge(merges[0].ID)
	a.bump()
	settleTester(tt)
	if !tt.HasText(locales.CohortWalkingMergeDeletedToast()) {
		t.Fatalf("missing deleted toast in %q", tt.Texts())
	}

	if err := tt.Click(locales.CohortWalkingMergeAddBtn()); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if !a.walkingMergeOpen || !tt.HasText(locales.CohortWalkingMergeModalTitle()) {
		t.Fatal("walking merge modal did not open")
	}
	a.walkingMergeSubject = "政治"
	a.walkingMergeLeadChoice = "2班"
	a.walkingMergeMemberChoice = "3班"
	a.walkingMergeNote = "测试合并政治走班"
	if err := tt.Click(locales.Save()); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if a.walkingMergeOpen {
		t.Fatalf("walking merge modal stayed open with error=%q", a.walkingMergeError)
	}
	if !tt.HasText(fmt.Sprintf(locales.CohortWalkingMergeRuleLabel(), "3班", "2班")) {
		t.Fatalf("re-added walking merge missing in %q", tt.Texts())
	}

	// 切回「各班基数」再继续手工覆盖基数验证
	if err := tt.Click(locales.CohortBaselineScopeClasses()); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)

	// D. 手工覆盖某条基数 -> 验证「已覆盖」状态 + 单行「恢复」 + 「恢复自动计算」全部清空
	a.openBaselineEditModal()
	a.baselineEditScope = "class"
	a.baselineEditClassChoice = "1班"
	a.baselineEditSubjectChoice = "语文"
	a.baselineEditAverage = 119.5
	a.baselineEditRatio = 1.12
	a.bump()
	settleTester(tt)
	if err := tt.Click(locales.Save()); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if !tt.HasText(locales.BaselineStatusOverridden()) || !tt.HasText(locales.CohortBaselineClearOverridesBtn()) {
		t.Fatalf("missing overridden status or clear button in %q", tt.Texts())
	}

	var class1Chinese store.BaselineRow
	for _, r := range a.baselines {
		if r.ClassName == "1班" && r.Subject == "chinese" {
			class1Chinese = r
			break
		}
	}
	if !class1Chinese.IsOverridden {
		t.Fatalf("expected 1班 chinese baseline to be overridden: %+v", class1Chinese)
	}
	a.deleteBaselineOverride(class1Chinese)
	settleTester(tt)
	if tt.HasText(locales.CohortBaselineClearOverridesBtn()) {
		t.Fatalf("expected clear-overrides button hidden when no overrides remain")
	}

	// 再次手工覆盖并使用「恢复自动计算」确认弹窗全部恢复
	if err := a.store.UpsertBaselineOverride(context.Background(), cohort.ID, phase, "class", class1Chinese.ClassID, "chinese", 121.0, nil); err != nil {
		t.Fatal(err)
	}
	a.reloadCohorts(context.Background())
	a.bump()
	settleTester(tt)
	if err := tt.Click(locales.CohortBaselineClearOverridesBtn()); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if !a.cohortBaselineClearConfirmOpen || !tt.HasText(locales.CohortBaselineClearConfirmTitle()) {
		t.Fatal("clear overrides confirmation modal did not open")
	}
	var confirmClear *ui.AccessInfo
	for _, info := range tt.AccessAll() {
		if info.Role == ui.RoleButton && info.Name == locales.CohortBaselineClearOverridesBtn() && !info.Offscreen {
			cp := info
			confirmClear = &cp
		}
	}
	if confirmClear == nil {
		t.Fatalf("missing confirm button %q", locales.CohortBaselineClearOverridesBtn())
	}
	tt.ClickAt(ui.Point{X: confirmClear.Bounds.X + confirmClear.Bounds.W/2, Y: confirmClear.Bounds.Y + confirmClear.Bounds.H/2})
	settleTester(tt)
	if !tt.HasText(locales.CohortBaselineClearedToast()) {
		t.Fatalf("missing cleared toast in %q", tt.Texts())
	}
}

func TestKindBaselinesOverrideImportStillWorks(t *testing.T) {
	useChineseUI(t)
	a, cohort, _ := setupStudentBaselineCohort(t)

	// 先导入学生自动算出基数
	a.openDataImport(importer.KindStudents, 0, cohort.ID)
	a.loadWizardFile(a.importWizard, writeSyntheticStudentZhongkaoWorkbook(t))
	a.wizardValidate()
	a.importWizard.ConfirmedWarnings = true
	a.wizardApply()
	if a.importWizard.Error != "" || a.importWizard.Step != wizardStepResult {
		t.Fatalf("apply student import: step=%d err=%q", a.importWizard.Step, a.importWizard.Error)
	}

	// 再通过「现成基数表（覆盖）」覆盖 1班 语文、数学基数
	dir := t.TempDir()
	wb := excelize.NewFile()
	defer wb.Close()
	if err := wb.SetSheetName("Sheet1", "入口基数"); err != nil {
		t.Fatal(err)
	}
	rows := [][]any{
		{"行政班", "语文", "数学", "语文比值", "数学比值"},
		{"1班", "125.5", "131.0", "1.18", "1.22"},
	}
	for i, row := range rows {
		cell, _ := excelize.CoordinatesToCellName(1, i+1)
		if err := wb.SetSheetRow("入口基数", cell, &row); err != nil {
			t.Fatal(err)
		}
	}
	overridePath := filepath.Join(dir, "baseline_override.xlsx")
	if err := wb.SaveAs(overridePath); err != nil {
		t.Fatal(err)
	}

	a.openDataImport(importer.KindBaselines, 0, cohort.ID)
	a.loadWizardFile(a.importWizard, overridePath)
	a.wizardValidate()
	for _, iss := range a.importWizard.Issues {
		if iss.Severity == "blocking" {
			t.Fatalf("override baseline errors: %+v", iss)
		}
	}
	a.wizardApply()
	if a.importWizard.Error != "" || a.importWizard.Step != wizardStepResult {
		t.Fatalf("apply override baseline: step=%d err=%q", a.importWizard.Step, a.importWizard.Error)
	}

	baselines, err := a.store.ListBaselines(context.Background(), a.selectedStage().ID, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, b := range baselines {
		if b.ClassName == "1班" && b.Subject == "chinese" {
			found = true
			if !b.IsOverridden || b.Average != 125.5 {
				t.Fatalf("expected overridden chinese baseline 125.5, got %+v", b)
			}
		}
	}
	if !found {
		t.Fatal("missing 1班 chinese baseline after override import")
	}
}

func TestBaselineAlertsModalAndWalkingScrollRegression(t *testing.T) {
	useChineseUI(t)
	a := newTestApp(t)
	ctx := context.Background()

	cohort, err := a.store.CreateCohort(ctx, 2025, 2025)
	if err != nil {
		t.Fatal(err)
	}
	// 创建 6 个行政班：前 5 个主选科物化生并各带政史地走班（共产生 18 个独立走班），第 6 个预设物化地但主流为物化生（触发选科偏离警告）。
	var rosterClasses []store.SchoolRosterClass
	var stuRows []store.ImportStudent
	rowNo := 2
	for cIdx := 1; cIdx <= 6; cIdx++ {
		clsName := fmt.Sprintf("54%d", cIdx)
		hint := "物化生"
		if cIdx == 6 {
			hint = "物化地"
		}
		if _, err := a.store.CreateClass(ctx, cohort.ID, store.PhaseG1, clsName, "physics", "", nil); err != nil {
			t.Fatal(err)
		}
		rosterClasses = append(rosterClasses, store.SchoolRosterClass{
			Grade: store.PhaseG1, ClassName: clsName, ClassType: "平行", TrackHint: "physics", ElectiveHint: hint, SourceRow: cIdx + 1,
		})
		// 主流物化生学生（含缺中考分学生）
		for j := 1; j <= 4; j++ {
			scores := map[string]float64{"chinese": 100, "math": 110, "english": 105, "physics": 80, "chemistry": 82, "biology": 84}
			var tot *float64
			v := 650.0
			tot = &v
			if j == 1 {
				scores = nil
				tot = nil
			}
			stuRows = append(stuRows, store.ImportStudent{
				Name:       fmt.Sprintf("%s主%d", clsName, j),
				ClassName:  clsName,
				Track:      "physics",
				Elective:   "物化生",
				TotalScore: tot,
				Scores:     scores,
				SourceRow:  rowNo,
			})
			rowNo++
		}
		// 政史地走班学生（每班产生历史/地理/政治 3 个独立走班）
		for j := 1; j <= 2; j++ {
			v := 620.0
			stuRows = append(stuRows, store.ImportStudent{
				Name:       fmt.Sprintf("%s走%d", clsName, j),
				ClassName:  clsName,
				Track:      "history",
				Elective:   "政史地",
				TotalScore: &v,
				Scores:     map[string]float64{"chinese": 98, "math": 95, "english": 100, "history": 76, "geography": 78, "politics": 74},
				SourceRow:  rowNo,
			})
			rowNo++
		}
	}
	if _, err := a.store.ApplySchoolRosterImport(ctx, 2025, store.SchoolRosterImportRequest{
		Data:   store.SchoolRosterData{Classes: rosterClasses},
		Report: store.ImportReport{FileHash: "walking-scroll-roster-hints", Path: "roster.xlsx", RowCount: len(rosterClasses)},
	}); err != nil {
		t.Fatal(err)
	}
	stageID := store.EncodeStageID(cohort.ID, store.PhaseG1)
	if _, err := a.store.ApplyStageImport(ctx, cohort.ID, stageID, store.StageImportRequest{
		Kind:   "students",
		Data:   store.ImportData{Students: stuRows},
		Report: store.ImportReport{Path: "walking_scroll_regression.xlsx", FileHash: "walking-scroll-reg-hash"},
	}); err != nil {
		t.Fatal(err)
	}

	a.reloadCohorts(ctx)
	a.openSidebarCohort(cohort.ID)
	a.cohortDetailTab = 3
	a.mainToast = ""

	tt := newChineseTester(t, a.view, 1280, 800)

	// 1. 主界面顶部不应平铺长段警告提示（应收纳进「基数提醒」弹窗）
	if tt.HasText("预设选科（物化地）与实际学生主流选科（物化生）不一致") {
		t.Fatalf("elective mismatch warning should be inside modal, not inline on baseline tab")
	}
	// 2. 不应出现诱导手动并入其他班的「一键归属」/「一键应用全部建议」按钮
	if tt.HasText(locales.CohortWalkingMatchApply()) {
		t.Fatalf("independent walking classes should not show misleading merge button %q", locales.CohortWalkingMatchApply())
	}
	// 3. 应提供「基数提醒」弹窗入口，点击后可查看全部警告与缺中考分名单
	alertBtnLabel := fmt.Sprintf(locales.CohortBaselineAlertsTitle(), "7")
	if !tt.HasText(alertBtnLabel) {
		t.Fatalf("missing alerts modal trigger %q in %q", alertBtnLabel, tt.Texts())
	}
	if err := tt.Click(alertBtnLabel); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if !tt.HasText("预设选科（物化地）与实际学生主流选科（物化生）不一致") || !tt.HasText("541主1") {
		t.Fatalf("alerts modal missing expected warning details: %q", tt.Texts())
	}
	a.cohortBaselineAlertsOpen = false
	a.bump()
	settleTester(tt)

	// 4. 切换至「独立走班（18）」分段，验证自动识别的 18 个独立走班展示、无诱导合并按钮，且可流畅纵向滚动到底部
	walkingTabLabel := fmt.Sprintf(locales.CohortBaselineScopeWalking(), "18")
	if err := tt.Click(walkingTabLabel); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if !tt.HasText("541走班历史") || !tt.HasText(locales.CohortBaselineWalkingStandaloneBadge()) {
		t.Fatalf("walking scope missing auto-detected walking class or standalone badge: %q", tt.Texts())
	}
	if tt.HasText(locales.CohortWalkingMatchApply()) {
		t.Fatalf("walking scope should not render merge apply button %q", locales.CohortWalkingMatchApply())
	}
	scrollPos := a.scrollState("cohort-tab-baselines-walking")
	if scrollPos.Y() != 0 {
		t.Fatalf("initial walking scroll Y = %v, want 0", scrollPos.Y())
	}
	// 在内容区执行多次向下滚动，验证滚动位置真实推进且视图稳定收敛
	for i := 0; i < 6; i++ {
		tt.Scroll(ui.Point{X: 700, Y: 520}, 0, 240)
		settleTester(tt)
	}
	if scrollPos.Y() <= 0 {
		t.Fatalf("expected walking view to scroll vertically, got Y=%v", scrollPos.Y())
	}
	if tt.Animating() || tt.FrameRequested() {
		t.Fatalf("expected settled frame after scrolling, animating=%v frameReq=%v", tt.Animating(), tt.FrameRequested())
	}

	// 5. 最小窗口尺寸（1024×640）下同样无残留动画且可正常滚动
	ttMin := newChineseTester(t, a.view, 1024, 640)
	if ttMin.Animating() || ttMin.FrameRequested() {
		t.Fatalf("1024x640 view did not settle")
	}
	if !ttMin.HasText(walkingTabLabel) || !ttMin.HasText(alertBtnLabel) {
		t.Fatalf("1024x640 missing toolbar controls: %q", ttMin.Texts())
	}
}
