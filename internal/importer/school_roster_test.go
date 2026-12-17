package importer_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"

	"tally/internal/importer"
	"tally/internal/store"
)

func allSchoolSubjects() []store.Subject {
	return []store.Subject{
		{Key: "chinese", Name: "语文", FullMark: 150, Sort: 1, Enabled: true, Assessed: true},
		{Key: "math", Name: "数学", FullMark: 150, Sort: 2, Enabled: true, Assessed: true},
		{Key: "english", Name: "英语", FullMark: 150, Sort: 3, Enabled: true, Assessed: true},
		{Key: "japanese", Name: "日语", FullMark: 150, Sort: 4, Enabled: true, Assessed: true},
		{Key: "physics", Name: "物理", FullMark: 100, Sort: 5, Enabled: true, Assessed: true},
		{Key: "chemistry", Name: "化学", FullMark: 100, Sort: 6, Enabled: true, Assessed: true},
		{Key: "biology", Name: "生物", FullMark: 100, Sort: 7, Enabled: true, Assessed: true},
		{Key: "history", Name: "历史", FullMark: 100, Sort: 8, Enabled: true, Assessed: true},
		{Key: "politics", Name: "政治", FullMark: 100, Sort: 9, Enabled: true, Assessed: true},
		{Key: "geography", Name: "地理", FullMark: 100, Sort: 10, Enabled: true, Assessed: true},
		{Key: "music", Name: "音乐", FullMark: 100, Sort: 11, Enabled: true, Assessed: false},
		{Key: "pe", Name: "体育", FullMark: 100, Sort: 12, Enabled: true, Assessed: false},
		{Key: "art", Name: "美术", FullMark: 100, Sort: 13, Enabled: true, Assessed: false},
		{Key: "it", Name: "信息", FullMark: 100, Sort: 14, Enabled: true, Assessed: false},
		{Key: "tech", Name: "通用", FullMark: 100, Sort: 15, Enabled: true, Assessed: false},
	}
}

func TestNormalizeRosterTeacherCell(t *testing.T) {
	tests := []struct {
		raw      string
		subject  string
		wantBase string
		wantAli  string
		wantStr  bool
	}{
		{"林青y", "english", "林青", "林青y", true},
		{"林青w", "physics", "林青", "林青w", true},
		{"林  青y", "english", "林青", "林青y", true},
		{"周明s", "math", "周明", "周明s", true},
		{"周明h", "chemistry", "周明", "周明h", true},
		{"周明d", "geography", "周明", "周明d", true},
		{"周明z", "politics", "周明", "周明z", true},
		{"周明t", "pe", "周明", "周明t", true},
		{"周明t", "tech", "周明", "周明t", true},
		{"周明m", "art", "周明", "周明m", true},
		{"周明x", "it", "周明", "周明x", true},
		{"周明r", "japanese", "周明", "周明r", true},
		// Non-matching suffixes stay intact.
		{"许哲1", "math", "许哲1", "", false},
		{"许哲2", "physics", "许哲2", "", false},
		{"许哲A", "english", "许哲A", "", false},
		{"许哲B", "english", "许哲B", "", false},
		{"许哲w", "math", "许哲w", "", false},
		// Internal CJK whitespace stripped without suffix.
		{"陈  岚", "chinese", "陈岚", "", false},
		{"郑\u3000涛", "history", "郑涛", "", false},
		// Blanks & placeholders.
		{"/", "math", "", "", false},
		{"—", "math", "", "", false},
		{"", "math", "", "", false},
	}
	for _, tc := range tests {
		base, alias, stripped := importer.NormalizeRosterTeacherCell(tc.raw, tc.subject)
		if base != tc.wantBase || alias != tc.wantAli || stripped != tc.wantStr {
			t.Errorf("NormalizeRosterTeacherCell(%q, %q) = (%q, %q, %v), want (%q, %q, %v)",
				tc.raw, tc.subject, base, alias, stripped, tc.wantBase, tc.wantAli, tc.wantStr)
		}
	}
}

