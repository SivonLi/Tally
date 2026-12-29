package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"tally/internal/store"
	"tally/locales"
)

func TestDefaultSaveDialogPathNotRoot(t *testing.T) {
	got := defaultSaveDialogPath("2026级期中.xlsx")
	if filepath.Base(got) != "2026级期中.xlsx" {
		t.Fatalf("expected base filename 2026级期中.xlsx, got %q", got)
	}
	dir := filepath.Dir(got)
	if dir == "/" || dir == "" || dir == "." {
		t.Fatalf("expected writable user directory, got %q (full=%q)", dir, got)
	}
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		t.Fatalf("expected existing directory %q, err=%v", dir, err)
	}

	sanitized := defaultSaveDialogPath("../evil/report.xlsx")
	if filepath.Base(sanitized) != "report.xlsx" {
		t.Fatalf("expected sanitized base report.xlsx, got %q", sanitized)
	}
	fallback := defaultSaveDialogPath("   ")
	if filepath.Base(fallback) != "Tally.xlsx" {
		t.Fatalf("expected fallback Tally.xlsx, got %q", fallback)
	}
}

func TestAssessmentResultsShowsExportErrorAndToast(t *testing.T) {
	a := newTestApp(t)
	addCohort(t, a, 2026)
	a.language = "zh-Hans"
	a.page = pageExams
	a.examTab = 5 // 考核结果
	a.exam = store.Exam{ID: 1, Name: "2026-2027学年第一学期期中考试", AcademicYearStart: 2026, Term: "autumn", ExamType: "midterm"}
	a.examCohort = store.ExamCohort{ID: 1, ExamID: 1, CohortID: a.cohorts[0].ID, GradeLevelAtExam: store.PhaseG1}
	a.selectedExamID = 1
	a.selectedAssessmentID = 1
	a.assessmentRows = []store.StoredResultRow{{
		ClassName:    "557",
		Subject:      "chinese",
		TeacherNames: `["张老师"]`,
		Total:        120.5,
		Rank:         1,
		TierIndex:    0,
		Points:       70,
	}}
	a.assessmentRun = store.ResultRun{ID: 1, IsOfficial: true}

	tt := ui.NewTester(a.view, 1280, 800)
	tt.SetLocale("zh-Hans")
	tt.Frame()

	reqID := a.nextAssessmentReqID()
	a.assessmentBusy = true
	a.finishAssessmentExport(reqID, "/2026级期中.xlsx", errors.New("open /2026级期中.tmp.xlsx: read-only file system"))
	a.bump()
	tt.Frame()

	if a.assessmentError == "" {
		t.Fatalf("expected assessmentError to be populated on export failure")
	}
	if !tt.HasText(a.assessmentError) {
		t.Fatalf("expected export error %q to be visible on results tab, got %q", a.assessmentError, tt.Texts())
	}
}

