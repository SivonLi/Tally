package main

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"tally/internal/store"
	"tally/locales"
)

func TestStage2ACohortLifecyclePromoteAndGraduate(t *testing.T) {
	useChineseUI(t)
	a := newChinesePopulatedTestApp(t)
	ctx := context.Background()
	cohortID := a.cohorts[0].ID

	// 新增一名跨届兼任教师（同时带 2025 级）和一名仅带 2026 级的教师，以验证毕业释放预览与执行。
	c2025, err := a.store.CreateCohort(ctx, 2025, 2026)
	if err != nil {
		t.Fatal(err)
	}
	cls2025, err := a.store.CreateClass(ctx, c2025.ID, store.PhaseG2, "1班", "physics", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	grp2025, err := a.store.CreateTeachingGroup(ctx, c2025.ID, store.PhaseG2, "chinese", "1班语文", "admin", cls2025.ID)
	if err != nil {
		t.Fatal(err)
	}
	a.reloadTeacherDirectory(ctx)
	var zhangID int64
	for _, occ := range a.teacherOccupancy {
		if occ.Name == "张老师" {
			zhangID = occ.TeacherID
			break
		}
	}
	if zhangID == 0 {
		t.Fatal("missing 张老师")
	}
	if _, err := a.store.AssignTeacherToGroup(ctx, zhangID, grp2025.ID, "primary"); err != nil {
		t.Fatal(err)
	}

	a.reloadCohorts(ctx)
	a.page = pageCohorts
	a.openCohortDetail(cohortID)
	tt := newChineseTester(t, a.view, 1280, 800)

	// 验证年级详情 4 个页签（合并班级管理后）与快照。
	for _, tab := range []string{
		locales.CohortTabOverview(),
		locales.CohortTabClasses(),
		locales.CohortTabStudents(),
		locales.CohortTabExams(),
	} {
		if !tt.HasText(tab) {
			t.Fatalf("missing cohort detail tab %q in %q", tab, tt.Texts())
		}
	}
	captureDualSnapshot(t, tt, "view_cohort_detail_populated")

	// 打开升级流转弹窗（模式 A 原班直升到高二）。
	if err := tt.Click(locales.CohortPromoteAction()); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if !a.promoteOpen {
		t.Fatal("promote modal did not open")
	}
	captureDualSnapshot(t, tt, "modal_promote_cohort")

	if err := tt.Click(locales.CohortPromoteConfirm()); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if a.promoteOpen || a.selectedCohort() == nil || a.selectedCohort().CurrentPhase != store.PhaseG2 {
		t.Fatalf("promote failed: open=%v cohort=%+v err=%q", a.promoteOpen, a.selectedCohort(), a.promoteError)
	}

	// 切换到「班级管理」页签，点击班级行打开右侧详情抽屉并核验班级继承链历史走势。
	if err := tt.Click(locales.CohortTabClasses()); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	clickedClass := false
	for _, info := range tt.AccessAll() {
		if info.Role == ui.RoleButton && info.Name == a.classes[0].Name && info.Bounds.X > sidebarWidth {
			tt.ClickAt(ui.Point{X: info.Bounds.X + info.Bounds.W/2, Y: info.Bounds.Y + info.Bounds.H/2})
			clickedClass = true
			break
		}
	}
	if !clickedClass {
		t.Fatalf("class row button %q not found in main pane", a.classes[0].Name)
	}
	settleTester(tt)
	if !a.cohortDangerState().classDrawerOpen || len(a.classTrendNodes) < 2 {
		t.Fatalf("class detail drawer did not open with 2 trend nodes: open=%v nodes=%+v", a.cohortDangerState().classDrawerOpen, a.classTrendNodes)
	}
	if err := tt.Click(locales.Close()); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)

	// 回到「概览与周期」继续升级到高三，再执行毕业封存预览并确认：李老师释放回空闲，张老师因兼任 2025 级仍保持跨届/在任。
	if err := tt.Click(locales.CohortTabOverview()); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if err := tt.Click(locales.CohortPromoteAction()); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if err := tt.Click(locales.CohortPromoteConfirm()); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if a.promoteOpen || a.selectedCohort() == nil || a.selectedCohort().CurrentPhase != store.PhaseG3 {
		t.Fatalf("promote to G3 failed: open=%v cohort=%+v err=%q", a.promoteOpen, a.selectedCohort(), a.promoteError)
	}

	if err := tt.Click(locales.CohortGraduateAction()); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if !a.graduateOpen || a.graduatePreview.ReleasedToIdleCount != 1 || a.graduatePreview.StillActiveCrossCohortCount != 1 {
		t.Fatalf("graduate preview unexpected: open=%v pv=%+v", a.graduateOpen, a.graduatePreview)
	}
	for _, want := range []string{
		locales.CohortGraduateImpactStudents(),
		locales.CohortGraduateImpactExams(),
	} {
		if !tt.HasText(want) {
			t.Fatalf("graduate modal missing full label %q in %q", want, tt.Texts())
		}
	}
	captureDualSnapshot(t, tt, "modal_graduate_cohort")

	if err := tt.Click(locales.CohortGraduateIrreversibleCheck()); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if err := tt.Click(locales.CohortGraduateConfirm()); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if a.graduateOpen || a.selectedCohort().CurrentPhase != store.PhaseGraduated {
		t.Fatalf("graduate failed: open=%v phase=%q err=%q", a.graduateOpen, a.selectedCohort().CurrentPhase, a.graduateError)
	}
	if !tt.HasText(locales.CohortArchiveNotice()) {
		t.Fatalf("missing read-only archive notice after graduation: %q", tt.Texts())
	}

	// 验证回到年级列表切换到「已毕业历史届」可见 2026 级。
	if err := tt.Click(locales.Back()); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if a.cohortDetailOpen {
		t.Fatal("cohort detail did not close via back button")
	}
	if err := tt.Click(locales.CohortFilterGraduated()); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if !tt.HasText(a.cohortName(2026)) {
		t.Fatalf("graduated archive missing 2026 cohort: %q", tt.Texts())
	}
}

