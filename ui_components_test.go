package main

import (
	"context"
	"fmt"
	"image/color"
	"math"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"tally/internal/fonts"
	"tally/locales"
)

func testerPending(tt *ui.Tester) bool {
	return tt.Animating() || tt.FrameRequested()
}

func componentFixtureView() {
	applyNativeTheme()
	p := uiPaletteFor()
	text := "Ada"
	password := "secret"
	number := float64(3)
	choice := "One"
	selected := 0
	ui.Column().Style(style.Padding(p.theme.Space(6)), style.Gap(p.theme.Space(3))).Children(func() {
		textField(&text, "Name", "")
		passwordField(&password, "Password", "")
		numberField(&number, 0, 10, 1, "Number")
		selectField("component-choice", &choice, []string{"One", "Two"}, "Choice")
		segmentedField(&selected, []string{"One", "Two"}, "Mode")
		labelledButton("Continue", nil, false)
	})
}

func TestDesignTokens(t *testing.T) {
	light, dark := ui.LightTheme(), ui.DarkTheme()
	if light.Background == dark.Background {
		t.Errorf("light and dark backgrounds must differ: %v", light.Background)
	}
	if light.Accent == light.AccentText {
		t.Errorf("light accent and accentText must differ: %v", light.Accent)
	}

	base := ui.Theme{FontSize: baseBodySize}
	if controlHeight(base) != 36 || controlHeightLG(base) != 36 || tableRowHeight(base) != 40 {
		t.Errorf("heights = %v/%v/%v, want 36/36/40",
			controlHeight(base), controlHeightLG(base), tableRowHeight(base))
	}
	if bodySize(base) != 14 || captionSize(base) != 13 || sectionSize(base) != 18 || titleSize(base) != 24 {
		t.Errorf("font scale = %v/%v/%v/%v, want 14/13/18/24",
			bodySize(base), captionSize(base), sectionSize(base), titleSize(base))
	}
	scaled := ui.Theme{FontSize: 21}
	if bodySize(scaled) != 21 || captionSize(scaled) != 19.5 || sectionSize(scaled) != 27 || titleSize(scaled) != 36 {
		t.Errorf("scaled font sizes = %v/%v/%v/%v, want 21/19.5/27/36",
			bodySize(scaled), captionSize(scaled), sectionSize(scaled), titleSize(scaled))
	}

	var themeFont string
	tt := ui.NewTester(func() {
		applyNativeTheme()
		ui.Effect(func() {
			themeFont = ui.Current().Theme().Font
		})
		ui.Text("Native")
	}, 200, 80)
	tt.Frame()
	if themeFont != fonts.UIFontFamily {
		t.Errorf("theme font = %q, want %q", themeFont, fonts.UIFontFamily)
	}
}

func TestComponentFixtureAtStandardSizes(t *testing.T) {
	for _, size := range []struct {
		name string
		w, h float32
	}{
		{name: "components_1280", w: 1280, h: 800},
		{name: "components_1024", w: 1024, h: 640},
	} {
		tt := ui.NewTester(componentFixtureView, size.w, size.h)
		tt.SetLocale("en")
		settleTester(tt)
		if testerPending(tt) {
			t.Fatalf("%s: view did not settle", size.name)
		}
		for _, name := range []string{"Name", "Password", "Number", "Choice"} {
			info, ok := tt.AccessNamed(name)
			if !ok {
				t.Fatalf("%s: missing accessible control %q", size.name, name)
			}
			if info.Bounds.H != 36 {
				t.Errorf("%s: %s height = %v, want 36", size.name, name, info.Bounds.H)
			}
		}
		button, ok := tt.AccessByRole(ui.RoleButton, "Continue")
		if !ok {
			t.Fatalf("%s: missing Continue button", size.name)
		}
		if button.Bounds.H != 36 {
			t.Errorf("%s: Continue height = %v, want 36", size.name, button.Bounds.H)
		}
		captureDualSnapshot(t, tt, size.name)
	}
}

