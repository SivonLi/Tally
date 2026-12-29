package main

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/chart"

	"tally/internal/store"
	"tally/locales"
)

func chartSeriesColors(p uiPalette) []style.Color {
	return []style.Color{
		p.accent,
		p.ink,
		p.danger,
		p.accent.Alpha(0.55),
		p.ink.Alpha(0.55),
		p.danger.Alpha(0.55),
	}
}

func avatarInitials(name string) string {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return "?"
	}
	runes := []rune(trimmed)
	return string(runes[:1])
}

func profileInlineMetric(p uiPalette, title, value, subtitle string) {
	t := p.theme
	ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(spaceXS(t))).Children(func() {
		ui.Text(title).Style(style.FontSize(captionSize(t)), style.FontWeight(style.Medium), style.TextColor(p.muted), style.SingleLine(true)).Tooltip(title)
		ui.Text(dashOr(value)).Style(style.FontSize(titleSize(t)), style.FontWeight(style.Semibold), style.TextColor(p.ink), style.FontFeatures("tnum"), style.SingleLine(true)).Tooltip(value)
		if subtitle != "" {
			ui.Text(subtitle).Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.SingleLine(true)).Tooltip(subtitle)
		}
	})
}

// -----------------------------------------------------------------------------
// 学生三年完整档案页
// -----------------------------------------------------------------------------

func (a *app) studentProfilePage(p uiPalette) {
	c := ui.Current()
	t := p.theme
	if a.studentProfileLoading && a.studentProfile.Student.ID != a.selectedStudentID {
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Center), style.Justify(style.Center), style.Gap(t.Space(3))).Children(func() {
			ui.Spinner().Label(locales.StudentProfileLoading())
			ui.Text(locales.StudentProfileLoading()).Style(style.FontSize(bodySize(t)), style.TextColor(p.muted))
		})
		return
	}
	if a.studentProfile.Student.ID != a.selectedStudentID || a.studentProfile.Student.ID <= 0 {
		detail := textOr(a.studentProfileError, a.dataError)
		if detail == "" {
			detail = locales.StudentProfileLoadErrorDetail()
		}
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Gap(t.Space(4))).Children(func() {
			ui.Row().Style(style.Width(style.Fill), style.Align(style.Center)).Children(func() {
				backButton(p).OnClick(func() {
					a.closeStudentProfile()
					a.bump()
				})
			})
			errorState(p, locales.StudentProfileLoadErrorTitle(), detail, func() {
				a.openStudentProfileWithHistory(a.selectedStudentID, len(a.studentProfileStack) > 0)
				a.bump()
			}, nil)
		})
		return
	}

	prof := a.studentProfile
	if toast, ok := a.takePendingExportToast(); ok {
		path := toast.path
		c.ToastAction(toast.message, locales.ExportOpenFolderAction(), func() {
			mygo.Shell.ShowItemInFolder(path)
		})
	}

	pageScroll(p, "student-profile-page", a.scrollState("student-profile"), func() {
		ui.Column().Style(style.Width(style.Fill), style.Gap(t.Space(4)), style.Padding(0, 0, t.Space(4), 0)).Children(func() {
			// 顶部名片与主操作栏（返回与面包屑已上移至统一顶栏，取消头像保持绝对水平对齐）
			ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Align(style.Center), style.Gap(t.Space(3))).Children(func() {
				ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(t.Space(48)), style.Gap(t.Space(1))).Children(func() {
					ui.Row().Style(style.Wrap(true), style.Align(style.Center), style.Gap(t.Space(2))).Children(func() {
						ui.Text(prof.Student.Name).Style(style.FontSize(titleSize(t)), style.FontWeight(500), style.SingleLine(true)).Role(ui.RoleHeading).Level(1)
						stTone := toneAccent
						switch prof.Student.Status {
						case "active":
							stTone = toneSuccess
						case "transferred", "suspended", "borrowed":
							stTone = toneWarning
						case "left_school":
							stTone = toneDanger
						case "graduated":
							stTone = toneNeutral
						}
						badge(p, a.statusName(prof.Student.Status), stTone)
						if prof.Student.Walking {
							badge(p, locales.ImportFieldWalking(), toneNeutral)
						}
					})
					metaParts := make([]string, 0, 7)
					if sno := strings.TrimSpace(prof.Student.StudentNo); sno != "" {
						metaParts = append(metaParts, sno)
					}
					metaParts = append(metaParts,
						dashOr(prof.Student.ClassName),
						a.trackName(prof.Student.Track, prof.Student.Track),
						a.studentForeignLangName(prof.Student.ForeignLang),
					)
					if strings.TrimSpace(prof.Student.Elective) != "" {
						metaParts = append(metaParts, prof.Student.Elective)
					}
					if strings.TrimSpace(prof.Student.CandidateCode) != "" {
						metaParts = append(metaParts, fmt.Sprintf(locales.LabelQualifier(), locales.StudentProfileCandidateCode(), prof.Student.CandidateCode))
					}
					if note := strings.TrimSpace(prof.Student.Note); note != "" {
						metaParts = append(metaParts, note)
					}
					ui.Text(strings.Join(metaParts, locales.ListSeparator())).
						Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.Pretty(true))
				})

				ui.Row().Style(style.Wrap(true), style.NoShrink(true), style.Align(style.Center), style.Gap(t.Space(2))).Children(func() {
					eventBtn := labelledButton(locales.StudentProfileRecordEvent(), iconEdit, false)
					eventBtn.Disabled(prof.Cohort.CurrentPhase == store.PhaseGraduated)
					eventBtn.OnClick(func() {
						a.openStudentEventModal()
						a.bump()
					})
					labelledButton(locales.StudentProfileExportExcel(), iconExport, true).OnClick(func() {
						a.chooseStudentProfileExport()
						a.bump()
					})
				})
			})

			if a.dataError != "" {
				notice(p, noticeDanger, a.dataError)
			}

			// 3. 复读前溯一键跳转条
			if prof.PreviousStudent != nil && prof.PreviousCohort != nil {
				linkText := fmt.Sprintf(locales.StudentProfilePreviousLink(),
					a.cohortName(prof.PreviousCohort.EnrollmentYear), prof.PreviousStudent.Name)
				row := linkRow(p, linkText, func() {
					ui.Icon(iconUndo).Style(style.Width(16), style.Height(16), style.TextColor(p.info), style.NoShrink(true))
					ui.Text(linkText).Style(style.FontSize(bodySize(t)), style.TextColor(p.ink), style.Grow(1), style.Shrink(1), style.MinWidth(0))
					ui.Icon(iconArrowRight).Style(style.Width(16), style.Height(16), style.TextColor(p.muted), style.NoShrink(true))
				})
				row.OnClick(func() {
					a.openStudentProfilePrevious(prof.PreviousCohort.ID, prof.PreviousStudent.ID)
					a.bump()
				})
			}

			// 4. 档案摘要（紧凑单行指标，替代 4 张 KPI 卡片）
			entryText := "-"
			if prof.Student.TotalScore != nil {
				entryText = formatScore(*prof.Student.TotalScore)
			}
			panel(p).Style(style.Width(style.Fill), style.Padding(t.Space(3), t.Space(4)), style.Gap(t.Space(3))).Children(func() {
				ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Align(style.Center), style.Gap(t.Space(4))).Children(func() {
					profileInlineMetric(p, locales.StudentProfileEntryTotal(), entryText, "")
					profileInlineMetric(p, locales.StudentProfileExamCount(), formatInt(len(prof.Exams)), "")
					profileInlineMetric(p, locales.StudentTeachingGroups(), formatInt(len(prof.Student.TeachingGroups)), "")
				})
				if len(prof.EntryScores) > 0 {
					sortedEntry := append([]store.StudentEntryScore(nil), prof.EntryScores...)
					sort.SliceStable(sortedEntry, func(i, j int) bool {
						ri, rj := subjectSortRank(sortedEntry[i].Subject), subjectSortRank(sortedEntry[j].Subject)
						if ri != rj {
							return ri < rj
						}
						return sortedEntry[i].Subject < sortedEntry[j].Subject
					})
					rule()
					ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Align(style.Center), style.Gap(t.Space(4))).Children(func() {
						ui.Text(locales.StudentProfileEntrySummaryTitle()).Style(style.FontSize(captionSize(t)), style.FontWeight(500), style.TextColor(p.muted))
						for _, es := range sortedEntry {
							ui.Row().Style(style.Align(style.Center), style.Gap(t.Space(2))).Children(func() {
								ui.Text(a.subjectName(es.Subject, es.Subject)).Style(style.FontSize(captionSize(t)), style.TextColor(p.muted))
								ui.Text(formatScore(es.Score)).Style(style.FontSize(bodySize(t)), style.FontWeight(500), style.TextColor(p.ink), style.FontFeatures("tnum"))
							})
						}
					})
				}
			})

			// 5. 三年成绩与排名走势图（ui/chart）
			a.studentProfileChartSection(p, prof)

			// 6. 历次考试成绩明细表（ui.Table）
			a.studentProfileExamTableSection(p, prof)

			// 7. 学籍与分班异动时间线（student_events）
			a.studentProfileEventsSection(p, prof)
		})
	})
}

type studentTrendPoint struct {
	TickLabel string
	FullLabel string
	Value     float64
	OutOf     int
	Valid     bool
}

type studentTrendSeries struct {
	Key    string
	Label  string
	Color  style.Color
	Points []studentTrendPoint
}

