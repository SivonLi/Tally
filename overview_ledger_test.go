package main

import (
	"context"
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"

	"tally/internal/store"
	"tally/locales"
)

func TestOverviewLiveLedgerPopulatedAndNavigation(t *testing.T) {
	a := newPopulatedTestApp(t)
	a.page = pageOverview
	a.reloadSchoolOverview(context.Background())

	tt := ui.NewTester(a.view, 1280, 800)
	tt.SetLocale("en")
	settleTester(tt)

	// 验证总览驾驶舱显示在读年级态势卡、教师占用统计、近期考试与待办提醒。
	for _, want := range []string{
		locales.OverviewActiveCohortsTitle(),
		locales.OverviewOccupancyTitle(),
		locales.OverviewOccupancySingle(),
		locales.OverviewRecentExamsTitle(),
		locales.OverviewRemindersTitle(),
		locales.OverviewEnterCohort(),
	} {
		if !tt.HasText(want) {
			t.Fatalf("overview ledger missing %q in %q", want, tt.Texts())
		}
	}
	if tt.HasText("Continue setup") {
		t.Fatalf("legacy onboarding button should not appear on overview: %q", tt.Texts())
	}

	// 点击「单届在任」占用 KPI 卡片跳转到教师档案并预选筛选状态。
	if err := tt.Click(locales.OverviewOccupancySingle()); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if a.page != pageFaculty || a.teacherOccupancyFilter != store.TeacherStatusActiveSingle {
		t.Fatalf("clicking Single cohort KPI -> page=%q filter=%q", a.page, a.teacherOccupancyFilter)
	}

	// 回到总览，点击年级态势卡「进入年级档案」跳转到年级详情页。
	a.navigateTo(pageOverview)
	settleTester(tt)
	if err := tt.Click(locales.OverviewEnterCohort()); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if a.page != pageCohorts || !a.cohortDetailOpen {
		t.Fatalf("clicking Enter cohort -> page=%q detailOpen=%v", a.page, a.cohortDetailOpen)
	}
}

func TestOverviewMissingDataAlertsJumpToImportWithReturn(t *testing.T) {
	a := newTestApp(t)
	addCohort(t, a, 2026)
	a.page = pageOverview
	a.reloadSchoolOverview(context.Background())

	tt := ui.NewTester(a.view, 1280, 800)
	tt.SetLocale("en")
	settleTester(tt)

	wantReminder := fmt.Sprintf(locales.OverviewReminderCohortSetup(), a.cohortName(2026), locales.CohortTabStudents())
	if !tt.HasText(wantReminder) {
		t.Fatalf("expected missing students reminder %q in %q", wantReminder, tt.Texts())
	}
	if err := tt.Click(wantReminder); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if a.page != pageCohorts || !a.cohortDetailOpen || a.cohortDetailTab != 2 {
		t.Fatalf("clicking missing students reminder -> page=%q detail=%v tab=%d",
			a.page, a.cohortDetailOpen, a.cohortDetailTab)
	}
}

func TestOverviewFirstGuideAndIncompletePrepCTA(t *testing.T) {
	a := newTestApp(t)
	a.page = pageOverview
	a.reloadSchoolOverview(context.Background())

	tt := ui.NewTester(a.view, 960, 720)
	tt.SetLocale("en")
	settleTester(tt)

	// 0 个年级时展示简洁首次引导并隐藏全 0 教师占用卡与进度正常绿勾
	for _, want := range []string{
		locales.OverviewFirstGuideTitle(),
		locales.OverviewFirstGuideStep1(),
		locales.OverviewFirstGuideStep2(),
		locales.OverviewFirstGuideStep3(),
	} {
		if !tt.HasText(want) {
			t.Fatalf("empty overview missing %q in %q", want, tt.Texts())
		}
	}
	if tt.HasText(locales.OverviewOccupancyTitle()) || tt.HasText(locales.OverviewRemindersClear()) {
		t.Fatalf("empty overview should hide occupancy and clear check: %q", tt.Texts())
	}

	// 新建年级后基础数据未齐备期间，主按钮显示「继续准备数据」并直达缺失项
	addCohort(t, a, 2026)
	a.reloadSchoolOverview(context.Background())
	settleTester(tt)
	if !tt.HasText(locales.OverviewContinuePrepBtn()) {
		t.Fatalf("expected %q CTA when cohort prep is incomplete, texts=%q", locales.OverviewContinuePrepBtn(), tt.Texts())
	}
	wantClassAlert := fmt.Sprintf(locales.OverviewReminderCohortSetup(), a.cohortName(2026), locales.CohortTabClasses())
	if !tt.HasText(wantClassAlert) {
		t.Fatalf("expected missing class alert %q in %q", wantClassAlert, tt.Texts())
	}
}
