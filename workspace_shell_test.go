package main

import (
	"context"
	"testing"

	"github.com/egoist/mygo/ui"

	"tally/internal/store"
	"tally/locales"
)

func TestWorkspaceSwitcherEmptyAndSwitchIsolation(t *testing.T) {
	a := newTestApp(t)
	a.page = pageOverview
	tt := ui.NewTester(a.view, 1280, 800)
	tt.SetLocale("en")
	settleTester(tt)

	// 无年级时总览展示一键初始化与新建年级按钮，点击新建年级打开弹窗。
	if !tt.HasText(locales.NewCohort()) {
		t.Fatalf("empty state missing %q in %q", locales.NewCohort(), tt.Texts())
	}
	if err := tt.Click(locales.NewCohort()); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if !a.newCohortOpen {
		t.Fatal("clicking Create cohort did not open cohort modal")
	}
	a.newCohortOpen = false
	settleTester(tt)

	// 创建两个年级（2026级与2025级），验证全校统一导航下各自档案详情切换与总览并存展示。
	ctx := context.Background()
	addCohort(t, a, 2026)
	c2026 := a.selectedCohort().ID
	seedStageData(t, a)
	if _, err := a.store.CreateExam(ctx, store.CreateExamInput{
		AcademicYearStart: 2026, Term: store.ExamTermFirst, ExamType: store.ExamMidterm,
		Name: "2026-Midterm", ExamDate: "2026-11-10", CohortIDs: []int64{c2026},
	}); err != nil {
		t.Fatal(err)
	}

	c2025, err := a.store.CreateCohort(ctx, 2025, 2026)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.store.CreateExam(ctx, store.CreateExamInput{
		AcademicYearStart: 2026, Term: store.ExamTermFirst, ExamType: store.ExamFinal,
		Name: "2025-Final", ExamDate: "2026-12-20", CohortIDs: []int64{c2025.ID},
	}); err != nil {
		t.Fatal(err)
	}

	a.reloadCohorts(ctx)
	a.reloadExams(ctx)
	a.reloadAssessments(ctx)
	settleTester(tt)
	if !tt.HasText("Grade 10 · 2026") || !tt.HasText("Grade 11 · 2025") {
		t.Fatalf("overview should show both active cohorts: %q", tt.Texts())
	}
	if len(a.exams) != 2 || len(a.assessments) != 2 {
		t.Fatalf("school-wide exams/assessments should include both cohorts: exams=%d assess=%d",
			len(a.exams), len(a.assessments))
	}

	// 分别进入 2026 级与 2025 级详情，验证两级考试与学生数据隔离。
	a.openCohortDetail(c2026)
	if len(a.cohortExams) != 1 || a.cohortExams[0].Name != "2026-Midterm" {
		t.Fatalf("2026 cohortExams = %+v", a.cohortExams)
	}
	a.openCohortDetail(c2025.ID)
	if len(a.cohortExams) != 1 || a.cohortExams[0].Name != "2025-Final" {
		t.Fatalf("2025 cohortExams = %+v", a.cohortExams)
	}
}

func TestBaseDataTabsAndImportReturnContext(t *testing.T) {
	a := newTestApp(t)
	addCohort(t, a, 2026)
	seedStageData(t, a)
	cID := a.selectedCohort().ID

	tt := ui.NewTester(a.view, 1280, 800)
	tt.SetLocale("en")
	settleTester(tt)

	// 点击侧栏「在读年级」直达项进入 2026 级详情，切换「学生档案」页签。
	gradeLabel := a.sidebarCohortLabel(a.cohorts[0])
	if err := tt.Click(gradeLabel); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if a.page != pageCohorts || !a.cohortDetailOpen {
		t.Fatalf("page = %q detailOpen=%v, want %q open", a.page, a.cohortDetailOpen, pageCohorts)
	}
	if err := tt.Click(locales.CohortTabStudents()); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if a.cohortDetailTab != 2 {
		t.Fatalf("cohortDetailTab = %d, want 2", a.cohortDetailTab)
	}

	// 从年级详情原地打开公共数据导入弹窗，关闭后仍保留在原页面与原页签。
	a.openDataImport("students", 0, cID)
	settleTester(tt)
	if a.page != pageCohorts || !a.importModalOpen() || !a.importWizardActive() || a.importReturn == nil {
		t.Fatalf("import modal not initialized in-place: page=%q modal=%v active=%v ret=%+v",
			a.page, a.importModalOpen(), a.importWizardActive(), a.importReturn)
	}
	if err := tt.Click(locales.Close()); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if a.page != pageCohorts || a.cohortDetailTab != 2 || a.importModalOpen() || a.importWizardActive() || a.importReturn != nil {
		t.Fatalf("close import modal state = page:%q tab:%d modal:%v active:%v ret:%+v",
			a.page, a.cohortDetailTab, a.importModalOpen(), a.importWizardActive(), a.importReturn)
	}
}

func TestUnsavedPlanNavigationGuard(t *testing.T) {
	a := newTestApp(t)
	a.page = pagePlans
	tt := ui.NewTester(a.view, 1280, 800)
	tt.SetLocale("en")
	settleTester(tt)

	// 制造未保存的考核方案改动。
	origDesc := a.planConfig.Description
	a.planConfig.Description = origDesc + " (dirty)"
	tt.Frame()
	if !a.hasUnsavedChanges() {
		t.Fatal("expected hasUnsavedChanges() = true after modifying planConfig")
	}

	// 尝试点击总览，必须弹出未保存保护框而不是直接跳转。
	if err := tt.Click(locales.NavOverview()); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if !a.unsavedGuardOpen || a.page != pagePlans {
		t.Fatalf("guard did not intercept navigation: open=%v page=%q", a.unsavedGuardOpen, a.page)
	}

	// 回车触发默认聚焦的「留在当前页」。
	tt.Key(0, ui.KeyEnter)
	settleTester(tt)
	if a.unsavedGuardOpen || a.page != pagePlans {
		t.Fatalf("Stay here failed: open=%v page=%q", a.unsavedGuardOpen, a.page)
	}

	// 再次尝试切换并选择「放弃修改」，恢复草稿并完成跳转。
	if err := tt.Click(locales.NavOverview()); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if err := tt.Click(locales.UnsavedGuardDiscard()); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if a.page != pageOverview || a.planConfig.Description != origDesc || a.hasUnsavedChanges() {
		t.Fatalf("Discard failed: page=%q desc=%q dirty=%v", a.page, a.planConfig.Description, a.hasUnsavedChanges())
	}
}
