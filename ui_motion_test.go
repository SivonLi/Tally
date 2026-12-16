package main

import (
	"context"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"tally/internal/importer"
	"tally/locales"
)

func drainAnimationFrames(t *testing.T, tt *ui.Tester, maxFrames int) int {
	t.Helper()
	frames := 0
	for tt.Animating() {
		if frames >= maxFrames {
			t.Fatalf("animation did not settle within %d frames", maxFrames)
		}
		tt.Frame()
		frames++
	}
	return frames
}

func assertNoShellDiagnostics(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	for _, entry := range tt.Untracked() {
		if strings.Contains(entry, "shell.go") || strings.Contains(entry, "settings_window.go") {
			t.Errorf("%s: untracked signal read in shell/settings: %s", name, entry)
		}
	}
	if writes := tt.OwnedWrites(); len(writes) > 0 {
		t.Errorf("%s: unexpected owned writes: %v", name, writes)
	}
	for _, entry := range tt.StaticEffects() {
		if strings.Contains(entry, "shell.go") || strings.Contains(entry, "settings_window.go") {
			t.Errorf("%s: static effect in shell/settings: %s", name, entry)
		}
	}
}

func TestMotionSidebarCollapseAndExpand(t *testing.T) {
	useChineseUI(t)
	a := newChinesePopulatedTestApp(t)
	a.page = pageOverview

	tt := ui.NewTester(a.view, 1280, 800)
	tt.SetLocale("zh-Hans")
	settleTester(tt)
	if tt.Animating() {
		t.Fatal("initial settled view should not be animating")
	}

	// 收起侧栏：立即收敛至隐藏状态（不占宽度、不阻塞主区，无多余帧请求）。
	if err := tt.Click(locales.SidebarToggle()); err != nil {
		t.Fatalf("click sidebar toggle to collapse: %v", err)
	}
	drainAnimationFrames(t, tt, 120)
	if tt.HasText(locales.NavDataImport()) {
		t.Fatalf("collapsed sidebar should hide %q, texts=%q", locales.NavDataImport(), tt.Texts())
	}
	mainNode, ok := tt.AccessByRole(ui.RoleMain, "")
	if !ok || mainNode.Bounds.X > 4 {
		t.Fatalf("main area should reclaim full width when sidebar collapsed: ok=%v bounds=%+v", ok, mainNode.Bounds)
	}
	if tt.FrameRequested() {
		t.Fatal("settled collapsed shell should not request extra frames")
	}

	// 展开侧栏：立即收敛至完整宽度。
	if err := tt.Click(locales.SidebarToggle()); err != nil {
		t.Fatalf("click sidebar toggle to expand: %v", err)
	}
	drainAnimationFrames(t, tt, 120)
	navBox, ok := tt.Find(locales.NavDataImport())
	if !ok || navBox.W <= 64 {
		t.Fatalf("expanded sidebar nav item missing or collapsed: ok=%v box=%+v", ok, navBox)
	}
	mainExpanded, ok := tt.AccessByRole(ui.RoleMain, "")
	if !ok || mainExpanded.Bounds.X < sidebarWidth {
		t.Fatalf("main area should shift right of expanded sidebar: ok=%v bounds=%+v", ok, mainExpanded.Bounds)
	}
	assertNoShellDiagnostics(t, tt, "sidebar")
}

func TestMotionPrimaryPageTransitionAndNoInPageReplay(t *testing.T) {
	useChineseUI(t)
	a := newChinesePopulatedTestApp(t)
	a.page = pageOverview

	tt := ui.NewTester(a.view, 1280, 800)
	tt.SetLocale("zh-Hans")
	settleTester(tt)

	// 一级页面切换（总览 → 全部考试）：直接切换且无多余帧请求。
	if err := tt.Click(locales.SidebarExamsAll()); err != nil {
		t.Fatalf("click all exams nav: %v", err)
	}
	drainAnimationFrames(t, tt, 60)
	if a.page != pageExams {
		t.Fatalf("page = %q, want %q", a.page, pageExams)
	}
	if tt.FrameRequested() {
		t.Fatal("settled exams page should not request extra frames")
	}

	// 同路由页内状态刷新不应触发整页入场动画。
	a.examListTypeFilter = 1
	a.bump()
	tt.Frame()
	if tt.Animating() {
		t.Fatal("same-route state bump should not replay page entrance animation")
	}
	assertNoShellDiagnostics(t, tt, "page-switch")
}

func TestMotionSettingsCategoryTransition(t *testing.T) {
	useChineseUI(t)
	a := newChinesePopulatedTestApp(t)
	a.settingsPageID = "school"

	tt := ui.NewTester(a.settingsView, 800, 620)
	tt.SetLocale("zh-Hans")
	settleTester(tt)
	if tt.Animating() {
		t.Fatal("initial settled settings window should not be animating")
	}

	// 设置窗口切换分类：直接切换且无多余帧请求。
	if err := tt.Click(locales.SettingsNavAppearanceShort()); err != nil {
		t.Fatalf("click appearance category: %v", err)
	}
	drainAnimationFrames(t, tt, 60)
	if a.settingsPageID != "appearance" || !tt.HasText(locales.AppearanceTitle()) {
		t.Fatalf("settingsPageID=%q texts=%q", a.settingsPageID, tt.Texts())
	}
	if tt.FrameRequested() {
		t.Fatal("settled settings window should not request extra frames")
	}
	assertNoShellDiagnostics(t, tt, "settings")
}

