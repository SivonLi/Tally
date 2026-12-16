package main

import (
	"context"
	"fmt"
	"math"
	"slices"
	"sort"
	"strconv"
	"time"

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
	return a.isSidebarCompactAtWidth(c.Size().Peek().Width)
}

func (a *app) isSidebarCompactAtWidth(winW float32) bool {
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

const uiDurationPageEnter = 150 * time.Millisecond

var (
	uiChromeColorTransition = &ui.Transition{
		Colors:    true,
		Animation: ui.Animation{Duration: uiDurationFast, Ease: ui.EaseOut},
	}
	uiChromeButtonTransition = &ui.Transition{
		Colors:    true,
		Pose:      true,
		Animation: ui.Animation{Duration: uiDurationFast, Ease: ui.EaseOut},
	}
	uiBackButtonTransition = &ui.Transition{
		Pose:      true,
		Opacity:   true,
		Colors:    true,
		Animation: ui.Animation{Duration: uiDurationFast, Ease: ui.EaseOut},
	}
	uiSidebarTransition = &ui.Transition{
		Opacity:   true,
		Animation: ui.Smooth,
	}
	uiPageEnterTransition = &ui.Transition{
		Pose:      true,
		Opacity:   true,
		Animation: ui.Animation{Duration: uiDurationPageEnter, Ease: ui.EaseOut},
	}
)

type shellChromeKey struct {
	locale       string
	textScale    float32
	highContrast bool
	tbHeight     float32
	tbLeft       float32
	tbRight      float32
}

type mainRouteKey struct {
	loadError    bool
	importWizard bool
	importReturn bool
	importKind   string
	page         pageID
	prepOpen     bool
	cohortDetail bool
	cohortID     string
	studentOpen  bool
	studentID    int64
	teacherOpen  bool
	teacherID    int64
	examPrepOpen bool
	examID       int64
}

type navHighlightKey struct {
	page               pageID
	importWizard       bool
	cohortDetail       bool
	selectedCohortID   string
	cohortArchive      int
	teacherProfileOpen bool
	selectedExamID     int64
	examCohortID       int64
	examTab            int
	examCount          int
	examName           string
	examCohortLabel    string
	examArchived       bool
	examScoreCount     int
	examHasCutoffs     bool
	examHasTargets     bool
	examScored         bool
	examStale          bool
	examBlocking       int
}

type sidebarCohortSnap struct {
	id         int64
	phase      string
	year       int
	classCount int
}

type sidebarCohortsKey struct {
	locale      string
	cohorts     [maxSidebarActiveCohorts]sidebarCohortSnap
	shownCount  int
	totalActive int
	gradCount   int
}

type modalRenderKey struct {
	open         bool
	rev          uint64
	locale       string
	textScale    float32
	highContrast bool
}

func mountModalSlot(isOpen func() bool, rev *ui.Signal[uint64], render func(uiPalette)) {
	c := ui.Current()
	ui.DynamicOn(func() modalRenderKey {
		r := rev.Get()
		loc := c.Locale()
		prefs := c.Preferences()
		if !isOpen() {
			return modalRenderKey{}
		}
		return modalRenderKey{
			open:         true,
			rev:          r,
			locale:       loc,
			textScale:    prefs.TextScale,
			highContrast: prefs.HighContrast,
		}
	}, func(k modalRenderKey) {
		if !k.open {
			return
		}
		render(uiPaletteFor())
	})
}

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
		a.studentProfileOpen = false
		a.studentProfileStack = nil
		a.selectedStudentID = 0
		a.teacherProfileOpen = false
		a.teacherProfileReturnCohort = 0
		a.selectedTeacherID = 0
		a.cohortDangerState().classDrawerOpen = false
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

func (a *app) currentRouteKey() mainRouteKey {
	if a.loadError != "" {
		return mainRouteKey{loadError: true}
	}
	if a.importWizardActive() {
		return mainRouteKey{
			importWizard: true,
			importReturn: a.importReturn != nil,
			importKind:   a.importWizard.Kind,
		}
	}
	page := a.normalizedPage()
	key := mainRouteKey{page: page}
	switch page {
	case pageOverview:
		key.prepOpen = a.prepOpen
	case pageCohorts, pageBaseData:
		if a.studentProfileOpen && a.selectedStudentID > 0 {
			key.studentOpen = true
			key.studentID = a.selectedStudentID
		} else if a.cohortDetailOpen {
			key.cohortDetail = true
			key.cohortID = a.selectedCohortID
		}
	case pageStudents:
		if a.studentProfileOpen && a.selectedStudentID > 0 {
			key.studentOpen = true
			key.studentID = a.selectedStudentID
		}
	case pageFaculty:
		if a.teacherProfileOpen && a.selectedTeacherID > 0 {
			key.teacherOpen = true
			key.teacherID = a.selectedTeacherID
		}
	case pageAssessments:
		if a.studentProfileOpen && a.selectedStudentID > 0 {
			key.studentOpen = true
			key.studentID = a.selectedStudentID
		} else if a.teacherProfileOpen && a.selectedTeacherID > 0 {
			key.teacherOpen = true
			key.teacherID = a.selectedTeacherID
		}
	case pageExams:
		if a.studentProfileOpen && a.selectedStudentID > 0 {
			key.studentOpen = true
			key.studentID = a.selectedStudentID
		} else if a.teacherProfileOpen && a.selectedTeacherID > 0 {
			key.teacherOpen = true
			key.teacherID = a.selectedTeacherID
		} else if a.examPrepOpen {
			key.examPrepOpen = true
		} else if a.selectedExamID != 0 {
			key.examID = a.selectedExamID
		}
	}
	return key
}

func (a *app) currentNavHighlightKey() navHighlightKey {
	blocking, _ := examIssueCounts(a.examQuality)
	cohortLbl := ""
	if a.examCohort.CohortID > 0 {
		cohortLbl = a.examCohortPillLabel(a.examCohort)
	}
	scoreCnt := a.examScoreSheetTotal
	if scoreCnt == 0 {
		scoreCnt = a.examCohort.ScoreCount
	}
	return navHighlightKey{
		page:               a.normalizedPage(),
		importWizard:       a.importWizardActive(),
		cohortDetail:       a.cohortDetailOpen,
		selectedCohortID:   a.selectedCohortID,
		cohortArchive:      a.cohortArchiveFilter,
		teacherProfileOpen: a.teacherProfileOpen,
		selectedExamID:     a.selectedExamID,
		examCohortID:       a.examCohortID,
		examTab:            a.examTab,
		examCount:          len(a.exams),
		examName:           a.exam.Name,
		examCohortLabel:    cohortLbl,
		examArchived:       a.examAssessment.Archived,
		examScoreCount:     scoreCnt,
		examHasCutoffs:     len(a.examSubjectCutoffs)+len(a.examTierCutoffs) > 0,
		examHasTargets:     a.examCohort.ClassTargetCount > 0 || len(a.examTargets) > 0,
		examScored:         a.examAssessment.CurrentRunID != 0 || a.examAssessment.Archived,
		examStale:          a.assessmentOfficialStale,
		examBlocking:       blocking,
	}
}

func (a *app) currentSidebarCohortsKey(locale string) sidebarCohortsKey {
	active := a.sidebarActiveCohorts()
	shown := min(len(active), maxSidebarActiveCohorts)
	var snaps [maxSidebarActiveCohorts]sidebarCohortSnap
	for i := 0; i < shown; i++ {
		snaps[i] = sidebarCohortSnap{
			id:         active[i].Cohort.ID,
			phase:      active[i].Cohort.CurrentPhase,
			year:       active[i].Cohort.EnrollmentYear,
			classCount: active[i].ClassCount,
		}
	}
	return sidebarCohortsKey{
		locale:      locale,
		cohorts:     snaps,
		shownCount:  shown,
		totalActive: len(active),
		gradCount:   a.sidebarGraduatedCount(),
	}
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

	chromeSig := ui.NewMemo(func() shellChromeKey {
		prefs := c.Preferences()
		tb := c.TitleBar().Get()
		return shellChromeKey{
			locale:       c.Locale(),
			textScale:    prefs.TextScale,
			highContrast: prefs.HighContrast,
			tbHeight:     tb.Height,
			tbLeft:       tb.Left,
			tbRight:      tb.Right,
		}
	})
	sidebarHiddenSig := ui.NewMemo(func() bool {
		a.rev.Get()
		return a.isSidebarCompactAtWidth(c.Size().Get().Width)
	})
	sidebarVisibleSig := ui.NewMemo(func() bool {
		return !sidebarHiddenSig.Get()
	})
	canBackSig := ui.NewMemo(func() bool {
		a.rev.Get()
		return a.canNavigateBack()
	})
	crumbsSig := ui.NewMemoFunc(func() []string {
		a.rev.Get()
		_ = c.Locale()
		crumbs := a.topNavBreadcrumbs()
		labels := make([]string, len(crumbs))
		for i, item := range crumbs {
			labels[i] = item.Label
		}
		return labels
	}, slices.Equal)
	yearLabelSig := ui.NewMemo(func() string {
		a.rev.Get()
		_ = c.Locale()
		return a.academicYearLabel(a.academicYearStart)
	})
	navStateSig := ui.NewMemo(func() navHighlightKey {
		a.rev.Get()
		return a.currentNavHighlightKey()
	})
	alertCountSig := ui.NewMemo(func() int {
		a.rev.Get()
		return a.schoolBlockingAlertCount()
	})
	cohortsSig := ui.NewMemo(func() sidebarCohortsKey {
		a.rev.Get()
		return a.currentSidebarCohortsKey(c.Locale())
	})
	routeSig := ui.NewMemo(func() mainRouteKey {
		a.rev.Get()
		return a.currentRouteKey()
	})

	p := uiPaletteFor()
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(p.canvas)).Children(func() {
		ui.DynamicOn(chromeSig.Get, func(ck shellChromeKey) {
			a.topNavBarPersistent(uiPaletteFor(), ck, sidebarHiddenSig, canBackSig, crumbsSig, yearLabelSig)
		})
		ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(p.border), s.NoShrink(true))
		ui.Row().Style(s.Width(s.Fill), s.Grow(1), s.Shrink(1), s.MinHeight(0), s.Align(s.Stretch), s.Background(p.canvas)).Children(func() {
			ui.Show(sidebarVisibleSig, func() {
				ui.Row().Key("sidebar-shell").Style(
					s.Width(func() s.Length {
						_ = chromeSig.Get()
						return s.Px(a.expandedSidebarWidth(uiPaletteFor().theme) + 1)
					}),
					s.NoShrink(true),
					s.Height(s.Fill),
					s.Align(s.Stretch),
					s.Enter(s.Collapse(true), s.Opacity(0)),
					s.Exit(s.Collapse(true), s.Opacity(0)),
					ui.Animate(uiSidebarTransition),
				).Children(func() {
					ui.DynamicOn(chromeSig.Get, func(_ shellChromeKey) {
						a.sidebarPersistent(uiPaletteFor(), navStateSig, alertCountSig, cohortsSig)
					})
					ui.Box().Style(s.Width(1), s.Height(s.Fill), s.Background(p.border), s.NoShrink(true))
				})
			})
			top, right, bottom, left := pageInsets()
			ui.Column().Style(
				s.Grow(1), s.Shrink(1), s.MinHeight(0), s.MinWidth(0), s.Height(s.Fill),
				s.Background(p.canvas),
				s.Padding(top, right, bottom, left),
			).Role(ui.RoleMain).Children(func() {
				ui.DynamicOn(routeSig.Get, func(_ mainRouteKey) {
					ui.Column().Style(
						s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0), s.MinWidth(0),
						s.Enter(s.Opacity(0), s.Y(6)),
						ui.Animate(uiPageEnterTransition),
					).Children(func() {
						ui.Dynamic(func() {
							a.rev.Get()
							_ = c.Locale()
							_ = c.Preferences()
							_ = c.Size().Get()
							p := uiPaletteFor()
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
					})
				})
			})
		})
	})

	a.mountMainModals()
}

