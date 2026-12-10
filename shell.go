package main

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strconv"

	"github.com/egoist/mygo/plugins/glass"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"tally/internal/importer"
	"tally/internal/store"
	"tally/locales"
)

type pageID string

const (
	pageOverview    pageID = "overview"
	pageBaseData    pageID = "base_data"
	pageCohorts     pageID = "cohorts"
	pageStudents    pageID = "students"
	pageFaculty     pageID = "faculty"
	pageGroups      pageID = "groups"
	pageBaseline    pageID = "baseline"
	pageExams       pageID = "exams"
	pageQuality     pageID = "quality"
	pageImports     pageID = "imports"
	pageAssessments pageID = "assessments"
	pageResults     pageID = "results"
	pageAnalysis    pageID = "analysis"
	pagePlans       pageID = "plans"
	pageHelp        pageID = "help"
)

// importReturnContext 记录从某页面跳转到独立「数据导入」页时的来源上下文，用于导入后一键返回。
type importReturnContext struct {
	Page           pageID
	BaseDataTab    int
	StudentsSubTab int
	ExamID         int64
	ExamTab        int
	Label          string
}

// sidebarWidth 是左侧栏的展开基准宽度；收起时完全隐藏（0），由顶部 44px 导航栏统一控制，彻底避免 macOS 红绿灯溢出。
const (
	sidebarWidth        = 232
	sidebarCompactWidth = 0
	topNavBarHeight     = 44
)

// isSidebarCompact 判断侧栏当前是否处于收起隐藏模式；窗口宽度跨越 1040px 时自动切换，也支持顶部导航栏按钮手动切换。
func (a *app) isSidebarCompact() bool {
	c := ui.Current()
	winW := c.Size().Peek().Width
	autoCompact := winW > 0 && winW < 1040
	if autoCompact != a.sidebarAutoCompact {
		a.sidebarAutoCompact = autoCompact
		a.sidebarManualCompact = nil
	}
	if a.sidebarManualCompact != nil {
		return *a.sidebarManualCompact
	}
	return autoCompact
}

// effectiveSidebarWidth 返回当前左侧栏的实际宽度，收起时为 0，展开时随系统文字缩放弹性放大。
func (a *app) effectiveSidebarWidth(t ui.Theme) float32 {
	if a.isSidebarCompact() {
		return 0
	}
	scaled := float32(math.Ceil(float64(sidebarWidth) * float64(textScale(t))))
	if scaled < sidebarWidth {
		return sidebarWidth
	}
	return scaled
}

// topStripHeight 是窗口顶部导航栏基准高度。
const topStripHeight = topNavBarHeight

// pagePadding 是页面内容距窗口两侧与底部的距离。
const pagePadding = 28

func (a *app) normalizedPage() pageID {
	if a.page == "" {
		return pageOverview
	}
	return a.page
}

// pageDisplayLabel 返回页面用于返回条与提示语的本地化名称。
func (a *app) pageDisplayLabel(page pageID) string {
	switch page {
	case pageBaseData:
		return locales.NavBaseData()
	case pageCohorts:
		return locales.NavCohorts()
	case pageStudents:
		return locales.NavStudents()
	case pageFaculty:
		return locales.NavTeachers()
	case pageGroups:
		return locales.NavGroups()
	case pageBaseline:
		return locales.NavBaseline()
	case pageExams:
		return locales.NavExams()
	case pageQuality:
		return locales.NavQuality()
	case pageImports:
		return locales.NavDataImport()
	case pageAssessments:
		return locales.NavExamHub()
	case pageResults:
		return locales.NavResults()
	case pageAnalysis:
		return locales.NavAnalysis()
	case pagePlans:
		return locales.NavPlans()
	case pageHelp:
		return locales.NavHelp()
	default:
		return locales.NavOverview()
	}
}

// hasUnsavedChanges 汇总当前页面的未保存草稿状态，供导航切换与工作区切换统一守卫。
func (a *app) hasUnsavedChanges() bool {
	return a.planConfigDirty() || a.examTargetsDirty()
}

// guardNavigation 在离开含未保存草稿的页面前弹出三态保护确认；无脏数据时直接执行。
func (a *app) guardNavigation(action func()) {
	if action == nil {
		return
	}
	if !a.hasUnsavedChanges() {
		action()
		return
	}
	a.pendingNavAction = action
	a.unsavedGuardOpen = true
	a.bump()
}

// navigateTo 统一执行侧栏及页内主页面跳转，并经过未保存保护检查。
func (a *app) navigateTo(page pageID) {
	a.guardNavigation(func() {
		if page != pageImports {
			a.importWizard = nil
			a.importReturn = nil
		}
		a.page = page
		a.lastPage = page
		ctx := context.Background()
		switch page {
		case pageAnalysis:
			a.reloadAnalysis(ctx)
		case pageQuality:
			a.reloadQuality(ctx)
		case pageOverview:
			a.reloadSchoolOverview(ctx)
		case pageCohorts:
			a.reloadCohorts(ctx)
		case pageFaculty:
			a.reloadTeacherDirectory(ctx)
		case pageExams:
			a.reloadExams(ctx)
		case pageAssessments:
			a.reloadAssessments(ctx)
		case pageImports:
			a.reloadDataPages(ctx)
		}
		a.bump()
	})
}

