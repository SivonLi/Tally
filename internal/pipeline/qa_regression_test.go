package pipeline_test

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"tally/internal/assessment"
	"tally/internal/pipeline"
	"tally/internal/store"
)

func TestValidationErrorUsesChineseSubjectNameAndPopulatesSubject(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "pipeline_issue.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	cohort, err := st.CreateCohort(ctx, 2025, 2026)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateClass(ctx, cohort.ID, cohort.CurrentPhase, "522", "history", "", nil); err != nil {
		t.Fatal(err)
	}
	teacher, err := st.CreateTeacher(ctx, store.ImportTeacher{Name: "地理老师", Subject: "geography"})
	if err != nil {
		t.Fatal(err)
	}
	stages, err := st.ListCohortStages(ctx, cohort.ID)
	if err != nil || len(stages) == 0 {
		t.Fatalf("stages = %+v, err = %v", stages, err)
	}
	var currentStageID int64
	for _, sg := range stages {
		if sg.GradeLevel == cohort.CurrentPhase {
			currentStageID = sg.ID
			break
		}
	}
	if currentStageID == 0 {
		currentStageID = stages[len(stages)-1].ID
	}
	groups, err := st.ListTeachingGroups(ctx, currentStageID, "")
	if err != nil {
		t.Fatal(err)
	}
	var geoGroupID int64
	for _, g := range groups {
		if g.Subject == "geography" && g.Name == "522" {
			geoGroupID = g.ID
			break
		}
	}
	if geoGroupID == 0 {
		t.Fatalf("missing auto-created geography teaching group for 522: %+v", groups)
	}
	if _, err := st.AssignTeacherToGroup(ctx, teacher.ID, geoGroupID, "primary"); err != nil {
		t.Fatal(err)
	}

	exam, err := st.CreateExam(ctx, store.CreateExamInput{
		AcademicYearStart: 2026, Term: store.ExamTermFirst, ExamType: "midterm",
		Name: "2026-2027学年第一学期期中考试", ExamDate: "2026-11-10", CohortIDs: []int64{cohort.ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.ApplyExamImport(ctx, store.ExamImportRequest{
		ExamID:   exam.ID,
		CohortID: cohort.ID,
		Kind:     store.ExamImportScores,
		Data: store.ImportData{
			Students: []store.ImportStudent{
				{
					StudentNo: "S001", Name: "张三", ClassName: "522", Track: "history",
					Scores: map[string]float64{"geography": 82},
				},
			},
		},
		Report: store.ImportReport{FileHash: "hash-geo-1", Path: "scores.xlsx"},
	}); err != nil {
		t.Fatal(err)
	}
	ec, err := st.GetExamCohort(ctx, exam.ID, cohort.ID)
	if err != nil {
		t.Fatal(err)
	}
	asmt, err := st.AssessmentForExamCohort(ctx, ec.ID)
	if err != nil {
		t.Fatal(err)
	}

	_, _, _, _, err = pipeline.BuildAssessmentInput(ctx, st, asmt.ID, assessment.DefaultConfig())
	var valErr *pipeline.ValidationError
	if !errors.As(err, &valErr) {
		t.Fatalf("expected *pipeline.ValidationError, got %v", err)
	}
	found := false
	for _, iss := range valErr.Issues {
		if iss.Kind == "missing_grade_baseline" {
			found = true
			if iss.Subject != "geography" {
				t.Fatalf("issue.Subject = %q, want geography", iss.Subject)
			}
			if strings.Contains(iss.Message, "geography") || !strings.Contains(iss.Message, "地理") {
				t.Fatalf("expected Chinese subject name in message, got %q", iss.Message)
			}
		}
	}
	if !found {
		t.Fatalf("expected missing_grade_baseline issue, got %+v", valErr.Issues)
	}
}
