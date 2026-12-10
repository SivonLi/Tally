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

	// 收起侧栏：应立即触发平滑折叠动画并收敛至隐藏状态（不占宽度、不阻塞主区）。
	if err := tt.Click(locales.SidebarToggle()); err != nil {
		t.Fatalf("click sidebar toggle to collapse: %v", err)
	}
	if !tt.Animating() {
		t.Fatal("expected sidebar collapse to trigger animation (tt.Animating() == true)")
	}
	collapseFrames := drainAnimationFrames(t, tt, 120)
	if collapseFrames < 2 {
		t.Fatalf("expected multi-frame sidebar collapse animation, got %d frames", collapseFrames)
	}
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

	// 展开侧栏：应再次触发平滑展开动画并收敛至完整宽度。
	if err := tt.Click(locales.SidebarToggle()); err != nil {
		t.Fatalf("click sidebar toggle to expand: %v", err)
	}
	if !tt.Animating() {
		t.Fatal("expected sidebar expand to trigger animation (tt.Animating() == true)")
	}
	expandFrames := drainAnimationFrames(t, tt, 120)
	if expandFrames < 2 {
		t.Fatalf("expected multi-frame sidebar expand animation, got %d frames", expandFrames)
	}
	navBox, ok := tt.Find(locales.NavDataImport())
	if !ok || navBox.W <= 64 {
		t.Fatalf("expanded sidebar nav item missing or collapsed: ok=%v box=%+v", ok, navBox)
	}
	mainExpanded, ok := tt.AccessByRole(ui.RoleMain, "")
	if !ok || mainExpanded.Bounds.X < sidebarWidth {
		t.Fatalf("main area should shift right of expanded sidebar: ok=%v bounds=%+v", ok, mainExpanded.Bounds)
	}
	t.Logf("sidebar motion frames: collapse=%d expand=%d", collapseFrames, expandFrames)
	assertNoShellDiagnostics(t, tt, "sidebar")
}

func TestMotionPrimaryPageTransitionAndNoInPageReplay(t *testing.T) {
	useChineseUI(t)
	a := newChinesePopulatedTestApp(t)
	a.page = pageOverview

	tt := ui.NewTester(a.view, 1280, 800)
	tt.SetLocale("zh-Hans")
	settleTester(tt)

	// 一级页面切换（总览 → 考试与考核）：触发页面入场过渡动画并正常收敛。
	if err := tt.Click(locales.NavExamHub()); err != nil {
		t.Fatalf("click exam hub nav: %v", err)
	}
	if !tt.Animating() {
		t.Fatal("expected primary page switch to trigger entrance animation (tt.Animating() == true)")
	}
	navFrames := drainAnimationFrames(t, tt, 60)
	if navFrames < 2 {
		t.Fatalf("expected multi-frame page entrance transition, got %d frames", navFrames)
	}
	if a.page != pageExams {
		t.Fatalf("page = %q, want %q", a.page, pageExams)
	}
	if tt.FrameRequested() {
		t.Fatal("settled exams page should not request extra frames")
	}

	// 同路由页内状态刷新不应重播整页入场动画。
	a.examListTypeFilter = 1
	a.bump()
	tt.Frame()
	if tt.Animating() {
		t.Fatal("same-route state bump should not replay page entrance animation")
	}
	t.Logf("page switch motion frames: overview->exams=%d", navFrames)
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

	// 设置窗口切换分类：触发右侧内容过渡动画及侧栏高亮颜色过渡并正常收敛。
	if err := tt.Click(locales.SettingsNavAppearanceShort()); err != nil {
		t.Fatalf("click appearance category: %v", err)
	}
	if !tt.Animating() {
		t.Fatal("expected settings category switch to trigger transition (tt.Animating() == true)")
	}
	frames := drainAnimationFrames(t, tt, 60)
	if frames < 2 {
		t.Fatalf("expected multi-frame settings category transition, got %d frames", frames)
	}
	if a.settingsPageID != "appearance" || !tt.HasText(locales.AppearanceTitle()) {
		t.Fatalf("settingsPageID=%q texts=%q", a.settingsPageID, tt.Texts())
	}
	if tt.FrameRequested() {
		t.Fatal("settled settings window should not request extra frames")
	}
	t.Logf("settings category switch frames: %d", frames)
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
	if !a.newCohortOpen || !tt.HasText(locales.NewCohortSubtitle()) {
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
	if a.newCohortOpen || tt.HasText(locales.NewCohortSubtitle()) {
		t.Fatalf("newCohortModal did not close: open=%v", a.newCohortOpen)
	}
	if _, ok := tt.AccessByRole(ui.RoleDialog, ""); ok {
		t.Fatal("expected RoleDialog to disappear after newCohortModal closed")
	}

	// 2. 右侧滑出抽屉打开与关闭动画（核算结果详情）。
	a.navigateTo(pageAssessments)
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

func TestMotionShellQualityBreadcrumbsAndBackRoutes(t *testing.T) {
	useChineseUI(t)
	a := newChinesePopulatedTestApp(t)
	a.page = pageQuality

	tt := ui.NewTester(a.view, 1280, 800)
	tt.SetLocale("zh-Hans")
	settleTester(tt)

	// 1. 数据质量页顶栏两级面包屑：「考试与考核 > 数据质量」，点击「考试与考核」回到考试列表。
	nav, ok := tt.AccessByRole(ui.RoleNavigation, locales.AppTitle())
	if !ok {
		t.Fatalf("missing topnav-breadcrumbs navigation landmark")
	}
	_ = nav
	link, ok := tt.AccessByRole(ui.RoleLink, locales.NavExamHub())
	if !ok {
		t.Fatalf("missing breadcrumb link %q on pageQuality, texts=%q", locales.NavExamHub(), tt.Texts())
	}
	tt.ClickAt(ui.Point{X: link.Bounds.X + link.Bounds.W/2, Y: link.Bounds.Y + link.Bounds.H/2})
	settleTester(tt)
	if a.page != pageExams || a.selectedExamID != 0 {
		t.Fatalf("clicking quality breadcrumb -> page=%q examID=%d, want pageExams/0", a.page, a.selectedExamID)
	}

	// 2. 总览 -> 准备年级资料页：顶栏展示面包屑与返回钮，点击返回回到总览。
	a.navigateTo(pageOverview)
	a.prepOpen = true
	a.bump()
	settleTester(tt)
	if _, ok := tt.AccessByRole(ui.RoleLink, locales.NavOverview()); !ok {
		t.Fatalf("missing overview breadcrumb link while prepOpen=true")
	}
	if err := tt.Click(locales.Back()); err != nil {
		t.Fatalf("click topnav back from prep wizard: %v", err)
	}
	settleTester(tt)
	if a.prepOpen || a.page != pageOverview {
		t.Fatalf("back from prep wizard failed: prepOpen=%v page=%q", a.prepOpen, a.page)
	}

	// 3. 无 importReturn 的独立导入向导页：顶栏返回钮应可用并关闭向导。
	a.navigateTo(pageImports)
	a.openImportWizard(importer.KindRoster)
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