func TestModalUsesStandardControls(t *testing.T) {
	open := true
	rev := ui.NewSignal(0)
	bump := func() { rev.Update(func(n int) int { return n + 1 }) }
	view := func() {
		applyNativeTheme()
		ui.Dynamic(func() {
			rev.Get()
			p := uiPaletteFor()
			ui.Column().Style(style.Padding(p.theme.Space(6))).Children(func() {
				modal(&open, modalProps{
					Title:      "Details",
					OkText:     "Apply",
					CancelText: "Dismiss",
					OnOk: func() {
						open = false
						bump()
					},
					OnClose: bump,
				}, func() {
					ui.Text("Body").Style(style.FontSize(p.theme.FontSize))
				})
			})
		})
	}

	tt := ui.NewTester(view, 1280, 800)
	tt.SetLocale("en")
	settleTester(tt)
	wantHeights := map[string]float32{
		"Close":   32,
		"Dismiss": 36,
		"Apply":   36,
	}
	for name, wantH := range wantHeights {
		info, ok := tt.AccessByRole(ui.RoleButton, name)
		if !ok {
			t.Fatalf("missing modal button %q", name)
		}
		if info.Bounds.H != wantH {
			t.Errorf("%s height = %v, want %v", name, info.Bounds.H, wantH)
		}
	}
	if !tt.HasText("Details") || !tt.HasText("Body") {
		t.Fatalf("modal content missing: %q", tt.Texts())
	}
	if err := tt.Click("Dismiss"); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if open || tt.HasText("Details") {
		t.Fatalf("modal did not close: open=%v texts=%q", open, tt.Texts())
	}
}

func TestThemeHoverAndActiveTokensDistinct(t *testing.T) {
	for _, tc := range []struct {
		name string
		th   *ui.Theme
	}{
		{"light", ui.LightTheme()},
		{"dark", ui.DarkTheme()},
	} {
		th := tc.th
		if th.Surface == th.SurfaceHover || th.SurfaceHover == th.SurfacePressed || th.Surface == th.SurfacePressed {
			t.Errorf("%s surface rest/hover/pressed must be distinct: %v / %v / %v",
				tc.name, th.Surface, th.SurfaceHover, th.SurfacePressed)
		}
		if th.Accent == th.AccentText {
			t.Errorf("%s accent and accentText must be distinct", tc.name)
		}
	}
}

func TestModalSymmetricExitAnimation(t *testing.T) {
	open := true
	rev := ui.NewSignal(0)
	bump := func() { rev.Update(func(n int) int { return n + 1 }) }
	view := func() {
		applyNativeTheme()
		ui.Dynamic(func() {
			rev.Get()
			p := uiPaletteFor()
			ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
				modal(&open, modalProps{
					Key:        "test-exit",
					Title:      "Confirm Details",
					OkText:     "Apply",
					CancelText: "Cancel",
					OnClose:    bump,
				}, func() {
					ui.Text("Modal body").Style(style.FontSize(p.theme.FontSize))
				})
			})
		})
	}
	tt := ui.NewTester(view, 800, 600)
	tt.SetLocale("en")
	settleTester(tt)
	if testerPending(tt) {
		t.Fatal("modal enter did not settle")
	}
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if open {
		t.Fatal("expected open to become false immediately on Cancel")
	}
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if tt.HasText("Confirm Details") {
		t.Fatalf("modal text remained after exit: %q", tt.Texts())
	}
	if testerPending(tt) {
		t.Fatal("modal did not settle after exit")
	}
}

func TestConfirmDangerModalFocusesCancelAndConfirms(t *testing.T) {
	open := true
	confirmed := false
	rev := ui.NewSignal(0)
	bump := func() { rev.Update(func(n int) int { return n + 1 }) }
	view := func() {
		applyNativeTheme()
		ui.Dynamic(func() {
			rev.Get()
			p := uiPaletteFor()
			ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
				confirmDangerModal(p, "test-danger", &open, "Delete item?", "Cannot be undone.", "Cancel", "Delete item", func() {
					confirmed = true
					bump()
				}, bump)
			})
		})
	}
	tt := ui.NewTester(view, 800, 600)
	tt.SetLocale("en")
	settleTester(tt)

	// Pressing Enter should trigger the non-destructive default button (Cancel), not Delete.
	tt.Key(0, ui.KeyEnter)
	settleTester(tt)
	if confirmed {
		t.Fatal("Enter triggered destructive confirm instead of Cancel")
	}
	if open {
		t.Fatal("Enter on default-focused Cancel did not close dialog")
	}

	// Reopen and explicitly click the destructive confirm button.
	open = true
	bump()
	settleTester(tt)
	if err := tt.Click("Delete item"); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if !confirmed || open {
		t.Fatalf("expected confirm=true open=false, got confirm=%v open=%v", confirmed, open)
	}
	if testerPending(tt) {
		t.Fatal("confirm danger modal did not settle after confirm")
	}
}

