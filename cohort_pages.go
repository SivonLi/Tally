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

	"github.com/AstraFoundry/design/packages/mygo/sunbeam"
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

	classView          int
	classDrawerOpen    bool
	classDrawerID      int64
	classDrawerOthers  bool
	classMatrixTable   ui.ListState
	walkingTargetPicks map[string]string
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

func (a *app) cohortsHubPage(c *ui.Context, p uiPalette) {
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
			a.studentProfilePage(c, p)
			return
		}
		a.cohortDetailPage(c, p)
		return
	}
	a.cohortsListPage(c, p)
}

func (a *app) cohortsListPage(c *ui.Context, p uiPalette) {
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

	scroll := ui.Scroll(c).Fill()
	maxCols := 3
	if w := scroll.Bounds().W; w > 0 && w < 880 {
		maxCols = 2
	}
	scroll.Children(func() {
		ui.Column(c).FillWidth().Gap(t.Space(4)).Children(func() {
			pageHeading(c, p, locales.NavCohorts(), "", func() {
				if labelledButton(c, locales.NewCohort(), iconPlus, true).Clicked() {
					a.cohortDangerState().pendingEnterCohort = true
					a.openNewCohort()
				}
			})

			ui.Row(c).FillWidth().Wrap().AlignItems(ui.Center).Gap(t.Space(3)).Children(func() {
				segmentedField(c, &a.cohortArchiveFilter, []string{
					locales.CohortFilterActive(),
					locales.CohortFilterGraduated(),
				}, locales.NavCohorts())
				ui.Spacer(c)
				ui.Text(c, pluralCount(len(filtered), locales.ExamCohortCountOne(), locales.ExamCohortCount())).
					FontSize(captionSize(t)).TextColor(p.muted).FontFeatures("tnum")
			})

			if a.cohortArchiveFilter == 1 {
				notice(c, p, noticeInfo, locales.CohortRestoreHint())
			}

			if len(filtered) == 0 {
				title, hint := locales.CohortEmptyActive(), locales.CohortEmptyActiveHint()
				var action func()
				if a.cohortArchiveFilter == 1 {
					title, hint = locales.CohortEmptyGraduated(), locales.CohortEmptyGraduatedHint()
				} else {
					action = func() {
						if labelledButton(c, locales.NewCohort(), iconPlus, true).Clicked() {
							a.cohortDangerState().pendingEnterCohort = true
							a.openNewCohort()
						}
					}
				}
				panel(c, p).FillWidth().Padding(t.Space(5)).Children(func() {
					emptyState(c, p, iconCohort, title, hint, action)
				})
				return
			}

			cols := min(len(filtered), maxCols)
			ui.Grid(c).FillWidth().Columns(cols).Gap(t.Space(3)).Children(func() {
				for _, cohort := range filtered {
					cohort := cohort
					a.cohortArchiveCard(c, p, cohort)
				}
			})
		})
	})
}

func (a *app) cohortArchiveCard(c *ui.Context, p uiPalette, cohort store.Cohort) {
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

	btn := ui.ButtonBase(c.Key("cohort-card-"+strconv.FormatInt(cohort.ID, 10))).
		FillWidth().Padding(t.Space(4)).Radius(sunbeam.Radius3XL).
		Background(p.panel).Border(1, p.border).Cursor(ui.CursorPointer).
		Label(title).TextColor(p.ink)
	switch {
	case btn.Pressed():
		btn.Background(p.sb.FlatFacePressed).Border(1, p.borderStrong)
	case btn.Hovered():
		btn.Background(p.panelHover).Border(1, p.borderStrong)
	}
	btn.Children(func() {
		ui.Column(c).FillWidth().Gap(t.Space(3)).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
				ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(t.Space(1)).Children(func() {
					ui.Text(c, title).FontSize(sectionSize(t)).FontWeight(600).
						TextColor(p.ink).SingleLine().Tooltip(title)
					ui.Text(c, fmt.Sprintf(locales.LabelQualifier(), a.classOfName(cohort.GraduationYear), a.academicYearLabel(cohort.CurrentAcademicYearStart))).
						FontSize(captionSize(t)).TextColor(p.muted).SingleLine()
				})
				badge(c, p, a.stageName(cohort.CurrentPhase), cardTone)
			})
			if cardCard != nil {
				ui.Row(c).FillWidth().Wrap().Gap(t.Space(4)).Children(func() {
					metricInline(c, p, uint64(cardCard.ClassCount), locales.ReadinessClasses())
					metricInline(c, p, uint64(cardCard.ActiveStudents), locales.ReadinessStudents())
					metricInline(c, p, uint64(cardCard.ExamCount), locales.CohortMetricExams())
				})
			} else if cohort.GraduatedAt != nil {
				ui.Text(c, fmt.Sprintf(locales.CohortGraduatedAtLabel(), formatTime(*cohort.GraduatedAt))).
					FontSize(captionSize(t)).TextColor(p.muted).SingleLine()
			}
		})
	})
	if btn.Clicked() {
		a.cohortDetailTab = 0
		a.openCohortDetail(cohort.ID)
	}
}

func (a *app) cohortDetailPage(c *ui.Context, p uiPalette) {
	t := p.theme
	cohort := a.selectedCohort()
	if cohort == nil {
		a.cohortDetailOpen = false
		a.cohortsListPage(c, p)
		return
	}
	cohortTitle := a.cohortName(cohort.EnrollmentYear)

	ui.Column(c).Fill().Gap(t.Space(3)).Children(func() {
		ui.Row(c).FillWidth().Wrap().AlignItems(ui.Center).Gap(t.Space(3)).Children(func() {
			ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(t.Space(1)).Children(func() {
				ui.Row(c).AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
					ui.Text(c, cohortTitle).FontSize(titleSize(t)).FontWeight(500).
						Role(ui.RoleHeading).Level(1).SingleLine()
					phaseTone := toneAccent
					if cohort.CurrentPhase == store.PhaseGraduated {
						phaseTone = toneNeutral
					}
					badge(c, p, a.stageName(cohort.CurrentPhase), phaseTone)
					if cohort.CurrentPhase != store.PhaseGraduated {
						badge(c, p, locales.CohortActive(), toneSuccess)
					}
				})
				ui.Text(c, fmt.Sprintf(locales.LabelQualifier(), a.classOfName(cohort.GraduationYear), a.academicYearLabel(cohort.CurrentAcademicYearStart))).
					FontSize(captionSize(t)).TextColor(p.muted).SingleLine()
			})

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
				selectField(c, "cohort-phase-switch", &nextLabel, labels, locales.CohortPhaseSwitcher()).
					MinWidth(220)
				if nextLabel != chosenLabel {
					for idx, lbl := range labels {
						if lbl == nextLabel {
							a.selectedStageID = ids[idx]
							a.dataClassFilter = 0
							a.baselineClassFilter = 0
							a.reloadSelectedCohort(context.Background())
							break
						}
					}
				}
			}
		})

		if cohort.CurrentPhase == store.PhaseGraduated {
			notice(c, p, noticeInfo, locales.CohortArchiveNotice())
		} else if a.selectedStage() != nil && !a.stageEditable() {
			notice(c, p, noticeInfo, locales.StageReadOnly())
		}
		a.stageReviewBanner(c, p)

		if st := a.cohortDangerState(); st.reclassifyBannerCohort == cohort.ID && a.stageEditable() {
			bannerText := fmt.Sprintf(locales.CohortReclassifyNextBanner(), formatInt(st.reclassifyStudentCount))
			panel(c, p).FillWidth().Radius(sunbeam.RadiusXL).Padding(t.Space(3), t.Space(4)).Children(func() {
				ui.Row(c).FillWidth().Wrap().AlignItems(ui.Center).Gap(t.Space(3)).Children(func() {
					ui.Text(c, bannerText).FontSize(bodySize(t)).FontWeight(500).TextColor(p.ink).
						Grow(1).Shrink(1).MinWidth(0).Pretty()
					if labelledButton(c, locales.CohortNewClass(), iconPlus, true).Clicked() {
						a.cohortDetailTab = 1
						a.newClassOpen = true
						a.newClassName = ""
						a.newClassTrack = ""
						a.newClassRoom = ""
						a.newClassError = ""
					}
					if labelledButton(c, locales.ImportStudents(), iconImports, false).Clicked() {
						a.openDataImport(importer.KindStudents, 0, cohort.ID)
					}
					if modalCloseButton(c, p.sb).Clicked() {
						st.reclassifyBannerCohort = 0
					}
				})
			})
		}

		if a.dataError != "" {
			notice(c, p, noticeDanger, a.dataError)
		}
		if a.dataMessage != "" {
			notice(c, p, noticeSuccess, a.dataMessage)
		}

		tabLabels := []string{
			locales.CohortTabOverview(),
			locales.CohortTabClasses(),
			locales.CohortTabStudents(),
			locales.CohortTabExams(),
		}
		if a.cohortDetailTab < 0 || a.cohortDetailTab >= len(tabLabels) {
			a.cohortDetailTab = 0
		}
		tabBar(c, p, "cohort-detail-tabs", &a.cohortDetailTab, tabLabels, locales.CohortTabGroupLabel())
		rule(c)

		ui.Column(c).Grow(1).Shrink(1).MinHeight(0).FillWidth().Children(func() {
			switch a.cohortDetailTab {
			case 1:
				a.cohortClassesGroupsTab(c, p, cohort)
			case 2:
				a.cohortStudentsTab(c, p, cohort)
			case 3:
				a.cohortExamsTab(c, p, cohort)
			default:
				a.cohortOverviewLifecycleTab(c, p, cohort)
			}
		})
	})
	a.cohortClassDetailDrawer(c, p, cohort)
	a.cohortDangerConfirmModals(c, p)
}

func (a *app) cohortDangerConfirmModals(c *ui.Context, p uiPalette) {
	st := a.cohortDangerState()
	delTitle := fmt.Sprintf(locales.LabelQualifier(), locales.CohortClassDeleteBtn(), st.deleteClass.Name)
	delBody := fmt.Sprintf(locales.CohortDeleteEmptyClassBody(), st.deleteClass.Name)
	if confirmDangerModal(c, p, "cohort-delete-class", &st.deleteClassOpen, delTitle,
		delBody, locales.PlanCancel(), locales.CohortClassDeleteBtn()) {
		cls := st.deleteClass
		st.deleteClass = store.SchoolClass{}
		a.deleteCohortClass(cls)
	}
	if confirmDangerModal(c, p, "cohort-clear-baselines", &a.cohortBaselineClearConfirmOpen,
		locales.CohortBaselineClearConfirmTitle(), locales.CohortBaselineClearConfirmBody(),
		locales.PlanCancel(), locales.CohortBaselineClearOverridesBtn()) {
		a.clearCohortBaselineOverrides()
	}
}

func (a *app) cohortOverviewLifecycleTab(c *ui.Context, p uiPalette, cohort *store.Cohort) {
	t := p.theme
	ui.Scroll(c.Key("cohort-tab-overview")).Fill().Children(func() {
		ui.Column(c).FillWidth().Gap(t.Space(4)).Children(func() {
			// 3年生命周期进度条（高一 → 高二 → 高三 → 高考 → 毕业归档）
			panel(c, p).FillWidth().Padding(t.Space(5)).Gap(t.Space(3)).Children(func() {
				ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
					ui.Row(c).Grow(1).Shrink(1).MinWidth(0).Children(func() {
						sectionHeading(c, p, locales.CohortLifecycleTitle(), -1)
					})
					if cohort.CurrentPhase != store.PhaseGraduated {
						if cohort.CurrentPhase == store.PhaseG1 || cohort.CurrentPhase == store.PhaseG2 {
							if labelledButton(c, locales.CohortPromoteAction(), iconArrowRight, false).Clicked() {
								a.openPromoteCohortModal(cohort)
							}
						}
						if cohort.CurrentPhase == store.PhaseG3 {
							if plainButton(c, locales.CohortGraduateAction()).Clicked() {
								a.openGraduateCohortModal(cohort)
							}
						}
					} else if cohort.GraduatedAt != nil {
						badge(c, p, fmt.Sprintf(locales.CohortGraduatedAtLabel(), formatTime(*cohort.GraduatedAt)), toneNeutral)
					}
				})

				progressVal := 0.25
				stepIdx := 0
				switch cohort.CurrentPhase {
				case store.PhaseG1:
					progressVal = 0.25
					stepIdx = 0
				case store.PhaseG2:
					progressVal = 0.50
					stepIdx = 1
				case store.PhaseG3:
					progressVal = 0.75
					stepIdx = 2
				case store.PhaseGraduated:
					progressVal = 1.0
					stepIdx = 4
				}
				progressBar(c, p, float32(progressVal*100), "")

				steps := []string{
					locales.StageG1(),
					locales.StageG2(),
					locales.StageG3(),
					locales.CohortStepGaokao(),
					locales.StageGraduated(),
				}
				ui.Row(c).FillWidth().Wrap().Gap(t.Space(2)).Children(func() {
					for i, sLabel := range steps {
						tone := toneNeutral
						if i < stepIdx {
							tone = toneSuccess
						} else if i == stepIdx {
							tone = toneAccent
						}
						badge(c, p, sLabel, tone)
					}
				})
			})

			kpiReadyBadge := func(count int) (string, badgeTone) {
				if count > 0 {
					return locales.ReadinessReady(), toneSuccess
				}
				return locales.ReadinessMissing(), toneNeutral
			}
			ui.Row(c).FillWidth().Wrap().Gap(t.Space(3)).Children(func() {
				clsBadge, clsTone := kpiReadyBadge(a.stageCounts.Classes)
				ui.Column(c).Grow(1).Shrink(1).MinWidth(t.Space(30)).Children(func() {
					if kpiCard(c, p, kpiCardProps{
						Key:       "co-kpi-classes",
						Title:     locales.ReadinessClasses(),
						Value:     formatInt(a.stageCounts.Classes),
						BadgeText: clsBadge,
						BadgeTone: clsTone,
						Clickable: true,
					}) {
						a.cohortDetailTab = 1
						a.cohortDangerState().classView = 0
					}
				})
				stuBadge, stuTone := kpiReadyBadge(a.stageCounts.Students)
				ui.Column(c).Grow(1).Shrink(1).MinWidth(t.Space(30)).Children(func() {
					if kpiCard(c, p, kpiCardProps{
						Key:       "co-kpi-students",
						Title:     locales.ReadinessStudents(),
						Value:     formatInt(a.stageCounts.Students),
						BadgeText: stuBadge,
						BadgeTone: stuTone,
						Clickable: true,
					}) {
						a.cohortDetailTab = 2
					}
				})
				tchBadge, tchTone := kpiReadyBadge(a.stageCounts.Teachers)
				ui.Column(c).Grow(1).Shrink(1).MinWidth(t.Space(30)).Children(func() {
					if kpiCard(c, p, kpiCardProps{
						Key:       "co-kpi-teachers",
						Title:     locales.ReadinessTeachers(),
						Value:     formatInt(a.stageCounts.Teachers),
						BadgeText: tchBadge,
						BadgeTone: tchTone,
						Clickable: true,
					}) {
						a.cohortDetailTab = 1
						a.cohortDangerState().classView = 1
					}
				})
				blBadge, blTone := kpiReadyBadge(a.stageCounts.Baselines)
				ui.Column(c).Grow(1).Shrink(1).MinWidth(t.Space(30)).Children(func() {
					if kpiCard(c, p, kpiCardProps{
						Key:       "co-kpi-baselines",
						Title:     locales.ReadinessBaseline(),
						Value:     formatInt(a.stageCounts.Baselines),
						BadgeText: blBadge,
						BadgeTone: blTone,
						Clickable: true,
					}) {
						a.cohortDetailTab = 1
						a.cohortDangerState().classView = 2
					}
				})
				exBadge, exTone := kpiReadyBadge(len(a.cohortExams))
				ui.Column(c).Grow(1).Shrink(1).MinWidth(t.Space(30)).Children(func() {
					if kpiCard(c, p, kpiCardProps{
						Key:       "co-kpi-exams",
						Title:     locales.CohortTabExams(),
						Value:     formatInt(len(a.cohortExams)),
						BadgeText: exBadge,
						BadgeTone: exTone,
						Clickable: true,
					}) {
						a.cohortDetailTab = 3
					}
				})
			})
		})
	})
}

