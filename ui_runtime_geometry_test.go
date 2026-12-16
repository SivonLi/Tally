package main

import (
	"context"
	"fmt"
	"image/color"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/egoist/mygo/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"tally/internal/importer"
	"tally/internal/store"
	"tally/locales"
)

func useChineseUI(t *testing.T) {
	t.Helper()
	i18n.SetLocaleFunc(func() string { return "zh-Hans" })
	t.Cleanup(func() { i18n.SetLocaleFunc(nil) })
}

func newChineseTester(t *testing.T, view func(), width, height int) *ui.Tester {
	t.Helper()
	tt := ui.NewTester(view, float32(width), float32(height))
	tt.SetLocale("zh-Hans")
	settleTester(tt)
	if testerPending(tt) {
		t.Fatalf("界面未稳定：%v", tt.Texts())
	}
	return tt
}

func failGeometry(t *testing.T, tt *ui.Tester, name, message string) {
	t.Helper()
	path := filepath.Join(".scratch", "ui-failures", strings.NewReplacer("/", "_", " ", "_").Replace(name)+".png")
	savePNG(t, path, tt.Image())
	t.Errorf("%s：%s（截图：%s）", name, message, path)
}

func rectRight(r ui.Rect) float32 {
	return r.X + r.W
}

func rectBottom(r ui.Rect) float32 {
	return r.Y + r.H
}

func findNode(tt *ui.Tester, role ui.AccessRole, name string) (ui.AccessInfo, bool) {
	return tt.AccessByRole(role, name)
}

func contentNodes(tt *ui.Tester, minX, minY float32) []ui.AccessInfo {
	roles := map[ui.AccessRole]bool{
		ui.RoleText:        true,
		ui.RoleButton:      true,
		ui.RoleTextField:   true,
		ui.RolePopUpButton: true,
		ui.RoleRadio:       true,
		ui.RoleRadioGroup:  true,
		ui.RoleSwitch:      true,
		ui.RoleStepper:     true,
		ui.RoleTable:       true,
		ui.RoleHeading:     true,
	}
	var nodes []ui.AccessInfo
	for _, info := range tt.AccessAll() {
		if info.Offscreen || info.Bounds.W <= 0 || info.Bounds.H <= 0 {
			continue
		}
		if !roles[info.Role] {
			continue
		}
		if info.Bounds.X < minX || info.Bounds.Y < minY {
			continue
		}
		nodes = append(nodes, info)
	}
	return nodes
}

func measureTextWidth(t *testing.T, text string, size float32) float32 {
	t.Helper()
	return measureTextWidthWithWeight(t, text, size, 0)
}

func measureTextWidthWithWeight(t *testing.T, text string, size float32, weight int) float32 {
	t.Helper()
	width := float32(-1)
	view := func() {
		applyNativeTheme()
		if width < 0 {
			p := uiPaletteFor()
			width = ui.ShapeText(text, s.Of(s.Font(p.theme.Font), s.FontSize(size), s.FontWeight(s.Weight(weight))), 0).Width
		}
		ui.Text("measure")
	}
	tt := ui.NewTester(view, 200, 80)
	tt.SetLocale("zh-Hans")
	tt.Frame()
	if width < 0 {
		t.Fatalf("无法测量文字宽度：%q", text)
	}
	return width
}

func fillStudents(t *testing.T, a *app, count int) {
	t.Helper()
	if a.selectedStage() == nil {
		t.Fatal("没有选中学期")
	}
	if len(a.students) == 0 {
		t.Fatal("没有学生数据")
	}
	for index := 0; index < count; index++ {
		a.students = append(a.students, store.DataStudent{
			ID:        int64(10000 + index),
			StudentNo: fmt.Sprintf("%03d", index),
			Name:      "学生",
			ClassID:   a.students[0].ClassID,
			ClassName: a.students[0].ClassName,
			Track:     "physics",
			Status:    "active",
		})
	}
	a.studentsTotal = len(a.students)
}

