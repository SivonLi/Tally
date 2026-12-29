package main

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/xuri/excelize/v2"

	"tally/internal/school"
	"tally/internal/store"
	"tally/locales"
)

func (a *app) reloadExams(ctx context.Context) {
	if a.store == nil {
		return
	}
	exams, err := a.store.ListExams(ctx)
	if err != nil {
		a.examError = err.Error()
		return
	}
	a.exams = exams
	if a.selectedExamID != 0 {
		found := false
		for _, exam := range exams {
			if exam.ID == a.selectedExamID {
				found = true
				break
			}
		}
		if !found {
			a.selectedExamID = 0
			a.examCohortID = 0
			a.clearExamLoadedData()
			return
		}
		a.reloadExamData(ctx)
	}
}

func (a *app) selectedExam() *store.Exam {
	if a.selectedExamID == 0 {
		return nil
	}
	return &a.exam
}

const (
	examTabOps          = 0 // 数据与核算（操作中心：导入/质量修正/方案/边界/计算/版本）
	examTabScores       = 1 // 成绩单（一人一行宽表）
	examTabDistribution = 2 // 分数分布（各科分数段直方图与班级均分对比）
	examTabCutoffs      = 3 // 分数线（高密度矩阵 + 手动录入弹窗）
	examTabTargets      = 4 // 班级目标（行政班目标矩阵 + 走班单科目标微调）
	examTabResults      = 5 // 考核结果（纯只读结果展示）
)

func (a *app) setExamSelectionState(id, cohortID int64) {
	if a.selectedExamID != id || a.examCohortID != cohortID {
		a.examTargetsScope = 0
		a.resetScrollState("exam-ops", "exam-distribution", "exam-cutoffs", "exam-targets-walking", "exam-prep")
	}
	a.selectedExamID = id
	a.examCohortID = cohortID
	a.examMessage = ""
	a.examError = ""
	a.examScoreQuery = ""
	a.examScoreSubject = ""
	a.examScoreTrack = ""
	a.examScoreStatus = ""
	a.examScoreSortBy = "total"
	a.examScoreSortAsc = false
	a.examScoreClass = 0
	a.examScorePage = 0
	a.examCutoffTrack = ""
}

func (a *app) smartDefaultExamTab() int {
	if a.examAssessment.Archived || a.examAssessment.CurrentRunID != 0 {
		return examTabResults
	}
	return examTabOps
}

func (a *app) selectExam(id int64) {
	a.selectExamForCohortWithTab(id, 0, -1)
}

func (a *app) selectExamForCohortWithTab(id, cohortID int64, tab int) {
	a.setExamSelectionState(id, cohortID)
	a.reloadExamData(context.Background())
	if tab >= examTabOps && tab <= examTabResults {
		a.examTab = tab
	} else {
		a.examTab = a.smartDefaultExamTab()
	}
	if a.examAssessment.Archived {
		a.examTab = examTabResults
	}
	a.bump()
}

// openExamForCohort 预设目标考试与年级后跳转至考试详情页，避免路由切换触发双次全量加载。
func (a *app) openExamForCohort(examID, cohortID int64) {
	a.setExamSelectionState(examID, cohortID)
	a.reloadExamData(context.Background())
	a.examTab = a.smartDefaultExamTab()
	if a.examAssessment.Archived {
		a.examTab = examTabResults
	}
	a.page = pageExams
	a.lastPage = pageExams
	a.bump()
}

func (a *app) clearExamLoadedData() {
	a.examScores = nil
	a.examScoresTotal = 0
	a.examScoreSheet = nil
	a.examScoreSheetTotal = 0
	a.examScoreSummaries = nil
	a.examScoreBands = nil
	a.examClassAverages = nil
	a.examCutoffImpacts = nil
	a.examSubjectCutoffs = nil
	a.examTierCutoffs = nil
	a.examTargets = nil
	a.examTargetDrafts = nil
	a.examWalkingTargets = nil
	a.examWalkingTargetDrafts = nil
	a.examQuality = nil
	a.examPrep = store.ExamPrepStatus{}
}

