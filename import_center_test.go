package main

import (
	"context"
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"

	"tally/internal/importer"
	"tally/internal/store"
	"tally/locales"
)

func TestImportCenterMultiSheetDetectAndChecklist(t *testing.T) {
	a := newTestApp(t)
	addCohort(t, a, 2026)
	a.page = pageImports
	a.importCenterTab = 0

	tt := ui.NewTester(a.view, 1280, 800)
	tt.SetLocale("en")
	settleTester(tt)

	// 1. 拖入/加载多工作表工作簿后，自动识别各工作表类型与必填列状态，并支持一键进入列映射。
	a.loadImportCenterWorkbook(guidedImportWorkbook(t))
	settleTester(tt)
	if len(a.importCenterSheets) < 2 {
		t.Fatalf("expected multi-sheet classifications, got %+v", a.importCenterSheets)
	}
	if !tt.HasText("学生名单") || !tt.HasText("任课关系") || !tt.HasText("2 rows") {
		t.Fatalf("missing detected sheet info in %q", tt.Texts())
	}
	if err := tt.Click(locales.ImportCenterGoImport() + " 学生名单"); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if a.importWizard == nil || a.importWizard.Kind != importer.KindStudents ||
		a.importWizard.Step != wizardStepMapping || a.importWizard.Sheet != "学生名单" {
		t.Fatalf("wizard after detected sheet click = %+v", a.importWizard)
	}
	a.closeImportWizard()
	settleTester(tt)

	// 2. 切换到「导入记录」页签（tab 1），展示历史导入列表。
	if err := tt.Click(locales.ImportCenterTabHistory()); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if a.importCenterTab != 1 {
		t.Fatalf("history tab not active: tab=%d texts=%q", a.importCenterTab, tt.Texts())
	}
}