func TestAnalysisCohortAndAssessmentSync(t *testing.T) {
	ctx := context.Background()
	a := newTestApp(t)
	a.academicYearStart = 2026
	addCohort(t, a, 2026)
	addCohort(t, a, 2024)

	var c2026, c2024 store.Cohort
	for _, co := range a.cohorts {
		if co.EnrollmentYear == 2026 {
			c2026 = co
		}
		if co.EnrollmentYear == 2024 {
			c2024 = co
		}
	}

	// 选中 2026 级但 selectedAssessmentID 仍指向 2024 级 (101)
	a.switchWorkspaceCohort(c2026.ID)
	a.assessments = []store.AssessmentOverview{
		{AssessmentID: 101, ExamID: 1, ExamName: "2026-2027学年第一学期期中考试", AcademicYearStart: 2026, Term: "autumn", ExamType: "midterm", CohortID: c2024.ID, CohortName: "2024级", Status: "calculated"},
		{AssessmentID: 102, ExamID: 2, ExamName: "2025-2026学年第二学期期末考试", AcademicYearStart: 2025, Term: "spring", ExamType: "final", CohortID: c2024.ID, CohortName: "2024级", Status: "calculated"},
		{AssessmentID: 103, ExamID: 1, ExamName: "2026-2027学年第一学期期中考试", AcademicYearStart: 2026, Term: "autumn", ExamType: "midterm", CohortID: c2026.ID, CohortName: "2026级", Status: "calculated"},
	}
	a.selectedAssessmentID = 101
	a.page = pageAnalysis
	a.analysisTabIndex = 2 // 学科对比
	a.reloadAnalysis(ctx)

	if a.selectedAssessmentID != 103 {
		t.Fatalf("expected subject comparison to sync selectedAssessmentID to 2026 cohort (103), got %d", a.selectedAssessmentID)
	}
	if len(a.analysisCohortAssessments()) != 1 || a.analysisCohortAssessments()[0].AssessmentID != 103 {
		t.Fatalf("expected only 2026 cohort assessment in analysisCohortAssessments, got %+v", a.analysisCohortAssessments())
	}

	// 切到考核对比（2026 级仅 1 场，全校有 3 场）：未显式指定单年级时应自动切为「全部年级」
	a.analysisTabIndex = 4
	a.reloadAnalysis(ctx)
	if !a.analysisState().comparisonAllCohorts {
		t.Fatalf("expected comparisonAllCohorts=true when selected cohort has <2 exams and school has >=2")
	}
	if len(a.analysisComparisonAssessments()) != 3 {
		t.Fatalf("expected all 3 assessments under all-cohorts comparison, got %d", len(a.analysisComparisonAssessments()))
	}

	// 显式切到 2024 级后，应严格过滤为 2024 级的 2 场考核并清除跨届勾选
	a.switchWorkspaceCohort(c2024.ID)
	a.assessments = []store.AssessmentOverview{
		{AssessmentID: 101, ExamID: 1, ExamName: "2026-2027学年第一学期期中考试", AcademicYearStart: 2026, Term: "autumn", ExamType: "midterm", CohortID: c2024.ID, CohortName: "2024级", Status: "calculated"},
		{AssessmentID: 102, ExamID: 2, ExamName: "2025-2026学年第二学期期末考试", AcademicYearStart: 2025, Term: "spring", ExamType: "final", CohortID: c2024.ID, CohortName: "2024级", Status: "calculated"},
		{AssessmentID: 103, ExamID: 1, ExamName: "2026-2027学年第一学期期中考试", AcademicYearStart: 2026, Term: "autumn", ExamType: "midterm", CohortID: c2026.ID, CohortName: "2026级", Status: "calculated"},
	}
	st := a.analysisState()
	st.comparisonAllCohorts = false
	st.comparisonScopeExplicit = true
	a.analysisComparisonAssessmentIDs = map[int64]bool{103: true}
	a.reloadAnalysis(ctx)
	if len(a.analysisComparisonAssessments()) != 2 {
		t.Fatalf("expected 2 assessments for 2024 cohort, got %d", len(a.analysisComparisonAssessments()))
	}
	if a.analysisComparisonAssessmentIDs[103] {
		t.Fatalf("expected out-of-cohort assessment 103 to be pruned from comparison selection")
	}
}

func TestShortExamChartLabelDistinct(t *testing.T) {
	a := newTestApp(t)

	var l1, l2, l3 string
	ttZH := ui.NewTester(func() {
		l1 = a.shortExamChartLabel("高二", "2025-2026学年第二学期期中考试")
		l2 = a.shortExamChartLabel("高二", "2025-2026学年第二学期期末考试")
		l3 = a.shortExamChartLabel("高三", "2026-2027学年第一学期期中考试")
		ui.Text(l1 + "|" + l2 + "|" + l3)
	}, 800, 200)
	ttZH.SetLocale("zh-Hans")
	ttZH.Frame()
	if l1 == l2 || l2 == l3 || l1 == l3 {
		t.Fatalf("expected distinct zh chart labels, got %q, %q, %q", l1, l2, l3)
	}
	if !strings.Contains(l1, "期中") || !strings.Contains(l2, "期末") {
		t.Fatalf("expected zh labels to keep exam type, got %q and %q", l1, l2)
	}

	var e1, e2 string
	ttEN := ui.NewTester(func() {
		e1 = a.shortExamChartLabel("G11", "2025-2026学年第二学期期中考试")
		e2 = a.shortExamChartLabel("G11", "2025-2026学年第二学期期末考试")
		ui.Text(e1 + "|" + e2)
	}, 800, 200)
	ttEN.SetLocale("en")
	ttEN.Frame()
	if e1 == e2 {
		t.Fatalf("expected distinct en chart labels, got %q and %q", e1, e2)
	}
	if !strings.Contains(e1, "Mid") || !strings.Contains(e2, "Fin") {
		t.Fatalf("expected en labels to keep Mid/Fin, got %q and %q", e1, e2)
	}
}

