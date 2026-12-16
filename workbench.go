package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"weak"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"tally/internal/assessment"
	"tally/internal/calc"
	"tally/internal/pipeline"
	"tally/internal/store"
	"tally/locales"
)

type publishedVersion struct {
	PlanName string
	Version  store.PlanVersion
}

func (a *app) reloadPublished(ctx context.Context) {
	a.published = nil
	if a.store == nil {
		return
	}
	for _, plan := range a.plans {
		versions, err := a.store.ListVersions(ctx, plan.ID)
		if err != nil {
			a.loadError = err.Error()
			return
		}
		for _, version := range versions {
			if version.Status == "published" {
				a.published = append(a.published, publishedVersion{PlanName: plan.Name, Version: version})
			}
		}
	}
	sort.Slice(a.published, func(i, j int) bool {
		if a.published[i].PlanName != a.published[j].PlanName {
			return a.published[i].PlanName < a.published[j].PlanName
		}
		return a.published[i].Version.Version < a.published[j].Version.Version
	})
	if a.publishedByLabel(a.calculateVersion) == nil && len(a.published) > 0 {
		a.calculateVersion = a.versionLabel(a.published[0])
	}
}

func (a *app) versionLabel(item publishedVersion) string {
	return fmt.Sprintf("%s v%d", item.PlanName, item.Version.Version)
}

func (a *app) versionOptions() []string {
	options := make([]string, 0, len(a.published))
	for _, item := range a.published {
		options = append(options, a.versionLabel(item))
	}
	return options
}

func (a *app) publishedByLabel(label string) *publishedVersion {
	for index := range a.published {
		if a.versionLabel(a.published[index]) == label {
			return &a.published[index]
		}
	}
	return nil
}

func (a *app) labelForVersionID(id int64) string {
	for _, item := range a.published {
		if item.Version.ID == id {
			return a.versionLabel(item)
		}
	}
	return ""
}

// runOptionLabel 是一条核算记录在下拉里的文字：类型、时间、方案版本。
func (a *app) runOptionLabel(run store.AssessmentRunSummary) string {
	kind := locales.AssessmentRunTrial()
	if run.IsOfficial {
		kind = locales.AssessmentRunOfficial()
	}
	return fmt.Sprintf("%s · %s · %s", kind, formatTime(run.CreatedAt), a.labelForVersionID(run.PlanVersionID))
}

func (a *app) runOptions() []string {
	options := make([]string, 0, len(a.assessmentRuns))
	for _, run := range a.assessmentRuns {
		options = append(options, a.runOptionLabel(run))
	}
	return options
}

func (a *app) runIDForLabel(label string) (int64, bool) {
	for _, run := range a.assessmentRuns {
		if a.runOptionLabel(run) == label {
			return run.ID, true
		}
	}
	return 0, false
}

func (a *app) selectAssessmentRun(id int64) {
	a.assessmentRunChosen = true
	a.assessmentRunID = id
	a.loadAssessmentDetail(context.Background())
	a.bump()
}

func (a *app) reloadAssessments(ctx context.Context) {
	if a.store == nil {
		return
	}
	items, err := a.store.ListAssessmentOverview(ctx)
	if err != nil {
		a.assessmentError = localizeErrorMessage(err.Error())
		return
	}
	a.assessments = items
	found := false
	for _, item := range items {
		if item.AssessmentID == a.selectedAssessmentID {
			found = true
			break
		}
	}
	if !found {
		a.selectedAssessmentID = 0
		a.assessmentRows = nil
		a.assessmentPersonal = nil
		a.invalidateClassSummaryCache()
		if len(items) > 0 {
			a.selectAssessment(items[0].AssessmentID)
		}
		return
	}
	if a.selectedAssessmentID != 0 {
		a.loadAssessmentDetail(ctx)
	}
}

func (a *app) selectedAssessmentOverview() *store.AssessmentOverview {
	for index := range a.assessments {
		if a.assessments[index].AssessmentID == a.selectedAssessmentID {
			return &a.assessments[index]
		}
	}
	return nil
}

func (a *app) selectAssessment(id int64) {
	a.selectedAssessmentID = id
	a.assessmentBusy = false
	a.nextAssessmentReqID()
	a.assessmentError = ""
	a.assessmentMessage = ""
	a.assessmentRunChosen = false
	a.assessmentRunID = 0
	st := a.boundaryState()
	st.open = false
	st.errorText = ""
	st.staleIssues = nil
	a.closeResultDetail()
	a.loadAssessmentDetail(context.Background())
	a.bump()
}

func (a *app) loadAssessmentDetail(ctx context.Context) {
	if a.store == nil || a.selectedAssessmentID == 0 {
		return
	}
	detail, err := a.store.LoadAssessmentContext(ctx, a.selectedAssessmentID)
	if err != nil {
		a.assessmentError = localizeErrorMessage(err.Error())
		return
	}
	a.assessmentContext = detail
	if !detail.Assessment.Archived {
		if classes, cerr := a.store.ListClasses(ctx, detail.Cohort.ID, detail.Stage.ID); cerr == nil {
			a.boundaryState().stageHasClasses = len(classes) > 0
		} else {
			a.boundaryState().stageHasClasses = false
		}
	} else {
		a.boundaryState().stageHasClasses = false
	}
	if detail.Assessment.PlanVersion != 0 {
		if label := a.labelForVersionID(detail.Assessment.PlanVersion); label != "" {
			a.calculateVersion = label
		}
	}
	a.assessmentRuns, err = a.store.ListAssessmentRuns(ctx, a.selectedAssessmentID)
	if err != nil {
		a.assessmentError = localizeErrorMessage(err.Error())
		return
	}
	if !a.assessmentRunChosen || !a.runExists(a.assessmentRunID) {
		a.assessmentRunChosen = false
		a.assessmentRunID = a.defaultRunID()
	}
	a.closeResultDetail()
	if a.assessmentRunID == 0 {
		a.assessmentRun = store.ResultRun{}
		a.assessmentRows = nil
		a.assessmentPersonal = nil
		a.invalidateClassSummaryCache()
		a.assessmentOfficialStale = false
		a.assessmentOfficialStaleItems = nil
		a.refreshBoundaryOverrideCount(ctx)
		return
	}
	run, rows, personal, err := a.store.AssessmentRunDetail(ctx, a.selectedAssessmentID, a.assessmentRunID)
	if err != nil {
		if !errors.Is(err, store.ErrNotFound) {
			a.assessmentError = localizeErrorMessage(err.Error())
			return
		}
		a.assessmentRunChosen = false
		a.assessmentRunID = 0
		a.assessmentRuns = nil
		a.assessmentRun = store.ResultRun{}
		a.assessmentRows = nil
		a.assessmentPersonal = nil
		a.invalidateClassSummaryCache()
		a.assessmentOfficialStale = false
		a.assessmentOfficialStaleItems = nil
		return
	}
	a.assessmentRun = run
	a.assessmentRows = rows
	a.assessmentPersonal = personal
	a.invalidateClassSummaryCache()
	a.loadAssessmentStaleness(ctx)
	a.refreshBoundaryOverrideCount(ctx)
}

// defaultRunID 默认显示的核算：最近一次正式核算，没有正式核算时取最近一次试算。
func (a *app) defaultRunID() int64 {
	for _, run := range a.assessmentRuns {
		if run.IsOfficial {
			return run.ID
		}
	}
	if len(a.assessmentRuns) > 0 {
		return a.assessmentRuns[0].ID
	}
	return 0
}

func (a *app) latestOfficialRun() store.AssessmentRunSummary {
	for _, run := range a.assessmentRuns {
		if run.IsOfficial {
			return run
		}
	}
	return store.AssessmentRunSummary{}
}

func (a *app) runExists(id int64) bool {
	for _, run := range a.assessmentRuns {
		if run.ID == id {
			return true
		}
	}
	return false
}

// loadAssessmentStaleness 对比当前数据与最新正式核算的输入摘要，
// 得到需要重新计算时的提示数据项。
func (a *app) loadAssessmentStaleness(ctx context.Context) {
	a.assessmentOfficialStale = false
	a.assessmentOfficialStaleItems = nil
	official := a.latestOfficialRun()
	if official.ID == 0 {
		return
	}
	var officialItems []string
	var officialStale bool
	var err error
	if official.ID == a.assessmentRun.ID {
		officialItems, officialStale, err = a.staleInputItems(ctx, a.assessmentRun)
	} else {
		detail, _, _, detailErr := a.store.AssessmentRunDetail(ctx, a.selectedAssessmentID, official.ID)
		if detailErr != nil {
			a.assessmentError = detailErr.Error()
			return
		}
		officialItems, officialStale, err = a.staleInputItems(ctx, detail)
	}
	if err != nil {
		a.assessmentError = localizeErrorMessage(err.Error())
		return
	}
	a.assessmentOfficialStale = officialStale
	a.assessmentOfficialStaleItems = officialItems
}

// staleInputItems 对比一次核算保存的输入摘要与当前数据，
// 返回变化的数据项与是否需要重新计算；
// 旧运行没有摘要时回退整体哈希对比，此时没有数据项清单。
func (a *app) staleInputItems(ctx context.Context, run store.ResultRun) ([]string, bool, error) {
	if a.assessmentContext.Assessment.Archived || strings.Contains(run.InputSummary, `"mode":"archived"`) {
		return nil, false, nil
	}
	version, err := a.store.GetVersion(ctx, run.PlanVersionID)
	if err != nil {
		return nil, false, err
	}
	data, err := a.store.LoadAssessmentData(ctx, a.selectedAssessmentID)
	if err != nil {
		return nil, false, err
	}
	if strings.TrimSpace(run.InputSummary) != "" {
		summary, err := store.InputSummary(version.Config, data)
		if err != nil {
			return nil, false, err
		}
		changed, err := store.ChangedInputItems(run.InputSummary, summary)
		if err != nil {
			return nil, false, err
		}
		return changed, len(changed) > 0, nil
	}
	hash, err := store.InputHash(version.Config, data)
	if err != nil {
		return nil, false, err
	}
	return nil, run.InputHash != hash, nil
}

func (a *app) assessmentPage(p uiPalette) {
	c := ui.Current()
	a.consumeExportToast()
	if a.studentProfileOpen && a.selectedStudentID > 0 {
		a.studentProfilePage(p)
		return
	}
	if a.teacherProfileOpen && a.selectedTeacherID > 0 {
		a.teacherProfilePage(p)
		return
	}
	t := p.theme
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Gap(t.Space(2.5))).Children(func() {
		if a.assessmentError != "" {
			notice(p, noticeDanger, a.assessmentError)
			if st := a.boundaryState(); len(st.staleIssues) > 0 {
				if overview := a.selectedAssessmentOverview(); overview != nil && !overview.Archived {
					ui.Row().Style(style.Width(style.Fill), style.Align(style.Center)).Children(func() {
						labelledButton(locales.BoundaryReviewButton(), iconSliders, false).OnClick(func() {
							a.openBoundaryModal()
							a.bump()
						})
					})
				}
			}
		}
		if len(a.assessments) == 0 {
			pageHeading(p, locales.AssessmentTitle(), "", nil)
			emptyState(p, iconEmptyBatch, locales.AssessmentEmpty(), locales.AssessmentEmptyHint(), func() {
				labelledButton(locales.AssessmentNewExam(), iconPlus, true).OnClick(func() {
					a.openNewExam()
					a.bump()
				})
			})
			return
		}
		if len(a.assessments) <= 1 {
			ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.MinWidth(0), style.MinHeight(0), style.Overflow(style.Clip)).Children(func() {
				a.assessmentDetail(p)
			})
		} else {
			winW := c.Size().Peek().Width
			availW := max(0, winW-a.effectiveSidebarWidth(t)-2*pagePadding)
			if availW > 0 {
				maxSidebar := min(210, availW*0.24)
				if a.batchSidebarWidth == 0 || a.batchSidebarWidth > maxSidebar {
					a.batchSidebarWidth = maxSidebar
				}
			}
			widthSig := ui.NewSignal(a.batchSidebarWidth)
			ui.Watch(widthSig.Get, func(w, _ float32) {
				a.batchSidebarWidth = w
			})
			ui.Split(widthSig, func() {
				ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.MinWidth(0), style.MinHeight(0), style.Overflow(style.Clip), style.Padding(0, t.Space(5), 0, 0)).Children(func() {
					a.assessmentList(p)
				})
			}, func() {
				ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.MinWidth(0), style.MinHeight(0), style.Overflow(style.Clip), style.Padding(0, 0, 0, t.Space(5))).Children(func() {
					a.assessmentDetail(p)
				})
			}).Limits(ui.SplitLimits{FirstMin: 120, SecondMin: 320}).Style(style.Grow(1), style.MinHeight(0))
		}
	})
	a.boundaryModal(p)
}

