package importer_test

import (
	"path/filepath"
	"testing"

	"github.com/xuri/excelize/v2"

	"tally/internal/importer"
	"tally/internal/store"
)

func syntheticArchiveSubjects() []store.Subject {
	return []store.Subject{
		{Key: "chinese", Name: "语文", FullMark: 150, Enabled: true, Assessed: true},
		{Key: "math", Name: "数学", FullMark: 150, Enabled: true, Assessed: true},
		{Key: "english", Name: "英语", FullMark: 150, Enabled: true, Assessed: true},
		{Key: "japanese", Name: "日语", FullMark: 150, Enabled: true, Assessed: true},
		{Key: "physics", Name: "物理", FullMark: 100, Enabled: true, Assessed: true},
		{Key: "chemistry", Name: "化学", FullMark: 100, Enabled: true, Assessed: true},
		{Key: "biology", Name: "生物", FullMark: 100, Enabled: true, Assessed: true},
		{Key: "history", Name: "历史", FullMark: 100, Enabled: true, Assessed: true},
		{Key: "geography", Name: "地理", FullMark: 100, Enabled: true, Assessed: true},
		{Key: "politics", Name: "政治", FullMark: 100, Enabled: true, Assessed: true},
	}
}

func TestStudentArchiveWithoutStudentNoTrailingNoteAndRemarks(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "archive.xlsx")

	wb := excelize.NewFile()
	defer wb.Close()

	if err := wb.SetSheetName("Sheet1", "基础数据新"); err != nil {
		t.Fatal(err)
	}
	archiveRows := [][]any{
		{"班级", "人数", "姓名", "选科", "中考成绩", "语文", "数学", "英语", "物理", "化学", "生物", "历史", "地理", "政治", nil, nil},
		{"501", 1, "学生甲", "物化生", 780, 100, 110, 115, 70, 68, 48, 60, 45, 75, nil, nil},
		{"501", 1, "学生  乙", "物化地", 760, 95, 108, 110, 68, 66, 44, 58, 49, 70, nil, "2025.12转入"},
		{"502", 1, "学生丙", "政史地", nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil},
		{"502", 1, "学生丁", "物化政", 720, 90, 100, 95, 62, 60, 40, 55, 42, 68, nil, "日语"},
	}
	for i, row := range archiveRows {
		cell, _ := excelize.CoordinatesToCellName(1, i+1)
		if err := wb.SetSheetRow("基础数据新", cell, &row); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := wb.NewSheet("任课教师一览表"); err != nil {
		t.Fatal(err)
	}
	rosterRows := [][]any{
		{"选科", "类型", "班级", "班主任", "语文", "数学", "备注"},
		{"物化生", "小班", "501", "王老师", "张老师", "李老师", "501走班：物化地1"},
		{"政史地", "重点", "502", "赵老师", "周老师", "吴老师", nil},
	}
	for i, row := range rosterRows {
		cell, _ := excelize.CoordinatesToCellName(1, i+1)
		if err := wb.SetSheetRow("任课教师一览表", cell, &row); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := wb.NewSheet("基数计算"); err != nil {
		t.Fatal(err)
	}
	baseRows := [][]any{
		{"班级", "语文", "语均"},
		{"501", 195, 97.5},
		{"502", 90, 90},
		{nil, nil, "备注：502走班人数1，其中有1人（学生丙）没有中考成绩，基数是0人的基数"},
		{nil, nil, "备注：501班政治走班和502班政治合并计算，地理某老师：走班501与502合并计算（15+1）"},
	}
	for i, row := range baseRows {
		cell, _ := excelize.CoordinatesToCellName(1, i+1)
		if err := wb.SetSheetRow("基数计算", cell, &row); err != nil {
			t.Fatal(err)
		}
	}

	if err := wb.SaveAs(path); err != nil {
		t.Fatal(err)
	}

	inspected, err := importer.InspectWorkbook(path, importer.Options{})
	if err != nil {
		t.Fatal(err)
	}

	subjects := syntheticArchiveSubjects()

	// 验证 FieldStudentNo 非必填，仅姓名与班级必填。
	for _, f := range importer.Fields(importer.KindStudents, subjects) {
		if f.Key == importer.FieldStudentNo && f.Required {
			t.Fatalf("FieldStudentNo should not be required")
		}
		if (f.Key == importer.FieldName || f.Key == importer.FieldClassName) && !f.Required {
			t.Fatalf("Field %s should be required", f.Key)
		}
	}

	// 验证 stage 与 all 两种作用域均正确推荐 KindStudents。
	for _, scope := range []string{"stage", "all"} {
		classified := importer.ClassifyWorkbookSheets(inspected, scope, subjects, nil, 5)
		if len(classified) != 3 {
			t.Fatalf("scope %s: classified len = %d", scope, len(classified))
		}
		if classified[0].Kind != importer.KindStudents || !classified[0].Recommended || len(classified[0].MissingRequired) != 0 {
			t.Fatalf("scope %s: sheet0 = %+v", scope, classified[0])
		}
		if classified[1].Kind != importer.KindSchoolRoster {
			t.Fatalf("scope %s: sheet1 = %+v", scope, classified[1])
		}
		if classified[2].Kind != importer.KindBaselines {
			t.Fatalf("scope %s: sheet2 = %+v", scope, classified[2])
		}
	}

	table, ok := inspected.Sheet("基础数据新")
	if !ok {
		t.Fatal("missing 基础数据新")
	}
	mapping := importer.AutoMapping(importer.KindStudents, table, subjects)
	if mapping[importer.FieldTotalScore] != "中考成绩" ||
		mapping[importer.FieldElective] != "选科" ||
		mapping["entry:chinese"] != "语文" ||
		mapping["entry:politics"] != "政治" {
		t.Fatalf("unexpected mapping: %+v", mapping)
	}

	data, issues, err := importer.ParseSheet(inspected, "基础数据新", importer.KindStudents, mapping, subjects)
	if err != nil {
		t.Fatalf("ParseSheet: %v", err)
	}
	if len(data.Students) != 4 {
		t.Fatalf("students count = %d, want 4", len(data.Students))
	}
	for _, iss := range issues {
		if iss.Severity == "blocking" {
			t.Fatalf("unexpected blocking issue: %+v", iss)
		}
	}
	if len(issues) != 1 || issues[0].Code != "missing_entry_scores" || issues[0].Severity != "warning" {
		t.Fatalf("expected 1 missing_entry_scores warning, got %+v", issues)
	}

	if data.Students[1].Name != "学生乙" || data.Students[1].Note != "2025.12转入" {
		t.Fatalf("student 1 = %+v", data.Students[1])
	}
	if data.Students[0].Scores["biology"] != 48 || data.Students[0].Scores["politics"] != 75 {
		t.Fatalf("student 0 scores = %+v", data.Students[0].Scores)
	}
	if data.Students[2].TotalScore != nil || len(data.Students[2].Scores) != 0 {
		t.Fatalf("student 2 should have empty entry scores: %+v", data.Students[2])
	}
	if !data.Students[3].Japanese {
		t.Fatalf("expected student 3 Japanese=true from note, got %+v", data.Students[3])
	}

	remarks := importer.ParseWorkbookRemarks(inspected, subjects)
	if len(remarks.MergeSuggestions) != 2 {
		t.Fatalf("MergeSuggestions = %+v", remarks.MergeSuggestions)
	}
	if len(remarks.WalkingNotes) != 1 || remarks.WalkingNotes[0].ClassName != "501" || remarks.WalkingNotes[0].Detail != "物化地1" {
		t.Fatalf("WalkingNotes = %+v", remarks.WalkingNotes)
	}
	if len(remarks.BaselineNotes) != 1 || remarks.BaselineNotes[0].ClassName != "502" {
		t.Fatalf("BaselineNotes = %+v", remarks.BaselineNotes)
	}
}