func (a *app) mountMainModals() {
	// 抽屉优先挂载于子弹窗之前，确保在抽屉内打开的模态框始终渲染在抽屉之上。
	mountModalSlot(func() bool { return a.cohortClassDetailDrawerOpen() }, a.rev, a.cohortClassDetailDrawerModal)
	mountModalSlot(func() bool { return a.importDetailDrawerOpen() }, a.rev, a.importDetailDrawerModal)
	mountModalSlot(func() bool { return a.cohortDangerConfirmOpen() }, a.rev, a.cohortDangerConfirmModals)
	mountModalSlot(func() bool { return a.newCohortOpen }, a.rev, a.newCohortModal)
	mountModalSlot(func() bool { return a.stageReviewOpen }, a.rev, a.stageReviewModal)
	mountModalSlot(func() bool { return a.promoteOpen }, a.rev, a.promoteCohortModal)
	mountModalSlot(func() bool { return a.graduateOpen }, a.rev, a.graduateCohortModal)
	mountModalSlot(func() bool { return a.newClassOpen }, a.rev, a.newClassModal)
	mountModalSlot(func() bool { return a.headTeacherOpen }, a.rev, a.headTeacherModal)
	mountModalSlot(func() bool { return a.classTrendOpen }, a.rev, a.classTrendModal)
	mountModalSlot(func() bool { return a.newWalkingGroupOpen }, a.rev, a.newWalkingGroupModal)
	mountModalSlot(func() bool { return a.walkingStudentsOpen }, a.rev, a.walkingStudentsModal)
	mountModalSlot(func() bool { return a.assignTeacherOpen }, a.rev, a.assignTeacherModal)
	mountModalSlot(func() bool { return a.newStudentOpen }, a.rev, a.newStudentModal)
	mountModalSlot(func() bool { return a.studentEventModalOpen }, a.rev, a.studentEventModal)
	mountModalSlot(func() bool { return a.editTeacherOpen }, a.rev, a.editTeacherModal)
	mountModalSlot(func() bool { return a.baselineEditOpen }, a.rev, a.baselineEditModal)
	mountModalSlot(func() bool { return a.walkingMergeOpen }, a.rev, a.walkingMergeModal)
	mountModalSlot(func() bool { return a.newTeacherOpen }, a.rev, a.newTeacherModal)
	mountModalSlot(func() bool { return a.newExamOpen }, a.rev, a.newExamModal)
	mountModalSlot(func() bool { return a.examCutoffModalOpen }, a.rev, a.examCutoffModal)
	mountModalSlot(func() bool { return a.zeroOpen }, a.rev, a.zeroModal)
	mountModalSlot(func() bool { return a.resultDetailOpen }, a.rev, a.resultDetailModal)
	mountModalSlot(func() bool { return a.runCompareOpen }, a.rev, a.runCompareDrawer)
	mountModalSlot(func() bool { return a.qualityFixOpen }, a.rev, a.qualityFixDrawer)
	mountModalSlot(func() bool { return a.analysisSaveViewOpen }, a.rev, a.analysisSaveViewModal)
	mountModalSlot(func() bool { return a.analysisDeleteViewOpen }, a.rev, a.analysisDeleteViewDialog)
	mountModalSlot(func() bool { return a.planSaveChoice == planSaveAsking }, a.rev, a.planSaveDialog)
	mountModalSlot(func() bool { return a.importUndoConfirmOpen }, a.rev, a.importUndoConfirmModal)
	mountModalSlot(func() bool { return a.unsavedGuardOpen }, a.rev, a.renderUnsavedGuard)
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
		return true
	}
	page := a.normalizedPage()
	switch page {
	case pageOverview:
		return a.prepOpen
	case pageCohorts, pageBaseData:
		return a.studentProfileOpen || a.cohortDetailOpen
	case pageStudents:
		return a.studentProfileOpen
	case pageFaculty:
		return a.teacherProfileOpen
	case pageAssessments:
		return a.studentProfileOpen || a.teacherProfileOpen
	case pageQuality:
		return true
	case pageExams:
		return a.studentProfileOpen || a.teacherProfileOpen || a.examPrepOpen || a.selectedExamID != 0
	default:
		return false
	}
}

