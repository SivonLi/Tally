package main

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"tally/internal/school"
	"tally/internal/store"
	"tally/locales"
)

func (a *app) nowValue() time.Time {
	if a.now != nil {
		return a.now()
	}
	return time.Now()
}

func (a *app) reloadCohorts(ctx context.Context) {
	if a.store == nil {
		return
	}
	a.invalidateProfileCaches()
	cohorts, err := a.store.ListCohorts(ctx)
	if err != nil {
		a.loadError = err.Error()
		return
	}
	a.cohorts = cohorts
	if a.selectedCohort() == nil {
		a.selectedCohortID = ""
		a.selectedStageID = 0
		a.cohortDetailOpen = false
	}
	if a.selectedCohort() != nil {
		a.reloadSelectedCohort(ctx)
	}
	a.reloadSchoolOverview(ctx)
	a.reloadTeacherDirectory(ctx)
}

// reloadSchoolOverview 刷新全校在读年级态势、全校教师占用与近期考试。
func (a *app) reloadSchoolOverview(ctx context.Context) {
	if a.store == nil {
		return
	}
	ov, err := a.store.GetSchoolOverview(ctx)
	if err == nil {
		a.schoolOverview = ov
		a.schoolOverviewLoaded = true
	}
	if occ, err := a.store.ListTeachersWithOccupancy(ctx, "", "", ""); err == nil {
		a.teacherOccupancy = occ
	}
}

// reloadTeacherDirectory 刷新全校教师目录缓存。
func (a *app) reloadTeacherDirectory(ctx context.Context) {
	if a.store == nil {
		return
	}
	occ, err := a.store.ListTeachersWithOccupancy(ctx, "", "", "")
	if err == nil {
		a.teacherOccupancy = occ
	}
	if a.selectedTeacherID > 0 && a.teacherProfileOpen {
		if prof, err := a.store.GetTeacherProfile(ctx, a.selectedTeacherID); err == nil {
			a.teacherProfile = prof
		}
	}
}

// openCohortDetail 进入指定年级的 5 页签档案详情视图。
func (a *app) openCohortDetail(cohortID int64) {
	idStr := strconv.FormatInt(cohortID, 10)
	changed := a.selectedCohortID != idStr
	a.selectedCohortID = idStr
	if changed {
		a.selectedStageID = 0
		a.selectedRosterKey = ""
		a.selectedRosterKeyExplicit = false
		a.stageBackfillUnlocked = false
		a.dataMessage = ""
		a.dataError = ""
		a.dataClassFilter = 0
		a.baselineClassFilter = 0
		a.selectedStudentID = 0
		a.studentDetailOpen = false
		a.studentProfileOpen = false
		a.studentProfileStack = nil
		a.studentPage = 0
		a.cohortBaselineAlertsOpen = false
		a.cohortBaselineScope = 0
		a.resetScrollState("cohort-tab-overview", "cohort-tab-classes", "cohort-tab-assignments", "cohort-tab-baselines-walking", "cohort-tab-exams", "drawer-cohort-class-detail", "cohort-baseline-alerts")
	}
	a.cohortDetailOpen = true
	ctx := context.Background()
	a.reloadSelectedCohort(ctx)
	a.bump()
}

