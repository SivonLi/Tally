package main

import (
	"context"
	"fmt"
	"math"
	"slices"
	"sort"
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"tally/internal/importer"
	"tally/internal/store"
	"tally/internal/updater"
	"tally/locales"
)

type pageID string

const (
	pageOverview pageID = "overview"
	pageCohorts  pageID = "cohorts"
	pageFaculty  pageID = "faculty"
	pageExams    pageID = "exams"
	pageImports  pageID = "imports"
	pageAnalysis pageID = "analysis"
	pagePlans    pageID = "plans"
)

// importReturnContext 记录从某页面跳转到独立「数据导入」页时的来源上下文，用于导入后返回。
type importReturnContext struct {
	Page        pageID
	BaseDataTab int
	ExamID      int64
	ExamTab     int
	Label       string
}

const (
	sidebarWidth        = 232
	sidebarCompactWidth = 0
	topNavBarHeight     = 44
	topStripHeight      = topNavBarHeight
	pagePadding         = 24
)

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

func (a *app) effectiveSidebarWidth(t ui.Theme) float32 {
	if a.isSidebarCompact() {
		return 0
	}
	return a.expandedSidebarWidth(t)
}

func (a *app) expandedSidebarWidth(t ui.Theme) float32 {
	scaled := float32(math.Ceil(float64(sidebarWidth) * float64(textScale(t))))
	if scaled < sidebarWidth {
		return sidebarWidth
	}
	return scaled
}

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
	cohortDetail bool
	cohortID     string
	studentOpen  bool
	studentID    int64
	teacherOpen  bool
	teacherID    int64
	examID       int64
}

