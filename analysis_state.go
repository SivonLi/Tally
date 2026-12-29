package main

import (
	"context"
	"fmt"
	"path/filepath"
	"runtime"
	"sync"
	"weak"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/i18n"

	"tally/internal/exporter"
	"tally/internal/store"
	"tally/locales"
)

type analysisRuntimeState struct {
	cohortID                int64
	allStudents             []store.DataStudent
	comparisonAllCohorts    bool
	comparisonScopeExplicit bool
}

var (
	analysisStatesMu sync.Mutex
	analysisStates   = map[weak.Pointer[app]]*analysisRuntimeState{}
)

func (a *app) analysisState() *analysisRuntimeState {
	wp := weak.Make(a)
	analysisStatesMu.Lock()
	defer analysisStatesMu.Unlock()
	st, ok := analysisStates[wp]
	if !ok {
		st = &analysisRuntimeState{}
		analysisStates[wp] = st
		runtime.AddCleanup(a, func(key weak.Pointer[app]) {
			analysisStatesMu.Lock()
			delete(analysisStates, key)
			analysisStatesMu.Unlock()
		}, wp)
	}
	return st
}

func (a *app) loadAnalysisStudents(ctx context.Context, cohortID int64) {
	st := a.analysisState()
	if a.store == nil || cohortID <= 0 {
		st.cohortID = 0
		st.allStudents = nil
		return
	}
	const pageSize = 500
	var all []store.DataStudent
	for page := 0; ; page++ {
		batch, total, err := a.store.ListStudents(ctx, store.StudentFilter{
			CohortID: cohortID,
			Page:     page,
			PageSize: pageSize,
		})
		if err != nil {
			a.analysisError = err.Error()
			return
		}
		all = append(all, batch...)
		if len(batch) == 0 || len(all) >= total {
			break
		}
	}
	st.cohortID = cohortID
	st.allStudents = all
}

func (a *app) ensureAnalysisCohort(ctx context.Context) *store.Cohort {
	if cohort := a.selectedCohort(); cohort != nil {
		return cohort
	}
	if len(a.cohorts) == 0 {
		return nil
	}
	targetID := a.cohorts[0].ID
	for _, co := range a.cohorts {
		if co.CurrentPhase != store.PhaseGraduated {
			targetID = co.ID
			break
		}
	}
	a.switchWorkspaceCohort(targetID)
	return a.selectedCohort()
}

func (a *app) reloadAnalysis(ctx context.Context) {
	if a.store == nil {
		return
	}
	a.analysisError = ""

	cohort := a.ensureAnalysisCohort(ctx)
	if cohort == nil {
		return
	}
	a.loadAnalysisStudents(ctx, cohort.ID)
	a.ensureAnalysisDefaults()

	switch a.analysisTabIndex {
	case 0:
		a.queryTeacherTrend(ctx)
	case 1:
		a.queryClassTrend(ctx)
	case 2:
		a.querySubjectComparison(ctx)
	case 3:
		a.queryStudentTracking(ctx)
	case 4:
		a.queryAssessmentComparison(ctx)
	}
	a.bump()
}

func (a *app) analysisCohortAssessments() []store.AssessmentOverview {
	cohort := a.selectedCohort()
	if cohort == nil {
		return nil
	}
	out := make([]store.AssessmentOverview, 0, len(a.assessments))
	for _, item := range a.assessments {
		if item.CohortID == cohort.ID {
			out = append(out, item)
		}
	}
	return out
}

func (a *app) analysisComparisonAssessments() []store.AssessmentOverview {
	if a.analysisState().comparisonAllCohorts {
		return a.assessments
	}
	return a.analysisCohortAssessments()
}