func (a *app) assessmentList(p uiPalette) {
	t := p.theme
	if a.batchSidebarWidth == 0 {
		a.batchSidebarWidth = t.Space(64)
	}
	listPanel(p, locales.AssessmentListTitle(), len(a.assessments), func() {
		ui.ScrollView().Key("assessment-list-scroll").TrackScroll(a.scrollState("assessment-list")).Style(style.Grow(1), style.Shrink(1), style.MinHeight(0), style.Width(style.Fill), style.Padding(0, t.Space(3), 0, 0)).Children(func() {
			ui.Column().Style(style.Width(style.Fill), style.Gap(t.Space(1))).Children(func() {
				for _, item := range a.assessments {
					item := item
					selected := item.AssessmentID == a.selectedAssessmentID
					label := a.assessmentOverviewLabel(item)
					rowStyle := []style.Attr{
						style.Height(0),
						style.MinHeight(t.Space(14)),
						style.Padding(t.Space(3), t.Space(3)),
						style.Align(style.Start),
					}
					if selected {
						rowStyle = append(rowStyle, style.Background(p.fill))
					}
					row := listRowButton(label).
						Key("assessment-item-" + strconv.FormatInt(item.AssessmentID, 10)).
						Style(rowStyle...)
					row.Children(func() {
						ui.Column().Style(style.Width(style.Fill), style.MinWidth(0), style.Gap(t.Space(0.5))).Children(func() {
							ui.Text(label).Style(style.FontSize(bodySize(t)), style.FontWeight(500), style.SingleLine(true), style.MinWidth(0), style.Shrink(1)).Tooltip(label)
							meta := fmt.Sprintf(locales.AssessmentListMeta(), a.academicYearLabel(item.AcademicYearStart),
								a.examTermName(item.Term),
								fmt.Sprintf(locales.AssessmentCountScores(), formatInt(item.ScoreCount)))
							ui.Text(meta).
								Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.SingleLine(true), style.MinWidth(0), style.Shrink(1)).Tooltip(meta)
						})
					})
					row.OnClick(func() {
						a.selectAssessment(item.AssessmentID)
						a.bump()
					})
				}
			})
		})
	})
}

func (a *app) assessmentOverviewLabel(item store.AssessmentOverview) string {
	return fmt.Sprintf(locales.AssessmentOption(), item.CohortName, a.examTypeName(item.ExamType))
}

func (a *app) assessmentMissingItems(overview store.AssessmentOverview) []string {
	items := []struct {
		label string
		count int
	}{
		{locales.ExamTabScores(), overview.ScoreCount},
		{locales.ExamTabCutoffs(), overview.CutoffCount},
		{locales.ExamTabTargets(), overview.TargetCount},
	}
	missing := make([]string, 0, len(items))
	for _, item := range items {
		if item.count == 0 {
			missing = append(missing, item.label)
		}
	}
	return missing
}

func (a *app) assessmentReady(overview store.AssessmentOverview) bool {
	return len(a.assessmentMissingItems(overview)) == 0
}

func (a *app) assessmentDetail(p uiPalette) {
	overview := a.selectedAssessmentOverview()
	if overview == nil {
		emptyState(p, iconEmptyBatch, locales.AssessmentSelectHint(), "", nil)
		return
	}
	t := p.theme
	stage := 0
	switch {
	case overview.Archived:
		stage = 2
	case !a.assessmentReady(*overview):
		stage = 0
	case overview.Status == "calculated" && !a.assessmentOfficialStale:
		stage = 2
	default:
		stage = 1
	}
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.MinHeight(0), style.Gap(t.Space(2))).Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(t.Space(3))).Children(func() {
			ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(t.Space(0.5))).Children(func() {
				ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Align(style.Center), style.Gap(t.Space(2))).Children(func() {
					ui.Text(overview.ExamName).Style(style.FontSize(titleSize(t)), style.FontWeight(style.Medium), style.LineHeight(1.3), style.SingleLine(true), style.MinWidth(0), style.Shrink(1)).Tooltip(overview.ExamName).
						Role(ui.RoleHeading).Level(1)
					badge(p, a.examTypeName(overview.ExamType), toneAccent)
					badge(p, overview.CohortName, toneNeutral)
					badge(p, a.stageName(overview.GradeLevel), toneNeutral)
					if overview.Archived {
						badge(p, locales.ExamArchivedBadge(), toneWarning)
					}
				})
				ui.Textf(locales.AssessmentDetailMeta(), a.academicYearLabel(overview.AcademicYearStart),
					a.examTermName(overview.Term), overview.ExamDate).Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.FontFeatures("tnum"), style.SingleLine(true))
			})
			status, statusLabel := a.assessmentStatusDisplay(*overview)
			statusBadge(p, status, statusLabel)
		})
		if len(a.assessmentRows) == 0 {
			a.assessmentSteps(p, stage)
		}
		a.assessmentActions(p, *overview)
		if len(a.assessmentRows) == 0 {
			pageScroll(p, "assessment-checklist-scroll", a.scrollState("assessment-checklist"), func() {
				ui.Column().Style(style.Width(style.Fill), style.Gap(t.Space(4))).Children(func() {
					a.assessmentChecklist(p, *overview)
				})
			})
		} else {
			ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinHeight(0)).Children(func() {
				a.assessmentResults(p)
			})
		}
	})
}

func (a *app) assessmentSteps(p uiPalette, current int) {
	labels := []string{
		locales.AssessmentStepPrepare(),
		locales.AssessmentStepCalculate(),
		locales.AssessmentStepExport(),
	}
	stepsBar(p, labels, current)
}

// assessmentStatusDisplay 返回状态徽标的取值与文字；
// 已核算但数据已变化时显示「需要重新计算」。
func (a *app) assessmentStatusDisplay(overview store.AssessmentOverview) (string, string) {
	if overview.Archived {
		return "calculated", locales.AssessmentStatusCalculated()
	}
	if overview.Status == "stale" || (overview.Status == "calculated" && a.assessmentOfficialStale) {
		return "stale", locales.AssessmentStatusStale()
	}
	if overview.Status == "calculated" {
		return "calculated", locales.AssessmentStatusCalculated()
	}
	return "draft", locales.AssessmentStatusDraft()
}

// staleItemLabel 把输入摘要的数据项标识映射为界面名称。
func (a *app) staleItemLabel(key string) string {
	switch key {
	case "students":
		return locales.ImportKindStudents()
	case "scores":
		return locales.ExamTabScores()
	case "cutoffs":
		return locales.ExamTabCutoffs()
	case "targets":
		return locales.ExamTabTargets()
	case "baseline":
		return locales.AssessmentItemBaseline()
	case "assignments":
		return locales.AssessmentItemAssignments()
	case "classes":
		return locales.AssessmentItemClasses()
	case "exclusions":
		return locales.AssessmentItemExclusions()
	case "boundaries":
		return locales.AssessmentItemBoundaries()
	default:
		return key
	}
}

// staleNoticeText 生成「需要重新计算」提示；
// 能定位到变化数据项时把名称列出来。
func (a *app) staleNoticeText() string {
	labels := make([]string, 0, len(a.assessmentOfficialStaleItems))
	for _, key := range a.assessmentOfficialStaleItems {
		labels = append(labels, a.staleItemLabel(key))
	}
	if len(labels) == 0 {
		return locales.AssessmentStaleNotice()
	}
	return fmt.Sprintf(locales.AssessmentStaleItems(), strings.Join(labels, locales.ListSeparator()))
}

// officialExportReady 判断能否导出：
// 存在最新正式核算，且它相对当前数据仍然新鲜。
func (a *app) officialExportReady() bool {
	return a.latestOfficialRun().ID != 0 && !a.assessmentOfficialStale
}

func (a *app) assessmentChecklist(p uiPalette, overview store.AssessmentOverview) {
	t := p.theme
	items := []struct {
		Label string
		Count int
		Meta  string
		Tab   int
	}{
		{locales.ExamTabScores(), overview.ScoreCount,
			fmt.Sprintf(locales.AssessmentCountScores(), formatInt(overview.ScoreCount)), 0},
		{locales.ExamTabCutoffs(), overview.CutoffCount,
			fmt.Sprintf(locales.AssessmentCountCutoffs(), formatInt(overview.CutoffCount)), 1},
		{locales.ExamTabTargets(), overview.TargetCount,
			fmt.Sprintf(locales.AssessmentCountTargets(), formatInt(overview.TargetCount)), 2},
	}
	ui.Column().Style(style.Width(style.Fill), style.Gap(t.Space(1))).Children(func() {
		ui.Row().Style(style.Align(style.Center)).Children(func() {
			sectionHeading(p, locales.AssessmentChecklistTitle(), -1)
		})
		rule()
		for _, item := range items {
			item := item
			missing := item.Count == 0
			row := listRowButton(item.Label).
				Key("checklist-"+strconv.Itoa(item.Tab)).
				Style(style.MinHeight(t.Space(9)), style.Padding(t.Space(2), t.Space(3)), style.Align(style.Center))
			row.Children(func() {
				if missing {
					ui.Icon(iconAlert).Style(style.Width(iconSizeSM), style.Height(iconSizeSM), style.TextColor(p.warning))
				} else {
					ui.Icon(iconCheck).Style(style.Width(iconSizeSM), style.Height(iconSizeSM), style.TextColor(p.success))
				}
				ui.Text(item.Label).Style(style.FontSize(bodySize(t)), style.Grow(1), style.SingleLine(true), style.TextAlign(style.Start))
				ui.Text(item.Meta).Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.SingleLine(true), style.FontFeatures("tnum"))
				ui.Icon(iconArrowRight).Style(style.Width(iconSizeSM), style.Height(iconSizeSM), style.TextColor(p.muted))
			})
			row.OnClick(func() {
				a.openExamTab(overview, item.Tab)
				a.bump()
			})
			rule()
		}
	})
}

// openExamTab 跳到这场考试的对应页签，让准备清单可以直接补数据。
func (a *app) openExamTab(overview store.AssessmentOverview, tab int) {
	a.setExamSelectionState(overview.ExamID, overview.CohortID)
	a.examTab = tab
	a.page = pageExams
	a.lastPage = pageExams
	a.reloadExamData(context.Background())
}

