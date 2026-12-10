package main

import (
	"context"
	"fmt"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"weak"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/chart"

	"tally/internal/importer"
	"tally/internal/school"
	"tally/internal/store"
	"tally/locales"
)

type examRuntimeUIState struct {
	guardOpen             bool
	guardPending          func()
	cutoffForm            examCutoffFormState
	cutoffFormInit        bool
	statGroupOnlyMerged   bool
	statGroupSubjFilter   string
	newExamAutoRoster     bool
	newExamAutoRosterInit bool
}

var (
	examUIStatesMu sync.Mutex
	examUIStates   = map[weak.Pointer[app]]*examRuntimeUIState{}
)

func (a *app) examUIState() *examRuntimeUIState {
	wp := weak.Make(a)
	examUIStatesMu.Lock()
	defer examUIStatesMu.Unlock()
	st, ok := examUIStates[wp]
	if !ok {
		st = &examRuntimeUIState{newExamAutoRoster: true, newExamAutoRosterInit: true}
		examUIStates[wp] = st
		runtime.AddCleanup(a, func(key weak.Pointer[app]) {
			examUIStatesMu.Lock()
			delete(examUIStates, key)
			examUIStatesMu.Unlock()
		}, wp)
	}
	return st
}

func (a *app) examsPage(p uiPalette) {
	if a.examPrepOpen {
		a.examPrepPage(p)
		return
	}
	if a.store == nil {
		errorState(p, locales.StoreUnavailable(), locales.StoreUnavailableHint(), func() {
			a.loadError = ""
			a.load()
			a.bump()
		}, func() {
			a.openSettings()
		})
		return
	}
	if a.selectedExamID != 0 {
		a.examDetailPage(p)
		return
	}
	t := p.theme
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Gap(t.Space(3))).Children(func() {
		a.examHubSubnav(p, 0)
		pageHeading(p, locales.NavExams(), locales.ExamsPageSubtitle(), func() {
			labelledButton(locales.ExamNew(), iconPlus, len(a.exams) == 0).OnClick(func() {
				a.openNewExam()
				a.bump()
			})
		})
		if a.examError != "" {
			notice(p, noticeDanger, a.examError)
		}
		if a.examMessage != "" {
			notice(p, noticeSuccess, a.examMessage)
		}
		if len(a.exams) == 0 {
			emptyState(p, iconExams, locales.ExamsEmpty(), locales.ExamsEmptyHint(), func() {
				labelledButton(locales.ExamNew(), iconPlus, len(a.exams) == 0).OnClick(func() {
					a.openNewExam()
					a.bump()
				})
			})
			return
		}
		ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space(2))).Children(func() {
				for _, exam := range a.exams {
					exam := exam
					title := a.examBatchLabel(exam)
					row := linkRow(p, title, func() {
						ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(0)).Children(func() {
							ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(t.Space(2))).Children(func() {
								ui.Text(title).Style(s.FontSize(bodySize(t)), s.FontWeight(600), s.SingleLine(true), s.MinWidth(0), s.Shrink(1)).Tooltip(title)
								badge(p, a.examTypeName(exam.ExamType), toneAccent)
							})
							ui.Textf(locales.ExamListMeta(), a.academicYearLabel(exam.AcademicYearStart),
								a.examTermName(exam.Term), exam.ExamDate).
								Style(s.FontSize(captionSize(t)), s.TextColor(p.muted), s.FontFeatures("tnum"), s.SingleLine(true), s.MinWidth(0))
						})
						ui.Column().Style(s.NoShrink(true), s.Gap(0), s.Align(s.End)).Children(func() {
							ui.Text(pluralCount(len(exam.Cohorts), locales.ExamCohortCountOne(), locales.ExamCohortCount())).
								Style(s.FontSize(bodySize(t)), s.FontFeatures("tnum"), s.SingleLine(true))
							statusBadge(p, exam.Status, a.examStatusName(exam.Status))
						})
					}).Key("exam-" + strconv.FormatInt(exam.ID, 10))
					row.OnClick(func() {
						a.selectExam(exam.ID)
						a.bump()
					})
				}
			})
		})
	})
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

func (a *app) examDetailPage(p uiPalette) {
	t := p.theme
	if a.exam.ID == 0 {
		a.selectedExamID = 0
		a.examsPage(p)
		return
	}
	st := a.examUIState()
	guardExamNav := func(action func()) {
		if action == nil {
			return
		}
		if !a.examTargetsDirty() {
			action()
			return
		}
		st.guardPending = action
		st.guardOpen = true
		a.bump()
	}
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Gap(t.Space(3))).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Align(s.End), s.Gap(t.Space(3))).Children(func() {
			ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(0)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(t.Space(2))).Children(func() {
					ui.Text(a.exam.Name).Style(s.FontSize(titleSize(t)), s.FontWeight(500), s.SingleLine(true), s.MinWidth(0), s.Shrink(1)).Tooltip(a.exam.Name).
						Role(ui.RoleHeading).Level(1)
					badge(p, a.examTypeName(a.exam.ExamType), toneAccent)
					if a.examAssessment.Archived {
						badge(p, locales.ExamArchivedBadge(), toneWarning)
					}
				})
				ui.Textf(locales.ExamDetailMeta(), a.examAcademicYearLabel(),
					a.examTermName(a.exam.Term), a.exam.ExamDate).
					Style(s.FontSize(captionSize(t)), s.TextColor(p.muted), s.FontFeatures("tnum"), s.SingleLine(true))
			})
			ui.Row().Style(s.Wrap(true), s.NoShrink(true), s.Gap(t.Space(2))).Children(func() {
				noScoreOrResult := a.examCohort.ScoreCount == 0 && a.examAssessment.CurrentRunID == 0 && !a.examAssessment.Archived
				if a.examAssessment.ID != 0 && noScoreOrResult {
					labelledButton(locales.ExamImportArchivedAction(), iconImport, false).OnClick(func() {
						guardExamNav(func() {
							a.openDataImport(importer.KindArchivedResults, a.exam.ID, a.examCohort.CohortID)
							a.bump()
						})
					})
				}
				if a.examAssessment.ID != 0 {
					btnLabel := locales.ExamEnterAssessmentBtn()
					if a.examAssessment.Archived {
						btnLabel = locales.ExamArchivedViewResults()
					}
					primaryAssess := a.examReadyForAssessment() && !a.examTargetsDirty()
					labelledButton(btnLabel, iconCalculate, primaryAssess).OnClick(func() {
						guardExamNav(func() {
							a.selectAssessment(a.examAssessment.ID)
							a.navigateTo(pageAssessments)
							a.bump()
						})
					})
				}
				labelledButton(locales.ExamPrepOpen(), iconQuality, false).OnClick(func() {
					guardExamNav(func() {
						a.examPrepOpen = true
						a.bump()
					})
				})
				labelledButton(locales.ExamNew(), iconPlus, false).OnClick(func() {
					a.openNewExam()
					a.bump()
				})
			})
		})
		if len(a.exam.Cohorts) > 1 {
			a.examCohortPillSwitcher(p, guardExamNav)
		}
		if a.examAssessment.Archived {
			notice(p, noticeInfo, locales.ExamArchivedNotice())
		}
		if a.examError != "" {
			notice(p, noticeDanger, a.examError)
		}
		if a.examMessage != "" {
			notice(p, noticeSuccess, a.examMessage)
		}
		a.examSummary(p)
		nextTab := a.examTab
		tabBar(p, "exam-detail-tabs", &nextTab,
			[]string{locales.ExamTabRoster(), locales.ExamTabScores(), locales.ExamTabCutoffs(),
				locales.ExamTabTargets(), locales.ExamTabGroups(), locales.ExamTabQuality()},
			locales.ExamViewLabel(), func() {
				if nextTab != a.examTab {
					targetTab := nextTab
					guardExamNav(func() {
						a.examTab = targetTab
						a.bump()
					})
				}
			})
		switch a.examTab {
		case 1:
			a.examScoresTab(p)
		case 2:
			a.examCutoffsTab(p)
		case 3:
			a.examTargetsTab(p)
		case 4:
			a.examStatGroupsTab(p)
		case 5:
			a.examQualityTab(p)
		default:
			a.examRosterTab(p)
		}
	})
	unsavedGuardModal(p, "exam-targets-guard", &st.guardOpen, "", "", func(act unsavedGuardAction) {
		switch act {
		case unsavedGuardStay:
			st.guardPending = nil
			a.bump()
		case unsavedGuardDiscard:
			a.resetExamTargetDrafts()
			pending := st.guardPending
			st.guardPending = nil
			if pending != nil {
				pending()
			}
			a.bump()
		case unsavedGuardSave:
			a.saveExamTargets()
			if a.examError == "" {
				pending := st.guardPending
				st.guardPending = nil
				if pending != nil {
					pending()
				}
			} else {
				st.guardPending = nil
			}
			a.bump()
		default:
			st.guardPending = nil
			a.bump()
		}
	})
}