func (a *app) studentProfileChartSection(p uiPalette, prof store.StudentProfile) {
	t := p.theme
	if a.studentChartMetric < 0 || a.studentChartMetric > 3 {
		a.studentChartMetric = 0
	}

	panel(p).Style(style.Width(style.Fill), style.Padding(t.Space(4)), style.Gap(t.Space(3))).Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Align(style.Center), style.Gap(t.Space(2))).Children(func() {
			sectionHeading(p, locales.StudentProfileTrendTitle(), -1)
		})

		ui.Row().Style(style.Width(style.Fill)).Children(func() {
			segmentedField(&a.studentChartMetric, []string{
				locales.StudentProfileMetricGradeRank(),
				locales.StudentProfileMetricTrackRank(),
				locales.StudentProfileMetricTotalScore(),
				locales.StudentProfileMetricSubject(),
			}, locales.StudentProfileTrendTitle(), func() {
				a.studentChartHover = -1
				a.bump()
			})
		})

		isRank := a.studentChartMetric == 0 || a.studentChartMetric == 1

		availSubjects := a.studentProfileSubjects(prof)
		if a.studentChartMetric == 3 && len(availSubjects) > 0 {
			opts := make([]toggleCodeOption, 0, len(availSubjects))
			for _, subj := range availSubjects {
				opts = append(opts, toggleCodeOption{
					code:  subj,
					label: a.subjectName(subj, subj),
				})
			}
			toggleCodeGroup(&a.studentChartSubjects, opts, locales.StudentProfileSelectSubjects(), func() {
				a.studentChartHover = -1
				a.bump()
			})
		}

		xLabels, seriesList := a.studentChartData(p, prof)
		hasAnyPoint := false
		for _, ser := range seriesList {
			for _, pt := range ser.Points {
				if pt.Valid {
					hasAnyPoint = true
					break
				}
			}
			if hasAnyPoint {
				break
			}
		}

		if len(xLabels) == 0 || !hasAnyPoint {
			smallEmptyState(p, locales.StudentProfileChartEmpty())
			return
		}

		if len(xLabels) < 2 {
			// 单场考试仅展示本次成绩/名次摘要，避免出现无意义的“较上次持平”与“纵轴越靠上”坐标说明。
			primary := seriesList[0]
			for _, pt := range primary.Points {
				if pt.Valid {
					valText := formatScore(pt.Value)
					if isRank {
						valText = formatRankOf(int(pt.Value), pt.OutOf)
					}
					ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Align(style.Center), style.Gap(t.Space(4))).Children(func() {
						profileInlineMetric(p, locales.StudentProfileLatestRank(), valText, pt.FullLabel)
					})
					break
				}
			}
			ui.Text(locales.AnalysisSingleExamHint()).Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.Pretty(true))
			return
		}

		// 极值/进退步摘要指标卡
		a.studentChartSummaryStrip(p, isRank, seriesList)

		// 多系列图例（单科模式）
		if len(seriesList) > 1 {
			ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Align(style.Center), style.Gap(t.Space(3))).Children(func() {
				for _, ser := range seriesList {
					ui.Row().Style(style.Align(style.Center), style.Gap(t.Space(2))).Children(func() {
						ui.Box().Style(style.Width(8), style.Height(8), style.Radius(4), style.Background(ser.Color), style.NoShrink(true))
						ui.Text(ser.Label).Style(style.FontSize(captionSize(t)), style.TextColor(p.inkSecondary), style.SingleLine(true))
					})
				}
			})
		}

		a.renderStudentTrendPlot(p, isRank, xLabels, seriesList)
	})
}

// shortExamChartLabel 将冗长的标准考试名称压缩为趋势图 X 轴可区分的紧凑标签（如 26春期中 / 26 S2 Mid）。
func (a *app) shortExamChartLabel(prefix, examName string) string {
	trimmed := strings.TrimSpace(examName)
	lower := strings.ToLower(trimmed)
	short := ""

	// 提取学年起止年份（如 2025-2026 -> y1=2025, y2=2026）。
	y1, y2 := 0, 0
	if idx := strings.Index(trimmed, "-"); idx >= 4 && idx+5 <= len(trimmed) {
		p1, err1 := strconv.Atoi(trimmed[idx-4 : idx])
		p2, err2 := strconv.Atoi(trimmed[idx+1 : idx+5])
		if err1 == nil && err2 == nil && p1 >= 2000 && p2 == p1+1 {
			y1, y2 = p1, p2
		}
	}

	termTag := ""
	isSpring := false
	switch {
	case strings.Contains(trimmed, "第一学期") || strings.Contains(trimmed, "秋季") || strings.Contains(trimmed, "上学期") || strings.Contains(lower, "autumn") || strings.Contains(lower, "fall"):
		termTag = locales.ChartTermAutumnShort()
	case strings.Contains(trimmed, "第二学期") || strings.Contains(trimmed, "春季") || strings.Contains(trimmed, "下学期") || strings.Contains(lower, "spring"):
		termTag = locales.ChartTermSpringShort()
		isSpring = true
	}

	typeTag := ""
	switch {
	case strings.Contains(trimmed, "期中") || strings.Contains(lower, "midterm"):
		typeTag = locales.ChartExamMidtermShort()
	case strings.Contains(trimmed, "期末") || strings.Contains(lower, "final"):
		typeTag = locales.ChartExamFinalShort()
	case strings.Contains(trimmed, "月考") || strings.Contains(lower, "monthly"):
		typeTag = locales.ChartExamMonthlyShort()
	case strings.Contains(trimmed, "高考") || strings.Contains(lower, "gaokao"):
		typeTag = locales.ChartExamGaokaoShort()
	}

	if y1 > 0 && (termTag != "" || typeTag != "") {
		yr := y1
		if isSpring {
			yr = y2
		}
		yearTag := fmt.Sprintf("%02d", yr%100)
		if locales.ChartTermAutumnShort() == "S1" {
			parts := []string{yearTag}
			if termTag != "" {
				parts = append(parts, termTag)
			}
			if typeTag != "" {
				parts = append(parts, typeTag)
			}
			short = strings.Join(parts, " ")
		} else {
			short = yearTag + termTag + typeTag
		}
	}
	if short == "" {
		short = trimmed
	}
	combined := short
	if prefix = strings.TrimSpace(prefix); prefix != "" {
		combined = prefix + " " + short
	}
	runes := []rune(combined)
	if len(runes) > 16 {
		return string(runes[:15]) + "…"
	}
	return combined
}

func (a *app) studentChartData(p uiPalette, prof store.StudentProfile) ([]string, []studentTrendSeries) {
	palette := chartSeriesColors(p)
	var xLabels []string
	var fullLabels []string

	shortTick := func(phase, name string) string {
		return a.shortExamChartLabel(a.stageName(phase), name)
	}

	switch a.studentChartMetric {
	case 0, 1: // 年级排名 / 类别排名
		pts := make([]studentTrendPoint, 0, len(prof.Exams))
		for _, ex := range prof.Exams {
			tick := shortTick(ex.PhaseAtExam, ex.ExamName)
			xLabels = append(xLabels, tick)
			full := ex.ExamName
			if ex.PhaseAtExam != "" {
				full = fmt.Sprintf(locales.LabelQualifier(), ex.ExamName, a.stageName(ex.PhaseAtExam))
			}
			fullLabels = append(fullLabels, full)

			val := 0
			total := 0
			if a.studentChartMetric == 0 {
				val = ex.GradeRank
				total = ex.TotalStudents
			} else {
				val = ex.TrackRank
				total = ex.TrackTotalCount
			}
			pts = append(pts, studentTrendPoint{
				TickLabel: tick,
				FullLabel: full,
				Value:     float64(val),
				OutOf:     total,
				Valid:     val > 0,
			})
		}
		title := locales.StudentProfileMetricGradeRank()
		if a.studentChartMetric == 1 {
			title = locales.StudentProfileMetricTrackRank()
		}
		return xLabels, []studentTrendSeries{{
			Key:    "rank",
			Label:  title,
			Color:  palette[0],
			Points: pts,
		}}

	case 2: // 总分（串联入学总分锚点 + 历次考试总分）
		var pts []studentTrendPoint
		if prof.Student.TotalScore != nil {
			xLabels = append(xLabels, locales.StudentProfileEntryAnchor())
			pts = append(pts, studentTrendPoint{
				TickLabel: locales.StudentProfileEntryAnchor(),
				FullLabel: locales.StudentProfileEntryAnchor(),
				Value:     *prof.Student.TotalScore,
				Valid:     true,
			})
		}
		for _, ex := range prof.Exams {
			tick := shortTick(ex.PhaseAtExam, ex.ExamName)
			full := ex.ExamName
			if ex.PhaseAtExam != "" {
				full = fmt.Sprintf(locales.LabelQualifier(), ex.ExamName, a.stageName(ex.PhaseAtExam))
			}
			xLabels = append(xLabels, tick)
			pts = append(pts, studentTrendPoint{
				TickLabel: tick,
				FullLabel: full,
				Value:     ex.TotalScore,
				Valid:     ex.TotalScore > 0 || len(ex.Scores) > 0,
			})
		}
		return xLabels, []studentTrendSeries{{
			Key:    "total",
			Label:  locales.StudentProfileMetricTotalScore(),
			Color:  palette[0],
			Points: pts,
		}}

	default: // 单科成绩（多选）
		selected := a.studentChartSubjects
		if len(selected) == 0 {
			avail := a.studentProfileSubjects(prof)
			if len(avail) > 0 {
				selected = avail[:min(len(avail), 3)]
			}
		}
		entryMap := map[string]float64{}
		for _, es := range prof.EntryScores {
			entryMap[es.Subject] = es.Score
		}
		hasEntry := len(entryMap) > 0
		if hasEntry {
			xLabels = append(xLabels, locales.StudentProfileEntryAnchor())
			fullLabels = append(fullLabels, locales.StudentProfileEntryAnchor())
		}
		for _, ex := range prof.Exams {
			tick := shortTick(ex.PhaseAtExam, ex.ExamName)
			full := ex.ExamName
			if ex.PhaseAtExam != "" {
				full = fmt.Sprintf(locales.LabelQualifier(), ex.ExamName, a.stageName(ex.PhaseAtExam))
			}
			xLabels = append(xLabels, tick)
			fullLabels = append(fullLabels, full)
		}

		out := make([]studentTrendSeries, 0, len(selected))
		for sIdx, subj := range selected {
			pts := make([]studentTrendPoint, 0, len(xLabels))
			if hasEntry {
				val, ok := entryMap[subj]
				pts = append(pts, studentTrendPoint{
					TickLabel: locales.StudentProfileEntryAnchor(),
					FullLabel: locales.StudentProfileEntryAnchor(),
					Value:     val,
					Valid:     ok,
				})
			}
			for _, ex := range prof.Exams {
				val, ok := ex.Scores[subj]
				pts = append(pts, studentTrendPoint{
					TickLabel: shortTick(ex.PhaseAtExam, ex.ExamName),
					FullLabel: fmt.Sprintf(locales.LabelQualifier(), ex.ExamName, a.stageName(ex.PhaseAtExam)),
					Value:     val,
					Valid:     ok,
				})
			}
			out = append(out, studentTrendSeries{
				Key:    subj,
				Label:  a.subjectName(subj, subj),
				Color:  palette[sIdx%len(palette)],
				Points: pts,
			})
		}
		return xLabels, out
	}
}

