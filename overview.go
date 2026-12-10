package main

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"tally/internal/school"
	"tally/internal/store"
	"tally/locales"
)

func (a *app) mainContentWidth(t ui.Theme) float32 {
	c := ui.Current()
	winW := c.Size().Peek().Width
	if winW <= 0 {
		return 0
	}
	w := winW - a.effectiveSidebarWidth(t) - pagePadding*2 - 1
	if w < 0 {
		return 0
	}
	return w
}

func (a *app) firstIncompleteCohortPrep() (int64, int, int, bool) {
	for _, card := range a.schoolOverview.ActiveCohorts {
		switch {
		case card.ClassCount == 0:
			return card.Cohort.ID, 1, 0, true
		case card.ActiveStudents == 0:
			return card.Cohort.ID, 2, 0, true
		case card.AssignmentCount == 0:
			return card.Cohort.ID, 1, 1, true
		case card.BaselineCount == 0:
			return card.Cohort.ID, 1, 2, true
		}
	}
	return 0, 0, 0, false
}

func (a *app) overviewPage(p uiPalette) {
	t := p.theme
	if a.prepOpen {
		a.prepPage(p)
		return
	}
	mainW := a.mainContentWidth(t)
	ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space(5)), s.Padding(0, 0, t.Space(6), 0)).Children(func() {
			hasActive := len(a.schoolOverview.ActiveCohorts) > 0
			prepCohortID, prepTab, prepSubTab, needsPrep := a.firstIncompleteCohortPrep()
			pageHeading(p, locales.OverviewTitle(), "", func() {
				labelledButton(locales.NewCohort(), iconPlus, false).OnClick(func() {
					a.openNewCohort()
					a.bump()
				})
				if hasActive {
					if needsPrep {
						labelledButton(locales.OverviewContinuePrepBtn(), iconArrowRight, false).OnClick(func() {
							a.cohortDetailTab = prepTab
							if prepTab == 1 {
								a.cohortDangerState().classView = prepSubTab
							}
							a.openCohortDetail(prepCohortID)
							a.navigateTo(pageCohorts)
						})
					} else {
						labelledButton(locales.OverviewQuickNewExam(), iconExams, true).OnClick(func() {
							a.navigateTo(pageExams)
							a.openNewExam()
							a.bump()
						})
					}
				}
			})

			if hasActive && needsPrep {
				a.overviewNextStepBanner(p)
			}

			a.overviewActiveCohortsSection(p, mainW)
			if !hasActive {
				return
			}
			a.overviewTeacherOccupancySection(p)
			tracks := s.Tracks(s.Fr(3), s.Fr(2))
			if mainW > 0 && mainW < 840 {
				tracks = s.Repeat(1, s.Fr(1))
			}
			ui.Box().Style(s.Width(s.Fill), s.Columns(tracks), s.Gap(t.Space(4))).Children(func() {
				a.overviewRecentExamsCard(p)
				a.overviewRemindersCard(p)
			})
		})
	})
}

func (a *app) quickInitActiveCohorts(years []int) error {
	if a.store == nil || len(years) == 0 {
		return nil
	}
	ctx := context.Background()
	created := 0
	var firstID int64
	for _, year := range years {
		cohort, err := a.store.CreateCohort(ctx, year, a.academicYearStart)
		if err != nil {
			if errors.Is(err, store.ErrCohortExists) {
				continue
			}
			return err
		}
		created++
		if firstID == 0 {
			firstID = cohort.ID
		}
	}
	if firstID != 0 {
		a.selectedCohortID = strconv.FormatInt(firstID, 10)
		a.selectedStageID = 0
	}
	a.reloadCohorts(ctx)
	if created > 0 {
		a.notifyMain(fmt.Sprintf(locales.OverviewQuickInitDoneToast(), formatInt(created)))
	}
	return nil
}

func (a *app) overviewNextStepBanner(p uiPalette) {
	t := p.theme
	needsRoster := false
	for _, card := range a.schoolOverview.ActiveCohorts {
		if card.ClassCount == 0 || card.AssignmentCount == 0 {
			needsRoster = true
			break
		}
	}
	hintText := locales.OverviewNextStepStudentHint()
	if needsRoster {
		hintText = locales.OverviewNextStepRosterHint()
	}
	panel(p).Style(s.Width(s.Fill), s.Radius(uiRadiusXL), s.Padding(t.Space(3), t.Space(4))).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Align(s.Center), s.Gap(t.Space(3))).Children(func() {
			ui.Icon(iconImports).Style(s.Width(iconSizeSM), s.Height(iconSizeSM), s.TextColor(p.ink), s.NoShrink(true))
			ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(t.Space(50)), s.Gap(0)).Children(func() {
				ui.Text(locales.OverviewNextStepTitle()).Style(s.FontSize(bodySize(t)), s.FontWeight(600), s.TextColor(p.ink))
				ui.Text(hintText).Style(s.FontSize(captionSize(t)), s.TextColor(p.muted), s.Pretty(true))
			})
			labelledButton(locales.OverviewGoImportBtn(), iconImports, true).OnClick(func() {
				a.navigateTo(pageImports)
			})
		})
	})
}

