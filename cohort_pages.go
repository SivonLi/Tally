package main

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"weak"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"tally/internal/importer"
	"tally/internal/school"
	"tally/internal/store"
	"tally/locales"
)

type cohortDangerConfirmState struct {
	deleteClassOpen        bool
	deleteClass            store.SchoolClass
	reclassifyBannerCohort int64
	reclassifyStudentCount int
	pendingEnterCohort     bool

	classView           int
	classScope          int // 0=行政班 1=独立走班
	classDrawerOpen     bool
	classDrawerID       int64
	classDrawerOthers   bool
	newStudentEntryText string
	baselineRatioText   string
}

var (
	cohortDangerMu     sync.Mutex
	cohortDangerStates = map[weak.Pointer[app]]*cohortDangerConfirmState{}
)

func (a *app) cohortDangerState() *cohortDangerConfirmState {
	wp := weak.Make(a)
	cohortDangerMu.Lock()
	defer cohortDangerMu.Unlock()
	st, ok := cohortDangerStates[wp]
	if !ok {
		st = &cohortDangerConfirmState{}
		cohortDangerStates[wp] = st
		runtime.AddCleanup(a, func(key weak.Pointer[app]) {
			cohortDangerMu.Lock()
			delete(cohortDangerStates, key)
			cohortDangerMu.Unlock()
		}, wp)
	}
	return st
}

func (a *app) cohortsHubPage(p uiPalette) {
	st := a.cohortDangerState()
	if st.pendingEnterCohort && !a.newCohortOpen {
		st.pendingEnterCohort = false
		if co := a.selectedCohort(); co != nil {
			a.cohortDetailTab = 0
			a.openCohortDetail(co.ID)
		}
	}
	if a.cohortDetailOpen && a.selectedCohort() != nil {
		if a.studentProfileOpen {
			a.studentProfilePage(p)
			return
		}
		a.cohortDetailPage(p)
		return
	}
	a.cohortsListPage(p)
}

func (a *app) cohortsListPage(p uiPalette) {
	t := p.theme
	if a.cohortArchiveFilter < 0 || a.cohortArchiveFilter > 1 {
		a.cohortArchiveFilter = 0
	}
	var filtered []store.Cohort
	for _, co := range a.cohorts {
		isGrad := co.CurrentPhase == store.PhaseGraduated
		if a.cohortArchiveFilter == 1 && isGrad {
			filtered = append(filtered, co)
		} else if a.cohortArchiveFilter == 0 && !isGrad {
			filtered = append(filtered, co)
		}
	}

	maxCols := 3
	if c := ui.Current(); c != nil {
		w := c.Size().Peek().Width
		if !a.isSidebarCompact() {
			w -= sidebarWidth
		}
		if w > 0 && w < 880 {
			maxCols = 2
		}
	}
	pageScroll(p, "cohorts-list", a.scrollState("cohorts-list"), func() {
		ui.Column().Style(style.Width(style.Fill), style.Gap(t.Space(4))).Children(func() {
			pageHeading(p, locales.NavCohorts(), "", func() {
				labelledButton(locales.NewCohort(), iconPlus, true).OnClick(func() {
					a.cohortDangerState().pendingEnterCohort = true
					a.openNewCohort()
					a.bump()
				})
			})

			ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Align(style.Center), style.Gap(t.Space(3))).Children(func() {
				segmentedField(&a.cohortArchiveFilter, []string{
					locales.CohortFilterActive(),
					locales.CohortFilterGraduated(),
				}, locales.NavCohorts(), a.bump)
				ui.Spacer()
				ui.Text(pluralCount(len(filtered), locales.ExamCohortCountOne(), locales.ExamCohortCount())).
					Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.FontFeatures("tnum"))
			})

			if len(filtered) == 0 {
				title, hint := locales.CohortEmptyActive(), locales.CohortEmptyActiveHint()
				var action func()
				if a.cohortArchiveFilter == 1 {
					title, hint = locales.CohortEmptyGraduated(), locales.CohortEmptyGraduatedHint()
				} else {
					action = func() {
						labelledButton(locales.NewCohort(), iconPlus, true).OnClick(func() {
							a.cohortDangerState().pendingEnterCohort = true
							a.openNewCohort()
							a.bump()
						})
					}
				}
				panel(p).Style(style.Width(style.Fill), style.Padding(t.Space(4))).Children(func() {
					emptyState(p, iconCohort, title, hint, action)
				})
				return
			}

			cols := min(len(filtered), maxCols)
			ui.Box().Style(style.Width(style.Fill), style.Columns(style.Repeat(cols, style.Fr(1))), style.Gap(t.Space(3))).Children(func() {
				for _, cohort := range filtered {
					cohort := cohort
					a.cohortArchiveCard(p, cohort)
				}
			})
		})
	})
}

func (a *app) cohortArchiveCard(p uiPalette, cohort store.Cohort) {
	t := p.theme
	title := a.cohortName(cohort.EnrollmentYear)
	cardTone := toneAccent
	if cohort.CurrentPhase == store.PhaseGraduated {
		cardTone = toneNeutral
	}
	var cardCard *store.CohortOverviewCard
	for i := range a.schoolOverview.ActiveCohorts {
		if a.schoolOverview.ActiveCohorts[i].Cohort.ID == cohort.ID {
			cardCard = &a.schoolOverview.ActiveCohorts[i]
			break
		}
	}

	btn := panel(p).Key("cohort-card-"+strconv.FormatInt(cohort.ID, 10)).
		Role(ui.RoleButton).Label(title).Focusable().
		Style(
			style.Width(style.Fill),
			style.Padding(t.Space(4)),
			style.Gap(t.Space(3)),
			style.Cursor(style.CursorPointer),
			style.TextColor(p.ink),
			style.Hover(style.Background(p.panelHover), style.BorderColor(p.borderStrong)),
			style.Pressed(style.Background(p.pressed), style.BorderColor(p.borderStrong)),
		)
	btn.Children(func() {
		ui.Column().Style(style.Width(style.Fill), style.Gap(t.Space(3))).Children(func() {
			ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(t.Space(2))).Children(func() {
				ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(t.Space(1))).Children(func() {
					ui.Text(title).Style(style.FontSize(sectionSize(t)), style.FontWeight(600), style.TextColor(p.ink), style.SingleLine(true)).Tooltip(title)
					ui.Textf(locales.LabelQualifier(), a.classOfName(cohort.GraduationYear), a.academicYearLabel(cohort.CurrentAcademicYearStart)).
						Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.SingleLine(true))
				})
				badge(p, a.stageName(cohort.CurrentPhase), cardTone)
			})
			if cardCard != nil {
				ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Gap(t.Space(4))).Children(func() {
					metricInline(p, uint64(cardCard.ClassCount), locales.ReadinessClasses())
					metricInline(p, uint64(cardCard.ActiveStudents), locales.ReadinessStudents())
					metricInline(p, uint64(cardCard.ExamCount), locales.CohortMetricExams())
				})
			} else if cohort.GraduatedAt != nil {
				ui.Textf(locales.CohortGraduatedAtLabel(), formatTime(*cohort.GraduatedAt)).
					Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.SingleLine(true))
			}
		})
	})
	btn.OnClick(func() {
		a.cohortDetailTab = 0
		a.openCohortDetail(cohort.ID)
		a.bump()
	})
}

func (a *app) cohortDetailPage(p uiPalette) {
	t := p.theme
	cohort := a.selectedCohort()
	if cohort == nil {
		a.cohortDetailOpen = false
		a.cohortsListPage(p)
		return
	}
	cohortTitle := a.cohortName(cohort.EnrollmentYear)

	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Gap(t.Space(3))).Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Align(style.Center), style.Gap(t.Space(3))).Children(func() {
			ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(t.Space(1))).Children(func() {
				ui.Row().Style(style.Align(style.Center), style.Gap(t.Space(2))).Children(func() {
					ui.Text(cohortTitle).Style(style.FontSize(titleSize(t)), style.FontWeight(500), style.SingleLine(true)).Role(ui.RoleHeading).Level(1)
					phaseTone := toneAccent
					if cohort.CurrentPhase == store.PhaseGraduated {
						phaseTone = toneNeutral
					}
					badge(p, a.stageName(cohort.CurrentPhase), phaseTone)
				})
				ui.Text(a.classOfName(cohort.GraduationYear)).
					Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.SingleLine(true))
			})

			ui.Row().Style(style.Align(style.Center), style.Gap(t.Space(2)), style.NoShrink(true)).Children(func() {
				if cohort.CurrentPhase == store.PhaseG1 && a.selectedStage() != nil && a.selectedStage().GradeLevel == store.PhaseG1 {
					hasPostSplit := false
					for _, per := range a.stageRosterPeriods {
						if per.RosterKey == store.RosterKeyPostSplit {
							hasPostSplit = true
							break
						}
					}
					if !hasPostSplit {
						plainButton(locales.CohortSplitPhaseAction()).OnClick(func() {
							a.openSplitPhaseModal()
						})
					}
				}
				if cohort.CurrentPhase == store.PhaseG1 || cohort.CurrentPhase == store.PhaseG2 {
					labelledButton(locales.CohortPromoteAction(), iconArrowRight, false).OnClick(func() {
						a.openPromoteCohortModal(cohort)
						a.bump()
					})
				} else if cohort.CurrentPhase == store.PhaseG3 {
					plainButton(locales.CohortGraduateAction()).OnClick(func() {
						a.openGraduateCohortModal(cohort)
						a.bump()
					})
				}
				if len(a.stageRosterPeriods) > 1 {
					periodLabels := make([]string, 0, len(a.stageRosterPeriods))
					periodKeys := make([]string, 0, len(a.stageRosterPeriods))
					chosenPeriod := ""
					for _, per := range a.stageRosterPeriods {
						lbl := a.rosterPeriodLabel(per)
						periodLabels = append(periodLabels, lbl)
						periodKeys = append(periodKeys, per.RosterKey)
						if per.RosterKey == a.selectedRosterKey {
							chosenPeriod = lbl
						}
					}
					if chosenPeriod == "" && len(periodLabels) > 0 {
						chosenPeriod = periodLabels[0]
					}
					nextPeriod := chosenPeriod
					selectField("cohort-period-switch", &nextPeriod, periodLabels, locales.CohortPeriodSwitcher(), func() {
						for idx, lbl := range periodLabels {
							if lbl == nextPeriod {
								a.selectedRosterKey = periodKeys[idx]
								a.selectedRosterKeyExplicit = true
								a.dataClassFilter = 0
								a.baselineClassFilter = 0
								a.reloadSelectedCohort(context.Background())
								a.bump()
								break
							}
						}
					}).Style(style.Width(t.Space(34)), style.NoShrink(true))
				}
				if len(a.cohortStages) > 0 {
					labels, ids := a.stageOptions()
					chosenLabel := labels[0]
					for idx, id := range ids {
						if id == a.selectedStageID {
							chosenLabel = labels[idx]
							break
						}
					}
					nextLabel := chosenLabel
					selectField("cohort-phase-switch", &nextLabel, labels, locales.CohortPhaseSwitcher(), func() {
						for idx, lbl := range labels {
							if lbl == nextLabel {
								a.selectedStageID = ids[idx]
								a.selectedRosterKey = ""
								a.selectedRosterKeyExplicit = false
								a.stageBackfillUnlocked = false
								a.dataClassFilter = 0
								a.baselineClassFilter = 0
								a.reloadSelectedCohort(context.Background())
								a.bump()
								break
							}
						}
					}).Style(style.Width(t.Space(56)), style.MinWidth(200), style.MaxWidth(260), style.NoShrink(true))
				}
			})
		})

		if cohort.CurrentPhase == store.PhaseGraduated {
			notice(p, noticeInfo, locales.CohortArchiveNotice())
		} else if a.selectedStage() != nil && a.selectedStage().GradeLevel != cohort.CurrentPhase {
			if !a.stageBackfillUnlocked {
				panel(p).Style(style.Width(style.Fill), style.Radius(uiRadiusXL), style.Padding(t.Space(2), t.Space(4))).Children(func() {
					ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Align(style.Center), style.Gap(t.Space(3))).Children(func() {
						ui.Text(locales.StageReadOnly()).Style(style.FontSize(bodySize(t)), style.TextColor(p.inkSecondary), style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Pretty(true))
						plainButton(locales.StageUnlockBackfillBtn()).OnClick(func() {
							a.stageBackfillUnlocked = true
							a.bump()
						})
					})
				})
			} else {
				panel(p).Style(style.Width(style.Fill), style.Radius(uiRadiusXL), style.Padding(t.Space(2), t.Space(4)), style.BorderColor(p.warning)).Children(func() {
					ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Align(style.Center), style.Gap(t.Space(3))).Children(func() {
						ui.Text(locales.StageBackfillActiveNotice()).Style(style.FontSize(bodySize(t)), style.TextColor(p.ink), style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Pretty(true))
						plainButton(locales.StageLockBackfillBtn()).OnClick(func() {
							a.stageBackfillUnlocked = false
							a.bump()
						})
					})
				})
			}
		}

		if st := a.cohortDangerState(); st.reclassifyBannerCohort == cohort.ID && a.stageEditable() {
			bannerText := fmt.Sprintf(locales.CohortReclassifyNextBanner(), formatInt(st.reclassifyStudentCount))
			panel(p).Style(style.Width(style.Fill), style.Radius(uiRadiusXL), style.Padding(t.Space(3), t.Space(4))).Children(func() {
				ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Align(style.Center), style.Gap(t.Space(3))).Children(func() {
					ui.Text(bannerText).Style(style.FontSize(bodySize(t)), style.FontWeight(500), style.TextColor(p.ink), style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Pretty(true))
					labelledButton(locales.CohortNewClass(), iconPlus, true).OnClick(func() {
						a.cohortDetailTab = 0
						a.newClassOpen = true
						a.newClassName = ""
						a.newClassTrack = ""
						a.newClassRoom = ""
						a.newClassError = ""
						a.bump()
					})
					labelledButton(locales.ImportStudents(), iconImports, false).OnClick(func() {
						a.openDataImport(importer.KindStudents, 0, cohort.ID)
						a.bump()
					})
					modalCloseButton().OnClick(func() {
						st.reclassifyBannerCohort = 0
						a.bump()
					})
				})
			})
		}

		if a.dataError != "" {
			notice(p, noticeDanger, a.dataError)
		}
		if a.dataMessage != "" {
			notice(p, noticeSuccess, a.dataMessage)
		}

		tabLabels := []string{
			locales.CohortClassViewList(),
			locales.CohortClassViewMatrix(),
			locales.CohortTabStudents(),
			locales.CohortClassViewBaselines(),
			locales.CohortTabExams(),
		}
		if a.cohortDetailTab < 0 || a.cohortDetailTab >= len(tabLabels) {
			a.cohortDetailTab = 0
		}
		tabBar(p, "cohort-detail-tabs", &a.cohortDetailTab, tabLabels, locales.CohortTabGroupLabel(), a.bump)

		ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinHeight(0), style.Width(style.Fill)).Children(func() {
			switch a.cohortDetailTab {
			case 1:
				a.cohortClassesGroupsTab(p, cohort, 1)
			case 2:
				a.cohortStudentsTab(p, cohort)
			case 3:
				a.cohortClassesGroupsTab(p, cohort, 2)
			case 4:
				a.cohortExamsTab(p, cohort)
			default:
				a.cohortClassesGroupsTab(p, cohort, 0)
			}
		})
	})
}

func (a *app) cohortClassDetailDrawerOpen() bool {
	if a.normalizedPage() != pageCohorts {
		return false
	}
	if !a.cohortDetailOpen || a.studentProfileOpen {
		return false
	}
	st := a.cohortDangerState()
	return st.classDrawerOpen && st.classDrawerID > 0 && a.selectedCohort() != nil
}

func (a *app) cohortClassDetailDrawerModal(p uiPalette) {
	cohort := a.selectedCohort()
	if cohort == nil {
		return
	}
	a.cohortClassDetailDrawer(p, cohort)
}

func (a *app) cohortDangerConfirmOpen() bool {
	st := a.cohortDangerState()
	return st.deleteClassOpen || a.cohortBaselineClearConfirmOpen
}

func (a *app) cohortDangerConfirmModals(p uiPalette) {
	st := a.cohortDangerState()
	delTitle := fmt.Sprintf(locales.LabelQualifier(), locales.CohortClassDeleteBtn(), st.deleteClass.Name)
	delBody := fmt.Sprintf(locales.CohortDeleteEmptyClassBody(), st.deleteClass.Name)
	confirmDangerModal(p, "cohort-delete-class", &st.deleteClassOpen, delTitle,
		delBody, locales.PlanCancel(), locales.CohortClassDeleteBtn(), func() {
			cls := st.deleteClass
			st.deleteClass = store.SchoolClass{}
			a.deleteCohortClass(cls)
			a.bump()
		}, a.bump)
	confirmDangerModal(p, "cohort-clear-baselines", &a.cohortBaselineClearConfirmOpen,
		locales.CohortBaselineClearConfirmTitle(), locales.CohortBaselineClearConfirmBody(),
		locales.PlanCancel(), locales.CohortBaselineClearOverridesBtn(), func() {
			a.clearCohortBaselineOverrides()
			a.bump()
		}, a.bump)
}

