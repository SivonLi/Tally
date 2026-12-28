package main

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/chart"

	"tally/internal/importer"
	"tally/internal/store"
	"tally/locales"
)

// examOpsTab 是单场考试的「数据与核算」操作中枢：集中承载所有数据导入、质量核对与原地修正、
// 考核方案选择、分档边界微调、试算/正式计算与版本管理，与只读的「成绩单」「考核结果」彻底分离。
func (a *app) examOpsTab(p uiPalette) {
	t := p.theme
	blocking, warnings := examIssueCounts(a.examQuality)
	hasScores := a.examCohort.ScoreCount > 0 || a.examScoreSheetTotal > 0
	hasCutoffs := len(a.examSubjectCutoffs)+len(a.examTierCutoffs) > 0
	hasTargets := a.examCohort.ClassTargetCount > 0 || len(a.examTargets) > 0

	overview := a.currentExamAssessmentOverview()
	pageScroll(p, "exam-ops-scroll", a.scrollState("exam-ops"), func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space(4)), s.Padding(0, 0, t.Space(4), 0)).Children(func() {
			// 区块 1：数据准备与导入
			panel(p).Style(s.Width(s.Fill), s.Padding(t.Space(4)), s.Gap(t.Space(3))).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Wrap(true), s.Gap(t.Space(2))).Children(func() {
					ui.Text(locales.ExamOpsIntakeTitle()).Style(s.FontSize(sectionSize(t)), s.FontWeight(600), s.TextColor(p.ink), s.Grow(1))
					if !a.examAssessment.Archived && !hasScores && a.examAssessment.CurrentRunID == 0 {
						labelledButton(locales.ExamImportArchivedAction(), iconImports, false).Key("exam-ops-import-archived").OnClick(func() {
							a.openDataImport(importer.KindArchivedResults, a.exam.ID, a.examCohort.CohortID)
							a.bump()
						})
					}
				})

				ui.Column().Style(s.Width(s.Fill), s.Gap(0)).Dividers(s.Rule{Width: 1, Color: p.border}).Children(func() {
					// 1) 实考成绩行
					abnormalCnt := 0
					for _, sm := range a.examScoreSummaries {
						abnormalCnt += sm.Missing
					}
					scoreDesc := locales.ExamOpsScoresEmpty()
					if hasScores {
						stuCount := a.examScoreSheetTotal
						if stuCount == 0 {
							stuCount = a.examCohort.ScoreCount
						}
						scoreDesc = fmt.Sprintf(locales.ExamOpsScoresSummary(), formatInt(stuCount), formatInt(abnormalCnt))
					}
					a.examOpsIntakeRow(p, "ops-intake-scores", hasScores, locales.ExamOpsScoresRowTitle(), scoreDesc, func() {
						if hasScores {
							plainButton(locales.SidebarExamSubScores()).Key("ops-view-scores").OnClick(func() {
								a.examTab = examTabScores
								a.bump()
							})
						}
						impBtn := labelledButton(locales.ExamImportScores(), iconImports, !hasScores && !a.examAssessment.Archived)
						impBtn.Key("ops-import-scores").Disabled(a.examAssessment.Archived)
						impBtn.OnClick(func() {
							a.openDataImport(importer.KindScores, a.exam.ID, a.examCohort.CohortID)
							a.bump()
						})
					})

					// 2) 分数线行
					cutoffDesc := locales.ExamOpsCutoffsEmpty()
					if hasCutoffs {
						cutoffDesc = fmt.Sprintf(locales.ExamOpsCutoffsSummary(),
							formatInt(len(a.examTierCutoffs)), formatInt(len(a.examSubjectCutoffs)))
					}
					a.examOpsIntakeRow(p, "ops-intake-cutoffs", hasCutoffs, locales.ExamOpsCutoffsRowTitle(), cutoffDesc, func() {
						manualBtn := plainButton(locales.ExamCutoffManualBtn())
						manualBtn.Key("ops-manual-cutoffs").Disabled(a.examAssessment.Archived)
						manualBtn.OnClick(func() {
							a.openCutoffModal()
							a.bump()
						})
						impBtn := labelledButton(locales.ExamImportCutoffs(), iconImports, hasScores && !hasCutoffs && !a.examAssessment.Archived)
						impBtn.Key("ops-import-cutoffs").Disabled(a.examAssessment.Archived)
						impBtn.OnClick(func() {
							a.openDataImport(importer.KindCutoffs, a.exam.ID, a.examCohort.CohortID)
							a.bump()
						})
					})

					// 3) 班级目标行
					targetDesc := locales.ExamOpsTargetsEmpty()
					if hasTargets {
						validClassIDs := make(map[int64]bool, len(a.examClasses))
						for _, cls := range a.examClasses {
							validClassIDs[cls.ID] = true
						}
						configuredClasses := map[int64]bool{}
						for _, tg := range a.examTargets {
							if len(validClassIDs) == 0 || validClassIDs[tg.ClassID] {
								configuredClasses[tg.ClassID] = true
							}
						}
						targetDesc = fmt.Sprintf(locales.ExamOpsTargetsSummary(),
							formatInt(len(configuredClasses)), formatInt(len(a.examClasses)))
					}
					a.examOpsIntakeRow(p, "ops-intake-targets", hasTargets, locales.ExamOpsTargetsRowTitle(), targetDesc, func() {
						editBtn := plainButton(locales.SidebarExamSubTargets())
						editBtn.Key("ops-edit-targets").OnClick(func() {
							a.examTab = examTabTargets
							a.bump()
						})
						impBtn := labelledButton(locales.ExamImportTargets(), iconImports, hasScores && hasCutoffs && !hasTargets && !a.examAssessment.Archived)
						impBtn.Key("ops-import-targets").Disabled(a.examAssessment.Archived)
						impBtn.OnClick(func() {
							a.openDataImport(importer.KindTargets, a.exam.ID, a.examCohort.CohortID)
							a.bump()
						})
					})
				})
			})

			// 区块 2：若存在阻断问题则前置「数据质量核对」，否则将「量化核算与版本」紧贴「数据准备」呈现于首屏。
			renderQualityCard := func() {
				panel(p).Style(s.Width(s.Fill), s.Padding(t.Space(4)), s.Gap(t.Space(3))).Children(func() {
					ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Wrap(true), s.Gap(t.Space(2))).Children(func() {
						ui.Text(locales.ExamOpsQualityTitle()).Style(s.FontSize(sectionSize(t)), s.FontWeight(600), s.TextColor(p.ink))
						if blocking > 0 {
							badge(p, fmt.Sprintf("%s %s", formatInt(blocking), locales.ExamQualityBlocking()), toneDanger)
						}
						if warnings > 0 {
							badge(p, fmt.Sprintf("%s %s", formatInt(warnings), locales.ExamQualityWarnings()), toneWarning)
						}
						ui.Spacer()
						plainButton(locales.ExamOpsQualityRecheck()).Key("ops-quality-recheck").OnClick(func() {
							a.reloadExamData(context.Background())
							a.bump()
						})
					})
					if len(a.examQuality) == 0 {
						ui.Row().Style(s.Align(s.Center), s.Gap(t.Space(2))).Children(func() {
							ui.Icon(iconCheck).Style(s.Width(16), s.Height(16), s.TextColor(p.success))
							ui.Text(locales.ExamOpsQualityClean()).Style(s.FontSize(bodySize(t)), s.TextColor(p.muted))
						})
					} else {
						ui.Column().Style(s.Width(s.Fill), s.Gap(0)).Dividers(s.Rule{Width: 1, Color: p.border}).Children(func() {
							shown := min(len(a.examQuality), 30)
							for i := 0; i < shown; i++ {
								issue := a.examQuality[i]
								a.examQualityRow(p, issue)
							}
						})
					}
				})
			}

			renderCalcCard := func() {
				panel(p).Style(s.Width(s.Fill), s.Padding(t.Space(4)), s.Gap(t.Space(3))).Children(func() {
					ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Wrap(true), s.Gap(t.Space(2))).Children(func() {
						ui.Text(locales.ExamOpsCalcTitle()).Style(s.FontSize(sectionSize(t)), s.FontWeight(600), s.TextColor(p.ink))
						ui.Spacer()
						if a.examAssessment.CurrentRunID != 0 {
							plainButton(locales.ExamOpsViewResults()).Key("ops-goto-results").OnClick(func() {
								a.examTab = examTabResults
								a.bump()
							})
						}
					})

					if a.assessmentError != "" {
						notice(p, noticeDanger, a.assessmentError)
						if st := a.boundaryState(); len(st.staleIssues) > 0 && !a.examAssessment.Archived {
							ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
								labelledButton(locales.BoundaryReviewButton(), iconSliders, false).OnClick(func() {
									a.openBoundaryModal()
									a.bump()
								})
							})
						}
					}
					if a.assessmentMessage != "" {
						notice(p, noticeSuccess, a.assessmentMessage)
					}
					if a.assessmentOfficialStale {
						notice(p, noticeWarning, a.staleNoticeText())
					} else if missing := a.assessmentMissingItems(overview); len(missing) > 0 && !a.examAssessment.Archived {
						notice(p, noticeWarning, fmt.Sprintf(locales.AssessmentPrepareRequired(),
							strings.Join(missing, locales.ListSeparator())))
					}

					ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Align(s.Center), s.Gap(t.Space(2))).Children(func() {
						if len(a.published) == 0 {
							inlineNotice(p, noticeWarning, locales.BatchSelectVersion())
						} else {
							selectField("ops-plan-version", &a.calculateVersion, a.versionOptions(), locales.AssessmentPlanVersion(), a.bump).
								Style(s.Width(t.Space(56))).Label(locales.AssessmentPlanVersion())
						}
						boundLabel := locales.BoundaryAdjustButton()
						if cnt := a.boundaryState().overrideCount; cnt > 0 {
							boundLabel = fmt.Sprintf("%s (%s)", boundLabel, fmt.Sprintf(locales.ExamOpsBoundarySummary(), formatInt(cnt)))
						}
						bBtn := labelledButton(boundLabel, iconPlans, false)
						bBtn.Key("ops-adjust-boundary").Disabled(a.assessmentBusy || a.examAssessment.Archived)
						bBtn.OnClick(func() {
							a.openBoundaryModal()
							a.bump()
						})
						ui.Spacer()
						ready := a.assessmentReady(overview) && len(a.published) > 0 && blocking == 0
						trialBtn := labelledButton(locales.AssessmentTrial(), iconCalculate, false)
						trialBtn.Key("ops-run-trial").Disabled(a.assessmentBusy || a.examAssessment.Archived || !ready)
						trialBtn.OnClick(func() {
							a.startAssessmentTrial()
							a.bump()
						})
						calcBtn := labelledButton(locales.AssessmentCalculate(), iconCalculate, !a.examAssessment.Archived && ready)
						calcBtn.Key("ops-run-official").Disabled(a.assessmentBusy || a.examAssessment.Archived || !ready)
						calcBtn.OnClick(func() {
							a.startAssessmentCalculate()
							a.bump()
						})
					})

					delayedBusy(a.assessmentBusy, func() {
						ui.Row().Style(s.Align(s.Center), s.Gap(t.Space(2))).Children(func() {
							ui.Spinner().Label(locales.BatchWorking())
							ui.Text(locales.BatchWorking()).Style(s.FontSize(bodySize(t)), s.TextColor(p.muted))
						})
					})

					rule()
					ui.Text(locales.ExamOpsRunsTitle()).Style(s.FontSize(captionSize(t)), s.FontWeight(600), s.TextColor(p.muted))
					if len(a.assessmentRuns) == 0 {
						smallEmptyState(p, locales.ExamOpsRunsEmpty())
					} else {
						ui.Column().Style(s.Width(s.Fill), s.Gap(0)).Dividers(s.Rule{Width: 1, Color: p.border}).Children(func() {
							for _, run := range a.assessmentRuns {
								run := run
								ui.Row().Key("ops-run-"+strconv.FormatInt(run.ID, 10)).Style(s.Width(s.Fill), s.Align(s.Center), s.Wrap(true), s.Gap(t.Space(2)), s.Padding(t.Space(2), 0)).Children(func() {
									ui.Text(a.runOptionLabel(run)).Style(s.FontSize(bodySize(t)), s.FontWeight(500), s.TextColor(p.ink), s.FontFeatures("tnum"), s.Grow(1), s.Shrink(1), s.MinWidth(0), s.SingleLine(true))
									plainButton(locales.ExamOpsViewResults()).Key("ops-view-run-" + strconv.FormatInt(run.ID, 10)).OnClick(func() {
										a.selectAssessmentRun(run.ID)
										a.examTab = examTabResults
										a.bump()
									})
								})
							}
						})
					}
				})
			}

			if blocking > 0 {
				renderQualityCard()
				renderCalcCard()
			} else {
				renderCalcCard()
				renderQualityCard()
			}
		})
	})
}