func (a *app) navigateBack() {
	if a.importWizardActive() {
		if a.importReturn != nil {
			a.returnFromImport()
		} else {
			a.closeImportWizard()
		}
		return
	}
	page := a.normalizedPage()
	switch page {
	case pageOverview:
		if a.prepOpen {
			a.prepOpen = false
			a.bump()
			return
		}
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
	case pageStudents:
		if a.studentProfileOpen {
			a.closeStudentProfile()
			a.bump()
			return
		}
	case pageFaculty:
		if a.teacherProfileOpen {
			a.closeTeacherProfile()
			a.bump()
			return
		}
	case pageAssessments:
		if a.studentProfileOpen {
			a.closeStudentProfile()
			a.bump()
			return
		}
		if a.teacherProfileOpen {
			a.closeTeacherProfile()
			a.bump()
			return
		}
	case pageQuality:
		a.selectedExamID = 0
		a.navigateTo(pageExams)
		return
	case pageExams:
		if a.studentProfileOpen {
			a.closeStudentProfile()
			a.bump()
			return
		}
		if a.teacherProfileOpen {
			a.closeTeacherProfile()
			a.bump()
			return
		}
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
		if a.prepOpen {
			return []topBreadcrumbItem{
				{Label: locales.NavOverview(), Action: func() {
					a.prepOpen = false
					a.bump()
				}},
				{Label: locales.PrepTitle()},
			}
		}
		return []topBreadcrumbItem{{Label: locales.NavOverview()}}
	case pageQuality:
		return []topBreadcrumbItem{
			{Label: locales.NavExamHub(), Action: func() {
				a.selectedExamID = 0
				a.navigateTo(pageExams)
			}},
			{Label: locales.NavQuality()},
		}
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
		if a.studentProfileOpen && a.studentProfile.Student.ID > 0 {
			items := []topBreadcrumbItem{
				{Label: locales.SidebarExamsAll(), Action: func() {
					a.studentProfileStack = nil
					a.closeStudentProfile()
					a.selectedExamID = 0
					a.bump()
				}},
			}
			if a.exam.ID != 0 {
				items = append(items, topBreadcrumbItem{
					Label: a.exam.Name,
					Action: func() {
						a.studentProfileStack = nil
						a.closeStudentProfile()
						a.bump()
					},
				})
			}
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
		if a.teacherProfileOpen && a.teacherProfile.Teacher.ID > 0 {
			items := []topBreadcrumbItem{
				{Label: locales.SidebarExamsAll(), Action: func() {
					a.closeTeacherProfile()
					a.selectedExamID = 0
					a.bump()
				}},
			}
			if a.exam.ID != 0 {
				items = append(items, topBreadcrumbItem{
					Label: a.exam.Name,
					Action: func() {
						a.closeTeacherProfile()
						a.bump()
					},
				})
			}
			items = append(items, topBreadcrumbItem{Label: a.teacherProfile.Teacher.Name})
			return items
		}
		if a.examPrepOpen {
			items := []topBreadcrumbItem{
				{Label: locales.NavExamHub(), Action: func() {
					a.examPrepOpen = false
					a.selectedExamID = 0
					a.bump()
				}},
			}
			if a.exam.ID != 0 && a.exam.Name != "" {
				items = append(items, topBreadcrumbItem{
					Label: a.exam.Name,
					Action: func() {
						a.examPrepOpen = false
						a.bump()
					},
				})
			}
			items = append(items, topBreadcrumbItem{Label: locales.ExamPrepTitle()})
			return items
		}
		if a.selectedExamID != 0 && a.exam.ID != 0 {
			subLabel := a.examSubTabLabel(a.examTab)
			if a.examAssessment.Archived {
				subLabel = locales.SidebarExamSubResults()
			}
			return []topBreadcrumbItem{
				{Label: locales.SidebarExamsAll(), Action: func() {
					a.guardNavigation(func() {
						a.selectedExamID = 0
						a.exam = store.Exam{}
						a.examError = ""
						a.examMessage = ""
						a.bump()
					})
				}},
				{Label: a.exam.Name, Action: func() {
					if !a.examAssessment.Archived && a.examTab != examTabOps {
						a.guardNavigation(func() {
							a.examTab = examTabOps
							a.bump()
						})
					}
				}},
				{Label: subLabel},
			}
		}
		return []topBreadcrumbItem{{Label: locales.NavExamHub()}, {Label: locales.SidebarExamsAll()}}
	case pageAssessments:
		items := []topBreadcrumbItem{
			{Label: locales.NavExamHub(), Action: func() {
				a.selectedExamID = 0
				a.navigateTo(pageExams)
			}},
		}
		if a.studentProfileOpen && a.studentProfile.Student.ID > 0 {
			items = append(items, topBreadcrumbItem{
				Label: locales.ExamHubTabWorkbench(),
				Action: func() {
					a.studentProfileStack = nil
					a.closeStudentProfile()
					a.bump()
				},
			})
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
		if a.teacherProfileOpen && a.teacherProfile.Teacher.ID > 0 {
			items = append(items,
				topBreadcrumbItem{
					Label: locales.ExamHubTabWorkbench(),
					Action: func() {
						a.closeTeacherProfile()
						a.bump()
					},
				},
				topBreadcrumbItem{Label: a.teacherProfile.Teacher.Name},
			)
			return items
		}
		items = append(items, topBreadcrumbItem{Label: locales.ExamHubTabWorkbench()})
		return items
	case pageAnalysis:
		return []topBreadcrumbItem{{Label: locales.NavExamHub()}, {Label: locales.ExamHubTabAnalysis()}}
	case pagePlans:
		return []topBreadcrumbItem{{Label: locales.NavPlans()}}
	case pageHelp:
		return []topBreadcrumbItem{{Label: locales.NavHelp()}}
	default:
		return []topBreadcrumbItem{{Label: a.pageDisplayLabel(page)}}
	}
}

// topNavBarPersistent 是常驻的 44px 全宽顶部导航栏：左侧避开 macOS 红绿灯并承载独立图标钮与路径面包屑，右侧展示当前学年胶囊。
func (a *app) topNavBarPersistent(
	p uiPalette,
	ck shellChromeKey,
	sidebarHiddenSig *ui.Memo[bool],
	canBackSig *ui.Memo[bool],
	crumbsSig *ui.Memo[[]string],
	yearLabelSig *ui.Memo[string],
) {
	t := p.theme
	barH := max(ck.tbHeight, topNavBarHeight)
	leftPad := float32(14)
	if ck.tbLeft > 0 {
		leftPad = max(ck.tbLeft+12, 84)
	}
	rightPad := float32(16)
	if ck.tbRight > 0 {
		rightPad = max(ck.tbRight+12, rightPad)
	}
	bar := ui.Row().Key("top-nav-bar").Style(
		s.Width(s.Fill),
		s.Height(barH),
		s.NoShrink(true),
		s.Padding(0, rightPad, 0, leftPad),
		s.Align(s.Center),
		s.Gap(t.Space(2)),
		s.Background(p.panel),
	).DragWindow()
	bar.Children(func() {
		ui.Row().Style(s.Gap(4), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			a.sidebarToggleButton(p, sidebarHiddenSig)
			ui.Show(canBackSig, func() {
				ui.ButtonBase().Key("topnav-back").Label(locales.Back()).Tooltip(locales.Back()).Style(
					s.Width(28), s.Height(28), s.Radius(uiRadiusMD),
					s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer), s.NoShrink(true),
					s.Background(s.Transparent),
					s.Hover(s.Background(p.hover)),
					s.Pressed(s.Background(p.pressed), s.Scale(0.96)),
					s.Enter(s.Collapse(true), s.Opacity(0), s.Scale(0.9)),
					s.Exit(s.Collapse(true), s.Opacity(0), s.Scale(0.9)),
					ui.Animate(uiBackButtonTransition),
				).FocusRing(false).OnClick(func() {
					a.navigateBack()
				}).Children(func() {
					ui.Icon(iconArrowLeft).Style(s.Width(15), s.Height(15), s.TextColor(p.ink))
				})
			})
		})
		ui.Box().Style(s.Width(1), s.Height(16), s.Background(p.border), s.NoShrink(true))
		ui.Breadcrumbs(crumbsSig, func(chosen int) {
			crumbs := a.topNavBreadcrumbs()
			if chosen >= 0 && chosen < len(crumbs) && crumbs[chosen].Action != nil {
				crumbs[chosen].Action()
			}
		}).Key("topnav-breadcrumbs").Label(locales.AppTitle())
		ui.Spacer()
		ui.ButtonBase().Key("sidebar-academic-year").
			Label(yearLabelSig).Tooltip(locales.SidebarAcademicYearTooltip()).
			Style(
				s.Height(26), s.Padding(0, 12), s.Radius(uiRadiusFull),
				s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer), s.NoShrink(true),
				s.Background(p.canvas), s.BorderWidth(1), s.BorderColor(p.border),
				s.Hover(s.Background(p.hover), s.BorderColor(p.borderStrong)),
				s.Pressed(s.Background(p.pressed), s.Scale(0.98)),
				ui.Animate(uiChromeButtonTransition),
			).FocusRing(false).OnClick(func() {
			a.settingsPageID = "school"
			a.openSettings()
		}).Children(func() {
			ui.Text(yearLabelSig).Style(
				s.FontSize(captionSize(t)),
				s.FontWeight(s.Medium),
				s.TextColor(p.inkSecondary),
				s.FontFeatures("tnum"),
				s.SingleLine(true),
			)
		})
	})
}

