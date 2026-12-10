package main

import (
	"context"
	"fmt"
	"sort"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"tally/internal/store"
	"tally/locales"
)

type qualityExamOverview struct {
	ExamID     int64
	ExamLabel  string
	CohortID   int64
	CohortName string
	GradeLevel string
	Issues     []store.ExamQualityIssue
}

type qualityGroup struct {
	Key    string
	Issues []store.ExamQualityIssue
}

func (a *app) reloadQuality(ctx context.Context) {
	if a.store == nil {
		return
	}
	var (
		summaries []store.ExamQualitySummary
		runs      []store.ImportRun
		err       error
	)
	summaries, err = a.store.ListExamQualitySummaries(ctx)
	if err != nil {
		a.qualityError = err.Error()
		return
	}
	overviews := make([]qualityExamOverview, 0, len(summaries))
	for _, summary := range summaries {
		overviews = append(overviews, qualityExamOverview{
			ExamID: summary.ExamID, ExamLabel: summary.ExamName, CohortID: summary.CohortID,
			CohortName: summary.CohortName, GradeLevel: summary.GradeLevel, Issues: summary.Issues,
		})
	}
	runs, err = a.store.ListAllImportRuns(ctx)
	if err != nil {
		a.qualityError = err.Error()
		return
	}
	a.qualityImports = map[int64]string{}
	for _, run := range runs {
		a.qualityImports[run.ID] = importFileLabel(run)
	}
	a.qualityImportOptions = a.qualityImportFilterOptions(overviews, runs)
	if a.qualityImportRun != 0 && a.qualityImportOptions[a.qualityImportRun] == "" {
		a.qualityImportRun = 0
	}
	a.qualityExams = overviews
	a.qualityLoaded = true
	a.qualityError = ""
}

// qualityImportFilterOptions 构造数据质量页的导入记录选项：
// 只列质量问题实际引用的记录，文件名重复时按数据项区分；
// 没有任何问题引用导入记录时返回 nil，页面上隐藏这个筛选。
func (a *app) qualityImportFilterOptions(overviews []qualityExamOverview, runs []store.ImportRun) map[int64]string {
	byID := make(map[int64]store.ImportRun, len(runs))
	for _, run := range runs {
		byID[run.ID] = run
	}
	referenced := map[int64]bool{}
	for _, overview := range overviews {
		for _, issue := range overview.Issues {
			if issue.ImportRunID > 0 {
				referenced[issue.ImportRunID] = true
			}
		}
	}
	if len(referenced) == 0 {
		return nil
	}
	labels := make(map[int64]string, len(referenced))
	counts := map[string]int{}
	for id := range referenced {
		labels[id] = importFileLabel(byID[id])
		counts[labels[id]]++
	}
	for id, label := range labels {
		if counts[label] > 1 {
			labels[id] = fmt.Sprintf(locales.LabelQualifier(), label, importKindName(byID[id].DataKind))
		}
	}
	return labels
}

type qualityListRowKind int

const (
	qualityRowExam qualityListRowKind = iota
	qualityRowGroup
	qualityRowIssue
)

type qualityListRow struct {
	Kind     qualityListRowKind
	Key      string
	Overview qualityExamOverview
	GroupKey string
	Count    int
	Issue    store.ExamQualityIssue
}

func buildQualityRows(visible []qualityExamOverview) []qualityListRow {
	rows := make([]qualityListRow, 0, len(visible)*4)
	for _, overview := range visible {
		rows = append(rows, qualityListRow{
			Kind:     qualityRowExam,
			Key:      fmt.Sprintf("exam:%d:%d", overview.ExamID, overview.CohortID),
			Overview: overview,
		})
		for _, group := range qualityIssueGroups(overview.Issues) {
			rows = append(rows, qualityListRow{
				Kind:     qualityRowGroup,
				Key:      fmt.Sprintf("group:%d:%d:%s", overview.ExamID, overview.CohortID, group.Key),
				Overview: overview,
				GroupKey: group.Key,
				Count:    len(group.Issues),
			})
			for idx, issue := range group.Issues {
				rows = append(rows, qualityListRow{
					Kind:     qualityRowIssue,
					Key:      fmt.Sprintf("issue:%d:%d:%s:%d:%s:%d", overview.ExamID, overview.CohortID, group.Key, idx, issue.Code, issue.Row),
					Overview: overview,
					Issue:    issue,
				})
			}
		}
	}
	return rows
}