func (a *app) cohortClassesGroupsTab(c *ui.Context, p uiPalette, cohort *store.Cohort) {
	t := p.theme
	editable := a.stageEditable()
	st := a.cohortDangerState()
	if st.classView < 0 || st.classView > 2 {
		st.classView = 0
	}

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

	ui.Column(c).Fill().Gap(t.Space(3)).Children(func() {
		ui.Row(c).FillWidth().Wrap().AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
			segmentedField(c, &st.classView, []string{
				locales.CohortClassViewList(),
				locales.CohortClassViewMatrix(),
				locales.CohortClassViewBaselines(),
			}, locales.CohortTabClasses())
			ui.Spacer(c)
			if st.classView == 2 {
				editBtn := plainButton(c, locales.CohortBaselineEditBtn())
				editBtn.Disabled(!editable)
				if editBtn.Clicked() {
					a.openBaselineEditModal()
				}
				impBaseBtn := plainButton(c, locales.ImportBaselinesOverrideBtn())
				impBaseBtn.Disabled(a.dataBusy || !editable)
				if impBaseBtn.Clicked() {
					a.openDataImport(importer.KindBaselines, 0, cohort.ID)
				}
				if hasOverride {
					clearBtn := plainButton(c, locales.CohortBaselineClearOverridesBtn())
					clearBtn.Disabled(!editable)
					if clearBtn.Clicked() {
						a.cohortBaselineClearConfirmOpen = true
					}
				}
			} else {
				impAssignBtn := plainButton(c, locales.ImportAssignments())
				impAssignBtn.Disabled(!editable)
				if impAssignBtn.Clicked() {
					a.openDataImport(importer.KindAssignments, 0, cohort.ID)
				}
				impClsBtn := plainButton(c, locales.ImportClasses())
				impClsBtn.Disabled(!editable)
				if impClsBtn.Clicked() {
					a.openDataImport(importer.KindClasses, 0, cohort.ID)
				}
				newBtn := labelledButton(c, locales.CohortNewClass(), iconPlus, true)
				newBtn.Disabled(!editable)
				if newBtn.Clicked() {
					a.newClassOpen = true
					a.newClassName = ""
					a.newClassTrack = ""
					a.newClassRoom = ""
					a.newClassError = ""
				}
			}
		})

		if st.classView == 2 {
			a.cohortBaselinesTab(c, p, cohort)
			return
		}

		if len(a.classes) == 0 {
			smallEmptyState(c, p, locales.CohortNoClasses())
			return
		}

		if st.classView == 1 {
			a.cohortClassAssignmentMatrix(c, p, classSubjectTeachers)
			return
		}

		ui.Scroll(c.Key("cohort-tab-classes")).Fill().Children(func() {
			ui.Column(c).FillWidth().Gap(t.Space(2)).Padding(0, 0, t.Space(2), 0).Children(func() {
				prevPhase := prevStagePhase(a.selectedStage())
				for _, cls := range a.classes {
					cls := cls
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
					row := linkRow(c.Key("cls-row-"+strconv.FormatInt(cls.ID, 10)), p, cls.Name, func() {
						ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(t.Space(0.5)).Children(func() {
							ui.Row(c).Wrap().AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
								ui.Text(c, cls.Name).FontSize(bodySize(t)).FontWeight(600).TextColor(p.ink).SingleLine()
								metaTags := make([]string, 0, 3)
								if strings.TrimSpace(cls.ClassType) != "" {
									metaTags = append(metaTags, cls.ClassType)
								}
								if cls.TrackHint != "" {
									metaTags = append(metaTags, a.trackName(cls.TrackHint, cls.TrackHint))
								}
								if strings.TrimSpace(cls.ElectiveHint) != "" {
									metaTags = append(metaTags, cls.ElectiveHint)
								}
								if len(metaTags) > 0 {
									ui.Text(c, strings.Join(metaTags, " · ")).FontSize(captionSize(t)).TextColor(p.muted).SingleLine()
								}
								if cls.WalkingHint {
									badge(c, p, locales.ClassWalkingBadge(), toneAccent)
								}
								if contLabel != "" {
									badge(c, p, fmt.Sprintf(locales.LabelQualifier(), locales.CohortClassContinuedFrom(), contLabel), toneAccent)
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
							ui.Text(c, strings.Join(subParts, " · ")).
								FontSize(captionSize(t)).TextColor(p.muted).FontFeatures("tnum").SingleLine()
						})
						ui.Icon(c, iconArrowRight).Size(15, 15).TextColor(p.muted).Shrink(0)
					})
					if row.Clicked() {
						a.openCohortClassDrawer(cls.ID)
					}
				}

				// 仅当历史库中确实存在旧版走班教学班数据时按需展示，平时为 0 时彻底不露面。
				if len(walkingGroups) > 0 {
					rule(c)
					sectionHeading(c, p, locales.CohortWalkingGroupsTitle(), len(walkingGroups))
					for _, g := range walkingGroups {
						g := g
						panel(c, p).FillWidth().Padding(t.Space(3), t.Space(4)).Children(func() {
							ui.Row(c).FillWidth().Wrap().AlignItems(ui.Center).Gap(t.Space(3)).Children(func() {
								ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(t.Space(1)).Children(func() {
									ui.Row(c).AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
										ui.Text(c, g.Name).FontSize(bodySize(t)).FontWeight(600).SingleLine()
										badge(c, p, a.subjectName(g.Subject, g.Subject), toneAccent)
									})
									ui.Text(c, fmt.Sprintf(locales.LabelQualifier(),
										fmt.Sprintf("%s %s", locales.GroupTeachers(), dashOr(g.Teachers)),
										fmt.Sprintf("%s %s", locales.GroupStudents(), formatInt(g.Students)))).
										FontSize(captionSize(t)).TextColor(p.muted).FontFeatures("tnum").SingleLine()
								})
								if plainButton(c.Key("walk-stu-"+strconv.FormatInt(g.ID, 10)), locales.CohortWalkingManageStudents()).Clicked() {
									a.openWalkingStudentsModal(g)
								}
							})
						})
					}
				}
			})
		})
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

func (a *app) cohortClassAssignmentMatrix(c *ui.Context, p uiPalette, classSubjectTeachers map[int64]map[string][]store.TeachingAssignmentRow) {
	t := p.theme
	st := a.cohortDangerState()
	subjKeys := a.coreAssignmentSubjects()
	st.classMatrixTable.RowHeight = tableRowHeight(t)
	st.classMatrixTable.Key = func(row int) any { return a.classes[row].ID }
	selected := -1
	st.classMatrixTable.Selected = &selected
	columns := []ui.TableColumn{
		{Title: locales.ColumnClass(), Width: tableColWidth(c, t.Space(18), locales.ColumnClass(), "高一10班", 0), Fixed: true},
		{Title: locales.ClassHeadTeacher(), Width: tableColWidth(c, t.Space(20), locales.ClassHeadTeacher(), "欧阳老师", 0)},
	}
	for _, sKey := range subjKeys {
		lbl := a.subjectName(sKey, sKey)
		columns = append(columns, ui.TableColumn{
			Title: lbl,
			Width: tableColWidth(c, t.Space(20), lbl, "欧阳老师", 0),
		})
	}
	tbl := ui.Table(c, &st.classMatrixTable, columns, len(a.classes), func(row, col int) {
		cls := a.classes[row]
		switch col {
		case 0:
			ui.Text(c, cls.Name).FontWeight(500).SingleLine()
		case 1:
			cellText(c, p, dashOr(cls.HeadTeacher))
		default:
			sKey := subjKeys[col-2]
			rows := classSubjectTeachers[cls.ID][sKey]
			if len(rows) == 0 {
				ui.Text(c, "-").TextColor(p.muted)
				return
			}
			names := make([]string, 0, len(rows))
			for _, r := range rows {
				names = append(names, r.TeacherName)
			}
			cellText(c, p, strings.Join(names, locales.ListSeparator()))
		}
	}).Label(locales.CohortClassViewMatrix()).Grow(1).Shrink(1).MinHeight(0).Fill()
	if tbl.Changed() && selected >= 0 && selected < len(a.classes) {
		a.openCohortClassDrawer(a.classes[selected].ID)
	}
}

func (a *app) openCohortClassDrawer(classID int64) {
	st := a.cohortDangerState()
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
}

