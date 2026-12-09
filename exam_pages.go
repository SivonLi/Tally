package main

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/AstraFoundry/design/packages/mygo/sunbeam"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/chart"

	"tally/internal/importer"
	"tally/internal/school"
	"tally/internal/store"
	"tally/locales"
)

func (a *app) examsPage(c *ui.Context, p uiPalette) {
	if a.examPrepOpen {
		a.examPrepPage(c, p)
		return
	}
	if a.store == nil {
		errorState(c, p, locales.StoreUnavailable(), locales.StoreUnavailableHint(), func() {
			a.loadError = ""
			a.load()
		}, func() {
			a.openSettings()
		})
		return
	}
	if a.selectedExamID != 0 {
		a.examDetailPage(c, p)
		return
	}
	t := p.theme
	ui.Column(c).Fill().Gap(t.Space(4)).Children(func() {
		a.examHubSubnav(c, p, 0)
		pageHeading(c, p, locales.NavExams(), locales.ExamsPageSubtitle(), func() {
			if labelledButton(c, locales.ExamNew(), iconPlus, len(a.exams) == 0).Clicked() {
				a.openNewExam()
			}
		})
		if a.examError != "" {
			notice(c, p, noticeDanger, a.examError)
		}
		if a.examMessage != "" {
			notice(c, p, noticeSuccess, a.examMessage)
		}
		if len(a.exams) == 0 {
			emptyState(c, p, iconExams, locales.ExamsEmpty(), locales.ExamsEmptyHint(), func() {
				if labelledButton(c, locales.ExamNew(), iconPlus, len(a.exams) == 0).Clicked() {
					a.openNewExam()
				}
			})
			return
		}
		ui.Scroll(c).Fill().Children(func() {
			ui.Column(c).FillWidth().Gap(t.Space(2)).Children(func() {
				for _, exam := range a.exams {
					exam := exam
					title := a.examBatchLabel(exam)
					row := linkRow(c.Key("exam-row-"+strconv.FormatInt(exam.ID, 10)), p, title, func() {
						ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(0).Children(func() {
							ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
								ui.Text(c, title).FontSize(bodySize(t)).FontWeight(600).
									SingleLine().MinWidth(0).Shrink(1).Tooltip(title)
								badge(c, p, a.examTypeName(exam.ExamType), toneAccent)
							})
							ui.Textf(c, locales.ExamListMeta(), a.academicYearLabel(exam.AcademicYearStart),
								a.examTermName(exam.Term), exam.ExamDate).
								FontSize(captionSize(t)).TextColor(p.muted).FontFeatures("tnum").
								SingleLine().MinWidth(0)
						})
						ui.Column(c).Shrink(0).Gap(0).AlignItems(ui.End).Children(func() {
							ui.Text(c, pluralCount(len(exam.Cohorts), locales.ExamCohortCountOne(), locales.ExamCohortCount())).
								FontSize(bodySize(t)).FontFeatures("tnum").SingleLine()
							statusBadge(c, p, exam.Status, a.examStatusName(exam.Status))
						})
					})
					if row.Clicked() {
						a.selectExam(exam.ID)
					}
				}
			})
		})
	})
}

type examGuardState struct {
	Open    bool
	Pending func()
}

func (a *app) examReadyForAssessment() bool {
	if a.examAssessment.ID == 0 {
		return false
	}
	if a.examAssessment.Archived || a.examAssessment.CurrentRunID != 0 {
		return true
	}
	return a.examCohort.ScoreCount > 0 &&
		(len(a.examSubjectCutoffs)+len(a.examTierCutoffs)) > 0 &&
		a.examCohort.ClassTargetCount > 0
}

func (a *app) examDetailPage(c *ui.Context, p uiPalette) {
	t := p.theme
	if a.exam.ID == 0 {
		a.selectedExamID = 0
		a.examsPage(c, p)
		return
	}
	root := ui.Column(c).Fill().Gap(t.Space(4))
	guard := ui.Local(root, "exam-targets-guard-state", func() examGuardState { return examGuardState{} })
	guardExamNav := func(action func()) {
		if action == nil {
			return
		}
		if !a.examTargetsDirty() {
			action()
			return
		}
		guard.Pending = action
		guard.Open = true
	}
	root.Children(func() {
		ui.Row(c).FillWidth().Wrap().AlignItems(ui.End).Gap(t.Space(3)).Children(func() {
			ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(0).Children(func() {
				ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
					ui.Text(c, a.exam.Name).FontSize(titleSize(t)).FontWeight(500).
						SingleLine().MinWidth(0).Shrink(1).Tooltip(a.exam.Name).
						Role(ui.RoleHeading).Level(1)
					badge(c, p, a.examTypeName(a.exam.ExamType), toneAccent)
					if a.examAssessment.Archived {
						badge(c, p, locales.ExamArchivedBadge(), toneWarning)
					}
				})
				ui.Textf(c, locales.ExamDetailMeta(), a.examAcademicYearLabel(),
					a.examTermName(a.exam.Term), a.exam.ExamDate).
					FontSize(captionSize(t)).TextColor(p.muted).FontFeatures("tnum").SingleLine()
			})
			ui.Row(c).Wrap().Shrink(0).Gap(t.Space(2)).Children(func() {
				noScoreOrResult := a.examCohort.ScoreCount == 0 && a.examAssessment.CurrentRunID == 0 && !a.examAssessment.Archived
				if a.examAssessment.ID != 0 && noScoreOrResult {
					if labelledButton(c, locales.ExamImportArchivedAction(), iconImport, false).Clicked() {
						guardExamNav(func() {
							a.openDataImport(importer.KindArchivedResults, a.exam.ID, a.examCohort.CohortID)
						})
					}
				}
				if a.examAssessment.ID != 0 {
					btnLabel := locales.ExamEnterAssessmentBtn()
					if a.examAssessment.Archived {
						btnLabel = locales.ExamArchivedViewResults()
					}
					primaryAssess := a.examReadyForAssessment() && !a.examTargetsDirty()
					if labelledButton(c, btnLabel, iconCalculate, primaryAssess).Clicked() {
						guardExamNav(func() {
							a.selectAssessment(a.examAssessment.ID)
							a.navigateTo(pageAssessments)
						})
					}
				}
				if labelledButton(c, locales.ExamPrepOpen(), iconQuality, false).Clicked() {
					guardExamNav(func() {
						a.examPrepOpen = true
					})
				}
				if labelledButton(c, locales.ExamNew(), iconPlus, false).Clicked() {
					a.openNewExam()
				}
			})
		})
		if len(a.exam.Cohorts) > 1 {
			a.examCohortPillSwitcher(c, p, guardExamNav)
		}
		if a.examAssessment.Archived {
			notice(c, p, noticeInfo, locales.ExamArchivedNotice())
		}
		if a.examError != "" {
			notice(c, p, noticeDanger, a.examError)
		}
		if a.examMessage != "" {
			notice(c, p, noticeSuccess, a.examMessage)
		}
		a.examSummary(c, p)
		nextTab := a.examTab
		if tabBar(c, p, "exam-detail-tabs", &nextTab,
			[]string{locales.ExamTabRoster(), locales.ExamTabScores(), locales.ExamTabCutoffs(),
				locales.ExamTabTargets(), locales.ExamTabGroups(), locales.ExamTabQuality()},
			locales.ExamViewLabel()) && nextTab != a.examTab {
			targetTab := nextTab
			guardExamNav(func() {
				a.examTab = targetTab
			})
		}
		switch a.examTab {
		case 1:
			a.examScoresTab(c, p)
		case 2:
			a.examCutoffsTab(c, p)
		case 3:
			a.examTargetsTab(c, p)
		case 4:
			a.examStatGroupsTab(c, p)
		case 5:
			a.examQualityTab(c, p)
		default:
			a.examRosterTab(c, p)
		}
	})
	if guard.Open || guard.Pending != nil {
		act := unsavedGuardModal(c, p, "exam-targets-guard", &guard.Open, "", "")
		switch act {
		case unsavedGuardStay:
			guard.Pending = nil
		case unsavedGuardDiscard:
			a.resetExamTargetDrafts()
			pending := guard.Pending
			guard.Pending = nil
			if pending != nil {
				pending()
			}
		case unsavedGuardSave:
			a.saveExamTargets()
			if a.examError == "" {
				pending := guard.Pending
				guard.Pending = nil
				if pending != nil {
					pending()
				}
			} else {
				guard.Pending = nil
			}
		}
	}
}