func TestOverviewEnglishSingularPlural(t *testing.T) {
	a := newTestApp(t)
	a.language = "en"
	a.page = pageOverview
	a.schoolOverviewLoaded = true
	a.schoolOverview = store.SchoolOverview{
		ActiveCohorts: []store.CohortOverviewCard{
			{
				Cohort:         store.Cohort{ID: 1, EnrollmentYear: 2026, CurrentPhase: store.PhaseG1},
				ClassCount:     1,
				ActiveStudents: 1,
				ExamCount:      1,
			},
			{
				Cohort:         store.Cohort{ID: 2, EnrollmentYear: 2025, CurrentPhase: store.PhaseG2},
				ClassCount:     22,
				ActiveStudents: 1069,
				ExamCount:      3,
			},
		},
	}

	tt := ui.NewTester(a.view, 1280, 800)
	tt.SetLocale("en")
	tt.Frame()

	wantSingle := "1 " + locales.ReadinessClassSingular() + " · 1 " + locales.ReadinessStudentSingular() + " · 1 " + locales.CohortMetricExamSingular()
	if !tt.HasText(wantSingle) {
		t.Fatalf("expected singular English metric %q, got %q", wantSingle, tt.Texts())
	}
	wantPlural := "22 " + locales.ReadinessClasses() + " · 1,069 " + locales.ReadinessStudents() + " · 3 " + locales.CohortMetricExams()
	if !tt.HasText(wantPlural) {
		t.Fatalf("expected plural English metric %q, got %q", wantPlural, tt.Texts())
	}
}

func TestSwitchWorkspaceCohortClearsExamTargetDraftsDirty(t *testing.T) {
	f := newExamPageFixture(t)
	a := f.App
	addCohort(t, a, 2025)
	var otherCohortID int64
	for _, c := range a.cohorts {
		if c.ID != f.CohortID {
			otherCohortID = c.ID
			break
		}
	}
	if otherCohortID == 0 {
		t.Fatal("expected second cohort to be created")
	}

	a.openExamForCohort(f.ExamID, f.CohortID)
	if len(a.examTargetDrafts) == 0 {
		t.Fatal("expected examTargetDrafts to be populated after opening exam")
	}
	if a.examTargetsDirty() {
		t.Fatal("expected clean examTargetsDirty immediately after opening exam")
	}

	// 切到跨考分析并切换工作区年级，不得残留旧 examTargetDrafts 导致永久误报未保存弹窗。
	a.navigateTo(pageAnalysis)
	a.switchWorkspaceCohort(otherCohortID)
	if a.examTargetsDirty() || a.hasUnsavedChanges() {
		t.Fatalf("expected clean dirty state after switchWorkspaceCohort, examDirty=%v hasUnsaved=%v drafts=%d",
			a.examTargetsDirty(), a.hasUnsavedChanges(), len(a.examTargetDrafts))
	}

	a.navigateTo(pageOverview)
	if a.unsavedGuardOpen || a.page != pageOverview {
		t.Fatalf("expected clean navigation to overview without unsaved guard, guard=%v page=%v", a.unsavedGuardOpen, a.page)
	}
}