// openDataImport 记录当前来源上下文并跳转到独立「数据导入」页，按需预选导入类型与考试。
func (a *app) openDataImport(kind string, examID, cohortID int64) {
	if examID == 0 && kind != "" && kind != importer.KindSchoolRoster && a.selectedCohort() != nil && !a.stageEditable() {
		a.dataError = locales.StageReadOnly()
		a.bump()
		return
	}
	a.guardNavigation(func() {
		origin := a.normalizedPage()
		if origin != pageImports {
			a.importReturn = &importReturnContext{
				Page:           origin,
				BaseDataTab:    a.cohortDetailTab,
				StudentsSubTab: a.cohortDangerState().classView,
				ExamID:         a.selectedExamID,
				ExamTab:        a.examTab,
				Label:          a.pageDisplayLabel(origin),
			}
		}
		a.page = pageImports
		a.importCenterTab = 0
		if examID != 0 {
			a.importCenterScope = importScopeExam
			a.importCenterExamID = examID
			a.importWizard = nil
			a.openExamImportWizard(kind, examID, cohortID)
			a.bump()
			return
		}
		if kind == importer.KindSchoolRoster || kind == "" {
			a.importCenterScope = importScopeSchool
		} else {
			a.importCenterScope = importScopeStage
		}
		if cohortID != 0 {
			a.selectedCohortID = strconv.FormatInt(cohortID, 10)
			a.reloadSelectedCohort(context.Background())
		} else if a.selectedCohort() == nil && len(a.cohorts) > 0 {
			for _, co := range a.cohorts {
				if co.CurrentPhase != "graduated" {
					a.selectedCohortID = strconv.FormatInt(co.ID, 10)
					break
				}
			}
			if a.selectedCohortID == "" {
				a.selectedCohortID = strconv.FormatInt(a.cohorts[0].ID, 10)
			}
			a.reloadSelectedCohort(context.Background())
		}
		if kind != "" {
			a.openImportWizard(kind)
		}
		a.bump()
	})
}

// returnFromImport 关闭导入向导并恢复进入「数据导入」前的页面与上下文，同时刷新工作区数据。
func (a *app) returnFromImport() {
	ret := a.importReturn
	a.importWizard = nil
	a.importReturn = nil
	ctx := context.Background()
	a.reloadSchoolOverview(ctx)
	if a.selectedCohort() != nil {
		a.reloadSelectedCohort(ctx)
	}
	if ret == nil {
		a.bump()
		return
	}
	a.page = ret.Page
	a.cohortDetailTab = ret.BaseDataTab
	if a.cohortDetailTab == 1 {
		a.cohortDangerState().classView = ret.StudentsSubTab
	}
	if ret.ExamID != 0 {
		a.selectedExamID = ret.ExamID
		a.examTab = ret.ExamTab
		a.reloadExamData(ctx)
	}
	if a.page == pageQuality {
		a.reloadQuality(ctx)
	}
	a.bump()
}

// topStrip 返回窗口顶部导航栏需要占用的竖直高度。
func topStrip() float32 {
	c := ui.Current()
	return max(c.TitleBar().Peek().Height, topNavBarHeight)
}

// pageInsets 返回主内容区需要的上、右、下、左内边距（顶部已有独立导航栏，不再叠加系统标题栏高度）。
func pageInsets() (top, right, bottom, left float32) {
	return 20, pagePadding, pagePadding, pagePadding
}

func (a *app) view() {
	a.ensureSignals()
	applyNativeTheme()
	c := ui.Current()
	a.mainCtx = c
	ui.OnCleanup(func() {
		if a.mainCtx == c {
			a.mainCtx = nil
		}
	})
	ui.Watch(a.rev.Get, func(_, _ uint64) {
		if a.mainToast != "" {
			msg := a.mainToast
			a.mainToast = ""
			c.AddToast(ui.Toast{Title: msg})
		}
	})
	ui.Dynamic(func() {
		a.rev.Get()
		_ = c.Locale()
		_ = c.Preferences()
		_ = c.Size().Get()
		_ = c.TitleBar().Get()
		a.renderMainShell()
	})
}

func (a *app) renderMainShell() {
	p := uiPaletteFor()
	hidden := a.isSidebarCompact()
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(p.canvas)).Children(func() {
		a.topNavBar(p, hidden)
		ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(p.border), s.NoShrink(true))
		ui.Row().Style(s.Width(s.Fill), s.Grow(1), s.Shrink(1), s.MinHeight(0), s.Align(s.Stretch), s.Background(p.canvas)).Children(func() {
			if !hidden {
				a.sidebar(p)
				ui.Box().Style(s.Width(1), s.Height(s.Fill), s.Background(p.border), s.NoShrink(true))
			}
			top, right, bottom, left := pageInsets()
			ui.Box().Style(
				s.Grow(1), s.Shrink(1), s.MinHeight(0), s.MinWidth(0), s.Height(s.Fill),
				s.Background(p.canvas),
			).Children(func() {
				ui.Column().Style(
					s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0), s.MinWidth(0),
					s.Padding(top, right, bottom, left),
				).Role(ui.RoleMain).Children(func() {
					if a.loadError != "" {
						errorState(p, locales.PlanLoadError(), a.loadError, func() {
							a.loadError = ""
							a.load()
							a.bump()
						}, func() {
							a.openSettings()
						})
						return
					}
					a.pageContent(p)
				})
				ui.Box().Style(
					s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Height(top),
				).Material(glass.ScrollEdge{})
			})
		})
	})
	a.newCohortModal(p)
	a.stageReviewModal(p)
	a.promoteCohortModal(p)
	a.graduateCohortModal(p)
	a.newClassModal(p)
	a.headTeacherModal(p)
	a.classTrendModal(p)
	a.newWalkingGroupModal(p)
	a.walkingStudentsModal(p)
	a.assignTeacherModal(p)
	a.newStudentModal(p)
	a.studentEventModal(p)
	a.editTeacherModal(p)
	a.baselineEditModal(p)
	a.walkingMergeModal(p)
	a.newTeacherModal(p)
	a.newExamModal(p)
	a.statGroupModal(p)
	a.statGroupDeleteDialog(p)
	a.zeroModal(p)
	a.resultDetailModal(p)
	a.runCompareDrawer(p)
	a.qualityFixDrawer(p)
	a.analysisSaveViewModal(p)
	a.analysisDeleteViewDialog(p)
	a.planSaveDialog(p)
	a.importUndoConfirmModal(p)
	a.renderUnsavedGuard(p)
}

