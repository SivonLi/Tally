package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"tally/internal/importer"
	"tally/internal/store"
	"tally/locales"
)

func writeSyntheticSchoolRosterCSV(t *testing.T) string {
	t.Helper()
	// 全部采用脱敏合成姓名与班级，覆盖多年级向下填充、班型/选科/走班、学科首字母后缀别名、
	// 1 字疑似错字、非考核学科（体育）班主任与跨年级兼任教师、未识别忽略列。
	csvContent := strings.Join([]string{
		"年级,类型,选科,班级,班主任,语文,数学,英语,物理,化学,历史,体育,备注列",
		"高一,实验班,物化生,501班,林明,林明,赵恒,周青y,周青w,陈远,,唐宁,正常",
		",,物化地走班,502班,陈园,林明,赵恒,周青y,周青w,陈远,,唐宁,走班",
		"高二,特长班,历政地,401班,唐宁,高帆,,, , ,许哲,唐宁,特长",
		"高三,重点班,物化生,301班,赵恒,高帆,赵恒,周青y,周青w,陈远,,唐宁,冲刺",
	}, "\n")
	path := filepath.Join(t.TempDir(), "school_roster_demo.csv")
	if err := os.WriteFile(path, []byte(csvContent), 0o600); err != nil {
		t.Fatalf("write synthetic csv: %v", err)
	}
	return path
}