func (a *app) reloadExamData(ctx context.Context) {
	if a.store == nil || a.selectedExamID == 0 {
		return
	}
	exam, err := a.store.GetExam(ctx, a.selectedExamID)
	if err != nil {
		a.clearExamLoadedData()
		a.examError = err.Error()
		return
	}
	a.exam = exam
	if len(exam.Cohorts) == 0 {
		a.examCohort = store.ExamCohort{}
		a.clearExamLoadedData()
		return
	}
	found := false
	for _, cohort := range exam.Cohorts {
		if cohort.CohortID == a.examCohortID {
			found = true
			break
		}
	}
	if !found {
		a.examCohortID = exam.Cohorts[0].CohortID
	}
	for _, cohort := range exam.Cohorts {
		if cohort.CohortID == a.examCohortID {
			a.examCohort = cohort
			break
		}
	}
	assessment, err := a.store.AssessmentForExamCohort(ctx, a.examCohort.ID)
	if err != nil {
		a.clearExamLoadedData()
		a.examError = err.Error()
		return
	}
	a.examAssessment = assessment
	tiers, err := a.store.AssessmentTierKeys(ctx, assessment.ID)
	if err != nil {
		a.clearExamLoadedData()
		a.examError = err.Error()
		return
	}
	a.examTierKeys = tiers
	a.examClasses, err = a.store.ListClasses(ctx, a.examCohort.CohortID, a.examCohort.StageID)
	if err != nil {
		a.clearExamLoadedData()
		a.examError = err.Error()
		return
	}
	groups, err := a.store.ListTeachingGroups(ctx, a.examCohort.StageID, "")
	if err != nil {
		a.clearExamLoadedData()
		a.examError = err.Error()
		return
	}
	a.examTeachingGroups = groups
	a.examScorePage = 0
	a.examScores, a.examScoresTotal, err = a.store.ListExamScores(ctx, store.ExamScoreFilter{
		ExamID: a.exam.ID, CohortID: a.examCohort.CohortID, Query: a.examScoreQuery,
		Subject: a.examScoreSubject, ClassID: a.examScoreClass,
		Page: 0, PageSize: fullTablePageSize,
	})
	if err != nil {
		a.clearExamLoadedData()
		a.examError = err.Error()
		return
	}
	a.examScoreSheet, a.examScoreSheetTotal, err = a.store.ListExamScoreSheet(ctx, store.ExamScoreSheetFilter{
		ExamID:   a.exam.ID,
		CohortID: a.examCohort.CohortID,
		Query:    a.examScoreQuery,
		Track:    a.examScoreTrack,
		ClassID:  a.examScoreClass,
		Status:   a.examScoreStatus,
		SortBy:   a.examScoreSortBy,
		SortAsc:  a.examScoreSortAsc,
		Page:     0,
		PageSize: fullTablePageSize,
	})
	if err != nil {
		a.clearExamLoadedData()
		a.examError = err.Error()
		return
	}
	a.examScoreSummaries, err = a.store.ExamScoreSummaries(ctx, a.exam.ID, a.examCohort.CohortID)
	if err != nil {
		a.examError = err.Error()
		return
	}
	a.examScoreBands, err = a.store.ExamScoreBands(ctx, a.exam.ID, a.examCohort.CohortID)
	if err != nil {
		a.examError = err.Error()
		return
	}
	a.examClassAverages, err = a.store.ExamClassAverages(ctx, a.exam.ID, a.examCohort.CohortID)
	if err != nil {
		a.examError = err.Error()
		return
	}
	a.examCutoffImpacts, err = a.store.ExamCutoffImpacts(ctx, a.exam.ID, a.examCohort.CohortID)
	if err != nil {
		a.examError = err.Error()
		return
	}
	a.examSubjectCutoffs, err = a.store.ListExamSubjectCutoffs(ctx, a.exam.ID, a.examCohort.CohortID)
	if err != nil {
		a.examError = err.Error()
		return
	}
	a.examTierCutoffs, err = a.store.ListExamTierCutoffs(ctx, a.exam.ID, a.examCohort.CohortID)
	if err != nil {
		a.examError = err.Error()
		return
	}
	a.syncExamCutoffTrack()
	a.examTargets, err = a.store.ListClassTargets(ctx, assessment.ID)
	if err != nil {
		a.examError = err.Error()
		return
	}
	a.examWalkingTargets, err = a.store.ListAssessmentWalkingTargets(ctx, assessment.ID)
	if err != nil {
		a.examError = err.Error()
		return
	}
	a.examWalkingTargetDrafts = map[int64]*float64{}
	for _, wt := range a.examWalkingTargets {
		v := wt.EffectiveTarget
		a.examWalkingTargetDrafts[wt.TeachingGroupID] = &v
	}
	a.examQuality, err = a.store.ExamQualityIssues(ctx, a.exam.ID, a.examCohort.CohortID)
	if err != nil {
		a.examError = err.Error()
		return
	}
	a.examPrep, _, err = a.store.ExamPrep(ctx, a.exam.ID, a.examCohort.CohortID)
	if err != nil {
		a.examError = err.Error()
		return
	}
	if !a.examCutoffShowPassInit {
		a.examCutoffShowPassInit = true
		a.examCutoffShowPass = true
	}
	// 同步当前考试对应的考核上下文与核算版本，支撑统一的「数据与核算」及「考核结果」视图。
	if assessment.ID != 0 {
		if a.selectedAssessmentID != assessment.ID {
			a.selectedAssessmentID = assessment.ID
			a.assessmentRunChosen = false
			a.assessmentRunID = 0
			a.assessmentError = ""
			a.assessmentMessage = ""
		}
		a.loadAssessmentDetail(ctx)
	}
	a.examTargetDrafts = map[string]*float64{}
	existing := map[string]float64{}
	for _, target := range a.examTargets {
		existing[examTargetKey(target.ClassID, target.TierKey)] = target.Target
	}
	for _, class := range a.examClasses {
		for _, tier := range a.examTierKeys {
			value := existing[examTargetKey(class.ID, tier)]
			copied := value
			a.examTargetDrafts[examTargetKey(class.ID, tier)] = &copied
		}
	}
	if a.examDefaultTrack == "" {
		for _, track := range a.tracks {
			if track.Enabled {
				a.examDefaultTrack = track.Key
				break
			}
		}
	}
	a.examError = ""
}