func (a *app) examOpsIntakeRow(p uiPalette, key string, done bool, title, summary string, actions func()) {
	t := p.theme
	ui.Row().Key(key).Style(s.Width(s.Fill), s.Align(s.Center), s.Wrap(true), s.Gap(t.Space(3)), s.Padding(t.Space(3), 0)).Children(func() {
		if done {
			ui.Icon(iconCheck).Style(s.Width(16), s.Height(16), s.TextColor(p.success), s.NoShrink(true))
		} else {
			ui.Icon(iconAlert).Style(s.Width(16), s.Height(16), s.TextColor(p.warning), s.NoShrink(true))
		}
		ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(180), s.Gap(0)).Children(func() {
			ui.Text(title).Style(s.FontSize(bodySize(t)), s.FontWeight(600), s.TextColor(p.ink))
			ui.Text(summary).Style(s.FontSize(captionSize(t)), s.TextColor(p.muted), s.FontFeatures("tnum"))
		})
		ui.Row().Style(s.Align(s.Center), s.Gap(t.Space(2)), s.NoShrink(true)).Children(func() {
			if actions != nil {
				actions()
			}
		})
	})
}

func (a *app) examQualityRow(p uiPalette, issue store.ExamQualityIssue) {
	t := p.theme
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Wrap(true), s.Gap(t.Space(2)), s.Padding(t.Space(2), 0)).Children(func() {
		if issue.Severity == "blocking" {
			badge(p, locales.ExamQualityBlocking(), toneDanger)
		} else {
			badge(p, locales.ExamQualityWarnings(), toneWarning)
		}
		ui.Text(a.examQualityText(issue)).Style(s.FontSize(bodySize(t)), s.TextColor(p.ink), s.Grow(1), s.Shrink(1), s.MinWidth(0))
		if issue.Code == "missing_cutoff" && !a.examAssessment.Archived {
			plainButton(locales.ExamCutoffManualBtn()).OnClick(func() {
				a.openCutoffModal()
				a.bump()
			})
		} else if (issue.Code == "missing_track" || issue.Code == "score_out_of_range") && !a.examAssessment.Archived {
			plainButton(locales.ExamListActionFix()).OnClick(func() {
				a.openQualityFix(qualityExamOverview{
					ExamID:     a.exam.ID,
					ExamLabel:  a.exam.Name,
					CohortID:   a.examCohort.CohortID,
					CohortName: a.examCohort.CohortName,
					GradeLevel: a.examCohort.GradeLevelAtExam,
				}, issue)
				a.bump()
			})
		} else if issue.Code == "zero_class_target" && !a.examAssessment.Archived {
			plainButton(locales.SidebarExamSubTargets()).OnClick(func() {
				a.examTab = examTabTargets
				a.bump()
			})
		}
	})
}