func (a *app) assessmentActions(p uiPalette, overview store.AssessmentOverview) {
	t := p.theme
	ui.Column().Style(style.Width(style.Fill), style.Gap(t.Space(2))).Children(func() {
		rule()
		if overview.Archived {
			notice(p, noticeInfo, locales.ExamArchivedNotice())
		} else {
			missing := a.assessmentMissingItems(overview)
			if len(missing) > 0 {
				notice(p, noticeWarning, fmt.Sprintf(locales.AssessmentPrepareRequired(),
					strings.Join(missing, locales.ListSeparator())))
			}
			if a.assessmentOfficialStale {
				notice(p, noticeWarning, a.staleNoticeText())
			}
		}
		ui.Row().Style(style.Wrap(true), style.Align(style.Center), style.Gap(t.Space(2))).Children(func() {
			if len(a.published) == 0 {
				inlineNotice(p, noticeWarning, locales.BatchSelectVersion())
			} else {
				selectField("workbench-version", &a.calculateVersion, a.versionOptions(), locales.AssessmentPlanVersion(), a.bump).
					Style(style.Width(t.Space(52))).Label(locales.AssessmentPlanVersion())
			}
			ui.Spacer()
			ui.Row().Style(style.Wrap(true), style.Align(style.Center), style.Gap(t.Space(2))).Children(func() {
				secondaryLabel := locales.AssessmentStepPrepare()
				if count := a.boundaryState().overrideCount; count > 0 && !overview.Archived {
					secondaryLabel = fmt.Sprintf(locales.LabelQualifier(), secondaryLabel, formatInt(count))
				}
				ui.PopoverMenuButton(secondaryLabel, func(m *ui.Menu) {
					m.Item(locales.AssessmentFixExamShort()).OnClick(func() {
						a.openExamTab(overview, 0)
						a.bump()
					})
					if !overview.Archived {
						bItem := m.Item(locales.BoundaryAdjustButton())
						if a.assessmentBusy {
							bItem.Disabled(true)
						}
						bItem.OnClick(func() {
							a.openBoundaryModal()
							a.bump()
						})
					}
				}).Key("workbench-secondary-actions").
					Style(
						style.Height(controlHeight(t)),
						style.Padding(0, t.Space(3.5)),
						style.Radius(uiRadiusLG),
						style.Background(p.panel),
						style.BorderWidth(1),
						style.BorderColor(p.border),
						style.TextColor(p.ink),
						style.FontSize(bodySize(t)),
						style.FontWeight(style.Medium),
						style.Hover(style.Background(p.hover), style.BorderColor(p.borderStrong)),
						style.Pressed(style.Background(p.pressed), style.BorderColor(p.borderStrong)),
					).Role(ui.RoleButton).
					Label(secondaryLabel).Tooltip(locales.AssessmentFixExamShort())
				trial := labelledButton(locales.AssessmentTrial(), iconCalculate, false)
				trial.Disabled(a.assessmentBusy || (!overview.Archived && (len(a.published) == 0 || !a.assessmentReady(overview))))
				trial.OnClick(func() {
					a.startAssessmentTrial()
					a.bump()
				})
				exportPrimary := overview.Archived || a.officialExportReady()
				calculate := labelledButton(locales.AssessmentCalculate(), iconCalculate, !overview.Archived && !exportPrimary)
				calculate.Disabled(a.assessmentBusy || (!overview.Archived && (len(a.published) == 0 || !a.assessmentReady(overview))))
				calculate.OnClick(func() {
					a.startAssessmentCalculate()
					a.bump()
				})
				exportDisabled := a.assessmentBusy || !a.officialExportReady()
				export := labelledButton(locales.AssessmentExport(), iconExport, exportPrimary)
				export.Disabled(exportDisabled)
				if exportDisabled {
					export.Tooltip(locales.WorkbenchTrialExportTooltip())
				}
				export.OnClick(func() {
					a.chooseAssessmentExport()
				})
			})
		})
		delayedBusy(a.assessmentBusy, func() {
			ui.Row().Style(style.Align(style.Center), style.Gap(t.Space(2))).Children(func() {
				ui.Spinner().Label(locales.BatchWorking())
				ui.Text(locales.BatchWorking()).Style(style.FontSize(bodySize(t)), style.TextColor(p.muted))
			})
		})
		if a.assessmentMessage != "" {
			notice(p, noticeSuccess, a.assessmentMessage)
		}
		if len(a.assessmentRows) == 0 {
			ui.Text(locales.AssessmentNotCalculated()).Style(style.FontSize(bodySize(t)), style.TextColor(p.muted), style.Pretty(true))
		}
	})
}

func (a *app) assessmentResults(p uiPalette) {
	a.ensureSignals()
	t := p.theme
	ui.Watch(func() int {
		return a.resultSelection.Len() + a.classSelection.Len() + a.teacherSelection.Len()
	}, func(n, _ int) {
		if n > 0 {
			a.consumeResultRowSelection()
		}
	})
	ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinHeight(0), style.Width(style.Fill), style.Gap(t.Space(1.5))).Children(func() {
		a.assessmentResultsHeader(p)
		if len(a.assessmentRows) == 0 {
			smallEmptyState(p, locales.AssessmentNoResults())
			return
		}
		if a.assessmentRun.ID != 0 && !a.assessmentRun.IsOfficial && a.latestOfficialRun().ID == 0 {
			inlineNotice(p, noticeInfo, locales.WorkbenchTrialExportHint())
		}
		switch a.assessmentResultTab {
		case 1:
			a.assessmentClassResults(p)
		case 2:
			a.assessmentTeacherResults(p)
		default:
			a.assessmentSubjectResults(p)
		}
	})
}

func (a *app) distinctAssessmentSubjects() []string {
	seen := map[string]bool{}
	order := []string{"chinese", "math", "english", "physics", "chemistry", "biology", "history", "geography", "politics"}
	present := map[string]bool{}
	for _, row := range a.assessmentRows {
		present[row.Subject] = true
	}
	var res []string
	for _, s := range order {
		if present[s] && !seen[s] {
			seen[s] = true
			res = append(res, s)
		}
	}
	for _, row := range a.assessmentRows {
		if !seen[row.Subject] {
			seen[row.Subject] = true
			res = append(res, row.Subject)
		}
	}
	return res
}

func (a *app) filteredAssessmentRows() []store.StoredResultRow {
	if a.assessmentSubjectFilter == "" || a.assessmentSubjectFilter == "all" {
		return a.assessmentRows
	}
	var res []store.StoredResultRow
	for _, row := range a.assessmentRows {
		if row.Subject == a.assessmentSubjectFilter {
			res = append(res, row)
		}
	}
	return res
}

func (a *app) assessmentSubjectResults(p uiPalette) {
	a.ensureSignals()
	t := p.theme
	rawRows := a.filteredAssessmentRows()
	st := a.boundaryState()
	sortSig := ui.NewSignal(st.subjectResultSort)
	ui.Watch(sortSig.Get, func(order, _ ui.SortOrder) {
		st.subjectResultSort = order
	})
	sortedRows := func() []store.StoredResultRow {
		rows := make([]store.StoredResultRow, len(rawRows))
		copy(rows, rawRows)
		order := sortSig.Get()
		if order.Column != "" {
			desc := order.Descending
			sort.SliceStable(rows, func(i, j int) bool {
				var less bool
				switch order.Column {
				case "class":
					less = rows[i].ClassName < rows[j].ClassName
				case "total":
					less = rows[i].Total < rows[j].Total
				case "rank":
					less = rows[i].Rank < rows[j].Rank
				case "tier":
					less = rows[i].TierIndex < rows[j].TierIndex
				case "points":
					less = rows[i].Points < rows[j].Points
				default:
					return false
				}
				if desc {
					return !less
				}
				return less
			})
		} else {
			sort.SliceStable(rows, func(i, j int) bool {
				ri, rj := subjectSortRank(rows[i].Subject), subjectSortRank(rows[j].Subject)
				if ri != rj {
					return ri < rj
				}
				if rows[i].Subject != rows[j].Subject {
					return rows[i].Subject < rows[j].Subject
				}
				return rows[i].Rank < rows[j].Rank
			})
		}
		return rows
	}
	rowKey := func(r store.StoredResultRow) string {
		return fmt.Sprintf("%d:%d:%s:%s:%s", r.ID, r.TeachingGroupID, r.Subject, r.ClassName, r.TeachingGroupName)
	}
	columns := []ui.TableColumn{
		{ID: "class", Title: locales.ColumnClass(), Width: tableColWidth(t.Space(16), locales.ColumnClass(), "高一10班", 0), Frozen: true},
		{ID: "subject", Title: locales.ColumnSubject(), Width: tableColWidth(t.Space(18), locales.ColumnSubject(), "思想政治", 0), Frozen: true},
		{ID: "teachers", Title: locales.ColumnTeachers(), Width: 0, MinWidth: tableColWidth(t.Space(20), locales.ColumnTeachers(), "张老师", 0)},
		{ID: "total", Title: locales.ColumnTotal(), Width: tableColWidth(t.Space(22), locales.ColumnTotal(), "100.0", 12), Align: style.End, Sortable: true},
		{ID: "rank", Title: locales.ColumnRank(), Width: tableColWidth(t.Space(16), locales.ColumnRank(), "999", 12), Align: style.End, Sortable: true},
		{ID: "tier", Title: locales.ColumnTier(), Width: tableColWidth(t.Space(18), locales.ColumnTier(), locales.LevelFirst(), 12)},
		{ID: "points", Title: locales.ColumnPoints(), Width: tableColWidth(t.Space(16), locales.ColumnPoints(), "100.0", 12), Align: style.End, Sortable: true},
	}
	tableSurface(p, func() {
		ui.Table(sortedRows, rowKey, columns, func(item store.StoredResultRow, col int) {
			switch col {
			case 0:
				cellText(p, item.ClassName)
			case 1:
				cellText(p, subjectLabel(item.Subject))
			case 2:
				cellText(p, decodeNames(item.TeacherNames))
			case 3:
				ui.Text(formatScore(item.Total)).Style(style.FontWeight(600), style.FontFeatures("tnum"))
			case 4:
				ui.Text(formatRank(item.Rank)).Style(style.FontWeight(600), style.FontFeatures("tnum"))
			case 5:
				tierTone := toneNeutral
				switch item.TierIndex {
				case 0:
					tierTone = toneSuccess
				case 2:
					tierTone = toneWarning
				}
				badge(p, levelLabel(item.TierIndex), tierTone)
			case 6:
				ui.Text(formatScore(item.Points)).Style(style.FontFeatures("tnum"), style.Padding(0, t.Space(2.5), 0, 0))
			}
		}).RowHeight(tableRowHeight(t)).
			Sort(sortSig).
			SelectMany(a.resultSelection).
			OnActivate(func(item store.StoredResultRow) {
				a.openResultDetail(item)
				a.bump()
			}).
			Label(locales.AssessmentViewBySubject()).
			Style(style.Grow(1), style.Shrink(1), style.MinHeight(0), style.Width(style.Fill), style.Height(style.Fill))
	})
}

type classSummaryItem struct {
	ClassName       string
	CompletionScore float64
	HasCompletion   bool
	SubjectScores   map[string]float64
	SubjectTeachers map[string]string
	Total           float64
}

func (a *app) classSummaryData() ([]string, []classSummaryItem) {
	st := a.boundaryState()
	n := len(a.assessmentRows)
	var firstID, lastID int64
	if n > 0 {
		firstID = a.assessmentRows[0].ID
		lastID = a.assessmentRows[n-1].ID
	}
	if st.summaryCached && st.summaryRowsLen == n && st.summaryFirstID == firstID && st.summaryLastID == lastID {
		return st.summarySubjects, st.summaryItems
	}
	subjects := a.distinctAssessmentSubjects()
	classOrder := make([]string, 0)
	classMap := make(map[string]*classSummaryItem)
	for _, row := range a.assessmentRows {
		item, exists := classMap[row.ClassName]
		if !exists {
			item = &classSummaryItem{
				ClassName:       row.ClassName,
				SubjectScores:   make(map[string]float64),
				SubjectTeachers: make(map[string]string),
			}
			classMap[row.ClassName] = item
			classOrder = append(classOrder, row.ClassName)
		}
		if row.CompletionParticipate {
			item.CompletionScore = row.CompletionScore
			item.HasCompletion = true
		}
		item.SubjectScores[row.Subject] = row.Total
		item.SubjectTeachers[row.Subject] = decodeNames(row.TeacherNames)
	}
	items := make([]classSummaryItem, 0, len(classOrder))
	for _, name := range classOrder {
		item := *classMap[name]
		total := 0.0
		for _, s := range subjects {
			total += item.SubjectScores[s]
		}
		item.Total = total
		items = append(items, item)
	}
	st.summaryCached = true
	st.summaryRowsLen = n
	st.summaryFirstID = firstID
	st.summaryLastID = lastID
	st.summarySubjects = subjects
	st.summaryItems = items
	return subjects, items
}

