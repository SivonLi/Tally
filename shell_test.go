package main

import (
	"context"
	"errors"
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/sqlite"
	"github.com/egoist/mygo/ui"

	"tally/internal/school"
	"tally/internal/store"
	"tally/locales"
)

func addCohort(t *testing.T, a *app, year int) {
	t.Helper()
	a.openNewCohort()
	a.newCohortYear = float64(year)
	a.createCohort()
	if a.newCohortError != "" {
		t.Fatal(a.newCohortError)
	}
}

func TestOverviewEmptyStateAndCohortCreation(t *testing.T) {
	a := newTestApp(t)
	a.page = pageOverview
	tt := ui.NewTester(a.view, 1280, 800)
	tt.SetLocale("en")
	tt.Frame()
	if !tt.HasText(locales.OverviewFirstGuideTitle()) || !tt.HasText(locales.OverviewQuickInitBtn()) {
		t.Fatalf("texts = %q", tt.Texts())
	}
	if err := tt.Click(locales.OverviewCustomCohortBtn()); err != nil {
		t.Fatal(err)
	}
	if !a.newCohortOpen {
		t.Fatal("new cohort dialog not open")
	}
	tt.Frame()
	if err := tt.Click("Create cohort"); err != nil {
		t.Fatal(err)
	}
	if a.newCohortOpen {
		t.Fatal("new cohort dialog still open")
	}
	if len(a.cohorts) != 1 || a.cohorts[0].EnrollmentYear != 2026 {
		t.Fatalf("cohorts = %+v", a.cohorts)
	}
	if a.selectedCohort() == nil {
		t.Fatal("no selected cohort")
	}
	tt.Frame()
	for _, text := range []string{
		"2026 cohort",
		"Class of 2029 · 2026-2027 academic year",
		"Grade 10",
		fmt.Sprintf(locales.OverviewReminderCohortSetup(), a.cohortName(2026), locales.CohortTabStudents()),
	} {
		if !tt.HasText(text) {
			t.Errorf("missing %q in %q", text, tt.Texts())
		}
	}
	if len(a.cohortStages) != 1 || a.cohortStages[0].GradeLevel != "g1" {
		t.Fatalf("stages = %+v", a.cohortStages)
	}
}

func TestStageAdvancesWithAcademicYear(t *testing.T) {
	a := newTestApp(t)
	a.page = pageOverview
	addCohort(t, a, 2026)
	cohortID := a.selectedCohort().ID
	if _, err := a.store.PromoteCohort(context.Background(), cohortID, store.PromoteInput{
		ToPhase:             store.PhaseG2,
		ToAcademicYearStart: 2027,
		Mode:                store.PromoteDirect,
	}); err != nil {
		t.Fatal(err)
	}
	a.setAcademicYear(2027)
	if a.settingsError != "" {
		t.Fatal(a.settingsError)
	}
	tt := ui.NewTester(a.view, 1280, 800)
	tt.SetLocale("en")
	tt.Frame()
	for _, text := range []string{
		"2026 cohort",
		"Class of 2029 · 2027-2028 academic year",
		"Grade 11",
	} {
		if !tt.HasText(text) {
			t.Errorf("missing %q in %q", text, tt.Texts())
		}
	}
	if len(a.cohortStages) != 2 {
		t.Fatalf("stages = %+v", a.cohortStages)
	}
	year, err := a.store.CurrentAcademicYear(context.Background(), 0)
	if err != nil {
		t.Fatal(err)
	}
	if year != 2027 {
		t.Fatalf("saved year = %d", year)
	}
}

func TestCohortSwitcher(t *testing.T) {
	a := newTestApp(t)
	a.page = pageCohorts
	addCohort(t, a, 2025)
	addCohort(t, a, 2026)
	tt := ui.NewTester(a.view, 1280, 800)
	tt.SetLocale("en")
	tt.Frame()
	if !tt.HasText("2025 cohort") || !tt.HasText("2026 cohort") {
		t.Fatalf("cohorts list missing items: %q", tt.Texts())
	}
	if err := tt.Click("2025 cohort"); err != nil {
		t.Fatal(err)
	}
	cohort := a.selectedCohort()
	if cohort == nil || cohort.EnrollmentYear != 2025 || !a.cohortDetailOpen {
		t.Fatalf("selected cohort = %+v detailOpen=%v", cohort, a.cohortDetailOpen)
	}
	tt.Frame()
	if !tt.HasText("Class of 2028") || !tt.HasText("Grade 11 (2026-2027)") {
		t.Errorf("texts = %q", tt.Texts())
	}
}