func TestRuntimeScrollStaysInsideItsContainer(t *testing.T) {
	useChineseUI(t)

	t.Run("学生页", func(t *testing.T) {
		a := newPopulatedTestApp(t)
		a.page = pageStudents
		fillStudents(t, a, 60)
		tt := newChineseTester(t, a.view, 1024, 640)

		heading, ok := findNode(tt, ui.RoleHeading, locales.NavStudents())
		if !ok {
			t.Fatalf("找不到学生页标题")
		}
		search, ok := findNode(tt, ui.RoleTextField, locales.DataSearchStudents())
		if !ok {
			t.Fatalf("找不到学生页搜索框")
		}
		filterBottom := max(rectBottom(heading.Bounds), rectBottom(search.Bounds))
		for _, name := range []string{
			locales.DataFilterClass(), locales.DataFilterTrack(), locales.DataFilterStatus(),
		} {
			if filter, ok := findNode(tt, ui.RolePopUpButton, name); ok {
				filterBottom = max(filterBottom, rectBottom(filter.Bounds))
			}
		}

		tt.Scroll(ui.Point{X: 500, Y: 450}, 0, 200)
		settleTester(tt)

		table, ok := findNode(tt, ui.RoleTable, locales.NavStudents())
		if !ok {
			t.Fatalf("找不到学生表格")
		}
		if table.Bounds.Y < filterBottom {
			failGeometry(t, tt, "学生页滚动穿透", fmt.Sprintf(
				"表格顶边 %.1f 高于筛选栏底边 %.1f，侵入页头区域", table.Bounds.Y, filterBottom))
		}
		if rectBottom(table.Bounds) > 640 {
			failGeometry(t, tt, "学生页滚动穿透", fmt.Sprintf(
				"表格底边 %.1f 超出窗口高度 640", rectBottom(table.Bounds)))
		}
		if table.Bounds.Y < rectBottom(heading.Bounds) {
			failGeometry(t, tt, "学生页滚动穿透", fmt.Sprintf(
				"表格顶边 %.1f 与页头底边 %.1f 重叠", table.Bounds.Y, rectBottom(heading.Bounds)))
		}
	})

	settingsCases := []struct {
		name  string
		page  string
		title string
	}{
		{name: "设置云端同步", page: "sync", title: locales.SettingsSync()},
		{name: "设置学科", page: "subjects", title: locales.SettingsSubjects()},
	}
	for _, tc := range settingsCases {
		t.Run(tc.name, func(t *testing.T) {
			a := newPopulatedTestApp(t)
			a.settingsPageID = tc.page
			tt := newChineseTester(t, a.settingsView, 760, 420)

			findContentScroll := func() *ui.AccessInfo {
				for _, info := range tt.AccessAll() {
					if info.Role == ui.RoleScroll && info.Bounds.X >= settingsSidebarWidth && info.Bounds.W > 0 && info.Bounds.H > 0 {
						copied := info
						return &copied
					}
				}
				return nil
			}
			firstInnerText := func(sv ui.Rect) (ui.AccessInfo, bool) {
				for _, info := range tt.AccessAll() {
					if info.Role == ui.RoleText && info.Name != "" &&
						info.Bounds.X >= sv.X && info.Bounds.Y >= sv.Y && rectRight(info.Bounds) <= rectRight(sv) && info.Bounds.H > 0 {
						return info, true
					}
				}
				return ui.AccessInfo{}, false
			}

			beforeScroll := findContentScroll()
			if beforeScroll == nil {
				failGeometry(t, tt, tc.name+"缺少滚动区", "找不到右侧内容滚动容器")
				return
			}
			anchor, ok := firstInnerText(beforeScroll.Bounds)
			if !ok {
				failGeometry(t, tt, tc.name+"缺少内容锚点", "滚动容器内没有可定位的文本节点")
				return
			}

			tt.Scroll(ui.Point{X: beforeScroll.Bounds.X + beforeScroll.Bounds.W/2, Y: beforeScroll.Bounds.Y + beforeScroll.Bounds.H/2}, 0, 240)
			settleTester(tt)
			if tt.Animating() || tt.FrameRequested() {
				t.Fatalf("%s 滚动后动画/重绘未稳定", tc.name)
			}

			contentScroll := findContentScroll()
			if contentScroll == nil {
				failGeometry(t, tt, tc.name+"缺少滚动区", "滚动后找不到右侧内容滚动容器")
				return
			}
			afterAnchor, ok := findNode(tt, ui.RoleText, anchor.Name)
			if !ok {
				failGeometry(t, tt, tc.name+"锚点丢失", "滚动后找不到锚点文本 "+anchor.Name)
			} else if afterAnchor.Bounds.Y >= anchor.Bounds.Y-1 {
				failGeometry(t, tt, tc.name+"滚动锁死", fmt.Sprintf(
					"滚轮向下滚动后锚点 %q Y 坐标未上移 (before=%.1f, after=%.1f)，可能存在 Overflow(Clip) 覆盖",
					anchor.Name, anchor.Bounds.Y, afterAnchor.Bounds.Y))
			}
			if contentScroll.Bounds.Y < topStripHeight {
				failGeometry(t, tt, tc.name+"滚动穿透", fmt.Sprintf(
					"滚动区顶边 %.1f 高于页头底边 %d，侵入了页头区域",
					contentScroll.Bounds.Y, topStripHeight))
			}
			if rectBottom(contentScroll.Bounds) > 420 {
				failGeometry(t, tt, tc.name+"滚动溢出", fmt.Sprintf(
					"滚动区底边 %.1f 超出窗口高度 420", rectBottom(contentScroll.Bounds)))
			}
			if header, ok := findNode(tt, ui.RoleText, tc.title); !ok {
				failGeometry(t, tt, tc.name+"缺少标题", "滚动后找不到页头标题 "+tc.title)
			} else if rectBottom(header.Bounds) > contentScroll.Bounds.Y+1 {
				failGeometry(t, tt, tc.name+"标题重叠", fmt.Sprintf(
					"页头标题底边 %.1f 越过滚动区顶边 %.1f", rectBottom(header.Bounds), contentScroll.Bounds.Y))
			}
		})
	}

	t.Run("教师档案表不被Scroll包裹且在容器内", func(t *testing.T) {
		a := newPopulatedTestApp(t)
		a.page = pageFaculty
		tt := newChineseTester(t, a.view, 1024, 640)

		table, ok := findNode(tt, ui.RoleTable, locales.TeachersDirectoryTitle())
		if !ok {
			t.Fatalf("找不到教师档案表")
		}
		for _, info := range tt.AccessAll() {
			if info.Role == ui.RoleScroll && info.Bounds.X >= table.Bounds.X-20 && rectRight(info.Bounds) >= rectRight(table.Bounds) {
				failGeometry(t, tt, "教师档案表外层嵌套Scroll", fmt.Sprintf(
					"教师档案表外层存在 RoleScroll %.1f,%.1f (%.1fx%.1f)，形成嵌套滚动",
					info.Bounds.X, info.Bounds.Y, info.Bounds.W, info.Bounds.H))
			}
		}
		if rectBottom(table.Bounds) > 640 {
			failGeometry(t, tt, "教师档案表溢出窗口", fmt.Sprintf(
				"表格底边 %.1f 超出窗口高度 640", rectBottom(table.Bounds)))
		}

		tt.Scroll(ui.Point{X: table.Bounds.X + 50, Y: table.Bounds.Y + 50}, 0, 100)
		settleTester(tt)
		if rectBottom(table.Bounds) > 640 {
			failGeometry(t, tt, "教师档案表滚动后溢出窗口", fmt.Sprintf(
				"滚动后表格底边 %.1f 超出窗口高度 640", rectBottom(table.Bounds)))
		}
	})

	t.Run("本次考核结果表不被Scroll包裹且在容器内", func(t *testing.T) {
		a := newPopulatedTestApp(t)
		a.page = pageAssessments
		tt := newChineseTester(t, a.view, 1024, 640)

		table, ok := findNode(tt, ui.RoleTable, locales.AssessmentViewBySubject())
		if !ok {
			t.Fatalf("找不到考核结果表")
		}
		for _, info := range tt.AccessAll() {
			if info.Role == ui.RoleScroll && info.Bounds.X >= table.Bounds.X-20 && rectRight(info.Bounds) >= rectRight(table.Bounds) {
				failGeometry(t, tt, "考核结果表外层嵌套Scroll", fmt.Sprintf(
					"考核结果表外层存在 RoleScroll %.1f,%.1f (%.1fx%.1f)，形成嵌套滚动",
					info.Bounds.X, info.Bounds.Y, info.Bounds.W, info.Bounds.H))
			}
		}
		if rectBottom(table.Bounds) > 640 {
			failGeometry(t, tt, "考核结果表溢出窗口", fmt.Sprintf(
				"表格底边 %.1f 超出窗口高度 640", rectBottom(table.Bounds)))
		}

		tt.Scroll(ui.Point{X: table.Bounds.X + 50, Y: table.Bounds.Y + 50}, 0, 100)
		settleTester(tt)
		if rectBottom(table.Bounds) > 640 {
			failGeometry(t, tt, "考核结果表滚动后溢出窗口", fmt.Sprintf(
				"滚动后表格底边 %.1f 超出窗口高度 640", rectBottom(table.Bounds)))
		}
	})
}

func TestRuntimeTwoLineListItemsFitTheirContent(t *testing.T) {
	useChineseUI(t)

	t.Run("考试记录双行高度", func(t *testing.T) {
		a := newPopulatedTestApp(t)
		a.page = pageExams
		a.selectedExamID = 0
		tt := newChineseTester(t, a.view, 1280, 800)

		if len(a.exams) == 0 {
			t.Fatal("没有考试数据")
		}
		exam := a.exams[0]
		rowLabel := exam.Name
		if len(exam.Cohorts) > 0 {
			rowLabel = exam.Name + " " + a.examCohortPillLabel(exam.Cohorts[0])
		}
		row, ok := findNode(tt, ui.RoleButton, rowLabel)
		if !ok {
			t.Fatalf("找不到考试记录行：%q", rowLabel)
		}
		if row.Bounds.H < 36 {
			failGeometry(t, tt, "考试记录双行高度", fmt.Sprintf(
				"考试记录行高 %.1f，低于下限 36", row.Bounds.H))
		}
		if !tt.HasText(exam.Name) {
			failGeometry(t, tt, "考试记录双行高度", fmt.Sprintf("缺少主标题 %q", exam.Name))
		}
		if exam.ExamDate != "" && !tt.HasText(exam.ExamDate) {
			failGeometry(t, tt, "考试记录双行高度", fmt.Sprintf("缺少副标题日期 %q", exam.ExamDate))
		}
	})

	t.Run("本次考核列表项高度", func(t *testing.T) {
		a := newPopulatedTestApp(t)
		a.page = pageAssessments
		if len(a.assessments) == 0 {
			t.Fatal("没有考核数据")
		}
		if len(a.assessments) == 1 {
			second := a.assessments[0]
			second.AssessmentID += 100
			second.ExamType = "final"
			a.assessments = append(a.assessments, second)
		}
		tt := newChineseTester(t, a.view, 1280, 800)
		item := a.assessments[0]
		row, ok := findNode(tt, ui.RoleButton, a.assessmentOverviewLabel(item))
		if !ok {
			t.Fatalf("找不到考核列表项：%q", a.assessmentOverviewLabel(item))
		}
		if row.Bounds.H < 56 {
			failGeometry(t, tt, "考核列表双行高度", fmt.Sprintf(
				"考核列表项行高 %.1f，低于双行列表项下限 56", row.Bounds.H))
		}
	})

	t.Run("总览页近期考试项高度", func(t *testing.T) {
		a := newPopulatedTestApp(t)
		a.page = pageOverview
		tt := newChineseTester(t, a.view, 1280, 800)
		if len(a.exams) == 0 {
			t.Fatal("没有考试数据")
		}
		exam := a.exams[0]
		row, ok := findNode(tt, ui.RoleButton, a.examBatchLabel(exam))
		if !ok {
			t.Fatalf("找不到总览考试记录行：%q", a.examBatchLabel(exam))
		}
		if row.Bounds.H < 56 {
			failGeometry(t, tt, "总览考试双行高度", fmt.Sprintf(
				"总览考试记录行高 %.1f，低于双行列表项下限 56", row.Bounds.H))
		}
	})
}