func (a *app) cohortClassesGroupsTab(p uiPalette, cohort *store.Cohort, mode int) {
	t := p.theme
	editable := a.stageEditable()

	// 汇总各行政班已配置的核心任课学科数与按班级索引的任课关系。
	assignByGroup := map[int64][]store.TeachingAssignmentRow{}
	for _, row := range a.cohortAssignments {
		assignByGroup[row.TeachingGroupID] = append(assignByGroup[row.TeachingGroupID], row)
	}
	classSubjectTeachers := make(map[int64]map[string][]store.TeachingAssignmentRow, len(a.classes))
	classAssignedCount := make(map[int64]int, len(a.classes))
	var walkingGroups []store.DataTeachingGroup
	for _, g := range a.teachingGroups {
		if g.Kind == "walking" {
			walkingGroups = append(walkingGroups, g)
			continue
		}
		if g.AdminClassID <= 0 {
			continue
		}
		if rows := assignByGroup[g.ID]; len(rows) > 0 {
			if classSubjectTeachers[g.AdminClassID] == nil {
				classSubjectTeachers[g.AdminClassID] = map[string][]store.TeachingAssignmentRow{}
			}
			classSubjectTeachers[g.AdminClassID][g.Subject] = append(classSubjectTeachers[g.AdminClassID][g.Subject], rows...)
			classAssignedCount[g.AdminClassID]++
		}
	}

	classBaselineByID := make(map[int64]store.BaselineClassSummary, len(a.cohortBaselineSummary.Classes))
	hasOverride := false
	if a.cohortBaselineSummaryLoaded {
		for _, bc := range a.cohortBaselineSummary.Classes {
			classBaselineByID[bc.ClassID] = bc
			for subj, m := range bc.Metrics {
				if subj != "total" && m.IsOverridden {
					hasOverride = true
				}
			}
		}
	}
	if !hasOverride {
		for _, b := range a.baselines {
			if b.IsOverridden {
				hasOverride = true
				break
			}
		}
	}

	alertCount := 0
	hasWalkingSection := len(walkingGroups) > 0
	walkingScopeCount := len(walkingGroups)
	if a.cohortBaselineSummaryLoaded {
		alertCount = len(a.cohortBaselineSummary.MissingStudents) + len(a.cohortBaselineSummary.ElectiveWarnings)
		if len(a.cohortBaselineSummary.WalkingBuckets) > 0 || len(a.cohortBaselineSummary.ActiveMerges) > 0 {
			hasWalkingSection = true
		}
		if walkingScopeCount == 0 {
			walkingScopeCount = len(a.cohortBaselineSummary.WalkingBuckets)
		}
		if walkingScopeCount == 0 {
			walkingScopeCount = len(a.cohortBaselineSummary.ActiveMerges)
		}
	}
	if !hasWalkingSection || a.cohortBaselineScope < 0 || a.cohortBaselineScope > 1 {
		a.cohortBaselineScope = 0
	}

	hasBaselineData := len(a.baselines) > 0
	if !hasBaselineData {
		for _, bc := range a.cohortBaselineSummary.Classes {
			for subj, m := range bc.Metrics {
				if subj != "total" && (m.ValidCount > 0 || m.IsOverridden) {
					hasBaselineData = true
					break
				}
			}
			if hasBaselineData {
				break
			}
		}
	}
	baselineQuerySig := ui.NewSignal(a.baselineQuery)

	st := a.cohortDangerState()
	if len(walkingGroups) == 0 || st.classScope < 0 || st.classScope > 1 {
		st.classScope = 0
	}

	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.MinHeight(0), style.Gap(t.Space(3))).Children(func() {
		// 统一 5 段式工具栏顺序：[① 视图/范围分段] [② 搜索框] [③ 筛选下拉] ── Spacer ── [④ 提醒/次操作] [⑤ 主操作]
		ui.Row().Style(style.Width(style.Fill), style.MinHeight(controlHeight(t)), style.Wrap(true), style.Align(style.Center), style.Gap(t.Space(2))).Children(func() {
			if mode == 0 && len(walkingGroups) > 0 {
				segmentedField(&st.classScope, []string{
					fmt.Sprintf(locales.CohortClassAdminScope(), formatInt(len(a.classes))),
					fmt.Sprintf(locales.CohortClassWalkingScope(), formatInt(len(walkingGroups))),
				}, locales.CohortTabClasses(), a.bump).Key("cohort-class-scope")
			}
			if mode == 2 {
				if hasWalkingSection {
					segmentedField(&a.cohortBaselineScope, []string{
						locales.CohortBaselineScopeClasses(),
						fmt.Sprintf(locales.CohortBaselineScopeWalking(), formatInt(walkingScopeCount)),
					}, locales.NavBaseline(), a.bump).Key("cohort-baseline-scope")
				}
				if a.cohortBaselineScope == 0 && hasBaselineData {
					ui.Column().Style(style.MinWidth(180), style.MaxWidth(260), style.Grow(1), style.Gap(0)).Children(func() {
						searchField(&a.baselineQuery, locales.DataSearchBaseline(), locales.SearchBaselinesPlaceholder(), func() {
							baselineQuerySig.Set(a.baselineQuery)
						})
					})
				}
			}
			ui.Spacer()
			if mode == 2 {
				if alertCount > 0 {
					alertBtn := labelledButton(fmt.Sprintf(locales.CohortBaselineAlertsTitle(), formatInt(alertCount)), iconAlert, false).
						Key("cohort-baseline-alerts-btn").
						Style(style.BorderColor(p.warning), style.TextColor(p.warning))
					alertBtn.OnClick(func() {
						a.cohortBaselineAlertsOpen = true
						a.bump()
					})
				}
				if hasOverride {
					clearBtn := plainButton(locales.CohortBaselineClearOverridesBtn())
					clearBtn.Disabled(!editable)
					clearBtn.OnClick(func() {
						a.cohortBaselineClearConfirmOpen = true
						a.bump()
					})
				}
				impBaseBtn := plainButton(locales.ImportBaselinesShortBtn())
				impBaseBtn.Tooltip(locales.ImportBaselinesOverrideTooltip())
				impBaseBtn.Disabled(a.dataBusy || !editable)
				impBaseBtn.OnClick(func() {
					a.openDataImport(importer.KindBaselines, 0, cohort.ID)
					a.bump()
				})
				editBtn := labelledButton(locales.CohortBaselineEditBtn(), iconEdit, true)
				editBtn.Disabled(!editable)
				editBtn.OnClick(func() {
					a.openBaselineEditModal()
					a.bump()
				})
			} else {
				if mode == 1 {
					termOptions := []string{
						locales.CohortAssignTermAll(),
						locales.CohortAssignTermAutumn(),
						locales.CohortAssignTermSpring(),
					}
					termCodes := []string{"", store.ExamTermFirst, store.ExamTermSecond}
					chosenTerm := termOptions[0]
					for idx, code := range termCodes {
						if code == a.cohortAssignTermFilter {
							chosenTerm = termOptions[idx]
							break
						}
					}
					nextTerm := chosenTerm
					selectField("cohort-assign-term-filter", &nextTerm, termOptions, locales.CohortAssignTermFilterLabel(), func() {
						for idx, lbl := range termOptions {
							if lbl == nextTerm {
								a.cohortAssignTermFilter = termCodes[idx]
								a.reloadSelectedCohort(context.Background())
								a.bump()
								break
							}
						}
					}).Style(style.Width(t.Space(32)))
					copyTermBtn := plainButton(locales.CohortCopyAutumnToSpringBtn())
					copyTermBtn.Disabled(!editable)
					copyTermBtn.OnClick(func() {
						a.copyCohortTermAssignments(store.ExamTermFirst, store.ExamTermSecond)
						a.bump()
					})
				}
				impAssignBtn := plainButton(locales.ImportAssignments())
				impAssignBtn.Disabled(!editable)
				impAssignBtn.OnClick(func() {
					a.openDataImport(importer.KindAssignments, 0, cohort.ID)
					a.bump()
				})
				impClsBtn := plainButton(locales.ImportClasses())
				impClsBtn.Disabled(!editable)
				impClsBtn.OnClick(func() {
					a.openDataImport(importer.KindClasses, 0, cohort.ID)
					a.bump()
				})
				newBtn := labelledButton(locales.CohortNewClass(), iconPlus, true)
				newBtn.Disabled(!editable)
				newBtn.OnClick(func() {
					a.newClassOpen = true
					a.newClassName = ""
					a.newClassTrack = ""
					a.newClassRoom = ""
					a.newClassError = ""
					a.bump()
				})
			}
		})

		if mode == 2 {
			a.cohortBaselinesTab(p, cohort, walkingGroups, classBaselineByID, hasWalkingSection, baselineQuerySig)
			return
		}

		if len(a.classes) == 0 && len(walkingGroups) == 0 {
			smallEmptyState(p, locales.CohortNoClasses())
			return
		}

		if mode == 1 {
			a.cohortClassAssignmentMatrix(p, classSubjectTeachers)
			return
		}

		// 独立走班视图（卡片内滚动 + 统一底部信息栏）
		if st.classScope == 1 && len(walkingGroups) > 0 {
			tableSurface(p, func() {
				panelScroll(p, "cohort-tab-walking-groups", a.scrollState("cohort-tab-walking-groups"), func() {
					ui.Column().Style(style.Width(style.Fill), style.Gap(0), style.Padding(0, t.Space(3), 0, 0)).Dividers(style.Rule{Width: 1, Color: p.border}).Children(func() {
						for _, g := range walkingGroups {
							g := g
							ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Align(style.Center), style.Gap(t.Space(3)), style.Padding(t.Space(3), t.Space(4))).Children(func() {
								ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(t.Space(1))).Children(func() {
									ui.Row().Style(style.Align(style.Center), style.Gap(t.Space(2))).Children(func() {
										ui.Text(g.Name).Style(style.FontSize(bodySize(t)), style.FontWeight(600), style.SingleLine(true))
										badge(p, a.subjectName(g.Subject, g.Subject), toneAccent)
									})
									ui.Textf(locales.LabelQualifier(),
										fmt.Sprintf("%s %s", locales.GroupTeachers(), dashOr(g.Teachers)),
										fmt.Sprintf("%s %s", locales.GroupStudents(), formatInt(g.Students))).
										Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.FontFeatures("tnum"), style.SingleLine(true))
								})
								plainButton(locales.CohortWalkingManageStudents()).Key("walk-mgr-" + strconv.FormatInt(g.ID, 10)).OnClick(func() {
									a.openWalkingStudentsModal(g)
									a.bump()
								})
							})
						}
					})
				})
			})
			tableFooterBar(p, "cohort-walking-footer", func() {
				ui.Text(pluralCount(len(walkingGroups), locales.DataRecordCountOne(), locales.DataRecordCount())).
					Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.FontFeatures("tnum"), style.SingleLine(true))
			}, nil)
			return
		}

		// 行政班按物理类 / 历史类分组；内容区 ≥ 820px 且两类皆有数据时双栏并排卡片内滚动，否则自适应单栏卡片内滚动。
		var physicsClasses, historyClasses, otherClasses []store.SchoolClass
		for _, cls := range a.classes {
			switch strings.ToLower(strings.TrimSpace(cls.TrackHint)) {
			case "physics":
				physicsClasses = append(physicsClasses, cls)
			case "history":
				historyClasses = append(historyClasses, cls)
			default:
				otherClasses = append(otherClasses, cls)
			}
		}

		prevPhase := prevStagePhase(a.selectedStage())
		renderClassRow := func(cls store.SchoolClass) {
			contLabel := ""
			if cls.ContinuedFromClassID != nil {
				if name, ok := a.prevPhaseClasses[*cls.ContinuedFromClassID]; ok {
					if prevPhase != "" {
						contLabel = a.stageName(prevPhase) + " " + name
					} else {
						contLabel = name
					}
				} else {
					contLabel = locales.CohortUnknownOriginClass()
				}
			}
			row := linkRow(p, cls.Name, func() {
				ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(t.Space(1))).Children(func() {
					ui.Row().Style(style.Wrap(true), style.Align(style.Center), style.Gap(t.Space(2))).Children(func() {
						ui.Text(cls.Name).Style(style.FontSize(bodySize(t)), style.FontWeight(600), style.TextColor(p.ink), style.SingleLine(true))
						metaTags := make([]string, 0, 2)
						if strings.TrimSpace(cls.ClassType) != "" {
							metaTags = append(metaTags, cls.ClassType)
						}
						if strings.TrimSpace(cls.ElectiveHint) != "" {
							metaTags = append(metaTags, cls.ElectiveHint)
						}
						if len(metaTags) > 0 {
							ui.Text(strings.Join(metaTags, " · ")).Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.SingleLine(true))
						}
						if cls.WalkingHint {
							badge(p, locales.ClassWalkingBadge(), toneAccent)
						}
						if contLabel != "" {
							badge(p, fmt.Sprintf(locales.LabelQualifier(), locales.CohortClassContinuedFrom(), contLabel), toneAccent)
						}
					})
					subParts := []string{
						fmt.Sprintf("%s %s", locales.ClassHeadTeacher(), dashOr(cls.HeadTeacher)),
						fmt.Sprintf(locales.CohortClassStudentCount(), formatInt(cls.Students)),
					}
					if cnt := classAssignedCount[cls.ID]; cnt > 0 {
						subParts = append(subParts, fmt.Sprintf(locales.CohortClassAssignedCount(), formatInt(cnt)))
					}
					if bCls, ok := classBaselineByID[cls.ID]; ok {
						if tot, hasTot := bCls.Metrics["total"]; hasTot && (tot.ValidCount > 0 || tot.IsOverridden) {
							subParts = append(subParts, fmt.Sprintf(locales.CohortClassEntryTotalShort(), formatScore(tot.EffectiveAvg)))
						}
					}
					ui.Text(strings.Join(subParts, " · ")).
						Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.FontFeatures("tnum"), style.SingleLine(true))
				})
				ui.Icon(iconArrowRight).Style(style.Width(15), style.Height(15), style.TextColor(p.muted), style.NoShrink(true))
			})
			row.Style(style.Radius(0), style.Padding(t.Space(3), t.Space(4)))
			row.Key("cohort-cls-" + strconv.FormatInt(cls.ID, 10)).OnClick(func() {
				a.openCohortClassDrawer(cls.ID)
				a.bump()
			})
		}

		renderTrackCard := func(scrollKey, title string, items []store.SchoolClass) {
			tableSurface(p, func() {
				ui.Column().Style(style.Width(style.Fill), style.Grow(1), style.Shrink(1), style.MinHeight(0), style.Gap(0)).Children(func() {
					ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(t.Space(2)), style.Padding(t.Space(3), t.Space(4)), style.NoShrink(true)).Children(func() {
						ui.Text(title).Style(style.FontSize(bodySize(t)), style.FontWeight(600), style.TextColor(p.ink), style.SingleLine(true))
						ui.Spacer()
						ui.Text(fmt.Sprintf(locales.CohortClassCountSummary(), formatInt(len(items)))).
							Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.FontFeatures("tnum"), style.NoShrink(true))
					})
					rule()
					panelScroll(p, scrollKey, a.scrollState(scrollKey), func() {
						ui.Column().Style(style.Width(style.Fill), style.Gap(0), style.Padding(0, t.Space(3), 0, 0)).Dividers(style.Rule{Width: 1, Color: p.border}).Children(func() {
							for _, cls := range items {
								renderClassRow(cls)
							}
						})
					})
				})
			})
		}

		contentW := float32(0)
		if c := ui.Current(); c != nil {
			contentW = c.Size().Peek().Width - a.effectiveSidebarWidth(t) - pagePadding*2
		}
		useTwoCols := contentW >= 820 && len(physicsClasses) > 0 && len(historyClasses) > 0

		if useTwoCols {
			rightItems := historyClasses
			rightTitle := a.trackName("history", "历史类")
			if len(otherClasses) > 0 {
				rightItems = append(append([]store.SchoolClass(nil), historyClasses...), otherClasses...)
			}
			ui.Row().Key("cohort-classes-two-col").Style(
				style.Width(style.Fill), style.Grow(1), style.Shrink(1), style.MinHeight(0),
				style.Align(style.Stretch), style.Gap(t.Space(4)),
			).Children(func() {
				ui.Column().Style(
					style.Grow(1), style.Shrink(1), style.Basis(0), style.MinWidth(0),
					style.Height(style.Fill), style.MinHeight(0),
				).Children(func() {
					renderTrackCard("cohort-tab-classes-physics", a.trackName("physics", "物理类"), physicsClasses)
				})
				ui.Column().Style(
					style.Grow(1), style.Shrink(1), style.Basis(0), style.MinWidth(0),
					style.Height(style.Fill), style.MinHeight(0),
				).Children(func() {
					renderTrackCard("cohort-tab-classes-history", rightTitle, rightItems)
				})
			})
		} else {
			type classGroup struct {
				title string
				items []store.SchoolClass
			}
			var groups []classGroup
			if len(physicsClasses) > 0 {
				groups = append(groups, classGroup{title: a.trackName("physics", "物理类"), items: physicsClasses})
			}
			if len(historyClasses) > 0 {
				groups = append(groups, classGroup{title: a.trackName("history", "历史类"), items: historyClasses})
			}
			if len(otherClasses) > 0 {
				title := locales.CohortClassOtherTrack()
				if len(groups) == 0 {
					title = ""
				}
				groups = append(groups, classGroup{title: title, items: otherClasses})
			}
			tableSurface(p, func() {
				panelScroll(p, "cohort-tab-classes", a.scrollState("cohort-tab-classes"), func() {
					ui.Column().Style(style.Width(style.Fill), style.Gap(0), style.Padding(0, t.Space(3), 0, 0)).Children(func() {
						for gi, grp := range groups {
							if gi > 0 {
								rule()
							}
							if grp.title != "" {
								ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(t.Space(2)), style.Padding(t.Space(2), t.Space(4)), style.Background(p.canvas)).Children(func() {
									ui.Text(grp.title).Style(style.FontSize(captionSize(t)), style.FontWeight(600), style.TextColor(p.muted), style.SingleLine(true))
									ui.Spacer()
									ui.Text(fmt.Sprintf(locales.CohortClassCountSummary(), formatInt(len(grp.items)))).
										Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.FontFeatures("tnum"), style.NoShrink(true))
								})
								rule()
							}
							ui.Column().Style(style.Width(style.Fill), style.Gap(0)).Dividers(style.Rule{Width: 1, Color: p.border}).Children(func() {
								for _, cls := range grp.items {
									renderClassRow(cls)
								}
							})
						}
					})
				})
			})
		}

		tableFooterBar(p, "cohort-classes-footer", func() {
			summary := fmt.Sprintf(locales.CohortClassCountSummary(), formatInt(len(a.classes)))
			var parts []string
			if len(physicsClasses) > 0 {
				parts = append(parts, fmt.Sprintf("%s %s", a.trackName("physics", "物理类"), formatInt(len(physicsClasses))))
			}
			if len(historyClasses) > 0 {
				parts = append(parts, fmt.Sprintf("%s %s", a.trackName("history", "历史类"), formatInt(len(historyClasses))))
			}
			if len(parts) > 0 {
				summary = summary + " · " + strings.Join(parts, " · ")
			}
			ui.Text(summary).Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.FontFeatures("tnum"), style.SingleLine(true))
		}, nil)
	})
}

func (a *app) coreAssignmentSubjects() []string {
	coreOrder := []string{"chinese", "math", "english", "physics", "chemistry", "biology", "history", "geography", "politics"}
	present := map[string]bool{}
	for _, g := range a.teachingGroups {
		if g.Kind != "walking" && g.Subject != "" {
			present[g.Subject] = true
		}
	}
	out := make([]string, 0, len(coreOrder))
	for _, k := range coreOrder {
		if present[k] {
			out = append(out, k)
		}
	}
	if len(out) == 0 {
		return coreOrder[:6]
	}
	return out
}

func (a *app) cohortClassAssignmentMatrix(p uiPalette, classSubjectTeachers map[int64]map[string][]store.TeachingAssignmentRow) {
	t := p.theme
	subjKeys := a.coreAssignmentSubjects()
	selSig := ui.NewSignal[int64](0)
	columns := []ui.TableColumn{
		{Title: locales.ColumnClass(), Width: tableColWidth(t.Space(18), locales.ColumnClass(), "高一10班", 0), Fixed: true, Frozen: true},
		{Title: locales.ClassHeadTeacher(), Width: tableColWidth(t.Space(20), locales.ClassHeadTeacher(), "欧阳老师", 0)},
	}
	for _, sKey := range subjKeys {
		lbl := a.subjectName(sKey, sKey)
		columns = append(columns, ui.TableColumn{
			Title: lbl,
			Width: tableColWidth(t.Space(20), lbl, "欧阳老师", 0),
		})
	}
	tableSurface(p, func() {
		tbl := ui.Table(a.classes, func(cls store.SchoolClass) int64 { return cls.ID }, columns, func(cls store.SchoolClass, col int) {
			switch col {
			case 0:
				ui.Text(cls.Name).Style(style.FontWeight(500), style.SingleLine(true))
			case 1:
				cellText(p, dashOr(cls.HeadTeacher))
			default:
				sKey := subjKeys[col-2]
				rows := classSubjectTeachers[cls.ID][sKey]
				if len(rows) == 0 {
					ui.Text("-").Style(style.TextColor(p.muted))
					return
				}
				names := make([]string, 0, len(rows))
				seenName := make(map[string]bool, len(rows))
				for _, r := range rows {
					if seenName[r.TeacherName] {
						continue
					}
					seenName[r.TeacherName] = true
					names = append(names, r.TeacherName)
				}
				cellText(p, strings.Join(names, locales.ListSeparator()))
			}
		}).RowHeight(tableRowHeight(t)).Select(selSig).OnActivate(func(cls store.SchoolClass) {
			a.openCohortClassDrawer(cls.ID)
			a.bump()
		}).Label(locales.CohortClassViewMatrix()).Style(style.Grow(1), style.Shrink(1), style.MinHeight(0), style.Width(style.Fill), style.Height(style.Fill))
		tbl.OnChange(func() {
			if id := selSig.Peek(); id > 0 {
				a.openCohortClassDrawer(id)
				a.bump()
			}
		})
	})
	tableFooterBar(p, "cohort-assignments-footer", func() {
		ui.Text(fmt.Sprintf(locales.CohortClassCountSummary(), formatInt(len(a.classes)))).
			Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.FontFeatures("tnum"), style.SingleLine(true))
	}, nil)
}

func (a *app) openCohortClassDrawer(classID int64) {
	st := a.cohortDangerState()
	if st.classDrawerID != classID {
		a.resetScrollState("drawer-cohort-class-detail")
	}
	st.classDrawerID = classID
	st.classDrawerOpen = true
	st.classDrawerOthers = false
	if a.store != nil {
		if nodes, trend, err := a.store.QueryClassTrendChain(context.Background(), classID); err == nil {
			a.classTrendNodes = nodes
			a.classTrendResult = trend
			a.classTrendError = ""
		} else {
			a.classTrendNodes = nil
			a.classTrendResult = store.ClassTrendResult{}
			a.classTrendError = err.Error()
		}
	}
	a.bump()
}