func (a *app) qualityPage(p uiPalette) {
	t := p.theme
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
	if !a.qualityLoaded {
		a.reloadQuality(context.Background())
	}
	visible := a.visibleQuality()
	blocking, warnings := 0, 0
	for _, overview := range visible {
		for _, issue := range overview.Issues {
			if issue.Severity == "blocking" {
				blocking++
			} else {
				warnings++
			}
		}
	}
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Gap(t.Space(4))).Children(func() {
		pageHeading(p, locales.NavQuality(), locales.QualityPageSubtitle(), func() {
			plainButton(locales.ExamRevalidate()).OnClick(func() {
				a.reloadQuality(context.Background())
				if a.qualityError == "" {
					a.notifyMain(locales.QualityRevalidatedToast())
				}
				a.bump()
			})
		})
		if a.qualityError != "" {
			notice(p, noticeDanger, a.qualityError)
		}
		ui.Row().Style(s.Width(s.Fill), s.MinHeight(controlHeight(t)), s.Align(s.Center), s.Wrap(true), s.Gap(t.Space(2))).Children(func() {
			segmentedField(&a.qualitySeverity,
				[]string{locales.ExamQualityAll(), locales.ExamQualityBlocking(),
					locales.ExamQualityWarnings()}, locales.ExamQualitySeverity(), a.bump)
			a.qualityItemFilter(p)
			if a.qualityImportOptions != nil {
				a.qualityImportFilter(p)
			}
			ui.Spacer()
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
		})
		if len(visible) == 0 {
			if a.qualitySeverity != 0 || a.qualityDataItem != "" || a.qualityImportRun != 0 {
				emptyState(p, iconQuality, locales.FilterEmptyTitle(), locales.FilterEmptyHint(), func() {
					plainButton(locales.ClearFilters()).OnClick(func() {
						a.qualitySeverity = 0
						a.qualityDataItem = ""
						a.qualityImportRun = 0
						a.bump()
					})
				})
				return
			}
			emptyState(p, iconQuality, locales.ExamQualityEmpty(), locales.ExamQualityEmptyHint(), nil)
			return
		}
		rows := buildQualityRows(visible)
		ui.List(rows, func(entry qualityListRow) string { return entry.Key }, func(entry qualityListRow, _ ui.ListRow) {
			switch entry.Kind {
			case qualityRowExam:
				overview := entry.Overview
				ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space(1)), s.Padding(t.Space(1), 0)).Children(func() {
					rule()
					btn := linkRow(p, overview.ExamLabel, func() {
						ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(0)).Children(func() {
							ui.Text(overview.ExamLabel).Style(s.FontSize(bodySize(t)), s.FontWeight(600), s.SingleLine(true), s.MinWidth(0), s.Shrink(1)).Tooltip(overview.ExamLabel)
							ui.Textf(locales.ExamQualityCohortMeta(), overview.CohortName,
								a.stageName(overview.GradeLevel)).Style(s.FontSize(captionSize(t)), s.TextColor(p.muted), s.SingleLine(true), s.MinWidth(0), s.Shrink(1))
						})
						ui.Text(locales.View()).Style(s.FontSize(captionSize(t)), s.FontWeight(500), s.TextColor(p.ink), s.NoShrink(true))
						ui.Icon(iconArrowRight).Style(s.Width(iconSizeSM), s.Height(iconSizeSM), s.TextColor(p.muted), s.NoShrink(true))
					})
					btn.OnClick(func() {
						a.openQualityExam(overview)
					})
				})
			case qualityRowGroup:
				ui.Column().Style(s.Width(s.Fill), s.Padding(t.Space(2), 0, t.Space(1), 0)).Children(func() {
					sectionHeading(p, a.qualityDataItemName(entry.GroupKey), entry.Count)
				})
			case qualityRowIssue:
				overview := entry.Overview
				issue := entry.Issue
				var onFix func()
				if qualityIssueInlineFixable(issue) {
					onFix = func() {
						a.openQualityFix(overview, issue)
					}
				}
				a.qualityIssueRow(p, issue, func() {
					a.openQualityIssue(overview, issue)
				}, onFix)
			}
		}).Label(locales.NavQuality()).Style(s.Grow(1), s.Shrink(1), s.MinHeight(0), s.Width(s.Fill), s.Height(s.Fill))
	})
}

