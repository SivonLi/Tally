package store_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/plugins/sqlite"

	"tally/internal/store"
)

func TestSchemaV1IdempotentColumnMigrationAndNonAssessedSubjects(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "legacy_v1.db")

	// Simulate an existing pre-extension Schema v1 database without new columns or the 5 non-assessed subjects.
	rawDB, err := sqlite.Open(ctx, dbPath, sqlite.OpenOptions{})
	if err != nil {
		t.Fatalf("sqlite.Open: %v", err)
	}
	_, err = rawDB.Transaction(ctx, []sqlite.Statement{
		{SQL: `CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY, applied_at TEXT NOT NULL)`},
		{SQL: `INSERT INTO schema_migrations(version, applied_at) VALUES (1, '2026-01-01T00:00:00Z')`},
		{SQL: `CREATE TABLE subjects ("key" TEXT PRIMARY KEY, name TEXT NOT NULL, full_mark REAL NOT NULL, sort_order INTEGER NOT NULL, enabled INTEGER NOT NULL DEFAULT 1)`},
		{SQL: `INSERT INTO subjects("key", name, full_mark, sort_order, enabled) VALUES ('chinese', '语文', 150, 1, 1)`},
		{SQL: `CREATE TABLE teachers (id INTEGER PRIMARY KEY AUTOINCREMENT, teacher_no TEXT NOT NULL DEFAULT '', name TEXT NOT NULL, primary_subject TEXT NOT NULL DEFAULT '', status TEXT NOT NULL DEFAULT 'active', note TEXT NOT NULL DEFAULT '', import_run_id INTEGER, source_sheet TEXT NOT NULL DEFAULT '', source_row INTEGER NOT NULL DEFAULT 0, created_at TEXT NOT NULL, updated_at TEXT NOT NULL)`},
		{SQL: `CREATE TABLE cohorts (id INTEGER PRIMARY KEY AUTOINCREMENT, enrollment_year INTEGER NOT NULL UNIQUE, graduation_year INTEGER NOT NULL, current_phase TEXT NOT NULL, current_academic_year_start INTEGER NOT NULL, graduated_at TEXT, created_at TEXT NOT NULL)`},
		{SQL: `CREATE TABLE classes (id INTEGER PRIMARY KEY AUTOINCREMENT, cohort_id INTEGER NOT NULL, phase TEXT NOT NULL, name TEXT NOT NULL, continued_from_class_id INTEGER, track_hint TEXT NOT NULL DEFAULT '', room TEXT NOT NULL DEFAULT '', status TEXT NOT NULL DEFAULT 'active', import_run_id INTEGER, source_sheet TEXT NOT NULL DEFAULT '', source_row INTEGER NOT NULL DEFAULT 0, created_at TEXT NOT NULL, UNIQUE(cohort_id, phase, name))`},
	})
	if err != nil {
		t.Fatalf("seed old v1 db: %v", err)
	}
	if err := rawDB.Close(); err != nil {
		t.Fatalf("close rawDB: %v", err)
	}

	// Reopen via store.Open: should idempotently add new columns & seed 5 non-assessed subjects.
	s, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("store.Open on pre-extension v1 db: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })

	subjects, err := s.ListSubjects(ctx)
	if err != nil {
		t.Fatalf("ListSubjects: %v", err)
	}
	if len(subjects) != 15 {
		t.Fatalf("expected 15 subjects (10 assessed + 5 non-assessed), got %d: %+v", len(subjects), subjects)
	}
	subMap := map[string]store.Subject{}
	for _, sub := range subjects {
		subMap[sub.Key] = sub
	}
	for _, key := range []string{"chinese", "math", "english", "japanese", "physics", "chemistry", "biology", "history", "politics", "geography"} {
		if !subMap[key].Assessed || !subMap[key].Enabled {
			t.Fatalf("subject %s should be enabled & assessed: %+v", key, subMap[key])
		}
	}
	for _, key := range []string{"music", "pe", "art", "it", "tech"} {
		if subMap[key].Assessed || !subMap[key].Enabled || subMap[key].FullMark != 100 {
			t.Fatalf("subject %s should be enabled, full_mark=100, assessed=false: %+v", key, subMap[key])
		}
	}

	// Verify new teacher & class columns work cleanly.
	teacher, err := s.CreateTeacher(ctx, store.ImportTeacher{
		Name:    "林  青",
		Subject: "",
		Aliases: []string{"林青y"},
	})
	if err != nil {
		t.Fatalf("CreateTeacher(name only): %v", err)
	}
	if teacher.Name != "林青" || len(teacher.Aliases) != 1 || teacher.Aliases[0] != "林青y" {
		t.Fatalf("teacher = %+v", teacher)
	}
	prof, err := s.GetTeacherProfile(ctx, teacher.ID)
	if err != nil {
		t.Fatalf("GetTeacherProfile: %v", err)
	}
	if len(prof.Aliases) != 1 || prof.Aliases[0] != "林青y" || len(prof.Occupancy.Aliases) != 1 {
		t.Fatalf("profile aliases = %+v / %+v", prof.Aliases, prof.Occupancy.Aliases)
	}
}