func (a *app) cohortClassDetailDrawer(c *ui.Context, p uiPalette, cohort *store.Cohort) {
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

	var openTeacherID int64
	var revertTarget *store.BaselineRow
	var editBaselineSubj string
	var editBaselineAvg, editBaselineRatio float64

	renderSubjectRow := func(rowKey, subj string, g *store.DataTeachingGroup, m *store.BaselineSubjectMetric, showBaselineActions bool) {
		var rows []store.TeachingAssignmentRow
		if g != nil {
			rows = assignByGroup[g.ID]
		}
		ui.Column(c.Key(rowKey)).FillWidth().Gap(t.Space(0.75)).Padding(t.Space(1.5), 0).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
				ui.Text(c, a.subjectName(subj, subj)).FontSize(bodySize(t)).FontWeight(500).
					Width(t.Space(14)).Shrink(0).SingleLine()
				if len(rows) == 0 {
					ui.Text(c, locales.ReadinessMissing()).FontSize(captionSize(t)).TextColor(p.muted).
						Grow(1).Shrink(1).MinWidth(0)
				} else {
					ui.Row(c).Grow(1).Shrink(1).MinWidth(0).Wrap().AlignItems(ui.Center).Gap(t.Space(1.5)).Children(func() {
						for idx, row := range rows {
							row := row
							if idx > 0 {
								ui.Text(c, locales.ListSeparator()).FontSize(captionSize(t)).TextColor(p.muted)
							}
							tBtn := ui.ButtonBase(c.Key("drw-tch-"+strconv.FormatInt(row.ID, 10))).
								Label(row.TeacherName).Padding(t.Space(0.5), t.Space(1.5)).Radius(sunbeam.RadiusMD).
								Cursor(ui.CursorPointer)
							if tBtn.Hovered() {
								tBtn.Background(p.hover)
							}
							tBtn.Children(func() {
								ui.Text(c, row.TeacherName).FontSize(bodySize(t)).FontWeight(500).TextColor(p.info).SingleLine()
							})
							if tBtn.Clicked() {
								openTeacherID = row.TeacherID
							}
							if editable {
								rmBtn := textButton(c.Key("drw-end-"+strconv.FormatInt(row.ID, 10)), locales.CohortUnassignBtn())
								if rmBtn.Clicked() {
									a.endCohortAssignment(row.ID)
									a.notifyMain(fmt.Sprintf(locales.TeacherUnassignedToast(), row.TeacherName))
								}
							}
						}
					})
				}
				ui.Row(c).Shrink(0).AlignItems(ui.Center).Gap(t.Space(1.5)).Children(func() {
					if editable && showBaselineActions {
						blBtn := compactTableActionButton(c, p, "drw-bl-edit-"+subj, locales.CohortClassBaselineEditAction())
						if blBtn.Clicked() {
							editBaselineSubj = subj
							if m != nil {
								editBaselineAvg = m.EffectiveAvg
								editBaselineRatio = m.EffectiveRatio
							} else {
								editBaselineAvg = 0
								editBaselineRatio = 1.0
							}
						}
					}
					if editable && g != nil {
						actLbl := locales.CohortAssignBtn()
						if len(rows) > 0 {
							actLbl = locales.CohortClassChangeHead()
						}
						if plainButton(c.Key("drw-asg-"+strconv.FormatInt(g.ID, 10)), actLbl).Clicked() {
							a.openAssignTeacherModal(g.ID)
						}
					}
				})
			})
			if m != nil {
				cnt := m.ValidCount
				if cnt == 0 && m.IsOverridden {
					cnt = cls.Students
				}
				ui.Row(c).FillWidth().Wrap().AlignItems(ui.Center).Gap(t.Space(1.5)).Padding(0, 0, 0, t.Space(16)).Children(func() {
					ui.Text(c, fmt.Sprintf(locales.CohortClassBaselineMetric(),
						formatScore(m.EffectiveAvg), formatBaselineRatio(m.EffectiveRatio), formatInt(cnt))).
						FontSize(captionSize(t)).TextColor(p.muted).FontFeatures("tnum")
					if m.IsOverridden {
						badge(c, p, locales.BaselineStatusOverridden(), toneWarning)
						if editable {
							if textButton(c.Key("drw-bl-rev-"+subj), locales.CohortBaselineRevertRowBtn()).Clicked() {
								revertTarget = &store.BaselineRow{
									ClassID:   cls.ID,
									ClassName: cls.Name,
									Subject:   subj,
								}
							}
						}
					} else if len(m.MergedFromClasses) > 0 {
						badge(c, p, fmt.Sprintf(locales.BaselineStatusMergedFrom(), strings.Join(m.MergedFromClasses, locales.ListSeparator())), toneAccent)
					}
				})
			}
		})
	}

	clsCopy := *cls
	sideDrawer(c, &st.classDrawerOpen, sideDrawerProps{
		Key:      "cohort-class-detail",
		Title:    cls.Name,
		Subtitle: strings.Join(subParts, " · "),
		Width:    580,
	}, func() {
		ui.Column(c).FillWidth().Gap(t.Space(4)).Padding(0, 0, t.Space(4), 0).Children(func() {
			// 1. 班主任与入口总分概要
			ui.Column(c).FillWidth().Gap(t.Space(2)).Children(func() {
				ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(2)).
					Padding(t.Space(2.5), t.Space(3.5)).Radius(sunbeam.RadiusLG).Background(p.fill).Children(func() {
					ui.Text(c, locales.ClassHeadTeacher()).FontSize(captionSize(t)).TextColor(p.muted).Shrink(0)
					if cls.HeadTeacherID > 0 && strings.TrimSpace(cls.HeadTeacher) != "" {
						htLink := ui.ButtonBase(c.Key("drw-ht-link-"+strconv.FormatInt(cls.HeadTeacherID, 10))).
							Label(cls.HeadTeacher).Padding(t.Space(0.5), t.Space(1.5)).Radius(sunbeam.RadiusMD).
							Cursor(ui.CursorPointer)
						if htLink.Hovered() {
							htLink.Background(p.hover)
						}
						htLink.Children(func() {
							ui.Text(c, cls.HeadTeacher).FontSize(bodySize(t)).FontWeight(600).TextColor(p.info).SingleLine()
						})
						if htLink.Clicked() {
							openTeacherID = cls.HeadTeacherID
						}
						ui.Spacer(c)
					} else {
						ui.Text(c, dashOr(cls.HeadTeacher)).FontSize(bodySize(t)).FontWeight(600).TextColor(p.ink).
							Grow(1).Shrink(1).MinWidth(0).SingleLine()
					}
					htBtn := plainButton(c.Key("drw-ht-"+strconv.FormatInt(cls.ID, 10)), locales.CohortClassChangeHead())
					htBtn.Disabled(!editable)
					if htBtn.Clicked() {
						a.openHeadTeacherModal(clsCopy)
					}
				})
				if hasClassBaseline {
					if tot, ok := classBaseline.Metrics["total"]; ok && (tot.ValidCount > 0 || tot.IsOverridden) {
						cnt := tot.ValidCount
						if cnt == 0 {
							cnt = cls.Students
						}
						ui.Row(c).FillWidth().Wrap().AlignItems(ui.Center).Gap(t.Space(2)).
							Padding(t.Space(2), t.Space(3.5)).Radius(sunbeam.RadiusLG).Background(p.fill).Children(func() {
							ui.Text(c, fmt.Sprintf(locales.CohortClassEntryTotalSummary(),
								formatScore(tot.EffectiveAvg), formatBaselineRatio(tot.EffectiveRatio), formatInt(cnt))).
								FontSize(captionSize(t)).FontWeight(500).TextColor(p.inkSecondary).FontFeatures("tnum")
							if tot.IsOverridden {
								badge(c, p, locales.BaselineStatusOverridden(), toneWarning)
							}
						})
					}
				}
			})

			// 2. 任课与入口基数
			ui.Column(c).FillWidth().Gap(t.Space(1)).Children(func() {
				sectionHeading(c, p, locales.CohortClassTeachersAndBaselines(), len(coreRows))
				rule(c)
				if len(coreRows) == 0 && len(otherGroups) == 0 {
					smallEmptyState(c, p, locales.GroupsEmpty())
				} else {
					for idx, cr := range coreRows {
						if idx > 0 {
							rule(c)
						}
						renderSubjectRow("cls-drw-core-"+cr.Subject, cr.Subject, cr.Group, cr.Metric, true)
					}
					if len(otherGroups) > 0 {
						rule(c)
						collapsibleSection(c, p, "cls-drawer-other-subjects", &st.classDrawerOthers,
							fmt.Sprintf("%s (%s)", locales.CohortClassOtherSubjects(), formatInt(len(otherGroups))), func() {
								ui.Column(c).FillWidth().Gap(0).Children(func() {
									for idx, g := range otherGroups {
										g := g
										if idx > 0 {
											rule(c)
										}
										renderSubjectRow("cls-drw-grp-"+strconv.FormatInt(g.ID, 10), g.Subject, &g, nil, false)
									}
								})
							})
					}
				}
			})

			// 3. 历史走势
			ui.Column(c).FillWidth().Gap(t.Space(2)).Children(func() {
				sectionHeading(c, p, locales.CohortClassTrendBtn(), len(a.classTrendResult.Points))
				rule(c)
				if len(a.classTrendNodes) > 1 {
					ui.Row(c).FillWidth().Wrap().AlignItems(ui.Center).Gap(t.Space(1.5)).Children(func() {
						for i, n := range a.classTrendNodes {
							if i > 0 {
								ui.Icon(c, iconArrowRight).Size(12, 12).TextColor(p.muted).Shrink(0)
							}
							badge(c, p, a.stageName(n.Phase)+" "+n.Name, toneNeutral)
						}
					})
				}
				if len(a.classTrendResult.Points) == 0 {
					smallEmptyState(c, p, locales.CohortClassTrendNoData())
				} else {
					for idx, pt := range a.classTrendResult.Points {
						if idx > 0 {
							rule(c)
						}
						ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(2)).Padding(t.Space(1.5), 0).Children(func() {
							ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(t.Space(0.5)).Children(func() {
								ui.Text(c, pt.ExamName).FontSize(bodySize(t)).FontWeight(500).SingleLine()
								ui.Text(c, pt.ExamDate).FontSize(captionSize(t)).TextColor(p.muted).FontFeatures("tnum")
							})
							ui.Textf(c, "%s %s", locales.AnalysisCompletionScore(), formatScore(pt.CompletionScore)).
								FontSize(bodySize(t)).FontWeight(600).FontFeatures("tnum").Shrink(0)
						})
					}
				}
			})
		})
	}, func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
			delBtn := dangerButton(c.Key("drw-del-"+strconv.FormatInt(cls.ID, 10)), locales.CohortClassDeleteBtn())
			delBtn.Disabled(!editable || cls.Students > 0)
			if cls.Students > 0 {
				delBtn.Tooltip(locales.CohortDeleteClassDisabledHint())
			}
			if delBtn.Clicked() {
				st.classDrawerOpen = false
				st.deleteClass = clsCopy
				st.deleteClassOpen = true
			}
			ui.Spacer(c)
			if plainButton(c, locales.Close()).Clicked() {
				st.classDrawerOpen = false
			}
		})
	})

	if openTeacherID > 0 {
		st.classDrawerOpen = false
		a.openTeacherProfileFromCohort(openTeacherID, cohort.ID)
	} else if editBaselineSubj != "" {
		a.openBaselineEditForClassSubject(clsCopy.Name, editBaselineSubj, editBaselineAvg, editBaselineRatio)
	} else if revertTarget != nil {
		a.deleteBaselineOverride(*revertTarget)
	}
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

func (a *app) cohortStudentsTab(c *ui.Context, p uiPalette, cohort *store.Cohort) {
	t := p.theme
	editable := a.stageEditable()
	ui.Column(c).Fill().Gap(t.Space(3)).Children(func() {
		ui.Row(c).FillWidth().Wrap().AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
			ui.Spacer(c)
			impBtn := plainButton(c, locales.ImportStudents())
			impBtn.Disabled(a.dataBusy || !editable)
			if impBtn.Clicked() {
				a.openDataImport(importer.KindStudents, 0, cohort.ID)
			}
			addBtn := labelledButton(c, locales.CohortNewStudent(), iconPlus, len(a.students) > 0)
			addBtn.Disabled(!editable)
			if addBtn.Clicked() {
				a.newStudentOpen = true
				a.newStudentNo = ""
				a.newStudentName = ""
				a.newStudentClassChoice = ""
				a.newStudentTrackChoice = ""
				a.newStudentEntryTotal = 0
				a.newStudentError = ""
			}
		})
		a.cohortStudentsRosterSubTab(c, p, cohort)
	})
}

func cohortStudentColumns(c *ui.Context, t ui.Theme, hasStudentNo bool) []ui.TableColumn {
	cols := make([]ui.TableColumn, 0, 7)
	if hasStudentNo {
		cols = append(cols, ui.TableColumn{
			Title: locales.ColumnStudentNo(),
			Width: tableColWidth(c, t.Space(22), locales.ColumnStudentNo(), "20260001", 0),
		})
	}
	cols = append(cols,
		ui.TableColumn{Title: locales.ColumnName(), Width: tableColWidth(c, t.Space(24), locales.ColumnName(), "欧阳同学", 0)},
		ui.TableColumn{Title: locales.ColumnClass(), Width: tableColWidth(c, t.Space(22), locales.ColumnClass(), "高三(12)班", 0)},
		ui.TableColumn{Title: locales.ImportFieldElective(), Width: tableColWidth(c, t.Space(24), locales.ImportFieldElective(), "物化生", 0)},
		ui.TableColumn{Title: locales.StudentColLangStatus(), Width: tableColWidth(c, t.Space(28), locales.StudentColLangStatus(), "英语 · 已退学", 0)},
		ui.TableColumn{Title: locales.StudentProfileEntryTotal(), Width: tableColWidth(c, t.Space(22), locales.StudentProfileEntryTotal(), "750.0", 0), Align: ui.End},
		ui.TableColumn{Title: locales.StudentColNote(), Width: 0},
	)
	return cols
}

func (a *app) cohortStudentsRosterSubTab(c *ui.Context, p uiPalette, cohort *store.Cohort) {
	t := p.theme
	editable := a.stageEditable()
	a.studentFilters(c, p)
	if len(a.students) == 0 {
		hasFilter := strings.TrimSpace(a.dataQuery) != "" || a.dataClassFilter != 0 ||
			a.dataTrackFilter != "" || a.dataStatusFilter != ""
		if hasFilter {
			emptyState(c, p, iconStudents, locales.FilterEmptyTitle(), locales.FilterEmptyHint(), func() {
				if plainButton(c, locales.ClearFilters()).Clicked() {
					a.dataQuery = ""
					a.dataClassFilter = 0
					a.dataTrackFilter = ""
					a.dataStatusFilter = ""
					a.studentPage = 0
					a.reloadStudents(context.Background())
				}
			})
			return
		}
		emptyState(c, p, iconStudents, locales.StudentsEmpty(), locales.StudentsEmptyHint(), func() {
			btn := labelledButton(c, locales.ImportStudents(), iconImports, true)
			btn.Disabled(a.dataBusy || !editable)
			if btn.Clicked() {
				a.openDataImport(importer.KindStudents, 0, cohort.ID)
			}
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
	a.studentTable.RowHeight = tableRowHeight(t)
	selected := -1
	for index, student := range a.students {
		if student.ID == a.selectedStudentID {
			selected = index
			break
		}
	}
	a.studentTable.Selected = &selected
	a.studentTable.Key = func(row int) any { return a.students[row].ID }
	table := ui.Table(c, &a.studentTable, cohortStudentColumns(c, t, hasStudentNo), len(a.students), func(row, col int) {
		student := a.students[row]
		logicalCol := col
		if !hasStudentNo {
			logicalCol = col + 1
		}
		switch logicalCol {
		case 0:
			cellText(c, p, student.StudentNo).FontFeatures("tnum")
		case 1:
			cellText(c, p, student.Name)
		case 2:
			cellText(c, p, student.ClassName)
		case 3:
			electiveText := strings.TrimSpace(student.Elective)
			if electiveText == "" {
				electiveText = a.trackName(student.Track, student.Track)
			}
			cellText(c, p, electiveText)
		case 4:
			lang := a.studentForeignLangName(student.ForeignLang)
			stName := a.statusName(student.Status)
			cellText(c, p, fmt.Sprintf(locales.LabelQualifier(), lang, stName))
		case 5:
			if student.TotalScore == nil {
				ui.Text(c, "-").TextColor(p.muted)
			} else {
				ui.Text(c, formatScore(*student.TotalScore)).FontFeatures("tnum")
			}
		case 6:
			noEntry := student.TotalScore == nil && len(student.EntryScores) == 0
			noteText := strings.TrimSpace(student.Note)
			switch {
			case noEntry && noteText != "":
				ui.Row(c).AlignItems(ui.Center).Gap(t.Space(1.5)).Children(func() {
					badge(c, p, locales.StudentNoEntryScoreBadge(), toneWarning)
					cellText(c, p, noteText)
				})
			case noEntry:
				badge(c, p, locales.StudentNoEntryScoreBadge(), toneWarning)
			default:
				mutedCellText(c, p, noteText)
			}
		}
	}).Label(locales.NavStudents()).Grow(1).Shrink(1).MinHeight(0).Fill()
	if table.Changed() && selected >= 0 {
		a.openStudentProfile(a.students[selected].ID)
	}
	paginationBar(c, p, "cohort-students", &a.studentPage, &a.studentPageSize, a.studentsTotal, func() {
		a.selectedStudentID = 0
		a.reloadStudents(context.Background())
	})
}

func (a *app) cohortAssignmentsTab(c *ui.Context, p uiPalette, cohort *store.Cohort) {
	t := p.theme
	editable := a.stageEditable()
	ui.Scroll(c.Key("cohort-tab-assignments")).Fill().Children(func() {
		ui.Column(c).FillWidth().Gap(t.Space(5)).Children(func() {
			ui.Row(c).FillWidth().Wrap().AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
				sectionHeading(c, p, locales.CohortAssignAdminTitle(), len(a.cohortAssignments))
				ui.Spacer(c)
				impBtn := plainButton(c, locales.ImportAssignments())
				impBtn.Disabled(!editable)
				if impBtn.Clicked() {
					a.openDataImport(importer.KindAssignments, 0, cohort.ID)
				}
				assignBtn := labelledButton(c, locales.CohortAssignBtn(), iconPlus, true)
				assignBtn.Disabled(!editable || len(a.teachingGroups) == 0)
				if assignBtn.Clicked() {
					a.openAssignTeacherModal(0)
				}
			})

			if len(a.classes) == 0 {
				emptyState(c, p, iconGroups, locales.CohortNoClasses(), locales.CohortEmptyClassHint(), func() {
					if labelledButton(c, locales.CohortTabClasses(), iconArrowRight, true).Clicked() {
						a.cohortDetailTab = 1
					}
				})
				return
			}
			if len(a.teachingGroups) == 0 {
				smallEmptyState(c, p, locales.GroupsEmpty())
				return
			}

			// 行政班 × 学科矩阵（展示常规教学班及其当前任课教师）
			occStatusByID := make(map[int64]string, len(a.teacherOccupancy))
			for _, occ := range a.teacherOccupancy {
				occStatusByID[occ.TeacherID] = occ.Status
			}
			assignByGroup := map[int64][]store.TeachingAssignmentRow{}
			for _, row := range a.cohortAssignments {
				assignByGroup[row.TeachingGroupID] = append(assignByGroup[row.TeachingGroupID], row)
			}

			var adminGroups []store.DataTeachingGroup
			var walkGroups []store.DataTeachingGroup
			for _, g := range a.teachingGroups {
				if g.Kind == "walking" {
					walkGroups = append(walkGroups, g)
				} else {
					adminGroups = append(adminGroups, g)
				}
			}

			for _, g := range adminGroups {
				g := g
				rows := assignByGroup[g.ID]
				panel(c, p).FillWidth().Padding(t.Space(3), t.Space(4)).Children(func() {
					ui.Row(c).FillWidth().Wrap().AlignItems(ui.Center).Gap(t.Space(3)).Children(func() {
						ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(1).Children(func() {
							ui.Row(c).AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
								ui.Text(c, dashOr(g.ClassNames)).FontSize(bodySize(t)).FontWeight(600).SingleLine()
								badge(c, p, a.subjectName(g.Subject, g.Subject), toneAccent)
							})
							if len(rows) > 0 {
								ui.Row(c).Wrap().AlignItems(ui.Center).Gap(t.Space(1.5)).Children(func() {
									for _, ar := range rows {
										ar := ar
										if a.assignmentTeacherLink(c, p, "assign-t-"+strconv.FormatInt(ar.ID, 10), ar.TeacherName, occStatusByID[ar.TeacherID]).Clicked() {
											a.openTeacherProfileFromCohort(ar.TeacherID, cohort.ID)
										}
									}
								})
							} else {
								ui.Text(c, dashOr(g.Teachers)).FontSize(captionSize(t)).TextColor(p.muted).SingleLine()
							}
						})
						ui.Row(c).Wrap().Shrink(0).AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
							for _, ar := range rows {
								ar := ar
								relBtn := plainButton(c.Key("unassign-"+strconv.FormatInt(ar.ID, 10)),
									fmt.Sprintf(locales.LabelQualifier(), locales.CohortUnassignBtn(), ar.TeacherName))
								relBtn.Disabled(!editable)
								if relBtn.Clicked() {
									a.endCohortAssignment(ar.ID)
									a.notifyMain(fmt.Sprintf(locales.TeacherUnassignedToast(), ar.TeacherName))
								}
							}
							addBtn := plainButton(c.Key("assign-grp-"+strconv.FormatInt(g.ID, 10)), locales.CohortAssignBtn())
							addBtn.Disabled(!editable)
							if addBtn.Clicked() {
								a.openAssignTeacherModal(g.ID)
							}
						})
					})
				})
			}

			if len(walkGroups) > 0 {
				rule(c)
				sectionHeading(c, p, locales.CohortAssignWalkingTitle(), len(walkGroups))
				for _, g := range walkGroups {
					g := g
					rows := assignByGroup[g.ID]
					panel(c, p).FillWidth().Padding(t.Space(3), t.Space(4)).Children(func() {
						ui.Row(c).FillWidth().Wrap().AlignItems(ui.Center).Gap(t.Space(3)).Children(func() {
							ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(1).Children(func() {
								ui.Row(c).AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
									ui.Text(c, g.Name).FontSize(bodySize(t)).FontWeight(600).SingleLine()
									badge(c, p, a.subjectName(g.Subject, g.Subject), toneAccent)
								})
								if len(rows) > 0 {
									ui.Row(c).Wrap().AlignItems(ui.Center).Gap(t.Space(1.5)).Children(func() {
										for _, ar := range rows {
											ar := ar
											if a.assignmentTeacherLink(c, p, "assign-wt-"+strconv.FormatInt(ar.ID, 10), ar.TeacherName, occStatusByID[ar.TeacherID]).Clicked() {
												a.openTeacherProfileFromCohort(ar.TeacherID, cohort.ID)
											}
										}
									})
								} else {
									ui.Text(c, dashOr(g.Teachers)).FontSize(captionSize(t)).TextColor(p.muted).SingleLine()
								}
							})
							ui.Row(c).Wrap().Shrink(0).AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
								for _, ar := range rows {
									ar := ar
									relBtn := plainButton(c.Key("unassign-w-"+strconv.FormatInt(ar.ID, 10)),
										fmt.Sprintf(locales.LabelQualifier(), locales.CohortUnassignBtn(), ar.TeacherName))
									relBtn.Disabled(!editable)
									if relBtn.Clicked() {
										a.endCohortAssignment(ar.ID)
										a.notifyMain(fmt.Sprintf(locales.TeacherUnassignedToast(), ar.TeacherName))
									}
								}
								addBtn := plainButton(c.Key("assign-wgrp-"+strconv.FormatInt(g.ID, 10)), locales.CohortAssignBtn())
								addBtn.Disabled(!editable)
								if addBtn.Clicked() {
									a.openAssignTeacherModal(g.ID)
								}
							})
						})
					})
				}
			}
		})
	})
}

