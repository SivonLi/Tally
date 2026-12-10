package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// assertAccessibleWithin 检查可访问元素都在窗口范围内，并跳过滚动区外的元素。
func assertAccessibleWithin(t *testing.T, tt *ui.Tester, width, height float32) {
	t.Helper()
	all := tt.AccessAll()
	var scrolls []ui.Rect
	for _, info := range all {
		if info.Role == ui.RoleScroll && info.Bounds.W > 0 && info.Bounds.H > 0 {
			scrolls = append(scrolls, info.Bounds)
		}
	}
	inScroll := func(box ui.Rect) bool {
		cx := box.X + box.W/2
		for _, s := range scrolls {
			if cx >= s.X-1 && cx <= s.X+s.W+1 && box.Y >= s.Y-1 && box.Y <= s.Y+s.H+1 {
				return true
			}
		}
		return false
	}
	for _, info := range all {
		if info.Offscreen || info.Bounds.W <= 0 || info.Bounds.H <= 0 {
			continue
		}
		box := info.Bounds
		if box.X < -0.5 || box.X+box.W > width+0.5 || box.Y < -0.5 {
			t.Errorf("%v %q 超出窗口：%+v", info.Role, info.Name, box)
			continue
		}
		if box.Y+box.H > height+0.5 && !inScroll(box) {
			t.Errorf("%v %q 超出窗口：%+v", info.Role, info.Name, box)
		}
	}
}

func TestThirdBatchNavigationHeights(t *testing.T) {
	a := newPopulatedTestApp(t)
	a.page = pageOverview
	tt := ui.NewTester(a.view, 1280, 800)
	tt.SetLocale("en")
	tt.Frame()
	nav, ok := tt.AccessByRole(ui.RoleButton, "Overview")
	if !ok {
		t.Fatal("找不到主导航 Overview")
	}
	if nav.Bounds.H != 36 {
		t.Fatalf("主导航行高 = %v，期望 36", nav.Bounds.H)
	}

	a.settingsPageID = "sync"
	settings := ui.NewTester(a.settingsView, 760, 620)
	settings.SetLocale("en")
	settings.Frame()
	item, ok := settings.AccessByRole(ui.RoleButton, "Subjects")
	if !ok {
		t.Fatal("找不到设置导航 Subjects")
	}
	if item.Bounds.H != 36 {
		t.Fatalf("设置导航行高 = %v，期望 36", item.Bounds.H)
	}
}

func TestThirdBatchTableRowHeights(t *testing.T) {
	if h := tableRowHeight(ui.Theme{FontSize: baseBodySize}); h != 40 {
		t.Fatalf("tableRowHeight = %v，期望 40", h)
	}
	a := newPopulatedTestApp(t)
	render := func(page pageID) *ui.Tester {
		a.page = page
		tt := ui.NewTester(a.view, 1280, 800)
		tt.SetLocale("en")
		tt.Frame()
		return tt
	}

	a.openCohortDetail(a.cohorts[0].ID)
	a.cohortDetailTab = 2
	a.cohortStudentsSubTab = 0
	if tt := render(pageCohorts); len(tt.AccessAll()) == 0 {
		t.Fatal("年级学生表未渲染")
	}

	a.cohortDetailTab = 1
	a.cohortDangerState().classView = 2
	if tt := render(pageCohorts); len(tt.AccessAll()) == 0 {
		t.Fatal("年级基线表未渲染")
	}

	render(pageStudents)
	render(pageFaculty)
	render(pageBaseline)

	for tab := range 3 {
		a.assessmentResultTab = tab
		render(pageAssessments)
	}

	a.selectExam(a.exams[0].ID)
	for _, tab := range []int{0, 1, 3} {
		a.examTab = tab
		render(pageExams)
	}
}

func TestThirdBatchPlanControlHeights(t *testing.T) {
	a := newTestApp(t)
	a.page = pagePlans
	tt := ui.NewTester(a.view, 1280, 800)
	tt.SetLocale("en")
	settleTester(tt)

	field, ok := tt.AccessByRole(ui.RoleTextField, "Plan name")
	if !ok {
		t.Fatal("找不到 Plan name 输入框")
	}
	if field.Bounds.H != 40 {
		t.Fatalf("Plan name 高度 = %v，期望 40", field.Bounds.H)
	}
	save, ok := tt.AccessByRole(ui.RoleButton, "Update current plan")
	if !ok {
		t.Fatal("找不到页面级保存按钮")
	}
	if save.Bounds.H != 40 {
		t.Fatalf("页面级 Save 高度 = %v，期望 40", save.Bounds.H)
	}
}
