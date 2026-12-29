package main

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"tally/internal/store"
	"tally/locales"
)

// analysisPage 教学数据多维分析工作台（教师趋势、班级趋势、学科对比、学生跟踪、考核对比）。
func (a *app) analysisPage(p uiPalette) {
	t := p.theme
	ctx := context.Background()

	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Gap(t.Space(3))).Children(func() {
		cohort := a.selectedCohort()
		var actions func()
		if cohort != nil {
			actions = func() {
				labelledButton(locales.AnalysisExport(), iconExport, false).OnClick(func() {
					a.chooseAnalysisExport()
				})
			}
		}

		// 顶栏：标题 + 视图操作 + 导出按钮
		pageHeading(p, locales.NavAnalysis(), "", actions)

		if cohort == nil {
			emptyState(p, iconCohort, locales.CohortEmptyActive(), locales.CohortEmptyActiveHint(), func() {
				labelledButton(locales.CohortCreate(), iconPlus, true).OnClick(func() {
					a.openNewCohort()
					a.bump()
				})
			})
			return
		}

		// 消息通知
		if a.analysisError != "" {
			notice(p, noticeDanger, a.analysisError)
		}
		if a.analysisMessage != "" {
			notice(p, noticeSuccess, a.analysisMessage)
		}

		// 维度切换卡
		tabLabels := []string{
			locales.AnalysisTabTeacherTrend(),
			locales.AnalysisTabClassTrend(),
			locales.AnalysisTabSubjectComparison(),
			locales.AnalysisTabStudentTrack(),
			locales.AnalysisTabAssessmentComparison(),
		}
		nextTab := a.analysisTabIndex
		tabBar(p, "analysis-dimension-tabs", &nextTab, tabLabels, locales.NavAnalysis(), func() {
			if nextTab != a.analysisTabIndex {
				a.analysisTabIndex = nextTab
				a.reloadAnalysis(ctx)
				a.bump()
			}
		})

		// 过滤工具栏
		a.analysisFilterBar(p)

		// 主内容区（带滚动）
		pageScroll(p, "analysis-scroll", a.scrollState("analysis"), func() {
			ui.Column().Style(style.Width(style.Fill), style.Gap(t.Space(6))).Children(func() {
				switch a.analysisTabIndex {
				case 0:
					a.analysisTeacherTrendTab(p)
				case 1:
					a.analysisClassTrendTab(p)
				case 2:
					a.analysisSubjectComparisonTab(p)
				case 3:
					a.analysisStudentTrackTab(p)
				case 4:
					a.analysisAssessmentComparisonTab(p)
				}
			})
		})
	})
}

