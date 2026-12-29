//go:build integration

package pipeline_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"tally/internal/importer"
	"tally/internal/pipeline"
	"tally/internal/store"
)

func resolveTestData2026Dir(t *testing.T) string {
	t.Helper()
	var candidates []string
	if wd, err := os.Getwd(); err == nil {
		cur := wd
		for i := 0; i < 6; i++ {
			candidates = append(candidates, filepath.Join(cur, "private-data", "test-data"))
			parent := filepath.Dir(cur)
			if parent == cur {
				break
			}
			cur = parent
		}
	}
	if out, err := exec.Command("git", "rev-parse", "--git-common-dir").Output(); err == nil {
		commonDir := strings.TrimSpace(string(out))
		if commonDir != "" {
			if !filepath.IsAbs(commonDir) {
				if abs, err := filepath.Abs(commonDir); err == nil {
					commonDir = abs
				}
			}
			candidates = append(candidates, filepath.Join(filepath.Dir(commonDir), "private-data", "test-data"))
		}
	}
	for _, dir := range candidates {
		if info, err := os.Stat(dir); err == nil && info.IsDir() {
			return dir
		}
	}
	t.Skip("private-data/test-data directory not found; skipping 2026 real-data integration test")
	return ""
}

func findFileByPrefixAndContains(t *testing.T, dir, prefix, contains string) string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read dir %s: %v", dir, err)
	}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "~$") {
			continue
		}
		if !strings.HasSuffix(strings.ToLower(name), ".xlsx") {
			continue
		}
		if prefix != "" && !strings.HasPrefix(name, prefix) {
			continue
		}
		if contains != "" && !strings.Contains(name, contains) {
			continue
		}
		return filepath.Join(dir, name)
	}
	t.Fatalf("no matching xlsx in %s (prefix=%q contains=%q)", dir, prefix, contains)
	return ""
}

func reportForWorkbook(wb *importer.Workbook, rowCount int) store.ImportReport {
	return store.ImportReport{
		Path:          wb.Path,
		FileHash:      wb.FileHash,
		Format:        wb.Format,
		ConvertedPath: wb.ConvertedPath,
		Conversion:    wb.Conversion,
		RowCount:      rowCount,
	}
}

func importGuidedSheet(t *testing.T, path, kind string, subjects []store.Subject, tiers []string) (store.ImportData, store.ImportReport, []store.ImportIssue) {
	t.Helper()
	wb, err := importer.InspectWorkbook(path, importer.Options{})
	if err != nil {
		t.Fatalf("InspectWorkbook %s: %v", filepath.Base(path), err)
	}
	sheet := importer.BestSheet(kind, wb)
	if sheet == "" && len(wb.Tables) > 0 {
		sheet = wb.Tables[0].Sheet
	}
	tbl, ok := wb.Sheet(sheet)
	if !ok {
		t.Fatalf("sheet %q not found in %s", sheet, filepath.Base(path))
	}
	mapping := importer.AutoMappingFor(kind, tbl, subjects, tiers)
	data, issues, err := importer.ParseSheetFor(wb, sheet, kind, mapping, subjects, tiers)
	if err != nil {
		t.Fatalf("ParseSheetFor %s (%s): %v", filepath.Base(path), kind, err)
	}
	return data, reportForWorkbook(wb, len(tbl.Rows)), issues
}

func importRosterFile(t *testing.T, path string, subjects []store.Subject, defaultGrade string) (store.SchoolRosterData, store.ImportReport, []store.ImportIssue) {
	t.Helper()
	wb, err := importer.InspectWorkbook(path, importer.Options{})
	if err != nil {
		t.Fatalf("InspectWorkbook roster %s: %v", filepath.Base(path), err)
	}
	sheet := wb.Tables[0].Sheet
	tbl := wb.Tables[0]
	mapping := importer.AutoMappingFor(importer.KindSchoolRoster, tbl, subjects, nil)
	data, issues, err := importer.ParseSchoolRosterSheet(wb, sheet, mapping, subjects, defaultGrade)
	if err != nil {
		t.Fatalf("ParseSchoolRosterSheet %s: %v", filepath.Base(path), err)
	}
	return data, reportForWorkbook(wb, len(tbl.Rows)), issues
}

