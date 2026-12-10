package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"tally/internal/store"
	"tally/locales"
)

func TestAnalysisPageTabs(t *testing.T) {
	a := newTestApp(t)
	addCohort(t, a, 2026)
	a.page = pageAnalysis
	a.language = "zh-Hans"

	tt := ui.NewTester(a.view, 1280, 800)
	tt.SetLocale("zh-Hans")
	tt.Frame()

	// 确认顶栏与各维度选项卡文字存在
	for _, text := range []string{
		locales.NavAnalysis(),
		locales.AnalysisTabTeacherTrend(),
		locales.AnalysisTabClassTrend(),
		locales.AnalysisTabSubjectComparison(),
		locales.AnalysisTabStudentTrack(),
		locales.AnalysisTabAssessmentComparison(),
	} {
		if !tt.HasText(text) {
			t.Fatalf("missing text %q in analysis page", text)
		}
	}

	// 切换到班级趋势
	if err := tt.Click(locales.AnalysisTabClassTrend()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.analysisTabIndex != 1 {
		t.Fatalf("expected analysisTabIndex 1, got %d", a.analysisTabIndex)
	}

	// 切换到学科对比
	if err := tt.Click(locales.AnalysisTabSubjectComparison()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.analysisTabIndex != 2 {
		t.Fatalf("expected analysisTabIndex 2, got %d", a.analysisTabIndex)
	}

	// 切换到学生跟踪
	if err := tt.Click(locales.AnalysisTabStudentTrack()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.analysisTabIndex != 3 {
		t.Fatalf("expected analysisTabIndex 3, got %d", a.analysisTabIndex)
	}

	// 切换到考核对比
	if err := tt.Click(locales.AnalysisTabAssessmentComparison()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.analysisTabIndex != 4 {
		t.Fatalf("expected analysisTabIndex 4, got %d", a.analysisTabIndex)
	}
}

func TestAnalysisSavedViewFlow(t *testing.T) {
	ctx := context.Background()
	a := newTestApp(t)
	addCohort(t, a, 2026)
	a.page = pageAnalysis
	a.language = "zh-Hans"

	tt := ui.NewTester(a.view, 1280, 800)
	tt.SetLocale("zh-Hans")
	tt.Frame()

	// 保存视图
	a.analysisTabIndex = 2
	a.analysisSubject = "chinese"
	a.saveCurrentView(ctx, "语文学科分析")

	if a.analysisSelectedViewID <= 0 {
		t.Fatalf("expected saved view ID > 0, got %d", a.analysisSelectedViewID)
	}
	if len(a.analysisSavedViews) != 1 {
		t.Fatalf("expected 1 saved view, got %d", len(a.analysisSavedViews))
	}

	// 切换回 tab 0 后恢复
	a.analysisTabIndex = 0
	a.applySavedView(ctx, a.analysisSavedViews[0])
	if a.analysisTabIndex != 2 || a.analysisSubject != "chinese" {
		t.Fatalf("saved view restoration failed: tab=%d, subject=%s", a.analysisTabIndex, a.analysisSubject)
	}

	// 删除视图
	savedID := a.analysisSelectedViewID
	a.deleteSavedView(ctx, savedID)
	if len(a.analysisSavedViews) != 0 {
		t.Fatalf("expected 0 saved views after deletion, got %d", len(a.analysisSavedViews))
	}
}

func TestAnalysisDeleteViewRequiresConfirmation(t *testing.T) {
	ctx := context.Background()
	a := newTestApp(t)
	addCohort(t, a, 2026)
	a.page = pageAnalysis
	a.language = "zh-Hans"

	tt := ui.NewTester(a.view, 1280, 800)
	tt.SetLocale("zh-Hans")
	a.saveCurrentView(ctx, "语文学科分析")
	tt.Frame()
	if a.analysisSelectedViewID <= 0 || len(a.analysisSavedViews) != 1 {
		t.Fatalf("saved view setup: id=%d views=%d", a.analysisSelectedViewID, len(a.analysisSavedViews))
	}

	if err := tt.Click(locales.AnalysisDeleteView()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.analysisDeleteViewOpen || len(a.analysisSavedViews) != 0 || a.analysisSelectedViewID != 0 {
		t.Fatalf("direct delete did not run: open=%v views=%d selected=%d",
			a.analysisDeleteViewOpen, len(a.analysisSavedViews), a.analysisSelectedViewID)
	}
	if !tt.HasText(locales.ViewDeletedToast()) {
		t.Fatalf("expected ViewDeletedToast %q in %q", locales.ViewDeletedToast(), tt.Texts())
	}
}

func TestAnalysisSemanticFixesAndFullStudentSearch(t *testing.T) {
	ctx := context.Background()
	a := newTestApp(t)
	addCohort(t, a, 2025)
	addCohort(t, a, 2026)
	c2026 := a.selectedCohort()
	cls, err := a.store.CreateClass(ctx, c2026.ID, store.PhaseG1, "1班", "physics", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	// 创建 210 名学生以验证学生跟踪不受 200 人分页截断
	for i := 1; i <= 210; i++ {
		if _, err := a.store.CreateStudent(ctx, c2026.ID, store.ImportStudent{
			StudentNo: fmt.Sprintf("2026%04d", i),
			Name:      fmt.Sprintf("学生%03d", i),
			ClassName: cls.Name,
			Track:     "physics",
		}); err != nil {
			t.Fatal(err)
		}
	}
	a.reloadSelectedCohort(ctx)
	if len(a.students) > 200 {
		t.Fatalf("expected paged a.students <= 200, got %d", len(a.students))
	}

	a.page = pageAnalysis
	a.analysisTabIndex = 3
	a.reloadAnalysis(ctx)
	if len(a.analysisState().allStudents) != 210 {
		t.Fatalf("expected full student list 210, got %d", len(a.analysisState().allStudents))
	}

	// 验证教师趋势档位使用 levelLabel(TierIndex)（1-based），而非裸 0 索引
	a.analysisTabIndex = 0
	a.analysisTeacherResult = store.TeacherTrendResult{
		TeacherName:          "张老师",
		Subject:              "chinese",
		LatestPersonalScore:  85,
		AveragePersonalScore: 85,
		Points: []store.TeacherTrendPoint{{
			ExamName:      "期中考试",
			ExamDate:      "2026-11-10",
			PersonalScore: 85,
			Rows: []store.TeacherTrendRow{{
				LeadClassName: "1班",
				Subject:       "chinese",
				Rank:          1,
				TierIndex:     0,
				Total:         160,
			}},
		}},
	}
	tt := ui.NewTester(a.view, 1280, 800)
	tt.SetLocale("zh-Hans")
	tt.Frame()
	if !tt.HasText(locales.AnalysisCohortLabel()) {
		t.Fatalf("expected cohort selector label %q in %q", locales.AnalysisCohortLabel(), tt.Texts())
	}
	if !tt.HasText(locales.AnalysisTier() + " " + levelLabel(0)) {
		t.Fatalf("expected 1-based tier label %q in %q", levelLabel(0), tt.Texts())
	}

	// 验证学科对比使用 AnalysisAvgPassScore 而非 AnalysisPassTotal
	a.analysisTabIndex = 2
	a.analysisSubjectResult = store.SubjectComparisonResult{
		ExamName:           "期中考试",
		Subject:            "chinese",
		GroupCount:         1,
		AverageScore:       160,
		AverageImprovement: 50,
		AveragePassRate:    45,
		TierIndexCounts:    map[int]int{0: 1},
		Groups: []store.SubjectComparisonGroup{{
			LeadClassName: "1班",
			Rank:          1,
			Total:         160,
		}},
	}
	a.bump()
	tt.Frame()
	if !tt.HasText(locales.AnalysisAvgPassScore()) {
		t.Fatalf("expected %q in %q", locales.AnalysisAvgPassScore(), tt.Texts())
	}
}

func TestAnalysisExportExecution(t *testing.T) {
	a := newTestApp(t)
	tmpDir := t.TempDir()

	// 测试 5 种维度的导出执行与结果文件生成
	a.analysisTabIndex = 0
	a.analysisTeacherResult = store.TeacherTrendResult{
		TeacherName:          "张三",
		AveragePersonalScore: 88.5,
		Points: []store.TeacherTrendPoint{
			{
				ExamName:      "期中考试",
				ExamDate:      "2026-11-01",
				PersonalScore: 88.5,
			},
		},
	}
	p0 := filepath.Join(tmpDir, "teacher.xlsx")
	a.performAnalysisExport(p0)
	if fi, err := os.Stat(p0); err != nil || fi.Size() == 0 {
		t.Fatalf("failed to export teacher trend: %v", err)
	}

	a.analysisTabIndex = 1
	a.analysisClassResult = store.ClassTrendResult{
		ClassName: "高一(1)班",
		Points: []store.ClassTrendPoint{
			{
				ExamName: "期中考试",
				ExamDate: "2026-11-01",
			},
		},
	}
	p1 := filepath.Join(tmpDir, "class.xlsx")
	a.performAnalysisExport(p1)
	if fi, err := os.Stat(p1); err != nil || fi.Size() == 0 {
		t.Fatalf("failed to export class trend: %v", err)
	}

	a.analysisTabIndex = 2
	a.analysisSubjectResult = store.SubjectComparisonResult{
		Subject: "chinese",
		Groups: []store.SubjectComparisonGroup{
			{
				LeadClassName: "高一(1)班",
				Total:         85.0,
			},
		},
	}
	p2 := filepath.Join(tmpDir, "subject.xlsx")
	a.performAnalysisExport(p2)
	if fi, err := os.Stat(p2); err != nil || fi.Size() == 0 {
		t.Fatalf("failed to export subject comparison: %v", err)
	}

	a.analysisTabIndex = 3
	a.analysisStudentResult = store.StudentTrackResult{
		StudentName: "李四",
		Points: []store.StudentTrackPoint{
			{
				ExamName:   "期中考试",
				TotalScore: 610.5,
			},
		},
	}
	p3 := filepath.Join(tmpDir, "student.xlsx")
	a.performAnalysisExport(p3)
	if fi, err := os.Stat(p3); err != nil || fi.Size() == 0 {
		t.Fatalf("failed to export student tracking: %v", err)
	}

	a.analysisTabIndex = 4
	a.analysisComparisonResult = store.AssessmentComparisonResult{
		Items: []store.AssessmentComparisonItem{
			{
				ExamName:     "期中考试",
				AverageScore: 82.5,
			},
			{
				ExamName:     "期末考试",
				AverageScore: 84.0,
			},
		},
	}
	p4 := filepath.Join(tmpDir, "comparison.xlsx")
	a.performAnalysisExport(p4)
	if fi, err := os.Stat(p4); err != nil || fi.Size() == 0 {
		t.Fatalf("failed to export assessment comparison: %v", err)
	}
}

func TestAnalysisTabsRenderWithData(t *testing.T) {
	ctx := context.Background()
	a := newTestApp(t)
	addCohort(t, a, 2026)
	a.page = pageAnalysis
	a.language = "zh-Hans"

	// 准备样本数据
	a.analysisTeacherResult = store.TeacherTrendResult{
		TeacherName:          "张老师",
		Subject:              "chinese",
		AveragePersonalScore: 92.4,
		LatestPersonalScore:  95.0,
		HasMultiplePlans:     true,
		Points: []store.TeacherTrendPoint{
			{
				ExamName:      "高一上期中",
				ExamDate:      "2026-11-01",
				PersonalScore: 89.8,
				Rows: []store.TeacherTrendRow{
					{
						StatGroupName:    "高一(1)班语文",
						Subject:          "chinese",
						ClassAverage:     92.0,
						GradeAverage:     88.0,
						ImprovementScore: 104.5,
						PassRateScore:    95.0,
						CompletionScore:  90.0,
						Total:            96.5,
						Rank:             1,
					},
				},
			},
			{
				ExamName:      "高一上期末",
				ExamDate:      "2027-01-15",
				PersonalScore: 95.0,
			},
		},
	}

	a.analysisClassResult = store.ClassTrendResult{
		ClassID:                1,
		ClassName:              "高一(1)班",
		AverageCompletionScore: 94.2,
		Points: []store.ClassTrendPoint{
			{
				ExamName:        "高一上期中",
				ExamDate:        "2026-11-01",
				CompletionScore: 94.2,
				Rows: []store.ClassTrendRow{
					{
						Subject:          "chinese",
						ClassAverage:     92.0,
						GradeAverage:     88.0,
						ImprovementScore: 104.5,
						PassRateScore:    95.0,
						CompletionScore:  90.0,
						Total:            96.5,
						Rank:             1,
						TeacherNames:     []string{"张老师"},
					},
				},
			},
		},
	}

	a.analysisSubjectResult = store.SubjectComparisonResult{
		Subject:            "chinese",
		ExamName:           "高一上期中",
		GroupCount:         2,
		AverageScore:       90.0,
		AverageImprovement: 102.0,
		AveragePassRate:    95.0,
		Groups: []store.SubjectComparisonGroup{
			{
				LeadClassName:   "高一(1)班",
				ClassAverage:    92.0,
				PassRateScore:   96.0,
				CompletionScore: 94.0,
				Total:           95.0,
				Rank:            1,
				TeacherNames:    []string{"张老师"},
			},
			{
				LeadClassName:   "高一(2)班",
				ClassAverage:    88.0,
				PassRateScore:   92.0,
				CompletionScore: 88.0,
				Total:           85.0,
				Rank:            2,
				TeacherNames:    []string{"李老师"},
			},
		},
	}

	a.analysisStudentResult = store.StudentTrackResult{
		StudentID:   1,
		StudentName: "王小明",
		StudentNo:   "2026001",
		ClassName:   "高一(1)班",
		Track:       "physics",
		Points: []store.StudentTrackPoint{
			{
				ExamName:      "高一上期中",
				ExamDate:      "2026-11-01",
				TotalScore:    620.5,
				GradeRank:     15,
				TotalStudents: 800,
				Scores: map[string]float64{
					"chinese": 115.0,
					"math":    125.0,
					"english": 130.0,
				},
			},
		},
	}

	a.analysisComparisonResult = store.AssessmentComparisonResult{
		PlanDifferent: true,
		Items: []store.AssessmentComparisonItem{
			{
				ExamName:           "高一上期中",
				ExamDate:           "2026-11-01",
				AcademicYear:       "2026-2027",
				Semester:           "第一学期",
				ParticipantCount:   800,
				GroupCount:         18,
				AverageScore:       88.5,
				AverageClass:       88.5,
				AverageImprovement: 101.2,
				PassTotal:          650,
			},
			{
				ExamName:           "高一上期末",
				ExamDate:           "2027-01-15",
				AcademicYear:       "2026-2027",
				Semester:           "第一学期",
				ParticipantCount:   795,
				GroupCount:         18,
				AverageScore:       90.2,
				AverageClass:       90.2,
				AverageImprovement: 103.0,
				PassTotal:          670,
			},
		},
	}

	tt := ui.NewTester(a.view, 1280, 800)
	tt.SetLocale("zh-Hans")

	for tab := 0; tab < 5; tab++ {
		a.analysisTabIndex = tab
		tt.Frame()
	}

	// 触发 reloadAnalysis 各分支
	for tab := 0; tab < 5; tab++ {
		a.analysisTabIndex = tab
		a.reloadAnalysis(ctx)
	}
}

func TestAnalysisEmptyOrUnselectedFilterNeverBlankAndUsesTabBar(t *testing.T) {
	useChineseUI(t)
	a := newTestApp(t)
	addCohort(t, a, 2026)
	a.page = pageAnalysis
	a.analysisTabIndex = 0
	a.analysisTeacherName = ""
	a.teachers = nil

	tt := newChineseTester(t, a.view, 1280, 800)

	// 5 维度切换应使用 tabBar (RoleTab)，避免两层 segmentedField 堆叠。
	for _, tab := range []string{
		locales.AnalysisTabTeacherTrend(),
		locales.AnalysisTabClassTrend(),
		locales.AnalysisTabSubjectComparison(),
		locales.AnalysisTabStudentTrack(),
		locales.AnalysisTabAssessmentComparison(),
	} {
		if _, ok := tt.AccessByRole(ui.RoleTab, tab); !ok {
			t.Fatalf("expected RoleTab %q in analysis tabBar, texts=%q", tab, tt.Texts())
		}
	}

	// 教师趋势第二个下拉框无数据时显示明确占位提示，绝不为空白框。
	teacherSel, ok := tt.AccessByRole(ui.RolePopUpButton, locales.AnalysisFilterTeacher())
	if !ok {
		t.Fatalf("missing teacher filter select %q", locales.AnalysisFilterTeacher())
	}
	if teacherSel.Value != locales.AnalysisFilterTeacher() {
		t.Fatalf("expected placeholder %q when teacher list empty, got %q", locales.AnalysisFilterTeacher(), teacherSel.Value)
	}

	// 切到班级趋势且未选中班级时同样显示占位提示而非空白框。
	if err := tt.Click(locales.AnalysisTabClassTrend()); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	classSel, ok := tt.AccessByRole(ui.RolePopUpButton, locales.AnalysisFilterClass())
	if !ok {
		t.Fatalf("missing class filter select %q", locales.AnalysisFilterClass())
	}
	if classSel.Value != locales.AnalysisFilterClass() {
		t.Fatalf("expected placeholder %q when class list empty, got %q", locales.AnalysisFilterClass(), classSel.Value)
	}
}