func TestSchoolRosterImportCenterZeroCohortsFullFlow(t *testing.T) {
	useChineseUI(t)
	a := newTestApp(t)
	a.academicYearStart = 2025
	a.page = pageImports
	a.importCenterTab = 0

	tt := newChineseTester(t, a.view, 1280, 800)

	// 1. 0 年级状态下进入「数据导入」不再被硬锁定，默认处于「全校基础表」并展示拖拽区。
	if !tt.HasText(locales.ImportCenterScopeSchool()) ||
		!tt.HasText(locales.ImportCenterScopeStage()) ||
		!tt.HasText(locales.ImportCenterScopeExam()) {
		t.Fatalf("expected 3 import scopes in %q", tt.Texts())
	}
	if !tt.HasText(locales.ImportCenterDropTitle()) {
		t.Fatalf("expected file drop zone accessible with 0 cohorts in %q", tt.Texts())
	}
	if !tt.HasText(locales.ImportKindSchoolRoster()) {
		t.Fatalf("expected school roster kind item in %q", tt.Texts())
	}

	// 2. 加载脱敏 3 年级 CSV 任课矩阵，自动识别为 KindSchoolRoster。
	csvPath := writeSyntheticSchoolRosterCSV(t)
	a.loadImportCenterWorkbook(csvPath)
	settleTester(tt)
	if len(a.importCenterSheets) != 1 || a.importCenterSheets[0].Kind != importer.KindSchoolRoster || !a.importCenterSheets[0].Recommended {
		t.Fatalf("unexpected sheet classification: %+v", a.importCenterSheets)
	}

	// 3. 点击进入向导 -> 校验步骤，检查结构化预检面板。
	sheetName := a.importCenterSheets[0].Sheet
	if err := tt.Click(locales.ImportCenterGoImport() + " " + sheetName); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if a.importWizard == nil || a.importWizard.Kind != importer.KindSchoolRoster || a.importWizard.Step != wizardStepMapping {
		t.Fatalf("unexpected wizard state: %+v", a.importWizard)
	}
	if !a.importWizard.CreateMissingCohorts {
		t.Fatal("expected CreateMissingCohorts defaulted to true")
	}

	if err := tt.Click(locales.ImportWizardCheck()); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if a.importWizard.Step != wizardStepValidate || a.importWizard.SchoolRosterPreview == nil {
		t.Fatalf("wizard did not reach validate step with preview: %+v", a.importWizard)
	}
	rp := a.importWizard.SchoolRosterPreview
	if len(rp.Grades) != 3 || rp.TotalClasses != 4 || rp.TotalHeadTeachers != 4 {
		t.Fatalf("unexpected preview totals: %+v", rp)
	}
	if len(rp.AliasNotes) < 2 {
		t.Fatalf("expected alias notes for 周青y/周青w, got %+v", rp.AliasNotes)
	}
	if len(rp.TypoCandidates) != 1 {
		t.Fatalf("expected 1 typo candidate (陈园 vs 陈远), got %+v", rp.TypoCandidates)
	}
	if len(rp.IgnoredColumns) != 1 || rp.IgnoredColumns[0] != "备注列" {
		t.Fatalf("expected ignored column 备注列, got %+v", rp.IgnoredColumns)
	}
	if !tt.HasText(locales.SchoolRosterPreviewTitle()) ||
		!tt.HasText(locales.SchoolRosterCreateMissingCohorts()) ||
		!tt.HasText(locales.SchoolRosterAliasesTitle()) ||
		!tt.HasText(locales.SchoolRosterTypoTitle()) ||
		!tt.HasText("备注列") {
		t.Fatalf("missing structured preview sections in %q", tt.Texts())
	}

	// 4. 取消勾选「同步创建缺失的在读年级」后应产生阻断问题，重新勾选后恢复可通过。
	if err := tt.Click(locales.SchoolRosterCreateMissingCohorts()); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if a.importWizard.CreateMissingCohorts || a.importWizard.Preview.Blocking == 0 {
		t.Fatalf("expected blocking when CreateMissingCohorts=false, got create=%v blocking=%d",
			a.importWizard.CreateMissingCohorts, a.importWizard.Preview.Blocking)
	}
	if err := tt.Click(locales.SchoolRosterCreateMissingCohorts()); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if !a.importWizard.CreateMissingCohorts || a.importWizard.Preview.Blocking != 0 {
		t.Fatalf("expected blocking cleared when CreateMissingCohorts=true, got create=%v blocking=%d",
			a.importWizard.CreateMissingCohorts, a.importWizard.Preview.Blocking)
	}

	// 5. 确认 1 字错字按任课教师合并，重新校验后去重教师人数减少 1。
	beforeTeachers := a.importWizard.SchoolRosterPreview.DistinctTeachers
	candKey := a.importWizard.SchoolRosterPreview.TypoCandidates[0].Key
	a.importWizard.TypoMergeDecisions[candKey] = "use_subject"
	a.wizardRevalidateSchoolRoster(a.importWizard)
	settleTester(tt)
	if a.importWizard.SchoolRosterPreview.DistinctTeachers != beforeTeachers-1 {
		t.Fatalf("expected distinct teachers reduced from %d to %d after typo merge, got %d",
			beforeTeachers, beforeTeachers-1, a.importWizard.SchoolRosterPreview.DistinctTeachers)
	}

	// 6. 确认提醒并执行导入。
	if a.importWizard.Preview.Warnings > 0 {
		a.importWizard.ConfirmedWarnings = true
		settleTester(tt)
	}
	a.wizardApply()
	settleTester(tt)
	if a.importWizard == nil || a.importWizard.Step != wizardStepResult || a.importWizard.SchoolRosterSummary == nil {
		t.Fatalf("wizard did not complete school roster import: %+v", a.importWizard)
	}
	if a.importWizard.SchoolRosterSummary.CohortsCreated != 3 || a.importWizard.SchoolRosterSummary.ClassesCreated != 4 {
		t.Fatalf("unexpected school roster summary: %+v", a.importWizard.SchoolRosterSummary)
	}
	if !tt.HasText(locales.SchoolRosterViewTeachers()) || !tt.HasText(locales.SchoolRosterViewCohorts()) {
		t.Fatalf("missing result step navigation buttons in %q", tt.Texts())
	}

	// 7. 点击「查看教师档案」，验证跳转到教师目录，支持按别名搜索并查看教师档案别名 chips 与非考核学科体育班主任。
	if err := tt.Click(locales.SchoolRosterViewTeachers()); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if a.page != pageFaculty || a.importWizardActive() {
		t.Fatalf("expected pageFaculty with wizard closed, got page=%q active=%v", a.page, a.importWizardActive())
	}
	if len(a.cohorts) != 3 {
		t.Fatalf("expected 3 cohorts created, got %d", len(a.cohorts))
	}

	// 按别名搜索「周青y」应命中周青（英语）
	a.teacherQuery = "周青y"
	settleTester(tt)
	matched := a.filteredTeacherOccupancy()
	if len(matched) != 1 || matched[0].Name != "周青" || matched[0].PrimarySubject != "english" {
		t.Fatalf("expected alias search 周青y to match 周青(english), got %+v", matched)
	}

	// 打开周青教师档案，验证展示「导入别名」及「周青y」chip。
	a.openTeacherProfile(matched[0].TeacherID)
	settleTester(tt)
	if !tt.HasText(locales.TeacherProfileAliasesLabel()) || !tt.HasText("周青y") {
		t.Fatalf("expected teacher profile aliases label and 周青y chip in %q", tt.Texts())
	}
	a.closeTeacherProfile()

	// 验证非考核学科（体育）班主任「唐宁」存在且在任。
	a.teacherQuery = "唐宁"
	settleTester(tt)
	peMatched := a.filteredTeacherOccupancy()
	if len(peMatched) != 1 || peMatched[0].PrimarySubject != "pe" {
		t.Fatalf("expected PE head teacher 唐宁, got %+v", peMatched)
	}
	a.teacherQuery = ""

	// 8. 打开 2025 级（高一）班级页签，验证班型/选科/走班徽标展示。
	var g1CohortID int64
	for _, co := range a.cohorts {
		if co.CurrentPhase == store.PhaseG1 {
			g1CohortID = co.ID
			break
		}
	}
	if g1CohortID == 0 {
		t.Fatal("missing G1 cohort after school roster import")
	}
	a.cohortDetailTab = 1
	a.openSidebarCohort(g1CohortID)
	settleTester(tt)
	if !tt.HasText("实验班") || !tt.HasText("物化地走班") || !tt.HasText(locales.ClassWalkingBadge()) {
		t.Fatalf("expected class type/elective/walking badges in %q", tt.Texts())
	}

	// 9. 前往导入记录页签查看 school_roster 记录并执行原子撤销。
	a.navigateTo(pageImports)
	a.importCenterTab = 2
	a.bump()
	settleTester(tt)
	if !tt.HasText("school_roster_demo.csv") {
		t.Fatalf("expected school_roster_demo.csv in import history, got %q", tt.Texts())
	}
	if err := tt.Click(locales.ImportViewDetail() + " " + locales.ImportKindSchoolRoster()); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if a.importDetail == nil || a.importDetail.Run.ScopeType != "school" {
		t.Fatalf("expected school import detail, got %+v", a.importDetail)
	}
	if err := tt.Click(locales.ImportUndo()); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if err := tt.Click(locales.ImportCenterUndoConfirmAction()); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	cohortsAfter, err := a.store.ListCohorts(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(cohortsAfter) != 0 {
		t.Fatalf("expected all 3 auto-created cohorts rolled back, got %+v", cohortsAfter)
	}
}

func TestOpenBaseDataTabForKindTeachersVsAssignmentsAndDirectoryEntry(t *testing.T) {
	useChineseUI(t)
	a := newTestApp(t)
	addCohort(t, a, 2026)
	tt := newChineseTester(t, a.view, 1280, 800)

	// KindTeachers -> 教师档案目录页（pageFaculty），不是年级任课 Tab 3
	a.openBaseDataTabForKind(importer.KindTeachers)
	settleTester(tt)
	if a.page != pageFaculty {
		t.Fatalf("KindTeachers should jump to pageFaculty, got %q", a.page)
	}

	// openBaseDataTabForPage(pageFaculty) 同样进入教师档案目录页
	a.page = pageImports
	a.openBaseDataTabForPage(pageFaculty)
	settleTester(tt)
	if a.page != pageFaculty {
		t.Fatalf("openBaseDataTabForPage(pageFaculty) should jump to pageFaculty, got %q", a.page)
	}

	// KindAssignments -> 年级详情 Tab 3（任课安排）
	a.openBaseDataTabForKind(importer.KindAssignments)
	settleTester(tt)
	if a.page != pageCohorts || !a.cohortDetailOpen || a.cohortDetailTab != 1 {
		t.Fatalf("KindAssignments should jump to cohort detail tab 1, got page=%q open=%v tab=%d",
			a.page, a.cohortDetailOpen, a.cohortDetailTab)
	}

	// 教师目录顶部与空态的「导入任课一览表」按钮直达 KindSchoolRoster
	a.navigateTo(pageFaculty)
	settleTester(tt)
	if err := tt.Click(locales.TeachersEmptyImportBtn()); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if a.page != pageImports || a.importWizard == nil || a.importWizard.Kind != importer.KindSchoolRoster {
		t.Fatalf("expected KindSchoolRoster wizard from teacher directory, got page=%q wizard=%+v", a.page, a.importWizard)
	}
}

func TestOpenSidebarCohortClearsStudentProfileOnSameCohort(t *testing.T) {
	useChineseUI(t)
	a := newPopulatedTestApp(t)
	cohort := a.selectedCohort()
	if cohort == nil || len(a.students) == 0 {
		t.Fatal("populated test app missing cohort or students")
	}
	a.openCohortDetail(cohort.ID)
	a.openStudentProfile(a.students[0].ID)
	tt := newChineseTester(t, a.view, 1280, 800)
	if !a.studentProfileOpen {
		t.Fatal("expected studentProfileOpen before re-clicking active cohort")
	}

	// 再次点击侧栏中当前已选中的同一在读年级，应退出学生档案返回年级详情。
	a.openSidebarCohort(cohort.ID)
	settleTester(tt)
	if a.studentProfileOpen || len(a.studentProfileStack) != 0 || a.selectedStudentID != 0 {
		t.Fatalf("expected student profile cleared on active cohort re-click, got open=%v stack=%d stu=%d",
			a.studentProfileOpen, len(a.studentProfileStack), a.selectedStudentID)
	}
	if a.page != pageCohorts || !a.cohortDetailOpen {
		t.Fatalf("expected cohort detail page after re-click, got page=%q detail=%v", a.page, a.cohortDetailOpen)
	}
}

func TestSettingsSubjectsNonAssessedBadgeAndSubjectLabels(t *testing.T) {
	a := newTestApp(t)
	a.settingsPageID = "subjects"

	tt := ui.NewTester(a.settingsView, 900, 680)
	setFixedLocale(t, tt, "zh-Hans")
	settleTester(tt)
	if !tt.HasText(locales.SubjectScoreOnlyBadge()) || !tt.HasText(locales.SubjectNonExamBadge()) {
		t.Fatalf("expected score-only & non-exam badges in zh-Hans settings subjects, got %q", tt.Texts())
	}
	for _, code := range []string{"music", "pe", "art", "it", "tech"} {
		if label := subjectLabel(code); label == code || label == "" {
			t.Fatalf("expected localized zh-Hans label for %q, got %q", code, label)
		}
	}

	setFixedLocale(t, tt, "en")
	settleTester(tt)
	if !tt.HasText(locales.SubjectScoreOnlyBadge()) || !tt.HasText(locales.SubjectNonExamBadge()) {
		t.Fatalf("expected score-only & non-exam badges in en settings subjects, got %q", tt.Texts())
	}
	for _, code := range []string{"music", "pe", "art", "it", "tech"} {
		if label := subjectLabel(code); label == code || label == "" {
			t.Fatalf("expected localized en label for %q, got %q", code, label)
		}
	}
}

func TestSchoolRosterValidationPreviewDualSnapshots(t *testing.T) {
	useChineseUI(t)
	a := newTestApp(t)
	a.academicYearStart = 2025
	a.page = pageImports
	a.importCenterTab = 0
	a.loadImportCenterWorkbook(writeSyntheticSchoolRosterCSV(t))
	if len(a.importCenterSheets) == 0 {
		t.Fatal("expected school roster sheet detected")
	}
	a.startWizardFromDetectedSheet(a.importCenterSheets[0], 0)
	a.wizardValidate()

	tt := newChineseTester(t, a.view, 1280, 800)
	captureDualSnapshot(t, tt, "view_schoolroster_preview")
}