func (a *app) assessmentClassResults(p uiPalette) {
	a.ensureSignals()
	t := p.theme
	subjects, rawItems := a.classSummaryData()
	if len(rawItems) == 0 {
		smallEmptyState(p, locales.AssessmentNoResults())
		return
	}
	st := a.boundaryState()
	sortSig := ui.NewSignal(st.classResultSort)
	ui.Watch(sortSig.Get, func(order, _ ui.SortOrder) {
		st.classResultSort = order
	})
	sortedItems := func() []classSummaryItem {
		items := make([]classSummaryItem, len(rawItems))
		copy(items, rawItems)
		order := sortSig.Get()
		if order.Column != "" {
			desc := order.Descending
			sort.SliceStable(items, func(i, j int) bool {
				var less bool
				switch order.Column {
				case "class":
					less = items[i].ClassName < items[j].ClassName
				case "completion":
					less = items[i].CompletionScore < items[j].CompletionScore
				case "total":
					less = items[i].Total < items[j].Total
				default:
					if strings.HasPrefix(order.Column, "sub:") {
						s := strings.TrimPrefix(order.Column, "sub:")
						less = items[i].SubjectScores[s] < items[j].SubjectScores[s]
					} else {
						return false
					}
				}
				if desc {
					return !less
				}
				return less
			})
		}
		return items
	}
	itemKey := func(item classSummaryItem) string {
		return item.ClassName
	}
	columns := []ui.TableColumn{
		{ID: "class", Title: locales.ColumnClass(), Width: tableColWidth(t.Space(16), locales.ColumnClass(), "高一10班", 12), Fixed: true, Frozen: true, Sortable: true},
		{ID: "total", Title: locales.ColumnClassTotal(), Width: tableColWidth(t.Space(20), locales.ColumnClassTotal(), "1000.0", 12), Fixed: true, Frozen: true, Align: style.End, Sortable: true},
		{ID: "completion", Title: locales.ColumnClassCompletionScore(), Width: tableColWidth(t.Space(22), locales.ColumnClassCompletionScore(), "100.0", 12), Align: style.End, Sortable: true},
	}
	for _, s := range subjects {
		lbl := subjectLabel(s)
		columns = append(columns, ui.TableColumn{
			ID:       "sub:" + s,
			Title:    lbl,
			Width:    tableColWidth(t.Space(19), lbl, "欧阳老师", 12),
			Align:    style.End,
			Sortable: true,
		})
	}
	tableSurface(p, func() {
		ui.Table(sortedItems, itemKey, columns, func(item classSummaryItem, col int) {
			switch {
			case col == 0:
				ui.Text(dashOr(item.ClassName)).Style(style.FontWeight(500), style.SingleLine(true))
			case col == 1:
				ui.Text(formatScore(item.Total)).Style(style.FontWeight(600), style.FontFeatures("tnum"))
			case col == 2:
				if item.HasCompletion {
					ui.Text(formatScore(item.CompletionScore)).Style(style.FontWeight(500), style.FontFeatures("tnum"))
				} else {
					ui.Text("-").Style(style.TextColor(p.muted))
				}
			default:
				s := subjects[col-3]
				score, ok := item.SubjectScores[s]
				teacher := strings.TrimSpace(item.SubjectTeachers[s])
				ui.Column().Style(style.Align(style.End), style.Gap(0)).Children(func() {
					if ok {
						ui.Text(formatScore(score)).Style(style.FontSize(bodySize(t)), style.LineHeight(1.15), style.FontWeight(600), style.FontFeatures("tnum"), style.SingleLine(true))
					} else {
						ui.Text("-").Style(style.FontSize(bodySize(t)), style.LineHeight(1.15), style.TextColor(p.muted), style.SingleLine(true))
					}
					if teacher != "" {
						ui.Text(teacher).Style(style.FontSize(max(10, captionSize(t)-1)), style.LineHeight(1.1), style.TextColor(p.muted), style.SingleLine(true)).Tooltip(teacher)
					}
				})
			}
		}).RowHeight(tableRowHeight(t)).
			Sort(sortSig).
			SelectMany(a.classSelection).
			OnActivate(func(item classSummaryItem) {
				for _, row := range a.assessmentRows {
					if row.ClassName == item.ClassName {
						a.openResultDetail(row)
						a.bump()
						break
					}
				}
			}).
			Label(locales.AssessmentViewByClass()).
			Style(style.Grow(1), style.Shrink(1), style.MinHeight(0), style.Width(style.Fill), style.Height(style.Fill))
	})
}

func (a *app) assessmentTeacherResults(p uiPalette) {
	a.ensureSignals()
	t := p.theme
	rawScores := a.assessmentPersonal
	if len(rawScores) == 0 {
		smallEmptyState(p, locales.AssessmentNoResults())
		return
	}
	st := a.boundaryState()
	sortSig := ui.NewSignal(st.teacherResultSort)
	ui.Watch(sortSig.Get, func(order, _ ui.SortOrder) {
		st.teacherResultSort = order
	})
	// 构建「教师 + 学科 -> 任教教学班与赋分」明细，避免只展示裸分数看不出对应班级。
	teacherGroupDetails := map[string][]string{}
	for _, row := range a.assessmentRows {
		names := strings.Split(decodeNames(row.TeacherNames), locales.ListSeparator())
		for _, rawName := range names {
			tName := strings.TrimSpace(rawName)
			if tName == "" {
				continue
			}
			key := tName + "|" + row.Subject
			groupLbl := strings.TrimSpace(row.TeachingGroupName)
			if groupLbl == "" {
				groupLbl = row.ClassName
			}
			pts := strconv.FormatFloat(row.Points, 'f', -1, 64)
			teacherGroupDetails[key] = append(teacherGroupDetails[key], fmt.Sprintf("%s (%s)", groupLbl, pts))
		}
	}
	sortedScores := func() []store.StoredPersonalScore {
		scores := make([]store.StoredPersonalScore, len(rawScores))
		copy(scores, rawScores)
		order := sortSig.Get()
		if order.Column != "" {
			desc := order.Descending
			sort.SliceStable(scores, func(i, j int) bool {
				var less bool
				switch order.Column {
				case "teacher":
					less = scores[i].TeacherName < scores[j].TeacherName
				case "subject":
					ri, rj := subjectSortRank(scores[i].Subject), subjectSortRank(scores[j].Subject)
					if ri != rj {
						less = ri < rj
					} else {
						less = scores[i].Subject < scores[j].Subject
					}
				case "score":
					less = scores[i].Score < scores[j].Score
				default:
					return false
				}
				if desc {
					return !less
				}
				return less
			})
		} else {
			sort.SliceStable(scores, func(i, j int) bool {
				if scores[i].Score != scores[j].Score {
					return scores[i].Score > scores[j].Score
				}
				ri, rj := subjectSortRank(scores[i].Subject), subjectSortRank(scores[j].Subject)
				if ri != rj {
					return ri < rj
				}
				return scores[i].TeacherName < scores[j].TeacherName
			})
		}
		return scores
	}
	scoreKey := func(item store.StoredPersonalScore) string {
		return fmt.Sprintf("%s:%s", item.TeacherName, item.Subject)
	}
	columns := []ui.TableColumn{
		{ID: "teacher", Title: locales.ColumnTeacherName(), Width: tableColWidth(t.Space(28), locales.ColumnTeacherName(), "张老师", 16), Frozen: true, Sortable: true},
		{ID: "grade", Title: locales.ColumnGrade(), Width: tableColWidth(t.Space(18), locales.ColumnGrade(), locales.GradeG1(), 0)},
		{ID: "subject", Title: locales.ColumnSubject(), Width: tableColWidth(t.Space(20), locales.ColumnSubject(), "思想政治", 16), Sortable: true},
		{ID: "points", Title: locales.ColumnGroupPoints(), Width: 0},
		{ID: "score", Title: locales.ColumnPersonalScore(), Width: tableColWidth(t.Space(26), locales.ColumnPersonalScore(), "100.0", 16), Align: style.End, Sortable: true},
	}
	tableSurface(p, func() {
		ui.Table(sortedScores, scoreKey, columns, func(item store.StoredPersonalScore, col int) {
			switch col {
			case 0:
				cellText(p, item.TeacherName)
			case 1:
				cellText(p, gradeLabel(item.Grade))
			case 2:
				cellText(p, subjectLabel(item.Subject))
			case 3:
				if parts := teacherGroupDetails[item.TeacherName+"|"+item.Subject]; len(parts) > 0 {
					cellText(p, strings.Join(parts, locales.ListSeparator()))
				} else {
					cellText(p, formatPoints(item.GroupPoints))
				}
			case 4:
				ui.Text(formatScore(item.Score)).Style(style.FontWeight(600), style.FontFeatures("tnum"), style.Padding(0, t.Space(2.5), 0, 0))
			}
		}).RowHeight(tableRowHeight(t)).
			Sort(sortSig).
			SelectMany(a.teacherSelection).
			OnActivate(func(item store.StoredPersonalScore) {
				for _, row := range a.assessmentRows {
					if (item.Subject == "" || row.Subject == item.Subject) && strings.Contains(decodeNames(row.TeacherNames), item.TeacherName) {
						a.openResultDetail(row)
						a.bump()
						break
					}
				}
			}).
			Label(locales.AssessmentViewByTeacher()).
			Style(style.Grow(1), style.Shrink(1), style.MinHeight(0), style.Width(style.Fill), style.Height(style.Fill))
	})
}

func gradeLabel(grade string) string {
	switch grade {
	case "g1":
		return locales.GradeG1()
	case "g2":
		return locales.GradeG2()
	case "g3":
		return locales.GradeG3()
	default:
		return grade
	}
}

func formatPoints(value string) string {
	var points []float64
	if err := json.Unmarshal([]byte(value), &points); err != nil {
		return value
	}
	parts := make([]string, 0, len(points))
	for _, point := range points {
		parts = append(parts, strconv.FormatFloat(point, 'f', -1, 64))
	}
	return strings.Join(parts, locales.ListSeparator())
}

func (a *app) assessmentResultsHeader(p uiPalette) {
	t := p.theme
	ui.Column().Style(style.Width(style.Fill), style.Gap(t.Space(1.5))).Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Align(style.Center), style.Gap(t.Space(2))).Children(func() {
			segmentedField(&a.assessmentResultTab, []string{
				locales.AssessmentViewBySubject(),
				locales.AssessmentViewByClass(),
				locales.AssessmentViewByTeacher(),
			}, locales.AssessmentViewMode(), a.bump)
			if a.assessmentResultTab == 0 {
				subjects := a.distinctAssessmentSubjects()
				if len(subjects) > 1 {
					options := []string{locales.AssessmentFilterAllSubjects()}
					for _, s := range subjects {
						options = append(options, subjectLabel(s))
					}
					chosen := locales.AssessmentFilterAllSubjects()
					if a.assessmentSubjectFilter != "" && a.assessmentSubjectFilter != "all" {
						chosen = subjectLabel(a.assessmentSubjectFilter)
					}
					next := chosen
					selectField("workbench-subject-filter", &next, options, locales.AssessmentFilterAllSubjects(), func() {
						if next != chosen {
							if next == locales.AssessmentFilterAllSubjects() {
								a.assessmentSubjectFilter = "all"
							} else {
								for _, s := range subjects {
									if subjectLabel(s) == next {
										a.assessmentSubjectFilter = s
										break
									}
								}
							}
							a.bump()
						}
					}).Style(style.Width(t.Space(34))).Label(locales.ColumnSubject())
				}
			}
			if len(a.assessmentRuns) > 1 {
				chosen := a.runOptionLabelForID(a.assessmentRunID)
				next := chosen
				selectField("workbench-runs", &next, a.runOptions(), locales.AssessmentRunSelect(), func() {
					if next != chosen {
						if id, ok := a.runIDForLabel(next); ok {
							a.selectAssessmentRun(id)
							a.bump()
						}
					}
				}).Style(style.MinWidth(200), style.MaxWidth(320), style.Grow(1)).Label(locales.AssessmentRunSelect()).Tooltip(chosen)
				labelledButton(locales.WorkbenchCompareRuns(), iconDiff, false).OnClick(func() {
					a.openRunCompare()
				})
			}
			ui.Spacer()
			ui.Row().Style(style.Align(style.Center), style.Gap(t.Space(2)), style.NoShrink(true)).Children(func() {
				ui.Text(locales.AssessmentResults()+" "+formatInt(len(a.assessmentRows))).
					Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.FontFeatures("tnum"), style.SingleLine(true))
				if a.assessmentRun.ID != 0 {
					kind := locales.AssessmentTrialResults()
					tone := toneNeutral
					if a.assessmentRun.IsOfficial {
						kind = locales.AssessmentOfficialResults()
						tone = toneAccent
					}
					badge(p, kind, tone)
					ui.Textf(locales.AssessmentRunMeta(), formatTime(a.assessmentRun.CreatedAt)).
						Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.FontFeatures("tnum"), style.SingleLine(true))
				}
				if a.normalizedPage() == pageExams {
					exportDisabled := a.assessmentBusy || !a.officialExportReady()
					exportBtn := labelledButton(locales.AssessmentExport(), iconExport, !exportDisabled)
					exportBtn.Key("exam-results-export").Disabled(exportDisabled)
					if exportDisabled {
						exportBtn.Tooltip(locales.WorkbenchTrialExportTooltip())
					}
					exportBtn.OnClick(func() {
						a.chooseAssessmentExport()
					})
				}
			})
		})
	})
}