func TestNormalizeTeacherNameAndClassNameMatchKey(t *testing.T) {
	if got := store.NormalizeTeacherName("  周  明  "); got != "周明" {
		t.Fatalf("NormalizeTeacherName = %q, want 周明", got)
	}
	if got := store.NormalizeTeacherName("陈\u3000岚"); got != "陈岚" {
		t.Fatalf("NormalizeTeacherName full-width = %q, want 陈岚", got)
	}
	if got := store.NormalizeTeacherName("Alex Brown"); got != "Alex Brown" {
		t.Fatalf("NormalizeTeacherName latin = %q, want Alex Brown", got)
	}

	if store.ClassNameMatchKey("503班") != store.ClassNameMatchKey("503") {
		t.Fatalf("503班 vs 503 mismatch: %q vs %q", store.ClassNameMatchKey("503班"), store.ClassNameMatchKey("503"))
	}
	if store.ClassNameMatchKey("（503）班") != store.ClassNameMatchKey("(503)") {
		t.Fatalf("parens mismatch: %q vs %q", store.ClassNameMatchKey("（503）班"), store.ClassNameMatchKey("(503)"))
	}
	if store.ClassNameMatchKey("班") != "班" {
		t.Fatalf("literal 班 should not empty: %q", store.ClassNameMatchKey("班"))
	}
}

func TestClassNameMatchingAcrossImportsPreservesDisplayName(t *testing.T) {
	ctx := context.Background()
	s, cohortID, stageID := stageImportFixture(t)

	// Create class with display name "503班".
	if _, err := s.CreateClass(ctx, cohortID, store.PhaseG1, "503班", "physics", "", nil); err != nil {
		t.Fatalf("CreateClass: %v", err)
	}

	// Import students referencing "503" (without 班) -> should match existing "503班", NOT create duplicate "503".
	if _, err := s.ApplyStageImport(ctx, cohortID, stageID, store.StageImportRequest{
		Kind: "students",
		Data: store.ImportData{
			Students: []store.ImportStudent{
				{StudentNo: "S50301", Name: "甲", ClassName: "503", Track: "physics", SourceRow: 2},
			},
		},
		Report: store.ImportReport{FileHash: "s503", Path: "s.xlsx", RowCount: 1},
	}); err != nil {
		t.Fatalf("ApplyStageImport students: %v", err)
	}

	classes, err := s.ListClasses(ctx, cohortID, stageID)
	if err != nil {
		t.Fatalf("ListClasses: %v", err)
	}
	if len(classes) != 1 || classes[0].Name != "503班" || classes[0].Students != 1 {
		t.Fatalf("classes = %+v, want single class 503班 with 1 student", classes)
	}

	// Import baseline referencing "503" -> matches existing "503班".
	ratio := 1.02
	if _, err := s.ApplyStageImport(ctx, cohortID, stageID, store.StageImportRequest{
		Kind: "baselines",
		Data: store.ImportData{
			ClassBaselines: []store.ImportClassBaseline{
				{ClassName: "503", Subject: "chinese", Average: 105, Ratio: &ratio, SourceRow: 2},
			},
		},
		Report: store.ImportReport{FileHash: "b503", Path: "b.xlsx", RowCount: 1},
	}); err != nil {
		t.Fatalf("ApplyStageImport baselines with 503 -> 503班: %v", err)
	}

	// Exam target referencing "503" -> matches existing "503班".
	exam, err := s.CreateExam(ctx, store.CreateExamInput{
		AcademicYearStart: 2026, Term: store.ExamTermFirst, ExamType: store.ExamMidterm,
		Name: "高一期中", CohortIDs: []int64{cohortID},
	})
	if err != nil {
		t.Fatalf("CreateExam: %v", err)
	}
	targetVal := 20.0
	if _, err := s.ApplyExamImport(ctx, store.ExamImportRequest{
		ExamID: exam.ID, CohortID: cohortID, Kind: store.ExamImportTargets,
		Data: store.ImportData{
			ClassTargets: []store.ImportClassTarget{
				{ClassName: "503", Counts: map[string]*float64{"undergraduate": &targetVal}},
			},
		},
		Report: store.ImportReport{FileHash: "t503", Path: "t.xlsx", RowCount: 1},
	}); err != nil {
		t.Fatalf("ApplyExamImport targets with 503 -> 503班: %v", err)
	}
}