// sidebarPersistent 是常驻的左侧源列表导航栏（位于顶部统一导航栏下方，使用干净实底背景并支持平滑折叠）。
func (a *app) sidebarPersistent(
	p uiPalette,
	navStateSig *ui.Memo[navHighlightKey],
	alertCountSig *ui.Memo[int],
	cohortsSig *ui.Memo[sidebarCohortsKey],
) {
	t := p.theme
	width := a.expandedSidebarWidth(t)
	padX := t.Space(3)
	side := ui.Column().Style(
		s.Width(width),
		s.NoShrink(true),
		s.Height(s.Fill),
		s.Padding(t.Space(3), padX, t.Space(2), padX),
		s.Gap(t.Space(2)),
		s.Background(p.panel),
	)
	side.Children(func() {
		ui.ScrollView().Key("nav").KeepScrollbars(true).TrackScroll(a.scrollState("sidebar-nav")).Style(s.Grow(1), s.Shrink(1), s.MinHeight(0), s.Margin(0, -padX), s.Padding(0, padX), s.Gap(t.Space(1))).Children(func() {
			// 顶部高频入口：工作台 + 数据导入
			a.navItem(p, navStateSig, pageOverview, iconHome, locales.NavOverview(), nil)
			a.navItem(p, navStateSig, pageImports, iconImports, locales.NavDataImport(), nil)

			// 在读年级分区
			a.sidebarActiveGradesHeader(p)
			ui.DynamicOn(cohortsSig.Get, func(sk sidebarCohortsKey) {
				activeCohorts := a.sidebarActiveCohorts()
				if len(activeCohorts) == 0 {
					a.sidebarAction(p, "sidebar-init-grades", iconPlus, locales.SidebarInitGrades(), func() {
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
						a.sidebarCohortRow(p, navStateSig, activeCohorts[i])
					}
					if len(activeCohorts) > maxSidebarActiveCohorts {
						allLabel := fmt.Sprintf(locales.SidebarAllGrades(), formatInt(len(activeCohorts)))
						a.sidebarNavCustomRow(p, "sidebar-all-grades", iconCohort, allLabel, "", func() bool {
							st := navStateSig.Get()
							return !st.importWizard && st.page == pageCohorts && !st.cohortDetail && st.cohortArchive == 0
						}, func() {
							a.openCohortsArchiveList(0)
						})
					}
				}
				if sk.gradCount > 0 {
					a.sidebarNavCustomRow(p, "sidebar-graduated-archive", iconCohort,
						locales.SidebarGraduatedArchive(), formatInt(sk.gradCount), func() bool {
							st := navStateSig.Get()
							return !st.importWizard && st.page == pageCohorts && !st.cohortDetail && st.cohortArchive == 1
						}, func() {
							a.openCohortsArchiveList(1)
						})
				}
			})

			// 考试与考核分区（改法 A：稳定入口 + 仅展开当前打开考试的缩进二级菜单）
			a.sidebarExamHubHeader(p)
			ui.DynamicOn(navStateSig.Get, func(st navHighlightKey) {
				countText := ""
				if st.examCount > 0 {
					countText = formatInt(st.examCount)
				}
				a.sidebarNavCustomRow(p, "sidebar-exams-all", iconBatches, locales.SidebarExamsAll(), countText, func() bool {
					cur := navStateSig.Get()
					return !cur.importWizard && cur.page == pageExams && cur.selectedExamID == 0
				}, func() {
					a.guardNavigation(func() {
						a.selectedExamID = 0
						a.exam = store.Exam{}
						a.studentProfileOpen = false
						a.teacherProfileOpen = false
						a.navigateTo(pageExams)
					})
				})
				if st.selectedExamID != 0 && st.examName != "" {
					a.sidebarActiveExamSecondaryMenu(p, st)
				}
			})
			a.navItem(p, navStateSig, pageAnalysis, iconAnalysis, locales.ExamHubTabAnalysis(), nil)
			a.navItem(p, navStateSig, pagePlans, iconPlans, locales.NavPlans(), nil)

			// 全校事务分区
			a.navSection(p, locales.NavGroupSchool())
			a.navItem(p, navStateSig, pageFaculty, iconFaculty, locales.NavTeachers(), nil)
		})
		rule()
		ui.Column().Style(s.Gap(t.Space(1)), s.Padding(t.Space(0.5), 0, 0, 0)).Children(func() {
			a.sidebarAction(p, "settings", iconSettings, locales.NavSettings(), func() {
				a.openSettings()
			})
			a.navItem(p, navStateSig, pageHelp, iconHelp, locales.NavHelp(), nil)
		})
	})
}

func (a *app) expandedSidebarWidth(t ui.Theme) float32 {
	scaled := float32(math.Ceil(float64(sidebarWidth) * float64(textScale(t))))
	if scaled < sidebarWidth {
		return sidebarWidth
	}
	return scaled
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
				s.Background(s.Transparent),
				s.Hover(s.Background(p.hover)),
				s.Pressed(s.Background(p.pressed), s.Scale(0.96)),
				ui.Animate(uiChromeButtonTransition),
			).FocusRing(false).OnClick(func() {
			a.openNewCohort()
			a.bump()
		}).Children(func() {
			ui.Icon(iconPlus).Style(s.Width(14), s.Height(14), s.TextColor(p.muted))
		})
	})
}