func TestImportCenterExamImportUndoAndReturnToOrigin(t *testing.T) {
	a := newTestApp(t)
	addCohort(t, a, 2026)
	seedStageData(t, a)
	ctx := context.Background()
	cohort := a.selectedCohort()

	// 1. 从「年级档案 -> 学生名册」点击导入按钮 -> 跳转到独立「数据导入」页并携带返回上下文 -> 导入完成后点击「完成并返回」回到年级档案。
	a.openCohortDetail(cohort.ID)
	a.cohortDetailTab = 2
	a.page = pageCohorts
	tt := ui.NewTester(a.view, 1280, 800)
	tt.SetLocale("en")
	settleTester(tt)

	if err := tt.Click(locales.ImportStudents()); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if a.page != pageCohorts || !a.importModalOpen() || !a.importWizardActive() || a.importReturn == nil || a.importReturn.Page != pageCohorts {
		t.Fatalf("Import students did not open import modal in-place: page=%q modal=%v ret=%+v", a.page, a.importModalOpen(), a.importReturn)
	}
	a.loadWizardFile(a.importWizard, guidedImportWorkbook(t))
	a.wizardValidate()
	a.wizardApply()
	settleTester(tt)
	if a.importWizard == nil || a.importWizard.Step != wizardStepResult {
		t.Fatalf("wizard did not complete: %+v", a.importWizard)
	}
	doneRet := fmt.Sprintf(locales.ImportCenterDoneReturn(), locales.NavCohorts())
	if err := tt.Click(doneRet); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if a.page != pageCohorts || a.importModalOpen() || a.importWizardActive() || a.importReturn != nil {
		t.Fatalf("Done & return did not close modal and stay on cohorts page: page=%q modal=%v active=%v ret=%+v",
			a.page, a.importModalOpen(), a.importWizardActive(), a.importReturn)
	}

	// 2. 创建考试并导入分数线 -> 在「数据导入 -> 导入记录」查看详情并安全确认撤销该考试类导入。
	exam, err := a.store.CreateExam(ctx, store.CreateExamInput{
		AcademicYearStart: 2026, Term: store.ExamTermFirst, ExamType: store.ExamMidterm,
		Name: "期中考试", ExamDate: "2026-11-10", CohortIDs: []int64{cohort.ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.store.ApplyExamImport(ctx, store.ExamImportRequest{
		ExamID: exam.ID, CohortID: cohort.ID, Kind: store.ExamImportCutoffs,
		Data: store.ImportData{
			SubjectCutoffs: []store.ImportSubjectCutoff{{Subject: "chinese", Track: "physics", Value: 98}},
		},
		Report: store.ImportReport{
			FileHash: "exam-cutoff-undo-ui-1", Path: "cutoffs.xlsx", RowCount: 1,
			Sheets: []store.ImportSheet{{Name: "分数线", Role: "cutoffs", HeaderRow: 1, Rows: 1}},
		},
	}); err != nil {
		t.Fatal(err)
	}
	a.reloadSelectedCohort(ctx)
	a.page = pageImports
	a.importCenterTab = 1
	a.bump()
	settleTester(tt)

	if !tt.HasText("cutoffs.xlsx") {
		t.Fatalf("workspace import history missing exam import cutoffs.xlsx in %q", tt.Texts())
	}
	if err := tt.Click("Details " + locales.ExamKindCutoffs()); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if a.importDetail == nil || a.importDetail.Run.ScopeType != "exam" {
		t.Fatalf("expected exam import detail, got %+v", a.importDetail)
	}
	if err := tt.Click(locales.ImportUndo()); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if !a.importUndoConfirmOpen {
		t.Fatal("undo confirmation dialog did not open for exam import")
	}
	if err := tt.Click(locales.ImportCenterUndoConfirmAction()); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	cutoffs, err := a.store.ListExamSubjectCutoffs(ctx, exam.ID, cohort.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(cutoffs) != 0 {
		t.Fatalf("expected exam subject cutoffs rolled back to 0, got %+v", cutoffs)
	}
}

func TestImportCenterDualSnapshots(t *testing.T) {
	useChineseUI(t)
	// Empty state (no workspace yet)
	aEmpty := newTestApp(t)
	aEmpty.page = pageImports
	ttEmpty := newChineseTester(t, aEmpty.view, 1280, 800)
	captureDualSnapshot(t, ttEmpty, "view_importcenter_empty")

	// Populated state (workspace with multi-sheet workbook detected)
	aPop := newPopulatedTestApp(t)
	aPop.page = pageImports
	aPop.importCenterTab = 0
	aPop.loadImportCenterWorkbook(guidedImportWorkbook(t))
	ttPop := newChineseTester(t, aPop.view, 1280, 800)
	captureDualSnapshot(t, ttPop, "view_importcenter_populated")
}

func TestImportCenterAutoSelectsCohortAndExamCohortSelector(t *testing.T) {
	a := newTestApp(t)
	addCohort(t, a, 2025)
	addCohort(t, a, 2026)
	c1 := a.cohorts[0]
	c2 := a.cohorts[1]
	ctx := context.Background()
	exam, err := a.store.CreateExam(ctx, store.CreateExamInput{
		AcademicYearStart: 2026, Term: store.ExamTermFirst, ExamType: store.ExamMidterm,
		Name: "联合月考", ExamDate: "2026-10-20", CohortIDs: []int64{c1.ID, c2.ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	a.reloadExams(ctx)

	// 模拟重启未选中年级，进入导入中心应自动选中首个在读年级。
	a.selectedCohortID = ""
	a.selectedStageID = 0
	a.page = pageImports
	a.importCenterTab = 0
	tt := ui.NewTester(a.view, 1280, 800)
	tt.SetLocale("en")
	settleTester(tt)
	if a.selectedCohort() == nil {
		t.Fatal("expected import center to auto-select an active cohort")
	}

	// 切换到考试范围并选择目标年级，验证向导接收对应 ExamCohortID。
	a.importCenterScope = importScopeExam
	a.importCenterExamID = exam.ID
	a.bump()
	settleTester(tt)
	if !tt.HasText(locales.ImportTargetExamCohortLabel()) {
		t.Fatalf("missing exam target cohort label in %q", tt.Texts())
	}
	if err := tt.Click(locales.ImportCenterGoImport() + " " + locales.ExamKindScores()); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	if a.importWizard == nil || a.importWizard.ExamCohortID == 0 {
		t.Fatalf("expected wizard with ExamCohortID, got %+v", a.importWizard)
	}
}

func TestImportCenterTabBarAndZeroScopeJump(t *testing.T) {
	useChineseUI(t)
	a := newTestApp(t)
	addCohort(t, a, 2026)
	a.page = pageImports
	a.importCenterTab = 0
	a.importCenterScope = importScopeSchool

	tt := newChineseTester(t, a.view, 1280, 800)

	// 一级 2 标签应为 RoleTab（tabBar），而非分段控制器。
	for _, lbl := range []string{
		locales.ImportCenterTabNew(),
		locales.ImportCenterTabHistory(),
	} {
		if _, ok := tt.AccessByRole(ui.RoleTab, lbl); !ok {
			t.Fatalf("expected RoleTab %q on import center", lbl)
		}
	}

	dropSchool, ok := tt.Find(locales.ImportCenterDropTitle())
	if !ok {
		t.Fatalf("missing drop zone in school scope: %q", tt.Texts())
	}

	// 切换到「单年级数据」，出现年级/阶段选择器后，下方上传区 Y 坐标应保持不变（无 8px 跳动）。
	if err := tt.Click(locales.ImportCenterScopeStage()); err != nil {
		t.Fatal(err)
	}
	settleTester(tt)
	dropStage, ok := tt.Find(locales.ImportCenterDropTitle())
	if !ok {
		t.Fatalf("missing drop zone in stage scope: %q", tt.Texts())
	}
	if dropStage.Y != dropSchool.Y {
		t.Fatalf("drop zone vertical jump on scope switch: school Y=%v stage Y=%v", dropSchool.Y, dropStage.Y)
	}
}

func TestUnifiedImportModalAndLayoutPolish(t *testing.T) {
	useChineseUI(t)

	// 1. 公共数据导入弹窗：无历史记录（空态）与有导入记录+质量分析（有数据态）双色快照 + 页签切换。
	t.Run("unified_import_modal_tabs_and_snapshots", func(t *testing.T) {
		aEmpty := newTestApp(t)
		addCohort(t, aEmpty, 2026)
		co := aEmpty.selectedCohort()
		aEmpty.openSidebarCohort(co.ID)
		aEmpty.cohortDetailTab = 2
		aEmpty.openDataImport(importer.KindStudents, 0, co.ID)
		ttEmpty := newChineseTester(t, aEmpty.view, 1280, 800)
		if !ttEmpty.HasText(locales.ImportCenterTabNew()) || !ttEmpty.HasText(locales.ImportCenterTabHistory()) || !ttEmpty.HasText(locales.ImportModalTabQuality()) {
			t.Fatalf("missing 3 tabs in import modal: %q", ttEmpty.Texts())
		}
		captureDualSnapshot(t, ttEmpty, "modal_import_center_empty")

		// 切换到「导入记录」与「数据质量」空态，且不重新触发弹窗入场动画（零残影闪烁）
		settleTester(ttEmpty)
		if err := ttEmpty.Click(locales.ImportCenterTabHistory()); err != nil {
			t.Fatal(err)
		}
		if ttEmpty.Animating() {
			t.Fatalf("switching tabs inside import modal should not replay dialog enter/exit animation")
		}
		if !ttEmpty.HasText(locales.ImportModalHistoryEmpty()) {
			t.Fatalf("missing empty history state in modal: %q", ttEmpty.Texts())
		}
		if err := ttEmpty.Click(locales.ImportModalTabQuality()); err != nil {
			t.Fatal(err)
		}
		if ttEmpty.Animating() {
			t.Fatalf("switching to quality tab inside import modal should not replay dialog enter/exit animation")
		}
		if !ttEmpty.HasText(locales.ImportModalQualityClean()) {
			t.Fatalf("missing clean quality state in modal: %q", ttEmpty.Texts())
		}

		// 有数据态：导入一次后切入「导入记录」展示记录详情与撤销入口。
		aPop := newPopulatedTestApp(t)
		coPop := aPop.selectedCohort()
		aPop.openSidebarCohort(coPop.ID)
		aPop.cohortDetailTab = 2
		aPop.openDataImport(importer.KindStudents, 0, coPop.ID)
		aPop.importCenterState().modalTab = 1
		aPop.reloadImportModalContext(context.Background())
		aPop.bump()
		ttPop := newChineseTester(t, aPop.view, 1280, 800)
		captureDualSnapshot(t, ttPop, "modal_import_center_populated")
	})

	// 2. 班级列表按物理类 / 历史类双栏并排，窄屏自动回退单栏。
	t.Run("class_list_physics_history_two_col_and_responsive_single_col", func(t *testing.T) {
		a := newPopulatedTestApp(t)
		ctx := context.Background()
		co := a.selectedCohort()
		stage := a.selectedStage()
		for i := 1; i <= 18; i++ {
			if _, err := a.store.CreateClass(ctx, co.ID, stage.GradeLevel, fmt.Sprintf("物理%d班", i), "physics", "", nil); err != nil {
				t.Fatal(err)
			}
		}
		for i := 1; i <= 4; i++ {
			if _, err := a.store.CreateClass(ctx, co.ID, stage.GradeLevel, fmt.Sprintf("历史%d班", i), "history", "", nil); err != nil {
				t.Fatal(err)
			}
		}
		a.reloadSelectedCohort(ctx)
		a.openSidebarCohort(co.ID)
		a.cohortDetailTab = 0

		// 1280×800（内容区 1000px ≥ 820px）：物理类与历史类标题处于同一水平线（双栏），且 18 个班不压盖底部状态栏。
		ttWide := newChineseTester(t, a.view, 1280, 800)
		physBox, okP := ttWide.Find(a.trackName("physics", "物理类"))
		histBox, okH := ttWide.Find(a.trackName("history", "历史类"))
		if !okP || !okH {
			t.Fatalf("missing track group headers: phys=%v hist=%v texts=%q", okP, okH, ttWide.Texts())
		}
		if dy := physBox.Y - histBox.Y; dy < -4 || dy > 4 {
			t.Fatalf("expected side-by-side two-column headers at 1280px, phys.Y=%.1f hist.Y=%.1f", physBox.Y, histBox.Y)
		}
		if histBox.X <= physBox.X+200 {
			t.Fatalf("expected history column to right of physics column, phys.X=%.1f hist.X=%.1f", physBox.X, histBox.X)
		}
		// 校验双栏卡片被约束在底部信息栏上方且物理类卡片可在卡片内独立滚动（防止 18 个班压盖底栏）。
		footerText := fmt.Sprintf("%s · %s 18 · %s 4",
			fmt.Sprintf(locales.CohortClassCountSummary(), formatInt(len(a.classes))),
			a.trackName("physics", "物理类"),
			a.trackName("history", "历史类"),
		)
		footerBox, okFoot := ttWide.Find(footerText)
		if !okFoot {
			t.Fatalf("missing class list footer %q, texts=%q", footerText, ttWide.Texts())
		}
		scrollPt := ui.Point{X: physBox.X + 40, Y: physBox.Y + 80}
		if !ttWide.SurfaceScrollsAt(scrollPt, -120) {
			t.Fatalf("expected physics class card to be scrollable inside bounded height at %+v", scrollPt)
		}
		if cls1, ok := ttWide.Find("物理1班"); !ok {
			t.Fatalf("missing 物理1班 before scroll")
		} else {
			if cls18, ok18 := ttWide.Find("物理18班"); ok18 && cls18.Y < footerBox.Y+footerBox.H && cls18.Y+cls18.H > footerBox.Y {
				t.Fatalf("物理18班 overlaps footer: cls18=%+v footer=%+v", cls18, footerBox)
			}
			ttWide.Scroll(scrollPt, 0, 240)
			ttWide.Frame()
			cls1After, okAfter := ttWide.Find("物理1班")
			footerAfter, okFootAfter := ttWide.Find(footerText)
			if !okFootAfter || footerAfter.Y != footerBox.Y {
				t.Fatalf("footer should stay pinned while card scrolls: before=%.1f after=%.1f ok=%v",
					footerBox.Y, footerAfter.Y, okFootAfter)
			}
			if okAfter && cls1After.Y >= cls1.Y-10 {
				t.Fatalf("expected physics card inner scroll to move 物理1班 upward: before=%.1f after=%.1f",
					cls1.Y, cls1After.Y)
			}
		}

		// 960×640（侧栏收起后若仍宽，改用 820×640 使内容区 < 820px）：自适应退化为单栏（历史类在物理类下方）。
		ttNarrow := newChineseTester(t, a.view, 820, 640)
		physN, okPN := ttNarrow.Find(a.trackName("physics", "物理类"))
		histN, okHN := ttNarrow.Find(a.trackName("history", "历史类"))
		if !okPN || !okHN {
			t.Fatalf("narrow missing track headers: phys=%v hist=%v", okPN, okHN)
		}
		if histN.Y <= physN.Y+20 {
			t.Fatalf("expected single-column stacked headers at narrow width, phys.Y=%.1f hist.Y=%.1f", physN.Y, histN.Y)
		}
	})

	// 3. 成绩单展示 exam_no（当学生档案无 student_no 但导入成绩带考号时不再为空，且无分页栏）。
	t.Run("score_sheet_shows_exam_no_and_no_pagination", func(t *testing.T) {
		a := newTestApp(t)
		ctx := context.Background()
		co, err := a.store.CreateCohort(ctx, 2026, 2026)
		if err != nil {
			t.Fatal(err)
		}
		a.reloadCohorts(ctx)
		if _, err := a.store.CreateClass(ctx, co.ID, store.PhaseG1, "537", "physics", "", nil); err != nil {
			t.Fatal(err)
		}
		if _, err := a.store.CreateStudent(ctx, co.ID, store.ImportStudent{
			StudentNo: "", Name: "冯逸竹", ClassName: "537", Track: "physics",
		}); err != nil {
			t.Fatal(err)
		}
		ex, err := a.store.CreateExam(ctx, store.CreateExamInput{
			AcademicYearStart: 2026, Term: store.ExamTermFirst, ExamType: store.ExamMidterm,
			Name: "2026-2027学年第一学期期中考试", ExamDate: "2026-11-10", CohortIDs: []int64{co.ID},
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := a.store.ApplyExamImport(ctx, store.ExamImportRequest{
			ExamID: ex.ID, CohortID: co.ID, Kind: store.ExamImportScores,
			Data: store.ImportData{Students: []store.ImportStudent{{
				StudentNo: "5429080001", Name: "冯逸竹", ClassName: "537", Track: "physics",
				Scores: map[string]float64{"chinese": 112.0},
			}}},
			Report: store.ImportReport{FileHash: "exam-no-sheet-test", Path: "scores.xlsx", RowCount: 1},
		}); err != nil {
			t.Fatal(err)
		}
		a.reloadExams(ctx)
		a.selectExamForCohortWithTab(ex.ID, co.ID, examTabScores)
		a.page = pageExams
		tt := newChineseTester(t, a.view, 1280, 800)
		if !tt.HasText("5429080001") {
			t.Fatalf("expected exam_no 5429080001 in score sheet, texts=%q", tt.Texts())
		}
		if !tt.HasText(locales.ExamScoreSheetColExamOrStudentNo()) {
			t.Fatalf("missing %q column header in score sheet", locales.ExamScoreSheetColExamOrStudentNo())
		}
		if _, ok := tt.AccessByRole(ui.RoleButton, locales.PaginationNext()); ok {
			t.Fatal("score sheet should not render pagination buttons")
		}
	})
}