func examTargetKey(classID int64, tier string) string {
	return fmt.Sprintf("%d\x00%s", classID, tier)
}

// examTargetsDirty 判断当前考试的目标草稿相对已保存目标是否有未保存的变动。
func (a *app) examTargetsDirty() bool {
	if a.selectedExamID == 0 || a.exam.ID == 0 || a.examAssessment.Archived || len(a.examTargetDrafts) == 0 {
		return false
	}
	existing := make(map[string]float64, len(a.examTargets))
	for _, target := range a.examTargets {
		existing[examTargetKey(target.ClassID, target.TierKey)] = target.Target
	}
	for key, draft := range a.examTargetDrafts {
		if draft == nil {
			continue
		}
		if *draft != existing[key] {
			return true
		}
	}
	return false
}

// resetExamTargetDrafts 将班级目标草稿重置为已保存的值。
func (a *app) resetExamTargetDrafts() {
	a.examTargetDrafts = map[string]*float64{}
	existing := map[string]float64{}
	for _, target := range a.examTargets {
		existing[examTargetKey(target.ClassID, target.TierKey)] = target.Target
	}
	for _, class := range a.examClasses {
		for _, tier := range a.examTierKeys {
			value := existing[examTargetKey(class.ID, tier)]
			copied := value
			a.examTargetDrafts[examTargetKey(class.ID, tier)] = &copied
		}
	}
}

func (a *app) autoExamName(academicYearStart int, termCode, examType string) string {
	if examType == store.ExamGaokao {
		return fmt.Sprintf(locales.ExamAutoNameGaokao(), academicYearStart, academicYearStart+1)
	}
	return fmt.Sprintf(locales.ExamAutoNamePattern(), academicYearStart, academicYearStart+1, a.examTermName(termCode), a.examTypeName(examType))
}

func (a *app) newExamAutoName() string {
	return a.autoExamName(int(a.newExamYear), examTermCode(a.newExamTerm), examTypeCode(a.newExamType))
}

func (a *app) openNewExam() {
	a.newExamOpen = true
	a.newExamYear = float64(a.academicYearStart)
	a.newExamTerm = 0
	a.newExamType = 0
	a.newExamName = ""
	now := a.nowValue()
	a.newExamDate = time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	a.newExamCohorts = map[int64]bool{}
	a.newExamRosterKeys = map[int64]string{}
	a.newExamMarks = nil
	if cohort := a.selectedCohort(); cohort != nil {
		a.newExamCohorts[cohort.ID] = true
	}
}