func (a *app) examCohortPillLabel(cohort store.ExamCohort) string {
	return fmt.Sprintf(locales.SidebarCohortLabel(), a.stageName(cohort.GradeLevelAtExam), cohort.EnrollmentYear)
}

// examCohortPillSwitcher 在多届联考详情顶部提供紧凑可切换的年级分段控制器，
// 切换前经过 guardExamNav 未保存保护。
func (a *app) examCohortPillSwitcher(p uiPalette, guardExamNav func(func())) {
	t := p.theme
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
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(t.Space(2))).Children(func() {
		segmentedField(&next, labels, locales.ExamCohortSelect(), func() {
			if next != chosen && next >= 0 && next < len(cohorts) {
				nextCohortID := cohorts[next].CohortID
				guardExamNav(func() {
					a.examCohortID = nextCohortID
					a.reloadExamData(context.Background())
					a.bump()
				})
			}
		}).Key("exam-cohort-pills")
	})
}

func (a *app) examSummary(p uiPalette) {
	t := p.theme
	blocking, warnings := examIssueCounts(a.examQuality)
	ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Align(s.Center), s.Gap(t.Space(5))).Children(func() {
		metricInline(p, uint64(a.examCohort.RosterCount), locales.ExamTabRoster())
		metricInline(p, uint64(a.examCohort.ScoreCount), locales.ExamTabScores())
		metricInline(p, uint64(len(a.examSubjectCutoffs)+len(a.examTierCutoffs)), locales.ExamTabCutoffs())
		metricInline(p, uint64(a.examCohort.ClassTargetCount), locales.ExamTabTargets())
		metricInline(p, uint64(len(a.examStatGroups)), locales.ExamTabGroups())
		if blocking > 0 {
			badge(p, fmt.Sprintf("%s %s", formatInt(blocking), locales.ExamQualityBlocking()), toneDanger)
		}
		if warnings > 0 {
			badge(p, fmt.Sprintf("%s %s", formatInt(warnings), locales.ExamQualityWarnings()), toneWarning)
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

func (a *app) examRosterTab(p uiPalette) {
	t := p.theme
	queryRev := ui.NewSignal[uint64](0)
	ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinHeight(0), s.Gap(t.Space(2))).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.MinHeight(controlHeight(t)), s.Align(s.Center), s.Wrap(true), s.Gap(t.Space(2))).Children(func() {
			ui.Column().Style(s.MinWidth(240), s.MaxWidth(360), s.Grow(1)).Children(func() {
				searchField(&a.examRosterQuery, locales.ExamSearchRoster(), locales.ExamSearchRoster(), func() {
					a.examRosterPage = 0
					a.reloadExamData(context.Background())
					queryRev.Update(func(n uint64) uint64 { return n + 1 })
				})
			})
			if a.examDefaultTrack == "" {
				for _, track := range a.tracks {
					if track.Enabled {
						a.examDefaultTrack = track.Key
						break
					}
				}
			}
			ui.Spacer()
			genBtn := labelledButton(locales.ExamGenerateRoster(), iconStudents, false)
			genBtn.Disabled(a.examAssessment.Archived)
			genBtn.OnClick(func() {
				a.generateExamRoster()
				a.bump()
			})
			impBtn := labelledButton(locales.ExamImportRoster(), iconImports, !a.examAssessment.Archived && !a.examReadyForAssessment())
			impBtn.Disabled(a.examAssessment.Archived)
			impBtn.OnClick(func() {
				a.openDataImport(importer.KindRoster, a.exam.ID, a.examCohort.CohortID)
				a.bump()
			})
		})
		ui.Dynamic(func() {
			queryRev.Get()
			if len(a.examRoster) == 0 {
				if strings.TrimSpace(a.examRosterQuery) != "" {
					emptyState(p, iconStudents, locales.FilterEmptyTitle(), locales.FilterEmptyHint(), func() {
						plainButton(locales.ClearFilters()).OnClick(func() {
							a.examRosterQuery = ""
							a.examRosterPage = 0
							a.reloadExamData(context.Background())
							a.bump()
						})
					})
					return
				}
				emptyState(p, iconStudents, locales.ExamRosterEmpty(), locales.ExamRosterEmptyHint(), func() {
					btn := labelledButton(locales.ExamGenerateRoster(), iconStudents, !a.examAssessment.Archived)
					btn.Disabled(a.examAssessment.Archived)
					btn.OnClick(func() {
						a.generateExamRoster()
						a.bump()
					})
				})
				return
			}
			ui.Text(pluralCount(a.examRosterTotal, locales.DataRecordCountOne(), locales.DataRecordCount())).
				Style(s.FontSize(captionSize(t)), s.TextColor(p.muted), s.FontFeatures("tnum"))
			hasStudentNo := false
			for _, entry := range a.examRoster {
				if strings.TrimSpace(entry.StudentNo) != "" {
					hasStudentNo = true
					break
				}
			}
			columns := make([]ui.TableColumn, 0, 6)
			if hasStudentNo {
				columns = append(columns, ui.TableColumn{Title: locales.ColumnStudentNo(), Width: tableColWidth(t.Space(24), locales.ColumnStudentNo(), "20260001", 0)})
			}
			columns = append(columns,
				ui.TableColumn{Title: locales.ColumnName(), Width: tableColWidth(t.Space(28), locales.ColumnName(), "欧阳长风", 0)},
				ui.TableColumn{Title: locales.ColumnClass(), Width: tableColWidth(t.Space(24), locales.ColumnClass(), "高一10班", 0)},
				ui.TableColumn{Title: locales.ImportFieldExamNo(), Width: tableColWidth(t.Space(28), locales.ImportFieldExamNo(), "202601001", 0)},
				ui.TableColumn{Title: locales.ColumnTrack(), Width: tableColWidth(t.Space(24), locales.ColumnTrack(), "物理类", 0)},
				ui.TableColumn{Title: locales.ColumnStatus(), Width: 0},
			)
			roster := a.examRoster
			ui.Table(roster, func(entry store.ExamRosterEntry) int64 { return entry.StudentID }, columns, func(entry store.ExamRosterEntry, col int) {
				logicalCol := col
				if !hasStudentNo {
					logicalCol = col + 1
				}
				switch logicalCol {
				case 0:
					cellText(p, entry.StudentNo).Style(s.FontFeatures("tnum"))
				case 1:
					cellText(p, entry.Name)
				case 2:
					cellText(p, entry.ClassName)
				case 3:
					mutedCellText(p, entry.ExamNo).Style(s.FontFeatures("tnum"))
				case 4:
					cellText(p, a.trackName(entry.Track, entry.Track))
				case 5:
					mutedCellText(p, a.statusName(entry.Status))
				}
			}).RowHeight(tableRowHeight(t)).Label(locales.ExamTabRoster()).Style(s.Grow(1), s.Shrink(1), s.MinHeight(0), s.Width(s.Fill), s.Height(s.Fill))
			paginationBar(p, "exam-roster", &a.examRosterPage, &a.examRosterPageSize, a.examRosterTotal, func() {
				a.reloadExamData(context.Background())
				queryRev.Update(func(n uint64) uint64 { return n + 1 })
			})
		})
	})
}

