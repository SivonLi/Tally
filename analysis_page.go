package main

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/egoist/mygo/ui"

	"tally/locales"
)

// analysisPage 教学数据多维分析工作台（教师趋势、班级趋势、学科对比、学生跟踪、考核对比）。
func (a *app) analysisPage(c *ui.Context, p uiPalette) {
	t := p.theme
	ctx := context.Background()

	ui.Column(c).Fill().Gap(t.Space(4)).Children(func() {
		a.examHubSubnav(c, p, 2)
		cohort := a.selectedCohort()
		var actions func()
		if cohort != nil {
			actions = func() {
				ui.Row(c).Wrap().AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
					a.analysisSavedViewsSelector(c, p)

					if labelledButton(c, locales.AnalysisSaveCurrentView(), iconCopy, false).Clicked() {
						a.analysisSaveViewName = ""
						a.analysisSaveViewError = ""
						a.analysisSaveViewOpen = true
					}

					if a.analysisSelectedViewID > 0 {
						if plainButton(c, locales.AnalysisDeleteView()).Clicked() {
							a.deleteSavedView(ctx, a.analysisSelectedViewID)
							a.analysisSelectedViewID = 0
						}
					}

					exportBtn := labelledButton(c, locales.AnalysisExport(), iconExport, false)
					if exportBtn.Clicked() {
						a.chooseAnalysisExport()
					}
				})
			}
		}

		// 顶栏：标题 + 视图操作 + 导出按钮
		pageHeading(c, p, locales.NavAnalysis(), locales.AnalysisPageSubtitle(), actions)

		if cohort == nil {
			emptyState(c, p, iconCohort, locales.CohortEmptyActive(), locales.CohortEmptyActiveHint(), func() {
				if labelledButton(c, locales.CohortCreate(), iconPlus, true).Clicked() {
					a.openNewCohort()
				}
			})
			return
		}

		// 消息通知
		if a.analysisError != "" {
			notice(c, p, noticeDanger, a.analysisError)
		}
		if a.analysisMessage != "" {
			notice(c, p, noticeSuccess, a.analysisMessage)
		}

		// 维度切换卡
		tabLabels := []string{
			locales.AnalysisTabTeacherTrend(),
			locales.AnalysisTabClassTrend(),
			locales.AnalysisTabSubjectComparison(),
			locales.AnalysisTabStudentTrack(),
			locales.AnalysisTabAssessmentComparison(),
		}
		prevTab := a.analysisTabIndex
		ui.Row(c).Children(func() {
			segmentedField(c, &a.analysisTabIndex, tabLabels, locales.NavAnalysis())
		})
		if a.analysisTabIndex != prevTab {
			a.reloadAnalysis(ctx)
		}

		// 过滤工具栏
		a.analysisFilterBar(c, p)

		// 主内容区（带滚动）
		ui.Scroll(c).Fill().Children(func() {
			ui.Column(c).FillWidth().Gap(t.Space(6)).Children(func() {
				switch a.analysisTabIndex {
				case 0:
					a.analysisTeacherTrendTab(c, p)
				case 1:
					a.analysisClassTrendTab(c, p)
				case 2:
					a.analysisSubjectComparisonTab(c, p)
				case 3:
					a.analysisStudentTrackTab(c, p)
				case 4:
					a.analysisAssessmentComparisonTab(c, p)
				}
			})
		})
	})
}

func (a *app) analysisSavedViewName(id int64) string {
	for _, view := range a.analysisSavedViews {
		if view.ID == id {
			return view.Name
		}
	}
	return ""
}

func (a *app) analysisDeleteViewDialog(c *ui.Context, p uiPalette) {
}

func (a *app) analysisSavedViewsSelector(c *ui.Context, p uiPalette) {
	t := p.theme
	ctx := context.Background()

	options := []string{locales.AnalysisDefaultView()}
	for _, v := range a.analysisSavedViews {
		options = append(options, v.Name)
	}

	selectedName := locales.AnalysisDefaultView()
	for _, v := range a.analysisSavedViews {
		if v.ID == a.analysisSelectedViewID {
			selectedName = v.Name
			break
		}
	}

	next := selectedName
	selectField(c, "analysis-views", &next, options, locales.AnalysisSavedViews()).Width(t.Space(40))
	if next != selectedName {
		if next == locales.AnalysisDefaultView() {
			a.analysisSelectedViewID = 0
			a.reloadAnalysis(ctx)
		} else {
			for _, v := range a.analysisSavedViews {
				if v.Name == next {
					a.analysisSelectedViewID = v.ID
					a.applySavedView(ctx, v)
					break
				}
			}
		}
	}
}

