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

	"github.com/AstraFoundry/design/packages/mygo/sunbeam"
	"github.com/egoist/mygo"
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
		if err := a.store.EnsureAssessmentStatGroups(ctx, a.selectedAssessmentID); err != nil {
			a.assessmentError = localizeErrorMessage(err.Error())
			return
		}
		if groups, gerr := a.store.ListExamStatGroups(ctx, a.selectedAssessmentID); gerr == nil {
			for i := range a.assessments {
				if a.assessments[i].AssessmentID == a.selectedAssessmentID {
					a.assessments[i].GroupCount = len(groups)
					break
				}
			}
		}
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

func (a *app) assessmentPage(c *ui.Context, p uiPalette) {
	a.consumeExportToast(c)
	if a.studentProfileOpen && a.selectedStudentID > 0 {
		a.studentProfilePage(c, p)
		return
	}
	if a.teacherProfileOpen && a.selectedTeacherID > 0 {
		a.teacherProfilePage(c, p)
		return
	}
	t := p.theme
	ui.Column(c).Fill().Gap(t.Space(3)).Children(func() {
		a.examHubSubnav(c, p, 1)
		pageHeading(c, p, locales.AssessmentTitle(), "", func() {
			if labelledButton(c, locales.AssessmentNewExam(), iconPlus, len(a.assessments) == 0).Clicked() {
				a.page = pageExams
				a.openNewExam()
			}
		})
		if a.assessmentError != "" {
			notice(c, p, noticeDanger, a.assessmentError)
			if st := a.boundaryState(); len(st.staleIssues) > 0 {
				if overview := a.selectedAssessmentOverview(); overview != nil && !overview.Archived {
					ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
						if labelledButton(c, locales.BoundaryReviewButton(), iconSliders, false).Clicked() {
							a.openBoundaryModal()
						}
					})
				}
			}
		}
		if len(a.assessments) == 0 {
			emptyState(c, p, iconEmptyBatch, locales.AssessmentEmpty(), locales.AssessmentEmptyHint(), func() {
				if labelledButton(c, locales.AssessmentNewExam(), iconPlus, true).Clicked() {
					a.page = pageExams
					a.openNewExam()
				}
			})
			return
		}
		if len(a.assessments) <= 1 {
			ui.Column(c).Fill().MinWidth(0).MinHeight(0).Clip().Children(func() {
				a.assessmentDetail(c, p)
			})
		} else {
			winW, _ := c.Size()
			availW := max(0, winW-a.effectiveSidebarWidth(c, t)-2*pagePadding)
			if availW > 0 {
				maxSidebar := min(210, availW*0.24)
				if a.batchSidebarWidth == 0 || a.batchSidebarWidth > maxSidebar {
					a.batchSidebarWidth = maxSidebar
				}
			}
			ui.Split(c, &a.batchSidebarWidth, func() {
				ui.Column(c).Fill().MinWidth(0).MinHeight(0).Clip().Padding(0, t.Space(4), 0, 0).Children(func() {
					a.assessmentList(c, p)
				})
			}, func() {
				ui.Column(c).Fill().MinWidth(0).MinHeight(0).Clip().Padding(0, 0, 0, t.Space(4)).Children(func() {
					a.assessmentDetail(c, p)
				})
			}).Grow(1).MinHeight(0)
		}
	})
	a.boundaryModal(c, p)
}

func (a *app) assessmentList(c *ui.Context, p uiPalette) {
	t := p.theme
	if a.batchSidebarWidth == 0 {
		a.batchSidebarWidth = t.Space(64)
	}
	listPanel(c, p, locales.AssessmentListTitle(), len(a.assessments), func() {
		ui.Scroll(c).Fill().Children(func() {
			ui.Column(c).FillWidth().Gap(t.Space(1)).Children(func() {
				for _, item := range a.assessments {
					item := item
					selected := item.AssessmentID == a.selectedAssessmentID
					label := a.assessmentOverviewLabel(item)
					row := listRowButton(c.Key("assessment-row-"+strconv.FormatInt(item.AssessmentID, 10)), label).
						Height(0).MinHeight(t.Space(14)).Padding(t.Space(3), t.Space(3)).
						AlignItems(ui.Start)
					if selected {
						row.Background(p.fill)
					}
					row.Children(func() {
						ui.Column(c).FillWidth().MinWidth(0).Gap(t.Space(0.5)).Children(func() {
							ui.Text(c, label).FontSize(bodySize(t)).
								FontWeight(500).SingleLine().MinWidth(0).Shrink(1).Tooltip(label)
							meta := fmt.Sprintf(locales.AssessmentListMeta(), a.academicYearLabel(item.AcademicYearStart),
								a.examTermName(item.Term),
								fmt.Sprintf(locales.AssessmentStudentCount(), formatInt(item.RosterCount)))
							ui.Text(c, meta).
								FontSize(captionSize(t)).TextColor(p.muted).SingleLine().MinWidth(0).Shrink(1).Tooltip(meta)
						})
					})
					if row.Clicked() {
						a.selectAssessment(item.AssessmentID)
					}
				}
			})
		})
	})
}

func (a *app) assessmentOverviewLabel(item store.AssessmentOverview) string {
	return fmt.Sprintf(locales.AssessmentOption(), item.CohortName, a.examTypeName(item.ExamType))
}