func (a *app) createExam() {
	if a.store == nil {
		return
	}
	termCode := examTermCode(a.newExamTerm)
	typeCode := examTypeCode(a.newExamType)
	name := strings.TrimSpace(a.newExamName)
	if name == "" {
		name = a.autoExamName(int(a.newExamYear), termCode, typeCode)
	}
	if msg := validateRuneLength(name, locales.ExamName(), maxNameRunes); msg != "" {
		a.examError = msg
		return
	}
	if a.newExamDate.IsZero() {
		a.examError = locales.ExamDateRequired()
		return
	}
	var cohortIDs []int64
	cohortByID := make(map[int64]store.Cohort, len(a.cohorts))
	for _, co := range a.cohorts {
		cohortByID[co.ID] = co
	}
	for id, selected := range a.newExamCohorts {
		if !selected {
			continue
		}
		if co, ok := cohortByID[id]; ok && school.StageIndex(co.EnrollmentYear, int(a.newExamYear)) < 1 {
			continue
		}
		cohortIDs = append(cohortIDs, id)
	}
	if len(cohortIDs) == 0 {
		a.examError = locales.ExamCohortRequired()
		return
	}
	ctx := context.Background()
	var (
		exam           store.Exam
		err            error
		targetCohortID int64
	)
	// 若同批次（学年 + 学期 + 类型 + 名称）已存在，则直接向该考试追加尚未参试的新年级。
	for _, ex := range a.exams {
		if ex.AcademicYearStart == int(a.newExamYear) && ex.Term == termCode && ex.ExamType == typeCode && strings.TrimSpace(ex.Name) == name {
			existing := make(map[int64]bool, len(ex.Cohorts))
			for _, ec := range ex.Cohorts {
				existing[ec.CohortID] = true
			}
			for _, cid := range cohortIDs {
				if !existing[cid] {
					targetCohortID = cid
					break
				}
			}
			exam, err = a.store.AddExamCohorts(ctx, ex.ID, cohortIDs, nil)
			goto created
		}
	}
	exam, err = a.store.CreateExam(ctx, store.CreateExamInput{
		AcademicYearStart: int(a.newExamYear),
		Term:              termCode,
		ExamType:          typeCode,
		Name:              name,
		ExamDate:          a.newExamDate.Format("2006-01-02"),
		CohortIDs:         cohortIDs,
		RosterKeys:        a.newExamRosterKeys,
		SubjectMarks:      nil,
	})
created:
	if err != nil {
		a.examError = err.Error()
		return
	}
	a.newExamOpen = false
	a.examError = ""
	a.examMessage = ""
	a.notifyMain(locales.ExamCreated())
	a.reloadExams(ctx)
	a.reloadSchoolOverview(ctx)
	if co := a.selectedCohort(); co != nil {
		if cExams, eErr := a.store.ListExamsByCohort(ctx, co.ID); eErr == nil {
			a.cohortExams = cExams
		}
		if cAssess, ovErr := a.store.ListAssessmentOverviewByCohort(ctx, co.ID); ovErr == nil {
			a.cohortAssessments = cAssess
		}
	}
	if targetCohortID != 0 {
		a.selectExamForCohortWithTab(exam.ID, targetCohortID, -1)
	} else {
		a.selectExam(exam.ID)
	}
}

// saveExamCutoffsManual 校验并保存手工录入的单科与总分各档分数线。
func (a *app) saveExamCutoffsManual(track string, subjValues, tierValues map[string]float64) bool {
	if a.store == nil || a.selectedExamID == 0 || a.examCohort.CohortID == 0 {
		return false
	}
	data := store.ImportData{}
	for _, sub := range a.subjects {
		if !sub.Enabled {
			continue
		}
		if v := subjValues[sub.Key]; v > 0 {
			data.SubjectCutoffs = append(data.SubjectCutoffs, store.ImportSubjectCutoff{
				Subject: sub.Key,
				Track:   track,
				Value:   v,
			})
		}
	}
	for _, tier := range a.examTierKeys {
		if v := tierValues[tier]; v > 0 {
			data.TierCutoffs = append(data.TierCutoffs, store.ImportTierCutoff{
				TierKey: tier,
				Track:   track,
				Value:   v,
			})
		}
	}
	req := store.ExamImportRequest{
		ExamID:   a.exam.ID,
		CohortID: a.examCohort.CohortID,
		Kind:     store.ExamImportCutoffs,
		Data:     data,
	}
	ctx := context.Background()
	preview, err := a.store.ValidateExamImport(ctx, req)
	if err != nil {
		a.examError = err.Error()
		return false
	}
	for _, issue := range preview.Issues {
		if issue.Severity == "blocking" {
			a.examError = a.importIssueText(issue)
			return false
		}
	}
	if _, err := a.store.ApplyExamImport(ctx, req); err != nil {
		a.examError = err.Error()
		return false
	}
	a.examError = ""
	a.examMessage = locales.ExamCutoffSavedToast()
	a.notifyMain(a.examMessage)
	a.reloadExamData(ctx)
	return true
}

func examTermCode(index int) string {
	if index == 1 {
		return store.ExamTermSecond
	}
	return store.ExamTermFirst
}

func examTypeCode(index int) string {
	switch index {
	case 1:
		return store.ExamFinal
	case 2:
		return store.ExamGaokao
	default:
		return store.ExamMidterm
	}
}

func (a *app) examTermName(code string) string {
	if code == store.ExamTermSecond {
		return locales.ExamTermSecond()
	}
	return locales.ExamTermFirst()
}

func (a *app) examTypeName(code string) string {
	switch code {
	case store.ExamFinal:
		return locales.ExamTypeFinal()
	case store.ExamGaokao:
		return locales.ExamTypeGaokao()
	default:
		return locales.ExamTypeMidterm()
	}
}

func (a *app) examStatusName(code string) string {
	switch code {
	case "assessed":
		return locales.ExamStatusAssessed()
	case "archived":
		return locales.ExamStatusArchived()
	case "imported", "applied", "scored":
		return locales.ExamStatusImported()
	default:
		return locales.ExamStatusDraft()
	}
}

