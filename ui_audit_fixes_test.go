package main

import (
	"context"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"tally/locales"
)

func TestAuditP0_WorkbenchProfileBackAndNoDeadlock(t *testing.T) {
	a := newPopulatedTestApp(t)
	a.page = pageAssessments
	a.assessmentResultTab = 0
	tt := ui.NewTester(a.view, 1141, 825)
	tt.SetLocale("zh-Hans")
	settleTester(tt)

	if len(a.students) == 0 || len(a.teachers) == 0 {
		t.Fatal("populated test app missing students or teachers")
	}

	// 1. 从量化工作台打开学生档案：必须有返回按钮、面包屑包含学生名，点返回可回到工作台。
	stu := a.students[0]
	a.openStudentProfile(stu.ID)
	settleTester(tt)

	if !a.canNavigateBack() {
		t.Fatal("从量化工作台进入学生档案后 canNavigateBack() = false，期望 true")
	}
	backBtn, ok := tt.AccessByRole(ui.RoleButton, locales.Back())
	if !ok || backBtn.Bounds.W <= 0 {
		t.Fatal("从量化工作台进入学生档案后找不到顶栏返回按钮")
	}
	crumbs := a.topNavBreadcrumbs()
	if len(crumbs) < 3 || crumbs[len(crumbs)-1].Label != stu.Name {
		t.Fatalf("面包屑 = %+v，期望末项为学生名 %q", crumbs, stu.Name)
	}
	if err := tt.Click(locales.Back()); err != nil {
		t.Fatalf("点击返回失败: %v", err)
	}
	settleTester(tt)
	if a.studentProfileOpen {
		t.Fatal("点击顶栏返回后 studentProfileOpen 仍为 true")
	}

	// 2. 从量化工作台打开学生档案后直接切换侧栏到考试列表再切回量化工作台，不得锁死在学生档案上。
	a.openStudentProfile(stu.ID)
	settleTester(tt)
	a.navigateTo(pageExams)
	a.navigateTo(pageAssessments)
	settleTester(tt)
	if a.studentProfileOpen {
		t.Fatal("切换导航后再回到量化工作台，studentProfileOpen 仍未重置（工作台被锁死）")
	}

	// 3. 从量化工作台打开教师档案：必须有返回按钮且可回到工作台。
	tc := a.teachers[0]
	a.openTeacherProfile(tc.ID)
	settleTester(tt)
	if !a.canNavigateBack() {
		t.Fatal("从量化工作台进入教师档案后 canNavigateBack() = false，期望 true")
	}
	crumbs = a.topNavBreadcrumbs()
	if len(crumbs) < 3 || crumbs[len(crumbs)-1].Label != tc.Name {
		t.Fatalf("教师档案面包屑 = %+v，期望末项为教师名 %q", crumbs, tc.Name)
	}
	if err := tt.Click(locales.Back()); err != nil {
		t.Fatalf("教师档案点击返回失败: %v", err)
	}
	settleTester(tt)
	if a.teacherProfileOpen {
		t.Fatal("点击顶栏返回后 teacherProfileOpen 仍为 true")
	}
}

func TestAuditP0_ClassDrawerChildModalRendersOnTop(t *testing.T) {
	a := newPopulatedTestApp(t)
	a.openCohortDetail(a.cohorts[0].ID)
	a.cohortDetailTab = 1
	a.cohortDangerState().classView = 0
	a.page = pageCohorts
	tt := ui.NewTester(a.view, 1141, 825)
	tt.SetLocale("zh-Hans")
	settleTester(tt)

	if len(a.classes) == 0 {
		t.Fatal("populated test app missing classes")
	}
	a.openCohortClassDrawer(a.classes[0].ID)
	settleTester(tt)

	// 在班级抽屉内触发更换班主任弹窗，弹窗的「取消」按钮必须位于最上层且可点击关闭。
	a.openHeadTeacherModal(a.classes[0])
	a.bump()
	settleTester(tt)

	if !a.headTeacherOpen {
		t.Fatal("headTeacherOpen 未打开")
	}
	cancelBtn, ok := tt.AccessByRole(ui.RoleButton, locales.Close())
	if !ok {
		t.Fatal("班主任弹窗的取消按钮不可见（被班级抽屉遮挡或未处于顶层）")
	}
	tt.ClickAt(ui.Point{X: cancelBtn.Bounds.X + cancelBtn.Bounds.W/2, Y: cancelBtn.Bounds.Y + cancelBtn.Bounds.H/2})
	settleTester(tt)
	if a.headTeacherOpen {
		t.Fatal("点击取消后班主任弹窗仍未关闭（说明点击被上层班级抽屉拦截）")
	}
}