func (a *app) analysisFilterBar(p uiPalette) {
	t := p.theme
	ctx := context.Background()

	ui.Row().Style(style.Wrap(true), style.Align(style.Center), style.Gap(t.Space(3)), style.Padding(t.Space(2), 0)).Children(func() {
		if len(a.cohorts) > 0 {
			st := a.analysisState()
			allGradesLabel := locales.ExamListGradeAll()
			cohortOptions := make([]string, 0, len(a.cohorts)+1)
			cohortByLabel := make(map[string]int64, len(a.cohorts))
			if a.analysisTabIndex == 4 {
				cohortOptions = append(cohortOptions, allGradesLabel)
			}
			currentCohort := ""
			cur := a.selectedCohort()
			for _, co := range a.cohorts {
				lbl := a.cohortName(co.EnrollmentYear)
				cohortOptions = append(cohortOptions, lbl)
				cohortByLabel[lbl] = co.ID
				if cur != nil && co.ID == cur.ID {
					currentCohort = lbl
				}
			}
			if a.analysisTabIndex == 4 && st.comparisonAllCohorts {
				currentCohort = allGradesLabel
			}
			nextCohort := currentCohort
			selectField("analysis-filter-cohort", &nextCohort, cohortOptions, locales.AnalysisCohortLabel(), func() {
				if nextCohort != currentCohort {
					if a.analysisTabIndex == 4 && nextCohort == allGradesLabel {
						st.comparisonAllCohorts = true
						st.comparisonScopeExplicit = true
						a.analysisComparisonAssessmentIDs = map[int64]bool{}
						a.reloadAnalysis(ctx)
						a.bump()
						return
					}
					if id, ok := cohortByLabel[nextCohort]; ok {
						if a.analysisTabIndex == 4 {
							st.comparisonAllCohorts = false
							st.comparisonScopeExplicit = true
							a.analysisComparisonAssessmentIDs = map[int64]bool{}
						}
						a.switchWorkspaceCohort(id)
						a.reloadAnalysis(ctx)
						a.bump()
					}
				}
			}).Style(style.Width(t.Space(40)))
		}

		switch a.analysisTabIndex {
		case 0:
			// 教师筛选
			teacherNames := a.uniqueTeacherNames()
			if len(teacherNames) == 0 {
				placeholder := locales.AnalysisFilterTeacher()
				selectField("analysis-filter-teacher", &placeholder, nil, locales.AnalysisFilterTeacher()).Style(style.Width(t.Space(40)))
			} else {
				currentTeacher := a.analysisTeacherName
				hasCurrent := false
				for _, name := range teacherNames {
					if name == currentTeacher {
						hasCurrent = true
						break
					}
				}
				if !hasCurrent {
					currentTeacher = locales.AnalysisFilterTeacher()
				}
				nextTeacher := currentTeacher
				selectField("analysis-filter-teacher", &nextTeacher, teacherNames, locales.AnalysisFilterTeacher(), func() {
					if nextTeacher != currentTeacher && nextTeacher != a.analysisTeacherName {
						a.analysisTeacherName = nextTeacher
						a.reloadAnalysis(ctx)
						a.bump()
					}
				}).Style(style.Width(t.Space(40)))
			}

		case 1:
			// 班级筛选
			classNames := make([]string, 0, len(a.classes))
			classMap := map[string]int64{}
			for _, cls := range a.classes {
				classNames = append(classNames, cls.Name)
				classMap[cls.Name] = cls.ID
			}
			if len(classNames) == 0 {
				placeholder := locales.AnalysisFilterClass()
				selectField("analysis-filter-class", &placeholder, nil, locales.AnalysisFilterClass()).Style(style.Width(t.Space(40)))
			} else {
				currentName := ""
				for _, cls := range a.classes {
					if cls.ID == a.analysisClassID {
						currentName = cls.Name
						break
					}
				}
				if currentName == "" {
					currentName = locales.AnalysisFilterClass()
				}
				nextClass := currentName
				selectField("analysis-filter-class", &nextClass, classNames, locales.AnalysisFilterClass(), func() {
					if id, ok := classMap[nextClass]; ok && nextClass != currentName {
						a.analysisClassID = id
						a.reloadAnalysis(ctx)
						a.bump()
					}
				}).Style(style.Width(t.Space(40)))
			}

		case 2:
			// 学科对比筛选：选本次考核 + 学科
			a.analysisAssessmentSelect(p)

			subjectKeys := a.allSubjectKeys()
			subjectLabels := []string{locales.AnalysisAllSubjects()}
			for _, s := range subjectKeys {
				subjectLabels = append(subjectLabels, a.subjectName(s, s))
			}
			currentLabel := locales.AnalysisAllSubjects()
			if a.analysisSubject != "" {
				currentLabel = a.subjectName(a.analysisSubject, a.analysisSubject)
			}
			nextSubject := currentLabel
			selectField("analysis-filter-subject", &nextSubject, subjectLabels, locales.AnalysisFilterSubject(), func() {
				if nextSubject != currentLabel {
					if nextSubject == locales.AnalysisAllSubjects() {
						a.analysisSubject = ""
					} else {
						for _, s := range subjectKeys {
							if a.subjectName(s, s) == nextSubject {
								a.analysisSubject = s
								break
							}
						}
					}
					a.reloadAnalysis(ctx)
					a.bump()
				}
			}).Style(style.Width(t.Space(40)))

		case 3:
			// 学生追踪筛选（支持全量学生输入搜索）
			students := a.analysisState().allStudents
			if len(students) == 0 {
				students = a.students
			}
			studentNames := make([]string, 0, len(students))
			studentMap := map[string]int64{}
			formatStudentOpt := func(name, studentNo, className string) string {
				qual := strings.TrimSpace(strings.TrimSpace(studentNo) + " " + strings.TrimSpace(className))
				if qual == "" {
					return name
				}
				return fmt.Sprintf(locales.LabelQualifier(), name, qual)
			}
			for _, s := range students {
				lbl := formatStudentOpt(s.Name, s.StudentNo, s.ClassName)
				studentNames = append(studentNames, lbl)
				studentMap[lbl] = s.ID
			}
			currentLabel := ""
			for _, s := range students {
				if s.ID == a.analysisStudentID {
					currentLabel = formatStudentOpt(s.Name, s.StudentNo, s.ClassName)
					break
				}
			}
			if len(studentNames) == 0 {
				empty := locales.AnalysisFilterStudent()
				selectField("analysis-filter-student", &empty, nil, locales.AnalysisFilterStudent()).Style(style.Width(t.Space(56)))
			} else {
				nextStudent := currentLabel
				comboboxField("analysis-filter-student", &nextStudent, studentNames, locales.AnalysisFilterStudent(), func() {
					if nextStudent != currentLabel {
						if id, ok := studentMap[nextStudent]; ok {
							a.analysisStudentID = id
							a.reloadAnalysis(ctx)
							a.bump()
						}
					}
				}).Style(style.Width(t.Space(60)))
			}
		}
	})
}