func compactTableActionButton(c *ui.Context, p uiPalette, key, label string) ui.Element {
	t := p.theme
	btn := ui.ButtonBase(c.Key(key)).Height(t.Space(7)).Padding(0, t.Space(2.5)).
		Radius(sunbeam.RadiusFull).Center().Cursor(ui.CursorPointer).
		Label(label).Tooltip(label).TextColor(p.ink)
	switch {
	case btn.IsDisabled():
		btn.DimDisabled(false).Background(p.fill).Border(1, ui.Transparent).
			TextColor(p.muted).Cursor(ui.CursorNotAllowed)
	case btn.Pressed():
		btn.Background(p.sb.FlatFacePressed).Border(1, p.borderStrong)
	case btn.Hovered():
		btn.Background(p.hover).Border(1, p.border)
	default:
		btn.Background(p.fill).Border(1, p.border)
	}
	btn.Children(func() {
		ui.Text(c, label).FontSize(captionSize(t)).FontWeight(500).SingleLine()
	})
	applyButtonPress(btn)
	return btn
}

func (a *app) cohortBaselinesTab(c *ui.Context, p uiPalette, cohort *store.Cohort) {
	t := p.theme
	editable := a.stageEditable()
	ui.Scroll(c.Key("cohort-tab-baselines")).Fill().Children(func() {
		ui.Column(c).FillWidth().Gap(t.Space(3)).Children(func() {
			if sum := a.cohortBaselineSummary; a.cohortBaselineSummaryLoaded {
				if sum.ValidStudents > 0 {
					ui.Row(c).FillWidth().Wrap().AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
						ui.Text(c, fmt.Sprintf(locales.CohortBaselineAutoSourceCaption(), formatInt(sum.ValidStudents))).
							FontSize(captionSize(t)).TextColor(p.muted).FontFeatures("tnum")
					})
				}
				if len(sum.MissingStudents) > 0 || len(sum.ElectiveWarnings) > 0 {
					panel(c, p).FillWidth().Radius(sunbeam.RadiusXL).Padding(t.Space(2.5), t.Space(3.5)).Gap(t.Space(1.5)).Children(func() {
						if len(sum.MissingStudents) > 0 {
							limit := len(sum.MissingStudents)
							if !a.cohortBaselineMissingExpanded && limit > 5 {
								limit = 5
							}
							names := make([]string, 0, limit)
							for i := 0; i < limit; i++ {
								ms := sum.MissingStudents[i]
								names = append(names, strings.TrimSpace(ms.ClassName+" "+ms.Name))
							}
							msg := fmt.Sprintf(locales.CohortBaselineMissingNotice(), formatInt(len(sum.MissingStudents)), strings.Join(names, locales.ListSeparator()))
							ui.Row(c).FillWidth().Wrap().AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
								ui.Icon(c, iconAlert).Size(iconSizeSM, iconSizeSM).TextColor(p.warning).Shrink(0)
								ui.Text(c, msg).FontSize(captionSize(t)).TextColor(p.ink).Grow(1).Shrink(1).MinWidth(0).Pretty()
								if len(sum.MissingStudents) > 5 {
									toggleLabel := fmt.Sprintf(locales.CohortBaselineMissingExpand(), formatInt(len(sum.MissingStudents)))
									if a.cohortBaselineMissingExpanded {
										toggleLabel = locales.CohortBaselineMissingCollapse()
									}
									if textButton(c.Key("bl-missing-toggle"), toggleLabel).Clicked() {
										a.cohortBaselineMissingExpanded = !a.cohortBaselineMissingExpanded
									}
								}
							})
						}
						if len(sum.MissingStudents) > 0 && len(sum.ElectiveWarnings) > 0 {
							rule(c)
						}
						if len(sum.ElectiveWarnings) > 0 {
							parts := make([]string, 0, len(sum.ElectiveWarnings))
							for _, w := range sum.ElectiveWarnings {
								parts = append(parts, fmt.Sprintf(locales.CohortBaselineElectiveMismatch(),
									w.ClassName, w.ClassElectiveHint, w.DominantStudentElective,
									formatInt(w.MismatchCount), formatInt(w.TotalCount)))
							}
							ui.Row(c).FillWidth().AlignItems(ui.Start).Gap(t.Space(2)).Children(func() {
								ui.Icon(c, iconAlert).Size(iconSizeSM, iconSizeSM).TextColor(p.warning).Shrink(0)
								ui.Text(c, strings.Join(parts, "\n")).FontSize(captionSize(t)).TextColor(p.inkSecondary).Grow(1).Shrink(1).MinWidth(0).Pretty()
							})
						}
					})
				}
				if len(sum.WalkingBuckets) > 0 || len(sum.ActiveMerges) > 0 {
					type walkingAutoMatch struct {
						Bucket      store.DetectedWalkingBucket
						Subject     string
						MergedTo    string
						Suggested   *store.SchoolClass
						TargetNames []string
						TargetByLbl map[string]int64
					}
					mergedMap := map[string]string{}
					for _, m := range sum.ActiveMerges {
						mergedMap[fmt.Sprintf("%d:%s", m.MemberClassID, m.Subject)] = m.LeadClassName
					}
					var matches []walkingAutoMatch
					pendingSuggestions := 0
					for _, b := range sum.WalkingBuckets {
						diffSubjs := electiveDiffSubjects(b.StudentElective, b.MainElective)
						for _, subj := range diffSubjs {
							key := fmt.Sprintf("%d:%s", b.ClassID, subj)
							item := walkingAutoMatch{
								Bucket:      b,
								Subject:     subj,
								MergedTo:    mergedMap[key],
								TargetByLbl: map[string]int64{},
							}
							if item.MergedTo == "" {
								if sug, ok := a.suggestWalkingTargetClass(b.ClassID, subj); ok {
									cp := sug
									item.Suggested = &cp
									pendingSuggestions++
								}
								for _, cls := range a.classes {
									if cls.ID == b.ClassID {
										continue
									}
									if electiveIncludesSubject(cls.ElectiveHint, subj) {
										item.TargetNames = append(item.TargetNames, cls.Name)
										item.TargetByLbl[cls.Name] = cls.ID
									}
								}
								if len(item.TargetNames) == 0 {
									for _, cls := range a.classes {
										if cls.ID == b.ClassID {
											continue
										}
										item.TargetNames = append(item.TargetNames, cls.Name)
										item.TargetByLbl[cls.Name] = cls.ID
									}
								}
							}
							matches = append(matches, item)
						}
					}

					walkCard := panel(c.Key("cohort-walking-panel"), p).FillWidth().Padding(t.Space(3), t.Space(4)).Gap(t.Space(2.5))
					walkOpen := ui.Local(walkCard, "open", func() bool {
						return len(sum.WalkingBuckets) <= 4
					})
					var applyAllSuggestions bool
					var applySingle *walkingAutoMatch
					var applySingleTargetID int64
					walkCard.Children(func() {
						ui.Row(c).FillWidth().Wrap().AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
							ui.Row(c).Grow(1).Shrink(1).MinWidth(0).Children(func() {
								sectionHeading(c, p, locales.CohortBaselineWalkingPanelTitle(), len(sum.WalkingBuckets)+len(sum.ActiveMerges))
							})
							if pendingSuggestions > 0 && editable {
								if plainButton(c.Key("walk-apply-all"), fmt.Sprintf(locales.CohortWalkingMatchAll(), formatInt(pendingSuggestions))).Clicked() {
									applyAllSuggestions = true
								}
							}
							toggleLbl := locales.CohortBaselineMissingCollapse()
							if !*walkOpen {
								toggleLbl = fmt.Sprintf(locales.CohortBaselineMissingExpand(), formatInt(len(sum.WalkingBuckets)+len(sum.ActiveMerges)))
							}
							if textButton(c.Key("toggle-walking-panel"), toggleLbl).Clicked() {
								*walkOpen = !*walkOpen
							}
							addMergeBtn := labelledButton(c.Key("add-walking-merge"), locales.CohortWalkingMergeAddBtn(), iconPlus, false)
							addMergeBtn.Disabled(!editable || len(a.classes) < 2)
							if addMergeBtn.Clicked() {
								a.openWalkingMergeModal()
							}
						})
						if *walkOpen {
							if len(matches) > 0 {
								st := a.cohortDangerState()
								if st.walkingTargetPicks == nil {
									st.walkingTargetPicks = map[string]string{}
								}
								ui.Column(c).FillWidth().Gap(t.Space(1.5)).Children(func() {
									for idx, item := range matches {
										item := item
										if idx > 0 {
											rule(c)
										}
										pickKey := fmt.Sprintf("%d:%s", item.Bucket.ClassID, item.Subject)
										ui.Row(c).FillWidth().Wrap().AlignItems(ui.Center).Gap(t.Space(2)).Padding(t.Space(1), 0).Children(func() {
											badge(c, p, a.subjectName(item.Subject, item.Subject), toneAccent)
											lbl := fmt.Sprintf(locales.CohortBaselineWalkingBucketItem(),
												item.Bucket.ClassName, item.Bucket.StudentElective, formatInt(item.Bucket.TotalCount), item.Bucket.MainElective)
											ui.Text(c, lbl).FontSize(captionSize(t)).TextColor(p.ink).Grow(1).Shrink(1).MinWidth(0)
											if item.MergedTo != "" {
												badge(c, p, fmt.Sprintf(locales.CohortWalkingMatchedBadge(), item.MergedTo), toneSuccess)
											} else if editable {
												if item.Suggested != nil {
													badge(c, p, fmt.Sprintf(locales.CohortWalkingSuggestedTarget(), item.Suggested.Name), toneAccent)
													if compactTableActionButton(c, p, "walk-sug-"+pickKey, locales.CohortWalkingMatchApply()).Clicked() {
														cp := item
														applySingle = &cp
														applySingleTargetID = item.Suggested.ID
													}
												} else if len(item.TargetNames) > 0 {
													chosen := st.walkingTargetPicks[pickKey]
													if chosen == "" {
														chosen = item.TargetNames[0]
														st.walkingTargetPicks[pickKey] = chosen
													}
													next := chosen
													selectField(c, "walk-pick-"+pickKey, &next, item.TargetNames, locales.CohortWalkingNoSuggestion()).Width(t.Space(28))
													st.walkingTargetPicks[pickKey] = next
													if compactTableActionButton(c, p, "walk-man-"+pickKey, locales.CohortWalkingMatchApply()).Clicked() {
														if tid := item.TargetByLbl[next]; tid > 0 {
															cp := item
															applySingle = &cp
															applySingleTargetID = tid
														}
													}
												}
											}
										})
									}
								})
							} else if len(sum.WalkingBuckets) > 0 {
								ui.Row(c).FillWidth().Wrap().Gap(t.Space(2)).Children(func() {
									for _, b := range sum.WalkingBuckets {
										lbl := fmt.Sprintf(locales.CohortBaselineWalkingBucketItem(),
											b.ClassName, b.StudentElective, formatInt(b.TotalCount), b.MainElective)
										badge(c, p, lbl, toneNeutral)
									}
								})
							}
							if len(sum.ActiveMerges) > 0 {
								var deleteMergeID int64
								ui.Column(c).FillWidth().Gap(t.Space(1.5)).Children(func() {
									for idx, m := range sum.ActiveMerges {
										m := m
										if idx > 0 {
											rule(c)
										}
										ui.Row(c).FillWidth().Wrap().AlignItems(ui.Center).Gap(t.Space(2)).Padding(t.Space(1), 0).Children(func() {
											badge(c, p, a.subjectName(m.Subject, m.Subject), toneAccent)
											ui.Text(c, fmt.Sprintf(locales.CohortWalkingMergeRuleLabel(), m.MemberClassName, m.LeadClassName)).
												FontSize(bodySize(t)).FontWeight(500).TextColor(p.ink)
											if strings.TrimSpace(m.Note) != "" {
												ui.Text(c, m.Note).FontSize(captionSize(t)).TextColor(p.muted).
													Grow(1).Shrink(1).MinWidth(0).Pretty()
											} else {
												ui.Spacer(c)
											}
											rmBtn := dangerIconButton(c.Key("rm-walk-merge-"+strconv.FormatInt(m.ID, 10)), iconTrash,
												fmt.Sprintf("%s %s %s", locales.CohortWalkingMergeDeleteBtn(), m.MemberClassName, a.subjectName(m.Subject, m.Subject)))
											rmBtn.Disabled(!editable)
											if rmBtn.Clicked() {
												deleteMergeID = m.ID
											}
										})
									}
								})
								if deleteMergeID > 0 {
									a.deleteCohortWalkingMerge(deleteMergeID)
								}
							}
						}
					})
					if applyAllSuggestions && cohort != nil && a.store != nil {
						phase := cohort.CurrentPhase
						if stg := a.selectedStage(); stg != nil && stg.GradeLevel != "" {
							phase = stg.GradeLevel
						}
						applied := 0
						for _, item := range matches {
							if item.MergedTo == "" && item.Suggested != nil {
								if _, err := a.store.UpsertCohortWalkingMerge(context.Background(), cohort.ID, phase,
									item.Subject, item.Suggested.ID, item.Bucket.ClassID, locales.CohortWalkingAutoMatchTitle()); err == nil {
									applied++
								}
							}
						}
						if applied > 0 {
							a.reloadSelectedCohort(context.Background())
							a.notifyMain(locales.CohortWalkingMergeSavedToast())
						}
					} else if applySingle != nil && applySingleTargetID > 0 && cohort != nil && a.store != nil {
						phase := cohort.CurrentPhase
						if stg := a.selectedStage(); stg != nil && stg.GradeLevel != "" {
							phase = stg.GradeLevel
						}
						if _, err := a.store.UpsertCohortWalkingMerge(context.Background(), cohort.ID, phase,
							applySingle.Subject, applySingleTargetID, applySingle.Bucket.ClassID, locales.CohortWalkingAutoMatchTitle()); err != nil {
							a.dataError = err.Error()
						} else {
							a.reloadSelectedCohort(context.Background())
							a.notifyMain(locales.CohortWalkingMergeSavedToast())
						}
					}
				}
			}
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
				emptyState(c, p, iconBaseline, locales.BaselineEmpty(), locales.BaselineEmptyHint(), func() {
					ui.Row(c).Wrap().Justify(ui.Center).Gap(t.Space(2)).Children(func() {
						btn := labelledButton(c, locales.ImportStudents(), iconImports, true)
						btn.Disabled(a.dataBusy || !editable)
						if btn.Clicked() {
							a.openDataImport(importer.KindStudents, 0, cohort.ID)
						}
						ovBtn := plainButton(c, locales.ImportBaselinesOverrideBtn())
						ovBtn.Disabled(a.dataBusy || !editable)
						if ovBtn.Clicked() {
							a.openDataImport(importer.KindBaselines, 0, cohort.ID)
						}
					})
				})
				return
			}

			queryLower := strings.ToLower(strings.TrimSpace(a.baselineQuery))
			filteredClasses := make([]store.BaselineClassSummary, 0, len(allClasses))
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
				filteredClasses = append(filteredClasses, bc)
			}

			ui.Row(c).FillWidth().Wrap().AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
				ui.Column(c).MinWidth(220).MaxWidth(300).Grow(1).Children(func() {
					nextQuery := a.baselineQuery
					searchField(c, &nextQuery, locales.DataSearchBaseline(), locales.SearchBaselinesPlaceholder())
					if nextQuery != a.baselineQuery {
						a.baselineQuery = nextQuery
					}
				})
				ui.Text(c, locales.CohortClassBaselineMatrixHint()).
					FontSize(captionSize(t)).TextColor(p.muted).Grow(1).Shrink(1).MinWidth(0)
				ui.Text(c, fmt.Sprintf(locales.DataRecordCount(), formatInt(len(filteredClasses)))).
					FontSize(captionSize(t)).TextColor(p.muted).FontFeatures("tnum").Shrink(0)
			})

			if len(filteredClasses) == 0 {
				emptyState(c, p, iconBaseline, locales.FilterEmptyTitle(), locales.FilterEmptyHint(), func() {
					if plainButton(c, locales.ClearFilters()).Clicked() {
						a.baselineQuery = ""
						a.baselineClassFilter = 0
					}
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
			sort.Strings(extraSubjs)
			subjCols = append(subjCols, extraSubjs...)

			columns := []ui.TableColumn{
				{Title: locales.ColumnClass(), Width: tableColWidth(c, t.Space(16), locales.ColumnClass(), "高三(12)班", t.Space(2)), Fixed: true},
				{Title: locales.BaselineCount(), Width: tableColWidth(c, t.Space(14), locales.BaselineCount(), "100", t.Space(2)), Align: ui.End},
			}
			if hasTotalCol {
				columns = append(columns, ui.TableColumn{
					Title: locales.CohortClassEntryTotalLabel(),
					Width: tableColWidth(c, t.Space(28), locales.CohortClassEntryTotalLabel(), "753.9 (1.13)", t.Space(4)),
					Align: ui.End,
				})
			}
			for _, sKey := range subjCols {
				lbl := a.subjectName(sKey, sKey)
				columns = append(columns, ui.TableColumn{
					Title: lbl,
					Width: tableColWidth(c, t.Space(26), lbl, "106.7 (1.18)", t.Space(4)),
					Align: ui.End,
				})
			}
			columns = append(columns, ui.TableColumn{
				Title: locales.BaselineSourceStatus(),
				Width: tableColWidth(c, t.Space(28), locales.BaselineSourceStatus(), "含 544、545 走班", t.Space(2)),
			})

			a.baselineTable.RowHeight = tableRowHeight(t)
			a.baselineTable.Key = func(row int) any { return filteredClasses[row].ClassID }
			selected := -1
			a.baselineTable.Selected = &selected
			tableH := max(t.Space(75), min(float32(len(filteredClasses)+1)*tableRowHeight(t)+t.Space(2), t.Space(125)))
			subjColStart := 2
			if hasTotalCol {
				subjColStart = 3
			}
			statusColIdx := subjColStart + len(subjCols)
			tbl := ui.Table(c, &a.baselineTable, columns, len(filteredClasses), func(row, col int) {
				bc := filteredClasses[row]
				switch {
				case col == 0:
					ui.Text(c, bc.ClassName).FontWeight(500).SingleLine()
				case col == 1:
					cnt := bc.ValidTotalCount
					if cnt == 0 {
						cnt = bc.StudentCount
					}
					ui.Text(c, formatInt(cnt)).FontFeatures("tnum")
				case hasTotalCol && col == 2:
					if m, ok := bc.Metrics["total"]; ok && (m.ValidCount > 0 || m.IsOverridden) {
						txt := fmt.Sprintf("%s (%.2f)", formatScore(m.EffectiveAvg), m.EffectiveRatio)
						el := ui.Text(c, txt).FontFeatures("tnum").FontWeight(500).SingleLine()
						if m.IsOverridden {
							el.TextColor(p.warning)
						}
					} else {
						ui.Text(c, "-").TextColor(p.muted)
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
					ui.Row(c).AlignItems(ui.Center).Gap(t.Space(1.5)).Children(func() {
						if hasOv {
							badge(c, p, locales.BaselineStatusOverridden(), toneWarning)
						}
						if len(mergedList) > 0 {
							badge(c, p, fmt.Sprintf(locales.BaselineStatusMergedFrom(), strings.Join(mergedList, locales.ListSeparator())), toneAccent)
						}
						if !hasOv && len(mergedList) == 0 {
							badge(c, p, locales.BaselineStatusAuto(), toneSuccess)
						}
					})
				default:
					sKey := subjCols[col-subjColStart]
					m, ok := bc.Metrics[sKey]
					if !ok || (m.ValidCount == 0 && !m.IsOverridden) {
						ui.Text(c, "-").TextColor(p.muted)
						return
					}
					txt := fmt.Sprintf("%s (%.2f)", formatScore(m.EffectiveAvg), m.EffectiveRatio)
					el := ui.Text(c, txt).FontFeatures("tnum").SingleLine()
					if m.IsOverridden {
						el.TextColor(p.warning).FontWeight(500)
					} else if len(m.MergedFromClasses) > 0 {
						el.TextColor(p.info).FontWeight(500)
					}
				}
			}).Label(locales.NavBaseline()).FillWidth().Height(tableH)
			if tbl.Changed() && selected >= 0 && selected < len(filteredClasses) {
				a.openCohortClassDrawer(filteredClasses[selected].ClassID)
			}
		})
	})
}