func (a *app) examScoresTab(p uiPalette) {
	t := p.theme
	queryRev := ui.NewSignal[uint64](0)
	ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinHeight(0), s.Gap(t.Space(2))).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.MinHeight(controlHeight(t)), s.Align(s.Center), s.Wrap(true), s.Gap(t.Space(2))).Children(func() {
			ui.Column().Style(s.MinWidth(240), s.MaxWidth(360), s.Grow(1)).Children(func() {
				searchField(&a.examScoreQuery, locales.ExamSearchScores(), locales.ExamSearchScores(), func() {
					a.examScorePage = 0
					a.reloadExamData(context.Background())
					queryRev.Update(func(n uint64) uint64 { return n + 1 })
				})
			})
			subjectLabels, subjectCodes := a.examSubjectLabels()
			chosenSubject := subjectLabels[0]
			for index, code := range subjectCodes {
				if code == a.examScoreSubject {
					chosenSubject = subjectLabels[index]
				}
			}
			nextSubject := chosenSubject
			selectField("exam-data-subject", &nextSubject, subjectLabels, locales.DataFilterSubject(), func() {
				if nextSubject != chosenSubject {
					for index, label := range subjectLabels {
						if label == nextSubject {
							a.examScoreSubject = subjectCodes[index]
							a.examScorePage = 0
							a.reloadExamData(context.Background())
							a.bump()
							break
						}
					}
				}
			}).Style(s.Width(t.Space(32)))
			classLabels, classIDs := a.examClassLabels()
			chosenClass := classLabels[0]
			for index, id := range classIDs {
				if id == a.examScoreClass {
					chosenClass = classLabels[index]
				}
			}
			nextClass := chosenClass
			selectField("exam-data-class", &nextClass, classLabels, locales.DataFilterClass(), func() {
				if nextClass != chosenClass {
					for index, label := range classLabels {
						if label == nextClass {
							a.examScoreClass = classIDs[index]
							a.examScorePage = 0
							a.reloadExamData(context.Background())
							a.bump()
							break
						}
					}
				}
			}).Style(s.Width(t.Space(32)))
			ui.Spacer()
			impBtn := labelledButton(locales.ExamImportScores(), iconImports, !a.examAssessment.Archived && !a.examReadyForAssessment())
			impBtn.Disabled(a.examAssessment.Archived)
			impBtn.OnClick(func() {
				a.openDataImport(importer.KindScores, a.exam.ID, a.examCohort.CohortID)
				a.bump()
			})
		})
		ui.Dynamic(func() {
			queryRev.Get()
			if len(a.examScoreSummaries) > 0 || len(a.examScoreBands) > 0 {
				collapsibleSection(p, "exam-score-stats", &a.examScoresStatsOpen, locales.ExamScoreStatsToggle(), func() {
					ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space(3)), s.Padding(t.Space(2), 0)).Children(func() {
						if len(a.examScoreSummaries) > 0 {
							ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(t.Space(5))).Children(func() {
								for _, summary := range a.examScoreSummaries {
									ui.Column().Style(s.MinWidth(168), s.Gap(0)).Children(func() {
										ui.Row().Style(s.Align(s.Center), s.Gap(t.Space(1))).Children(func() {
											subj := a.subjectName(summary.Subject, summary.Subject)
											ui.Text(subj).Style(s.FontSize(captionSize(t)), s.TextColor(p.muted), s.Grow(1), s.Shrink(1), s.MinWidth(0), s.SingleLine(true)).Tooltip(subj)
											ui.Textf(locales.ExamAverage(), summary.Average).Style(s.FontSize(captionSize(t)), s.TextColor(p.inkSecondary), s.FontFeatures("tnum"), s.NoShrink(true))
										})
										ui.Textf(locales.ExamScoreMeta(), formatInt(summary.Count), formatInt(summary.Missing)).
											Style(s.FontSize(captionSize(t)), s.TextColor(p.muted), s.FontFeatures("tnum"), s.SingleLine(true))
									})
								}
							})
						}
						a.examScoreStatistics(p)
					})
				})
			}
			if len(a.examScores) == 0 {
				if strings.TrimSpace(a.examScoreQuery) != "" || a.examScoreSubject != "" || a.examScoreClass != 0 {
					emptyState(p, iconExams, locales.FilterEmptyTitle(), locales.FilterEmptyHint(), func() {
						plainButton(locales.ClearFilters()).OnClick(func() {
							a.examScoreQuery = ""
							a.examScoreSubject = ""
							a.examScoreClass = 0
							a.examScorePage = 0
							a.reloadExamData(context.Background())
							a.bump()
						})
					})
					return
				}
				emptyState(p, iconExams, locales.ExamScoresEmpty(), locales.ExamScoresEmptyHint(), func() {
					impBtn := labelledButton(locales.ExamImportScores(), iconImports, !a.examAssessment.Archived)
					impBtn.Disabled(a.examAssessment.Archived)
					impBtn.OnClick(func() {
						a.openDataImport(importer.KindScores, a.exam.ID, a.examCohort.CohortID)
						a.bump()
					})
				})
				return
			}
			ui.Text(pluralCount(a.examScoresTotal, locales.DataRecordCountOne(), locales.DataRecordCount())).
				Style(s.FontSize(captionSize(t)), s.TextColor(p.muted), s.FontFeatures("tnum"))
			hasScoreStudentNo := false
			for _, item := range a.examScores {
				if strings.TrimSpace(item.StudentNo) != "" {
					hasScoreStudentNo = true
					break
				}
			}
			columns := make([]ui.TableColumn, 0, 6)
			if hasScoreStudentNo {
				columns = append(columns, ui.TableColumn{Title: locales.ColumnStudentNo(), Width: tableColWidth(t.Space(18), locales.ColumnStudentNo(), "20260001", 0)})
			}
			columns = append(columns,
				ui.TableColumn{Title: locales.ColumnName(), Width: tableColWidth(t.Space(28), locales.ColumnName(), "欧阳长风", 0)},
				ui.TableColumn{Title: locales.ColumnClass(), Width: tableColWidth(t.Space(24), locales.ColumnClass(), "高一10班", 0)},
				ui.TableColumn{Title: locales.BaselineSubject(), Width: tableColWidth(t.Space(20), locales.BaselineSubject(), "思想政治", 0)},
				ui.TableColumn{Title: locales.ExamScore(), Width: tableColWidth(t.Space(18), locales.ExamScore(), "100.0", 0), Align: s.End},
				ui.TableColumn{Title: locales.ExamFlag(), Width: 0},
			)
			scores := a.examScores
			scoreKey := func(item store.ExamScoreRow) string {
				return fmt.Sprintf("%d:%s:%s:%s:%d", item.StudentID, item.StudentNo, item.Name, item.Subject, item.SourceRow)
			}
			ui.Table(scores, scoreKey, columns, func(item store.ExamScoreRow, col int) {
				logicalCol := col
				if !hasScoreStudentNo {
					logicalCol = col + 1
				}
				switch logicalCol {
				case 0:
					cellText(p, item.StudentNo).Style(s.FontFeatures("tnum"))
				case 1:
					cellText(p, item.Name)
				case 2:
					cellText(p, item.ClassName)
				case 3:
					cellText(p, a.subjectName(item.Subject, item.Subject))
				case 4:
					if item.Score == nil {
						ui.Text("-").Style(s.TextColor(p.muted))
					} else {
						ui.Text(formatDecimal(*item.Score, 1)).Style(s.FontFeatures("tnum"))
					}
				case 5:
					if item.Flag == "" {
						ui.Text("-").Style(s.TextColor(p.muted))
					} else {
						badge(p, a.examFlagName(item.Flag), toneWarning)
					}
				}
			}).RowHeight(tableRowHeight(t)).Label(locales.ExamTabScores()).Style(s.Grow(1), s.Shrink(1), s.MinHeight(t.Space(40)), s.Width(s.Fill), s.Height(s.Fill))
			paginationBar(p, "exam-scores", &a.examScorePage, &a.examScorePageSize, a.examScoresTotal, func() {
				a.reloadExamData(context.Background())
				queryRev.Update(func(n uint64) uint64 { return n + 1 })
			})
		})
	})
}