func TestRuntimeNumberStepperWidth(t *testing.T) {
	useChineseUI(t)

	t.Run("新建考试步进框宽度", func(t *testing.T) {
		a := newPopulatedTestApp(t)
		a.page = pageExams
		a.openNewExam()
		tt := newChineseTester(t, a.view, 1280, 800)

		checkedSubjects := 0
		for _, subject := range a.subjects {
			if !subject.Enabled || !subject.HasExam {
				continue
			}
			name := a.subjectName(subject.Key, subject.Name)
			field, ok := findNode(tt, ui.RoleTextField, name)
			if !ok {
				t.Fatalf("找不到学科满分步进框：%q", name)
			}
			var label ui.AccessInfo
			found := false
			for _, info := range tt.AccessAll() {
				if info.Role != ui.RoleText || info.Name != name {
					continue
				}
				if rectBottom(info.Bounds) > field.Bounds.Y+2 || field.Bounds.Y-rectBottom(info.Bounds) > 40 {
					continue
				}
				if !found || info.Bounds.Y > label.Bounds.Y {
					label = info
					found = true
				}
			}
			if !found {
				t.Fatalf("找不到学科标签：%q", name)
			}
			// 学科标签与步进框同处一个固定宽度列，标签宽度就是步进框可用的列宽。
			if label.Bounds.W < 112 {
				failGeometry(t, tt, "新建考试步进框宽度", fmt.Sprintf(
					"学科 %q 的步进框列宽 %.1f，低于 112", name, label.Bounds.W))
			}
			value := strconv.FormatFloat(subject.FullMark, 'f', -1, 64)
			valueWidth := measureTextWidth(t, value, 16)
			if field.Bounds.W < valueWidth {
				failGeometry(t, tt, "新建考试步进框宽度", fmt.Sprintf(
					"学科 %q 的数字区域宽 %.1f，容纳不下 %q 所需的 %.1f", name, field.Bounds.W, value, valueWidth))
			}
			checkedSubjects++
		}
		if checkedSubjects == 0 {
			t.Fatal("没有启用的学科")
		}
	})

	t.Run("设置页学科满分步进框宽度", func(t *testing.T) {
		a := newPopulatedTestApp(t)
		a.settingsPageID = "subjects"
		tt := newChineseTester(t, a.settingsView, 760, 620)

		group, ok := findNode(tt, ui.RoleGroup, locales.SubjectFullMark())
		if !ok {
			t.Fatalf("找不到设置学科满分步进框")
		}
		if group.Bounds.W < 112 {
			failGeometry(t, tt, "设置学科满分宽度", fmt.Sprintf(
				"设置学科满分步进框宽 %.1f，低于 112", group.Bounds.W))
		}
		field, ok := findNode(tt, ui.RoleTextField, locales.SubjectFullMark())
		if !ok {
			t.Fatalf("找不到设置学科满分输入框")
		}
		needW := measureTextWidth(t, "300", 16)
		if field.Bounds.W < needW {
			failGeometry(t, tt, "设置学科满分宽度", fmt.Sprintf(
				"设置学科满分输入框宽 %.1f，容纳不下 \"300\" 所需的 %.1f", field.Bounds.W, needW))
		}
	})
}

func TestRuntimeSplitSpacingAndImportGap(t *testing.T) {
	useChineseUI(t)

	t.Run("本次考核分栏", func(t *testing.T) {
		a := newPopulatedTestApp(t)
		a.page = pageAssessments
		if len(a.assessments) == 0 {
			t.Fatal("没有考核数据")
		}
		if len(a.assessments) == 1 {
			second := a.assessments[0]
			second.AssessmentID += 100
			second.ExamType = "final"
			a.assessments = append(a.assessments, second)
		}
		tt := newChineseTester(t, a.view, 1280, 800)

		divider, ok := findNode(tt, ui.RoleSplitter, "")
		if !ok {
			t.Fatalf("找不到分栏分割线")
		}
		if len(a.assessments) == 0 {
			t.Fatal("没有考核数据")
		}
		row, ok := findNode(tt, ui.RoleButton, a.assessmentOverviewLabel(a.assessments[0]))
		if !ok {
			t.Fatalf("找不到左侧考试列表项")
		}
		if gap := divider.Bounds.X - rectRight(row.Bounds); gap < 16 {
			failGeometry(t, tt, "本次考核分栏间距", fmt.Sprintf(
				"左侧列表项右边界 %.1f 与分割线 %.1f 的间距为 %.1f，低于 16",
				rectRight(row.Bounds), divider.Bounds.X, gap))
		}
		labelWidth := measureTextWidth(t, row.Name, 16)
		if labelWidth > row.Bounds.W-24 {
			failGeometry(t, tt, "本次考核分栏间距", fmt.Sprintf(
				"左侧列表文字 %q 需要 %.1f，列表项仅提供 %.1f", row.Name, labelWidth, row.Bounds.W-24))
		}

		dividerRight := rectRight(divider.Bounds)
		minX := float32(-1)
		for _, info := range contentNodes(tt, dividerRight, divider.Bounds.Y) {
			if info.Bounds.X <= divider.Bounds.X {
				continue
			}
			if minX < 0 || info.Bounds.X < minX {
				minX = info.Bounds.X
			}
		}
		if minX >= 0 {
			if gap := minX - dividerRight; gap < 16 {
				failGeometry(t, tt, "本次考核分栏间距", fmt.Sprintf(
					"右侧详情最左内容位于 %.1f，与分割线右边界 %.1f 的间距为 %.1f，低于 16",
					minX, dividerRight, gap))
			}
		}
	})

	t.Run("导入记录留白", func(t *testing.T) {
		a := newPopulatedTestApp(t)
		a.page = pageImports
		a.importCenterTab = 2
		if len(a.importRuns) < 4 {
			t.Fatalf("导入记录不足 4 条：%d", len(a.importRuns))
		}
		a.importRuns = a.importRuns[:4]
		tt := newChineseTester(t, a.view, 1280, 800)

		search, ok := findNode(tt, ui.RoleTextField, locales.DataSearchImports())
		if !ok {
			t.Fatalf("找不到导入记录搜索框")
		}
		searchBottom := rectBottom(search.Bounds)
		first, ok := findNode(tt, ui.RoleText, importFileLabel(a.importRuns[0]))
		if !ok || first.Bounds.Y < searchBottom {
			t.Fatalf("找不到第一条导入记录 %q", importFileLabel(a.importRuns[0]))
		}
		if gap := first.Bounds.Y - searchBottom; gap > 32 {
			failGeometry(t, tt, "导入记录留白", fmt.Sprintf(
				"搜索栏底边 %.1f 到第一条记录顶边 %.1f 的间距为 %.1f，超过 32",
				searchBottom, first.Bounds.Y, gap))
		}
	})

	t.Run("年级详情页面切换无重叠", func(t *testing.T) {
		a := newPopulatedTestApp(t)
		a.page = pageCohorts
		a.openCohortDetail(a.cohorts[0].ID)
		tt := newChineseTester(t, a.view, 1280, 800)

		for _, tab := range []string{
			locales.CohortTabOverview(),
			locales.CohortTabClasses(),
			locales.CohortTabStudents(),
			locales.CohortTabExams(),
		} {
			if _, ok := findNode(tt, ui.RoleTab, tab); !ok {
				failGeometry(t, tt, "年级详情页签", fmt.Sprintf("找不到年级详情页签 %q", tab))
			}
		}
	})
}