// -------------------------------------------------------------
// Tab 0: 教师趋势
// -------------------------------------------------------------
func (a *app) analysisTeacherTrendTab(p uiPalette) {
	t := p.theme
	res := a.analysisTeacherResult

	if res.TeacherName == "" {
		emptyState(p, iconAnalysis, locales.AnalysisTabTeacherTrend(), locales.AnalysisSelectTargetHint(), nil)
		return
	}

	if res.HasMultiplePlans {
		notice(p, noticeWarning, locales.AnalysisPlanDifferent())
	}
	if len(res.Points) < 2 {
		notice(p, noticeInfo, locales.AnalysisNeedMoreExams())
	}

	// 概览指标
	sectionRule(p, func() {
		sectionHeading(p, res.TeacherName+" · "+a.subjectName(res.Subject, res.Subject), -1)
		ui.Row().Style(style.Wrap(true), style.Gap(t.Space(8))).Children(func() {
			a.analysisMetric(p, locales.AnalysisLatestScore(), formatScore(res.LatestPersonalScore))
			a.analysisMetric(p, locales.AnalysisAvgScore(), formatScore(res.AveragePersonalScore))
			a.analysisMetric(p, locales.AnalysisExamsCount(), formatInt(len(res.Points)))
		})
	})

	// 柱状图对比（仅在有 2 场及以上考试时绘制趋势图）
	if len(res.Points) >= 2 {
		sectionRule(p, func() {
			sectionHeading(p, locales.AnalysisTabTeacherTrend(), -1)
			items := make([]analysisBarItem, 0, len(res.Points))
			for _, pt := range res.Points {
				items = append(items, analysisBarItem{
					label:   a.shortExamChartLabel(a.stageName(pt.GradeLevel), pt.ExamName),
					tooltip: pt.ExamName,
					value:   pt.PersonalScore,
				})
			}
			a.analysisBars(p, items, res.AveragePersonalScore)
		})
	}

	// 历次明细列表
	sectionRule(p, func() {
		sectionHeading(p, locales.AnalysisHistoryDetails(), -1)
		listCard(p, func() {
			for _, pt := range res.Points {
				pt := pt
				ui.Column().Style(style.Width(style.Fill), style.Padding(t.Space(3), t.Space(4)), style.Gap(t.Space(2))).Children(func() {
					ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(t.Space(3))).Children(func() {
						ui.Text(pt.ExamName).Style(style.FontSize(bodySize(t)), style.FontWeight(600), style.Grow(1), style.Shrink(1), style.MinWidth(0), style.SingleLine(true)).Tooltip(pt.ExamName)
						ui.Text(pt.ExamDate).Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.FontFeatures("tnum"), style.NoShrink(true))
						ui.Textf(locales.AnalysisScorePoints(), formatScore(pt.PersonalScore)).
							Style(style.FontSize(bodySize(t)), style.FontWeight(600), style.FontFeatures("tnum"), style.NoShrink(true))
					})
					rows := append([]store.TeacherTrendRow(nil), pt.Rows...)
					sort.SliceStable(rows, func(i, j int) bool {
						ri, rj := subjectSortRank(rows[i].Subject), subjectSortRank(rows[j].Subject)
						if ri != rj {
							return ri < rj
						}
						return rows[i].ClassName < rows[j].ClassName
					})
					for _, r := range rows {
						r := r
						groupTitle := strings.TrimSpace(r.ClassName + " " + a.subjectName(r.Subject, r.Subject))
						ui.Column().Style(style.Width(style.Fill), style.Gap(t.Space(1)), style.Padding(t.Space(1), 0)).Children(func() {
							ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(t.Space(2))).Children(func() {
								ui.Text(dashOr(groupTitle)).Style(style.FontSize(bodySize(t)), style.FontWeight(500), style.Grow(1), style.Shrink(1), style.MinWidth(0), style.SingleLine(true)).Tooltip(groupTitle)
								ui.Textf("%s %s", locales.AnalysisRank(), formatRank(r.Rank)).
									Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.FontFeatures("tnum"), style.NoShrink(true))
								ui.Textf("%s %s", locales.AnalysisTier(), levelLabel(r.TierIndex)).
									Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.FontFeatures("tnum"), style.NoShrink(true))
								ui.Text(formatScore(r.Total)).Style(style.FontSize(bodySize(t)), style.FontFeatures("tnum"), style.FontWeight(600), style.NoShrink(true))
							})
							ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Align(style.Center), style.Gap(t.Space(3))).Children(func() {
								ui.Textf("%s %s", locales.AnalysisClassAvg(), formatScore(r.ClassAverage)).
									Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.FontFeatures("tnum"))
								if r.BaselineRatio > 0 {
									ui.Textf("%s %s", locales.AnalysisBaselineRatio(), formatBaselineRatio(r.BaselineRatio)).
										Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.FontFeatures("tnum"))
								}
								ui.Textf("%s %s", locales.AnalysisImprovementScore(), formatScore(r.ImprovementScore)).
									Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.FontFeatures("tnum"))
								ui.Textf("%s %s", locales.AnalysisPassScore(), formatScore(r.PassRateScore)).
									Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.FontFeatures("tnum"))
								ui.Textf("%s %s", locales.AnalysisCompletionScore(), formatScore(r.CompletionScore)).
									Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.FontFeatures("tnum"))
							})
						})
					}
				})
			}
		})
	})
}

