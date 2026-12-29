package main

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"tally/internal/importer"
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

func (a *app) overviewPage(p uiPalette) {
	t := p.theme
	hasActive := len(a.schoolOverview.ActiveCohorts) > 0
	pageScroll(p, "overview-scroll", a.scrollState("overview"), func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(spaceXL(t)), s.Padding(0, 0, spaceXL(t), 0)).Children(func() {
			pageHeading(p, locales.OverviewTitle(), "", func() {
				labelledButton(locales.NewCohort(), iconPlus, !hasActive).OnClick(func() {
					a.openNewCohort()
					a.bump()
				})
				if hasActive {
					labelledButton(locales.OverviewQuickNewExam(), iconExams, true).OnClick(func() {
						a.openNewExam()
						a.bump()
					})
				}
			})

			a.overviewActiveCohortsSection(p)
			if !hasActive {
				return
			}
			a.overviewRecentExamsSection(p)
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

func (a *app) overviewActiveCohortsSection(p uiPalette) {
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
		panel(p).Key("quick-init-grades").Style(s.Width(s.Fill), s.Padding(spaceLG(t)), s.Gap(spaceLG(t))).Children(func() {
			ui.Text(locales.OverviewFirstGuideStep1()).Style(s.FontSize(sectionSize(t)), s.FontWeight(s.Semibold), s.TextColor(p.ink))
			ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Align(s.Center), s.Gap(t.Space(4))).Children(func() {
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
			ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Align(s.Center), s.Gap(t.Space(2))).Children(func() {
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
				plainButton(locales.OverviewGoImportBtn()).OnClick(func() {
					a.openDataImport(importer.KindSchoolRoster, 0, 0)
				})
			})
		})
		if a.schoolOverview.GraduatedCount > 0 {
			a.overviewGraduatedBanner(p)
		}
		return
	}

	section(p, func() {
		sectionHeading(p, locales.OverviewActiveCohortsTitle(), len(cards))
		panel(p).Style(s.Width(s.Fill), s.Padding(0), s.Gap(0), s.Overflow(s.Clip)).Children(func() {
			for idx, card := range cards {
				card := card
				if idx > 0 {
					rule()
				}
				cohort := card.Cohort
				title := a.sidebarCohortLabel(cohort)
				row := linkRow(p, title, func() {
					ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(spaceXS(t))).Children(func() {
						ui.Text(title).Style(s.FontSize(bodySize(t)), s.FontWeight(s.Semibold), s.TextColor(p.ink), s.SingleLine(true))
						classUnit := locales.ReadinessClasses()
						if card.ClassCount == 1 {
							classUnit = locales.ReadinessClassSingular()
						}
						studentUnit := locales.ReadinessStudents()
						if card.ActiveStudents == 1 {
							studentUnit = locales.ReadinessStudentSingular()
						}
						examUnit := locales.CohortMetricExams()
						if card.ExamCount == 1 {
							examUnit = locales.CohortMetricExamSingular()
						}
						ui.Textf("%s %s · %s %s · %s %s",
							formatInt(card.ClassCount), classUnit,
							formatInt(card.ActiveStudents), studentUnit,
							formatInt(card.ExamCount), examUnit,
						).Style(s.FontSize(captionSize(t)), s.TextColor(p.muted), s.FontFeatures("tnum"), s.SingleLine(true))
					})
					if card.LatestExamName != "" {
						status := locales.OverviewLatestPending()
						statusColor := p.muted
						if card.HasOfficialRun {
							status = locales.OverviewLatestOfficial()
							statusColor = p.accent
						}
						ui.Column().Style(s.Align(s.End), s.NoShrink(true), s.Gap(spaceXS(t))).Children(func() {
							ui.Text(card.LatestExamName).Style(s.FontSize(captionSize(t)), s.TextColor(p.ink), s.SingleLine(true))
							ui.Text(status).Style(s.FontSize(captionSize(t)), s.FontWeight(s.Medium), s.TextColor(statusColor), s.SingleLine(true))
						})
					}
					ui.Icon(iconArrowRight).Style(s.Width(16), s.Height(16), s.TextColor(p.muted), s.NoShrink(true))
				}).Style(s.Radius(0), s.MinHeight(56), s.Padding(spaceMD(t), spaceLG(t)))
				row.OnClick(func() {
					a.cohortDetailTab = 0
					a.openCohortDetail(cohort.ID)
					a.navigateTo(pageCohorts)
				})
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

func (a *app) overviewRecentExamsSection(p uiPalette) {
	t := p.theme
	exams := a.schoolOverview.RecentExams
	section(p, func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(t.Space(2))).Children(func() {
			sectionHeading(p, locales.OverviewRecentExamsTitle(), len(exams))
			ui.Spacer()
			if len(exams) > 0 {
				textButton(locales.OverviewViewAllExams()).OnClick(func() {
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
		panel(p).Style(s.Width(s.Fill), s.Padding(0), s.Gap(0), s.Overflow(s.Clip)).Children(func() {
			for idx := 0; idx < limit; idx++ {
				exam := exams[idx]
				if idx > 0 {
					rule()
				}
				title := a.examBatchLabel(exam)
				row := linkRow(p, title, func() {
					ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(spaceXS(t))).Children(func() {
						ui.Text(title).Style(s.FontSize(bodySize(t)), s.FontWeight(s.Semibold), s.TextColor(p.ink), s.SingleLine(true)).Tooltip(title)
						ui.Textf(locales.ExamListMeta(), a.academicYearLabel(exam.AcademicYearStart),
							a.examTermName(exam.Term), exam.ExamDate).
							Style(s.FontSize(captionSize(t)), s.TextColor(p.muted), s.FontFeatures("tnum"), s.SingleLine(true))
					})
					ui.Text(a.examStatusName(exam.Status)).Style(s.FontSize(captionSize(t)), s.TextColor(p.muted), s.NoShrink(true))
					ui.Icon(iconArrowRight).Style(s.Width(16), s.Height(16), s.TextColor(p.muted), s.NoShrink(true))
				}).Style(s.Radius(0), s.MinHeight(56), s.Padding(spaceMD(t), spaceLG(t)))
				row.OnClick(func() {
					a.openExamForCohort(exam.ID, 0)
				})
			}
		})
	})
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
			a.dialogForm(func() {
				a.dialogField("enrollment-year", locales.EnrollmentYear(), "", func() {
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