func (a *app) overviewActiveCohortsSection(p uiPalette, mainW float32) {
	t := p.theme
	cards := a.schoolOverview.ActiveCohorts
	if len(cards) == 0 {
		yearG1 := a.academicYearStart
		yearG2 := a.academicYearStart - 1
		yearG3 := a.academicYearStart - 2
		g1 := ui.NewSignal(true)
		g2 := ui.NewSignal(true)
		g3 := ui.NewSignal(true)
		errSig := ui.NewSignal("")
		panel(p).Key("quick-init-grades").Style(s.Width(s.Fill), s.Padding(t.Space(6)), s.Gap(t.Space(4))).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space(1))).Children(func() {
				ui.Text(locales.OverviewFirstGuideTitle()).Style(s.FontSize(sectionSize(t)), s.FontWeight(500), s.TextColor(p.ink))
				ui.Text(locales.OverviewActiveCohortsEmpty()).Style(s.FontSize(bodySize(t)), s.TextColor(p.muted), s.Pretty(true))
			})

			// 步骤 1：内联一键初始化标准在读年级（高一 / 高二 / 高三）
			ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space(3))).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(t.Space(2))).Children(func() {
					ui.Box().Style(s.Width(6), s.Height(6), s.Radius(uiRadiusFull), s.Background(p.ink), s.NoShrink(true))
					ui.Text(locales.OverviewFirstGuideStep1()).Style(s.FontSize(bodySize(t)), s.FontWeight(600), s.TextColor(p.ink), s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Pretty(true))
				})
				ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Align(s.Center), s.Gap(t.Space(4)), s.Padding(0, 0, 0, t.Space(3))).Children(func() {
					g1Label := fmt.Sprintf(locales.OverviewQuickInitGradeOption(), a.stageName(store.PhaseG1), a.cohortName(yearG1))
					g2Label := fmt.Sprintf(locales.OverviewQuickInitGradeOption(), a.stageName(store.PhaseG2), a.cohortName(yearG2))
					g3Label := fmt.Sprintf(locales.OverviewQuickInitGradeOption(), a.stageName(store.PhaseG3), a.cohortName(yearG3))
					ui.Checkbox(g1, g1Label).Label(g1Label)
					ui.Checkbox(g2, g2Label).Label(g2Label)
					ui.Checkbox(g3, g3Label).Label(g3Label)
				})
				ui.Dynamic(func() {
					if msg := errSig.Get(); msg != "" {
						inlineNotice(p, noticeDanger, msg)
					}
				})
				ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Align(s.Center), s.Gap(t.Space(2)), s.Padding(0, 0, 0, t.Space(3))).Children(func() {
					initBtn := labelledButton(locales.OverviewQuickInitBtn(), iconPlus, true)
					initBtn.Disabled(func() bool {
						return !g1.Get() && !g2.Get() && !g3.Get()
					})
					initBtn.OnClick(func() {
						var years []int
						if g1.Peek() {
							years = append(years, yearG1)
						}
						if g2.Peek() {
							years = append(years, yearG2)
						}
						if g3.Peek() {
							years = append(years, yearG3)
						}
						if err := a.quickInitActiveCohorts(years); err != nil {
							errSig.Set(err.Error())
						} else {
							errSig.Set("")
							a.bump()
						}
					})
					plainButton(locales.OverviewCustomCohortBtn()).OnClick(func() {
						a.openNewCohort()
						a.bump()
					})
				})
			})

			rule()

			// 步骤 2–4 后续流程预览
			ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space(2.5))).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Align(s.Center), s.Gap(t.Space(2))).Children(func() {
					ui.Box().Style(s.Width(6), s.Height(6), s.Radius(uiRadiusFull), s.Background(p.borderStrong), s.NoShrink(true))
					ui.Text(locales.OverviewFirstGuideStep2()).Style(s.FontSize(bodySize(t)), s.TextColor(p.inkSecondary), s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Pretty(true))
					plainButton(locales.OverviewGoImportBtn()).OnClick(func() {
						a.navigateTo(pageImports)
					})
				})
				for _, step := range []string{
					locales.OverviewFirstGuideStep3(),
					locales.OverviewFirstGuideStep4(),
				} {
					ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(t.Space(2))).Children(func() {
						ui.Box().Style(s.Width(6), s.Height(6), s.Radius(uiRadiusFull), s.Background(p.borderStrong), s.NoShrink(true))
						ui.Text(step).Style(s.FontSize(bodySize(t)), s.TextColor(p.muted), s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Pretty(true))
					})
				}
			})
		})
		if a.schoolOverview.GraduatedCount > 0 {
			a.overviewGraduatedBanner(p)
		}
		return
	}

	section(p, func() {
		sectionHeading(p, locales.OverviewActiveCohortsTitle(), len(cards))
		maxCols := 3
		if mainW > 0 {
			switch {
			case mainW < 560:
				maxCols = 1
			case mainW < 880:
				maxCols = 2
			}
		}
		cols := min(len(cards), maxCols)
		ui.Box().Style(s.Width(s.Fill), s.Columns(s.Repeat(cols, s.Fr(1))), s.Gap(t.Space(3))).Children(func() {
			for _, card := range cards {
				card := card
				a.overviewCohortCard(p, card)
			}
		})
		if a.schoolOverview.GraduatedCount > 0 {
			a.overviewGraduatedBanner(p)
		}
	})
}

