package main

import (
	"context"
	"testing"

	"github.com/egoist/mygo/ui"

	"tally/internal/store"
	"tally/locales"
)

func TestV5ExamWorkspaceDualSnapshotsAndNavigation(t *testing.T) {
	useChineseUI(t)

	// 1. 空态：全部考试台账（无数据时双色快照）。
	aEmpty := newTestApp(t)
	aEmpty.page = pageExams
	aEmpty.selectedExamID = 0
	ttEmpty := newChineseTester(t, aEmpty.view, 1280, 800)
	if !ttEmpty.HasText(locales.ExamsEmpty()) {
		t.Fatalf("expected empty exams state, got %q", ttEmpty.Texts())
	}
	captureDualSnapshot(t, ttEmpty, "v5_exam_ledger_empty")

	// 2. 有数据态：覆盖全部考试（年级胶囊筛选）、数据与核算、成绩单宽表、分数线高密度矩阵、手动录入弹窗与只读考核结果。
	a := newChinesePopulatedTestApp(t)
	a.page = pageExams
	a.selectedExamID = 0
	tt := newChineseTester(t, a.view, 1280, 800)
	if !tt.HasText(locales.ExamListGradeAll()) {
		t.Fatalf("missing grade filter bar on exam ledger: %q", tt.Texts())
	}
	captureDualSnapshot(t, tt, "v5_exam_ledger_populated")

	if len(a.exams) == 0 {
		t.Fatal("populated app missing exams")
	}
	a.selectExamForCohortWithTab(a.exams[0].ID, a.exams[0].Cohorts[0].CohortID, examTabOps)
	tt.SetDark(false)
	settleTester(tt)
	for _, want := range []string{
		locales.SidebarExamSubOps(),
		locales.SidebarExamSubScores(),
		locales.SidebarExamSubCutoffs(),
		locales.SidebarExamSubTargets(),
		locales.SidebarExamSubResults(),
		locales.ExamOpsIntakeTitle(),
		locales.ExamOpsCalcTitle(),
	} {
		if !tt.HasText(want) {
			t.Fatalf("exam ops view missing %q in %q", want, tt.Texts())
		}
	}
	captureDualSnapshot(t, tt, "v5_exam_ops_populated")

	// 切换到「成绩单」宽表
	tt.SetDark(false)
	settleTester(tt)
	if err := tt.Click(locales.SidebarExamSubScores()); err != nil {
		t.Fatalf("click sidebar score sheet: %v", err)
	}
	settleTester(tt)
	if a.examTab != examTabScores {
		t.Fatalf("examTab = %d, want %d", a.examTab, examTabScores)
	}
	for _, col := range []string{locales.ExamScoreSheetColTotal(), locales.ExamScoreSheetColGradeRank(), locales.ExamScoreSheetColClassRank()} {
		if !tt.HasText(col) {
			t.Fatalf("wide score sheet missing column %q in %q", col, tt.Texts())
		}
	}
	captureDualSnapshot(t, tt, "v5_exam_scores_wide_populated")

	// 切换到「分数线」高密度矩阵，并点开「手动录入分数线」弹窗
	tt.SetDark(false)
	settleTester(tt)
	if err := tt.Click(locales.SidebarExamSubCutoffs()); err != nil {
		t.Fatalf("click sidebar cutoffs: %v", err)
	}
	settleTester(tt)
	if a.examTab != examTabCutoffs {
		t.Fatalf("examTab = %d, want %d", a.examTab, examTabCutoffs)
	}
	if !tt.HasText(locales.ExamCutoffTotalRow()) || !tt.HasText(locales.ExamCutoffManualBtn()) {
		t.Fatalf("cutoffs matrix missing total row or manual button: %q", tt.Texts())
	}
	captureDualSnapshot(t, tt, "v5_exam_cutoffs_matrix_populated")

	tt.SetDark(false)
	settleTester(tt)
	if err := tt.Click(locales.ExamCutoffManualBtn()); err != nil {
		t.Fatalf("click manual cutoff modal button: %v", err)
	}
	settleTester(tt)
	if !a.examCutoffModalOpen || !tt.HasText(locales.ExamCutoffModalTitle()) {
		t.Fatalf("cutoff modal failed to open: open=%v texts=%q", a.examCutoffModalOpen, tt.Texts())
	}
	captureDualSnapshot(t, tt, "v5_exam_cutoff_modal_populated")
	a.examCutoffModalOpen = false
	a.bump()
	tt.SetDark(false)
	settleTester(tt)

	// 切换到「考核结果」纯只读视图
	if err := tt.Click(locales.SidebarExamSubResults()); err != nil {
		t.Fatalf("click sidebar results: %v", err)
	}
	settleTester(tt)
	if a.examTab != examTabResults {
		t.Fatalf("examTab = %d, want %d", a.examTab, examTabResults)
	}
	if tt.HasText(locales.ExamImportScores()) || tt.HasText(locales.AssessmentTrial()) {
		t.Fatalf("read-only results view leaked intake/calc actions: %q", tt.Texts())
	}
	captureDualSnapshot(t, tt, "v5_exam_results_readonly_populated")
}