func (a *app) renderUnsavedGuard(p uiPalette) {
	unsavedGuardModal(p, "unsaved-nav", &a.unsavedGuardOpen, "", "", func(act unsavedGuardAction) {
		switch act {
		case unsavedGuardStay:
			a.pendingNavAction = nil
			a.bump()
		case unsavedGuardDiscard:
			if a.planConfigDirty() {
				a.loadPlanConfig()
			}
			if a.examTargetsDirty() {
				a.reloadExamData(context.Background())
			}
			pending := a.pendingNavAction
			a.pendingNavAction = nil
			if pending != nil {
				pending()
			}
			a.bump()
		case unsavedGuardSave:
			ok := true
			if a.planConfigDirty() {
				a.savePlan(true)
				if a.planError != "" {
					ok = false
				} else if a.planMessage != "" {
					a.notifyMain(a.planMessage)
					a.planMessage = ""
				}
			}
			if ok && a.examTargetsDirty() {
				a.saveExamTargets()
				if a.examError != "" {
					ok = false
				}
			}
			if ok {
				pending := a.pendingNavAction
				a.pendingNavAction = nil
				if pending != nil {
					pending()
				}
			} else {
				a.pendingNavAction = nil
			}
			a.bump()
		default:
			a.pendingNavAction = nil
			a.bump()
		}
	})
}

// maxSidebarActiveCohorts 限制侧栏「在读年级」直接展开的最大年级数，超出时在底部提供「全部年级」入口。
const maxSidebarActiveCohorts = 5

type sidebarCohortItem struct {
	Cohort     store.Cohort
	ClassCount int
}

func phaseSortRank(phase string) int {
	switch phase {
	case store.PhaseG1:
		return 0
	case store.PhaseG2:
		return 1
	case store.PhaseG3:
		return 2
	default:
		return 3
	}
}

// sidebarActiveCohorts 返回按学段（高一、高二、高三）排序的全校在读年级及其班级数量。
func (a *app) sidebarActiveCohorts() []sidebarCohortItem {
	classCountByID := make(map[int64]int, len(a.schoolOverview.ActiveCohorts))
	for _, card := range a.schoolOverview.ActiveCohorts {
		classCountByID[card.Cohort.ID] = card.ClassCount
	}
	items := make([]sidebarCohortItem, 0, len(a.cohorts))
	seen := make(map[int64]bool, len(a.cohorts))
	for _, co := range a.cohorts {
		if co.CurrentPhase == store.PhaseGraduated {
			continue
		}
		seen[co.ID] = true
		items = append(items, sidebarCohortItem{
			Cohort:     co,
			ClassCount: classCountByID[co.ID],
		})
	}
	for _, card := range a.schoolOverview.ActiveCohorts {
		if card.Cohort.CurrentPhase == store.PhaseGraduated || seen[card.Cohort.ID] {
			continue
		}
		seen[card.Cohort.ID] = true
		items = append(items, sidebarCohortItem{
			Cohort:     card.Cohort,
			ClassCount: card.ClassCount,
		})
	}
	sort.SliceStable(items, func(i, j int) bool {
		ri, rj := phaseSortRank(items[i].Cohort.CurrentPhase), phaseSortRank(items[j].Cohort.CurrentPhase)
		if ri != rj {
			return ri < rj
		}
		if items[i].Cohort.EnrollmentYear != items[j].Cohort.EnrollmentYear {
			return items[i].Cohort.EnrollmentYear > items[j].Cohort.EnrollmentYear
		}
		return items[i].Cohort.ID < items[j].Cohort.ID
	})
	return items
}

func (a *app) sidebarGraduatedCount() int {
	count := a.schoolOverview.GraduatedCount
	if count > 0 {
		return count
	}
	for _, co := range a.cohorts {
		if co.CurrentPhase == store.PhaseGraduated {
			count++
		}
	}
	return count
}

func (a *app) sidebarCohortLabel(co store.Cohort) string {
	return fmt.Sprintf(locales.SidebarCohortLabel(), a.stageName(co.CurrentPhase), co.EnrollmentYear)
}

func (a *app) sidebarGradeGlyph(phase string) string {
	switch phase {
	case store.PhaseG1:
		return locales.SidebarGradeGlyphG1()
	case store.PhaseG2:
		return locales.SidebarGradeGlyphG2()
	case store.PhaseG3:
		return locales.SidebarGradeGlyphG3()
	default:
		return locales.SidebarGradeGlyphOther()
	}
}

func (a *app) isSidebarCohortActive(cohortID int64) bool {
	if a.importWizardActive() || a.normalizedPage() != pageCohorts || !a.cohortDetailOpen {
		return false
	}
	sel := a.selectedCohort()
	return sel != nil && sel.ID == cohortID
}

// openSidebarCohort 从侧栏一键切换到目标年级详情，跨年级切换时保留当前 cohortDetailTab（Tab Memory）。
func (a *app) openSidebarCohort(cohortID int64) {
	a.guardNavigation(func() {
		a.importWizard = nil
		a.importReturn = nil
		a.studentProfileOpen = false
		a.studentProfileStack = nil
		a.selectedStudentID = 0
		if a.cohortDetailTab < 0 || a.cohortDetailTab > 3 {
			a.cohortDetailTab = 0
		}
		a.page = pageCohorts
		a.lastPage = pageCohorts
		a.openCohortDetail(cohortID)
		a.bump()
	})
}