func (a *app) overviewGraduatedBanner(p uiPalette) {
	t := p.theme
	text := fmt.Sprintf(locales.OverviewGraduatedArchiveHint(), formatInt(a.schoolOverview.GraduatedCount))
	row := linkRow(p, text, func() {
		ui.Icon(iconCohort).Style(s.Width(16), s.Height(16), s.TextColor(p.muted), s.NoShrink(true))
		ui.Text(text).Style(s.FontSize(bodySize(t)), s.TextColor(p.inkSecondary), s.Grow(1), s.Shrink(1), s.MinWidth(0))
		ui.Icon(iconArrowRight).Style(s.Width(16), s.Height(16), s.TextColor(p.muted), s.NoShrink(true))
	})
	row.OnClick(func() {
		a.cohortArchiveFilter = 1
		a.cohortDetailOpen = false
		a.navigateTo(pageCohorts)
	})
}

func (a *app) overviewCohortCard(p uiPalette, card store.CohortOverviewCard) {
	t := p.theme
	cohort := card.Cohort
	title := a.cohortName(cohort.EnrollmentYear)
	panel(p).Style(s.Width(s.Fill), s.Padding(t.Space(5)), s.Gap(t.Space(3))).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(t.Space(2))).Children(func() {
			ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(t.Space(1))).Children(func() {
				ui.Text(title).Style(s.FontSize(sectionSize(t)), s.FontWeight(500), s.TextColor(p.ink), s.SingleLine(true))
				ui.Textf("%s · %s", a.classOfName(cohort.GraduationYear), a.academicYearLabel(cohort.CurrentAcademicYearStart)).
					Style(s.FontSize(captionSize(t)), s.TextColor(p.muted), s.SingleLine(true))
			})
			badge(p, a.stageName(cohort.CurrentPhase), toneAccent)
		})

		ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(t.Space(4))).Children(func() {
			metricInline(p, uint64(card.ClassCount), locales.ReadinessClasses())
			metricInline(p, uint64(card.ActiveStudents), locales.ReadinessStudents())
			metricInline(p, uint64(card.ExamCount), locales.CohortMetricExams())
		})

		rule()

		ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Align(s.Center), s.Gap(t.Space(2))).Children(func() {
			examText := locales.OverviewCohortNoExam()
			if card.LatestExamName != "" {
				examText = fmt.Sprintf(locales.OverviewCohortLatestExam(), card.LatestExamName)
			}
			ui.Text(examText).Style(s.FontSize(captionSize(t)), s.TextColor(p.inkSecondary), s.Grow(1), s.Shrink(1), s.MinWidth(0), s.SingleLine(true)).Tooltip(examText)
			if card.LatestExamID > 0 {
				if card.HasOfficialRun {
					badge(p, locales.OverviewLatestOfficial(), toneSuccess)
				} else {
					badge(p, locales.OverviewLatestPending(), toneNeutral)
				}
			}
		})

		ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(t.Space(2))).Children(func() {
			enterBtn := plainButton(locales.OverviewEnterCohort())
			enterBtn.OnClick(func() {
				a.cohortDetailTab = 0
				a.openCohortDetail(cohort.ID)
				a.navigateTo(pageCohorts)
			})
			examBtn := textButton(locales.OverviewViewRecentExams())
			examBtn.OnClick(func() {
				if card.LatestExamID > 0 {
					a.openExamForCohort(card.LatestExamID, cohort.ID)
				} else {
					a.selectedExamID = 0
					a.examCohortID = 0
					a.navigateTo(pageExams)
				}
			})
		})
	})
}

