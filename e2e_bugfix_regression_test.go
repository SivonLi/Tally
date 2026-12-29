package main

import (
	"context"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"tally/internal/importer"
	"tally/internal/store"
	"tally/locales"
)

func TestE2EBugfixCohortPeriodDefaultsToActiveAndClearsDataMessage(t *testing.T) {
	useChineseUI(t)
	a := newTestApp(t)
	ctx := context.Background()

	c2026, err := a.store.CreateCohort(ctx, 2026, 2026)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.store.SplitCohortPhase(ctx, c2026.ID, store.SplitPhaseInput{Label: "分科后"}); err != nil {
		t.Fatal(err)
	}
	a.reloadCohorts(ctx)

	a.dataMessage = "导入已经撤销。"
	a.openCohortDetail(c2026.ID)
	if a.dataMessage != "" {
		t.Fatalf("expected dataMessage to clear on cohort switch, got %q", a.dataMessage)
	}
	if a.selectedRosterKey != store.RosterKeyPostSplit {
		t.Fatalf("expected active post_split selected by default, got %q", a.selectedRosterKey)
	}

	// 用户显式切回分科前（""）后，刷新应保留用户的显式选择。
	a.selectedRosterKey = store.RosterKeyDefault
	a.selectedRosterKeyExplicit = true
	a.reloadSelectedCohort(ctx)
	if a.selectedRosterKey != store.RosterKeyDefault {
		t.Fatalf("expected explicit pre-split rosterKey to persist, got %q", a.selectedRosterKey)
	}

	// 切换主页面时也应清除残留的 dataMessage。
	a.dataMessage = "导入已经撤销。"
	a.navigateTo(pageFaculty)
	if a.dataMessage != "" {
		t.Fatalf("expected dataMessage to clear on navigateTo, got %q", a.dataMessage)
	}
}

func TestE2EBugfixCreateExamRefreshesCohortExams(t *testing.T) {
	useChineseUI(t)
	a := newChinesePopulatedTestApp(t)
	ctx := context.Background()

	cohort := a.selectedCohort()
	if cohort == nil {
		t.Fatal("expected selected cohort")
	}
	beforeCount := len(a.cohortExams)

	a.openNewExam()
	a.newExamType = 1 // 期末
	a.newExamCohorts = map[int64]bool{cohort.ID: true}
	a.createExam()
	if a.examError != "" {
		t.Fatalf("createExam failed: %s", a.examError)
	}
	if len(a.cohortExams) != beforeCount+1 {
		t.Fatalf("expected cohortExams to refresh from %d to %d, got %d", beforeCount, beforeCount+1, len(a.cohortExams))
	}
	_ = ctx
}

func TestE2EBugfixTrackCommonLocalizationAndCutoffAutoSelect(t *testing.T) {
	useChineseUI(t)
	a := newChinesePopulatedTestApp(t)
	if got := a.trackName("common", "common"); got != "未分科" {
		t.Fatalf("expected zh-Hans trackName(common) = 未分科, got %q", got)
	}
	a.examTierCutoffs = []store.ExamTierCutoff{
		{TierKey: "undergraduate", Track: "common", Cutoff: 500},
	}
	a.examSubjectCutoffs = nil
	a.examCutoffTrack = "physics"
	a.syncExamCutoffTrack()
	if a.examCutoffTrack != "common" {
		t.Fatalf("expected syncExamCutoffTrack to auto-select common, got %q", a.examCutoffTrack)
	}

	// 切到分科考试（仅含物理/历史线）时自动切回物理类，不停留在空 common。
	a.examTierCutoffs = []store.ExamTierCutoff{
		{TierKey: "undergraduate", Track: "physics", Cutoff: 365},
	}
	a.syncExamCutoffTrack()
	if a.examCutoffTrack != "physics" {
		t.Fatalf("expected syncExamCutoffTrack to switch back to physics, got %q", a.examCutoffTrack)
	}

	// 校验英文文案。
	setFixedLocale(t, nil, "en")
	if got := a.trackName("common", "common"); got != "Unsplit" {
		t.Fatalf("expected en trackName(common) = Unsplit, got %q", got)
	}
	if !strings.Contains(locales.ExamFullMarksSettingsHint(), "Subjects") {
		t.Fatalf("expected English full-marks hint to reference Subjects, got %q", locales.ExamFullMarksSettingsHint())
	}
	if locales.ImportModalHistoryEmpty() == locales.ImportsEmpty() {
		t.Fatalf("expected distinct importModalHistoryEmpty subtitle in en")
	}
}