func (a *app) qualityItemFilter(p uiPalette) {
	t := p.theme
	keys := []string{"", "roster", "scores", "cutoffs", "targets", "groups"}
	labels := make([]string, 0, len(keys))
	for _, key := range keys {
		if key == "" {
			labels = append(labels, locales.ExamQualityAllItems())
			continue
		}
		labels = append(labels, a.qualityDataItemName(key))
	}
	chosen := labels[0]
	for index, key := range keys {
		if key == a.qualityDataItem {
			chosen = labels[index]
		}
	}
	next := chosen
	selectField("quality-data-item", &next, labels, locales.ExamQualityDataItem(), func() {
		for index, label := range labels {
			if label == next {
				if a.qualityDataItem != keys[index] {
					a.qualityDataItem = keys[index]
					a.bump()
				}
				break
			}
		}
	}).Style(s.Width(t.Space(40)))
}

func (a *app) qualityImportFilter(p uiPalette) {
	t := p.theme
	ids := make([]int64, 0, len(a.qualityImportOptions))
	for id := range a.qualityImportOptions {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	labels := []string{locales.ExamQualityAllImports()}
	for _, id := range ids {
		labels = append(labels, a.qualityImportOptions[id])
	}
	chosen := locales.ExamQualityAllImports()
	for _, id := range ids {
		if id == a.qualityImportRun {
			chosen = a.qualityImportOptions[id]
			break
		}
	}
	next := chosen
	selectField("quality-import", &next, labels, locales.ExamQualityImport(), func() {
		for index, label := range labels {
			if label == next {
				var target int64
				if index > 0 {
					target = ids[index-1]
				}
				if a.qualityImportRun != target {
					a.qualityImportRun = target
					a.bump()
				}
				break
			}
		}
	}).Style(s.Width(t.Space(48)))
}

func qualityIssueInlineFixable(issue store.ExamQualityIssue) bool {
	if issue.StudentNo == "" {
		return false
	}
	switch issue.Code {
	case "missing_track", "score_out_of_range", "missing_scores", "missing_score":
		return true
	default:
		return false
	}
}

func (a *app) qualityIssueText(issue store.ExamQualityIssue) string {
	switch issue.Code {
	case "missing_score":
		who := strings.TrimSpace(issue.ClassName + " " + issue.Name)
		if strings.TrimSpace(issue.StudentNo) != "" {
			who = fmt.Sprintf(locales.LabelQualifier(), issue.Name, issue.StudentNo)
		}
		if issue.Subject != "" && who != "" {
			return fmt.Sprintf(locales.ExamIssueMissingSubjectScore(), who, a.subjectName(issue.Subject, issue.Subject))
		}
		if who != "" {
			return fmt.Sprintf(locales.ExamQualityStudentMissingScoresNoID(), who)
		}
		return locales.PlanIssueMissingScore()
	case "no_roster", "missing_track", "missing_scores", "score_out_of_range",
		"score_without_roster", "zero_class_target", "empty_stat_group",
		"zero_stat_group_target", "missing_cutoff":
		return a.examQualityText(issue)
	default:
		return locales.ExamIssueUnknown()
	}
}

func (a *app) qualityIssueRow(p uiPalette, issue store.ExamQualityIssue, open func(), onFix func()) {
	t := p.theme
	tone := toneWarning
	if issue.Severity == "blocking" {
		tone = toneDanger
	}
	label := a.qualityIssueText(issue)
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(t.Space(2))).Children(func() {
		element := listRowButton(label).
			Style(s.Height(0), s.MinHeight(t.Space(14)), s.Padding(t.Space(3), t.Space(3)), s.Grow(1), s.Shrink(1), s.MinWidth(0))
		element.Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Start), s.Gap(t.Space(2))).Children(func() {
				badge(p, a.examSeverityName(issue.Severity), tone)
				ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(0)).Children(func() {
					ui.Text(label).Style(s.FontSize(bodySize(t)), s.Pretty(true))
					if meta := a.qualityIssueMeta(issue); meta != "" {
						ui.Text(meta).Style(s.FontSize(captionSize(t)), s.TextColor(p.muted), s.SingleLine(true), s.MinWidth(0), s.Shrink(1)).Tooltip(meta)
					}
				})
				ui.Icon(iconArrowRight).Style(s.Width(iconSizeSM), s.Height(iconSizeSM), s.TextColor(p.muted), s.NoShrink(true))
			})
		})
		element.OnClick(func() {
			open()
		})
		if onFix != nil {
			fixBtn := labelledButton(locales.QualityFixInline(), iconEdit, false)
			fixBtn.Label(locales.QualityFixInline() + " " + issue.StudentNo)
			fixBtn.OnClick(func() {
				onFix()
			})
		}
	})
}