func (a *app) reloadSelectedCohort(ctx context.Context) {
	a.cohortStages = nil
	a.stageCounts = store.StageCounts{}
	a.stageClasses = nil
	a.prevPhaseClasses = nil
	a.cohortAssignments = nil
	a.cohortExams = nil
	a.cohortAssessments = nil
	a.cohortBaselineSummary = store.CohortBaselineSummary{}
	a.cohortBaselineSummaryLoaded = false
	a.workspaceSummary = store.WorkspaceSummary{}
	a.workspaceSummaryLoaded = false
	cohort := a.selectedCohort()
	if cohort == nil || a.store == nil {
		a.reloadDataPages(ctx)
		return
	}
	stages, err := a.store.ListCohortStages(ctx, cohort.ID)
	if err != nil {
		a.loadError = err.Error()
		return
	}
	a.cohortStages = stages
	if a.selectedStage() == nil {
		targetPhase := cohort.CurrentPhase
		if targetPhase == store.PhaseGraduated {
			targetPhase = store.PhaseG3
		}
		targetStageID := store.EncodeStageID(cohort.ID, targetPhase)
		for _, st := range stages {
			if st.ID == targetStageID {
				a.selectedStageID = st.ID
				break
			}
		}
		if a.selectedStage() == nil && len(stages) > 0 {
			a.selectedStageID = stages[len(stages)-1].ID
		}
	}
	stage := a.selectedStage()
	if stage == nil {
		a.stageRosterPeriods = nil
		a.selectedRosterKey = ""
		a.selectedRosterKeyExplicit = false
		a.reloadExams(ctx)
		a.reloadAssessments(ctx)
		return
	}
	periods, _ := a.store.ListCohortRosterPeriods(ctx, cohort.ID, stage.GradeLevel)
	a.stageRosterPeriods = periods
	if len(periods) == 0 {
		a.selectedRosterKey = store.RosterKeyDefault
		a.selectedRosterKeyExplicit = false
	} else {
		foundPeriod := false
		if a.selectedRosterKeyExplicit {
			for _, per := range periods {
				if per.RosterKey == a.selectedRosterKey {
					foundPeriod = true
					break
				}
			}
		}
		if !foundPeriod {
			activeKey, _ := a.store.ActiveRosterKey(ctx, cohort.ID, stage.GradeLevel)
			a.selectedRosterKey = activeKey
			a.selectedRosterKeyExplicit = false
		}
	}
	counts, err := a.store.StageCountsForPeriod(ctx, cohort.ID, stage.AcademicYearStart, stage.GradeLevel, a.selectedRosterKey)
	if err != nil {
		a.loadError = err.Error()
		return
	}
	a.stageCounts = counts
	classes, err := a.store.StageClassNames(ctx, cohort.ID, stage.AcademicYearStart, stage.GradeLevel)
	if err != nil {
		a.loadError = err.Error()
		return
	}
	a.stageClasses = classes
	if prevPhase := prevStagePhase(stage); prevPhase != "" {
		prevClasses, pErr := a.store.ListClasses(ctx, cohort.ID, store.EncodeStageID(cohort.ID, prevPhase))
		if pErr != nil {
			a.loadError = pErr.Error()
			return
		}
		lookup := make(map[int64]string, len(prevClasses))
		for _, pc := range prevClasses {
			lookup[pc.ID] = pc.Name
		}
		a.prevPhaseClasses = lookup
	}
	a.reloadDataPages(ctx)
	if sum, bErr := a.store.ComputeCohortBaselinesForPeriod(ctx, cohort.ID, stage.GradeLevel, a.selectedRosterKey); bErr == nil {
		a.cohortBaselineSummary = sum
		a.cohortBaselineSummaryLoaded = true
	}
	if assigns, aErr := a.store.ListCohortAssignmentsForPeriod(ctx, cohort.ID, stage.GradeLevel, a.selectedRosterKey, a.cohortAssignTermFilter); aErr == nil {
		a.cohortAssignments = assigns
	}
	if cExams, eErr := a.store.ListExamsByCohort(ctx, cohort.ID); eErr == nil {
		a.cohortExams = cExams
	}
	if cAssess, ovErr := a.store.ListAssessmentOverviewByCohort(ctx, cohort.ID); ovErr == nil {
		a.cohortAssessments = cAssess
	}
	a.reloadExams(ctx)
	a.reloadAssessments(ctx)
	a.reloadWorkspaceSummary(ctx)
}

// reloadWorkspaceSummary 刷新当前工作区的实时总览台账摘要（供总览页与侧栏异常角标复用）。
func (a *app) reloadWorkspaceSummary(ctx context.Context) {
	cohort := a.selectedCohort()
	stage := a.selectedStage()
	if a.store == nil || cohort == nil || stage == nil {
		a.workspaceSummary = store.WorkspaceSummary{}
		a.workspaceSummaryLoaded = false
		return
	}
	summary, err := a.store.WorkspaceSummary(ctx, cohort.ID, stage.ID)
	if err != nil {
		return
	}
	a.workspaceSummary = summary
	a.workspaceSummaryLoaded = true
}

func (a *app) selectedCohort() *store.Cohort {
	if a.selectedCohortID == "" {
		return nil
	}
	id, err := strconv.ParseInt(a.selectedCohortID, 10, 64)
	if err != nil {
		return nil
	}
	for index := range a.cohorts {
		if a.cohorts[index].ID == id {
			return &a.cohorts[index]
		}
	}
	return nil
}

func (a *app) selectedStage() *store.CohortStage {
	if a.selectedStageID == 0 {
		return nil
	}
	for index := range a.cohortStages {
		if a.cohortStages[index].ID == a.selectedStageID {
			return &a.cohortStages[index]
		}
	}
	return nil
}

func (a *app) stageEditable() bool {
	cohort := a.selectedCohort()
	stage := a.selectedStage()
	if cohort == nil || cohort.CurrentPhase == store.PhaseGraduated || stage == nil {
		return false
	}
	return stage.GradeLevel == cohort.CurrentPhase || a.stageBackfillUnlocked
}