func (a *app) analysisSaveViewModal(c *ui.Context, p uiPalette) {
	t := p.theme
	ctx := context.Background()
	wasOpen := a.analysisSaveViewOpen

	if modal(c, &a.analysisSaveViewOpen, modalProps{
		Key:        "analysis-save-view",
		Title:      locales.AnalysisSaveCurrentView(),
		OkText:     locales.AnalysisSaveViewBtn(),
		CancelText: locales.AnalysisCancelBtn(),
	}, func() {
		ui.Column(c).FillWidth().Gap(t.Space(3)).Children(func() {
			ui.Text(c, locales.AnalysisSaveViewPrompt()).FontSize(captionSize(t)).TextColor(p.muted)
			textField(c, &a.analysisSaveViewName, locales.AnalysisSaveViewPrompt(), "")
			if a.analysisSaveViewError != "" {
				notice(c, p, noticeDanger, a.analysisSaveViewError)
			}
		})
	}) {
		name := strings.TrimSpace(a.analysisSaveViewName)
		if name == "" {
			a.analysisSaveViewError = locales.AnalysisViewNameRequired()
		} else if msg := validateRuneLength(name, locales.AnalysisSavedViews(), maxNameRunes); msg != "" {
			a.analysisSaveViewError = msg
		} else {
			a.analysisSaveViewError = ""
			a.saveCurrentView(ctx, name)
			a.analysisSaveViewOpen = false
		}
	}
	if wasOpen && !a.analysisSaveViewOpen {
		a.analysisSaveViewError = ""
	}
}

func (a *app) analysisFilterBar(c *ui.Context, p uiPalette) {
	t := p.theme
	ctx := context.Background()

	ui.Row(c).Wrap().AlignItems(ui.Center).Gap(t.Space(3)).Padding(t.Space(2), 0).Children(func() {
		if len(a.cohorts) > 0 {
			cohortOptions := make([]string, 0, len(a.cohorts))
			cohortByLabel := make(map[string]int64, len(a.cohorts))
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
			nextCohort := currentCohort
			selectField(c, "analysis-filter-cohort", &nextCohort, cohortOptions, locales.AnalysisCohortLabel()).Width(t.Space(40))
			if nextCohort != currentCohort {
				if id, ok := cohortByLabel[nextCohort]; ok {
					a.switchWorkspaceCohort(id)
					a.reloadAnalysis(ctx)
				}
			}
		}

		switch a.analysisTabIndex {
		case 0:
			// 教师筛选
			teacherNames := a.uniqueTeacherNames()
			nextTeacher := a.analysisTeacherName
			selectField(c, "analysis-filter-teacher", &nextTeacher, teacherNames, locales.AnalysisFilterTeacher()).Width(t.Space(40))
			if len(teacherNames) > 0 && nextTeacher != a.analysisTeacherName {
				a.analysisTeacherName = nextTeacher
				a.reloadAnalysis(ctx)
			}

		case 1:
			// 班级筛选
			classNames := make([]string, 0, len(a.classes))
			classMap := map[string]int64{}
			for _, cls := range a.classes {
				classNames = append(classNames, cls.Name)
				classMap[cls.Name] = cls.ID
			}
			currentName := ""
			for _, cls := range a.classes {
				if cls.ID == a.analysisClassID {
					currentName = cls.Name
					break
				}
			}
			nextClass := currentName
			selectField(c, "analysis-filter-class", &nextClass, classNames, locales.AnalysisFilterClass()).Width(t.Space(40))
			if len(classNames) > 0 && nextClass != currentName {
				a.analysisClassID = classMap[nextClass]
				a.reloadAnalysis(ctx)
			}

		case 2:
			// 学科对比筛选：选本次考核 + 学科
			a.analysisAssessmentSelect(c, p)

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
			selectField(c, "analysis-filter-subject", &nextSubject, subjectLabels, locales.AnalysisFilterSubject()).Width(t.Space(40))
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
			}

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
				empty := ""
				selectField(c, "analysis-filter-student", &empty, nil, locales.AnalysisFilterStudent()).Width(t.Space(56))
			} else {
				nextStudent := currentLabel
				comboboxField(c, "analysis-filter-student", &nextStudent, studentNames, locales.AnalysisFilterStudent()).Width(t.Space(60))
				if nextStudent != currentLabel {
					if id, ok := studentMap[nextStudent]; ok {
						a.analysisStudentID = id
						a.reloadAnalysis(ctx)
					}
				}
			}
		}
	})
}