func (a *app) studentChartSummaryStrip(p uiPalette, isRank bool, seriesList []studentTrendSeries) {
	t := p.theme
	if len(seriesList) == 0 {
		return
	}
	primary := seriesList[0]
	var validVals []studentTrendPoint
	for _, pt := range primary.Points {
		if pt.Valid {
			validVals = append(validVals, pt)
		}
	}
	if len(validVals) == 0 {
		return
	}

	ui.Box().Style(style.Width(style.Fill), style.Columns(style.Repeat(3, style.Fr(1))), style.Gap(t.Space(3))).Children(func() {
		if isRank {
			best := validVals[0]
			for _, pt := range validVals[1:] {
				if pt.Value < best.Value {
					best = pt
				}
			}
			latest := validVals[len(validVals)-1]
			latestText := formatRankOf(int(math.Round(latest.Value)), latest.OutOf)

			changeVal := locales.StudentProfileChangeSame()
			changeDir := 0
			if len(validVals) >= 2 {
				prev := validVals[len(validVals)-2]
				diff := int(math.Round(prev.Value - latest.Value))
				switch {
				case diff > 0:
					changeVal = fmt.Sprintf(locales.StudentProfileChangeUp(), formatInt(diff))
					changeDir = 1
				case diff < 0:
					changeVal = fmt.Sprintf(locales.StudentProfileChangeDown(), formatInt(-diff))
					changeDir = -1
				}
			}

			profileInlineMetric(p, locales.StudentProfileBestRank(),
				formatRank(int(math.Round(best.Value))), best.FullLabel)
			profileInlineMetric(p, locales.StudentProfileLatestRank(),
				latestText, latest.FullLabel)
			ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(t.Space(1))).Children(func() {
				ui.Text(locales.StudentProfileChangePrev()).Style(style.FontSize(captionSize(t)), style.FontWeight(500), style.TextColor(p.muted), style.Width(style.Fill), style.SingleLine(true))
				deltaText(p, changeVal, changeDir).Style(style.FontSize(titleSize(t)))
				ui.Text(primary.Label).Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.SingleLine(true))
			})
			return
		}

		// 分数摘要（多系列时跨所有已选学科汇总极值/最新/均值，避免选中三科却只显示首科）
		bestVal := validVals[0]
		bestLabel := primary.Label
		latestVal := validVals[len(validVals)-1]
		latestLabel := primary.Label
		totalSum := 0.0
		totalCount := 0
		for _, ser := range seriesList {
			var serValid []studentTrendPoint
			for _, pt := range ser.Points {
				if pt.Valid {
					serValid = append(serValid, pt)
					if pt.Value > bestVal.Value {
						bestVal = pt
						bestLabel = ser.Label
					}
					totalSum += pt.Value
					totalCount++
				}
			}
			if len(serValid) > 0 {
				last := serValid[len(serValid)-1]
				if len(seriesList) > 1 && last.Value > latestVal.Value {
					latestVal = last
					latestLabel = ser.Label
				}
			}
		}
		avg := 0.0
		if totalCount > 0 {
			avg = totalSum / float64(totalCount)
		}
		avgSub := primary.Label
		latestSub := latestVal.FullLabel
		if len(seriesList) > 1 {
			names := make([]string, 0, len(seriesList))
			for _, ser := range seriesList {
				names = append(names, ser.Label)
			}
			avgSub = strings.Join(names, locales.ListSeparator())
			latestSub = fmt.Sprintf(locales.LabelQualifier(), latestLabel, latestVal.FullLabel)
		}
		profileInlineMetric(p, locales.StudentProfileHighestScore(),
			formatScore(bestVal.Value), fmt.Sprintf(locales.LabelQualifier(), bestLabel, bestVal.FullLabel))
		profileInlineMetric(p, locales.StudentProfileLatestScore(),
			formatScore(latestVal.Value), latestSub)
		profileInlineMetric(p, locales.StudentProfileAverageScore(),
			formatScore(avg), avgSub)
	})
}

func (a *app) renderStudentTrendPlot(p uiPalette, isRank bool, xLabels []string, seriesList []studentTrendSeries) {
	t := p.theme
	x := chart.NewBand(xLabels...).Padding(0.25, 0.12)

	var allValues []float64
	for _, ser := range seriesList {
		for _, pt := range ser.Points {
			if pt.Valid {
				allValues = append(allValues, pt.Value)
			}
		}
	}
	lo, hi := chart.Extent(allValues...)
	var y chart.Linear
	if isRank {
		topMax := max(hi*1.1, 5)
		y = chart.NewLinear(topMax, 1).Nice(4)
		if y.Hi < 1 {
			y.Hi = 1
		}
		if y.Lo <= y.Hi {
			y.Lo = y.Hi + 10
		}
		y.Format = func(v float64) string {
			if v < 1 {
				return ""
			}
			return fmt.Sprintf("#%.0f", v)
		}
	} else {
		if lo == hi {
			lo = max(0, lo-10)
			hi = hi + 10
		} else {
			pad := (hi - lo) * 0.12
			lo = max(0, lo-pad)
			hi = hi + pad
		}
		y = chart.NewLinear(lo, hi).Nice(4)
	}

	yTicks := y.Ticks(4)
	if isRank && len(yTicks) > 0 {
		filtered := make([]chart.Tick, 0, len(yTicks))
		for _, tk := range yTicks {
			if tk.Value >= 1 {
				filtered = append(filtered, tk)
			}
		}
		yTicks = filtered
	}
	xTicks := x.Ticks()

	xs := make([]float32, len(xLabels))
	for i := range xLabels {
		xs[i] = x.At(i)
	}

	axisLabel := func(_ chart.Side, tick chart.Tick) {
		ui.Text(tick.Label).Style(style.NoWrap(true), style.FontSize(captionSize(t)), style.TextColor(p.muted))
	}

	chart.Plot(chart.Axes{Left: yTicks, Bottom: xTicks, Label: axisLabel, Gap: t.Space(2)}, func(area ui.Element) {
		area.Draw(func(painter *ui.Painter, r ui.Rect) {
			for _, tk := range yTicks {
				py := chart.Y(r, tk.At)
				painter.Line(r.X, py, r.X+r.W, py, 1, p.border)
			}
			for _, ser := range seriesList {
				ys := make([]float32, len(ser.Points))
				for i, pt := range ser.Points {
					if pt.Valid {
						ys[i] = y.At(pt.Value)
					} else {
						ys[i] = float32(math.NaN())
					}
				}
				if len(seriesList) == 1 {
					painter.FillPath(chart.Area(r, xs, nil, ys, chart.CurveMonotone), ser.Color.Alpha(0.14))
				}
				painter.StrokePath(chart.Line(r, xs, ys, chart.CurveMonotone), 2, ser.Color)
			}
		})

		for sIdx, ser := range seriesList {
			for i, pt := range ser.Points {
				if !pt.Valid {
					continue
				}
				py := y.At(pt.Value)
				valText := formatScore(pt.Value)
				if isRank {
					valText = formatRank(int(math.Round(pt.Value)))
				}
				chart.Point(xs[i], py, 8, 8).Key(fmt.Sprintf("sp-pt-%d-%d", sIdx, i)).
					Style(style.Radius(4), style.Background(ser.Color)).
					Tooltip(fmt.Sprintf(locales.LabelQualifier(), pt.FullLabel, fmt.Sprintf("%s %s", ser.Label, valText)))
			}
		}

		describe := func(i int) string {
			if i < 0 || i >= len(xLabels) {
				return ""
			}
			var parts []string
			title := xLabels[i]
			for _, ser := range seriesList {
				if i < len(ser.Points) && ser.Points[i].Valid {
					pt := ser.Points[i]
					if pt.FullLabel != "" {
						title = pt.FullLabel
					}
					if isRank {
						parts = append(parts, fmt.Sprintf("%s %s", ser.Label, formatRank(int(math.Round(pt.Value)))))
					} else {
						parts = append(parts, fmt.Sprintf("%s %s", ser.Label, formatScore(pt.Value)))
					}
				}
			}
			if len(parts) == 0 {
				return title
			}
			return fmt.Sprintf(locales.LabelQualifier(), title, strings.Join(parts, locales.ListSeparator()))
		}

		hoverSig := ui.NewSignal(a.studentChartHover)
		chart.Select(area, chart.Selection{
			Index:    hoverSig,
			Xs:       func() []float32 { return xs },
			Label:    locales.StudentProfileTrendTitle(),
			Describe: describe,
		})
		ui.Dynamic(func() {
			idx := hoverSig.Get()
			a.studentChartHover = idx
			if idx < 0 || idx >= len(xs) {
				return
			}
			chart.RuleX(xs[idx], 1).Style(style.Background(p.borderStrong))
			for _, ser := range seriesList {
				if idx < len(ser.Points) && ser.Points[idx].Valid {
					chart.Point(xs[idx], y.At(ser.Points[idx].Value), 12, 12).
						Style(style.Radius(6), style.Background(ser.Color), style.BorderWidth(2), style.BorderColor(p.panel))
				}
			}
			chart.Anchor(xs[idx], 1, style.Center, style.Start, func() {
				ui.Text(describe(idx)).Style(
					style.NoWrap(true),
					style.FontSize(captionSize(t)),
					style.FontWeight(style.Medium),
					style.TextColor(p.ink),
					style.Padding(t.Space(1), t.Space(2)),
					style.Radius(uiRadiusMD),
					style.Background(p.panel),
					style.BorderWidth(1),
					style.BorderColor(p.borderStrong),
				)
			})
		})
	}).Label(locales.StudentProfileTrendTitle()).Style(style.Height(220))
}