func (a *app) cohortClassDetailDrawer(p uiPalette, cohort *store.Cohort) {
	st := a.cohortDangerState()
	if !st.classDrawerOpen || st.classDrawerID == 0 {
		return
	}
	var cls *store.SchoolClass
	for i := range a.classes {
		if a.classes[i].ID == st.classDrawerID {
			cls = &a.classes[i]
			break
		}
	}
	if cls == nil {
		st.classDrawerOpen = false
		return
	}
	t := p.theme
	editable := a.stageEditable()
	subParts := make([]string, 0, 4)
	if strings.TrimSpace(cls.ClassType) != "" {
		subParts = append(subParts, cls.ClassType)
	}
	if cls.TrackHint != "" {
		subParts = append(subParts, a.trackName(cls.TrackHint, cls.TrackHint))
	}
	if strings.TrimSpace(cls.ElectiveHint) != "" {
		subParts = append(subParts, cls.ElectiveHint)
	}
	subParts = append(subParts, fmt.Sprintf(locales.CohortClassStudentCount(), formatInt(cls.Students)))

	assignByGroup := map[int64][]store.TeachingAssignmentRow{}
	for _, row := range a.cohortAssignments {
		assignByGroup[row.TeachingGroupID] = append(assignByGroup[row.TeachingGroupID], row)
	}
	var classBaseline store.BaselineClassSummary
	hasClassBaseline := false
	if a.cohortBaselineSummaryLoaded {
		for _, bc := range a.cohortBaselineSummary.Classes {
			if bc.ClassID == cls.ID {
				classBaseline = bc
				hasClassBaseline = true
				break
			}
		}
	}

	coreOrder := []string{"chinese", "math", "english", "physics", "chemistry", "biology", "history", "geography", "politics", "japanese"}
	coreRank := map[string]int{}
	for i, k := range coreOrder {
		coreRank[k] = i + 1
	}
	coreGroupBySubj := map[string]store.DataTeachingGroup{}
	var otherGroups []store.DataTeachingGroup
	for _, g := range a.teachingGroups {
		if g.Kind == "walking" || g.AdminClassID != cls.ID {
			continue
		}
		if coreRank[g.Subject] > 0 {
			coreGroupBySubj[g.Subject] = g
		} else {
			otherGroups = append(otherGroups, g)
		}
	}

	type drawerCoreRow struct {
		Subject string
		Group   *store.DataTeachingGroup
		Metric  *store.BaselineSubjectMetric
	}
	var coreRows []drawerCoreRow
	for _, subj := range coreOrder {
		var gPtr *store.DataTeachingGroup
		if g, ok := coreGroupBySubj[subj]; ok {
			gCopy := g
			gPtr = &gCopy
		}
		var mPtr *store.BaselineSubjectMetric
		if hasClassBaseline {
			if m, ok := classBaseline.Metrics[subj]; ok && (m.ValidCount > 0 || m.IsOverridden) {
				mCopy := m
				mPtr = &mCopy
			}
		}
		if gPtr != nil || mPtr != nil {
			coreRows = append(coreRows, drawerCoreRow{
				Subject: subj,
				Group:   gPtr,
				Metric:  mPtr,
			})
		}
	}

	clsCopy := *cls

	renderSubjectRow := func(rowKey, subj string, g *store.DataTeachingGroup, m *store.BaselineSubjectMetric, showBaselineActions bool) {
		var rows []store.TeachingAssignmentRow
		if g != nil {
			rows = assignByGroup[g.ID]
		}
		ui.Column().Key(rowKey).Style(style.Width(style.Fill), style.Gap(t.Space(1)), style.Padding(t.Space(2), 0)).Children(func() {
			ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(t.Space(2))).Children(func() {
				ui.Text(a.subjectName(subj, subj)).Style(style.FontSize(bodySize(t)), style.FontWeight(500), style.Width(t.Space(14)), style.NoShrink(true), style.SingleLine(true))
				if len(rows) == 0 {
					ui.Text(locales.ReadinessMissing()).Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.Grow(1), style.Shrink(1), style.MinWidth(0))
				} else {
					ui.Row().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Wrap(true), style.Align(style.Center), style.Gap(t.Space(2))).Children(func() {
						for idx, row := range rows {
							row := row
							if idx > 0 {
								ui.Text(locales.ListSeparator()).Style(style.FontSize(captionSize(t)), style.TextColor(p.muted))
							}
							tBtn := ui.ButtonBase().Key("drw-tch-"+strconv.FormatInt(row.ID, 10)).
								Label(row.TeacherName).Style(
								style.Padding(t.Space(1), t.Space(2)),
								style.Radius(uiRadiusMD),
								style.Cursor(style.CursorPointer),
								style.Hover(style.Background(p.hover)),
								style.Pressed(style.Background(p.pressed)),
							)
							tBtn.Children(func() {
								ui.Text(row.TeacherName).Style(style.FontSize(bodySize(t)), style.FontWeight(500), style.TextColor(p.info), style.SingleLine(true))
							})
							tBtn.OnClick(func() {
								st.classDrawerOpen = false
								a.openTeacherProfileFromCohort(row.TeacherID, cohort.ID)
								a.bump()
							})
						}
					})
				}
				ui.Row().Style(style.NoShrink(true), style.Align(style.Center), style.Gap(t.Space(2))).Children(func() {
					if editable && len(rows) > 0 {
						firstRow := rows[0]
						rmBtn := textButton(locales.CohortUnassignBtn()).Key("drw-unassign-" + strconv.FormatInt(firstRow.ID, 10))
						rmBtn.OnClick(func() {
							a.endCohortAssignment(firstRow.ID)
							a.notifyMain(fmt.Sprintf(locales.TeacherUnassignedToast(), firstRow.TeacherName))
							a.bump()
						})
					}
					if editable && showBaselineActions {
						avg, ratio := 0.0, 1.0
						if m != nil {
							avg = m.EffectiveAvg
							ratio = m.EffectiveRatio
						}
						blBtn := compactTableActionButton(p, "drw-bl-edit-"+subj, locales.CohortClassBaselineEditAction())
						blBtn.OnClick(func() {
							a.openBaselineEditForClassSubject(clsCopy.Name, subj, avg, ratio)
							a.bump()
						})
					}
					if editable && g != nil {
						actLbl := locales.CohortAssignBtn()
						if len(rows) > 0 {
							actLbl = locales.CohortClassChangeHead()
						}
						groupID := g.ID
						plainButton(actLbl).Key("drw-assign-" + strconv.FormatInt(groupID, 10)).OnClick(func() {
							a.openAssignTeacherModal(groupID)
							a.bump()
						})
					}
				})
			})
			if m != nil {
				cnt := m.ValidCount
				if cnt == 0 && m.IsOverridden {
					cnt = cls.Students
				}
				ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Align(style.Center), style.Gap(t.Space(2)), style.Padding(0, 0, 0, t.Space(16))).Children(func() {
					ui.Textf(locales.CohortClassBaselineMetric(),
						formatScore(m.EffectiveAvg), formatBaselineRatio(m.EffectiveRatio), formatInt(cnt)).
						Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.FontFeatures("tnum"))
					if m.IsOverridden {
						badge(p, locales.BaselineStatusOverridden(), toneWarning)
						if editable {
							textButton(locales.CohortBaselineRevertRowBtn()).Key("drw-bl-rev-" + subj).OnClick(func() {
								a.deleteBaselineOverride(store.BaselineRow{
									ClassID:   clsCopy.ID,
									ClassName: clsCopy.Name,
									Subject:   subj,
								})
								a.bump()
							})
						}
					} else if len(m.MergedFromClasses) > 0 {
						badge(p, fmt.Sprintf(locales.BaselineStatusMergedFrom(), strings.Join(m.MergedFromClasses, locales.ListSeparator())), toneAccent)
					}
				})
			}
		})
	}

	sideDrawer(&st.classDrawerOpen, sideDrawerProps{
		Key:         "cohort-class-detail",
		Title:       cls.Name,
		Subtitle:    strings.Join(subParts, " · "),
		Width:       580,
		ScrollState: a.scrollState("drawer-cohort-class-detail"),
	}, func() {
		ui.Column().Style(style.Width(style.Fill), style.Gap(t.Space(4)), style.Padding(0, 0, t.Space(4), 0)).Children(func() {
			// 1. 班主任与入口总分概要
			ui.Column().Style(style.Width(style.Fill), style.Gap(t.Space(2))).Children(func() {
				ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(t.Space(2)), style.Padding(t.Space(3), t.Space(4)), style.Radius(uiRadiusLG), style.Background(p.fill)).Children(func() {
					ui.Text(locales.ClassHeadTeacher()).Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.NoShrink(true))
					if cls.HeadTeacherID > 0 && strings.TrimSpace(cls.HeadTeacher) != "" {
						htLink := ui.ButtonBase().Key("drw-ht-link-"+strconv.FormatInt(cls.HeadTeacherID, 10)).
							Label(cls.HeadTeacher).Style(
							style.Padding(t.Space(1), t.Space(2)),
							style.Radius(uiRadiusMD),
							style.Cursor(style.CursorPointer),
							style.Hover(style.Background(p.hover)),
							style.Pressed(style.Background(p.pressed)),
						)
						htLink.Children(func() {
							ui.Text(cls.HeadTeacher).Style(style.FontSize(bodySize(t)), style.FontWeight(600), style.TextColor(p.info), style.SingleLine(true))
						})
						htLink.OnClick(func() {
							st.classDrawerOpen = false
							a.openTeacherProfileFromCohort(clsCopy.HeadTeacherID, cohort.ID)
							a.bump()
						})
						ui.Spacer()
					} else {
						ui.Text(dashOr(cls.HeadTeacher)).Style(style.FontSize(bodySize(t)), style.FontWeight(600), style.TextColor(p.ink), style.Grow(1), style.Shrink(1), style.MinWidth(0), style.SingleLine(true))
					}
					htBtn := plainButton(locales.CohortClassChangeHead()).Key("drw-ht-change")
					htBtn.Disabled(!editable)
					htBtn.OnClick(func() {
						a.openHeadTeacherModal(clsCopy)
						a.bump()
					})
				})
				if hasClassBaseline {
					if tot, ok := classBaseline.Metrics["total"]; ok && (tot.ValidCount > 0 || tot.IsOverridden) {
						cnt := tot.ValidCount
						if cnt == 0 {
							cnt = cls.Students
						}
						ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Align(style.Center), style.Gap(t.Space(2)), style.Padding(t.Space(2), t.Space(4)), style.Radius(uiRadiusLG), style.Background(p.fill)).Children(func() {
							ui.Textf(locales.CohortClassEntryTotalSummary(),
								formatScore(tot.EffectiveAvg), formatBaselineRatio(tot.EffectiveRatio), formatInt(cnt)).
								Style(style.FontSize(captionSize(t)), style.FontWeight(500), style.TextColor(p.inkSecondary), style.FontFeatures("tnum"))
							if tot.IsOverridden {
								badge(p, locales.BaselineStatusOverridden(), toneWarning)
							}
						})
					}
				}
			})

			// 2. 任课与入口基数
			ui.Column().Style(style.Width(style.Fill), style.Gap(t.Space(1))).Children(func() {
				sectionHeading(p, locales.CohortClassTeachersAndBaselines(), len(coreRows))
				rule()
				if len(coreRows) == 0 && len(otherGroups) == 0 {
					smallEmptyState(p, locales.GroupsEmpty())
				} else {
					for idx, cr := range coreRows {
						if idx > 0 {
							rule()
						}
						renderSubjectRow("cls-drw-core-"+cr.Subject, cr.Subject, cr.Group, cr.Metric, true)
					}
					if len(otherGroups) > 0 {
						rule()
						collapsibleSection(p, "cls-drawer-other-subjects", &st.classDrawerOthers,
							fmt.Sprintf("%s (%s)", locales.CohortClassOtherSubjects(), formatInt(len(otherGroups))), func() {
								ui.Column().Style(style.Width(style.Fill), style.Gap(0)).Children(func() {
									for idx, g := range otherGroups {
										g := g
										if idx > 0 {
											rule()
										}
										renderSubjectRow("cls-drw-grp-"+strconv.FormatInt(g.ID, 10), g.Subject, &g, nil, false)
									}
								})
							})
					}
				}
			})

			// 2.5 学科教材版本配置（用于同科多版本分数线按班级区分）
			ui.Column().Style(style.Width(style.Fill), style.Gap(t.Space(2))).Children(func() {
				sectionHeading(p, locales.CohortClassVariantsTitle(), len(clsCopy.SubjectVariants))
				rule()
				if len(clsCopy.SubjectVariants) == 0 {
					ui.Text(locales.CohortClassVariantsEmpty()).Style(style.FontSize(captionSize(t)), style.TextColor(p.muted))
				} else {
					var varKeys []string
					for sk := range clsCopy.SubjectVariants {
						varKeys = append(varKeys, sk)
					}
					sort.Strings(varKeys)
					ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Align(style.Center), style.Gap(t.Space(2))).Children(func() {
						for _, sk := range varKeys {
							sk := sk
							vName := clsCopy.SubjectVariants[sk]
							badge(p, a.subjectName(sk, sk)+" · "+vName, toneAccent)
							if editable {
								textButton(locales.CohortClassVariantClear()).Key("drw-var-clr-" + sk).OnClick(func() {
									a.saveClassSubjectVariant(clsCopy, sk, "")
									a.bump()
								})
							}
						}
					})
				}
				if editable {
					varSubjLabels := make([]string, 0, len(coreOrder))
					for _, sk := range coreOrder {
						varSubjLabels = append(varSubjLabels, a.subjectName(sk, sk))
					}
					if a.classVariantSubject == "" {
						a.classVariantSubject = "geography"
					}
					chosenSubj := a.subjectName(a.classVariantSubject, a.classVariantSubject)
					nextSubj := chosenSubj
					ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Align(style.Center), style.Gap(t.Space(2))).Children(func() {
						selectField("drw-var-subj", &nextSubj, varSubjLabels, locales.ImportFieldSubject(), func() {
							for idx, lbl := range varSubjLabels {
								if lbl == nextSubj {
									a.classVariantSubject = coreOrder[idx]
									a.classVariantValue = clsCopy.SubjectVariants[a.classVariantSubject]
									a.bump()
									break
								}
							}
						}).Style(style.Width(t.Space(28)))
						ui.Box().Style(style.Grow(1), style.MinWidth(120)).Children(func() {
							textField(&a.classVariantValue, locales.CohortClassVariantsTitle(), locales.CohortClassVariantPlaceholder(), a.bump)
						})
						plainButton(locales.CohortClassVariantSave()).OnClick(func() {
							a.saveClassSubjectVariant(clsCopy, a.classVariantSubject, strings.TrimSpace(a.classVariantValue))
							a.bump()
						})
					})
				}
			})

			// 3. 历史走势
			ui.Column().Style(style.Width(style.Fill), style.Gap(t.Space(2))).Children(func() {
				sectionHeading(p, locales.CohortClassTrendBtn(), len(a.classTrendResult.Points))
				rule()
				if len(a.classTrendNodes) > 1 {
					ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Align(style.Center), style.Gap(t.Space(2))).Children(func() {
						for i, n := range a.classTrendNodes {
							if i > 0 {
								ui.Icon(iconArrowRight).Style(style.Width(12), style.Height(12), style.TextColor(p.muted), style.NoShrink(true))
							}
							badge(p, a.stageName(n.Phase)+" "+n.Name, toneNeutral)
						}
					})
				}
				if len(a.classTrendResult.Points) == 0 {
					smallEmptyState(p, locales.CohortClassTrendNoData())
				} else {
					for idx, pt := range a.classTrendResult.Points {
						if idx > 0 {
							rule()
						}
						ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(t.Space(2)), style.Padding(t.Space(2), 0)).Children(func() {
							ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(t.Space(1))).Children(func() {
								ui.Text(pt.ExamName).Style(style.FontSize(bodySize(t)), style.FontWeight(500), style.SingleLine(true))
								ui.Text(pt.ExamDate).Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.FontFeatures("tnum"))
							})
							ui.Textf("%s %s", locales.AnalysisCompletionScore(), formatScore(pt.CompletionScore)).
								Style(style.FontSize(bodySize(t)), style.FontWeight(600), style.FontFeatures("tnum"), style.NoShrink(true))
						})
					}
				}
			})
		})
	}, func() {
		ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(t.Space(2))).Children(func() {
			delBtn := dangerButton(locales.CohortClassDeleteBtn()).Key("drw-cls-delete")
			delBtn.Disabled(!editable || cls.Students > 0)
			if cls.Students > 0 {
				delBtn.Tooltip(locales.CohortDeleteClassDisabledHint())
			}
			delBtn.OnClick(func() {
				st.classDrawerOpen = false
				st.deleteClass = clsCopy
				st.deleteClassOpen = true
				a.bump()
			})
			ui.Spacer()
			plainButton(locales.Close()).OnClick(func() {
				st.classDrawerOpen = false
				a.bump()
			})
		})
	}, a.bump)
}

func prevStagePhase(stage *store.CohortStage) string {
	if stage == nil {
		return ""
	}
	switch stage.GradeLevel {
	case store.PhaseG2:
		return store.PhaseG1
	case store.PhaseG3:
		return store.PhaseG2
	default:
		return ""
	}
}

func (a *app) cohortStudentsTab(p uiPalette, cohort *store.Cohort) {
	t := p.theme
	editable := a.stageEditable()
	filterRev := ui.NewSignal[uint64](0)
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Gap(t.Space(3))).Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.MinHeight(controlHeight(t)), style.Wrap(true), style.Align(style.Center), style.Gap(t.Space(2))).Children(func() {
			ui.Column().Style(style.MinWidth(164), style.MaxWidth(240), style.Grow(1), style.Gap(0)).Children(func() {
				searchField(&a.dataQuery, locales.DataSearchStudents(), locales.SearchStudentsPlaceholder(), func() {
					a.studentPage = 0
					a.selectedStudentID = 0
					a.studentDetailOpen = false
					a.reloadStudents(context.Background())
					filterRev.Update(func(n uint64) uint64 { return n + 1 })
				})
			})
			labels, ids := a.classFilterLabels()
			chosenClass := labels[0]
			for index, id := range ids {
				if id == a.dataClassFilter {
					chosenClass = labels[index]
					break
				}
			}
			nextClass := chosenClass
			selectField("students-class", &nextClass, labels, locales.DataFilterClass(), func() {
				for index, label := range labels {
					if label == nextClass {
						a.dataClassFilter = ids[index]
						break
					}
				}
				a.studentPage = 0
				a.selectedStudentID = 0
				a.reloadStudents(context.Background())
				a.bump()
			}).Style(style.Width(t.Space(32)))
			trackLabels := a.trackLabels()
			chosenTrack := trackLabels[0]
			for index, track := range a.tracks {
				if track.Key == a.dataTrackFilter {
					chosenTrack = trackLabels[index+1]
					break
				}
			}
			nextTrack := chosenTrack
			selectField("students-track", &nextTrack, trackLabels, locales.DataFilterTrack(), func() {
				a.dataTrackFilter = ""
				for index, track := range a.tracks {
					if trackLabels[index+1] == nextTrack {
						a.dataTrackFilter = track.Key
						break
					}
				}
				a.studentPage = 0
				a.selectedStudentID = 0
				a.reloadStudents(context.Background())
				a.bump()
			}).Style(style.Width(t.Space(32)))
			statusLabels := a.statusLabels()
			statusCodes := []string{"", "active", "transferred", "suspended", "borrowed", "left_school"}
			chosenStatus := statusLabels[0]
			for index, code := range statusCodes {
				if code == a.dataStatusFilter {
					chosenStatus = statusLabels[index]
					break
				}
			}
			nextStatus := chosenStatus
			selectField("students-status", &nextStatus, statusLabels, locales.DataFilterStatus(), func() {
				for index, label := range statusLabels {
					if label == nextStatus {
						a.dataStatusFilter = statusCodes[index]
						break
					}
				}
				a.studentPage = 0
				a.selectedStudentID = 0
				a.reloadStudents(context.Background())
				a.bump()
			}).Style(style.Width(t.Space(32)))
			ui.Spacer()
			impBtn := plainButton(locales.ImportStudents())
			impBtn.Disabled(a.dataBusy || !editable)
			impBtn.OnClick(func() {
				a.openDataImport(importer.KindStudents, 0, cohort.ID)
				a.bump()
			})
			addBtn := labelledButton(locales.CohortNewStudent(), iconPlus, len(a.students) > 0)
			addBtn.Disabled(!editable)
			addBtn.OnClick(func() {
				a.newStudentOpen = true
				a.newStudentNo = ""
				a.newStudentName = ""
				a.newStudentClassChoice = ""
				a.newStudentTrackChoice = ""
				a.newStudentEntryTotal = 0
				a.newStudentError = ""
				a.cohortDangerState().newStudentEntryText = ""
				a.bump()
			})
		})
		a.cohortStudentsRosterSubTab(p, cohort, filterRev)
	})
}