func (a *app) tierName(key string) string {
	switch key {
	case "qingbei":
		return locales.TierQingbei()
	case "c9":
		return locales.TierC9()
	case "project985":
		return locales.TierProject985()
	case "project211":
		return locales.TierProject211()
	case "special_control":
		return locales.TierSpecialControl()
	case "undergraduate":
		return locales.TierUndergraduate()
	case "single_subject":
		return locales.TierSingleSubject()
	default:
		return key
	}
}

func (a *app) examCohortLabel(cohort store.ExamCohort) string {
	return fmt.Sprintf(locales.CohortContext(), cohort.CohortName,
		a.stageName(cohort.GradeLevelAtExam), a.classOfName(cohort.GraduationYear))
}

func (a *app) saveExamTargets() {
	if a.store == nil || a.examAssessment.ID == 0 {
		return
	}
	for _, class := range a.examClasses {
		for _, tier := range a.examTierKeys {
			value := a.examTargetDrafts[examTargetKey(class.ID, tier)]
			if value == nil {
				continue
			}
			if err := a.store.SetClassTarget(context.Background(), a.examAssessment.ID,
				class.ID, tier, *value); err != nil {
				a.examError = err.Error()
				return
			}
		}
	}
	for _, wt := range a.examWalkingTargets {
		draft := a.examWalkingTargetDrafts[wt.TeachingGroupID]
		if draft == nil {
			continue
		}
		if wt.OverrideTarget == nil && *draft == float64(wt.RosterCount) {
			continue
		}
		if err := a.store.SetAssessmentWalkingTarget(context.Background(), a.examAssessment.ID,
			wt.TeachingGroupID, *draft); err != nil {
			a.examError = err.Error()
			return
		}
	}
	a.examError = ""
	a.examMessage = locales.ExamTargetsSaved()
	a.notifyMain(a.examMessage)
	a.reloadExamData(context.Background())
}

func (a *app) resetExamWalkingTarget(tgID int64) {
	if a.store == nil || a.examAssessment.ID == 0 || tgID == 0 {
		return
	}
	if err := a.store.ClearAssessmentWalkingTarget(context.Background(), a.examAssessment.ID, tgID); err != nil {
		a.examError = err.Error()
		return
	}
	a.examError = ""
	a.reloadExamData(context.Background())
}

// examCutoffSubjectsForTrack 返回指定选科类别下参与分数线展示与录入的核心考核学科（不含日语与非考试 5 科）。
func (a *app) examCutoffSubjectsForTrack(track string) []store.Subject {
	hasValue := map[string]bool{}
	for _, sc := range a.examSubjectCutoffs {
		if sc.Track == track && sc.Cutoff > 0 {
			hasValue[sc.Subject] = true
		}
	}
	out := make([]store.Subject, 0, 9)
	for _, sub := range a.subjects {
		if !sub.Enabled || !sub.Assessed {
			continue
		}
		if track == "physics" && sub.Key == "history" && !hasValue[sub.Key] {
			continue
		}
		if track == "history" && sub.Key == "physics" && !hasValue[sub.Key] {
			continue
		}
		out = append(out, sub)
	}
	return out
}

// examScoreSheetSubjects 返回成绩单宽表当前应展示的实考学科列（仅含本场有成绩/标记的 has_exam=1 学科，物理/历史按筛选智能裁剪）。
func (a *app) examScoreSheetSubjects(trackFilter string) []store.Subject {
	hasScoreSubj := map[string]bool{}
	for _, sm := range a.examScoreSummaries {
		if sm.Count > 0 || sm.Missing > 0 {
			hasScoreSubj[sm.Subject] = true
		}
	}
	for _, row := range a.examScoreSheet {
		for k := range row.Scores {
			hasScoreSubj[k] = true
		}
		for k := range row.Flags {
			hasScoreSubj[k] = true
		}
	}
	out := make([]store.Subject, 0, 10)
	for _, sub := range a.subjects {
		if !sub.Enabled || !sub.HasExam {
			continue
		}
		if len(hasScoreSubj) > 0 && !hasScoreSubj[sub.Key] {
			continue
		}
		if sub.Key == "japanese" && !hasScoreSubj["japanese"] {
			continue
		}
		if trackFilter == "physics" && sub.Key == "history" {
			continue
		}
		if trackFilter == "history" && sub.Key == "physics" {
			continue
		}
		out = append(out, sub)
	}
	return out
}

func (a *app) enabledTrackKeys() []string {
	keys := make([]string, 0, len(a.tracks))
	for _, tr := range a.tracks {
		if tr.Enabled {
			keys = append(keys, tr.Key)
		}
	}
	if len(keys) == 0 {
		keys = []string{"physics", "history"}
	}
	return keys
}