func (a *app) examScoreStatistics(p uiPalette) {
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
	sectionRule(p, func() {
		ui.Textf(locales.ExamScoreDistribution(), a.subjectName(subject, subject)).
			Style(s.FontSize(bodySize(t)), s.FontWeight(600))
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
		chart.Plot(chart.Axes{Left: y.Ticks(4), Bottom: x.Ticks(), Gap: t.Space(2)},
			func(area ui.Element) {
				for index, band := range bands {
					bar := chart.Rect(x.Band(index), y.Span(0, float64(band.Count))).
						Style(s.Background(p.ink), s.Radius(t.Space(1)))
					bar.Label(labels[index] + " " + formatInt(band.Count))
					bar.Tooltip(labels[index] + " " + formatInt(band.Count))
				}
			}).Label(locales.ExamScoreDistribution()).Style(s.Height(t.Space(48)), s.FontFeatures("tnum"))
		if len(averages) > 0 {
			rule()
			ui.Text(locales.ExamClassComparison()).Style(s.FontSize(bodySize(t)), s.FontWeight(600))
			ui.Row().Style(s.Wrap(true), s.Gap(t.Space(4))).Children(func() {
				for _, average := range averages {
					ui.Textf(locales.ExamClassAverageLine(), average.ClassName,
						formatDecimal(average.Average, 1), formatInt(average.Count)).
						Style(s.FontSize(captionSize(t)), s.TextColor(p.inkSecondary), s.FontFeatures("tnum"))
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

func (a *app) examCutoffsTab(p uiPalette) {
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
	st := a.examUIState()
	form := &st.cutoffForm
	if !st.cutoffFormInit {
		st.cutoffFormInit = true
		form.Open = len(a.examSubjectCutoffs)+len(a.examTierCutoffs) == 0
	}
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
	ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinHeight(0), s.Gap(t.Space(2))).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.MinHeight(controlHeight(t)), s.Wrap(true), s.Align(s.Center), s.Gap(t.Space(2))).Children(func() {
			ui.Text(locales.ExamKindCutoffsPurpose()).Style(s.FontSize(captionSize(t)), s.TextColor(p.muted), s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Pretty(true))
			impBtn := labelledButton(locales.ExamImportCutoffs(), iconImports, !a.examAssessment.Archived && !a.examReadyForAssessment())
			impBtn.Disabled(a.examAssessment.Archived)
			impBtn.OnClick(func() {
				a.openDataImport(importer.KindCutoffs, a.exam.ID, a.examCohort.CohortID)
				a.bump()
			})
		})
		ui.ScrollView().Style(s.Grow(1), s.Shrink(1), s.MinHeight(0)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space(4))).Children(func() {
				if len(trackKeys) > 0 && !a.examAssessment.Archived {
					collapsibleSection(p, "exam-cutoff-manual-section", &form.Open, locales.ExamCutoffManualTitle(), func() {
						ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space(3))).Children(func() {
							chosenTrack := trackLabels[0]
							for idx, key := range trackKeys {
								if key == form.Track {
									chosenTrack = trackLabels[idx]
									break
								}
							}
							nextTrack := chosenTrack
							selectField("exam-cutoff-manual-track", &nextTrack, trackLabels, locales.ColumnTrack(), func() {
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
											a.bump()
											break
										}
									}
								}
							}).Style(s.Width(t.Space(40)))
							ui.Text(locales.ExamCutoffSubjectLineTitle()).Style(s.FontSize(captionSize(t)), s.FontWeight(600), s.TextColor(p.muted))
							ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(t.Space(3))).Children(func() {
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
									ui.Column().Style(s.Width(t.Space(32)), s.Gap(t.Space(1))).Children(func() {
										lbl := a.subjectName(sub.Key, sub.Name)
										ui.Text(lbl).Style(s.FontSize(captionSize(t)), s.TextColor(p.muted), s.SingleLine(true))
										numberField(&val, 0, maxMark, 0.5, lbl, func() {
											form.Subjects[sub.Key] = val
										})
									})
								}
							})
							if len(a.examTierKeys) > 0 {
								ui.Text(locales.ExamCutoffTotalLineTitle()).Style(s.FontSize(captionSize(t)), s.FontWeight(600), s.TextColor(p.muted))
								ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(t.Space(3))).Children(func() {
									for _, tier := range a.examTierKeys {
										tier := tier
										val := form.Tiers[tier]
										ui.Column().Style(s.Width(t.Space(32)), s.Gap(t.Space(1))).Children(func() {
											lbl := a.tierName(tier)
											ui.Text(lbl).Style(s.FontSize(captionSize(t)), s.TextColor(p.muted), s.SingleLine(true))
											numberField(&val, 0, 1000, 0.5, lbl, func() {
												form.Tiers[tier] = val
											})
										})
									}
								})
							}
							ui.Row().Children(func() {
								labelledButton(locales.ExamCutoffSaveBtn(), iconCheck, false).OnClick(func() {
									a.saveExamCutoffsManual(form.Track, form.Subjects, form.Tiers)
									a.bump()
								})
							})
						})
					})
				}
				sectionHeading(p, locales.ExamSubjectCutoffs(), len(a.examSubjectCutoffs))
				if len(a.examSubjectCutoffs) == 0 {
					smallEmptyState(p, locales.ExamCutoffsEmpty())
				} else {
					rule()
					for _, cutoff := range a.examSubjectCutoffs {
						ui.Row().Style(s.Width(s.Fill), s.Gap(t.Space(2)), s.MinHeight(t.Space(9)), s.Padding(t.Space(2), t.Space(3))).Children(func() {
							ui.Text(a.subjectName(cutoff.Subject, cutoff.Subject)).Style(s.Width(t.Space(24)), s.SingleLine(true))
							ui.Text(a.trackName(cutoff.Track, cutoff.Track)).Style(s.Grow(1), s.SingleLine(true), s.TextColor(p.muted))
							ui.Text(formatDecimal(cutoff.Cutoff, 1)).Style(s.FontFeatures("tnum"), s.Width(t.Space(14)), s.TextAlign(s.End))
						})
					}
				}
				sectionHeading(p, locales.ExamTierCutoffs(), len(a.examTierCutoffs))
				if len(a.examTierCutoffs) == 0 {
					smallEmptyState(p, locales.ExamCutoffsEmpty())
				} else {
					rule()
					for _, cutoff := range a.examTierCutoffs {
						ui.Row().Style(s.Width(s.Fill), s.Gap(t.Space(2)), s.MinHeight(t.Space(9)), s.Padding(t.Space(2), t.Space(3))).Children(func() {
							ui.Text(a.tierName(cutoff.TierKey)).Style(s.MinWidth(116), s.SingleLine(true))
							ui.Text(a.trackName(cutoff.Track, cutoff.Track)).Style(s.Grow(1), s.SingleLine(true), s.TextColor(p.muted))
							ui.Text(formatDecimal(cutoff.Cutoff, 1)).Style(s.FontFeatures("tnum"), s.Width(t.Space(14)), s.TextAlign(s.End))
						})
					}
				}
				sectionHeading(p, locales.ExamCutoffImpact(), len(a.examCutoffImpacts))
				if len(a.examCutoffImpacts) == 0 {
					smallEmptyState(p, locales.ExamCutoffsEmpty())
				} else {
					rule()
					for _, impact := range a.examCutoffImpacts {
						ui.Row().Style(s.Width(s.Fill), s.Gap(t.Space(2)), s.MinHeight(t.Space(9)), s.Padding(t.Space(2), t.Space(3))).Children(func() {
							ui.Text(a.subjectName(impact.Subject, impact.Subject)).Style(s.Width(t.Space(24)), s.SingleLine(true))
							ui.Text(a.trackName(impact.Track, impact.Track)).Style(s.Grow(1), s.SingleLine(true), s.TextColor(p.muted))
							ui.Text(formatDecimal(impact.Cutoff, 1)).Style(s.FontFeatures("tnum"), s.Width(t.Space(14)), s.TextAlign(s.End))
							ui.Textf(locales.ExamCutoffImpactRate(), formatInt(impact.Reached),
								formatInt(impact.Rostered), formatPercent(impact.ReachedRatio)).
								Style(s.FontFeatures("tnum"), s.TextColor(p.inkSecondary), s.MinWidth(188), s.TextAlign(s.End))
						})
					}
				}
			})
		})
	})
}