func (a *app) examCohortPillLabel(cohort store.ExamCohort) string {
	return fmt.Sprintf(locales.SidebarCohortLabel(), a.stageName(cohort.GradeLevelAtExam), cohort.EnrollmentYear)
}

// examCohortPillSwitcher 在多届联考详情顶部提供等宽可切换的年级胶囊条（含就绪状态圆点），
// 遵循 Sunbeam 分段等宽与 Flat 凹槽/滑块规范，切换前经过 guardExamNav 未保存保护。
func (a *app) examCohortPillSwitcher(c *ui.Context, p uiPalette, guardExamNav func(func())) {
	t := p.theme
	sb := sunbeam.Colors(c)
	cohorts := a.exam.Cohorts
	if len(cohorts) <= 1 {
		return
	}
	labels := make([]string, len(cohorts))
	chosen := 0
	for i, cohort := range cohorts {
		labels[i] = a.examCohortPillLabel(cohort)
		if cohort.CohortID == a.examCohortID {
			chosen = i
		}
	}
	next := chosen

	const wellInset float32 = 4
	const segPad float32 = 14
	const dotSize float32 = 6
	const dotGap float32 = 6
	trackH := controlHeight(t)
	segH := trackH - 2*wellInset

	segW := float32(0)
	for _, option := range labels {
		w, _ := c.MeasureText(0, ui.Span{Text: option, Font: t.Font, Size: bodySize(t), Weight: 500})
		segW = max(segW, w+dotSize+dotGap+2*segPad+2)
	}
	totalNeed := float32(len(labels))*segW + float32(len(labels)-1)*wellInset + 2*wellInset

	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
		parts := ui.SegmentedBase(c.Key("exam-cohort-pills"), &next, len(labels))
		track := parts.Track.Width(totalNeed).MaxWidthPercent(100).Height(trackH).Shrink(1).MinWidth(0).
			Padding(wellInset).Gap(wellInset).Radius(trackH / 2).Label(locales.ExamCohortSelect())
		sunbeam.Well(c, track)

		thumbW := segW
		if bounds := track.Bounds(); bounds.W > 0 {
			avail := (bounds.W - 2*wellInset - float32(len(labels)-1)*wellInset) / float32(len(labels))
			if avail > 0 {
				thumbW = min(segW, avail)
			}
		}

		track.Children(func() {
			x := track.AnimateTo("thumb", float32(chosen)*(thumbW+wellInset), ui.Animation{Spring: segmentSpring})
			thumb := ui.Box(c).Width(thumbW).Height(segH).Radius(segH / 2).
				Absolute().Left(wellInset + x).Top(wellInset).PassThrough()
			sunbeam.Thumb(c, thumb)

			for index, cohort := range cohorts {
				option := labels[index]
				dotColor := p.borderStrong
				switch {
				case cohort.RosterCount > 0 && cohort.ScoreCount > 0:
					dotColor = p.success
				case cohort.RosterCount > 0 || cohort.ScoreCount > 0:
					dotColor = p.warning
				}
				segment := parts.Segment(index).Grow(1).Shrink(1).MinWidth(0).Height(segH).Radius(segH/2).
					PaddingX(segPad).Center().Cursor(ui.CursorPointer).
					Border(1, ui.Transparent).ZIndex(1).
					Label(option).Tooltip(a.examCohortLabel(cohort))
				color := sb.MutedForeground
				if index == chosen || segment.Hovered() {
					color = sb.Foreground
				}
				segment.TextColor(color)
				segment.Children(func() {
					ui.Row(c).AlignItems(ui.Center).Justify(ui.Center).Gap(dotGap).MinWidth(0).Shrink(1).Children(func() {
						ui.Box(c).Size(dotSize, dotSize).Radius(sunbeam.RadiusFull).Background(dotColor).Shrink(0)
						ui.Text(c, option).FontSize(bodySize(t)).FontWeight(500).
							SingleLine().MinWidth(0).Shrink(1)
					})
				})
			}
		})
	})

	if next != chosen && next >= 0 && next < len(cohorts) {
		nextCohortID := cohorts[next].CohortID
		guardExamNav(func() {
			a.examCohortID = nextCohortID
			a.reloadExamData(context.Background())
		})
	}
}

func (a *app) examSummary(c *ui.Context, p uiPalette) {
	t := p.theme
	blocking, warnings := examIssueCounts(a.examQuality)
	ui.Row(c).FillWidth().Wrap().AlignItems(ui.Center).Gap(t.Space(5)).Children(func() {
		metricInline(c, p, uint64(a.examCohort.RosterCount), locales.ExamTabRoster())
		metricInline(c, p, uint64(a.examCohort.ScoreCount), locales.ExamTabScores())
		metricInline(c, p, uint64(len(a.examSubjectCutoffs)+len(a.examTierCutoffs)), locales.ExamTabCutoffs())
		metricInline(c, p, uint64(a.examCohort.ClassTargetCount), locales.ExamTabTargets())
		metricInline(c, p, uint64(len(a.examStatGroups)), locales.ExamTabGroups())
		if blocking > 0 {
			badge(c, p, fmt.Sprintf("%s %s", formatInt(blocking), locales.ExamQualityBlocking()), toneDanger)
		}
		if warnings > 0 {
			badge(c, p, fmt.Sprintf("%s %s", formatInt(warnings), locales.ExamQualityWarnings()), toneWarning)
		}
	})
}

func examIssueCounts(issues []store.ExamQualityIssue) (int, int) {
	blocking := 0
	warnings := 0
	for _, issue := range issues {
		if issue.Severity == "blocking" {
			blocking++
		} else {
			warnings++
		}
	}
	return blocking, warnings
}