func (a *app) assessmentMissingItems(overview store.AssessmentOverview) []string {
	groupCount := overview.GroupCount
	if groupCount == 0 && a.boundaryState().stageHasClasses {
		groupCount = 1
	}
	items := []struct {
		label string
		count int
	}{
		{locales.ExamTabRoster(), overview.RosterCount},
		{locales.ExamTabScores(), overview.ScoreCount},
		{locales.ExamTabCutoffs(), overview.CutoffCount},
		{locales.ExamTabTargets(), overview.TargetCount},
		{locales.ExamTabGroups(), groupCount},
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

func (a *app) assessmentDetail(c *ui.Context, p uiPalette) {
	overview := a.selectedAssessmentOverview()
	if overview == nil {
		emptyState(c, p, iconEmptyBatch, locales.AssessmentSelectHint(), "", nil)
		return
	}
	t := p.theme
	stage := 0
	switch {
	case overview.Archived:
		stage = 2
	case overview.RosterCount == 0:
		stage = 0
	case !a.assessmentReady(*overview):
		stage = 0
	case overview.Status == "calculated" && !a.assessmentOfficialStale:
		stage = 2
	default:
		stage = 1
	}
	ui.Column(c).Fill().MinHeight(0).Gap(t.Space(1.5)).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.End).Gap(t.Space(3)).Children(func() {
			ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(t.Space(1)).Children(func() {
				ui.Text(c, overview.ExamName).FontSize(titleSize(t)).FontWeight(500).
					SingleLine().MinWidth(0).Shrink(1).Tooltip(overview.ExamName).
					Role(ui.RoleHeading).Level(1)
				ui.Row(c).FillWidth().Wrap().Gap(t.Space(1)).Children(func() {
					badge(c, p, a.examTypeName(overview.ExamType), toneAccent)
					badge(c, p, overview.CohortName, toneNeutral)
					badge(c, p, a.stageName(overview.GradeLevel), toneNeutral)
					if overview.Archived {
						badge(c, p, locales.ExamArchivedBadge(), toneWarning)
					}
				})
				ui.Textf(c, locales.AssessmentDetailMeta(), a.academicYearLabel(overview.AcademicYearStart),
					a.examTermName(overview.Term), overview.ExamDate).FontSize(captionSize(t)).
					TextColor(p.muted).FontFeatures("tnum").SingleLine()
			})
			status, statusLabel := a.assessmentStatusDisplay(*overview)
			statusBadge(c, p, status, statusLabel)
		})
		a.assessmentSteps(c, p, stage)
		a.assessmentActions(c, p, *overview)
		if len(a.assessmentRows) == 0 {
			ui.Scroll(c).Grow(1).Shrink(1).MinHeight(0).Children(func() {
				ui.Column(c).FillWidth().Gap(t.Space(4)).Children(func() {
					a.assessmentChecklist(c, p, *overview)
				})
			})
		} else {
			ui.Column(c).Grow(1).Shrink(1).MinHeight(0).Children(func() {
				a.assessmentResults(c, p)
			})
		}
	})
}

func (a *app) assessmentSteps(c *ui.Context, p uiPalette, current int) {
	labels := []string{
		locales.AssessmentStepPrepare(),
		locales.AssessmentStepCalculate(),
		locales.AssessmentStepExport(),
	}
	stepsBar(c, p, labels, current)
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
	case "roster":
		return locales.ExamTabRoster()
	case "scores":
		return locales.ExamTabScores()
	case "cutoffs":
		return locales.ExamTabCutoffs()
	case "targets":
		return locales.ExamTabTargets()
	case "groups":
		return locales.ExamTabGroups()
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

func (a *app) assessmentChecklist(c *ui.Context, p uiPalette, overview store.AssessmentOverview) {
	t := p.theme
	items := []struct {
		Label string
		Count int
		Meta  string
		Tab   int
	}{
		{locales.ExamTabRoster(), overview.RosterCount,
			fmt.Sprintf(locales.AssessmentCountStudents(), formatInt(overview.RosterCount)), 0},
		{locales.ExamTabScores(), overview.ScoreCount,
			fmt.Sprintf(locales.AssessmentCountScores(), formatInt(overview.ScoreCount)), 1},
		{locales.ExamTabCutoffs(), overview.CutoffCount,
			fmt.Sprintf(locales.AssessmentCountCutoffs(), formatInt(overview.CutoffCount)), 2},
		{locales.ExamTabTargets(), overview.TargetCount,
			fmt.Sprintf(locales.AssessmentCountTargets(), formatInt(overview.TargetCount)), 3},
		{locales.ExamTabGroups(), overview.GroupCount,
			fmt.Sprintf(locales.AssessmentCountGroups(), formatInt(overview.GroupCount)), 4},
	}
	ui.Column(c).FillWidth().Gap(t.Space(1)).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Children(func() {
			sectionHeading(c, p, locales.AssessmentChecklistTitle(), -1)
		})
		rule(c)
		for _, item := range items {
			item := item
			missing := item.Count == 0
			row := listRowButton(c, item.Label).
				MinHeight(t.Space(9)).Padding(t.Space(2), t.Space(3)).
				AlignItems(ui.Center)
			row.Children(func() {
				if missing {
					ui.Icon(c, iconAlert).Size(iconSizeSM, iconSizeSM).TextColor(p.warning)
				} else {
					ui.Icon(c, iconCheck).Size(iconSizeSM, iconSizeSM).TextColor(p.success)
				}
				ui.Text(c, item.Label).FontSize(bodySize(t)).Grow(1).SingleLine().
					TextAlign(ui.Start)
				ui.Text(c, item.Meta).FontSize(captionSize(t)).
					TextColor(p.muted).SingleLine().FontFeatures("tnum")
				ui.Icon(c, iconArrowRight).Size(iconSizeSM, iconSizeSM).TextColor(p.muted)
			})
			if row.Clicked() {
				a.openExamTab(overview, item.Tab)
			}
			rule(c)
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

func (a *app) assessmentActions(c *ui.Context, p uiPalette, overview store.AssessmentOverview) {
	t := p.theme
	ui.Column(c).FillWidth().Gap(t.Space(2)).Children(func() {
		rule(c)
		if overview.Archived {
			notice(c, p, noticeInfo, locales.ExamArchivedNotice())
		} else {
			missing := a.assessmentMissingItems(overview)
			if len(missing) > 0 {
				notice(c, p, noticeWarning, fmt.Sprintf(locales.AssessmentPrepareRequired(),
					strings.Join(missing, locales.ListSeparator())))
			}
			if a.assessmentOfficialStale {
				notice(c, p, noticeWarning, a.staleNoticeText())
			}
		}
		ui.Row(c).Wrap().AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
			if len(a.published) == 0 {
				inlineNotice(c, p, noticeWarning, locales.BatchSelectVersion())
			} else {
				selectField(c, "workbench-version", &a.calculateVersion, a.versionOptions(), locales.AssessmentPlanVersion()).
					Width(t.Space(52)).Label(locales.AssessmentPlanVersion())
			}
			ui.Spacer(c)
			ui.Row(c).Wrap().AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
				secondaryLabel := locales.AssessmentStepPrepare()
				if count := a.boundaryState().overrideCount; count > 0 && !overview.Archived {
					secondaryLabel = fmt.Sprintf(locales.LabelQualifier(), secondaryLabel, formatInt(count))
				}
				ui.PopoverMenuButton(c.Key("workbench-secondary-actions"), secondaryLabel, func(m *ui.Menu) {
					if m.Item(locales.AssessmentFixExamShort()).Chosen() {
						a.openExamTab(overview, 0)
					}
					if !overview.Archived {
						bItem := m.Item(locales.BoundaryAdjustButton())
						if a.assessmentBusy {
							bItem.Disabled(true)
						}
						if bItem.Chosen() {
							a.openBoundaryModal()
						}
					}
				}).Height(controlHeight(t)).Radius(sunbeam.RadiusFull).Role(ui.RoleButton).
					Label(secondaryLabel).Tooltip(locales.AssessmentFixExamShort())
				trial := labelledButton(c, locales.AssessmentTrial(), iconCalculate, false)
				trial.Disabled(a.assessmentBusy || (!overview.Archived && (len(a.published) == 0 || !a.assessmentReady(overview))))
				if trial.Clicked() {
					a.startAssessmentTrial()
				}
				exportPrimary := overview.Archived || a.officialExportReady()
				calculate := labelledButton(c, locales.AssessmentCalculate(), iconCalculate, !overview.Archived && !exportPrimary)
				calculate.Disabled(a.assessmentBusy || (!overview.Archived && (len(a.published) == 0 || !a.assessmentReady(overview))))
				if calculate.Clicked() {
					a.startAssessmentCalculate()
				}
				exportDisabled := a.assessmentBusy || !a.officialExportReady()
				export := labelledButton(c, locales.AssessmentExport(), iconExport, exportPrimary)
				export.Disabled(exportDisabled)
				if exportDisabled {
					export.Tooltip(locales.WorkbenchTrialExportTooltip())
				}
				if export.Clicked() {
					a.chooseAssessmentExport()
				}
			})
		})
		if showDelayedBusy(c, "assessment-busy", a.assessmentBusy) {
			ui.Row(c).AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
				ui.Spinner(c).Label(locales.BatchWorking())
				ui.Text(c, locales.BatchWorking()).FontSize(bodySize(t)).TextColor(p.muted)
			})
		}
		if a.assessmentMessage != "" {
			notice(c, p, noticeSuccess, a.assessmentMessage)
		}
		if len(a.assessmentRows) == 0 {
			ui.Text(c, locales.AssessmentNotCalculated()).FontSize(bodySize(t)).
				TextColor(p.muted).Pretty()
		}
	})
}