func (a *app) openCohortsArchiveList(filter int) {
	a.guardNavigation(func() {
		a.importWizard = nil
		a.importReturn = nil
		a.cohortArchiveFilter = filter
		a.cohortDetailOpen = false
		a.studentProfileOpen = false
		a.studentProfileStack = nil
		a.selectedStudentID = 0
		a.page = pageCohorts
		a.lastPage = pageCohorts
		a.reloadCohorts(context.Background())
		a.bump()
	})
}

type topBreadcrumbItem struct {
	Label  string
	Action func()
}

func (a *app) canNavigateBack() bool {
	if a.importWizardActive() {
		return a.importReturn != nil
	}
	page := a.normalizedPage()
	switch page {
	case pageCohorts, pageBaseData:
		return a.studentProfileOpen || a.cohortDetailOpen
	case pageFaculty:
		return a.teacherProfileOpen
	case pageExams:
		return a.examPrepOpen || a.selectedExamID != 0
	default:
		return false
	}
}

func (a *app) navigateBack() {
	if a.importWizardActive() && a.importReturn != nil {
		a.returnFromImport()
		return
	}
	page := a.normalizedPage()
	switch page {
	case pageCohorts, pageBaseData:
		if a.studentProfileOpen {
			a.closeStudentProfile()
			a.bump()
			return
		}
		if a.cohortDetailOpen {
			a.cohortDetailOpen = false
			a.dataError = ""
			a.dataMessage = ""
			a.bump()
			return
		}
	case pageFaculty:
		if a.teacherProfileOpen {
			a.closeTeacherProfile()
			a.bump()
			return
		}
	case pageExams:
		if a.examPrepOpen {
			a.examPrepOpen = false
			a.bump()
			return
		}
		if a.selectedExamID != 0 {
			a.guardNavigation(func() {
				a.selectedExamID = 0
				a.exam = store.Exam{}
				a.examError = ""
				a.examMessage = ""
				a.bump()
			})
			return
		}
	}
}

func (a *app) topNavBreadcrumbs() []topBreadcrumbItem {
	if a.importWizardActive() {
		return []topBreadcrumbItem{
			{Label: locales.NavDataImport(), Action: func() {
				if a.importReturn != nil {
					a.returnFromImport()
				} else {
					a.importWizard = nil
					a.bump()
				}
			}},
			{Label: importKindName(a.importWizard.Kind)},
		}
	}
	page := a.normalizedPage()
	switch page {
	case pageOverview:
		return []topBreadcrumbItem{{Label: locales.NavOverview()}}
	case pageImports:
		return []topBreadcrumbItem{{Label: locales.NavDataImport()}}
	case pageCohorts, pageBaseData:
		if a.studentProfileOpen && a.studentProfile.Student.ID > 0 {
			cohortName := a.cohortName(a.studentProfile.Cohort.EnrollmentYear)
			items := make([]topBreadcrumbItem, 0, 3+len(a.studentProfileStack))
			items = append(items,
				topBreadcrumbItem{Label: locales.CohortDetailBackToList(), Action: func() {
					a.studentProfileStack = nil
					a.studentProfileOpen = false
					a.selectedStudentID = 0
					a.cohortDetailOpen = false
					a.bump()
				}},
				topBreadcrumbItem{Label: cohortName, Action: func() {
					a.studentProfileStack = nil
					a.studentProfileOpen = false
					a.selectedStudentID = 0
					a.bump()
				}},
			)
			for idx, entry := range a.studentProfileStack {
				target := idx
				items = append(items, topBreadcrumbItem{
					Label: entry.Name,
					Action: func() {
						a.popStudentProfileStack(target)
						a.bump()
					},
				})
			}
			items = append(items, topBreadcrumbItem{Label: a.studentProfile.Student.Name})
			return items
		}
		if a.cohortDetailOpen {
			if cohort := a.selectedCohort(); cohort != nil {
				return []topBreadcrumbItem{
					{Label: locales.CohortDetailBackToList(), Action: func() {
						a.cohortDetailOpen = false
						a.dataError = ""
						a.dataMessage = ""
						a.bump()
					}},
					{Label: a.cohortName(cohort.EnrollmentYear)},
				}
			}
		}
		return []topBreadcrumbItem{{Label: locales.NavCohorts()}}
	case pageFaculty:
		if a.teacherProfileOpen && a.teacherProfile.Teacher.ID > 0 {
			if a.teacherProfileReturnCohort > 0 {
				cohortTitle := locales.NavCohorts()
				for _, co := range a.cohorts {
					if co.ID == a.teacherProfileReturnCohort {
						cohortTitle = a.cohortName(co.EnrollmentYear)
						break
					}
				}
				return []topBreadcrumbItem{
					{Label: cohortTitle, Action: func() { a.closeTeacherProfile(); a.bump() }},
					{Label: locales.CohortTabClasses(), Action: func() { a.closeTeacherProfile(); a.bump() }},
					{Label: a.teacherProfile.Teacher.Name},
				}
			}
			return []topBreadcrumbItem{
				{Label: locales.TeachersDirectoryTitle(), Action: func() { a.closeTeacherProfile(); a.bump() }},
				{Label: a.teacherProfile.Teacher.Name},
			}
		}
		return []topBreadcrumbItem{{Label: locales.NavTeachers()}}
	case pageExams:
		if a.examPrepOpen {
			return []topBreadcrumbItem{
				{Label: locales.NavExamHub(), Action: func() {
					a.examPrepOpen = false
					a.selectedExamID = 0
					a.bump()
				}},
				{Label: locales.ExamPrepTitle()},
			}
		}
		if a.selectedExamID != 0 && a.exam.ID != 0 {
			return []topBreadcrumbItem{
				{Label: locales.NavExamHub(), Action: func() {
					a.guardNavigation(func() {
						a.selectedExamID = 0
						a.exam = store.Exam{}
						a.examError = ""
						a.examMessage = ""
						a.bump()
					})
				}},
				{Label: a.exam.Name},
			}
		}
		return []topBreadcrumbItem{{Label: locales.NavExamHub(), Action: func() {
			a.selectedExamID = 0
			a.navigateTo(pageExams)
		}}, {Label: locales.ExamHubTabExams()}}
	case pageAssessments:
		return []topBreadcrumbItem{{Label: locales.NavExamHub(), Action: func() {
			a.selectedExamID = 0
			a.navigateTo(pageExams)
		}}, {Label: locales.ExamHubTabWorkbench()}}
	case pageAnalysis:
		return []topBreadcrumbItem{{Label: locales.NavExamHub(), Action: func() {
			a.selectedExamID = 0
			a.navigateTo(pageExams)
		}}, {Label: locales.ExamHubTabAnalysis()}}
	case pagePlans:
		return []topBreadcrumbItem{{Label: locales.NavPlans()}}
	case pageHelp:
		return []topBreadcrumbItem{{Label: locales.NavHelp()}}
	default:
		return []topBreadcrumbItem{{Label: a.pageDisplayLabel(page)}}
	}
}