// -------------------------------------------------------------
// Tab 1: 班级趋势
// -------------------------------------------------------------
func (a *app) analysisClassTrendTab(p uiPalette) {
	t := p.theme
	res := a.analysisClassResult

	if res.ClassName == "" {
		emptyState(p, iconAnalysis, locales.AnalysisTabClassTrend(), locales.AnalysisSelectTargetHint(), nil)
		return
	}

	if len(res.Points) < 2 {
		notice(p, noticeInfo, locales.AnalysisNeedMoreExams())
	}

	// 概览指标
	sectionRule(p, func() {
		sectionHeading(p, res.ClassName, -1)
		ui.Row().Style(style.Wrap(true), style.Gap(t.Space(8))).Children(func() {
			a.analysisMetric(p, locales.AnalysisCompletionScore(), formatScore(res.AverageCompletionScore))
			a.analysisMetric(p, locales.AnalysisExamsCount(), formatInt(len(res.Points)))
		})
	})

	// 柱状图对比（完成率，仅 2 场及以上考试时绘制）
	if len(res.Points) >= 2 {
		sectionRule(p, func() {
			sectionHeading(p, locales.AnalysisCompletionScore(), -1)
			items := make([]analysisBarItem, 0, len(res.Points))
			for _, pt := range res.Points {
				items = append(items, analysisBarItem{
					label:   a.shortExamChartLabel("", pt.ExamName),
					tooltip: pt.ExamName,
					value:   pt.CompletionScore,
				})
			}
			a.analysisBars(p, items, res.AverageCompletionScore)
		})
	}

	// 历次学科表现
	sectionRule(p, func() {
		sectionHeading(p, locales.AnalysisHistoryDetails(), -1)
		listCard(p, func() {
			for _, pt := range res.Points {
				pt := pt
				rows := append([]store.ClassTrendRow(nil), pt.Rows...)
				sort.SliceStable(rows, func(i, j int) bool {
					ri, rj := subjectSortRank(rows[i].Subject), subjectSortRank(rows[j].Subject)
					if ri != rj {
						return ri < rj
					}
					return rows[i].Subject < rows[j].Subject
				})
				ui.Column().Style(style.Width(style.Fill), style.Padding(t.Space(3), t.Space(4)), style.Gap(t.Space(2))).Children(func() {
					ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(t.Space(3))).Children(func() {
						ui.Text(pt.ExamName).Style(style.FontSize(bodySize(t)), style.FontWeight(600), style.Grow(1), style.Shrink(1), style.MinWidth(0), style.SingleLine(true)).Tooltip(pt.ExamName)
						ui.Text(pt.ExamDate).Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.FontFeatures("tnum"), style.NoShrink(true))
						ui.Textf("%s %s", locales.AnalysisCompletionScore(), formatScore(pt.CompletionScore)).
							Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.FontFeatures("tnum"), style.NoShrink(true))
					})
					for _, r := range rows {
						r := r
						teachers := strings.Join(r.TeacherNames, locales.ListSeparator())
						subjectText := a.subjectName(r.Subject, r.Subject)
						ui.Column().Style(style.Width(style.Fill), style.Gap(t.Space(1)), style.Padding(t.Space(1), 0)).Children(func() {
							ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(t.Space(2))).Children(func() {
								ui.Text(dashOr(subjectText)).Style(style.FontSize(bodySize(t)), style.FontWeight(500), style.NoShrink(true), style.SingleLine(true)).Tooltip(subjectText)
								ui.Text(dashOr(teachers)).Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.Grow(1), style.Shrink(1), style.MinWidth(0), style.SingleLine(true)).Tooltip(teachers)
								ui.Textf("%s %s", locales.AnalysisRank(), formatRank(r.Rank)).
									Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.FontFeatures("tnum"), style.NoShrink(true))
								ui.Text(formatScore(r.Total)).Style(style.FontSize(bodySize(t)), style.FontFeatures("tnum"), style.FontWeight(600), style.NoShrink(true))
							})
							ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Align(style.Center), style.Gap(t.Space(3))).Children(func() {
								ui.Textf("%s %s", locales.AnalysisClassAvg(), formatScore(r.ClassAverage)).
									Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.FontFeatures("tnum"))
								if r.BaselineRatio > 0 {
									ui.Textf("%s %s", locales.AnalysisBaselineRatio(), formatBaselineRatio(r.BaselineRatio)).
										Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.FontFeatures("tnum"))
								}
								ui.Textf("%s %s", locales.AnalysisImprovementScore(), formatScore(r.ImprovementScore)).
									Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.FontFeatures("tnum"))
								ui.Textf("%s %s", locales.AnalysisPassScore(), formatScore(r.PassRateScore)).
									Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.FontFeatures("tnum"))
							})
						})
					}
				})
			}
		})
	})
}

