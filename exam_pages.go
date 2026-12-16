package main

import (
	"context"
	"fmt"
	"runtime"
	"sort"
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
	guardOpen      bool
	guardPending   func()
	cutoffForm     examCutoffFormState
	cutoffFormInit bool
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
		st = &examRuntimeUIState{}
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
	if a.studentProfileOpen && a.studentProfile.Student.ID > 0 {
		a.studentProfilePage(p)
		return
	}
	if a.teacherProfileOpen && a.teacherProfile.Teacher.ID > 0 {
		a.teacherProfilePage(p)
		return
	}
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
	queryRev := ui.NewSignal[uint64](0)

	// 构建年级筛选胶囊（全部年级 + 在读年级 + 历史届），确保考试再多也能 1 秒定位目标年级。
	activeCohorts := a.sidebarActiveCohorts()
	gradCount := a.sidebarGraduatedCount()
	gradeLabels := []string{locales.ExamListGradeAll()}
	gradeCodes := []string{""}
	for _, item := range activeCohorts {
		gradeLabels = append(gradeLabels, a.sidebarCohortLabel(item.Cohort))
		gradeCodes = append(gradeCodes, "cohort:"+strconv.FormatInt(item.Cohort.ID, 10))
	}
	if gradCount > 0 {
		gradeLabels = append(gradeLabels, locales.ExamListGradeHistorical())
		gradeCodes = append(gradeCodes, "graduated")
	}
	chosenGradeIdx := 0
	for i, code := range gradeCodes {
		if code == a.examListGradeFilter {
			chosenGradeIdx = i
			break
		}
	}

	overviewByEC := map[string]store.AssessmentOverview{}
	for _, ov := range a.assessments {
		overviewByEC[fmt.Sprintf("%d\x00%d", ov.ExamID, ov.CohortID)] = ov
	}
	gradCohortSet := map[int64]bool{}
	for _, co := range a.cohorts {
		if co.CurrentPhase == store.PhaseGraduated {
			gradCohortSet[co.ID] = true
		}
	}

	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Gap(t.Space(3))).Children(func() {
		pageHeading(p, locales.SidebarExamsAll(), "", func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(t.Space(2))).Children(func() {
				labelledButton(locales.ExamImportArchivedAction(), iconImports, false).Key("exams-import-archived").OnClick(func() {
					a.openDataImport(importer.KindArchivedResults, 0, 0)
					a.bump()
				})
				labelledButton(locales.ExamNew(), iconPlus, len(a.exams) == 0).Key("exams-new").OnClick(func() {
					a.openNewExam()
					a.bump()
				})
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
				labelledButton(locales.ExamNew(), iconPlus, true).OnClick(func() {
					a.openNewExam()
					a.bump()
				})
			})
			return
		}

		// 第一行：置顶年级胶囊筛选
		if len(gradeLabels) > 1 {
			ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Align(s.Center), s.Gap(t.Space(2))).Children(func() {
				nextGrade := chosenGradeIdx
				segmentedField(&nextGrade, gradeLabels, locales.NavCohorts(), func() {
					if nextGrade >= 0 && nextGrade < len(gradeCodes) && gradeCodes[nextGrade] != a.examListGradeFilter {
						a.examListGradeFilter = gradeCodes[nextGrade]
						a.bump()
					}
				}).Key("exams-grade-filter")
			})
		}

		// 第二行：状态筛选 + 搜索框
		ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Align(s.Center), s.Gap(t.Space(2))).Children(func() {
			statusLabels := []string{
				locales.ExamListStatusAll(),
				locales.ExamListStatusPreparing(),
				locales.ExamListStatusReady(),
				locales.ExamListStatusScored(),
				locales.ExamListStatusBlocked(),
			}
			nextStatus := a.examListStatusFilter
			if nextStatus < 0 || nextStatus >= len(statusLabels) {
				nextStatus = 0
			}
			segmentedField(&nextStatus, statusLabels, locales.ColumnStatus(), func() {
				if nextStatus != a.examListStatusFilter {
					a.examListStatusFilter = nextStatus
					a.bump()
				}
			}).Key("exams-status-filter")
			ui.Spacer()
			ui.Column().Style(s.MinWidth(200), s.MaxWidth(300), s.Grow(1)).Children(func() {
				searchField(&a.examListQuery, locales.ExamListSearchPlaceholder(), locales.ExamListSearchPlaceholder(), func() {
					queryRev.Update(func(n uint64) uint64 { return n + 1 })
				})
			})
		})

		ui.Dynamic(func() {
			queryRev.Get()
			qLower := strings.ToLower(strings.TrimSpace(a.examListQuery))
			type filteredEntry struct {
				exam    store.Exam
				cohorts []store.ExamCohort
			}
			var filtered []filteredEntry
			for _, exam := range a.exams {
				if qLower != "" && !strings.Contains(strings.ToLower(exam.Name), qLower) {
					continue
				}
				var matchedCohorts []store.ExamCohort
				for _, ec := range exam.Cohorts {
					// 年级筛选
					if a.examListGradeFilter == "graduated" {
						if !gradCohortSet[ec.CohortID] {
							continue
						}
					} else if strings.HasPrefix(a.examListGradeFilter, "cohort:") {
						wantID, _ := strconv.ParseInt(strings.TrimPrefix(a.examListGradeFilter, "cohort:"), 10, 64)
						if wantID > 0 && ec.CohortID != wantID {
							continue
						}
					}
					// 状态筛选
					ov, hasOv := overviewByEC[fmt.Sprintf("%d\x00%d", exam.ID, ec.CohortID)]
					scored := exam.Status == "assessed" || exam.Status == "archived" || (hasOv && (ov.Archived || ov.Status == "calculated" || ov.Status == "stale"))
					ready := !scored && ec.ScoreCount > 0 && ec.ClassTargetCount > 0 && (!hasOv || (ov.SubjectCutoffCnt+ov.TierCutoffCnt) > 0)
					blocked := hasOv && ov.Status == "stale"
					switch a.examListStatusFilter {
					case 1: // 待准备
						if scored || ready {
							continue
						}
					case 2: // 待计算
						if !ready {
							continue
						}
					case 3: // 已出分
						if !scored {
							continue
						}
					case 4: // 有异常/待重算
						if !blocked && (!hasOv || (ov.ScoreCount > 0 && (ov.SubjectCutoffCnt+ov.TierCutoffCnt) > 0 && ov.TargetCount > 0)) {
							continue
						}
					}
					matchedCohorts = append(matchedCohorts, ec)
				}
				if len(exam.Cohorts) == 0 && a.examListGradeFilter == "" && a.examListStatusFilter == 0 {
					filtered = append(filtered, filteredEntry{exam: exam})
				} else if len(matchedCohorts) > 0 {
					filtered = append(filtered, filteredEntry{exam: exam, cohorts: matchedCohorts})
				}
			}

			if len(filtered) == 0 {
				emptyState(p, iconExams, locales.FilterEmptyTitle(), locales.FilterEmptyHint(), func() {
					plainButton(locales.ClearFilters()).OnClick(func() {
						a.examListGradeFilter = ""
						a.examListStatusFilter = 0
						a.examListQuery = ""
						a.bump()
					})
				})
				return
			}

			// 按学年 + 学期分组展示
			type termGroup struct {
				key     string
				title   string
				entries []filteredEntry
			}
			var groups []termGroup
			groupIdx := map[string]int{}
			for _, fe := range filtered {
				gk := fmt.Sprintf("%d-%s", fe.exam.AcademicYearStart, fe.exam.Term)
				gi, ok := groupIdx[gk]
				if !ok {
					gi = len(groups)
					groupIdx[gk] = gi
					title := fmt.Sprintf("%s · %s", a.academicYearLabel(fe.exam.AcademicYearStart), a.examTermName(fe.exam.Term))
					groups = append(groups, termGroup{key: gk, title: title})
				}
				groups[gi].entries = append(groups[gi].entries, fe)
			}

			pageScroll(p, "exam-list-scroll", a.scrollState("exam-list"), func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space(4)), s.Padding(0, 0, t.Space(3), 0)).Children(func() {
					for _, grp := range groups {
						ui.Column().Key("exam-grp-"+grp.key).Style(s.Width(s.Fill), s.Gap(t.Space(2))).Children(func() {
							ui.Text(grp.title).Style(s.FontSize(captionSize(t)), s.FontWeight(600), s.TextColor(p.muted), s.FontFeatures("tnum"))
							listCard(p, func() {
								for idx, fe := range grp.entries {
									fe := fe
									if idx > 0 {
										rule()
									}
									exam := fe.exam
									displayTitle := strings.TrimSpace(exam.Name)
									if displayTitle == "" {
										displayTitle = a.examBatchLabel(exam)
									}
									if len(fe.cohorts) == 0 {
										row := linkRow(p, displayTitle, func() {
											ui.Row().Style(s.Grow(1), s.Align(s.Center), s.Gap(t.Space(2))).Children(func() {
												ui.Text(displayTitle).Style(s.FontSize(bodySize(t)), s.FontWeight(600), s.SingleLine(true))
												badge(p, a.examTypeName(exam.ExamType), toneAccent)
											})
											statusBadge(p, exam.Status, a.examStatusName(exam.Status))
										}).Key("exam-" + strconv.FormatInt(exam.ID, 10))
										row.Style(s.Radius(0), s.Padding(t.Space(3), t.Space(4)))
										row.OnClick(func() {
											a.selectExam(exam.ID)
										})
										continue
									}
									ui.Column().Style(s.Width(s.Fill), s.Gap(0)).Children(func() {
										// 考试标题行
										ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(t.Space(2)), s.Padding(t.Space(2.5), t.Space(4), t.Space(1.5), t.Space(4))).Children(func() {
											ui.Text(displayTitle).Style(s.FontSize(bodySize(t)), s.FontWeight(600), s.TextColor(p.ink), s.SingleLine(true), s.MinWidth(0), s.Shrink(1)).Tooltip(displayTitle)
											badge(p, a.examTypeName(exam.ExamType), toneAccent)
											if exam.ExamDate != "" {
												ui.Text(exam.ExamDate).Style(s.FontSize(captionSize(t)), s.TextColor(p.muted), s.FontFeatures("tnum"), s.NoShrink(true))
											}
										})
										// 每个参试年级行
										for _, ec := range fe.cohorts {
											ec := ec
											ov, hasOv := overviewByEC[fmt.Sprintf("%d\x00%d", exam.ID, ec.CohortID)]
											cohortLbl := a.examCohortPillLabel(ec)
											archived := hasOv && ov.Archived
											scored := archived || (hasOv && (ov.Status == "calculated" || ov.Status == "stale"))
											stale := hasOv && ov.Status == "stale"
											hasCutoffs := hasOv && (ov.SubjectCutoffCnt+ov.TierCutoffCnt) > 0
											row := linkRow(p, displayTitle+" "+cohortLbl, func() {
												ui.Text(cohortLbl).Style(s.FontSize(bodySize(t)), s.FontWeight(500), s.TextColor(p.ink), s.Width(136), s.NoShrink(true), s.SingleLine(true))
												ui.Row().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Wrap(true), s.Align(s.Center), s.Gap(t.Space(2))).Children(func() {
													if archived {
														badge(p, locales.ExamArchivedBadge(), toneWarning)
													} else {
														scoreTone := toneNeutral
														if ec.ScoreCount > 0 {
															scoreTone = toneSuccess
														}
														badge(p, fmt.Sprintf("%s %s", locales.SidebarExamSubScores(), formatInt(ec.ScoreCount)), scoreTone)
														if hasCutoffs {
															badge(p, locales.SidebarExamSubCutoffs()+" ✓", toneSuccess)
														} else {
															badge(p, locales.SidebarExamSubCutoffs()+" "+locales.SidebarExamStatusMissing(), toneWarning)
														}
														if ec.ClassTargetCount > 0 {
															badge(p, locales.SidebarExamSubTargets()+" ✓", toneSuccess)
														} else {
															badge(p, locales.SidebarExamSubTargets()+" "+locales.SidebarExamStatusMissing(), toneWarning)
														}
													}
												})
												ui.Row().Style(s.NoShrink(true), s.Align(s.Center), s.Gap(t.Space(2))).Children(func() {
													if archived {
														badge(p, locales.ExamStatusArchived(), toneNeutral)
													} else if stale {
														badge(p, locales.SidebarExamStatusStale(), toneWarning)
													} else if scored {
														badge(p, locales.SidebarExamStatusScored(), toneSuccess)
													} else if ec.ScoreCount > 0 && hasCutoffs && ec.ClassTargetCount > 0 {
														badge(p, locales.SidebarExamStatusPending(), toneAccent)
													} else {
														badge(p, locales.ExamListStatusPreparing(), toneNeutral)
													}
												})
											}).Key(fmt.Sprintf("exam-%d-cohort-%d", exam.ID, ec.CohortID))
											row.Style(s.Radius(0), s.Padding(t.Space(2), t.Space(4), t.Space(2), t.Space(6)))
											row.OnClick(func() {
												a.selectExamForCohortWithTab(exam.ID, ec.CohortID, -1)
											})
										}
									})
								}
							})
						})
					}
				})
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
		// 紧凑单行考试顶栏：左侧按年级分组 Jump Bar + 类型日期 + 多届年级切换；右侧状态胶囊（窄屏时附带自适应子视图切换）。
		blocking, _ := examIssueCounts(a.examQuality)
		ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Align(s.Center), s.Gap(t.Space(2))).Children(func() {
			// 按年级分组的考试 Jump Bar（当前年级置顶，1 键切考不串年级）
			ui.PopoverMenuButton(a.exam.Name, func(m *ui.Menu) {
				curCID := a.examCohort.CohortID
				addCohortGroup := func(cid int64, groupLabel string) {
					var matched []store.Exam
					for _, ex := range a.exams {
						for _, ec := range ex.Cohorts {
							if ec.CohortID == cid {
								matched = append(matched, ex)
								break
							}
						}
					}
					if len(matched) == 0 {
						return
					}
					for _, ex := range matched {
						ex := ex
						lbl := fmt.Sprintf("%s · %s", groupLabel, ex.Name)
						item := m.Item(lbl)
						if ex.ID == a.exam.ID && cid == curCID {
							item.Disabled(true)
						}
						item.OnClick(func() {
							guardExamNav(func() {
								a.selectExamForCohortWithTab(ex.ID, cid, a.examTab)
							})
						})
					}
				}
				seenCID := map[int64]bool{}
				if curCID > 0 {
					seenCID[curCID] = true
					addCohortGroup(curCID, a.examCohortPillLabel(a.examCohort))
				}
				for _, co := range a.cohorts {
					if seenCID[co.ID] {
						continue
					}
					seenCID[co.ID] = true
					addCohortGroup(co.ID, a.sidebarCohortLabel(co))
				}
			}).Key("exam-jump-bar").Style(
				s.Height(controlHeight(t)), s.Padding(0, t.Space(3)), s.Radius(uiRadiusLG),
				s.Background(p.panel), s.BorderWidth(1), s.BorderColor(p.border),
				s.TextColor(p.ink), s.FontSize(sectionSize(t)), s.FontWeight(600),
				s.Hover(s.Background(p.hover), s.BorderColor(p.borderStrong)),
			).Label(a.exam.Name).Tooltip(locales.ExamJumpBarTooltip())

			badge(p, a.examTypeName(a.exam.ExamType), toneAccent)
			if a.examAssessment.Archived {
				badge(p, locales.ExamArchivedBadge(), toneWarning)
			}
			ui.Textf(locales.ExamDetailMeta(), a.examAcademicYearLabel(),
				a.examTermName(a.exam.Term), a.exam.ExamDate).
				Style(s.FontSize(captionSize(t)), s.TextColor(p.muted), s.FontFeatures("tnum"), s.SingleLine(true))
			if len(a.exam.Cohorts) > 1 {
				a.examCohortPillSwitcher(p, guardExamNav)
			}
			ui.Spacer()
			if !a.examAssessment.Archived {
				if blocking > 0 {
					bBtn := ui.ButtonBase().Key("exam-header-blocking").Label(locales.ExamQualityBlocking()).Style(
						s.Height(26), s.Padding(0, 10), s.Radius(uiRadiusFull),
						s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer),
						s.Background(p.dangerSoft), s.BorderWidth(1), s.BorderColor(p.danger),
					).FocusRing(false)
					bBtn.Children(func() {
						ui.Textf("%s %s", formatInt(blocking), locales.ExamQualityBlocking()).
							Style(s.FontSize(captionSize(t)), s.FontWeight(600), s.TextColor(p.danger), s.FontFeatures("tnum"))
					})
					bBtn.OnClick(func() {
						guardExamNav(func() {
							a.examTab = examTabOps
							a.bump()
						})
					})
				} else if a.assessmentOfficialStale {
					badge(p, locales.SidebarExamStatusStale(), toneWarning)
				} else if a.examAssessment.CurrentRunID != 0 {
					badge(p, locales.SidebarExamStatusScored(), toneSuccess)
				}
			}
		})

		// 仅在左侧栏收起（窄屏 <1040px 或手动隐藏侧栏）时，顶栏下方自动浮现紧凑分段切换器，防止迷路。
		if a.isSidebarCompact() && !a.examAssessment.Archived {
			subLabels := []string{
				locales.SidebarExamSubOps(),
				locales.SidebarExamSubScores(),
				locales.SidebarExamSubCutoffs(),
				locales.SidebarExamSubTargets(),
				locales.SidebarExamSubResults(),
			}
			nextTab := a.examTab
			if nextTab < 0 || nextTab >= len(subLabels) {
				nextTab = examTabOps
			}
			segmentedField(&nextTab, subLabels, locales.ExamViewLabel(), func() {
				if nextTab != a.examTab {
					targetTab := nextTab
					guardExamNav(func() {
						a.examTab = targetTab
						a.bump()
					})
				}
			}).Key("exam-compact-subnav")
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

		activeTab := a.examTab
		if a.examAssessment.Archived {
			activeTab = examTabResults
		}
		switch activeTab {
		case examTabScores:
			a.examScoresWideTab(p)
		case examTabCutoffs:
			a.examCutoffsMatrixTab(p)
		case examTabTargets:
			a.examTargetsTab(p)
		case examTabResults:
			a.examResultsReadOnlyTab(p)
		default:
			a.examOpsTab(p)
		}
	})
	a.boundaryModal(p)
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
		metricInline(p, uint64(a.examCohort.ScoreCount), locales.ExamTabScores())
		metricInline(p, uint64(len(a.examSubjectCutoffs)+len(a.examTierCutoffs)), locales.ExamTabCutoffs())
		metricInline(p, uint64(a.examCohort.ClassTargetCount), locales.ExamTabTargets())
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
					sortedSummaries := append([]store.ExamScoreSummary(nil), a.examScoreSummaries...)
					sort.SliceStable(sortedSummaries, func(i, j int) bool {
						ri, rj := subjectSortRank(sortedSummaries[i].Subject), subjectSortRank(sortedSummaries[j].Subject)
						if ri != rj {
							return ri < rj
						}
						return sortedSummaries[i].Subject < sortedSummaries[j].Subject
					})
					panel(p).Style(s.Width(s.Fill), s.Padding(t.Space(3), t.Space(4)), s.Gap(t.Space(3))).Children(func() {
						if len(sortedSummaries) > 0 {
							ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(t.Space(2))).Children(func() {
								for _, summary := range sortedSummaries {
									summary := summary
									subj := a.subjectName(summary.Subject, summary.Subject)
									active := a.examScoreSubject == summary.Subject
									cardBg := p.canvas
									cardBorder := p.border
									if active {
										cardBg = p.accentSoft
										cardBorder = p.accent
									}
									btn := ui.ButtonBase().Key("score-summary-"+summary.Subject).Label(subj).Style(
										s.MinWidth(164), s.Padding(t.Space(2), t.Space(3)), s.Radius(uiRadiusLG),
										s.Background(cardBg), s.BorderWidth(1), s.BorderColor(cardBorder),
										s.Hover(s.Background(p.hover)), s.Cursor(s.CursorPointer),
										s.Justify(s.Start), s.Align(s.Stretch),
									).FocusRing(false)
									btn.Children(func() {
										ui.Column().Style(s.Width(s.Fill), s.Gap(0)).Children(func() {
											ui.Row().Style(s.Align(s.Center), s.Gap(t.Space(1))).Children(func() {
												ui.Text(subj).Style(s.FontSize(captionSize(t)), s.FontWeight(600), s.TextColor(p.ink), s.Grow(1), s.Shrink(1), s.MinWidth(0), s.SingleLine(true)).Tooltip(subj)
												ui.Textf(locales.ExamAverage(), summary.Average).Style(s.FontSize(captionSize(t)), s.TextColor(p.inkSecondary), s.FontFeatures("tnum"), s.NoShrink(true))
											})
											ui.Textf(locales.ExamScoreMeta(), formatInt(summary.Count), formatInt(summary.Missing)).
												Style(s.FontSize(captionSize(t)), s.TextColor(p.muted), s.FontFeatures("tnum"), s.SingleLine(true))
										})
									})
									btn.OnClick(func() {
										if a.examScoreSubject == summary.Subject {
											a.examScoreSubject = ""
										} else {
											a.examScoreSubject = summary.Subject
										}
										a.examScorePage = 0
										a.reloadExamData(context.Background())
										a.bump()
									})
								}
							})
						}
						a.examScoreStatistics(p, sortedSummaries)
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
				columns = append(columns, ui.TableColumn{Title: locales.ColumnStudentNo(), Width: tableColWidth(t.Space(18), locales.ColumnStudentNo(), "20260001", 0), Frozen: true})
			}
			columns = append(columns,
				ui.TableColumn{Title: locales.ColumnName(), Width: tableColWidth(t.Space(28), locales.ColumnName(), "欧阳长风", 0), Frozen: true},
				ui.TableColumn{Title: locales.ColumnClass(), Width: tableColWidth(t.Space(24), locales.ColumnClass(), "高一10班", 0)},
				ui.TableColumn{Title: locales.BaselineSubject(), Width: tableColWidth(t.Space(20), locales.BaselineSubject(), "思想政治", 0)},
				ui.TableColumn{Title: locales.ExamScore(), Width: tableColWidth(t.Space(18), locales.ExamScore(), "100.0", 0), Align: s.End},
				ui.TableColumn{Title: locales.ExamFlag(), Width: 0},
			)
			scores := append([]store.ExamScoreRow(nil), a.examScores...)
			sort.SliceStable(scores, func(i, j int) bool {
				if scores[i].StudentID != scores[j].StudentID || scores[i].Name != scores[j].Name {
					return false
				}
				ri, rj := subjectSortRank(scores[i].Subject), subjectSortRank(scores[j].Subject)
				if ri != rj {
					return ri < rj
				}
				return scores[i].Subject < scores[j].Subject
			})
			scoreKey := func(item store.ExamScoreRow) string {
				return fmt.Sprintf("%d:%s:%s:%s:%d", item.StudentID, item.StudentNo, item.Name, item.Subject, item.SourceRow)
			}
			tableSurface(p, func() {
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
							ui.Text("-").Style(s.TextColor(p.muted), s.Padding(0, t.Space(2), 0, 0))
						} else {
							ui.Text(formatDecimal(*item.Score, 1)).Style(s.FontFeatures("tnum"), s.Padding(0, t.Space(2), 0, 0))
						}
					case 5:
						if item.Flag == "" {
							ui.Text("-").Style(s.TextColor(p.muted), s.Padding(0, 0, 0, t.Space(2)))
						} else {
							ui.Row().Style(s.Align(s.Center), s.Padding(0, 0, 0, t.Space(2))).Children(func() {
								badge(p, a.examFlagName(item.Flag), toneWarning)
							})
						}
					}
				}).RowHeight(tableRowHeight(t)).KeepScrollbars(true).Label(locales.ExamTabScores()).Style(s.Grow(1), s.Shrink(1), s.MinHeight(t.Space(40)), s.Width(s.Fill), s.Height(s.Fill))
			})
			paginationBar(p, "exam-scores", &a.examScorePage, &a.examScorePageSize, a.examScoresTotal, func() {
				a.reloadExamData(context.Background())
				queryRev.Update(func(n uint64) uint64 { return n + 1 })
			})
		})
	})
}