func (a *app) sidebarExamHubHeader(p uiPalette) {
	t := p.theme
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Padding(t.Space(2.5), 4, 4, 10), s.Gap(t.Space(1))).Children(func() {
		ui.Text(locales.NavExamHub()).Style(
			s.FontSize(captionSize(t)),
			s.FontWeight(s.Medium),
			s.TextColor(p.muted),
			s.LineHeight(1.4),
			s.SingleLine(true),
			s.Grow(1),
			s.Shrink(1),
			s.MinWidth(0),
		)
		ui.ButtonBase().Key("sidebar-new-exam").
			Label(locales.ExamNew()).Tooltip(locales.ExamNew()).
			Style(
				s.Width(24), s.Height(24), s.Radius(uiRadiusSM),
				s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer), s.NoShrink(true),
				s.Background(s.Transparent),
				s.Hover(s.Background(p.hover)),
				s.Pressed(s.Background(p.pressed), s.Scale(0.96)),
				ui.Animate(uiChromeButtonTransition),
			).FocusRing(false).OnClick(func() {
			a.openNewExam()
			a.bump()
		}).Children(func() {
			ui.Icon(iconPlus).Style(s.Width(14), s.Height(14), s.TextColor(p.muted))
		})
	})
}

func (a *app) examSubTabLabel(tab int) string {
	switch tab {
	case examTabScores:
		return locales.SidebarExamSubScores()
	case examTabCutoffs:
		return locales.SidebarExamSubCutoffs()
	case examTabTargets:
		return locales.SidebarExamSubTargets()
	case examTabResults:
		return locales.SidebarExamSubResults()
	default:
		return locales.SidebarExamSubOps()
	}
}