func (a *app) examRosterTab(c *ui.Context, p uiPalette) {
	t := p.theme
	ui.Column(c).Grow(1).Shrink(1).MinHeight(0).Gap(t.Space(2)).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.End).Wrap().Gap(t.Space(2)).Children(func() {
			ui.Column(c).MinWidth(240).MaxWidth(360).Grow(1).Children(func() {
				next := a.examRosterQuery
				searchField(c, &next, locales.ExamSearchRoster(), locales.ExamSearchRoster())
				if next != a.examRosterQuery {
					a.examRosterQuery = next
					a.examRosterPage = 0
					a.reloadExamData(context.Background())
				}
			})
			if a.examDefaultTrack == "" {
				for _, track := range a.tracks {
					if track.Enabled {
						a.examDefaultTrack = track.Key
						break
					}
				}
			}
			ui.Spacer(c)
			genBtn := labelledButton(c, locales.ExamGenerateRoster(), iconStudents, false)
			genBtn.Disabled(a.examAssessment.Archived)
			if genBtn.Clicked() {
				a.generateExamRoster()
			}
			impBtn := labelledButton(c, locales.ExamImportRoster(), iconImports, !a.examAssessment.Archived && !a.examReadyForAssessment())
			impBtn.Disabled(a.examAssessment.Archived)
			if impBtn.Clicked() {
				a.openDataImport(importer.KindRoster, a.exam.ID, a.examCohort.CohortID)
			}
		})
		if len(a.examRoster) == 0 {
			if strings.TrimSpace(a.examRosterQuery) != "" {
				emptyState(c, p, iconStudents, locales.FilterEmptyTitle(), locales.FilterEmptyHint(), func() {
					if plainButton(c, locales.ClearFilters()).Clicked() {
						a.examRosterQuery = ""
						a.examRosterPage = 0
						a.reloadExamData(context.Background())
					}
				})
				return
			}
			emptyState(c, p, iconStudents, locales.ExamRosterEmpty(), locales.ExamRosterEmptyHint(), func() {
				btn := labelledButton(c, locales.ExamGenerateRoster(), iconStudents, !a.examAssessment.Archived)
				btn.Disabled(a.examAssessment.Archived)
				if btn.Clicked() {
					a.generateExamRoster()
				}
			})
			return
		}
		ui.Text(c, pluralCount(a.examRosterTotal, locales.DataRecordCountOne(), locales.DataRecordCount())).
			FontSize(captionSize(t)).TextColor(p.muted).FontFeatures("tnum")
		hasStudentNo := false
		for _, entry := range a.examRoster {
			if strings.TrimSpace(entry.StudentNo) != "" {
				hasStudentNo = true
				break
			}
		}
		a.examRosterTable.RowHeight = tableRowHeight(t)
		a.examRosterTable.Key = func(row int) any { return a.examRoster[row].StudentID }
		columns := make([]ui.TableColumn, 0, 6)
		if hasStudentNo {
			columns = append(columns, ui.TableColumn{Title: locales.ColumnStudentNo(), Width: tableColWidth(c, t.Space(24), locales.ColumnStudentNo(), "20260001", 0)})
		}
		columns = append(columns,
			ui.TableColumn{Title: locales.ColumnName(), Width: tableColWidth(c, t.Space(28), locales.ColumnName(), "欧阳长风", 0)},
			ui.TableColumn{Title: locales.ColumnClass(), Width: tableColWidth(c, t.Space(24), locales.ColumnClass(), "高一10班", 0)},
			ui.TableColumn{Title: locales.ImportFieldExamNo(), Width: tableColWidth(c, t.Space(28), locales.ImportFieldExamNo(), "202601001", 0)},
			ui.TableColumn{Title: locales.ColumnTrack(), Width: tableColWidth(c, t.Space(24), locales.ColumnTrack(), "物理类", 0)},
			ui.TableColumn{Title: locales.ColumnStatus(), Width: 0},
		)
		ui.Table(c, &a.examRosterTable, columns, len(a.examRoster), func(row, col int) {
			entry := a.examRoster[row]
			logicalCol := col
			if !hasStudentNo {
				logicalCol = col + 1
			}
			switch logicalCol {
			case 0:
				cellText(c, p, entry.StudentNo).FontFeatures("tnum")
			case 1:
				cellText(c, p, entry.Name)
			case 2:
				cellText(c, p, entry.ClassName)
			case 3:
				mutedCellText(c, p, entry.ExamNo).FontFeatures("tnum")
			case 4:
				cellText(c, p, a.trackName(entry.Track, entry.Track))
			case 5:
				mutedCellText(c, p, a.statusName(entry.Status))
			}
		}).Label(locales.ExamTabRoster()).Grow(1).Shrink(1).MinHeight(0).Fill()
		paginationBar(c, p, "exam-roster", &a.examRosterPage, &a.examRosterPageSize, a.examRosterTotal, func() {
			a.reloadExamData(context.Background())
		})
	})
}

func (a *app) examScoresTab(c *ui.Context, p uiPalette) {
	t := p.theme
	ui.Column(c).Grow(1).Shrink(1).MinHeight(0).Gap(t.Space(2)).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.End).Wrap().Gap(t.Space(2)).Children(func() {
			ui.Column(c).MinWidth(240).MaxWidth(360).Grow(1).Children(func() {
				next := a.examScoreQuery
				searchField(c, &next, locales.ExamSearchScores(), locales.ExamSearchScores())
				if next != a.examScoreQuery {
					a.examScoreQuery = next
					a.examScorePage = 0
					a.reloadExamData(context.Background())
				}
			})
			subjectLabels, subjectCodes := a.examSubjectLabels()
			chosenSubject := subjectLabels[0]
			for index, code := range subjectCodes {
				if code == a.examScoreSubject {
					chosenSubject = subjectLabels[index]
				}
			}
			nextSubject := chosenSubject
			selectField(c, "exam-data-subject", &nextSubject, subjectLabels, locales.DataFilterSubject()).Width(t.Space(32))
			if nextSubject != chosenSubject {
				for index, label := range subjectLabels {
					if label == nextSubject {
						a.examScoreSubject = subjectCodes[index]
						a.examScorePage = 0
						a.reloadExamData(context.Background())
						break
					}
				}
			}
			classLabels, classIDs := a.examClassLabels()
			chosenClass := classLabels[0]
			for index, id := range classIDs {
				if id == a.examScoreClass {
					chosenClass = classLabels[index]
				}
			}
			nextClass := chosenClass
			selectField(c, "exam-data-class", &nextClass, classLabels, locales.DataFilterClass()).Width(t.Space(32))
			if nextClass != chosenClass {
				for index, label := range classLabels {
					if label == nextClass {
						a.examScoreClass = classIDs[index]
						a.examScorePage = 0
						a.reloadExamData(context.Background())
						break
					}
				}
			}
			ui.Spacer(c)
			impBtn := labelledButton(c, locales.ExamImportScores(), iconImports, !a.examAssessment.Archived && !a.examReadyForAssessment())
			impBtn.Disabled(a.examAssessment.Archived)
			if impBtn.Clicked() {
				a.openDataImport(importer.KindScores, a.exam.ID, a.examCohort.CohortID)
			}
		})
		if len(a.examScoreSummaries) > 0 || len(a.examScoreBands) > 0 {
			collapsibleSection(c, p, "exam-score-stats", &a.examScoresStatsOpen, locales.ExamScoreStatsToggle(), func() {
				ui.Column(c).FillWidth().Gap(t.Space(3)).Padding(t.Space(2), 0).Children(func() {
					if len(a.examScoreSummaries) > 0 {
						ui.Row(c).FillWidth().Wrap().Gap(t.Space(5)).Children(func() {
							for _, summary := range a.examScoreSummaries {
								ui.Column(c).MinWidth(168).Gap(0).Children(func() {
									ui.Row(c).AlignItems(ui.Center).Gap(t.Space(1)).Children(func() {
										subj := a.subjectName(summary.Subject, summary.Subject)
										ui.Text(c, subj).FontSize(captionSize(t)).TextColor(p.muted).
											Grow(1).Shrink(1).MinWidth(0).SingleLine().Tooltip(subj)
										ui.Textf(c, locales.ExamAverage(), summary.Average).FontSize(captionSize(t)).
											TextColor(p.inkSecondary).FontFeatures("tnum").Shrink(0)
									})
									ui.Textf(c, locales.ExamScoreMeta(), formatInt(summary.Count), formatInt(summary.Missing)).
										FontSize(captionSize(t)).TextColor(p.muted).FontFeatures("tnum").SingleLine()
								})
							}
						})
					}
					a.examScoreStatistics(c, p)
				})
			})
		}
		if len(a.examScores) == 0 {
			if strings.TrimSpace(a.examScoreQuery) != "" || a.examScoreSubject != "" || a.examScoreClass != 0 {
				emptyState(c, p, iconExams, locales.FilterEmptyTitle(), locales.FilterEmptyHint(), func() {
					if plainButton(c, locales.ClearFilters()).Clicked() {
						a.examScoreQuery = ""
						a.examScoreSubject = ""
						a.examScoreClass = 0
						a.examScorePage = 0
						a.reloadExamData(context.Background())
					}
				})
				return
			}
			emptyState(c, p, iconExams, locales.ExamScoresEmpty(), locales.ExamScoresEmptyHint(), func() {
				impBtn := labelledButton(c, locales.ExamImportScores(), iconImports, !a.examAssessment.Archived)
				impBtn.Disabled(a.examAssessment.Archived)
				if impBtn.Clicked() {
					a.openDataImport(importer.KindScores, a.exam.ID, a.examCohort.CohortID)
				}
			})
			return
		}
		ui.Text(c, pluralCount(a.examScoresTotal, locales.DataRecordCountOne(), locales.DataRecordCount())).
			FontSize(captionSize(t)).TextColor(p.muted).FontFeatures("tnum")
		hasScoreStudentNo := false
		for _, item := range a.examScores {
			if strings.TrimSpace(item.StudentNo) != "" {
				hasScoreStudentNo = true
				break
			}
		}
		a.examScoresTable.RowHeight = tableRowHeight(t)
		a.examScoresTable.Key = func(row int) any {
			item := a.examScores[row]
			return fmt.Sprintf("%d:%s:%s:%s", row, item.StudentNo, item.Name, item.Subject)
		}
		columns := make([]ui.TableColumn, 0, 6)
		if hasScoreStudentNo {
			columns = append(columns, ui.TableColumn{Title: locales.ColumnStudentNo(), Width: tableColWidth(c, t.Space(18), locales.ColumnStudentNo(), "20260001", 0)})
		}
		columns = append(columns,
			ui.TableColumn{Title: locales.ColumnName(), Width: tableColWidth(c, t.Space(28), locales.ColumnName(), "欧阳长风", 0)},
			ui.TableColumn{Title: locales.ColumnClass(), Width: tableColWidth(c, t.Space(24), locales.ColumnClass(), "高一10班", 0)},
			ui.TableColumn{Title: locales.BaselineSubject(), Width: tableColWidth(c, t.Space(20), locales.BaselineSubject(), "思想政治", 0)},
			ui.TableColumn{Title: locales.ExamScore(), Width: tableColWidth(c, t.Space(18), locales.ExamScore(), "100.0", 0), Align: ui.End},
			ui.TableColumn{Title: locales.ExamFlag(), Width: 0},
		)
		ui.Table(c, &a.examScoresTable, columns, len(a.examScores), func(row, col int) {
			item := a.examScores[row]
			logicalCol := col
			if !hasScoreStudentNo {
				logicalCol = col + 1
			}
			switch logicalCol {
			case 0:
				cellText(c, p, item.StudentNo).FontFeatures("tnum")
			case 1:
				cellText(c, p, item.Name)
			case 2:
				cellText(c, p, item.ClassName)
			case 3:
				cellText(c, p, a.subjectName(item.Subject, item.Subject))
			case 4:
				if item.Score == nil {
					ui.Text(c, "-").TextColor(p.muted)
				} else {
					ui.Text(c, formatDecimal(*item.Score, 1)).FontFeatures("tnum")
				}
			case 5:
				if item.Flag == "" {
					ui.Text(c, "-").TextColor(p.muted)
				} else {
					badge(c, p, a.examFlagName(item.Flag), toneWarning)
				}
			}
		}).Label(locales.ExamTabScores()).Grow(1).Shrink(1).MinHeight(t.Space(40)).Fill()
		paginationBar(c, p, "exam-scores", &a.examScorePage, &a.examScorePageSize, a.examScoresTotal, func() {
			a.reloadExamData(context.Background())
		})
	})
}