func TestStage2ATeachersDirectoryFiltersProfileAndSnapshots(t *testing.T) {
	useChineseUI(t)
	aEmpty := newTestApp(t)
	aEmpty.page = pageFaculty
	ttEmpty := newChineseTester(t, aEmpty.view, 1280, 800)
	captureDualSnapshot(t, ttEmpty, "view_teachers_empty")

	a := newChinesePopulatedTestApp(t)
	a.page = pageFaculty
	tt := newChineseTester(t, a.view, 1280, 800)
	captureDualSnapshot(t, tt, "view_teachers_populated")

	// 新建一位空闲教师并验证筛选胶囊与搜索。
	if err := tt.Click(locales.TeachersNewTeacher()); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if !a.newTeacherOpen {
		t.Fatal("new teacher modal did not open")
	}
	a.newTeacherNo = "T99"
	a.newTeacherName = "王老师"
	a.newTeacherSubject = "english"
	clickLastModalButton(t, tt, locales.TeachersNewTeacher())
	settleTester(tt)
	if a.newTeacherOpen || !tt.HasText("王老师") {
		t.Fatalf("created teacher missing: open=%v err=%q texts=%q", a.newTeacherOpen, a.newTeacherError, tt.Texts())
	}

	// 点击「空闲」筛选胶囊仅展示王老师。
	idlePill := fmt.Sprintf(locales.LabelQualifier(), locales.TeachersFilterIdle(), formatInt(1))
	if err := tt.Click(idlePill); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if !tt.HasText("王老师") || tt.HasText("张老师") {
		t.Fatalf("idle filter unexpected: %q", tt.Texts())
	}

	// 点击王老师打开教师执教档案详情页，空闲教师停用直接执行，无需二次弹窗。
	if err := tt.Click("王老师"); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if !a.teacherProfileOpen || !tt.HasText(locales.TeacherProfileActiveDutiesTitle()) {
		t.Fatalf("teacher profile did not open: open=%v texts=%q", a.teacherProfileOpen, tt.Texts())
	}
	if err := tt.Click(locales.TeachersToggleInactive()); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if a.teacherProfile.Occupancy.Status != store.TeacherStatusInactive {
		t.Fatalf("status after deactivate = %q", a.teacherProfile.Occupancy.Status)
	}
	// 恢复在职同样直接执行，无需二次弹窗。
	if err := tt.Click(locales.TeachersToggleActive()); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if a.teacherProfile.Occupancy.Status != store.TeacherStatusIdle {
		t.Fatalf("status after reactivate = %q", a.teacherProfile.Occupancy.Status)
	}
}