func TestMotionModalAndDrawerOpenClose(t *testing.T) {
	useChineseUI(t)
	a := newChinesePopulatedTestApp(t)
	a.page = pageOverview

	tt := ui.NewTester(a.view, 1280, 800)
	tt.SetLocale("zh-Hans")
	settleTester(tt)

	// 1. 居中模态弹窗打开与关闭动画（新建年级）。
	if err := tt.Click(locales.NewCohort()); err != nil {
		t.Fatalf("open new cohort modal: %v", err)
	}
	if !tt.Animating() {
		t.Fatal("expected opening newCohortModal to animate (tt.Animating() == true)")
	}
	modalOpenFrames := drainAnimationFrames(t, tt, 60)
	if modalOpenFrames < 2 {
		t.Fatalf("expected multi-frame modal open animation, got %d", modalOpenFrames)
	}
	if !a.newCohortOpen || !tt.HasText(locales.EnrollmentYear()) {
		t.Fatalf("newCohortModal did not open: open=%v texts=%q", a.newCohortOpen, tt.Texts())
	}
	if _, ok := tt.AccessByRole(ui.RoleDialog, ""); !ok {
		t.Fatal("expected RoleDialog while newCohortModal is open")
	}

	tt.Key(0, ui.KeyEscape)
	if !tt.Animating() {
		t.Fatal("expected closing newCohortModal to animate (tt.Animating() == true)")
	}
	modalCloseFrames := drainAnimationFrames(t, tt, 60)
	if modalCloseFrames < 2 {
		t.Fatalf("expected multi-frame modal close animation, got %d", modalCloseFrames)
	}
	if a.newCohortOpen || tt.HasText(locales.EnrollmentYear()) {
		t.Fatalf("newCohortModal did not close: open=%v", a.newCohortOpen)
	}
	if _, ok := tt.AccessByRole(ui.RoleDialog, ""); ok {
		t.Fatal("expected RoleDialog to disappear after newCohortModal closed")
	}

	// 2. 右侧滑出抽屉打开与关闭动画（核算结果详情）。
	a.openExamForCohort(a.exams[0].ID, 0)
	a.examTab = examTabResults
	tt.Frame()
	drainAnimationFrames(t, tt, 60)
	if len(a.assessmentRows) == 0 {
		t.Fatal("populated test app missing assessment rows")
	}
	a.openResultDetail(a.assessmentRows[0])
	a.bump()
	tt.Frame()
	if !tt.Animating() {
		t.Fatal("expected opening resultDetailModal drawer to animate (tt.Animating() == true)")
	}
	drawerOpenFrames := drainAnimationFrames(t, tt, 120)
	if drawerOpenFrames < 2 {
		t.Fatalf("expected multi-frame drawer open animation, got %d", drawerOpenFrames)
	}
	if !a.resultDetailOpen || !tt.HasText(locales.AssessmentDetailTitle()) {
		t.Fatalf("resultDetailModal drawer did not open: open=%v texts=%q", a.resultDetailOpen, tt.Texts())
	}

	tt.Key(0, ui.KeyEscape)
	if !tt.Animating() {
		t.Fatal("expected closing resultDetailModal drawer to animate (tt.Animating() == true)")
	}
	drawerCloseFrames := drainAnimationFrames(t, tt, 120)
	if drawerCloseFrames < 2 {
		t.Fatalf("expected multi-frame drawer close animation, got %d", drawerCloseFrames)
	}
	if a.resultDetailOpen || tt.HasText(locales.AssessmentDetailTitle()) {
		t.Fatalf("resultDetailModal drawer did not close on Escape: open=%v", a.resultDetailOpen)
	}
	if _, ok := tt.AccessByRole(ui.RoleDialog, ""); ok {
		t.Fatal("expected RoleDialog to disappear after resultDetailModal drawer closed")
	}
	t.Logf("overlay motion frames: modalOpen=%d modalClose=%d drawerOpen=%d drawerClose=%d",
		modalOpenFrames, modalCloseFrames, drawerOpenFrames, drawerCloseFrames)
	assertNoShellDiagnostics(t, tt, "modal-drawer")
}

func TestMotionShellBreadcrumbsAndBackRoutes(t *testing.T) {
	useChineseUI(t)
	a := newChinesePopulatedTestApp(t)
	a.openExamForCohort(a.exams[0].ID, 0)

	tt := ui.NewTester(a.view, 1280, 800)
	tt.SetLocale("zh-Hans")
	settleTester(tt)

	// 1. 考试详情顶栏两级面包屑：「全部考试 > 期中考试」，点击「全部考试」回到考试列表。
	nav, ok := tt.AccessByRole(ui.RoleNavigation, locales.AppTitle())
	if !ok {
		t.Fatalf("missing topnav-breadcrumbs navigation landmark")
	}
	_ = nav
	link, ok := tt.AccessByRole(ui.RoleLink, locales.SidebarExamsAll())
	if !ok {
		t.Fatalf("missing breadcrumb link %q on exam detail, texts=%q", locales.SidebarExamsAll(), tt.Texts())
	}
	tt.ClickAt(ui.Point{X: link.Bounds.X + link.Bounds.W/2, Y: link.Bounds.Y + link.Bounds.H/2})
	settleTester(tt)
	if a.page != pageExams || a.selectedExamID != 0 {
		t.Fatalf("clicking exam breadcrumb -> page=%q examID=%d, want pageExams/0", a.page, a.selectedExamID)
	}

	// 2. 无 importReturn 的独立导入向导页：顶栏返回钮应可用并关闭向导。
	a.navigateTo(pageImports)
	a.openImportWizard(importer.KindScores)
	a.importReturn = nil
	a.bump()
	settleTester(tt)
	if err := tt.Click(locales.Back()); err != nil {
		t.Fatalf("click topnav back from standalone import wizard: %v", err)
	}
	settleTester(tt)
	if a.importWizardActive() {
		t.Fatal("back from standalone import wizard should close wizard")
	}
	_ = context.Background()
}