// -------------------------------------------------------------
// Tab 2: 学科对比
// -------------------------------------------------------------
func (a *app) analysisSubjectComparisonTab(p uiPalette) {
	t := p.theme
	res := a.analysisSubjectResult

	if res.GroupCount == 0 {
		emptyState(p, iconAnalysis, locales.AnalysisTabSubjectComparison(), locales.AssessmentNoResultsHint(), nil)
		return
	}

	// 概览指标
	sectionRule(p, func() {
		subjTitle := locales.AnalysisAllSubjects()
		if res.Subject != "" {
			subjTitle = a.subjectName(res.Subject, res.Subject)
		}
		sectionHeading(p, res.ExamName+" · "+subjTitle, -1)
		ui.Row().Style(style.Wrap(true), style.Gap(t.Space(8))).Children(func() {
			a.analysisMetric(p, locales.AnalysisGroupCount(), formatInt(res.GroupCount))
			a.analysisMetric(p, locales.AnalysisAverageScore(), formatScore(res.AverageScore))
			a.analysisMetric(p, locales.AnalysisAverageImprovement(), formatScore(res.AverageImprovement))
			a.analysisMetric(p, locales.AnalysisAvgPassScore(), formatScore(res.AveragePassRate))
		})
		if len(res.TierIndexCounts) > 0 {
			tierKeys := make([]int, 0, len(res.TierIndexCounts))
			for idx := range res.TierIndexCounts {
				tierKeys = append(tierKeys, idx)
			}
			sort.Ints(tierKeys)
			ui.Row().Style(style.Wrap(true), style.Gap(t.Space(2))).Children(func() {
				for _, idx := range tierKeys {
					count := res.TierIndexCounts[idx]
					badge(p, fmt.Sprintf(locales.LabelQualifier(), levelLabel(idx), formatInt(count)), toneNeutral)
				}
			})
		}
	})

	groups := append([]store.SubjectComparisonGroup(nil), res.Groups...)
	if res.Subject == "" {
		sort.SliceStable(groups, func(i, j int) bool {
			ri, rj := subjectSortRank(groups[i].Subject), subjectSortRank(groups[j].Subject)
			if ri != rj {
				return ri < rj
			}
			if groups[i].Subject != groups[j].Subject {
				return groups[i].Subject < groups[j].Subject
			}
			if groups[i].Rank != groups[j].Rank {
				return groups[i].Rank < groups[j].Rank
			}
			return groups[i].ClassName < groups[j].ClassName
		})
	}

	// 柱状图横向对比
	sectionRule(p, func() {
		sectionHeading(p, locales.AnalysisByClass(), -1)
		items := make([]analysisBarItem, 0, len(groups))
		for _, g := range groups {
			lbl := g.ClassName
			if res.Subject == "" {
				parts := []string{g.ClassName}
				if g.Subject != "" {
					parts = append(parts, a.subjectName(g.Subject, g.Subject))
				}
				if len(g.TeacherNames) > 0 {
					parts = append(parts, g.TeacherNames[0])
				}
				lbl = strings.Join(parts, " · ")
			}
			items = append(items, analysisBarItem{
				label:   lbl,
				tooltip: lbl,
				value:   g.Total,
			})
		}
		a.analysisBars(p, items, res.AverageScore)
	})

	// 详细排名列表（两行结构：主行展示排名/班级/教师/总分，次行 Wrap 展示指标明细）
	sectionRule(p, func() {
		sectionHeading(p, locales.AnalysisRankings(), -1)
		listCard(p, func() {
			for _, g := range groups {
				g := g
				teachers := strings.Join(g.TeacherNames, locales.ListSeparator())
				ui.Column().Style(style.Width(style.Fill), style.Padding(t.Space(3), t.Space(4)), style.Gap(t.Space(1))).Children(func() {
					ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(t.Space(3))).Children(func() {
						ui.Text("#"+formatRank(g.Rank)).Style(style.FontSize(bodySize(t)), style.FontWeight(600), style.FontFeatures("tnum"), style.MinWidth(t.Space(10)), style.NoShrink(true))
						if res.Subject == "" && g.Subject != "" {
							badge(p, a.subjectName(g.Subject, g.Subject), toneNeutral)
						}
						ui.Text(dashOr(g.ClassName)).Style(style.FontSize(bodySize(t)), style.FontWeight(500), style.SingleLine(true), style.NoShrink(true)).Tooltip(g.ClassName)
						ui.Text(dashOr(teachers)).Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.Grow(1), style.Shrink(1), style.MinWidth(0), style.SingleLine(true)).Tooltip(teachers)
						ui.Text(formatScore(g.Total)).Style(style.FontSize(bodySize(t)), style.FontFeatures("tnum"), style.FontWeight(600), style.NoShrink(true))
						ui.Text(a.analysisDelta(g.Total, res.AverageScore)).Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.FontFeatures("tnum"), style.MinWidth(t.Space(12)), style.TextAlign(style.End), style.NoShrink(true))
					})
					ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Align(style.Center), style.Gap(t.Space(3))).Children(func() {
						ui.Textf("%s %s", locales.AnalysisClassAvg(), formatScore(g.ClassAverage)).
							Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.FontFeatures("tnum"))
						if g.BaselineRatio > 0 {
							ui.Textf("%s %s", locales.AnalysisBaselineRatio(), formatBaselineRatio(g.BaselineRatio)).
								Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.FontFeatures("tnum"))
						}
						ui.Textf("%s %s", locales.AnalysisPassScore(), formatScore(g.PassRateScore)).
							Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.FontFeatures("tnum"))
						ui.Textf("%s %s", locales.AnalysisCompletionScore(), formatScore(g.CompletionScore)).
							Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.FontFeatures("tnum"))
					})
				})
			}
		})
	})
}

