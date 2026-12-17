package main

import (
	"context"
	"testing"

	"github.com/egoist/mygo/ui"

	"tally/locales"
)

func TestOverviewLiveLedgerPopulatedAndNavigation(t *testing.T) {
	a := newPopulatedTestApp(t)
	a.page = pageOverview
	a.reloadSchoolOverview(context.Background())

	tt := ui.NewTester(a.view, 1280, 800)
	tt.SetLocale("en")
	settleTester(tt)

	// 验证总览仅展示精简后的在读年级列表与近期考试，不再堆砌教师占用进度条、KPI 卡片与提醒墙。
	for _, want := range []string{
		locales.OverviewActiveCohortsTitle(),
		locales.OverviewRecentExamsTitle(),
	} {
		if !tt.HasText(want) {
			t.Fatalf("overview missing %q in %q", want, tt.Texts())
		}
	}
	for _, removed := range []string{
		locales.OverviewOccupancyTitle(),
		locales.OverviewRemindersTitle(),
	} {
		if tt.HasText(removed) {
			t.Fatalf("removed slop section %q still present on overview: %q", removed, tt.Texts())
		}
	}

	// 点击在读年级行直接进入年级详情。
	cohortLabel := a.sidebarCohortLabel(a.cohorts[0])
	if err := tt.Click(cohortLabel); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if a.page != pageCohorts || !a.cohortDetailOpen {
		t.Fatalf("clicking cohort row -> page=%q detailOpen=%v", a.page, a.cohortDetailOpen)
	}
}

func TestOverviewEmptyStateQuickInit(t *testing.T) {
	a := newTestApp(t)
	a.page = pageOverview
	a.reloadSchoolOverview(context.Background())

	tt := ui.NewTester(a.view, 960, 720)
	tt.SetLocale("en")
	settleTester(tt)

	if !tt.HasText(locales.OverviewFirstGuideStep1()) || !tt.HasText(locales.OverviewQuickInitBtn()) {
		t.Fatalf("empty overview missing quick init controls in %q", tt.Texts())
	}
	if tt.HasText(locales.OverviewOccupancyTitle()) || tt.HasText(locales.OverviewRemindersClear()) {
		t.Fatalf("empty overview should not show occupancy/reminders: %q", tt.Texts())
	}
}