func TestE2EBugfixNewExamModalFiltersUnenrolledAndUsesExamYearPhase(t *testing.T) {
	useChineseUI(t)
	a := newTestApp(t)
	ctx := context.Background()
	if _, err := a.store.CreateCohort(ctx, 2026, 2026); err != nil {
		t.Fatal(err)
	}
	if _, err := a.store.CreateCohort(ctx, 2025, 2026); err != nil {
		t.Fatal(err)
	}
	a.reloadCohorts(ctx)

	a.openNewExam()
	a.newExamYear = 2025 // 2025 学年：2026级尚未入学，2025级为高一，2024级为高二。

	tt := ui.NewTester(a.view, 1280, 800)
	tt.SetLocale("zh-Hans")
	settleTester(tt)

	joined := strings.Join(tt.Texts(), "\n")
	modalSection := joined
	if idx := strings.Index(joined, "参加的级"); idx >= 0 {
		modalSection = joined[idx:]
	}
	if strings.Contains(modalSection, "2026级") {
		t.Fatalf("expected 2026级 hidden in modal when creating 2025 academic year exam, modal=%q", modalSection)
	}
	if !strings.Contains(modalSection, "高一 · 2025级") {
		t.Fatalf("expected 2025级 labeled as 高一 · 2025级 in 2025 academic year, modal=%q", modalSection)
	}
}

func TestE2EBugfixImportModalTitleAndTypoWarningCopy(t *testing.T) {
	useChineseUI(t)
	a := newChinesePopulatedTestApp(t)
	ctx := context.Background()

	c2025, err := a.store.CreateCohort(ctx, 2025, 2026) // 当前高二 g2
	if err != nil {
		t.Fatal(err)
	}
	a.reloadCohorts(ctx)
	a.openCohortDetail(c2025.ID)
	// 切换到历史阶段 高一（2025-2026）。
	a.selectedStageID = store.EncodeStageID(c2025.ID, store.PhaseG1)
	a.reloadSelectedCohort(ctx)

	a.importCenterState().modalKind = importer.KindStudents
	title := a.importModalTitle()
	if !strings.Contains(title, "高一") || !strings.Contains(title, "2025-2026") {
		t.Fatalf("expected historical stage in importModalTitle, got %q", title)
	}

	// 单年级任课导入的疑似错字文案不应提示「请在上方确认是否合并」。
	issue := store.ImportIssue{Code: "head_teacher_typo_candidate", Args: []string{"518", "张维峰", "语文", "张维锋"}}
	a.importWizard = &importWizardState{Kind: importer.KindAssignments}
	singleMsg := a.importIssueText(issue)
	if strings.Contains(singleMsg, "上方") {
		t.Fatalf("single-grade assignment typo message should not reference merge card above: %q", singleMsg)
	}
	a.importWizard = &importWizardState{Kind: importer.KindSchoolRoster}
	schoolMsg := a.importIssueText(issue)
	if !strings.Contains(schoolMsg, "上方") {
		t.Fatalf("school-roster typo message should reference merge card above: %q", schoolMsg)
	}

	// 文案核对（中文）。
	if !strings.Contains(locales.ExamFullMarksSettingsHint(), "设置 → 学科") {
		t.Fatalf("expected zh-Hans full-marks hint to reference 设置 → 学科, got %q", locales.ExamFullMarksSettingsHint())
	}
	if locales.ImportModalHistoryEmpty() == locales.ImportsEmpty() {
		t.Fatalf("expected distinct importModalHistoryEmpty subtitle in zh-Hans")
	}
}

func TestE2EBugfixSettingsResetTransientModals(t *testing.T) {
	useChineseUI(t)
	a := newTestApp(t)
	a.settingsPageID = "data"
	a.resetDBOpen = true
	a.restoreOpen = true
	a.importDBOpen = true
	a.settingsGuardOpen = true
	a.syncConflictOpen = true
	a.syncUploadConflictOpen = true
	a.aboutInstallConfirmOpen = true
	a.settingsPendingTab = "sync"
	a.settingsPendingClose = true

	a.resetSettingsTransientModals()
	if a.resetDBOpen || a.restoreOpen || a.importDBOpen || a.settingsGuardOpen ||
		a.syncConflictOpen || a.syncUploadConflictOpen || a.aboutInstallConfirmOpen ||
		a.settingsPendingTab != "" || a.settingsPendingClose {
		t.Fatalf("expected all settings transient modal states to be cleared")
	}

	tt := ui.NewTester(a.settingsView, 800, 680)
	tt.SetLocale("zh-Hans")
	settleTester(tt)
	if strings.Contains(strings.Join(tt.Texts(), "\n"), locales.SettingsResetDBConfirmTitle()) {
		t.Fatalf("expected reset modal not rendered after resetSettingsTransientModals")
	}
}