func (a *app) examScoreStatistics(p uiPalette, sortedSummaries []store.ExamScoreSummary) {
	t := p.theme
	subject := a.examScoreSubject
	if subject == "" && len(sortedSummaries) > 0 {
		for _, summary := range sortedSummaries {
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
			subject = sortedSummaries[0].Subject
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
						Style(s.Background(p.accent), s.Radius(t.Space(1)))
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
		ui.Row().Style(s.Width(s.Fill), s.MinHeight(controlHeight(t)), s.Wrap(true), s.Align(s.Center), s.Justify(s.End), s.Gap(t.Space(2))).Children(func() {
			impBtn := labelledButton(locales.ExamImportCutoffs(), iconImports, !a.examAssessment.Archived && !a.examReadyForAssessment())
			impBtn.Disabled(a.examAssessment.Archived)
			impBtn.OnClick(func() {
				a.openDataImport(importer.KindCutoffs, a.exam.ID, a.examCohort.CohortID)
				a.bump()
			})
		})
		pageScroll(p, "exam-cutoffs-scroll", a.scrollState("exam-cutoffs"), func() {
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
									if !sub.Enabled || !sub.Assessed {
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
					sortedCutoffs := append([]store.ExamSubjectCutoff(nil), a.examSubjectCutoffs...)
					sort.SliceStable(sortedCutoffs, func(i, j int) bool {
						ri, rj := subjectSortRank(sortedCutoffs[i].Subject), subjectSortRank(sortedCutoffs[j].Subject)
						if ri != rj {
							return ri < rj
						}
						if sortedCutoffs[i].Subject != sortedCutoffs[j].Subject {
							return sortedCutoffs[i].Subject < sortedCutoffs[j].Subject
						}
						return sortedCutoffs[i].Track < sortedCutoffs[j].Track
					})
					listCard(p, func() {
						for idx, cutoff := range sortedCutoffs {
							if idx > 0 {
								rule()
							}
							ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(t.Space(2)), s.MinHeight(t.Space(10)), s.Padding(t.Space(2), t.Space(4))).Children(func() {
								ui.Text(a.subjectName(cutoff.Subject, cutoff.Subject)).Style(s.Width(t.Space(24)), s.FontWeight(500), s.SingleLine(true))
								ui.Text(a.trackName(cutoff.Track, cutoff.Track)).Style(s.Grow(1), s.SingleLine(true), s.TextColor(p.muted))
								ui.Text(formatDecimal(cutoff.Cutoff, 1)).Style(s.FontFeatures("tnum"), s.FontWeight(500), s.Width(t.Space(14)), s.TextAlign(s.End))
							})
						}
					})
				}
				sectionHeading(p, locales.ExamTierCutoffs(), len(a.examTierCutoffs))
				if len(a.examTierCutoffs) == 0 {
					smallEmptyState(p, locales.ExamCutoffsEmpty())
				} else {
					listCard(p, func() {
						for idx, cutoff := range a.examTierCutoffs {
							if idx > 0 {
								rule()
							}
							ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(t.Space(2)), s.MinHeight(t.Space(10)), s.Padding(t.Space(2), t.Space(4))).Children(func() {
								ui.Text(a.tierName(cutoff.TierKey)).Style(s.MinWidth(116), s.FontWeight(500), s.SingleLine(true))
								ui.Text(a.trackName(cutoff.Track, cutoff.Track)).Style(s.Grow(1), s.SingleLine(true), s.TextColor(p.muted))
								ui.Text(formatDecimal(cutoff.Cutoff, 1)).Style(s.FontFeatures("tnum"), s.FontWeight(500), s.Width(t.Space(14)), s.TextAlign(s.End))
							})
						}
					})
				}
				sectionHeading(p, locales.ExamCutoffImpact(), len(a.examCutoffImpacts))
				if len(a.examCutoffImpacts) == 0 {
					smallEmptyState(p, locales.ExamCutoffsEmpty())
				} else {
					sortedImpacts := append([]store.ExamCutoffImpact(nil), a.examCutoffImpacts...)
					sort.SliceStable(sortedImpacts, func(i, j int) bool {
						ri, rj := subjectSortRank(sortedImpacts[i].Subject), subjectSortRank(sortedImpacts[j].Subject)
						if ri != rj {
							return ri < rj
						}
						if sortedImpacts[i].Subject != sortedImpacts[j].Subject {
							return sortedImpacts[i].Subject < sortedImpacts[j].Subject
						}
						return sortedImpacts[i].Track < sortedImpacts[j].Track
					})
					listCard(p, func() {
						for idx, impact := range sortedImpacts {
							if idx > 0 {
								rule()
							}
							ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(t.Space(2)), s.MinHeight(t.Space(10)), s.Padding(t.Space(2), t.Space(4))).Children(func() {
								ui.Text(a.subjectName(impact.Subject, impact.Subject)).Style(s.Width(t.Space(24)), s.FontWeight(500), s.SingleLine(true))
								ui.Text(a.trackName(impact.Track, impact.Track)).Style(s.Grow(1), s.SingleLine(true), s.TextColor(p.muted))
								ui.Text(formatDecimal(impact.Cutoff, 1)).Style(s.FontFeatures("tnum"), s.Width(t.Space(14)), s.TextAlign(s.End))
								ui.Textf(locales.ExamCutoffImpactRate(), formatInt(impact.Reached),
									formatInt(impact.Rostered), formatPercent(impact.ReachedRatio)).
									Style(s.FontFeatures("tnum"), s.TextColor(p.inkSecondary), s.MinWidth(188), s.TextAlign(s.End))
							})
						}
					})
				}
			})
		})
	})
}