func TestStage2AExamHubSubnavSwitching(t *testing.T) {
	a := newPopulatedTestApp(t)
	a.selectedExamID = 0
	a.page = pageExams
	tt := ui.NewTester(a.view, 1280, 800)
	tt.SetLocale("en")
	settleTester(tt)

	// 精简后的 3 段顶栏不再重复展示「数据质量」。
	if _, hasQuality := tt.AccessByRole(ui.RoleRadio, locales.ExamHubTabQuality()); hasQuality {
		t.Fatalf("unexpected duplicated %q tab in examHubSubnav", locales.ExamHubTabQuality())
	}

	wbTab, ok := tt.AccessByRole(ui.RoleRadio, locales.ExamHubTabWorkbench())
	if !ok {
		t.Fatalf("missing subnav tab %q", locales.ExamHubTabWorkbench())
	}
	tt.ClickAt(ui.Point{X: wbTab.Bounds.X + wbTab.Bounds.W/2, Y: wbTab.Bounds.Y + wbTab.Bounds.H/2})
	settleTester(tt)
	if a.page != pageAssessments {
		t.Fatalf("expected pageAssessments, got %q", a.page)
	}
	if err := tt.Click(locales.ExamHubTabAnalysis()); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if a.page != pageAnalysis {
		t.Fatalf("expected pageAnalysis, got %q", a.page)
	}
	if err := tt.Click(locales.ExamHubTabExams()); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if a.page != pageExams {
		t.Fatalf("expected pageExams, got %q", a.page)
	}
}

func TestStage2AWalkingStudentsModalFullCandidates(t *testing.T) {
	useChineseUI(t)
	a := newChinesePopulatedTestApp(t)
	ctx := context.Background()
	cohortID := a.cohorts[0].ID

	// 创建走班教学班，并在学生档案页施加严格搜索过滤与极小分页，使 a.students 仅剩 1 人。
	walkingGrp, err := a.store.CreateTeachingGroup(ctx, cohortID, store.PhaseG1, "japanese", "日语走班1", "walking", 0)
	if err != nil {
		t.Fatal(err)
	}
	allStudents, total, err := a.store.ListStudents(ctx, store.StudentFilter{CohortID: cohortID, Status: "active", PageSize: 200})
	if err != nil || total < 2 {
		t.Fatalf("expected >=2 active students, got total=%d err=%v", total, err)
	}

	a.page = pageCohorts
	a.openCohortDetail(cohortID)
	a.dataQuery = allStudents[0].Name
	a.studentPageSize = 1
	a.reloadSelectedCohort(ctx)
	if len(a.students) > 1 {
		t.Fatalf("expected filtered a.students <= 1, got %d", len(a.students))
	}

	// 打开走班加人弹窗，断言候选名单包含该阶段全部在读学生，不受 a.students 筛选与分页限制。
	a.openWalkingStudentsModal(store.DataTeachingGroup{
		ID:      walkingGrp.ID,
		Name:    walkingGrp.Name,
		Subject: walkingGrp.Subject,
		Kind:    walkingGrp.Kind,
	})
	if len(a.walkingCandidateStudents) != total {
		t.Fatalf("walkingCandidateStudents = %d, want full %d active students", len(a.walkingCandidateStudents), total)
	}
}