func TestSchoolRosterThreeGradeAtomicApplyAndUndo(t *testing.T) {
	ctx := context.Background()
	s, _ := openCohortStorePath(t)

	// Pre-create ONLY g1 (2026级) with one existing class "601班" and prior head teacher "旧班主任" so we test both update & missing cohort auto-creation!
	g1, err := s.CreateCohort(ctx, 2026, 2026)
	if err != nil {
		t.Fatalf("CreateCohort g1: %v", err)
	}
	oldClass, err := s.CreateClass(ctx, g1.ID, store.PhaseG1, "601班", "", "", nil)
	if err != nil {
		t.Fatalf("CreateClass 601班: %v", err)
	}
	oldHT, err := s.CreateTeacher(ctx, store.ImportTeacher{Name: "旧班主任"})
	if err != nil {
		t.Fatalf("CreateTeacher oldHT: %v", err)
	}
	if _, err := s.SetClassHeadTeacher(ctx, oldClass.ID, oldHT.ID); err != nil {
		t.Fatalf("SetClassHeadTeacher: %v", err)
	}

	// Build 3-grade SchoolRosterData covering:
	// - g1: 601 (matches existing 601班!), head teacher 林青 (english, alias 林青y), physics 林青 (alias 林青w) in 602班,
	//       plus typo candidates: 602班 (沈宁 vs chinese 沈柠) -> use_subject; 603班 (顾晨 vs physics 顾辰) -> use_head; 604班 (苏远 vs math 苏原) -> separate.
	// - g2 (missing cohort -> auto-created as 2025级): 501班, head teacher 方晴 who teaches PE (non-assessed!), cross-grade 林青 (english).
	// - g3 (missing cohort -> auto-created as 2024级): 401班, pure head teacher 唐云 (no subject!).
	typo1 := store.SchoolRosterTypoCandidate{
		Key: "g1|602|沈宁|chinese|沈柠", Grade: "g1", ClassName: "602班", Row: 3,
		HeadTeacherName: "沈宁", Subject: "chinese", SubjectName: "语文", SubjectTeacherName: "沈柠",
	}
	typo2 := store.SchoolRosterTypoCandidate{
		Key: "g1|603|顾晨|physics|顾辰", Grade: "g1", ClassName: "603班", Row: 4,
		HeadTeacherName: "顾晨", Subject: "physics", SubjectName: "物理", SubjectTeacherName: "顾辰",
	}
	typo3 := store.SchoolRosterTypoCandidate{
		Key: "g1|604|苏远|math|苏原", Grade: "g1", ClassName: "604班", Row: 5,
		HeadTeacherName: "苏远", Subject: "math", SubjectName: "数学", SubjectTeacherName: "苏原",
	}

	rosterData := store.SchoolRosterData{
		Classes: []store.SchoolRosterClass{
			{
				Grade: "g1", ClassName: "601", ClassType: "精英", TrackHint: "physics", ElectiveHint: "物化生",
				HeadTeacherName: "林青", HeadTeacherSubject: "english", HeadTeacherAlias: "林青y",
				Assignments: []store.SchoolRosterAssignment{
					{Subject: "chinese", TeacherName: "周  明", SourceRow: 2},
					{Subject: "english", TeacherName: "林青", Alias: "林青y", SourceRow: 2},
					{Subject: "pe", TeacherName: "方晴", SourceRow: 2},
				},
				SourceSheet: "全校任课表", SourceRow: 2,
			},
			{
				Grade: "g1", ClassName: "602班", ClassType: "重点", TrackHint: "physics", ElectiveHint: "物化生走班", WalkingHint: true,
				HeadTeacherName: "沈宁",
				Assignments: []store.SchoolRosterAssignment{
					{Subject: "chinese", TeacherName: "沈柠", SourceRow: 3},
					{Subject: "physics", TeacherName: "林青", Alias: "林青w", SourceRow: 3},
					{Subject: "music", TeacherName: "韩雪", SourceRow: 3},
				},
				SourceSheet: "全校任课表", SourceRow: 3,
			},
			{
				Grade: "g1", ClassName: "603班", ClassType: "平行", TrackHint: "physics", ElectiveHint: "物化地",
				HeadTeacherName: "顾晨",
				Assignments: []store.SchoolRosterAssignment{
					{Subject: "physics", TeacherName: "顾辰", SourceRow: 4},
				},
				SourceSheet: "全校任课表", SourceRow: 4,
			},
			{
				Grade: "g1", ClassName: "604班", ClassType: "平行", TrackHint: "history", ElectiveHint: "政史地",
				HeadTeacherName: "苏远",
				Assignments: []store.SchoolRosterAssignment{
					{Subject: "math", TeacherName: "苏原", SourceRow: 5},
				},
				SourceSheet: "全校任课表", SourceRow: 5,
			},
			{
				Grade: "g2", ClassName: "501班", ClassType: "重点", TrackHint: "history", ElectiveHint: "史地政",
				HeadTeacherName: "方晴", HeadTeacherSubject: "pe",
				Assignments: []store.SchoolRosterAssignment{
					{Subject: "english", TeacherName: "林青", Alias: "林青y", SourceRow: 6},
					{Subject: "pe", TeacherName: "方晴", SourceRow: 6},
					{Subject: "art", TeacherName: "叶舟", SourceRow: 6},
				},
				SourceSheet: "全校任课表", SourceRow: 6,
			},
			{
				Grade: "g3", ClassName: "401班", ClassType: "小班", TrackHint: "physics", ElectiveHint: "物化生",
				HeadTeacherName: "唐云",
				Assignments: []store.SchoolRosterAssignment{
					{Subject: "it", TeacherName: "何川", SourceRow: 7},
					{Subject: "tech", TeacherName: "宋然", SourceRow: 7},
				},
				SourceSheet: "全校任课表", SourceRow: 7,
			},
		},
		TypoCandidates: []store.SchoolRosterTypoCandidate{typo1, typo2, typo3},
		AliasNotes: []store.SchoolRosterAliasNote{
			{Original: "林青y", BaseName: "林青", Subject: "english", SubjectName: "英语", Alias: "林青y"},
			{Original: "林青w", BaseName: "林青", Subject: "physics", SubjectName: "物理", Alias: "林青w"},
		},
	}

	reqNoCreate := store.SchoolRosterImportRequest{
		Data:                 rosterData,
		Report:               store.ImportReport{FileHash: "roster-hash-1", Path: "roster.csv", Format: "csv", RowCount: 6},
		CreateMissingCohorts: false,
	}
	previewBlocked, err := s.ValidateSchoolRosterImport(ctx, 2026, reqNoCreate)
	if err != nil {
		t.Fatalf("ValidateSchoolRosterImport(no create): %v", err)
	}
	if previewBlocked.Preview.Blocking != 2 {
		t.Fatalf("expected 2 blocking issues for missing g2 & g3 cohorts, got %+v", previewBlocked.Preview)
	}
	if _, err := s.ApplySchoolRosterImport(ctx, 2026, reqNoCreate); !errors.Is(err, store.ErrImportBlocked) {
		t.Fatalf("expected ErrImportBlocked when missing cohorts not allowed, got %v", err)
	}

	// Now validate & apply with CreateMissingCohorts=true and typo decisions.
	reqApply := store.SchoolRosterImportRequest{
		Data:                 rosterData,
		Report:               store.ImportReport{FileHash: "roster-hash-1", Path: "roster.csv", Format: "csv", RowCount: 6},
		CreateMissingCohorts: true,
		TypoMergeDecisions: map[string]string{
			typo1.Key: "use_subject", // 沈宁 -> 沈柠 (chinese)
			typo2.Key: "use_head",    // 顾辰 -> 顾晨 (physics)
			typo3.Key: "separate",    // keep 苏远 (head) and 苏原 (math) separate
		},
	}
	preview, err := s.ValidateSchoolRosterImport(ctx, 2026, reqApply)
	if err != nil {
		t.Fatalf("ValidateSchoolRosterImport: %v", err)
	}
	if preview.Preview.Blocking != 0 {
		t.Fatalf("unexpected blocking issues: %+v", preview.Preview.Issues)
	}
	if len(preview.Grades) != 3 {
		t.Fatalf("grades = %+v", preview.Grades)
	}
	if preview.Grades[0].MissingCohort || !preview.Grades[1].MissingCohort || preview.Grades[1].SuggestedEnrollmentYear != 2025 ||
		!preview.Grades[2].MissingCohort || preview.Grades[2].SuggestedEnrollmentYear != 2024 {
		t.Fatalf("unexpected grade cohort suggestions: %+v", preview.Grades)
	}
	// Cross-grade teachers: 林青 (g1+g2) and 方晴 (g1+g2).
	if len(preview.CrossGradeTeachers) != 2 {
		t.Fatalf("CrossGradeTeachers = %+v, want [方晴, 林青]", preview.CrossGradeTeachers)
	}

	summary, err := s.ApplySchoolRosterImport(ctx, 2026, reqApply)
	if err != nil {
		t.Fatalf("ApplySchoolRosterImport: %v", err)
	}
	if summary.CohortsCreated != 2 || summary.ClassesCreated != 5 || summary.ClassesUpdated != 1 || summary.HeadTeachersSet != 6 {
		t.Fatalf("summary = %+v", summary)
	}

	// Verify 3 cohorts now exist.
	cohorts, err := s.ListCohorts(ctx)
	if err != nil || len(cohorts) != 3 {
		t.Fatalf("cohorts = %+v, err=%v", cohorts, err)
	}

	// Verify 601班 metadata updated (still named 601班!), head teacher replaced with 林青 (english, alias 林青y).
	g1Classes, err := s.ListClasses(ctx, g1.ID, store.EncodeStageID(g1.ID, store.PhaseG1))
	if err != nil {
		t.Fatalf("ListClasses g1: %v", err)
	}
	if len(g1Classes) != 4 {
		t.Fatalf("g1 classes len = %d, want 4: %+v", len(g1Classes), g1Classes)
	}
	byName := map[string]store.SchoolClass{}
	for _, c := range g1Classes {
		byName[c.Name] = c
	}
	if c601 := byName["601班"]; c601.ClassType != "精英" || c601.ElectiveHint != "物化生" || c601.TrackHint != "physics" || c601.HeadTeacher != "林青" {
		t.Fatalf("601班 = %+v", c601)
	}
	if c602 := byName["602班"]; !c602.WalkingHint || c602.HeadTeacher != "沈柠" {
		t.Fatalf("602班 (typo use_subject) = %+v", c602)
	}
	if c603 := byName["603班"]; c603.HeadTeacher != "顾晨" {
		t.Fatalf("603班 (typo use_head) = %+v", c603)
	}
	if c604 := byName["604班"]; c604.HeadTeacher != "苏远" {
		t.Fatalf("604班 (typo separate) = %+v", c604)
	}

	// Verify ONLY 2 teachers named 林青 (english + physics), NOT 3!
	linQingTeachers, err := s.ListTeachersWithOccupancy(ctx, "林青", "", "")
	if err != nil {
		t.Fatalf("ListTeachersWithOccupancy(林青): %v", err)
	}
	if len(linQingTeachers) != 2 {
		t.Fatalf("expected exactly 2 林青 teachers (english & physics), got %d: %+v", len(linQingTeachers), linQingTeachers)
	}
	// Verify alias search finds 林青y uniquely!
	aliasMatch, err := s.ListTeachersWithOccupancy(ctx, "林青y", "", "")
	if err != nil || len(aliasMatch) != 1 || aliasMatch[0].PrimarySubject != "english" {
		t.Fatalf("alias search 林青y = %+v, err=%v", aliasMatch, err)
	}

	// Verify PE teacher 方晴 is preserved with both PE teaching assignments AND 501班 head_teacher role!
	peTeachers, err := s.ListTeachersWithOccupancy(ctx, "方晴", "", "pe")
	if err != nil || len(peTeachers) != 1 {
		t.Fatalf("PE teacher 方晴 = %+v, err=%v", peTeachers, err)
	}
	if peTeachers[0].Status != store.TeacherStatusActiveMulti {
		t.Fatalf("方晴 expected active_multi (g1+g2), got %+v", peTeachers[0])
	}

	// Verify pure head teacher 唐云 (empty subject) is preserved!
	pureHT, err := s.ListTeachersWithOccupancy(ctx, "唐云", "", "")
	if err != nil || len(pureHT) != 1 || pureHT[0].PrimarySubject != "" {
		t.Fatalf("pure head teacher 唐云 = %+v, err=%v", pureHT, err)
	}

	// Undo the school roster import and verify complete rollback!
	if err := s.UndoImportRun(ctx, summary.ImportRunID); err != nil {
		t.Fatalf("UndoImportRun: %v", err)
	}
	cohortsAfter, err := s.ListCohorts(ctx)
	if err != nil {
		t.Fatalf("ListCohorts after undo: %v", err)
	}
	if len(cohortsAfter) != 1 || cohortsAfter[0].ID != g1.ID {
		t.Fatalf("expected only original g1 cohort after undo, got %+v", cohortsAfter)
	}
	g1ClassesAfter, err := s.ListClasses(ctx, g1.ID, store.EncodeStageID(g1.ID, store.PhaseG1))
	if err != nil {
		t.Fatalf("ListClasses after undo: %v", err)
	}
	if len(g1ClassesAfter) != 1 || g1ClassesAfter[0].Name != "601班" || g1ClassesAfter[0].ClassType != "" || g1ClassesAfter[0].HeadTeacher != "旧班主任" {
		t.Fatalf("601班 after undo not cleanly restored: %+v", g1ClassesAfter)
	}
	teachersAfter, err := s.ListTeachersWithOccupancy(ctx, "", "", "")
	if err != nil {
		t.Fatalf("ListTeachersWithOccupancy after undo: %v", err)
	}
	if len(teachersAfter) != 1 || teachersAfter[0].Name != "旧班主任" {
		t.Fatalf("expected only 旧班主任 after undo, got %+v", teachersAfter)
	}
}