func (a *app) studentProfileExamTableSection(p uiPalette, prof store.StudentProfile) {
	t := p.theme
	panel(p).Style(style.Width(style.Fill), style.Padding(t.Space(4)), style.Gap(t.Space(3))).Children(func() {
		sectionHeading(p, locales.StudentProfileExamTableTitle(), len(prof.Exams))
		if len(prof.Exams) == 0 {
			smallEmptyState(p, locales.StudentProfileExamTableEmpty())
			return
		}

		selectedIdx := a.studentSelectedExamIdx
		if selectedIdx < 0 || selectedIdx >= len(prof.Exams) {
			selectedIdx = len(prof.Exams) - 1
		}
		// 整页由 student-profile-page 统一纵向滚动；此处按实际场次完整展开可点击列表，避免嵌套 ui.Table 双滚动条冲突。
		ui.Column().Style(style.Width(style.Fill), style.Radius(uiRadiusXL), style.BorderWidth(1), style.BorderColor(p.border), style.Overflow(style.Clip), style.Gap(0)).Children(func() {
			colPhaseW := tableColWidth(t.Space(14), locales.StudentProfileColPhase(), locales.StageG1(), 0)
			colClassW := tableColWidth(t.Space(16), locales.StudentProfileColClassSnapshot(), "高三12班", 0)
			colTotalW := tableColWidth(t.Space(16), locales.ColumnStudentTotal(), "750.0", 0)
			colGradeW := tableColWidth(t.Space(20), locales.StudentProfileColGradeRank(), formatRankOf(128, 650), 0)
			colTrackW := tableColWidth(t.Space(20), locales.StudentProfileColTrackRank(), formatRankOf(128, 650), 0)
			colClsRkW := tableColWidth(t.Space(16), locales.StudentProfileColClassRank(), formatRank(99), 0)

			ui.Row().Style(style.Width(style.Fill), style.Height(t.Space(8)), style.Padding(0, t.Space(3)), style.Gap(t.Space(2)), style.Align(style.Center), style.Background(p.panelMuted)).Children(func() {
				ui.Text(locales.StudentProfileColPhase()).Style(style.Width(colPhaseW), style.NoShrink(true), style.FontSize(captionSize(t)), style.FontWeight(style.Medium), style.TextColor(p.muted), style.SingleLine(true))
				ui.Text(locales.StudentProfileColExam()).Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.FontSize(captionSize(t)), style.FontWeight(style.Medium), style.TextColor(p.muted), style.SingleLine(true))
				ui.Text(locales.StudentProfileColClassSnapshot()).Style(style.Width(colClassW), style.NoShrink(true), style.FontSize(captionSize(t)), style.FontWeight(style.Medium), style.TextColor(p.muted), style.SingleLine(true))
				ui.Text(locales.ColumnStudentTotal()).Style(style.Width(colTotalW), style.NoShrink(true), style.FontSize(captionSize(t)), style.FontWeight(style.Medium), style.TextColor(p.muted), style.TextAlign(style.End), style.SingleLine(true))
				ui.Text(locales.StudentProfileColGradeRank()).Style(style.Width(colGradeW), style.NoShrink(true), style.FontSize(captionSize(t)), style.FontWeight(style.Medium), style.TextColor(p.muted), style.TextAlign(style.End), style.SingleLine(true))
				ui.Text(locales.StudentProfileColTrackRank()).Style(style.Width(colTrackW), style.NoShrink(true), style.FontSize(captionSize(t)), style.FontWeight(style.Medium), style.TextColor(p.muted), style.TextAlign(style.End), style.SingleLine(true))
				ui.Text(locales.StudentProfileColClassRank()).Style(style.Width(colClsRkW), style.NoShrink(true), style.FontSize(captionSize(t)), style.FontWeight(style.Medium), style.TextColor(p.muted), style.TextAlign(style.End), style.SingleLine(true))
			})
			for idx, ex := range prof.Exams {
				idx := idx
				ex := ex
				rule()
				label := ex.ExamName
				if ex.ExamDate != "" {
					label = fmt.Sprintf(locales.LabelQualifier(), ex.ExamName, ex.ExamDate)
				}
				bg := style.Transparent
				if idx == selectedIdx {
					bg = p.accentSoft
				}
				row := ui.ButtonBase().Key("sp-exam-row-"+strconv.FormatInt(ex.ExamID, 10)).Label(label).Style(
					style.Width(style.Fill),
					style.Height(tableRowHeight(t)),
					style.Padding(0, t.Space(3)),
					style.Gap(t.Space(2)),
					style.Align(style.Center),
					style.Cursor(style.CursorPointer),
					style.Background(bg),
					style.Hover(style.Background(p.hover)),
					style.Pressed(style.Background(p.pressed)),
					buttonMotion(),
				).Children(func() {
					ui.Text(a.stageName(ex.PhaseAtExam)).Style(style.Width(colPhaseW), style.NoShrink(true), style.FontSize(bodySize(t)), style.TextColor(p.ink), style.SingleLine(true))
					ui.Text(label).Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.FontSize(bodySize(t)), style.TextColor(p.ink), style.SingleLine(true)).Tooltip(label)
					ui.Text(dashOr(ex.ClassName)).Style(style.Width(colClassW), style.NoShrink(true), style.FontSize(bodySize(t)), style.TextColor(p.ink), style.SingleLine(true))
					ui.Text(formatScore(ex.TotalScore)).Style(style.Width(colTotalW), style.NoShrink(true), style.FontSize(bodySize(t)), style.FontFeatures("tnum"), style.TextAlign(style.End), style.SingleLine(true))

					gradeColor := p.ink
					if ex.GradeRank <= 0 {
						gradeColor = p.muted
					}
					ui.Text(formatRankOf(ex.GradeRank, ex.TotalStudents)).Style(style.Width(colGradeW), style.NoShrink(true), style.FontSize(bodySize(t)), style.TextColor(gradeColor), style.FontFeatures("tnum"), style.TextAlign(style.End), style.SingleLine(true))

					trackColor := p.ink
					if ex.TrackRank <= 0 {
						trackColor = p.muted
					}
					ui.Text(formatRankOf(ex.TrackRank, ex.TrackTotalCount)).Style(style.Width(colTrackW), style.NoShrink(true), style.FontSize(bodySize(t)), style.TextColor(trackColor), style.FontFeatures("tnum"), style.TextAlign(style.End), style.SingleLine(true))

					clsColor := p.ink
					if ex.ClassRank <= 0 {
						clsColor = p.muted
					}
					ui.Text(formatRank(ex.ClassRank)).Style(style.Width(colClsRkW), style.NoShrink(true), style.FontSize(bodySize(t)), style.TextColor(clsColor), style.FontFeatures("tnum"), style.TextAlign(style.End), style.SingleLine(true))
				})
				row.OnClick(func() {
					a.studentSelectedExamIdx = idx
					a.bump()
				})
			}
		})

		detailIdx := a.studentSelectedExamIdx
		if detailIdx < 0 || detailIdx >= len(prof.Exams) {
			detailIdx = len(prof.Exams) - 1
		}
		if detailIdx >= 0 && detailIdx < len(prof.Exams) {
			ex := prof.Exams[detailIdx]
			rule()
			ui.Column().Key("sp-exam-detail-"+strconv.FormatInt(ex.ExamID, 10)).
				Style(style.Width(style.Fill), style.Padding(t.Space(2), 0), style.Gap(t.Space(3))).Children(func() {
				ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Align(style.Center), style.Gap(t.Space(2))).Children(func() {
					ui.Textf(locales.StudentProfileExamDetailTitle(), ex.ExamName).
						Style(style.FontSize(bodySize(t)), style.FontWeight(600), style.TextColor(p.ink), style.Grow(1), style.Shrink(1), style.MinWidth(0))
					plainButton(locales.StudentProfileOpenExamBtn()).Key("sp-open-exam").OnClick(func() {
						a.openExamForCohort(ex.ExamID, prof.Cohort.ID)
						a.bump()
					})
				})
				subjKeys := a.sortedExamSubjectKeys(ex)
				ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Gap(spaceSM(t))).Children(func() {
					for _, subj := range subjKeys {
						val, hasScore := ex.Scores[subj]
						flag := ex.Flags[subj]
						rank := ex.SubjectRanks[subj]
						ui.Column().Style(style.MinWidth(t.Space(22)), style.Padding(spaceSM(t), spaceMD(t)), style.Radius(uiRadiusMD), style.Background(p.canvas), style.Gap(spaceXS(t))).Children(func() {
							ui.Text(a.subjectName(subj, subj)).Style(style.FontSize(captionSize(t)), style.TextColor(p.muted))
							if hasScore {
								ui.Text(formatScore(val)).Style(style.FontSize(bodySize(t)), style.FontWeight(style.Semibold), style.TextColor(p.ink), style.FontFeatures("tnum"))
							} else if flag != "" {
								badge(p, a.examFlagName(flag), toneDanger)
							}
							if rank > 0 {
								ui.Textf(locales.StudentProfileSubjectRankLabel(), formatInt(rank)).
									Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.FontFeatures("tnum"))
							}
						})
					}
				})
			})
		}
	})
}

func (a *app) subjectHasExam(key string) bool {
	if key == "" {
		return false
	}
	for _, s := range a.subjects {
		if s.Key == key {
			return s.HasExam
		}
	}
	return key != "music" && key != "pe" && key != "art" && key != "it" && key != "tech"
}

func (a *app) subjectIsAssessed(key string) bool {
	if key == "" {
		return false
	}
	for _, s := range a.subjects {
		if s.Key == key {
			return s.Assessed
		}
	}
	return key != "japanese" && key != "music" && key != "pe" && key != "art" && key != "it" && key != "tech"
}

func (a *app) teacherShowsAssessment(prof store.TeacherProfile) bool {
	if len(prof.CrossCohortScores) > 0 {
		return true
	}
	for _, ch := range prof.CohortHistories {
		if len(ch.Exams) > 0 {
			return true
		}
	}
	if prof.Teacher.Subject != "" {
		return a.subjectIsAssessed(prof.Teacher.Subject)
	}
	hasAnySubj := false
	for _, asg := range prof.Occupancy.ActiveAssignments {
		if asg.Subject != "" {
			hasAnySubj = true
			if a.subjectIsAssessed(asg.Subject) {
				return true
			}
		}
	}
	for _, ch := range prof.CohortHistories {
		for _, asg := range ch.Assignments {
			if asg.Subject != "" {
				hasAnySubj = true
				if a.subjectIsAssessed(asg.Subject) {
					return true
				}
			}
		}
	}
	return !hasAnySubj
}