func cohortStudentColumns(t ui.Theme, hasStudentNo bool) []ui.TableColumn {
	cols := make([]ui.TableColumn, 0, 7)
	if hasStudentNo {
		cols = append(cols, ui.TableColumn{
			Title:  locales.ColumnStudentNo(),
			Width:  tableColWidth(t.Space(22), locales.ColumnStudentNo(), "20260001", 0),
			Frozen: true,
		})
	}
	cols = append(cols,
		ui.TableColumn{Title: locales.ColumnName(), Width: tableColWidth(t.Space(24), locales.ColumnName(), "欧阳同学", 0), Frozen: true},
		ui.TableColumn{Title: locales.ColumnClass(), Width: tableColWidth(t.Space(22), locales.ColumnClass(), "高三(12)班", 0)},
		ui.TableColumn{Title: locales.ImportFieldElective(), Width: tableColWidth(t.Space(24), locales.ImportFieldElective(), "物化生", 0)},
		ui.TableColumn{Title: locales.StudentColLangStatus(), Width: tableColWidth(t.Space(28), locales.StudentColLangStatus(), "英语 · 已退学", 0)},
		ui.TableColumn{Title: locales.StudentProfileEntryTotal(), Width: tableColWidth(t.Space(22), locales.StudentProfileEntryTotal(), "750.0", 0), Align: style.End},
		ui.TableColumn{Title: locales.StudentColNote(), Width: 0},
	)
	return cols
}

func (a *app) cohortStudentsRosterSubTab(p uiPalette, cohort *store.Cohort, filterRev *ui.Signal[uint64]) {
	t := p.theme
	editable := a.stageEditable()
	ui.Dynamic(func() {
		filterRev.Get()
		if len(a.students) == 0 {
			hasFilter := strings.TrimSpace(a.dataQuery) != "" || a.dataClassFilter != 0 ||
				a.dataTrackFilter != "" || a.dataStatusFilter != ""
			if hasFilter {
				emptyState(p, iconStudents, locales.FilterEmptyTitle(), locales.FilterEmptyHint(), func() {
					plainButton(locales.ClearFilters()).OnClick(func() {
						a.dataQuery = ""
						a.dataClassFilter = 0
						a.dataTrackFilter = ""
						a.dataStatusFilter = ""
						a.studentPage = 0
						a.reloadStudents(context.Background())
						a.bump()
					})
				})
				return
			}
			emptyState(p, iconStudents, locales.StudentsEmpty(), locales.StudentsEmptyHint(), func() {
				btn := labelledButton(locales.ImportStudents(), iconImports, true)
				btn.Disabled(a.dataBusy || !editable)
				btn.OnClick(func() {
					a.openDataImport(importer.KindStudents, 0, cohort.ID)
					a.bump()
				})
			})
			return
		}
		hasStudentNo := false
		for _, st := range a.students {
			if s := strings.TrimSpace(st.StudentNo); s != "" && s != "-" {
				hasStudentNo = true
				break
			}
		}
		selSig := ui.NewSignal(a.selectedStudentID)
		tableSurface(p, func() {
			table := ui.Table(a.students, func(student store.DataStudent) int64 { return student.ID }, cohortStudentColumns(t, hasStudentNo), func(student store.DataStudent, col int) {
				logicalCol := col
				if !hasStudentNo {
					logicalCol = col + 1
				}
				switch logicalCol {
				case 0:
					cellText(p, student.StudentNo).Style(style.FontFeatures("tnum"))
				case 1:
					cellText(p, student.Name)
				case 2:
					cellText(p, student.ClassName)
				case 3:
					electiveText := strings.TrimSpace(student.Elective)
					if electiveText == "" {
						electiveText = a.trackName(student.Track, student.Track)
					}
					cellText(p, electiveText)
				case 4:
					lang := a.studentForeignLangName(student.ForeignLang)
					stName := a.statusName(student.Status)
					cellText(p, fmt.Sprintf(locales.LabelQualifier(), lang, stName))
				case 5:
					if student.TotalScore == nil {
						ui.Text("-").Style(style.TextColor(p.muted), style.Padding(0, t.Space(2), 0, 0))
					} else {
						ui.Text(formatScore(*student.TotalScore)).Style(style.FontFeatures("tnum"), style.Padding(0, t.Space(2), 0, 0))
					}
				case 6:
					noEntry := student.TotalScore == nil && len(student.EntryScores) == 0
					noteText := strings.TrimSpace(student.Note)
					switch {
					case noEntry && noteText != "":
						ui.Row().Style(style.Align(style.Center), style.Gap(t.Space(2)), style.Padding(0, 0, 0, t.Space(2))).Children(func() {
							badge(p, locales.StudentNoEntryScoreBadge(), toneWarning)
							cellText(p, noteText)
						})
					case noEntry:
						ui.Row().Style(style.Align(style.Center), style.Padding(0, 0, 0, t.Space(2))).Children(func() {
							badge(p, locales.StudentNoEntryScoreBadge(), toneWarning)
						})
					default:
						mutedCellText(p, noteText).Style(style.Padding(0, 0, 0, t.Space(2)))
					}
				}
			}).RowHeight(tableRowHeight(t)).Select(selSig).OnActivate(func(student store.DataStudent) {
				a.openStudentProfile(student.ID)
				a.bump()
			}).Label(locales.NavStudents()).Style(style.Grow(1), style.Shrink(1), style.MinHeight(0), style.Width(style.Fill), style.Height(style.Fill))
			table.OnChange(func() {
				if id := selSig.Peek(); id > 0 {
					a.openStudentProfile(id)
					a.bump()
				}
			})
		})
		tableFooterBar(p, "cohort-students-footer", func() {
			ui.Text(pluralCount(a.studentsTotal, locales.DataStudentCountOne(), locales.DataStudentCount())).
				Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.FontFeatures("tnum"), style.SingleLine(true))
		}, nil)
	})
}

func compactTableActionButton(p uiPalette, key, label string) ui.Element {
	t := p.theme
	return ui.ButtonBase().Key(key).Label(label).Tooltip(label).DimDisabled(false).Style(
		style.Height(t.Space(7)),
		style.Padding(0, t.Space(3)),
		style.Radius(uiRadiusFull),
		style.Align(style.Center),
		style.Justify(style.Center),
		style.Cursor(style.CursorPointer),
		style.TextColor(p.ink),
		style.Background(p.fill),
		style.BorderWidth(1),
		style.BorderColor(p.border),
		style.Hover(style.Background(p.hover), style.BorderColor(p.border)),
		style.Pressed(style.Background(p.pressed), style.BorderColor(p.borderStrong)),
		style.Disabled(
			style.Background(p.fill),
			style.BorderWidth(1),
			style.BorderColor(style.Transparent),
			style.TextColor(p.muted),
			style.Cursor(style.CursorNotAllowed),
		),
	).Children(func() {
		ui.Text(label).Style(style.FontSize(captionSize(t)), style.FontWeight(500), style.SingleLine(true))
	})
}

func (a *app) cohortBaselinesTab(p uiPalette, cohort *store.Cohort, walkingGroups []store.DataTeachingGroup, classBaselineByID map[int64]store.BaselineClassSummary, hasWalkingSection bool, querySig *ui.Signal[string]) {
	t := p.theme
	editable := a.stageEditable()
	if hasWalkingSection && a.cohortBaselineScope == 1 {
		a.cohortBaselineWalkingView(p, cohort, walkingGroups, classBaselineByID)
		return
	}
	ui.Column().Key("cohort-tab-baselines").Style(style.Width(style.Fill), style.Grow(1), style.Shrink(1), style.MinHeight(0), style.Gap(spaceSM(t))).Children(func() {
		// 班级 × 学科入口基数横向对照矩阵（不再把 total 当成学科混入，点击班级行打开班级详情抽屉）
		allClasses := a.cohortBaselineSummary.Classes
		hasAnyMetric := false
		for _, bc := range allClasses {
			for subj, m := range bc.Metrics {
				if subj != "total" && (m.ValidCount > 0 || m.IsOverridden) {
					hasAnyMetric = true
					break
				}
			}
			if hasAnyMetric {
				break
			}
		}
		if !hasAnyMetric && len(a.baselines) == 0 {
			emptyState(p, iconBaseline, locales.BaselineEmpty(), locales.BaselineEmptyHint(), func() {
				ui.Row().Style(style.Wrap(true), style.Justify(style.Center), style.Gap(t.Space(2))).Children(func() {
					btn := labelledButton(locales.ImportStudents(), iconImports, true)
					btn.Disabled(a.dataBusy || !editable)
					btn.OnClick(func() {
						a.openDataImport(importer.KindStudents, 0, cohort.ID)
						a.bump()
					})
					ovBtn := plainButton(locales.ImportBaselinesOverrideBtn())
					ovBtn.Disabled(a.dataBusy || !editable)
					ovBtn.OnClick(func() {
						a.openDataImport(importer.KindBaselines, 0, cohort.ID)
						a.bump()
					})
				})
			})
			return
		}

		filterBaselines := func(q string) []store.BaselineClassSummary {
			queryLower := strings.ToLower(strings.TrimSpace(q))
			out := make([]store.BaselineClassSummary, 0, len(allClasses))
			for _, bc := range allClasses {
				if a.baselineClassFilter != 0 && bc.ClassID != a.baselineClassFilter {
					continue
				}
				if queryLower != "" &&
					!strings.Contains(strings.ToLower(bc.ClassName), queryLower) &&
					!strings.Contains(strings.ToLower(bc.ElectiveHint), queryLower) &&
					!strings.Contains(strings.ToLower(bc.ClassType), queryLower) {
					continue
				}
				out = append(out, bc)
			}
			return out
		}

		ui.Column().Style(style.Width(style.Fill), style.Grow(1), style.Shrink(1), style.MinHeight(t.Space(44))).Children(func() {
			ui.Dynamic(func() {
				filteredClasses := filterBaselines(querySig.Get())
				if len(filteredClasses) == 0 {
					emptyState(p, iconBaseline, locales.FilterEmptyTitle(), locales.FilterEmptyHint(), func() {
						plainButton(locales.ClearFilters()).OnClick(func() {
							a.baselineQuery = ""
							a.baselineClassFilter = 0
							a.bump()
						})
					})
					return
				}

				// 按考科标准顺序收集出现过的单科列（显式排除 total）。
				coreOrder := []string{"chinese", "math", "english", "physics", "chemistry", "biology", "history", "geography", "politics", "japanese"}
				presentSubjs := map[string]bool{}
				hasTotalCol := false
				for _, bc := range filteredClasses {
					for subj, m := range bc.Metrics {
						if m.ValidCount == 0 && !m.IsOverridden {
							continue
						}
						if subj == "total" {
							hasTotalCol = true
							continue
						}
						presentSubjs[subj] = true
					}
				}
				subjCols := make([]string, 0, len(presentSubjs))
				usedSubj := map[string]bool{}
				for _, k := range coreOrder {
					if presentSubjs[k] {
						subjCols = append(subjCols, k)
						usedSubj[k] = true
					}
				}
				extraSubjs := make([]string, 0)
				for k := range presentSubjs {
					if !usedSubj[k] {
						extraSubjs = append(extraSubjs, k)
					}
				}
				sortSubjectCodes(extraSubjs)
				subjCols = append(subjCols, extraSubjs...)

				columns := []ui.TableColumn{
					{Title: locales.ColumnClass(), Width: tableColWidth(t.Space(14), locales.ColumnClass(), "高三12班", t.Space(2)), Fixed: true, Frozen: true},
					{Title: locales.BaselineCount(), Width: tableColWidth(t.Space(12), locales.BaselineCount(), "100", t.Space(2)), Align: style.End},
				}
				if hasTotalCol {
					columns = append(columns, ui.TableColumn{
						Title: locales.CohortClassEntryTotalLabel(),
						Width: tableColWidth(t.Space(32), locales.CohortClassEntryTotalLabel(), "753.9 (1.13)", t.Space(6)),
						Align: style.End,
					})
				}
				for _, sKey := range subjCols {
					lbl := a.subjectName(sKey, sKey)
					columns = append(columns, ui.TableColumn{
						Title: lbl,
						Width: tableColWidth(t.Space(28), lbl, "106.7 (1.18)", t.Space(6)),
						Align: style.End,
					})
				}
				columns = append(columns, ui.TableColumn{
					Title: locales.BaselineSourceStatus(),
					Width: tableColWidth(t.Space(28), locales.BaselineSourceStatus(), "含 544、545 走班", t.Space(2)),
				})

				selSig := ui.NewSignal[int64](0)
				subjColStart := 2
				if hasTotalCol {
					subjColStart = 3
				}
				statusColIdx := subjColStart + len(subjCols)
				tableSurface(p, func() {
					tbl := ui.Table(filteredClasses, func(bc store.BaselineClassSummary) int64 { return bc.ClassID }, columns, func(bc store.BaselineClassSummary, col int) {
						switch {
						case col == 0:
							ui.Text(bc.ClassName).Style(style.FontWeight(500), style.SingleLine(true))
						case col == 1:
							cnt := bc.ValidTotalCount
							if cnt == 0 {
								cnt = bc.StudentCount
							}
							ui.Text(formatInt(cnt)).Style(style.FontFeatures("tnum"))
						case hasTotalCol && col == 2:
							if m, ok := bc.Metrics["total"]; ok && (m.ValidCount > 0 || m.IsOverridden) {
								txt := fmt.Sprintf("%s (%.2f)", formatScore(m.EffectiveAvg), m.EffectiveRatio)
								if m.IsOverridden {
									ui.Text(txt).Style(style.FontFeatures("tnum"), style.FontWeight(500), style.SingleLine(true), style.TextColor(p.warning))
								} else {
									ui.Text(txt).Style(style.FontFeatures("tnum"), style.FontWeight(500), style.SingleLine(true))
								}
							} else {
								ui.Text("-").Style(style.TextColor(p.muted))
							}
						case col == statusColIdx:
							hasOv := false
							mergedSeen := map[string]bool{}
							var mergedList []string
							for subj, m := range bc.Metrics {
								if subj == "total" {
									continue
								}
								if m.IsOverridden {
									hasOv = true
								}
								for _, mc := range m.MergedFromClasses {
									if !mergedSeen[mc] {
										mergedSeen[mc] = true
										mergedList = append(mergedList, mc)
									}
								}
							}
							sort.Strings(mergedList)
							ui.Row().Style(style.Align(style.Center), style.Gap(t.Space(2))).Children(func() {
								if hasOv {
									badge(p, locales.BaselineStatusOverridden(), toneWarning)
								}
								if len(mergedList) > 0 {
									badge(p, fmt.Sprintf(locales.BaselineStatusMergedFrom(), strings.Join(mergedList, locales.ListSeparator())), toneAccent)
								}
								if !hasOv && len(mergedList) == 0 {
									badge(p, locales.BaselineStatusAuto(), toneSuccess)
								}
							})
						default:
							sKey := subjCols[col-subjColStart]
							m, ok := bc.Metrics[sKey]
							if !ok || (m.ValidCount == 0 && !m.IsOverridden) {
								ui.Text("-").Style(style.TextColor(p.muted))
								return
							}
							txt := fmt.Sprintf("%s (%.2f)", formatScore(m.EffectiveAvg), m.EffectiveRatio)
							switch {
							case m.IsOverridden:
								ui.Text(txt).Style(style.FontFeatures("tnum"), style.SingleLine(true), style.TextColor(p.warning), style.FontWeight(500))
							case len(m.MergedFromClasses) > 0:
								ui.Text(txt).Style(style.FontFeatures("tnum"), style.SingleLine(true), style.TextColor(p.info), style.FontWeight(500))
							default:
								ui.Text(txt).Style(style.FontFeatures("tnum"), style.SingleLine(true))
							}
						}
					}).RowHeight(tableRowHeight(t)).Select(selSig).OnActivate(func(bc store.BaselineClassSummary) {
						a.openCohortClassDrawer(bc.ClassID)
						a.bump()
					}).Label(locales.NavBaseline()).Style(style.Grow(1), style.Shrink(1), style.MinHeight(0), style.Width(style.Fill), style.Height(style.Fill))
					tbl.OnChange(func() {
						if id := selSig.Peek(); id > 0 {
							a.openCohortClassDrawer(id)
							a.bump()
						}
					})
				})
			})
		})

		tableFooterBar(p, "cohort-baselines-footer", func() {
			if sum := a.cohortBaselineSummary; a.cohortBaselineSummaryLoaded && sum.ValidStudents > 0 {
				srcText := fmt.Sprintf(locales.CohortBaselineAutoSourceCaption(), formatInt(sum.ValidStudents))
				subjSet := map[string]bool{}
				for _, bc := range allClasses {
					for subj, m := range bc.Metrics {
						if subj != "total" && (m.ValidCount > 0 || m.IsOverridden) {
							subjSet[subj] = true
						}
					}
				}
				if len(subjSet) > 6 {
					srcText += " · " + locales.BaselineScrollHint()
				}
				ui.Text(srcText).
					Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.FontFeatures("tnum"), style.SingleLine(true))
			}
		}, func() {
			ui.Text(func() string {
				return pluralCount(len(filterBaselines(querySig.Get())), locales.DataRecordCountOne(), locales.DataRecordCount())
			}).Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.FontFeatures("tnum"), style.NoShrink(true))
		})
	})
}