func TestNonAssessedSubjectsPreservedInFacultyButExcludedFromExamsAndCalc(t *testing.T) {
	ctx := context.Background()
	s, _ := openCohortStorePath(t)

	g1, err := s.CreateCohort(ctx, 2026, 2026)
	if err != nil {
		t.Fatalf("CreateCohort: %v", err)
	}
	_, err = s.ApplySchoolRosterImport(ctx, 2026, store.SchoolRosterImportRequest{
		Data: store.SchoolRosterData{
			Classes: []store.SchoolRosterClass{
				{
					Grade: "g1", ClassName: "601班", ClassType: "精英", TrackHint: "physics", ElectiveHint: "物化生",
					HeadTeacherName: "方晴", HeadTeacherSubject: "pe",
					Assignments: []store.SchoolRosterAssignment{
						{Subject: "chinese", TeacherName: "周明", SourceRow: 2},
						{Subject: "pe", TeacherName: "方晴", SourceRow: 2},
						{Subject: "music", TeacherName: "韩雪", SourceRow: 2},
						{Subject: "art", TeacherName: "叶舟", SourceRow: 2},
						{Subject: "it", TeacherName: "何川", SourceRow: 2},
						{Subject: "tech", TeacherName: "宋然", SourceRow: 2},
					},
					SourceSheet: "全校任课表", SourceRow: 2,
				},
			},
		},
		Report: store.ImportReport{FileHash: "non-assessed-check", Path: "roster.csv", Format: "csv", RowCount: 1},
	})
	if err != nil {
		t.Fatalf("ApplySchoolRosterImport: %v", err)
	}

	// Teacher directory & teaching_groups preserve all 5 non-assessed subjects.
	groups, err := s.ListTeachingGroups(ctx, store.EncodeStageID(g1.ID, store.PhaseG1), "")
	if err != nil {
		t.Fatalf("ListTeachingGroups: %v", err)
	}
	groupSubjects := map[string]bool{}
	for _, g := range groups {
		groupSubjects[g.Subject] = true
	}
	for _, key := range []string{"chinese", "pe", "music", "art", "it", "tech"} {
		if !groupSubjects[key] {
			t.Fatalf("missing teaching group for subject %q: %+v", key, groups)
		}
	}

	// CreateExam default subjects MUST only include the 10 assessed subjects.
	exam, err := s.CreateExam(ctx, store.CreateExamInput{
		AcademicYearStart: 2026, Term: store.ExamTermFirst, ExamType: store.ExamMidterm,
		Name: "期中测试", CohortIDs: []int64{g1.ID},
	})
	if err != nil {
		t.Fatalf("CreateExam: %v", err)
	}
	examSubjects, err := s.ListExamSubjects(ctx, exam.ID, g1.ID)
	if err != nil {
		t.Fatalf("ListExamSubjects: %v", err)
	}
	if len(examSubjects) != 10 {
		t.Fatalf("expected 10 assessed exam subjects, got %d: %+v", len(examSubjects), examSubjects)
	}
	for _, es := range examSubjects {
		for _, nonAssessed := range []string{"music", "pe", "art", "it", "tech"} {
			if es.Subject == nonAssessed {
				t.Fatalf("CreateExam unexpectedly included non-assessed subject %q", es.Subject)
			}
		}
	}

	// LoadAssessmentData & EnsureAssessmentStatGroups MUST exclude all non-assessed subjects.
	ec, err := s.GetExamCohort(ctx, exam.ID, g1.ID)
	if err != nil {
		t.Fatalf("GetExamCohort: %v", err)
	}
	assess, err := s.AssessmentForExamCohort(ctx, ec.ID)
	if err != nil {
		t.Fatalf("AssessmentForExamCohort: %v", err)
	}
	batchData, err := s.LoadAssessmentData(ctx, assess.ID)
	if err != nil {
		t.Fatalf("LoadAssessmentData: %v", err)
	}
	for _, tg := range batchData.TeachingGroups {
		for _, nonAssessed := range []string{"music", "pe", "art", "it", "tech"} {
			if tg.Subject == nonAssessed {
				t.Fatalf("LoadAssessmentData leaked non-assessed teaching_group: %+v", tg)
			}
		}
	}
	for _, sg := range batchData.StatGroups {
		for _, nonAssessed := range []string{"music", "pe", "art", "it", "tech"} {
			if sg.Subject == nonAssessed {
				t.Fatalf("LoadAssessmentData leaked non-assessed stat_group: %+v", sg)
			}
		}
	}

	// Baselines & cutoffs reject non-assessed subject "pe".
	ratio := 1.0
	bPrev, err := s.ValidateStageImport(ctx, g1.ID, store.EncodeStageID(g1.ID, store.PhaseG1), store.StageImportRequest{
		Kind: "baselines",
		Data: store.ImportData{ClassBaselines: []store.ImportClassBaseline{{ClassName: "601班", Subject: "pe", Average: 80, Ratio: &ratio, SourceRow: 2}}},
	})
	if err != nil || bPrev.Blocking == 0 {
		t.Fatalf("expected blocking error for non-assessed baseline subject pe, got %+v err=%v", bPrev, err)
	}
	cPrev, err := s.ValidateExamImport(ctx, store.ExamImportRequest{
		ExamID: exam.ID, CohortID: g1.ID, Kind: store.ExamImportCutoffs,
		Data: store.ImportData{SubjectCutoffs: []store.ImportSubjectCutoff{{Subject: "pe", Track: "physics", Value: 60}}},
	})
	if err != nil || cPrev.Blocking == 0 {
		t.Fatalf("expected blocking error for non-assessed cutoff subject pe, got %+v err=%v", cPrev, err)
	}
}