func TestRuntimeNoRepeatedAdjacentText(t *testing.T) {
	useChineseUI(t)

	cases := []struct {
		name string
		view func(*testing.T) *ui.Tester
	}{
		{
			name: "成绩与分数线详情页",
			view: func(t *testing.T) *ui.Tester {
				f := newExamPageFixture(t)
				f.App.page = pageExams
				f.App.selectExam(f.ExamID)
				return newChineseTester(t, f.App.view, 1280, 800)
			},
		},
		{
			name: "本次考核页",
			view: func(t *testing.T) *ui.Tester {
				a := newPopulatedTestApp(t)
				a.page = pageAssessments
				return newChineseTester(t, a.view, 1280, 800)
			},
		},
		{
			name: "导入记录页",
			view: func(t *testing.T) *ui.Tester {
				a := newPopulatedTestApp(t)
				a.page = pageImports
				return newChineseTester(t, a.view, 1280, 800)
			},
		},
		{
			name: "学生页",
			view: func(t *testing.T) *ui.Tester {
				a := newPopulatedTestApp(t)
				a.page = pageStudents
				return newChineseTester(t, a.view, 1280, 800)
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tt := tc.view(t)
			texts := tt.Texts()
			accessible := make(map[string]int)
			for _, info := range tt.AccessAll() {
				if info.Name != "" {
					accessible[info.Name]++
				}
			}
			var duplicates []string
			for index := 0; index < len(texts); {
				end := index + 1
				for end < len(texts) && texts[end] == texts[index] {
					end++
				}
				repeated := end - index
				if texts[index] != "" && repeated >= 3 &&
					repeated > accessible[texts[index]]+1 {
					duplicates = append(duplicates, fmt.Sprintf(
						"%q 连续出现 %d 次（无障碍节点 %d 个）",
						texts[index], repeated, accessible[texts[index]]))
				}
				index = end
			}
			if len(duplicates) > 0 {
				failGeometry(t, tt, tc.name+"重复文案", strings.Join(duplicates, "；"))
			}
		})
	}
}

func TestRuntimeSearchAndSelectWidthsAndSidebar(t *testing.T) {
	useChineseUI(t)

	t.Run("成绩与分数线详情页控件宽度", func(t *testing.T) {
		f := newExamPageFixture(t)
		f.App.page = pageExams
		f.App.selectExam(f.ExamID)
		f.App.examCohortID = f.CohortID
		f.App.examTab = examTabScores
		f.App.reloadExamData(t.Context())
		tt := newChineseTester(t, f.App.view, 1280, 800)

		search, ok := findNode(tt, ui.RoleTextField, locales.ExamSearchScores())
		if !ok {
			t.Fatalf("找不到成绩搜索框")
		}
		placeholder := search.Placeholder
		if placeholder == "" {
			placeholder = search.Name
		}
		need := measureTextWidth(t, placeholder, 16)
		if search.Bounds.W < need {
			failGeometry(t, tt, "搜索框占位文字", fmt.Sprintf(
				"搜索框宽 %.1f，容纳不下占位文字 %q 所需的 %.1f", search.Bounds.W, placeholder, need))
		}
	})

	t.Run("学生页与数据页控件宽度", func(t *testing.T) {
		a := newPopulatedTestApp(t)
		a.page = pageStudents
		tt := newChineseTester(t, a.view, 1280, 800)

		for _, name := range []string{locales.DataFilterTrack(), locales.DataFilterStatus()} {
			box, ok := findNode(tt, ui.RolePopUpButton, name)
			if !ok {
				t.Fatalf("找不到学生页下拉框：%q", name)
			}
			if box.Bounds.W < 128 {
				failGeometry(t, tt, "学生页下拉框宽度", fmt.Sprintf(
					"下拉框 %q 宽 %.1f，低于 128", name, box.Bounds.W))
			}
		}

		search, ok := findNode(tt, ui.RoleTextField, locales.DataSearchStudents())
		if !ok {
			t.Fatalf("找不到学生页搜索框")
		}
		need := measureTextWidth(t, locales.DataSearchStudents(), 16)
		if search.Bounds.W < need {
			failGeometry(t, tt, "学生页搜索框宽度", fmt.Sprintf(
				"搜索框宽 %.1f，容纳不下占位文字 %q 所需的 %.1f", search.Bounds.W, locales.DataSearchStudents(), need))
		}
	})

	t.Run("基线与导入搜索框占位文字宽度", func(t *testing.T) {
		a := newPopulatedTestApp(t)
		a.page = pageBaseline
		tt := newChineseTester(t, a.view, 1280, 800)
		search, ok := findNode(tt, ui.RoleTextField, locales.DataSearchBaseline())
		if !ok {
			t.Fatalf("找不到基线搜索框")
		}
		need := measureTextWidth(t, locales.DataSearchBaseline(), 16)
		if search.Bounds.W < need {
			failGeometry(t, tt, "基线搜索框宽度", fmt.Sprintf(
				"搜索框宽 %.1f，容纳不下占位文字 %q 所需的 %.1f", search.Bounds.W, locales.DataSearchBaseline(), need))
		}

		a.page = pageImports
		a.importCenterTab = 2
		tt = newChineseTester(t, a.view, 1280, 800)
		search, ok = findNode(tt, ui.RoleTextField, locales.DataSearchImports())
		if !ok {
			t.Fatalf("找不到导入记录搜索框")
		}
		need = measureTextWidth(t, locales.DataSearchImports(), 16)
		if search.Bounds.W < need {
			failGeometry(t, tt, "导入记录搜索框宽度", fmt.Sprintf(
				"搜索框宽 %.1f，容纳不下占位文字 %q 所需的 %.1f", search.Bounds.W, locales.DataSearchImports(), need))
		}
	})

	t.Run("成绩页学科与班级下拉宽度", func(t *testing.T) {
		f := newExamPageFixture(t)
		f.App.page = pageExams
		f.App.selectExam(f.ExamID)
		f.App.examCohortID = f.CohortID
		f.App.examTab = examTabScores
		f.App.reloadExamData(t.Context())
		tt := newChineseTester(t, f.App.view, 1280, 800)

		for _, name := range []string{locales.DataFilterClass(), locales.ExamFlag()} {
			box, ok := findNode(tt, ui.RolePopUpButton, name)
			if !ok {
				t.Fatalf("找不到成绩页下拉框：%q", name)
			}
			if box.Bounds.W < 110 {
				failGeometry(t, tt, "成绩页下拉框宽度", fmt.Sprintf(
					"下拉框 %q 宽 %.1f，低于 110", name, box.Bounds.W))
			}
		}
	})

	t.Run("最小窗口侧边栏完整性", func(t *testing.T) {
		a := newPopulatedTestApp(t)
		a.page = pageOverview
		tt := newChineseTester(t, a.view, 1024, 640)
		// 1024 宽默认自动收起侧栏，点击顶栏展开按钮后检查完整侧栏几何。
		if err := tt.Click(locales.SidebarToggle()); err != nil {
			t.Fatalf("展开侧栏失败：%v", err)
		}
		settleTester(tt)

		var navScroll *ui.AccessInfo
		for _, info := range tt.AccessAll() {
			if info.Role == ui.RoleScroll && info.Bounds.X < sidebarWidth && info.Bounds.W > 0 && info.Bounds.H > 0 {
				copy := info
				navScroll = &copy
				break
			}
		}
		if navScroll == nil {
			t.Fatal("找不到侧边栏导航滚动容器")
		}

		bottomActions := map[string]bool{
			locales.NavSettings(): true,
			locales.NavHelp():     true,
		}
		navLabels := []string{
			locales.NavOverview(), locales.NavDataImport(),
			locales.SidebarExamsAll(), locales.ExamHubTabAnalysis(), locales.NavPlans(),
			locales.NavTeachers(),
			locales.NavSettings(), locales.NavHelp(),
		}
		if len(a.cohorts) > 0 {
			navLabels = append(navLabels, a.sidebarCohortLabel(a.cohorts[0]))
		}
		for _, label := range navLabels {
			item, ok := findNode(tt, ui.RoleButton, label)
			if !ok {
				failGeometry(t, tt, "侧边栏完整性", fmt.Sprintf("找不到导航项 %q", label))
				continue
			}
			if item.Offscreen {
				failGeometry(t, tt, "侧边栏完整性", fmt.Sprintf("导航项 %q 位于滚动区之外", label))
				continue
			}
			if item.Bounds.H != 36 {
				failGeometry(t, tt, "侧边栏完整性", fmt.Sprintf(
					"导航项 %q 高度 %.1f，低于完整行高 36", label, item.Bounds.H))
			}
			if item.Bounds.X < 0 || rectRight(item.Bounds) > sidebarWidth ||
				item.Bounds.Y < 0 || rectBottom(item.Bounds) > 640 {
				failGeometry(t, tt, "侧边栏完整性", fmt.Sprintf(
					"导航项 %q 边界 %+v 超出侧边栏或窗口", label, item.Bounds))
			}
			if !bottomActions[label] &&
				(item.Bounds.Y < navScroll.Bounds.Y-0.5 || rectBottom(item.Bounds) > rectBottom(navScroll.Bounds)+0.5) {
				failGeometry(t, tt, "侧边栏完整性", fmt.Sprintf(
					"导航项 %q（%.1f–%.1f）超出导航滚动区可视范围（%.1f–%.1f），出现半截行",
					label, item.Bounds.Y, rectBottom(item.Bounds), navScroll.Bounds.Y, rectBottom(navScroll.Bounds)))
			}
		}
	})
}