// sidebarActiveExamSecondaryMenu 在左侧栏「全部考试」下方展开当前打开的这一场考试的缩进二级菜单，
// 让操作中枢（数据与核算）与纯展示视图（成绩单/分数线/班级目标/考核结果）一目了然且附带实时完成状态。
func (a *app) sidebarActiveExamSecondaryMenu(p uiPalette, st navHighlightKey) {
	t := p.theme
	title := st.examName
	if st.examCohortLabel != "" {
		title = st.examName + " · " + st.examCohortLabel
	}
	ui.Column().Key("sidebar-active-exam-group").Style(
		s.Width(s.Fill), s.Padding(2, 0, 4, 14), s.Gap(2),
	).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Padding(2, 8, 2, 10), s.Gap(4)).Children(func() {
			ui.Text(title).Style(
				s.FontSize(captionSize(t)), s.FontWeight(s.Semibold),
				s.TextColor(p.ink), s.SingleLine(true), s.Grow(1), s.Shrink(1), s.MinWidth(0),
			).Tooltip(title)
		})
		type subItem struct {
			tab       int
			key       string
			label     string
			trailing  string
			alertTone badgeTone
		}
		var items []subItem
		if st.examArchived {
			items = []subItem{
				{tab: examTabResults, key: "sidebar-exam-sub-results", label: locales.SidebarExamSubResults(), trailing: locales.ExamStatusArchived(), alertTone: toneNeutral},
			}
		} else {
			opsTrail, opsTone := "", toneNeutral
			if st.examBlocking > 0 {
				opsTrail = formatInt(st.examBlocking) + "!"
				opsTone = toneDanger
			} else if st.examStale {
				opsTrail = locales.SidebarExamStatusStale()
				opsTone = toneWarning
			} else if !st.examScored && st.examScoreCount > 0 && st.examHasCutoffs && st.examHasTargets {
				opsTrail = locales.SidebarExamStatusPending()
				opsTone = toneAccent
			}
			scoreTrail, scoreTone := locales.SidebarExamStatusMissing(), toneWarning
			if st.examScoreCount > 0 {
				scoreTrail = formatInt(st.examScoreCount)
				scoreTone = toneNeutral
			}
			cutTrail, cutTone := locales.SidebarExamStatusMissing(), toneWarning
			if st.examHasCutoffs {
				cutTrail = "✓"
				cutTone = toneSuccess
			}
			tgtTrail, tgtTone := locales.SidebarExamStatusMissing(), toneWarning
			if st.examHasTargets {
				tgtTrail = "✓"
				tgtTone = toneSuccess
			}
			resTrail, resTone := "—", toneNeutral
			if st.examStale {
				resTrail = locales.SidebarExamStatusStale()
				resTone = toneWarning
			} else if st.examScored {
				resTrail = locales.SidebarExamStatusScored()
				resTone = toneSuccess
			}
			items = []subItem{
				{tab: examTabOps, key: "sidebar-exam-sub-ops", label: locales.SidebarExamSubOps(), trailing: opsTrail, alertTone: opsTone},
				{tab: examTabScores, key: "sidebar-exam-sub-scores", label: locales.SidebarExamSubScores(), trailing: scoreTrail, alertTone: scoreTone},
				{tab: examTabCutoffs, key: "sidebar-exam-sub-cutoffs", label: locales.SidebarExamSubCutoffs(), trailing: cutTrail, alertTone: cutTone},
				{tab: examTabTargets, key: "sidebar-exam-sub-targets", label: locales.SidebarExamSubTargets(), trailing: tgtTrail, alertTone: tgtTone},
				{tab: examTabResults, key: "sidebar-exam-sub-results", label: locales.SidebarExamSubResults(), trailing: resTrail, alertTone: resTone},
			}
		}
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Stretch), s.Gap(6)).Children(func() {
			ui.Box().Style(s.Width(1), s.Background(p.border), s.Margin(4, 0, 4, 6), s.NoShrink(true))
			ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(1)).Children(func() {
				for _, item := range items {
					item := item
					active := !st.importWizard && st.page == pageExams && st.examTab == item.tab
					if st.examArchived && item.tab == examTabResults && !st.importWizard && st.page == pageExams {
						active = true
					}
					bgColor := s.Transparent
					hoverBg := p.hover
					if active {
						bgColor = p.accentSoft
						hoverBg = p.accentSoft
					}
					btn := ui.ButtonBase().Key(item.key).Label(item.label).Style(
						s.Height(26), s.Radius(uiRadiusMD), s.Align(s.Center), s.Cursor(s.CursorPointer),
						s.Padding(0, 8), s.Gap(6), s.Justify(s.Start),
						s.Background(bgColor),
						s.Hover(s.Background(hoverBg)),
					).FocusRing(false)
					btn.Children(func() {
						fw := s.Regular
						tc := p.inkSecondary
						if active {
							fw = s.Medium
							tc = p.accent
						}
						ui.Text(item.label).Style(
							s.FontSize(captionSize(t)+1), s.FontWeight(fw), s.TextColor(tc),
							s.SingleLine(true), s.Grow(1), s.Shrink(1), s.MinWidth(0),
						)
						if item.trailing != "" {
							trailColor := p.muted
							switch item.alertTone {
							case toneDanger:
								trailColor = p.danger
							case toneWarning:
								trailColor = p.warning
							case toneSuccess:
								trailColor = p.success
							case toneAccent:
								trailColor = p.accent
							}
							ui.Text(item.trailing).Style(
								s.FontSize(captionSize(t)-1), s.FontWeight(s.Medium),
								s.TextColor(trailColor), s.FontFeatures("tnum"), s.NoShrink(true),
							)
						}
					})
					btn.OnClick(func() {
						target := item.tab
						a.guardNavigation(func() {
							a.studentProfileOpen = false
							a.teacherProfileOpen = false
							a.examPrepOpen = false
							a.page = pageExams
							a.lastPage = pageExams
							a.examTab = target
							a.bump()
						})
					})
				}
			})
		})
	})
}