func (a *app) currentExamAssessmentOverview() store.AssessmentOverview {
	if ov := a.selectedAssessmentOverview(); ov != nil && ov.AssessmentID == a.examAssessment.ID {
		return *ov
	}
	return store.AssessmentOverview{
		AssessmentID:     a.examAssessment.ID,
		ExamID:           a.exam.ID,
		ExamName:         a.exam.Name,
		CohortID:         a.examCohort.CohortID,
		CohortName:       a.examCohort.CohortName,
		GradeLevel:       a.examCohort.GradeLevelAtExam,
		Archived:         a.examAssessment.Archived,
		Status:           a.examAssessment.Status,
		ScoreCount:       a.examCohort.ScoreCount,
		SubjectCutoffCnt: len(a.examSubjectCutoffs),
		TierCutoffCnt:    len(a.examTierCutoffs),
		CutoffCount:      len(a.examSubjectCutoffs) + len(a.examTierCutoffs),
		TargetCount:      a.examCohort.ClassTargetCount,
	}
}

// examScoresWideTab 以「一人一行」高密度宽表展示学生总分、级排、类排、班排与各实考科目成绩。
// 纯粹聚焦查阅、筛选、排序与导出，不混入导入与计算操作按钮。
func (a *app) examScoresWideTab(p uiPalette) {
	t := p.theme
	queryRev := ui.NewSignal[uint64](0)
	trackKeys := a.enabledTrackKeys()
	trackLabels := []string{locales.ExamScoreSheetAllTracks()}
	trackCodes := []string{""}
	for _, tk := range trackKeys {
		trackLabels = append(trackLabels, a.trackName(tk, tk))
		trackCodes = append(trackCodes, tk)
	}
	chosenTrackIdx := 0
	for i, code := range trackCodes {
		if code == a.examScoreTrack {
			chosenTrackIdx = i
			break
		}
	}

	ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinHeight(0), s.Gap(t.Space(2))).Children(func() {
		// 统一 5 段式工具栏：[① 选科分段] [② 搜索框] [③ 班级/状态/排序下拉] ── Spacer ── [④ 导出成绩单]
		ui.Row().Style(s.Width(s.Fill), s.MinHeight(controlHeight(t)), s.Align(s.Center), s.Wrap(true), s.Gap(t.Space(2))).Children(func() {
			if len(trackLabels) > 2 {
				nextTrackIdx := chosenTrackIdx
				segmentedField(&nextTrackIdx, trackLabels, locales.ColumnTrack(), func() {
					if nextTrackIdx >= 0 && nextTrackIdx < len(trackCodes) && trackCodes[nextTrackIdx] != a.examScoreTrack {
						a.examScoreTrack = trackCodes[nextTrackIdx]
						a.examScorePage = 0
						a.reloadExamData(context.Background())
						a.bump()
					}
				}).Key("exam-score-track-filter")
			}

			ui.Column().Style(s.MinWidth(164), s.MaxWidth(240), s.Grow(1)).Children(func() {
				searchField(&a.examScoreQuery, locales.ExamSearchScores(), locales.ExamSearchScores(), func() {
					a.examScorePage = 0
					a.reloadExamData(context.Background())
					queryRev.Update(func(n uint64) uint64 { return n + 1 })
				})
			})

			classLabels, classIDs := a.examClassLabels()
			chosenClass := classLabels[0]
			for index, id := range classIDs {
				if id == a.examScoreClass {
					chosenClass = classLabels[index]
					break
				}
			}
			nextClass := chosenClass
			selectField("exam-sheet-class", &nextClass, classLabels, locales.DataFilterClass(), func() {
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

			statusLabels := []string{locales.ExamScoreSheetStatusAll(), locales.ExamScoreSheetStatusAbnormal()}
			chosenStatus := statusLabels[0]
			if a.examScoreStatus == "abnormal" {
				chosenStatus = statusLabels[1]
			}
			nextStatus := chosenStatus
			selectField("exam-sheet-status", &nextStatus, statusLabels, locales.ExamFlag(), func() {
				if nextStatus != chosenStatus {
					if nextStatus == statusLabels[1] {
						a.examScoreStatus = "abnormal"
					} else {
						a.examScoreStatus = ""
					}
					a.examScorePage = 0
					a.reloadExamData(context.Background())
					a.bump()
				}
			}).Style(s.Width(t.Space(32)))

			subjects := a.examScoreSheetSubjects(a.examScoreTrack)
			sortLabels := []string{locales.ExamScoreSheetSortTotal(), locales.ExamScoreSheetSortStudentNo()}
			sortKeys := []string{"total", "student_no"}
			for _, sub := range subjects {
				sortLabels = append(sortLabels, fmt.Sprintf(locales.ExamScoreSheetSortSubject(), a.subjectName(sub.Key, sub.Name)))
				sortKeys = append(sortKeys, sub.Key)
			}
			chosenSort := sortLabels[0]
			for idx, sk := range sortKeys {
				if sk == a.examScoreSortBy {
					chosenSort = sortLabels[idx]
					break
				}
			}
			nextSort := chosenSort
			selectField("exam-sheet-sort", &nextSort, sortLabels, locales.ExamScoreSheetSortTotal(), func() {
				if nextSort != chosenSort {
					for idx, lbl := range sortLabels {
						if lbl == nextSort {
							a.examScoreSortBy = sortKeys[idx]
							a.examScoreSortAsc = sortKeys[idx] == "student_no"
							a.examScorePage = 0
							a.reloadExamData(context.Background())
							a.bump()
							break
						}
					}
				}
			}).Style(s.Width(t.Space(36)))

			ui.Spacer()
			if a.examScoreSheetTotal > 0 {
				labelledButton(locales.ExamScoreSheetExport(), iconExport, false).Key("exam-sheet-export").OnClick(func() {
					a.exportExamScoreSheetDialog()
				})
			}
		})

		ui.Dynamic(func() {
			queryRev.Get()
			if len(a.examScoreSheet) == 0 {
				if strings.TrimSpace(a.examScoreQuery) != "" || a.examScoreTrack != "" || a.examScoreClass != 0 || a.examScoreStatus != "" {
					emptyState(p, iconExams, locales.FilterEmptyTitle(), locales.FilterEmptyHint(), func() {
						plainButton(locales.ClearFilters()).OnClick(func() {
							a.examScoreQuery = ""
							a.examScoreTrack = ""
							a.examScoreClass = 0
							a.examScoreStatus = ""
							a.examScorePage = 0
							a.reloadExamData(context.Background())
							a.bump()
						})
					})
					return
				}
				emptyState(p, iconExams, locales.ExamScoresEmpty(), locales.ExamScoresEmptyHint(), func() {
					if !a.examAssessment.Archived {
						labelledButton(locales.ExamScoreSheetGoImport(), iconArrowRight, true).Key("exam-sheet-go-ops").OnClick(func() {
							a.examTab = examTabOps
							a.bump()
						})
					}
				})
				return
			}

			subjects := a.examScoreSheetSubjects(a.examScoreTrack)
			hasStudentNo := false
			trackSet := map[string]bool{}
			for _, row := range a.examScoreSheet {
				if strings.TrimSpace(row.StudentNo) != "" {
					hasStudentNo = true
				}
				if row.Track != "" {
					trackSet[row.Track] = true
				}
			}
			showTrackCols := len(trackSet) > 1 || a.examScoreTrack != ""

			type sheetColKind struct {
				kind    string // student_no | name | class | track | total | grade_rank | track_rank | class_rank | subject
				subject string
			}
			colDefs := make([]sheetColKind, 0, 8+len(subjects))
			columns := make([]ui.TableColumn, 0, 8+len(subjects))
			if hasStudentNo {
				colDefs = append(colDefs, sheetColKind{kind: "student_no"})
				columns = append(columns, ui.TableColumn{Title: locales.ExamScoreSheetColExamOrStudentNo(), Width: tableColWidth(t.Space(28), locales.ExamScoreSheetColExamOrStudentNo(), "5429080001", 0), Fixed: true, Frozen: true})
			}
			colDefs = append(colDefs, sheetColKind{kind: "name"})
			columns = append(columns, ui.TableColumn{Title: locales.ColumnName(), Width: tableColWidth(t.Space(18), locales.ColumnName(), "欧阳长风", 0), Fixed: true, Frozen: true})
			colDefs = append(colDefs, sheetColKind{kind: "class"})
			columns = append(columns, ui.TableColumn{Title: locales.ColumnClass(), Width: tableColWidth(t.Space(18), locales.ColumnClass(), "高一10班", 0)})
			if showTrackCols {
				colDefs = append(colDefs, sheetColKind{kind: "track"})
				columns = append(columns, ui.TableColumn{Title: locales.ColumnTrack(), Width: tableColWidth(t.Space(20), locales.ColumnTrack(), "物理类", 0)})
			}
			colDefs = append(colDefs, sheetColKind{kind: "total"})
			columns = append(columns, ui.TableColumn{Title: locales.ExamScoreSheetColTotal(), Width: tableColWidth(t.Space(14), locales.ExamScoreSheetColTotal(), "668.5", 0), Align: s.End})
			colDefs = append(colDefs, sheetColKind{kind: "grade_rank"})
			columns = append(columns, ui.TableColumn{Title: locales.ExamScoreSheetColGradeRank(), Width: tableColWidth(t.Space(12), locales.ExamScoreSheetColGradeRank(), "999", 0), Align: s.End})
			if showTrackCols {
				colDefs = append(colDefs, sheetColKind{kind: "track_rank"})
				columns = append(columns, ui.TableColumn{Title: locales.ExamScoreSheetColTrackRank(), Width: tableColWidth(t.Space(12), locales.ExamScoreSheetColTrackRank(), "999", 0), Align: s.End})
			}
			colDefs = append(colDefs, sheetColKind{kind: "class_rank"})
			columns = append(columns, ui.TableColumn{Title: locales.ExamScoreSheetColClassRank(), Width: tableColWidth(t.Space(12), locales.ExamScoreSheetColClassRank(), "99", 0), Align: s.End})
			for _, sub := range subjects {
				lbl := a.subjectName(sub.Key, sub.Name)
				colDefs = append(colDefs, sheetColKind{kind: "subject", subject: sub.Key})
				columns = append(columns, ui.TableColumn{
					Title: lbl,
					Width: tableColWidth(t.Space(14), lbl, "148.5", 0),
					Align: s.End,
				})
			}

			rows := a.examScoreSheet
			tableSurface(p, func() {
				ui.Table(rows, func(r store.ExamScoreSheetRow) int64 { return r.ParticipantID }, columns, func(row store.ExamScoreSheetRow, col int) {
					if col < 0 || col >= len(colDefs) {
						return
					}
					def := colDefs[col]
					switch def.kind {
					case "student_no":
						cellText(p, dashOr(row.StudentNo)).Style(s.FontFeatures("tnum"), s.TextColor(p.muted))
					case "name":
						btn := ui.ButtonBase().Key("sheet-stu-"+strconv.FormatInt(row.StudentID, 10)).Label(row.Name).Style(
							s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Start),
							s.Background(s.Transparent), s.Cursor(s.CursorPointer),
						).FocusRing(false)
						btn.Children(func() {
							ui.Text(row.Name).Style(s.FontSize(bodySize(t)), s.FontWeight(500), s.TextColor(p.accent), s.SingleLine(true))
						})
						btn.OnClick(func() {
							a.openStudentProfile(row.StudentID)
							a.bump()
						})
					case "class":
						cellText(p, dashOr(row.ClassName))
					case "track":
						cellText(p, a.trackName(row.Track, row.Track)).Style(s.TextColor(p.muted))
					case "total":
						if row.TotalScore == nil {
							ui.Text("—").Style(s.TextColor(p.muted), s.Padding(0, t.Space(1), 0, 0))
						} else {
							ui.Text(formatDecimal(*row.TotalScore, 1)).Style(s.FontWeight(600), s.TextColor(p.ink), s.FontFeatures("tnum"), s.Padding(0, t.Space(1), 0, 0))
						}
					case "grade_rank":
						if row.GradeRank > 0 {
							ui.Text(formatInt(row.GradeRank)).Style(s.FontFeatures("tnum"), s.TextColor(p.ink), s.Padding(0, t.Space(1), 0, 0))
						} else {
							ui.Text("—").Style(s.TextColor(p.muted), s.Padding(0, t.Space(1), 0, 0))
						}
					case "track_rank":
						if row.TrackRank > 0 {
							ui.Text(formatInt(row.TrackRank)).Style(s.FontFeatures("tnum"), s.TextColor(p.inkSecondary), s.Padding(0, t.Space(1), 0, 0))
						} else {
							ui.Text("—").Style(s.TextColor(p.muted), s.Padding(0, t.Space(1), 0, 0))
						}
					case "class_rank":
						if row.ClassRank > 0 {
							ui.Text(formatInt(row.ClassRank)).Style(s.FontFeatures("tnum"), s.TextColor(p.muted), s.Padding(0, t.Space(1), 0, 0))
						} else {
							ui.Text("—").Style(s.TextColor(p.muted), s.Padding(0, t.Space(1), 0, 0))
						}
					case "subject":
						fl := row.Flags[def.subject]
						sc := row.Scores[def.subject]
						if fl != "" {
							ui.Row().Style(s.Align(s.Center), s.Justify(s.End), s.Width(s.Fill)).Children(func() {
								badge(p, a.examFlagName(fl), toneWarning)
							})
						} else if sc != nil {
							ui.Text(formatDecimal(*sc, 1)).Style(s.FontFeatures("tnum"), s.TextColor(p.ink), s.Padding(0, t.Space(1), 0, 0))
						} else {
							ui.Text("—").Style(s.TextColor(p.muted), s.Padding(0, t.Space(1), 0, 0))
						}
					}
				}).RowHeight(tableRowHeight(t)).Label(locales.SidebarExamSubScores()).Style(s.Grow(1), s.Shrink(1), s.MinHeight(t.Space(40)), s.Width(s.Fill), s.Height(s.Fill))
			})
			tableFooterBar(p, "exam-scores-footer", func() {
				ui.Text(pluralCount(a.examScoreSheetTotal, locales.DataRecordCountOne(), locales.DataRecordCount())).
					Style(s.FontSize(captionSize(t)), s.TextColor(p.muted), s.FontFeatures("tnum"), s.SingleLine(true))
			}, nil)
		})
	})
}

