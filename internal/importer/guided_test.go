package importer_test

import (
	"path/filepath"
	"testing"

	"github.com/xuri/excelize/v2"

	"tally/internal/importer"
	"tally/internal/store"
)

func guidedWorkbook(t *testing.T, dir string) string {
	t.Helper()
	workbook := excelize.NewFile()
	defer workbook.Close()
	if err := workbook.SetSheetName("Sheet1", "学生名单"); err != nil {
		t.Fatal(err)
	}
	students := [][]any{
		{"学号", "姓名", "行政班", "选科组合", "状态", "入口总分"},
		{"0012", "甲", "1班", "物理、化学、生物", "在读", "620.5"},
		{"0013", "乙", "2班", "历史、政治、地理", "转学", "590"},
	}
	for index, row := range students {
		cell, err := excelize.CoordinatesToCellName(1, index+1)
		if err != nil {
			t.Fatal(err)
		}
		if err := workbook.SetSheetRow("学生名单", cell, &row); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := workbook.NewSheet("任课关系"); err != nil {
		t.Fatal(err)
	}
	assignments := [][]any{
		{"教师姓名", "工号", "行政班", "学科"},
		{"李老师", "T01", "1班", "数学"},
	}
	for index, row := range assignments {
		cell, _ := excelize.CoordinatesToCellName(1, index+1)
		if err := workbook.SetSheetRow("任课关系", cell, &row); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := workbook.NewSheet("入口成绩"); err != nil {
		t.Fatal(err)
	}
	baselines := [][]any{
		{"行政班", "语文", "数学", "语文比值", "数学比值"},
		{"1班", "102.5", "98", "1.05", "1.1"},
	}
	for index, row := range baselines {
		cell, _ := excelize.CoordinatesToCellName(1, index+1)
		if err := workbook.SetSheetRow("入口成绩", cell, &row); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(dir, "guided.xlsx")
	if err := workbook.SaveAs(path); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestGuidedWorkbookDetectionAndMapping(t *testing.T) {
	dir := t.TempDir()
	path := guidedWorkbook(t, dir)
	workbook, err := importer.InspectWorkbook(path, importer.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(workbook.SheetNames()) != 3 {
		t.Fatalf("sheets = %+v", workbook.SheetNames())
	}
	if got := importer.BestSheet(importer.KindStudents, workbook); got != "学生名单" {
		t.Fatalf("student sheet = %q", got)
	}
	if got := importer.BestSheet(importer.KindAssignments, workbook); got != "任课关系" {
		t.Fatalf("assignment sheet = %q", got)
	}
	if got := importer.BestSheet(importer.KindBaselines, workbook); got != "入口成绩" {
		t.Fatalf("baseline sheet = %q", got)
	}
	subjects := []store.Subject{
		{Key: "chinese", Name: "语文", FullMark: 150, Enabled: true},
		{Key: "math", Name: "数学", FullMark: 150, Enabled: true},
	}
	table, ok := workbook.Sheet("学生名单")
	if !ok {
		t.Fatal("missing student sheet")
	}
	mapping := importer.AutoMapping(importer.KindStudents, table, subjects)
	if mapping[importer.FieldStudentNo] != "学号" ||
		mapping[importer.FieldClassName] != "行政班" {
		t.Fatalf("mapping = %+v", mapping)
	}
	data, issues, err := importer.ParseSheet(workbook, "学生名单", importer.KindStudents, mapping, subjects)
	if err != nil {
		t.Fatal(err)
	}
	if len(issues) != 0 {
		t.Fatalf("issues = %+v", issues)
	}
	if len(data.Students) != 2 || data.Students[0].StudentNo != "0012" ||
		data.Students[0].Track != "physics" || data.Students[1].Status != "transferred" {
		t.Fatalf("students = %+v", data.Students)
	}
	baselineTable, ok := workbook.Sheet("入口成绩")
	if !ok {
		t.Fatal("missing baseline sheet")
	}
	baselineMapping := importer.AutoMapping(importer.KindBaselines, baselineTable, subjects)
	baselineData, issues, err := importer.ParseSheet(workbook, "入口成绩",
		importer.KindBaselines, baselineMapping, subjects)
	if err != nil {
		t.Fatal(err)
	}
	if len(issues) != 0 {
		t.Fatalf("baseline issues = %+v", issues)
	}
	if len(baselineData.ClassBaselines) != 2 {
		t.Fatalf("baselines = %+v", baselineData.ClassBaselines)
	}
	if baselineData.ClassBaselines[0].Ratio == nil {
		t.Fatalf("baseline ratio missing: %+v", baselineData.ClassBaselines[0])
	}
}

func TestGuidedTemplateMatchesFields(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "template.xlsx")
	subjects := []store.Subject{
		{Key: "chinese", Name: "语文", FullMark: 150, Enabled: true},
		{Key: "math", Name: "数学", FullMark: 150, Enabled: true},
	}
	if err := importer.WriteTemplate(importer.KindStudents, subjects, path); err != nil {
		t.Fatal(err)
	}
	workbook, err := excelize.OpenFile(path)
	if err != nil {
		t.Fatal(err)
	}
	defer workbook.Close()
	if got := workbook.GetSheetList(); len(got) != 2 || got[0] != "数据" || got[1] != "说明" {
		t.Fatalf("sheets = %+v", got)
	}
	rows, err := workbook.GetRows("数据")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows = %+v", rows)
	}
	want := importer.TemplateHeaders(importer.KindStudents, subjects)
	if len(rows[0]) != len(want) {
		t.Fatalf("headers = %+v want %+v", rows[0], want)
	}
	for index := range want {
		if rows[0][index] != want[index] {
			t.Fatalf("header %d = %q want %q", index, rows[0][index], want[index])
		}
	}
}

func TestGuidedTeacherNeedsNumberOrSubject(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "teachers.xlsx")
	workbook := excelize.NewFile()
	defer workbook.Close()
	if err := workbook.SetSheetName("Sheet1", "教师名单"); err != nil {
		t.Fatal(err)
	}
	rows := [][]any{
		{"教师姓名", "工号", "学科"},
		{"李老师", "", ""},
	}
	for index, row := range rows {
		cell, err := excelize.CoordinatesToCellName(1, index+1)
		if err != nil {
			t.Fatal(err)
		}
		if err := workbook.SetSheetRow("教师名单", cell, &row); err != nil {
			t.Fatal(err)
		}
	}
	if err := workbook.SaveAs(path); err != nil {
		t.Fatal(err)
	}
	inspect, err := importer.InspectWorkbook(path, importer.Options{})
	if err != nil {
		t.Fatal(err)
	}
	table, ok := inspect.Sheet("教师名单")
	if !ok {
		t.Fatal("missing teacher sheet")
	}
	mapping := importer.AutoMapping(importer.KindTeachers, table, nil)
	data, issues, err := importer.ParseSheet(inspect, "教师名单", importer.KindTeachers, mapping, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(data.TeacherList) != 0 {
		t.Fatalf("teachers = %+v", data.TeacherList)
	}
	found := false
	for _, issue := range issues {
		if issue.Code == "teacher_identity_missing" && issue.Severity == "blocking" {
			found = true
		}
	}
	if !found {
		t.Fatalf("issues = %+v", issues)
	}
}

func TestGuidedWideTeacherSheet(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "overview.xlsx")
	workbook := excelize.NewFile()
	defer workbook.Close()
	if err := workbook.SetSheetName("Sheet1", "2026年春学期"); err != nil {
		t.Fatal(err)
	}
	rows := [][]any{
		{"年级", "类型", "选科", "班级", "班主任", "语文", "数学", "英语", "物理", "化学"},
		{"高一", "精英", "物化生", "537", "韩锋", "王丽", "程胜", "赵丽", "韩锋", "王栋"},
		{"高一", "精英", "物化生", "545", "王磊", "苗劲", "王桃英", "刘爱英", "陈凯", "张晓燕"},
		{"高一", "重点", "物化生", "546", "宋强", "", "王丽", "李丽芳", "呼颖慧", "暴海霞"},
		{"高二", "精英", "物化生", "601", "张老师", "李老师", "", "", "", ""},
	}
	for index, row := range rows {
		cell, err := excelize.CoordinatesToCellName(1, index+1)
		if err != nil {
			t.Fatal(err)
		}
		if err := workbook.SetSheetRow("2026年春学期", cell, &row); err != nil {
			t.Fatal(err)
		}
	}
	if err := workbook.SaveAs(path); err != nil {
		t.Fatal(err)
	}
	inspect, err := importer.InspectWorkbook(path, importer.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if got := importer.BestSheet(importer.KindAssignments, inspect); got != "2026年春学期" {
		t.Fatalf("assignment sheet = %q", got)
	}
	table, ok := inspect.Sheet("2026年春学期")
	if !ok {
		t.Fatal("missing sheet")
	}
	subjects := []store.Subject{
		{Key: "chinese", Name: "语文", Enabled: true},
		{Key: "math", Name: "数学", Enabled: true},
		{Key: "english", Name: "英语", Enabled: true},
		{Key: "physics", Name: "物理", Enabled: true},
		{Key: "chemistry", Name: "化学", Enabled: true},
	}
	fields := importer.FieldsForTable(importer.KindAssignments, table, subjects, nil)
	if len(fields) != 1 || fields[0].Key != importer.FieldClassName {
		t.Fatalf("fields = %+v", fields)
	}
	mapping := importer.AutoMappingFor(importer.KindAssignments, table, subjects, nil)
	if mapping[importer.FieldClassName] != "班级" {
		t.Fatalf("mapping = %+v", mapping)
	}
	data, issues, err := importer.ParseSheetFor(inspect, "2026年春学期", importer.KindAssignments, mapping, subjects, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(issues) != 0 {
		t.Fatalf("issues = %+v", issues)
	}
	if len(data.Assignments) != 15 {
		t.Fatalf("assignments = %+v", data.Assignments)
	}
	if len(data.TeacherList) != 15 {
		t.Fatalf("teachers = %+v", data.TeacherList)
	}
	if data.Assignments[0].ClassName != "537" || data.Assignments[0].Subject != "chinese" ||
		data.Assignments[0].TeacherName != "王丽" {
		t.Fatalf("first assignment = %+v", data.Assignments[0])
	}
	if len(data.Classes) != 4 {
		t.Fatalf("classes = %+v", data.Classes)
	}
	filtered, issues, err := importer.ParseSheetForGrade(inspect, "2026年春学期",
		importer.KindAssignments, mapping, subjects, nil, "g1")
	if err != nil {
		t.Fatal(err)
	}
	if len(issues) != 0 || len(filtered.Assignments) != 14 || len(filtered.Classes) != 3 {
		t.Fatalf("filtered = %+v issues = %+v", filtered.Assignments, issues)
	}
	other, _, err := importer.ParseSheetForGrade(inspect, "2026年春学期",
		importer.KindAssignments, mapping, subjects, nil, "g2")
	if err != nil {
		t.Fatal(err)
	}
	if len(other.Assignments) != 1 || other.Assignments[0].ClassName != "601" {
		t.Fatalf("other grade = %+v", other.Assignments)
	}
}

func TestParseExamTargetSheetFillsBlankTiersAsZeroWhenRowHasValue(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "targets.xlsx")
	wb := excelize.NewFile()
	defer wb.Close()
	if err := wb.SetSheetName("Sheet1", "高考目标"); err != nil {
		t.Fatal(err)
	}
	rows := [][]any{
		{"班级", "清北", "C9", "985", "211", "特控", "本科", "班级目标任务"},
		{"卓越", 2, 18, 1, 3, "", "", 24},
		{"539", "", "", "", "", "", 35, 35},
		{"空班", "", "", "", "", "", "", ""},
	}
	for i, row := range rows {
		cell, _ := excelize.CoordinatesToCellName(1, i+1)
		if err := wb.SetSheetRow("高考目标", cell, &row); err != nil {
			t.Fatal(err)
		}
	}
	if err := wb.SaveAs(path); err != nil {
		t.Fatal(err)
	}
	inspect, err := importer.InspectWorkbook(path, importer.Options{})
	if err != nil {
		t.Fatal(err)
	}
	table, ok := inspect.Sheet("高考目标")
	if !ok {
		t.Fatal("missing sheet 高考目标")
	}
	tiers := importer.DefaultTiers()
	mapping := importer.AutoMappingFor(importer.KindTargets, table, nil, tiers)
	data, issues, err := importer.ParseSheetFor(inspect, "高考目标", importer.KindTargets, mapping, nil, tiers)
	if err != nil {
		t.Fatal(err)
	}
	if len(issues) != 0 {
		t.Fatalf("unexpected issues: %+v", issues)
	}
	if len(data.ClassTargets) != 3 {
		t.Fatalf("expected 3 class targets, got %d", len(data.ClassTargets))
	}
	// 卓越: 清北=2, C9=18, 985=1, 211=3, 留空的特控与本科自动补 0, 单科目标=24
	zy := data.ClassTargets[0]
	if zy.Counts["special_control"] == nil || *zy.Counts["special_control"] != 0 ||
		zy.Counts["undergraduate"] == nil || *zy.Counts["undergraduate"] != 0 ||
		zy.Counts["single_subject"] == nil || *zy.Counts["single_subject"] != 24 {
		t.Fatalf("expected blank tiers filled with 0 and single_subject=24 for 卓越, got %+v", zy.Counts)
	}
	// 539: 仅本科=35, 其余 5 档自动补 0
	c539 := data.ClassTargets[1]
	for _, tk := range []string{"qingbei", "c9", "project985", "project211", "special_control"} {
		if c539.Counts[tk] == nil || *c539.Counts[tk] != 0 {
			t.Fatalf("expected blank tier %s = 0 for 539, got %+v", tk, c539.Counts)
		}
	}
	if c539.Counts["undergraduate"] == nil || *c539.Counts["undergraduate"] != 35 {
		t.Fatalf("expected undergraduate=35 for 539, got %+v", c539.Counts)
	}
	// 空班: 整行全空，保持 Counts 为空以触发零目标拦截
	empty := data.ClassTargets[2]
	if len(empty.Counts) != 0 {
		t.Fatalf("expected empty row to stay missing, got %+v", empty.Counts)
	}
}

func TestWideAssignmentSheetHeadTeachersTypoAndGradeMismatch(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "wide_head.xlsx")
	wb := excelize.NewFile()
	defer wb.Close()
	if err := wb.SetSheetName("Sheet1", "任课总表"); err != nil {
		t.Fatal(err)
	}
	rows := [][]any{
		{"年级", "班级", "班主任", "语文", "数学", "政治"},
		{"高二", "522", "赵维峰", "王丽", "程胜", "赵维锋"},
		{"高二", "531", "陈凯", "李红", "陈凯", "周明"},
	}
	for i, row := range rows {
		cell, err := excelize.CoordinatesToCellName(1, i+1)
		if err != nil {
			t.Fatal(err)
		}
		if err := wb.SetSheetRow("任课总表", cell, &row); err != nil {
			t.Fatal(err)
		}
	}
	if err := wb.SaveAs(path); err != nil {
		t.Fatal(err)
	}
	inspect, err := importer.InspectWorkbook(path, importer.Options{})
	if err != nil {
		t.Fatal(err)
	}
	table, ok := inspect.Sheet("任课总表")
	if !ok {
		t.Fatal("missing sheet")
	}
	subjects := []store.Subject{
		{Key: "chinese", Name: "语文", Enabled: true},
		{Key: "math", Name: "数学", Enabled: true},
		{Key: "politics", Name: "政治", Enabled: true},
	}
	mapping := importer.AutoMappingFor(importer.KindAssignments, table, subjects, nil)

	// 1. 高二解析：提取班主任，531 消歧到数学，522 触发赵维峰/赵维锋同姓 1 字错字提醒。
	data, issues, err := importer.ParseSheetForGrade(inspect, "任课总表", importer.KindAssignments, mapping, subjects, nil, store.PhaseG2)
	if err != nil {
		t.Fatal(err)
	}
	if len(data.HeadTeachers) != 2 {
		t.Fatalf("HeadTeachers = %+v, want 2", data.HeadTeachers)
	}
	if data.HeadTeachers[0].ClassName != "522" || data.HeadTeachers[0].TeacherName != "赵维峰" {
		t.Fatalf("head[0] = %+v", data.HeadTeachers[0])
	}
	if data.HeadTeachers[1].ClassName != "531" || data.HeadTeachers[1].TeacherName != "陈凯" || data.HeadTeachers[1].SubjectHint != "math" {
		t.Fatalf("head[1] = %+v, want SubjectHint=math", data.HeadTeachers[1])
	}
	foundTypo := false
	for _, iss := range issues {
		if iss.Code == "head_teacher_typo_candidate" && len(iss.Args) == 4 && iss.Args[1] == "赵维峰" && iss.Args[3] == "赵维锋" {
			foundTypo = true
		}
	}
	if !foundTypo {
		t.Fatalf("expected head_teacher_typo_candidate for 赵维峰/赵维锋, got %+v", issues)
	}

	// 2. 用高三阶段解析仅含高二的宽表：返回明确年级不匹配问题 no_rows_grade_mismatch。
	g3Data, g3Issues, err := importer.ParseSheetForGrade(inspect, "任课总表", importer.KindAssignments, mapping, subjects, nil, store.PhaseG3)
	if err != nil {
		t.Fatal(err)
	}
	if len(g3Data.Assignments) != 0 {
		t.Fatalf("expected 0 assignments for g3, got %d", len(g3Data.Assignments))
	}
	if len(g3Issues) != 1 || g3Issues[0].Code != "no_rows_grade_mismatch" ||
		len(g3Issues[0].Args) < 2 || g3Issues[0].Args[0] != store.PhaseG3 || g3Issues[0].Args[1] != store.PhaseG2 {
		t.Fatalf("expected no_rows_grade_mismatch(g3, g2), got %+v", g3Issues)
	}
}

func TestExamScoreSheetSkipsHuizongAndKeepsNonEmptyIDCol(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "scores_summary.xlsx")
	wb := excelize.NewFile()
	defer wb.Close()
	rows := [][]any{
		{"学号", "姓名", "班级", "语文", "数学"},
		{"2024001", "张三", "513", 110, 125},
		{"", "汇总行", "513 汇总", 105, 118},
		{"", "小计行", "小计", 105, 118},
		{"", "李四", "513", 99, 108},
	}
	for i, row := range rows {
		cell, err := excelize.CoordinatesToCellName(1, i+1)
		if err != nil {
			t.Fatal(err)
		}
		if err := wb.SetSheetRow("Sheet1", cell, &row); err != nil {
			t.Fatal(err)
		}
	}
	if err := wb.SaveAs(path); err != nil {
		t.Fatal(err)
	}
	inspect, err := importer.InspectWorkbook(path, importer.Options{})
	if err != nil {
		t.Fatal(err)
	}
	table, ok := inspect.Sheet("Sheet1")
	if !ok {
		t.Fatal("missing Sheet1")
	}
	subjects := []store.Subject{
		{Key: "chinese", Name: "语文", Enabled: true},
		{Key: "math", Name: "数学", Enabled: true},
	}
	mapping := importer.AutoMappingFor(importer.KindScores, table, subjects, nil)
	data, issues, err := importer.ParseSheetFor(inspect, "Sheet1", importer.KindScores, mapping, subjects, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(data.Students) != 1 || data.Students[0].Name != "张三" {
		t.Fatalf("students = %+v, want only 张三", data.Students)
	}
	// 汇总/小计行应自动跳过，仅第 5 行缺学号的李四触发 missing_field 且 Column 非空。
	if len(issues) != 1 || issues[0].Code != "missing_field" || issues[0].Row != 5 || issues[0].Column == "" {
		t.Fatalf("issues = %+v, want single missing_field at row 5 with non-empty column", issues)
	}
}