func (a *app) runOptionLabelForID(id int64) string {
	for _, run := range a.assessmentRuns {
		if run.ID == id {
			return a.runOptionLabel(run)
		}
	}
	return ""
}

// consumeResultRowSelection 消费行点击产生的选中：打开对应行的详情并清空选中。
func (a *app) consumeResultRowSelection() {
	a.ensureSignals()
	if a.resultDetailOpen {
		return
	}
	if a.resultSelection.PeekLen() > 0 {
		for _, key := range a.resultSelection.PeekKeys() {
			row := a.resultRowByKey(key)
			if row != nil {
				a.openResultDetail(*row)
			}
			break
		}
		a.resultSelection.Clear()
		a.bump()
		return
	}
	if a.classSelection.PeekLen() > 0 {
		for _, className := range a.classSelection.PeekKeys() {
			for _, row := range a.assessmentRows {
				if row.ClassName == className {
					a.openResultDetail(row)
					break
				}
			}
			break
		}
		a.classSelection.Clear()
		a.bump()
		return
	}
	if a.teacherSelection.PeekLen() > 0 {
		for _, key := range a.teacherSelection.PeekKeys() {
			teacherName, subject, _ := strings.Cut(key, ":")
			for _, row := range a.assessmentRows {
				if (subject == "" || row.Subject == subject) && strings.Contains(decodeNames(row.TeacherNames), teacherName) {
					a.openResultDetail(row)
					break
				}
			}
			break
		}
		a.teacherSelection.Clear()
		a.bump()
		return
	}
}

func (a *app) resultRowByKey(key string) *store.StoredResultRow {
	parts := strings.SplitN(key, ":", 5)
	switch len(parts) {
	case 5:
		rowID, err1 := strconv.ParseInt(parts[0], 10, 64)
		sgID, err2 := strconv.ParseInt(parts[1], 10, 64)
		subject, leadClass, sgName := parts[2], parts[3], parts[4]
		if err1 == nil && rowID > 0 {
			for index := range a.assessmentRows {
				if a.assessmentRows[index].ID == rowID {
					return &a.assessmentRows[index]
				}
			}
		}
		if err2 == nil {
			for index := range a.assessmentRows {
				row := &a.assessmentRows[index]
				if row.TeachingGroupID == sgID && row.Subject == subject &&
					row.ClassName == leadClass && row.TeachingGroupName == sgName {
					return row
				}
			}
		}
		return nil
	case 2:
		id, err := strconv.ParseInt(parts[0], 10, 64)
		if err != nil {
			return nil
		}
		for index := range a.assessmentRows {
			row := &a.assessmentRows[index]
			if row.TeachingGroupID == id && row.Subject == parts[1] {
				return row
			}
		}
		return nil
	default:
		return nil
	}
}

type resultDetailTeacher struct {
	ID   int64
	Name string
}

// resultDetail 是结果行穿透详情抽屉的展示数据，
// 打开时同步查好，抽屉构建不再访问存储。
type resultDetail struct {
	Row       store.StoredResultRow
	PlanLabel string
	Formulas  map[string]string
	Students  []store.ResultRowStudent
	Teachers  []resultDetailTeacher
	Boundary  *store.ResultRunBoundary
}

func (a *app) closeResultDetail() {
	a.ensureSignals()
	a.resultDetailOpen = false
	a.resultSelection.Clear()
	a.classSelection.Clear()
	a.teacherSelection.Clear()
	a.bump()
}

// openResultDetail 为一条结果行收集详情并打开抽屉。
func (a *app) openResultDetail(row store.StoredResultRow) {
	a.ensureSignals()
	a.resultSelection.Clear()
	a.classSelection.Clear()
	a.teacherSelection.Clear()
	if a.store == nil || a.assessmentRun.ID == 0 {
		return
	}
	ctx := context.Background()
	version, err := a.store.GetVersion(ctx, a.assessmentRun.PlanVersionID)
	if err != nil {
		a.assessmentError = localizeErrorMessage(err.Error())
		return
	}
	students, err := a.store.AssessmentRowStudents(ctx, a.assessmentRun.ID, row.TeachingGroupID, row.Subject)
	if err != nil {
		a.assessmentError = localizeErrorMessage(err.Error())
		return
	}
	var teacherNames []string
	if trimmed := strings.TrimSpace(row.TeacherNames); trimmed != "" {
		if err := json.Unmarshal([]byte(trimmed), &teacherNames); err != nil {
			teacherNames = []string{trimmed}
		}
	}
	teacherLinks := make([]resultDetailTeacher, 0, len(teacherNames))
	if len(teacherNames) > 0 {
		teacherByID := map[string]int64{}
		if list, terr := a.store.ListTeachers(ctx, 0, ""); terr == nil {
			for _, tc := range list {
				if _, exists := teacherByID[tc.Name]; !exists {
					teacherByID[tc.Name] = tc.ID
				}
			}
		}
		for _, name := range teacherNames {
			teacherLinks = append(teacherLinks, resultDetailTeacher{
				ID:   teacherByID[name],
				Name: name,
			})
		}
	}
	var boundaryPtr *store.ResultRunBoundary
	for i := range a.assessmentRun.Boundaries {
		if a.assessmentRun.Boundaries[i].Subject == row.Subject {
			b := a.assessmentRun.Boundaries[i]
			boundaryPtr = &b
			break
		}
	}
	a.resultDetail = resultDetail{
		Row:       row,
		PlanLabel: a.labelForVersionID(version.ID),
		Formulas:  assessment.EffectiveFormulas(version.Config, a.assessmentContext.Exam.ExamType, a.assessmentContext.Grade),
		Students:  students,
		Teachers:  teacherLinks,
		Boundary:  boundaryPtr,
	}
	a.resultDetailOpen = true
	a.bump()
}

// startAssessmentTrial 用当前考核数据试算：
// 结果按非正式保存，不改变考核状态与正式结果。
func (a *app) startAssessmentTrial() {
	a.runAssessmentCalculate(true)
}

func (a *app) startAssessmentCalculate() {
	a.runAssessmentCalculate(false)
}

func (a *app) runAssessmentCalculate(trial bool) {
	if a.store == nil || a.selectedAssessmentID == 0 || a.assessmentBusy {
		return
	}
	assessmentID := a.selectedAssessmentID
	if err := a.store.AssertAssessmentCalculable(context.Background(), assessmentID); err != nil {
		a.assessmentError = localizeErrorMessage(err.Error())
		return
	}
	version := a.publishedByLabel(a.calculateVersion)
	if version == nil {
		a.assessmentError = locales.BatchSelectVersion()
		return
	}
	reqID := a.nextAssessmentReqID()
	a.assessmentBusy = true
	a.assessmentError = ""
	if trial {
		a.zeroMode = "trial"
	} else {
		a.zeroMode = "official"
	}
	work := func() (calc.Result, error) {
		ctx := context.Background()
		if err := a.store.AssertAssessmentCalculable(ctx, assessmentID); err != nil {
			return calc.Result{}, err
		}
		if trial {
			return pipeline.TrialAssessment(ctx, a.store, assessmentID, version.Version.ID)
		}
		return pipeline.CalculateAssessment(ctx, a.store, assessmentID, version.Version.ID)
	}
	run := func() {
		result, err := work()
		if a.win == nil {
			a.finishAssessmentCalculate(reqID, result, err, trial)
			return
		}
		a.win.Update(func() {
			a.finishAssessmentCalculate(reqID, result, err, trial)
			a.bump()
		})
	}
	if a.win == nil {
		run()
		return
	}
	go run()
}

func (a *app) finishAssessmentCalculate(reqID uint64, result calc.Result, err error, trial bool) {
	if !a.matchesAssessmentReqID(reqID) {
		return
	}
	a.assessmentBusy = false
	if err != nil {
		if zero, ok := err.(*calc.ZeroTargetError); ok {
			a.zeroIssues = zero.Issues
			a.zeroOpen = true
			a.zeroError = ""
			if a.zeroReason == "" {
				a.zeroReason = locales.ZeroDefaultReason()
			}
			a.initZeroValues()
			return
		}
		if stale, ok := err.(*calc.BoundaryStaleError); ok {
			a.setBoundaryStaleIssues(stale.Issues)
		}
		a.assessmentError = localizeErrorMessage(err.Error())
		return
	}
	a.setBoundaryStaleIssues(nil)
	a.zeroOpen = false
	a.assessmentError = ""
	if trial {
		a.assessmentMessage = fmt.Sprintf(locales.AssessmentTrialCalculated(), len(result.Rows), len(result.Personal))
	} else {
		a.assessmentMessage = fmt.Sprintf(locales.AssessmentCalculated(), len(result.Rows), len(result.Personal))
	}
	a.notifyMain(a.assessmentMessage)
	a.assessmentRunChosen = false
	ctx := context.Background()
	a.reloadAssessments(ctx)
	if a.selectedExamID != 0 {
		a.reloadExamData(ctx)
	}
	a.reloadWorkspaceSummary(ctx)
}

func (a *app) chooseAssessmentExport() {
	name := "Tally.xlsx"
	if overview := a.selectedAssessmentOverview(); overview != nil {
		name = sanitizeExportFilename(overview.CohortName+a.examTypeName(overview.ExamType)+".xlsx", "Tally.xlsx")
	}
	go func() {
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Title:       locales.AssessmentExport(),
			DefaultPath: name,
			Filters:     []mygo.FileFilter{{Name: "Excel", Extensions: []string{"xlsx"}}},
		})
		if err != nil || path == "" {
			return
		}
		if a.win == nil {
			a.startAssessmentExport(path)
			return
		}
		a.win.Update(func() {
			a.startAssessmentExport(path)
			a.bump()
		})
	}()
}

func (a *app) startAssessmentExport(path string) {
	if a.store == nil || a.selectedAssessmentID == 0 || a.assessmentBusy {
		return
	}
	assessmentID := a.selectedAssessmentID
	reqID := a.nextAssessmentReqID()
	a.assessmentBusy = true
	a.assessmentError = ""
	run := func() {
		ctx := context.Background()
		err := pipeline.ExportAssessment(ctx, a.store, assessmentID, path)
		if a.win == nil {
			a.finishAssessmentExport(reqID, path, err)
			return
		}
		a.win.Update(func() {
			a.finishAssessmentExport(reqID, path, err)
			a.bump()
		})
	}
	if a.win == nil {
		run()
		return
	}
	go run()
}

func (a *app) finishAssessmentExport(reqID uint64, path string, err error) {
	if !a.matchesAssessmentReqID(reqID) {
		return
	}
	a.assessmentBusy = false
	if err != nil {
		a.assessmentError = localizeErrorMessage(err.Error())
		return
	}
	a.assessmentError = ""
	a.assessmentMessage = fmt.Sprintf(locales.BatchExported(), path)
	st := a.boundaryState()
	st.exportedPath = path
	st.exportToastPending = true
}

func (a *app) consumeExportToast() {
	c := ui.Current()
	st := a.boundaryState()
	if !st.exportToastPending {
		return
	}
	st.exportToastPending = false
	exportPath := st.exportedPath
	c.AddToast(ui.Toast{
		ID:     "workbench-export-done",
		Title:  a.assessmentMessage,
		Type:   "success",
		Action: locales.ExportOpenFolderAction(),
		OnAction: func() {
			if exportPath != "" {
				mygo.Shell.ShowItemInFolder(exportPath)
			}
		},
	})
}

func (a *app) initZeroValues() {
	if a.zeroValues == nil {
		a.zeroValues = map[string]*float64{}
	}
	a.zeroExcluded = map[string]bool{}
	for _, issue := range a.zeroIssues {
		tiers := issue.MissingTiers
		if len(tiers) == 0 {
			tiers = issue.AllTiers
		}
		for _, tier := range tiers {
			key := issue.ClassID + ":" + tier
			if a.zeroValues[key] == nil {
				value := 0.0
				a.zeroValues[key] = &value
			}
		}
	}
}