func (a *app) sortedExamSubjectKeys(ex store.StudentTrackPoint) []string {
	seen := map[string]bool{}
	for k := range ex.Scores {
		if a.subjectHasExam(k) {
			seen[k] = true
		}
	}
	for k := range ex.Flags {
		if a.subjectHasExam(k) {
			seen[k] = true
		}
	}
	ordered := make([]string, 0, len(seen))
	for _, s := range a.subjects {
		if seen[s.Key] {
			ordered = append(ordered, s.Key)
			delete(seen, s.Key)
		}
	}
	var rest []string
	for k := range seen {
		rest = append(rest, k)
	}
	sortSubjectCodes(rest)
	return append(ordered, rest...)
}

func (a *app) formatExamSubjectsBrief(ex store.StudentTrackPoint) string {
	keys := a.sortedExamSubjectKeys(ex)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		if val, ok := ex.Scores[k]; ok {
			parts = append(parts, fmt.Sprintf("%s %s", a.subjectName(k, k), formatDecimal(val, 1)))
		} else if flag := ex.Flags[k]; flag != "" {
			parts = append(parts, fmt.Sprintf("%s %s", a.subjectName(k, k), a.examFlagName(flag)))
		}
	}
	if len(parts) == 0 {
		return "-"
	}
	return strings.Join(parts, locales.ListSeparator())
}

func (a *app) studentProfileEventsSection(p uiPalette, prof store.StudentProfile) {
	t := p.theme
	panel(p).Style(style.Width(style.Fill), style.Padding(t.Space(4)), style.Gap(t.Space(3))).Children(func() {
		sectionHeading(p, locales.StudentProfileEventsTitle(), len(prof.Events))
		if len(prof.Events) == 0 {
			smallEmptyState(p, locales.StudentProfileEventsEmpty())
			return
		}
		ui.Column().Style(style.Width(style.Fill), style.Gap(0)).Children(func() {
			for idx, ev := range prof.Events {
				if idx > 0 {
					rule()
				}
				evLabel, evTone := a.studentEventBadge(ev)
				transText := a.formatStudentEventTransition(ev)
				ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Align(style.Center), style.Padding(t.Space(2), 0), style.Gap(t.Space(2))).Children(func() {
					badge(p, evLabel, evTone)
					if ev.Phase != "" {
						badge(p, a.stageName(ev.Phase), toneNeutral)
					}
					ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(t.Space(36)), style.Gap(t.Space(1))).Children(func() {
						if transText != "" {
							ui.Text(transText).Style(style.FontSize(bodySize(t)), style.FontWeight(500), style.TextColor(p.ink))
						}
						if strings.TrimSpace(ev.Note) != "" {
							ui.Text(ev.Note).Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.Pretty(true))
						}
					})
					ui.Text(formatTime(ev.OccurredAt)).Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.FontFeatures("tnum"), style.NoShrink(true))
				})
			}
		})
	})
}

func (a *app) studentEventModal(p uiPalette) {
	modal(&a.studentEventModalOpen, modalProps{
		Key:        "student-event-modal",
		Title:      locales.StudentEventModalTitle(),
		Width:      modalDefaultWidth,
		OkText:     locales.Save(),
		CancelText: locales.PlanCancel(),
		OnOk: func() {
			a.submitStudentEvent()
			a.bump()
		},
		OnClose: func() {
			a.studentEventError = ""
			a.bump()
		},
	}, func() {
		a.dialogForm(func() {
			typeCodes := []string{"class_changed", "track_changed", "status_changed"}
			typeLabels := []string{
				locales.StudentEventTypeClassChanged(),
				locales.StudentEventTypeTrackChanged(),
				locales.StudentEventTypeStatusChanged(),
			}
			curTypeLabel := typeLabels[0]
			for i, code := range typeCodes {
				if code == a.studentEventType {
					curTypeLabel = typeLabels[i]
					break
				}
			}
			nextTypeLabel := curTypeLabel
			a.dialogField("stu-ev-type", locales.StudentEventTypeLabel(), "", func() {
				selectField("stu-ev-type-sel", &nextTypeLabel, typeLabels, locales.StudentEventTypeLabel(), func() {
					for i, lbl := range typeLabels {
						if lbl == nextTypeLabel {
							a.studentEventType = typeCodes[i]
							a.bump()
							break
						}
					}
				}).Style(style.Width(style.Fill))
			})

			switch a.studentEventType {
			case "class_changed":
				classes := a.studentEventClasses
				if len(classes) == 0 {
					classes = a.classes
				}
				classOpts := make([]string, 0, len(classes))
				for _, cls := range classes {
					classOpts = append(classOpts, cls.Name)
				}
				a.dialogField("stu-ev-class", locales.StudentEventTargetClass(), "", func() {
					selectField("stu-ev-class-sel", &a.studentEventClassChoice, classOpts, locales.StudentEventTargetClass()).Style(style.Width(style.Fill))
				})

			case "track_changed":
				trackCodes := []string{"physics", "history"}
				trackLabels := []string{locales.TrackPhysics(), locales.TrackHistory()}
				curTrack := trackLabels[0]
				for i, code := range trackCodes {
					if code == a.studentEventTrackChoice {
						curTrack = trackLabels[i]
						break
					}
				}
				nextTrack := curTrack
				a.dialogField("stu-ev-track", locales.StudentEventTargetTrack(), "", func() {
					selectField("stu-ev-track-sel", &nextTrack, trackLabels, locales.StudentEventTargetTrack(), func() {
						for i, lbl := range trackLabels {
							if lbl == nextTrack {
								a.studentEventTrackChoice = trackCodes[i]
								break
							}
						}
					}).Style(style.Width(style.Fill))
				})
				a.dialogField("stu-ev-elective", locales.StudentEventTargetElective(), "", func() {
					textField(&a.studentEventElective, locales.StudentEventTargetElective(), "")
				})
				langCodes := []string{"english", "japanese"}
				langLabels := []string{locales.SubjectEnglish(), locales.SubjectJapanese()}
				curLang := langLabels[0]
				for i, code := range langCodes {
					if code == a.studentEventForeignLang {
						curLang = langLabels[i]
						break
					}
				}
				nextLang := curLang
				a.dialogField("stu-ev-lang", locales.StudentEventTargetForeignLang(), "", func() {
					selectField("stu-ev-lang-sel", &nextLang, langLabels, locales.StudentEventTargetForeignLang(), func() {
						for i, lbl := range langLabels {
							if lbl == nextLang {
								a.studentEventForeignLang = langCodes[i]
								break
							}
						}
					}).Style(style.Width(style.Fill))
				})

			case "status_changed":
				stCodes := []string{"active", "transferred", "suspended", "borrowed", "left_school", "graduated"}
				stLabels := make([]string, 0, len(stCodes))
				curStatus := a.statusName(a.studentEventStatusChoice)
				for _, code := range stCodes {
					stLabels = append(stLabels, a.statusName(code))
				}
				nextStatus := curStatus
				a.dialogField("stu-ev-status", locales.StudentEventTargetStatus(), "", func() {
					selectField("stu-ev-status-sel", &nextStatus, stLabels, locales.StudentEventTargetStatus(), func() {
						for i, lbl := range stLabels {
							if lbl == nextStatus {
								a.studentEventStatusChoice = stCodes[i]
								break
							}
						}
					}).Style(style.Width(style.Fill))
				})
			}

			a.dialogField("stu-ev-note", locales.StudentEventNoteLabel(), "", func() {
				textAreaField(&a.studentEventNote, locales.StudentEventNoteLabel(), "", 2, 4)
			})
			if a.studentEventError != "" {
				notice(p, noticeDanger, a.studentEventError)
			}
		})
	})
}

// -----------------------------------------------------------------------------
// 教师执教档案详情页
// -----------------------------------------------------------------------------