func (a *app) assessmentResults(c *ui.Context, p uiPalette) {
	t := p.theme
	ui.Column(c).Grow(1).Shrink(1).MinHeight(0).FillWidth().Gap(t.Space(1.5)).Children(func() {
		a.assessmentResultsHeader(c, p)
		if len(a.assessmentRows) == 0 {
			smallEmptyState(c, p, locales.AssessmentNoResults())
			return
		}
		if a.assessmentRun.ID != 0 && !a.assessmentRun.IsOfficial && a.latestOfficialRun().ID == 0 {
			inlineNotice(c, p, noticeInfo, locales.WorkbenchTrialExportHint())
		}
		switch a.assessmentResultTab {
		case 1:
			a.assessmentClassResults(c, p)
		case 2:
			a.assessmentTeacherResults(c, p)
		default:
			a.assessmentSubjectResults(c, p)
		}
		a.consumeResultRowSelection()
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

func (a *app) assessmentSubjectResults(c *ui.Context, p uiPalette) {
	t := p.theme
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
		ui.Row(c).AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
			selectField(c, "workbench-subject-filter", &next, options, locales.AssessmentFilterAllSubjects()).
				Width(t.Space(48)).Label(locales.ColumnSubject())
		})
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
		}
	}
	rawRows := a.filteredAssessmentRows()
	rows := make([]store.StoredResultRow, len(rawRows))
	copy(rows, rawRows)
	st := a.boundaryState()
	a.resultTable.Sort = &st.subjectResultSort
	if st.subjectResultSort.Column != "" {
		desc := st.subjectResultSort.Descending
		sort.SliceStable(rows, func(i, j int) bool {
			var less bool
			switch st.subjectResultSort.Column {
			case "class":
				less = rows[i].LeadClassName < rows[j].LeadClassName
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
	}
	a.resultTable.Key = func(row int) any {
		r := rows[row]
		return fmt.Sprintf("%d:%d:%s:%s:%s", r.ID, r.StatGroupID, r.Subject, r.LeadClassName, r.StatGroupName)
	}
	a.resultTable.Selection = &a.resultSelection
	a.resultTable.RowHeight = tableRowHeight(t)
	columns := []ui.TableColumn{
		{ID: "class", Title: locales.ColumnClass(), Width: tableColWidth(c, t.Space(16), locales.ColumnClass(), "高一10班", 0)},
		{ID: "subject", Title: locales.ColumnSubject(), Width: tableColWidth(c, t.Space(18), locales.ColumnSubject(), "思想政治", 0)},
		{ID: "group", Title: locales.ColumnStatGroup(), Width: tableColWidth(c, t.Space(18), locales.ColumnStatGroup(), "1班+2班", 0)},
		{ID: "teachers", Title: locales.ColumnTeachers(), Width: 0, MinWidth: tableColWidth(c, t.Space(20), locales.ColumnTeachers(), "张老师", 0)},
		{ID: "total", Title: locales.ColumnTotal(), Width: tableColWidth(c, t.Space(22), locales.ColumnTotal(), "100.0", 12), Align: ui.End, Sortable: true},
		{ID: "rank", Title: locales.ColumnRank(), Width: tableColWidth(c, t.Space(16), locales.ColumnRank(), "999", 12), Align: ui.End, Sortable: true},
		{ID: "tier", Title: locales.ColumnTier(), Width: tableColWidth(c, t.Space(18), locales.ColumnTier(), locales.LevelFirst(), 12)},
		{ID: "points", Title: locales.ColumnPoints(), Width: tableColWidth(c, t.Space(16), locales.ColumnPoints(), "100.0", 12), Align: ui.End, Sortable: true},
	}
	rule(c)
	ui.Table(c, &a.resultTable, columns, len(rows), func(row, col int) {
		item := rows[row]
		switch col {
		case 0:
			cellText(c, p, item.LeadClassName)
		case 1:
			cellText(c, p, subjectLabel(item.Subject))
		case 2:
			cellText(c, p, item.StatGroupName)
		case 3:
			cellText(c, p, decodeNames(item.TeacherNames))
		case 4:
			ui.Text(c, formatScore(item.Total)).FontWeight(600).FontFeatures("tnum")
		case 5:
			ui.Text(c, formatRank(item.Rank)).FontWeight(600).FontFeatures("tnum")
		case 6:
			tierTone := toneNeutral
			switch item.TierIndex {
			case 0:
				tierTone = toneSuccess
			case 2:
				tierTone = toneWarning
			}
			badge(c, p, levelLabel(item.TierIndex), tierTone)
		case 7:
			ui.Text(c, formatScore(item.Points)).FontFeatures("tnum")
		}
	}).Label(locales.AssessmentViewBySubject()).Grow(1).Shrink(1).MinHeight(0).FillWidth()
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
		item, exists := classMap[row.LeadClassName]
		if !exists {
			item = &classSummaryItem{
				ClassName:       row.LeadClassName,
				SubjectScores:   make(map[string]float64),
				SubjectTeachers: make(map[string]string),
			}
			classMap[row.LeadClassName] = item
			classOrder = append(classOrder, row.LeadClassName)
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

func (a *app) assessmentClassResults(c *ui.Context, p uiPalette) {
	t := p.theme
	subjects, rawItems := a.classSummaryData()
	if len(rawItems) == 0 {
		smallEmptyState(c, p, locales.AssessmentNoResults())
		return
	}
	items := make([]classSummaryItem, len(rawItems))
	copy(items, rawItems)
	st := a.boundaryState()
	a.classResultTable.Sort = &st.classResultSort
	if st.classResultSort.Column != "" {
		desc := st.classResultSort.Descending
		sort.SliceStable(items, func(i, j int) bool {
			var less bool
			switch st.classResultSort.Column {
			case "class":
				less = items[i].ClassName < items[j].ClassName
			case "completion":
				less = items[i].CompletionScore < items[j].CompletionScore
			case "total":
				less = items[i].Total < items[j].Total
			default:
				if strings.HasPrefix(st.classResultSort.Column, "sub:") {
					s := strings.TrimPrefix(st.classResultSort.Column, "sub:")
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
	a.classResultTable.Key = func(row int) any {
		return items[row].ClassName
	}
	a.classResultTable.Selection = &a.classSelection
	a.classResultTable.RowHeight = tableRowHeight(t)
	columns := []ui.TableColumn{
		{ID: "class", Title: locales.ColumnClass(), Width: tableColWidth(c, t.Space(20), locales.ColumnClass(), "高一10班", 16), Fixed: true, Sortable: true},
		{ID: "completion", Title: locales.ColumnClassCompletionScore(), Width: tableColWidth(c, t.Space(26), locales.ColumnClassCompletionScore(), "100.0", 16), Align: ui.End, Sortable: true},
	}
	for _, s := range subjects {
		lbl := subjectLabel(s)
		columns = append(columns, ui.TableColumn{
			ID:       "sub:" + s,
			Title:    lbl,
			Width:    tableColWidth(c, t.Space(22), lbl, "欧阳老师", 16),
			Align:    ui.End,
			Sortable: true,
		})
	}
	columns = append(columns, ui.TableColumn{
		ID:       "total",
		Title:    locales.ColumnClassTotal(),
		Width:    tableColWidth(c, t.Space(24), locales.ColumnClassTotal(), "1000.0", 16),
		Align:    ui.End,
		Sortable: true,
	})
	ui.Text(c, locales.WorkbenchClassTotalHint()).FontSize(captionSize(t)).TextColor(p.muted)
	rule(c)
	ui.Table(c, &a.classResultTable, columns, len(items), func(row, col int) {
		item := items[row]
		switch {
		case col == 0:
			ui.Text(c, dashOr(item.ClassName)).FontWeight(500).SingleLine()
		case col == 1:
			if item.HasCompletion {
				ui.Text(c, formatScore(item.CompletionScore)).FontWeight(500).FontFeatures("tnum")
			} else {
				ui.Text(c, "-").TextColor(p.muted)
			}
		case col < len(columns)-1:
			s := subjects[col-2]
			score, ok := item.SubjectScores[s]
			teacher := strings.TrimSpace(item.SubjectTeachers[s])
			ui.Column(c).AlignItems(ui.End).Gap(0).Children(func() {
				if ok {
					ui.Text(c, formatScore(score)).FontSize(bodySize(t)).LineHeight(1.15).FontWeight(600).FontFeatures("tnum").SingleLine()
				} else {
					ui.Text(c, "-").FontSize(bodySize(t)).LineHeight(1.15).TextColor(p.muted).SingleLine()
				}
				if teacher != "" {
					ui.Text(c, teacher).FontSize(max(10, captionSize(t)-1)).LineHeight(1.1).TextColor(p.muted).SingleLine().Tooltip(teacher)
				}
			})
		case col == len(columns)-1:
			ui.Text(c, formatScore(item.Total)).FontWeight(600).FontFeatures("tnum")
		}
	}).Label(locales.AssessmentViewByClass()).Grow(1).Shrink(1).MinHeight(0).FillWidth()
}

func (a *app) assessmentTeacherResults(c *ui.Context, p uiPalette) {
	t := p.theme
	rawScores := a.assessmentPersonal
	if len(rawScores) == 0 {
		smallEmptyState(c, p, locales.AssessmentNoResults())
		return
	}
	scores := make([]store.StoredPersonalScore, len(rawScores))
	copy(scores, rawScores)
	st := a.boundaryState()
	a.teacherResultTable.Sort = &st.teacherResultSort
	if st.teacherResultSort.Column != "" {
		desc := st.teacherResultSort.Descending
		sort.SliceStable(scores, func(i, j int) bool {
			var less bool
			switch st.teacherResultSort.Column {
			case "teacher":
				less = scores[i].TeacherName < scores[j].TeacherName
			case "subject":
				less = scores[i].Subject < scores[j].Subject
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
	}
	a.teacherResultTable.Key = func(row int) any {
		return fmt.Sprintf("%s:%s", scores[row].TeacherName, scores[row].Subject)
	}
	a.teacherResultTable.Selection = &a.teacherSelection
	a.teacherResultTable.RowHeight = tableRowHeight(t)
	columns := []ui.TableColumn{
		{ID: "teacher", Title: locales.ColumnTeacherName(), Width: tableColWidth(c, t.Space(28), locales.ColumnTeacherName(), "张老师", 16), Sortable: true},
		{ID: "grade", Title: locales.ColumnGrade(), Width: tableColWidth(c, t.Space(18), locales.ColumnGrade(), locales.GradeG1(), 0)},
		{ID: "subject", Title: locales.ColumnSubject(), Width: tableColWidth(c, t.Space(20), locales.ColumnSubject(), "思想政治", 16), Sortable: true},
		{ID: "points", Title: locales.ColumnGroupPoints(), Width: 0},
		{ID: "score", Title: locales.ColumnPersonalScore(), Width: tableColWidth(c, t.Space(26), locales.ColumnPersonalScore(), "100.0", 16), Align: ui.End, Sortable: true},
	}
	rule(c)
	ui.Table(c, &a.teacherResultTable, columns, len(scores), func(row, col int) {
		item := scores[row]
		switch col {
		case 0:
			cellText(c, p, item.TeacherName)
		case 1:
			cellText(c, p, gradeLabel(item.Grade))
		case 2:
			cellText(c, p, subjectLabel(item.Subject))
		case 3:
			cellText(c, p, formatPoints(item.GroupPoints))
		case 4:
			ui.Text(c, formatScore(item.Score)).FontWeight(600).FontFeatures("tnum")
		}
	}).Label(locales.AssessmentViewByTeacher()).Grow(1).Shrink(1).MinHeight(0).FillWidth()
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

func (a *app) assessmentResultsHeader(c *ui.Context, p uiPalette) {
	t := p.theme
	ui.Column(c).FillWidth().Gap(t.Space(2)).Children(func() {
		ui.Row(c).FillWidth().Wrap().AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Gap(t.Space(2)).Shrink(0).Children(func() {
				ui.Text(c, locales.AssessmentResults()).FontSize(sectionSize(t)).FontWeight(500).SingleLine()
				ui.Text(c, formatInt(len(a.assessmentRows))).FontSize(captionSize(t)).TextColor(p.muted).
					FontFeatures("tnum").Shrink(0)
			})
			if a.assessmentRun.ID != 0 {
				kind := locales.AssessmentTrialResults()
				tone := toneNeutral
				if a.assessmentRun.IsOfficial {
					kind = locales.AssessmentOfficialResults()
					tone = toneAccent
				}
				badge(c, p, kind, tone)
			}
			if len(a.assessmentRuns) > 1 {
				chosen := a.runOptionLabelForID(a.assessmentRunID)
				next := chosen
				selectField(c, "workbench-runs", &next, a.runOptions(), locales.AssessmentRunSelect()).
					MinWidth(240).MaxWidth(380).Grow(1).Label(locales.AssessmentRunSelect()).Tooltip(chosen)
				if next != chosen {
					if id, ok := a.runIDForLabel(next); ok {
						a.selectAssessmentRun(id)
					}
				}
				if labelledButton(c, locales.WorkbenchCompareRuns(), iconDiff, false).Clicked() {
					a.openRunCompare()
				}
			}
			ui.Spacer(c)
			if a.assessmentRun.ID != 0 {
				ui.Textf(c, locales.AssessmentRunMeta(), formatTime(a.assessmentRun.CreatedAt)).
					FontSize(captionSize(t)).TextColor(p.muted).FontFeatures("tnum").
					SingleLine().Shrink(0)
			}
		})
		ui.Row(c).FillWidth().Wrap().AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
			segmentedField(c, &a.assessmentResultTab, []string{
				locales.AssessmentViewBySubject(),
				locales.AssessmentViewByClass(),
				locales.AssessmentViewByTeacher(),
			}, locales.AssessmentViewMode())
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

// consumeResultRowSelection 消费行点击产生的选中：
// 选中在下一帧出现，这里打开对应行的详情并清空选中。
func (a *app) consumeResultRowSelection() {
	if a.resultDetailOpen {
		return
	}
	if a.resultSelection.Len() > 0 {
		for key := range a.resultSelection.All() {
			row := a.resultRowByKey(key)
			if row != nil {
				a.openResultDetail(*row)
			}
			break
		}
		a.resultSelection.Clear()
		return
	}
	if a.classSelection.Len() > 0 {
		for className := range a.classSelection.All() {
			for _, row := range a.assessmentRows {
				if row.LeadClassName == className {
					a.openResultDetail(row)
					break
				}
			}
			break
		}
		a.classSelection.Clear()
		return
	}
	if a.teacherSelection.Len() > 0 {
		for key := range a.teacherSelection.All() {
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
				if row.StatGroupID == sgID && row.Subject == subject &&
					row.LeadClassName == leadClass && row.StatGroupName == sgName {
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
			if row.StatGroupID == id && row.Subject == parts[1] {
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
	Group     store.ExamStatGroup
	Students  []store.ResultRowStudent
	Teachers  []resultDetailTeacher
	Boundary  *store.ResultRunBoundary
}

func (a *app) closeResultDetail() {
	a.resultDetailOpen = false
	a.resultSelection.Clear()
	a.classSelection.Clear()
	a.teacherSelection.Clear()
}

// openResultDetail 为一条结果行收集详情并打开抽屉。
func (a *app) openResultDetail(row store.StoredResultRow) {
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
	groups, err := a.store.ListExamStatGroups(ctx, a.selectedAssessmentID)
	if err != nil {
		a.assessmentError = localizeErrorMessage(err.Error())
		return
	}
	var group store.ExamStatGroup
	for _, item := range groups {
		if item.ID == row.StatGroupID {
			group = item
			break
		}
	}
	students, err := a.store.AssessmentRowStudents(ctx, a.assessmentRun.ID, row.StatGroupID, row.Subject)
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
		Group:     group,
		Students:  students,
		Teachers:  teacherLinks,
		Boundary:  boundaryPtr,
	}
	a.resultDetailOpen = true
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

func (a *app) consumeExportToast(c *ui.Context) {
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

func (a *app) zeroModal(c *ui.Context, p uiPalette) {
	t := p.theme
	fill := false
	if modal(c, &a.zeroOpen, modalProps{
		Key:        "zero-target",
		Title:      locales.ZeroTitle(),
		OkText:     locales.ZeroFill(),
		CancelText: locales.ZeroClose(),
		Width:      modalWidthWide,
	}, func() {
		ui.Column(c).FillWidth().Gap(t.Space(4)).Children(func() {
			ui.Row(c).AlignItems(ui.Start).Gap(t.Space(3)).Children(func() {
				ui.Box(c).Size(t.Space(11), t.Space(11)).Radius(t.Space(3)).
					Background(p.warningSoft).Center().Children(func() {
					ui.Icon(c, iconAlert).Size(iconSizeMD, iconSizeMD).TextColor(p.warning)
				})
				ui.Column(c).Grow(1).Gap(t.Space(1)).Children(func() {
					ui.Text(c, locales.ZeroIntro()).FontSize(bodySize(t)).TextColor(p.muted).Pretty()
				})
			})
			ui.Column(c).FillWidth().Gap(t.Space(3)).Children(func() {
				for index := range a.zeroIssues {
					if index > 0 {
						rule(c)
					}
					a.zeroIssueCard(c, p, index)
				}
			})
			a.dialogField(c, "zero-reason", locales.ZeroReason(), "", func() {
				textField(c, &a.zeroReason, locales.ZeroReason(), "")
			})
			if a.zeroError != "" {
				inlineNotice(c, p, noticeDanger, a.zeroError)
			}
		})
	}) {
		fill = true
	}
	if fill {
		a.startFillZero()
	}
}

func (a *app) zeroIssueCard(c *ui.Context, p uiPalette, index int) {
	t := p.theme
	issue := a.zeroIssues[index]
	if a.zeroExcluded == nil {
		a.zeroExcluded = map[string]bool{}
	}
	excluded := a.zeroExcluded[issue.ClassID]
	ui.Column(c).FillWidth().Padding(t.Space(2), 0).Gap(t.Space(2)).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
			ui.Text(c, issue.ClassName).FontSize(bodySize(t)).FontWeight(600).
				Grow(1).Shrink(1).MinWidth(0).SingleLine().Tooltip(issue.ClassName)
			nextExcluded := excluded
			checkboxField(c, &nextExcluded, locales.ZeroTargetBatchExclude()).
				Label(issue.ClassName + " " + locales.ZeroTargetBatchExclude())
			if nextExcluded != excluded {
				a.zeroExcluded[issue.ClassID] = nextExcluded
				excluded = nextExcluded
			}
		})
		if excluded {
			return
		}
		tiers := issue.MissingTiers
		if len(tiers) == 0 {
			tiers = issue.AllTiers
			ui.Text(c, locales.ZeroExplicitZero()).FontSize(captionSize(t)).TextColor(p.muted)
		}
		for _, tier := range tiers {
			key := issue.ClassID + ":" + tier
			ui.Row(c).AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
				ui.Text(c, a.tierLabel(tier)).MinWidth(116)
				name := issue.ClassName + " " + a.tierLabel(tier)
				numberField(c, a.zeroValues[key], 0, 100000, 1, key).
					Width(t.Space(36)).Label(name)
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
// 保留主表视野的同时展示指标公式明细、合并组成员与每位参与学生的实考成绩、分科方向与达线状态。
func (a *app) resultDetailModal(c *ui.Context, p uiPalette) {
	t := p.theme
	detail := a.resultDetail
	wasOpen := a.resultDetailOpen
	row := detail.Row
	subtitle := ""
	if row.LeadClassName != "" || row.Subject != "" {
		subtitle = row.LeadClassName + " · " + subjectLabel(row.Subject)
	}
	var openTeacherID int64
	var openStudentID int64
	sideDrawer(c, &a.resultDetailOpen, sideDrawerProps{
		Key:      "result-detail",
		Title:    locales.AssessmentDetailTitle(),
		Subtitle: subtitle,
		Width:    560,
	}, func() {
		ui.Column(c).FillWidth().Gap(t.Space(3)).Children(func() {
			if row.StatGroupName != "" {
				ui.Row(c).FillWidth().Wrap().Gap(t.Space(1)).Children(func() {
					badge(c, p, row.StatGroupName, toneNeutral)
				})
			}
			sectionHeading(c, p, locales.AssessmentDetailIndicators(), -1)
			rule(c)
			a.detailIndicator(c, p, locales.PlanIndicatorImprovement(), detail.Formulas["improvement"],
				[]detailOperand{
					{Label: locales.AssessmentDetailClassAverage(), Value: formatScore(row.ClassAverage)},
					{Label: locales.AssessmentDetailGradeAverage(), Value: formatScore(row.GradeAverage)},
					{Label: locales.AssessmentDetailBaselineRatio(), Value: formatBaselineRatio(row.BaselineRatio)},
				},
				formatScore(row.ImprovementRaw), formatScore(row.ImprovementScore))
			a.detailIndicator(c, p, locales.PlanIndicatorPass(), detail.Formulas["pass"],
				[]detailOperand{
					{Label: locales.AssessmentDetailPassCount(), Value: formatInt(row.PassCount)},
					{Label: locales.AssessmentDetailPassTarget(), Value: formatTargetCount(row.PassTarget)},
				},
				formatScore(row.PassRaw), formatScore(row.PassScore))
			if row.CompletionParticipate {
				a.detailIndicator(c, p, locales.PlanIndicatorCompletion(), detail.Formulas["completion"],
					[]detailOperand{
						{Label: locales.AssessmentDetailCompletionActual(), Value: formatScore(row.CompletionActual)},
						{Label: locales.AssessmentDetailCompletionBase(), Value: formatScore(row.CompletionBase)},
					},
					formatScore(row.CompletionRaw), formatScore(row.CompletionScore))
			} else {
				ui.Row(c).AlignItems(ui.Center).Children(func() {
					ui.Text(c, locales.PlanIndicatorCompletion()).FontSize(bodySize(t))
					ui.Spacer(c)
					ui.Text(c, locales.AssessmentDetailNoCompletion()).FontSize(bodySize(t)).TextColor(p.muted)
				})
			}
			a.detailRow(c, p, locales.AssessmentDetailBasis(), detail.PlanLabel)
			if detail.Boundary != nil {
				b := detail.Boundary
				src := locales.AssessmentDetailBoundarySourceDefault()
				srcTone := toneNeutral
				if b.Source == "override" {
					src = locales.AssessmentDetailBoundarySourceOverride()
					srcTone = toneAccent
				}
				boundText := fmt.Sprintf(locales.AssessmentDetailBoundaryFormat(), b.FirstRank, b.SecondRank, b.SecondRank, b.GroupCount)
				ui.Row(c).FillWidth().Wrap().AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
					ui.Text(c, locales.AssessmentDetailBoundary()).FontSize(captionSize(t)).TextColor(p.muted)
					ui.Spacer(c)
					ui.Text(c, boundText).FontSize(bodySize(t)).FontFeatures("tnum")
					badge(c, p, src, srcTone)
				})
				if b.Source == "override" && strings.TrimSpace(b.Reason) != "" {
					a.detailRow(c, p, locales.BoundaryReason(), b.Reason)
				}
			}
			a.detailRow(c, p, locales.AssessmentDetailGroup(), a.detailGroupMembers(detail))
			a.detailRow(c, p, locales.AssessmentDetailLeadClass(), row.LeadClassName)
			if len(detail.Teachers) == 0 {
				a.detailRow(c, p, locales.AssessmentDetailTeachers(), decodeNames(row.TeacherNames))
			} else {
				ui.Row(c).FillWidth().Wrap().AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
					ui.Text(c, locales.AssessmentDetailTeachers()).FontSize(captionSize(t)).TextColor(p.muted)
					ui.Spacer(c)
					for idx, tc := range detail.Teachers {
						if idx > 0 {
							ui.Text(c, locales.ListSeparator()).FontSize(captionSize(t)).TextColor(p.muted)
						}
						if tc.ID > 0 {
							btn := ui.ButtonBase(c.Key("detail-teacher-"+strconv.FormatInt(tc.ID, 10))).
								Label(tc.Name+" "+locales.ProfileOpenTeacherLink()).
								Tooltip(locales.ProfileOpenTeacherLink()).
								Padding(t.Space(0.5), t.Space(2)).Radius(sunbeam.RadiusMD).
								Cursor(ui.CursorPointer)
							if btn.Pressed() {
								btn.Background(p.sb.FlatFacePressed)
							} else if btn.Hovered() {
								btn.Background(p.hover)
							}
							btn.Children(func() {
								ui.Text(c, tc.Name).FontSize(bodySize(t)).FontWeight(500).TextColor(p.info).SingleLine()
							})
							if btn.Clicked() {
								openTeacherID = tc.ID
							}
						} else {
							ui.Text(c, tc.Name).FontSize(bodySize(t))
						}
					}
				})
			}
			sectionHeading(c, p, locales.AssessmentDetailStudents(), len(detail.Students))
			rule(c)
			ui.Column(c).FillWidth().Gap(t.Space(1)).Padding(0, 0, t.Space(4), 0).Children(func() {
				for _, student := range detail.Students {
					student := student
					ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(2)).Padding(t.Space(1), 0).Children(func() {
						ui.Text(c, dashOr(student.StudentNo)).FontSize(captionSize(t)).TextColor(p.muted).
							Width(t.Space(20)).Shrink(0).SingleLine().FontFeatures("tnum")
						if student.StudentID > 0 {
							stuBtn := ui.ButtonBase(c.Key("detail-student-" + strconv.FormatInt(student.StudentID, 10))).
								Label(dashOr(student.Name) + " " + locales.ProfileOpenStudentLink()).
								Tooltip(locales.ProfileOpenStudentLink()).
								Cursor(ui.CursorPointer).Grow(1).Shrink(1).MinWidth(0).Justify(ui.Start)
							stuBtn.Children(func() {
								ui.Text(c, dashOr(student.Name)).FontSize(bodySize(t)).TextColor(p.info).
									SingleLine().MinWidth(0).Shrink(1)
							})
							if stuBtn.Clicked() {
								openStudentID = student.StudentID
							}
						} else {
							ui.Text(c, dashOr(student.Name)).FontSize(bodySize(t)).
								Grow(1).Shrink(1).MinWidth(0).SingleLine().Tooltip(student.Name)
						}
						if student.Track != "" {
							badge(c, p, a.trackName(student.Track, student.Track), toneNeutral)
						}
						switch {
						case student.Score != nil:
							ui.Text(c, formatScore(*student.Score)).FontSize(bodySize(t)).FontWeight(600).
								FontFeatures("tnum").TextColor(p.ink).Width(t.Space(14)).TextAlign(ui.End).Shrink(0)
							if student.Cutoff > 0 {
								if student.Passed {
									badge(c, p, locales.DrilldownPassed(), toneSuccess)
								} else {
									badge(c, p, locales.DrilldownNotPassed(), toneNeutral)
								}
							}
						case student.Flag != "":
							badge(c, p, a.examFlagName(student.Flag), toneWarning)
						default:
							ui.Text(c, locales.DrilldownMissingScore()).FontSize(captionSize(t)).
								TextColor(p.muted).Shrink(0)
						}
					})
				}
			})
		})
	}, func() {
		if plainButton(c, locales.AssessmentDetailClose()).Clicked() {
			a.resultDetailOpen = false
		}
	})
	if openTeacherID > 0 {
		a.resultDetailOpen = false
		a.openTeacherProfile(openTeacherID)
		return
	}
	if openStudentID > 0 {
		a.resultDetailOpen = false
		a.openStudentProfile(openStudentID)
		return
	}
	if wasOpen && !a.resultDetailOpen {
		a.closeResultDetail()
	}
}

// detailIndicator 渲染一个指标的公式、操作数、未封顶值与得分。
func (a *app) detailIndicator(c *ui.Context, p uiPalette, name, formulaText string,
	operands []detailOperand, raw, score string) {
	t := p.theme
	ui.Column(c).FillWidth().Padding(t.Space(2), 0).Gap(t.Space(1.5)).Children(func() {
		ui.Row(c).FillWidth().Wrap().AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
			ui.Text(c, name).FontSize(bodySize(t)).FontWeight(600).
				Grow(1).Shrink(1).MinWidth(0).SingleLine().Tooltip(name)
			ui.Text(c, locales.AssessmentDetailUncapped()).FontSize(captionSize(t)).TextColor(p.muted).Shrink(0)
			ui.Text(c, raw).FontSize(bodySize(t)).FontFeatures("tnum").Shrink(0)
			ui.Text(c, locales.AssessmentDetailScore()).FontSize(captionSize(t)).TextColor(p.muted).Shrink(0)
			ui.Text(c, score).FontSize(bodySize(t)).FontWeight(600).FontFeatures("tnum").Shrink(0)
		})
		if formulaText != "" {
			ui.Text(c, formulaText).FontSize(captionSize(t)).TextColor(p.muted).Pretty().Selectable()
		}
		for _, operand := range operands {
			operand := operand
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
				ui.Text(c, operand.Label).FontSize(captionSize(t)).TextColor(p.muted).
					Grow(1).Shrink(1).MinWidth(0).SingleLine().Tooltip(operand.Label)
				ui.Text(c, operand.Value).FontSize(captionSize(t)).FontFeatures("tnum").Shrink(0)
			})
		}
		rule(c)
	})
}

// detailGroupMembers 返回合并组名称与组内教学班名称。
func (a *app) detailGroupMembers(detail resultDetail) string {
	if detail.Group.ID == 0 {
		return detail.Row.StatGroupName
	}
	names := make([]string, 0, len(detail.Group.Members))
	for _, member := range detail.Group.Members {
		names = append(names, member.Name)
	}
	if len(names) == 0 {
		return detail.Group.Name
	}
	return fmt.Sprintf(locales.LabelQualifier(), detail.Group.Name, strings.Join(names, locales.ListSeparator()))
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
	a.reloadWorkspaceSummary(ctx)
}

func (a *app) resultsPage(c *ui.Context, p uiPalette) {
	a.consumeExportToast(c)
	t := p.theme
	ui.Column(c).Fill().Gap(t.Space(4)).Children(func() {
		pageHeading(c, p, locales.NavResults(), locales.ResultsSubtitle(), func() {
			export := labelledButton(c, locales.AssessmentExport(), iconExport, false)
			export.Disabled(a.assessmentBusy || !a.officialExportReady())
			if export.Clicked() {
				a.chooseAssessmentExport()
			}
		})
		if a.assessmentError != "" {
			notice(c, p, noticeDanger, a.assessmentError)
			if st := a.boundaryState(); len(st.staleIssues) > 0 {
				if overview := a.selectedAssessmentOverview(); overview != nil && !overview.Archived {
					ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
						if labelledButton(c, locales.BoundaryReviewButton(), iconSliders, false).Clicked() {
							a.openBoundaryModal()
						}
					})
				}
			}
		}
		if a.assessmentOfficialStale {
			notice(c, p, noticeWarning, a.staleNoticeText())
		}
		if a.assessmentMessage != "" {
			notice(c, p, noticeSuccess, a.assessmentMessage)
		}
		if len(a.assessments) == 0 {
			emptyState(c, p, iconResults, locales.ResultsEmpty(), locales.ResultsEmptyHint(), func() {
				if labelledButton(c, locales.AssessmentNewExam(), iconPlus, true).Clicked() {
					a.page = pageExams
					a.openNewExam()
				}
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
		selectField(c, "workbench-results", &next, labels, locales.AssessmentResultsSelect()).Width(t.Space(72))
		if next != chosen {
			for _, item := range a.assessments {
				if a.assessmentOverviewLabel(item) == next {
					a.selectAssessment(item.AssessmentID)
					break
				}
			}
		}
		if len(a.assessmentRows) == 0 {
			emptyState(c, p, iconResults, locales.AssessmentNoResults(), locales.AssessmentNoResultsHint(), func() {
				if labelledButton(c, locales.AssessmentOpenAssessment(), iconBatches, false).Clicked() {
					a.page = pageAssessments
				}
			})
			return
		}
		a.assessmentResults(c, p)
	})
	a.boundaryModal(c, p)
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
	groups, err := a.store.ListExamStatGroups(ctx, a.selectedAssessmentID)
	if err != nil {
		st.errorText = localizeErrorMessage(err.Error())
		st.open = true
		return
	}
	overrides, err := a.store.ListAssessmentBoundaryOverrides(ctx, a.selectedAssessmentID)
	if err != nil {
		st.errorText = localizeErrorMessage(err.Error())
		st.open = true
		return
	}
	st.overrideCount = len(overrides)

	counts := map[string]int{}
	for _, g := range groups {
		counts[g.Subject]++
	}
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
	sort.Strings(subjects)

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

func (a *app) boundaryModal(c *ui.Context, p uiPalette) {
	t := p.theme
	st := a.boundaryState()
	resetSubj := ""
	resetAll := false
	save := false

	if modal(c, &st.open, modalProps{
		Key:        "boundary-overrides",
		Title:      locales.BoundaryModalTitle(),
		OkText:     locales.BoundarySave(),
		CancelText: locales.BoundaryCancel(),
		Width:      modalWidthWide,
	}, func() {
		ui.Column(c).FillWidth().Gap(t.Space(3)).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
				ui.Text(c, locales.BoundaryModalIntro()).FontSize(bodySize(t)).TextColor(p.muted).
					Grow(1).Shrink(1).Pretty()
				hasAny := false
				for _, r := range st.rows {
					if r.HasOverride || r.First != r.DefaultFirst || r.Second != r.DefaultSecond || strings.TrimSpace(r.Reason) != "" {
						hasAny = true
						break
					}
				}
				if len(st.rows) > 0 {
					btn := plainButton(c, locales.BoundaryResetAll())
					btn.Disabled(!hasAny)
					if btn.Clicked() {
						resetAll = true
					}
				}
			})
			if len(st.rows) == 0 {
				emptyState(c, p, iconSliders, locales.BoundaryModalEmpty(), "", nil)
			} else {
				ui.Column(c).FillWidth().Gap(t.Space(3)).Children(func() {
					for i := range st.rows {
						if i > 0 {
							rule(c)
						}
						rowCtx := c.Key("boundary-row-" + st.rows[i].Subject)
						a.boundaryRowCard(rowCtx, p, &st.rows[i], func(subj string) {
							resetSubj = subj
						})
					}
				})
			}
			if st.errorText != "" {
				inlineNotice(c, p, noticeDanger, st.errorText)
			}
		})
	}) {
		save = true
	}

	if resetSubj != "" {
		a.resetBoundarySubject(resetSubj)
	}
	if resetAll {
		a.resetAllBoundaries()
	}
	if save {
		a.saveBoundaryOverrides()
	}
}

func (a *app) boundaryRowCard(c *ui.Context, p uiPalette, row *boundaryModalRow, onReset func(string)) {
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

	ui.Column(c).FillWidth().Padding(t.Space(2), 0).Gap(t.Space(2)).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
			ui.Text(c, subjectLabel(row.Subject)).FontSize(bodySize(t)).FontWeight(600).Shrink(0)
			badge(c, p, fmt.Sprintf(locales.BoundaryGroupCount(), row.GroupCount), toneNeutral)
			badge(c, p, statusText, statusTone)
			ui.Spacer(c)
			if row.Stale && row.GroupCount > 0 {
				if plainButton(c.Key("keep"), locales.BoundaryKeepCurrentCount()).
					Label(subjectLabel(row.Subject) + " " + locales.BoundaryKeepCurrentCount()).Clicked() {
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
				}
			}
			isModified := row.HasOverride || row.First != row.DefaultFirst || row.Second != row.DefaultSecond || strings.TrimSpace(row.Reason) != ""
			resetBtn := plainButton(c.Key("reset"), locales.BoundaryResetSubject()).
				Label(subjectLabel(row.Subject) + " " + locales.BoundaryResetSubject())
			resetBtn.Disabled(!isModified)
			if resetBtn.Clicked() {
				onReset(row.Subject)
			}
		})
		if row.Stale && row.SavedGroupCount > 0 {
			inlineNotice(c, p, noticeWarning, fmt.Sprintf(locales.BoundaryStaleDetail(), row.SavedGroupCount, row.GroupCount))
		}
		if row.GroupCount > 0 {
			ui.Row(c).FillWidth().Wrap().AlignItems(ui.Center).Gap(t.Space(3)).Children(func() {
				ui.Row(c).AlignItems(ui.Center).Gap(t.Space(1.5)).Children(func() {
					ui.Text(c, locales.BoundaryFirstRank()).FontSize(captionSize(t)).TextColor(p.muted)
					intField(c.Key("first"), &row.First, 1, row.GroupCount,
						subjectLabel(row.Subject)+" "+locales.BoundaryFirstRank()).Width(t.Space(28))
				})
				ui.Row(c).AlignItems(ui.Center).Gap(t.Space(1.5)).Children(func() {
					ui.Text(c, locales.BoundarySecondRank()).FontSize(captionSize(t)).TextColor(p.muted)
					intField(c.Key("second"), &row.Second, 1, row.GroupCount,
						subjectLabel(row.Subject)+" "+locales.BoundarySecondRank()).Width(t.Space(28))
				})
				thirdText := locales.BoundaryThirdTierNone()
				if row.Second < row.GroupCount {
					thirdText = fmt.Sprintf(locales.BoundaryThirdTierRange(), row.Second+1, row.GroupCount)
				}
				ui.Text(c, thirdText).FontSize(captionSize(t)).TextColor(p.muted).FontFeatures("tnum")
			})
			textField(c.Key("reason"), &row.Reason, subjectLabel(row.Subject)+" "+locales.BoundaryReason(), locales.BoundaryReasonPlaceholder()).
				FillWidth()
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