func (a *app) examScoreStatistics(c *ui.Context, p uiPalette) {
	t := p.theme
	subject := a.examScoreSubject
	if subject == "" && len(a.examScoreSummaries) > 0 {
		for _, summary := range a.examScoreSummaries {
			if summary.Count == 0 {
				continue
			}
			for _, band := range a.examScoreBands {
				if band.Subject == summary.Subject {
					subject = summary.Subject
					break
				}
			}
			if subject != "" {
				break
			}
		}
		if subject == "" {
			subject = a.examScoreSummaries[0].Subject
		}
	}
	bands := make([]store.ExamScoreBand, 0, 10)
	for _, band := range a.examScoreBands {
		if band.Subject == subject {
			bands = append(bands, band)
		}
	}
	averages := make([]store.ExamClassAverage, 0, len(a.examClasses))
	for _, average := range a.examClassAverages {
		if average.Subject == subject {
			averages = append(averages, average)
		}
	}
	if len(bands) == 0 {
		return
	}
	sectionRule(c, p, func() {
		ui.Textf(c, locales.ExamScoreDistribution(), a.subjectName(subject, subject)).
			FontSize(bodySize(t)).FontWeight(600)
		labels := make([]string, 0, len(bands))
		values := make([]float64, 0, len(bands))
		for _, band := range bands {
			labels = append(labels, fmt.Sprintf("%.0f–%.0f", band.Lower, band.Upper))
			values = append(values, float64(band.Count))
		}
		x := chart.NewBand(labels...).Padding(0.25, 0.1)
		_, high := chart.Extent(values...)
		if high < 1 {
			high = 1
		}
		y := chart.NewLinear(0, high).Nice(4)
		chart.Plot(c, chart.Axes{Left: y.Ticks(4), Bottom: x.Ticks()},
			func(area ui.Element) {
				for index, band := range bands {
					bar := chart.Rect(c, x.Band(index), y.Span(0, float64(band.Count))).
						Background(p.ink).Radius(t.Space(1))
					bar.Label(labels[index] + " " + formatInt(band.Count))
					bar.Tooltip(labels[index] + " " + formatInt(band.Count))
				}
			}).Label(locales.ExamScoreDistribution()).Height(t.Space(48)).Gap(t.Space(2)).FontFeatures("tnum")
		if len(averages) > 0 {
			rule(c)
			ui.Text(c, locales.ExamClassComparison()).FontSize(bodySize(t)).FontWeight(600)
			ui.Row(c).Wrap().Gap(t.Space(4)).Children(func() {
				for _, average := range averages {
					ui.Textf(c, locales.ExamClassAverageLine(), average.ClassName,
						formatDecimal(average.Average, 1), formatInt(average.Count)).
						FontSize(captionSize(t)).TextColor(p.inkSecondary).FontFeatures("tnum")
				}
			})
		}
	})
}

func (a *app) examFlagName(flag string) string {
	switch flag {
	case "absent":
		return locales.ExamFlagAbsent()
	case "violation":
		return locales.ExamFlagViolation()
	case "cheating":
		return locales.ExamFlagCheating()
	case "invalid":
		return locales.ExamFlagInvalid()
	default:
		return flag
	}
}

type examCutoffFormState struct {
	ExamCohortID int64
	Track        string
	Subjects     map[string]float64
	Tiers        map[string]float64
	Open         bool
}