func (a *app) ensureAnalysisDefaults() {
	if a.analysisTeacherName == "" {
		if teacherNames := a.uniqueTeacherNames(); len(teacherNames) > 0 {
			a.analysisTeacherName = teacherNames[0]
		}
	}
	if len(a.classes) > 0 {
		foundClass := false
		for _, cls := range a.classes {
			if cls.ID == a.analysisClassID {
				foundClass = true
				break
			}
		}
		if !foundClass {
			a.analysisClassID = a.classes[0].ID
		}
	}
	students := a.analysisState().allStudents
	if len(students) == 0 {
		students = a.students
	}
	if len(students) > 0 {
		foundStudent := false
		for _, s := range students {
			if s.ID == a.analysisStudentID {
				foundStudent = true
				break
			}
		}
		if !foundStudent {
			a.analysisStudentID = students[0].ID
		}
	}
	// 学科对比按当前选中年级同步默认考核，避免下拉框显示某年级而内容仍停留在其他年级。
	cohortAssessments := a.analysisCohortAssessments()
	if len(cohortAssessments) == 0 {
		if a.analysisTabIndex == 2 {
			a.selectedAssessmentID = 0
		}
	} else {
		matched := false
		for _, item := range cohortAssessments {
			if item.AssessmentID == a.selectedAssessmentID {
				matched = true
				break
			}
		}
		if !matched {
			pick := cohortAssessments[0].AssessmentID
			for _, item := range cohortAssessments {
				if item.Status == "calculated" {
					pick = item.AssessmentID
					break
				}
			}
			a.selectedAssessmentID = pick
		}
	}
	// 考核对比：当前年级不足 2 场且全校 >= 2 场时，若用户尚未手动限定单年级，自动切为「全部年级」使选择器与勾选项一致。
	st := a.analysisState()
	if a.analysisTabIndex == 4 && !st.comparisonScopeExplicit && !st.comparisonAllCohorts && len(cohortAssessments) < 2 && len(a.assessments) >= 2 {
		st.comparisonAllCohorts = true
	}
}

func (a *app) queryTeacherTrend(ctx context.Context) {
	cohort := a.selectedCohort()
	if cohort == nil || a.analysisTeacherName == "" {
		a.analysisTeacherResult = store.TeacherTrendResult{TeacherName: a.analysisTeacherName}
		return
	}
	res, err := a.store.QueryTeacherTrends(ctx, cohort.ID, a.analysisTeacherName, nil)
	if err != nil {
		a.analysisTeacherResult = store.TeacherTrendResult{}
		a.analysisError = err.Error()
		return
	}
	a.analysisTeacherResult = res
}

func (a *app) queryClassTrend(ctx context.Context) {
	cohort := a.selectedCohort()
	if cohort == nil || a.analysisClassID <= 0 {
		a.analysisClassResult = store.ClassTrendResult{ClassID: a.analysisClassID}
		return
	}
	res, err := a.store.QueryClassTrends(ctx, cohort.ID, a.analysisClassID, "", nil)
	if err != nil {
		a.analysisClassResult = store.ClassTrendResult{}
		a.analysisError = err.Error()
		return
	}
	a.analysisClassResult = res
}

func (a *app) querySubjectComparison(ctx context.Context) {
	if a.selectedAssessmentID <= 0 {
		a.analysisSubjectResult = store.SubjectComparisonResult{Subject: a.analysisSubject}
		return
	}
	res, err := a.store.QuerySubjectComparison(ctx, a.selectedAssessmentID, a.analysisSubject)
	if err != nil {
		a.analysisSubjectResult = store.SubjectComparisonResult{}
		a.analysisError = err.Error()
		return
	}
	a.analysisSubjectResult = res
}

func (a *app) queryStudentTracking(ctx context.Context) {
	cohort := a.selectedCohort()
	if cohort == nil || a.analysisStudentID <= 0 {
		a.analysisStudentResult = store.StudentTrackResult{StudentID: a.analysisStudentID}
		return
	}
	res, err := a.store.QueryStudentTracking(ctx, cohort.ID, a.analysisStudentID, "")
	if err != nil {
		a.analysisStudentResult = store.StudentTrackResult{}
		a.analysisError = err.Error()
		return
	}
	a.analysisStudentResult = res
}