// cohortBaselineWalkingView 在「基数总览」的「独立走班」分段中可滚动展示自动识别的独立走班教学班及其独立入口基数，
// 并将旧口径历史合并基数收至次要区块，避免诱导用户将独立走班并入其他行政班。
func (a *app) cohortBaselineWalkingView(p uiPalette, cohort *store.Cohort, walkingGroups []store.DataTeachingGroup, classBaselineByID map[int64]store.BaselineClassSummary) {
	t := p.theme
	editable := a.stageEditable()
	sum := a.cohortBaselineSummary

	mergedMap := map[string]string{}
	for _, m := range sum.ActiveMerges {
		mergedMap[fmt.Sprintf("%d:%s", m.MemberClassID, m.Subject)] = m.LeadClassName
	}

	classRankByID := make(map[int64]int, len(a.classes))
	for idx, cls := range a.classes {
		classRankByID[cls.ID] = idx
	}
	subjOrder := map[string]int{
		"chinese": 1, "math": 2, "english": 3, "physics": 4, "chemistry": 5,
		"biology": 6, "history": 7, "geography": 8, "politics": 9, "japanese": 10,
	}
	sortedGroups := append([]store.DataTeachingGroup(nil), walkingGroups...)
	sort.SliceStable(sortedGroups, func(i, j int) bool {
		ri, oki := classRankByID[sortedGroups[i].AdminClassID]
		rj, okj := classRankByID[sortedGroups[j].AdminClassID]
		if oki && okj && ri != rj {
			return ri < rj
		}
		if oki != okj {
			return oki
		}
		si, sj := subjOrder[sortedGroups[i].Subject], subjOrder[sortedGroups[j].Subject]
		if si != sj {
			if si == 0 {
				return false
			}
			if sj == 0 {
				return true
			}
			return si < sj
		}
		return sortedGroups[i].Name < sortedGroups[j].Name
	})

	pageScroll(p, "cohort-tab-baselines-walking", a.scrollState("cohort-tab-baselines-walking"), func() {
		ui.Column().Style(style.Width(style.Fill), style.Gap(spaceMD(t)), style.Padding(0, 0, spaceSM(t), 0)).Children(func() {
			if len(sortedGroups) > 0 || len(sum.WalkingBuckets) > 0 {
				count := len(sortedGroups)
				if count == 0 {
					count = len(sum.WalkingBuckets)
				}
				panel(p).Key("cohort-walk-panel").Style(style.Width(style.Fill), style.Padding(spaceLG(t)), style.Gap(spaceMD(t))).Children(func() {
					ui.Column().Style(style.Width(style.Fill), style.Gap(spaceXS(t))).Children(func() {
						sectionHeading(p, locales.CohortBaselineWalkingAutoTitle(), count)
						ui.Text(locales.CohortBaselineWalkingAutoDesc()).Style(
							style.FontSize(captionSize(t)),
							style.TextColor(p.muted),
							style.Pretty(true),
						)
					})
					if len(sortedGroups) > 0 {
						ui.Column().Style(style.Width(style.Fill), style.Gap(0)).Dividers(style.Rule{Width: 1, Color: p.border}).Children(func() {
							for _, g := range sortedGroups {
								g := g
								mergedTo := mergedMap[fmt.Sprintf("%d:%s", g.AdminClassID, g.Subject)]
								metaParts := []string{
									fmt.Sprintf("%s %s", locales.GroupTeachers(), dashOr(g.Teachers)),
								}
								hasMetric := false
								if bCls, ok := classBaselineByID[g.AdminClassID]; ok {
									if m, hasM := bCls.Metrics[g.Subject]; hasM && (m.ValidCount > 0 || m.IsOverridden) {
										hasMetric = true
										if g.Students != m.ValidCount {
											metaParts = append(metaParts, fmt.Sprintf(locales.CohortClassStudentCount(), formatInt(g.Students)))
											metaParts = append(metaParts, fmt.Sprintf(locales.CohortClassBaselineValidMetric(),
												formatScore(m.EffectiveAvg), formatBaselineRatio(m.EffectiveRatio), formatInt(m.ValidCount)))
										} else {
											metaParts = append(metaParts, fmt.Sprintf(locales.CohortClassBaselineMetric(),
												formatScore(m.EffectiveAvg), formatBaselineRatio(m.EffectiveRatio), formatInt(m.ValidCount)))
										}
									}
								}
								if !hasMetric {
									metaParts = append(metaParts, fmt.Sprintf(locales.CohortClassStudentCount(), formatInt(g.Students)))
								}
								ui.Row().Key("walk-bl-row-"+strconv.FormatInt(g.ID, 10)).Style(
									style.Width(style.Fill),
									style.Wrap(true),
									style.Align(style.Center),
									style.Gap(spaceSM(t)),
									style.Padding(spaceMD(t), 0),
								).Children(func() {
									badge(p, a.subjectName(g.Subject, g.Subject), toneAccent)
									ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(spaceXS(t))).Children(func() {
										ui.Text(g.Name).Style(style.FontSize(bodySize(t)), style.FontWeight(600), style.TextColor(p.ink), style.SingleLine(true))
										ui.Text(strings.Join(metaParts, " · ")).Style(
											style.FontSize(captionSize(t)),
											style.TextColor(p.muted),
											style.FontFeatures("tnum"),
											style.SingleLine(true),
										)
									})
									if mergedTo != "" {
										badge(p, fmt.Sprintf(locales.CohortWalkingMatchedBadge(), mergedTo), toneAccent)
									} else {
										badge(p, locales.CohortBaselineWalkingStandaloneBadge(), toneSuccess)
									}
									plainButton(locales.CohortWalkingManageStudents()).Key("walk-bl-mgr-" + strconv.FormatInt(g.ID, 10)).OnClick(func() {
										a.openWalkingStudentsModal(g)
										a.bump()
									})
								})
							}
						})
					} else {
						ui.Column().Style(style.Width(style.Fill), style.Gap(0)).Dividers(style.Rule{Width: 1, Color: p.border}).Children(func() {
							for idx, b := range sum.WalkingBuckets {
								lbl := fmt.Sprintf(locales.CohortBaselineWalkingBucketItem(),
									b.ClassName, b.StudentElective, formatInt(b.TotalCount), b.MainElective)
								ui.Row().Key("walk-bucket-"+strconv.Itoa(idx)).Style(
									style.Width(style.Fill),
									style.Wrap(true),
									style.Align(style.Center),
									style.Gap(spaceSM(t)),
									style.Padding(spaceSM(t), 0),
								).Children(func() {
									ui.Text(lbl).Style(style.FontSize(bodySize(t)), style.TextColor(p.ink), style.Grow(1), style.Shrink(1), style.MinWidth(0))
									badge(p, locales.CohortBaselineWalkingStandaloneBadge(), toneSuccess)
								})
							}
						})
					}
				})
			}

			panel(p).Key("cohort-walk-legacy-merges").Style(style.Width(style.Fill), style.Padding(spaceLG(t)), style.Gap(spaceMD(t))).Children(func() {
				ui.Row().Style(style.Width(style.Fill), style.MinHeight(controlHeight(t)), style.Wrap(true), style.Align(style.Center), style.Gap(spaceSM(t))).Children(func() {
					ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(spaceXS(t))).Children(func() {
						sectionHeading(p, locales.CohortBaselineWalkingLegacyMergeTitle(), len(sum.ActiveMerges))
						ui.Text(locales.CohortBaselineWalkingLegacyMergeHint()).Style(
							style.FontSize(captionSize(t)),
							style.TextColor(p.muted),
							style.Pretty(true),
						)
					})
					addMergeBtn := labelledButton(locales.CohortWalkingMergeAddBtn(), iconPlus, false).Key("walk-merge-add")
					addMergeBtn.Disabled(!editable || len(a.classes) < 2)
					addMergeBtn.OnClick(func() {
						a.openWalkingMergeModal()
						a.bump()
					})
				})
				if len(sum.ActiveMerges) > 0 {
					ui.Column().Style(style.Width(style.Fill), style.Gap(0)).Dividers(style.Rule{Width: 1, Color: p.border}).Children(func() {
						for _, m := range sum.ActiveMerges {
							m := m
							ui.Row().Key("walk-merge-row-"+strconv.FormatInt(m.ID, 10)).Style(
								style.Width(style.Fill),
								style.Wrap(true),
								style.Align(style.Center),
								style.Gap(spaceSM(t)),
								style.Padding(spaceSM(t), 0),
							).Children(func() {
								badge(p, a.subjectName(m.Subject, m.Subject), toneAccent)
								ui.Textf(locales.CohortWalkingMergeRuleLabel(), m.MemberClassName, m.LeadClassName).
									Style(style.FontSize(bodySize(t)), style.FontWeight(500), style.TextColor(p.ink))
								if strings.TrimSpace(m.Note) != "" {
									ui.Text(m.Note).Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Pretty(true))
								} else {
									ui.Spacer()
								}
								rmBtn := dangerIconButton(iconTrash,
									fmt.Sprintf("%s %s %s", locales.CohortWalkingMergeDeleteBtn(), m.MemberClassName, a.subjectName(m.Subject, m.Subject))).
									Key("walk-merge-rm-" + strconv.FormatInt(m.ID, 10))
								rmBtn.Disabled(!editable)
								rmBtn.OnClick(func() {
									a.deleteCohortWalkingMerge(m.ID)
									a.bump()
								})
							})
						}
					})
				}
			})
		})
	})
}

// cohortBaselineAlertsModal 在可滚动弹窗中展示缺中考成绩学生名单与预设选科偏离提示，释放基数总览主视口空间。
func (a *app) cohortBaselineAlertsModal(p uiPalette) {
	t := p.theme
	sum := a.cohortBaselineSummary
	totalAlerts := len(sum.MissingStudents) + len(sum.ElectiveWarnings)
	modal(&a.cohortBaselineAlertsOpen, modalProps{
		Key:         "cohort-baseline-alerts",
		Title:       fmt.Sprintf(locales.CohortBaselineAlertsTitle(), formatInt(totalAlerts)),
		Width:       modalWidthWide,
		NoFooter:    true,
		ScrollState: a.scrollState("cohort-baseline-alerts"),
		OnClose:     a.bump,
	}, func() {
		ui.Column().Style(style.Width(style.Fill), style.Gap(spaceLG(t))).Children(func() {
			if len(sum.ElectiveWarnings) > 0 {
				ui.Column().Style(style.Width(style.Fill), style.Gap(spaceSM(t))).Children(func() {
					ui.Text(fmt.Sprintf(locales.CohortBaselineAlertsElectiveTitle(), formatInt(len(sum.ElectiveWarnings)))).Style(
						style.FontSize(bodySize(t)),
						style.FontWeight(600),
						style.TextColor(p.ink),
					)
					ui.Text(locales.CohortBaselineAlertsElectiveDesc()).Style(
						style.FontSize(captionSize(t)),
						style.TextColor(p.muted),
						style.Pretty(true),
					)
					panel(p).Style(style.Width(style.Fill), style.Padding(spaceMD(t)), style.Gap(spaceSM(t))).Children(func() {
						ui.Column().Style(style.Width(style.Fill), style.Gap(0)).Dividers(style.Rule{Width: 1, Color: p.border}).Children(func() {
							for idx, w := range sum.ElectiveWarnings {
								msg := fmt.Sprintf(locales.CohortBaselineElectiveMismatch(),
									w.ClassName, w.ClassElectiveHint, w.DominantStudentElective,
									formatInt(w.MismatchCount), formatInt(w.TotalCount))
								ui.Row().Key("bl-alert-elec-"+strconv.Itoa(idx)).Style(
									style.Width(style.Fill),
									style.Align(style.Start),
									style.Gap(spaceSM(t)),
									style.Padding(spaceSM(t), 0),
								).Children(func() {
									ui.Icon(iconAlert).Style(style.Width(iconSizeSM), style.Height(iconSizeSM), style.TextColor(p.warning), style.NoShrink(true))
									ui.Text(msg).Style(style.FontSize(bodySize(t)), style.TextColor(p.ink), style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Pretty(true))
								})
							}
						})
					})
				})
			}

			if len(sum.MissingStudents) > 0 {
				ui.Column().Style(style.Width(style.Fill), style.Gap(spaceSM(t))).Children(func() {
					ui.Text(fmt.Sprintf(locales.CohortBaselineAlertsMissingTitle(), formatInt(len(sum.MissingStudents)))).Style(
						style.FontSize(bodySize(t)),
						style.FontWeight(600),
						style.TextColor(p.ink),
					)
					ui.Text(locales.CohortBaselineAlertsMissingDesc()).Style(
						style.FontSize(captionSize(t)),
						style.TextColor(p.muted),
						style.Pretty(true),
					)
					panel(p).Style(style.Width(style.Fill), style.Padding(spaceMD(t)), style.Gap(0)).Children(func() {
						ui.Column().Style(style.Width(style.Fill), style.Gap(0)).Dividers(style.Rule{Width: 1, Color: p.border}).Children(func() {
							for idx, ms := range sum.MissingStudents {
								ui.Row().Key("bl-alert-miss-"+strconv.Itoa(idx)).Style(
									style.Width(style.Fill),
									style.Wrap(true),
									style.Align(style.Center),
									style.Gap(spaceSM(t)),
									style.Padding(spaceSM(t), 0),
								).Children(func() {
									badge(p, ms.ClassName, toneNeutral)
									ui.Text(ms.Name).Style(style.FontSize(bodySize(t)), style.FontWeight(500), style.TextColor(p.ink), style.NoShrink(true))
									if strings.TrimSpace(ms.Elective) != "" {
										ui.Text(ms.Elective).Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.NoShrink(true))
									}
									if strings.TrimSpace(ms.Note) != "" {
										ui.Text(ms.Note).Style(style.FontSize(captionSize(t)), style.TextColor(p.inkSecondary), style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Pretty(true))
									}
								})
							}
						})
					})
				})
			}
		})
	})
}

func (a *app) cohortExamsTab(p uiPalette, cohort *store.Cohort) {
	t := p.theme
	assessByExam := map[int64]store.AssessmentOverview{}
	for _, ov := range a.cohortAssessments {
		assessByExam[ov.ExamID] = ov
	}

	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Gap(t.Space(3))).Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.MinHeight(controlHeight(t)), style.Wrap(true), style.Align(style.Center), style.Gap(t.Space(2))).Children(func() {
			metricInline(p, uint64(len(a.cohortExams)), locales.CohortMetricExams())
			ui.Spacer()
			if cohort.CurrentPhase != store.PhaseGraduated {
				labelledButton(locales.ExamNew(), iconPlus, true).OnClick(func() {
					a.openNewExam()
					a.bump()
				})
			}
		})
		if len(a.cohortExams) == 0 {
			smallEmptyState(p, locales.CohortExamsEmpty())
			return
		}
		pageScroll(p, "cohort-tab-exams", a.scrollState("cohort-tab-exams"), func() {
			ui.Column().Style(style.Width(style.Fill), style.Padding(0, 0, t.Space(2), 0)).Children(func() {
				listCard(p, func() {
					for idx, exam := range a.cohortExams {
						exam := exam
						if idx > 0 {
							rule()
						}
						phaseAtExam := ""
						scoreCount := 0
						for _, ec := range exam.Cohorts {
							if ec.CohortID == cohort.ID {
								phaseAtExam = ec.GradeLevelAtExam
								scoreCount = ec.ScoreCount
								break
							}
						}
						ov, hasOv := assessByExam[exam.ID]
						title := a.examBatchLabel(exam)
						row := linkRow(p, title, func() {
							ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(t.Space(1))).Children(func() {
								ui.Row().Style(style.Align(style.Center), style.Gap(t.Space(2))).Children(func() {
									ui.Text(title).Style(style.FontSize(bodySize(t)), style.FontWeight(600), style.SingleLine(true)).Tooltip(title)
									if phaseAtExam != "" {
										badge(p, a.stageName(phaseAtExam), toneAccent)
									}
								})
								ui.Text(fmt.Sprintf(locales.AssessmentDetailMeta(),
									a.academicYearLabel(exam.AcademicYearStart),
									a.examTermName(exam.Term),
									dashOr(exam.ExamDate))).
									Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.SingleLine(true))
							})
							if scoreCount > 0 {
								metricInline(p, uint64(scoreCount), locales.ExamTabScores())
							}
							if hasOv && ov.HasOfficial {
								badge(p, locales.OverviewLatestOfficial(), toneSuccess)
							} else {
								statusBadge(p, exam.Status, a.examStatusName(exam.Status))
							}
						})
						row.Style(style.Radius(0), style.Padding(t.Space(3), t.Space(4)))
						row.OnClick(func() {
							a.openExamForCohort(exam.ID, cohort.ID)
							a.bump()
						})
					}
				})
			})
		})
	})
}

// -----------------------------------------------------------------------------
// Lifecycle & Entity Modals (Promote, Graduate, Class, Head Teacher, Walking, Assign, Student, Baseline, Teacher)
// -----------------------------------------------------------------------------

func (a *app) openPromoteCohortModal(cohort *store.Cohort) {
	if cohort == nil {
		return
	}
	nextPhase := store.PhaseG2
	if cohort.CurrentPhase == store.PhaseG2 {
		nextPhase = store.PhaseG3
	}
	a.promoteOpen = true
	a.promoteToPhase = nextPhase
	a.promoteYear = float64(cohort.CurrentAcademicYearStart + 1)
	a.promoteMode = store.PromoteDirect
	a.promoteError = ""
}

func (a *app) promoteCohortModal(p uiPalette) {
	cohort := a.selectedCohort()
	if a.promoteOpen && cohort == nil {
		a.promoteOpen = false
	}
	t := p.theme
	title := locales.CohortPromoteAction()
	if cohort != nil {
		title = fmt.Sprintf(locales.CohortPromoteTitle(), a.cohortName(cohort.EnrollmentYear))
	}
	submitPromote := func() {
		if cohort == nil {
			return
		}
		res, err := a.store.PromoteCohort(context.Background(), cohort.ID, store.PromoteInput{
			ToPhase:             a.promoteToPhase,
			ToAcademicYearStart: int(a.promoteYear),
			Mode:                a.promoteMode,
		})
		if err != nil {
			a.promoteError = err.Error()
			a.promoteOpen = true
			a.bump()
			return
		}
		a.promoteOpen = false
		a.promoteError = ""
		a.selectedStageID = 0
		a.reloadCohorts(context.Background())
		if res.Mode == store.PromoteReclassify {
			st := a.cohortDangerState()
			st.reclassifyBannerCohort = cohort.ID
			st.reclassifyStudentCount = a.stageCounts.Students
		}
		a.notifyMain(fmt.Sprintf(locales.CohortPromoteDoneToast(),
			a.cohortName(cohort.EnrollmentYear), a.stageName(res.ToPhase)))
		a.bump()
	}
	modal(&a.promoteOpen, modalProps{
		Key:         "promote-cohort",
		Title:       title,
		NoFooter:    true,
		ScrollState: a.scrollState("modal-promote-cohort"),
		OnClose: func() {
			a.promoteError = ""
			a.bump()
		},
	}, func() {
		if cohort == nil {
			return
		}
		ui.Column().Style(style.Width(style.Fill), style.Gap(t.Space(4))).Children(func() {
			a.detailRow(p, locales.CohortPromoteTargetPhase(), a.stageName(a.promoteToPhase))
			a.dialogField("promote-year", locales.CohortPromoteTargetYear(),
				a.academicYearLabel(int(a.promoteYear)), func() {
					numberField(&a.promoteYear, float64(school.MinAcademicYear), float64(school.MaxAcademicYear), 1, locales.CohortPromoteTargetYear())
				})
			a.dialogField("promote-mode", locales.CohortPromoteModeLabel(), "", func() {
				modeLabels := []string{
					locales.CohortPromoteModeDirect(),
					locales.CohortPromoteModeReclassify(),
				}
				chosen := modeLabels[0]
				if a.promoteMode == store.PromoteReclassify {
					chosen = modeLabels[1]
				}
				next := chosen
				scaledRadioGroup(p, &next, modeLabels, locales.CohortPromoteModeLabel(), func() {
					if next == modeLabels[1] {
						a.promoteMode = store.PromoteReclassify
					} else {
						a.promoteMode = store.PromoteDirect
					}
					a.bump()
				})
			})
			if a.promoteMode == store.PromoteReclassify {
				inlineNotice(p, noticeWarning, fmt.Sprintf(
					locales.CohortPromoteImpactSummary(),
					formatInt(a.stageCounts.Classes),
					formatInt(a.stageCounts.Students),
					formatInt(a.stageCounts.Assignments),
				))
			}
			if a.promoteError != "" {
				notice(p, noticeDanger, a.promoteError)
			}
			ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Justify(style.End), style.Align(style.Center), style.Gap(t.Space(2))).Children(func() {
				cancelBtn := plainButton(locales.PlanCancel())
				if a.promoteMode == store.PromoteReclassify {
					cancelBtn.AutoFocus()
				}
				cancelBtn.OnClick(func() {
					a.promoteOpen = false
					a.promoteError = ""
					a.bump()
				})
				if a.promoteMode == store.PromoteReclassify {
					dangerButton(locales.CohortPromoteConfirm()).OnClick(submitPromote)
				} else {
					primaryButton(locales.CohortPromoteConfirm()).OnClick(submitPromote)
				}
			})
		})
	})
}

func (a *app) openGraduateCohortModal(cohort *store.Cohort) {
	if cohort == nil || a.store == nil {
		return
	}
	preview, err := a.store.PreviewGraduateCohort(context.Background(), cohort.ID)
	if err != nil {
		a.dataError = err.Error()
		return
	}
	a.graduatePreview = preview
	a.graduateError = ""
	a.graduateOpen = true
}

func (a *app) graduateCohortModal(p uiPalette) {
	cohort := a.selectedCohort()
	if a.graduateOpen && cohort == nil {
		a.graduateOpen = false
	}
	t := p.theme
	title := locales.CohortGraduateAction()
	if cohort != nil {
		title = fmt.Sprintf(locales.CohortGraduateTitle(), a.cohortName(cohort.EnrollmentYear))
	}
	modal(&a.graduateOpen, modalProps{
		Key:         "graduate-cohort",
		Title:       title,
		Width:       modalWidthWide,
		NoFooter:    true,
		ScrollState: a.scrollState("modal-graduate-cohort"),
		OnClose: func() {
			a.graduateError = ""
			a.bump()
		},
	}, func() {
		pv := a.graduatePreview
		ackSig := ui.NewSignal(false)
		ui.Column().Style(style.Width(style.Fill), style.Gap(t.Space(3))).Children(func() {
			notice(p, noticeWarning, locales.CohortGraduateWarning())
			a.summaryMetricRow(p, locales.CohortGraduateImpactStudents(), formatInt(pv.ActiveStudents))
			a.summaryMetricRow(p, locales.CohortGraduateImpactExams(), formatInt(pv.ExamCount))
			rule()

			releasedNames := make([]string, 0, len(pv.ReleasedTeachers))
			for _, tc := range pv.ReleasedTeachers {
				releasedNames = append(releasedNames, tc.Name)
			}
			releasedText := locales.CohortGraduateNoneAffected()
			if len(releasedNames) > 0 {
				releasedText = strings.Join(releasedNames, locales.ListSeparator())
			}
			ui.Textf(locales.CohortGraduateReleasedIdle(), formatInt(pv.ReleasedToIdleCount)).
				Style(style.FontSize(bodySize(t)), style.FontWeight(600))
			ui.Text(releasedText).Style(style.FontSize(captionSize(t)), style.TextColor(p.inkSecondary), style.Pretty(true))

			crossNames := make([]string, 0, len(pv.CrossCohortTeachers))
			for _, tc := range pv.CrossCohortTeachers {
				crossNames = append(crossNames, tc.Name)
			}
			crossText := locales.CohortGraduateNoneAffected()
			if len(crossNames) > 0 {
				crossText = strings.Join(crossNames, locales.ListSeparator())
			}
			ui.Textf(locales.CohortGraduateStillCross(), formatInt(pv.StillActiveCrossCohortCount)).
				Style(style.FontSize(bodySize(t)), style.FontWeight(600))
			ui.Text(crossText).Style(style.FontSize(captionSize(t)), style.TextColor(p.inkSecondary), style.Pretty(true))

			ui.Checkbox(ackSig, locales.CohortGraduateIrreversibleCheck()).Label(locales.CohortGraduateIrreversibleCheck())

			if a.graduateError != "" {
				notice(p, noticeDanger, a.graduateError)
			}
			ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Justify(style.End), style.Align(style.Center), style.Gap(t.Space(3))).Children(func() {
				plainButton(locales.PlanCancel()).AutoFocus().OnClick(func() {
					a.graduateOpen = false
					a.graduateError = ""
					a.bump()
				})
				okBtn := dangerButton(locales.CohortGraduateConfirm())
				okBtn.Disabled(func() bool { return !ackSig.Get() })
				okBtn.OnClick(func() {
					if cohort == nil {
						return
					}
					res, err := a.store.GraduateCohort(context.Background(), cohort.ID)
					if err != nil {
						a.graduateError = err.Error()
						a.graduateOpen = true
						a.bump()
						return
					}
					a.graduateOpen = false
					a.graduateError = ""
					a.selectedStageID = 0
					a.reloadCohorts(context.Background())
					a.notifyMain(fmt.Sprintf(locales.CohortGraduateDoneToast(),
						a.cohortName(cohort.EnrollmentYear), formatInt(res.ReleasedToIdle)))
					a.bump()
				})
			})
		})
	})
}