// -------------------------------------------------------------
// Tab 3: 学生跟踪
// -------------------------------------------------------------
func (a *app) analysisStudentTrackTab(p uiPalette) {
	t := p.theme
	res := a.analysisStudentResult

	if res.StudentName == "" {
		emptyState(p, iconStudents, locales.AnalysisTabStudentTrack(), locales.AnalysisSelectTargetHint(), nil)
		return
	}

	if len(res.Points) == 0 {
		emptyState(p, iconStudents, locales.AnalysisTabStudentTrack(), locales.AnalysisNoStudentData(), nil)
		return
	}

	// 概览信息
	sectionRule(p, func() {
		trackLabel := a.trackName(res.Track, res.Track)
		ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Align(style.Center), style.Gap(t.Space(2))).Children(func() {
			title := res.StudentName
			if res.StudentNo != "" {
				title = fmt.Sprintf(locales.LabelQualifier(), res.StudentName, res.StudentNo)
			}
			ui.Text(title).Style(style.FontSize(sectionSize(t)), style.FontWeight(500), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
			if res.ClassName != "" {
				badge(p, res.ClassName, toneNeutral)
			}
			if trackLabel != "" {
				badge(p, trackLabel, toneNeutral)
			}
		})
		ui.Row().Style(style.Wrap(true), style.Gap(t.Space(8))).Children(func() {
			a.analysisMetric(p, locales.AnalysisExamsCount(), formatInt(len(res.Points)))
			lastPt := res.Points[len(res.Points)-1]
			a.analysisMetric(p, locales.AnalysisStudentScore(), formatScore(lastPt.TotalScore))
			a.analysisMetric(p, locales.AnalysisGradeRank(), formatRankOf(lastPt.GradeRank, lastPt.TotalStudents))
		})
	})

	// 柱状图：总分变化（2 场及以上考试时绘制）
	if len(res.Points) >= 2 {
		sectionRule(p, func() {
			sectionHeading(p, locales.AnalysisStudentScore(), -1)
			items := make([]analysisBarItem, 0, len(res.Points))
			overall := 0.0
			for _, pt := range res.Points {
				items = append(items, analysisBarItem{
					label:   a.shortExamChartLabel(a.stageName(pt.PhaseAtExam), pt.ExamName),
					tooltip: pt.ExamName,
					value:   pt.TotalScore,
				})
				overall += pt.TotalScore
			}
			if len(res.Points) > 0 {
				overall /= float64(len(res.Points))
			}
			a.analysisBars(p, items, overall)
		})
	} else {
		notice(p, noticeInfo, locales.AnalysisSingleExamHint())
	}

	// 历次学科成绩列表
	sectionRule(p, func() {
		sectionHeading(p, locales.AnalysisHistoryDetails(), -1)
		listCard(p, func() {
			for _, pt := range res.Points {
				pt := pt
				ui.Column().Style(style.Width(style.Fill), style.Padding(t.Space(3), t.Space(4)), style.Gap(t.Space(1))).Children(func() {
					ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Align(style.Center), style.Gap(t.Space(3))).Children(func() {
						ui.Text(pt.ExamName).Style(style.FontSize(bodySize(t)), style.FontWeight(600), style.Grow(1), style.Shrink(1), style.MinWidth(0), style.SingleLine(true)).Tooltip(pt.ExamName)
						ui.Text(pt.ExamDate).Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.FontFeatures("tnum"), style.NoShrink(true))
						ui.Textf("%s %s", locales.AnalysisStudentScore(), formatScore(pt.TotalScore)).
							Style(style.FontSize(bodySize(t)), style.FontFeatures("tnum"), style.FontWeight(600), style.NoShrink(true))
						ui.Textf("%s %s", locales.AnalysisGradeRank(), formatRankOf(pt.GradeRank, pt.TotalStudents)).
							Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.FontFeatures("tnum"), style.NoShrink(true))
					})
					// 逐科小胶囊
					subjKeys := make([]string, 0, len(pt.Scores))
					for k := range pt.Scores {
						subjKeys = append(subjKeys, k)
					}
					sortSubjectCodes(subjKeys)
					ui.Row().Style(style.Wrap(true), style.Gap(t.Space(2))).Children(func() {
						for _, k := range subjKeys {
							sc := pt.Scores[k]
							ui.Box().Style(style.Padding(t.Space(1), t.Space(2)), style.Radius(t.Space(1)), style.Background(p.fill)).Children(func() {
								ui.Textf("%s %s", a.subjectName(k, k), formatScore(sc)).Style(style.FontSize(captionSize(t)), style.FontFeatures("tnum"))
							})
						}
					})
				})
			}
		})
	})
}