func (a *app) zeroModal(p uiPalette) {
	t := p.theme
	modal(&a.zeroOpen, modalProps{
		Key:         "zero-target",
		Title:       locales.ZeroTitle(),
		OkText:      locales.ZeroFill(),
		CancelText:  locales.ZeroClose(),
		Width:       modalWidthWide,
		ScrollState: a.scrollState("modal-zero-target"),
		OnOk: func() {
			a.startFillZero()
			a.bump()
		},
		OnClose: a.bump,
	}, func() {
		ui.Column().Style(style.Width(style.Fill), style.Gap(t.Space(4))).Children(func() {
			ui.Column().Style(style.Width(style.Fill), style.Gap(t.Space(3))).Children(func() {
				for index := range a.zeroIssues {
					if index > 0 {
						rule()
					}
					a.zeroIssueCard(p, index)
				}
			})
			a.dialogField("zero-reason", locales.ZeroReason(), "", func() {
				textField(&a.zeroReason, locales.ZeroReason(), "")
			})
			if a.zeroError != "" {
				inlineNotice(p, noticeDanger, a.zeroError)
			}
		})
	})
}

func (a *app) zeroIssueCard(p uiPalette, index int) {
	t := p.theme
	issue := a.zeroIssues[index]
	if a.zeroExcluded == nil {
		a.zeroExcluded = map[string]bool{}
	}
	excluded := a.zeroExcluded[issue.ClassID]
	ui.Column().Style(style.Width(style.Fill), style.Padding(t.Space(2), 0), style.Gap(t.Space(2))).Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(t.Space(2))).Children(func() {
			ui.Text(issue.ClassName).Style(style.FontSize(bodySize(t)), style.FontWeight(600), style.Grow(1), style.Shrink(1), style.MinWidth(0), style.SingleLine(true)).Tooltip(issue.ClassName)
			nextExcluded := excluded
			checkboxField(&nextExcluded, locales.ZeroTargetBatchExclude(), func() {
				a.zeroExcluded[issue.ClassID] = nextExcluded
				a.bump()
			}).Label(issue.ClassName + " " + locales.ZeroTargetBatchExclude())
		})
		if excluded {
			return
		}
		tiers := issue.MissingTiers
		if len(tiers) == 0 {
			tiers = issue.AllTiers
			ui.Text(locales.ZeroExplicitZero()).Style(style.FontSize(captionSize(t)), style.TextColor(p.muted))
		}
		for _, tier := range tiers {
			key := issue.ClassID + ":" + tier
			ui.Row().Style(style.Align(style.Center), style.Gap(t.Space(2))).Children(func() {
				ui.Text(a.tierLabel(tier)).Style(style.MinWidth(116))
				name := issue.ClassName + " " + a.tierLabel(tier)
				numberField(a.zeroValues[key], 0, 100000, 1, key).
					Style(style.Width(t.Space(36))).Label(name)
			})
		}
	})
}

type targetAdjustment struct {
	classID int64
	tier    string
	value   float64
}

// detailOperand 是指标明细里的一行操作数。
type detailOperand struct {
	Label string
	Value string
}

// resultDetailModal 是右侧滑出的结果行穿透详情抽屉：
// 保留主表视野的同时展示指标公式明细与每位参与学生的实考成绩、分科方向与达线状态。
func (a *app) resultDetailModal(p uiPalette) {
	t := p.theme
	detail := a.resultDetail
	row := detail.Row
	subtitle := ""
	if row.ClassName != "" || row.Subject != "" {
		subtitle = row.ClassName + " · " + subjectLabel(row.Subject)
	}
	sideDrawer(&a.resultDetailOpen, sideDrawerProps{
		Key:         "result-detail",
		Title:       locales.AssessmentDetailTitle(),
		Subtitle:    subtitle,
		Width:       560,
		ScrollState: a.scrollState("drawer-result-detail"),
	}, func() {
		ui.Column().Style(style.Width(style.Fill), style.Gap(t.Space(3))).Children(func() {
			if row.TeachingGroupName != "" && row.TeachingGroupName != row.ClassName {
				ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Gap(t.Space(1))).Children(func() {
					badge(p, row.TeachingGroupName, toneNeutral)
				})
			}
			sectionHeading(p, locales.AssessmentDetailIndicators(), -1)
			rule()
			a.detailIndicator(p, locales.PlanIndicatorImprovement(), formatIndicatorFormula(detail.Formulas["improvement"]),
				[]detailOperand{
					{Label: locales.AssessmentDetailClassAverage(), Value: formatScore(row.ClassAverage)},
					{Label: locales.AssessmentDetailGradeAverage(), Value: formatScore(row.GradeAverage)},
					{Label: locales.AssessmentDetailBaselineRatio(), Value: formatBaselineRatio(row.BaselineRatio)},
				},
				formatScore(row.ImprovementRaw), formatScore(row.ImprovementScore))
			a.detailIndicator(p, locales.PlanIndicatorPass(), formatIndicatorFormula(detail.Formulas["pass"]),
				[]detailOperand{
					{Label: locales.AssessmentDetailPassCount(), Value: formatInt(row.PassCount)},
					{Label: locales.AssessmentDetailPassTarget(), Value: formatTargetCount(row.PassTarget)},
				},
				formatScore(row.PassRaw), formatScore(row.PassScore))
			if row.CompletionParticipate {
				a.detailIndicator(p, locales.PlanIndicatorCompletion(), formatIndicatorFormula(detail.Formulas["completion"]),
					[]detailOperand{
						{Label: locales.AssessmentDetailCompletionActual(), Value: formatScore(row.CompletionActual)},
						{Label: locales.AssessmentDetailCompletionBase(), Value: formatScore(row.CompletionBase)},
					},
					formatScore(row.CompletionRaw), formatScore(row.CompletionScore))
			} else {
				ui.Row().Style(style.Align(style.Center)).Children(func() {
					ui.Text(locales.PlanIndicatorCompletion()).Style(style.FontSize(bodySize(t)))
					ui.Spacer()
					ui.Text(locales.AssessmentDetailNoCompletion()).Style(style.FontSize(bodySize(t)), style.TextColor(p.muted))
				})
			}
			a.detailMetaRow(p, locales.AssessmentDetailBasis(), detail.PlanLabel)
			if detail.Boundary != nil {
				b := detail.Boundary
				src := locales.AssessmentDetailBoundarySourceDefault()
				srcTone := toneNeutral
				if b.Source == "override" {
					src = locales.AssessmentDetailBoundarySourceOverride()
					srcTone = toneAccent
				}
				boundText := fmt.Sprintf(locales.AssessmentDetailBoundaryFormat(), b.FirstRank, b.SecondRank, b.SecondRank, b.GroupCount)
				ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Align(style.Center), style.Gap(t.Space(2))).Children(func() {
					ui.Text(locales.AssessmentDetailBoundary()).Style(style.FontSize(captionSize(t)), style.TextColor(p.muted))
					ui.Spacer()
					ui.Text(boundText).Style(style.FontSize(bodySize(t)), style.FontFeatures("tnum"))
					badge(p, src, srcTone)
				})
				if b.Source == "override" && strings.TrimSpace(b.Reason) != "" {
					a.detailMetaRow(p, locales.BoundaryReason(), b.Reason)
				}
			}
			a.detailMetaRow(p, locales.ColumnClass(), row.ClassName)
			if len(detail.Teachers) == 0 {
				a.detailMetaRow(p, locales.AssessmentDetailTeachers(), decodeNames(row.TeacherNames))
			} else {
				ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Align(style.Center), style.Gap(t.Space(2))).Children(func() {
					ui.Text(locales.AssessmentDetailTeachers()).Style(style.FontSize(captionSize(t)), style.TextColor(p.muted))
					ui.Spacer()
					for idx, tc := range detail.Teachers {
						tc := tc
						if idx > 0 {
							ui.Text(locales.ListSeparator()).Style(style.FontSize(captionSize(t)), style.TextColor(p.muted))
						}
						if tc.ID > 0 {
							btn := ui.ButtonBase().Key("detail-teacher-"+strconv.FormatInt(tc.ID, 10)).
								Label(tc.Name+" "+locales.ProfileOpenTeacherLink()).
								Tooltip(locales.ProfileOpenTeacherLink()).
								Style(
									style.Padding(t.Space(0.5), t.Space(2)),
									style.Radius(uiRadiusMD),
									style.Cursor(style.CursorPointer),
									style.Hover(style.Background(p.hover)),
									style.Pressed(style.Background(p.pressed)),
								)
							btn.Children(func() {
								ui.Text(tc.Name).Style(style.FontSize(bodySize(t)), style.FontWeight(500), style.TextColor(p.info), style.SingleLine(true))
							})
							btn.OnClick(func() {
								a.closeResultDetail()
								a.openTeacherProfile(tc.ID)
								a.bump()
							})
						} else {
							ui.Text(tc.Name).Style(style.FontSize(bodySize(t)))
						}
					}
				})
			}
			sectionHeading(p, locales.AssessmentDetailStudents(), len(detail.Students))
			rule()
			ui.Column().Style(style.Width(style.Fill), style.Gap(t.Space(1)), style.Padding(0, 0, t.Space(4), 0)).Children(func() {
				for _, student := range detail.Students {
					student := student
					ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(t.Space(2)), style.Padding(t.Space(1), 0)).Children(func() {
						ui.Text(dashOr(student.StudentNo)).Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.Width(t.Space(20)), style.NoShrink(true), style.SingleLine(true), style.FontFeatures("tnum"))
						if student.StudentID > 0 {
							stuBtn := ui.ButtonBase().Key("detail-student-"+strconv.FormatInt(student.StudentID, 10)).
								Label(dashOr(student.Name)+" "+locales.ProfileOpenStudentLink()).
								Tooltip(locales.ProfileOpenStudentLink()).
								Style(style.Cursor(style.CursorPointer), style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Justify(style.Start))
							stuBtn.Children(func() {
								ui.Text(dashOr(student.Name)).Style(style.FontSize(bodySize(t)), style.TextColor(p.info), style.SingleLine(true), style.MinWidth(0), style.Shrink(1))
							})
							stuBtn.OnClick(func() {
								a.closeResultDetail()
								a.openStudentProfile(student.StudentID)
								a.bump()
							})
						} else {
							ui.Text(dashOr(student.Name)).Style(style.FontSize(bodySize(t)), style.Grow(1), style.Shrink(1), style.MinWidth(0), style.SingleLine(true)).Tooltip(student.Name)
						}
						if student.Track != "" {
							badge(p, a.trackName(student.Track, student.Track), toneNeutral)
						}
						switch {
						case student.Score != nil:
							ui.Text(formatScore(*student.Score)).Style(style.FontSize(bodySize(t)), style.FontWeight(600), style.FontFeatures("tnum"), style.TextColor(p.ink), style.Width(t.Space(14)), style.TextAlign(style.End), style.NoShrink(true))
							if student.Cutoff > 0 {
								if student.Passed {
									badge(p, locales.DrilldownPassed(), toneSuccess)
								} else {
									badge(p, locales.DrilldownNotPassed(), toneNeutral)
								}
							}
						case student.Flag != "":
							badge(p, a.examFlagName(student.Flag), toneWarning)
						default:
							ui.Text(locales.DrilldownMissingScore()).Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.NoShrink(true))
						}
					})
				}
			})
		})
	}, func() {
		plainButton(locales.AssessmentDetailClose()).OnClick(func() {
			a.closeResultDetail()
			a.bump()
		})
	}, func() {
		a.closeResultDetail()
		a.bump()
	})
}