func (a *app) newClassModal(p uiPalette) {
	cohort := a.selectedCohort()
	stage := a.selectedStage()
	t := p.theme
	modal(&a.newClassOpen, modalProps{
		Key:        "new-class",
		Title:      locales.CohortNewClass(),
		OkText:     locales.CohortNewClass(),
		CancelText: locales.PlanCancel(),
		OnOk: func() {
			if cohort == nil || stage == nil {
				return
			}
			created, err := a.store.CreateClass(context.Background(), cohort.ID, stage.GradeLevel,
				a.newClassName, a.newClassTrack, a.newClassRoom, nil)
			if err != nil {
				a.newClassError = err.Error()
				a.newClassOpen = true
				a.bump()
				return
			}
			a.newClassOpen = false
			a.newClassError = ""
			a.reloadCohorts(context.Background())
			a.notifyMain(fmt.Sprintf(locales.CohortClassCreatedToast(), created.Name))
			a.bump()
		},
		OnClose: func() {
			a.newClassError = ""
			a.bump()
		},
	}, func() {
		ui.Column().Style(style.Width(style.Fill), style.Gap(t.Space(3))).Children(func() {
			a.dialogForm(func() {
				a.dialogField("class-name", locales.CohortClassName(), "", func() {
					textField(&a.newClassName, locales.CohortClassName(), "")
				})
				a.dialogField("class-track", locales.CohortClassTrackHint(), "", func() {
					labels := []string{locales.CohortTrackUnassigned(), locales.TrackPhysics(), locales.TrackHistory()}
					codes := []string{"", "physics", "history"}
					chosen := labels[0]
					for i, code := range codes {
						if code == a.newClassTrack {
							chosen = labels[i]
						}
					}
					next := chosen
					selectField("new-class-track", &next, labels, locales.CohortClassTrackHint(), func() {
						for i, lbl := range labels {
							if lbl == next {
								a.newClassTrack = codes[i]
								break
							}
						}
					})
				})
				a.dialogField("class-room", locales.CohortClassRoom(), "", func() {
					textField(&a.newClassRoom, locales.CohortClassRoom(), "")
				})
			})
			if a.newClassError != "" {
				notice(p, noticeDanger, a.newClassError)
			}
		})
	})
}

func (a *app) deleteCohortClass(cls store.SchoolClass) {
	if a.store == nil {
		return
	}
	if err := a.store.DeleteClass(context.Background(), cls.ID); err != nil {
		if errors.Is(err, store.ErrClassNotEmpty) {
			a.dataError = err.Error()
			return
		}
		a.dataError = err.Error()
		return
	}
	a.dataError = ""
	a.reloadCohorts(context.Background())
	a.notifyMain(fmt.Sprintf(locales.CohortClassDeletedToast(), cls.Name))
}

// duplicateTeacherNames 统计全校教师名册中存在重名的姓名集合，用于目录与选择器消歧展示。
func (a *app) duplicateTeacherNames() map[string]bool {
	counts := make(map[string]int, len(a.teacherOccupancy))
	for _, occ := range a.teacherOccupancy {
		name := strings.TrimSpace(occ.Name)
		if name != "" {
			counts[name]++
		}
	}
	dups := make(map[string]bool)
	for name, cnt := range counts {
		if cnt > 1 {
			dups[name] = true
		}
	}
	return dups
}

// teacherDisplayName 在全校存在同名教师时为姓名附加主学科后缀（如「周明 · 英语」），无重名或无学科时直接返回姓名。
func teacherDisplayName(name, subject string, dupNames map[string]bool) string {
	trimmed := strings.TrimSpace(name)
	subj := strings.TrimSpace(subject)
	if dupNames[trimmed] && subj != "" {
		return fmt.Sprintf(locales.TeacherDuplicateNameFormat(), trimmed, subj)
	}
	return trimmed
}

func (a *app) formatTeacherPickerLabel(occ store.TeacherOccupancy) string {
	var tag string
	switch occ.Status {
	case store.TeacherStatusInactive:
		tag = locales.TeacherTagInactive()
	case store.TeacherStatusIdle:
		tag = locales.TeacherTagIdle()
	case store.TeacherStatusActiveMulti:
		tag = locales.TeacherTagCrossGrade()
	default:
		if len(occ.ActiveAssignments) > 0 {
			tag = fmt.Sprintf(locales.TeacherTagActiveCohort(), a.cohortName(occ.ActiveAssignments[0].EnrollmentYear))
		} else {
			tag = locales.TeacherTagIdle()
		}
	}
	subj := ""
	if occ.PrimarySubject != "" {
		subj = a.subjectName(occ.PrimarySubject, occ.PrimarySubject)
	}
	displayName := teacherDisplayName(occ.Name, subj, a.duplicateTeacherNames())
	return fmt.Sprintf("%s %s", displayName, tag)
}

func (a *app) teacherByPickerLabel(label string) *store.TeacherOccupancy {
	for i := range a.teacherOccupancy {
		if a.formatTeacherPickerLabel(a.teacherOccupancy[i]) == label {
			return &a.teacherOccupancy[i]
		}
	}
	return nil
}

func (a *app) openHeadTeacherModal(cls store.SchoolClass) {
	a.reloadTeacherDirectory(context.Background())
	a.headTeacherClassID = cls.ID
	a.headTeacherClassName = cls.Name
	a.headTeacherID = cls.HeadTeacherID
	a.headTeacherChoice = ""
	a.headTeacherWarning = nil
	a.headTeacherError = ""
	for _, occ := range a.teacherOccupancy {
		if occ.TeacherID == cls.HeadTeacherID {
			a.headTeacherChoice = a.formatTeacherPickerLabel(occ)
			break
		}
	}
	if a.headTeacherChoice == "" && len(a.teacherOccupancy) > 0 {
		a.headTeacherChoice = a.formatTeacherPickerLabel(a.teacherOccupancy[0])
		a.headTeacherID = a.teacherOccupancy[0].TeacherID
	}
	a.refreshHeadTeacherWarning()
	a.headTeacherOpen = true
}

func (a *app) refreshHeadTeacherWarning() {
	a.headTeacherWarning = nil
	cohort := a.selectedCohort()
	if cohort == nil || a.store == nil || a.headTeacherID <= 0 {
		return
	}
	warn, err := a.store.DetectCrossGradeWarnings(context.Background(), a.headTeacherID, cohort.ID)
	if err == nil {
		a.headTeacherWarning = warn
	}
}

func (a *app) formatCrossGradeWarningText(w *store.CrossGradeWarning) string {
	if w == nil {
		return ""
	}
	seen := map[string]bool{}
	var targets []string
	for _, item := range w.ExistingTargets {
		lbl := fmt.Sprintf("%s %s", a.cohortName(item.EnrollmentYear), item.ClassName)
		if !seen[lbl] {
			seen[lbl] = true
			targets = append(targets, lbl)
		}
	}
	return fmt.Sprintf(locales.CohortCrossGradeWarning(), w.TeacherName, strings.Join(targets, locales.ListSeparator()))
}

func (a *app) headTeacherModal(p uiPalette) {
	t := p.theme
	modal(&a.headTeacherOpen, modalProps{
		Key:        "head-teacher",
		Title:      fmt.Sprintf(locales.CohortHeadTeacherModalTitle(), a.headTeacherClassName),
		OkText:     locales.Save(),
		CancelText: locales.PlanCancel(),
		OnOk: func() {
			if occ := a.teacherByPickerLabel(a.headTeacherChoice); occ != nil {
				a.headTeacherID = occ.TeacherID
			}
			if a.headTeacherID <= 0 {
				a.headTeacherError = locales.SelectNoOptions()
				a.headTeacherOpen = true
				a.bump()
				return
			}
			warn, err := a.store.SetClassHeadTeacher(context.Background(), a.headTeacherClassID, a.headTeacherID)
			if err != nil {
				a.headTeacherError = err.Error()
				a.headTeacherOpen = true
				a.bump()
				return
			}
			a.headTeacherOpen = false
			a.headTeacherError = ""
			a.reloadCohorts(context.Background())
			msg := fmt.Sprintf(locales.CohortHeadTeacherSavedToast(), a.headTeacherClassName)
			if warn != nil {
				msg = a.formatCrossGradeWarningText(warn)
			}
			a.notifyMain(msg)
			a.bump()
		},
		OnClose: func() {
			a.headTeacherError = ""
			a.bump()
		},
	}, func() {
		ui.Column().Style(style.Width(style.Fill), style.Gap(t.Space(3))).Children(func() {
			labels := make([]string, 0, len(a.teacherOccupancy))
			for _, occ := range a.teacherOccupancy {
				if occ.Status == store.TeacherStatusInactive {
					continue
				}
				labels = append(labels, a.formatTeacherPickerLabel(occ))
			}
			if len(labels) == 0 {
				inlineNotice(p, noticeWarning, locales.FacultyEmptyHint())
				labelledButton(locales.TeachersNewTeacher(), iconPlus, true).OnClick(func() {
					a.headTeacherOpen = false
					a.newTeacherNo = ""
					a.newTeacherName = ""
					a.newTeacherSubject = ""
					a.newTeacherError = ""
					a.newTeacherOpen = true
					a.bump()
				})
			} else {
				a.dialogField("ht-teacher", locales.CohortTeacherSelectLabel(), "", func() {
					selectField("ht-teacher-sel", &a.headTeacherChoice, labels, locales.CohortTeacherSelectLabel(), func() {
						if occ := a.teacherByPickerLabel(a.headTeacherChoice); occ != nil {
							a.headTeacherID = occ.TeacherID
							a.refreshHeadTeacherWarning()
							a.bump()
						}
					})
				})
			}
			if a.headTeacherWarning != nil {
				notice(p, noticeWarning, a.formatCrossGradeWarningText(a.headTeacherWarning))
			}
			if a.headTeacherError != "" {
				notice(p, noticeDanger, a.headTeacherError)
			}
		})
	})
}

func (a *app) openClassTrendModal(classID int64) {
	if a.store == nil {
		return
	}
	nodes, trend, err := a.store.QueryClassTrendChain(context.Background(), classID)
	if err != nil {
		a.dataError = err.Error()
		return
	}
	a.classTrendNodes = nodes
	a.classTrendResult = trend
	a.classTrendError = ""
	a.classTrendOpen = true
}

func (a *app) classTrendModal(p uiPalette) {
	t := p.theme
	title := fmt.Sprintf(locales.CohortClassTrendTitle(), a.classTrendResult.ClassName)
	modal(&a.classTrendOpen, modalProps{
		Key:       "class-trend-chain",
		Title:     title,
		Width:     modalWidthWide,
		NoFooter:  true,
		FixedBody: true,
		OnClose:   a.bump,
	}, func() {
		ui.Column().Style(style.Width(style.Fill), style.Grow(1), style.Shrink(1), style.MinHeight(0), style.Gap(t.Space(3))).Children(func() {
			if len(a.classTrendNodes) > 0 {
				ui.Text(locales.CohortClassTrendChainLabel()).Style(style.FontSize(captionSize(t)), style.TextColor(p.muted))
				ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Align(style.Center), style.Gap(t.Space(2))).Children(func() {
					for i, n := range a.classTrendNodes {
						if i > 0 {
							ui.Icon(iconArrowRight).Style(style.Width(16), style.Height(16), style.TextColor(p.muted))
						}
						badge(p, fmt.Sprintf(locales.LabelQualifier(), fmt.Sprintf("%s %s", a.stageName(n.Phase), n.Name), formatInt(n.StudentCount)), toneAccent)
					}
				})
			}
			rule()
			pts := a.classTrendResult.Points
			if len(pts) == 0 {
				smallEmptyState(p, locales.CohortClassTrendNoData())
			} else {
				cols := []ui.TableColumn{
					{Title: locales.ExamName(), Width: 0},
					{Title: locales.ExamDate(), Width: tableColWidth(t.Space(28), locales.ExamDate(), "2028-11-08", 0)},
					{Title: locales.AnalysisCompletionScore(), Width: tableColWidth(t.Space(26), locales.AnalysisCompletionScore(), "100.0", 0), Align: style.End},
				}
				tableH := min(float32(len(pts)+1)*tableRowHeight(t)+t.Space(2), t.Space(75))
				tableSurface(p, func() {
					ui.Table(pts, func(pt store.ClassTrendPoint) int64 { return pt.AssessmentID }, cols, func(pt store.ClassTrendPoint, col int) {
						switch col {
						case 0:
							cellText(p, pt.ExamName)
						case 1:
							mutedCellText(p, pt.ExamDate)
						case 2:
							ui.Text(formatDecimal(pt.CompletionScore, 2)).Style(style.FontFeatures("tnum"))
						}
					}).RowHeight(tableRowHeight(t)).Label(title).Style(style.Grow(1), style.Shrink(1), style.MinHeight(0), style.Width(style.Fill), style.Height(tableH))
				})
			}
			ui.Row().Style(style.Width(style.Fill), style.Justify(style.End)).Children(func() {
				plainButton(locales.Close()).OnClick(func() {
					a.classTrendOpen = false
					a.bump()
				})
			})
		})
	})
}

func (a *app) newWalkingGroupModal(p uiPalette) {
	cohort := a.selectedCohort()
	stage := a.selectedStage()
	t := p.theme
	modal(&a.newWalkingGroupOpen, modalProps{
		Key:        "new-walking-group",
		Title:      locales.CohortNewWalkingGroup(),
		OkText:     locales.CohortNewWalkingGroup(),
		CancelText: locales.PlanCancel(),
		OnOk: func() {
			if cohort == nil || stage == nil {
				return
			}
			created, err := a.store.CreateTeachingGroup(context.Background(), cohort.ID, stage.GradeLevel,
				a.newWalkingSubject, a.newWalkingName, "walking", 0)
			if err != nil {
				a.newWalkingError = err.Error()
				a.newWalkingGroupOpen = true
				a.bump()
				return
			}
			a.newWalkingGroupOpen = false
			a.newWalkingError = ""
			a.reloadCohorts(context.Background())
			a.notifyMain(fmt.Sprintf(locales.CohortWalkingGroupCreatedToast(), created.Name))
			a.bump()
		},
		OnClose: func() {
			a.newWalkingError = ""
			a.bump()
		},
	}, func() {
		ui.Column().Style(style.Width(style.Fill), style.Gap(t.Space(3))).Children(func() {
			subjLabels := make([]string, 0, len(a.subjects))
			subjKeys := make([]string, 0, len(a.subjects))
			chosen := ""
			for _, s := range a.subjects {
				if !s.Enabled {
					continue
				}
				lbl := a.subjectName(s.Key, s.Name)
				subjLabels = append(subjLabels, lbl)
				subjKeys = append(subjKeys, s.Key)
				if s.Key == a.newWalkingSubject {
					chosen = lbl
				}
			}
			if chosen == "" && len(subjLabels) > 0 {
				chosen = subjLabels[0]
				a.newWalkingSubject = subjKeys[0]
			}
			a.dialogForm(func() {
				a.dialogField("walk-subj", locales.GroupSubject(), "", func() {
					next := chosen
					selectField("walk-subj-sel", &next, subjLabels, locales.GroupSubject(), func() {
						for i, lbl := range subjLabels {
							if lbl == next {
								a.newWalkingSubject = subjKeys[i]
								break
							}
						}
					})
				})
				a.dialogField("walk-name", locales.CohortWalkingGroupName(), "", func() {
					textField(&a.newWalkingName, locales.CohortWalkingGroupName(), "")
				})
			})
			if a.newWalkingError != "" {
				notice(p, noticeDanger, a.newWalkingError)
			}
		})
	})
}

func (a *app) openWalkingStudentsModal(g store.DataTeachingGroup) {
	if a.store == nil {
		return
	}
	ctx := context.Background()
	list, err := a.store.ListTeachingGroupStudents(ctx, g.ID)
	if err != nil {
		a.dataError = err.Error()
		return
	}
	stageID := g.StageID
	if stageID == 0 {
		if st := a.selectedStage(); st != nil {
			stageID = st.ID
		}
	}
	var candidates []store.DataStudent
	if stageID > 0 || g.CohortID > 0 {
		const candidateBatchSize = 10000
		for page := 0; ; page++ {
			batch, total, sErr := a.store.ListStudents(ctx, store.StudentFilter{
				CohortID: g.CohortID,
				StageID:  stageID,
				Phase:    g.Phase,
				Status:   "active",
				Page:     page,
				PageSize: candidateBatchSize,
			})
			if sErr != nil {
				a.dataError = sErr.Error()
				return
			}
			candidates = append(candidates, batch...)
			if len(candidates) >= total || len(batch) == 0 {
				break
			}
		}
	}
	a.walkingGroupID = g.ID
	a.walkingGroupName = g.Name
	a.walkingStudents = list
	a.walkingCandidateStudents = candidates
	a.walkingAddStudentChoice = ""
	a.walkingStudentsError = ""
	a.walkingStudentsOpen = true
}

func (a *app) walkingStudentsModal(p uiPalette) {
	t := p.theme
	modal(&a.walkingStudentsOpen, modalProps{
		Key:         "walking-students",
		Title:       fmt.Sprintf(locales.CohortWalkingStudentsTitle(), a.walkingGroupName),
		Width:       modalWidthWide,
		NoFooter:    true,
		ScrollState: a.scrollState("modal-walking-students"),
		OnClose: func() {
			a.walkingStudentsError = ""
			a.bump()
		},
	}, func() {
		ui.Column().Style(style.Width(style.Fill), style.Gap(t.Space(3))).Children(func() {
			editable := a.stageEditable()
			if editable {
				inGroup := map[int64]bool{}
				for _, s := range a.walkingStudents {
					inGroup[s.ID] = true
				}
				queryText := ""
				querySig := ui.NewSignal("")
				searchField(&queryText, locales.DataSearchStudents(), locales.DataSearchStudents(), func() {
					querySig.Set(queryText)
				}).Style(style.Width(style.Fill))
				ui.Dynamic(func() {
					q := strings.ToLower(strings.TrimSpace(querySig.Get()))
					const maxWalkingCandidateOptions = 100
					var candidateLabels []string
					candidateIDs := map[string]int64{}
					chosenStillValid := false
					for _, s := range a.walkingCandidateStudents {
						if inGroup[s.ID] {
							continue
						}
						if q != "" {
							haystack := strings.ToLower(s.Name + " " + s.StudentNo + " " + s.ClassName)
							if !strings.Contains(haystack, q) {
								continue
							}
						}
						lbl := fmt.Sprintf(locales.LabelQualifier(), s.Name, dashOr(s.StudentNo))
						if strings.TrimSpace(s.ClassName) != "" {
							lbl = fmt.Sprintf(locales.LabelQualifier(), lbl, s.ClassName)
						}
						if lbl == a.walkingAddStudentChoice {
							chosenStillValid = true
						}
						candidateLabels = append(candidateLabels, lbl)
						candidateIDs[lbl] = s.ID
						if len(candidateLabels) >= maxWalkingCandidateOptions {
							break
						}
					}
					if !chosenStillValid {
						if len(candidateLabels) > 0 {
							a.walkingAddStudentChoice = candidateLabels[0]
						} else {
							a.walkingAddStudentChoice = ""
						}
					}
					ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(t.Space(2))).Children(func() {
						selectField("walk-add-stu", &a.walkingAddStudentChoice, candidateLabels, locales.CohortWalkingAddStudent()).
							Style(style.Grow(1), style.Shrink(1), style.MinWidth(0))
						addBtn := primaryButton(locales.CohortWalkingAddStudent())
						addBtn.Disabled(len(candidateLabels) == 0)
						addBtn.OnClick(func() {
							if sid := candidateIDs[a.walkingAddStudentChoice]; sid > 0 {
								if err := a.store.AssignWalkingStudent(context.Background(), a.walkingGroupID, sid); err != nil {
									a.walkingStudentsError = err.Error()
								} else {
									if list, lErr := a.store.ListTeachingGroupStudents(context.Background(), a.walkingGroupID); lErr != nil {
										a.walkingStudentsError = lErr.Error()
									} else {
										a.walkingStudents = list
										a.walkingStudentsError = ""
									}
									a.walkingAddStudentChoice = ""
									a.reloadSelectedCohort(context.Background())
								}
								a.bump()
							}
						})
					})
				})
			}
			if a.walkingStudentsError != "" {
				notice(p, noticeDanger, a.walkingStudentsError)
			}
			rule()
			if len(a.walkingStudents) == 0 {
				smallEmptyState(p, locales.StudentsEmpty())
			} else {
				for _, s := range a.walkingStudents {
					s := s
					ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(t.Space(2))).Children(func() {
						ui.Textf(locales.LabelQualifier(), s.Name, dashOr(s.ClassName)).
							Style(style.FontSize(bodySize(t)), style.Grow(1), style.Shrink(1), style.MinWidth(0), style.SingleLine(true))
						if editable {
							plainButton(locales.CohortWalkingRemoveStudent()).Key("walk-rm-" + strconv.FormatInt(s.ID, 10)).OnClick(func() {
								if err := a.store.RemoveWalkingStudent(context.Background(), a.walkingGroupID, s.ID); err != nil {
									a.walkingStudentsError = err.Error()
								} else {
									if list, lErr := a.store.ListTeachingGroupStudents(context.Background(), a.walkingGroupID); lErr != nil {
										a.walkingStudentsError = lErr.Error()
									} else {
										a.walkingStudents = list
										a.walkingStudentsError = ""
									}
									a.reloadSelectedCohort(context.Background())
								}
								a.bump()
							})
						}
					})
				}
			}
			ui.Row().Style(style.Width(style.Fill), style.Justify(style.End)).Children(func() {
				plainButton(locales.Close()).OnClick(func() {
					a.walkingStudentsOpen = false
					a.walkingStudentsError = ""
					a.bump()
				})
			})
		})
	})
}