func (a *app) cohortExamsTab(c *ui.Context, p uiPalette, cohort *store.Cohort) {
	t := p.theme
	assessByExam := map[int64]store.AssessmentOverview{}
	for _, ov := range a.cohortAssessments {
		assessByExam[ov.ExamID] = ov
	}

	ui.Scroll(c.Key("cohort-tab-exams")).Fill().Children(func() {
		ui.Column(c).FillWidth().Gap(t.Space(3)).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
				ui.Row(c).Grow(1).Shrink(1).MinWidth(0).Children(func() {
					sectionHeading(c, p, locales.CohortTabExams(), len(a.cohortExams))
				})
				if cohort.CurrentPhase != store.PhaseGraduated {
					if labelledButton(c, locales.ExamNew(), iconPlus, false).Clicked() {
						a.navigateTo(pageExams)
						a.openNewExam()
					}
				}
			})
			if len(a.cohortExams) == 0 {
				smallEmptyState(c, p, locales.CohortExamsEmpty())
				return
			}
			for _, exam := range a.cohortExams {
				exam := exam
				phaseAtExam := ""
				rosterCount := 0
				for _, ec := range exam.Cohorts {
					if ec.CohortID == cohort.ID {
						phaseAtExam = ec.GradeLevelAtExam
						rosterCount = ec.RosterCount
						break
					}
				}
				ov, hasOv := assessByExam[exam.ID]
				title := a.examBatchLabel(exam)
				row := linkRow(c, p, title, func() {
					ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(1).Children(func() {
						ui.Row(c).AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
							ui.Text(c, title).FontSize(bodySize(t)).FontWeight(600).SingleLine().Tooltip(title)
							if phaseAtExam != "" {
								badge(c, p, a.stageName(phaseAtExam), toneAccent)
							}
						})
						ui.Text(c, strings.Join([]string{
							a.academicYearLabel(exam.AcademicYearStart),
							a.examTermName(exam.Term),
							dashOr(exam.ExamDate),
						}, locales.ListSeparator())).
							FontSize(captionSize(t)).TextColor(p.muted).SingleLine()
					})
					if rosterCount > 0 {
						metricInline(c, p, uint64(rosterCount), locales.ExamRosterCountLabel())
					}
					if hasOv && ov.HasOfficial {
						badge(c, p, locales.OverviewLatestOfficial(), toneSuccess)
					} else {
						statusBadge(c, p, exam.Status, a.examStatusName(exam.Status))
					}
				})
				if row.Clicked() {
					a.openExamForCohort(exam.ID, cohort.ID)
				}
			}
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