func TestAuditP1_OverviewNewExamCancelStaysOnOverview(t *testing.T) {
	a := newPopulatedTestApp(t)
	a.page = pageOverview
	tt := ui.NewTester(a.view, 1141, 825)
	tt.SetLocale("zh-Hans")
	settleTester(tt)

	if err := tt.Click(locales.OverviewQuickNewExam()); err != nil {
		t.Fatalf("点击总览新建考试按钮失败: %v", err)
	}
	settleTester(tt)
	if !a.newExamOpen {
		t.Fatal("新建考试弹窗未打开")
	}
	if a.page != pageOverview {
		t.Fatalf("打开新建考试弹窗时页面被提前切走：page = %q，期望 %q", a.page, pageOverview)
	}
}

func TestAuditP2_SubjectCanonicalOrdering(t *testing.T) {
	got := []string{"physics", "english", "chemistry", "chinese", "politics", "math", "biology", "geography", "history", "japanese"}
	sortSubjectCodes(got)
	want := []string{"chinese", "math", "english", "japanese", "physics", "chemistry", "biology", "history", "politics", "geography"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("学科排序不符传统课表顺序：\n got: %v\nwant: %v", got, want)
	}
}

func TestAuditP2_FormulaHumanReadable(t *testing.T) {
	t.Setenv("MYGO_LOCALE", "zh-Hans")
	raw := "class.average[subject] / grade.average[subject] / baseline.ratio[subject]"
	formatted := formatIndicatorFormula(raw)
	if strings.Contains(formatted, "class.average") || strings.Contains(formatted, "baseline.ratio") {
		t.Fatalf("公式未转译为中文可读形式: %q", formatted)
	}
	if !strings.Contains(formatted, locales.AssessmentDetailClassAverage()) {
		t.Fatalf("公式缺少班级均分标签: %q", formatted)
	}
}

func TestAuditP2_StudentRosterToolbarSingleRow(t *testing.T) {
	a := newPopulatedTestApp(t)
	a.openCohortDetail(a.cohorts[0].ID)
	a.cohortDetailTab = 2
	a.cohortStudentsSubTab = 0
	a.page = pageCohorts
	tt := ui.NewTester(a.view, 1141, 825)
	tt.SetLocale("zh-Hans")
	settleTester(tt)

	searchBox, ok := tt.AccessByRole(ui.RoleTextField, locales.DataSearchStudents())
	if !ok {
		t.Fatal("未找到学生名册搜索框")
	}
	addBtn, ok := tt.AccessByRole(ui.RoleButton, locales.CohortNewStudent())
	if !ok {
		t.Fatal("未找到新建学生按钮")
	}
	if dy := addBtn.Bounds.Y - searchBox.Bounds.Y; dy > 16 || dy < -16 {
		t.Fatalf("学生名册工具栏在 1141px 宽度下意外换行：search.Y=%.1f add.Y=%.1f", searchBox.Bounds.Y, addBtn.Bounds.Y)
	}
}

func TestAuditP2_AnalysisSubjectComparisonIncludesSubject(t *testing.T) {
	a := newPopulatedTestApp(t)
	a.page = pageAnalysis
	a.analysisTabIndex = 2
	a.analysisSubject = ""
	a.reloadAnalysis(context.Background())

	if len(a.analysisSubjectResult.Groups) == 0 {
		t.Fatal("populated test app missing subject comparison groups")
	}
	for _, g := range a.analysisSubjectResult.Groups {
		if g.Subject == "" {
			t.Fatalf("SubjectComparisonGroup 缺少 Subject 字段: %+v", g)
		}
	}
}

func TestAuditP3_ExamPrepBreadcrumbIncludesExamName(t *testing.T) {
	a := newPopulatedTestApp(t)
	if len(a.exams) == 0 {
		t.Fatal("populated test app missing exams")
	}
	a.openExamForCohort(a.exams[0].ID, 0)
	a.examPrepOpen = true
	crumbs := a.topNavBreadcrumbs()
	if len(crumbs) != 3 {
		t.Fatalf("考试准备面包屑长度 = %d (%+v)，期望 3（考试与成绩 > 考试名 > 考试准备）", len(crumbs), crumbs)
	}
	if crumbs[1].Label != a.exam.Name {
		t.Fatalf("面包屑第二项 = %q，期望考试名 %q", crumbs[1].Label, a.exam.Name)
	}
}