func (a *app) examCutoffsTab(c *ui.Context, p uiPalette) {
	t := p.theme
	trackLabels := make([]string, 0, len(a.tracks))
	trackKeys := make([]string, 0, len(a.tracks))
	for _, tr := range a.tracks {
		if !tr.Enabled {
			continue
		}
		trackLabels = append(trackLabels, a.trackName(tr.Key, tr.Name))
		trackKeys = append(trackKeys, tr.Key)
	}
	root := ui.Column(c).Grow(1).Shrink(1).MinHeight(0).Gap(t.Space(3))
	form := ui.Local(root, "exam-cutoff-manual-form", func() examCutoffFormState {
		return examCutoffFormState{Open: len(a.examSubjectCutoffs)+len(a.examTierCutoffs) == 0}
	})
	if len(trackKeys) > 0 && (form.Track == "" || form.ExamCohortID != a.examCohort.ID) {
		if form.Track == "" {
			form.Track = trackKeys[0]
		}
		form.ExamCohortID = a.examCohort.ID
		form.Subjects = map[string]float64{}
		form.Tiers = map[string]float64{}
		for _, sc := range a.examSubjectCutoffs {
			if sc.Track == form.Track {
				form.Subjects[sc.Subject] = sc.Cutoff
			}
		}
		for _, tc := range a.examTierCutoffs {
			if tc.Track == form.Track {
				form.Tiers[tc.TierKey] = tc.Cutoff
			}
		}
	}
	root.Children(func() {
		ui.Row(c).Children(func() {
			ui.Spacer(c)
			impBtn := labelledButton(c, locales.ExamImportCutoffs(), iconImports, !a.examAssessment.Archived && !a.examReadyForAssessment())
			impBtn.Disabled(a.examAssessment.Archived)
			if impBtn.Clicked() {
				a.openDataImport(importer.KindCutoffs, a.exam.ID, a.examCohort.CohortID)
			}
		})
		ui.Scroll(c).Grow(1).Shrink(1).MinHeight(0).Children(func() {
			ui.Column(c).FillWidth().Gap(t.Space(4)).Children(func() {
				if len(trackKeys) > 0 && !a.examAssessment.Archived {
					collapsibleSection(c, p, "exam-cutoff-manual-section", &form.Open, locales.ExamCutoffManualTitle(), func() {
						ui.Column(c).FillWidth().Gap(t.Space(3)).Children(func() {
							chosenTrack := trackLabels[0]
							for idx, key := range trackKeys {
								if key == form.Track {
									chosenTrack = trackLabels[idx]
									break
								}
							}
							nextTrack := chosenTrack
							selectField(c, "exam-cutoff-manual-track", &nextTrack, trackLabels, locales.ColumnTrack()).Width(t.Space(40))
							if nextTrack != chosenTrack {
								for idx, lbl := range trackLabels {
									if lbl == nextTrack {
										form.Track = trackKeys[idx]
										form.Subjects = map[string]float64{}
										form.Tiers = map[string]float64{}
										for _, sc := range a.examSubjectCutoffs {
											if sc.Track == form.Track {
												form.Subjects[sc.Subject] = sc.Cutoff
											}
										}
										for _, tc := range a.examTierCutoffs {
											if tc.Track == form.Track {
												form.Tiers[tc.TierKey] = tc.Cutoff
											}
										}
										break
									}
								}
							}
							ui.Text(c, locales.ExamCutoffSubjectLineTitle()).FontSize(captionSize(t)).FontWeight(600).TextColor(p.muted)
							ui.Row(c).FillWidth().Wrap().Gap(t.Space(3)).Children(func() {
								for _, sub := range a.subjects {
									if !sub.Enabled {
										continue
									}
									sub := sub
									maxMark := sub.FullMark
									if maxMark <= 0 {
										maxMark = 150
									}
									val := form.Subjects[sub.Key]
									ui.Column(c).Width(t.Space(32)).Gap(t.Space(1)).Children(func() {
										lbl := a.subjectName(sub.Key, sub.Name)
										ui.Text(c, lbl).FontSize(captionSize(t)).TextColor(p.muted).SingleLine()
										numberField(c, &val, 0, maxMark, 0.5, lbl)
									})
									form.Subjects[sub.Key] = val
								}
							})
							if len(a.examTierKeys) > 0 {
								ui.Text(c, locales.ExamCutoffTotalLineTitle()).FontSize(captionSize(t)).FontWeight(600).TextColor(p.muted)
								ui.Row(c).FillWidth().Wrap().Gap(t.Space(3)).Children(func() {
									for _, tier := range a.examTierKeys {
										tier := tier
										val := form.Tiers[tier]
										ui.Column(c).Width(t.Space(32)).Gap(t.Space(1)).Children(func() {
											lbl := a.tierName(tier)
											ui.Text(c, lbl).FontSize(captionSize(t)).TextColor(p.muted).SingleLine()
											numberField(c, &val, 0, 1000, 0.5, lbl)
										})
										form.Tiers[tier] = val
									}
								})
							}
							ui.Row(c).Children(func() {
								if labelledButton(c, locales.ExamCutoffSaveBtn(), iconCheck, false).Clicked() {
									a.saveExamCutoffsManual(form.Track, form.Subjects, form.Tiers)
								}
							})
						})
					})
				}
				sectionHeading(c, p, locales.ExamSubjectCutoffs(), len(a.examSubjectCutoffs))
				if len(a.examSubjectCutoffs) == 0 {
					smallEmptyState(c, p, locales.ExamCutoffsEmpty())
				} else {
					rule(c)
					for _, cutoff := range a.examSubjectCutoffs {
						ui.Row(c).FillWidth().Gap(t.Space(2)).MinHeight(t.Space(9)).
							Padding(t.Space(2), t.Space(3)).Children(func() {
							ui.Text(c, a.subjectName(cutoff.Subject, cutoff.Subject)).Width(t.Space(24)).
								SingleLine()
							ui.Text(c, a.trackName(cutoff.Track, cutoff.Track)).Grow(1).SingleLine().
								TextColor(p.muted)
							ui.Text(c, formatDecimal(cutoff.Cutoff, 1)).FontFeatures("tnum").
								Width(t.Space(14)).TextAlign(ui.End)
						})
					}
				}
				sectionHeading(c, p, locales.ExamTierCutoffs(), len(a.examTierCutoffs))
				if len(a.examTierCutoffs) == 0 {
					smallEmptyState(c, p, locales.ExamCutoffsEmpty())
				} else {
					rule(c)
					for _, cutoff := range a.examTierCutoffs {
						ui.Row(c).FillWidth().Gap(t.Space(2)).MinHeight(t.Space(9)).
							Padding(t.Space(2), t.Space(3)).Children(func() {
							ui.Text(c, a.tierName(cutoff.TierKey)).MinWidth(116).SingleLine()
							ui.Text(c, a.trackName(cutoff.Track, cutoff.Track)).Grow(1).SingleLine().
								TextColor(p.muted)
							ui.Text(c, formatDecimal(cutoff.Cutoff, 1)).FontFeatures("tnum").
								Width(t.Space(14)).TextAlign(ui.End)
						})
					}
				}
				sectionHeading(c, p, locales.ExamCutoffImpact(), len(a.examCutoffImpacts))
				if len(a.examCutoffImpacts) == 0 {
					smallEmptyState(c, p, locales.ExamCutoffsEmpty())
				} else {
					rule(c)
					for _, impact := range a.examCutoffImpacts {
						ui.Row(c).FillWidth().Gap(t.Space(2)).MinHeight(t.Space(9)).
							Padding(t.Space(2), t.Space(3)).Children(func() {
							ui.Text(c, a.subjectName(impact.Subject, impact.Subject)).Width(t.Space(24)).
								SingleLine()
							ui.Text(c, a.trackName(impact.Track, impact.Track)).Grow(1).SingleLine().
								TextColor(p.muted)
							ui.Text(c, formatDecimal(impact.Cutoff, 1)).FontFeatures("tnum").
								Width(t.Space(14)).TextAlign(ui.End)
							ui.Textf(c, locales.ExamCutoffImpactRate(), formatInt(impact.Reached),
								formatInt(impact.Rostered), formatPercent(impact.ReachedRatio)).
								FontFeatures("tnum").TextColor(p.inkSecondary).
								MinWidth(188).TextAlign(ui.End)
						})
					}
				}
			})
		})
	})
}