// -------------------------------------------------------------
// Tab 0: 教师趋势
// -------------------------------------------------------------
func (a *app) analysisTeacherTrendTab(c *ui.Context, p uiPalette) {
	t := p.theme
	res := a.analysisTeacherResult

	if res.TeacherName == "" {
		emptyState(c, p, iconAnalysis, locales.AnalysisTabTeacherTrend(), locales.AnalysisSelectTargetHint(), nil)
		return
	}

	if res.HasMultiplePlans {
		notice(c, p, noticeWarning, locales.AnalysisPlanDifferent())
	}
	if len(res.Points) < 2 {
		notice(c, p, noticeInfo, locales.AnalysisNeedMoreExams())
	}

	// 概览指标
	sectionRule(c, p, func() {
		sectionHeading(c, p, res.TeacherName+" · "+a.subjectName(res.Subject, res.Subject), -1)
		ui.Row(c).Wrap().Gap(t.Space(8)).Children(func() {
			a.analysisMetric(c, p, locales.AnalysisLatestScore(), formatScore(res.LatestPersonalScore))
			a.analysisMetric(c, p, locales.AnalysisAvgScore(), formatScore(res.AveragePersonalScore))
			a.analysisMetric(c, p, locales.AnalysisExamsCount(), formatInt(len(res.Points)))
		})
	})

	// 柱状图对比（仅在有 2 场及以上考试时绘制趋势图）
	if len(res.Points) >= 2 {
		sectionRule(c, p, func() {
			sectionHeading(c, p, locales.AnalysisTabTeacherTrend(), -1)
			labels := make([]string, 0, len(res.Points))
			values := make([]float64, 0, len(res.Points))
			for _, pt := range res.Points {
				labels = append(labels, pt.ExamName)
				values = append(values, pt.PersonalScore)
			}
			a.analysisBars(c, p, labels, values, res.AveragePersonalScore)
		})
	}

	// 历次明细列表
	sectionRule(c, p, func() {
		sectionHeading(c, p, locales.AnalysisHistoryDetails(), -1)
		ui.Column(c).FillWidth().Gap(0).Dividers(1, p.border).Children(func() {
			for _, pt := range res.Points {
				pt := pt
				ui.Column(c).FillWidth().Padding(t.Space(3), 0).Gap(t.Space(1.5)).Children(func() {
					ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(3)).Children(func() {
						ui.Text(c, pt.ExamName).FontSize(bodySize(t)).FontWeight(600).
							Grow(1).Shrink(1).MinWidth(0).SingleLine().Tooltip(pt.ExamName)
						ui.Text(c, pt.ExamDate).FontSize(captionSize(t)).TextColor(p.muted).
							FontFeatures("tnum").Shrink(0)
						ui.Text(c, fmt.Sprintf(locales.AnalysisScorePoints(), formatScore(pt.PersonalScore))).
							FontSize(bodySize(t)).FontWeight(600).FontFeatures("tnum").Shrink(0)
					})
					for _, r := range pt.Rows {
						r := r
						groupTitle := strings.TrimSpace(r.LeadClassName + " " + a.subjectName(r.Subject, r.Subject))
						ui.Column(c).FillWidth().Gap(t.Space(1)).Padding(t.Space(1), 0).Children(func() {
							ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
								ui.Text(c, dashOr(groupTitle)).FontSize(bodySize(t)).FontWeight(500).
									Grow(1).Shrink(1).MinWidth(0).SingleLine().Tooltip(groupTitle)
								ui.Textf(c, "%s %s", locales.AnalysisRank(), formatRank(r.Rank)).
									FontSize(captionSize(t)).TextColor(p.muted).FontFeatures("tnum").Shrink(0)
								ui.Textf(c, "%s %s", locales.AnalysisTier(), levelLabel(r.TierIndex)).
									FontSize(captionSize(t)).TextColor(p.muted).FontFeatures("tnum").Shrink(0)
								ui.Text(c, formatScore(r.Total)).FontSize(bodySize(t)).
									FontFeatures("tnum").FontWeight(600).Shrink(0)
							})
							ui.Row(c).FillWidth().Wrap().AlignItems(ui.Center).Gap(t.Space(3)).Children(func() {
								ui.Textf(c, "%s %s", locales.AnalysisClassAvg(), formatScore(r.ClassAverage)).
									FontSize(captionSize(t)).TextColor(p.muted).FontFeatures("tnum")
								if r.BaselineRatio > 0 {
									ui.Textf(c, "%s %s", locales.AnalysisBaselineRatio(), formatBaselineRatio(r.BaselineRatio)).
										FontSize(captionSize(t)).TextColor(p.muted).FontFeatures("tnum")
								}
								ui.Textf(c, "%s %s", locales.AnalysisImprovementScore(), formatScore(r.ImprovementScore)).
									FontSize(captionSize(t)).TextColor(p.muted).FontFeatures("tnum")
								ui.Textf(c, "%s %s", locales.AnalysisPassScore(), formatScore(r.PassRateScore)).
									FontSize(captionSize(t)).TextColor(p.muted).FontFeatures("tnum")
								ui.Textf(c, "%s %s", locales.AnalysisCompletionScore(), formatScore(r.CompletionScore)).
									FontSize(captionSize(t)).TextColor(p.muted).FontFeatures("tnum")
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
func (a *app) analysisClassTrendTab(c *ui.Context, p uiPalette) {
	t := p.theme
	res := a.analysisClassResult

	if res.ClassName == "" {
		emptyState(c, p, iconAnalysis, locales.AnalysisTabClassTrend(), locales.AnalysisSelectTargetHint(), nil)
		return
	}

	if len(res.Points) < 2 {
		notice(c, p, noticeInfo, locales.AnalysisNeedMoreExams())
	}

	// 概览指标
	sectionRule(c, p, func() {
		sectionHeading(c, p, res.ClassName, -1)
		ui.Row(c).Wrap().Gap(t.Space(8)).Children(func() {
			a.analysisMetric(c, p, locales.AnalysisCompletionScore(), formatScore(res.AverageCompletionScore))
			a.analysisMetric(c, p, locales.AnalysisExamsCount(), formatInt(len(res.Points)))
		})
	})

	// 柱状图对比（完成率，仅 2 场及以上考试时绘制）
	if len(res.Points) >= 2 {
		sectionRule(c, p, func() {
			sectionHeading(c, p, locales.AnalysisCompletionScore(), -1)
			labels := make([]string, 0, len(res.Points))
			values := make([]float64, 0, len(res.Points))
			for _, pt := range res.Points {
				labels = append(labels, pt.ExamName)
				values = append(values, pt.CompletionScore)
			}
			a.analysisBars(c, p, labels, values, res.AverageCompletionScore)
		})
	}

	// 历次学科表现
	sectionRule(c, p, func() {
		sectionHeading(c, p, locales.AnalysisHistoryDetails(), -1)
		ui.Column(c).FillWidth().Gap(0).Dividers(1, p.border).Children(func() {
			for _, pt := range res.Points {
				pt := pt
				ui.Column(c).FillWidth().Padding(t.Space(3), 0).Gap(t.Space(1.5)).Children(func() {
					ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(3)).Children(func() {
						ui.Text(c, pt.ExamName).FontSize(bodySize(t)).FontWeight(600).
							Grow(1).Shrink(1).MinWidth(0).SingleLine().Tooltip(pt.ExamName)
						ui.Text(c, pt.ExamDate).FontSize(captionSize(t)).TextColor(p.muted).
							FontFeatures("tnum").Shrink(0)
						ui.Textf(c, "%s %s", locales.AnalysisCompletionScore(), formatScore(pt.CompletionScore)).
							FontSize(captionSize(t)).TextColor(p.muted).FontFeatures("tnum").Shrink(0)
					})
					for _, r := range pt.Rows {
						r := r
						teachers := strings.Join(r.TeacherNames, locales.ListSeparator())
						subjectText := a.subjectName(r.Subject, r.Subject)
						ui.Column(c).FillWidth().Gap(t.Space(1)).Padding(t.Space(1), 0).Children(func() {
							ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
								ui.Text(c, dashOr(subjectText)).FontSize(bodySize(t)).FontWeight(500).
									Shrink(0).SingleLine().Tooltip(subjectText)
								ui.Text(c, dashOr(teachers)).FontSize(captionSize(t)).TextColor(p.muted).
									Grow(1).Shrink(1).MinWidth(0).SingleLine().Tooltip(teachers)
								ui.Textf(c, "%s %s", locales.AnalysisRank(), formatRank(r.Rank)).
									FontSize(captionSize(t)).TextColor(p.muted).FontFeatures("tnum").Shrink(0)
								ui.Text(c, formatScore(r.Total)).FontSize(bodySize(t)).
									FontFeatures("tnum").FontWeight(600).Shrink(0)
							})
							ui.Row(c).FillWidth().Wrap().AlignItems(ui.Center).Gap(t.Space(3)).Children(func() {
								ui.Textf(c, "%s %s", locales.AnalysisClassAvg(), formatScore(r.ClassAverage)).
									FontSize(captionSize(t)).TextColor(p.muted).FontFeatures("tnum")
								if r.BaselineRatio > 0 {
									ui.Textf(c, "%s %s", locales.AnalysisBaselineRatio(), formatBaselineRatio(r.BaselineRatio)).
										FontSize(captionSize(t)).TextColor(p.muted).FontFeatures("tnum")
								}
								ui.Textf(c, "%s %s", locales.AnalysisImprovementScore(), formatScore(r.ImprovementScore)).
									FontSize(captionSize(t)).TextColor(p.muted).FontFeatures("tnum")
								ui.Textf(c, "%s %s", locales.AnalysisPassScore(), formatScore(r.PassRateScore)).
									FontSize(captionSize(t)).TextColor(p.muted).FontFeatures("tnum")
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
func (a *app) analysisSubjectComparisonTab(c *ui.Context, p uiPalette) {
	t := p.theme
	res := a.analysisSubjectResult

	if res.GroupCount == 0 {
		emptyState(c, p, iconAnalysis, locales.AnalysisTabSubjectComparison(), locales.AssessmentNoResultsHint(), nil)
		return
	}

	// 概览指标
	sectionRule(c, p, func() {
		subjTitle := locales.AnalysisAllSubjects()
		if res.Subject != "" {
			subjTitle = a.subjectName(res.Subject, res.Subject)
		}
		sectionHeading(c, p, res.ExamName+" · "+subjTitle, -1)
		ui.Row(c).Wrap().Gap(t.Space(8)).Children(func() {
			a.analysisMetric(c, p, locales.AnalysisGroupCount(), formatInt(res.GroupCount))
			a.analysisMetric(c, p, locales.AnalysisAverageScore(), formatScore(res.AverageScore))
			a.analysisMetric(c, p, locales.AnalysisAverageImprovement(), formatScore(res.AverageImprovement))
			a.analysisMetric(c, p, locales.AnalysisAvgPassScore(), formatScore(res.AveragePassRate))
		})
		if len(res.TierIndexCounts) > 0 {
			tierKeys := make([]int, 0, len(res.TierIndexCounts))
			for idx := range res.TierIndexCounts {
				tierKeys = append(tierKeys, idx)
			}
			sort.Ints(tierKeys)
			ui.Row(c).Wrap().Gap(t.Space(2)).Children(func() {
				for _, idx := range tierKeys {
					count := res.TierIndexCounts[idx]
					badge(c, p, fmt.Sprintf(locales.LabelQualifier(), levelLabel(idx), formatInt(count)), toneNeutral)
				}
			})
		}
	})

	// 柱状图横向对比
	sectionRule(c, p, func() {
		sectionHeading(c, p, locales.AnalysisByClass(), -1)
		labels := make([]string, 0, len(res.Groups))
		values := make([]float64, 0, len(res.Groups))
		for _, g := range res.Groups {
			lbl := g.LeadClassName
			if res.Subject == "" && len(g.TeacherNames) > 0 {
				lbl = g.LeadClassName + " · " + g.TeacherNames[0]
			}
			labels = append(labels, lbl)
			values = append(values, g.Total)
		}
		a.analysisBars(c, p, labels, values, res.AverageScore)
	})

	// 详细排名列表（两行结构：主行展示排名/班级/教师/总分，次行 Wrap 展示指标明细）
	sectionRule(c, p, func() {
		sectionHeading(c, p, locales.AnalysisRankings(), -1)
		ui.Column(c).FillWidth().Gap(0).Dividers(1, p.border).Children(func() {
			for _, g := range res.Groups {
				g := g
				teachers := strings.Join(g.TeacherNames, locales.ListSeparator())
				ui.Column(c).FillWidth().Padding(t.Space(2), t.Space(3)).Gap(t.Space(1)).Children(func() {
					ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(3)).Children(func() {
						ui.Text(c, "#"+formatRank(g.Rank)).FontSize(bodySize(t)).FontWeight(600).
							FontFeatures("tnum").MinWidth(t.Space(10)).Shrink(0)
						ui.Text(c, dashOr(g.LeadClassName)).FontSize(bodySize(t)).FontWeight(500).
							SingleLine().Shrink(0).Tooltip(g.LeadClassName)
						ui.Text(c, dashOr(teachers)).FontSize(captionSize(t)).TextColor(p.muted).
							Grow(1).Shrink(1).MinWidth(0).SingleLine().Tooltip(teachers)
						ui.Text(c, formatScore(g.Total)).FontSize(bodySize(t)).
							FontFeatures("tnum").FontWeight(600).Shrink(0)
						ui.Text(c, a.analysisDelta(g.Total, res.AverageScore)).FontSize(captionSize(t)).
							TextColor(p.muted).FontFeatures("tnum").MinWidth(t.Space(12)).TextAlign(ui.End).Shrink(0)
					})
					ui.Row(c).FillWidth().Wrap().AlignItems(ui.Center).Gap(t.Space(3)).Children(func() {
						ui.Textf(c, "%s %s", locales.AnalysisClassAvg(), formatScore(g.ClassAverage)).
							FontSize(captionSize(t)).TextColor(p.muted).FontFeatures("tnum")
						if g.BaselineRatio > 0 {
							ui.Textf(c, "%s %s", locales.AnalysisBaselineRatio(), formatBaselineRatio(g.BaselineRatio)).
								FontSize(captionSize(t)).TextColor(p.muted).FontFeatures("tnum")
						}
						ui.Textf(c, "%s %s", locales.AnalysisPassScore(), formatScore(g.PassRateScore)).
							FontSize(captionSize(t)).TextColor(p.muted).FontFeatures("tnum")
						ui.Textf(c, "%s %s", locales.AnalysisCompletionScore(), formatScore(g.CompletionScore)).
							FontSize(captionSize(t)).TextColor(p.muted).FontFeatures("tnum")
					})
				})
			}
		})
	})
}

// -------------------------------------------------------------
// Tab 3: 学生跟踪
// -------------------------------------------------------------
func (a *app) analysisStudentTrackTab(c *ui.Context, p uiPalette) {
	t := p.theme
	res := a.analysisStudentResult

	if res.StudentName == "" {
		emptyState(c, p, iconStudents, locales.AnalysisTabStudentTrack(), locales.AnalysisSelectTargetHint(), nil)
		return
	}

	if len(res.Points) == 0 {
		emptyState(c, p, iconStudents, locales.AnalysisTabStudentTrack(), locales.AnalysisNoStudentData(), nil)
		return
	}

	// 概览信息
	sectionRule(c, p, func() {
		trackLabel := a.trackName(res.Track, res.Track)
		ui.Row(c).FillWidth().Wrap().AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
			title := res.StudentName
			if res.StudentNo != "" {
				title = fmt.Sprintf(locales.LabelQualifier(), res.StudentName, res.StudentNo)
			}
			ui.Text(c, title).FontSize(sectionSize(t)).FontWeight(500).SingleLine().Shrink(1).MinWidth(0)
			if res.ClassName != "" {
				badge(c, p, res.ClassName, toneNeutral)
			}
			if trackLabel != "" {
				badge(c, p, trackLabel, toneNeutral)
			}
		})
		ui.Row(c).Wrap().Gap(t.Space(8)).Children(func() {
			a.analysisMetric(c, p, locales.AnalysisExamsCount(), formatInt(len(res.Points)))
			lastPt := res.Points[len(res.Points)-1]
			a.analysisMetric(c, p, locales.AnalysisStudentScore(), formatScore(lastPt.TotalScore))
			a.analysisMetric(c, p, locales.AnalysisGradeRank(), formatRankOf(lastPt.GradeRank, lastPt.TotalStudents))
		})
	})

	// 柱状图：总分变化（2 场及以上考试时绘制）
	if len(res.Points) >= 2 {
		sectionRule(c, p, func() {
			sectionHeading(c, p, locales.AnalysisStudentScore(), -1)
			labels := make([]string, 0, len(res.Points))
			values := make([]float64, 0, len(res.Points))
			overall := 0.0
			for _, pt := range res.Points {
				labels = append(labels, pt.ExamName)
				values = append(values, pt.TotalScore)
				overall += pt.TotalScore
			}
			if len(res.Points) > 0 {
				overall /= float64(len(res.Points))
			}
			a.analysisBars(c, p, labels, values, overall)
		})
	} else {
		notice(c, p, noticeInfo, locales.AnalysisSingleExamHint())
	}

	// 历次学科成绩列表
	sectionRule(c, p, func() {
		sectionHeading(c, p, locales.AnalysisHistoryDetails(), -1)
		ui.Column(c).FillWidth().Gap(0).Dividers(1, p.border).Children(func() {
			for _, pt := range res.Points {
				pt := pt
				ui.Column(c).FillWidth().Padding(t.Space(3), 0).Gap(t.Space(1)).Children(func() {
					ui.Row(c).FillWidth().Wrap().AlignItems(ui.Center).Gap(t.Space(3)).Children(func() {
						ui.Text(c, pt.ExamName).FontSize(bodySize(t)).FontWeight(600).
							Grow(1).Shrink(1).MinWidth(0).SingleLine().Tooltip(pt.ExamName)
						ui.Text(c, pt.ExamDate).FontSize(captionSize(t)).TextColor(p.muted).
							FontFeatures("tnum").Shrink(0)
						ui.Textf(c, "%s %s", locales.AnalysisStudentScore(), formatScore(pt.TotalScore)).
							FontSize(bodySize(t)).FontFeatures("tnum").FontWeight(600).Shrink(0)
						ui.Textf(c, "%s %s", locales.AnalysisGradeRank(), formatRankOf(pt.GradeRank, pt.TotalStudents)).
							FontSize(captionSize(t)).TextColor(p.muted).FontFeatures("tnum").Shrink(0)
					})
					// 逐科小胶囊
					subjKeys := make([]string, 0, len(pt.Scores))
					for k := range pt.Scores {
						subjKeys = append(subjKeys, k)
					}
					sort.Strings(subjKeys)
					ui.Row(c).Wrap().Gap(t.Space(2)).Children(func() {
						for _, k := range subjKeys {
							sc := pt.Scores[k]
							ui.Box(c).Padding(t.Space(0.5), t.Space(2)).Radius(t.Space(1)).Background(p.fill).Children(func() {
								ui.Textf(c, "%s %s", a.subjectName(k, k), formatScore(sc)).FontSize(captionSize(t)).FontFeatures("tnum")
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
func (a *app) analysisAssessmentComparisonTab(c *ui.Context, p uiPalette) {
	t := p.theme
	ctx := context.Background()
	res := a.analysisComparisonResult

	// 顶部多选框供用户勾选要对比的考核批次
	sectionRule(c, p, func() {
		sectionHeading(c, p, locales.AnalysisSelectExamHint(), -1)
		ui.Row(c).Wrap().Gap(t.Space(4)).Children(func() {
			for _, item := range a.assessments {
				item := item
				checked := a.analysisComparisonAssessmentIDs[item.AssessmentID]
				label := a.assessmentOverviewLabel(item)
				prevChecked := checked
				checkboxField(c, &checked, label)
				if checked != prevChecked {
					if a.analysisComparisonAssessmentIDs == nil {
						a.analysisComparisonAssessmentIDs = map[int64]bool{}
					}
					a.analysisComparisonAssessmentIDs[item.AssessmentID] = checked
					a.reloadAnalysis(ctx)
				}
			}
		})
	})

	if len(res.Items) < 2 {
		notice(c, p, noticeInfo, locales.AnalysisNeedMoreExams())
		return
	}

	if res.PlanDifferent {
		notice(c, p, noticeWarning, locales.AnalysisPlanDifferent())
	}

	// 并排卡片对比（支持多场考试自动换行，避免窄屏挤压溢出）
	sectionRule(c, p, func() {
		sectionHeading(c, p, locales.AnalysisTabAssessmentComparison(), -1)
		ui.Row(c).FillWidth().Wrap().Gap(t.Space(4)).Children(func() {
			for _, item := range res.Items {
				item := item
				panel(c, p).Grow(1).Shrink(1).MinWidth(t.Space(56)).Padding(t.Space(4)).Gap(t.Space(2)).Children(func() {
					ui.Text(c, item.ExamName).FontSize(sectionSize(t)).FontWeight(500).
						SingleLine().MinWidth(0).Shrink(1).Tooltip(item.ExamName)
					meta := item.ExamDate + " · " + item.AcademicYear + " " + a.semesterLabel(item.Semester)
					ui.Text(c, meta).FontSize(captionSize(t)).TextColor(p.muted).
						SingleLine().MinWidth(0).Shrink(1).Tooltip(meta)
					rule(c)
					a.analysisMetric(c, p, locales.AnalysisTotalStudents(), formatInt(item.ParticipantCount))
					a.analysisMetric(c, p, locales.AnalysisGroupCount(), formatInt(item.GroupCount))
					a.analysisMetric(c, p, locales.AnalysisAverageScore(), formatScore(item.AverageScore))
					a.analysisMetric(c, p, locales.AnalysisAverageClass(), formatScore(item.AverageClass))
					a.analysisMetric(c, p, locales.AnalysisAverageImprovement(), formatScore(item.AverageImprovement))
					a.analysisMetric(c, p, locales.AnalysisPassTotal(), formatInt(item.PassTotal))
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
	sort.Strings(keys)
	return keys
}

func (a *app) analysisAssessmentSelect(c *ui.Context, p uiPalette) {
	t := p.theme
	ctx := context.Background()
	labels := make([]string, 0, len(a.assessments))
	chosen := ""
	for _, item := range a.assessments {
		label := a.assessmentOverviewLabel(item)
		labels = append(labels, label)
		if item.AssessmentID == a.selectedAssessmentID {
			chosen = label
		}
	}
	if len(labels) == 0 {
		empty := ""
		selectField(c, "analysis-results", &empty, nil, locales.AssessmentResultsSelect()).Width(t.Space(72))
		return
	}
	next := chosen
	selectField(c, "analysis-results", &next, labels, locales.AssessmentResultsSelect()).Width(t.Space(72))
	if next != chosen {
		for _, item := range a.assessments {
			if a.assessmentOverviewLabel(item) == next {
				a.selectAssessment(item.AssessmentID)
				a.reloadAnalysis(ctx)
				break
			}
		}
	}
}

func (a *app) analysisMetric(c *ui.Context, p uiPalette, label, value string) {
	t := p.theme
	ui.Column(c).Gap(t.Space(0.5)).MinWidth(t.Space(24)).Children(func() {
		ui.Text(c, label).FontSize(captionSize(t)).TextColor(p.muted).SingleLine()
		ui.Text(c, value).FontSize(sectionSize(t)).FontWeight(600).FontFeatures("tnum")
	})
}

func (a *app) analysisBars(c *ui.Context, p uiPalette, labels []string, values []float64, mean float64) {
	t := p.theme
	maxVal := mean
	for _, value := range values {
		if value > maxVal {
			maxVal = value
		}
	}
	ui.Column(c).FillWidth().Gap(t.Space(2)).Children(func() {
		for index, label := range labels {
			value := values[index]
			width := float32(0)
			if maxVal > 0 && value > 0 {
				width = float32(value / maxVal * 100)
				if width > 100 {
					width = 100
				}
			}
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(3)).Children(func() {
				ui.Text(c, dashOr(label)).FontSize(bodySize(t)).Width(t.Space(28)).Shrink(0).
					SingleLine().Tooltip(label)
				ui.Box(c).Grow(1).Shrink(1).MinWidth(0).Height(t.Space(1.5)).Radius(t.Space(1)).
					Background(p.fill).Children(func() {
					ui.Box(c).WidthPercent(width).MaxWidthPercent(100).FillHeight().
						Radius(t.Space(1)).Background(p.info)
				})
				ui.Text(c, formatScore(value)).FontSize(captionSize(t)).
					FontFeatures("tnum").Width(t.Space(18)).Shrink(0).TextAlign(ui.End)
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