// examDistributionTab 是单场考试独立的「分数分布」页签：独立滚动展示各科摘要切换卡片、
// 分数段分布柱状图与班级均分对比网格，彻底避免与成绩单表格抢占高度或无法滚动。
func (a *app) examDistributionTab(p uiPalette) {
	t := p.theme
	if len(a.examScoreSummaries) == 0 && len(a.examScoreBands) == 0 {
		emptyState(p, iconAnalysis, locales.ExamDistributionEmpty(), locales.ExamDistributionEmptyHint(), func() {
			if !a.examAssessment.Archived {
				labelledButton(locales.ExamScoreSheetGoImport(), iconArrowRight, true).Key("exam-dist-go-ops").OnClick(func() {
					a.examTab = examTabOps
					a.bump()
				})
			}
		})
		return
	}

	sortedSummaries := append([]store.ExamScoreSummary(nil), a.examScoreSummaries...)
	sort.SliceStable(sortedSummaries, func(i, j int) bool {
		ri, rj := subjectSortRank(sortedSummaries[i].Subject), subjectSortRank(sortedSummaries[j].Subject)
		if ri != rj {
			return ri < rj
		}
		return sortedSummaries[i].Subject < sortedSummaries[j].Subject
	})

	activeSubject := a.examScoreSubject
	validSubject := false
	for _, sm := range sortedSummaries {
		if sm.Subject == activeSubject {
			validSubject = true
			break
		}
	}
	if !validSubject && len(sortedSummaries) > 0 {
		for _, sm := range sortedSummaries {
			if sm.Count == 0 {
				continue
			}
			for _, band := range a.examScoreBands {
				if band.Subject == sm.Subject {
					activeSubject = sm.Subject
					break
				}
			}
			if activeSubject != "" {
				break
			}
		}
		if activeSubject == "" {
			activeSubject = sortedSummaries[0].Subject
		}
	}

	var activeSummary *store.ExamScoreSummary
	for i := range sortedSummaries {
		if sortedSummaries[i].Subject == activeSubject {
			activeSummary = &sortedSummaries[i]
			break
		}
	}

	bands := make([]store.ExamScoreBand, 0, 10)
	for _, band := range a.examScoreBands {
		if band.Subject == activeSubject {
			bands = append(bands, band)
		}
	}
	averages := make([]store.ExamClassAverage, 0, len(a.examClasses))
	for _, avg := range a.examClassAverages {
		if avg.Subject == activeSubject {
			averages = append(averages, avg)
		}
	}
	sort.SliceStable(averages, func(i, j int) bool {
		if averages[i].Average != averages[j].Average {
			return averages[i].Average > averages[j].Average
		}
		return averages[i].ClassName < averages[j].ClassName
	})

	classCols := 4
	if c := ui.Current(); c != nil {
		w := c.Size().Peek().Width
		if !a.isSidebarCompact() {
			w -= sidebarWidth
		}
		if w > 0 && w < 880 {
			classCols = 3
		}
	}

	pageScroll(p, "exam-distribution-scroll", a.scrollState("exam-distribution"), func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space(4)), s.Padding(0, 0, t.Space(4), 0)).Children(func() {
			// 区块 1：各科均分与录入摘要卡片（点击切换当前分析学科）
			if len(sortedSummaries) > 0 {
				ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(t.Space(2))).Children(func() {
					for _, summary := range sortedSummaries {
						summary := summary
						subj := a.subjectName(summary.Subject, summary.Subject)
						active := activeSubject == summary.Subject
						cardBg := p.panel
						cardBorder := p.border
						if active {
							cardBg = p.accentSoft
							cardBorder = p.accent
						}
						btn := ui.ButtonBase().Key("dist-summary-"+summary.Subject).Label(subj).Style(
							s.MinWidth(164), s.Padding(t.Space(2), t.Space(3)), s.Radius(uiRadiusLG),
							s.Background(cardBg), s.BorderWidth(1), s.BorderColor(cardBorder),
							s.Hover(s.Background(p.hover)), s.Cursor(s.CursorPointer),
							s.Justify(s.Start), s.Align(s.Stretch),
						).FocusRing(false)
						btn.Children(func() {
							ui.Column().Style(s.Width(s.Fill), s.Gap(spaceXS(t))).Children(func() {
								ui.Row().Style(s.Align(s.Center), s.Gap(t.Space(2))).Children(func() {
									titleColor := p.ink
									if active {
										titleColor = p.accent
									}
									ui.Text(subj).Style(s.FontSize(bodySize(t)), s.FontWeight(600), s.TextColor(titleColor), s.Grow(1), s.Shrink(1), s.MinWidth(0), s.SingleLine(true))
									ui.Textf(locales.ExamAverage(), summary.Average).Style(s.FontSize(captionSize(t)), s.FontWeight(500), s.TextColor(p.inkSecondary), s.FontFeatures("tnum"), s.NoShrink(true))
								})
								ui.Textf(locales.ExamScoreMeta(), formatInt(summary.Count), formatInt(summary.Missing)).
									Style(s.FontSize(captionSize(t)), s.TextColor(p.muted), s.FontFeatures("tnum"), s.SingleLine(true))
							})
						})
						btn.OnClick(func() {
							a.examScoreSubject = summary.Subject
							a.bump()
						})
					}
				})
			}

			// 区块 2：分数段分布柱状图
			if len(bands) > 0 {
				panel(p).Style(s.Width(s.Fill), s.Padding(t.Space(4)), s.Gap(t.Space(3))).Children(func() {
					subjName := a.subjectName(activeSubject, activeSubject)
					ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Wrap(true), s.Gap(t.Space(2))).Children(func() {
						ui.Textf(locales.ExamScoreDistribution(), subjName).
							Style(s.FontSize(sectionSize(t)), s.FontWeight(600), s.TextColor(p.ink))
						ui.Spacer()
						if activeSummary != nil {
							ui.Textf(locales.ExamAverage(), activeSummary.Average).
								Style(s.FontSize(captionSize(t)), s.FontWeight(500), s.TextColor(p.inkSecondary), s.FontFeatures("tnum"))
							ui.Text("·").Style(s.FontSize(captionSize(t)), s.TextColor(p.muted))
							ui.Textf(locales.ExamScoreMeta(), formatInt(activeSummary.Count), formatInt(activeSummary.Missing)).
								Style(s.FontSize(captionSize(t)), s.TextColor(p.muted), s.FontFeatures("tnum"))
						}
					})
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
									Style(s.Background(p.accent), s.Radius(t.Space(1)))
								bar.Label(labels[index] + " " + formatInt(band.Count))
								bar.Tooltip(labels[index] + " " + formatInt(band.Count))
							}
						}).Label(fmt.Sprintf(locales.ExamScoreDistribution(), subjName)).Style(s.Height(t.Space(56)), s.FontFeatures("tnum"))
				})
			}

			// 区块 3：班级均分对比（按均分降序排列的整齐多列网格，避免嵌套表格滚动冲突）
			if len(averages) > 0 {
				panel(p).Style(s.Width(s.Fill), s.Padding(t.Space(4)), s.Gap(t.Space(3))).Children(func() {
					ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(t.Space(2))).Children(func() {
						ui.Text(locales.ExamClassComparison()).Style(s.FontSize(sectionSize(t)), s.FontWeight(600), s.TextColor(p.ink))
						ui.Spacer()
						ui.Text(pluralCount(len(averages), locales.DataRecordCountOne(), locales.DataRecordCount())).
							Style(s.FontSize(captionSize(t)), s.TextColor(p.muted), s.FontFeatures("tnum"))
					})
					cols := min(len(averages), classCols)
					ui.Box().Style(s.Width(s.Fill), s.Columns(s.Repeat(cols, s.Fr(1))), s.Gap(t.Space(2))).Children(func() {
						for _, avg := range averages {
							ui.Row().Key("dist-cls-"+avg.ClassName).Style(
								s.Width(s.Fill), s.Align(s.Center), s.Gap(t.Space(2)),
								s.Padding(t.Space(2), t.Space(3)), s.Radius(uiRadiusMD),
								s.Background(p.canvas), s.BorderWidth(1), s.BorderColor(p.border),
							).Children(func() {
								ui.Text(avg.ClassName).Style(s.FontSize(bodySize(t)), s.FontWeight(500), s.TextColor(p.ink), s.Grow(1), s.Shrink(1), s.MinWidth(0), s.SingleLine(true))
								ui.Text(formatDecimal(avg.Average, 1)).Style(s.FontSize(bodySize(t)), s.FontWeight(600), s.TextColor(p.ink), s.FontFeatures("tnum"), s.NoShrink(true))
								ui.Textf("(%s)", formatInt(avg.Count)).Style(s.FontSize(captionSize(t)), s.TextColor(p.muted), s.FontFeatures("tnum"), s.NoShrink(true))
							})
						}
					})
				})
			}
		})
	})
}