func (a *app) examTargetsTab(p uiPalette) {
	a.ensureSignals()
	t := p.theme
	ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinHeight(0), s.Gap(t.Space(2))).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.MinHeight(controlHeight(t)), s.Wrap(true), s.Align(s.Center), s.Gap(t.Space(2))).Children(func() {
			ui.Text(locales.ExamTargetsHint()).Style(s.FontSize(captionSize(t)), s.TextColor(p.muted), s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Pretty(true))
			ui.Show(func() bool {
				a.dirtyRev.Get()
				return a.examTargetsDirty()
			}, func() {
				badge(p, locales.UnsavedGuardTitle(), toneWarning)
			})
			copyBtn := labelledButton(locales.WorkbenchCopyPrevTargets(), iconCopy, false)
			copyBtn.Disabled(a.examAssessment.Archived)
			copyBtn.OnClick(func() {
				a.copyPreviousExamTargets()
				a.bump()
			})
			impBtn := labelledButton(locales.ExamImportTargets(), iconImports, false)
			impBtn.Disabled(a.examAssessment.Archived)
			impBtn.OnClick(func() {
				a.openDataImport(importer.KindTargets, a.exam.ID, a.examCohort.CohortID)
				a.bump()
			})
			ui.Dynamic(func() {
				a.dirtyRev.Get()
				saveBtn := labelledButton(locales.ExamSaveTargets(), iconCheck, !a.examAssessment.Archived && (a.examTargetsDirty() || !a.examReadyForAssessment()))
				saveBtn.Disabled(a.examAssessment.Archived)
				saveBtn.OnClick(func() {
					a.saveExamTargets()
					a.bump()
				})
			})
		})
		if len(a.examClasses) == 0 || len(a.examTierKeys) == 0 {
			emptyState(p, iconBaseline, locales.ExamTargetsEmpty(), locales.ExamTargetsEmptyHint(), func() {
				if len(a.examClasses) == 0 {
					labelledButton(locales.NavCohorts(), iconCohort, true).OnClick(func() {
						a.openBaseDataTabForPage(pageCohorts)
						a.bump()
					})
				} else {
					impBtn := labelledButton(locales.ExamImportTargets(), iconImports, !a.examAssessment.Archived)
					impBtn.Disabled(a.examAssessment.Archived)
					impBtn.OnClick(func() {
						a.openDataImport(importer.KindTargets, a.exam.ID, a.examCohort.CohortID)
						a.bump()
					})
				}
			})
			return
		}
		columns := []ui.TableColumn{{
			Title: locales.ColumnClass(),
			Width: tableColWidth(t.Space(22), locales.ColumnClass(), "高三(12)班", 0),
			Fixed: true,
		}}
		for _, tier := range a.examTierKeys {
			title := a.tierName(tier)
			columns = append(columns, ui.TableColumn{
				Title:    title,
				Width:    0,
				MinWidth: tableColWidth(t.Space(22), title, "999.0", t.Space(4)),
				Align:    s.End,
			})
		}
		classes := a.examClasses
		ui.Table(classes, func(class store.SchoolClass) int64 { return class.ID }, columns, func(class store.SchoolClass, col int) {
			if col == 0 {
				cellText(p, class.Name)
				return
			}
			tier := a.examTierKeys[col-1]
			value := a.examTargetDrafts[examTargetKey(class.ID, tier)]
			if value == nil {
				empty := 0.0
				value = &empty
			}
			compactTargetNumberInput(p, value, 0, 10000, class.Name+" "+a.tierName(tier), a.examAssessment.Archived, a.bumpDirty)
		}).RowHeight(tableRowHeight(t)).Label(locales.ExamTabTargets()).Style(s.Grow(1), s.Shrink(1), s.MinHeight(0), s.Width(s.Fill), s.Height(s.Fill))
	})
}

