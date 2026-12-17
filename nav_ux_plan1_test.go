package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"

	"tally/internal/importer"
	"tally/internal/store"
	"tally/locales"
)

func TestPlan1SidebarDirectGradesTabMemoryCompactAndDeterministicNav(t *testing.T) {
	useChineseUI(t)
	a := newChinesePopulatedTestApp(t)
	ctx := context.Background()

	// 准备高一(2026级，已有班级)、高二(2025级)、高三(2024级) 与一个已毕业历史届(2022级)。
	c2025, err := a.store.CreateCohort(ctx, 2025, a.academicYearStart)
	if err != nil {
		t.Fatal(err)
	}
	c2024, err := a.store.CreateCohort(ctx, 2024, a.academicYearStart)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.store.CreateCohort(ctx, 2022, a.academicYearStart); err != nil {
		t.Fatal(err)
	}
	// 创建一场待计算考试，用于验证点击「考试与考核」不再静默重定向到量化工作台。
	pendingExam, err := a.store.CreateExam(ctx, store.CreateExamInput{
		AcademicYearStart: a.academicYearStart,
		Term:              store.ExamTermFirst,
		ExamType:          store.ExamMonthly,
		Name:              "十月月考",
		ExamDate:          "2026-10-15",
		CohortIDs:         []int64{c2025.ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	a.reloadCohorts(ctx)
	a.reloadExams(ctx)
	a.reloadAssessments(ctx)
	a.page = pageOverview

	tt := newChineseTester(t, a.view, 1280, 800)

	// 1. 验证顶栏学年可点击并切到学校设置。
	yearLabel := a.academicYearLabel(a.academicYearStart)
	if !tt.HasText(yearLabel) {
		t.Fatalf("missing academic year label %q in %q", yearLabel, tt.Texts())
	}
	if err := tt.Click(yearLabel); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if a.settingsPageID != "school" {
		t.Fatalf("settingsPageID = %q, want school", a.settingsPageID)
	}

	// 2. 验证顶部主入口「工作台」「数据导入」、在读年级按高一/高二/高三排序、历史届归档与全校事务。
	g1Label := fmt.Sprintf(locales.SidebarCohortLabel(), a.stageName(store.PhaseG1), 2026)
	g2Label := fmt.Sprintf(locales.SidebarCohortLabel(), a.stageName(store.PhaseG2), 2025)
	g3Label := fmt.Sprintf(locales.SidebarCohortLabel(), a.stageName(store.PhaseG3), 2024)
	for _, want := range []string{
		locales.NavOverview(),
		locales.NavGroupActiveGrades(),
		g1Label,
		g2Label,
		g3Label,
		locales.SidebarGraduatedArchive(),
		locales.NavGroupSchool(),
		locales.NavTeachers(),
		locales.NavExamHub(),
		locales.NavPlans(),
	} {
		if !tt.HasText(want) {
			t.Fatalf("sidebar missing %q in %q", want, tt.Texts())
		}
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, locales.NavDataImport()); ok {
		t.Fatalf("sidebar should no longer show standalone %q entry", locales.NavDataImport())
	}
	b1, ok1 := tt.AccessByRole(ui.RoleButton, g1Label)
	b2, ok2 := tt.AccessByRole(ui.RoleButton, g2Label)
	b3, ok3 := tt.AccessByRole(ui.RoleButton, g3Label)
	if !ok1 || !ok2 || !ok3 || !(b1.Bounds.Y < b2.Bounds.Y && b2.Bounds.Y < b3.Bounds.Y) {
		t.Fatalf("active grades not ordered g1<g2<g3: g1=%+v g2=%+v g3=%+v", b1.Bounds, b2.Bounds, b3.Bounds)
	}

	// 3. 验证 1-click 年级切换 + Tab Memory（高一任课安排 -> 点击高二 -> 直达高二任课安排）。
	if err := tt.Click(g1Label); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if a.page != pageCohorts || !a.cohortDetailOpen || a.selectedCohort() == nil || a.selectedCohort().EnrollmentYear != 2026 {
		t.Fatalf("failed to open g1 cohort detail: page=%q open=%v sel=%+v", a.page, a.cohortDetailOpen, a.selectedCohort())
	}
	a.cohortDetailTab = 1 // 班级管理
	settleTester(tt)
	if err := tt.Click(g2Label); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if a.page != pageCohorts || !a.cohortDetailOpen || a.selectedCohort() == nil || a.selectedCohort().ID != c2025.ID {
		t.Fatalf("failed to switch to g2 cohort: page=%q open=%v sel=%+v", a.page, a.cohortDetailOpen, a.selectedCohort())
	}
	if a.cohortDetailTab != 1 {
		t.Fatalf("cohortDetailTab = %d, want 1 (preserved via Tab Memory)", a.cohortDetailTab)
	}

	// 4. 验证点击「历史届归档」进入已毕业年级列表。
	if err := tt.Click(locales.SidebarGraduatedArchive()); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if a.page != pageCohorts || a.cohortDetailOpen || a.cohortArchiveFilter != 1 {
		t.Fatalf("graduated archive state: page=%q detail=%v filter=%d", a.page, a.cohortDetailOpen, a.cohortArchiveFilter)
	}

	// 5. 验证侧栏已精简移除独立「数据导入」，点击「总览」可直达总览页。
	if _, ok := tt.AccessByRole(ui.RoleButton, locales.NavDataImport()); ok {
		t.Fatalf("sidebar should not show standalone %q button", locales.NavDataImport())
	}
	if err := tt.Click(locales.NavOverview()); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if a.page != pageOverview {
		t.Fatalf("page = %q, want %q", a.page, pageOverview)
	}

	// 6. 验证存在待核算考试且已打开考试详情时，点击侧栏「全部考试」确定性回到考试列表（selectedExamID == 0）。
	a.selectExam(pendingExam.ID)
	a.page = pageExams
	settleTester(tt)
	if err := tt.Click(locales.SidebarExamsAll()); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if a.page != pageExams || a.selectedExamID != 0 {
		t.Fatalf("deterministic NavExamHub failed: page=%q selectedExamID=%d", a.page, a.selectedExamID)
	}

	// 7. 验证侧栏收起后完全隐藏（避免 macOS 红绿灯溢出），点击顶栏按钮可重新展开。
	a.page = pagePlans
	compact := true
	a.sidebarManualCompact = &compact
	a.bump()
	settleTester(tt)
	if tt.HasText(g1Label) {
		t.Fatalf("hidden sidebar should not render cohort row %q", g1Label)
	}
	if err := tt.Click(locales.SidebarToggle()); err != nil {
		t.Fatalf("re-expanding sidebar failed: %v", err)
	}
	settleTester(tt)
	if !tt.HasText(g1Label) || !tt.HasText(g3Label) {
		t.Fatalf("expanded sidebar missing cohort rows %q/%q (c2024=%d)", g1Label, g3Label, c2024.ID)
	}

	// 8. 验证超过 5 个在读年级时侧栏折叠上限为 5，并展示「全部年级 (N)」入口。
	i18n.SetLocaleFunc(func() string { return "zh-Hans" })
	a.sidebarManualCompact = nil
	for _, y := range []int{2023, 2021, 2020} {
		if _, err := a.store.CreateCohortWithOptions(ctx, y, a.academicYearStart, store.CreateCohortOptions{KeepG3: true}); err != nil {
			t.Fatal(err)
		}
	}
	a.reloadCohorts(ctx)
	a.bump()
	settleTester(tt)
	allGradesLabel := fmt.Sprintf(locales.SidebarAllGrades(), formatInt(len(a.sidebarActiveCohorts())))
	if !tt.HasText(allGradesLabel) {
		t.Fatalf("expected %q when >5 active cohorts, texts=%q", allGradesLabel, tt.Texts())
	}
	if err := tt.Click(allGradesLabel); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if a.page != pageCohorts || a.cohortDetailOpen || a.cohortArchiveFilter != 0 {
		t.Fatalf("all grades row state: page=%q detail=%v filter=%d", a.page, a.cohortDetailOpen, a.cohortArchiveFilter)
	}
}

func TestOverviewQuickInitThreeGradesAndNextStepBanner(t *testing.T) {
	useChineseUI(t)
	a := newTestApp(t)
	a.page = pageOverview
	a.reloadSchoolOverview(context.Background())

	tt := newChineseTester(t, a.view, 1280, 800)

	// 1. 验证空总览直接展示默认勾选的 3 个标准在读年级与初始化/导入入口。
	y := a.academicYearStart
	g1Opt := fmt.Sprintf(locales.OverviewQuickInitGradeOption(), a.stageName(store.PhaseG1), a.cohortName(y))
	g2Opt := fmt.Sprintf(locales.OverviewQuickInitGradeOption(), a.stageName(store.PhaseG2), a.cohortName(y-1))
	g3Opt := fmt.Sprintf(locales.OverviewQuickInitGradeOption(), a.stageName(store.PhaseG3), a.cohortName(y-2))
	for _, want := range []string{
		locales.OverviewFirstGuideStep1(),
		g1Opt, g2Opt, g3Opt,
		locales.OverviewQuickInitBtn(),
		locales.OverviewGoImportBtn(),
		locales.NewCohort(),
	} {
		if !tt.HasText(want) {
			t.Fatalf("empty overview onboarding missing %q in %q", want, tt.Texts())
		}
	}

	// 2. 点击「一键初始化在读年级」一次性创建 3 个在读年级并在总览中列出。
	if err := tt.Click(locales.OverviewQuickInitBtn()); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if len(a.schoolOverview.ActiveCohorts) != 3 {
		t.Fatalf("active cohorts after quick init = %d, want 3", len(a.schoolOverview.ActiveCohorts))
	}
	if !tt.HasText(locales.OverviewActiveCohortsTitle()) {
		t.Fatalf("missing active cohorts section in %q", tt.Texts())
	}

	// 3. 侧栏不再显示独立「数据导入」，可通过在读年级或教师档案原地打开公共导入弹窗。
	if _, ok := tt.AccessByRole(ui.RoleButton, locales.NavDataImport()); ok {
		t.Fatalf("sidebar should not show standalone %q button", locales.NavDataImport())
	}
	if err := tt.Click(locales.NavTeachers()); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if a.page != pageFaculty {
		t.Fatalf("page = %q, want %q", a.page, pageFaculty)
	}
}

func TestExamDetailMultiCohortPillSwitcherAndDirtyGuard(t *testing.T) {
	useChineseUI(t)
	f := newExamPageFixture(t)
	ctx := context.Background()

	other, err := f.App.store.CreateCohort(ctx, 2025, 2026)
	if err != nil {
		t.Fatal(err)
	}
	multi, err := f.App.store.CreateExam(ctx, store.CreateExamInput{
		AcademicYearStart: 2026,
		Term:              store.ExamTermFirst,
		ExamType:          store.ExamFinal,
		Name:              "高一高二联考",
		ExamDate:          "2026-12-20",
		CohortIDs:         []int64{f.CohortID, other.ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	f.App.reloadExams(ctx)
	f.App.selectExam(multi.ID)
	f.App.page = pageExams

	tt := newChineseTester(t, f.App.view, 1280, 900)
	exam, err := f.App.store.GetExam(ctx, multi.ID)
	if err != nil || len(exam.Cohorts) != 2 {
		t.Fatalf("exam cohorts = %+v err=%v", exam.Cohorts, err)
	}
	// 考试详情不展示跨考试下拉框与跨年级切换胶囊，仅展示当前选中的单个年级详情。
	p0Label := f.App.examCohortPillLabel(exam.Cohorts[0])
	p1Label := f.App.examCohortPillLabel(exam.Cohorts[1])
	if !tt.HasText(p0Label) {
		t.Fatalf("expected active cohort badge %q, texts=%q", p0Label, tt.Texts())
	}
	if _, ok := tt.AccessByRole(ui.RoleRadio, p1Label); ok {
		t.Fatalf("unexpected cohort switcher pill %q in exam detail", p1Label)
	}
	if _, ok := tt.AccessByRole(ui.RoleMenuButton, multi.Name); ok {
		t.Fatalf("unexpected exam switcher button %q in exam detail", multi.Name)
	}

	// 在有目标草稿未保存时切换子页签，应触发未保存保护框，点「放弃修改」后才完成切换。
	f.App.examTab = examTabTargets
	f.App.bump()
	settleTester(tt)
	for k, ptr := range f.App.examTargetDrafts {
		*ptr += 3
		if !f.App.examTargetsDirty() {
			t.Fatalf("expected dirty targets after modifying %q", k)
		}
		break
	}
	settleTester(tt)
	if err := tt.Click(locales.SidebarExamSubScores()); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if f.App.examTab != examTabTargets || !tt.HasText(locales.UnsavedGuardDiscard()) {
		t.Fatalf("expected unsaved guard modal before switching tab, tab=%d texts=%q", f.App.examTab, tt.Texts())
	}
	if err := tt.Click(locales.UnsavedGuardDiscard()); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if f.App.examTab != examTabScores {
		t.Fatalf("expected tab switch after discard, got %d want %d", f.App.examTab, examTabScores)
	}
}

func TestTeacherDirectoryOmitsEmptyTeacherNoAndDisambiguatesDuplicates(t *testing.T) {
	useChineseUI(t)
	a := newTestApp(t)
	ctx := context.Background()
	a.page = pageFaculty
	tt := newChineseTester(t, a.view, 1280, 800)

	// 1. 空态主按钮应为「导入任课一览表」，点击原地打开公共导入弹窗（留在教师档案页）。
	if !tt.HasText(locales.TeachersEmptyImportBtn()) {
		t.Fatalf("empty teacher directory missing %q in %q", locales.TeachersEmptyImportBtn(), tt.Texts())
	}
	if err := tt.Click(locales.TeachersEmptyImportBtn()); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if a.page != pageFaculty || !a.importModalOpen() || a.importWizard == nil || a.importWizard.Kind != importer.KindSchoolRoster {
		t.Fatalf("clicking empty import button -> page=%q modal=%v wizard=%+v", a.page, a.importModalOpen(), a.importWizard)
	}
	a.closeImportModal()
	settleTester(tt)

	// 2. 创建 3 名无工号教师（其中两名同名「周明」分别任教英语、物理），验证工号列省略与重名学科后缀。
	if _, err := a.store.CreateTeacher(ctx, store.ImportTeacher{Name: "周明", Subject: "english"}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.store.CreateTeacher(ctx, store.ImportTeacher{Name: "周明", Subject: "physics"}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.store.CreateTeacher(ctx, store.ImportTeacher{Name: "林静", Subject: "math"}); err != nil {
		t.Fatal(err)
	}
	a.reloadTeacherDirectory(ctx)
	a.navigateTo(pageFaculty)
	settleTester(tt)

	hasExactText := func(target string) bool {
		for _, txt := range tt.Texts() {
			if txt == target {
				return true
			}
		}
		return false
	}
	if hasExactText(locales.TeacherNo()) {
		t.Fatalf("expected %q column header to be omitted when all teachers have empty TeacherNo, texts=%q", locales.TeacherNo(), tt.Texts())
	}
	for _, want := range []string{"周明 · 英语", "周明 · 物理", "林静"} {
		if !tt.HasText(want) {
			t.Fatalf("missing disambiguated teacher %q in %q", want, tt.Texts())
		}
	}

	// 3. 验证 teacherDisplayName 与选择器 label 消歧。
	var labels []string
	for _, occ := range a.teacherOccupancy {
		lbl := a.formatTeacherPickerLabel(occ)
		labels = append(labels, lbl)
		resolved := a.teacherByPickerLabel(lbl)
		if resolved == nil || resolved.TeacherID != occ.TeacherID {
			t.Fatalf("teacherByPickerLabel(%q) = %+v, want TeacherID=%d", lbl, resolved, occ.TeacherID)
		}
	}
	joined := strings.Join(labels, " | ")
	if !strings.Contains(joined, "周明 · 英语") || !strings.Contains(joined, "周明 · 物理") {
		t.Fatalf("picker labels missing duplicate-name disambiguation: %q", joined)
	}

	// 4. 验证新建与编辑教师弹窗字段顺序：姓名 -> 主学科 -> 工号（选填）。
	a.newTeacherOpen = true
	a.bump()
	settleTester(tt)
	nameBox, okN := tt.AccessByRole(ui.RoleTextField, locales.ColumnName())
	noBox, okNo := tt.AccessByRole(ui.RoleTextField, locales.TeacherNoOptional())
	if !okN || !okNo {
		t.Fatalf("missing fields in newTeacherModal: okN=%v okNo=%v texts=%q", okN, okNo, tt.Texts())
	}
	if !(nameBox.Bounds.Y < noBox.Bounds.Y) {
		t.Fatalf("expected Name field above optional TeacherNo field in newTeacherModal: nameY=%.1f noY=%.1f", nameBox.Bounds.Y, noBox.Bounds.Y)
	}
	a.newTeacherOpen = false
	a.bump()
	settleTester(tt)

	a.editTeacherOpen = true
	a.bump()
	settleTester(tt)
	editNameBox, okEN := tt.AccessByRole(ui.RoleTextField, locales.ColumnName())
	editNoBox, okENo := tt.AccessByRole(ui.RoleTextField, locales.TeacherNoOptional())
	if !okEN || !okENo {
		t.Fatalf("missing fields in editTeacherModal: okEN=%v okENo=%v texts=%q", okEN, okENo, tt.Texts())
	}
	if !(editNameBox.Bounds.Y < editNoBox.Bounds.Y) {
		t.Fatalf("expected Name field above optional TeacherNo field in editTeacherModal: nameY=%.1f noY=%.1f", editNameBox.Bounds.Y, editNoBox.Bounds.Y)
	}
	a.editTeacherOpen = false
	a.bump()
	settleTester(tt)

	// 5. 添加一名带工号的教师后，工号列恢复显示。
	if _, err := a.store.CreateTeacher(ctx, store.ImportTeacher{TeacherNo: "T2026", Name: "陈老师", Subject: "chinese"}); err != nil {
		t.Fatal(err)
	}
	a.reloadTeacherDirectory(ctx)
	a.bump()
	settleTester(tt)
	if !hasExactText(locales.TeacherNo()) || !tt.HasText("T2026") {
		t.Fatalf("expected %q column when a teacher has TeacherNo, texts=%q", locales.TeacherNo(), tt.Texts())
	}
}

// TestExportPlan1ReviewScreenshots 在设置环境变量 TALLY_EXPORT_SCREENSHOTS_DIR 时导出中文深浅双色审阅截图。
func TestExportPlan1ReviewScreenshots(t *testing.T) {
	outDir := os.Getenv("TALLY_EXPORT_SCREENSHOTS_DIR")
	if outDir == "" {
		return
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}
	useChineseUI(t)

	saveBoth := func(tt *ui.Tester, base string) {
		tt.SetDark(false)
		settleTester(tt)
		savePNG(t, filepath.Join(outDir, base+"_light.png"), tt.Image())
		tt.SetDark(true)
		settleTester(tt)
		savePNG(t, filepath.Join(outDir, base+"_dark.png"), tt.Image())
		tt.SetDark(false)
	}

	// 1. Overview Empty (4-step onboarding + Plan 1 sidebar)
	aEmpty := newTestApp(t)
	aEmpty.page = pageOverview
	aEmpty.reloadSchoolOverview(context.Background())
	ttEmpty := newChineseTester(t, aEmpty.view, 1280, 800)
	saveBoth(ttEmpty, "plan1_overview_empty")

	// 2. Overview Populated (3 active grades + populated data)
	aPop := newChinesePopulatedTestApp(t)
	ctx := context.Background()
	c2025, err := aPop.store.CreateCohort(ctx, 2025, aPop.academicYearStart)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := aPop.store.CreateCohort(ctx, 2024, aPop.academicYearStart); err != nil {
		t.Fatal(err)
	}
	if _, err := aPop.store.CreateCohort(ctx, 2022, aPop.academicYearStart); err != nil {
		t.Fatal(err)
	}
	aPop.reloadCohorts(ctx)
	aPop.page = pageOverview
	ttPop := newChineseTester(t, aPop.view, 1280, 800)
	saveBoth(ttPop, "plan1_overview_populated")

	// 3. Cohort Detail with Plan 1 Sidebar
	aPop.openSidebarCohort(aPop.cohorts[0].ID)
	settleTester(ttPop)
	saveBoth(ttPop, "plan1_cohort_detail")

	// 4. Teachers Directory (no TeacherNo + duplicate name disambiguation)
	aTch := newTestApp(t)
	if _, err := aTch.store.CreateTeacher(ctx, store.ImportTeacher{Name: "周明", Subject: "english"}); err != nil {
		t.Fatal(err)
	}
	if _, err := aTch.store.CreateTeacher(ctx, store.ImportTeacher{Name: "周明", Subject: "physics"}); err != nil {
		t.Fatal(err)
	}
	if _, err := aTch.store.CreateTeacher(ctx, store.ImportTeacher{Name: "林静", Subject: "math"}); err != nil {
		t.Fatal(err)
	}
	if _, err := aTch.store.CreateCohort(ctx, aTch.academicYearStart, aTch.academicYearStart); err != nil {
		t.Fatal(err)
	}
	aTch.reloadCohorts(ctx)
	aTch.page = pageFaculty
	ttTch := newChineseTester(t, aTch.view, 1280, 800)
	saveBoth(ttTch, "plan1_teachers_directory")

	// 5. Exam Detail Multi-Cohort Pill Switcher
	multi, err := aPop.store.CreateExam(ctx, store.CreateExamInput{
		AcademicYearStart: aPop.academicYearStart,
		Term:              store.ExamTermFirst,
		ExamType:          store.ExamMidterm,
		Name:              "期中联考",
		ExamDate:          "2026-11-12",
		CohortIDs:         []int64{aPop.cohorts[0].ID, c2025.ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	aPop.reloadExams(ctx)
	aPop.selectExam(multi.ID)
	aPop.page = pageExams
	settleTester(ttPop)
	saveBoth(ttPop, "plan1_exam_detail_pills")
}