func TestV5NonAssessedTeacherProfileHidesAssessment(t *testing.T) {
	useChineseUI(t)
	a := newTestApp(t)
	ctx := context.Background()
	cohort, err := a.store.CreateCohort(ctx, 2026, 2026)
	if err != nil {
		t.Fatal(err)
	}
	req := store.SchoolRosterImportRequest{
		Data: store.SchoolRosterData{
			Classes: []store.SchoolRosterClass{
				{
					Grade: store.PhaseG1, ClassName: "高一1班", ClassType: "重点", TrackHint: "physics", ElectiveHint: "物化生",
					Assignments: []store.SchoolRosterAssignment{
						{Subject: "music", TeacherName: "林音乐", SourceRow: 2},
						{Subject: "japanese", TeacherName: "佐日语", SourceRow: 2},
					},
					SourceRow: 2,
				},
			},
		},
		Report: store.ImportReport{Path: "roster.xlsx", FileHash: "non-assessed-teacher-ui", RowCount: 1},
	}
	if _, err := a.store.ApplySchoolRosterImport(ctx, 2026, req); err != nil {
		t.Fatal(err)
	}
	a.reloadCohorts(ctx)
	a.reloadTeacherDirectory(ctx)
	var musicTeacherID, jpTeacherID int64
	for _, tch := range a.teacherOccupancy {
		if tch.Name == "林音乐" {
			musicTeacherID = tch.TeacherID
		}
		if tch.Name == "佐日语" {
			jpTeacherID = tch.TeacherID
		}
	}
	if musicTeacherID == 0 || jpTeacherID == 0 || cohort.ID == 0 {
		t.Fatalf("missing teachers music=%d jp=%d", musicTeacherID, jpTeacherID)
	}

	a.page = pageFaculty
	a.openTeacherProfile(musicTeacherID)
	tt := newChineseTester(t, a.view, 1280, 800)
	if !tt.HasText(locales.TeacherProfileNonAssessedHint()) {
		t.Fatalf("music teacher profile missing non-assessed hint: %q", tt.Texts())
	}
	if tt.HasText(locales.TeacherProfileMetricBestScore()) || tt.HasText(locales.TeacherProfileMetricLatestScore()) {
		t.Fatalf("music teacher profile should not show assessment KPI cards: %q", tt.Texts())
	}
	captureDualSnapshot(t, tt, "v5_teacher_profile_non_assessed")

	a.openTeacherProfile(jpTeacherID)
	tt.SetDark(false)
	settleTester(tt)
	if !tt.HasText(locales.TeacherProfileNonAssessedHint()) {
		t.Fatalf("japanese teacher profile missing non-assessed hint: %q", tt.Texts())
	}
	if tt.HasText(locales.TeacherProfileMetricBestScore()) {
		t.Fatalf("japanese teacher profile should not show assessment KPI cards: %q", tt.Texts())
	}
}

func TestV5SettingsDBManagementAndModals(t *testing.T) {
	useChineseUI(t)
	a := newChinesePopulatedTestApp(t)
	a.settingsPageID = "data"
	tt := ui.NewTester(a.settingsView, 900, 700)
	setFixedLocale(t, tt, "zh-Hans")
	settleTester(tt)

	for _, want := range []string{locales.SettingsExportDB(), locales.SettingsImportDB(), locales.SettingsResetDB()} {
		if !tt.HasText(want) {
			t.Fatalf("settings data page missing %q in %q", want, tt.Texts())
		}
	}
	captureDualSnapshot(t, tt, "v5_settings_data_db_tools")

	tt.SetDark(false)
	settleTester(tt)
	if err := tt.Click(locales.SettingsResetDB()); err != nil {
		t.Fatalf("click reset db: %v", err)
	}
	settleTester(tt)
	if !a.resetDBOpen || !tt.HasText(locales.SettingsResetDBConfirmTitle()) {
		t.Fatalf("expected reset db confirm modal open, open=%v texts=%q", a.resetDBOpen, tt.Texts())
	}
	captureDualSnapshot(t, tt, "v5_settings_reset_db_modal")

	a.confirmResetDatabase()
	tt.SetDark(false)
	settleTester(tt)
	if a.resetDBOpen || len(a.cohorts) != 0 {
		t.Fatalf("expected clean state after reset, open=%v cohorts=%d", a.resetDBOpen, len(a.cohorts))
	}
}