func (a *app) overviewTeacherOccupancySection(p uiPalette) {
	t := p.theme
	var activeTotal, singleCount, multiCount, idleCount, inactiveCount int
	for _, occ := range a.teacherOccupancy {
		if occ.Status == store.TeacherStatusInactive {
			inactiveCount++
			continue
		}
		activeTotal++
		switch occ.Status {
		case store.TeacherStatusActiveSingle:
			singleCount++
		case store.TeacherStatusActiveMulti:
			multiCount++
		case store.TeacherStatusIdle:
			idleCount++
		}
	}

	section(p, func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(t.Space(3))).Children(func() {
			sectionHeading(p, locales.OverviewOccupancyTitle(), len(a.teacherOccupancy))
			ui.Spacer()
			if activeTotal > 0 {
				occupied := singleCount + multiCount
				ui.Textf(locales.OverviewOccupancySummary(), formatInt(occupied), formatInt(idleCount)).
					Style(s.FontSize(captionSize(t)), s.TextColor(p.muted), s.FontFeatures("tnum"), s.NoShrink(true))
			}
		})
		if activeTotal > 0 {
			occupied := singleCount + multiCount
			ratio := float32(occupied) / float32(activeTotal) * 100
			if ratio > 100 {
				ratio = 100
			}
			panel(p).Style(s.Width(s.Fill), s.Padding(t.Space(3), t.Space(4)), s.Gap(t.Space(2))).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(t.Space(3))).Children(func() {
					ui.Meter(float64(occupied), 0, float64(activeTotal), &ui.MeterLevels{
						NormalColor: p.success.Alpha(0.72),
					}).Style(
						s.Grow(1), s.Shrink(1), s.MinWidth(0),
						s.Height(6), s.Radius(uiRadiusFull),
						s.Background(p.ink.Alpha(0.08)),
					).Label(locales.OverviewOccupancyTitle())
					ui.Textf("%.0f%%", ratio).Style(
						s.FontSize(captionSize(t)), s.FontWeight(s.Medium),
						s.TextColor(p.inkSecondary), s.FontFeatures("tnum"), s.NoShrink(true),
					)
				})
				ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Align(s.Center), s.Gap(t.Space(4))).Children(func() {
					ui.Row().Style(s.Align(s.Center), s.Gap(t.Space(1.5))).Children(func() {
						ui.Box().Style(s.Width(8), s.Height(8), s.Radius(4), s.Background(p.success.Alpha(0.72)), s.NoShrink(true))
						ui.Textf("%s %s", locales.OverviewOccupancyAssigned(), formatInt(occupied)).
							Style(s.FontSize(captionSize(t)), s.TextColor(p.muted), s.FontFeatures("tnum"))
					})
					ui.Row().Style(s.Align(s.Center), s.Gap(t.Space(1.5))).Children(func() {
						ui.Box().Style(s.Width(8), s.Height(8), s.Radius(4), s.Background(p.ink.Alpha(0.16)), s.NoShrink(true))
						ui.Textf("%s %s", locales.OverviewOccupancyIdle(), formatInt(idleCount)).
							Style(s.FontSize(captionSize(t)), s.TextColor(p.muted), s.FontFeatures("tnum"))
					})
				})
			})
		}
		ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(t.Space(3))).Children(func() {
			jump := func(filter string) {
				a.teacherOccupancyFilter = filter
				a.teacherProfileOpen = false
				a.navigateTo(pageFaculty)
			}
			kpiCard(p, kpiCardProps{
				Key:       "occ-total",
				Title:     locales.OverviewOccupancyTotal(),
				Value:     formatInt(activeTotal),
				Clickable: true,
				OnClick:   func() { jump("") },
			})
			kpiCard(p, kpiCardProps{
				Key:       "occ-single",
				Title:     locales.OverviewOccupancySingle(),
				Value:     formatInt(singleCount),
				Clickable: true,
				OnClick:   func() { jump(store.TeacherStatusActiveSingle) },
			})
			kpiCard(p, kpiCardProps{
				Key:       "occ-multi",
				Title:     locales.OverviewOccupancyMulti(),
				Value:     formatInt(multiCount),
				Clickable: true,
				OnClick:   func() { jump(store.TeacherStatusActiveMulti) },
			})
			kpiCard(p, kpiCardProps{
				Key:       "occ-idle",
				Title:     locales.OverviewOccupancyIdle(),
				Value:     formatInt(idleCount),
				Clickable: true,
				OnClick:   func() { jump(store.TeacherStatusIdle) },
			})
			kpiCard(p, kpiCardProps{
				Key:       "occ-inactive",
				Title:     locales.OverviewOccupancyInactive(),
				Value:     formatInt(inactiveCount),
				Clickable: true,
				OnClick:   func() { jump(store.TeacherStatusInactive) },
			})
		})
	})
}