// examCutoffsMatrixTab 以高密度单屏矩阵展示分数线：左侧为「总分」+ 核心考核科目，顶部为各档位；
// 手动录入改由顶部按钮弹出同构矩阵弹窗。
func (a *app) examCutoffsMatrixTab(p uiPalette) {
	t := p.theme
	trackKeys := a.enabledTrackKeys()
	if a.examCutoffTrack == "" {
		a.examCutoffTrack = trackKeys[0]
	}
	trackLabels := make([]string, len(trackKeys))
	chosenTrackIdx := 0
	for i, k := range trackKeys {
		trackLabels[i] = a.trackName(k, k)
		if k == a.examCutoffTrack {
			chosenTrackIdx = i
		}
	}

	tiers := a.examTierKeys
	if len(tiers) == 0 {
		tiers = []string{"undergraduate"}
	}

	// 构建当前选科下的分数与达线人数索引。
	tierVal := map[string]float64{}
	for _, tc := range a.examTierCutoffs {
		if tc.Track == a.examCutoffTrack {
			tierVal[tc.TierKey] = tc.Cutoff
		}
	}
	subjVal := map[string]float64{}
	for _, sc := range a.examSubjectCutoffs {
		if sc.Track == a.examCutoffTrack {
			tk := sc.TierKey
			if tk == "" {
				tk = "undergraduate"
			}
			subjVal[sc.Subject+"\x00"+tk] = sc.Cutoff
		}
	}
	impactMap := map[string]store.ExamCutoffImpact{}
	for _, imp := range a.examCutoffImpacts {
		if imp.Track != a.examCutoffTrack {
			continue
		}
		tk := imp.TierKey
		if tk == "" {
			tk = "undergraduate"
		}
		if imp.Kind == "tier" || imp.Subject == "total" {
			impactMap["total\x00"+tk] = imp
		} else {
			impactMap[imp.Subject+"\x00"+tk] = imp
		}
	}

	type matrixRow struct {
		key     string
		label   string
		isTotal bool
	}
	subjects := a.examCutoffSubjectsForTrack(a.examCutoffTrack)
	rows := make([]matrixRow, 0, 1+len(subjects))
	rows = append(rows, matrixRow{key: "total", label: locales.ExamCutoffTotalRow(), isTotal: true})
	for _, sub := range subjects {
		rows = append(rows, matrixRow{key: sub.Key, label: a.subjectName(sub.Key, sub.Name)})
	}

	ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinHeight(0), s.Gap(t.Space(2))).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.MinHeight(controlHeight(t)), s.Wrap(true), s.Align(s.Center), s.Gap(t.Space(3))).Children(func() {
			nextTrackIdx := chosenTrackIdx
			segmentedField(&nextTrackIdx, trackLabels, locales.ColumnTrack(), func() {
				if nextTrackIdx >= 0 && nextTrackIdx < len(trackKeys) && trackKeys[nextTrackIdx] != a.examCutoffTrack {
					a.examCutoffTrack = trackKeys[nextTrackIdx]
					a.bump()
				}
			}).Key("exam-cutoff-track-seg")

			switchField(&a.examCutoffShowPass, locales.ExamCutoffShowPassCount(), a.bump).Key("exam-cutoff-show-pass")
			ui.Spacer()
			if !a.examAssessment.Archived {
				hasAny := len(a.examTierCutoffs)+len(a.examSubjectCutoffs) > 0
				labelledButton(locales.ExamCutoffManualBtn(), iconEdit, !hasAny).Key("exam-cutoff-manual-btn").OnClick(func() {
					a.openCutoffModal()
					a.bump()
				})
			}
		})

		columns := make([]ui.TableColumn, 0, 1+len(tiers))
		columns = append(columns, ui.TableColumn{
			Title:  locales.ExamCutoffItemCol(),
			Width:  96,
			Fixed:  true,
			Frozen: true,
		})
		for _, tier := range tiers {
			title := a.tierName(tier)
			columns = append(columns, ui.TableColumn{
				Title:    title,
				Width:    0,
				MinWidth: 92,
				Align:    s.End,
			})
		}

		rowH := tableRowHeight(t)
		if a.examCutoffShowPass {
			rowH = max(rowH, float32(48))
		}
		tableSurface(p, func() {
			ui.Table(rows, func(r matrixRow) string { return r.key }, columns, func(r matrixRow, col int) {
				if col == 0 {
					w := s.Medium
					if r.isTotal {
						w = s.Semibold
					}
					ui.Text(r.label).Style(s.FontSize(bodySize(t)), s.FontWeight(w), s.TextColor(p.ink), s.SingleLine(true))
					return
				}
				tier := tiers[col-1]
				var val float64
				var imp store.ExamCutoffImpact
				var hasImp bool
				if r.isTotal {
					val = tierVal[tier]
					imp, hasImp = impactMap["total\x00"+tier]
				} else {
					val = subjVal[r.key+"\x00"+tier]
					imp, hasImp = impactMap[r.key+"\x00"+tier]
				}
				if val <= 0 {
					ui.Text("—").Style(s.TextColor(p.muted), s.Padding(0, t.Space(1), 0, 0))
					return
				}
				ui.Column().Style(s.Width(s.Fill), s.Align(s.End), s.Justify(s.Center), s.Gap(0), s.Padding(0, t.Space(1), 0, 0)).Children(func() {
					fw := s.Medium
					if r.isTotal {
						fw = s.Semibold
					}
					ui.Text(formatDecimal(val, 1)).Style(s.FontSize(bodySize(t)), s.FontWeight(fw), s.TextColor(p.ink), s.FontFeatures("tnum"), s.SingleLine(true))
					if a.examCutoffShowPass && hasImp && imp.Rostered > 0 {
						ui.Textf(locales.ExamCutoffCellReach(), formatInt(imp.Reached), formatPercent(imp.ReachedRatio)).
							Style(s.FontSize(captionSize(t)-1), s.TextColor(p.muted), s.FontFeatures("tnum"), s.SingleLine(true))
					}
				})
			}).RowHeight(rowH).Label(locales.SidebarExamSubCutoffs()).Style(s.Grow(1), s.Shrink(1), s.MinHeight(t.Space(40)), s.Width(s.Fill), s.Height(s.Fill))
		})
		tableFooterBar(p, "exam-cutoffs-footer", func() {
			ui.Text(pluralCount(len(rows), locales.DataRecordCountOne(), locales.DataRecordCount())).
				Style(s.FontSize(captionSize(t)), s.TextColor(p.muted), s.FontFeatures("tnum"), s.SingleLine(true))
		}, nil)
	})
}