func (a *app) sidebarItemStyle(p uiPalette, layoutAttr s.Attr, isSelected func() bool) s.Attr {
	return s.Of(
		s.Height(36), s.Radius(uiRadiusLG), s.Align(s.Center), s.Cursor(s.CursorPointer),
		layoutAttr,
		s.Dynamic(func() s.Attr {
			if isSelected() {
				return s.Of(
					s.Background(p.accentSoft),
					s.Hover(s.Background(p.accentSoft)),
					s.Pressed(s.Background(p.accentSoft)),
				)
			}
			return s.Of(
				s.Background(s.Transparent),
				s.Hover(s.Background(p.hover)),
				s.Pressed(s.Background(p.pressed)),
			)
		}),
		ui.Animate(uiChromeColorTransition),
	)
}

func (a *app) sidebarCohortRow(p uiPalette, navStateSig *ui.Memo[navHighlightKey], item sidebarCohortItem) {
	t := p.theme
	label := a.sidebarCohortLabel(item.Cohort)
	cohortIDStr := strconv.FormatInt(item.Cohort.ID, 10)
	key := "sidebar-cohort-" + cohortIDStr
	isSelected := func() bool {
		st := navStateSig.Get()
		return !st.importWizard && st.page == pageCohorts && st.cohortDetail && st.selectedCohortID == cohortIDStr
	}
	b := ui.ButtonBase().Key(key).Label(label).Style(
		a.sidebarItemStyle(p, s.Of(s.Padding(0, 10), s.Gap(8), s.Justify(s.Start)), isSelected),
	).FocusRing(false)
	b.Children(func() {
		ui.Text(label).Style(
			s.FontSize(bodySize(t)),
			s.FontWeight(func() s.Weight {
				if isSelected() {
					return s.Medium
				}
				return s.Regular
			}),
			s.TextColor(func() s.Color {
				if isSelected() {
					return p.ink
				}
				return p.inkSecondary
			}),
			s.SingleLine(true), s.Grow(1), s.Shrink(1), s.MinWidth(0),
			ui.Animate(uiChromeColorTransition),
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

func (a *app) sidebarNavCustomRow(p uiPalette, key string, icon *ui.SVG, label, trailing string, isSelected func() bool, action func()) {
	t := p.theme
	b := ui.ButtonBase().Key(key).Label(label).Style(
		a.sidebarItemStyle(p, s.Of(s.Padding(0, 10), s.Gap(10), s.Justify(s.Start)), isSelected),
	).FocusRing(false)
	b.Children(func() {
		ui.Icon(icon).Style(
			s.Width(16), s.Height(16), s.NoShrink(true),
			s.TextColor(func() s.Color {
				if isSelected() {
					return p.accent
				}
				return p.muted
			}),
			ui.Animate(uiChromeColorTransition),
		)
		ui.Text(label).Style(
			s.FontSize(bodySize(t)),
			s.FontWeight(func() s.Weight {
				if isSelected() {
					return s.Medium
				}
				return s.Regular
			}),
			s.TextColor(func() s.Color {
				if isSelected() {
					return p.ink
				}
				return p.inkSecondary
			}),
			s.SingleLine(true), s.Grow(1), s.Shrink(1), s.MinWidth(0),
			ui.Animate(uiChromeColorTransition),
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

func (a *app) sidebarToggleButton(p uiPalette, sidebarHiddenSig *ui.Memo[bool]) ui.Element {
	return ui.ButtonBase().Key("sidebar-toggle").Label(locales.SidebarToggle()).Tooltip(locales.SidebarToggle()).Style(
		s.Width(28), s.Height(28), s.Radius(uiRadiusMD),
		s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer), s.NoShrink(true),
		s.Background(s.Transparent),
		s.Hover(s.Background(p.hover)),
		s.Pressed(s.Background(p.pressed), s.Scale(0.96)),
		ui.Animate(uiChromeButtonTransition),
	).FocusRing(false).OnClick(func() {
		next := !sidebarHiddenSig.Peek()
		a.sidebarManualCompact = &next
		a.bump()
	}).Children(func() {
		ui.Icon(iconSidebar).Style(
			s.Width(15), s.Height(15),
			s.TextColor(func() s.Color {
				if sidebarHiddenSig.Get() {
					return p.muted
				}
				return p.ink
			}),
			ui.Animate(uiChromeColorTransition),
		)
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

// navActiveForKey 判断指定侧栏顶层入口在给定导航状态快照下是否处于激活状态。
func navActiveForKey(st navHighlightKey, item pageID) bool {
	if st.importWizard {
		return item == pageImports
	}
	current := st.page
	switch item {
	case pageCohorts:
		switch current {
		case pageCohorts, pageBaseData, pageStudents, pageGroups, pageBaseline:
			return true
		}
		return false
	case pageExams:
		return current == pageExams
	case pageAssessments:
		return current == pageAssessments || current == pageResults
	case pageAnalysis:
		return current == pageAnalysis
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

// navItem 是导航里的一个常驻页面入口。
func (a *app) navItem(p uiPalette, navStateSig *ui.Memo[navHighlightKey], page pageID, icon *ui.SVG, label string, alertCountSig *ui.Memo[int]) {
	isSelected := func() bool {
		return navActiveForKey(navStateSig.Get(), page)
	}
	b := ui.ButtonBase().Key(string(page)).Label(label).Style(
		a.sidebarItemStyle(p, s.Of(s.Padding(0, 10), s.Gap(10), s.Justify(s.Start)), isSelected),
	).FocusRing(false)
	b.Children(func() {
		ui.Icon(icon).Style(
			s.Width(16), s.Height(16), s.NoShrink(true),
			s.TextColor(func() s.Color {
				if isSelected() {
					return p.accent
				}
				return p.muted
			}),
			ui.Animate(uiChromeColorTransition),
		)
		ui.Text(label).Style(
			s.FontSize(bodySize(p.theme)),
			s.FontWeight(func() s.Weight {
				if isSelected() {
					return s.Medium
				}
				return s.Regular
			}),
			s.TextColor(func() s.Color {
				if isSelected() {
					return p.ink
				}
				return p.inkSecondary
			}),
			s.SingleLine(true), s.Grow(1), s.Shrink(1), s.MinWidth(0),
			ui.Animate(uiChromeColorTransition),
		)
		if alertCountSig != nil {
			ui.DynamicOn(alertCountSig.Get, func(cnt int) {
				if cnt > 0 {
					badge(p, formatInt(cnt), toneDanger)
				}
			})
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

func (a *app) sidebarAction(p uiPalette, key string, icon *ui.SVG, label string, action func()) {
	t := p.theme
	button := ui.ButtonBase().Key(key).Label(label).Style(
		s.Height(36), s.Radius(uiRadiusLG), s.Align(s.Center), s.Cursor(s.CursorPointer),
		s.Padding(0, 10), s.Gap(10), s.Justify(s.Start),
		s.Background(s.Transparent),
		s.Hover(s.Background(p.hover)),
		s.Pressed(s.Background(p.pressed)),
		ui.Animate(uiChromeColorTransition),
	).FocusRing(false)
	button.Children(func() {
		ui.Icon(icon).Style(s.Width(16), s.Height(16), s.TextColor(p.muted), s.NoShrink(true))
		ui.Text(label).Style(
			s.FontSize(bodySize(t)), s.TextColor(p.inkSecondary),
			s.SingleLine(true), s.Grow(1), s.Shrink(1), s.MinWidth(0),
		)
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
