package store_test

import (
	"context"
	"path/filepath"
	"testing"

	"tally/internal/store"
)

func TestAssignmentImportHeadTeachersAndUndo(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "head_teachers.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	cohort, err := st.CreateCohort(ctx, 2025, 2026)
	if err != nil {
		t.Fatal(err)
	}
	stages, err := st.ListCohortStages(ctx, cohort.ID)
	if err != nil || len(stages) == 0 {
		t.Fatalf("stages = %+v, err = %v", stages, err)
	}
	stageID := stages[0].ID

	req := store.StageImportRequest{
		Kind: "assignments",
		Data: store.ImportData{
			Classes: []string{"522", "531"},
			Assignments: []store.ImportAssignment{
				{ClassName: "522", Subject: "chinese", TeacherName: "王丽", SourceSheet: "任课", SourceRow: 2},
				{ClassName: "531", Subject: "math", TeacherName: "陈凯", SourceSheet: "任课", SourceRow: 3},
			},
			HeadTeachers: []store.ImportHeadTeacher{
				{ClassName: "522", TeacherName: "赵维峰", SourceSheet: "任课", SourceRow: 2},
				{ClassName: "531", TeacherName: "陈凯", SubjectHint: "math", SourceSheet: "任课", SourceRow: 3},
			},
		},
		Report: store.ImportReport{FileHash: "hash-ht-1", Path: "assignments.xlsx"},
	}

	preview, err := st.ValidateStageImport(ctx, cohort.ID, stageID, req)
	if err != nil {
		t.Fatal(err)
	}
	if preview.Blocking != 0 {
		t.Fatalf("unexpected blocking issues: %+v", preview.Issues)
	}
	if preview.New != 4 {
		t.Fatalf("preview.New = %d, want 4 (2 assignments + 2 head teachers)", preview.New)
	}

	if _, err := st.ApplyStageImport(ctx, cohort.ID, stageID, req); err != nil {
		t.Fatal(err)
	}

	classes, err := st.ListClasses(ctx, cohort.ID, stageID)
	if err != nil {
		t.Fatal(err)
	}
	headByClass := map[string]string{}
	for _, cls := range classes {
		headByClass[cls.Name] = cls.HeadTeacher
	}
	if headByClass["522"] != "赵维峰" || headByClass["531"] != "陈凯" {
		t.Fatalf("head teachers after import = %+v, want 522=赵维峰, 531=陈凯", headByClass)
	}

	// 撤销本次导入后，班主任任期应随之一并清空。
	runs, err := st.ListImportRuns(ctx, stageID)
	if err != nil || len(runs) == 0 {
		t.Fatalf("runs = %+v, err = %v", runs, err)
	}
	if err := st.UndoImportRun(ctx, runs[0].ID); err != nil {
		t.Fatalf("undo import run: %v", err)
	}
	classesAfterUndo, err := st.ListClasses(ctx, cohort.ID, stageID)
	if err != nil {
		t.Fatal(err)
	}
	for _, cls := range classesAfterUndo {
		if cls.HeadTeacher != "" {
			t.Fatalf("expected head teacher cleared after undo, got %+v", cls)
		}
	}
}

func TestCopyAssessmentTargetsCrossPhaseMapsOnlyTargetClasses(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "copy_targets.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	cohort, err := st.CreateCohort(ctx, 2024, 2025)
	if err != nil {
		t.Fatal(err)
	}
	// 高二只有 2 个班：522、531
	c522G2, err := st.CreateClass(ctx, cohort.ID, store.PhaseG2, "522", "physics", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	c531G2, err := st.CreateClass(ctx, cohort.ID, store.PhaseG2, "531", "history", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	// 高三有 3 个班：522（延续）、531（延续）、599（高三新增）
	if _, err := st.PromoteCohort(ctx, cohort.ID, store.PromoteInput{
		ToPhase:             store.PhaseG3,
		ToAcademicYearStart: 2026,
		Mode:                store.PromoteDirect,
	}); err != nil {
		t.Fatal(err)
	}
	c599G3, err := st.CreateClass(ctx, cohort.ID, store.PhaseG3, "599", "physics", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	g3Classes, err := st.ListClassesForPeriod(ctx, cohort.ID, store.PhaseG3, "")
	if err != nil {
		t.Fatal(err)
	}
	g3ByName := map[string]int64{}
	for _, cls := range g3Classes {
		g3ByName[cls.Name] = cls.ID
	}

	g3Exam, err := st.CreateExam(ctx, store.CreateExamInput{
		AcademicYearStart: 2026, Term: store.ExamTermFirst, ExamType: "midterm",
		Name: "2026-2027学年第一学期期中考试", ExamDate: "2026-11-10", CohortIDs: []int64{cohort.ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	g3EC, err := st.GetExamCohort(ctx, g3Exam.ID, cohort.ID)
	if err != nil {
		t.Fatal(err)
	}
	g3Assessment, err := st.AssessmentForExamCohort(ctx, g3EC.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetClassTarget(ctx, g3Assessment.ID, g3ByName["522"], "undergraduate", 10); err != nil {
		t.Fatal(err)
	}
	if err := st.SetClassTarget(ctx, g3Assessment.ID, g3ByName["531"], "undergraduate", 20); err != nil {
		t.Fatal(err)
	}
	if err := st.SetClassTarget(ctx, g3Assessment.ID, c599G3.ID, "undergraduate", 30); err != nil {
		t.Fatal(err)
	}

	// 高二历史考试（处于 PhaseG2，仅 2 个班）从高三复制目标：应只映射 522/531 到高二班级 ID，忽略 599。
	g2Exam, err := st.CreateExam(ctx, store.CreateExamInput{
		AcademicYearStart: 2025, Term: store.ExamTermFirst, ExamType: "midterm",
		Name: "2025-2026学年第一学期期中考试", ExamDate: "2025-11-10", CohortIDs: []int64{cohort.ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	g2EC, err := st.GetExamCohort(ctx, g2Exam.ID, cohort.ID)
	if err != nil {
		t.Fatal(err)
	}
	g2Assessment, err := st.AssessmentForExamCohort(ctx, g2EC.ID)
	if err != nil {
		t.Fatal(err)
	}

	copied, err := st.CopyAssessmentTargets(ctx, g3Assessment.ID, g2Assessment.ID)
	if err != nil {
		t.Fatal(err)
	}
	if copied != 2 {
		t.Fatalf("copied = %d, want 2 (only 522 and 531 belong to g2)", copied)
	}
	g2Targets, err := st.ListClassTargets(ctx, g2Assessment.ID)
	if err != nil {
		t.Fatal(err)
	}
	gotByClass := map[int64]float64{}
	for _, tg := range g2Targets {
		gotByClass[tg.ClassID] = tg.Target
	}
	if len(gotByClass) != 2 || gotByClass[c522G2.ID] != 10 || gotByClass[c531G2.ID] != 20 {
		t.Fatalf("g2 targets = %+v, want c522G2(%d)=10, c531G2(%d)=20", gotByClass, c522G2.ID, c531G2.ID)
	}
}