func (a *app) teacherProfilePage(p uiPalette) {
	c := ui.Current()
	t := p.theme
	if a.teacherProfileLoading && a.teacherProfile.Teacher.ID != a.selectedTeacherID {
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Center), style.Justify(style.Center), style.Gap(t.Space(3))).Children(func() {
			ui.Spinner().Label(locales.TeacherProfileLoading())
			ui.Text(locales.TeacherProfileLoading()).Style(style.FontSize(bodySize(t)), style.TextColor(p.muted))
		})
		return
	}
	if a.teacherProfile.Teacher.ID != a.selectedTeacherID || a.teacherProfile.Teacher.ID <= 0 {
		detail := textOr(a.teacherProfileError, a.dataError)
		if detail == "" {
			detail = locales.TeacherProfileLoadErrorDetail()
		}
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Gap(t.Space(4))).Children(func() {
			ui.Row().Style(style.Width(style.Fill), style.Align(style.Center)).Children(func() {
				backButton(p).OnClick(func() {
					a.closeTeacherProfile()
					a.bump()
				})
			})
			errorState(p, locales.TeacherProfileLoadErrorTitle(), detail, func() {
				a.openTeacherProfileWithReturn(a.selectedTeacherID, a.teacherProfileReturnCohort)
				a.bump()
			}, nil)
		})
		return
	}

	prof := a.teacherProfile
	if toast, ok := a.takePendingExportToast(); ok {
		path := toast.path
		c.ToastAction(toast.message, locales.ExportOpenFolderAction(), func() {
			mygo.Shell.ShowItemInFolder(path)
		})
	}

	pageScroll(p, "teacher-profile-page", a.scrollState("teacher-profile"), func() {
		ui.Column().Style(style.Width(style.Fill), style.Gap(t.Space(4)), style.Padding(0, 0, t.Space(4), 0)).Children(func() {
			confirmOpen := ui.NewSignal(false)
			toggleLbl := locales.TeachersToggleInactive()
			if prof.Teacher.Status == store.TeacherStatusInactive {
				toggleLbl = locales.TeachersToggleActive()
			}
			// 顶部名片与编辑/停用操作（返回与面包屑已上移至统一顶栏，取消头像并合并重复的占用状态说明）
			occ := prof.Occupancy
			cohortNamesMap := map[int64]bool{}
			var cohortNames []string
			for _, item := range occ.ActiveAssignments {
				if !cohortNamesMap[item.CohortID] {
					cohortNamesMap[item.CohortID] = true
					cohortNames = append(cohortNames, a.cohortName(item.EnrollmentYear))
				}
			}
			joinedCohorts := strings.Join(cohortNames, locales.ListSeparator())
			var occDesc string
			switch occ.Status {
			case store.TeacherStatusActiveSingle:
				occDesc = fmt.Sprintf(locales.TeacherProfileOccSingleDesc(), joinedCohorts, formatInt(len(occ.ActiveAssignments)))
			case store.TeacherStatusActiveMulti:
				occDesc = fmt.Sprintf(locales.TeacherProfileOccMultiDesc(), joinedCohorts)
			case store.TeacherStatusIdle:
				occDesc = locales.TeacherProfileOccIdleDesc()
			default:
				occDesc = locales.TeacherProfileOccInactiveDesc()
			}

			ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Align(style.Center), style.Gap(t.Space(3))).Children(func() {
				ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(t.Space(48)), style.Gap(t.Space(1))).Children(func() {
					ui.Row().Style(style.Wrap(true), style.Align(style.Center), style.Gap(t.Space(2))).Children(func() {
						ui.Text(prof.Teacher.Name).Style(style.FontSize(titleSize(t)), style.FontWeight(500), style.SingleLine(true)).Role(ui.RoleHeading).Level(1)
						occLabel, occTone := a.teacherOccupancyBadge(prof.Occupancy.Status)
						badge(p, occLabel, occTone)
						if occ.Status == store.TeacherStatusIdle && occ.LastRelease != nil {
							target := strings.TrimSpace(a.cohortName(occ.LastRelease.EnrollmentYear) + " " + occ.LastRelease.ClassName)
							relText := fmt.Sprintf(locales.TeacherProfileReleasedFrom(),
								target, a.teacherReleaseReasonLabel(occ.LastRelease.EndReason))
							badge(p, relText, toneNeutral)
						}
					})
					metaParts := make([]string, 0, 4)
					if tno := strings.TrimSpace(prof.Teacher.TeacherNo); tno != "" {
						metaParts = append(metaParts, tno)
					}
					if subj := strings.TrimSpace(a.subjectName(prof.Teacher.Subject, prof.Teacher.Subject)); subj != "" {
						metaParts = append(metaParts, subj)
					}
					if occDesc != "" {
						metaParts = append(metaParts, occDesc)
					}
					if strings.TrimSpace(prof.Teacher.Note) != "" {
						metaParts = append(metaParts, prof.Teacher.Note)
					}
					ui.Text(strings.Join(metaParts, " · ")).
						Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.Pretty(true))
					if len(prof.Aliases) > 0 {
						ui.Row().Style(style.Wrap(true), style.Align(style.Center), style.Gap(t.Space(2))).Children(func() {
							ui.Text(locales.TeacherProfileAliasesLabel()).Style(style.FontSize(captionSize(t)), style.TextColor(p.muted))
							for _, alias := range prof.Aliases {
								badge(p, alias, toneNeutral)
							}
						})
					}
				})

				isActiveTeacher := prof.Teacher.Status != store.TeacherStatusInactive && len(prof.Occupancy.ActiveAssignments) > 0
				ui.Row().Style(style.Wrap(true), style.NoShrink(true), style.Align(style.Center), style.Gap(t.Space(2))).Children(func() {
					if a.teacherProfileReturnCohort > 0 {
						plainButton(locales.TeacherProfileBackToCohort()).OnClick(func() {
							a.closeTeacherProfile()
							a.bump()
						})
					}
					labelledButton(locales.TeacherProfileEditBtn(), iconEdit, false).OnClick(func() {
						a.openEditTeacherModal()
						a.bump()
					})
					labelledButton(locales.TeacherProfileExportExcel(), iconExport, true).OnClick(func() {
						a.chooseTeacherProfileExport()
						a.bump()
					})
					plainButton(toggleLbl).OnClick(func() {
						if isActiveTeacher {
							confirmOpen.Set(true)
						} else {
							a.toggleTeacherProfileStatus()
							a.bump()
						}
					})
				})
			})
			confirmTitle := fmt.Sprintf(locales.LabelQualifier(), toggleLbl, prof.Teacher.Name)
			ui.Show(confirmOpen, func() {
				open := true
				modal(&open, modalProps{
					Key:        "teacher-toggle-status",
					Title:      confirmTitle,
					Width:      modalWidthConfirm,
					OkText:     toggleLbl,
					CancelText: locales.PlanCancel(),
					OnOk: func() {
						confirmOpen.Set(false)
						a.toggleTeacherProfileStatus()
						a.bump()
					},
					OnClose: func() {
						confirmOpen.Set(false)
					},
				}, func() {
					ui.Textf(locales.TeacherDeactivateActiveBody(), prof.Teacher.Name).
						Style(style.FontSize(bodySize(t)), style.LineHeight(1.5), style.TextColor(p.inkSecondary), style.Pretty(true))
				})
			})

			if a.dataError != "" {
				notice(p, noticeDanger, a.dataError)
			}

			showsAssessment := a.teacherShowsAssessment(prof)
			if showsAssessment {
				bestScore := "-"
				latestScore := "-"
				if len(prof.CrossCohortScores) > 0 {
					hi := prof.CrossCohortScores[0].PersonalScore
					for _, pt := range prof.CrossCohortScores {
						if pt.PersonalScore > hi {
							hi = pt.PersonalScore
						}
					}
					bestScore = formatScore(hi)
					latestScore = formatScore(prof.CrossCohortScores[len(prof.CrossCohortScores)-1].PersonalScore)
				}
				panel(p).Style(style.Width(style.Fill), style.Padding(t.Space(3), t.Space(4))).Children(func() {
					ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Align(style.Center), style.Gap(t.Space(4))).Children(func() {
						profileInlineMetric(p, locales.TeacherProfileMetricCohorts(), formatInt(len(prof.CohortHistories)), "")
						profileInlineMetric(p, locales.TeacherProfileMetricAssessments(), formatInt(len(prof.CrossCohortScores)), "")
						profileInlineMetric(p, locales.TeacherProfileMetricBestScore(), bestScore, "")
						profileInlineMetric(p, locales.TeacherProfileMetricLatestScore(), latestScore, "")
					})
				})
			} else {
				notice(p, noticeInfo, locales.TeacherProfileNonAssessedHint())
				panel(p).Style(style.Width(style.Fill), style.Padding(t.Space(3), t.Space(4))).Children(func() {
					ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Align(style.Center), style.Gap(t.Space(4))).Children(func() {
						profileInlineMetric(p, locales.TeacherProfileMetricCohorts(), formatInt(len(prof.CohortHistories)), "")
						profileInlineMetric(p, locales.TeacherProfileMetricActiveClasses(), formatInt(len(prof.Occupancy.ActiveAssignments)), "")
					})
				})
			}

			// 5. 当前在任班级与最近考核表现（含班主任徽章与空闲快捷跳转）
			a.teacherProfileActiveSection(p, prof)

			// 6. 跨届个人得分趋势图（按届分色；非考核学科不展示考核趋势）
			if showsAssessment {
				a.teacherProfileChartSection(p, prof)
			}

			// 7. 按届折叠的历史带班与历次考核履历
			a.teacherProfileHistorySection(p, prof, showsAssessment)
		})
	})
}

func (a *app) teacherProfileOccupancyCard(p uiPalette, prof store.TeacherProfile) {
	t := p.theme
	occ := prof.Occupancy
	occLabel, occTone := a.teacherOccupancyBadge(occ.Status)

	cohortNamesMap := map[int64]bool{}
	var cohortNames []string
	for _, item := range occ.ActiveAssignments {
		if !cohortNamesMap[item.CohortID] {
			cohortNamesMap[item.CohortID] = true
			cohortNames = append(cohortNames, a.cohortName(item.EnrollmentYear))
		}
	}
	joinedCohorts := strings.Join(cohortNames, locales.ListSeparator())

	var desc string
	switch occ.Status {
	case store.TeacherStatusActiveSingle:
		desc = fmt.Sprintf(locales.TeacherProfileOccSingleDesc(), joinedCohorts, formatInt(len(occ.ActiveAssignments)))
	case store.TeacherStatusActiveMulti:
		desc = fmt.Sprintf(locales.TeacherProfileOccMultiDesc(), joinedCohorts)
	case store.TeacherStatusIdle:
		desc = locales.TeacherProfileOccIdleDesc()
	default:
		desc = locales.TeacherProfileOccInactiveDesc()
	}

	panel(p).Style(style.Width(style.Fill), style.Padding(t.Space(4)), style.Gap(t.Space(2))).Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Align(style.Center), style.Gap(t.Space(2))).Children(func() {
			ui.Text(locales.TeacherProfileOccupancyTitle()).Style(style.FontSize(sectionSize(t)), style.FontWeight(600), style.TextColor(p.ink))
			badge(p, occLabel, occTone)
			ui.Spacer()
			if occ.Status == store.TeacherStatusIdle && occ.LastRelease != nil {
				target := strings.TrimSpace(a.cohortName(occ.LastRelease.EnrollmentYear) + " " + occ.LastRelease.ClassName)
				relText := fmt.Sprintf(locales.TeacherProfileReleasedFrom(),
					target, a.teacherReleaseReasonLabel(occ.LastRelease.EndReason))
				badge(p, relText, toneNeutral)
			}
		})
		ui.Text(desc).Style(style.FontSize(bodySize(t)), style.TextColor(p.inkSecondary), style.Pretty(true))
	})
}