// syncExamCutoffTrack 确保分数线页签默认选中当前考试确有数据的选科类别，避免切换未分科/分科考试后停留在空类别。
func (a *app) syncExamCutoffTrack() {
	tracks := a.enabledTrackKeys()
	if len(tracks) == 0 {
		return
	}
	hasTrack := map[string]bool{}
	for _, tc := range a.examTierCutoffs {
		if tc.Cutoff > 0 && tc.Track != "" {
			hasTrack[tc.Track] = true
		}
	}
	for _, sc := range a.examSubjectCutoffs {
		if sc.Cutoff > 0 && sc.Track != "" {
			hasTrack[sc.Track] = true
		}
	}
	if a.examCutoffTrack != "" {
		inEnabled := false
		for _, k := range tracks {
			if k == a.examCutoffTrack {
				inEnabled = true
				break
			}
		}
		if inEnabled && (len(hasTrack) == 0 || hasTrack[a.examCutoffTrack]) {
			return
		}
	}
	for _, k := range tracks {
		if hasTrack[k] {
			a.examCutoffTrack = k
			return
		}
	}
	a.examCutoffTrack = tracks[0]
}

func (a *app) openCutoffModal() {
	tracks := a.enabledTrackKeys()
	if a.examCutoffTrack == "" {
		a.examCutoffTrack = tracks[0]
	}
	a.examCutoffModalTrack = a.examCutoffTrack
	a.examCutoffTierDrafts = map[string]map[string]*float64{}
	a.examCutoffSubjDrafts = map[string]map[string]map[string]*float64{}
	tierLookup := map[string]float64{}
	for _, tc := range a.examTierCutoffs {
		tierLookup[tc.Track+"\x00"+tc.TierKey] = tc.Cutoff
	}
	subjLookup := map[string]float64{}
	for _, sc := range a.examSubjectCutoffs {
		tk := sc.TierKey
		if tk == "" {
			tk = "undergraduate"
		}
		subjLookup[sc.Track+"\x00"+sc.Subject+"\x00"+tk] = sc.Cutoff
	}
	for _, tr := range tracks {
		a.examCutoffTierDrafts[tr] = map[string]*float64{}
		for _, tier := range a.examTierKeys {
			v := tierLookup[tr+"\x00"+tier]
			a.examCutoffTierDrafts[tr][tier] = &v
		}
		a.examCutoffSubjDrafts[tr] = map[string]map[string]*float64{}
		for _, sub := range a.subjects {
			if !sub.Enabled || !sub.Assessed {
				continue
			}
			a.examCutoffSubjDrafts[tr][sub.Key] = map[string]*float64{}
			for _, tier := range a.examTierKeys {
				v := subjLookup[tr+"\x00"+sub.Key+"\x00"+tier]
				a.examCutoffSubjDrafts[tr][sub.Key][tier] = &v
			}
		}
	}
	a.examError = ""
	a.examCutoffModalOpen = true
}

func (a *app) saveCutoffModal() bool {
	if a.store == nil || a.selectedExamID == 0 || a.examCohort.CohortID == 0 {
		return false
	}
	var subjCutoffs []store.SubjectCutoff
	var tierCutoffs []store.TierCutoff
	for _, tr := range a.enabledTrackKeys() {
		for _, tier := range a.examTierKeys {
			if ptr := a.examCutoffTierDrafts[tr][tier]; ptr != nil && *ptr > 0 {
				tierCutoffs = append(tierCutoffs, store.TierCutoff{
					TierKey: tier, Track: tr, Value: *ptr, Cutoff: *ptr,
				})
			}
		}
		for _, sub := range a.subjects {
			if !sub.Enabled || !sub.Assessed {
				continue
			}
			for _, tier := range a.examTierKeys {
				if ptr := a.examCutoffSubjDrafts[tr][sub.Key][tier]; ptr != nil && *ptr > 0 {
					subjCutoffs = append(subjCutoffs, store.SubjectCutoff{
						Subject: sub.Key, TierKey: tier, Track: tr, Value: *ptr, Cutoff: *ptr,
					})
				}
			}
		}
	}
	ctx := context.Background()
	if err := a.store.SaveExamCutoffs(ctx, a.exam.ID, a.examCohort.CohortID, subjCutoffs, tierCutoffs); err != nil {
		a.examError = err.Error()
		return false
	}
	a.examCutoffModalOpen = false
	a.examError = ""
	a.examMessage = locales.ExamCutoffSavedToast()
	a.notifyMain(a.examMessage)
	a.reloadExamData(ctx)
	a.reloadAssessments(ctx)
	return true
}