func formatCompactTargetNumber(v float64) string {
	return strconv.FormatFloat(v, 'f', -1, 64)
}

// compactTargetNumberInput 在目标表格窄单元格内渲染右对齐紧凑数字输入框，避免步进器 +/- 按钮被裁切并与右对齐表头对齐。
func compactTargetNumberInput(p uiPalette, value *float64, lo, hi float64, label string, disabled bool, onChange func()) ui.Element {
	t := p.theme
	textSig := ui.NewSignal(formatCompactTargetNumber(*value))
	inputH := max(float32(26), tableRowHeight(t)-12)
	in := ui.TextInput(textSig).Label(label).Disabled(disabled).Style(
		s.Width(s.Fill),
		s.MinWidth(t.Space(12)),
		s.Height(inputH),
		s.Padding(0, t.Space(2)),
		s.Radius(uiRadiusMD),
		s.FontSize(bodySize(t)),
		s.FontFeatures("tnum"),
		s.TextAlign(s.End),
		s.TextColor(p.ink),
		s.Background(p.panel),
		s.BorderWidth(1),
		s.BorderColor(p.border),
		s.Focused(s.BorderColor(p.focus)),
	)
	apply := func(v float64) {
		if v < lo {
			v = lo
		} else if v > hi {
			v = hi
		}
		if *value != v {
			*value = v
			if onChange != nil {
				onChange()
			}
		}
	}
	in.OnChange(func() {
		raw := strings.TrimSpace(textSig.Peek())
		if raw == "" {
			apply(lo)
			return
		}
		if v, err := strconv.ParseFloat(raw, 64); err == nil && v >= lo && v <= hi {
			apply(v)
		}
	})
	in.OnFocus(func(focused bool) {
		if !focused {
			textSig.Set(formatCompactTargetNumber(*value))
		}
	})
	in.OnKey(func(k ui.KeyEvent) bool {
		if disabled || k.Mods != 0 {
			return false
		}
		switch k.Key {
		case ui.KeyUp:
			apply(*value + 1)
			textSig.Set(formatCompactTargetNumber(*value))
			return true
		case ui.KeyDown:
			apply(*value - 1)
			textSig.Set(formatCompactTargetNumber(*value))
			return true
		default:
			return false
		}
	})
	return in
}

func (a *app) examStatGroupsTab(p uiPalette) {
	t := p.theme
	st := a.examUIState()
	ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinHeight(0), s.Gap(t.Space(2))).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.MinHeight(controlHeight(t)), s.Wrap(true), s.Align(s.Center), s.Gap(t.Space(2))).Children(func() {
			if len(a.examStatGroups) > 0 {
				subjLabels, subjCodes := a.examSubjectLabels()
				chosenSubj := subjLabels[0]
				for idx, code := range subjCodes {
					if code == st.statGroupSubjFilter {
						chosenSubj = subjLabels[idx]
						break
					}
				}
				nextSubj := chosenSubj
				selectField("exam-groups-subject", &nextSubj, subjLabels, locales.DataFilterSubject(), func() {
					if nextSubj != chosenSubj {
						for idx, lbl := range subjLabels {
							if lbl == nextSubj {
								st.statGroupSubjFilter = subjCodes[idx]
								a.bump()
								break
							}
						}
					}
				}).Style(s.Width(t.Space(32)))
				checkboxField(&st.statGroupOnlyMerged, locales.ExamStatGroupsOnlyMerged(), a.bump)
			} else {
				metricInline(p, 0, locales.ExamTabGroups())
			}
			ui.Spacer()
			newBtn := labelledButton(locales.ExamNewStatGroup(), iconPlus, !a.examAssessment.Archived && !a.examReadyForAssessment())
			newBtn.Disabled(a.examAssessment.Archived)
			newBtn.OnClick(func() {
				a.openStatGroupEditor(nil)
				a.bump()
			})
		})
		if len(a.examStatGroups) == 0 {
			emptyState(p, iconGroups, locales.ExamGroupsEmpty(), locales.ExamGroupsEmptyHint(), func() {
				newBtn := labelledButton(locales.ExamNewStatGroup(), iconPlus, !a.examAssessment.Archived)
				newBtn.Disabled(a.examAssessment.Archived)
				newBtn.OnClick(func() {
					a.openStatGroupEditor(nil)
					a.bump()
				})
			})
			return
		}
		visible := make([]store.ExamStatGroup, 0, len(a.examStatGroups))
		for _, g := range a.examStatGroups {
			if st.statGroupOnlyMerged && len(g.Members) <= 1 {
				continue
			}
			if st.statGroupSubjFilter != "" && g.Subject != st.statGroupSubjFilter {
				continue
			}
			visible = append(visible, g)
		}
		if len(visible) == 0 {
			emptyState(p, iconGroups, locales.FilterEmptyTitle(), locales.FilterEmptyHint(), func() {
				plainButton(locales.ClearFilters()).OnClick(func() {
					st.statGroupOnlyMerged = false
					st.statGroupSubjFilter = ""
					a.bump()
				})
			})
			return
		}
		ui.ScrollView().Style(s.Grow(1), s.Shrink(1), s.MinHeight(0)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(0)).Children(func() {
				for _, group := range visible {
					group := group
					rule()
					ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(t.Space(3)), s.Padding(t.Space(2.5), 0)).Children(func() {
						ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(t.Space(0.5))).Children(func() {
							ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Align(s.Center), s.Gap(t.Space(2))).Children(func() {
								ui.Text(group.Name).Style(s.FontSize(bodySize(t)), s.FontWeight(600), s.SingleLine(true))
								badge(p, a.subjectName(group.Subject, group.Subject), toneNeutral)
								ui.Textf(locales.ExamStatGroupMeta(), group.LeadClassName,
									statGroupTargetText(group)).Style(s.FontSize(captionSize(t)), s.TextColor(p.muted), s.FontFeatures("tnum"))
								if group.Target == nil || *group.Target == 0 {
									badge(p, locales.ExamTargetMissing(), toneWarning)
								}
							})
							if len(group.Members) > 1 {
								members := make([]string, 0, len(group.Members))
								for _, member := range group.Members {
									members = append(members, member.Name)
								}
								ui.Text(strings.Join(members, locales.ListSeparator())).
									Style(s.FontSize(captionSize(t)), s.TextColor(p.inkSecondary), s.SingleLine(true))
							}
						})
						ui.Row().Key("stat-group-actions-"+strconv.FormatInt(group.ID, 10)).Style(s.NoShrink(true), s.Gap(t.Space(2))).Children(func() {
							editBtn := plainButton(locales.Edit())
							editBtn.Disabled(a.examAssessment.Archived)
							editBtn.OnClick(func() {
								a.openStatGroupEditor(&group)
								a.bump()
							})
							delBtn := dangerButton(locales.Delete())
							delBtn.Disabled(a.examAssessment.Archived)
							delBtn.OnClick(func() {
								a.statGroupDeleteOpen = true
								a.statGroupDeleteID = group.ID
								a.statGroupDeleteName = group.Name
								a.bump()
							})
						})
					})
				}
			})
		})
	})
}