// detailIndicator 渲染一个指标的公式、操作数、未封顶值与得分。
func (a *app) detailIndicator(p uiPalette, name, formulaText string,
	operands []detailOperand, raw, score string) {
	t := p.theme
	ui.Column().Style(style.Width(style.Fill), style.Padding(t.Space(2), 0), style.Gap(t.Space(1.5))).Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Align(style.Center), style.Gap(t.Space(2))).Children(func() {
			ui.Text(name).Style(style.FontSize(bodySize(t)), style.FontWeight(600), style.Grow(1), style.Shrink(1), style.MinWidth(0), style.SingleLine(true)).Tooltip(name)
			ui.Text(locales.AssessmentDetailUncapped()).Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.NoShrink(true))
			ui.Text(raw).Style(style.FontSize(bodySize(t)), style.FontFeatures("tnum"), style.NoShrink(true))
			ui.Text(locales.AssessmentDetailScore()).Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.NoShrink(true))
			ui.Text(score).Style(style.FontSize(bodySize(t)), style.FontWeight(600), style.FontFeatures("tnum"), style.NoShrink(true))
		})
		if formulaText != "" {
			ui.Text(formulaText).Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.Pretty(true)).Selectable()
		}
		for _, operand := range operands {
			operand := operand
			ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(t.Space(2))).Children(func() {
				ui.Text(operand.Label).Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.Grow(1), style.Shrink(1), style.MinWidth(0), style.SingleLine(true)).Tooltip(operand.Label)
				ui.Text(operand.Value).Style(style.FontSize(captionSize(t)), style.FontFeatures("tnum"), style.NoShrink(true))
			})
		}
		rule()
	})
}

// detailMetaRow 在抽屉内以统一“左标签 / 右数值”对齐渲染元数据行。
func (a *app) detailMetaRow(p uiPalette, label, value string) {
	t := p.theme
	shown := dashOr(value)
	ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(t.Space(3))).Children(func() {
		ui.Text(label).Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.NoShrink(true), style.SingleLine(true)).Tooltip(label)
		ui.Spacer()
		attrs := []style.Attr{style.FontSize(bodySize(t)), style.FontFeatures("tnum"), style.SingleLine(true), style.Shrink(1), style.MinWidth(0)}
		if strings.TrimSpace(value) == "" {
			attrs = append(attrs, style.TextColor(p.muted))
		}
		txt := ui.Text(shown).Style(attrs...)
		if strings.TrimSpace(value) != "" {
			txt.Tooltip(value)
		}
	})
}

func (a *app) startFillZero() {
	reason := strings.TrimSpace(a.zeroReason)
	if reason == "" {
		a.zeroError = locales.ZeroReasonRequired()
		return
	}
	if msg := validateRuneLength(reason, locales.ZeroReason(), maxDescRunes); msg != "" {
		a.zeroError = msg
		return
	}
	batchItems := make([]store.ZeroTargetBatchItem, 0, len(a.zeroIssues))
	for _, issue := range a.zeroIssues {
		classID, err := strconv.ParseInt(issue.ClassID, 10, 64)
		if err != nil {
			a.zeroError = err.Error()
			return
		}
		if a.zeroExcluded != nil && a.zeroExcluded[issue.ClassID] {
			batchItems = append(batchItems, store.ZeroTargetBatchItem{
				ClassID: classID,
				Exclude: true,
				Reason:  reason,
			})
			continue
		}
		tiers := issue.MissingTiers
		if len(tiers) == 0 {
			tiers = issue.AllTiers
		}
		targets := make(map[string]float64, len(tiers))
		for _, tier := range tiers {
			value := 0.0
			if pointer := a.zeroValues[issue.ClassID+":"+tier]; pointer != nil {
				value = *pointer
			}
			targets[tier] = value
		}
		batchItems = append(batchItems, store.ZeroTargetBatchItem{
			ClassID: classID,
			Targets: targets,
			Reason:  reason,
		})
	}
	a.runZeroWork(func(ctx context.Context, assessmentID int64) error {
		return a.store.ApplyZeroTargetBatch(ctx, assessmentID, batchItems, reason)
	})
}

func (a *app) startExcludeAssessmentClass(classID int64) {
	reason := strings.TrimSpace(a.zeroReason)
	if reason == "" {
		a.zeroError = locales.ZeroReasonRequired()
		return
	}
	if msg := validateRuneLength(reason, locales.ZeroReason(), maxDescRunes); msg != "" {
		a.zeroError = msg
		return
	}
	a.runZeroWork(func(ctx context.Context, assessmentID int64) error {
		return a.store.ExcludeAssessmentClass(ctx, assessmentID, classID, reason)
	})
}

func (a *app) runZeroWork(work func(ctx context.Context, assessmentID int64) error) {
	if a.assessmentBusy {
		return
	}
	if a.selectedAssessmentID == 0 {
		a.zeroError = locales.AssessmentSelectHint()
		return
	}
	version := a.publishedByLabel(a.calculateVersion)
	if version == nil {
		a.zeroError = locales.BatchSelectVersion()
		return
	}
	assessmentID := a.selectedAssessmentID
	reqID := a.nextAssessmentReqID()
	a.assessmentBusy = true
	a.zeroError = ""
	run := func() {
		ctx := context.Background()
		err := work(ctx, assessmentID)
		var result calc.Result
		if err == nil {
			if a.zeroMode == "trial" {
				result, err = pipeline.TrialAssessment(ctx, a.store, assessmentID, version.Version.ID)
			} else {
				result, err = pipeline.CalculateAssessment(ctx, a.store, assessmentID, version.Version.ID)
			}
		}
		if a.win == nil {
			a.finishZeroWork(reqID, result, err)
			return
		}
		a.win.Update(func() {
			a.finishZeroWork(reqID, result, err)
			a.bump()
		})
	}
	if a.win == nil {
		run()
		return
	}
	go run()
}

func (a *app) finishZeroWork(reqID uint64, result calc.Result, err error) {
	if !a.matchesAssessmentReqID(reqID) {
		return
	}
	a.assessmentBusy = false
	if err != nil {
		if zero, ok := err.(*calc.ZeroTargetError); ok {
			a.zeroIssues = zero.Issues
			a.initZeroValues()
			a.zeroError = ""
			return
		}
		a.zeroError = err.Error()
		a.assessmentError = localizeErrorMessage(err.Error())
		return
	}
	a.zeroOpen = false
	a.zeroError = ""
	a.assessmentError = ""
	if a.zeroMode == "trial" {
		a.assessmentMessage = fmt.Sprintf(locales.AssessmentTrialCalculated(), len(result.Rows), len(result.Personal))
	} else {
		a.assessmentMessage = fmt.Sprintf(locales.AssessmentCalculated(), len(result.Rows), len(result.Personal))
	}
	a.notifyMain(a.assessmentMessage)
	a.assessmentRunChosen = false
	ctx := context.Background()
	a.reloadAssessments(ctx)
	if a.selectedExamID != 0 {
		a.reloadExamData(ctx)
	}
	a.reloadWorkspaceSummary(ctx)
}

func (a *app) resultsPage(p uiPalette) {
	a.consumeExportToast()
	t := p.theme
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Gap(t.Space(4))).Children(func() {
		pageHeading(p, locales.NavResults(), "", func() {
			export := labelledButton(locales.AssessmentExport(), iconExport, false)
			export.Disabled(a.assessmentBusy || !a.officialExportReady())
			export.OnClick(func() {
				a.chooseAssessmentExport()
			})
		})
		if a.assessmentError != "" {
			notice(p, noticeDanger, a.assessmentError)
			if st := a.boundaryState(); len(st.staleIssues) > 0 {
				if overview := a.selectedAssessmentOverview(); overview != nil && !overview.Archived {
					ui.Row().Style(style.Width(style.Fill), style.Align(style.Center)).Children(func() {
						labelledButton(locales.BoundaryReviewButton(), iconSliders, false).OnClick(func() {
							a.openBoundaryModal()
							a.bump()
						})
					})
				}
			}
		}
		if a.assessmentOfficialStale {
			notice(p, noticeWarning, a.staleNoticeText())
		}
		if a.assessmentMessage != "" {
			notice(p, noticeSuccess, a.assessmentMessage)
		}
		if len(a.assessments) == 0 {
			emptyState(p, iconResults, locales.ResultsEmpty(), locales.ResultsEmptyHint(), func() {
				labelledButton(locales.AssessmentNewExam(), iconPlus, true).OnClick(func() {
					a.page = pageExams
					a.openNewExam()
					a.bump()
				})
			})
			return
		}
		labels := make([]string, 0, len(a.assessments))
		chosen := ""
		for _, item := range a.assessments {
			label := a.assessmentOverviewLabel(item)
			labels = append(labels, label)
			if item.AssessmentID == a.selectedAssessmentID {
				chosen = label
			}
		}
		next := chosen
		selectField("workbench-results", &next, labels, locales.AssessmentResultsSelect(), func() {
			if next != chosen {
				for _, item := range a.assessments {
					if a.assessmentOverviewLabel(item) == next {
						a.selectAssessment(item.AssessmentID)
						a.bump()
						break
					}
				}
			}
		}).Style(style.Width(t.Space(72)))
		if len(a.assessmentRows) == 0 {
			emptyState(p, iconResults, locales.AssessmentNoResults(), locales.AssessmentNoResultsHint(), func() {
				labelledButton(locales.AssessmentOpenAssessment(), iconBatches, false).OnClick(func() {
					a.page = pageAssessments
					a.bump()
				})
			})
			return
		}
		a.assessmentResults(p)
	})
	a.boundaryModal(p)
}

type boundaryModalRow struct {
	Subject         string
	GroupCount      int
	DefaultFirst    int
	DefaultSecond   int
	First           int
	Second          int
	Reason          string
	HasOverride     bool
	SavedGroupCount int
	Stale           bool
}

type boundaryModalState struct {
	open          bool
	overrideCount int
	rows          []boundaryModalRow
	staleIssues   []calc.BoundaryStaleIssue
	errorText     string

	stageHasClasses    bool
	exportedPath       string
	exportToastPending bool

	reqID             uint64
	summaryCached     bool
	summaryRowsLen    int
	summaryFirstID    int64
	summaryLastID     int64
	summarySubjects   []string
	summaryItems      []classSummaryItem
	subjectResultSort ui.SortOrder
	classResultSort   ui.SortOrder
	teacherResultSort ui.SortOrder
}

func (a *app) nextAssessmentReqID() uint64 {
	st := a.boundaryState()
	st.reqID++
	return st.reqID
}

func (a *app) matchesAssessmentReqID(reqID uint64) bool {
	return a.boundaryState().reqID == reqID
}

func (a *app) invalidateClassSummaryCache() {
	st := a.boundaryState()
	st.summaryCached = false
	st.summarySubjects = nil
	st.summaryItems = nil
}

var (
	boundaryStatesMu sync.Mutex
	boundaryStates   = map[weak.Pointer[app]]*boundaryModalState{}
)

func (a *app) boundaryState() *boundaryModalState {
	wp := weak.Make(a)
	boundaryStatesMu.Lock()
	defer boundaryStatesMu.Unlock()
	st, ok := boundaryStates[wp]
	if !ok {
		st = &boundaryModalState{}
		boundaryStates[wp] = st
		runtime.AddCleanup(a, func(key weak.Pointer[app]) {
			boundaryStatesMu.Lock()
			delete(boundaryStates, key)
			boundaryStatesMu.Unlock()
		}, wp)
	}
	return st
}

func (a *app) setBoundaryStaleIssues(issues []calc.BoundaryStaleIssue) {
	st := a.boundaryState()
	st.staleIssues = append([]calc.BoundaryStaleIssue(nil), issues...)
}

func (a *app) refreshBoundaryOverrideCount(ctx context.Context) {
	st := a.boundaryState()
	if a.store == nil || a.selectedAssessmentID == 0 {
		st.overrideCount = 0
		return
	}
	list, err := a.store.ListAssessmentBoundaryOverrides(ctx, a.selectedAssessmentID)
	if err != nil {
		st.overrideCount = 0
		return
	}
	st.overrideCount = len(list)
}

func (a *app) selectedPlanBoundaryConfig(ctx context.Context) assessment.BoundaryConfig {
	if ver := a.publishedByLabel(a.calculateVersion); ver != nil {
		return ver.Version.Config.Ranking.Boundary
	}
	if a.store != nil && a.assessmentContext.Assessment.PlanVersion > 0 {
		if ver, err := a.store.GetVersion(ctx, a.assessmentContext.Assessment.PlanVersion); err == nil {
			return ver.Config.Ranking.Boundary
		}
	}
	return assessment.DefaultConfig().Ranking.Boundary
}