func TestDelayedBusySuppressesFastFlash(t *testing.T) {
	busy := ui.NewSignal(true)
	view := func() {
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			ui.Dynamic(func() {
				delayedBusy(busy.Get(), func() {
					ui.Text("Working...")
				})
			})
		})
	}
	tt := ui.NewTester(view, 400, 200)
	tt.SetLocale("en")
	tt.Frame()
	if tt.HasText("Working...") {
		t.Fatal("busy indicator flashed at t=0")
	}
	tt.Advance(100 * time.Millisecond)
	if tt.HasText("Working...") {
		t.Fatal("busy indicator flashed before 250ms threshold")
	}
	tt.Advance(200 * time.Millisecond)
	if !tt.HasText("Working...") {
		t.Fatalf("busy indicator did not appear after 300ms: %q", tt.Texts())
	}
	busy.Set(false)
	tt.Frame()
	if tt.HasText("Working...") {
		t.Fatal("busy indicator stayed visible after busy=false")
	}
}

func TestProgressBarRendersStaticallyWithoutMountAnimation(t *testing.T) {
	view := func() {
		applyNativeTheme()
		p := uiPaletteFor()
		progressBar(p, 75, "Readiness")
	}
	tt := ui.NewTester(view, 400, 120)
	tt.SetLocale("en")
	tt.Frame()
	if testerPending(tt) {
		t.Fatal("static progressBar requested animation frames on mount")
	}
	info, ok := tt.AccessByRole(ui.RoleProgress, "Readiness")
	if !ok {
		t.Fatal("missing accessible progress bar")
	}
	if info.Value != "75" && !tt.HasText("Readiness") {
		t.Fatalf("unexpected progress bar info: %+v", info)
	}
}