func (a *app) examTargetsTab(c *ui.Context, p uiPalette) {
	t := p.theme
	ui.Column(c).Grow(1).Shrink(1).MinHeight(0).Gap(t.Space(2)).Children(func() {
		ui.Row(c).FillWidth().Wrap().AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
			ui.Text(c, locales.ExamTargetsHint()).FontSize(captionSize(t)).TextColor(p.muted).
				Grow(1).Shrink(1).MinWidth(0).Pretty()
			if a.examTargetsDirty() {
				badge(c, p, locales.UnsavedGuardTitle(), toneWarning)
			}
			copyBtn := labelledButton(c, locales.WorkbenchCopyPrevTargets(), iconCopy, false)
			copyBtn.Disabled(a.examAssessment.Archived)
			if copyBtn.Clicked() {
				a.copyPreviousExamTargets()
			}
			impBtn := labelledButton(c, locales.ExamImportTargets(), iconImports, false)
			impBtn.Disabled(a.examAssessment.Archived)
			if impBtn.Clicked() {
				a.openDataImport(importer.KindTargets, a.exam.ID, a.examCohort.CohortID)
			}
			saveBtn := labelledButton(c, locales.ExamSaveTargets(), iconCheck, !a.examAssessment.Archived && (a.examTargetsDirty() || !a.examReadyForAssessment()))
			saveBtn.Disabled(a.examAssessment.Archived)
			if saveBtn.Clicked() {
				a.saveExamTargets()
			}
		})
		if len(a.examClasses) == 0 || len(a.examTierKeys) == 0 {
			emptyState(c, p, iconBaseline, locales.ExamTargetsEmpty(), locales.ExamTargetsEmptyHint(), func() {
				if len(a.examClasses) == 0 {
					if labelledButton(c, locales.NavCohorts(), iconCohort, true).Clicked() {
						a.openBaseDataTabForPage(pageCohorts)
					}
				} else {
					impBtn := labelledButton(c, locales.ExamImportTargets(), iconImports, !a.examAssessment.Archived)
					impBtn.Disabled(a.examAssessment.Archived)
					if impBtn.Clicked() {
						a.openDataImport(importer.KindTargets, a.exam.ID, a.examCohort.CohortID)
					}
				}
			})
			return
		}
		a.examTargetsTable.RowHeight = tableRowHeight(t)
		a.examTargetsTable.Key = func(row int) any { return a.examClasses[row].ID }
		columns := []ui.TableColumn{{Title: locales.ColumnClass(), Width: t.Space(18)}}
		for _, tier := range a.examTierKeys {
			columns = append(columns, ui.TableColumn{Title: a.tierName(tier), Width: t.Space(32), Align: ui.End})
		}
		ui.Table(c, &a.examTargetsTable, columns, len(a.examClasses), func(row, col int) {
			class := a.examClasses[row]
			if col == 0 {
				cellText(c, p, class.Name)
				return
			}
			tier := a.examTierKeys[col-1]
			value := a.examTargetDrafts[examTargetKey(class.ID, tier)]
			if value == nil {
				empty := 0.0
				value = &empty
			}
			numberField(c, value, 0, 10000, 1, class.Name+" "+a.tierName(tier))
		}).Label(locales.ExamTabTargets()).Grow(1).Shrink(1).MinHeight(0).Fill()
	})
}

func (a *app) examStatGroupsTab(c *ui.Context, p uiPalette) {
	t := p.theme
	root := ui.Column(c).Grow(1).Shrink(1).MinHeight(0).Gap(t.Space(2))
	onlyMerged := ui.Local(root, "stat-groups-only-merged", func() bool { return false })
	subjFilter := ui.Local(root, "stat-groups-subj", func() string { return "" })
	root.Children(func() {
		ui.Row(c).FillWidth().Wrap().AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
			if len(a.examStatGroups) > 0 {
				subjLabels, subjCodes := a.examSubjectLabels()
				chosenSubj := subjLabels[0]
				for idx, code := range subjCodes {
					if code == *subjFilter {
						chosenSubj = subjLabels[idx]
						break
					}
				}
				nextSubj := chosenSubj
				selectField(c, "exam-groups-subject", &nextSubj, subjLabels, locales.DataFilterSubject()).Width(t.Space(32))
				if nextSubj != chosenSubj {
					for idx, lbl := range subjLabels {
						if lbl == nextSubj {
							*subjFilter = subjCodes[idx]
							break
						}
					}
				}
				checkboxField(c, onlyMerged, locales.ExamStatGroupsOnlyMerged())
			}
			ui.Spacer(c)
			newBtn := labelledButton(c, locales.ExamNewStatGroup(), iconPlus, !a.examAssessment.Archived && !a.examReadyForAssessment())
			newBtn.Disabled(a.examAssessment.Archived)
			if newBtn.Clicked() {
				a.openStatGroupEditor(nil)
			}
		})
		if len(a.examStatGroups) == 0 {
			emptyState(c, p, iconGroups, locales.ExamGroupsEmpty(), locales.ExamGroupsEmptyHint(), func() {
				newBtn := labelledButton(c, locales.ExamNewStatGroup(), iconPlus, !a.examAssessment.Archived)
				newBtn.Disabled(a.examAssessment.Archived)
				if newBtn.Clicked() {
					a.openStatGroupEditor(nil)
				}
			})
			return
		}
		visible := make([]store.ExamStatGroup, 0, len(a.examStatGroups))
		for _, g := range a.examStatGroups {
			if *onlyMerged && len(g.Members) <= 1 {
				continue
			}
			if *subjFilter != "" && g.Subject != *subjFilter {
				continue
			}
			visible = append(visible, g)
		}
		if len(visible) == 0 {
			emptyState(c, p, iconGroups, locales.FilterEmptyTitle(), locales.FilterEmptyHint(), func() {
				if plainButton(c, locales.ClearFilters()).Clicked() {
					*onlyMerged = false
					*subjFilter = ""
				}
			})
			return
		}
		ui.Scroll(c).Grow(1).Shrink(1).MinHeight(0).Children(func() {
			ui.Column(c).FillWidth().Gap(0).Children(func() {
				for _, group := range visible {
					group := group
					rule(c)
					ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(3)).Padding(t.Space(2.5), 0).Children(func() {
						ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(t.Space(0.5)).Children(func() {
							ui.Row(c).FillWidth().Wrap().AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
								ui.Text(c, group.Name).FontSize(bodySize(t)).FontWeight(600).SingleLine()
								badge(c, p, a.subjectName(group.Subject, group.Subject), toneNeutral)
								ui.Textf(c, locales.ExamStatGroupMeta(), group.LeadClassName,
									statGroupTargetText(group)).FontSize(captionSize(t)).TextColor(p.muted).FontFeatures("tnum")
								if group.Target == nil || *group.Target == 0 {
									badge(c, p, locales.ExamTargetMissing(), toneWarning)
								}
							})
							if len(group.Members) > 1 {
								members := make([]string, 0, len(group.Members))
								for _, member := range group.Members {
									members = append(members, member.Name)
								}
								ui.Text(c, strings.Join(members, locales.ListSeparator())).
									FontSize(captionSize(t)).TextColor(p.inkSecondary).SingleLine()
							}
						})
						ui.Row(c.Key("stat-group-actions-" + strconv.FormatInt(group.ID, 10))).Shrink(0).Gap(t.Space(2)).Children(func() {
							editBtn := plainButton(c, locales.Edit())
							editBtn.Disabled(a.examAssessment.Archived)
							if editBtn.Clicked() {
								a.openStatGroupEditor(&group)
							}
							delBtn := dangerButton(c, locales.Delete())
							delBtn.Disabled(a.examAssessment.Archived)
							if delBtn.Clicked() {
								a.statGroupDeleteOpen = true
								a.statGroupDeleteID = group.ID
								a.statGroupDeleteName = group.Name
							}
						})
					})
				}
			})
		})
	})
}

func (a *app) statGroupDeleteDialog(c *ui.Context, p uiPalette) {
	title := fmt.Sprintf(locales.ExamStatGroupDeleteTitle(), a.statGroupDeleteName)
	if confirmDangerModal(c, p, "stat-group-delete", &a.statGroupDeleteOpen, title,
		locales.ExamStatGroupDeleteBody(), locales.PlanCancel(), locales.Delete()) {
		a.deleteStatGroup(a.statGroupDeleteID)
	}
}

func statGroupTargetText(group store.ExamStatGroup) string {
	if group.Target == nil {
		return "-"
	}
	return formatTargetCount(*group.Target)
}