func (a *app) overviewRecentExamsCard(p uiPalette) {
	t := p.theme
	exams := a.schoolOverview.RecentExams
	panel(p).Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(t.Space(5)), s.Gap(t.Space(3))).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.MinHeight(controlHeight(t)), s.Align(s.Center), s.Gap(t.Space(2))).Children(func() {
			sectionHeading(p, locales.OverviewRecentExamsTitle(), len(exams))
			ui.Spacer()
			if len(exams) > 0 {
				textButton(locales.OverviewViewRecentExams()).OnClick(func() {
					a.selectedExamID = 0
					a.navigateTo(pageExams)
				})
			}
		})
		if len(exams) == 0 {
			smallEmptyState(p, locales.OverviewNoExams())
			return
		}
		limit := min(len(exams), 6)
		ui.Column().Style(s.Width(s.Fill), s.Gap(0)).Children(func() {
			for idx := 0; idx < limit; idx++ {
				exam := exams[idx]
				if idx > 0 {
					rule()
				}
				title := a.examBatchLabel(exam)
				row := listRowButton(title).
					Style(s.Height(0), s.MinHeight(56), s.Padding(t.Space(2), t.Space(3)), s.Align(s.Center))
				row.Children(func() {
					ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(t.Space(3))).Children(func() {
						ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(t.Space(1))).Children(func() {
							ui.Text(title).Style(s.FontSize(bodySize(t)), s.FontWeight(500), s.TextColor(p.ink), s.SingleLine(true)).Tooltip(title)
							ui.Textf(locales.ExamListMeta(), a.academicYearLabel(exam.AcademicYearStart),
								a.examTermName(exam.Term), exam.ExamDate).
								Style(s.FontSize(captionSize(t)), s.TextColor(p.muted), s.FontFeatures("tnum"), s.SingleLine(true))
						})
						if len(exam.Cohorts) > 0 {
							ui.Text(pluralCount(len(exam.Cohorts), locales.ExamCohortCountOne(), locales.ExamCohortCount())).
								Style(s.FontSize(captionSize(t)), s.TextColor(p.muted), s.FontFeatures("tnum"), s.NoShrink(true))
						}
						statusBadge(p, exam.Status, a.examStatusName(exam.Status))
					})
				})
				row.OnClick(func() {
					a.openExamForCohort(exam.ID, 0)
				})
			}
		})
	})
}

type overviewAlertRow struct {
	Key    string
	Text   string
	Tone   badgeTone
	Action func()
}