func TestValidateTeacherImportAllowsNameOnlyAndMatchesByAlias(t *testing.T) {
	ctx := context.Background()
	s, cohortID, stageID := stageImportFixture(t)

	// Pre-create 林青 (english) with alias 林青y.
	if _, err := s.CreateTeacher(ctx, store.ImportTeacher{
		Name: "林青", Subject: "english", Aliases: []string{"林青y"},
	}); err != nil {
		t.Fatalf("CreateTeacher: %v", err)
	}

	preview, err := s.ValidateStageImport(ctx, cohortID, stageID, store.StageImportRequest{
		Kind: "teachers",
		Data: store.ImportData{
			TeacherList: []store.ImportTeacher{
				{Name: "唐  云", SourceRow: 2},                    // Name only (empty TeacherNo & Subject) -> valid new!
				{Name: "林青y", Subject: "english", SourceRow: 3}, // Alias match -> update!
			},
		},
		Report: store.ImportReport{FileHash: "t-relax", Path: "t.xlsx", RowCount: 2},
	})
	if err != nil {
		t.Fatalf("ValidateStageImport teachers: %v", err)
	}
	if preview.Blocking != 0 || preview.New != 1 || preview.Update != 1 {
		t.Fatalf("preview = %+v, want Blocking=0 New=1 Update=1", preview)
	}
}