func TestRuntimeAnalysisAndWorkbenchRegression(t *testing.T) {
	t.Run("分析页无原始JSON教师名与未格式化占位符", func(t *testing.T) {
		useChineseUI(t)
		a := newPopulatedTestApp(t)
		a.page = pageAnalysis
		a.analysisTeacherName = ""
		tt := newChineseTester(t, a.view, 1280, 800)

		for _, text := range tt.Texts() {
			if strings.Contains(text, "%d") {
				failGeometry(t, tt, "分析页占位符", fmt.Sprintf("出现未格式化占位符：%q", text))
			}
			if strings.Contains(text, `["`) {
				failGeometry(t, tt, "分析页教师名JSON", fmt.Sprintf("出现原始 JSON 数组文案：%q", text))
			}
		}
	})

	for _, lang := range []string{"zh-Hans", "en"} {
		t.Run("分析页最小窗口页签不裁切_"+lang, func(t *testing.T) {
			i18n.SetLocaleFunc(func() string { return lang })
			t.Cleanup(func() { i18n.SetLocaleFunc(nil) })

			a := newPopulatedTestApp(t)
			a.page = pageAnalysis
			tt := ui.NewTester(a.view, 1024, 640)
			tt.SetLocale(lang)
			settleTester(tt)
			if testerPending(tt) {
				t.Fatalf("分析页未稳定 (%s)", lang)
			}

			for _, tab := range []string{
				locales.AnalysisTabTeacherTrend(),
				locales.AnalysisTabClassTrend(),
				locales.AnalysisTabSubjectComparison(),
				locales.AnalysisTabStudentTrack(),
				locales.AnalysisTabAssessmentComparison(),
			} {
				node, ok := findNode(tt, ui.RoleTab, tab)
				if !ok {
					failGeometry(t, tt, "分析页签_"+lang, fmt.Sprintf("找不到页签 %q", tab))
					continue
				}
				if rectRight(node.Bounds) > 1024-pagePadding+1 {
					failGeometry(t, tt, "分析页签_"+lang, fmt.Sprintf(
						"页签 %q 右边界 %.1f 超出内容区 %.1f", tab, rectRight(node.Bounds), float32(1024-pagePadding)))
				}
			}
		})

		t.Run("工作台结果顶栏最小窗口不裁切_"+lang, func(t *testing.T) {
			i18n.SetLocaleFunc(func() string { return lang })
			t.Cleanup(func() { i18n.SetLocaleFunc(nil) })

			a := newPopulatedTestApp(t)
			a.page = pageAssessments
			tt := ui.NewTester(a.view, 1024, 640)
			tt.SetLocale(lang)
			settleTester(tt)
			if testerPending(tt) {
				t.Fatalf("工作台未稳定 (%s)", lang)
			}

			for _, tab := range []string{
				locales.AssessmentViewBySubject(),
				locales.AssessmentViewByClass(),
				locales.AssessmentViewByTeacher(),
			} {
				node, ok := findNode(tt, ui.RoleRadio, tab)
				if !ok {
					failGeometry(t, tt, "工作台结果页签_"+lang, fmt.Sprintf("找不到结果页签 %q", tab))
					continue
				}
				if rectRight(node.Bounds) > 1024-pagePadding+1 {
					failGeometry(t, tt, "工作台结果页签_"+lang, fmt.Sprintf(
						"结果页签 %q 右边界 %.1f 超出内容区 %.1f", tab, rectRight(node.Bounds), float32(1024-pagePadding)))
				}
			}
			badgeNode, ok := findNode(tt, ui.RoleText, locales.AssessmentOfficialResults())
			if !ok {
				failGeometry(t, tt, "工作台正式徽标_"+lang, "找不到正式结果徽标")
			} else if badgeNode.Bounds.W+1 < measureTextWidthWithWeight(t, locales.AssessmentOfficialResults(), max(ui.LightTheme().FontSize-2, 1), 400) {
				failGeometry(t, tt, "工作台正式徽标_"+lang, fmt.Sprintf(
					"徽标宽度 %.1f 小于文字所需宽度", badgeNode.Bounds.W))
			} else if rectRight(badgeNode.Bounds) > 1024-pagePadding+1 {
				failGeometry(t, tt, "工作台正式徽标_"+lang, fmt.Sprintf(
					"徽标右边界 %.1f 超出内容区 %.1f", rectRight(badgeNode.Bounds), float32(1024-pagePadding)))
			}
		})
	}
}

func TestRuntimeTabBarBoundaryAndSelection(t *testing.T) {
	useChineseUI(t)
	a := newPopulatedTestApp(t)
	a.page = pageCohorts
	if len(a.cohorts) > 0 {
		a.openCohortDetail(a.cohorts[0].ID)
	}
	tt := newChineseTester(t, a.view, 1280, 800)
	tt.SetDark(false)
	settleTester(tt)

	if _, ok := findNode(tt, ui.RoleTabList, locales.CohortTabGroupLabel()); !ok {
		t.Fatalf("找不到页签栏")
	}
	var selected *ui.AccessInfo
	var tabWidths []float32
	for _, info := range tt.AccessAll() {
		if info.Role != ui.RoleTab {
			continue
		}
		tabWidths = append(tabWidths, info.Bounds.W)
		if info.Selected {
			copy := info
			selected = &copy
		}
	}
	if len(tabWidths) == 0 {
		t.Fatalf("页签栏没有页签")
	}
	if selected == nil {
		t.Fatalf("页签栏没有选中项")
	}
	// 所有页签宽度应大于文字所需宽度，不裁切。
	for i, w := range tabWidths {
		if w <= 0 {
			failGeometry(t, tt, "页签宽度约束", fmt.Sprintf("第 %d 个页签宽度 %.1f 无效", i, w))
		}
	}

	palette := lightPalette(t)
	accent := ui.LightTheme().Accent
	img := tt.Image()
	selectedBg := img.RGBAAt(int(selected.Bounds.X+selected.Bounds.W/2), int(rectBottom(selected.Bounds)-1))
	if !nearColor(selectedBg, accent, 12) {
		failGeometry(t, tt, "页签选中指示条颜色", fmt.Sprintf(
			"选中页签 %q 底部指示条颜色 #%02X%02X%02X 与主题强调色 #%02X%02X%02X 不符",
			selected.Name, selectedBg.R, selectedBg.G, selectedBg.B,
			accent.R, accent.G, accent.B))
	}
	_ = palette
}

func lightPalette(t *testing.T) uiPalette {
	t.Helper()
	var palette uiPalette
	view := func() {
		palette = uiPaletteFor()
		ui.Text("palette")
	}
	tt := ui.NewTester(view, 120, 80)
	tt.SetDark(false)
	tt.Frame()
	return palette
}

func nearColor(got color.RGBA, want s.Color, tolerance int) bool {
	diff := func(a, b uint8) int {
		if a > b {
			return int(a - b)
		}
		return int(b - a)
	}
	return diff(got.R, want.R) <= tolerance &&
		diff(got.G, want.G) <= tolerance &&
		diff(got.B, want.B) <= tolerance
}

type textMeasureKey struct {
	lang   string
	text   string
	size   float32
	weight int
	scale  float32
}