// topNavBar 是 44px 全宽统一顶部导航栏：左侧避开 macOS 红绿灯并固定承载侧栏折叠钮、返回钮与页面路径面包屑，右侧展示当前学年。
func (a *app) topNavBar(p uiPalette, sidebarHidden bool) {
	c := ui.Current()
	t := p.theme
	tb := c.TitleBar().Peek()
	barH := max(tb.Height, topNavBarHeight)
	leftPad := float32(14)
	if tb.Left > 0 {
		leftPad = max(tb.Left+12, 84)
	}
	rightPad := float32(16)
	if tb.Right > 0 {
		rightPad = max(tb.Right+12, rightPad)
	}
	bar := ui.Row().Key("top-nav-bar").Style(
		s.Width(s.Fill),
		s.Height(barH),
		s.NoShrink(true),
		s.Padding(0, rightPad, 0, leftPad),
		s.Align(s.Center),
		s.Gap(t.Space(2)),
	).Material(glass.Glass{Clarity: 0.2}).DragWindow()
	bar.Children(func() {
		navGroup := glass.NewGroup(glass.Group{Radius: 14})
		navGroup.Style(s.Gap(4), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			navGroup.Pane(a.sidebarToggleButton(p, sidebarHidden))
			if a.canNavigateBack() {
				backBtn := ui.ButtonBase().Key("topnav-back").Label(locales.Back()).Tooltip(locales.Back()).Style(
					s.Width(28), s.Height(28), s.Radius(14),
					s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer), s.NoShrink(true),
					s.Hover(s.Background(p.hover)),
					s.Pressed(s.Background(p.pressed)),
				).FocusRing(false).OnClick(func() {
					a.navigateBack()
				}).Children(func() {
					ui.Icon(iconArrowLeft).Style(s.Width(15), s.Height(15), s.TextColor(p.ink))
				})
				navGroup.Pane(backBtn)
			}
		})
		ui.Box().Style(s.Width(1), s.Height(16), s.Background(p.border), s.NoShrink(true))
		crumbs := a.topNavBreadcrumbs()
		if len(crumbs) > 0 {
			labels := make([]string, len(crumbs))
			for i, item := range crumbs {
				labels[i] = item.Label
			}
			ui.Breadcrumbs(labels, func(chosen int) {
				if chosen >= 0 && chosen < len(crumbs) && crumbs[chosen].Action != nil {
					crumbs[chosen].Action()
				}
			}).Key("topnav-breadcrumbs").Label(locales.AppTitle())
		}
		ui.Spacer()
		yearLabel := a.academicYearLabel(a.academicYearStart)
		ui.ButtonBase().Key("sidebar-academic-year").
			Label(yearLabel).Tooltip(locales.SidebarAcademicYearTooltip()).
			Style(
				s.Height(26), s.Padding(0, 14), s.Radius(uiRadiusFull),
				s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer), s.NoShrink(true),
			).Material(glass.Glass{Interactive: true}).FocusRing(false).OnClick(func() {
			a.settingsPageID = "school"
			a.openSettings()
		}).Children(func() {
			ui.Text(yearLabel).Style(
				s.FontSize(captionSize(t)),
				s.FontWeight(s.Medium),
				s.TextColor(p.inkSecondary),
				s.FontFeatures("tnum"),
				s.SingleLine(true),
			)
		})
	})
}