func (a *app) promoteCohortModal(c *ui.Context, p uiPalette) {
	cohort := a.selectedCohort()
	if a.promoteOpen && cohort == nil {
		a.promoteOpen = false
	}
	t := p.theme
	title := locales.CohortPromoteAction()
	if cohort != nil {
		title = fmt.Sprintf(locales.CohortPromoteTitle(), a.cohortName(cohort.EnrollmentYear))
	}
	wasOpen := a.promoteOpen
	confirmed := false
	modal(c, &a.promoteOpen, modalProps{
		Key:      "promote-cohort",
		Title:    title,
		NoFooter: true,
	}, func() {
		if cohort == nil {
			return
		}
		ui.Column(c).FillWidth().Gap(t.Space(4)).Children(func() {
			ui.Text(c, locales.CohortPromoteSubtitle()).FontSize(bodySize(t)).TextColor(p.muted).Pretty()
			a.detailRow(c, p, locales.CohortPromoteTargetPhase(), a.stageName(a.promoteToPhase))
			a.dialogField(c, "promote-year", locales.CohortPromoteTargetYear(),
				a.academicYearLabel(int(a.promoteYear)), func() {
					numberField(c, &a.promoteYear, float64(school.MinAcademicYear), float64(school.MaxAcademicYear), 1, locales.CohortPromoteTargetYear())
				})
			a.dialogField(c, "promote-mode", locales.CohortPromoteModeLabel(), "", func() {
				modeLabels := []string{
					locales.CohortPromoteModeDirect(),
					locales.CohortPromoteModeReclassify(),
				}
				chosen := modeLabels[0]
				if a.promoteMode == store.PromoteReclassify {
					chosen = modeLabels[1]
				}
				next := chosen
				scaledRadioGroup(c, p, &next, modeLabels, locales.CohortPromoteModeLabel())
				if next == modeLabels[1] {
					a.promoteMode = store.PromoteReclassify
				} else {
					a.promoteMode = store.PromoteDirect
				}
			})
			if a.promoteMode == store.PromoteReclassify {
				notice(c, p, noticeWarning, locales.CohortPromoteModeReclassifyDesc())
				inlineNotice(c, p, noticeWarning, fmt.Sprintf(
					locales.CohortPromoteImpactSummary(),
					formatInt(a.stageCounts.Classes),
					formatInt(a.stageCounts.Students),
					formatInt(a.stageCounts.Assignments),
				))
			} else {
				notice(c, p, noticeInfo, locales.CohortPromoteModeDirectDesc())
			}
			if a.promoteError != "" {
				notice(c, p, noticeDanger, a.promoteError)
			}
			ui.Row(c).FillWidth().Wrap().Justify(ui.End).AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
				cancelBtn := plainButton(c, locales.PlanCancel())
				if a.promoteMode == store.PromoteReclassify {
					cancelBtn.AutoFocus()
				}
				if cancelBtn.Clicked() {
					a.promoteOpen = false
				}
				if a.promoteMode == store.PromoteReclassify {
					if dangerButton(c, locales.CohortPromoteConfirm()).Clicked() {
						confirmed = true
					}
				} else {
					if primaryButton(c, locales.CohortPromoteConfirm()).Clicked() {
						confirmed = true
					}
				}
			})
		})
	})
	if confirmed && cohort != nil {
		res, err := a.store.PromoteCohort(context.Background(), cohort.ID, store.PromoteInput{
			ToPhase:             a.promoteToPhase,
			ToAcademicYearStart: int(a.promoteYear),
			Mode:                a.promoteMode,
		})
		if err != nil {
			a.promoteError = err.Error()
			a.promoteOpen = true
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
	} else if wasOpen && !a.promoteOpen {
		a.promoteError = ""
	}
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

func (a *app) graduateCohortModal(c *ui.Context, p uiPalette) {
	cohort := a.selectedCohort()
	if a.graduateOpen && cohort == nil {
		a.graduateOpen = false
	}
	t := p.theme
	title := locales.CohortGraduateAction()
	if cohort != nil {
		title = fmt.Sprintf(locales.CohortGraduateTitle(), a.cohortName(cohort.EnrollmentYear))
	}
	wasOpen := a.graduateOpen
	confirmed := false
	ackChecked := ui.Local(ui.Box(c.Key("graduate-ack-state")).Absolute().Size(0, 0), "ack", func() bool {
		return false
	})
	if !wasOpen {
		*ackChecked = false
	}
	modal(c, &a.graduateOpen, modalProps{
		Key:      "graduate-cohort",
		Title:    title,
		Width:    modalWidthWide,
		NoFooter: true,
	}, func() {
		pv := a.graduatePreview
		ui.Column(c).FillWidth().Gap(t.Space(3)).Children(func() {
			notice(c, p, noticeWarning, locales.CohortGraduateWarning())
			a.summaryMetricRow(c, p, locales.CohortGraduateImpactStudents(), formatInt(pv.ActiveStudents))
			a.summaryMetricRow(c, p, locales.CohortGraduateImpactExams(), formatInt(pv.ExamCount))
			rule(c)

			releasedNames := make([]string, 0, len(pv.ReleasedTeachers))
			for _, tc := range pv.ReleasedTeachers {
				releasedNames = append(releasedNames, tc.Name)
			}
			releasedText := locales.CohortGraduateNoneAffected()
			if len(releasedNames) > 0 {
				releasedText = strings.Join(releasedNames, locales.ListSeparator())
			}
			ui.Text(c, fmt.Sprintf(locales.CohortGraduateReleasedIdle(), formatInt(pv.ReleasedToIdleCount))).
				FontSize(bodySize(t)).FontWeight(600)
			ui.Text(c, releasedText).FontSize(captionSize(t)).TextColor(p.inkSecondary).Pretty()

			crossNames := make([]string, 0, len(pv.CrossCohortTeachers))
			for _, tc := range pv.CrossCohortTeachers {
				crossNames = append(crossNames, tc.Name)
			}
			crossText := locales.CohortGraduateNoneAffected()
			if len(crossNames) > 0 {
				crossText = strings.Join(crossNames, locales.ListSeparator())
			}
			ui.Text(c, fmt.Sprintf(locales.CohortGraduateStillCross(), formatInt(pv.StillActiveCrossCohortCount))).
				FontSize(bodySize(t)).FontWeight(600)
			ui.Text(c, crossText).FontSize(captionSize(t)).TextColor(p.inkSecondary).Pretty()

			inlineNotice(c, p, noticeDanger, locales.CohortGraduateIrreversibleHint())
			scaledCheckbox(c, p, ackChecked, locales.CohortGraduateIrreversibleCheck())

			if a.graduateError != "" {
				notice(c, p, noticeDanger, a.graduateError)
			}
			ui.Row(c).FillWidth().Wrap().Justify(ui.End).AlignItems(ui.Center).Gap(t.Space(3)).Children(func() {
				if plainButton(c, locales.PlanCancel()).AutoFocus().Clicked() {
					a.graduateOpen = false
				}
				okBtn := dangerButton(c, locales.CohortGraduateConfirm())
				okBtn.Disabled(!*ackChecked)
				if okBtn.Clicked() {
					confirmed = true
				}
			})
		})
	})
	if confirmed && cohort != nil {
		res, err := a.store.GraduateCohort(context.Background(), cohort.ID)
		if err != nil {
			a.graduateError = err.Error()
			a.graduateOpen = true
			return
		}
		a.graduateOpen = false
		a.graduateError = ""
		*ackChecked = false
		a.selectedStageID = 0
		a.reloadCohorts(context.Background())
		a.notifyMain(fmt.Sprintf(locales.CohortGraduateDoneToast(),
			a.cohortName(cohort.EnrollmentYear), formatInt(res.ReleasedToIdle)))
	} else if wasOpen && !a.graduateOpen {
		a.graduateError = ""
		*ackChecked = false
	}
}

func (a *app) newClassModal(c *ui.Context, p uiPalette) {
	cohort := a.selectedCohort()
	stage := a.selectedStage()
	t := p.theme
	wasOpen := a.newClassOpen
	confirmed := modal(c, &a.newClassOpen, modalProps{
		Key:        "new-class",
		Title:      locales.CohortNewClass(),
		OkText:     locales.CohortNewClass(),
		CancelText: locales.PlanCancel(),
	}, func() {
		ui.Column(c).FillWidth().Gap(t.Space(3)).Children(func() {
			a.dialogForm(c, func() {
				a.dialogField(c, "class-name", locales.CohortClassName(), "", func() {
					textField(c, &a.newClassName, locales.CohortClassName(), "")
				})
				a.dialogField(c, "class-track", locales.CohortClassTrackHint(), "", func() {
					labels := []string{locales.CohortTrackUnassigned(), locales.TrackPhysics(), locales.TrackHistory()}
					codes := []string{"", "physics", "history"}
					chosen := labels[0]
					for i, code := range codes {
						if code == a.newClassTrack {
							chosen = labels[i]
						}
					}
					next := chosen
					selectField(c, "new-class-track", &next, labels, locales.CohortClassTrackHint())
					for i, lbl := range labels {
						if lbl == next {
							a.newClassTrack = codes[i]
						}
					}
				})
				a.dialogField(c, "class-room", locales.CohortClassRoom(), "", func() {
					textField(c, &a.newClassRoom, locales.CohortClassRoom(), "")
				})
			})
			if a.newClassError != "" {
				notice(c, p, noticeDanger, a.newClassError)
			}
		})
	})
	if confirmed && cohort != nil && stage != nil {
		created, err := a.store.CreateClass(context.Background(), cohort.ID, stage.GradeLevel,
			a.newClassName, a.newClassTrack, a.newClassRoom, nil)
		if err != nil {
			a.newClassError = err.Error()
			a.newClassOpen = true
			return
		}
		a.newClassOpen = false
		a.newClassError = ""
		a.reloadCohorts(context.Background())
		a.notifyMain(fmt.Sprintf(locales.CohortClassCreatedToast(), created.Name))
	} else if wasOpen && !a.newClassOpen {
		a.newClassError = ""
	}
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

func (a *app) headTeacherModal(c *ui.Context, p uiPalette) {
	t := p.theme
	wasOpen := a.headTeacherOpen
	confirmed := modal(c, &a.headTeacherOpen, modalProps{
		Key:        "head-teacher",
		Title:      fmt.Sprintf(locales.CohortHeadTeacherModalTitle(), a.headTeacherClassName),
		OkText:     locales.Save(),
		CancelText: locales.PlanCancel(),
	}, func() {
		ui.Column(c).FillWidth().Gap(t.Space(3)).Children(func() {
			labels := make([]string, 0, len(a.teacherOccupancy))
			for _, occ := range a.teacherOccupancy {
				if occ.Status == store.TeacherStatusInactive {
					continue
				}
				labels = append(labels, a.formatTeacherPickerLabel(occ))
			}
			prev := a.headTeacherChoice
			if len(labels) == 0 {
				inlineNotice(c, p, noticeWarning, locales.FacultyEmptyHint())
				if labelledButton(c, locales.TeachersNewTeacher(), iconPlus, false).Clicked() {
					a.headTeacherOpen = false
					a.newTeacherNo = ""
					a.newTeacherName = ""
					a.newTeacherSubject = ""
					a.newTeacherError = ""
					a.newTeacherOpen = true
				}
			} else {
				a.dialogField(c, "ht-teacher", locales.CohortTeacherSelectLabel(), "", func() {
					selectField(c, "ht-teacher-sel", &a.headTeacherChoice, labels, locales.CohortTeacherSelectLabel())
				})
			}
			if a.headTeacherChoice != prev {
				if occ := a.teacherByPickerLabel(a.headTeacherChoice); occ != nil {
					a.headTeacherID = occ.TeacherID
					a.refreshHeadTeacherWarning()
				}
			}
			if a.headTeacherWarning != nil {
				notice(c, p, noticeWarning, a.formatCrossGradeWarningText(a.headTeacherWarning))
			}
			if a.headTeacherError != "" {
				notice(c, p, noticeDanger, a.headTeacherError)
			}
		})
	})
	if confirmed {
		if occ := a.teacherByPickerLabel(a.headTeacherChoice); occ != nil {
			a.headTeacherID = occ.TeacherID
		}
		if a.headTeacherID <= 0 {
			a.headTeacherError = locales.SelectNoOptions()
			a.headTeacherOpen = true
			return
		}
		warn, err := a.store.SetClassHeadTeacher(context.Background(), a.headTeacherClassID, a.headTeacherID)
		if err != nil {
			a.headTeacherError = err.Error()
			a.headTeacherOpen = true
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
	} else if wasOpen && !a.headTeacherOpen {
		a.headTeacherError = ""
	}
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

func (a *app) classTrendModal(c *ui.Context, p uiPalette) {
	t := p.theme
	title := fmt.Sprintf(locales.CohortClassTrendTitle(), a.classTrendResult.ClassName)
	modal(c, &a.classTrendOpen, modalProps{
		Key:      "class-trend-chain",
		Title:    title,
		Width:    modalWidthWide,
		NoFooter: true,
	}, func() {
		ui.Column(c).FillWidth().Gap(t.Space(3)).Children(func() {
			if len(a.classTrendNodes) > 0 {
				ui.Text(c, locales.CohortClassTrendChainLabel()).FontSize(captionSize(t)).TextColor(p.muted)
				ui.Row(c).FillWidth().Wrap().AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
					for i, n := range a.classTrendNodes {
						if i > 0 {
							ui.Icon(c, iconArrowRight).Size(16, 16).TextColor(p.muted)
						}
						badge(c, p, fmt.Sprintf(locales.LabelQualifier(), fmt.Sprintf("%s %s", a.stageName(n.Phase), n.Name), formatInt(n.StudentCount)), toneAccent)
					}
				})
			}
			rule(c)
			pts := a.classTrendResult.Points
			if len(pts) == 0 {
				smallEmptyState(c, p, locales.CohortClassTrendNoData())
			} else {
				a.classTrendTable.RowHeight = tableRowHeight(t)
				a.classTrendTable.Key = func(row int) any { return pts[row].AssessmentID }
				cols := []ui.TableColumn{
					{Title: locales.ExamName(), Width: 0},
					{Title: locales.ExamDate(), Width: tableColWidth(c, t.Space(28), locales.ExamDate(), "2028-11-08", 0)},
					{Title: locales.AnalysisCompletionScore(), Width: tableColWidth(c, t.Space(26), locales.AnalysisCompletionScore(), "100.0", 0), Align: ui.End},
				}
				ui.Table(c, &a.classTrendTable, cols, len(pts), func(row, col int) {
					pt := pts[row]
					switch col {
					case 0:
						cellText(c, p, pt.ExamName)
					case 1:
						mutedCellText(c, p, pt.ExamDate)
					case 2:
						ui.Text(c, formatDecimal(pt.CompletionScore, 2)).FontFeatures("tnum")
					}
				}).Label(title).FillWidth().Height(t.Space(56))
			}
			ui.Row(c).FillWidth().Justify(ui.End).Children(func() {
				if plainButton(c, locales.Close()).Clicked() {
					a.classTrendOpen = false
				}
			})
		})
	})
}

func (a *app) newWalkingGroupModal(c *ui.Context, p uiPalette) {
	cohort := a.selectedCohort()
	stage := a.selectedStage()
	t := p.theme
	wasOpen := a.newWalkingGroupOpen
	confirmed := modal(c, &a.newWalkingGroupOpen, modalProps{
		Key:        "new-walking-group",
		Title:      locales.CohortNewWalkingGroup(),
		OkText:     locales.CohortNewWalkingGroup(),
		CancelText: locales.PlanCancel(),
	}, func() {
		ui.Column(c).FillWidth().Gap(t.Space(3)).Children(func() {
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
			a.dialogForm(c, func() {
				a.dialogField(c, "walk-subj", locales.GroupSubject(), "", func() {
					next := chosen
					selectField(c, "walk-subj-sel", &next, subjLabels, locales.GroupSubject())
					for i, lbl := range subjLabels {
						if lbl == next {
							a.newWalkingSubject = subjKeys[i]
						}
					}
				})
				a.dialogField(c, "walk-name", locales.CohortWalkingGroupName(), "", func() {
					textField(c, &a.newWalkingName, locales.CohortWalkingGroupName(), "")
				})
			})
			if a.newWalkingError != "" {
				notice(c, p, noticeDanger, a.newWalkingError)
			}
		})
	})
	if confirmed && cohort != nil && stage != nil {
		created, err := a.store.CreateTeachingGroup(context.Background(), cohort.ID, stage.GradeLevel,
			a.newWalkingSubject, a.newWalkingName, "walking", 0)
		if err != nil {
			a.newWalkingError = err.Error()
			a.newWalkingGroupOpen = true
			return
		}
		a.newWalkingGroupOpen = false
		a.newWalkingError = ""
		a.reloadCohorts(context.Background())
		a.notifyMain(fmt.Sprintf(locales.CohortWalkingGroupCreatedToast(), created.Name))
	} else if wasOpen && !a.newWalkingGroupOpen {
		a.newWalkingError = ""
	}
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

func (a *app) walkingStudentsModal(c *ui.Context, p uiPalette) {
	t := p.theme
	modal(c, &a.walkingStudentsOpen, modalProps{
		Key:      "walking-students",
		Title:    fmt.Sprintf(locales.CohortWalkingStudentsTitle(), a.walkingGroupName),
		Width:    modalWidthWide,
		NoFooter: true,
	}, func() {
		ui.Column(c).FillWidth().Gap(t.Space(3)).Children(func() {
			editable := a.stageEditable()
			if editable {
				inGroup := map[int64]bool{}
				for _, s := range a.walkingStudents {
					inGroup[s.ID] = true
				}
				queryPtr := ui.Local(ui.Box(c.Key("walk-stu-search")).Absolute().Size(0, 0), "query", func() string {
					return ""
				})
				nextQuery := *queryPtr
				searchField(c, &nextQuery, locales.DataSearchStudents(), locales.DataSearchStudents()).FillWidth()
				if nextQuery != *queryPtr {
					*queryPtr = nextQuery
				}
				q := strings.ToLower(strings.TrimSpace(*queryPtr))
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
				ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
					selectField(c, "walk-add-stu", &a.walkingAddStudentChoice, candidateLabels, locales.CohortWalkingAddStudent()).
						Grow(1).Shrink(1).MinWidth(0)
					addBtn := primaryButton(c, locales.CohortWalkingAddStudent())
					addBtn.Disabled(len(candidateLabels) == 0)
					if addBtn.Clicked() {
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
						}
					}
				})
			}
			if a.walkingStudentsError != "" {
				notice(c, p, noticeDanger, a.walkingStudentsError)
			}
			rule(c)
			if len(a.walkingStudents) == 0 {
				smallEmptyState(c, p, locales.StudentsEmpty())
			} else {
				for _, s := range a.walkingStudents {
					s := s
					ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
						ui.Text(c, fmt.Sprintf(locales.LabelQualifier(), s.Name, dashOr(s.ClassName))).
							FontSize(bodySize(t)).Grow(1).Shrink(1).MinWidth(0).SingleLine()
						if editable {
							if plainButton(c.Key("walk-rm-"+strconv.FormatInt(s.ID, 10)), locales.CohortWalkingRemoveStudent()).Clicked() {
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
							}
						}
					})
				}
			}
			ui.Row(c).FillWidth().Justify(ui.End).Children(func() {
				if plainButton(c, locales.Close()).Clicked() {
					a.walkingStudentsOpen = false
				}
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

func (a *app) assignTeacherModal(c *ui.Context, p uiPalette) {
	t := p.theme
	wasOpen := a.assignTeacherOpen
	confirmed := modal(c, &a.assignTeacherOpen, modalProps{
		Key:        "assign-teacher",
		Title:      locales.CohortAssignModalTitle(),
		OkText:     locales.CohortAssignConfirm(),
		CancelText: locales.PlanCancel(),
	}, func() {
		ui.Column(c).FillWidth().Gap(t.Space(3)).Children(func() {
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
			a.dialogForm(c, func() {
				if len(grpLabels) == 0 {
					inlineNotice(c, p, noticeWarning, locales.CohortEmptyClassHint())
					if labelledButton(c, locales.CohortTabClasses(), iconArrowRight, false).Clicked() {
						a.assignTeacherOpen = false
						a.cohortDetailTab = 1
					}
				} else {
					a.dialogField(c, "assign-grp", locales.CohortAssignGroupLabel(), "", func() {
						selectField(c, "assign-grp-sel", &a.assignGroupChoice, grpLabels, locales.CohortAssignGroupLabel())
						if gid := grpMap[a.assignGroupChoice]; gid > 0 {
							a.assignGroupID = gid
						}
					})
				}
				prevT := a.assignTeacherChoice
				if len(tLabels) == 0 {
					inlineNotice(c, p, noticeWarning, locales.FacultyEmptyHint())
					if labelledButton(c, locales.TeachersNewTeacher(), iconPlus, false).Clicked() {
						a.assignTeacherOpen = false
						a.newTeacherNo = ""
						a.newTeacherName = ""
						a.newTeacherSubject = ""
						a.newTeacherError = ""
						a.newTeacherOpen = true
					}
				} else {
					a.dialogField(c, "assign-teacher", locales.CohortTeacherSelectLabel(), "", func() {
						selectField(c, "assign-t-sel", &a.assignTeacherChoice, tLabels, locales.CohortTeacherSelectLabel())
					})
				}
				if a.assignTeacherChoice != prevT {
					a.refreshAssignWarning()
				}
			})
			if a.assignWarning != nil {
				notice(c, p, noticeWarning, a.formatCrossGradeWarningText(a.assignWarning))
			}
			if a.assignError != "" {
				notice(c, p, noticeDanger, a.assignError)
			}
		})
	})
	if confirmed {
		occ := a.teacherByPickerLabel(a.assignTeacherChoice)
		if occ == nil || a.assignGroupID <= 0 {
			a.assignError = locales.SelectNoOptions()
			a.assignTeacherOpen = true
			return
		}
		warn, err := a.store.AssignTeacherToGroup(context.Background(), occ.TeacherID, a.assignGroupID, "primary")
		if err != nil {
			a.assignError = err.Error()
			a.assignTeacherOpen = true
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
	} else if wasOpen && !a.assignTeacherOpen {
		a.assignError = ""
	}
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

func (a *app) newStudentModal(c *ui.Context, p uiPalette) {
	cohort := a.selectedCohort()
	t := p.theme
	wasOpen := a.newStudentOpen
	entryText := ui.Local(ui.Box(c.Key("new-student-entry-text")).Absolute().Size(0, 0), "text", func() string {
		return ""
	})
	if !wasOpen {
		*entryText = ""
	}
	confirmed := modal(c, &a.newStudentOpen, modalProps{
		Key:        "new-student",
		Title:      locales.CohortNewStudent(),
		OkText:     locales.CohortNewStudent(),
		CancelText: locales.PlanCancel(),
	}, func() {
		ui.Column(c).FillWidth().Gap(t.Space(3)).Children(func() {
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
			a.dialogForm(c, func() {
				a.dialogField(c, "stu-name", locales.ColumnName(), "", func() {
					textField(c, &a.newStudentName, locales.ColumnName(), "")
				})
				if len(classLabels) == 0 {
					inlineNotice(c, p, noticeWarning, locales.CohortEmptyClassHint())
					if labelledButton(c, locales.CohortNewClass(), iconPlus, false).Clicked() {
						a.newStudentOpen = false
						a.cohortDetailTab = 1
						a.newClassOpen = true
						a.newClassName = ""
						a.newClassTrack = ""
						a.newClassRoom = ""
						a.newClassError = ""
					}
				} else {
					a.dialogField(c, "stu-class", locales.ColumnClass(), "", func() {
						selectField(c, "stu-class-sel", &a.newStudentClassChoice, classLabels, locales.ColumnClass())
					})
				}
				a.dialogField(c, "stu-track", locales.ColumnTrack(), "", func() {
					next := chosenTrack
					selectField(c, "stu-track-sel", &next, trackLabels, locales.ColumnTrack())
					for i, lbl := range trackLabels {
						if lbl == next {
							a.newStudentTrackChoice = trackCodes[i]
						}
					}
				})
				a.dialogField(c, "stu-entry", locales.StudentProfileEntryTotal(), "", func() {
					textField(c, entryText, locales.StudentProfileEntryTotal(), "")
				})
				a.dialogField(c, "stu-no", locales.StudentNoOptional(), locales.StudentNoOptionalDesc(), func() {
					textField(c, &a.newStudentNo, locales.StudentNoOptional(), "")
				})
			})
			if a.newStudentError != "" {
				notice(c, p, noticeDanger, a.newStudentError)
			}
		})
	})
	if confirmed && cohort != nil {
		var totalPtr *float64
		trimmedEntry := strings.TrimSpace(*entryText)
		if trimmedEntry != "" {
			v, err := strconv.ParseFloat(trimmedEntry, 64)
			if err != nil || v < 0 || v > 1000 {
				a.newStudentError = fmt.Sprintf(locales.ImportIssueInvalidNumber(), locales.StudentProfileEntryTotal())
				a.newStudentOpen = true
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
			return
		}
		a.newStudentOpen = false
		a.newStudentError = ""
		a.reloadCohorts(context.Background())
		a.notifyMain(fmt.Sprintf(locales.CohortStudentCreatedToast(), created.Name))
	} else if wasOpen && !a.newStudentOpen {
		a.newStudentError = ""
	}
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
	}
}

func (a *app) baselineEditModal(c *ui.Context, p uiPalette) {
	cohort := a.selectedCohort()
	stage := a.selectedStage()
	t := p.theme
	wasOpen := a.baselineEditOpen
	ratioText := ui.Local(ui.Box(c.Key("bl-ratio-text")).Absolute().Size(0, 0), "ratio", func() string {
		return "1.0000"
	})
	if !wasOpen {
		*ratioText = formatBaselineRatio(a.baselineEditRatio)
	}
	confirmed := modal(c, &a.baselineEditOpen, modalProps{
		Key:        "baseline-edit",
		Title:      locales.CohortBaselineModalTitle(),
		OkText:     locales.Save(),
		CancelText: locales.PlanCancel(),
	}, func() {
		ui.Column(c).FillWidth().Gap(t.Space(3)).Children(func() {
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
			subjKeys := map[string]string{}
			for _, s := range a.subjects {
				if s.Enabled {
					lbl := a.subjectName(s.Key, s.Name)
					subjLabels = append(subjLabels, lbl)
					subjKeys[lbl] = s.Key
				}
			}
			a.dialogForm(c, func() {
				a.dialogField(c, "bl-scope", locales.CohortBaselineScopeLabel(), "", func() {
					next := scopeChosen
					selectField(c, "bl-scope-sel", &next, scopeLabels, locales.CohortBaselineScopeLabel())
					if next == scopeLabels[1] {
						a.baselineEditScope = "grade"
					} else {
						a.baselineEditScope = "class"
					}
				})
				if a.baselineEditScope == "class" {
					if len(classLabels) == 0 {
						inlineNotice(c, p, noticeWarning, locales.CohortEmptyClassHint())
						if labelledButton(c, locales.CohortNewClass(), iconPlus, false).Clicked() {
							a.baselineEditOpen = false
							a.cohortDetailTab = 1
							a.newClassOpen = true
							a.newClassName = ""
							a.newClassTrack = ""
							a.newClassRoom = ""
							a.newClassError = ""
						}
					} else {
						a.dialogField(c, "bl-class", locales.ColumnClass(), "", func() {
							selectField(c, "bl-class-sel", &a.baselineEditClassChoice, classLabels, locales.ColumnClass())
						})
					}
				}
				a.dialogField(c, "bl-subj", locales.BaselineSubject(), "", func() {
					selectField(c, "bl-subj-sel", &a.baselineEditSubjectChoice, subjLabels, locales.BaselineSubject())
				})
				a.dialogField(c, "bl-avg", locales.CohortBaselineAverageLabel(), "", func() {
					numberField(c, &a.baselineEditAverage, 0, 1000, 0.5, locales.CohortBaselineAverageLabel())
				})
				a.dialogField(c, "bl-ratio", locales.CohortBaselineRatioLabel(), "", func() {
					textField(c, ratioText, locales.CohortBaselineRatioLabel(), "")
				})
			})
			if a.baselineEditError != "" {
				notice(c, p, noticeDanger, a.baselineEditError)
			}
		})
	})
	if confirmed && cohort != nil && stage != nil {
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
		if trimmedRatio := strings.TrimSpace(*ratioText); trimmedRatio != "" {
			r, err := strconv.ParseFloat(trimmedRatio, 64)
			if err != nil || r < 0 || r > 5 {
				a.baselineEditError = fmt.Sprintf(locales.ImportIssueInvalidNumber(), locales.CohortBaselineRatioLabel())
				a.baselineEditOpen = true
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
			return
		}
		a.baselineEditOpen = false
		a.baselineEditError = ""
		a.reloadCohorts(context.Background())
		a.notifyMain(locales.CohortBaselineSavedToast())
	} else if wasOpen && !a.baselineEditOpen {
		a.baselineEditError = ""
	}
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

func (a *app) walkingMergeModal(c *ui.Context, p uiPalette) {
	cohort := a.selectedCohort()
	stage := a.selectedStage()
	t := p.theme
	wasOpen := a.walkingMergeOpen
	confirmed := modal(c, &a.walkingMergeOpen, modalProps{
		Key:        "walking-merge",
		Title:      locales.CohortWalkingMergeModalTitle(),
		OkText:     locales.Save(),
		CancelText: locales.PlanCancel(),
	}, func() {
		ui.Column(c).FillWidth().Gap(t.Space(3)).Children(func() {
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
			a.dialogForm(c, func() {
				a.dialogField(c, "wm-subj", locales.GroupSubject(), "", func() {
					selectField(c, "wm-subj-sel", &a.walkingMergeSubject, subjLabels, locales.GroupSubject())
				})
				a.dialogField(c, "wm-lead", locales.CohortWalkingMergeLeadClass(), "", func() {
					selectField(c, "wm-lead-sel", &a.walkingMergeLeadChoice, classLabels, locales.CohortWalkingMergeLeadClass())
				})
				a.dialogField(c, "wm-member", locales.CohortWalkingMergeMemberClass(), "", func() {
					selectField(c, "wm-member-sel", &a.walkingMergeMemberChoice, classLabels, locales.CohortWalkingMergeMemberClass())
				})
				a.dialogField(c, "wm-note", locales.CohortWalkingMergeNote(), "", func() {
					textField(c, &a.walkingMergeNote, locales.CohortWalkingMergeNote(), "")
				})
			})
			if a.walkingMergeError != "" {
				notice(c, p, noticeDanger, a.walkingMergeError)
			}
		})
	})
	if confirmed && cohort != nil && stage != nil {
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
			return
		}
		a.walkingMergeOpen = false
		a.walkingMergeError = ""
		a.reloadCohorts(context.Background())
		a.notifyMain(locales.CohortWalkingMergeSavedToast())
	} else if wasOpen && !a.walkingMergeOpen {
		a.walkingMergeError = ""
	}
}

func (a *app) newTeacherModal(c *ui.Context, p uiPalette) {
	t := p.theme
	wasOpen := a.newTeacherOpen
	confirmed := modal(c, &a.newTeacherOpen, modalProps{
		Key:        "new-teacher",
		Title:      locales.TeachersNewModalTitle(),
		OkText:     locales.TeachersNewTeacher(),
		CancelText: locales.PlanCancel(),
	}, func() {
		ui.Column(c).FillWidth().Gap(t.Space(3)).Children(func() {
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
			a.dialogForm(c, func() {
				a.dialogField(c, "tc-name", locales.ColumnName(), "", func() {
					textField(c, &a.newTeacherName, locales.ColumnName(), "")
				})
				a.dialogField(c, "tc-subj", locales.TeacherSubject(), "", func() {
					next := chosen
					selectField(c, "tc-subj-sel", &next, subjLabels, locales.TeacherSubject())
					if key := subjMap[next]; key != "" {
						a.newTeacherSubject = key
					}
				})
				a.dialogField(c, "tc-no", locales.TeacherNoOptional(), locales.TeacherNoOptionalDesc(), func() {
					textField(c, &a.newTeacherNo, locales.TeacherNoOptional(), "")
				})
			})
			if a.newTeacherError != "" {
				notice(c, p, noticeDanger, a.newTeacherError)
			}
		})
	})
	if confirmed {
		created, err := a.store.CreateTeacher(context.Background(), store.ImportTeacher{
			TeacherNo: a.newTeacherNo,
			Name:      a.newTeacherName,
			Subject:   a.newTeacherSubject,
		})
		if err != nil {
			a.newTeacherError = err.Error()
			a.newTeacherOpen = true
			return
		}
		a.newTeacherOpen = false
		a.newTeacherError = ""
		a.reloadTeacherDirectory(context.Background())
		a.reloadSchoolOverview(context.Background())
		a.notifyMain(fmt.Sprintf(locales.TeachersCreatedToast(), created.Name))
	} else if wasOpen && !a.newTeacherOpen {
		a.newTeacherError = ""
	}
}

func (a *app) assignmentTeacherLink(c *ui.Context, p uiPalette, key, name, occStatus string) ui.Element {
	t := p.theme
	isMulti := occStatus == store.TeacherStatusActiveMulti
	tip := name
	if isMulti {
		tip = fmt.Sprintf(locales.LabelQualifier(), name, locales.TeachersFilterActiveMulti())
	}
	btn := ui.ButtonBase(c.Key(key)).Height(t.Space(6)).Padding(0, t.Space(2)).Radius(t.Space(3)).
		Center().Cursor(ui.CursorPointer).Label(name).Tooltip(tip).TextColor(p.ink)
	switch {
	case btn.Pressed():
		btn.Background(p.sb.FlatFacePressed)
	case btn.Hovered():
		btn.Background(p.infoSoft)
	default:
		btn.Background(p.fill)
	}
	btn.Children(func() {
		ui.Row(c).AlignItems(ui.Center).Gap(t.Space(1)).Children(func() {
			if isMulti {
				ui.Box(c).Size(6, 6).Radius(3).Background(p.warning).Shrink(0)
			}
			ui.Text(c, name).FontSize(captionSize(t)).FontWeight(500).SingleLine()
			if isMulti {
				ui.Text(c, locales.TeachersFilterActiveMulti()).FontSize(captionSize(t)).
					TextColor(p.muted).SingleLine()
			}
			ui.Icon(c, iconExternalLink).Size(16, 16)
		})
	})
	return btn
}

func (a *app) teachersDirectoryPage(c *ui.Context, p uiPalette) {
	if a.teacherProfileOpen && a.selectedTeacherID > 0 {
		a.teacherProfilePage(c, p)
		return
	}
	t := p.theme
	ui.Column(c).Fill().Gap(t.Space(4)).Children(func() {
		pageHeading(c, p, locales.TeachersDirectoryTitle(), "", func() {
			if plainButton(c, locales.TeachersEmptyImportBtn()).Clicked() {
				a.openDataImport(importer.KindSchoolRoster, 0, 0)
			}
			if labelledButton(c, locales.TeachersNewTeacher(), iconPlus, false).Clicked() {
				a.newTeacherNo = ""
				a.newTeacherName = ""
				a.newTeacherSubject = ""
				a.newTeacherError = ""
				a.newTeacherOpen = true
			}
		})

		if a.dataError != "" {
			notice(c, p, noticeDanger, a.dataError)
		}
		if a.dataMessage != "" {
			notice(c, p, noticeSuccess, a.dataMessage)
		}

		// 状态计数（基于全校师资实时占用）
		var singleCnt, multiCnt, idleCnt, inactiveCnt int
		for _, occ := range a.teacherOccupancy {
			switch occ.Status {
			case store.TeacherStatusActiveSingle:
				singleCnt++
			case store.TeacherStatusActiveMulti:
				multiCnt++
			case store.TeacherStatusIdle:
				idleCnt++
			case store.TeacherStatusInactive:
				inactiveCnt++
			}
		}

		filterPillBar(c, p, &a.teacherOccupancyFilter, []filterPillOption{
			{Key: "", Label: locales.TeachersFilterAll(), Count: len(a.teacherOccupancy), HasCount: true},
			{Key: store.TeacherStatusActiveSingle, Label: locales.TeachersFilterActiveSingle(), Count: singleCnt, HasCount: true},
			{Key: store.TeacherStatusActiveMulti, Label: locales.TeachersFilterActiveMulti(), Count: multiCnt, HasCount: true},
			{Key: store.TeacherStatusIdle, Label: locales.TeachersFilterIdle(), Count: idleCnt, HasCount: true},
			{Key: store.TeacherStatusInactive, Label: locales.TeachersFilterInactive(), Count: inactiveCnt, HasCount: true},
		}, locales.TeachersOccupancyCol())

		filtered := a.filteredTeacherOccupancy()
		ui.Row(c).FillWidth().Wrap().AlignItems(ui.End).Gap(t.Space(2)).Children(func() {
			ui.Column(c).MinWidth(240).MaxWidth(360).Grow(1).Children(func() {
				searchField(c, &a.teacherQuery, locales.DataSearchFaculty(), locales.SearchTeachersPlaceholder())
			})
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
			selectField(c, "teachers-dir-subj", &nextSubj, subjLabels, locales.DataFilterSubject()).Width(t.Space(40))
			if nextSubj != chosenSubj {
				for idx, lbl := range subjLabels {
					if lbl == nextSubj {
						a.teacherSubjectFilter = subjCodes[idx]
						break
					}
				}
			}
			ui.Spacer(c)
			ui.Text(c, pluralCount(len(filtered), locales.DataRecordCountOne(), locales.DataRecordCount())).
				FontSize(captionSize(t)).TextColor(p.muted).FontFeatures("tnum").Shrink(0)
		})

		if len(filtered) == 0 {
			hasFilter := strings.TrimSpace(a.teacherQuery) != "" || a.teacherOccupancyFilter != "" || a.teacherSubjectFilter != ""
			if hasFilter {
				emptyState(c, p, iconFaculty, locales.FilterEmptyTitle(), locales.FilterEmptyHint(), func() {
					if plainButton(c, locales.ClearFilters()).Clicked() {
						a.teacherQuery = ""
						a.teacherOccupancyFilter = ""
						a.teacherSubjectFilter = ""
					}
				})
				return
			}
			emptyState(c, p, iconFaculty, locales.FacultyEmpty(), locales.FacultyEmptyHint(), func() {
				ui.Row(c).Wrap().AlignItems(ui.Center).Justify(ui.Center).Gap(t.Space(2)).Children(func() {
					if labelledButton(c.Key("teachers-empty-import"), locales.TeachersEmptyImportBtn(), iconImports, true).Clicked() {
						a.openDataImport(importer.KindSchoolRoster, 0, 0)
					}
					if labelledButton(c.Key("teachers-empty-new"), locales.TeachersNewTeacher(), iconPlus, false).Clicked() {
						a.newTeacherNo = ""
						a.newTeacherName = ""
						a.newTeacherSubject = ""
						a.newTeacherError = ""
						a.newTeacherOpen = true
					}
				})
			})
			return
		}

		a.teacherDirectoryTable.RowHeight = tableRowHeight(t)
		selected := -1
		for i, occ := range filtered {
			if occ.TeacherID == a.selectedTeacherID {
				selected = i
				break
			}
		}
		a.teacherDirectoryTable.Selected = &selected
		a.teacherDirectoryTable.Key = func(row int) any { return filtered[row].TeacherID }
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
			{Title: locales.ColumnName(), Width: tableColWidth(c, t.Space(28), locales.ColumnName(), nameSample, 0)},
		}
		if hasTeacherNo {
			columns = append(columns, ui.TableColumn{
				Title: locales.TeacherNo(),
				Width: tableColWidth(c, t.Space(22), locales.TeacherNo(), "T2026001", 0),
			})
		}
		columns = append(columns,
			ui.TableColumn{Title: locales.TeacherSubject(), Width: tableColWidth(c, t.Space(20), locales.TeacherSubject(), "思想政治", 0)},
			ui.TableColumn{Title: locales.TeachersOccupancyCol(), Width: tableColWidth(c, t.Space(34), locales.TeachersOccupancyCol(), occSample, t.Space(6))},
			ui.TableColumn{Title: locales.TeachersAssignmentsCol(), Width: 0},
		)
		table := ui.Table(c, &a.teacherDirectoryTable, columns, len(filtered), func(row, col int) {
			occ := filtered[row]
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
				cellText(c, p, teacherDisplayName(occ.Name, subjLabel, dupNames))
			case 1:
				mutedCellText(c, p, dashOr(occ.TeacherNo)).FontFeatures("tnum")
			case 2:
				cellText(c, p, dashOr(subjLabel))
			case 3:
				lbl, tone := a.teacherOccupancyBadge(occ.Status)
				badge(c, p, lbl, tone)
			case 4:
				mutedCellText(c, p, a.teacherDutiesSummary(occ))
			}
		}).Label(locales.TeachersDirectoryTitle()).Grow(1).Shrink(1).MinHeight(0).Fill()
		if table.Changed() && selected >= 0 {
			a.openTeacherProfile(filtered[selected].TeacherID)
		}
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

// electiveSubjects 解析选科组合字符串（如「物化地」「史政生」）为标准学科键集合。
func electiveSubjects(combo string) map[string]bool {
	out := map[string]bool{}
	if strings.Contains(combo, "物") {
		out["physics"] = true
	}
	if strings.Contains(combo, "化") {
		out["chemistry"] = true
	}
	if strings.Contains(combo, "生") {
		out["biology"] = true
	}
	if strings.Contains(combo, "历") || strings.Contains(combo, "史") {
		out["history"] = true
	}
	if strings.Contains(combo, "政") {
		out["politics"] = true
	}
	if strings.Contains(combo, "地") {
		out["geography"] = true
	}
	return out
}

func electiveIncludesSubject(combo, subject string) bool {
	return electiveSubjects(combo)[subject]
}

// electiveDiffSubjects 返回学生选科中有、但所在行政班主选科中没有的走班学科列表。
func electiveDiffSubjects(studentElective, mainElective string) []string {
	stuSet := electiveSubjects(studentElective)
	mainSet := electiveSubjects(mainElective)
	order := []string{"physics", "chemistry", "biology", "history", "geography", "politics"}
	var diff []string
	for _, k := range order {
		if stuSet[k] && !mainSet[k] {
			diff = append(diff, k)
		}
	}
	return diff
}

// suggestWalkingTargetClass 依据任课教师相同或同班型唯一选科班，为走班学生自动推荐归属目标班。
func (a *app) suggestWalkingTargetClass(memberClassID int64, subject string) (store.SchoolClass, bool) {
	var memberClass *store.SchoolClass
	classByID := make(map[int64]store.SchoolClass, len(a.classes))
	for i := range a.classes {
		cls := a.classes[i]
		classByID[cls.ID] = cls
		if cls.ID == memberClassID {
			cp := cls
			memberClass = &cp
		}
	}
	if memberClass == nil {
		return store.SchoolClass{}, false
	}

	// 1. 优先按同科任课教师一致匹配（如卓越班地理老师与鹭宁班地理老师为同一人）。
	groupClassByID := map[int64]int64{}
	groupSubjByID := map[int64]string{}
	for _, g := range a.teachingGroups {
		if g.Kind != "walking" && g.AdminClassID > 0 {
			groupClassByID[g.ID] = g.AdminClassID
			groupSubjByID[g.ID] = g.Subject
		}
	}
	memberTeachers := map[int64]bool{}
	classTeachers := map[int64]map[int64]bool{}
	for _, asg := range a.cohortAssignments {
		if groupSubjByID[asg.TeachingGroupID] != subject {
			continue
		}
		cid := groupClassByID[asg.TeachingGroupID]
		if cid == memberClassID {
			memberTeachers[asg.TeacherID] = true
		} else if cid > 0 {
			if classTeachers[cid] == nil {
				classTeachers[cid] = map[int64]bool{}
			}
			classTeachers[cid][asg.TeacherID] = true
		}
	}
	if len(memberTeachers) > 0 {
		var sameTeacherCandidates []store.SchoolClass
		for _, cls := range a.classes {
			if cls.ID == memberClassID || !electiveIncludesSubject(cls.ElectiveHint, subject) {
				continue
			}
			for tid := range memberTeachers {
				if classTeachers[cls.ID][tid] {
					sameTeacherCandidates = append(sameTeacherCandidates, cls)
					break
				}
			}
		}
		if len(sameTeacherCandidates) == 1 {
			return sameTeacherCandidates[0], true
		}
		// 多个同师班时优先同班型
		if memberClass.ClassType != "" {
			var filtered []store.SchoolClass
			for _, cls := range sameTeacherCandidates {
				if cls.ClassType == memberClass.ClassType {
					filtered = append(filtered, cls)
				}
			}
			if len(filtered) == 1 {
				return filtered[0], true
			}
		}
	}

	// 2. 兜底：若同班型下只有唯一开设该走班学科的行政班，则直接推荐。
	var sameType, anyMatch []store.SchoolClass
	for _, cls := range a.classes {
		if cls.ID == memberClassID || !electiveIncludesSubject(cls.ElectiveHint, subject) {
			continue
		}
		anyMatch = append(anyMatch, cls)
		if memberClass.ClassType != "" && cls.ClassType == memberClass.ClassType {
			sameType = append(sameType, cls)
		}
	}
	if len(sameType) == 1 {
		return sameType[0], true
	}
	if len(anyMatch) == 1 {
		return anyMatch[0], true
	}
	return store.SchoolClass{}, false
}