func (a *app) examTargetsTab(p uiPalette) {
	a.ensureSignals()
	t := p.theme
	hasWalking := len(a.examWalkingTargets) > 0
	if !hasWalking {
		a.examTargetsScope = 0
	} else if a.examTargetsScope < 0 || a.examTargetsScope > 1 {
		a.examTargetsScope = 0
	}
	ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinHeight(0), s.Gap(t.Space(2))).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.MinHeight(controlHeight(t)), s.Wrap(true), s.Align(s.Center), s.Gap(t.Space(2))).Children(func() {
			if hasWalking {
				segmentedField(&a.examTargetsScope, []string{
					locales.ExamTargetsAdminScope(),
					fmt.Sprintf(locales.ExamTargetsWalkingScope(), formatInt(len(a.examWalkingTargets))),
				}, locales.SidebarExamSubTargets(), a.bump).Key("exam-targets-scope")
			}
			ui.Spacer()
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
		if hasWalking && a.examTargetsScope == 1 {
			pageScroll(p, "exam-targets-walking-scroll", a.scrollState("exam-targets-walking"), func() {
				panel(p).Style(s.Width(s.Fill), s.Padding(t.Space(3), t.Space(4)), s.Gap(t.Space(2))).Children(func() {
					ui.Column().Style(s.Width(s.Fill), s.Gap(0)).Dividers(s.Rule{Width: 1, Color: p.border}).Children(func() {
						for _, wt := range a.examWalkingTargets {
							wt := wt
							ptr := a.examWalkingTargetDrafts[wt.TeachingGroupID]
							if ptr == nil {
								v := wt.EffectiveTarget
								ptr = &v
								a.examWalkingTargetDrafts[wt.TeachingGroupID] = ptr
							}
							ui.Row().Key("walk-target-"+strconv.FormatInt(wt.TeachingGroupID, 10)).Style(s.Width(s.Fill), s.Align(s.Center), s.Wrap(true), s.Gap(t.Space(2)), s.Padding(t.Space(1.5), 0)).Children(func() {
								ui.Text(wt.TeachingGroupName).Style(s.FontSize(bodySize(t)), s.FontWeight(500), s.TextColor(p.ink), s.Width(140))
								badge(p, a.subjectName(wt.Subject, wt.Subject), toneAccent)
								if wt.Teachers != "" {
									ui.Text(wt.Teachers).Style(s.FontSize(captionSize(t)), s.TextColor(p.inkSecondary))
								}
								badge(p, fmt.Sprintf(locales.ExamWalkingTargetRoster(), formatInt(wt.RosterCount)), toneNeutral)
								ui.Spacer()
								ui.Box().Style(s.Width(84)).Children(func() {
									compactTargetNumberInput(p, ptr, 0, 1000, wt.TeachingGroupName, a.examAssessment.Archived, a.bumpDirty)
								})
								if wt.OverrideTarget != nil && !a.examAssessment.Archived {
									plainButton(locales.ExamWalkingTargetReset()).OnClick(func() {
										a.resetExamWalkingTarget(wt.TeachingGroupID)
										a.bump()
									})
								}
							})
						}
					})
				})
			})
			return
		}
		if len(a.examClasses) == 0 || len(a.examTierKeys) == 0 {
			emptyState(p, iconBaseline, locales.ExamTargetsEmpty(), locales.ExamTargetsEmptyHint(), func() {
				if len(a.examClasses) == 0 {
					labelledButton(locales.NavCohorts(), iconCohort, true).OnClick(func() {
						a.openBaseDataTabForPage(pageCohorts)
						a.bump()
					})
				} else if !a.examAssessment.Archived {
					labelledButton(locales.ExamOpsGoToOps(), iconArrowRight, true).OnClick(func() {
						a.examTab = examTabOps
						a.bump()
					})
				}
			})
			return
		}
		columns := []ui.TableColumn{{
			Title:  locales.ColumnClass(),
			Width:  tableColWidth(t.Space(22), locales.ColumnClass(), "高三(12)班", 0),
			Fixed:  true,
			Frozen: true,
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
		tableSurface(p, func() {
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
			}).RowHeight(tableRowHeight(t)).KeepScrollbars(true).Label(locales.SidebarExamSubTargets()).Style(s.Grow(1), s.Shrink(1), s.MinHeight(0), s.Width(s.Fill), s.Height(s.Fill))
		})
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
	case "zero_class_target":
		return fmt.Sprintf(locales.ExamIssueZeroClassTarget(), issue.ClassName, a.tierName(issue.TierKey))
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
			ui.Text(locales.ExamPrepTitle()).Style(s.FontSize(titleSize(t)), s.FontWeight(500), s.Grow(1)).
				Role(ui.RoleHeading).Level(1)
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
		pageScroll(p, "exam-prep-scroll", a.scrollState("exam-prep"), func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(0)).Children(func() {
				steps := []struct {
					Kind  string
					Title string
					Count int
				}{
					{importer.KindScores, locales.ExamTabScores(), a.examPrep.Scores},
					{importer.KindCutoffs, locales.ExamTabCutoffs(), a.examPrep.Cutoffs},
					{importer.KindTargets, locales.ExamTabTargets(), a.examPrep.Targets},
				}
				for _, step := range steps {
					step := step
					rule()
					ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(t.Space(3)), s.Padding(t.Space(3), 0)).Children(func() {
						ui.Text(step.Title).Style(s.FontSize(bodySize(t)), s.FontWeight(600), s.Grow(1), s.MinWidth(0))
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
	case importer.KindScores:
		return examTabScores
	case importer.KindCutoffs:
		return examTabCutoffs
	case importer.KindTargets:
		return examTabTargets
	default:
		return examTabOps
	}
}

func (a *app) newExamModal(p uiPalette) {
	t := p.theme
	modal(&a.newExamOpen, modalProps{
		Key:         "new-exam",
		Title:       locales.ExamNewTitle(),
		Width:       680,
		OkText:      locales.ExamCreate(),
		CancelText:  locales.PlanCancel(),
		ScrollState: a.scrollState("modal-new-exam"),
		OnOk: func() {
			a.createExam()
			a.bump()
		},
		OnClose: func() {
			a.examError = ""
			a.bump()
		},
	}, func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space(4)), s.Padding(0, 0, t.Space(3), 0)).Children(func() {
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
			ui.Column().Style(s.Gap(t.Space(2))).Children(func() {
				ui.Text(locales.ExamCohorts()).Style(s.FontSize(bodySize(t)), s.FontWeight(s.Medium), s.TextColor(p.ink))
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
								if !subject.Enabled || !subject.HasExam {
									continue
								}
								subject := subject
								val := marks[subject.Key]
								if val == 0 {
									val = subject.FullMark
									marks[subject.Key] = val
								}
								ui.Column().Key(fmt.Sprintf("new-exam-mark-%d-%s", cohort.ID, subject.Key)).Style(s.Width(t.Space(36)), s.Gap(t.Space(1))).Children(func() {
									ui.Text(a.subjectName(subject.Key, subject.Name)).
										Style(s.FontSize(captionSize(t)), s.FontWeight(s.Medium), s.TextColor(p.inkSecondary), s.SingleLine(true))
									numberField(&val, 0.1, 10000, 1,
										a.subjectName(subject.Key, subject.Name), func() {
											marks[subject.Key] = val
										})
								})
							}
						})
					})
				}
			})
			if a.examError != "" {
				notice(p, noticeDanger, a.examError)
			}
		})
	})
}
