package main

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"tally/internal/store"
	"tally/locales"
)

func TestNewCohortModalKeepG3Option(t *testing.T) {
	a := newTestApp(t)
	a.page = pageOverview
	tt := ui.NewTester(a.view, 1280, 800)
	tt.SetLocale("en")
	tt.Frame()

	a.openNewCohort()
	tt.Frame()
	if tt.HasText(locales.CohortCreateKeepG3Option()) {
		t.Fatal("在读级不应出现保留高三选项")
	}

	a.newCohortYear = float64(a.academicYearStart - 5)
	a.bump()
	tt.Frame()
	if !tt.HasText(locales.CohortCreateKeepG3Option()) {
		t.Fatalf("往届级应显示保留高三选项：%q", tt.Texts())
	}
	if err := tt.Click(locales.CohortCreateKeepG3Option()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.newCohortKeepG3 {
		t.Fatal("点击后应勾选保留高三")
	}
	if err := tt.Click(locales.CohortCreate()); err != nil {
		t.Fatal(err)
	}
	if a.newCohortOpen || a.newCohortError != "" {
		t.Fatalf("创建失败：open=%v error=%q", a.newCohortOpen, a.newCohortError)
	}
	cohort := a.selectedCohort()
	if cohort == nil || cohort.CurrentPhase != store.PhaseG3 || cohort.GraduatedAt != nil {
		t.Fatalf("创建的往届级应保留为高三在读：%+v", cohort)
	}
	if a.newCohortKeepG3 {
		t.Fatal("创建后应重置勾选状态")
	}
}