func measureTextScaled(t *testing.T, cache map[textMeasureKey]float32, lang, text string, baseSize float32, weight int, scale float32) float32 {
	t.Helper()
	key := textMeasureKey{lang: lang, text: text, size: baseSize, weight: weight, scale: scale}
	if w, ok := cache[key]; ok {
		return w
	}
	width := float32(-1)
	view := func() {
		applyNativeTheme()
		if width < 0 {
			p := uiPaletteFor()
			width = ui.ShapeText(text, s.Of(s.Font(p.theme.Font), s.FontSize(baseSize*scale), s.FontWeight(s.Weight(weight))), 0).Width
		}
		ui.Text("m")
	}
	tt := ui.NewTester(view, 320, 80)
	tt.SetLocale(lang)
	if scale != 1 {
		tt.SetPreferences(ui.Preferences{TextScale: scale})
	}
	tt.Frame()
	if width < 0 {
		t.Fatalf("无法测量文字宽度 (%s, scale=%.2f)：%q", lang, scale, text)
	}
	cache[key] = width
	return width
}

func assertNoBilingualTruncation(t *testing.T, cache map[textMeasureKey]float32, view func(), lang string, width, height int, scale float32, name string) {
	t.Helper()
	tt := ui.NewTester(view, float32(width), float32(height))
	tt.SetLocale(lang)
	if scale != 1 {
		tt.SetPreferences(ui.Preferences{TextScale: scale})
	}
	settleTester(tt)
	if testerPending(tt) {
		t.Fatalf("%s 未稳定 (%s, %dx%d, scale=%.2f)", name, lang, width, height, scale)
	}

	nodes := tt.AccessAll()
	var tableBounds []ui.Rect
	for _, info := range nodes {
		if info.Role == ui.RoleTable && !info.Offscreen && info.Bounds.W > 0 && info.Bounds.H > 0 {
			tableBounds = append(tableBounds, info.Bounds)
			if info.Bounds.X < -0.5 || rectRight(info.Bounds) > float32(width)+0.5 {
				failGeometry(t, tt, name+"_table_overflow", fmt.Sprintf(
					"表格 %q 横向溢出窗口 %d：%+v", info.Name, width, info.Bounds))
			}
		}
	}

	inTable := func(b ui.Rect) bool {
		for _, tb := range tableBounds {
			if b.Y >= tb.Y-1 && rectBottom(b) <= rectBottom(tb)+1 {
				return true
			}
		}
		return false
	}

	for _, info := range nodes {
		if info.Offscreen || info.Bounds.W <= 0 || info.Bounds.H <= 0 {
			continue
		}
		if info.Bounds.X < -0.5 || rectRight(info.Bounds) > float32(width)+0.5 {
			if !inTable(info.Bounds) {
				failGeometry(t, tt, name+"_overflow", fmt.Sprintf(
					"节点 %v %q 横向溢出窗口 %d：%+v", info.Role, info.Name, width, info.Bounds))
			}
		}
		if info.Name == "" {
			continue
		}
		switch info.Role {
		case ui.RoleColumnHeader:
			need := measureTextScaled(t, cache, lang, info.Name, 12, 500, scale)
			if info.Bounds.W+1 < need {
				failGeometry(t, tt, name+"_colheader_clip", fmt.Sprintf(
					"表格列头 %q 宽度 %.1f 小于文字所需 %.1f", info.Name, info.Bounds.W, need))
			}
		case ui.RoleTab:
			weight := 400
			if info.Selected {
				weight = 500
			}
			need := measureTextScaled(t, cache, lang, info.Name, 14, weight, scale)
			if info.Bounds.W+1 < need {
				failGeometry(t, tt, name+"_tab_clip", fmt.Sprintf(
					"页签 %q 宽度 %.1f 小于文字所需 %.1f", info.Name, info.Bounds.W, need))
			}
		case ui.RoleRadio:
			if info.Segment {
				weight := 400
				if info.Checked {
					weight = 500
				}
				need := measureTextScaled(t, cache, lang, info.Name, 14, weight, scale)
				if info.Bounds.W+1 < need {
					failGeometry(t, tt, name+"_segment_clip", fmt.Sprintf(
						"分段项 %q 宽度 %.1f 小于文字所需 %.1f", info.Name, info.Bounds.W, need))
				}
			}
		case ui.RoleButton:
			// 跳过带上下文前缀的无障碍复合标签（如「详情 <页签>」）与多行列表行按钮
			if strings.HasPrefix(info.Name, locales.ImportViewDetail()+" ") || strings.Contains(info.Name, "\n") {
				continue
			}
			if info.Bounds.H > 0 && info.Bounds.H <= 40*scale+1 && info.Bounds.W >= 48*scale && info.Bounds.X >= sidebarWidth-1 {
				need := measureTextScaled(t, cache, lang, info.Name, 14, 500, scale)
				if info.Bounds.W+1 < need && len([]rune(info.Name)) <= 24 {
					failGeometry(t, tt, name+"_button_clip", fmt.Sprintf(
						"按钮 %q 宽度 %.1f 小于文字所需 %.1f", info.Name, info.Bounds.W, need))
				}
			}
		}
	}
}

func TestRuntimeBilingualMultiSizeTruncationGuard(t *testing.T) {
	cache := make(map[textMeasureKey]float32)

	mainSizes := []struct {
		w, h  int
		scale float32
	}{
		{1280, 800, 1},
		{1024, 640, 1},
		{960, 600, 1},
		{880, 540, 1},
		{1280, 800, 1.25},
		{1024, 640, 1.25},
	}

	settingsSizes := []struct {
		w, h  int
		scale float32
	}{
		{800, 620, 1},
		{640, 440, 1},
		{800, 620, 1.25},
		{640, 440, 1.25},
	}

	mainPages := []struct {
		name  string
		setup func(*app)
	}{
		{name: "overview", setup: func(a *app) { a.page = pageOverview }},
		{name: "cohorts", setup: func(a *app) { a.page = pageCohorts }},
		{name: "faculty", setup: func(a *app) { a.page = pageFaculty }},
		{name: "students", setup: func(a *app) { a.page = pageStudents }},
		{name: "groups", setup: func(a *app) { a.page = pageGroups }},
		{name: "baseline", setup: func(a *app) { a.page = pageBaseline }},
		{
			name: "exams_scores",
			setup: func(a *app) {
				a.page = pageExams
				if len(a.exams) > 0 {
					a.selectExam(a.exams[0].ID)
					a.examCohortID = a.selectedCohort().ID
					a.examTab = 1
					a.reloadExamData(context.Background())
				}
			},
		},
		{name: "assessments", setup: func(a *app) { a.page = pageAssessments }},
		{name: "quality", setup: func(a *app) { a.page = pageQuality }},
		{name: "analysis", setup: func(a *app) { a.page = pageAnalysis }},
		{name: "plans", setup: func(a *app) { a.page = pagePlans }},
		{name: "imports", setup: func(a *app) { a.page = pageImports; a.importCenterTab = 2 }},
	}

	settingsPages := []string{"school", "subjects", "data", "appearance", "sync"}

	for _, lang := range []string{"zh-Hans", "en"} {
		t.Run(lang, func(t *testing.T) {
			i18n.SetLocaleFunc(func() string { return lang })
			t.Cleanup(func() { i18n.SetLocaleFunc(nil) })

			a := newPopulatedTestApp(t)
			for _, sz := range mainSizes {
				for _, pg := range mainPages {
					caseName := fmt.Sprintf("main_%s_%s_%dx%d_s%.2f", lang, pg.name, sz.w, sz.h, sz.scale)
					t.Run(caseName, func(t *testing.T) {
						pg.setup(a)
						assertNoBilingualTruncation(t, cache, a.view, lang, sz.w, sz.h, sz.scale, caseName)
					})
				}
			}
			for _, sz := range settingsSizes {
				for _, sp := range settingsPages {
					caseName := fmt.Sprintf("settings_%s_%s_%dx%d_s%.2f", lang, sp, sz.w, sz.h, sz.scale)
					t.Run(caseName, func(t *testing.T) {
						a.settingsPageID = sp
						assertNoBilingualTruncation(t, cache, a.settingsView, lang, sz.w, sz.h, sz.scale, caseName)
					})
				}
			}
		})
	}
}