func TestReal2026DataAllThreeGradesAndHistoricalBackfill(t *testing.T) {
	root := resolveTestData2026Dir(t)
	ctx := context.Background()
	s := openScenarioStore(t)

	// 系统当前时间为 2026-2027 学年秋季：2024级=高三、2025级=高二、2026级=高一。
	if err := s.SetAcademicYear(ctx, 2026); err != nil {
		t.Fatal(err)
	}
	c2024, err := s.CreateCohort(ctx, 2024, 2026)
	if err != nil {
		t.Fatal(err)
	}
	c2025, err := s.CreateCohort(ctx, 2025, 2026)
	if err != nil {
		t.Fatal(err)
	}
	c2026, err := s.CreateCohort(ctx, 2026, 2026)
	if err != nil {
		t.Fatal(err)
	}
	subjects, err := s.ListSubjects(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defVer, err := s.EnsureDefaultPlan(ctx)
	if err != nil {
		t.Fatal(err)
	}
	tiers := make([]string, 0, len(defVer.Config.Tiers))
	for _, tr := range defVer.Config.Tiers {
		tiers = append(tiers, tr.Key)
	}

	// 1. 先录入 2026 秋季三个年级的任课表、学生中考成绩与 26 秋期中考试，全部用软件正式核算！
	for _, spec := range []struct {
		dir       string
		cohort    store.Cohort
		phase     string
		rosterPre string
		stuPre    string
		scorePre  string
		cutoffPre string
	}{
		{filepath.Join(root, "2024级"), c2024, store.PhaseG3, "06", "00", "08", "09"},
		{filepath.Join(root, "2025级"), c2025, store.PhaseG2, "06", "00", "07", "08"},
		{filepath.Join(root, "2026级"), c2026, store.PhaseG1, "01", "00", "02", "03"},
	} {
		rosterPath := findFileByPrefixAndContains(t, spec.dir, spec.rosterPre, "任课教师")
		rData, rRep, rIssues := importRosterFile(t, rosterPath, subjects, "")
		if len(rData.Classes) == 0 || rData.Classes[0].Grade != spec.phase {
			t.Fatalf("%s expected auto-parsed grade %q from spaced header, got %+v", spec.cohort.Name, spec.phase, rData.Classes)
		}
		if rData.SuggestedAcademicYr != 2026 || rData.SuggestedTerm != store.ExamTermFirst {
			t.Logf("%s inferred meta: yr=%d term=%q unsplit=%v", spec.cohort.Name, rData.SuggestedAcademicYr, rData.SuggestedTerm, rData.SuggestedUnsplitHint)
		}
		if _, err := s.ApplySchoolRosterImport(ctx, 2026, store.SchoolRosterImportRequest{
			TargetAcademicYearStart: 2026,
			TargetTerm:              store.ExamTermFirst,
			Data:                    rData, Report: rRep, Issues: rIssues,
		}); err != nil {
			t.Fatalf("%s 26 autumn roster import: %v", spec.cohort.Name, err)
		}

		stuPath := findFileByPrefixAndContains(t, spec.dir, spec.stuPre, "中考")
		sData, sRep, sIssues := importGuidedSheet(t, stuPath, importer.KindStudents, subjects, tiers)
		if _, err := s.ApplyStageImport(ctx, spec.cohort.ID, store.EncodeStageID(spec.cohort.ID, spec.phase), store.StageImportRequest{
			Kind: "students", Data: sData, Report: sRep, Issues: sIssues,
		}); err != nil {
			t.Fatalf("%s students import: %v", spec.cohort.Name, err)
		}

		// 验证基数完整生成（特别是 2026 级分科前 9 科全算）。
		base, err := s.ComputeCohortBaselines(ctx, spec.cohort.ID, spec.phase)
		if err != nil {
			t.Fatalf("%s ComputeCohortBaselines: %v", spec.cohort.Name, err)
		}
		if base.ValidStudents < 800 {
			t.Fatalf("%s expected >=800 valid baseline students, got %d", spec.cohort.Name, base.ValidStudents)
		}
		for _, subj := range []string{"chinese", "math", "english", "physics", "chemistry", "biology", "history", "geography", "politics"} {
			if base.GradeCounts[subj] == 0 {
				t.Fatalf("%s missing baseline count for subject %s", spec.cohort.Name, subj)
			}
		}

		exam, err := s.CreateExam(ctx, store.CreateExamInput{
			AcademicYearStart: 2026, Term: store.ExamTermFirst, ExamType: store.ExamMidterm,
			Name: "2026秋期中-" + spec.cohort.Name, ExamDate: "2026-11-18", CohortIDs: []int64{spec.cohort.ID},
		})
		if err != nil {
			t.Fatalf("%s CreateExam 26 autumn: %v", spec.cohort.Name, err)
		}
		assess, err := s.AssessmentForExamCohort(ctx, exam.Cohorts[0].ID)
		if err != nil {
			t.Fatal(err)
		}

		scorePath := findFileByPrefixAndContains(t, spec.dir, spec.scorePre, "成绩")
		scData, scRep, scIssues := importGuidedSheet(t, scorePath, importer.KindScores, subjects, tiers)
		if _, err := s.ApplyExamImport(ctx, store.ExamImportRequest{
			ExamID: exam.ID, CohortID: spec.cohort.ID, Kind: store.ExamImportScores,
			Data: scData, Report: scRep, Issues: scIssues,
		}); err != nil {
			t.Fatalf("%s 26 autumn scores import: %v", spec.cohort.Name, err)
		}
		_, totalAfterScores, err := s.ListStudents(ctx, store.StudentFilter{CohortID: spec.cohort.ID})
		if err != nil {
			t.Fatal(err)
		}
		if totalAfterScores > base.TotalStudents+30 {
			t.Fatalf("%s exam score import duplicated students! before=%d after=%d", spec.cohort.Name, base.TotalStudents, totalAfterScores)
		}

		cutoffPath := findFileByPrefixAndContains(t, spec.dir, spec.cutoffPre, "分数线")
		cData, cRep, cIssues := importGuidedSheet(t, cutoffPath, importer.KindCutoffs, subjects, tiers)
		if _, err := s.ApplyExamImport(ctx, store.ExamImportRequest{
			ExamID: exam.ID, CohortID: spec.cohort.ID, Kind: store.ExamImportCutoffs,
			Data: cData, Report: cRep, Issues: cIssues,
		}); err != nil {
			t.Fatalf("%s 26 autumn cutoffs import: %v", spec.cohort.Name, err)
		}

		if _, err := s.ApplyGeneratedTargets(ctx, assess.ID, store.DefaultTargetGenRule()); err != nil {
			t.Fatalf("%s ApplyGeneratedTargets: %v", spec.cohort.Name, err)
		}
		calcRes, err := pipeline.CalculateAssessment(ctx, s, assess.ID, defVer.ID)
		if err != nil {
			t.Fatalf("%s 26 autumn CalculateAssessment: %v", spec.cohort.Name, err)
		}
		if len(calcRes.Rows) < 100 || len(calcRes.Personal) < 50 {
			t.Fatalf("%s unexpected calc size: rows=%d personal=%d", spec.cohort.Name, len(calcRes.Rows), len(calcRes.Personal))
		}
		t.Logf("[PASS] %s 26秋期中: classes=%d validBase=%d rows=%d personal=%d",
			spec.cohort.Name, len(base.Classes), base.ValidStudents, len(calcRes.Rows), len(calcRes.Personal))
	}

	// 2. 在 2026-2027 环境下，逆序补录 2026 春季（2025-2026 春季）2024级（高二期末）与 2025级（高一期中）并用软件重新核算！
	for _, hist := range []struct {
		dir       string
		cohort    store.Cohort
		phase     string
		examType  string
		rosterPre string
		stuPre    string
		scorePre  string
		cutoffPre string
		hasGrade  bool
	}{
		{filepath.Join(root, "2024级"), c2024, store.PhaseG2, store.ExamFinal, "01", "00", "04", "05", true},
		{filepath.Join(root, "2025级"), c2025, store.PhaseG1, store.ExamMidterm, "01", "00", "02", "03", false},
	} {
		rosterPath := findFileByPrefixAndContains(t, hist.dir, hist.rosterPre, "任课教师")
		defGrade := hist.phase
		if hist.hasGrade {
			defGrade = ""
		}
		rData, rRep, rIssues := importRosterFile(t, rosterPath, subjects, defGrade)
		if len(rData.Classes) == 0 || rData.Classes[0].Grade != hist.phase {
			t.Fatalf("%s historical expected grade %q, got %+v", hist.cohort.Name, hist.phase, rData.Classes)
		}
		if _, err := s.ApplySchoolRosterImport(ctx, 2026, store.SchoolRosterImportRequest{
			TargetAcademicYearStart: 2025,
			TargetTerm:              store.ExamTermSecond,
			Data:                    rData, Report: rRep, Issues: rIssues,
		}); err != nil {
			t.Fatalf("%s 26 spring roster backfill: %v", hist.cohort.Name, err)
		}

		stuPath := findFileByPrefixAndContains(t, hist.dir, hist.stuPre, "中考")
		sData, sRep, sIssues := importGuidedSheet(t, stuPath, importer.KindStudents, subjects, tiers)
		// 避免与 26 秋同文件哈希冲突（真实导入场景中用户也可按不同阶段补录，这里为历史阶段加独立哈希标记）。
		sRep.FileHash = sRep.FileHash + "-hist-" + hist.phase
		if _, err := s.ApplyStageImport(ctx, hist.cohort.ID, store.EncodeStageID(hist.cohort.ID, hist.phase), store.StageImportRequest{
			Kind: "students", HistoricalBackfill: true, Data: sData, Report: sRep, Issues: sIssues,
		}); err != nil {
			t.Fatalf("%s 26 spring students backfill: %v", hist.cohort.Name, err)
		}

		exam, err := s.CreateExam(ctx, store.CreateExamInput{
			AcademicYearStart: 2025, Term: store.ExamTermSecond, ExamType: hist.examType,
			Name: "2026春历史补录-" + hist.cohort.Name, ExamDate: "2026-07-08", CohortIDs: []int64{hist.cohort.ID},
		})
		if err != nil {
			t.Fatalf("%s CreateExam 26 spring: %v", hist.cohort.Name, err)
		}
		assess, err := s.AssessmentForExamCohort(ctx, exam.Cohorts[0].ID)
		if err != nil {
			t.Fatal(err)
		}
		scorePath := findFileByPrefixAndContains(t, hist.dir, hist.scorePre, "成绩")
		scData, scRep, scIssues := importGuidedSheet(t, scorePath, importer.KindScores, subjects, tiers)
		if _, err := s.ApplyExamImport(ctx, store.ExamImportRequest{
			ExamID: exam.ID, CohortID: hist.cohort.ID, Kind: store.ExamImportScores,
			Data: scData, Report: scRep, Issues: scIssues,
		}); err != nil {
			t.Fatalf("%s 26 spring scores backfill: %v", hist.cohort.Name, err)
		}
		cutoffPath := findFileByPrefixAndContains(t, hist.dir, hist.cutoffPre, "分数线")
		cData, cRep, cIssues := importGuidedSheet(t, cutoffPath, importer.KindCutoffs, subjects, tiers)
		if _, err := s.ApplyExamImport(ctx, store.ExamImportRequest{
			ExamID: exam.ID, CohortID: hist.cohort.ID, Kind: store.ExamImportCutoffs,
			Data: cData, Report: cRep, Issues: cIssues,
		}); err != nil {
			t.Fatalf("%s 26 spring cutoffs backfill: %v", hist.cohort.Name, err)
		}
		if _, err := s.ApplyGeneratedTargets(ctx, assess.ID, store.DefaultTargetGenRule()); err != nil {
			t.Fatalf("%s 26 spring ApplyGeneratedTargets: %v", hist.cohort.Name, err)
		}
		calcRes, err := pipeline.CalculateAssessment(ctx, s, assess.ID, defVer.ID)
		if err != nil {
			t.Fatalf("%s 26 spring historical CalculateAssessment: %v", hist.cohort.Name, err)
		}
		if len(calcRes.Rows) < 100 || len(calcRes.Personal) < 50 {
			t.Fatalf("%s 26 spring unexpected calc size: rows=%d personal=%d", hist.cohort.Name, len(calcRes.Rows), len(calcRes.Personal))
		}
		t.Logf("[PASS] %s 26春历史补录(%s): rows=%d personal=%d", hist.cohort.Name, hist.phase, len(calcRes.Rows), len(calcRes.Personal))
	}
}