func (a *app) openQualityFix(overview qualityExamOverview, issue store.ExamQualityIssue) {
	if a.store == nil || issue.StudentNo == "" {
		return
	}
	ctx := context.Background()
	entries, _, err := a.store.ListExamRoster(ctx, store.ExamRosterFilter{
		ExamID:   overview.ExamID,
		CohortID: overview.CohortID,
		Query:    issue.StudentNo,
		PageSize: 20,
	})
	if err != nil {
		a.qualityError = err.Error()
		a.bump()
		return
	}
	var matched *store.ExamRosterEntry
	for idx := range entries {
		if entries[idx].StudentNo == issue.StudentNo {
			matched = &entries[idx]
			break
		}
	}
	if matched == nil {
		a.openQualityIssue(overview, issue)
		return
	}
	a.qualityFixExamID = overview.ExamID
	a.qualityFixCohortID = overview.CohortID
	a.qualityFixExamName = overview.ExamLabel
	a.qualityFixStudentID = matched.StudentID
	a.qualityFixStudentNo = matched.StudentNo
	a.qualityFixStudentName = matched.Name
	a.qualityFixIssue = issue
	a.qualityFixTrack = matched.Track
	if a.qualityFixTrack == "" {
		for _, tr := range a.tracks {
			if tr.Enabled {
				a.qualityFixTrack = tr.Key
				break
			}
		}
	}
	a.qualityFixSubject = issue.Subject
	if a.qualityFixSubject == "" {
		for _, sub := range a.subjects {
			if sub.Enabled {
				a.qualityFixSubject = sub.Key
				break
			}
		}
	}
	a.qualityFixScore = 0
	a.qualityFixFlag = ""
	a.qualityFixError = ""
	a.qualityFixOpen = true
	a.bump()
}