type navHighlightKey struct {
	page               pageID
	importWizard       bool
	cohortDetail       bool
	selectedCohortID   string
	cohortArchive      int
	teacherProfileOpen bool
	examCount          int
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

type modalStableKey struct {
	open         bool
	locale       string
	textScale    float32
	highContrast bool
}

func mountModalSlot(isOpen func() bool, rev *ui.Signal[uint64], render func(uiPalette)) {
	c := ui.Current()
	ui.DynamicOn(func() modalStableKey {
		rev.Get()
		loc := c.Locale()
		prefs := c.Preferences()
		if !isOpen() {
			return modalStableKey{}
		}
		return modalStableKey{
			open:         true,
			locale:       loc,
			textScale:    prefs.TextScale,
			highContrast: prefs.HighContrast,
		}
	}, func(k modalStableKey) {
		if !k.open {
			return
		}
		withModalRev(rev, func() {
			render(uiPaletteFor())
		})
	})
}

// mountStableModalSlot 保持外层 DialogBase 在弹窗打开期间持续挂载，
// 弹窗内部状态切换（页签、向导步骤、行内展开）通过内层 ui.Dynamic 响应 rev 变化，
// 避免每次 a.bump() 重建弹窗导致入场/退场透明度重播与残影叠加。
func mountStableModalSlot(isOpen func() bool, rev *ui.Signal[uint64], render func(uiPalette)) {
	c := ui.Current()
	ui.DynamicOn(func() modalStableKey {
		rev.Get()
		loc := c.Locale()
		prefs := c.Preferences()
		if !isOpen() {
			return modalStableKey{}
		}
		return modalStableKey{
			open:         true,
			locale:       loc,
			textScale:    prefs.TextScale,
			highContrast: prefs.HighContrast,
		}
	}, func(k modalStableKey) {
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

func (a *app) pageDisplayLabel(page pageID) string {
	switch page {
	case pageCohorts:
		return locales.NavCohorts()
	case pageFaculty:
		return locales.NavTeachers()
	case pageExams:
		return locales.NavExams()
	case pageImports:
		return locales.NavDataImport()
	case pageAnalysis:
		return locales.NavAnalysis()
	case pagePlans:
		return locales.NavPlans()
	default:
		return locales.NavOverview()
	}
}

func (a *app) hasUnsavedChanges() bool {
	return a.planConfigDirty() || a.examTargetsDirty()
}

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

func (a *app) navigateTo(page pageID) {
	a.guardNavigation(func() {
		if page != pageImports {
			a.importWizard = nil
			a.importReturn = nil
			a.importCenterState().modalOpen = false
		}
		a.studentProfileOpen = false
		a.studentProfileStack = nil
		a.selectedStudentID = 0
		a.teacherProfileOpen = false
		a.teacherProfileReturnCohort = 0
		a.selectedTeacherID = 0
		a.cohortDangerState().classDrawerOpen = false
		a.dataMessage = ""
		a.dataError = ""
		a.page = page
		a.lastPage = page
		ctx := context.Background()
		switch page {
		case pageAnalysis:
			a.reloadAnalysis(ctx)
		case pageOverview:
			a.reloadSchoolOverview(ctx)
		case pageCohorts:
			a.reloadCohorts(ctx)
		case pageFaculty:
			a.reloadTeacherDirectory(ctx)
		case pageExams:
			if a.selectedExamID == 0 {
				a.examMessage = ""
				a.examError = ""
			}
			a.reloadExams(ctx)
		case pageImports:
			a.reloadDataPages(ctx)
		}
		a.bump()
	})
}

func (a *app) openDataImport(kind string, examID, cohortID int64) {
	if examID == 0 && kind != "" && kind != importer.KindSchoolRoster && a.selectedCohort() != nil && !a.stageEditable() {
		a.dataError = locales.StageReadOnly()
		a.bump()
		return
	}
	a.guardNavigation(func() {
		ctx := context.Background()
		st := a.importCenterState()
		if kind == "" {
			kind = importer.KindSchoolRoster
		}
		if examID != 0 {
			a.importCenterScope = importScopeExam
			a.importCenterExamID = examID
		} else if kind == importer.KindSchoolRoster {
			a.importCenterScope = importScopeSchool
		} else {
			a.importCenterScope = importScopeStage
		}
		if cohortID != 0 {
			a.selectedCohortID = strconv.FormatInt(cohortID, 10)
			a.reloadSelectedCohort(ctx)
		} else if examID == 0 && kind != importer.KindSchoolRoster && a.selectedCohort() == nil && len(a.cohorts) > 0 {
			for _, co := range a.cohorts {
				if co.CurrentPhase != store.PhaseGraduated {
					a.selectedCohortID = strconv.FormatInt(co.ID, 10)
					break
				}
			}
			if a.selectedCohortID == "" {
				a.selectedCohortID = strconv.FormatInt(a.cohorts[0].ID, 10)
			}
			a.reloadSelectedCohort(ctx)
		}
		a.importWizard = nil
		a.importDetail = nil
		a.importRunID = 0
		a.importReturn = &importReturnContext{
			Page:        a.normalizedPage(),
			BaseDataTab: a.cohortDetailTab,
			ExamID:      a.selectedExamID,
			ExamTab:     a.examTab,
			Label:       a.pageDisplayLabel(a.normalizedPage()),
		}
		st.modalOpen = true
		st.modalTab = 0
		st.modalKind = kind
		st.modalExamID = examID
		st.modalCohortID = cohortID
		if examID != 0 {
			a.openExamImportWizard(kind, examID, cohortID)
		} else {
			a.openImportWizard(kind)
		}
		a.reloadImportModalContext(ctx)
		a.bump()
	})
}

func (a *app) returnFromImport() {
	a.closeImportModal()
}

func topStrip() float32 {
	c := ui.Current()
	return max(c.TitleBar().Peek().Height, topNavBarHeight)
}

func pageInsets() (top, right, bottom, left float32) {
	return 16, pagePadding, pagePadding, pagePadding
}

func (a *app) currentRouteKey() mainRouteKey {
	if a.loadError != "" {
		return mainRouteKey{loadError: true}
	}
	if a.importWizardActive() && !a.importModalOpen() {
		return mainRouteKey{
			importWizard: true,
			importReturn: a.importReturn != nil,
			importKind:   a.importWizard.Kind,
		}
	}
	page := a.normalizedPage()
	key := mainRouteKey{page: page}
	switch page {
	case pageCohorts:
		if a.studentProfileOpen && a.selectedStudentID > 0 {
			key.studentOpen = true
			key.studentID = a.selectedStudentID
		} else if a.cohortDetailOpen {
			key.cohortDetail = true
			key.cohortID = a.selectedCohortID
		}
	case pageFaculty:
		if a.teacherProfileOpen && a.selectedTeacherID > 0 {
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
		} else if a.selectedExamID != 0 {
			key.examID = a.selectedExamID
		}
	}
	return key
}

func (a *app) currentNavHighlightKey() navHighlightKey {
	return navHighlightKey{
		page:               a.normalizedPage(),
		importWizard:       a.importWizardActive(),
		cohortDetail:       a.cohortDetailOpen,
		selectedCohortID:   a.selectedCohortID,
		cohortArchive:      a.cohortArchiveFilter,
		teacherProfileOpen: a.teacherProfileOpen,
		examCount:          len(a.exams),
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
		if len(crumbs) <= 1 {
			return nil
		}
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
				).Children(func() {
					ui.DynamicOn(chromeSig.Get, func(_ shellChromeKey) {
						a.sidebarPersistent(uiPaletteFor(), navStateSig, cohortsSig)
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
	mountModalSlot(func() bool { return a.cohortClassDetailDrawerOpen() }, a.rev, a.cohortClassDetailDrawerModal)
	mountModalSlot(func() bool { return a.importDetailDrawerOpen() }, a.rev, a.importDetailDrawerModal)
	mountModalSlot(func() bool { return a.cohortDangerConfirmOpen() }, a.rev, a.cohortDangerConfirmModals)
	mountModalSlot(func() bool { return a.newCohortOpen }, a.rev, a.newCohortModal)
	mountModalSlot(func() bool { return a.promoteOpen }, a.rev, a.promoteCohortModal)
	mountModalSlot(func() bool { return a.splitPhaseOpen }, a.rev, a.splitPhaseModal)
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
	mountModalSlot(func() bool { return a.cohortBaselineAlertsOpen }, a.rev, a.cohortBaselineAlertsModal)
	mountModalSlot(func() bool { return a.walkingMergeOpen }, a.rev, a.walkingMergeModal)
	mountModalSlot(func() bool { return a.newTeacherOpen }, a.rev, a.newTeacherModal)
	mountModalSlot(func() bool { return a.newExamOpen }, a.rev, a.newExamModal)
	mountModalSlot(func() bool { return a.examCutoffModalOpen }, a.rev, a.examCutoffModal)
	mountModalSlot(func() bool { return a.autoTargetOpen }, a.rev, a.examAutoTargetModal)
	mountModalSlot(func() bool { return a.zeroOpen }, a.rev, a.zeroModal)
	mountModalSlot(func() bool { return a.resultDetailOpen }, a.rev, a.resultDetailModal)
	mountModalSlot(func() bool { return a.runCompareOpen }, a.rev, a.runCompareDrawer)
	mountModalSlot(func() bool { return a.qualityFixOpen }, a.rev, a.qualityFixDrawer)
	mountModalSlot(func() bool { return a.planSaveChoice == planSaveAsking }, a.rev, a.planSaveDialog)
	mountStableModalSlot(func() bool { return a.importModalOpen() }, a.rev, a.importModal)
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
				if a.selectedExamID != 0 {
					a.reloadExamData(context.Background())
				} else {
					a.clearExamLoadedData()
				}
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

func (a *app) isSidebarCohortActive(cohortID int64) bool {
	if a.importWizardActive() || a.normalizedPage() != pageCohorts || !a.cohortDetailOpen {
		return false
	}
	sel := a.selectedCohort()
	return sel != nil && sel.ID == cohortID
}

func (a *app) openSidebarCohort(cohortID int64) {
	a.guardNavigation(func() {
		a.importWizard = nil
		a.importReturn = nil
		a.importCenterState().modalOpen = false
		a.studentProfileOpen = false
		a.studentProfileStack = nil
		a.selectedStudentID = 0
		if a.cohortDetailTab < 0 || a.cohortDetailTab > 4 {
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
		a.importCenterState().modalOpen = false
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

func (a *app) cohortHasParentList(co *store.Cohort) bool {
	if co == nil {
		return false
	}
	if co.CurrentPhase == store.PhaseGraduated {
		return true
	}
	return len(a.sidebarActiveCohorts()) > maxSidebarActiveCohorts
}

func (a *app) canNavigateBack() bool {
	if a.importWizardActive() && !a.importModalOpen() {
		return true
	}
	switch a.normalizedPage() {
	case pageCohorts:
		return a.studentProfileOpen || (a.cohortDetailOpen && a.cohortHasParentList(a.selectedCohort()))
	case pageFaculty:
		return a.teacherProfileOpen
	case pageExams:
		return a.studentProfileOpen || a.teacherProfileOpen || a.selectedExamID != 0
	default:
		return false
	}
}

func (a *app) navigateBack() {
	if a.importWizardActive() && !a.importModalOpen() {
		if a.importReturn != nil {
			a.returnFromImport()
		} else {
			a.closeImportWizard()
		}
		return
	}
	switch a.normalizedPage() {
	case pageCohorts:
		if a.studentProfileOpen {
			a.closeStudentProfile()
			a.bump()
			return
		}
		if a.cohortDetailOpen && a.cohortHasParentList(a.selectedCohort()) {
			if co := a.selectedCohort(); co != nil && co.CurrentPhase == store.PhaseGraduated {
				a.cohortArchiveFilter = 1
			} else {
				a.cohortArchiveFilter = 0
			}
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
	if a.importWizardActive() && !a.importModalOpen() {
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
	case pageCohorts:
		if a.studentProfileOpen && a.studentProfile.Student.ID > 0 {
			cohortName := a.cohortName(a.studentProfile.Cohort.EnrollmentYear)
			items := make([]topBreadcrumbItem, 0, 3+len(a.studentProfileStack))
			if a.cohortHasParentList(&a.studentProfile.Cohort) {
				parentLabel := locales.CohortDetailBackToList()
				targetFilter := 0
				if a.studentProfile.Cohort.CurrentPhase == store.PhaseGraduated {
					parentLabel = locales.SidebarGraduatedArchive()
					targetFilter = 1
				}
				items = append(items, topBreadcrumbItem{Label: parentLabel, Action: func() {
					a.studentProfileStack = nil
					a.studentProfileOpen = false
					a.selectedStudentID = 0
					a.cohortArchiveFilter = targetFilter
					a.cohortDetailOpen = false
					a.bump()
				}})
			}
			items = append(items, topBreadcrumbItem{Label: cohortName, Action: func() {
				a.studentProfileStack = nil
				a.studentProfileOpen = false
				a.selectedStudentID = 0
				a.bump()
			}})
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
				if a.cohortHasParentList(cohort) {
					parentLabel := locales.CohortDetailBackToList()
					targetFilter := 0
					if cohort.CurrentPhase == store.PhaseGraduated {
						parentLabel = locales.SidebarGraduatedArchive()
						targetFilter = 1
					}
					return []topBreadcrumbItem{
						{Label: parentLabel, Action: func() {
							a.cohortArchiveFilter = targetFilter
							a.cohortDetailOpen = false
							a.dataError = ""
							a.dataMessage = ""
							a.bump()
						}},
						{Label: a.cohortName(cohort.EnrollmentYear)},
					}
				}
				return []topBreadcrumbItem{{Label: a.cohortName(cohort.EnrollmentYear)}}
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
		if a.selectedExamID != 0 && a.exam.ID != 0 {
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
				{Label: a.exam.Name},
			}
		}
		return []topBreadcrumbItem{{Label: locales.SidebarExamsAll()}}
	default:
		return []topBreadcrumbItem{{Label: a.pageDisplayLabel(page)}}
	}
}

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
	leftPad := float32(16)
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
		s.Gap(spaceSM(t)),
		s.Background(p.panel),
	).DragWindow()
	bar.Children(func() {
		ui.Row().Style(s.Gap(spaceXS(t)), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			a.sidebarToggleButton(p, sidebarHiddenSig)
			ui.Show(canBackSig, func() {
				ui.ButtonBase().Key("topnav-back").Label(locales.Back()).Tooltip(locales.Back()).Style(
					s.Width(space2XL(t)), s.Height(space2XL(t)), s.Radius(uiRadiusMD),
					s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer), s.NoShrink(true),
					s.Background(s.Transparent),
					s.Hover(s.Background(p.hover)),
					s.Pressed(s.Background(p.pressed)),
				).FocusRing(false).OnClick(func() {
					a.navigateBack()
				}).Children(func() {
					ui.Icon(iconArrowLeft).Style(s.Width(16), s.Height(16), s.TextColor(p.ink))
				})
			})
		})
		hasCrumbs := ui.NewMemo(func() bool { return len(crumbsSig.Get()) > 0 })
		ui.Show(hasCrumbs, func() {
			ui.Box().Style(s.Width(1), s.Height(16), s.Background(p.border), s.NoShrink(true))
			ui.Breadcrumbs(crumbsSig, func(chosen int) {
				crumbs := a.topNavBreadcrumbs()
				if chosen >= 0 && chosen < len(crumbs) && crumbs[chosen].Action != nil {
					crumbs[chosen].Action()
				}
			}).Key("topnav-breadcrumbs").Label(locales.AppTitle())
		})
		ui.Spacer()
		ui.ButtonBase().Key("sidebar-academic-year").
			Label(yearLabelSig).Tooltip(locales.SidebarAcademicYearTooltip()).
			Style(
				s.Height(space2XL(t)), s.Padding(0, spaceLG(t)), s.Radius(uiRadiusMD),
				s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer), s.NoShrink(true),
				s.Background(s.Transparent),
				s.Hover(s.Background(p.hover)),
				s.Pressed(s.Background(p.pressed)),
			).FocusRing(false).OnClick(func() {
			a.settingsPageID = "school"
			a.openSettings()
		}).Children(func() {
			ui.Text(yearLabelSig).Style(
				s.FontSize(captionSize(t)),
				s.FontWeight(s.Medium),
				s.TextColor(p.muted),
				s.FontFeatures("tnum"),
				s.SingleLine(true),
			)
		})
	})
}

func (a *app) sidebarPersistent(
	p uiPalette,
	navStateSig *ui.Memo[navHighlightKey],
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
		ui.ScrollView().Key("nav").KeepScrollbars(true).TrackScroll(a.scrollState("sidebar-nav")).Style(
			s.Grow(1), s.Shrink(1), s.MinHeight(0), s.Margin(0, -padX), s.Padding(0, padX), s.Gap(t.Space(1)),
		).Children(func() {
			a.navItem(p, navStateSig, pageOverview, iconHome, locales.NavOverview())

			a.navSection(p, locales.NavGroupActiveGrades())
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

			a.navSection(p, locales.NavExamHub())
			ui.DynamicOn(navStateSig.Get, func(st navHighlightKey) {
				countText := ""
				if st.examCount > 0 {
					countText = formatInt(st.examCount)
				}
				a.sidebarNavCustomRow(p, "sidebar-exams-all", iconBatches, locales.SidebarExamsAll(), countText, func() bool {
					cur := navStateSig.Get()
					return !cur.importWizard && cur.page == pageExams
				}, func() {
					a.guardNavigation(func() {
						a.selectedExamID = 0
						a.exam = store.Exam{}
						a.examError = ""
						a.examMessage = ""
						a.studentProfileOpen = false
						a.teacherProfileOpen = false
						a.navigateTo(pageExams)
					})
				})
			})
			a.navItem(p, navStateSig, pageAnalysis, iconAnalysis, locales.ExamHubTabAnalysis())
			a.navItem(p, navStateSig, pagePlans, iconPlans, locales.NavPlans())

			a.navSection(p, locales.NavGroupSchool())
			a.navItem(p, navStateSig, pageFaculty, iconFaculty, locales.NavTeachers())
		})
		rule()
		ui.Column().Style(s.Gap(spaceXS(t)), s.Padding(spaceXS(t), 0, 0, 0)).Children(func() {
			ui.DynamicOn(func() string {
				a.rev.Get()
				snap := a.currentUpdateSnapshot()
				if snap.Phase == updater.PhaseReadyToInstall && snap.Version != "" {
					return snap.Version
				}
				return ""
			}, func(readyVer string) {
				if readyVer == "" {
					return
				}
				label := fmt.Sprintf(locales.AboutSidebarReady(), "v"+readyVer)
				btn := ui.ButtonBase().Key("sidebar-update-ready").Label(label).Tooltip(label).Style(
					s.Height(36), s.Radius(uiRadiusMD), s.Align(s.Center), s.Cursor(s.CursorPointer),
					s.Padding(0, spaceMD(t)), s.Gap(spaceSM(t)), s.Justify(s.Start),
					s.Background(p.accentSoft),
					s.Hover(s.Background(p.accentSoft)),
					s.Pressed(s.Background(p.accentSoft)),
				).FocusRing(false)
				btn.Children(func() {
					ui.Icon(iconRefresh).Style(s.Width(16), s.Height(16), s.TextColor(p.accent), s.NoShrink(true))
					ui.Text(label).Style(
						s.FontSize(bodySize(t)), s.FontWeight(s.Medium), s.TextColor(p.accent),
						s.SingleLine(true), s.Grow(1), s.Shrink(1), s.MinWidth(0),
					)
				})
				btn.OnClick(func() {
					a.openSettingsAt("about")
				})
			})
			a.sidebarAction(p, "settings", iconSettings, locales.NavSettings(), func() {
				a.openSettings()
			})
		})
	})
}

func (a *app) sidebarItemStyle(p uiPalette, layoutAttr s.Attr, isSelected func() bool) s.Attr {
	return s.Of(
		s.Height(36), s.Radius(uiRadiusMD), s.Align(s.Center), s.Cursor(s.CursorPointer),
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
		a.sidebarItemStyle(p, s.Of(s.Padding(0, spaceMD(t)), s.Gap(spaceSM(t)), s.Justify(s.Start)), isSelected),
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
					return p.accent
				}
				return p.ink
			}),
			s.SingleLine(true), s.Grow(1), s.Shrink(1), s.MinWidth(0),
		)
		if item.ClassCount > 0 {
			ui.Text(fmt.Sprintf(locales.SidebarCohortClassCount(), item.ClassCount)).Style(
				s.FontSize(captionSize(t)), s.TextColor(p.muted),
				s.FontFeatures("tnum"), s.SingleLine(true), s.NoShrink(true),
			)
		}
	})
	b.OnClick(func() {
		a.openSidebarCohort(item.Cohort.ID)
	})
}

func (a *app) sidebarNavCustomRow(p uiPalette, key string, icon *ui.SVG, label, trailing string, isSelected func() bool, action func()) {
	t := p.theme
	b := ui.ButtonBase().Key(key).Label(label).Style(
		a.sidebarItemStyle(p, s.Of(s.Padding(0, spaceMD(t)), s.Gap(spaceSM(t)), s.Justify(s.Start)), isSelected),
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
					return p.accent
				}
				return p.ink
			}),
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

func (a *app) sidebarToggleButton(p uiPalette, sidebarHiddenSig *ui.Memo[bool]) ui.Element {
	t := p.theme
	return ui.ButtonBase().Key("sidebar-toggle").Label(locales.SidebarToggle()).Tooltip(locales.SidebarToggle()).Style(
		s.Width(space2XL(t)), s.Height(space2XL(t)), s.Radius(uiRadiusMD),
		s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer), s.NoShrink(true),
		s.Background(s.Transparent),
		s.Hover(s.Background(p.hover)),
		s.Pressed(s.Background(p.pressed)),
	).FocusRing(false).OnClick(func() {
		next := !sidebarHiddenSig.Peek()
		a.sidebarManualCompact = &next
		a.bump()
	}).Children(func() {
		ui.Icon(iconSidebar).Style(
			s.Width(16), s.Height(16),
			s.TextColor(func() s.Color {
				if sidebarHiddenSig.Get() {
					return p.muted
				}
				return p.ink
			}),
		)
	})
}

func navActiveForKey(st navHighlightKey, item pageID) bool {
	if st.importWizard {
		return item == pageImports
	}
	return st.page == item
}

func (a *app) navSection(p uiPalette, title string) {
	t := p.theme
	ui.Text(title).Style(
		s.FontSize(captionSize(t)),
		s.FontWeight(s.Medium),
		s.TextColor(p.muted),
		s.LineHeight(1.4),
		s.Padding(spaceMD(t), spaceMD(t), spaceXS(t), spaceMD(t)),
		s.SingleLine(true),
	)
}

func (a *app) navItem(p uiPalette, navStateSig *ui.Memo[navHighlightKey], page pageID, icon *ui.SVG, label string) {
	t := p.theme
	isSelected := func() bool {
		return navActiveForKey(navStateSig.Get(), page)
	}
	b := ui.ButtonBase().Key(string(page)).Label(label).Style(
		a.sidebarItemStyle(p, s.Of(s.Padding(0, spaceMD(t)), s.Gap(spaceSM(t)), s.Justify(s.Start)), isSelected),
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
					return p.accent
				}
				return p.ink
			}),
			s.SingleLine(true), s.Grow(1), s.Shrink(1), s.MinWidth(0),
		)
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
		s.Height(36), s.Radius(uiRadiusMD), s.Align(s.Center), s.Cursor(s.CursorPointer),
		s.Padding(0, spaceMD(t)), s.Gap(spaceSM(t)), s.Justify(s.Start),
		s.Background(s.Transparent),
		s.Hover(s.Background(p.hover)),
		s.Pressed(s.Background(p.pressed)),
	).FocusRing(false)
	button.Children(func() {
		ui.Icon(icon).Style(s.Width(16), s.Height(16), s.TextColor(p.muted), s.NoShrink(true))
		ui.Text(label).Style(
			s.FontSize(bodySize(t)), s.TextColor(p.ink),
			s.SingleLine(true), s.Grow(1), s.Shrink(1), s.MinWidth(0),
		)
	})
	button.OnClick(action)
}

func (a *app) pageContent(p uiPalette) {
	page := a.normalizedPage()
	if a.importWizardActive() && !a.importModalOpen() {
		a.importWizardPage(p)
		return
	}
	switch page {
	case pageCohorts:
		a.cohortsHubPage(p)
	case pageFaculty:
		a.teachersDirectoryPage(p)
	case pageExams:
		a.examsPage(p)
	case pageImports:
		a.importsPage(p)
	case pageAnalysis:
		a.analysisPage(p)
	case pagePlans:
		a.planPage(p)
	default:
		a.overviewPage(p)
	}
}