func (a *app) overviewRemindersCard(p uiPalette) {
	t := p.theme
	var alerts []overviewAlertRow

	multiCount := 0
	for _, occ := range a.teacherOccupancy {
		if occ.Status == store.TeacherStatusActiveMulti {
			multiCount++
		}
	}
	if multiCount > 0 {
		alerts = append(alerts, overviewAlertRow{
			Key:  "cross-grade-teachers",
			Text: fmt.Sprintf(locales.OverviewReminderCrossGrade(), formatInt(multiCount)),
			Tone: toneWarning,
			Action: func() {
				a.teacherOccupancyFilter = store.TeacherStatusActiveMulti
				a.teacherProfileOpen = false
				a.navigateTo(pageFaculty)
			},
		})
	}

	for _, card := range a.schoolOverview.ActiveCohorts {
		card := card
		cname := a.cohortName(card.Cohort.EnrollmentYear)
		if card.BlockingIssues > 0 {
			alerts = append(alerts, overviewAlertRow{
				Key:  fmt.Sprintf("blk-%d", card.Cohort.ID),
				Text: fmt.Sprintf(locales.OverviewReminderCohortBlocking(), cname, formatInt(card.BlockingIssues)),
				Tone: toneDanger,
				Action: func() {
					a.qualitySeverity = 1
					a.navigateTo(pageQuality)
				},
			})
		}
		if card.ClassCount == 0 {
			alerts = append(alerts, overviewAlertRow{
				Key:  fmt.Sprintf("cls-%d", card.Cohort.ID),
				Text: fmt.Sprintf(locales.OverviewReminderCohortSetup(), cname, locales.CohortTabClasses()),
				Tone: toneWarning,
				Action: func() {
					a.cohortDetailTab = 1
					a.openCohortDetail(card.Cohort.ID)
					a.navigateTo(pageCohorts)
				},
			})
		}
		if card.ActiveStudents == 0 {
			alerts = append(alerts, overviewAlertRow{
				Key:  fmt.Sprintf("stu-%d", card.Cohort.ID),
				Text: fmt.Sprintf(locales.OverviewReminderCohortSetup(), cname, locales.CohortTabStudents()),
				Tone: toneWarning,
				Action: func() {
					a.cohortDetailTab = 2
					a.cohortStudentsSubTab = 0
					a.openCohortDetail(card.Cohort.ID)
					a.navigateTo(pageCohorts)
				},
			})
		}
		if card.AssignmentCount == 0 {
			alerts = append(alerts, overviewAlertRow{
				Key:  fmt.Sprintf("assign-%d", card.Cohort.ID),
				Text: fmt.Sprintf(locales.OverviewReminderCohortSetup(), cname, locales.CohortTabAssignments()),
				Tone: toneWarning,
				Action: func() {
					a.cohortDetailTab = 1
					a.cohortDangerState().classView = 1
					a.openCohortDetail(card.Cohort.ID)
					a.navigateTo(pageCohorts)
				},
			})
		}
		if card.BaselineCount == 0 {
			alerts = append(alerts, overviewAlertRow{
				Key:  fmt.Sprintf("base-%d", card.Cohort.ID),
				Text: fmt.Sprintf(locales.OverviewReminderCohortSetup(), cname, locales.CohortTabBaselines()),
				Tone: toneWarning,
				Action: func() {
					a.cohortDetailTab = 1
					a.cohortDangerState().classView = 2
					a.openCohortDetail(card.Cohort.ID)
					a.navigateTo(pageCohorts)
				},
			})
		}
		if card.LatestAssessmentID > 0 && !card.HasOfficialRun {
			assessID := card.LatestAssessmentID
			examName := card.LatestExamName
			alerts = append(alerts, overviewAlertRow{
				Key:  fmt.Sprintf("assess-%d", card.Cohort.ID),
				Text: fmt.Sprintf(locales.OverviewReminderCohortPendingAssess(), cname, examName),
				Tone: toneWarning,
				Action: func() {
					a.selectAssessment(assessID)
					a.navigateTo(pageAssessments)
				},
			})
		}
	}

	panel(p).Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(t.Space(5)), s.Gap(t.Space(3))).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.MinHeight(controlHeight(t)), s.Align(s.Center), s.Gap(t.Space(2))).Children(func() {
			sectionHeading(p, locales.OverviewRemindersTitle(), len(alerts))
		})
		if len(alerts) == 0 {
			ui.Row().Style(s.Grow(1), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(t.Space(3)), s.Padding(t.Space(6))).Children(func() {
				ui.Icon(iconCircleCheck).Style(s.Width(20), s.Height(20), s.TextColor(p.success), s.NoShrink(true))
				ui.Text(locales.OverviewRemindersClear()).Style(s.FontSize(bodySize(t)), s.TextColor(p.inkSecondary), s.Pretty(true))
			})
			return
		}
		limit := min(len(alerts), 8)
		ui.Column().Style(s.Width(s.Fill), s.Gap(0)).Children(func() {
			for index := 0; index < limit; index++ {
				alert := alerts[index]
				if index > 0 {
					rule()
				}
				dotColor := p.warning
				if alert.Tone == toneDanger {
					dotColor = p.danger
				}
				row := linkRow(p, alert.Text, func() {
					ui.Box().Style(s.Width(8), s.Height(8), s.Radius(4), s.Background(dotColor), s.NoShrink(true))
					ui.Text(alert.Text).Style(s.FontSize(bodySize(t)), s.TextColor(p.ink), s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Pretty(true))
					ui.Icon(iconArrowRight).Style(s.Width(16), s.Height(16), s.TextColor(p.muted), s.NoShrink(true))
				}).Style(s.MinHeight(56), s.Padding(t.Space(2), t.Space(3)))
				if alert.Action != nil {
					action := alert.Action
					row.OnClick(action)
				}
			}
		})
	})
}