func TestBaselineTableColumnsFitRatioWithoutTruncation(t *testing.T) {
	ctx := context.Background()
	a := newTestApp(t)
	addCohort(t, a, 2026)
	cohort := a.selectedCohort()
	cls, err := a.store.CreateClass(ctx, cohort.ID, store.PhaseG1, "561", "", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	a.reloadSelectedCohort(ctx)
	a.openCohortDetail(cohort.ID)
	a.page = pageCohorts
	a.cohortDetailTab = 3 // 基数总览
	a.cohortBaselineSummaryLoaded = true
	a.cohortBaselineSummary = store.CohortBaselineSummary{
		CohortID:      cohort.ID,
		Phase:         store.PhaseG1,
		ValidStudents: 54,
		Classes: []store.BaselineClassSummary{
			{
				ClassID:         cls.ID,
				ClassName:       "561",
				StudentCount:    54,
				ValidTotalCount: 54,
				Metrics: map[string]store.BaselineSubjectMetric{
					"total":   {Subject: "total", ValidCount: 54, EffectiveAvg: 745.8, EffectiveRatio: 1.15},
					"chinese": {Subject: "chinese", ValidCount: 54, EffectiveAvg: 95.5, EffectiveRatio: 1.09},
					"math":    {Subject: "math", ValidCount: 54, EffectiveAvg: 107.7, EffectiveRatio: 1.18},
				},
			},
		},
	}

	for _, sz := range [][2]float32{{1280, 800}, {1024, 640}} {
		tt := ui.NewTester(a.view, sz[0], sz[1])
		tt.SetLocale("zh-Hans")
		tt.Frame()

		for _, want := range []string{"745.8 (1.15)", "107.7 (1.18)"} {
			if !tt.HasText(want) {
				t.Fatalf("size %.0fx%.0f: expected baseline text %q, got %q", sz[0], sz[1], want, tt.Texts())
			}
			box, ok := tt.Find(want)
			if !ok || box.W <= 0 || box.H <= 0 {
				t.Fatalf("size %.0fx%.0f: expected valid bounds for %q, got %+v ok=%v", sz[0], sz[1], want, box, ok)
			}
		}
		if len(tt.Untracked()) != 0 || len(tt.OwnedWrites()) != 0 {
			t.Fatalf("size %.0fx%.0f: untracked=%v ownedWrites=%v", sz[0], sz[1], tt.Untracked(), tt.OwnedWrites())
		}
		if tt.Animating() || tt.FrameRequested() {
			t.Fatalf("size %.0fx%.0f: expected settled view, animating=%v frameRequested=%v", sz[0], sz[1], tt.Animating(), tt.FrameRequested())
		}
	}
}

func TestAnalysisBarsCompactExamLabelsAndWidth(t *testing.T) {
	a := newTestApp(t)
	addCohort(t, a, 2024)
	a.language = "zh-Hans"
	a.page = pageAnalysis

	// 1. 教师趋势：横向条形图使用紧凑期次简称（区分同年度期中/期末），避免 2025-2026学... 截断。
	a.analysisTabIndex = 0
	a.analysisTeacherResult = store.TeacherTrendResult{
		TeacherName:          "乔美玲",
		Subject:              "chinese",
		LatestPersonalScore:  67.0,
		AveragePersonalScore: 67.0,
		Points: []store.TeacherTrendPoint{
			{ExamName: "2025-2026学年第二学期期末考试", ExamDate: "2026-07-08", GradeLevel: store.PhaseG2, PersonalScore: 67.0},
			{ExamName: "2026-2027学年第一学期期中考试", ExamDate: "2026-11-17", GradeLevel: store.PhaseG3, PersonalScore: 67.0},
		},
	}

	for _, sz := range [][2]float32{{1280, 800}, {1024, 640}} {
		tt := ui.NewTester(a.view, sz[0], sz[1])
		tt.SetLocale("zh-Hans")
		tt.Frame()

		for _, want := range []string{"高二 26春期末", "高三 26秋期中"} {
			if !tt.HasText(want) {
				t.Fatalf("size %.0fx%.0f: expected compact bar label %q, got %q", sz[0], sz[1], want, tt.Texts())
			}
			box, ok := tt.Find(want)
			if !ok || box.W < 159 {
				t.Fatalf("size %.0fx%.0f: expected widened bar label width >= 160 for %q, got %+v ok=%v", sz[0], sz[1], want, box, ok)
			}
		}
		if tt.Animating() || tt.FrameRequested() {
			t.Fatalf("size %.0fx%.0f: expected settled teacher trend view", sz[0], sz[1])
		}
	}

	// 2. 学科对比：3 字教师姓名在加宽标签列后完整容纳。
	a.analysisTabIndex = 2
	a.analysisSubjectResult = store.SubjectComparisonResult{
		ExamName:     "2026-2027学年第一学期期中考试",
		Subject:      "",
		GroupCount:   1,
		AverageScore: 117.4,
		Groups: []store.SubjectComparisonGroup{
			{ClassName: "527", Subject: "chinese", TeacherNames: []string{"杨泽慧"}, Rank: 1, Total: 117.4},
		},
	}
	ttSubj := ui.NewTester(a.view, 1280, 800)
	ttSubj.SetLocale("zh-Hans")
	ttSubj.Frame()
	wantLbl := "527 · 语文 · 杨泽慧"
	box, ok := ttSubj.Find(wantLbl)
	if !ok || box.W < 159 {
		t.Fatalf("expected subject comparison bar label %q width >= 160, got %+v ok=%v", wantLbl, box, ok)
	}
}