func (a *app) openBoundaryModal() {
	st := a.boundaryState()
	st.errorText = ""
	st.rows = nil
	if a.store == nil || a.selectedAssessmentID == 0 {
		st.open = true
		return
	}
	ctx := context.Background()
	counts := map[string]int{}
	if len(a.assessmentRows) > 0 {
		for _, r := range a.assessmentRows {
			counts[r.Subject]++
		}
	} else {
		groups, err := a.store.ListTeachingGroups(ctx, a.assessmentContext.Stage.ID, "")
		if err != nil {
			st.errorText = localizeErrorMessage(err.Error())
			st.open = true
			return
		}
		for _, g := range groups {
			counts[g.Subject]++
		}
	}
	overrides, err := a.store.ListAssessmentBoundaryOverrides(ctx, a.selectedAssessmentID)
	if err != nil {
		st.errorText = localizeErrorMessage(err.Error())
		st.open = true
		return
	}
	st.overrideCount = len(overrides)
	subjectSet := make(map[string]bool, len(counts)+len(overrides))
	for subj := range counts {
		subjectSet[subj] = true
	}
	for _, o := range overrides {
		subjectSet[o.Subject] = true
	}
	subjects := make([]string, 0, len(subjectSet))
	for subj := range subjectSet {
		subjects = append(subjects, subj)
	}
	sortSubjectCodes(subjects)

	overrideMap := make(map[string]store.AssessmentBoundaryOverride, len(overrides))
	for _, o := range overrides {
		overrideMap[o.Subject] = o
	}
	staleSet := make(map[string]bool, len(st.staleIssues))
	for _, issue := range st.staleIssues {
		staleSet[issue.Subject] = true
	}

	boundaryCfg := a.selectedPlanBoundaryConfig(ctx)
	rows := make([]boundaryModalRow, 0, len(subjects))
	for _, subj := range subjects {
		n := counts[subj]
		defFirst, defSecond := 0, 0
		if n > 0 {
			var defErr error
			defFirst, defSecond, defErr = calc.DefaultRankBoundaries(boundaryCfg, subj, n)
			if defErr != nil {
				defFirst, defSecond = 1, n
			}
		}
		row := boundaryModalRow{
			Subject:       subj,
			GroupCount:    n,
			DefaultFirst:  defFirst,
			DefaultSecond: defSecond,
			First:         defFirst,
			Second:        defSecond,
		}
		if o, ok := overrideMap[subj]; ok {
			row.HasOverride = true
			row.SavedGroupCount = o.GroupCount
			row.First = o.FirstRank
			row.Second = o.SecondRank
			row.Reason = o.Reason
			if n == 0 || o.GroupCount != n || o.FirstRank < 1 || o.SecondRank < o.FirstRank || o.SecondRank > n || staleSet[subj] {
				row.Stale = true
			}
		}
		rows = append(rows, row)
	}
	st.rows = rows
	st.open = true
}

func (a *app) boundaryModal(p uiPalette) {
	a.ensureSignals()
	t := p.theme
	st := a.boundaryState()

	modal(&st.open, modalProps{
		Key:         "boundary-overrides",
		Title:       locales.BoundaryModalTitle(),
		OkText:      locales.BoundarySave(),
		CancelText:  locales.BoundaryCancel(),
		Width:       modalWidthWide,
		ScrollState: a.scrollState("modal-boundary-overrides"),
		OnOk: func() {
			a.saveBoundaryOverrides()
			a.bump()
		},
		OnClose: a.bump,
	}, func() {
		ui.Column().Style(style.Width(style.Fill), style.Gap(t.Space(3))).Children(func() {
			if len(st.rows) > 0 {
				ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Justify(style.End), style.Gap(t.Space(2))).Children(func() {
					btn := plainButton(locales.BoundaryResetAll())
					btn.Disabled(func() bool {
						a.dirtyRev.Get()
						for _, r := range st.rows {
							if r.HasOverride || r.First != r.DefaultFirst || r.Second != r.DefaultSecond || strings.TrimSpace(r.Reason) != "" {
								return false
							}
						}
						return true
					})
					btn.OnClick(func() {
						a.resetAllBoundaries()
						a.bump()
					})
				})
			}
			if len(st.rows) == 0 {
				emptyState(p, iconSliders, locales.BoundaryModalEmpty(), "", nil)
			} else {
				ui.Column().Style(style.Width(style.Fill), style.Gap(t.Space(3))).Children(func() {
					for i := range st.rows {
						if i > 0 {
							rule()
						}
						a.boundaryRowCard(p, &st.rows[i], func(subj string) {
							a.resetBoundarySubject(subj)
							a.bump()
						})
					}
				})
			}
			if st.errorText != "" {
				inlineNotice(p, noticeDanger, st.errorText)
			}
		})
	})
}

func (a *app) boundaryRowCard(p uiPalette, row *boundaryModalRow, onReset func(string)) {
	a.ensureSignals()
	t := p.theme
	statusText := locales.BoundaryStatusDefault()
	statusTone := toneNeutral
	if row.Stale {
		statusText = locales.BoundaryStatusStale()
		statusTone = toneWarning
	} else if row.HasOverride || row.First != row.DefaultFirst || row.Second != row.DefaultSecond {
		statusText = locales.BoundaryStatusOverride()
		statusTone = toneAccent
	}

	ui.Column().Key("boundary-row-"+row.Subject).Style(style.Width(style.Fill), style.Padding(t.Space(2), 0), style.Gap(t.Space(2))).Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(t.Space(2))).Children(func() {
			ui.Text(subjectLabel(row.Subject)).Style(style.FontSize(bodySize(t)), style.FontWeight(600), style.NoShrink(true))
			badge(p, fmt.Sprintf(locales.BoundaryGroupCount(), row.GroupCount), toneNeutral)
			badge(p, statusText, statusTone)
			ui.Spacer()
			if row.Stale && row.GroupCount > 0 {
				plainButton(locales.BoundaryKeepCurrentCount()).
					Key("boundary-keep-" + row.Subject).
					Label(subjectLabel(row.Subject) + " " + locales.BoundaryKeepCurrentCount()).OnClick(func() {
					if row.First < 1 {
						row.First = 1
					}
					if row.First > row.GroupCount {
						row.First = row.GroupCount
					}
					if row.Second < row.First {
						row.Second = row.First
					}
					if row.Second > row.GroupCount {
						row.Second = row.GroupCount
					}
					row.SavedGroupCount = row.GroupCount
					row.Stale = false
					a.bump()
				})
			}
			resetBtn := plainButton(locales.BoundaryResetSubject()).
				Key("boundary-reset-" + row.Subject).
				Label(subjectLabel(row.Subject) + " " + locales.BoundaryResetSubject())
			resetBtn.Disabled(func() bool {
				a.dirtyRev.Get()
				return !(row.HasOverride || row.First != row.DefaultFirst || row.Second != row.DefaultSecond || strings.TrimSpace(row.Reason) != "")
			})
			resetBtn.OnClick(func() {
				onReset(row.Subject)
			})
		})
		if row.Stale && row.SavedGroupCount > 0 {
			inlineNotice(p, noticeWarning, fmt.Sprintf(locales.BoundaryStaleDetail(), row.SavedGroupCount, row.GroupCount))
		}
		if row.GroupCount > 0 {
			ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Align(style.Center), style.Gap(t.Space(3))).Children(func() {
				ui.Row().Style(style.Align(style.Center), style.Gap(t.Space(1.5))).Children(func() {
					ui.Text(locales.BoundaryFirstRank()).Style(style.FontSize(captionSize(t)), style.TextColor(p.muted))
					intField(&row.First, 1, row.GroupCount,
						subjectLabel(row.Subject)+" "+locales.BoundaryFirstRank(), a.bumpDirty).
						Key("boundary-first-" + row.Subject)
				})
				ui.Row().Style(style.Align(style.Center), style.Gap(t.Space(1.5))).Children(func() {
					ui.Text(locales.BoundarySecondRank()).Style(style.FontSize(captionSize(t)), style.TextColor(p.muted))
					intField(&row.Second, 1, row.GroupCount,
						subjectLabel(row.Subject)+" "+locales.BoundarySecondRank(), a.bumpDirty).
						Key("boundary-second-" + row.Subject)
				})
				ui.Text(func() string {
					a.dirtyRev.Get()
					if row.Second < row.GroupCount {
						return fmt.Sprintf(locales.BoundaryThirdTierRange(), row.Second+1, row.GroupCount)
					}
					return locales.BoundaryThirdTierNone()
				}).Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.FontFeatures("tnum"))
			})
			textField(&row.Reason, subjectLabel(row.Subject)+" "+locales.BoundaryReason(), locales.BoundaryReasonPlaceholder(), a.bumpDirty).
				Key("boundary-reason-" + row.Subject).Style(style.Width(style.Fill))
		}
	})
}

func (a *app) resetBoundarySubject(subject string) {
	st := a.boundaryState()
	st.errorText = ""
	filtered := st.rows[:0]
	for i := range st.rows {
		if st.rows[i].Subject == subject {
			if st.rows[i].GroupCount == 0 {
				continue
			}
			st.rows[i].First = st.rows[i].DefaultFirst
			st.rows[i].Second = st.rows[i].DefaultSecond
			st.rows[i].Reason = ""
			st.rows[i].SavedGroupCount = st.rows[i].GroupCount
			st.rows[i].Stale = false
		}
		filtered = append(filtered, st.rows[i])
	}
	st.rows = filtered
}

func (a *app) resetAllBoundaries() {
	st := a.boundaryState()
	st.errorText = ""
	filtered := st.rows[:0]
	for i := range st.rows {
		if st.rows[i].GroupCount == 0 {
			continue
		}
		st.rows[i].First = st.rows[i].DefaultFirst
		st.rows[i].Second = st.rows[i].DefaultSecond
		st.rows[i].Reason = ""
		st.rows[i].SavedGroupCount = st.rows[i].GroupCount
		st.rows[i].Stale = false
		filtered = append(filtered, st.rows[i])
	}
	st.rows = filtered
}

func (a *app) saveBoundaryOverrides() {
	st := a.boundaryState()
	st.errorText = ""
	if len(st.rows) == 0 {
		st.open = false
		return
	}
	var toSave []store.AssessmentBoundaryOverride
	var toReset []string
	present := make(map[string]bool, len(st.rows))
	for _, r := range st.rows {
		present[r.Subject] = true
		if r.GroupCount == 0 {
			if r.HasOverride {
				toReset = append(toReset, r.Subject)
			}
			continue
		}
		first := r.First
		second := r.Second
		if first < 1 || second < first || second > r.GroupCount {
			st.errorText = fmt.Sprintf(locales.BoundaryInvalidRange(), subjectLabel(r.Subject), r.GroupCount)
			return
		}
		reason := strings.TrimSpace(r.Reason)
		if first == r.DefaultFirst && second == r.DefaultSecond && reason == "" {
			if r.HasOverride {
				toReset = append(toReset, r.Subject)
			}
			continue
		}
		toSave = append(toSave, store.AssessmentBoundaryOverride{
			Subject:    r.Subject,
			GroupCount: r.GroupCount,
			FirstRank:  first,
			SecondRank: second,
			Reason:     reason,
		})
	}
	if a.store != nil && a.selectedAssessmentID > 0 {
		ctx := context.Background()
		if existing, err := a.store.ListAssessmentBoundaryOverrides(ctx, a.selectedAssessmentID); err == nil {
			for _, o := range existing {
				if !present[o.Subject] {
					toReset = append(toReset, o.Subject)
				}
			}
		}
		for _, subj := range toReset {
			if err := a.store.ResetAssessmentBoundaryOverride(ctx, a.selectedAssessmentID, subj); err != nil {
				st.errorText = localizeErrorMessage(err.Error())
				return
			}
		}
		if len(toSave) > 0 {
			if err := a.store.SaveAssessmentBoundaryOverrides(ctx, a.selectedAssessmentID, toSave); err != nil {
				st.errorText = localizeErrorMessage(err.Error())
				return
			}
		}
		st.staleIssues = nil
		a.assessmentError = ""
		if len(toSave) > 0 || len(toReset) > 0 {
			a.assessmentMessage = locales.BoundarySavedNotice()
		}
		a.reloadAssessments(ctx)
	}
	st.open = false
}