func (a *app) exportExamScoreSheetDialog() {
	if a.store == nil || a.exam.ID == 0 || a.examCohort.CohortID == 0 {
		return
	}
	examID := a.exam.ID
	cohortID := a.examCohort.CohortID
	examName := a.exam.Name
	trackFilter := a.examScoreTrack
	classID := a.examScoreClass
	status := a.examScoreStatus
	query := a.examScoreQuery
	sortBy := a.examScoreSortBy
	sortAsc := a.examScoreSortAsc
	subjects := a.examScoreSheetSubjects(trackFilter)
	defaultName := fmt.Sprintf("%s-%s.xlsx", strings.TrimSpace(examName), locales.SidebarExamSubScores())
	win := a.win
	go func() {
		dst, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Title:       locales.ExamScoreSheetExport(),
			DefaultPath: defaultSaveDialogPath(defaultName),
			Parent:      win,
			Filters:     []mygo.FileFilter{{Name: "Excel", Extensions: []string{"xlsx"}}},
		})
		if err != nil || strings.TrimSpace(dst) == "" {
			return
		}
		rows, _, qErr := a.store.ListExamScoreSheet(context.Background(), store.ExamScoreSheetFilter{
			ExamID: examID, CohortID: cohortID, Query: query, Track: trackFilter,
			ClassID: classID, Status: status, SortBy: sortBy, SortAsc: sortAsc,
			Page: 0, PageSize: 20000,
		})
		var writeErr error
		if qErr != nil {
			writeErr = qErr
		} else {
			writeErr = a.writeScoreSheetWorkbook(dst, rows, subjects)
		}
		apply := func() {
			if writeErr != nil {
				a.examError = localizeErrorMessage(writeErr.Error())
				a.notifyMainError(a.examError)
			} else {
				a.examError = ""
				a.notifyMain(fmt.Sprintf("%s · %s", locales.ExamScoreSheetExport(), filepath.Base(dst)))
			}
			a.bump()
		}
		if win != nil {
			win.Update(apply)
		} else {
			apply()
		}
	}()
}

func (a *app) writeScoreSheetWorkbook(dst string, rows []store.ExamScoreSheetRow, subjects []store.Subject) (retErr error) {
	f := excelize.NewFile()
	defer func() {
		if cErr := f.Close(); cErr != nil && retErr == nil {
			retErr = cErr
		}
	}()
	sheet := f.GetSheetName(0)
	headers := []any{
		locales.ColumnStudentNo(), locales.ColumnName(), locales.ColumnClass(), locales.ColumnTrack(),
		locales.ExamScoreSheetColTotal(), locales.ExamScoreSheetColGradeRank(),
		locales.ExamScoreSheetColTrackRank(), locales.ExamScoreSheetColClassRank(),
	}
	for _, sub := range subjects {
		headers = append(headers, a.subjectName(sub.Key, sub.Name))
	}
	if err := f.SetSheetRow(sheet, "A1", &headers); err != nil {
		return err
	}
	for idx, row := range rows {
		vals := make([]any, 0, len(headers))
		vals = append(vals, row.StudentNo, row.Name, row.ClassName, a.trackName(row.Track, row.Track))
		if row.TotalScore != nil {
			vals = append(vals, *row.TotalScore)
		} else {
			vals = append(vals, "")
		}
		if row.GradeRank > 0 {
			vals = append(vals, row.GradeRank)
		} else {
			vals = append(vals, "")
		}
		if row.TrackRank > 0 {
			vals = append(vals, row.TrackRank)
		} else {
			vals = append(vals, "")
		}
		if row.ClassRank > 0 {
			vals = append(vals, row.ClassRank)
		} else {
			vals = append(vals, "")
		}
		for _, sub := range subjects {
			if fl := row.Flags[sub.Key]; fl != "" {
				vals = append(vals, a.examFlagName(fl))
			} else if sc := row.Scores[sub.Key]; sc != nil {
				vals = append(vals, *sc)
			} else {
				vals = append(vals, "")
			}
		}
		cell, err := excelize.CoordinatesToCellName(1, idx+2)
		if err != nil {
			return err
		}
		if err := f.SetSheetRow(sheet, cell, &vals); err != nil {
			return err
		}
	}
	return f.SaveAs(dst)
}

// copyPreviousExamTargets 从同年级最近一次含目标数据的考试复制班级分档目标。
func (a *app) copyPreviousExamTargets() {
	if a.store == nil || a.examAssessment.ID == 0 {
		return
	}
	ctx := context.Background()
	prevID, err := a.store.FindPreviousAssessmentWithTargets(ctx, a.examAssessment.ID)
	if err != nil {
		a.examError = err.Error()
		return
	}
	if prevID == 0 {
		a.examError = ""
		a.examMessage = locales.WorkbenchCopyPrevTargetsEmpty()
		a.notifyMain(a.examMessage)
		return
	}
	copied, err := a.store.CopyAssessmentTargets(ctx, prevID, a.examAssessment.ID)
	if err != nil {
		a.examError = err.Error()
		return
	}
	a.examError = ""
	a.examMessage = fmt.Sprintf(locales.WorkbenchCopyPrevTargetsDone(), formatInt(copied))
	a.notifyMain(a.examMessage)
	a.reloadExamData(ctx)
	a.reloadAssessments(ctx)
	a.reloadWorkspaceSummary(ctx)
}