func (a *app) openAssignTeacherModal(groupID int64) {
	a.reloadTeacherDirectory(context.Background())
	a.assignGroupID = groupID
	a.assignGroupChoice = ""
	for _, g := range a.teachingGroups {
		if groupID == 0 || g.ID == groupID {
			a.assignGroupID = g.ID
			a.assignGroupChoice = a.formatGroupChoiceLabel(g)
			break
		}
	}
	a.assignTeacherChoice = ""
	for _, occ := range a.teacherOccupancy {
		if occ.Status != store.TeacherStatusInactive {
			a.assignTeacherChoice = a.formatTeacherPickerLabel(occ)
			break
		}
	}
	a.assignError = ""
	a.refreshAssignWarning()
	a.assignTeacherOpen = true
}

func (a *app) formatGroupChoiceLabel(g store.DataTeachingGroup) string {
	return fmt.Sprintf(locales.LabelQualifier(), a.subjectName(g.Subject, g.Subject), g.Name)
}

func (a *app) refreshAssignWarning() {
	a.assignWarning = nil
	cohort := a.selectedCohort()
	occ := a.teacherByPickerLabel(a.assignTeacherChoice)
	if cohort == nil || occ == nil || a.store == nil {
		return
	}
	warn, err := a.store.DetectCrossGradeWarnings(context.Background(), occ.TeacherID, cohort.ID)
	if err == nil {
		a.assignWarning = warn
	}
}

func (a *app) assignTeacherModal(p uiPalette) {
	t := p.theme
	modal(&a.assignTeacherOpen, modalProps{
		Key:        "assign-teacher",
		Title:      locales.CohortAssignModalTitle(),
		OkText:     locales.CohortAssignConfirm(),
		CancelText: locales.PlanCancel(),
		OnOk: func() {
			occ := a.teacherByPickerLabel(a.assignTeacherChoice)
			if occ == nil || a.assignGroupID <= 0 {
				a.assignError = locales.SelectNoOptions()
				a.assignTeacherOpen = true
				a.bump()
				return
			}
			warn, err := a.store.AssignTeacherToGroup(context.Background(), occ.TeacherID, a.assignGroupID, "primary")
			if err != nil {
				a.assignError = err.Error()
				a.assignTeacherOpen = true
				a.bump()
				return
			}
			a.assignTeacherOpen = false
			a.assignError = ""
			a.reloadCohorts(context.Background())
			msg := fmt.Sprintf(locales.CohortAssignSavedToast(), occ.Name)
			if warn != nil {
				msg = a.formatCrossGradeWarningText(warn)
			}
			a.notifyMain(msg)
			a.bump()
		},
		OnClose: func() {
			a.assignError = ""
			a.bump()
		},
	}, func() {
		ui.Column().Style(style.Width(style.Fill), style.Gap(t.Space(3))).Children(func() {
			grpLabels := make([]string, 0, len(a.teachingGroups))
			grpMap := map[string]int64{}
			for _, g := range a.teachingGroups {
				lbl := a.formatGroupChoiceLabel(g)
				grpLabels = append(grpLabels, lbl)
				grpMap[lbl] = g.ID
			}
			tLabels := make([]string, 0, len(a.teacherOccupancy))
			for _, occ := range a.teacherOccupancy {
				if occ.Status != store.TeacherStatusInactive {
					tLabels = append(tLabels, a.formatTeacherPickerLabel(occ))
				}
			}
			a.dialogForm(func() {
				if len(grpLabels) == 0 {
					inlineNotice(p, noticeWarning, locales.CohortEmptyClassHint())
					labelledButton(locales.CohortTabClasses(), iconArrowRight, false).OnClick(func() {
						a.assignTeacherOpen = false
						a.cohortDetailTab = 1
						a.bump()
					})
				} else {
					a.dialogField("assign-grp", locales.CohortAssignGroupLabel(), "", func() {
						selectField("assign-grp-sel", &a.assignGroupChoice, grpLabels, locales.CohortAssignGroupLabel(), func() {
							if gid := grpMap[a.assignGroupChoice]; gid > 0 {
								a.assignGroupID = gid
							}
						})
					})
				}
				if len(tLabels) == 0 {
					inlineNotice(p, noticeWarning, locales.FacultyEmptyHint())
					labelledButton(locales.TeachersNewTeacher(), iconPlus, true).OnClick(func() {
						a.assignTeacherOpen = false
						a.newTeacherNo = ""
						a.newTeacherName = ""
						a.newTeacherSubject = ""
						a.newTeacherError = ""
						a.newTeacherOpen = true
						a.bump()
					})
				} else {
					a.dialogField("assign-teacher", locales.CohortTeacherSelectLabel(), "", func() {
						selectField("assign-t-sel", &a.assignTeacherChoice, tLabels, locales.CohortTeacherSelectLabel(), func() {
							a.refreshAssignWarning()
							a.bump()
						})
					})
				}
			})
			if a.assignWarning != nil {
				notice(p, noticeWarning, a.formatCrossGradeWarningText(a.assignWarning))
			}
			if a.assignError != "" {
				notice(p, noticeDanger, a.assignError)
			}
		})
	})
}

func (a *app) endCohortAssignment(assignmentID int64) {
	if a.store == nil || assignmentID <= 0 {
		return
	}
	if err := a.store.EndTeachingAssignment(context.Background(), assignmentID, "manual_release"); err != nil {
		a.dataError = err.Error()
		return
	}
	a.reloadCohorts(context.Background())
	a.notifyMain(locales.CohortUnassignDoneToast())
}

func (a *app) newStudentModal(p uiPalette) {
	cohort := a.selectedCohort()
	t := p.theme
	st := a.cohortDangerState()
	if !a.newStudentOpen {
		st.newStudentEntryText = ""
	}
	modal(&a.newStudentOpen, modalProps{
		Key:        "new-student",
		Title:      locales.CohortNewStudent(),
		OkText:     locales.CohortNewStudent(),
		CancelText: locales.PlanCancel(),
		OnOk: func() {
			if cohort == nil {
				return
			}
			var totalPtr *float64
			trimmedEntry := strings.TrimSpace(st.newStudentEntryText)
			if trimmedEntry != "" {
				v, err := strconv.ParseFloat(trimmedEntry, 64)
				if err != nil || v < 0 || v > 1000 {
					a.newStudentError = fmt.Sprintf(locales.ImportIssueInvalidNumber(), locales.StudentProfileEntryTotal())
					a.newStudentOpen = true
					a.bump()
					return
				}
				totalPtr = &v
			} else if a.newStudentEntryTotal > 0 {
				v := a.newStudentEntryTotal
				totalPtr = &v
			}
			track := a.newStudentTrackChoice
			if track == "" {
				track = "physics"
			}
			created, err := a.store.CreateStudent(context.Background(), cohort.ID, store.ImportStudent{
				StudentNo:  a.newStudentNo,
				Name:       a.newStudentName,
				ClassName:  a.newStudentClassChoice,
				Track:      track,
				Status:     "active",
				TotalScore: totalPtr,
			})
			if err != nil {
				a.newStudentError = err.Error()
				a.newStudentOpen = true
				a.bump()
				return
			}
			a.newStudentOpen = false
			a.newStudentError = ""
			st.newStudentEntryText = ""
			a.reloadCohorts(context.Background())
			a.notifyMain(fmt.Sprintf(locales.CohortStudentCreatedToast(), created.Name))
			a.bump()
		},
		OnClose: func() {
			a.newStudentError = ""
			st.newStudentEntryText = ""
			a.bump()
		},
	}, func() {
		ui.Column().Style(style.Width(style.Fill), style.Gap(t.Space(3))).Children(func() {
			classLabels := make([]string, 0, len(a.classes))
			for _, cls := range a.classes {
				classLabels = append(classLabels, cls.Name)
			}
			if a.newStudentClassChoice == "" && len(classLabels) > 0 {
				a.newStudentClassChoice = classLabels[0]
			}
			trackLabels := []string{locales.TrackPhysics(), locales.TrackHistory()}
			trackCodes := []string{"physics", "history"}
			chosenTrack := trackLabels[0]
			if a.newStudentTrackChoice == "history" {
				chosenTrack = trackLabels[1]
			}
			a.dialogForm(func() {
				a.dialogField("stu-name", locales.ColumnName(), "", func() {
					textField(&a.newStudentName, locales.ColumnName(), "")
				})
				if len(classLabels) == 0 {
					inlineNotice(p, noticeWarning, locales.CohortEmptyClassHint())
					labelledButton(locales.CohortNewClass(), iconPlus, false).OnClick(func() {
						a.newStudentOpen = false
						a.cohortDetailTab = 1
						a.newClassOpen = true
						a.newClassName = ""
						a.newClassTrack = ""
						a.newClassRoom = ""
						a.newClassError = ""
						a.bump()
					})
				} else {
					a.dialogField("stu-class", locales.ColumnClass(), "", func() {
						selectField("stu-class-sel", &a.newStudentClassChoice, classLabels, locales.ColumnClass())
					})
				}
				a.dialogField("stu-track", locales.ColumnTrack(), "", func() {
					next := chosenTrack
					selectField("stu-track-sel", &next, trackLabels, locales.ColumnTrack(), func() {
						for i, lbl := range trackLabels {
							if lbl == next {
								a.newStudentTrackChoice = trackCodes[i]
								break
							}
						}
					})
				})
				a.dialogField("stu-entry", locales.StudentProfileEntryTotal(), "", func() {
					textField(&st.newStudentEntryText, locales.StudentProfileEntryTotal(), "")
				})
				a.dialogField("stu-no", locales.StudentNoOptional(), "", func() {
					textField(&a.newStudentNo, locales.StudentNoOptional(), "")
				})
			})
			if a.newStudentError != "" {
				notice(p, noticeDanger, a.newStudentError)
			}
		})
	})
}

func (a *app) openBaselineEditModal() {
	a.baselineEditOpen = true
	a.baselineEditScope = "class"
	a.baselineEditClassChoice = ""
	if len(a.classes) > 0 {
		a.baselineEditClassChoice = a.classes[0].Name
	}
	a.baselineEditSubjectChoice = ""
	for _, s := range a.subjects {
		if s.Enabled {
			a.baselineEditSubjectChoice = a.subjectName(s.Key, s.Name)
			break
		}
	}
	a.baselineEditAverage = 0
	a.baselineEditRatio = 1.0
	a.baselineEditError = ""
	a.cohortDangerState().baselineRatioText = formatBaselineRatio(a.baselineEditRatio)
	a.bump()
}

func (a *app) openBaselineEditForClassSubject(className, subjectKey string, avg, ratio float64) {
	a.openBaselineEditModal()
	a.baselineEditScope = "class"
	if strings.TrimSpace(className) != "" {
		a.baselineEditClassChoice = className
	}
	if strings.TrimSpace(subjectKey) != "" {
		a.baselineEditSubjectChoice = a.subjectName(subjectKey, subjectKey)
	}
	a.baselineEditAverage = avg
	if ratio > 0 {
		a.baselineEditRatio = ratio
		a.cohortDangerState().baselineRatioText = formatBaselineRatio(ratio)
	}
}

func (a *app) baselineEditModal(p uiPalette) {
	cohort := a.selectedCohort()
	stage := a.selectedStage()
	t := p.theme
	st := a.cohortDangerState()
	if !a.baselineEditOpen {
		st.baselineRatioText = formatBaselineRatio(a.baselineEditRatio)
	}
	modal(&a.baselineEditOpen, modalProps{
		Key:        "baseline-edit",
		Title:      locales.CohortBaselineModalTitle(),
		OkText:     locales.Save(),
		CancelText: locales.PlanCancel(),
		OnOk: func() {
			if cohort == nil || stage == nil {
				return
			}
			var scopeID int64
			if a.baselineEditScope == "class" {
				for _, cls := range a.classes {
					if cls.Name == a.baselineEditClassChoice {
						scopeID = cls.ID
						break
					}
				}
			}
			subjKey := a.baselineEditSubjectChoice
			for _, s := range a.subjects {
				if a.subjectName(s.Key, s.Name) == a.baselineEditSubjectChoice {
					subjKey = s.Key
					break
				}
			}
			var ratioPtr *float64
			if trimmedRatio := strings.TrimSpace(st.baselineRatioText); trimmedRatio != "" {
				r, err := strconv.ParseFloat(trimmedRatio, 64)
				if err != nil || r < 0 || r > 5 {
					a.baselineEditError = fmt.Sprintf(locales.ImportIssueInvalidNumber(), locales.CohortBaselineRatioLabel())
					a.baselineEditOpen = true
					a.bump()
					return
				}
				ratioPtr = &r
			} else if a.baselineEditRatio > 0 {
				r := a.baselineEditRatio
				ratioPtr = &r
			}
			if err := a.store.UpsertBaselineOverride(context.Background(), cohort.ID, stage.GradeLevel,
				a.baselineEditScope, scopeID, subjKey, a.baselineEditAverage, ratioPtr); err != nil {
				a.baselineEditError = err.Error()
				a.baselineEditOpen = true
				a.bump()
				return
			}
			a.baselineEditOpen = false
			a.baselineEditError = ""
			a.reloadCohorts(context.Background())
			a.notifyMain(locales.CohortBaselineSavedToast())
			a.bump()
		},
		OnClose: func() {
			a.baselineEditError = ""
			a.bump()
		},
	}, func() {
		ui.Column().Style(style.Width(style.Fill), style.Gap(t.Space(3))).Children(func() {
			scopeLabels := []string{locales.CohortBaselineScopeClass(), locales.CohortBaselineScopeGrade()}
			scopeChosen := scopeLabels[0]
			if a.baselineEditScope == "grade" {
				scopeChosen = scopeLabels[1]
			}
			classLabels := make([]string, 0, len(a.classes))
			for _, cls := range a.classes {
				classLabels = append(classLabels, cls.Name)
			}
			subjLabels := make([]string, 0, len(a.subjects)+1)
			for _, s := range a.subjects {
				if s.Enabled {
					lbl := a.subjectName(s.Key, s.Name)
					subjLabels = append(subjLabels, lbl)
				}
			}
			a.dialogForm(func() {
				a.dialogField("bl-scope", locales.CohortBaselineScopeLabel(), "", func() {
					next := scopeChosen
					selectField("bl-scope-sel", &next, scopeLabels, locales.CohortBaselineScopeLabel(), func() {
						if next == scopeLabels[1] {
							a.baselineEditScope = "grade"
						} else {
							a.baselineEditScope = "class"
						}
						a.bump()
					})
				})
				if a.baselineEditScope == "class" {
					if len(classLabels) == 0 {
						inlineNotice(p, noticeWarning, locales.CohortEmptyClassHint())
						labelledButton(locales.CohortNewClass(), iconPlus, false).OnClick(func() {
							a.baselineEditOpen = false
							a.cohortDetailTab = 0
							a.newClassOpen = true
							a.newClassName = ""
							a.newClassTrack = ""
							a.newClassRoom = ""
							a.newClassError = ""
							a.bump()
						})
					} else {
						a.dialogField("bl-class", locales.ColumnClass(), "", func() {
							selectField("bl-class-sel", &a.baselineEditClassChoice, classLabels, locales.ColumnClass())
						})
					}
				}
				a.dialogField("bl-subj", locales.BaselineSubject(), "", func() {
					selectField("bl-subj-sel", &a.baselineEditSubjectChoice, subjLabels, locales.BaselineSubject())
				})
				a.dialogField("bl-avg", locales.CohortBaselineAverageLabel(), "", func() {
					numberField(&a.baselineEditAverage, 0, 1000, 0.5, locales.CohortBaselineAverageLabel())
				})
				a.dialogField("bl-ratio", locales.CohortBaselineRatioLabel(), "", func() {
					textField(&st.baselineRatioText, locales.CohortBaselineRatioLabel(), "")
				})
			})
			if a.baselineEditError != "" {
				notice(p, noticeDanger, a.baselineEditError)
			}
		})
	})
}

func (a *app) deleteBaselineOverride(row store.BaselineRow) {
	cohort := a.selectedCohort()
	stage := a.selectedStage()
	if a.store == nil || cohort == nil || stage == nil {
		return
	}
	if err := a.store.DeleteBaselineOverride(context.Background(), cohort.ID, stage.GradeLevel, "class", row.ClassID, row.Subject); err != nil {
		a.dataError = err.Error()
		return
	}
	a.dataError = ""
	a.reloadCohorts(context.Background())
	a.notifyMain(fmt.Sprintf(locales.CohortBaselineRevertedToast(), row.ClassName, a.subjectName(row.Subject, row.Subject)))
	a.bump()
}

func (a *app) clearCohortBaselineOverrides() {
	cohort := a.selectedCohort()
	stage := a.selectedStage()
	if a.store == nil || cohort == nil || stage == nil {
		return
	}
	if err := a.store.ClearCohortBaselineOverrides(context.Background(), cohort.ID, stage.GradeLevel); err != nil {
		a.dataError = err.Error()
		return
	}
	a.dataError = ""
	a.reloadCohorts(context.Background())
	a.notifyMain(locales.CohortBaselineClearedToast())
}

func (a *app) deleteCohortWalkingMerge(id int64) {
	if a.store == nil || id <= 0 {
		return
	}
	if err := a.store.DeleteCohortWalkingMerge(context.Background(), id); err != nil {
		a.dataError = err.Error()
		return
	}
	a.dataError = ""
	a.reloadCohorts(context.Background())
	a.notifyMain(locales.CohortWalkingMergeDeletedToast())
}

func (a *app) openWalkingMergeModal() {
	a.walkingMergeOpen = true
	a.walkingMergeSubject = ""
	for _, s := range a.subjects {
		if s.Enabled && s.Assessed && s.Key != "total" {
			a.walkingMergeSubject = a.subjectName(s.Key, s.Name)
			if s.Key == "politics" {
				break
			}
		}
	}
	a.walkingMergeLeadChoice = ""
	a.walkingMergeMemberChoice = ""
	if len(a.classes) > 0 {
		a.walkingMergeLeadChoice = a.classes[0].Name
		if len(a.classes) > 1 {
			a.walkingMergeMemberChoice = a.classes[1].Name
		} else {
			a.walkingMergeMemberChoice = a.classes[0].Name
		}
	}
	a.walkingMergeNote = ""
	a.walkingMergeError = ""
}