func (a *app) qualityFixDrawer(p uiPalette) {
	subtitle := fmt.Sprintf("%s · %s", a.qualityFixExamName,
		fmt.Sprintf(locales.LabelQualifier(), a.qualityFixStudentName, a.qualityFixStudentNo))
	sideDrawer(&a.qualityFixOpen, sideDrawerProps{
		Key:      "quality-fix",
		Title:    locales.QualityFixInline(),
		Subtitle: subtitle,
		Width:    460,
	}, func() {
		notice(p, noticeWarning, a.qualityIssueText(a.qualityFixIssue))
		if a.qualityFixError != "" {
			notice(p, noticeDanger, a.qualityFixError)
		}
		if a.qualityFixIssue.Code == "missing_track" {
			trackLabels := make([]string, 0, len(a.tracks))
			trackKeys := make([]string, 0, len(a.tracks))
			chosen := ""
			for _, tr := range a.tracks {
				if !tr.Enabled {
					continue
				}
				lbl := a.trackName(tr.Key, tr.Name)
				trackLabels = append(trackLabels, lbl)
				trackKeys = append(trackKeys, tr.Key)
				if tr.Key == a.qualityFixTrack {
					chosen = lbl
				}
			}
			if chosen == "" && len(trackLabels) > 0 {
				chosen = trackLabels[0]
				a.qualityFixTrack = trackKeys[0]
			}
			formFieldItem(p, locales.QualityFixTrackLabel(), "", false, func() {
				next := chosen
				selectField("quality-fix-track", &next, trackLabels, locales.QualityFixTrackLabel(), func() {
					for idx, lbl := range trackLabels {
						if lbl == next {
							a.qualityFixTrack = trackKeys[idx]
							break
						}
					}
				}).Style(s.Width(s.Fill))
			})
			return
		}
		subjLabels := make([]string, 0, len(a.subjects))
		subjKeys := make([]string, 0, len(a.subjects))
		chosenSubj := ""
		for _, sub := range a.subjects {
			if !sub.Enabled {
				continue
			}
			lbl := a.subjectName(sub.Key, sub.Name)
			subjLabels = append(subjLabels, lbl)
			subjKeys = append(subjKeys, sub.Key)
			if sub.Key == a.qualityFixSubject {
				chosenSubj = lbl
			}
		}
		if chosenSubj == "" && len(subjLabels) > 0 {
			chosenSubj = subjLabels[0]
			a.qualityFixSubject = subjKeys[0]
		}
		formFieldItem(p, locales.ColumnSubject(), "", false, func() {
			next := chosenSubj
			selectField("quality-fix-subject", &next, subjLabels, locales.ColumnSubject(), func() {
				for idx, lbl := range subjLabels {
					if lbl == next {
						if a.qualityFixSubject != subjKeys[idx] {
							a.qualityFixSubject = subjKeys[idx]
							a.bump()
						}
						break
					}
				}
			}).Style(s.Width(s.Fill))
		})
		flagKeys := []string{"", "absent", "violation", "cheating", "invalid"}
		flagLabels := []string{
			"-",
			a.examFlagName("absent"),
			a.examFlagName("violation"),
			a.examFlagName("cheating"),
			a.examFlagName("invalid"),
		}
		chosenFlag := flagLabels[0]
		for idx, k := range flagKeys {
			if k == a.qualityFixFlag {
				chosenFlag = flagLabels[idx]
				break
			}
		}
		formFieldItem(p, locales.QualityFixFlagLabel(), "", false, func() {
			next := chosenFlag
			selectField("quality-fix-flag", &next, flagLabels, locales.QualityFixFlagLabel(), func() {
				for idx, lbl := range flagLabels {
					if lbl == next {
						if a.qualityFixFlag != flagKeys[idx] {
							a.qualityFixFlag = flagKeys[idx]
							a.bump()
						}
						break
					}
				}
			}).Style(s.Width(s.Fill))
		})
		if a.qualityFixFlag == "" {
			maxMark := 150.0
			for _, sub := range a.subjects {
				if sub.Key == a.qualityFixSubject && sub.FullMark > 0 {
					maxMark = sub.FullMark
					break
				}
			}
			formFieldItem(p, locales.QualityFixScoreLabel(), "", false, func() {
				numberField(&a.qualityFixScore, 0, maxMark, 0.5, locales.QualityFixScoreLabel()).Style(s.Width(s.Fill))
			})
		}
	}, func() {
		plainButton(locales.PlanCancel()).OnClick(func() {
			a.qualityFixOpen = false
			a.bump()
		})
		primaryButton(locales.Save()).OnClick(func() {
			a.saveQualityFix()
		})
	}, a.bump)
}

func (a *app) saveQualityFix() {
	if a.store == nil || a.qualityFixStudentID == 0 {
		return
	}
	ctx := context.Background()
	var err error
	if a.qualityFixIssue.Code == "missing_track" {
		err = a.store.UpdateExamRosterTrack(ctx, a.qualityFixExamID, a.qualityFixCohortID,
			a.qualityFixStudentID, a.qualityFixTrack)
	} else {
		var scorePtr *float64
		if a.qualityFixFlag == "" {
			v := a.qualityFixScore
			scorePtr = &v
		}
		err = a.store.UpdateExamScore(ctx, a.qualityFixExamID, a.qualityFixCohortID,
			a.qualityFixStudentID, a.qualityFixSubject, scorePtr, a.qualityFixFlag)
	}
	if err != nil {
		a.qualityFixError = err.Error()
		a.bump()
		return
	}
	a.qualityFixOpen = false
	a.qualityFixError = ""
	a.notifyMain(locales.QualityFixSaved())
	a.reloadQuality(ctx)
	if a.selectedExamID == a.qualityFixExamID {
		a.reloadExamData(ctx)
	}
	a.reloadAssessments(ctx)
	a.reloadWorkspaceSummary(ctx)
	a.bump()
}