// examCutoffModal 弹窗提供与分数线展示表同构的高密度矩阵输入，支持物理/历史切换不丢草稿。
func (a *app) examCutoffModal(p uiPalette) {
	t := p.theme
	modal(&a.examCutoffModalOpen, modalProps{
		Key:        "exam-cutoff-modal",
		Title:      locales.ExamCutoffModalTitle(),
		Width:      780,
		FixedBody:  true,
		OkText:     locales.ExamCutoffSaveBtn(),
		CancelText: locales.PlanCancel(),
		OnOk: func() {
			a.saveCutoffModal()
			a.bump()
		},
		OnClose: func() {
			a.examError = ""
			a.bump()
		},
	}, func() {
		trackKeys := a.enabledTrackKeys()
		if a.examCutoffModalTrack == "" {
			a.examCutoffModalTrack = trackKeys[0]
		}
		trackLabels := make([]string, len(trackKeys))
		chosenIdx := 0
		for i, k := range trackKeys {
			trackLabels[i] = a.trackName(k, k)
			if k == a.examCutoffModalTrack {
				chosenIdx = i
			}
		}
		tiers := a.examTierKeys
		if len(tiers) == 0 {
			tiers = []string{"undergraduate"}
		}
		ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Shrink(1), s.MinHeight(0), s.Gap(t.Space(3))).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Wrap(true), s.Gap(t.Space(3))).Children(func() {
				nextIdx := chosenIdx
				segmentedField(&nextIdx, trackLabels, locales.ColumnTrack(), func() {
					if nextIdx >= 0 && nextIdx < len(trackKeys) && trackKeys[nextIdx] != a.examCutoffModalTrack {
						a.examCutoffModalTrack = trackKeys[nextIdx]
						a.bump()
					}
				}).Key("exam-cutoff-modal-track")
			})
			if a.examError != "" {
				notice(p, noticeDanger, a.examError)
			}

			tr := a.examCutoffModalTrack
			if a.examCutoffTierDrafts[tr] == nil {
				a.examCutoffTierDrafts[tr] = map[string]*float64{}
			}
			if a.examCutoffSubjDrafts[tr] == nil {
				a.examCutoffSubjDrafts[tr] = map[string]map[string]*float64{}
			}

			type editRow struct {
				key     string
				label   string
				maxMark float64
				isTotal bool
			}
			subjects := a.examCutoffSubjectsForTrack(tr)
			rows := make([]editRow, 0, 1+len(subjects))
			rows = append(rows, editRow{key: "total", label: locales.ExamCutoffTotalRow(), maxMark: 1500, isTotal: true})
			for _, sub := range subjects {
				mm := sub.FullMark
				if mm <= 0 {
					mm = 150
				}
				rows = append(rows, editRow{key: sub.Key, label: a.subjectName(sub.Key, sub.Name), maxMark: mm})
			}

			columns := make([]ui.TableColumn, 0, 1+len(tiers))
			columns = append(columns, ui.TableColumn{Title: locales.ExamCutoffItemCol(), Width: 86, Fixed: true, Frozen: true})
			for _, tier := range tiers {
				columns = append(columns, ui.TableColumn{
					Title:    a.tierName(tier),
					Width:    0,
					MinWidth: 88,
					Align:    s.End,
				})
			}
			tableH := float32(len(rows)+1)*tableRowHeight(t) + 12
			if tableH > 420 {
				tableH = 420
			}
			tableSurface(p, func() {
				ui.Table(rows, func(r editRow) string { return tr + ":" + r.key }, columns, func(r editRow, col int) {
					if col == 0 {
						fw := s.Medium
						if r.isTotal {
							fw = s.Semibold
						}
						ui.Text(r.label).Style(s.FontSize(bodySize(t)), s.FontWeight(fw), s.TextColor(p.ink), s.SingleLine(true))
						return
					}
					tier := tiers[col-1]
					var ptr *float64
					if r.isTotal {
						ptr = a.examCutoffTierDrafts[tr][tier]
						if ptr == nil {
							z := 0.0
							ptr = &z
							a.examCutoffTierDrafts[tr][tier] = ptr
						}
					} else {
						if a.examCutoffSubjDrafts[tr][r.key] == nil {
							a.examCutoffSubjDrafts[tr][r.key] = map[string]*float64{}
						}
						ptr = a.examCutoffSubjDrafts[tr][r.key][tier]
						if ptr == nil {
							z := 0.0
							ptr = &z
							a.examCutoffSubjDrafts[tr][r.key][tier] = ptr
						}
					}
					compactTargetNumberInput(p, ptr, 0, r.maxMark, r.label+" "+a.tierName(tier), false, nil)
				}).RowHeight(tableRowHeight(t)).Label(locales.ExamCutoffModalTitle()).Style(s.Grow(1), s.Shrink(1), s.MinHeight(0), s.Width(s.Fill), s.MaxHeight(tableH))
			})
		})
	})
}