func TestCohortSwitcherHiddenWithoutCohorts(t *testing.T) {
	a := newTestApp(t)
	a.page = pageOverview
	tt := ui.NewTester(a.view, 1280, 800)
	tt.SetLocale("en")
	tt.Frame()
	if _, ok := tt.Find("Current cohort"); ok {
		t.Error("the cohort switcher shows without a cohort")
	}
	if !tt.HasText(locales.OverviewFirstGuideTitle()) {
		t.Errorf("texts = %q", tt.Texts())
	}
}

func TestStageHistorySwitching(t *testing.T) {
	a := newTestApp(t)
	addCohort(t, a, 2026)
	cohortID := a.selectedCohort().ID
	if _, err := a.store.PromoteCohort(context.Background(), cohortID, store.PromoteInput{
		ToPhase:             store.PhaseG2,
		ToAcademicYearStart: 2027,
		Mode:                store.PromoteDirect,
	}); err != nil {
		t.Fatal(err)
	}
	a.reloadCohorts(context.Background())
	a.selectedStageID = 0
	a.openCohortDetail(cohortID)
	a.page = pageCohorts
	tt := ui.NewTester(a.view, 1280, 800)
	tt.SetLocale("en")
	tt.Frame()
	stageG2Label := fmt.Sprintf(locales.StageOption(), a.stageName("g2"), school.AcademicYearLabel(2027))
	if err := tt.Click(stageG2Label); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	stageG1Label := fmt.Sprintf(locales.StageOption(), a.stageName("g1"), school.AcademicYearLabel(2026))
	if err := tt.Click(stageG1Label); err != nil {
		t.Fatal(err)
	}
	stage := a.selectedStage()
	if stage == nil || stage.GradeLevel != "g1" {
		t.Fatalf("stage = %+v", stage)
	}
	tt.Frame()
	if !tt.HasText(locales.StageReadOnly()) {
		t.Errorf("texts = %q", tt.Texts())
	}
}