func (a *app) stageReviewBanner(p uiPalette) {
	stage := a.displayStage()
	if stage.ReviewStatus != "pending" || a.stageNoticeDismissed[stage.ID] {
		return
	}
	t := p.theme
	panel(p).Style(s.Width(s.Fill), s.Radius(uiRadiusXL), s.Padding(t.Space(3), t.Space(4)), s.Gap(t.Space(2))).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Align(s.Start), s.Gap(t.Space(3))).Children(func() {
			ui.Row().Style(s.Grow(1), s.Shrink(1), s.MinWidth(t.Space(60)), s.Align(s.Start), s.Gap(t.Space(2))).Children(func() {
				ui.Icon(iconAlert).Style(s.Width(iconSizeSM), s.Height(iconSizeSM), s.TextColor(p.warning), s.NoShrink(true))
				ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(0)).Children(func() {
					ui.Textf(locales.StageAdvanceTitle(),
						a.academicYearLabel(stage.AcademicYearStart)).Style(s.FontSize(bodySize(t)), s.FontWeight(600))
					ui.Textf(locales.StageAdvanceBody(), a.stageName(stage.GradeLevel),
						formatInt(a.stageCounts.Classes), formatInt(a.stageCounts.TeachingGroups), formatInt(a.stageCounts.Assignments)).
						Style(s.FontSize(bodySize(t)), s.TextColor(p.inkSecondary), s.Pretty(true))
				})
			})
			ui.Row().Style(s.Wrap(true), s.NoShrink(true), s.Gap(t.Space(2))).Children(func() {
				plainButton(locales.StageReviewConfirm()).OnClick(func() {
					if err := a.store.ConfirmStageReview(context.Background(), stage.ID); err != nil {
						a.settingsError = err.Error()
						a.bump()
						return
					}
					a.reloadSelectedCohort(context.Background())
					a.notifyMain(locales.StageReviewConfirmedToast())
					a.bump()
				})
				plainButton(locales.StageReviewView()).OnClick(func() {
					a.stageReviewOpen = true
					a.bump()
				})
				plainButton(locales.StageReviewLater()).OnClick(func() {
					if a.stageNoticeDismissed == nil {
						a.stageNoticeDismissed = map[int64]bool{}
					}
					a.stageNoticeDismissed[stage.ID] = true
					a.bump()
				})
			})
		})
	})
}

func (a *app) stageReviewModal(p uiPalette) {
	stage := a.displayStage()
	if a.stageReviewOpen && stage.ID == 0 {
		a.stageReviewOpen = false
	}
	t := p.theme
	modal(&a.stageReviewOpen, modalProps{
		Key:        "stage-review",
		Title:      fmt.Sprintf(locales.StageReviewTitle(), a.copiedStageLabel(stage)),
		OkText:     locales.StageReviewOpenPrep(),
		CancelText: locales.Close(),
		OnOk: func() {
			a.stageReviewOpen = false
			a.prepOpen = true
			a.bump()
		},
		OnClose: a.bump,
	}, func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space(4))).Children(func() {
			ui.Text(locales.StageReviewBody()).Style(s.FontSize(bodySize(t)), s.TextColor(p.muted), s.Pretty(true))
			ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space(2))).Children(func() {
				a.summaryMetricRow(p, locales.ReadinessClasses(), formatInt(a.stageCounts.Classes))
				a.summaryMetricRow(p, locales.StageReviewTeachingGroups(),
					formatInt(a.stageCounts.TeachingGroups))
				a.summaryMetricRow(p, locales.ReadinessAssignments(), formatInt(a.stageCounts.Assignments))
				a.summaryMetricRow(p, locales.ReadinessStudents(), formatInt(a.stageCounts.Students))
			})
		})
	})
}

func (a *app) copiedStageLabel(stage store.CohortStage) string {
	if stage.CopiedFromStageID == nil {
		return fmt.Sprintf(locales.StageOption(), a.stageName(stage.GradeLevel),
			a.academicYearLabel(stage.AcademicYearStart))
	}
	for _, previous := range a.cohortStages {
		if previous.ID != *stage.CopiedFromStageID {
			continue
		}
		return fmt.Sprintf(locales.StageOption(), a.stageName(previous.GradeLevel),
			a.academicYearLabel(previous.AcademicYearStart))
	}
	return fmt.Sprintf(locales.StageOption(), a.stageName(stage.GradeLevel),
		a.academicYearLabel(stage.AcademicYearStart))
}

func examMatchesStage(exam store.Exam, cohort *store.Cohort, stage store.CohortStage) (store.ExamCohort, bool) {
	if cohort == nil {
		return store.ExamCohort{}, false
	}
	for _, item := range exam.Cohorts {
		if item.CohortID == cohort.ID && item.GradeLevelAtExam == stage.GradeLevel &&
			exam.AcademicYearStart == stage.AcademicYearStart {
			return item, true
		}
	}
	return store.ExamCohort{}, false
}