func (a *app) statGroupDeleteDialog(p uiPalette) {
	title := fmt.Sprintf(locales.ExamStatGroupDeleteTitle(), a.statGroupDeleteName)
	confirmDangerModal(p, "stat-group-delete", &a.statGroupDeleteOpen, title,
		locales.ExamStatGroupDeleteBody(), locales.PlanCancel(), locales.Delete(),
		func() {
			a.deleteStatGroup(a.statGroupDeleteID)
			a.bump()
		}, a.bump)
}

func statGroupTargetText(group store.ExamStatGroup) string {
	if group.Target == nil {
		return "-"
	}
	return formatTargetCount(*group.Target)
}

func (a *app) examQualityTab(p uiPalette) {
	t := p.theme
	blocking, warnings := examIssueCounts(a.examQuality)
	ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinHeight(0), s.Gap(t.Space(2))).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.MinHeight(controlHeight(t)), s.Wrap(true), s.Align(s.Center), s.Gap(t.Space(2))).Children(func() {
			blockingTone := toneDanger
			if blocking == 0 {
				blockingTone = toneNeutral
			}
			warningTone := toneWarning
			if warnings == 0 {
				warningTone = toneNeutral
			}
			badge(p, fmt.Sprintf(locales.ExamQualityBlockingCount(), blocking), blockingTone)
			badge(p, fmt.Sprintf(locales.ExamQualityWarningCount(), warnings), warningTone)
			ui.Spacer()
			plainButton(locales.ExamRevalidate()).OnClick(func() {
				a.reloadExamData(context.Background())
				if a.examError == "" {
					a.notifyMain(locales.QualityRevalidatedToast())
				}
				a.bump()
			})
		})
		if len(a.examQuality) == 0 {
			emptyState(p, iconQuality, locales.ExamQualityEmpty(), locales.ExamQualityEmptyHint(), nil)
			return
		}
		type indexedExamQualityIssue struct {
			index int
			issue store.ExamQualityIssue
		}
		items := make([]indexedExamQualityIssue, len(a.examQuality))
		for i, issue := range a.examQuality {
			items[i] = indexedExamQualityIssue{index: i, issue: issue}
		}
		panel(p).Style(s.Grow(1), s.Shrink(1), s.MinHeight(0), s.Width(s.Fill), s.Height(s.Fill), s.Padding(t.Space(1))).Children(func() {
			ui.List(items, func(it indexedExamQualityIssue) string {
				return fmt.Sprintf("%d:%s:%s:%s:%d", it.index, it.issue.Code, it.issue.StudentNo, it.issue.Subject, it.issue.Row)
			}, func(it indexedExamQualityIssue, _ ui.ListRow) {
				issue := it.issue
				tone := toneWarning
				if issue.Severity == "blocking" {
					tone = toneDanger
				}
				ui.Column().Style(s.Width(s.Fill), s.Gap(0)).Children(func() {
					if it.index > 0 {
						rule()
					}
					ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(t.Space(3)), s.Padding(t.Space(2.5), t.Space(3))).Children(func() {
						badge(p, a.examSeverityName(issue.Severity), tone)
						ui.Text(a.examQualityText(issue)).Style(s.FontSize(bodySize(t)), s.LineHeight(1.45), s.TextColor(p.ink), s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Pretty(true))
					})
				})
			}).Label(locales.ExamTabQuality()).Style(s.Grow(1), s.Shrink(1), s.MinHeight(0), s.Width(s.Fill), s.Height(s.Fill))
		})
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