func TestActionToastsOnSettingsAndMainActions(t *testing.T) {
	a := newTestApp(t)
	a.settingsPageID = "subjects"
	st := ui.NewTester(a.settingsView, 760, 620)
	st.SetLocale("en")
	settleTester(st)

	a.saveSchoolSettings()
	st.Frame()
	if !st.HasText(locales.SettingsSchoolSaved()) {
		t.Fatalf("missing school saved toast: %q", st.Texts())
	}

	a.backupNow()
	st.Frame()
	if !st.HasText(locales.SettingsBackupCreated()) {
		t.Fatalf("missing backup created toast: %q", st.Texts())
	}

	a.setAcademicYear(a.academicYearStart)
	st.Frame()
	if !st.HasText(locales.SettingsAcademicYearSaved()) {
		t.Fatalf("missing academic year toast: %q", st.Texts())
	}

	a.page = pageQuality
	tt := ui.NewTester(a.view, 1280, 800)
	tt.SetLocale("en")
	settleTester(tt)
	if err := tt.Click(locales.ExamRevalidate()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText(locales.QualityRevalidatedToast()) {
		t.Fatalf("missing revalidate toast: %q", tt.Texts())
	}

	a.newCohortYear = float64(a.academicYearStart)
	a.createCohort()
	tt.Frame()
	wantCohort := fmt.Sprintf(locales.CohortCreatedToast(), a.cohortName(a.academicYearStart))
	if !tt.HasText(wantCohort) {
		t.Fatalf("missing cohort created toast %q in %q", wantCohort, tt.Texts())
	}

	a.page = pageAnalysis
	a.bump()
	a.saveCurrentView(context.Background(), "Test View")
	tt.Frame()
	a.deleteSavedView(context.Background(), a.analysisSelectedViewID)
	tt.Frame()
	if !tt.HasText(locales.ViewDeletedToast()) {
		t.Fatalf("missing delete view toast: %q", tt.Texts())
	}
}

func TestStudentDetailPanelSlideTransitionSettles(t *testing.T) {
	a := newTestApp(t)
	addCohort(t, a, 2026)
	seedStageData(t, a)
	a.page = pageStudents
	tt := ui.NewTester(a.view, 1280, 800)
	tt.SetLocale("en")
	settleTester(tt)

	a.selectStudent(a.students[0].ID)
	a.bump()
	tt.Frame()
	settleTester(tt)
	if testerPending(tt) {
		t.Fatal("student detail panel enter did not settle")
	}
	if !tt.HasText(locales.StudentDetailTitle()) {
		t.Fatalf("missing student detail title: %q", tt.Texts())
	}

	if err := tt.Click(locales.StudentCloseDetail()); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if a.studentDetailOpen || testerPending(tt) {
		t.Fatalf("student detail panel did not close/settle: open=%v pending=%v", a.studentDetailOpen, testerPending(tt))
	}
}

func TestL2SharedComponentsInteractions(t *testing.T) {
	var (
		kpiClicks    int
		returnClicks int
		dropClicks   int
		activeFilter = "all"
		filterEvents int
		drawerOpen   = false
		drawerSaved  = false
		guardOpen    = false
		guardResult  = unsavedGuardNone
	)
	rev := ui.NewSignal(0)
	bump := func() { rev.Update(func(n int) int { return n + 1 }) }
	view := func() {
		applyNativeTheme()
		ui.Dynamic(func() {
			rev.Get()
			p := uiPaletteFor()
			ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(p.theme.Space(5)), style.Gap(p.theme.Space(3))).Children(func() {
				returnContextBanner(p, "Target: 2026 Cohort Students", "Back to Overview", func() {
					returnClicks++
					bump()
				})
				ui.Row().Style(style.Width(style.Fill), style.Gap(p.theme.Space(3))).Children(func() {
					kpiCard(p, kpiCardProps{
						Key:       "students",
						Title:     "Students",
						Value:     "642",
						Subtitle:  "Active 638 · Physics 410",
						BadgeText: "Ready",
						BadgeTone: toneSuccess,
						Clickable: true,
						OnClick: func() {
							kpiClicks++
							bump()
						},
					})
					kpiCard(p, kpiCardProps{
						Key:      "classes",
						Title:    "Classes",
						Value:    "12",
						Subtitle: "All covered",
					})
				})
				filterPillBar(p, &activeFilter, []filterPillOption{
					{Key: "all", Label: "All", Count: 12, HasCount: true},
					{Key: "blocking", Label: "Blocking", Count: 3, HasCount: true},
					{Key: "warning", Label: "Warnings", Count: 9, HasCount: true},
				}, "Issue filter", func() {
					filterEvents++
					bump()
				})
				fileDropZone(p, fileDropZoneProps{
					Key:         "l2-drop",
					Title:       "Drop workbook here",
					ActiveTitle: "Release to inspect",
					Hint:        "Supports xlsx, xls, csv",
					ButtonLabel: "Choose file",
					OnClick: func() {
						dropClicks++
						bump()
					},
				})
				ui.Row().Style(style.Gap(p.theme.Space(2)), style.Align(style.Center)).Children(func() {
					deltaText(p, "+2.4", 1)
					deltaText(p, "-1.2", -1)
					deltaText(p, "0.0", 0)
					plainButton("Open drawer").OnClick(func() {
						drawerOpen = true
						bump()
					})
					plainButton("Open guard").OnClick(func() {
						guardOpen = true
						bump()
					})
					for _, glyph := range []*ui.SVG{
						iconUndo, iconUpload, iconRefresh, iconDiff,
						iconFolder, iconExternalLink, iconSliders, iconSpreadsheet,
					} {
						ui.Icon(glyph).Style(style.Width(16), style.Height(16))
					}
				})
			})

			sideDrawer(&drawerOpen, sideDrawerProps{
				Key:      "l2-drawer",
				Title:    "Score Breakdown",
				Subtitle: "Class 1 · Chinese",
				Width:    460,
			}, func() {
				ui.Text("Participant rows").Style(style.FontSize(bodySize(p.theme)))
			}, func() {
				primaryButton("Save drawer").OnClick(func() {
					drawerSaved = true
					drawerOpen = false
					bump()
				})
			}, bump)

			unsavedGuardModal(p, "l2-guard", &guardOpen, "", "", func(act unsavedGuardAction) {
				guardResult = act
				bump()
			})
		})
	}

	tt := ui.NewTester(view, 1280, 800)
	tt.SetLocale("en")
	settleTester(tt)
	if testerPending(tt) {
		t.Fatal("initial L2 fixture did not settle")
	}

	if err := tt.Click("Back to Overview"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Students"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Blocking (3)"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Choose file"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if returnClicks != 1 || kpiClicks != 1 || activeFilter != "blocking" || filterEvents != 1 || dropClicks != 1 {
		t.Fatalf("unexpected interaction counts: return=%d kpi=%d filter=%q(%d) drop=%d",
			returnClicks, kpiClicks, activeFilter, filterEvents, dropClicks)
	}

	if err := tt.Click("Open drawer"); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if !tt.HasText("Score Breakdown") || !tt.HasText("Participant rows") {
		t.Fatalf("drawer content missing: %q", tt.Texts())
	}
	if err := tt.Click("Save drawer"); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if !drawerSaved || drawerOpen || tt.HasText("Score Breakdown") || testerPending(tt) {
		t.Fatalf("drawer did not save/close/settle: saved=%v open=%v pending=%v", drawerSaved, drawerOpen, testerPending(tt))
	}

	if err := tt.Click("Open guard"); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if !tt.HasText(locales.UnsavedGuardTitle()) {
		t.Fatalf("guard modal missing title: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEnter)
	settleTester(tt)
	if guardResult != unsavedGuardStay || guardOpen {
		t.Fatalf("Enter on guard modal = %v (open=%v), want unsavedGuardStay", guardResult, guardOpen)
	}

	if err := tt.Click("Open guard"); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if err := tt.Click(locales.UnsavedGuardSave()); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if guardResult != unsavedGuardSave || guardOpen || testerPending(tt) {
		t.Fatalf("Save on guard modal = %v (open=%v pending=%v)", guardResult, guardOpen, testerPending(tt))
	}
}

func TestSyncTransferTimeoutDynamic(t *testing.T) {
	if got := syncTransferTimeout(-1); got != 60*time.Second {
		t.Fatalf("syncTransferTimeout(-1) = %v, want 60s", got)
	}
	if got := syncTransferTimeout(0); got != 60*time.Second {
		t.Fatalf("syncTransferTimeout(0) = %v, want 60s", got)
	}
	if got := syncTransferTimeout(12); got != 120*time.Second {
		t.Fatalf("syncTransferTimeout(12) = %v, want 120s", got)
	}
	if got := syncTransferTimeout(500); got != 10*time.Minute {
		t.Fatalf("syncTransferTimeout(500) = %v, want 10m", got)
	}
}

func TestSettingsSofficeCheckShowsToast(t *testing.T) {
	a := newTestApp(t)
	a.settingsPageID = "data"
	tt := ui.NewTester(a.settingsView, 760, 620)
	tt.SetLocale("en")
	settleTester(tt)

	if err := tt.Click(locales.SettingsSofficeTest()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	want := a.sofficeStatusText()
	if !tt.HasText(want) {
		t.Fatalf("expected soffice check toast %q, got texts: %q", want, tt.Texts())
	}
}

func TestSettingsDeviceNamePlaceholderLocalized(t *testing.T) {
	setFixedLocale(t, nil, "en")
	if got := locales.SettingsDeviceNamePlaceholder(); got != "Office PC" {
		t.Fatalf("en SettingsDeviceNamePlaceholder() = %q, want %q", got, "Office PC")
	}
	setFixedLocale(t, nil, "zh-Hans")
	if got := locales.SettingsDeviceNamePlaceholder(); got != "办公室电脑" {
		t.Fatalf("zh-Hans SettingsDeviceNamePlaceholder() = %q, want %q", got, "办公室电脑")
	}
}

func relativeLuminance(c style.Color) float64 {
	linear := func(v uint8) float64 {
		s := float64(v) / 255.0
		if s <= 0.03928 {
			return s / 12.92
		}
		return math.Pow((s+0.055)/1.055, 2.4)
	}
	return 0.2126*linear(c.R) + 0.7152*linear(c.G) + 0.0722*linear(c.B)
}

func contrastRatio(fg, bg style.Color) float64 {
	l1 := relativeLuminance(fg)
	l2 := relativeLuminance(bg)
	if l1 < l2 {
		l1, l2 = l2, l1
	}
	return (l1 + 0.05) / (l2 + 0.05)
}

func TestPaletteSemanticTextContrastWCAGAA(t *testing.T) {
	for _, tc := range []struct {
		name string
		th   *ui.Theme
	}{
		{name: "light", th: ui.LightTheme()},
		{name: "dark", th: ui.DarkTheme()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			th := tc.th
			if ratio := contrastRatio(th.Text, th.Background); ratio < 4.5 {
				t.Errorf("%s text on background contrast = %.2f, want >= 4.5", tc.name, ratio)
			}
			if ratio := contrastRatio(th.Text, th.Surface); ratio < 4.5 {
				t.Errorf("%s text on surface contrast = %.2f, want >= 4.5", tc.name, ratio)
			}
			if ratio := contrastRatio(th.AccentText, th.Accent); ratio < 3.0 {
				t.Errorf("%s accentText on accent contrast = %.2f, want >= 3.0", tc.name, ratio)
			}
		})
	}
}

func TestNativeComponentsAndDisabledButtons(t *testing.T) {
	var (
		checked     = true
		radioChoice = "Alpha"
		tabIndex    = 0
		comboChoice = "Math"
		collOpen    = true
		intVal      = 10
		colWidth    float32
	)
	view := func() {
		applyNativeTheme()
		p := uiPaletteFor()
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(p.theme.Space(5)), style.Gap(p.theme.Space(3))).Children(func() {
			avatarBadge(p, "AB", 32)
			scaledCheckbox(p, &checked, "Enable feature")
			scaledRadioGroup(p, &radioChoice, []string{"Alpha", "Beta"}, "Mode")
			tabBar(p, "test-tabs", &tabIndex, []string{"Overview", "Classes", "Students"}, "Sections")
			comboboxField("test-combo", &comboChoice, []string{"Chinese", "Math", "English"}, "Subject")
			collapsibleSection(p, "test-coll", &collOpen, "Advanced", func() {
				keyValueRow(p, "Total", "100")
			})
			inlineNotice(p, noticeInfo, "Inline message")
			dangerIconButton(iconTrash, "Remove row")
			intField(&intVal, 1, 50, "Count")
			primaryButton("Disabled Primary").Disabled(true)
			plainButton("Disabled Plain").Disabled(true)
			dangerButton("Disabled Danger").Disabled(true)
			colWidth = tableColWidth(80, "Header", "Sample Text", 16)
		})
	}

	tt := ui.NewTester(view, 1024, 640)
	tt.SetLocale("en")
	settleTester(tt)
	if testerPending(tt) {
		t.Fatal("new components fixture did not settle")
	}
	if colWidth < 80 {
		t.Fatalf("tableColWidth = %v, want >= 80", colWidth)
	}
	if !tt.HasText("AB") || !tt.HasText("Enable feature") || !tt.HasText("Inline message") || !tt.HasText("100") {
		t.Fatalf("missing rendered content: %q", tt.Texts())
	}
	if err := tt.Click("Classes"); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if tabIndex != 1 {
		t.Fatalf("tabIndex = %d, want 1", tabIndex)
	}
}

func TestLiquidGlassChromeAndReduceTransparency(t *testing.T) {
	a := newPopulatedTestApp(t)
	a.page = pageExams
	a.openNewExam()

	// 1. 常规 Liquid Glass 渲染：弹窗与顶栏玻璃控件在浅/深色下均稳定落帧
	ttGlass := ui.NewTester(a.view, 1280, 800)
	ttGlass.SetLocale("zh-Hans")
	settleTester(ttGlass)
	if testerPending(ttGlass) {
		t.Fatal("glass modal view did not settle")
	}
	imgGlass := ttGlass.Image()

	// 2. 开启 ReduceTransparency 后玻璃材质自动退化为不透明表面且同样稳定落帧
	ttOpaque := ui.NewTesterWith(a.view, 1280, 800, ui.TesterOptions{
		Preferences: ui.Preferences{ReduceTransparency: true},
	})
	ttOpaque.SetLocale("zh-Hans")
	settleTester(ttOpaque)
	if testerPending(ttOpaque) {
		t.Fatal("reduce-transparency modal view did not settle")
	}
	imgOpaque := ttOpaque.Image()

	if imgGlass.Bounds() != imgOpaque.Bounds() || imgGlass.Bounds().Empty() {
		t.Fatalf("unexpected image bounds: glass=%v opaque=%v", imgGlass.Bounds(), imgOpaque.Bounds())
	}
	// 确认在弹窗区域内，Liquid Glass 与 ReduceTransparency 不透明降级呈现不同的视觉像素
	diffPixels := 0
	for y := 120; y < 680; y += 8 {
		for x := 340; x < 940; x += 8 {
			if imgGlass.RGBAAt(x, y) != imgOpaque.RGBAAt(x, y) {
				diffPixels++
			}
		}
	}
	if diffPixels == 0 {
		t.Fatal("expected Liquid Glass modal to differ visually from ReduceTransparency opaque fallback")
	}

	// 3. 顶栏交互玻璃胶囊（学年切换钮与侧栏折叠钮）交互正常且稳定
	a.newExamOpen = false
	a.bump()
	settleTester(ttGlass)
	if err := ttGlass.Click(locales.SidebarToggle()); err != nil {
		t.Fatalf("click glass sidebar toggle: %v", err)
	}
	settleTester(ttGlass)
	if testerPending(ttGlass) {
		t.Fatal("glass top bar interaction did not settle")
	}
}

func TestThemeSurfaceHierarchyAndContrast(t *testing.T) {
	light := tallyLightTheme()
	dark := tallyDarkTheme()

	if light.Background == light.Surface {
		t.Fatalf("light canvas %v must differ from card surface %v", light.Background, light.Surface)
	}
	if light.Radius != uiRadiusLG || dark.Radius != uiRadiusLG {
		t.Fatalf("theme radii = %v/%v, want %v", light.Radius, dark.Radius, uiRadiusLG)
	}
	if relativeLuminance(dark.Background) >= relativeLuminance(dark.Surface) {
		t.Errorf("dark canvas (%v) must be darker than surface (%v)", dark.Background, dark.Surface)
	}
	if relativeLuminance(dark.Surface) >= relativeLuminance(dark.SurfaceHover) {
		t.Errorf("dark surface (%v) must be darker than elevated/hover (%v)", dark.Surface, dark.SurfaceHover)
	}

	for _, tc := range []struct {
		name string
		th   *ui.Theme
	}{
		{"light", light},
		{"dark", dark},
	} {
		if ratio := contrastRatio(tc.th.Text, tc.th.Background); ratio < 4.5 {
			t.Errorf("%s text on canvas contrast = %.2f, want >= 4.5", tc.name, ratio)
		}
		if ratio := contrastRatio(tc.th.Text, tc.th.Surface); ratio < 4.5 {
			t.Errorf("%s text on surface contrast = %.2f, want >= 4.5", tc.name, ratio)
		}
		if ratio := contrastRatio(tc.th.AccentText, tc.th.Accent); ratio < 3.0 {
			t.Errorf("%s accentText on accent contrast = %.2f, want >= 3.0", tc.name, ratio)
		}
	}
}

func TestInputFamilyAndButtonsUnifiedHeight(t *testing.T) {
	var (
		textVal   = "Hello"
		searchVal = ""
		passVal   = "pw"
		selectVal = "Opt A"
		comboVal  = "Math"
		dateVal   = time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
		numVal    = 4.5
		intVal    = 2
		segIdx    = 0
		tabIdx    = 0
	)
	view := func() {
		applyNativeTheme()
		p := uiPaletteFor()
		ui.Column().Style(style.Width(style.Fill), style.Padding(p.theme.Space(4)), style.Gap(p.theme.Space(2))).Children(func() {
			tabBar(p, "uni-tabs", &tabIdx, []string{"Tab A", "Tab B"}, "Tabs")
			ui.Row().Style(style.Width(style.Fill), style.Gap(p.theme.Space(2)), style.Align(style.Center)).Children(func() {
				textField(&textVal, "Text", "Enter").Style(style.Width(140))
				searchField(&searchVal, "Search", "Query").Style(style.Width(140))
				selectField("uni-sel", &selectVal, []string{"Opt A", "Opt B"}, "Select").Style(style.Width(140))
				dateField(&dateVal, "Date").Style(style.Width(140))
				comboboxField("uni-combo", &comboVal, []string{"Chinese", "Math"}, "Combo").Style(style.Width(140))
			})
			ui.Row().Style(style.Width(style.Fill), style.Gap(p.theme.Space(2)), style.Align(style.Center)).Children(func() {
				passwordField(&passVal, "Pass", "Secret")
				numberField(&numVal, 0, 10, 0.5, "Num")
				intField(&intVal, 0, 10, "Int")
				segmentedField(&segIdx, []string{"Day", "Week"}, "Period")
				plainButton("Plain")
				primaryButton("Primary")
				dangerButton("Danger")
				textButton("Ghost")
			})
		})
	}
	tt := ui.NewTester(view, 1280, 800)
	tt.SetLocale("en")
	settleTester(tt)
	if testerPending(tt) {
		t.Fatal("unified controls view did not settle")
	}
	for _, name := range []string{"Text", "Search", "Select", "Date", "Combo", "Pass", "Num", "Int", "Period", "Plain", "Primary", "Danger", "Ghost"} {
		info, ok := tt.AccessNamed(name)
		if !ok {
			t.Fatalf("missing control %q", name)
		}
		if info.Bounds.H != 36 {
			t.Errorf("%s height = %v, want 36", name, info.Bounds.H)
		}
	}
	if err := tt.Click("Tab B"); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if tabIdx != 1 {
		t.Fatalf("tabIdx = %d, want 1", tabIdx)
	}
}

func TestOverlayAndDrawerMotionAndOpaqueSurface(t *testing.T) {
	openModal := ui.NewSignal(false)
	openDrawer := ui.NewSignal(false)
	view := func() {
		applyNativeTheme()
		p := uiPaletteFor()
		// Paint a vivid blue stripe right where the sideDrawer will sit to verify zero bleed-through.
		ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill), style.Background(p.canvas)).Children(func() {
			ui.Box().Style(
				style.Position(style.Absolute),
				style.Top(0),
				style.Right(0),
				style.Width(300),
				style.Height(style.Fill),
				style.Background(style.RGB(0, 122, 255)),
			)
			ui.Row().Style(style.Padding(p.theme.Space(4)), style.Gap(p.theme.Space(2))).Children(func() {
				plainButton("Open Modal").OnClick(func() { openModal.Set(true) })
				plainButton("Open Drawer").OnClick(func() { openDrawer.Set(true) })
			})
		})
		ui.Dynamic(func() {
			mOpen := openModal.Get()
			if mOpen {
				modal(&mOpen, modalProps{
					Key:     "motion-modal",
					Title:   "Motion Modal",
					OnClose: func() { openModal.Set(false) },
				}, func() {
					ui.Text("Modal Content")
				})
			}
		})
		ui.Dynamic(func() {
			dOpen := openDrawer.Get()
			if dOpen {
				sideDrawer(&dOpen, sideDrawerProps{
					Key:   "motion-drawer",
					Title: "Opaque Drawer",
					Width: 420,
				}, func() {
					ui.Text("104.5")
				}, func() {
					plainButton("Close Drawer").OnClick(func() { openDrawer.Set(false) })
				}, func() { openDrawer.Set(false) })
			}
		})
	}

	tt := ui.NewTester(view, 1280, 800)
	tt.SetLocale("en")
	settleTester(tt)

	// 1. Modal enter & exit animation
	if err := tt.Click("Open Modal"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.Animating() {
		t.Fatal("expected modal enter to animate")
	}
	settleTester(tt)
	if err := tt.Click("Close"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.Animating() {
		t.Fatal("expected modal exit to animate")
	}
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	if tt.HasText("Motion Modal") {
		t.Fatalf("modal should be dismissed after exit duration: %q", tt.Texts())
	}

	// 2. SideDrawer enter/exit animation & opaque surface (no blue bleed-through)
	if err := tt.Click("Open Drawer"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.Animating() {
		t.Fatal("expected drawer enter to animate")
	}
	settleTester(tt)
	img := tt.Image()
	light := tallyLightTheme()
	wantPanel := color.RGBA{R: light.Surface.R, G: light.Surface.G, B: light.Surface.B, A: light.Surface.A}
	// Sample inside the right side of the drawer panel (over the underlying vivid blue box).
	gotPixel := img.RGBAAt(1100, 400)
	if gotPixel != wantPanel {
		t.Fatalf("drawer interior pixel (1100,400) = %v, want opaque panel surface %v (no bleed-through)", gotPixel, wantPanel)
	}
	if err := tt.Click("Close Drawer"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.Animating() {
		t.Fatal("expected drawer exit to animate")
	}
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	if tt.HasText("Opaque Drawer") {
		t.Fatalf("drawer should be dismissed after exit duration: %q", tt.Texts())
	}
}