func TestParseSchoolRosterCSVForwardFillDisambiguationAndTypos(t *testing.T) {
	dir := t.TempDir()
	csvPath := filepath.Join(dir, "school_roster.csv")
	csvBody := strings.Join([]string{
		"2026年春季学期全校任课一览表,,,,,,,,,,,,",
		"年级,类型,选科,班级,班主任,语文,数学,英语,物理,体育,信息,备注列",
		"高一,精英,物化生,601班,林青,周  明,许哲1,林青y,林青w,方晴,叶舟,忽略1",
		",,,602班,沈宁,沈柠,许哲2,苏远,陆瑶,方晴,,忽略2",
		",重点,物化生走班,603班,顾晨,陈  岚,宋然,苏远,顾辰,方晴,,",
		"高二,,政史地,501班,方晴,江枫,何川,林青y,,方晴,叶舟,",
		"高三,小班,物化地,401班,唐云,江枫,许哲A,苏远,林青w,,,",
	}, "\n")
	if err := os.WriteFile(csvPath, []byte(csvBody), 0o644); err != nil {
		t.Fatal(err)
	}

	wb, err := importer.InspectWorkbook(csvPath, importer.Options{})
	if err != nil {
		t.Fatalf("InspectWorkbook(csv): %v", err)
	}
	subjects := allSchoolSubjects()

	// Verify ClassifyWorkbookSheets recommends KindSchoolRoster in both "stage" and "all".
	for _, scope := range []string{"stage", "all"} {
		classified := importer.ClassifyWorkbookSheets(wb, scope, subjects, nil, 5)
		if len(classified) != 1 || classified[0].Kind != importer.KindSchoolRoster || !classified[0].Recommended {
			t.Fatalf("scope=%s classified = %+v", scope, classified)
		}
	}

	sheet := wb.SheetNames()[0]
	table, _ := wb.Sheet(sheet)
	mapping := importer.AutoMappingFor(importer.KindSchoolRoster, table, subjects, nil)
	data, issues, err := importer.ParseSchoolRosterSheet(wb, sheet, mapping, subjects, "")
	if err != nil {
		t.Fatalf("ParseSchoolRosterSheet: %v", err)
	}

	// Verify ignored columns reported.
	if len(data.IgnoredColumns) != 1 || data.IgnoredColumns[0] != "备注列" {
		t.Fatalf("IgnoredColumns = %+v, want [备注列]", data.IgnoredColumns)
	}

	// Verify 5 classes parsed with forward-fill & grade-change resets.
	if len(data.Classes) != 5 {
		t.Fatalf("classes len = %d, want 5: %+v", len(data.Classes), data.Classes)
	}
	c0 := data.Classes[0] // 601班
	if c0.Grade != "g1" || c0.ClassType != "精英" || c0.ElectiveHint != "物化生" || c0.TrackHint != "physics" || c0.WalkingHint {
		t.Fatalf("c0 = %+v", c0)
	}
	// Same-class head teacher disambiguation: 601班 has 班主任=林青, 英语=林青y, 物理=林青w -> wait: both english & physics are 林青 in 601!
	// Let's check: in 601班 BOTH 英语=林青(y) and 物理=林青(w) have base name 林青, so 2 distinct subjects match in 601班 -> ambiguous in 601班.
	// Let's test unambiguous same-class disambiguation in a dedicated class below!

	c1 := data.Classes[1] // 602班 forward-filled from 601班
	if c1.Grade != "g1" || c1.ClassType != "精英" || c1.ElectiveHint != "物化生" {
		t.Fatalf("c1 forward-fill failed: %+v", c1)
	}

	c2 := data.Classes[2] // 603班 updated class_type + walking elective
	if c2.Grade != "g1" || c2.ClassType != "重点" || c2.ElectiveHint != "物化生走班" || !c2.WalkingHint {
		t.Fatalf("c2 = %+v", c2)
	}

	c3 := data.Classes[3] // 501班 grade changed to g2 -> ClassType reset to ""!
	if c3.Grade != "g2" || c3.ClassType != "" || c3.ElectiveHint != "政史地" || c3.TrackHint != "history" {
		t.Fatalf("c3 grade reset failed: %+v", c3)
	}
	// 501班 has 班主任=方晴 and 体育=方晴 -> bound to pe!
	if c3.HeadTeacherName != "方晴" || c3.HeadTeacherSubject != "pe" {
		t.Fatalf("c3 head teacher PE binding = (%q, %q), want (方晴, pe)", c3.HeadTeacherName, c3.HeadTeacherSubject)
	}

	c4 := data.Classes[4] // 401班 g3
	if c4.Grade != "g3" || c4.ClassType != "小班" || c4.ElectiveHint != "物化地" || c4.TrackHint != "physics" {
		t.Fatalf("c4 = %+v", c4)
	}

	// Verify AliasNotes extracted for 林青y (english) and 林青w (physics), NOT for 许哲1/许哲2/许哲A.
	if len(data.AliasNotes) != 2 {
		t.Fatalf("AliasNotes = %+v, want 2", data.AliasNotes)
	}

	// Verify 2 typo candidates: 602班 (沈宁 vs 语文 沈柠) and 603班 (顾晨 vs 物理 顾辰).
	if len(data.TypoCandidates) != 2 {
		t.Fatalf("TypoCandidates = %+v, want 2", data.TypoCandidates)
	}
	if data.TypoCandidates[0].ClassName != "602班" || data.TypoCandidates[0].HeadTeacherName != "沈宁" ||
		data.TypoCandidates[0].Subject != "chinese" || data.TypoCandidates[0].SubjectTeacherName != "沈柠" {
		t.Fatalf("typo[0] = %+v", data.TypoCandidates[0])
	}
	if data.TypoCandidates[1].ClassName != "603班" || data.TypoCandidates[1].HeadTeacherName != "顾晨" ||
		data.TypoCandidates[1].Subject != "physics" || data.TypoCandidates[1].SubjectTeacherName != "顾辰" {
		t.Fatalf("typo[1] = %+v", data.TypoCandidates[1])
	}

	// Verify non-blocking warning issues emitted for typos (and 0 blocking issues).
	warningCount := 0
	for _, iss := range issues {
		if iss.Severity == "blocking" {
			t.Fatalf("unexpected blocking issue: %+v", iss)
		}
		if iss.Code == "head_teacher_typo_candidate" {
			warningCount++
		}
	}
	if warningCount != 2 {
		t.Fatalf("expected 2 typo warning issues, got %d: %+v", warningCount, issues)
	}
}