func (a *app) teacherProfileActiveSection(p uiPalette, prof store.TeacherProfile) {
	t := p.theme
	occ := prof.Occupancy

	panel(p).Style(style.Width(style.Fill), style.Padding(t.Space(4)), style.Gap(t.Space(3))).Children(func() {
		sectionHeading(p, locales.TeacherProfileActiveDutiesTitle(), len(occ.ActiveAssignments))
		if len(occ.ActiveAssignments) == 0 {
			if prof.Teacher.Status != store.TeacherStatusInactive {
				ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Align(style.Center), style.Gap(t.Space(3))).Children(func() {
					ui.Text(locales.TeacherProfileIdleCardHint()).Style(style.FontSize(bodySize(t)), style.TextColor(p.muted), style.Grow(1), style.Shrink(1), style.MinWidth(t.Space(48)), style.Pretty(true))
					labelledButton(locales.TeacherProfileGoAssignBtn(), iconArrowRight, true).OnClick(func() {
						a.teacherProfileOpen = false
						a.teacherProfileReturnCohort = 0
						for _, co := range a.cohorts {
							if co.CurrentPhase != store.PhaseGraduated {
								a.openCohortDetail(co.ID)
								a.cohortDetailTab = 1
								break
							}
						}
						a.navigateTo(pageCohorts)
						a.bump()
					})
				})
			} else {
				smallEmptyState(p, locales.TeacherProfileOccInactiveDesc())
			}
			return
		}

		// 索引各届最近一次考试表现
		latestByCohort := map[int64]*store.TeacherExamHistory{}
		for i := range prof.CohortHistories {
			ch := &prof.CohortHistories[i]
			if len(ch.Exams) > 0 {
				latestByCohort[ch.CohortID] = &ch.Exams[len(ch.Exams)-1]
			}
		}

		ui.Column().Style(style.Width(style.Fill), style.Gap(0)).Children(func() {
			for idx, item := range occ.ActiveAssignments {
				if idx > 0 {
					rule()
				}
				title := item.TeachingGroupName
				if item.Role == "head_teacher" {
					title = item.ClassName
				} else if title == "" {
					title = item.ClassName
				}
				ui.Column().Style(style.Width(style.Fill), style.Padding(t.Space(2), 0), style.Gap(t.Space(1))).Children(func() {
					ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Align(style.Center), style.Gap(t.Space(2))).Children(func() {
						ui.Text(dashOr(title)).Style(style.FontSize(bodySize(t)), style.FontWeight(600), style.TextColor(p.ink), style.SingleLine(true))
						dutyMeta := []string{a.cohortName(item.EnrollmentYear), a.stageName(item.Phase)}
						if item.Subject != "" {
							dutyMeta = append(dutyMeta, a.subjectName(item.Subject, item.Subject))
						}
						if item.Role != "head_teacher" {
							dutyMeta = append(dutyMeta, a.teacherRoleLabel(item.Role))
						}
						ui.Text(strings.Join(dutyMeta, " · ")).Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.SingleLine(true))
						if item.Role == "head_teacher" {
							badge(p, locales.TeacherProfileRoleHead(), toneSuccess)
						}
					})
					if item.Role != "head_teacher" {
						if ex := latestByCohort[item.CohortID]; ex != nil {
							var matchedRow *store.StoredResultRow
							for rIdx := range ex.ClassRows {
								r := &ex.ClassRows[rIdx]
								if item.Subject != "" && r.Subject != item.Subject {
									continue
								}
								if (item.TeachingGroupID > 0 && r.TeachingGroupName == item.TeachingGroupName) ||
									(item.ClassName != "" && r.ClassName == item.ClassName) {
									matchedRow = r
									break
								}
							}
							if matchedRow != nil {
								ui.Textf(locales.TeacherProfileLatestPerf(),
									ex.ExamName,
									formatScore(ex.Score),
									formatScore(matchedRow.ClassAverage),
									formatScore(matchedRow.PassScore)).
									Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.FontFeatures("tnum"), style.Pretty(true))
							}
						}
					}
				})
			}
		})
	})
}

func (a *app) teacherProfileChartSection(p uiPalette, prof store.TeacherProfile) {
	t := p.theme
	panel(p).Style(style.Width(style.Fill), style.Padding(t.Space(4)), style.Gap(t.Space(3))).Children(func() {
		sectionHeading(p, locales.TeacherProfileCrossChartTitle(), len(prof.CrossCohortScores))
		if len(prof.CrossCohortScores) == 0 {
			smallEmptyState(p, locales.TeacherProfileCrossChartEmpty())
			return
		}
		if len(prof.CrossCohortScores) == 1 {
			pt := prof.CrossCohortScores[0]
			ui.Column().Style(style.Width(style.Fill), style.Gap(t.Space(2))).Children(func() {
				ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Align(style.Center), style.Gap(t.Space(2))).Children(func() {
					ui.Text(pt.ExamName).Style(style.FontSize(bodySize(t)), style.FontWeight(500), style.TextColor(p.ink))
					ui.Spacer()
					ui.Textf(locales.AnalysisScorePoints(), formatScore(pt.PersonalScore)).
						Style(style.FontSize(bodySize(t)), style.FontWeight(600), style.TextColor(p.ink), style.FontFeatures("tnum"))
				})
				ui.Text(locales.AnalysisSingleExamHint()).Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.Pretty(true))
			})
			return
		}

		// 从 CohortHistories 映射每条考核记录所属的届别（EnrollmentYear）
		yearByAssessment := map[int64]int{}
		var cohortYears []int
		seenYear := map[int]bool{}
		for _, ch := range prof.CohortHistories {
			for _, ex := range ch.Exams {
				yearByAssessment[ex.AssessmentID] = ch.EnrollmentYear
				if !seenYear[ch.EnrollmentYear] {
					seenYear[ch.EnrollmentYear] = true
					cohortYears = append(cohortYears, ch.EnrollmentYear)
				}
			}
		}
		sort.Ints(cohortYears)

		palette := chartSeriesColors(p)
		colorByYear := map[int]style.Color{}
		for idx, yr := range cohortYears {
			colorByYear[yr] = palette[idx%len(palette)]
		}

		if len(cohortYears) > 0 {
			ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Align(style.Center), style.Gap(t.Space(3))).Children(func() {
				for _, yr := range cohortYears {
					ui.Row().Style(style.Align(style.Center), style.Gap(t.Space(2))).Children(func() {
						ui.Box().Style(style.Width(8), style.Height(8), style.Radius(4), style.Background(colorByYear[yr]), style.NoShrink(true))
						ui.Text(a.cohortName(yr)).Style(style.FontSize(captionSize(t)), style.TextColor(p.inkSecondary), style.SingleLine(true))
					})
				}
			})
		}

		xLabels := make([]string, len(prof.CrossCohortScores))
		vals := make([]float64, len(prof.CrossCohortScores))
		pointYears := make([]int, len(prof.CrossCohortScores))
		for i, pt := range prof.CrossCohortScores {
			yr := yearByAssessment[pt.AssessmentID]
			pointYears[i] = yr
			prefix := ""
			if yr > 0 {
				prefix = fmt.Sprintf("%02d", yr%100)
			}
			xLabels[i] = a.shortExamChartLabel(prefix, pt.ExamName)
			vals[i] = pt.PersonalScore
		}

		x := chart.NewBand(xLabels...).Padding(0.25, 0.12)
		lo, hi := chart.Extent(vals...)
		if lo == hi {
			lo = max(0, lo-10)
			hi = hi + 10
		} else {
			pad := (hi - lo) * 0.12
			lo = max(0, lo-pad)
			hi = hi + pad
		}
		y := chart.NewLinear(lo, hi).Nice(4)
		yTicks := y.Ticks(4)
		xTicks := x.Ticks()

		xs := make([]float32, len(prof.CrossCohortScores))
		ys := make([]float32, len(prof.CrossCohortScores))
		for i, v := range vals {
			xs[i] = x.At(i)
			ys[i] = y.At(v)
		}

		axisLabel := func(_ chart.Side, tick chart.Tick) {
			ui.Text(tick.Label).Style(style.NoWrap(true), style.FontSize(captionSize(t)), style.TextColor(p.muted))
		}

		chart.Plot(chart.Axes{Left: yTicks, Bottom: xTicks, Label: axisLabel, Gap: t.Space(2)}, func(area ui.Element) {
			area.Draw(func(painter *ui.Painter, r ui.Rect) {
				for _, tk := range yTicks {
					py := chart.Y(r, tk.At)
					painter.Line(r.X, py, r.X+r.W, py, 1, p.border)
				}
				// 按届分组连线（同一届历次考试连接成折线，跨届点按色彩区分）
				for _, yr := range cohortYears {
					col := colorByYear[yr]
					var segX, segY []float32
					for i := range prof.CrossCohortScores {
						if pointYears[i] == yr {
							segX = append(segX, xs[i])
							segY = append(segY, ys[i])
						}
					}
					if len(segX) >= 2 {
						painter.StrokePath(chart.Line(r, segX, segY, chart.CurveMonotone), 2, col)
					}
				}
				if len(cohortYears) == 0 && len(xs) >= 2 {
					painter.StrokePath(chart.Line(r, xs, ys, chart.CurveMonotone), 2, p.info)
				}
			})

			for i, pt := range prof.CrossCohortScores {
				col := p.info
				if cYr, ok := colorByYear[pointYears[i]]; ok {
					col = cYr
				}
				yrPrefix := ""
				if pointYears[i] > 0 {
					yrPrefix = a.cohortName(pointYears[i]) + " "
				}
				chart.Point(xs[i], ys[i], 9, 9).Key("tp-pt-"+strconv.Itoa(i)).
					Style(style.Radius(uiRadiusFull), style.Background(col)).
					Tooltip(fmt.Sprintf(locales.LabelQualifier(), yrPrefix+pt.ExamName, formatScore(pt.PersonalScore)))
			}

			describe := func(i int) string {
				if i < 0 || i >= len(prof.CrossCohortScores) {
					return ""
				}
				pt := prof.CrossCohortScores[i]
				yrPrefix := ""
				if pointYears[i] > 0 {
					yrPrefix = a.cohortName(pointYears[i]) + " "
				}
				return fmt.Sprintf(locales.LabelQualifier(), yrPrefix+pt.ExamName, formatScore(pt.PersonalScore))
			}
			hoverSig := ui.NewSignal(a.teacherChartHover)
			chart.Select(area, chart.Selection{
				Index:    hoverSig,
				Xs:       func() []float32 { return xs },
				Label:    locales.TeacherProfileCrossChartTitle(),
				Describe: describe,
			})
			ui.Dynamic(func() {
				idx := hoverSig.Get()
				a.teacherChartHover = idx
				if idx < 0 || idx >= len(xs) {
					return
				}
				col := p.info
				if cYr, ok := colorByYear[pointYears[idx]]; ok {
					col = cYr
				}
				chart.RuleX(xs[idx], 1).Style(style.Background(p.borderStrong))
				chart.Point(xs[idx], ys[idx], 12, 12).Style(style.Radius(6), style.Background(col), style.BorderWidth(2), style.BorderColor(p.panel))
				chart.Anchor(xs[idx], 1, style.Center, style.Start, func() {
					ui.Text(describe(idx)).Style(
						style.NoWrap(true),
						style.FontSize(captionSize(t)),
						style.FontWeight(style.Medium),
						style.TextColor(p.ink),
						style.Padding(t.Space(1), t.Space(2)),
						style.Radius(uiRadiusMD),
						style.Background(p.panel),
						style.BorderWidth(1),
						style.BorderColor(p.borderStrong),
					)
				})
			})
		}).Label(locales.TeacherProfileCrossChartTitle()).Style(style.Height(220))
	})
}