func (a *app) examQualityTab(c *ui.Context, p uiPalette) {
	t := p.theme
	blocking, warnings := examIssueCounts(a.examQuality)
	ui.Column(c).Grow(1).Shrink(1).MinHeight(0).Gap(t.Space(2)).Children(func() {
		ui.Row(c).FillWidth().Wrap().Gap(t.Space(2)).Children(func() {
			blockingTone := toneDanger
			if blocking == 0 {
				blockingTone = toneNeutral
			}
			warningTone := toneWarning
			if warnings == 0 {
				warningTone = toneNeutral
			}
			badge(c, p, fmt.Sprintf(locales.ExamQualityBlockingCount(), blocking), blockingTone)
			badge(c, p, fmt.Sprintf(locales.ExamQualityWarningCount(), warnings), warningTone)
			ui.Spacer(c)
			if plainButton(c, locales.ExamRevalidate()).Clicked() {
				a.reloadExamData(context.Background())
				if a.examError == "" {
					a.notifyMain(locales.QualityRevalidatedToast())
				}
			}
		})
		if len(a.examQuality) == 0 {
			emptyState(c, p, iconQuality, locales.ExamQualityEmpty(), locales.ExamQualityEmptyHint(), nil)
			return
		}
		a.examQualityListState.Key = func(row int) any {
			issue := a.examQuality[row]
			return fmt.Sprintf("%d:%s:%s:%s:%d", row, issue.Code, issue.StudentNo, issue.Subject, issue.Row)
		}
		ui.List(c, &a.examQualityListState, len(a.examQuality), func(row int) {
			issue := a.examQuality[row]
			tone := toneWarning
			if issue.Severity == "blocking" {
				tone = toneDanger
			}
			ui.Row(c).FillWidth().AlignItems(ui.Start).Gap(t.Space(2)).
				Padding(t.Space(1.5), 0).Children(func() {
				badge(c, p, a.examSeverityName(issue.Severity), tone)
				ui.Text(c, a.examQualityText(issue)).FontSize(bodySize(t)).
					Grow(1).Shrink(1).MinWidth(0).Pretty()
			})
		}).Label(locales.ExamTabQuality()).Grow(1).Shrink(1).MinHeight(0).Fill()
	})
}

func (a *app) examSeverityName(severity string) string {
	if severity == "blocking" {
		return locales.ExamQualityBlocking()
	}
	return locales.ExamQualityWarnings()
}

func (a *app) examQualityText(issue store.ExamQualityIssue) string {
	arg := func(index int) string {
		if index < len(issue.Args) {
			return issue.Args[index]
		}
		return ""
	}
	switch issue.Code {
	case "no_roster":
		return locales.ExamIssueNoRoster()
	case "missing_track":
		if strings.TrimSpace(issue.StudentNo) == "" {
			who := strings.TrimSpace(issue.ClassName + " " + issue.Name)
			return fmt.Sprintf(locales.ExamQualityStudentMissingTrackNoID(), who)
		}
		return fmt.Sprintf(locales.ExamIssueMissingTrack(), issue.Name, issue.StudentNo)
	case "missing_scores":
		if strings.TrimSpace(issue.StudentNo) == "" {
			who := strings.TrimSpace(issue.ClassName + " " + issue.Name)
			return fmt.Sprintf(locales.ExamQualityStudentMissingScoresNoID(), who)
		}
		return fmt.Sprintf(locales.ExamIssueMissingScores(), issue.Name, issue.StudentNo)
	case "score_out_of_range":
		return fmt.Sprintf(locales.ExamIssueScoreOutOfRange(), issue.Name, issue.StudentNo,
			a.subjectName(issue.Subject, issue.Subject), arg(0), arg(1))
	case "score_without_roster":
		return fmt.Sprintf(locales.ExamIssueScoreWithoutRoster(), arg(0))
	case "zero_class_target":
		return fmt.Sprintf(locales.ExamIssueZeroClassTarget(), issue.ClassName, a.tierName(issue.TierKey))
	case "empty_stat_group":
		return fmt.Sprintf(locales.ExamIssueEmptyStatGroup(), arg(0))
	case "zero_stat_group_target":
		return fmt.Sprintf(locales.ExamIssueZeroStatGroupTarget(), arg(0))
	case "missing_cutoff":
		return fmt.Sprintf(locales.ExamIssueMissingCutoff(), a.subjectName(issue.Subject, issue.Subject))
	default:
		return issue.Code
	}
}

func (a *app) examPrepPage(c *ui.Context, p uiPalette) {
	t := p.theme
	ui.Column(c).Fill().Gap(t.Space(4)).Children(func() {
		ui.Row(c).AlignItems(ui.End).Gap(t.Space(3)).Children(func() {
			ui.Column(c).Grow(1).Gap(0).Children(func() {
				ui.Text(c, locales.ExamPrepTitle()).FontSize(titleSize(t)).FontWeight(500).
					Role(ui.RoleHeading).Level(1)
				ui.Text(c, locales.ExamPrepSubtitle()).FontSize(bodySize(t)).TextColor(p.muted)
			})
			if a.examAssessment.ID != 0 {
				if labelledButton(c, locales.ExamEnterAssessmentBtn(), iconCalculate, true).Clicked() {
					a.examPrepOpen = false
					a.selectAssessment(a.examAssessment.ID)
					a.navigateTo(pageAssessments)
				}
			}
		})
		if a.selectedExamID == 0 {
			emptyState(c, p, iconExams, locales.ExamPrepNoExam(), locales.ExamPrepNoExamHint(), func() {
				if labelledButton(c, locales.ExamNew(), iconPlus, len(a.exams) == 0).Clicked() {
					a.openNewExam()
				}
			})
			return
		}
		ui.Scroll(c).Fill().Children(func() {
			ui.Column(c).FillWidth().Gap(0).Children(func() {
				steps := []struct {
					Kind  string
					Title string
					Body  string
					Count int
				}{
					{importer.KindRoster, locales.ExamTabRoster(), locales.ExamKindRosterPurpose(), a.examPrep.Roster},
					{importer.KindScores, locales.ExamTabScores(), locales.ExamKindScoresPurpose(), a.examPrep.Scores},
					{importer.KindCutoffs, locales.ExamTabCutoffs(), locales.ExamKindCutoffsPurpose(), a.examPrep.Cutoffs},
					{importer.KindTargets, locales.ExamTabTargets(), locales.ExamKindTargetsPurpose(), a.examPrep.Targets},
				}
				for _, step := range steps {
					step := step
					rule(c)
					ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(3)).
						Padding(t.Space(3), 0).Children(func() {
						ui.Column(c).Grow(1).MinWidth(0).Gap(t.Space(0.5)).Children(func() {
							ui.Text(c, step.Title).FontSize(bodySize(t)).FontWeight(600)
							ui.Text(c, step.Body).FontSize(captionSize(t)).TextColor(p.muted).Pretty()
						})
						if step.Count > 0 {
							ui.Textf(c, locales.DataRecordCount(), formatInt(step.Count)).FontSize(captionSize(t)).
								TextColor(p.muted).FontFeatures("tnum")
							if plainButton(c, locales.View()).Clicked() {
								a.examTab = examKindTab(step.Kind)
								a.examPrepOpen = false
							}
							return
						}
						if labelledButton(c, locales.PrepImport(), iconImports, false).Clicked() {
							a.openDataImport(step.Kind, a.exam.ID, a.examCohort.CohortID)
						}
					})
				}
			})
		})
	})
}

func examKindTab(kind string) int {
	switch kind {
	case importer.KindRoster:
		return 0
	case importer.KindScores:
		return 1
	case importer.KindCutoffs:
		return 2
	case importer.KindTargets:
		return 3
	default:
		return 0
	}
}