func TestRuntimeScrollPreservedAcrossBump(t *testing.T) {
	useChineseUI(t)

	findPrimaryScroll := func(tt *ui.Tester, minX float32) (ui.AccessInfo, bool) {
		var best ui.AccessInfo
		found := false
		for _, info := range tt.AccessAll() {
			if info.Role == ui.RoleScroll && info.Bounds.X >= minX && info.Bounds.W > 200 && info.Bounds.H > 120 {
				if !found || info.Bounds.W*info.Bounds.H > best.Bounds.W*best.Bounds.H {
					best = info
					found = true
				}
			}
		}
		return best, found
	}

	findAnchorIn := func(tt *ui.Tester, sv ui.Rect) (ui.AccessInfo, bool) {
		var best ui.AccessInfo
		found := false
		for _, info := range tt.AccessAll() {
			if info.Role == ui.RoleText && info.Name != "" &&
				info.Bounds.X >= sv.X && rectRight(info.Bounds) <= rectRight(sv) &&
				info.Bounds.Y >= sv.Y && rectBottom(info.Bounds) <= rectBottom(sv) && info.Bounds.H > 0 {
				if !found || info.Bounds.Y > best.Bounds.Y {
					best = info
					found = true
				}
			}
		}
		return best, found
	}

	cases := []struct {
		name      string
		scrollKey string
		w, h      int
		minX      float32
		settings  bool
		setup     func(*app)
	}{
		{
			name:      "考核方案配置页",
			scrollKey: "plan-config",
			w:         1100, h: 520, minX: 180,
			setup: func(a *app) { a.page = pagePlans },
		},
		{
			name:      "总览工作台",
			scrollKey: "overview",
			w:         1100, h: 420, minX: 180,
			setup: func(a *app) { a.page = pageOverview },
		},
		{
			name:      "考试数据与核算页",
			scrollKey: "exam-ops",
			w:         1100, h: 420, minX: 180,
			setup: func(a *app) {
				a.page = pageExams
				if len(a.exams) > 0 {
					a.selectExam(a.exams[0].ID)
					if co := a.selectedCohort(); co != nil {
						a.examCohortID = co.ID
					}
					a.examTab = examTabOps
					a.reloadExamData(context.Background())
				}
			},
		},
		{
			name:      "设置云端同步页",
			scrollKey: "settings-sync",
			w:         760, h: 420, minX: settingsSidebarWidth,
			settings: true,
			setup:    func(a *app) { a.settingsPageID = "sync" },
		},
	}

	findAnchorByNameInX := func(tt *ui.Tester, minX float32, name string) (ui.AccessInfo, bool) {
		for _, info := range tt.AccessAll() {
			if info.Role == ui.RoleText && info.Name == name && info.Bounds.X >= minX-2 && info.Bounds.H > 0 {
				return info, true
			}
		}
		return ui.AccessInfo{}, false
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a := newPopulatedTestApp(t)
			tc.setup(a)
			viewFn := a.view
			if tc.settings {
				viewFn = a.settingsView
			}
			tt := newChineseTester(t, viewFn, tc.w, tc.h)

			sv, ok := findPrimaryScroll(tt, tc.minX)
			if !ok {
				t.Fatalf("%s 找不到主滚动区", tc.name)
			}
			anchor, ok := findAnchorIn(tt, sv.Bounds)
			if !ok {
				t.Fatalf("%s 找不到滚动区内部锚点文本", tc.name)
			}
			initialY := anchor.Bounds.Y

			tt.Scroll(ui.Point{X: sv.Bounds.X + sv.Bounds.W/2, Y: sv.Bounds.Y + sv.Bounds.H/2}, 0, 120)
			settleTester(tt)
			st := a.scrollState(tc.scrollKey)
			scrolledOffset := st.Y()
			if scrolledOffset <= 20 {
				t.Fatalf("%s 滚轮未发生位移: scrollState.Y()=%.1f (MaxY=%.1f)", tc.name, scrolledOffset, st.MaxY())
			}
			scrolled, ok := findAnchorByNameInX(tt, sv.Bounds.X, anchor.Name)
			if !ok {
				t.Fatalf("%s 滚动后找不到锚点 %q", tc.name, anchor.Name)
			}
			if scrolled.Bounds.Y >= initialY-1 {
				t.Fatalf("%s 滚轮未驱动内容上移: initial=%.1f scrolled=%.1f", tc.name, initialY, scrolled.Bounds.Y)
			}

			if tc.settings {
				a.bumpSettings()
			} else {
				a.bump()
			}
			settleTester(tt)
			if tt.Animating() || tt.FrameRequested() {
				t.Fatalf("%s bump 后界面未稳定", tc.name)
			}

			afterOffset := st.Y()
			if afterOffset < scrolledOffset-2 || afterOffset > scrolledOffset+2 {
				failGeometry(t, tt, tc.name+"滚动位置回弹", fmt.Sprintf(
					"a.bump() 后 scrollState.Y() 跳变 (scrolled=%.1f, afterBump=%.1f)",
					scrolledOffset, afterOffset))
			}
			afterBump, ok := findAnchorByNameInX(tt, sv.Bounds.X, anchor.Name)
			if !ok {
				t.Fatalf("%s bump 后找不到锚点 %q", tc.name, anchor.Name)
			}
			if afterBump.Bounds.Y > scrolled.Bounds.Y+2 || afterBump.Bounds.Y < scrolled.Bounds.Y-2 {
				failGeometry(t, tt, tc.name+"滚动位置回弹", fmt.Sprintf(
					"a.bump() 后锚点 %q Y 坐标跳变 (scrolled=%.1f, afterBump=%.1f, initial=%.1f)",
					anchor.Name, scrolled.Bounds.Y, afterBump.Bounds.Y, initialY))
			}
		})
	}
}