func (a *app) qualityIssueMeta(issue store.ExamQualityIssue) string {
	parts := make([]string, 0, 4)
	switch issue.Code {
	case "missing_track", "missing_scores", "missing_score", "score_out_of_range":
		// 学号/班级已在标签里，meta 不再重复。
	case "zero_class_target":
		// 班级名已在标签里，meta 不再重复。
	default:
		if issue.StudentNo != "" {
			parts = append(parts, issue.StudentNo)
		}
		if issue.ClassName != "" {
			parts = append(parts, issue.ClassName)
		}
	}
	if issue.ImportRunID != 0 {
		if label := a.qualityImports[issue.ImportRunID]; label != "" {
			parts = append(parts, label)
		}
	}
	if issue.Row > 0 {
		parts = append(parts, fmt.Sprintf(locales.ExamQualityRow(), issue.Row))
	}
	result := ""
	for index, part := range parts {
		if index > 0 {
			result += locales.ListSeparator()
		}
		result += part
	}
	return result
}

func qualityIssueGroups(issues []store.ExamQualityIssue) []qualityGroup {
	order := []string{"roster", "scores", "cutoffs", "targets", "groups"}
	grouped := map[string][]store.ExamQualityIssue{}
	for _, issue := range issues {
		key := qualityIssueKey(issue)
		grouped[key] = append(grouped[key], issue)
	}
	result := make([]qualityGroup, 0, len(order))
	for _, key := range order {
		if len(grouped[key]) == 0 {
			continue
		}
		result = append(result, qualityGroup{Key: key, Issues: grouped[key]})
	}
	return result
}

func qualityIssueKey(issue store.ExamQualityIssue) string {
	switch issue.Code {
	case "no_roster", "missing_track", "missing_scores":
		return "roster"
	case "missing_score", "score_out_of_range", "score_without_roster":
		return "scores"
	case "missing_cutoff":
		return "cutoffs"
	case "zero_class_target":
		return "targets"
	case "empty_stat_group", "zero_stat_group_target":
		return "groups"
	default:
		return "scores"
	}
}

func (a *app) qualityDataItemName(key string) string {
	switch key {
	case "roster":
		return locales.ExamKindRoster()
	case "scores":
		return locales.ExamKindScores()
	case "cutoffs":
		return locales.ExamKindCutoffs()
	case "targets":
		return locales.ExamKindTargets()
	case "groups":
		return locales.ExamTabGroups()
	default:
		return key
	}
}

func (a *app) openQualityExam(overview qualityExamOverview) {
	if a.store == nil {
		return
	}
	a.setExamSelectionState(overview.ExamID, overview.CohortID)
	a.examTab = 5
	a.page = pageExams
	a.lastPage = pageExams
	a.reloadExamData(context.Background())
	a.bump()
}

func (a *app) openQualityIssue(overview qualityExamOverview, issue store.ExamQualityIssue) {
	if a.store == nil {
		return
	}
	a.setExamSelectionState(overview.ExamID, overview.CohortID)
	a.examTab = qualityIssueTab(issue.Code)
	if issue.StudentNo != "" {
		a.examRosterQuery = issue.StudentNo
		a.examScoreQuery = issue.StudentNo
	}
	a.page = pageExams
	a.lastPage = pageExams
	a.reloadExamData(context.Background())
	a.bump()
}

func qualityIssueTab(code string) int {
	switch code {
	case "missing_scores", "missing_score", "score_out_of_range", "score_without_roster":
		return 1
	case "missing_cutoff":
		return 2
	case "zero_class_target":
		return 3
	case "empty_stat_group", "zero_stat_group_target":
		return 4
	default:
		return 0
	}
}

func (a *app) visibleQuality() []qualityExamOverview {
	severity := ""
	switch a.qualitySeverity {
	case 1:
		severity = "blocking"
	case 2:
		severity = "warning"
	}
	result := make([]qualityExamOverview, 0, len(a.qualityExams))
	for _, overview := range a.qualityExams {
		issues := make([]store.ExamQualityIssue, 0, len(overview.Issues))
		for _, issue := range overview.Issues {
			if severity != "" && issue.Severity != severity {
				continue
			}
			if a.qualityDataItem != "" && qualityIssueKey(issue) != a.qualityDataItem {
				continue
			}
			if a.qualityImportRun != 0 && issue.ImportRunID != a.qualityImportRun {
				continue
			}
			issues = append(issues, issue)
		}
		if len(issues) == 0 {
			continue
		}
		overview.Issues = issues
		result = append(result, overview)
	}
	return result
}