func (a *app) examClassLabels() ([]string, []int64) {
	labels := []string{locales.DataAllClasses()}
	ids := []int64{0}
	for _, class := range a.examClasses {
		labels = append(labels, class.Name)
		ids = append(ids, class.ID)
	}
	return labels, ids
}

func (a *app) examSubjectLabels() ([]string, []string) {
	labels := []string{locales.DataAllSubjects()}
	codes := []string{""}
	for _, subject := range a.subjects {
		if !subject.Enabled || !subject.HasExam {
			continue
		}
		labels = append(labels, a.subjectName(subject.Key, subject.Name))
		codes = append(codes, subject.Key)
	}
	return labels, codes
}

func (a *app) examAcademicYearLabel() string {
	return a.academicYearLabel(a.exam.AcademicYearStart)
}

func (a *app) examCohortStageName() string {
	return a.stageName(a.examCohort.GradeLevelAtExam)
}

func (a *app) examBatchLabel(exam store.Exam) string {
	return fmt.Sprintf(locales.LabelQualifier(), exam.Name, a.examTypeName(exam.ExamType))
}

func (a *app) openAutoTargetModal() {
	def := store.DefaultTargetGenRule()
	a.autoTargetQingbei = 0
	a.autoTargetC9 = 2
	a.autoTarget985 = 3
	a.autoTarget211 = 7
	a.autoTargetSpecial = 27
	a.autoTargetUndergrad = 70
	a.autoTargetIncludeTies = def.IncludeTies
	for _, tr := range def.Tiers {
		switch tr.TierKey {
		case "qingbei":
			a.autoTargetQingbei = tr.Value
		case "c9":
			a.autoTargetC9 = tr.Value * 100
		case "project985":
			a.autoTarget985 = tr.Value * 100
		case "project211":
			a.autoTarget211 = tr.Value * 100
		case "special_control":
			a.autoTargetSpecial = tr.Value * 100
		case "undergraduate":
			a.autoTargetUndergrad = tr.Value * 100
		}
	}
	a.autoTargetError = ""
	a.autoTargetOpen = true
	a.refreshAutoTargetPreview()
}

func (a *app) buildAutoTargetRule() store.TargetGenRule {
	return store.TargetGenRule{
		IncludeTies: a.autoTargetIncludeTies,
		Tiers: []store.TargetGenTierRule{
			{TierKey: "qingbei", Mode: "count", Value: a.autoTargetQingbei},
			{TierKey: "c9", Mode: "incremental_ratio", Value: a.autoTargetC9 / 100.0},
			{TierKey: "project985", Mode: "incremental_ratio", Value: a.autoTarget985 / 100.0},
			{TierKey: "project211", Mode: "incremental_ratio", Value: a.autoTarget211 / 100.0},
			{TierKey: "special_control", Mode: "cumulative_ratio", Value: a.autoTargetSpecial / 100.0},
			{TierKey: "undergraduate", Mode: "cumulative_ratio", Value: a.autoTargetUndergrad / 100.0},
		},
	}
}

func (a *app) refreshAutoTargetPreview() {
	if a.store == nil || a.examAssessment.ID == 0 {
		a.autoTargetPreview = nil
		return
	}
	rows, err := a.store.PreviewGeneratedTargets(context.Background(), a.examAssessment.ID, a.buildAutoTargetRule())
	if err != nil {
		a.autoTargetError = err.Error()
		a.autoTargetPreview = nil
		return
	}
	a.autoTargetError = ""
	a.autoTargetPreview = rows
}

func (a *app) applyAutoGeneratedTargets() {
	if a.store == nil || a.examAssessment.ID == 0 {
		return
	}
	ctx := context.Background()
	rows, err := a.store.ApplyGeneratedTargets(ctx, a.examAssessment.ID, a.buildAutoTargetRule())
	if err != nil {
		a.autoTargetError = err.Error()
		return
	}
	a.autoTargetOpen = false
	a.autoTargetError = ""
	a.reloadExamData(ctx)
	a.reloadAssessments(ctx)
	a.reloadWorkspaceSummary(ctx)
	a.notifyMain(fmt.Sprintf(locales.ExamTargetsAutoGenDone(), formatInt(len(rows))))
}