func (a *app) queryAssessmentComparison(ctx context.Context) {
	pool := a.analysisComparisonAssessments()
	allowed := make(map[int64]bool, len(pool))
	for _, item := range pool {
		allowed[item.AssessmentID] = true
	}
	ids := make([]int64, 0, len(a.analysisComparisonAssessmentIDs))
	for id, checked := range a.analysisComparisonAssessmentIDs {
		if checked && allowed[id] {
			ids = append(ids, id)
		} else if checked && !allowed[id] {
			delete(a.analysisComparisonAssessmentIDs, id)
		}
	}
	if len(ids) == 0 {
		// 默认在当前范围内挑选最近 2 个已核算考核（不足则补其余考核）
		if a.analysisComparisonAssessmentIDs == nil {
			a.analysisComparisonAssessmentIDs = map[int64]bool{}
		}
		for _, item := range pool {
			if item.Status != "calculated" {
				continue
			}
			ids = append(ids, item.AssessmentID)
			a.analysisComparisonAssessmentIDs[item.AssessmentID] = true
			if len(ids) >= 2 {
				break
			}
		}
		for _, item := range pool {
			if len(ids) >= 2 {
				break
			}
			if a.analysisComparisonAssessmentIDs[item.AssessmentID] {
				continue
			}
			ids = append(ids, item.AssessmentID)
			a.analysisComparisonAssessmentIDs[item.AssessmentID] = true
		}
	}
	if len(ids) == 0 {
		a.analysisComparisonResult = store.AssessmentComparisonResult{}
		return
	}
	res, err := a.store.QueryAssessmentComparison(ctx, ids)
	if err != nil {
		a.analysisComparisonResult = store.AssessmentComparisonResult{}
		a.analysisError = err.Error()
		return
	}
	a.analysisComparisonResult = res
}

func (a *app) chooseAnalysisExport() {
	cohort := a.selectedCohort()
	cohortName := ""
	if cohort != nil {
		cohortName = a.cohortName(cohort.EnrollmentYear)
		if i18n.Locale() == "en" {
			cohortName += " "
		}
	}
	defaultName := locales.AnalysisReportDefaultFileName()
	switch a.analysisTabIndex {
	case 0:
		defaultName = fmt.Sprintf(locales.AnalysisExportTeacherTrend(), cohortName, a.analysisTeacherName)
	case 1:
		clsName := a.analysisClassResult.ClassName
		if clsName == "" {
			clsName = locales.ColumnClass()
		}
		defaultName = fmt.Sprintf(locales.AnalysisExportClassTrend(), cohortName, clsName)
	case 2:
		subjName := a.subjectName(a.analysisSubject, a.analysisSubject)
		if subjName == "" {
			subjName = locales.ColumnSubject()
		}
		defaultName = fmt.Sprintf(locales.AnalysisExportSubjectComparison(), cohortName, subjName)
	case 3:
		stuName := a.analysisStudentResult.StudentName
		if stuName == "" {
			stuName = locales.NavStudents()
		}
		defaultName = fmt.Sprintf(locales.AnalysisExportStudentTracking(), cohortName, stuName)
	case 4:
		defaultName = fmt.Sprintf(locales.AnalysisExportAssessmentComparison(), cohortName)
	}

	defaultName = sanitizeExportFilename(defaultName, locales.AnalysisReportDefaultFileName())
	go func() {
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Title:       locales.AnalysisExport(),
			DefaultPath: defaultSaveDialogPath(defaultName),
			Filters:     []mygo.FileFilter{{Name: "Excel", Extensions: []string{"xlsx"}}},
		})
		if err != nil || path == "" {
			return
		}
		if a.win == nil {
			a.performAnalysisExport(path)
			return
		}
		a.win.Update(func() {
			a.performAnalysisExport(path)
			a.bump()
		})
	}()
}

func (a *app) performAnalysisExport(path string) {
	var err error
	switch a.analysisTabIndex {
	case 0:
		err = exporter.ExportTeacherTrend(path, a.analysisTeacherResult)
	case 1:
		err = exporter.ExportClassTrend(path, a.analysisClassResult)
	case 2:
		err = exporter.ExportSubjectComparison(path, a.analysisSubjectResult)
	case 3:
		err = exporter.ExportStudentTracking(path, a.analysisStudentResult)
	case 4:
		err = exporter.ExportAssessmentComparison(path, a.analysisComparisonResult)
	}
	if err != nil {
		a.analysisError = localizeErrorMessage(err.Error())
		a.notifyMainError(a.analysisError)
		return
	}
	a.analysisMessage = fmt.Sprintf(locales.AnalysisExportSuccess(), filepath.Base(path))
	a.notifyMain(a.analysisMessage)
}