// -------------------------------------------------------------
// Tab 4: 考核对比
// -------------------------------------------------------------
func (a *app) analysisAssessmentComparisonTab(p uiPalette) {
	t := p.theme
	ctx := context.Background()
	res := a.analysisComparisonResult

	// 顶部多选框供用户勾选要对比的考核批次；若存在同名批次（如不同学年同届期中），附加学年学期消歧。
	pool := a.analysisComparisonAssessments()
	labelCounts := map[string]int{}
	for _, item := range pool {
		labelCounts[a.assessmentOverviewLabel(item)]++
	}
	sectionRule(p, func() {
		sectionHeading(p, locales.AnalysisSelectExamHint(), -1)
		ui.Row().Style(style.Wrap(true), style.Gap(t.Space(4))).Children(func() {
			for _, item := range pool {
				item := item
				checked := a.analysisComparisonAssessmentIDs[item.AssessmentID]
				label := a.assessmentOverviewLabel(item)
				if labelCounts[label] > 1 {
					ay := fmt.Sprintf("%d-%d", item.AcademicYearStart, item.AcademicYearStart+1)
					label = fmt.Sprintf("%s · %s %s", label, ay, a.semesterLabel(item.Term))
				}
				checkboxField(&checked, label, func() {
					if a.analysisComparisonAssessmentIDs == nil {
						a.analysisComparisonAssessmentIDs = map[int64]bool{}
					}
					a.analysisComparisonAssessmentIDs[item.AssessmentID] = checked
					a.reloadAnalysis(ctx)
					a.bump()
				})
			}
		})
	})

	if len(res.Items) < 2 {
		notice(p, noticeInfo, locales.AnalysisNeedMoreExams())
		return
	}

	if res.PlanDifferent {
		notice(p, noticeWarning, locales.AnalysisPlanDifferent())
	}

	// 并排卡片对比（支持多场考试自动换行，避免窄屏挤压溢出）
	sectionRule(p, func() {
		sectionHeading(p, locales.AnalysisTabAssessmentComparison(), -1)
		ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Gap(t.Space(4))).Children(func() {
			for _, item := range res.Items {
				item := item
				panel(p).Style(style.Grow(1), style.Shrink(1), style.MinWidth(t.Space(56)), style.Padding(t.Space(4)), style.Gap(t.Space(2))).Children(func() {
					ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(t.Space(2))).Children(func() {
						if item.CohortEntryYear > 0 {
							badge(p, a.cohortName(item.CohortEntryYear), toneAccent)
						}
						ui.Text(item.ExamName).Style(style.FontSize(sectionSize(t)), style.FontWeight(500), style.SingleLine(true), style.Grow(1), style.MinWidth(0), style.Shrink(1)).Tooltip(item.ExamName)
					})
					meta := item.ExamDate + " · " + item.AcademicYear + " " + a.semesterLabel(item.Semester)
					ui.Text(meta).Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.SingleLine(true), style.MinWidth(0), style.Shrink(1)).Tooltip(meta)
					rule()
					a.analysisMetric(p, locales.AnalysisTotalStudents(), formatInt(item.ParticipantCount))
					a.analysisMetric(p, locales.AnalysisGroupCount(), formatInt(item.GroupCount))
					a.analysisMetric(p, locales.AnalysisAverageScore(), formatScore(item.AverageScore))
					a.analysisMetric(p, locales.AnalysisAverageClass(), formatScore(item.AverageClass))
					a.analysisMetric(p, locales.AnalysisAverageImprovement(), formatScore(item.AverageImprovement))
					a.analysisMetric(p, locales.AnalysisPassTotal(), formatInt(item.PassTotal))
				})
			}
		})
	})
}

// -------------------------------------------------------------
// 辅助渲染方法
// -------------------------------------------------------------