func (a *app) examPrepPage(p uiPalette) {
	t := p.theme
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Gap(t.Space(3))).Children(func() {
		ui.Row().Style(s.Align(s.End), s.Gap(t.Space(3))).Children(func() {
			ui.Column().Style(s.Grow(1), s.Gap(0)).Children(func() {
				ui.Text(locales.ExamPrepTitle()).Style(s.FontSize(titleSize(t)), s.FontWeight(500)).
					Role(ui.RoleHeading).Level(1)
				ui.Text(locales.ExamPrepSubtitle()).Style(s.FontSize(bodySize(t)), s.TextColor(p.muted))
			})
			if a.examAssessment.ID != 0 {
				labelledButton(locales.ExamEnterAssessmentBtn(), iconCalculate, true).OnClick(func() {
					a.examPrepOpen = false
					a.selectAssessment(a.examAssessment.ID)
					a.navigateTo(pageAssessments)
					a.bump()
				})
			}
		})
		if a.selectedExamID == 0 {
			emptyState(p, iconExams, locales.ExamPrepNoExam(), locales.ExamPrepNoExamHint(), func() {
				labelledButton(locales.ExamNew(), iconPlus, len(a.exams) == 0).OnClick(func() {
					a.openNewExam()
					a.bump()
				})
			})
			return
		}
		ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(0)).Children(func() {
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
					rule()
					ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(t.Space(3)), s.Padding(t.Space(3), 0)).Children(func() {
						ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(t.Space(0.5))).Children(func() {
							ui.Text(step.Title).Style(s.FontSize(bodySize(t)), s.FontWeight(600))
							ui.Text(step.Body).Style(s.FontSize(captionSize(t)), s.TextColor(p.muted), s.Pretty(true))
						})
						if step.Count > 0 {
							ui.Textf(locales.DataRecordCount(), formatInt(step.Count)).Style(s.FontSize(captionSize(t)), s.TextColor(p.muted), s.FontFeatures("tnum"))
							plainButton(locales.View()).OnClick(func() {
								a.examTab = examKindTab(step.Kind)
								a.examPrepOpen = false
								a.bump()
							})
							return
						}
						labelledButton(locales.PrepImport(), iconImports, false).OnClick(func() {
							a.openDataImport(step.Kind, a.exam.ID, a.examCohort.CohortID)
							a.bump()
						})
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

func (a *app) newExamModal(p uiPalette) {
	t := p.theme
	st := a.examUIState()
	if !st.newExamAutoRosterInit {
		st.newExamAutoRoster = true
		st.newExamAutoRosterInit = true
	}
	modal(&a.newExamOpen, modalProps{
		Key:        "new-exam",
		Title:      locales.ExamNewTitle(),
		Width:      680,
		OkText:     locales.ExamCreate(),
		CancelText: locales.PlanCancel(),
		OnOk: func() {
			a.createExam(st.newExamAutoRoster)
			if !a.newExamOpen {
				st.newExamAutoRoster = true
			}
			a.bump()
		},
		OnClose: func() {
			st.newExamAutoRoster = true
			a.examError = ""
			a.bump()
		},
	}, func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space(4)), s.Padding(0, 0, t.Space(3), 0)).Children(func() {
			ui.Text(locales.ExamNewSubtitle()).Style(s.FontSize(bodySize(t)), s.TextColor(p.muted), s.Pretty(true))
			a.dialogForm(func() {
				ui.Box().Style(s.Width(s.Fill), s.Columns(s.Tracks(s.Fr(1), s.Fr(1))), s.Gap(t.Space(4))).Children(func() {
					ui.Column().Style(s.Gap(t.Space(2))).Children(func() {
						a.dialogField("exam-year", locales.SettingsAcademicYear(), "", func() {
							yearVal := int(a.newExamYear)
							intField(&yearVal, school.MinAcademicYear, school.MaxAcademicYear, locales.SettingsAcademicYear(), func() {
								a.newExamYear = float64(yearVal)
							})
						})
						a.dialogField("exam-term", locales.ExamTerm(), "", func() {
							labels := []string{locales.ExamTermFirst(), locales.ExamTermSecond()}
							chosen := 0
							if a.newExamTerm >= 0 && a.newExamTerm < len(labels) {
								chosen = a.newExamTerm
							}
							next := labels[chosen]
							selectField("new-exam-term", &next, labels, locales.ExamTerm(), func() {
								if next != labels[chosen] {
									for index, label := range labels {
										if label == next {
											a.newExamTerm = index
											break
										}
									}
								}
							})
						})
						a.dialogField("exam-type", locales.ExamType(), "", func() {
							labels := []string{
								locales.ExamTypeMidterm(), locales.ExamTypeFinal(), locales.ExamTypeGaokao(),
							}
							chosen := 0
							if a.newExamType >= 0 && a.newExamType < len(labels) {
								chosen = a.newExamType
							}
							next := labels[chosen]
							selectField("new-exam-type", &next, labels, locales.ExamType(), func() {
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
					})
					ui.Column().Style(s.Gap(t.Space(2))).Children(func() {
						a.dialogField("exam-name", locales.ExamName(), "", func() {
							textField(&a.newExamName, locales.ExamName(), "")
						})
						a.dialogField("exam-date", locales.ExamDate(), "", func() {
							dateField(&a.newExamDate, locales.ExamDate())
						})
					})
				})
			})
			ui.Column().Style(s.Gap(t.Space(1))).Children(func() {
				ui.Text(locales.ExamCohorts()).Style(s.FontSize(captionSize(t)), s.TextColor(p.muted))
				for _, cohort := range a.cohorts {
					cohort := cohort
					if a.newExamCohorts == nil {
						a.newExamCohorts = map[int64]bool{}
					}
					ui.Column().Key("new-exam-cohort-"+strconv.FormatInt(cohort.ID, 10)).Style(s.Width(s.Fill), s.Gap(t.Space(1))).Children(func() {
						checked := a.newExamCohorts[cohort.ID]
						checkboxField(&checked, fmt.Sprintf(locales.LabelQualifier(),
							a.cohortName(cohort.EnrollmentYear), a.classOfName(cohort.GraduationYear)), func() {
							a.newExamCohorts[cohort.ID] = checked
							a.bump()
						})
						if !checked {
							return
						}
						if a.newExamMarks == nil {
							a.newExamMarks = map[int64]map[string]float64{}
						}
						marks := a.newExamMarks[cohort.ID]
						if marks == nil {
							marks = map[string]float64{}
							a.newExamMarks[cohort.ID] = marks
						}
						ui.Row().Style(s.Wrap(true), s.Gap(t.Space(2)), s.Padding(t.Space(1), 0)).Children(func() {
							for _, subject := range a.subjects {
								if !subject.Enabled {
									continue
								}
								subject := subject
								val := marks[subject.Key]
								if val == 0 {
									val = subject.FullMark
									marks[subject.Key] = val
								}
								ui.Column().Key(fmt.Sprintf("new-exam-mark-%d-%s", cohort.ID, subject.Key)).Style(s.Width(t.Space(36)), s.Gap(0)).Children(func() {
									numberField(&val, 0.1, 10000, 1,
										a.subjectName(subject.Key, subject.Name), func() {
											marks[subject.Key] = val
										})
									ui.Text(a.subjectName(subject.Key, subject.Name)).
										Style(s.FontSize(captionSize(t)), s.TextColor(p.muted), s.SingleLine(true))
								})
							}
						})
					})
				}
			})
			checkboxField(&st.newExamAutoRoster, locales.ExamAutoGenerateRoster())
			if a.examError != "" {
				notice(p, noticeDanger, a.examError)
			}
		})
	})
}

func (a *app) statGroupModal(p uiPalette) {
	t := p.theme
	modal(&a.statGroupOpen, modalProps{
		Key:        "stat-group",
		Title:      locales.ExamStatGroupTitle(),
		OkText:     locales.Save(),
		CancelText: locales.PlanCancel(),
		OnOk: func() {
			a.saveStatGroup()
			a.bump()
		},
		OnClose: func() {
			a.statGroupError = ""
			a.bump()
		},
	}, func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space(3)), s.Padding(0, 0, t.Space(3), 0)).Children(func() {
			a.dialogForm(func() {
				ui.Box().Style(s.Width(s.Fill), s.Columns(s.Tracks(s.Fr(1), s.Fr(1))), s.Gap(t.Space(4))).Children(func() {
					ui.Column().Style(s.Gap(t.Space(2))).Children(func() {
						a.dialogField("stat-group-subject", locales.ExamStatGroupSubject(), "", func() {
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
							selectField("exam-stat-group-subject", &next, labels, locales.ExamStatGroupSubject(), func() {
								if next != chosen {
									for index, label := range labels {
										if label == next {
											a.statGroupSubject = codes[index]
											a.bump()
											break
										}
									}
								}
							})
						})
						a.dialogField("stat-group-name", locales.ExamStatGroupName(), "", func() {
							textField(&a.statGroupName, locales.ExamStatGroupName(), "")
						})
					})
					ui.Column().Style(s.Gap(t.Space(2))).Children(func() {
						a.dialogField("stat-group-lead", locales.ExamStatGroupLead(), "", func() {
							labels := make([]string, 0, len(a.examClasses))
							chosen := ""
							for _, class := range a.examClasses {
								if class.ID == a.statGroupLeadClass {
									chosen = class.Name
								}
								labels = append(labels, class.Name)
							}
							next := chosen
							selectField("exam-stat-group-lead", &next, labels, locales.ExamStatGroupLead(), func() {
								if next != chosen {
									for _, class := range a.examClasses {
										if class.Name == next {
											a.statGroupLeadClass = class.ID
											break
										}
									}
								}
							})
						})
						a.dialogField("stat-group-target", locales.ExamStatGroupTarget(), "", func() {
							numberField(&a.statGroupTarget, 0, 10000, 1, locales.ExamStatGroupTarget())
						})
					})
				})
			})
			ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space(1))).Children(func() {
				ui.Text(locales.ExamStatGroupMembers()).Style(s.FontSize(captionSize(t)), s.TextColor(p.muted))
				ui.Column().Style(s.Width(s.Fill), s.Gap(0)).Children(func() {
					for _, group := range a.examTeachingGroups {
						group := group
						if group.Subject != a.statGroupSubject {
							continue
						}
						if a.statGroupMembers == nil {
							a.statGroupMembers = map[int64]bool{}
						}
						checked := a.statGroupMembers[group.ID]
						checkboxField(&checked, fmt.Sprintf(locales.LabelQualifier(), group.Name, group.ClassNames), func() {
							a.statGroupMembers[group.ID] = checked
						})
					}
				})
			})
			if a.statGroupError != "" {
				notice(p, noticeDanger, a.statGroupError)
			}
		})
	})
}