func (a *app) teacherProfileHistorySection(p uiPalette, prof store.TeacherProfile, showsAssessment bool) {
	t := p.theme
	if a.teacherCohortExpanded == nil {
		a.teacherCohortExpanded = map[int64]bool{}
	}

	panel(p).Style(style.Width(style.Fill), style.Padding(t.Space(4)), style.Gap(t.Space(3))).Children(func() {
		sectionHeading(p, locales.TeacherProfileHistoryTitle(), len(prof.CohortHistories))
		if len(prof.CohortHistories) == 0 {
			smallEmptyState(p, locales.TeacherProfileHistoryEmpty())
			return
		}

		for idx, ch := range prof.CohortHistories {
			if idx > 0 {
				rule()
			}
			ch := ch
			expanded, exists := a.teacherCohortExpanded[ch.CohortID]
			if !exists {
				expanded = ch.CurrentPhase != store.PhaseGraduated
			}
			statusLbl := locales.TeacherProfileHistoryCohortActive()
			if ch.CurrentPhase == store.PhaseGraduated {
				statusLbl = locales.TeacherProfileHistoryCohortGraduated()
			}
			summaryPart := fmt.Sprintf(locales.TeacherProfileHistorySummary(), formatInt(len(ch.Assignments)), formatInt(len(ch.Exams)))
			if !showsAssessment {
				summaryPart = fmt.Sprintf(locales.TeacherProfileHistoryDutiesOnly(), formatInt(len(ch.Assignments)))
			}
			headerTitle := strings.Join([]string{
				a.cohortName(ch.EnrollmentYear),
				statusLbl,
				summaryPart,
			}, " · ")

			a.teacherCohortExpanded[ch.CohortID] = expanded
			collapsibleSection(p, "tch-hist-"+strconv.FormatInt(ch.CohortID, 10), &expanded, headerTitle, func() {
				ui.Column().Style(style.Width(style.Fill), style.Padding(t.Space(2), 0, t.Space(2), t.Space(4)), style.Gap(t.Space(3))).Children(func() {
					if len(ch.Assignments) > 0 {
						ui.Text(locales.TeacherProfileCohortDutiesTitle()).
							Style(style.FontSize(captionSize(t)), style.FontWeight(600), style.TextColor(p.muted))
						ui.Column().Style(style.Width(style.Fill), style.Gap(0)).Children(func() {
							for aIdx, asg := range ch.Assignments {
								if aIdx > 0 {
									rule()
								}
								title := asg.TeachingGroupName
								if asg.Role == "head_teacher" || title == "" {
									title = asg.ClassName
								}
								ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Align(style.Center), style.Gap(spaceSM(t)), style.Padding(spaceSM(t), 0)).Children(func() {
									ui.Text(dashOr(title)).Style(style.FontSize(bodySize(t)), style.FontWeight(style.Semibold), style.TextColor(p.ink))
									meta := []string{a.stageName(asg.Phase)}
									if asg.Subject != "" {
										meta = append(meta, a.subjectName(asg.Subject, asg.Subject))
									}
									if asg.Role == "head_teacher" {
										meta = append(meta, locales.TeacherProfileRoleHead())
									} else {
										meta = append(meta, a.teacherRoleLabel(asg.Role))
									}
									ui.Text(strings.Join(meta, " · ")).Style(style.FontSize(captionSize(t)), style.TextColor(p.muted))
									ui.Spacer()
									if asg.Status == "ended" {
										statusText := locales.TeacherProfileDutyEnded()
										if asg.EndReason != "" {
											statusText = statusText + " · " + a.teacherReleaseReasonLabel(asg.EndReason)
										}
										badge(p, statusText, toneNeutral)
									} else {
										badge(p, locales.TeacherProfileDutyActive(), toneSuccess)
									}
								})
							}
						})
					}

					if showsAssessment && len(ch.Exams) > 0 {
						ui.Text(locales.TeacherProfileCohortExamsTitle()).
							Style(style.FontSize(captionSize(t)), style.FontWeight(600), style.TextColor(p.muted))
						ui.Column().Style(style.Width(style.Fill), style.Gap(0)).Children(func() {
							for eIdx, ex := range ch.Exams {
								if eIdx > 0 {
									rule()
								}
								ui.Column().Style(style.Width(style.Fill), style.Padding(t.Space(2), 0), style.Gap(t.Space(2))).Children(func() {
									ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Align(style.Center), style.Gap(t.Space(2))).Children(func() {
										badge(p, a.stageName(ex.PhaseAtExam), toneNeutral)
										ui.Text(ex.ExamName).Style(style.FontSize(bodySize(t)), style.FontWeight(600), style.TextColor(p.ink), style.Grow(1), style.Shrink(1), style.MinWidth(0), style.SingleLine(true))
										if ex.ExamDate != "" {
											ui.Text(ex.ExamDate).Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.FontFeatures("tnum"))
										}
										badge(p, a.subjectName(ex.Subject, ex.Subject), toneAccent)
										ui.Textf(locales.AnalysisScorePoints(), formatScore(ex.Score)).
											Style(style.FontSize(bodySize(t)), style.FontWeight(600), style.TextColor(p.ink), style.FontFeatures("tnum"))
									})
									if len(ex.GroupPoints) > 0 {
										pts := make([]string, 0, len(ex.GroupPoints))
										for _, gp := range ex.GroupPoints {
											pts = append(pts, formatScore(gp))
										}
										ui.Textf(locales.TeacherProfileGroupPoints(), strings.Join(pts, locales.ListSeparator())).
											Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.FontFeatures("tnum"))
									}
									for _, row := range ex.ClassRows {
										ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Align(style.Center), style.Gap(t.Space(3))).Children(func() {
											ui.Text(dashOr(row.TeachingGroupName)).Style(style.FontSize(captionSize(t)), style.FontWeight(500), style.TextColor(p.ink))
											ui.Textf(locales.LabelQualifier(), locales.AnalysisClassAvg(), formatScore(row.ClassAverage)).
												Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.FontFeatures("tnum"))
											ui.Textf(locales.LabelQualifier(), locales.AnalysisImprovementScore(), formatScore(row.ImprovementScore)).
												Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.FontFeatures("tnum"))
											ui.Textf(locales.LabelQualifier(), locales.AnalysisPassScore(), formatScore(row.PassScore)).
												Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.FontFeatures("tnum"))
											ui.Textf(locales.LabelQualifier(), locales.AnalysisCompletionScore(), formatScore(row.CompletionScore)).
												Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.FontFeatures("tnum"))
											ui.Textf(locales.LabelQualifier(), fmt.Sprintf("%s %s", locales.AnalysisRank(), formatRank(row.Rank)), formatScore(row.Total)).
												Style(style.FontSize(captionSize(t)), style.FontWeight(600), style.TextColor(p.ink), style.FontFeatures("tnum"))
										})
									}
								})
							}
						})
					}
				})
			}, func() {
				a.teacherCohortExpanded[ch.CohortID] = expanded
			})
		}
	})
}

func (a *app) editTeacherModal(p uiPalette) {
	modal(&a.editTeacherOpen, modalProps{
		Key:        "edit-teacher-modal",
		Title:      locales.TeacherProfileEditTitle(),
		Width:      modalDefaultWidth,
		OkText:     locales.Save(),
		CancelText: locales.PlanCancel(),
		OnOk: func() {
			a.submitEditTeacher()
			a.bump()
		},
		OnClose: func() {
			a.editTeacherError = ""
			a.bump()
		},
	}, func() {
		a.dialogForm(func() {
			a.dialogField("edit-t-name", locales.ColumnName(), "", func() {
				textField(&a.editTeacherName, locales.ColumnName(), "")
			})
			subjLabels := make([]string, 0, len(a.subjects))
			subjCodes := make([]string, 0, len(a.subjects))
			curSubj := ""
			for _, s := range a.subjects {
				if !s.Enabled && s.Key != a.editTeacherSubject {
					continue
				}
				lbl := a.subjectName(s.Key, s.Name)
				subjLabels = append(subjLabels, lbl)
				subjCodes = append(subjCodes, s.Key)
				if s.Key == a.editTeacherSubject {
					curSubj = lbl
				}
			}
			if curSubj == "" && len(subjLabels) > 0 {
				curSubj = subjLabels[0]
				a.editTeacherSubject = subjCodes[0]
			}
			nextSubj := curSubj
			a.dialogField("edit-t-subj", locales.TeacherSubject(), "", func() {
				selectField("edit-t-subj-sel", &nextSubj, subjLabels, locales.TeacherSubject(), func() {
					for i, lbl := range subjLabels {
						if lbl == nextSubj {
							a.editTeacherSubject = subjCodes[i]
							break
						}
					}
				}).Style(style.Width(style.Fill))
			})
			a.dialogField("edit-t-no", locales.TeacherNoOptional(), "", func() {
				textField(&a.editTeacherNo, locales.TeacherNoOptional(), "")
			})
			a.dialogField("edit-t-note", locales.TeacherProfileNoteLabel(), "", func() {
				textAreaField(&a.editTeacherNote, locales.TeacherProfileNoteLabel(), "", 2, 4)
			})
			if a.editTeacherError != "" {
				notice(p, noticeDanger, a.editTeacherError)
			}
		})
	})
}