func (a *app) newExamModal(c *ui.Context, p uiPalette) {
	t := p.theme
	wasOpen := a.newExamOpen
	autoRosterVal := true
	autoRoster := &autoRosterVal
	if modal(c, &a.newExamOpen, modalProps{
		Key:        "new-exam",
		Title:      locales.ExamNewTitle(),
		OkText:     locales.ExamCreate(),
		CancelText: locales.PlanCancel(),
	}, func() {
		col := ui.Column(c).FillWidth().Gap(t.Space(4))
		localAuto := ui.Local(col, "new-exam-auto-roster", func() bool { return true })
		autoRoster = localAuto
		col.Children(func() {
			ui.Text(c, locales.ExamNewSubtitle()).FontSize(bodySize(t)).TextColor(p.muted).Pretty()
			a.dialogForm(c, func() {
				ui.Grid(c).FillWidth().ColumnTracks(ui.Fr(1), ui.Fr(1)).Gap(t.Space(4)).Children(func() {
					ui.Column(c).Gap(t.Space(2)).Children(func() {
						a.dialogField(c, "exam-year", locales.SettingsAcademicYear(), "", func() {
							yearVal := int(a.newExamYear)
							intField(c, &yearVal, school.MinAcademicYear, school.MaxAcademicYear, locales.SettingsAcademicYear())
							a.newExamYear = float64(yearVal)
						})
						a.dialogField(c, "exam-term", locales.ExamTerm(), "", func() {
							labels := []string{locales.ExamTermFirst(), locales.ExamTermSecond()}
							chosen := 0
							if a.newExamTerm >= 0 && a.newExamTerm < len(labels) {
								chosen = a.newExamTerm
							}
							next := labels[chosen]
							selectField(c, "new-exam-term", &next, labels, locales.ExamTerm())
							if next != labels[chosen] {
								for index, label := range labels {
									if label == next {
										a.newExamTerm = index
										break
									}
								}
							}
						})
						a.dialogField(c, "exam-type", locales.ExamType(), "", func() {
							labels := []string{
								locales.ExamTypeMidterm(), locales.ExamTypeFinal(), locales.ExamTypeGaokao(),
							}
							chosen := 0
							if a.newExamType >= 0 && a.newExamType < len(labels) {
								chosen = a.newExamType
							}
							next := labels[chosen]
							selectField(c, "new-exam-type", &next, labels, locales.ExamType())
							if next != labels[chosen] {
								for index, label := range labels {
									if label == next {
										a.newExamType = index
										break
									}
								}
							}
						})
					})
					ui.Column(c).Gap(t.Space(2)).Children(func() {
						a.dialogField(c, "exam-name", locales.ExamName(), "", func() {
							textField(c, &a.newExamName, locales.ExamName(), "")
						})
						a.dialogField(c, "exam-date", locales.ExamDate(), "", func() {
							dateField(c, &a.newExamDate, locales.ExamDate())
						})
					})
				})
			})
			ui.Column(c).Gap(t.Space(1)).Children(func() {
				ui.Text(c, locales.ExamCohorts()).FontSize(captionSize(t)).TextColor(p.muted)
				for _, cohort := range a.cohorts {
					cohort := cohort
					if a.newExamCohorts == nil {
						a.newExamCohorts = map[int64]bool{}
					}
					ui.Column(c.Key("new-exam-cohort-" + strconv.FormatInt(cohort.ID, 10))).FillWidth().Gap(t.Space(1)).Children(func() {
						checked := a.newExamCohorts[cohort.ID]
						checkboxField(c, &checked, fmt.Sprintf(locales.LabelQualifier(),
							a.cohortName(cohort.EnrollmentYear), a.classOfName(cohort.GraduationYear)))
						a.newExamCohorts[cohort.ID] = checked
						if !checked {
							return
						}
						marks := a.newExamMarks[cohort.ID]
						if marks == nil {
							marks = map[string]float64{}
							a.newExamMarks[cohort.ID] = marks
						}
						ui.Row(c).Wrap().Gap(t.Space(2)).Padding(t.Space(1), 0).Children(func() {
							for _, subject := range a.subjects {
								if !subject.Enabled {
									continue
								}
								subject := subject
								initVal := marks[subject.Key]
								if initVal == 0 {
									initVal = subject.FullMark
								}
								col := ui.Column(c.Key(fmt.Sprintf("new-exam-mark-%d-%s", cohort.ID, subject.Key))).Width(t.Space(32)).Gap(0)
								valPtr := ui.Local(col, "mark", func() float64 {
									return initVal
								})
								col.Children(func() {
									numberField(c, valPtr, 0.1, 10000, 1,
										a.subjectName(subject.Key, subject.Name))
									ui.Text(c, a.subjectName(subject.Key, subject.Name)).
										FontSize(captionSize(t)).TextColor(p.muted).SingleLine()
								})
								marks[subject.Key] = *valPtr
							}
						})
					})
				}
			})
			checkboxField(c, autoRoster, locales.ExamAutoGenerateRoster())
			if a.examError != "" {
				notice(c, p, noticeDanger, a.examError)
			}
		})
	}) {
		a.createExam(*autoRoster)
		return
	}
	if wasOpen && !a.newExamOpen {
		*autoRoster = true
		a.examError = ""
	}
}

func (a *app) statGroupModal(c *ui.Context, p uiPalette) {
	t := p.theme
	wasOpen := a.statGroupOpen
	if modal(c, &a.statGroupOpen, modalProps{
		Key:        "stat-group",
		Title:      locales.ExamStatGroupTitle(),
		OkText:     locales.Save(),
		CancelText: locales.PlanCancel(),
	}, func() {
		ui.Column(c).FillWidth().Gap(t.Space(3)).Children(func() {
			a.dialogForm(c, func() {
				ui.Grid(c).FillWidth().ColumnTracks(ui.Fr(1), ui.Fr(1)).Gap(t.Space(4)).Children(func() {
					ui.Column(c).Gap(t.Space(2)).Children(func() {
						a.dialogField(c, "stat-group-subject", locales.ExamStatGroupSubject(), "", func() {
							labels := make([]string, 0)
							codes := make([]string, 0)
							chosen := ""
							for _, subject := range a.subjects {
								if !subject.Enabled || subject.Key == "japanese" {
									continue
								}
								if subject.Key == a.statGroupSubject {
									chosen = a.subjectName(subject.Key, subject.Name)
								}
								labels = append(labels, a.subjectName(subject.Key, subject.Name))
								codes = append(codes, subject.Key)
							}
							next := chosen
							selectField(c, "exam-stat-group-subject", &next, labels, locales.ExamStatGroupSubject())
							if next != chosen {
								for index, label := range labels {
									if label == next {
										a.statGroupSubject = codes[index]
										break
									}
								}
							}
						})
						a.dialogField(c, "stat-group-name", locales.ExamStatGroupName(), "", func() {
							textField(c, &a.statGroupName, locales.ExamStatGroupName(), "")
						})
					})
					ui.Column(c).Gap(t.Space(2)).Children(func() {
						a.dialogField(c, "stat-group-lead", locales.ExamStatGroupLead(), "", func() {
							labels := make([]string, 0, len(a.examClasses))
							chosen := ""
							for _, class := range a.examClasses {
								if class.ID == a.statGroupLeadClass {
									chosen = class.Name
								}
								labels = append(labels, class.Name)
							}
							next := chosen
							selectField(c, "exam-stat-group-lead", &next, labels, locales.ExamStatGroupLead())
							if next != chosen {
								for _, class := range a.examClasses {
									if class.Name == next {
										a.statGroupLeadClass = class.ID
										break
									}
								}
							}
						})
						a.dialogField(c, "stat-group-target", locales.ExamStatGroupTarget(), "", func() {
							numberField(c, &a.statGroupTarget, 0, 10000, 1, locales.ExamStatGroupTarget())
						})
					})
				})
			})
			ui.Column(c).FillWidth().Gap(t.Space(1)).Children(func() {
				ui.Text(c, locales.ExamStatGroupMembers()).FontSize(captionSize(t)).
					TextColor(p.muted)
				ui.Column(c).FillWidth().Gap(0).Children(func() {
					for _, group := range a.examTeachingGroups {
						group := group
						if group.Subject != a.statGroupSubject {
							continue
						}
						if a.statGroupMembers == nil {
							a.statGroupMembers = map[int64]bool{}
						}
						checked := a.statGroupMembers[group.ID]
						checkboxField(c, &checked, fmt.Sprintf(locales.LabelQualifier(), group.Name, group.ClassNames))
						a.statGroupMembers[group.ID] = checked
					}
				})
			})
			if a.statGroupError != "" {
				notice(c, p, noticeDanger, a.statGroupError)
			}
		})
	}) {
		a.saveStatGroup()
		return
	}
	if wasOpen && !a.statGroupOpen {
		a.statGroupError = ""
	}
}