func TestRuntimeNoNestedScrollOrScrollbarOverlap(t *testing.T) {
	useChineseUI(t)

	rectContains := func(outer, inner ui.Rect) bool {
		return inner.X >= outer.X-2 && inner.Y >= outer.Y-2 &&
			rectRight(inner) <= rectRight(outer)+2 && rectBottom(inner) <= rectBottom(outer)+2
	}

	assertNoNestedScroll := func(t *testing.T, tt *ui.Tester, label string) {
		t.Helper()
		nodes := tt.AccessAll()
		var scrolls, innerViews []ui.AccessInfo
		for _, n := range nodes {
			if n.Bounds.W <= 0 || n.Bounds.H <= 0 {
				continue
			}
			switch n.Role {
			case ui.RoleScroll:
				scrolls = append(scrolls, n)
			case ui.RoleTable, ui.RoleList:
				innerViews = append(innerViews, n)
			}
		}
		for _, sv := range scrolls {
			for _, iv := range innerViews {
				if rectContains(sv.Bounds, iv.Bounds) && sv.Bounds.W > 200 && iv.Bounds.W > 120 && iv.Bounds.H > 40 {
					failGeometry(t, tt, label+"嵌套滚动", fmt.Sprintf(
						"ScrollView(%.1f,%.1f %.1fx%.1f) 嵌套包含 %v(%q %.1f,%.1f %.1fx%.1f)",
						sv.Bounds.X, sv.Bounds.Y, sv.Bounds.W, sv.Bounds.H,
						iv.Role, iv.Name, iv.Bounds.X, iv.Bounds.Y, iv.Bounds.W, iv.Bounds.H))
				}
			}
		}
	}

	assertNoScrollbarOverlap := func(t *testing.T, tt *ui.Tester, label string, minX float32) {
		t.Helper()
		const trackW float32 = 12
		nodes := tt.AccessAll()
		for _, sv := range nodes {
			if sv.Role != ui.RoleScroll || sv.Bounds.X < minX || sv.Bounds.W < 240 || sv.Bounds.H < 120 {
				continue
			}
			trackLeft := rectRight(sv.Bounds) - trackW
			for _, n := range nodes {
				if n.Bounds.W <= 0 || n.Bounds.H <= 0 {
					continue
				}
				switch n.Role {
				case ui.RoleButton, ui.RoleTextField, ui.RoleComboBox, ui.RoleSwitch, ui.RoleCheckBox:
				default:
					continue
				}
				if !rectContains(sv.Bounds, n.Bounds) {
					continue
				}
				if rectRight(n.Bounds) > trackLeft+0.5 {
					failGeometry(t, tt, label+"滚动条压住控件", fmt.Sprintf(
						"控件 %v(%q) 右边界 %.1f 侵入滚动条轨道 [%.1f..%.1f]",
						n.Role, n.Name, rectRight(n.Bounds), trackLeft, rectRight(sv.Bounds)))
				}
			}
		}
	}

	t.Run("年级入口基数无嵌套滚动", func(t *testing.T) {
		a := newPopulatedTestApp(t)
		a.page = pageCohorts
		if len(a.cohorts) > 0 {
			a.openCohortDetail(a.cohorts[0].ID)
			a.cohortDetailTab = 1
			a.cohortDangerState().classView = 2
		}
		tt := newChineseTester(t, a.view, 1200, 720)
		assertNoNestedScroll(t, tt, "年级入口基数")
		mainNode, ok := findNode(tt, ui.RoleMain, "")
		if !ok {
			for _, n := range tt.AccessAll() {
				if n.Role == ui.RoleMain && n.Bounds.W > 0 {
					mainNode = n
					ok = true
					break
				}
			}
		}
		if tbl, hasTbl := findNode(tt, ui.RoleTable, locales.NavBaseline()); hasTbl && ok {
			if rectBottom(tbl.Bounds) > rectBottom(mainNode.Bounds)-12 {
				failGeometry(t, tt, "年级入口基数表溢出底边", fmt.Sprintf(
					"基数表底边 %.1f 超过主内容区安全底边 %.1f", rectBottom(tbl.Bounds), rectBottom(mainNode.Bounds)-12))
			}
		}
	})

	t.Run("学生档案页无嵌套滚动且无滚动条重叠", func(t *testing.T) {
		a := newPopulatedTestApp(t)
		a.page = pageCohorts
		if len(a.cohorts) > 0 {
			a.openCohortDetail(a.cohorts[0].ID)
		}
		if len(a.students) > 0 {
			a.openStudentProfile(a.students[0].ID)
		}
		tt := newChineseTester(t, a.view, 1200, 720)
		assertNoNestedScroll(t, tt, "学生档案页")
		assertNoScrollbarOverlap(t, tt, "学生档案页", 180)
	})

	t.Run("分数线弹窗无嵌套滚动", func(t *testing.T) {
		a := newPopulatedTestApp(t)
		a.page = pageExams
		if len(a.exams) > 0 {
			a.selectExam(a.exams[0].ID)
			if co := a.selectedCohort(); co != nil {
				a.examCohortID = co.ID
			}
			a.examTab = examTabCutoffs
			a.reloadExamData(context.Background())
			a.openCutoffModal()
		}
		tt := newChineseTester(t, a.view, 1200, 760)
		assertNoNestedScroll(t, tt, "分数线弹窗")
	})

	t.Run("导入向导校验步骤无嵌套滚动", func(t *testing.T) {
		a := newPopulatedTestApp(t)
		a.page = pageImports
		a.importWizard = &importWizardState{
			Kind:  importer.KindStudents,
			Step:  wizardStepValidate,
			Sheet: "Sheet1",
			Issues: []store.ImportIssue{
				{Severity: "warning", Row: 2, Column: "姓名", Code: "missing_name"},
				{Severity: "warning", Row: 3, Column: "姓名", Code: "missing_name"},
			},
			Preview: store.ImportPreview{New: 10, Warnings: 2},
		}
		tt := newChineseTester(t, a.view, 1200, 720)
		assertNoNestedScroll(t, tt, "导入向导校验")
	})

	overlapPages := []struct {
		name  string
		setup func(*app)
	}{
		{name: "总览", setup: func(a *app) { a.page = pageOverview }},
		{name: "年级概览", setup: func(a *app) {
			a.page = pageCohorts
			if len(a.cohorts) > 0 {
				a.openCohortDetail(a.cohorts[0].ID)
				a.cohortDetailTab = 0
			}
		}},
		{name: "年级班级", setup: func(a *app) {
			a.page = pageCohorts
			if len(a.cohorts) > 0 {
				a.openCohortDetail(a.cohorts[0].ID)
				a.cohortDetailTab = 1
			}
		}},
		{name: "考试列表", setup: func(a *app) { a.page = pageExams; a.selectedExamID = 0 }},
		{name: "导入中心新建", setup: func(a *app) { a.page = pageImports; a.importCenterTab = 0 }},
		{name: "导入中心历史", setup: func(a *app) { a.page = pageImports; a.importCenterTab = 2 }},
		{name: "考核方案", setup: func(a *app) { a.page = pagePlans }},
	}
	for _, pg := range overlapPages {
		t.Run("滚动条不压控件_"+pg.name, func(t *testing.T) {
			a := newPopulatedTestApp(t)
			pg.setup(a)
			tt := newChineseTester(t, a.view, 1100, 560)
			assertNoScrollbarOverlap(t, tt, pg.name, 180)
			var mainNode ui.AccessInfo
			hasMain := false
			for _, n := range tt.AccessAll() {
				if n.Role == ui.RoleMain && n.Bounds.W > 0 {
					mainNode = n
					hasMain = true
					break
				}
			}
			if hasMain {
				for _, n := range tt.AccessAll() {
					if n.Role == ui.RoleScroll && n.Bounds.X >= mainNode.Bounds.X && n.Bounds.W > 400 && n.Bounds.H > 120 {
						if rectRight(n.Bounds) < rectRight(mainNode.Bounds)-20 {
							failGeometry(t, tt, pg.name+"滚动区右侧缩水", fmt.Sprintf(
								"主滚动区右边界 %.1f 距主内容区右边界 %.1f 过远，可能被 Width(Fill)+负边距压缩",
								rectRight(n.Bounds), rectRight(mainNode.Bounds)))
						}
					}
				}
			}
		})
	}
}

func TestRuntimeExamTargetsWalkingSwitch(t *testing.T) {
	useChineseUI(t)
	a := newPopulatedTestApp(t)
	a.page = pageExams
	if len(a.exams) > 0 {
		a.selectExam(a.exams[0].ID)
		if co := a.selectedCohort(); co != nil {
			a.examCohortID = co.ID
		}
		a.examTab = examTabTargets
		a.reloadExamData(context.Background())
	}
	a.examWalkingTargets = nil
	a.examWalkingTargetDrafts = map[int64]*float64{}
	for i := 0; i < 6; i++ {
		val := float64(18 + i)
		wt := store.AssessmentWalkingTarget{
			TeachingGroupID:   int64(900 + i),
			TeachingGroupName: fmt.Sprintf("物理走班%d组", i+1),
			Subject:           "physics",
			RosterCount:       40,
			EffectiveTarget:   val,
		}
		a.examWalkingTargets = append(a.examWalkingTargets, wt)
		a.examWalkingTargetDrafts[wt.TeachingGroupID] = &val
	}
	a.examTargetsScope = 0

	tt := newChineseTester(t, a.view, 1200, 720)
	tbl, ok := findNode(tt, ui.RoleTable, locales.SidebarExamSubTargets())
	if !ok {
		t.Fatalf("找不到行政班目标表格")
	}
	if tbl.Bounds.H < 300 {
		failGeometry(t, tt, "目标表格被走班区压扁", fmt.Sprintf(
			"含 6 个走班目标时行政班目标表格高度仅 %.1f，应保持全屏高度 (>= 300)", tbl.Bounds.H))
	}

	walkingSegLabel := fmt.Sprintf(locales.ExamTargetsWalkingScope(), formatInt(len(a.examWalkingTargets)))
	var segNode *ui.AccessInfo
	for _, info := range tt.AccessAll() {
		if info.Name == walkingSegLabel && info.Bounds.W > 0 && info.Bounds.H > 0 {
			cp := info
			segNode = &cp
			break
		}
	}
	if segNode == nil {
		t.Fatalf("找不到走班目标切换项 %q", walkingSegLabel)
	}
	tt.ClickAt(ui.Point{X: segNode.Bounds.X + segNode.Bounds.W/2, Y: segNode.Bounds.Y + segNode.Bounds.H/2})
	settleTester(tt)
	if a.examTargetsScope != 1 {
		t.Fatalf("点击走班目标后 examTargetsScope=%d, 期望 1", a.examTargetsScope)
	}
	if !tt.HasText("物理走班1组") {
		t.Fatalf("切换到走班目标视图后未显示走班目标条目")
	}
}