func (a *app) walkingMergeModal(p uiPalette) {
	cohort := a.selectedCohort()
	stage := a.selectedStage()
	t := p.theme
	modal(&a.walkingMergeOpen, modalProps{
		Key:        "walking-merge",
		Title:      locales.CohortWalkingMergeModalTitle(),
		OkText:     locales.Save(),
		CancelText: locales.PlanCancel(),
		OnOk: func() {
			if cohort == nil || stage == nil {
				return
			}
			var leadID, memberID int64
			for _, cls := range a.classes {
				if cls.Name == a.walkingMergeLeadChoice {
					leadID = cls.ID
				}
				if cls.Name == a.walkingMergeMemberChoice {
					memberID = cls.ID
				}
			}
			if leadID == memberID {
				a.walkingMergeError = locales.CohortWalkingMergeSameClassErr()
				a.walkingMergeOpen = true
				a.bump()
				return
			}
			subjKey := a.walkingMergeSubject
			for _, s := range a.subjects {
				if a.subjectName(s.Key, s.Name) == a.walkingMergeSubject {
					subjKey = s.Key
					break
				}
			}
			if _, err := a.store.UpsertCohortWalkingMerge(context.Background(), cohort.ID, stage.GradeLevel,
				subjKey, leadID, memberID, a.walkingMergeNote); err != nil {
				a.walkingMergeError = err.Error()
				a.walkingMergeOpen = true
				a.bump()
				return
			}
			a.walkingMergeOpen = false
			a.walkingMergeError = ""
			a.reloadCohorts(context.Background())
			a.notifyMain(locales.CohortWalkingMergeSavedToast())
			a.bump()
		},
		OnClose: func() {
			a.walkingMergeError = ""
			a.bump()
		},
	}, func() {
		ui.Column().Style(style.Width(style.Fill), style.Gap(t.Space(3))).Children(func() {
			subjLabels := make([]string, 0, len(a.subjects))
			for _, s := range a.subjects {
				if s.Enabled && s.Assessed && s.Key != "total" {
					subjLabels = append(subjLabels, a.subjectName(s.Key, s.Name))
				}
			}
			if a.walkingMergeSubject == "" && len(subjLabels) > 0 {
				a.walkingMergeSubject = subjLabels[0]
			}
			classLabels := make([]string, 0, len(a.classes))
			for _, cls := range a.classes {
				classLabels = append(classLabels, cls.Name)
			}
			a.dialogForm(func() {
				a.dialogField("wm-subj", locales.GroupSubject(), "", func() {
					selectField("wm-subj-sel", &a.walkingMergeSubject, subjLabels, locales.GroupSubject())
				})
				a.dialogField("wm-lead", locales.CohortWalkingMergeLeadClass(), "", func() {
					selectField("wm-lead-sel", &a.walkingMergeLeadChoice, classLabels, locales.CohortWalkingMergeLeadClass())
				})
				a.dialogField("wm-member", locales.CohortWalkingMergeMemberClass(), "", func() {
					selectField("wm-member-sel", &a.walkingMergeMemberChoice, classLabels, locales.CohortWalkingMergeMemberClass())
				})
				a.dialogField("wm-note", locales.CohortWalkingMergeNote(), "", func() {
					textField(&a.walkingMergeNote, locales.CohortWalkingMergeNote(), "")
				})
			})
			if a.walkingMergeError != "" {
				notice(p, noticeDanger, a.walkingMergeError)
			}
		})
	})
}

func (a *app) newTeacherModal(p uiPalette) {
	t := p.theme
	modal(&a.newTeacherOpen, modalProps{
		Key:        "new-teacher",
		Title:      locales.TeachersNewModalTitle(),
		OkText:     locales.TeachersNewTeacher(),
		CancelText: locales.PlanCancel(),
		OnOk: func() {
			created, err := a.store.CreateTeacher(context.Background(), store.ImportTeacher{
				TeacherNo: a.newTeacherNo,
				Name:      a.newTeacherName,
				Subject:   a.newTeacherSubject,
			})
			if err != nil {
				a.newTeacherError = err.Error()
				a.newTeacherOpen = true
				a.bump()
				return
			}
			a.newTeacherOpen = false
			a.newTeacherError = ""
			a.reloadTeacherDirectory(context.Background())
			a.reloadSchoolOverview(context.Background())
			a.notifyMain(fmt.Sprintf(locales.TeachersCreatedToast(), created.Name))
			a.bump()
		},
		OnClose: func() {
			a.newTeacherError = ""
			a.bump()
		},
	}, func() {
		ui.Column().Style(style.Width(style.Fill), style.Gap(t.Space(3))).Children(func() {
			subjLabels := make([]string, 0, len(a.subjects))
			subjMap := map[string]string{}
			chosen := ""
			for _, s := range a.subjects {
				if s.Enabled {
					lbl := a.subjectName(s.Key, s.Name)
					subjLabels = append(subjLabels, lbl)
					subjMap[lbl] = s.Key
					if s.Key == a.newTeacherSubject {
						chosen = lbl
					}
				}
			}
			if chosen == "" && len(subjLabels) > 0 {
				chosen = subjLabels[0]
				a.newTeacherSubject = subjMap[chosen]
			}
			a.dialogForm(func() {
				a.dialogField("tc-name", locales.ColumnName(), "", func() {
					textField(&a.newTeacherName, locales.ColumnName(), "")
				})
				a.dialogField("tc-subj", locales.TeacherSubject(), "", func() {
					next := chosen
					selectField("tc-subj-sel", &next, subjLabels, locales.TeacherSubject(), func() {
						if key := subjMap[next]; key != "" {
							a.newTeacherSubject = key
						}
					})
				})
				a.dialogField("tc-no", locales.TeacherNoOptional(), "", func() {
					textField(&a.newTeacherNo, locales.TeacherNoOptional(), "")
				})
			})
			if a.newTeacherError != "" {
				notice(p, noticeDanger, a.newTeacherError)
			}
		})
	})
}

func (a *app) assignmentTeacherLink(p uiPalette, key, name, occStatus string) ui.Element {
	t := p.theme
	isMulti := occStatus == store.TeacherStatusActiveMulti
	tip := name
	if isMulti {
		tip = fmt.Sprintf(locales.LabelQualifier(), name, locales.TeachersFilterActiveMulti())
	}
	return ui.ButtonBase().Key(key).Label(name).Tooltip(tip).Style(
		style.Height(t.Space(6)),
		style.Padding(0, t.Space(2)),
		style.Radius(t.Space(3)),
		style.Align(style.Center),
		style.Justify(style.Center),
		style.Cursor(style.CursorPointer),
		style.TextColor(p.ink),
		style.Background(p.fill),
		style.Hover(style.Background(p.infoSoft)),
		style.Pressed(style.Background(p.pressed)),
	).Children(func() {
		ui.Row().Style(style.Align(style.Center), style.Gap(t.Space(1))).Children(func() {
			if isMulti {
				ui.Box().Style(style.Width(6), style.Height(6), style.Radius(uiRadiusFull), style.Background(p.warning), style.NoShrink(true))
			}
			ui.Text(name).Style(style.FontSize(captionSize(t)), style.FontWeight(500), style.SingleLine(true))
			if isMulti {
				ui.Text(locales.TeachersFilterActiveMulti()).Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.SingleLine(true))
			}
			ui.Icon(iconExternalLink).Style(style.Width(16), style.Height(16))
		})
	})
}

func (a *app) teachersDirectoryPage(p uiPalette) {
	if a.teacherProfileOpen && a.selectedTeacherID > 0 {
		a.teacherProfilePage(p)
		return
	}
	t := p.theme
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Gap(t.Space(4))).Children(func() {
		pageHeading(p, locales.TeachersDirectoryTitle(), "", func() {
			plainButton(locales.TeachersEmptyImportBtn()).OnClick(func() {
				a.openDataImport(importer.KindSchoolRoster, 0, 0)
				a.bump()
			})
			labelledButton(locales.TeachersNewTeacher(), iconPlus, true).OnClick(func() {
				a.newTeacherNo = ""
				a.newTeacherName = ""
				a.newTeacherSubject = ""
				a.newTeacherError = ""
				a.newTeacherOpen = true
				a.bump()
			})
		})

		if a.dataError != "" {
			notice(p, noticeDanger, a.dataError)
		}
		if a.dataMessage != "" {
			notice(p, noticeSuccess, a.dataMessage)
		}

		querySig := ui.NewSignal(a.teacherQuery)
		ui.Row().Style(style.Width(style.Fill), style.MinHeight(controlHeight(t)), style.Wrap(true), style.Align(style.Center), style.Gap(t.Space(2))).Children(func() {
			ui.Column().Style(style.MinWidth(220), style.MaxWidth(320), style.Grow(1)).Children(func() {
				searchField(&a.teacherQuery, locales.DataSearchFaculty(), locales.SearchTeachersPlaceholder(), func() {
					querySig.Set(a.teacherQuery)
				})
			})
			occKeys := []string{
				"",
				store.TeacherStatusActiveSingle,
				store.TeacherStatusActiveMulti,
				store.TeacherStatusIdle,
				store.TeacherStatusInactive,
			}
			occLabels := []string{
				locales.TeachersFilterAll(),
				locales.TeachersFilterActiveSingle(),
				locales.TeachersFilterActiveMulti(),
				locales.TeachersFilterIdle(),
				locales.TeachersFilterInactive(),
			}
			chosenOcc := occLabels[0]
			for idx, k := range occKeys {
				if k == a.teacherOccupancyFilter {
					chosenOcc = occLabels[idx]
					break
				}
			}
			nextOcc := chosenOcc
			selectField("teachers-dir-occ", &nextOcc, occLabels, locales.TeachersOccupancyCol(), func() {
				for idx, lbl := range occLabels {
					if lbl == nextOcc {
						a.teacherOccupancyFilter = occKeys[idx]
						a.bump()
						break
					}
				}
			}).Style(style.Width(t.Space(36)))
			subjLabels := []string{locales.DataAllSubjects()}
			subjCodes := []string{""}
			chosenSubj := subjLabels[0]
			for _, s := range a.subjects {
				if !s.Enabled {
					continue
				}
				lbl := a.subjectName(s.Key, s.Name)
				subjLabels = append(subjLabels, lbl)
				subjCodes = append(subjCodes, s.Key)
				if s.Key == a.teacherSubjectFilter {
					chosenSubj = lbl
				}
			}
			nextSubj := chosenSubj
			selectField("teachers-dir-subj", &nextSubj, subjLabels, locales.DataFilterSubject(), func() {
				for idx, lbl := range subjLabels {
					if lbl == nextSubj {
						a.teacherSubjectFilter = subjCodes[idx]
						a.bump()
						break
					}
				}
			}).Style(style.Width(t.Space(40)))
		})

		ui.Dynamic(func() {
			querySig.Get()
			filtered := a.filteredTeacherOccupancy()
			if len(filtered) == 0 {
				hasFilter := strings.TrimSpace(a.teacherQuery) != "" || a.teacherOccupancyFilter != "" || a.teacherSubjectFilter != ""
				if hasFilter {
					emptyState(p, iconFaculty, locales.FilterEmptyTitle(), locales.FilterEmptyHint(), func() {
						plainButton(locales.ClearFilters()).OnClick(func() {
							a.teacherQuery = ""
							a.teacherOccupancyFilter = ""
							a.teacherSubjectFilter = ""
							a.bump()
						})
					})
					return
				}
				emptyState(p, iconFaculty, locales.FacultyEmpty(), locales.FacultyEmptyHint(), func() {
					ui.Row().Style(style.Wrap(true), style.Align(style.Center), style.Justify(style.Center), style.Gap(t.Space(2))).Children(func() {
						labelledButton(locales.TeachersEmptyImportBtn(), iconImports, true).Key("tch-empty-import").OnClick(func() {
							a.openDataImport(importer.KindSchoolRoster, 0, 0)
							a.bump()
						})
						labelledButton(locales.TeachersNewTeacher(), iconPlus, false).Key("tch-empty-new").OnClick(func() {
							a.newTeacherNo = ""
							a.newTeacherName = ""
							a.newTeacherSubject = ""
							a.newTeacherError = ""
							a.newTeacherOpen = true
							a.bump()
						})
					})
				})
				return
			}

			selSig := ui.NewSignal(a.selectedTeacherID)
			occSample := locales.TeachersFilterActiveSingle()
			if len(locales.TeachersFilterActiveMulti()) > len(occSample) {
				occSample = locales.TeachersFilterActiveMulti()
			}
			dupNames := a.duplicateTeacherNames()
			hasTeacherNo := false
			for _, occ := range a.teacherOccupancy {
				if strings.TrimSpace(occ.TeacherNo) != "" {
					hasTeacherNo = true
					break
				}
			}
			nameSample := "欧阳老师"
			if len(dupNames) > 0 {
				nameSample = "欧阳老师 · 思想政治"
			}
			columns := []ui.TableColumn{
				{Title: locales.ColumnName(), Width: tableColWidth(t.Space(28), locales.ColumnName(), nameSample, 0), Frozen: true},
			}
			if hasTeacherNo {
				columns = append(columns, ui.TableColumn{
					Title: locales.TeacherNo(),
					Width: tableColWidth(t.Space(22), locales.TeacherNo(), "T2026001", 0),
				})
			}
			columns = append(columns,
				ui.TableColumn{Title: locales.TeacherSubject(), Width: tableColWidth(t.Space(20), locales.TeacherSubject(), "思想政治", 0)},
				ui.TableColumn{Title: locales.TeachersOccupancyCol(), Width: tableColWidth(t.Space(34), locales.TeachersOccupancyCol(), occSample, t.Space(6))},
				ui.TableColumn{Title: locales.TeachersAssignmentsCol(), Width: 0},
			)
			tableSurface(p, func() {
				table := ui.Table(filtered, func(occ store.TeacherOccupancy) int64 { return occ.TeacherID }, columns, func(occ store.TeacherOccupancy, col int) {
					subjLabel := ""
					if occ.PrimarySubject != "" {
						subjLabel = a.subjectName(occ.PrimarySubject, occ.PrimarySubject)
					}
					logicalCol := col
					if !hasTeacherNo && col >= 1 {
						logicalCol = col + 1
					}
					switch logicalCol {
					case 0:
						cellText(p, teacherDisplayName(occ.Name, subjLabel, dupNames))
					case 1:
						mutedCellText(p, dashOr(occ.TeacherNo)).Style(style.FontFeatures("tnum"))
					case 2:
						cellText(p, dashOr(subjLabel))
					case 3:
						lbl, tone := a.teacherOccupancyBadge(occ.Status)
						tc := p.muted
						if tone == toneWarning {
							tc = p.warning
						} else if tone == toneSuccess {
							tc = p.inkSecondary
						}
						cellText(p, lbl).Style(style.TextColor(tc))
					case 4:
						mutedCellText(p, a.teacherDutiesSummary(occ))
					}
				}).RowHeight(tableRowHeight(t)).Select(selSig).OnActivate(func(occ store.TeacherOccupancy) {
					a.openTeacherProfile(occ.TeacherID)
					a.bump()
				}).Label(locales.TeachersDirectoryTitle()).Style(style.Grow(1), style.Shrink(1), style.MinHeight(0), style.Width(style.Fill), style.Height(style.Fill))
				table.OnChange(func() {
					if id := selSig.Peek(); id > 0 {
						a.openTeacherProfile(id)
						a.bump()
					}
				})
			})
			tableFooterBar(p, "teachers-dir-footer", func() {
				ui.Text(pluralCount(len(filtered), locales.DataRecordCountOne(), locales.DataRecordCount())).
					Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.FontFeatures("tnum"), style.SingleLine(true))
			}, nil)
		})
	})
}

func (a *app) filteredTeacherOccupancy() []store.TeacherOccupancy {
	q := strings.ToLower(strings.TrimSpace(a.teacherQuery))
	qSubj := a.subjectQuery(a.teacherQuery)
	out := make([]store.TeacherOccupancy, 0, len(a.teacherOccupancy))
	for _, occ := range a.teacherOccupancy {
		if a.teacherOccupancyFilter != "" && occ.Status != a.teacherOccupancyFilter {
			continue
		}
		if a.teacherSubjectFilter != "" && occ.PrimarySubject != a.teacherSubjectFilter {
			continue
		}
		if q != "" {
			subjLabel := strings.ToLower(a.subjectName(occ.PrimarySubject, occ.PrimarySubject))
			matched := strings.Contains(strings.ToLower(occ.Name), q) ||
				strings.Contains(strings.ToLower(occ.TeacherNo), q) ||
				strings.Contains(strings.ToLower(occ.PrimarySubject), q) ||
				strings.Contains(subjLabel, q) ||
				(qSubj != "" && strings.Contains(strings.ToLower(occ.PrimarySubject), strings.ToLower(qSubj)))
			if !matched {
				for _, alias := range occ.Aliases {
					if strings.Contains(strings.ToLower(alias), q) {
						matched = true
						break
					}
				}
			}
			if !matched {
				continue
			}
		}
		out = append(out, occ)
	}
	return out
}

func (a *app) teacherOccupancyBadge(status string) (string, badgeTone) {
	switch status {
	case store.TeacherStatusActiveSingle:
		return locales.TeachersFilterActiveSingle(), toneSuccess
	case store.TeacherStatusActiveMulti:
		return locales.TeachersFilterActiveMulti(), toneWarning
	case store.TeacherStatusIdle:
		return locales.TeachersFilterIdle(), toneAccent
	default:
		return locales.TeachersFilterInactive(), toneNeutral
	}
}

func (a *app) teacherDutiesSummary(occ store.TeacherOccupancy) string {
	if len(occ.ActiveAssignments) > 0 {
		// 按届分组聚合（如「2025级：544（班主任）、546」），避免同一届前缀重复出现多次。
		type cohortGroup struct {
			year    int
			classes []string
			seen    map[string]bool
			headSet map[string]bool
		}
		var order []int
		byYear := map[int]*cohortGroup{}
		for _, item := range occ.ActiveAssignments {
			grp := byYear[item.EnrollmentYear]
			if grp == nil {
				grp = &cohortGroup{year: item.EnrollmentYear, seen: map[string]bool{}, headSet: map[string]bool{}}
				byYear[item.EnrollmentYear] = grp
				order = append(order, item.EnrollmentYear)
			}
			clsName := item.TeachingGroupName
			if item.Role == "head_teacher" || clsName == "" {
				clsName = item.ClassName
			}
			if item.Role == "head_teacher" {
				grp.headSet[clsName] = true
			}
			if clsName != "" && !grp.seen[clsName] {
				grp.seen[clsName] = true
				grp.classes = append(grp.classes, clsName)
			}
		}
		parts := make([]string, 0, len(order))
		for _, yr := range order {
			grp := byYear[yr]
			items := make([]string, 0, len(grp.classes))
			for _, cls := range grp.classes {
				if grp.headSet[cls] {
					items = append(items, fmt.Sprintf(locales.LabelQualifier(), cls, locales.ClassHeadTeacher()))
				} else {
					items = append(items, cls)
				}
			}
			parts = append(parts, a.cohortName(yr)+" "+strings.Join(items, locales.ListSeparator()))
		}
		return strings.Join(parts, " · ")
	}
	if occ.LastRelease != nil {
		return fmt.Sprintf("%s %s", a.cohortName(occ.LastRelease.EnrollmentYear), occ.LastRelease.ClassName)
	}
	return "-"
}

func (a *app) splitPhaseModal(p uiPalette) {
	t := p.theme
	modal(&a.splitPhaseOpen, modalProps{
		Key:        "split-g1-phase",
		Title:      locales.CohortSplitPhaseTitle(),
		Width:      460,
		OkText:     locales.CohortSplitPhaseConfirm(),
		CancelText: locales.PlanCancel(),
		OnOk: func() {
			a.confirmSplitPhase()
			a.bump()
		},
		OnClose: func() {
			a.splitPhaseError = ""
			a.bump()
		},
	}, func() {
		ui.Column().Style(style.Width(style.Fill), style.Gap(t.Space(3))).Children(func() {
			ui.Text(locales.CohortSplitPhaseHint()).Style(style.FontSize(bodySize(t)), style.TextColor(p.inkSecondary), style.Pretty(true))
			a.dialogForm(func() {
				a.dialogField("split-phase-label", locales.CohortSplitPhaseLabelField(), "", func() {
					textField(&a.splitPhaseLabel, locales.CohortSplitPhaseLabelField(), locales.CohortSplitPhaseDefaultLabel(), a.bump)
				})
			})
			if a.splitPhaseError != "" {
				notice(p, noticeDanger, a.splitPhaseError)
			}
		})
	})
}