// sidebar 是左侧源列表导航栏（位于顶部统一导航栏下方，支持完全收起）。
func (a *app) sidebar(p uiPalette) {
	t := p.theme
	compact := false
	width := a.effectiveSidebarWidth(t)
	padX := t.Space(3)
	side := ui.Column().Style(
		s.Width(width),
		s.NoShrink(true),
		s.Height(s.Fill),
		s.Padding(t.Space(3), padX, t.Space(2), padX),
		s.Gap(t.Space(2)),
	).Material(glass.Glass{Clarity: 0.2})
	side.Children(func() {
		ui.ScrollView().Key("nav").Style(s.Grow(1), s.Shrink(1), s.MinHeight(0), s.Margin(0, -padX), s.Padding(0, padX), s.Gap(0)).Children(func() {
			// 顶部高频入口：工作台 + 数据导入
			a.navItem(p, compact, pageOverview, iconHome, locales.NavOverview(), 0)
			a.navItem(p, compact, pageImports, iconImports, locales.NavDataImport(), 0)

			// 在读年级分区
			if compact {
				ui.Box().Style(s.Width(s.Fill), s.Padding(t.Space(1.5), 0)).Children(func() { rule() })
			} else {
				a.sidebarActiveGradesHeader(p)
			}
			activeCohorts := a.sidebarActiveCohorts()
			gradCount := a.sidebarGraduatedCount()
			if len(activeCohorts) == 0 {
				a.sidebarAction(p, compact, "sidebar-init-grades", iconPlus, locales.SidebarInitGrades(), func() {
					if a.normalizedPage() == pageOverview {
						a.openNewCohort()
						a.bump()
					} else {
						a.navigateTo(pageOverview)
					}
				})
			} else {
				shown := min(len(activeCohorts), maxSidebarActiveCohorts)
				for i := 0; i < shown; i++ {
					a.sidebarCohortRow(p, compact, activeCohorts[i])
				}
				if len(activeCohorts) > maxSidebarActiveCohorts {
					allLabel := fmt.Sprintf(locales.SidebarAllGrades(), formatInt(len(activeCohorts)))
					allActive := !a.importWizardActive() && a.normalizedPage() == pageCohorts && !a.cohortDetailOpen && a.cohortArchiveFilter == 0
					a.sidebarNavCustomRow(p, compact, "sidebar-all-grades", iconCohort, allLabel, "", allActive, func() {
						a.openCohortsArchiveList(0)
					})
				}
			}
			if gradCount > 0 {
				gradActive := !a.importWizardActive() && a.normalizedPage() == pageCohorts && !a.cohortDetailOpen && a.cohortArchiveFilter == 1
				a.sidebarNavCustomRow(p, compact, "sidebar-graduated-archive", iconCohort,
					locales.SidebarGraduatedArchive(), formatInt(gradCount), gradActive, func() {
						a.openCohortsArchiveList(1)
					})
			}

			// 全校事务分区
			if compact {
				ui.Box().Style(s.Width(s.Fill), s.Padding(t.Space(1.5), 0)).Children(func() { rule() })
			} else {
				a.navSection(p, locales.NavGroupSchool())
			}
			a.navItem(p, compact, pageFaculty, iconFaculty, locales.NavTeachers(), 0)
			a.navItem(p, compact, pageExams, iconBatches, locales.NavExamHub(), a.schoolBlockingAlertCount())
			a.navItem(p, compact, pagePlans, iconPlans, locales.NavPlans(), 0)
		})
		rule()
		ui.Column().Style(s.Gap(0), s.Padding(t.Space(0.5), 0, 0, 0)).Children(func() {
			a.sidebarAction(p, compact, "settings", iconSettings, locales.NavSettingsSync(), func() {
				a.openSettings()
			})
			a.navItem(p, compact, pageHelp, iconHelp, locales.NavHelp(), 0)
		})
	})
}

func (a *app) sidebarActiveGradesHeader(p uiPalette) {
	t := p.theme
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Padding(t.Space(2.5), 4, 4, 10), s.Gap(t.Space(1))).Children(func() {
		ui.Text(locales.NavGroupActiveGrades()).Style(
			s.FontSize(captionSize(t)),
			s.FontWeight(s.Medium),
			s.TextColor(p.muted),
			s.LineHeight(1.4),
			s.SingleLine(true),
			s.Grow(1),
			s.Shrink(1),
			s.MinWidth(0),
		)
		ui.ButtonBase().Key("sidebar-new-cohort").
			Label(locales.NewCohort()).Tooltip(locales.NewCohort()).
			Style(
				s.Width(24), s.Height(24), s.Radius(uiRadiusSM),
				s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer), s.NoShrink(true),
				s.Hover(s.Background(p.hover)),
				s.Pressed(s.Background(p.pressed)),
			).FocusRing(false).OnClick(func() {
			a.openNewCohort()
			a.bump()
		}).Children(func() {
			ui.Icon(iconPlus).Style(s.Width(14), s.Height(14), s.TextColor(p.muted))
		})
	})
}

func (a *app) sidebarCohortRow(p uiPalette, compact bool, item sidebarCohortItem) {
	t := p.theme
	label := a.sidebarCohortLabel(item.Cohort)
	selected := a.isSidebarCohortActive(item.Cohort.ID)
	key := "sidebar-cohort-" + strconv.FormatInt(item.Cohort.ID, 10)
	layoutAttr := s.Of(s.Padding(0, 10), s.Gap(8), s.Justify(s.Start))
	if compact {
		layoutAttr = s.Of(s.Padding(0), s.Gap(0), s.Justify(s.Center))
	}
	bgAttr := s.Of(s.Background(s.Transparent), s.Hover(s.Background(p.hover)), s.Pressed(s.Background(p.pressed)))
	textColor := p.inkSecondary
	weight := s.Regular
	if selected {
		bgAttr = s.Of(s.Background(p.fill))
		textColor = p.ink
		weight = s.Medium
	}
	b := ui.ButtonBase().Key(key).Label(label).Style(
		s.Height(36), s.Radius(uiRadiusLG), s.Align(s.Center), s.Cursor(s.CursorPointer),
		layoutAttr, bgAttr,
	).FocusRing(false)
	if compact {
		b.Tooltip(label)
	}
	b.Children(func() {
		if compact {
			glyph := a.sidebarGradeGlyph(item.Cohort.CurrentPhase)
			ui.Text(glyph).Style(s.FontSize(captionSize(t)), s.FontWeight(s.Semibold), s.TextColor(textColor), s.SingleLine(true))
			return
		}
		ui.Text(label).Style(
			s.FontSize(bodySize(t)), s.FontWeight(weight), s.TextColor(textColor),
			s.SingleLine(true), s.Grow(1), s.Shrink(1), s.MinWidth(0),
		)
		trailing := locales.SidebarCohortPending()
		if item.ClassCount > 0 {
			trailing = fmt.Sprintf(locales.SidebarCohortClassCount(), item.ClassCount)
		}
		ui.Text(trailing).Style(
			s.FontSize(captionSize(t)), s.TextColor(p.muted),
			s.FontFeatures("tnum"), s.SingleLine(true), s.NoShrink(true),
		)
	})
	b.OnClick(func() {
		a.openSidebarCohort(item.Cohort.ID)
	})
}