func TestSettingsWindowCategories(t *testing.T) {
	a := newTestApp(t)
	tt := ui.NewTester(a.settingsView, 800, 620)
	tt.SetLocale("en")
	tt.Frame()
	for _, text := range []string{
		locales.SettingsNavSchoolShort(),
		locales.SettingsSubjects(),
		locales.SettingsData(),
		locales.SettingsNavAppearanceShort(),
	} {
		if !tt.HasText(text) {
			t.Errorf("missing %q in %q", text, tt.Texts())
		}
	}
	if err := tt.Click(locales.SettingsNavAppearanceShort()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText(locales.AppearanceTitle()) || !tt.HasText(locales.LanguageLabel()) {
		t.Errorf("texts = %q", tt.Texts())
	}
}

// 设置窗口与主窗口一致：采用 MyGo 原生深色主题画布与实底语义侧栏（Surface），在常规与减少透明度模式下保持一致层次。
func TestSettingsWindowUsesBlackAndMaterial(t *testing.T) {
	a := newTestApp(t)
	tt := ui.NewTester(a.settingsView, 760, 620)
	tt.SetLocale("en")
	tt.SetDark(true)
	tt.Frame()
	tt.Advance(2 * time.Second)
	tt.Frame()
	img := tt.Image()
	dark := ui.DarkTheme()
	wantBg := color.RGBA{R: dark.Background.R, G: dark.Background.G, B: dark.Background.B, A: dark.Background.A}
	wantSidebar := color.RGBA{R: dark.Surface.R, G: dark.Surface.G, B: dark.Surface.B, A: dark.Surface.A}
	if got := img.RGBAAt(600, 400); got != wantBg {
		t.Fatalf("content background = %v, want dark theme background %v", got, wantBg)
	}
	if got := img.RGBAAt(40, 400); got != wantSidebar {
		t.Fatalf("sidebar background = %v, want dark theme surface %v (differs from canvas %v)", got, wantSidebar, wantBg)
	}
	if _, ok := tt.Find("Subjects"); !ok {
		t.Errorf("texts = %q", tt.Texts())
	}

	// 开启 ReduceTransparency 时侧栏同样使用实底 dark.Surface。
	ttOpaque := ui.NewTesterWith(a.settingsView, 760, 620, ui.TesterOptions{
		Dark:        true,
		Preferences: ui.Preferences{ReduceTransparency: true},
	})
	ttOpaque.SetLocale("en")
	ttOpaque.Frame()
	ttOpaque.Advance(2 * time.Second)
	ttOpaque.Frame()
	if got := ttOpaque.Image().RGBAAt(40, 400); got != wantSidebar {
		t.Fatalf("reduce-transparency sidebar background = %v, want dark theme surface %v", got, wantSidebar)
	}
}

func TestAppearanceSwitchPersists(t *testing.T) {
	a := newTestApp(t)
	a.settingsPageID = "appearance"
	tt := ui.NewTester(a.settingsView, 760, 620)
	tt.SetLocale("en")
	tt.Frame()
	if err := tt.Click("Dark"); err != nil {
		t.Fatal(err)
	}
	if a.appearance != store.AppearanceDark {
		t.Fatalf("appearance = %q", a.appearance)
	}
	saved, err := a.store.Appearance(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if saved != store.AppearanceDark {
		t.Fatalf("saved appearance = %q", saved)
	}
	tt.Frame()
	if err := tt.Click("Light"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("System"); err != nil {
		t.Fatal(err)
	}
}

func TestClampWindowSizeAndResponsiveSidebar(t *testing.T) {
	w, h := clampWindowSize(1280, 800, 880, 540, mygo.Rectangle{Width: 1024, Height: 600})
	if w != 1024 || h != 600 {
		t.Fatalf("clampWindowSize = (%d, %d), want (1024, 600)", w, h)
	}

	a := newTestApp(t)
	a.page = pageOverview
	tt := ui.NewTester(a.view, 880, 540)
	tt.SetLocale("en")
	tt.Frame()
	if tt.HasText(locales.NavDataImport()) {
		t.Fatalf("compact sidebar should hide nav items on <1040 window, texts=%q", tt.Texts())
	}
	if err := tt.Click(locales.SidebarToggle()); err != nil {
		t.Fatalf("clicking sidebar toggle failed: %v", err)
	}
	tt.Frame()
	expandedBox, ok := tt.Find(locales.NavDataImport())
	if !ok || expandedBox.W <= 64 {
		t.Fatalf("expanded sidebar nav item box = %+v (ok=%v), want width > 64", expandedBox, ok)
	}
}

func TestSettingsSubjectsErrorAndUnsavedGuard(t *testing.T) {
	a := newTestApp(t)
	a.settingsPageID = "subjects"
	a.settingsError = "subject save error"
	tt := ui.NewTester(a.settingsView, 800, 620)
	tt.SetLocale("en")
	tt.Frame()
	if !tt.HasText("subject save error") {
		t.Fatalf("expected settingsError on subjects page, texts=%q", tt.Texts())
	}

	// 修改学科草稿后切换分类应触发未保存确认弹窗
	a.subjectDrafts[0].Name = "Edited Subject"
	if err := tt.Click(locales.SettingsData()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.settingsGuardOpen || !tt.HasText(locales.SettingsUnsavedTitle()) {
		t.Fatalf("expected unsaved guard dialog, guardOpen=%v texts=%q", a.settingsGuardOpen, tt.Texts())
	}
}

func TestShellExamHubDefaultPageWhenNoPendingAssessment(t *testing.T) {
	a := newTestApp(t)
	a.page = pageOverview
	tt := ui.NewTester(a.view, 1280, 800)
	tt.SetLocale("en")
	tt.Frame()
	if err := tt.Click(locales.SidebarExamsAll()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.page != pageExams {
		t.Fatalf("expected clicking Exam Hub without pending assessments to open pageExams, got %q", a.page)
	}
}

func TestSidebarNavigationToDataPages(t *testing.T) {
	a := newTestApp(t)
	a.page = pageOverview
	tt := ui.NewTester(a.view, 1280, 800)
	tt.SetLocale("en")
	tt.Frame()
	if err := tt.Click(locales.NavDataImport()); err != nil {
		t.Fatal(err)
	}
	if a.page != pageImports {
		t.Fatalf("page = %q, want %q", a.page, pageImports)
	}
	tt.Frame()
	if err := tt.Click(locales.NavTeachers()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.page != pageFaculty || !tt.HasText(locales.TeachersDirectoryTitle()) {
		t.Fatalf("page = %q texts = %q", a.page, tt.Texts())
	}
	if err := tt.Click(locales.NavSettings()); err != nil {
		t.Fatal(err)
	}
	settings := ui.NewTester(a.settingsView, 760, 620)
	settings.SetLocale("en")
	settings.Frame()
	if !settings.HasText("School and academic year") {
		t.Errorf("texts = %q", settings.Texts())
	}
	settings.Frame()
	if err := settings.Click("Data"); err != nil {
		t.Fatal(err)
	}
	settings.Frame()
	if !settings.HasText(a.dataDir) {
		t.Errorf("texts = %q", settings.Texts())
	}
	if err := tt.Click("Help"); err != nil {
		t.Fatal(err)
	}
	if a.page != pageHelp {
		t.Fatalf("page = %q", a.page)
	}
	if !tt.HasText("Import guide") || !tt.HasText("Entry scores (baseline)") {
		t.Errorf("texts = %q", tt.Texts())
	}
}

func TestSettingsChangesAcademicYear(t *testing.T) {
	a := newTestApp(t)
	tt := ui.NewTester(a.settingsView, 760, 620)
	tt.SetLocale("en")
	tt.Frame()
	if err := tt.Click("2026-2027 academic year"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("2027-2028 academic year"); err != nil {
		t.Fatal(err)
	}
	if a.academicYearStart != 2027 {
		t.Fatalf("academic year = %d", a.academicYearStart)
	}
	if a.settingsError != "" {
		t.Fatal(a.settingsError)
	}
}

func TestShellAtMinimumSize(t *testing.T) {
	a := newTestApp(t)
	a.page = pageOverview
	addCohort(t, a, 2026)
	tt := ui.NewTester(a.view, 1024, 640)
	tt.SetLocale("en")
	tt.Frame()
	for _, text := range []string{
		"Overview",
		"2026 cohort",
		"Class of 2029 · 2026-2027 academic year",
		locales.OverviewActiveCohortsTitle(),
		locales.OverviewOccupancyTitle(),
	} {
		box, ok := tt.Find(text)
		if !ok {
			t.Fatalf("missing box for %q", text)
		}
		if box.W <= 0 || box.H <= 0 {
			t.Fatalf("%q has no visible area: %+v", text, box)
		}
		if box.X < 0 || box.Y < 0 || box.X+box.W > 1024 || box.Y+box.H > 640 {
			t.Fatalf("%q is outside the window: %+v", text, box)
		}
	}
}

func TestDarkThemeShell(t *testing.T) {
	a := newTestApp(t)
	a.page = pageOverview
	addCohort(t, a, 2026)
	tt := ui.NewTester(a.view, 1280, 800)
	tt.SetLocale("en")
	tt.SetDark(true)
	tt.Frame()
	for _, text := range []string{
		"Overview",
		"2026 cohort",
		locales.OverviewOccupancyTitle(),
		locales.OverviewRecentExamsTitle(),
	} {
		if !tt.HasText(text) {
			t.Errorf("missing %q in %q", text, tt.Texts())
		}
	}
}

func TestDuplicateCohortShowsError(t *testing.T) {
	a := newTestApp(t)
	a.page = pageOverview
	addCohort(t, a, 2026)
	a.openNewCohort()
	a.newCohortYear = 2026
	a.createCohort()
	if a.newCohortError == "" {
		t.Fatal("duplicate cohort was accepted")
	}
	if want := fmt.Sprintf(locales.In("en").CohortExists(), 2026); a.newCohortError != want {
		t.Fatalf("error = %q", a.newCohortError)
	}
}

func TestLoadDefaultsToOverviewAndDerivesLegacyCohort(t *testing.T) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("locate test file")
	}
	scratch := filepath.Join(filepath.Dir(file), ".scratch")
	if err := os.MkdirAll(scratch, 0o755); err != nil {
		t.Fatal(err)
	}
	dir, err := os.MkdirTemp(scratch, "shell-load-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(dir); err != nil {
			t.Errorf("remove test directory: %v", err)
		}
	})
	ctx := context.Background()
	path := filepath.Join(dir, "tally.db")
	// 验证旧版库结构（如含 batches 表）会被清晰拒绝，不做旧迁移。
	legacyDB, err := sqlite.Open(ctx, path, sqlite.OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := legacyDB.Execute(ctx, `CREATE TABLE batches (id INTEGER PRIMARY KEY)`); err != nil {
		t.Fatal(err)
	}
	if err := legacyDB.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Open(ctx, path); !errors.Is(err, store.ErrIncompatibleDatabase) {
		t.Fatalf("expected ErrIncompatibleDatabase, got %v", err)
	}

	// 新建干净库并创建年级，验证应用正常启动。
	cleanPath := filepath.Join(dir, "clean")
	opened, err := store.Open(ctx, filepath.Join(cleanPath, "tally.db"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := opened.CreateCohort(ctx, 2026, 2026); err != nil {
		t.Fatal(err)
	}
	if err := opened.Close(); err != nil {
		t.Fatal(err)
	}
	a := &app{dataDir: cleanPath, language: "en"}
	a.now = func() time.Time { return time.Date(2026, time.November, 19, 12, 0, 0, 0, time.Local) }
	a.load()
	if a.loadError != "" {
		t.Fatal(a.loadError)
	}
	t.Cleanup(func() {
		if err := a.store.Close(); err != nil {
			t.Errorf("close store: %v", err)
		}
	})
	if a.page != pageOverview {
		t.Fatalf("page = %q", a.page)
	}
	if a.academicYearStart != 2026 {
		t.Fatalf("academic year = %d", a.academicYearStart)
	}
	if len(a.cohorts) != 1 || a.cohorts[0].EnrollmentYear != 2026 {
		t.Fatalf("cohorts = %+v", a.cohorts)
	}
	if len(a.schoolOverview.ActiveCohorts) != 1 || a.schoolOverview.ActiveCohorts[0].Cohort.CurrentPhase != "g1" {
		t.Fatalf("active cohorts = %+v", a.schoolOverview.ActiveCohorts)
	}
}

func TestSidebarItemsHaveVerticalSpacing(t *testing.T) {
	t.Setenv("MYGO_LOCALE", "zh-Hans")
	a := newTestApp(t)
	a.language = "zh-Hans"
	addCohort(t, a, 2026)

	tt := ui.NewTester(a.view, 1280, 800)
	tt.SetLocale("zh-Hans")
	settleTester(tt)

	assertGap := func(tester *ui.Tester, upperLabel, lowerLabel string) {
		t.Helper()
		upper, ok := tester.AccessByRole(ui.RoleButton, upperLabel)
		if !ok {
			t.Fatalf("missing button %q", upperLabel)
		}
		lower, ok := tester.AccessByRole(ui.RoleButton, lowerLabel)
		if !ok {
			t.Fatalf("missing button %q", lowerLabel)
		}
		gap := lower.Bounds.Y - (upper.Bounds.Y + upper.Bounds.H)
		if gap < 3.5 {
			t.Fatalf("vertical gap between %q and %q = %.1f DIP, want >= 4 DIP", upperLabel, lowerLabel, gap)
		}
	}

	assertGap(tt, locales.NavOverview(), locales.NavDataImport())
	assertGap(tt, locales.SidebarExamsAll(), locales.ExamHubTabAnalysis())
	assertGap(tt, locales.ExamHubTabAnalysis(), locales.NavPlans())
	assertGap(tt, locales.NavSettings(), locales.NavHelp())

	stt := ui.NewTester(a.settingsView, 800, 620)
	stt.SetLocale("zh-Hans")
	settleTester(stt)
	assertGap(stt, locales.SettingsNavSchoolShort(), locales.SettingsSubjects())
	assertGap(stt, locales.SettingsSubjects(), locales.SettingsData())
}