func TestParseSchoolRosterXLSXSameClassHeadDisambiguationAndSingleGrade(t *testing.T) {
	dir := t.TempDir()
	xlsxPath := filepath.Join(dir, "g1_roster.xlsx")
	wb := excelize.NewFile()
	defer wb.Close()
	if err := wb.SetSheetName("Sheet1", "高一任课一览"); err != nil {
		t.Fatal(err)
	}
	rows := [][]any{
		{"类型", "选科", "班级", "班主任", "语文", "英语", "物理", "音乐", "美术", "通用"},
		{"精英", "物化生", "619班", "林青", "周明", "林青y", "陆瑶", "韩雪", "唐云", "何川"},
		{"", "", "620班", "林青", "周明", "苏远", "林青w", "韩雪", "唐云", "何川"},
	}
	for i, row := range rows {
		cell, _ := excelize.CoordinatesToCellName(1, i+1)
		if err := wb.SetSheetRow("高一任课一览", cell, &row); err != nil {
			t.Fatal(err)
		}
	}
	if err := wb.SaveAs(xlsxPath); err != nil {
		t.Fatal(err)
	}

	inspect, err := importer.InspectWorkbook(xlsxPath, importer.Options{})
	if err != nil {
		t.Fatalf("InspectWorkbook(xlsx): %v", err)
	}
	subjects := allSchoolSubjects()
	data, issues, err := importer.ParseSchoolRosterSheet(inspect, "高一任课一览", nil, subjects, "")
	if err != nil {
		t.Fatalf("ParseSchoolRosterSheet: %v", err)
	}
	if len(issues) != 0 {
		t.Fatalf("unexpected issues: %+v", issues)
	}
	if len(data.Classes) != 2 {
		t.Fatalf("classes = %+v", data.Classes)
	}
	// Single-grade sheet inferred grade g1 from sheet name.
	if data.Classes[0].Grade != "g1" || data.Classes[1].Grade != "g1" {
		t.Fatalf("grades = (%q, %q), want (g1, g1)", data.Classes[0].Grade, data.Classes[1].Grade)
	}
	// 619班 head teacher 林青 unambiguously binds to English 林青 (alias 林青y).
	if data.Classes[0].HeadTeacherSubject != "english" || data.Classes[0].HeadTeacherAlias != "林青y" {
		t.Fatalf("619班 head teacher = %+v", data.Classes[0])
	}
	// 620班 head teacher 林青 unambiguously binds to Physics 林青 (alias 林青w).
	if data.Classes[1].HeadTeacherSubject != "physics" || data.Classes[1].HeadTeacherAlias != "林青w" {
		t.Fatalf("620班 head teacher = %+v", data.Classes[1])
	}
	// Non-assessed subjects (music, art, tech) preserved in assignments.
	foundNonAssessed := map[string]bool{}
	for _, a := range data.Classes[0].Assignments {
		foundNonAssessed[a.Subject] = true
	}
	for _, key := range []string{"music", "art", "tech"} {
		if !foundNonAssessed[key] {
			t.Fatalf("missing non-assessed subject %q in assignments: %+v", key, data.Classes[0].Assignments)
		}
	}
}

func TestFieldsForExcludesNonAssessedFromScoresAndBaselines(t *testing.T) {
	subjects := allSchoolSubjects()
	for _, kind := range []string{importer.KindScores, importer.KindBaselines} {
		fields := importer.FieldsFor(kind, subjects, nil)
		for _, f := range fields {
			for _, nonAssessed := range []string{"music", "pe", "art", "it", "tech"} {
				if strings.HasSuffix(f.Key, ":"+nonAssessed) {
					t.Fatalf("kind %s unexpectedly included non-assessed field %q", kind, f.Key)
				}
			}
		}
	}
}