func (a *app) sidebarNavCustomRow(p uiPalette, compact bool, key string, icon *ui.SVG, label, trailing string, selected bool, action func()) {
	t := p.theme
	layoutAttr := s.Of(s.Padding(0, 10), s.Gap(10), s.Justify(s.Start))
	if compact {
		layoutAttr = s.Of(s.Padding(0), s.Gap(0), s.Justify(s.Center))
	}
	bgAttr := s.Of(s.Background(s.Transparent), s.Hover(s.Background(p.hover)), s.Pressed(s.Background(p.pressed)))
	color := p.inkSecondary
	iconColor := p.muted
	weight := s.Regular
	if selected {
		bgAttr = s.Of(s.Background(p.fill))
		color = p.ink
		iconColor = p.ink
		weight = s.Medium
	}
	b := ui.ButtonBase().Key(key).Label(label).Style(
		s.Height(36), s.Radius(uiRadiusLG), s.Align(s.Center), s.Cursor(s.CursorPointer),
		layoutAttr, bgAttr,
	).FocusRing(false)
	if compact {
		b.Tooltip(label)
	}
	b.Children(func() {
		ui.Icon(icon).Style(s.Width(16), s.Height(16), s.TextColor(iconColor), s.NoShrink(true))
		if compact {
			return
		}
		ui.Text(label).Style(
			s.FontSize(bodySize(t)), s.FontWeight(weight), s.TextColor(color),
			s.SingleLine(true), s.Grow(1), s.Shrink(1), s.MinWidth(0),
		)
		if trailing != "" {
			ui.Text(trailing).Style(
				s.FontSize(captionSize(t)), s.TextColor(p.muted),
				s.FontFeatures("tnum"), s.SingleLine(true), s.NoShrink(true),
			)
		}
	})
	if action != nil {
		b.OnClick(action)
	}
}

func (a *app) sidebarToggleButton(p uiPalette, hidden bool) ui.Element {
	iconColor := p.ink
	if hidden {
		iconColor = p.muted
	}
	return ui.ButtonBase().Key("sidebar-toggle").Label(locales.SidebarToggle()).Tooltip(locales.SidebarToggle()).Style(
		s.Width(28), s.Height(28), s.Radius(14),
		s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer), s.NoShrink(true),
		s.Hover(s.Background(p.hover)),
		s.Pressed(s.Background(p.pressed)),
	).FocusRing(false).OnClick(func() {
		next := !hidden
		a.sidebarManualCompact = &next
		a.bump()
	}).Children(func() {
		ui.Icon(iconSidebar).Style(s.Width(15), s.Height(15), s.TextColor(iconColor))
	})
}

// schoolBlockingAlertCount 汇总全校在读年级最新考试的阻断问题数量，供侧栏「考试与考核」角标展示。
func (a *app) schoolBlockingAlertCount() int {
	total := 0
	for _, card := range a.schoolOverview.ActiveCohorts {
		total += card.BlockingIssues
	}
	if total == 0 {
		total = a.workspaceSummary.BlockingIssues
	}
	return total
}

// navActiveFor 判断指定侧栏顶层入口在当前路由下是否处于激活状态。
func (a *app) navActiveFor(item pageID) bool {
	if a.importWizardActive() {
		return item == pageImports
	}
	current := a.normalizedPage()
	switch item {
	case pageCohorts:
		switch current {
		case pageCohorts, pageBaseData, pageStudents, pageGroups, pageBaseline:
			return true
		}
		return false
	case pageExams, pageAssessments:
		switch current {
		case pageExams, pageAssessments, pageResults, pageQuality, pageAnalysis:
			return true
		}
		return false
	default:
		return current == item
	}
}

// navSection 是导航里的分组标题。
func (a *app) navSection(p uiPalette, title string) {
	ui.Text(title).Style(
		s.FontSize(captionSize(p.theme)),
		s.FontWeight(s.Medium),
		s.TextColor(p.muted),
		s.LineHeight(1.4),
		s.Padding(p.theme.Space(2.5), 10, 4, 10),
		s.SingleLine(true),
	)
}