func (a *app) isHistoricalBackfillStage() bool {
	cohort := a.selectedCohort()
	stage := a.selectedStage()
	return cohort != nil && cohort.CurrentPhase != store.PhaseGraduated &&
		stage != nil && stage.GradeLevel != cohort.CurrentPhase && a.stageBackfillUnlocked
}

func (a *app) rosterPeriodLabel(period store.RosterPeriod) string {
	if period.Label != "" {
		return period.Label
	}
	if period.RosterKey == store.RosterKeyPostSplit {
		return locales.CohortPeriodPostSplitDefault()
	}
	return locales.CohortPeriodUnsplitDefault()
}

func (a *app) openSplitPhaseModal() {
	a.splitPhaseOpen = true
	a.splitPhaseLabel = locales.CohortSplitPhaseDefaultLabel()
	a.splitPhaseError = ""
	a.bump()
}

func (a *app) confirmSplitPhase() {
	cohort := a.selectedCohort()
	if cohort == nil || a.store == nil {
		return
	}
	ctx := context.Background()
	res, err := a.store.SplitCohortPhase(ctx, cohort.ID, store.SplitPhaseInput{
		Label: a.splitPhaseLabel,
	})
	if err != nil {
		a.splitPhaseError = err.Error()
		return
	}
	a.splitPhaseOpen = false
	a.splitPhaseError = ""
	a.selectedRosterKey = res.ToRosterKey
	a.selectedRosterKeyExplicit = true
	a.reloadSelectedCohort(ctx)
	a.notifyMain(fmt.Sprintf(locales.CohortSplitPhaseDone(), formatInt(res.ArchivedClasses)))
}

func (a *app) copyCohortTermAssignments(fromTerm, toTerm string) {
	cohort := a.selectedCohort()
	stage := a.selectedStage()
	if cohort == nil || stage == nil || a.store == nil {
		return
	}
	ctx := context.Background()
	copied, err := a.store.CopyTermAssignments(ctx, cohort.ID, stage.GradeLevel, a.selectedRosterKey, fromTerm, toTerm)
	if err != nil {
		a.dataError = err.Error()
		return
	}
	a.dataError = ""
	a.reloadSelectedCohort(ctx)
	if copied == 0 {
		a.notifyMain(locales.CohortCopyTermEmpty())
	} else {
		a.notifyMain(fmt.Sprintf(locales.CohortCopyTermDone(), formatInt(copied)))
	}
}

func (a *app) saveClassSubjectVariant(cls store.SchoolClass, subject, variant string) {
	if a.store == nil || cls.ID == 0 || subject == "" {
		return
	}
	next := make(map[string]string, len(cls.SubjectVariants)+1)
	for k, v := range cls.SubjectVariants {
		next[k] = v
	}
	if variant == "" {
		delete(next, subject)
	} else {
		next[subject] = variant
	}
	ctx := context.Background()
	if err := a.store.SetClassSubjectVariants(ctx, cls.ID, next); err != nil {
		a.dataError = err.Error()
		return
	}
	a.dataError = ""
	a.reloadSelectedCohort(ctx)
	a.notifyMain(fmt.Sprintf(locales.CohortClassVariantSaved(), cls.Name))
}

// displayStage 返回顶栏和总览使用的阶段。没有手工选择历史阶段时按当前学年推导。
func (a *app) displayStage() store.CohortStage {
	if stage := a.selectedStage(); stage != nil {
		return *stage
	}
	cohort := a.selectedCohort()
	if cohort == nil {
		return store.CohortStage{}
	}
	index := school.StageIndex(cohort.EnrollmentYear, a.academicYearStart)
	return store.CohortStage{
		CohortID:          cohort.ID,
		AcademicYearStart: a.academicYearStart,
		GradeLevel:        school.StageKey(index),
	}
}

func (a *app) stageOptions() (labels []string, ids []int64) {
	for _, stage := range a.cohortStages {
		labels = append(labels, fmt.Sprintf(locales.StageOption(), a.stageName(stage.GradeLevel),
			school.AcademicYearLabel(stage.AcademicYearStart)))
		ids = append(ids, stage.ID)
	}
	return labels, ids
}

func (a *app) selectCohort(label string) {
	for _, cohort := range a.cohorts {
		if a.cohortName(cohort.EnrollmentYear) != label {
			continue
		}
		a.switchWorkspaceCohort(cohort.ID)
		return
	}
}