func (a *app) uniqueTeacherNames() []string {
	set := map[string]bool{}
	for _, t := range a.teachers {
		if t.Name != "" {
			set[t.Name] = true
		}
	}
	sep := locales.ListSeparator()
	for _, row := range a.assessmentRows {
		decoded := decodeNames(row.TeacherNames)
		parts := strings.Split(decoded, sep)
		if sep != "、" {
			var expanded []string
			for _, part := range parts {
				expanded = append(expanded, strings.Split(part, "、")...)
			}
			parts = expanded
		}
		for _, name := range parts {
			name = strings.TrimSpace(name)
			if name != "" {
				set[name] = true
			}
		}
	}
	names := make([]string, 0, len(set))
	for n := range set {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

func (a *app) allSubjectKeys() []string {
	set := map[string]bool{}
	for _, s := range a.subjects {
		set[s.Key] = true
	}
	for _, r := range a.assessmentRows {
		if r.Subject != "" {
			set[r.Subject] = true
		}
	}
	keys := make([]string, 0, len(set))
	for k := range set {
		keys = append(keys, k)
	}
	sortSubjectCodes(keys)
	return keys
}

func (a *app) analysisAssessmentSelect(p uiPalette) {
	t := p.theme
	ctx := context.Background()
	cohortItems := a.analysisCohortAssessments()
	labelCounts := map[string]int{}
	for _, item := range cohortItems {
		labelCounts[a.assessmentOverviewLabel(item)]++
	}
	formatItemLabel := func(item store.AssessmentOverview) string {
		lbl := a.assessmentOverviewLabel(item)
		if labelCounts[lbl] > 1 {
			ay := fmt.Sprintf("%d-%d", item.AcademicYearStart, item.AcademicYearStart+1)
			lbl = fmt.Sprintf("%s · %s %s", lbl, ay, a.semesterLabel(item.Term))
		}
		return lbl
	}
	labels := make([]string, 0, len(cohortItems))
	chosen := ""
	for _, item := range cohortItems {
		label := formatItemLabel(item)
		labels = append(labels, label)
		if item.AssessmentID == a.selectedAssessmentID {
			chosen = label
		}
	}
	if len(labels) == 0 {
		empty := locales.AssessmentResultsSelect()
		selectField("analysis-results", &empty, nil, locales.AssessmentResultsSelect()).Style(style.Width(t.Space(72)))
		return
	}
	if chosen == "" {
		chosen = locales.AssessmentResultsSelect()
	}
	next := chosen
	selectField("analysis-results", &next, labels, locales.AssessmentResultsSelect(), func() {
		if next != chosen {
			for _, item := range cohortItems {
				if formatItemLabel(item) == next {
					a.selectAssessment(item.AssessmentID)
					a.reloadAnalysis(ctx)
					a.bump()
					break
				}
			}
		}
	}).Style(style.Width(t.Space(72)))
}

func (a *app) analysisMetric(p uiPalette, label, value string) {
	t := p.theme
	ui.Column().Style(style.Gap(t.Space(1)), style.MinWidth(t.Space(24))).Children(func() {
		ui.Text(label).Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.SingleLine(true))
		ui.Text(value).Style(style.FontSize(sectionSize(t)), style.FontWeight(600), style.FontFeatures("tnum"))
	})
}

type analysisBarItem struct {
	label   string
	tooltip string
	value   float64
}

func (a *app) analysisBars(p uiPalette, items []analysisBarItem, mean float64) {
	t := p.theme
	maxVal := mean
	for _, item := range items {
		if item.value > maxVal {
			maxVal = item.value
		}
	}
	ui.Column().Style(style.Width(style.Fill), style.Gap(t.Space(2))).Children(func() {
		for _, item := range items {
			value := item.value
			tip := item.tooltip
			if tip == "" {
				tip = item.label
			}
			width := float32(0)
			if maxVal > 0 && value > 0 {
				width = float32(value / maxVal * 100)
				if width > 100 {
					width = 100
				}
			}
			ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(t.Space(3))).Children(func() {
				ui.Text(dashOr(item.label)).Style(style.FontSize(bodySize(t)), style.Width(t.Space(40)), style.NoShrink(true), style.SingleLine(true)).Tooltip(tip)
				ui.Box().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Height(t.Space(1.5)), style.Radius(t.Space(1)), style.Background(p.fill)).Children(func() {
					ui.Box().Style(style.Width(style.Percent(width)), style.MaxWidth(style.Percent(100)), style.Height(style.Fill), style.Radius(t.Space(1)), style.Background(p.info))
				})
				ui.Text(formatScore(value)).Style(style.FontSize(captionSize(t)), style.FontFeatures("tnum"), style.Width(t.Space(18)), style.NoShrink(true), style.TextAlign(style.End))
			})
		}
	})
}

func (a *app) analysisDelta(value, mean float64) string {
	delta := value - mean
	if delta > 0.05 {
		return "+" + formatScore(delta)
	}
	if delta < -0.05 {
		return formatScore(delta)
	}
	return formatScore(0)
}