func TestCohortGraduateAckGuardAndNewClassAssignable(t *testing.T) {
	useChineseUI(t)
	a := newChinesePopulatedTestApp(t)
	ctx := context.Background()
	cohortID := a.cohorts[0].ID

	// 把年级推进到高三阶段以验证「毕业封存」仅高三可见及勾选保护。
	if _, err := a.store.PromoteCohort(ctx, cohortID, store.PromoteInput{
		ToPhase:             store.PhaseG2,
		ToAcademicYearStart: a.academicYearStart + 1,
		Mode:                store.PromoteDirect,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.store.PromoteCohort(ctx, cohortID, store.PromoteInput{
		ToPhase:             store.PhaseG3,
		ToAcademicYearStart: a.academicYearStart + 2,
		Mode:                store.PromoteDirect,
	}); err != nil {
		t.Fatal(err)
	}
	a.selectedStageID = 0
	a.reloadCohorts(ctx)
	a.page = pageCohorts
	a.openCohortDetail(cohortID)
	tt := newChineseTester(t, a.view, 1280, 800)

	// 在班级页签新建班级，验证自动生成常规教学班且立即可用于任课分配。
	if err := tt.Click(locales.CohortTabClasses()); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if err := tt.Click(locales.CohortNewClass()); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	a.newClassName = "高三(99)班"
	clickLastModalButton(t, tt, locales.CohortNewClass())
	settleTester(tt)
	if a.newClassOpen || !tt.HasText("高三(99)班") {
		t.Fatalf("new class failed: open=%v err=%q texts=%q", a.newClassOpen, a.newClassError, tt.Texts())
	}
	hasGroup := false
	for _, g := range a.teachingGroups {
		if strings.Contains(g.ClassNames, "高三(99)班") {
			hasGroup = true
			break
		}
	}
	if !hasGroup {
		t.Fatalf("expected auto-created admin teaching group for 高三(99)班, got %+v", a.teachingGroups)
	}

	// 回到概览页签打开毕业封存弹窗：未勾选确认不可提交，勾选后可提交。
	if err := tt.Click(locales.CohortTabOverview()); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if err := tt.Click(locales.CohortGraduateAction()); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if !a.graduateOpen || !tt.HasText(locales.CohortGraduateIrreversibleCheck()) {
		t.Fatalf("graduate modal missing irreversible check: open=%v texts=%q", a.graduateOpen, tt.Texts())
	}
	if err := tt.Click(locales.CohortGraduateConfirm()); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if !a.graduateOpen {
		t.Fatal("graduate modal should remain open when ack checkbox is unchecked")
	}
	if err := tt.Click(locales.CohortGraduateIrreversibleCheck()); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if err := tt.Click(locales.CohortGraduateConfirm()); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if a.graduateOpen || a.selectedCohort().CurrentPhase != store.PhaseGraduated {
		t.Fatalf("expected graduated after ack, open=%v phase=%q", a.graduateOpen, a.selectedCohort().CurrentPhase)
	}
}

func clickLastModalButton(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	var target *ui.AccessInfo
	for _, info := range tt.AccessAll() {
		if info.Role == ui.RoleButton && info.Name == label {
			cp := info
			target = &cp
		}
	}
	if target == nil {
		t.Fatalf("button %q not found in %q", label, tt.Texts())
	}
	cx := target.Bounds.X + target.Bounds.W/2
	cy := target.Bounds.Y + target.Bounds.H/2
	tt.ClickAt(ui.Point{X: cx, Y: cy})
}

func TestCohortDetailPhaseSwitcherLimitKPIsAndFourTabs(t *testing.T) {
	useChineseUI(t)
	a := newChinesePopulatedTestApp(t)
	ctx := context.Background()
	cohortID := a.cohorts[0].ID

	if _, err := a.store.PromoteCohort(ctx, cohortID, store.PromoteInput{
		ToPhase:             store.PhaseG2,
		ToAcademicYearStart: a.academicYearStart + 1,
		Mode:                store.PromoteDirect,
	}); err != nil {
		t.Fatal(err)
	}
	a.reloadCohorts(ctx)
	a.page = pageCohorts
	a.openCohortDetail(cohortID)
	tt := newChineseTester(t, a.view, 1280, 800)

	// 1. 年级阶段切换下拉框不得横跨整行，宽度限制在 260px 以内。
	phaseSel, ok := tt.AccessByRole(ui.RolePopUpButton, locales.CohortPhaseSwitcher())
	if !ok {
		t.Fatalf("missing cohort phase switcher %q", locales.CohortPhaseSwitcher())
	}
	if phaseSel.Bounds.W > 261 {
		t.Fatalf("cohort phase switcher too wide: %.1f > 260", phaseSel.Bounds.W)
	}

	// 2. 5 张 KPI 卡片标题完整显示不截断（第 4 张使用简洁的「入口成绩」）。
	for _, want := range []string{
		locales.ReadinessClasses(),
		locales.ReadinessStudents(),
		locales.ReadinessTeachers(),
		locales.AssessmentItemBaseline(),
		locales.CohortTabExams(),
	} {
		if !tt.HasText(want) {
			t.Fatalf("missing full KPI title %q in %q", want, tt.Texts())
		}
	}

	// 3. 切到「历次考试」Tab：无重复的 sectionHeading，主按钮为「新建考试」。
	if err := tt.Click(locales.CohortTabExams()); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	tabCount := 0
	for _, txt := range tt.Texts() {
		if txt == locales.CohortTabExams() {
			tabCount++
		}
	}
	if tabCount != 1 {
		t.Fatalf("expected %q to appear once (only in tabBar), got %d in %q", locales.CohortTabExams(), tabCount, tt.Texts())
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, locales.ExamNew()); !ok {
		t.Fatalf("missing ExamNew button in cohort exams tab")
	}

	// 4. 教师档案列表页：搜索框与右侧「N 条」计数垂直居中对齐。
	a.page = pageFaculty
	ttFac := newChineseTester(t, a.view, 1280, 800)
	searchNode, ok := ttFac.AccessByRole(ui.RoleTextField, locales.DataSearchFaculty())
	if !ok {
		t.Fatalf("missing faculty search field")
	}
	countLabel := fmt.Sprintf(locales.DataRecordCount(), formatInt(len(a.teacherOccupancy)))
	countNode, ok := ttFac.AccessByRole(ui.RoleText, countLabel)
	if !ok {
		t.Fatalf("missing faculty count label %q in %q", countLabel, ttFac.Texts())
	}
	searchMidY := searchNode.Bounds.Y + searchNode.Bounds.H/2
	countMidY := countNode.Bounds.Y + countNode.Bounds.H/2
	if diff := searchMidY - countMidY; diff < -4 || diff > 4 {
		t.Fatalf("faculty count not vertically centered with search field: searchMidY=%.1f countMidY=%.1f", searchMidY, countMidY)
	}
}