// switchWorkspaceCohort 切换全局当前工作区（级），重置跨级筛选与选中状态，并刷新全部关联模块。
func (a *app) switchWorkspaceCohort(cohortID int64) {
	idStr := strconv.FormatInt(cohortID, 10)
	if a.selectedCohortID == idStr && a.selectedStageID != 0 {
		return
	}
	a.selectedCohortID = idStr
	a.selectedStageID = 0
	a.selectedRosterKey = ""
	a.selectedRosterKeyExplicit = false
	a.stageBackfillUnlocked = false
	a.dataMessage = ""
	a.dataError = ""
	a.dataClassFilter = 0
	a.baselineClassFilter = 0
	a.selectedStudentID = 0
	a.studentDetailOpen = false
	a.studentPage = 0
	a.selectedExamID = 0
	a.examCohortID = 0
	a.exam = store.Exam{}
	a.examAssessment = store.Assessment{}
	a.clearExamLoadedData()
	a.selectedAssessmentID = 0
	a.assessmentRunChosen = false
	a.assessmentRunID = 0
	a.resultDetailOpen = false
	a.analysisTeacherName = ""
	a.analysisClassID = 0
	a.analysisStudentID = 0
	a.importRunID = 0
	a.importDetail = nil
	ctx := context.Background()
	a.reloadSelectedCohort(ctx)
	if a.normalizedPage() == pageAnalysis {
		a.reloadAnalysis(ctx)
	}
	a.bump()
}

func (a *app) selectStage(label string) {
	labels, ids := a.stageOptions()
	for index, option := range labels {
		if option != label {
			continue
		}
		a.selectedStageID = ids[index]
		a.selectedRosterKey = ""
		a.selectedRosterKeyExplicit = false
		a.stageBackfillUnlocked = false
		a.reloadSelectedCohort(context.Background())
		a.bump()
		return
	}
}

func (a *app) setAcademicYear(start int) {
	if a.store == nil {
		return
	}
	if err := a.store.SetAcademicYear(context.Background(), start); err != nil {
		a.settingsError = err.Error()
		return
	}
	a.settingsError = ""
	a.academicYearStart = start
	a.selectedStageID = 0
	a.reloadCohorts(context.Background())
	a.notifySettings(locales.SettingsAcademicYearSaved())
	a.bump()
}

func (a *app) openNewCohort() {
	a.newCohortOpen = true
	a.newCohortYear = float64(a.academicYearStart)
	a.newCohortError = ""
	a.bump()
}

func (a *app) createCohort() {
	year := int(a.newCohortYear)
	cohort, err := a.store.CreateCohortWithOptions(context.Background(), year, a.academicYearStart,
		store.CreateCohortOptions{KeepG3: a.newCohortKeepG3})
	if err != nil {
		switch {
		case errors.Is(err, store.ErrCohortExists):
			a.newCohortError = fmt.Sprintf(locales.CohortExists(), year)
		case errors.Is(err, school.ErrEnrollmentYear):
			a.newCohortError = fmt.Sprintf(locales.CohortYearRange(), school.MinAcademicYear, a.academicYearStart)
		default:
			a.newCohortError = err.Error()
		}
		a.bump()
		return
	}
	a.newCohortOpen = false
	a.newCohortError = ""
	a.newCohortKeepG3 = false
	a.selectedCohortID = strconv.FormatInt(cohort.ID, 10)
	a.selectedStageID = 0
	a.reloadCohorts(context.Background())
	a.notifyMain(fmt.Sprintf(locales.CohortCreatedToast(), a.cohortName(cohort.EnrollmentYear)))
	a.bump()
}

func (a *app) cohortName(enrollmentYear int) string {
	return fmt.Sprintf(locales.CohortName(), enrollmentYear)
}

func (a *app) classOfName(graduationYear int) string {
	return fmt.Sprintf(locales.ClassOfName(), graduationYear)
}

func (a *app) academicYearLabel(start int) string {
	return fmt.Sprintf(locales.AcademicYearValue(), start, start+1)
}

func (a *app) stageName(gradeLevel string) string {
	index, err := school.StageIndexForKey(gradeLevel)
	if err != nil {
		return gradeLevel
	}
	return a.stageIndexName(index)
}

func (a *app) stageIndexName(index int) string {
	switch index {
	case school.StageFirst:
		return locales.StageG1()
	case school.StageSecond:
		return locales.StageG2()
	case school.StageThird:
		return locales.StageG3()
	case school.StageGraduated:
		return locales.StageGraduated()
	default:
		return locales.StageUpcoming()
	}
}

func (a *app) readiness() (ready, total int) {
	items := []bool{
		a.stageCounts.Classes > 0,
		a.stageCounts.Students > 0,
		a.stageCounts.Assignments > 0,
		a.stageCounts.Baselines > 0,
	}
	for _, item := range items {
		if item {
			ready++
		}
	}
	return ready, len(items)
}