// examResultsReadOnlyTab 是单场考试的纯只读「考核结果」展示页：
// 零导入按钮、零方案配置、零分档边界编辑、零试算/正式计算按钮，全部空间留给结果表、版本对比与导出。
func (a *app) examResultsReadOnlyTab(p uiPalette) {
	t := p.theme
	ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinHeight(0), s.Width(s.Fill), s.Gap(t.Space(2))).Children(func() {
		if a.assessmentOfficialStale && !a.examAssessment.Archived {
			ui.Row().Style(
				s.Width(s.Fill), s.Align(s.Center), s.Wrap(true), s.Gap(t.Space(2)),
				s.Padding(t.Space(2), t.Space(3)), s.Radius(uiRadiusMD),
				s.Background(p.warningSoft), s.BorderWidth(1), s.BorderColor(p.warning),
			).Children(func() {
				ui.Icon(iconAlert).Style(s.Width(15), s.Height(15), s.TextColor(p.warning), s.NoShrink(true))
				ui.Text(locales.ExamOpsStaleReadOnlyNotice()).Style(s.FontSize(captionSize(t)), s.TextColor(p.ink), s.Grow(1), s.Shrink(1), s.MinWidth(0))
				plainButton(locales.ExamOpsGoToOps()).Key("results-goto-recalc").OnClick(func() {
					a.examTab = examTabOps
					a.bump()
				})
			})
		}

		if len(a.assessmentRows) == 0 && len(a.assessmentRuns) == 0 {
			emptyState(p, iconCalculate, locales.ExamOpsResultsEmptyTitle(), locales.ExamOpsResultsEmptyHint(), func() {
				if !a.examAssessment.Archived {
					labelledButton(locales.ExamOpsGoToOps(), iconArrowRight, true).Key("results-empty-goto-ops").OnClick(func() {
						a.examTab = examTabOps
						a.bump()
					})
				}
			})
			return
		}

		// 只读结果展示（包含学科排名/班级汇总/教师得分切换、版本切换、版本对比，并在右侧提供导出结果按钮）。
		a.assessmentResults(p)
	})
}