func batchMatchesStage(batch store.Batch, stage store.CohortStage) bool {
	start, err := school.ParseAcademicYearStart(batch.AcademicYear)
	if err != nil {
		return false
	}
	return start == stage.AcademicYearStart && batch.Grade == stage.GradeLevel
}

func (a *app) academicYearLabelForBatch(batch store.Batch) string {
	start, err := school.ParseAcademicYearStart(batch.AcademicYear)
	if err != nil {
		return batch.AcademicYear
	}
	return a.academicYearLabel(start)
}

func (a *app) newCohortModal(p uiPalette) {
	t := p.theme
	modal(&a.newCohortOpen, modalProps{
		Key:        "new-cohort",
		Title:      locales.NewCohortTitle(),
		OkText:     locales.CohortCreate(),
		CancelText: locales.PlanCancel(),
		OnOk: func() {
			a.createCohort()
			a.bump()
		},
		OnClose: func() {
			a.newCohortError = ""
			a.newCohortKeepG3 = false
			a.bump()
		},
	}, func() {
		yearSig := ui.NewSignal(int(a.newCohortYear))
		ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space(4))).Children(func() {
			ui.Text(locales.NewCohortSubtitle()).Style(s.FontSize(bodySize(t)), s.TextColor(p.muted), s.Pretty(true))
			a.dialogForm(func() {
				a.dialogField("enrollment-year", locales.EnrollmentYear(),
					fmt.Sprintf(locales.CohortYearRange(), 1990, a.academicYearStart), func() {
						numberField(&a.newCohortYear, 1990, float64(a.academicYearStart), 1,
							locales.EnrollmentYear(), func() {
								yearSig.Set(int(a.newCohortYear))
							})
					})
			})
			ui.Dynamic(func() {
				year := yearSig.Get()
				index := school.StageIndex(year, a.academicYearStart)
				ui.Textf(locales.CohortPreview(), year, a.stageIndexName(index),
					school.GraduationYear(year)).Style(s.FontSize(bodySize(t)), s.TextColor(p.inkSecondary))
				if index > school.StageThird {
					checkboxField(&a.newCohortKeepG3, locales.CohortCreateKeepG3Option())
				}
			})
			if a.newCohortError != "" {
				notice(p, noticeDanger, a.newCohortError)
			}
		})
	})
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func (a *app) helpPage(p uiPalette) {
	t := p.theme
	importGuideItems := []struct{ label, body string }{
		{locales.HelpStudents(), locales.HelpStudentsRequirement()},
		{locales.HelpAssignments(), locales.HelpAssignmentsRequirement()},
		{locales.HelpBaseline(), locales.HelpBaselineRequirement()},
		{locales.HelpScores(), locales.HelpScoresRequirement()},
		{locales.HelpCutoffs(), locales.HelpCutoffsRequirement()},
		{locales.HelpTargets(), locales.HelpTargetsRequirement()},
	}
	glossaryItems := []struct{ label, body string }{
		{locales.HelpTermCohort(), locales.HelpTermCohortBody()},
		{locales.HelpTermClassOf(), locales.HelpTermClassOfBody()},
		{locales.HelpTermStage(), locales.HelpTermStageBody()},
		{locales.HelpTermYear(), locales.HelpTermYearBody()},
		{locales.HelpTermBaseline(), locales.HelpTermBaselineBody()},
		{locales.HelpTermMerged(), locales.HelpTermMergedBody()},
	}
	ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.MaxWidth(820), s.Gap(t.Space(5)), s.Padding(0, 0, t.Space(8), 0)).Children(func() {
			pageHeading(p, locales.NavHelp(), locales.HelpSubtitle(), nil)
			formGroup(p, locales.HelpImportGuide(), locales.HelpImportGuideHint(), nil, func() {
				for idx, item := range importGuideItems {
					if idx > 0 {
						rule()
					}
					a.helpRow(p, item.label, item.body)
				}
			})
			formGroup(p, locales.HelpGlossary(), "", nil, func() {
				for idx, item := range glossaryItems {
					if idx > 0 {
						rule()
					}
					a.helpRow(p, item.label, item.body)
				}
			})
		})
	})
}

func (a *app) helpRow(p uiPalette, label, body string) {
	t := p.theme
	ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space(1)), s.Padding(t.Space(0.5), 0)).Children(func() {
		ui.Text(label).Style(s.FontSize(bodySize(t)), s.FontWeight(s.Medium), s.TextColor(p.ink))
		ui.Text(body).Style(s.FontSize(bodySize(t)), s.LineHeight(1.5), s.TextColor(p.inkSecondary), s.Pretty(true))
	})
}
