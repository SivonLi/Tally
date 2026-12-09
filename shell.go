package main

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strconv"

	"github.com/AstraFoundry/design/packages/mygo/sunbeam"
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
func (a *app) isSidebarCompact(c *ui.Context) bool {
	winW, _ := c.Size()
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

// effectiveSidebarWidth 返回当前帧左侧栏的实际宽度，收起时为 0，展开时随系统文字缩放弹性放大。
func (a *app) effectiveSidebarWidth(c *ui.Context, t ui.Theme) float32 {
	if a.isSidebarCompact(c) {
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
	})
}

// openDataImport 记录当前来源上下文并跳转到独立「数据导入」页，按需预选导入类型与考试。
func (a *app) openDataImport(kind string, examID, cohortID int64) {
	if examID == 0 && kind != "" && kind != importer.KindSchoolRoster && a.selectedCohort() != nil && !a.stageEditable() {
		a.dataError = locales.StageReadOnly()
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
}

// topStrip 返回窗口顶部导航栏需要占用的竖直高度。
func topStrip(c *ui.Context) float32 {
	return max(c.TitleBar().Height, topNavBarHeight)
}

// pageInsets 返回主内容区需要的上、右、下、左内边距（顶部已有独立导航栏，不再叠加系统标题栏高度）。
func pageInsets(c *ui.Context) (top, right, bottom, left float32) {
	return 20, pagePadding, pagePadding, pagePadding
}

func (a *app) view(c *ui.Context) {
	p := uiPaletteFor(c)
	hidden := a.isSidebarCompact(c)
	ui.Column(c).Fill().Background(p.canvas).Children(func() {
		a.topNavBar(c, p, hidden)
		ui.Box(c).FillWidth().Height(1).Background(p.border).Shrink(0)
		ui.Row(c).FillWidth().Grow(1).Shrink(1).MinHeight(0).AlignItems(ui.Stretch).Background(p.canvas).Children(func() {
			if !hidden {
				a.sidebar(c, p)
				ui.Box(c).Width(1).FillHeight().Background(p.border).Shrink(0)
			}
			top, right, bottom, left := pageInsets(c)
			ui.Column(c).Grow(1).Shrink(1).MinHeight(0).MinWidth(0).FillHeight().Background(p.canvas).
				Padding(top, right, bottom, left).Role(ui.RoleMain).Children(func() {
				if a.loadError != "" {
					errorState(c, p, locales.PlanLoadError(), a.loadError, func() {
						a.loadError = ""
						a.load()
					}, func() {
						a.openSettings()
					})
					return
				}
				a.pageContent(c, p)
			})
		})
	})
	a.newCohortModal(c, p)
	a.stageReviewModal(c, p)
	a.promoteCohortModal(c, p)
	a.graduateCohortModal(c, p)
	a.newClassModal(c, p)
	a.headTeacherModal(c, p)
	a.classTrendModal(c, p)
	a.newWalkingGroupModal(c, p)
	a.walkingStudentsModal(c, p)
	a.assignTeacherModal(c, p)
	a.newStudentModal(c, p)
	a.studentEventModal(c, p)
	a.editTeacherModal(c, p)
	a.baselineEditModal(c, p)
	a.walkingMergeModal(c, p)
	a.newTeacherModal(c, p)
	a.newExamModal(c, p)
	a.statGroupModal(c, p)
	a.statGroupDeleteDialog(c, p)
	a.zeroModal(c, p)
	a.resultDetailModal(c, p)
	a.runCompareDrawer(c, p)
	a.qualityFixDrawer(c, p)
	a.analysisSaveViewModal(c, p)
	a.analysisDeleteViewDialog(c, p)
	a.planSaveDialog(c, p)
	a.importUndoConfirmModal(c, p)
	a.renderUnsavedGuard(c, p)
	if a.mainToast != "" {
		c.Toast(a.mainToast)
		a.mainToast = ""
	}
	renderToasts(c, locales.Close())
}

func (a *app) renderUnsavedGuard(c *ui.Context, p uiPalette) {
	act := unsavedGuardModal(c, p, "unsaved-nav", &a.unsavedGuardOpen, "", "")
	switch act {
	case unsavedGuardStay:
		a.pendingNavAction = nil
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
	default:
		if !a.unsavedGuardOpen {
			a.pendingNavAction = nil
		}
	}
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
			return
		}
		if a.cohortDetailOpen {
			a.cohortDetailOpen = false
			a.dataError = ""
			a.dataMessage = ""
			return
		}
	case pageFaculty:
		if a.teacherProfileOpen {
			a.closeTeacherProfile()
			return
		}
	case pageExams:
		if a.examPrepOpen {
			a.examPrepOpen = false
			return
		}
		if a.selectedExamID != 0 {
			a.guardNavigation(func() {
				a.selectedExamID = 0
				a.exam = store.Exam{}
				a.examError = ""
				a.examMessage = ""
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
				}},
				topBreadcrumbItem{Label: cohortName, Action: func() {
					a.studentProfileStack = nil
					a.studentProfileOpen = false
					a.selectedStudentID = 0
				}},
			)
			for idx, entry := range a.studentProfileStack {
				target := idx
				items = append(items, topBreadcrumbItem{
					Label: entry.Name,
					Action: func() {
						a.popStudentProfileStack(target)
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
					{Label: cohortTitle, Action: func() { a.closeTeacherProfile() }},
					{Label: locales.CohortTabClasses(), Action: func() { a.closeTeacherProfile() }},
					{Label: a.teacherProfile.Teacher.Name},
				}
			}
			return []topBreadcrumbItem{
				{Label: locales.TeachersDirectoryTitle(), Action: func() { a.closeTeacherProfile() }},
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
func (a *app) topNavBar(c *ui.Context, p uiPalette, sidebarHidden bool) {
	t := p.theme
	barH := topStrip(c)
	leftPad := float32(14)
	if c.TitleBar().Left > 0 {
		leftPad = max(c.TitleBar().Left+12, 84)
	}
	rightPad := float32(16)
	if c.TitleBar().Right > 0 {
		rightPad = max(c.TitleBar().Right+12, rightPad)
	}
	bar := ui.Row(c.Key("top-nav-bar")).FillWidth().Height(barH).Shrink(0).
		Background(p.panelMuted).Padding(0, rightPad, 0, leftPad).
		AlignItems(ui.Center).Gap(t.Space(2)).DragWindow()
	bar.Children(func() {
		a.sidebarToggleButton(c, p, sidebarHidden)
		if a.canNavigateBack() {
			bk := ui.ButtonBase(c.Key("topnav-back")).Label(locales.Back()).Tooltip(locales.Back()).
				Size(28, 28).Radius(sunbeam.RadiusMD).AlignItems(ui.Center).Justify(ui.Center).
				Cursor(ui.CursorPointer).FocusRing(false).Shrink(0)
			switch {
			case bk.Pressed():
				bk.Background(p.sb.FlatFacePressed)
			case bk.Hovered():
				bk.Background(p.hover)
			}
			bk.Children(func() {
				ui.Icon(c, iconArrowLeft).Size(15, 15).TextColor(p.ink)
			})
			if bk.Clicked() {
				a.navigateBack()
			}
		}
		ui.Box(c).Width(1).Height(16).Background(p.border).Shrink(0)
		crumbs := a.topNavBreadcrumbs()
		if len(crumbs) > 0 {
			labels := make([]string, len(crumbs))
			for i, item := range crumbs {
				labels[i] = item.Label
			}
			chosen := len(labels) - 1
			if ui.Breadcrumbs(c.Key("topnav-breadcrumbs"), labels, &chosen).Label(locales.AppTitle()).Changed() {
				if chosen >= 0 && chosen < len(crumbs) && crumbs[chosen].Action != nil {
					crumbs[chosen].Action()
				}
			}
		}
		ui.Spacer(c)
		yearLabel := a.academicYearLabel(a.academicYearStart)
		yearBtn := ui.ButtonBase(c.Key("sidebar-academic-year")).
			Label(yearLabel).Tooltip(locales.SidebarAcademicYearTooltip()).
			Height(26).PaddingX(10).Radius(sunbeam.RadiusFull).
			AlignItems(ui.Center).Justify(ui.Center).Cursor(ui.CursorPointer).FocusRing(false).Shrink(0)
		switch {
		case yearBtn.Pressed():
			yearBtn.Background(p.sb.FlatFacePressed)
		case yearBtn.Hovered():
			yearBtn.Background(p.hover)
		default:
			yearBtn.Background(p.fill)
		}
		yearBtn.Children(func() {
			ui.Text(c, yearLabel).FontSize(captionSize(t)).FontWeight(500).TextColor(p.inkSecondary).
				FontFeatures("tnum").SingleLine()
		})
		if yearBtn.Clicked() {
			a.settingsPageID = "school"
			a.openSettings()
		}
	})
}

// sidebar 是 Sunbeam Flat 材质的暖纸左侧栏（位于顶部统一导航栏下方，支持完全收起）。
func (a *app) sidebar(c *ui.Context, p uiPalette) {
	t := p.theme
	compact := false
	width := a.effectiveSidebarWidth(c, t)
	padX := t.Space(3)
	side := ui.Column(c).Width(width).Shrink(0).FillHeight().
		Background(p.panelMuted).
		Padding(t.Space(3), padX, t.Space(2), padX).
		Gap(t.Space(2))
	side.Children(func() {
		ui.Scroll(c.Key("nav")).Grow(1).Shrink(1).MinHeight(0).
			Margin(0, -padX).Padding(0, padX).
			Gap(0).Children(func() {
			// 顶部高频入口：工作台 + 数据导入
			a.navItem(c, p, compact, pageOverview, iconHome, locales.NavOverview(), 0)
			a.navItem(c, p, compact, pageImports, iconImports, locales.NavDataImport(), 0)

			// 在读年级分区
			if compact {
				ui.Box(c).FillWidth().Padding(t.Space(1.5), 0).Children(func() { rule(c) })
			} else {
				a.sidebarActiveGradesHeader(c, p)
			}
			activeCohorts := a.sidebarActiveCohorts()
			gradCount := a.sidebarGraduatedCount()
			if len(activeCohorts) == 0 {
				a.sidebarAction(c, p, compact, "sidebar-init-grades", iconPlus, locales.SidebarInitGrades(), func() {
					if a.normalizedPage() == pageOverview {
						a.openNewCohort()
					} else {
						a.navigateTo(pageOverview)
					}
				})
			} else {
				shown := min(len(activeCohorts), maxSidebarActiveCohorts)
				for i := 0; i < shown; i++ {
					a.sidebarCohortRow(c, p, compact, activeCohorts[i])
				}
				if len(activeCohorts) > maxSidebarActiveCohorts {
					allLabel := fmt.Sprintf(locales.SidebarAllGrades(), formatInt(len(activeCohorts)))
					allActive := !a.importWizardActive() && a.normalizedPage() == pageCohorts && !a.cohortDetailOpen && a.cohortArchiveFilter == 0
					a.sidebarNavCustomRow(c, p, compact, "sidebar-all-grades", iconCohort, allLabel, "", allActive, func() {
						a.openCohortsArchiveList(0)
					})
				}
			}
			if gradCount > 0 {
				gradActive := !a.importWizardActive() && a.normalizedPage() == pageCohorts && !a.cohortDetailOpen && a.cohortArchiveFilter == 1
				a.sidebarNavCustomRow(c, p, compact, "sidebar-graduated-archive", iconCohort,
					locales.SidebarGraduatedArchive(), formatInt(gradCount), gradActive, func() {
						a.openCohortsArchiveList(1)
					})
			}

			// 全校事务分区
			if compact {
				ui.Box(c).FillWidth().Padding(t.Space(1.5), 0).Children(func() { rule(c) })
			} else {
				a.navSection(c, p, locales.NavGroupSchool())
			}
			a.navItem(c, p, compact, pageFaculty, iconFaculty, locales.NavTeachers(), 0)
			a.navItem(c, p, compact, pageExams, iconBatches, locales.NavExamHub(), a.schoolBlockingAlertCount())
			a.navItem(c, p, compact, pagePlans, iconPlans, locales.NavPlans(), 0)
		})
		rule(c)
		ui.Column(c).Gap(0).Padding(t.Space(0.5), 0, 0, 0).Children(func() {
			a.sidebarAction(c, p, compact, "settings", iconSettings, locales.NavSettingsSync(), func() {
				a.openSettings()
			})
			a.navItem(c, p, compact, pageHelp, iconHelp, locales.NavHelp(), 0)
		})
	})
}

func (a *app) sidebarActiveGradesHeader(c *ui.Context, p uiPalette) {
	t := p.theme
	ui.Row(c).FillWidth().AlignItems(ui.Center).Padding(t.Space(2.5), 4, 4, 10).Gap(t.Space(1)).Children(func() {
		ui.Text(c, locales.NavGroupActiveGrades()).FontSize(captionSize(t)).FontWeight(500).
			TextColor(p.muted).LineHeight(1.4).SingleLine().Grow(1).Shrink(1).MinWidth(0)
		addBtn := ui.ButtonBase(c.Key("sidebar-new-cohort")).
			Label(locales.NewCohort()).Tooltip(locales.NewCohort()).
			Size(24, 24).Radius(sunbeam.RadiusSM).AlignItems(ui.Center).Justify(ui.Center).
			Cursor(ui.CursorPointer).FocusRing(false).Shrink(0)
		switch {
		case addBtn.Pressed():
			addBtn.Background(p.sb.FlatFacePressed)
		case addBtn.Hovered():
			addBtn.Background(p.hover)
		}
		addBtn.Children(func() {
			ui.Icon(c, iconPlus).Size(14, 14).TextColor(p.muted)
		})
		if addBtn.Clicked() {
			a.openNewCohort()
		}
	})
}

func (a *app) sidebarCohortRow(c *ui.Context, p uiPalette, compact bool, item sidebarCohortItem) {
	t := p.theme
	label := a.sidebarCohortLabel(item.Cohort)
	selected := a.isSidebarCohortActive(item.Cohort.ID)
	key := "sidebar-cohort-" + strconv.FormatInt(item.Cohort.ID, 10)
	b := ui.ButtonBase(c.Key(key)).Label(label).Height(36).
		Radius(sunbeam.RadiusLG).AlignItems(ui.Center).
		Cursor(ui.CursorPointer).FocusRing(false)
	if compact {
		b.Tooltip(label).PaddingX(0).Gap(0).Justify(ui.Center)
	} else {
		b.PaddingX(10).Gap(8).Justify(ui.Start)
	}
	background := ui.Transparent
	switch {
	case selected:
		background = p.fill
	case b.Pressed():
		background = p.sb.FlatFacePressed
	case b.Hovered():
		background = p.hover
	}
	b.Background(background)
	textColor := p.inkSecondary
	weight := 400
	if selected {
		textColor = p.ink
		weight = 500
	}
	b.Children(func() {
		if compact {
			glyph := a.sidebarGradeGlyph(item.Cohort.CurrentPhase)
			ui.Text(c, glyph).FontSize(captionSize(t)).FontWeight(600).TextColor(textColor).SingleLine()
			return
		}
		ui.Text(c, label).FontSize(bodySize(t)).FontWeight(weight).TextColor(textColor).
			SingleLine().Grow(1).Shrink(1).MinWidth(0)
		trailing := locales.SidebarCohortPending()
		if item.ClassCount > 0 {
			trailing = fmt.Sprintf(locales.SidebarCohortClassCount(), item.ClassCount)
		}
		ui.Text(c, trailing).FontSize(captionSize(t)).TextColor(p.muted).
			FontFeatures("tnum").SingleLine().Shrink(0)
	})
	if b.Clicked() {
		a.openSidebarCohort(item.Cohort.ID)
	}
}

func (a *app) sidebarNavCustomRow(c *ui.Context, p uiPalette, compact bool, key string, icon *ui.SVG, label, trailing string, selected bool, action func()) {
	t := p.theme
	b := ui.ButtonBase(c.Key(key)).Label(label).Height(36).
		Radius(sunbeam.RadiusLG).AlignItems(ui.Center).
		Cursor(ui.CursorPointer).FocusRing(false)
	if compact {
		b.Tooltip(label).PaddingX(0).Gap(0).Justify(ui.Center)
	} else {
		b.PaddingX(10).Gap(10).Justify(ui.Start)
	}
	background := ui.Transparent
	switch {
	case selected:
		background = p.fill
	case b.Pressed():
		background = p.sb.FlatFacePressed
	case b.Hovered():
		background = p.hover
	}
	b.Background(background)
	color := p.inkSecondary
	iconColor := p.muted
	weight := 400
	if selected {
		color = p.ink
		iconColor = p.ink
		weight = 500
	}
	b.Children(func() {
		ui.Icon(c, icon).Size(16, 16).TextColor(iconColor).Shrink(0)
		if compact {
			return
		}
		ui.Text(c, label).FontSize(bodySize(t)).FontWeight(weight).TextColor(color).
			SingleLine().Grow(1).Shrink(1).MinWidth(0)
		if trailing != "" {
			ui.Text(c, trailing).FontSize(captionSize(t)).TextColor(p.muted).
				FontFeatures("tnum").SingleLine().Shrink(0)
		}
	})
	if b.Clicked() && action != nil {
		action()
	}
}

func (a *app) sidebarToggleButton(c *ui.Context, p uiPalette, hidden bool) {
	btn := ui.ButtonBase(c.Key("sidebar-toggle")).Label(locales.SidebarToggle()).Tooltip(locales.SidebarToggle()).
		Size(28, 28).Radius(sunbeam.RadiusMD).AlignItems(ui.Center).Justify(ui.Center).
		Cursor(ui.CursorPointer).FocusRing(false).Shrink(0)
	switch {
	case btn.Pressed():
		btn.Background(p.sb.FlatFacePressed)
	case btn.Hovered():
		btn.Background(p.hover)
	}
	btn.Children(func() {
		iconColor := p.ink
		if hidden {
			iconColor = p.muted
		}
		ui.Icon(c, iconSidebar).Size(15, 15).TextColor(iconColor)
	})
	if btn.Clicked() {
		next := !hidden
		a.sidebarManualCompact = &next
	}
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
func (a *app) navSection(c *ui.Context, p uiPalette, title string) {
	ui.Text(c, title).FontSize(captionSize(p.theme)).FontWeight(500).TextColor(p.muted).
		LineHeight(1.4).
		Padding(p.theme.Space(2.5), 10, 4, 10).
		SingleLine()
}

// navItem 是导航里的一个页面入口。遵循 Sunbeam 原则：选中项用暖灰底与深墨图标文字，
// 可选右侧异常计数角标采用安静圆点/等宽数字，不将明黄分散到侧栏。
func (a *app) navItem(c *ui.Context, p uiPalette, compact bool, page pageID, icon *ui.SVG, label string, alertCount int) {
	selected := a.navActiveFor(page)
	b := ui.ButtonBase(c.Key(string(page))).Label(label).Height(36).
		Radius(sunbeam.RadiusLG).AlignItems(ui.Center).
		Cursor(ui.CursorPointer).FocusRing(false)
	if compact {
		b.Tooltip(label).PaddingX(0).Gap(0).Justify(ui.Center)
	} else {
		b.PaddingX(10).Gap(10).Justify(ui.Start)
	}
	background := ui.Transparent
	switch {
	case selected:
		background = p.fill
	case b.Pressed():
		background = p.sb.FlatFacePressed
	case b.Hovered():
		background = p.hover
	}
	b.Background(background)
	color := p.inkSecondary
	iconColor := p.muted
	weight := 400
	if selected {
		color = p.ink
		iconColor = p.ink
		weight = 500
	}
	b.Children(func() {
		ui.Icon(c, icon).Size(16, 16).TextColor(iconColor).Shrink(0)
		if compact {
			if alertCount > 0 {
				ui.Box(c).Absolute().Top(6).Right(8).Size(6, 6).Radius(sunbeam.RadiusFull).Background(p.danger)
			}
			return
		}
		ui.Text(c, label).FontSize(bodySize(p.theme)).FontWeight(weight).TextColor(color).
			SingleLine().Grow(1).Shrink(1).MinWidth(0)
		if alertCount > 0 {
			badge(c, p, formatInt(alertCount), toneDanger)
		}
	})
	if b.Clicked() {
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
	}
}

func (a *app) sidebarAction(c *ui.Context, p uiPalette, compact bool, key string, icon *ui.SVG, label string, action func()) {
	t := p.theme
	button := ui.ButtonBase(c.Key(key)).Label(label).Height(36).
		Radius(sunbeam.RadiusLG).AlignItems(ui.Center).
		Cursor(ui.CursorPointer).FocusRing(false)
	if compact {
		button.Tooltip(label).Padding(0, 0).Gap(0).Justify(ui.Center)
	} else {
		button.Padding(0, 10).Gap(10).Justify(ui.Start)
	}
	switch {
	case button.Pressed():
		button.Background(p.sb.FlatFacePressed)
	case button.Hovered():
		button.Background(p.hover)
	}
	button.Children(func() {
		ui.Icon(c, icon).Size(16, 16).TextColor(p.muted).Shrink(0)
		if !compact {
			ui.Text(c, label).FontSize(bodySize(t)).TextColor(p.inkSecondary).
				SingleLine().Grow(1).Shrink(1).MinWidth(0)
		}
	})
	if button.Clicked() {
		action()
	}
}

// examHubSubnav 在「考试与考核」一级导航下的子视图（考试与考核 / 量化工作台 / 跨考分析）顶部提供统一切换条。
func (a *app) examHubSubnav(c *ui.Context, p uiPalette, active int) {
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
	ui.Row(c).FillWidth().Children(func() {
		segmentedField(c, &next, labels, locales.NavExamHub())
	})
	if next != chosen {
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
	}
}

func (a *app) pageContent(c *ui.Context, p uiPalette) {
	page := a.normalizedPage()
	if a.importWizardActive() {
		if a.importReturn != nil {
			t := p.theme
			ui.Column(c).Fill().Gap(t.Space(3)).Children(func() {
				ctxText := fmt.Sprintf(locales.ImportCenterReturnContext(), importKindName(a.importWizard.Kind))
				retLabel := fmt.Sprintf(locales.ImportCenterReturnButton(), a.importReturn.Label)
				if returnContextBanner(c, p, ctxText, retLabel) {
					a.returnFromImport()
					return
				}
				ui.Column(c).Grow(1).Shrink(1).MinHeight(0).FillWidth().Children(func() {
					a.importWizardPage(c, p)
				})
			})
			return
		}
		a.importWizardPage(c, p)
		return
	}
	switch page {
	case pageBaseData, pageCohorts:
		a.cohortsHubPage(c, p)
	case pageStudents:
		a.studentsPage(c, p)
	case pageFaculty:
		a.teachersDirectoryPage(c, p)
	case pageGroups:
		a.groupsPage(c, p)
	case pageBaseline:
		a.baselinePage(c, p)
	case pageExams:
		a.examsPage(c, p)
	case pageQuality:
		a.qualityPage(c, p)
	case pageImports:
		a.importsPage(c, p)
	case pageAssessments:
		a.assessmentPage(c, p)
	case pageResults:
		a.resultsPage(c, p)
	case pageAnalysis:
		a.analysisPage(c, p)
	case pagePlans:
		a.planPage(c, p)
	case pageHelp:
		a.helpPage(c, p)
	default:
		a.overviewPage(c, p)
	}
}