// navItem 是导航里的一个页面入口。
func (a *app) navItem(p uiPalette, compact bool, page pageID, icon *ui.SVG, label string, alertCount int) {
	selected := a.navActiveFor(page)
	layoutAttr := s.Of(s.Padding(0, 10), s.Gap(10), s.Justify(s.Start))
	if compact {
		layoutAttr = s.Of(s.Padding(0), s.Gap(0), s.Justify(s.Center))
	}
	bgAttr := s.Of(s.Background(s.Transparent), s.Hover(s.Background(p.hover)), s.Pressed(s.Background(p.pressed)))
	color := p.inkSecondary
	iconColor := p.muted
	weight := s.Regular
	if selected {
		bgAttr = s.Of(s.Background(p.fill))
		color = p.ink
		iconColor = p.ink
		weight = s.Medium
	}
	b := ui.ButtonBase().Key(string(page)).Label(label).Style(
		s.Height(36), s.Radius(uiRadiusLG), s.Align(s.Center), s.Cursor(s.CursorPointer),
		layoutAttr, bgAttr,
	).FocusRing(false)
	if compact {
		b.Tooltip(label)
	}
	b.Children(func() {
		ui.Icon(icon).Style(s.Width(16), s.Height(16), s.TextColor(iconColor), s.NoShrink(true))
		if compact {
			if alertCount > 0 {
				ui.Box().Style(s.Position(s.Absolute), s.Top(6), s.Right(8), s.Width(6), s.Height(6), s.Radius(uiRadiusFull), s.Background(p.danger))
			}
			return
		}
		ui.Text(label).Style(
			s.FontSize(bodySize(p.theme)), s.FontWeight(weight), s.TextColor(color),
			s.SingleLine(true), s.Grow(1), s.Shrink(1), s.MinWidth(0),
		)
		if alertCount > 0 {
			badge(p, formatInt(alertCount), toneDanger)
		}
	})
	b.OnClick(func() {
		a.guardNavigation(func() {
			if page == pageCohorts {
				a.cohortDetailOpen = false
				a.studentProfileOpen = false
				a.studentProfileStack = nil
				a.selectedStudentID = 0
			}
			if page == pageFaculty {
				a.teacherProfileOpen = false
				a.teacherProfileReturnCohort = 0
				a.selectedTeacherID = 0
			}
			if page == pageExams {
				a.selectedExamID = 0
			}
			if page == pageImports {
				a.importWizard = nil
				a.importReturn = nil
			}
			a.navigateTo(page)
		})
	})
}

func (a *app) sidebarAction(p uiPalette, compact bool, key string, icon *ui.SVG, label string, action func()) {
	t := p.theme
	layoutAttr := s.Of(s.Padding(0, 10), s.Gap(10), s.Justify(s.Start))
	if compact {
		layoutAttr = s.Of(s.Padding(0), s.Gap(0), s.Justify(s.Center))
	}
	button := ui.ButtonBase().Key(key).Label(label).Style(
		s.Height(36), s.Radius(uiRadiusLG), s.Align(s.Center), s.Cursor(s.CursorPointer),
		s.Hover(s.Background(p.hover)),
		s.Pressed(s.Background(p.pressed)),
		layoutAttr,
	).FocusRing(false)
	if compact {
		button.Tooltip(label)
	}
	button.Children(func() {
		ui.Icon(icon).Style(s.Width(16), s.Height(16), s.TextColor(p.muted), s.NoShrink(true))
		if !compact {
			ui.Text(label).Style(
				s.FontSize(bodySize(t)), s.TextColor(p.inkSecondary),
				s.SingleLine(true), s.Grow(1), s.Shrink(1), s.MinWidth(0),
			)
		}
	})
	button.OnClick(action)
}

// examHubSubnav 在「考试与考核」一级导航下的子视图（考试与考核 / 量化工作台 / 跨考分析）顶部提供统一切换条。
func (a *app) examHubSubnav(_ uiPalette, active int) {
	labels := []string{
		locales.ExamHubTabExams(),
		locales.ExamHubTabWorkbench(),
		locales.ExamHubTabAnalysis(),
	}
	chosen := active
	if chosen < 0 {
		chosen = 0
	} else if chosen >= len(labels) {
		chosen = len(labels) - 1
	}
	next := chosen
	ui.Row().Style(s.Width(s.Fill)).Children(func() {
		segmentedField(&next, labels, locales.NavExamHub(), func() {
			switch next {
			case 0:
				a.guardNavigation(func() {
					a.selectedExamID = 0
					a.navigateTo(pageExams)
				})
			case 1:
				a.navigateTo(pageAssessments)
			case 2:
				a.navigateTo(pageAnalysis)
			}
		})
	})
}

func (a *app) pageContent(p uiPalette) {
	page := a.normalizedPage()
	if a.importWizardActive() {
		if a.importReturn != nil {
			t := p.theme
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Gap(t.Space(3))).Children(func() {
				ctxText := fmt.Sprintf(locales.ImportCenterReturnContext(), importKindName(a.importWizard.Kind))
				retLabel := fmt.Sprintf(locales.ImportCenterReturnButton(), a.importReturn.Label)
				returnContextBanner(p, ctxText, retLabel, func() {
					a.returnFromImport()
				})
				ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
					a.importWizardPage(p)
				})
			})
			return
		}
		a.importWizardPage(p)
		return
	}
	switch page {
	case pageBaseData, pageCohorts:
		a.cohortsHubPage(p)
	case pageStudents:
		a.studentsPage(p)
	case pageFaculty:
		a.teachersDirectoryPage(p)
	case pageGroups:
		a.groupsPage(p)
	case pageBaseline:
		a.baselinePage(p)
	case pageExams:
		a.examsPage(p)
	case pageQuality:
		a.qualityPage(p)
	case pageImports:
		a.importsPage(p)
	case pageAssessments:
		a.assessmentPage(p)
	case pageResults:
		a.resultsPage(p)
	case pageAnalysis:
		a.analysisPage(p)
	case pagePlans:
		a.planPage(p)
	case pageHelp:
		a.helpPage(p)
	default:
		a.overviewPage(p)
	}
}