func TestSchoolRosterDuplicateClassSkipsTeachers(t *testing.T) {
	ctx := context.Background()
	s, _ := openCohortStorePath(t)
	if _, err := s.CreateCohort(ctx, 2026, 2026); err != nil {
		t.Fatalf("CreateCohort: %v", err)
	}
	req := store.SchoolRosterImportRequest{
		Data: store.SchoolRosterData{
			Classes: []store.SchoolRosterClass{
				{
					Grade: "g1", ClassName: "601班", HeadTeacherName: "林青",
					Assignments: []store.SchoolRosterAssignment{
						{Subject: "chinese", TeacherName: "周明", SourceRow: 2},
					},
					SourceSheet: "全校任课表", SourceRow: 2,
				},
				{
					// Duplicate class ("601" matches "601班") whose unique teachers must NOT leak into preview or DB.
					Grade: "g1", ClassName: "601", HeadTeacherName: "重复班主任",
					Assignments: []store.SchoolRosterAssignment{
						{Subject: "math", TeacherName: "重复任课老师", SourceRow: 3},
					},
					SourceSheet: "全校任课表", SourceRow: 3,
				},
			},
		},
		Report: store.ImportReport{FileHash: "dup-class-roster", Path: "dup.csv", Format: "csv", RowCount: 2},
	}

	preview, err := s.ValidateSchoolRosterImport(ctx, 2026, req)
	if err != nil {
		t.Fatalf("ValidateSchoolRosterImport: %v", err)
	}
	if preview.Preview.Blocking != 0 || preview.Preview.Skip != 1 {
		t.Fatalf("preview = %+v, want Blocking=0 Skip=1", preview.Preview)
	}
	if preview.DistinctTeachers != 2 {
		t.Fatalf("DistinctTeachers = %d, want 2 (duplicate class teachers must not be counted)", preview.DistinctTeachers)
	}

	summary, err := s.ApplySchoolRosterImport(ctx, 2026, req)
	if err != nil {
		t.Fatalf("ApplySchoolRosterImport: %v", err)
	}
	if summary.TeachersCreated != 2 {
		t.Fatalf("TeachersCreated = %d, want 2", summary.TeachersCreated)
	}
	teachers, err := s.ListTeachersWithOccupancy(ctx, "", "", "")
	if err != nil {
		t.Fatalf("ListTeachersWithOccupancy: %v", err)
	}
	if len(teachers) != 2 {
		t.Fatalf("teachers = %+v, want only 林青 and 周明", teachers)
	}
	for _, tr := range teachers {
		if tr.Name == "重复班主任" || tr.Name == "重复任课老师" {
			t.Fatalf("leaked teacher from skipped duplicate class row: %+v", tr)
		}
	}
}
