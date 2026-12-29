package importer

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"tally/internal/assessment"
	"tally/internal/excel"
	"tally/internal/store"
)

// 可引导导入的数据项。
const (
	KindClasses      = "classes"
	KindStudents     = "students"
	KindTeachers     = "teachers"
	KindAssignments  = "assignments"
	KindBaselines    = "baselines"
	KindScores       = "scores"
	KindCutoffs      = "cutoffs"
	KindTargets      = "targets"
	KindSchoolRoster = "school_roster"
)

// 导入向导使用的标准字段。
const (
	FieldClassName     = "class_name"
	FieldStudentNo     = "student_no"
	FieldName          = "name"
	FieldTrack         = "track"
	FieldElective      = "elective"
	FieldStatus        = "status"
	FieldTotalScore    = "total_score"
	FieldNote          = "note"
	FieldWalking       = "walking"
	FieldJapanese      = "japanese"
	FieldTeacherName   = "teacher_name"
	FieldTeacherNo     = "teacher_no"
	FieldSubject       = "subject"
	FieldGrade         = "grade"
	FieldClassType     = "class_type"
	FieldHeadTeacher   = "head_teacher"
	FieldExamNo        = "exam_no"
	FieldCandidateNo   = "candidate_no"
	FieldCutoffSubject = "cutoff_subject"
	FieldCutoffTrack   = "cutoff_track"
	FieldCutoffTier    = "cutoff_tier"
	FieldCutoffValue   = "cutoff_value"
)

// Workbook 是已经读取到内存的工作簿。
type Workbook struct {
	Path          string
	FileHash      string
	Format        string
	ConvertedPath string
	Conversion    string
	Tables        []excel.Table
}

// Field 是导入向导要求用户映射的一个标准字段。
type Field struct {
	Key      string
	Required bool
}

// InspectWorkbook 读取工作簿的工作表、表头和预览行。
func InspectWorkbook(path string, options Options) (*Workbook, error) {
	report := store.ImportReport{
		Path:   path,
		Format: strings.TrimPrefix(strings.ToLower(extension(path)), "."),
	}
	hash, err := fileHash(path)
	if err != nil {
		return nil, err
	}
	report.FileHash = hash
	readPath := path
	if strings.EqualFold(extension(path), ".xls") {
		dir := options.ConversionDir
		if dir == "" {
			return nil, fmt.Errorf("导入旧版文件需要转换目录")
		}
		converted, err := (excel.Converter{SofficePath: options.SofficePath}).Convert(path, dir)
		if err != nil {
			return nil, err
		}
		readPath = converted
		report.ConvertedPath = converted
		report.Format = "xls"
		report.Conversion = "libreoffice"
	}
	tables, err := excel.ReadTablesFromPath(readPath)
	if err != nil {
		return nil, err
	}
	if len(tables) == 0 {
		return nil, fmt.Errorf("工作簿 %s 没有工作表", path)
	}
	return &Workbook{
		Path:          path,
		FileHash:      hash,
		Format:        report.Format,
		ConvertedPath: report.ConvertedPath,
		Conversion:    report.Conversion,
		Tables:        tables,
	}, nil
}

func extension(path string) string {
	index := strings.LastIndex(path, ".")
	if index < 0 {
		return ""
	}
	return path[index:]
}

// SheetNames 返回全部工作表名称。
func (w *Workbook) SheetNames() []string {
	names := make([]string, 0, len(w.Tables))
	for _, table := range w.Tables {
		names = append(names, table.Sheet)
	}
	return names
}

// Sheet 按名称读取一个工作表。
func (w *Workbook) Sheet(name string) (excel.Table, bool) {
	for _, table := range w.Tables {
		if table.Sheet == name {
			return table, true
		}
	}
	return excel.Table{}, false
}

// DetectSheet 按数据项判断工作表的匹配程度，返回 0 表示不匹配。
func DetectSheet(kind string, table excel.Table) int {
	headers := table.Headers
	score := 0
	switch kind {
	case KindClasses:
		if findHeader(headers, "班级名称", "班级", "行政班") >= 0 && findHeader(headers, "姓名", "学号", "考号") < 0 {
			score = 20
		}
	case KindStudents:
		hasID := findHeader(headers, "学号", "考号", "考生号", "学籍号") >= 0
		hasName := findHeader(headers, "姓名", "学生姓名") >= 0
		hasClass := findHeader(headers, "班级", "行政班") >= 0
		hasHeadTeacher := findHeader(headers, "班主任") >= 0
		hasElective := findHeader(headers, "选科", "选科组合", "科目组合") >= 0
		hasEntryTotal := findHeader(headers, "中考成绩", "中考总分", "入口总分") >= 0
		if hasID && hasName {
			score = 20
			if hasEntryTotal || hasElective {
				score = 30
			}
		} else if hasName && hasClass && !hasHeadTeacher && (hasElective || hasEntryTotal || countSubjectHeaders(headers) >= 2) {
			score = 25
			if hasEntryTotal || hasElective {
				score = 30
			}
		}
	case KindTeachers:
		if findHeader(headers, "教师姓名", "任课教师", "教师") >= 0 &&
			findHeader(headers, "学科", "科目", "工号", "教师工号") >= 0 &&
			findHeader(headers, "班级", "行政班") < 0 {
			score = 20
		} else if wideAssignmentTable(table) {
			score = 20
		}
	case KindAssignments:
		if findHeader(headers, "教师姓名", "任课教师", "教师") >= 0 &&
			findHeader(headers, "学科", "科目") >= 0 &&
			findHeader(headers, "班级", "行政班") >= 0 {
			score = 20
		} else if wideAssignmentTable(table) {
			score = 20
		}
	case KindBaselines:
		if findHeader(headers, "班级", "行政班") >= 0 && hasBaselineSubject(headers) &&
			findHeader(headers, "姓名", "学生姓名", "学号", "考号", "考生号", "学籍号") < 0 {
			score = 20
		}
	case KindScores:
		if findHeader(headers, "考号", "学号", "考生号", "学籍号") >= 0 && findHeader(headers, "姓名", "学生姓名") >= 0 &&
			findHeader(headers, "中考成绩", "中考总分", "入口总分") < 0 &&
			countSubjectHeaders(headers) >= 2 {
			score = 20
		}
	case KindCutoffs:
		if findHeader(headers, "科目") >= 0 && findHeader(headers, "本科线", "特控线", "分数线", "总分线") >= 0 {
			score = 20
		}
	case KindTargets:
		if findHeader(headers, "班级", "行政班") >= 0 && findHeader(headers, "档位", "清北", "C9", "985", "211", "特控", "本科") >= 0 {
			score = 20
		}
	case KindSchoolRoster:
		if wideAssignmentTable(table) {
			score = 40
			if gradeColumnIndex(table) >= 0 {
				score += 10
			}
			if findHeader(headers, "班主任") >= 0 {
				score += 10
			}
			if findHeader(headers, "类型", "班型", "班级类型") >= 0 {
				score += 5
			}
			if findHeader(headers, "选科", "选科组合", "科目组合") >= 0 {
				score += 5
			}
		}
	}
	if score == 0 {
		return 0
	}
	switch kind {
	case KindScores:
		// 完整成绩表行数最多，用实际行数区分按班级拆分的表。
		score += len(table.Rows)
	default:
		score += rowScore(table.Rows)
	}
	switch {
	case kind == KindStudents && (strings.Contains(table.Sheet, "学生") || strings.Contains(table.Sheet, "名单") || strings.Contains(table.Sheet, "基础数据")):
		score += 20
	case kind == KindTeachers && (strings.Contains(table.Sheet, "教师") || strings.Contains(table.Sheet, "任课")):
		score += 20
	case kind == KindAssignments && (strings.Contains(table.Sheet, "任课") || strings.Contains(table.Sheet, "排课")):
		score += 20
	case kind == KindSchoolRoster && (strings.Contains(table.Sheet, "任课") || strings.Contains(table.Sheet, "教师") || strings.Contains(table.Sheet, "一览") || strings.Contains(table.Sheet, "学期")):
		score += 20
	case kind == KindBaselines && strings.Contains(table.Sheet, "基数"):
		score += 20
	case kind == KindClasses && (strings.Contains(table.Sheet, "班级") || strings.Contains(table.Sheet, "结构")):
		score += 20
	case kind == KindScores && (table.Sheet == "总" || table.Sheet == "汇总" ||
		strings.Contains(table.Sheet, "总成绩")):
		score += 20
	case kind == KindCutoffs && strings.Contains(table.Sheet, "分数线"):
		score += 20
	case kind == KindTargets && strings.Contains(table.Sheet, "目标"):
		score += 20
	}
	return score
}

// countSubjectHeaders 统计表头里学科列的数量。
func countSubjectHeaders(headers []string) int {
	count := 0
	for _, header := range headers {
		if _, ok := subjectAliases[strings.TrimSpace(header)]; ok {
			count++
		}
	}
	return count
}

// wideAssignmentTable 判断是不是教师一览的宽表：一行一个班，每个学科一列。
func wideAssignmentTable(table excel.Table) bool {
	if findHeader(table.Headers, "班级", "行政班") < 0 {
		return false
	}
	if findHeader(table.Headers, "教师姓名", "任课教师", "教师", "学科", "科目") >= 0 {
		return false
	}
	if findHeader(table.Headers, "考号", "学号", "考生号", "学籍号") >= 0 {
		return false
	}
	if findHeader(table.Headers, "姓名", "学生姓名", "中考成绩", "中考总分", "入口总分", "班级人数", "语均", "数均", "总均") >= 0 {
		return false
	}
	subjects := 0
	for _, header := range table.Headers {
		if _, ok := rosterSubjectAliases[strings.TrimSpace(header)]; ok {
			subjects++
		}
	}
	return subjects >= 2
}

// BestSheet 返回数据项最匹配的工作表，找不到时返回空字符串。
func BestSheet(kind string, workbook *Workbook) string {
	best := ""
	bestScore := 0
	for _, table := range workbook.Tables {
		score := DetectSheet(kind, table)
		if score > bestScore {
			best = table.Sheet
			bestScore = score
		}
	}
	return best
}

func hasBaselineSubject(headers []string) bool {
	for _, header := range headers {
		cleaned := strings.TrimSpace(header)
		if cleaned == "" {
			continue
		}
		if _, ok := baselineHeaders[cleaned]; ok {
			return true
		}
		for _, subject := range baselineSubjectLabels {
			if cleaned == subject || cleaned == subject+"均分" || cleaned == subject+"平均分" {
				return true
			}
		}
	}
	return false
}

// DefaultTiers 返回内置方案的档位，用于模板和默认映射。
func DefaultTiers() []string {
	config := assessment.DefaultConfig()
	keys := make([]string, 0, len(config.Tiers))
	for _, tier := range config.Tiers {
		keys = append(keys, tier.Key)
	}
	return keys
}

// Fields 返回一个数据项在向导里需要映射的字段。
func Fields(kind string, subjects []store.Subject) []Field {
	return FieldsFor(kind, subjects, DefaultTiers())
}

// FieldsFor 返回一个数据项在向导里需要映射的字段，档位来自当前方案。
func FieldsFor(kind string, subjects []store.Subject, tiers []string) []Field {
	switch kind {
	case KindClasses:
		return []Field{{Key: FieldClassName, Required: true}}
	case KindStudents:
		fields := []Field{
			{Key: FieldName, Required: true},
			{Key: FieldClassName, Required: true},
			{Key: FieldStudentNo},
			{Key: FieldTrack},
			{Key: FieldElective},
			{Key: FieldStatus},
			{Key: FieldTotalScore},
			{Key: FieldNote},
			{Key: FieldWalking},
			{Key: FieldJapanese},
		}
		for _, subject := range subjects {
			if !subject.Enabled || !isAssessedSubjectForImport(subjects, subject) || subject.Key == "japanese" {
				continue
			}
			fields = append(fields, Field{Key: "entry:" + subject.Key})
		}
		return fields
	case KindTeachers:
		return []Field{
			{Key: FieldTeacherName, Required: true},
			{Key: FieldTeacherNo},
			{Key: FieldSubject},
		}
	case KindAssignments:
		return []Field{
			{Key: FieldTeacherName, Required: true},
			{Key: FieldTeacherNo},
			{Key: FieldClassName, Required: true},
			{Key: FieldSubject, Required: true},
		}
	case KindBaselines:
		fields := []Field{{Key: FieldClassName, Required: true}}
		for _, subject := range subjects {
			if !subject.Enabled || !isAssessedSubjectForImport(subjects, subject) || subject.Key == "japanese" {
				continue
			}
			fields = append(fields,
				Field{Key: "subject:" + subject.Key},
				Field{Key: "ratio:" + subject.Key})
		}
		return fields
	case KindSchoolRoster:
		return []Field{
			{Key: FieldGrade},
			{Key: FieldClassType},
			{Key: FieldElective},
			{Key: FieldClassName, Required: true},
			{Key: FieldHeadTeacher},
		}
	case KindScores:
		fields := []Field{
			{Key: FieldStudentNo, Required: true},
			{Key: FieldName},
			{Key: FieldClassName},
			{Key: FieldTrack},
			{Key: FieldElective},
			{Key: FieldJapanese},
			{Key: FieldTotalScore},
		}
		for _, subject := range subjects {
			if !subject.Enabled || !isAssessedSubjectForImport(subjects, subject) || subject.Key == "japanese" {
				continue
			}
			fields = append(fields, Field{Key: "score:" + subject.Key})
		}
		return fields
	case KindCutoffs:
		return []Field{
			{Key: FieldCutoffSubject},
			{Key: FieldCutoffTrack},
			{Key: FieldCutoffTier},
			{Key: FieldCutoffValue, Required: true},
		}
	case KindTargets:
		fields := []Field{{Key: FieldClassName, Required: true}}
		hasSingle := false
		for _, tier := range tiers {
			if tier == "single_subject" {
				hasSingle = true
			}
			fields = append(fields, Field{Key: "tier:" + tier})
		}
		if !hasSingle {
			fields = append(fields, Field{Key: "tier:single_subject"})
		}
		return fields
	default:
		return nil
	}
}

// FieldsForTable 返回某个工作表在向导里需要映射的字段。教师一览的宽表
// 只有一个行政班列需要指定，学科列按表头自动识别。
func FieldsForTable(kind string, table excel.Table, subjects []store.Subject, tiers []string) []Field {
	if kind == KindAssignments && wideAssignmentTable(table) {
		return []Field{{Key: FieldClassName, Required: true}}
	}
	if kind == KindTeachers && wideAssignmentTable(table) {
		return nil
	}
	if kind == KindCutoffs && wideCutoffTable(table) {
		return nil
	}
	return FieldsFor(kind, subjects, tiers)
}

// AutoMapping 按表头同义词生成默认列名映射。
func AutoMapping(kind string, table excel.Table, subjects []store.Subject) map[string]string {
	return AutoMappingFor(kind, table, subjects, DefaultTiers())
}

// AutoMappingFor 按表头同义词生成默认列名映射，档位来自当前方案。
func AutoMappingFor(kind string, table excel.Table, subjects []store.Subject, tiers []string) map[string]string {
	mapping := map[string]string{}
	for _, field := range FieldsForTable(kind, table, subjects, tiers) {
		if header := matchHeader(field.Key, table.Headers, subjects); header != "" {
			mapping[field.Key] = header
		}
	}
	if (kind == KindAssignments && wideAssignmentTable(table)) || kind == KindSchoolRoster {
		for _, subject := range subjects {
			if !subject.Enabled {
				continue
			}
			if idx := findRosterSubjectColumn(table.Headers, subject); idx >= 0 {
				mapping["subject:"+subject.Key] = table.Headers[idx]
			} else if header := matchHeader("subject:"+subject.Key, table.Headers, subjects); header != "" {
				mapping["subject:"+subject.Key] = header
			}
		}
	}
	return mapping
}

func matchHeader(key string, headers []string, subjects []store.Subject) string {
	names := fieldAliases(key)
	for _, name := range names {
		if index := findHeader(headers, name); index >= 0 {
			return headers[index]
		}
	}
	if strings.HasPrefix(key, "subject:") || strings.HasPrefix(key, "ratio:") {
		subjectKey := strings.TrimPrefix(strings.TrimPrefix(key, "subject:"), "ratio:")
		subject := subjectByKey(subjects, subjectKey)
		if subject == nil {
			return ""
		}
		prefix := ""
		if strings.HasPrefix(key, "ratio:") {
			prefix = "ratio"
		}
		// 入口成绩存班级均分，先匹配「语均」这类均分列，再回退到学科总名列。
		if prefix == "" {
			for _, header := range headers {
				name := strings.TrimSpace(header)
				if alias, ok := baselineHeaders[name]; ok && alias == subjectKey {
					return header
				}
				if name == subject.Name+"均" || name == subject.Name+"均分" || name == subject.Name+"平均分" {
					return header
				}
			}
		}
		for _, header := range headers {
			name := strings.TrimSpace(header)
			if name == subject.Name && prefix == "" {
				return header
			}
			if prefix == "ratio" {
				alias, hasAlias := baselineRatioHeaders[subjectKey]
				if name == subject.Name+"比值" || name == subject.Name+"基" ||
					(hasAlias && name == alias) {
					return header
				}
			}
		}
	}
	if strings.HasPrefix(key, "score:") || strings.HasPrefix(key, "entry:") {
		subjectKey := strings.TrimPrefix(strings.TrimPrefix(key, "score:"), "entry:")
		subject := subjectByKey(subjects, subjectKey)
		if subject == nil {
			return ""
		}
		for _, header := range headers {
			name := strings.TrimSpace(header)
			if name == subject.Name || name == subject.Name+"成绩" || name == subject.Name+"分数" || name == "中考"+subject.Name {
				return header
			}
			if alias, ok := subjectAliases[name]; ok && alias == subjectKey {
				return header
			}
		}
	}
	if strings.HasPrefix(key, "tier:") {
		tierKey := strings.TrimPrefix(key, "tier:")
		label := tierLabel(tierKey)
		if label == "" {
			return ""
		}
		for _, header := range headers {
			name := strings.TrimSpace(header)
			if name == label || strings.HasPrefix(name, label+"目标") ||
				strings.HasPrefix(name, label+"-") {
				return header
			}
			if alias, ok := tierAliases[name]; ok && alias == tierKey {
				return header
			}
		}
	}
	return ""
}

func fieldAliases(key string) []string {
	switch key {
	case FieldClassName:
		return []string{"班级名称", "行政班", "班级", "班"}
	case FieldStudentNo:
		return []string{"学号", "考号", "考生号", "学籍号"}
	case FieldName:
		return []string{"姓名", "学生姓名"}
	case FieldTrack:
		return []string{"选科类别", "类别", "科类"}
	case FieldElective:
		return []string{"选科", "选科组合", "科目组合"}
	case FieldStatus:
		return []string{"学籍状态", "状态", "学生状态"}
	case FieldTotalScore:
		return []string{"中考成绩", "中考总分", "入口总分", "总分"}
	case FieldNote:
		return []string{"备注", "说明", "异动说明"}
	case FieldWalking:
		return []string{"是否走班", "走班"}
	case FieldJapanese:
		return []string{"日语", "小语种", "外语语种"}
	case FieldTeacherName:
		return []string{"教师姓名", "任课教师", "教师", "姓名"}
	case FieldTeacherNo:
		return []string{"教师工号", "工号", "教工号"}
	case FieldSubject:
		return []string{"学科", "科目", "任教学科"}
	case FieldGrade:
		return []string{"年级", "级", "Grade", "Stage"}
	case FieldClassType:
		return []string{"类型", "班型", "班级类型"}
	case FieldHeadTeacher:
		return []string{"班主任"}
	case FieldExamNo:
		return []string{"考号", "考试号", "准考证号"}
	case FieldCandidateNo:
		return []string{"考生号", "报名号"}
	case FieldCutoffSubject:
		return []string{"科目", "学科"}
	case FieldCutoffTrack:
		return []string{"类别", "科类", "选科类别"}
	case FieldCutoffTier:
		return []string{"档位", "批次", "分数线类型"}
	case FieldCutoffValue:
		return []string{"分数线", "本科线", "分数"}
	default:
		return nil
	}
}

func tierLabel(key string) string {
	switch key {
	case "qingbei":
		return "清北"
	case "c9":
		return "C9"
	case "project985":
		return "985"
	case "project211":
		return "211"
	case "special_control":
		return "特控"
	case "undergraduate":
		return "本科"
	case "single_subject":
		return "单科"
	default:
		return key
	}
}

func findHeader(headers []string, names ...string) int {
	for _, name := range names {
		for index, header := range headers {
			if strings.TrimSpace(header) == name {
				return index
			}
		}
	}
	return -1
}

func subjectByKey(subjects []store.Subject, key string) *store.Subject {
	for index := range subjects {
		if subjects[index].Key == key {
			return &subjects[index]
		}
	}
	return nil
}

func subjectByName(subjects []store.Subject, text string) (string, bool) {
	text = strings.TrimSpace(text)
	if text == "" {
		return "", false
	}
	if key, ok := rosterSubjectAliases[text]; ok {
		return key, true
	}
	for _, subject := range subjects {
		if subject.Key == text || subject.Name == text {
			return subject.Key, true
		}
	}
	return "", false
}

// ParseSheet 按列名映射解析一个工作表。
func ParseSheet(workbook *Workbook, sheet, kind string, mapping map[string]string, subjects []store.Subject) (store.ImportData, []store.ImportIssue, error) {
	return ParseSheetFor(workbook, sheet, kind, mapping, subjects, DefaultTiers())
}

// ParseSheetFor 按列名映射解析一个工作表，档位来自当前方案。
func ParseSheetFor(workbook *Workbook, sheet, kind string, mapping map[string]string, subjects []store.Subject, tiers []string) (store.ImportData, []store.ImportIssue, error) {
	return ParseSheetForGrade(workbook, sheet, kind, mapping, subjects, tiers, "")
}

// ParseSheetForGrade 按列名映射解析一个工作表，并只保留指定年级的数据。
// 教师一览这类跨年级的工作簿用它把行归到当前阶段。
func ParseSheetForGrade(workbook *Workbook, sheet, kind string, mapping map[string]string, subjects []store.Subject, tiers []string, grade string) (store.ImportData, []store.ImportIssue, error) {
	table, ok := workbook.Sheet(sheet)
	if !ok {
		return store.ImportData{}, nil, fmt.Errorf("工作簿中没有工作表 %q", sheet)
	}
	switch kind {
	case KindClasses:
		return parseClassSheet(table, mapping)
	case KindStudents:
		return parseRosterSheet(table, mapping, subjects)
	case KindTeachers:
		return parseTeacherSheet(table, mapping, subjects, grade)
	case KindAssignments:
		return parseAssignmentSheet(table, mapping, subjects, grade)
	case KindBaselines:
		return parseBaselineSheet(table, mapping, subjects)
	case KindScores:
		return parseExamScoreSheet(table, mapping, subjects)
	case KindCutoffs:
		if wideCutoffTable(table) {
			return parseWideCutoffSheet(table, subjects)
		}
		return parseExamCutoffSheet(table, mapping, subjects)
	case KindTargets:
		return parseExamTargetSheet(table, mapping, tiers)
	default:
		return store.ImportData{}, nil, fmt.Errorf("未知的数据项 %q", kind)
	}
}

func columnIndex(table excel.Table, mapping map[string]string, key string) int {
	header := mapping[key]
	if header == "" {
		return -1
	}
	for index, value := range table.Headers {
		if value == header {
			return index
		}
	}
	return -1
}

func invalidNumberIssue(row int, column, text string) store.ImportIssue {
	return store.ImportIssue{
		Severity: "blocking", Row: row, Column: column, Code: "invalid_number",
		Args: []string{text},
	}
}

func missingFieldIssue(row int, column string) store.ImportIssue {
	return store.ImportIssue{
		Severity: "blocking", Row: row, Column: column, Code: "missing_field",
	}
}

func parseClassSheet(table excel.Table, mapping map[string]string) (store.ImportData, []store.ImportIssue, error) {
	column := columnIndex(table, mapping, FieldClassName)
	if column < 0 {
		return store.ImportData{}, nil, fmt.Errorf("工作表 %s 缺少班级名称列", table.Sheet)
	}
	data := store.ImportData{}
	var issues []store.ImportIssue
	seen := map[string]bool{}
	for _, row := range table.Rows {
		name := normalizeClassName(valueAt(row.Values, column))
		if name == "" {
			continue
		}
		if skipSummaryRow(name) {
			continue
		}
		if seen[name] {
			issues = append(issues, store.ImportIssue{
				Severity: "warning", Row: row.Number, Column: mapping[FieldClassName],
				Code: "duplicate_class", Args: []string{name},
			})
			continue
		}
		seen[name] = true
		data.Classes = append(data.Classes, name)
	}
	if len(data.Classes) == 0 {
		issues = append(issues, store.ImportIssue{
			Severity: "blocking", Row: table.HeaderRow, Column: mapping[FieldClassName],
			Code: "no_rows",
		})
	}
	return data, issues, nil
}

func parseRosterSheet(table excel.Table, mapping map[string]string, subjects []store.Subject) (store.ImportData, []store.ImportIssue, error) {
	numberColumn := columnIndex(table, mapping, FieldStudentNo)
	candColumn := columnIndex(table, mapping, FieldCandidateNo)
	nameColumn := columnIndex(table, mapping, FieldName)
	classColumn := columnIndex(table, mapping, FieldClassName)
	if nameColumn < 0 || classColumn < 0 {
		return store.ImportData{}, nil, fmt.Errorf("工作表 %s 缺少姓名或者行政班列", table.Sheet)
	}
	data := store.ImportData{}
	var issues []store.ImportIssue
	seen := map[string]bool{}
	classNames := map[string]bool{}
	columns := map[string]int{}
	mappedCols := map[int]bool{
		nameColumn:  true,
		classColumn: true,
	}
	if numberColumn >= 0 {
		mappedCols[numberColumn] = true
	}
	if candColumn >= 0 {
		mappedCols[candColumn] = true
	}
	for _, key := range []string{FieldTrack, FieldElective, FieldStatus, FieldTotalScore, FieldNote, FieldWalking, FieldJapanese} {
		if index := columnIndex(table, mapping, key); index >= 0 {
			columns[key] = index
			mappedCols[index] = true
		}
	}
	type entryColumn struct {
		subject string
		index   int
	}
	var entryColumns []entryColumn
	for _, subject := range subjects {
		if index := columnIndex(table, mapping, "entry:"+subject.Key); index >= 0 {
			entryColumns = append(entryColumns, entryColumn{subject: subject.Key, index: index})
			mappedCols[index] = true
		}
	}
	var unnamedCols []int
	for col := range table.Headers {
		if !mappedCols[col] && strings.TrimSpace(table.Headers[col]) == "" {
			unnamedCols = append(unnamedCols, col)
		}
	}
	_, hasTotalScoreCol := columns[FieldTotalScore]
	hasEntryScoreCols := hasTotalScoreCol || len(entryColumns) > 0

	for _, row := range table.Rows {
		studentNo := strings.TrimSpace(valueAt(row.Values, numberColumn))
		candCode := strings.TrimSpace(valueAt(row.Values, candColumn))
		name := store.NormalizePersonName(valueAt(row.Values, nameColumn))
		className := normalizeClassName(valueAt(row.Values, classColumn))
		if studentNo == "" && candCode == "" && name == "" && className == "" {
			continue
		}
		if className != "" && skipSummaryRow(className) {
			continue
		}
		if name != "" && (name == "总计" || name == "合计" || strings.HasPrefix(name, "备注") || strings.HasPrefix(name, "说明")) {
			continue
		}
		if name == "" {
			issues = append(issues, missingFieldIssue(row.Number, mapping[FieldName]))
			continue
		}
		if className == "" {
			issues = append(issues, missingFieldIssue(row.Number, mapping[FieldClassName]))
			continue
		}
		if studentNo != "" {
			if seen[studentNo] {
				issues = append(issues, store.ImportIssue{
					Severity: "blocking", Row: row.Number, Column: mapping[FieldStudentNo],
					Code: "duplicate_student", Args: []string{studentNo},
				})
				continue
			}
			seen[studentNo] = true
		}
		classNames[className] = true
		student := store.ImportStudent{
			StudentNo:     studentNo,
			CandidateCode: candCode,
			Name:          name,
			ClassName:     className,
			Scores:        map[string]float64{},
			SourceSheet:   table.Sheet,
			SourceRow:     row.Number,
		}
		if index, ok := columns[FieldElective]; ok {
			student.Elective = valueAt(row.Values, index)
		}
		if index, ok := columns[FieldTrack]; ok {
			student.Track = trackFromText(valueAt(row.Values, index))
		}
		if student.Track == "" {
			student.Track = trackFromElective(student.Elective)
		}
		if index, ok := columns[FieldStatus]; ok {
			text := valueAt(row.Values, index)
			student.Status = statusValue(text)
			if text != "" && student.Status == "" {
				issues = append(issues, store.ImportIssue{
					Severity: "warning", Row: row.Number, Column: mapping[FieldStatus],
					Code: "unknown_status", Args: []string{text},
				})
			}
		}
		if student.Status == "" {
			student.Status = "active"
		}
		if index, ok := columns[FieldWalking]; ok {
			student.Walking = flagValue(valueAt(row.Values, index))
		}
		var noteParts []string
		seenNotes := map[string]bool{}
		addNotePart := func(raw string) {
			txt := strings.TrimSpace(raw)
			if txt != "" && !seenNotes[txt] {
				seenNotes[txt] = true
				noteParts = append(noteParts, txt)
			}
		}
		if index, ok := columns[FieldNote]; ok {
			addNotePart(valueAt(row.Values, index))
		}
		for _, col := range unnamedCols {
			if col < len(row.Values) {
				addNotePart(row.Values[col])
			}
		}
		student.Note = strings.Join(noteParts, "; ")

		if index, ok := columns[FieldJapanese]; ok {
			student.Japanese = flagValue(valueAt(row.Values, index))
		}
		if strings.Contains(student.Note, "日语") || strings.Contains(student.Elective, "日语") {
			student.Japanese = true
		}
		if index, ok := columns[FieldTotalScore]; ok {
			text := valueAt(row.Values, index)
			if text != "" {
				number, status := parseNumber(text)
				switch status {
				case numberOK:
					if number >= 0 {
						student.TotalScore = &number
					} else {
						issues = append(issues, invalidNumberIssue(row.Number, mapping[FieldTotalScore], text))
					}
				case numberFlag, numberEmpty:
				default:
					issues = append(issues, invalidNumberIssue(row.Number, mapping[FieldTotalScore], text))
				}
			}
		}
		for _, ec := range entryColumns {
			text := valueAt(row.Values, ec.index)
			if text == "" {
				continue
			}
			number, status := parseNumber(text)
			switch status {
			case numberOK:
				if number >= 0 {
					student.Scores[ec.subject] = number
				} else {
					issues = append(issues, invalidNumberIssue(row.Number, mapping["entry:"+ec.subject], text))
				}
			case numberFlag, numberEmpty:
			default:
				issues = append(issues, invalidNumberIssue(row.Number, mapping["entry:"+ec.subject], text))
			}
		}
		if hasEntryScoreCols && student.TotalScore == nil && len(student.Scores) == 0 {
			col := mapping[FieldTotalScore]
			if col == "" {
				col = mapping[FieldName]
			}
			issues = append(issues, store.ImportIssue{
				Severity: "warning", Row: row.Number, Column: col,
				Code: "missing_entry_scores", Args: []string{student.ClassName, student.Name},
			})
		}
		data.Students = append(data.Students, student)
	}
	names := make([]string, 0, len(classNames))
	for name := range classNames {
		names = append(names, name)
	}
	sort.Strings(names)
	data.Classes = names
	if len(data.Students) == 0 {
		issues = append(issues, store.ImportIssue{
			Severity: "blocking", Row: table.HeaderRow, Column: mapping[FieldName],
			Code: "no_rows",
		})
	}
	return data, issues, nil
}

func trackFromText(text string) string {
	text = strings.TrimSpace(text)
	if strings.Contains(text, "物理") || strings.Contains(text, "物") {
		return "physics"
	}
	if strings.Contains(text, "历史") || strings.Contains(text, "史") || strings.Contains(text, "历") {
		return "history"
	}
	return ""
}

func parseTeacherSheet(table excel.Table, mapping map[string]string, subjects []store.Subject, grade string) (store.ImportData, []store.ImportIssue, error) {
	if wideAssignmentTable(table) {
		return parseWideTeacherSheet(table, subjects, grade)
	}
	nameColumn := columnIndex(table, mapping, FieldTeacherName)
	if nameColumn < 0 {
		return store.ImportData{}, nil, fmt.Errorf("工作表 %s 缺少教师姓名列", table.Sheet)
	}
	noColumn := columnIndex(table, mapping, FieldTeacherNo)
	subjectColumn := columnIndex(table, mapping, FieldSubject)
	data := store.ImportData{}
	var issues []store.ImportIssue
	seenNo := map[string]string{}
	seenNameSubject := map[string]string{}
	for _, row := range table.Rows {
		name := strings.TrimSpace(valueAt(row.Values, nameColumn))
		teacherNo := strings.TrimSpace(valueAt(row.Values, noColumn))
		subjectText := ""
		if subjectColumn >= 0 {
			subjectText = strings.TrimSpace(valueAt(row.Values, subjectColumn))
		}
		if name == "" {
			if teacherNo != "" || subjectText != "" {
				issues = append(issues, missingFieldIssue(row.Number, mapping[FieldTeacherName]))
			}
			continue
		}
		if skipSummaryRow(name) {
			continue
		}
		subject := ""
		if subjectText != "" {
			key, ok := subjectByName(subjects, subjectText)
			if !ok {
				issues = append(issues, store.ImportIssue{
					Severity: "blocking", Row: row.Number, Column: mapping[FieldSubject],
					Code: "unknown_subject", Args: []string{subjectText},
				})
				continue
			}
			subject = key
		}
		if teacherNo == "" && subject == "" {
			column := mapping[FieldTeacherNo]
			if column == "" {
				column = mapping[FieldTeacherName]
			}
			issues = append(issues, store.ImportIssue{
				Severity: "blocking", Row: row.Number, Column: column,
				Code: "teacher_identity_missing", Args: []string{name},
			})
			continue
		}
		if teacherNo != "" {
			if previous, ok := seenNo[teacherNo]; ok && previous != name {
				issues = append(issues, store.ImportIssue{
					Severity: "blocking", Row: row.Number, Column: mapping[FieldTeacherNo],
					Code: "duplicate_teacher_no", Args: []string{teacherNo},
				})
				continue
			}
			seenNo[teacherNo] = name
		}
		key := name + "\x00" + subject
		if previous, ok := seenNameSubject[key]; ok {
			if previous != teacherNo {
				issues = append(issues, store.ImportIssue{
					Severity: "blocking", Row: row.Number, Column: mapping[FieldTeacherName],
					Code: "teacher_name_conflict", Args: []string{name, subjectText},
				})
			}
			continue
		}
		seenNameSubject[key] = teacherNo
		data.TeacherList = append(data.TeacherList, store.ImportTeacher{
			TeacherNo: teacherNo, Name: name, Subject: subject,
			SourceSheet: table.Sheet, SourceRow: row.Number,
		})
	}
	if len(data.TeacherList) == 0 {
		issues = append(issues, store.ImportIssue{
			Severity: "blocking", Row: table.HeaderRow, Column: mapping[FieldTeacherName],
			Code: "no_rows",
		})
	}
	return data, issues, nil
}

// parseWideTeacherSheet 从教师一览的宽表里收集教师名单，学科来自列名。
func parseWideTeacherSheet(table excel.Table, subjects []store.Subject, grade string) (store.ImportData, []store.ImportIssue, error) {
	data := store.ImportData{}
	var issues []store.ImportIssue
	seen := map[string]bool{}
	foundSubjectColumn := false
	gradeColumn := gradeColumnIndex(table)
	seenGradesMap := map[string]bool{}
	var seenGrades []string
	for _, subject := range subjects {
		if !subject.Enabled {
			continue
		}
		column := findRosterSubjectColumn(table.Headers, subject)
		if column < 0 {
			continue
		}
		foundSubjectColumn = true
		curGrade := ""
		for _, row := range table.Rows {
			if gradeColumn >= 0 {
				if parsed := parseGradeText(valueAt(row.Values, gradeColumn)); parsed != "" {
					curGrade = parsed
					if !seenGradesMap[parsed] {
						seenGradesMap[parsed] = true
						seenGrades = append(seenGrades, parsed)
					}
				}
			}
			if grade != "" && gradeColumn >= 0 && curGrade != grade {
				continue
			}
			name, alias, _ := NormalizeRosterTeacherCell(valueAt(row.Values, column), subject.Key)
			if name == "" {
				continue
			}
			key := name + "\x00" + subject.Key
			if seen[key] {
				continue
			}
			seen[key] = true
			var aliases []string
			if alias != "" {
				aliases = []string{alias}
			}
			data.TeacherList = append(data.TeacherList, store.ImportTeacher{
				Name: name, Subject: subject.Key, Aliases: aliases,
				SourceSheet: table.Sheet, SourceRow: row.Number,
			})
		}
	}
	if !foundSubjectColumn || len(data.TeacherList) == 0 {
		if foundSubjectColumn && grade != "" && gradeColumn >= 0 && len(seenGrades) > 0 {
			issues = append(issues, store.ImportIssue{
				Severity: "blocking", Row: table.HeaderRow, Column: table.Headers[gradeColumn],
				Code: "no_rows_grade_mismatch", Args: []string{grade, strings.Join(seenGrades, ",")},
			})
		} else {
			issues = append(issues, store.ImportIssue{
				Severity: "blocking", Row: table.HeaderRow, Column: FieldTeacherName,
				Code: "no_rows",
			})
		}
	}
	return data, issues, nil
}

func parseAssignmentSheet(table excel.Table, mapping map[string]string, subjects []store.Subject, grade string) (store.ImportData, []store.ImportIssue, error) {
	if wideAssignmentTable(table) {
		return parseWideAssignmentSheet(table, mapping, subjects, grade)
	}
	teacherColumn := columnIndex(table, mapping, FieldTeacherName)
	classColumn := columnIndex(table, mapping, FieldClassName)
	subjectColumn := columnIndex(table, mapping, FieldSubject)
	if teacherColumn < 0 || classColumn < 0 || subjectColumn < 0 {
		return store.ImportData{}, nil, fmt.Errorf("工作表 %s 缺少教师、行政班或者学科列", table.Sheet)
	}
	noColumn := columnIndex(table, mapping, FieldTeacherNo)
	data := store.ImportData{}
	var issues []store.ImportIssue
	seen := map[string]bool{}
	for _, row := range table.Rows {
		teacher := strings.TrimSpace(valueAt(row.Values, teacherColumn))
		className := normalizeClassName(valueAt(row.Values, classColumn))
		subjectText := strings.TrimSpace(valueAt(row.Values, subjectColumn))
		if teacher == "" && className == "" && subjectText == "" {
			continue
		}
		if skipSummaryRow(className) {
			continue
		}
		if teacher == "" {
			issues = append(issues, missingFieldIssue(row.Number, mapping[FieldTeacherName]))
			continue
		}
		if className == "" {
			issues = append(issues, missingFieldIssue(row.Number, mapping[FieldClassName]))
			continue
		}
		if subjectText == "" {
			issues = append(issues, missingFieldIssue(row.Number, mapping[FieldSubject]))
			continue
		}
		subject, ok := subjectByName(subjects, subjectText)
		if !ok {
			issues = append(issues, store.ImportIssue{
				Severity: "blocking", Row: row.Number, Column: mapping[FieldSubject],
				Code: "unknown_subject", Args: []string{subjectText},
			})
			continue
		}
		key := teacher + "\x00" + className + "\x00" + subject
		if seen[key] {
			issues = append(issues, store.ImportIssue{
				Severity: "warning", Row: row.Number, Column: mapping[FieldTeacherName],
				Code: "duplicate_assignment", Args: []string{teacher, className, subjectText},
			})
			continue
		}
		seen[key] = true
		assignment := store.ImportAssignment{
			ClassName: className, Subject: subject, TeacherName: teacher,
			SourceSheet: table.Sheet, SourceRow: row.Number,
		}
		if noColumn >= 0 {
			assignment.TeacherNo = strings.TrimSpace(valueAt(row.Values, noColumn))
		}
		data.Assignments = append(data.Assignments, assignment)
		data.Classes = append(data.Classes, className)
	}
	data.Classes = uniqueStrings(data.Classes)
	if len(data.Assignments) == 0 {
		issues = append(issues, store.ImportIssue{
			Severity: "blocking", Row: table.HeaderRow, Column: mapping[FieldTeacherName],
			Code: "no_rows",
		})
	}
	return data, issues, nil
}

// parseWideAssignmentSheet 读取教师一览的宽表：每个学科一列，单元格是该班的任课教师。
func parseWideAssignmentSheet(table excel.Table, mapping map[string]string, subjects []store.Subject, grade string) (store.ImportData, []store.ImportIssue, error) {
	classColumn := columnIndex(table, mapping, FieldClassName)
	if classColumn < 0 {
		return store.ImportData{}, nil, fmt.Errorf("工作表 %s 缺少行政班列", table.Sheet)
	}
	gradeColumn := gradeColumnIndex(table)
	headColumn := columnIndex(table, mapping, FieldHeadTeacher)
	if headColumn < 0 {
		headColumn = findHeader(table.Headers, "班主任", "Head Teacher")
	}
	type subjectColumn struct {
		subject string
		column  int
	}
	var columns []subjectColumn
	for _, subject := range subjects {
		if !subject.Enabled {
			continue
		}
		column := columnIndex(table, mapping, "subject:"+subject.Key)
		if column < 0 {
			continue
		}
		if column == headColumn {
			continue
		}
		columns = append(columns, subjectColumn{subject: subject.Key, column: column})
	}
	if len(columns) == 0 && headColumn < 0 {
		return store.ImportData{}, nil, fmt.Errorf("工作表 %s 没有可识别的学科列", table.Sheet)
	}
	data := store.ImportData{}
	var issues []store.ImportIssue
	seen := map[string]bool{}
	seenHead := map[string]bool{}
	seenTypoKeys := map[string]bool{}
	teacherSeen := map[string]bool{}
	seenGradesMap := map[string]bool{}
	var seenGrades []string
	curGrade := ""
	for _, row := range table.Rows {
		if gradeColumn >= 0 {
			if parsed := parseGradeText(valueAt(row.Values, gradeColumn)); parsed != "" {
				curGrade = parsed
				if !seenGradesMap[parsed] {
					seenGradesMap[parsed] = true
					seenGrades = append(seenGrades, parsed)
				}
			}
		}
		if grade != "" && gradeColumn >= 0 && curGrade != grade {
			continue
		}
		className := normalizeClassName(valueAt(row.Values, classColumn))
		if className == "" || skipSummaryRow(className) {
			continue
		}
		type rowTeacher struct {
			subject string
			name    string
			alias   string
		}
		var rowTeachers []rowTeacher
		for _, column := range columns {
			teacher, alias, _ := NormalizeRosterTeacherCell(valueAt(row.Values, column.column), column.subject)
			if teacher == "" {
				continue
			}
			rowTeachers = append(rowTeachers, rowTeacher{subject: column.subject, name: teacher, alias: alias})
			key := teacher + "\x00" + className + "\x00" + column.subject
			if seen[key] {
				issues = append(issues, store.ImportIssue{
					Severity: "warning", Row: row.Number, Column: table.Headers[column.column],
					Code: "duplicate_assignment", Args: []string{teacher, className, subjectLabel(subjects, column.subject)},
				})
				continue
			}
			seen[key] = true
			data.Assignments = append(data.Assignments, store.ImportAssignment{
				ClassName: className, Subject: column.subject, TeacherName: teacher,
				SourceSheet: table.Sheet, SourceRow: row.Number,
			})
			data.Classes = append(data.Classes, className)
			teacherKey := teacher + "\x00" + column.subject
			if !teacherSeen[teacherKey] {
				teacherSeen[teacherKey] = true
				var aliases []string
				if alias != "" {
					aliases = []string{alias}
				}
				data.TeacherList = append(data.TeacherList, store.ImportTeacher{
					Name: teacher, Subject: column.subject, Aliases: aliases,
					SourceSheet: table.Sheet, SourceRow: row.Number,
				})
			}
		}
		if headColumn >= 0 {
			headName := store.NormalizeTeacherName(valueAt(row.Values, headColumn))
			if isBlankRosterCell(headName) {
				headName = ""
			}
			if headName != "" {
				headSubject := ""
				headAlias := ""
				var exactMatches []rowTeacher
				for _, rt := range rowTeachers {
					if rt.name == headName || (rt.alias != "" && rt.alias == headName) {
						exactMatches = append(exactMatches, rt)
					}
				}
				if len(exactMatches) > 0 {
					uniqueSubj := map[string]rowTeacher{}
					for _, m := range exactMatches {
						uniqueSubj[m.subject] = m
					}
					if len(uniqueSubj) == 1 {
						for _, m := range uniqueSubj {
							headName = m.name
							headSubject = m.subject
							headAlias = m.alias
						}
					}
				} else if len([]rune(headName)) >= 2 {
					headHeader := FieldHeadTeacher
					if headColumn < len(table.Headers) && strings.TrimSpace(table.Headers[headColumn]) != "" {
						headHeader = strings.TrimSpace(table.Headers[headColumn])
					}
					for _, rt := range rowTeachers {
						if !isHeadTeacherTypoCandidate(headName, rt.name) {
							continue
						}
						candKey := fmt.Sprintf("%s|%s|%s|%s", store.ClassNameMatchKey(className), headName, rt.subject, rt.name)
						if seenTypoKeys[candKey] {
							continue
						}
						seenTypoKeys[candKey] = true
						issues = append(issues, store.ImportIssue{
							Severity: "warning",
							Row:      row.Number,
							Column:   headHeader,
							Code:     "head_teacher_typo_candidate",
							Args:     []string{className, headName, subjectLabel(subjects, rt.subject), rt.name},
						})
					}
				}
				headClassKey := store.ClassNameMatchKey(className)
				if !seenHead[headClassKey] {
					seenHead[headClassKey] = true
					data.HeadTeachers = append(data.HeadTeachers, store.ImportHeadTeacher{
						ClassName:   className,
						TeacherName: headName,
						SubjectHint: headSubject,
						Alias:       headAlias,
						SourceSheet: table.Sheet,
						SourceRow:   row.Number,
					})
					data.Classes = append(data.Classes, className)
				}
			}
		}
	}
	data.Classes = uniqueStrings(data.Classes)
	if len(data.Assignments) == 0 && len(data.HeadTeachers) == 0 {
		if grade != "" && gradeColumn >= 0 && len(seenGrades) > 0 {
			issues = append(issues, store.ImportIssue{
				Severity: "blocking", Row: table.HeaderRow, Column: table.Headers[gradeColumn],
				Code: "no_rows_grade_mismatch", Args: []string{grade, strings.Join(seenGrades, ",")},
			})
		} else {
			issues = append(issues, store.ImportIssue{
				Severity: "blocking", Row: table.HeaderRow, Column: mapping[FieldClassName],
				Code: "no_rows",
			})
		}
	}
	return data, issues, nil
}

func subjectLabel(subjects []store.Subject, key string) string {
	for _, subject := range subjects {
		if subject.Key == key {
			return subject.Name
		}
	}
	return key
}

// gradeColumnIndex 返回教师一览里的年级列。
func gradeColumnIndex(table excel.Table) int {
	for index, header := range table.Headers {
		switch strings.TrimSpace(header) {
		case "年级", "级", "Grade", "Stage":
			return index
		}
	}
	return -1
}

func parseBaselineSheet(table excel.Table, mapping map[string]string, subjects []store.Subject) (store.ImportData, []store.ImportIssue, error) {
	classColumn := columnIndex(table, mapping, FieldClassName)
	if classColumn < 0 {
		return store.ImportData{}, nil, fmt.Errorf("工作表 %s 缺少行政班列", table.Sheet)
	}
	type subjectColumn struct {
		subject string
		average int
		ratio   int
	}
	var columns []subjectColumn
	for _, subject := range subjects {
		average := columnIndex(table, mapping, "subject:"+subject.Key)
		ratio := columnIndex(table, mapping, "ratio:"+subject.Key)
		if average < 0 && ratio < 0 {
			continue
		}
		if average < 0 {
			continue
		}
		columns = append(columns, subjectColumn{subject: subject.Key, average: average, ratio: ratio})
	}
	if len(columns) == 0 {
		return store.ImportData{}, nil, fmt.Errorf("工作表 %s 没有可导入的入口成绩列", table.Sheet)
	}
	data := store.ImportData{GradeBaselines: map[string]float64{}}
	var issues []store.ImportIssue
	seen := map[string]bool{}
	for _, row := range table.Rows {
		className := normalizeClassName(valueAt(row.Values, classColumn))
		if className == "" {
			continue
		}
		if skipSummaryRow(className) {
			continue
		}
		for _, column := range columns {
			text := valueAt(row.Values, column.average)
			if text == "" {
				continue
			}
			number, status := parseNumber(text)
			if status != numberOK || number <= 0 {
				issues = append(issues, invalidNumberIssue(row.Number, mapping["subject:"+column.subject], text))
				continue
			}
			key := className + "\x00" + column.subject
			if seen[key] {
				issues = append(issues, store.ImportIssue{
					Severity: "blocking", Row: row.Number, Column: mapping["subject:"+column.subject],
					Code: "duplicate_baseline", Args: []string{className, column.subject},
				})
				continue
			}
			seen[key] = true
			baseline := store.ImportClassBaseline{
				ClassName: className, Subject: column.subject, Average: number,
				SourceSheet: table.Sheet, SourceRow: row.Number,
			}
			if column.ratio >= 0 {
				ratioText := valueAt(row.Values, column.ratio)
				if ratioText != "" {
					if ratio, ratioStatus := parseNumber(ratioText); ratioStatus == numberOK && ratio >= 0 {
						baseline.Ratio = &ratio
					} else {
						issues = append(issues, invalidNumberIssue(row.Number, mapping["ratio:"+column.subject], ratioText))
					}
				}
			}
			data.ClassBaselines = append(data.ClassBaselines, baseline)
		}
	}
	if len(data.ClassBaselines) == 0 {
		issues = append(issues, store.ImportIssue{
			Severity: "blocking", Row: table.HeaderRow, Column: mapping[FieldClassName],
			Code: "no_rows",
		})
	}
	return data, issues, nil
}

func parseExamScoreSheet(table excel.Table, mapping map[string]string, subjects []store.Subject) (store.ImportData, []store.ImportIssue, error) {
	numberColumn := columnIndex(table, mapping, FieldStudentNo)
	examNoColumn := columnIndex(table, mapping, FieldExamNo)
	if numberColumn < 0 && examNoColumn < 0 {
		return store.ImportData{}, nil, fmt.Errorf("工作表 %s 缺少学号或者考号列", table.Sheet)
	}
	nameColumn := columnIndex(table, mapping, FieldName)
	classColumn := columnIndex(table, mapping, FieldClassName)
	trackColumn := columnIndex(table, mapping, FieldTrack)
	electiveColumn := columnIndex(table, mapping, FieldElective)
	japaneseColumn := columnIndex(table, mapping, FieldJapanese)
	totalColumn := columnIndex(table, mapping, FieldTotalScore)
	type subjectColumn struct {
		subject string
		index   int
	}
	var subjectColumns []subjectColumn
	for _, subject := range subjects {
		index := columnIndex(table, mapping, "score:"+subject.Key)
		if index >= 0 {
			subjectColumns = append(subjectColumns, subjectColumn{subject: subject.Key, index: index})
		}
	}
	if len(subjectColumns) == 0 {
		return store.ImportData{}, nil, fmt.Errorf("工作表 %s 没有可导入的成绩列", table.Sheet)
	}
	data := store.ImportData{}
	var issues []store.ImportIssue
	seen := map[string]bool{}
	for _, row := range table.Rows {
		studentNo := strings.TrimSpace(valueAt(row.Values, numberColumn))
		examNo := strings.TrimSpace(valueAt(row.Values, examNoColumn))
		idValue := studentNo
		idCol := mapping[FieldStudentNo]
		if idValue == "" {
			idValue = examNo
			if mapping[FieldExamNo] != "" {
				idCol = mapping[FieldExamNo]
			}
		}
		if idCol == "" {
			idCol = FieldStudentNo
		}
		name := store.NormalizePersonName(valueAt(row.Values, nameColumn))
		className := normalizeClassName(valueAt(row.Values, classColumn))
		if idValue == "" && name == "" && className == "" {
			continue
		}
		if className != "" && skipSummaryRow(className) {
			continue
		}
		if idValue == "" {
			issues = append(issues, missingFieldIssue(row.Number, idCol))
			continue
		}
		if seen[idValue] {
			issues = append(issues, store.ImportIssue{
				Severity: "blocking", Row: row.Number, Column: idCol,
				Code: "duplicate_student", Args: []string{idValue},
			})
			continue
		}
		seen[idValue] = true
		student := store.ImportStudent{
			StudentNo: studentNo, ExamNo: examNo, Name: name, ClassName: className,
			Scores: map[string]float64{}, Flags: map[string]string{},
			SourceSheet: table.Sheet, SourceRow: row.Number,
		}
		if electiveColumn >= 0 {
			student.Elective = valueAt(row.Values, electiveColumn)
		}
		if trackColumn >= 0 {
			student.Track = trackFromText(valueAt(row.Values, trackColumn))
		}
		if student.Track == "" {
			student.Track = trackFromElective(student.Elective)
		}
		if japaneseColumn >= 0 {
			student.Japanese = flagValue(valueAt(row.Values, japaneseColumn))
		}
		if totalColumn >= 0 {
			totalText := valueAt(row.Values, totalColumn)
			if number, status := parseNumber(totalText); status == numberOK && number > 0 {
				student.TotalScore = &number
			}
		}
		for _, column := range subjectColumns {
			text := valueAt(row.Values, column.index)
			number, status := parseNumber(text)
			switch status {
			case numberOK:
				student.Scores[column.subject] = number
			case numberFlag:
				student.Flags[column.subject] = invalidFlag(text)
			case numberEmpty:
			case numberInvalid:
				issues = append(issues, invalidNumberIssue(row.Number,
					mapping["score:"+column.subject], text))
			}
		}
		data.Students = append(data.Students, student)
	}
	if len(data.Students) == 0 {
		issues = append(issues, store.ImportIssue{
			Severity: "blocking", Row: table.HeaderRow, Column: mapping[FieldStudentNo],
			Code: "no_rows",
		})
	}
	return data, issues, nil
}

func parseExamCutoffSheet(table excel.Table, mapping map[string]string, subjects []store.Subject) (store.ImportData, []store.ImportIssue, error) {
	valueColumn := columnIndex(table, mapping, FieldCutoffValue)
	if valueColumn < 0 {
		return store.ImportData{}, nil, fmt.Errorf("工作表 %s 缺少分数线列", table.Sheet)
	}
	subjectColumn := columnIndex(table, mapping, FieldCutoffSubject)
	trackColumn := columnIndex(table, mapping, FieldCutoffTrack)
	tierColumn := columnIndex(table, mapping, FieldCutoffTier)
	data := store.ImportData{}
	var issues []store.ImportIssue
	seenSubject := map[string]bool{}
	seenTier := map[string]bool{}
	for _, row := range table.Rows {
		subjectText := strings.TrimSpace(valueAt(row.Values, subjectColumn))
		tierText := strings.TrimSpace(valueAt(row.Values, tierColumn))
		trackText := strings.TrimSpace(valueAt(row.Values, trackColumn))
		valueText := strings.TrimSpace(valueAt(row.Values, valueColumn))
		if subjectText == "" && tierText == "" && valueText == "" {
			continue
		}
		if valueText == "" {
			issues = append(issues, missingFieldIssue(row.Number, mapping[FieldCutoffValue]))
			continue
		}
		value, status := parseNumber(valueText)
		if status != numberOK || value <= 0 {
			issues = append(issues, store.ImportIssue{
				Severity: "blocking", Row: row.Number, Column: mapping[FieldCutoffValue],
				Code: "cutoff_not_positive", Args: []string{subjectText, tierText},
			})
			continue
		}
		track := trackFromText(trackText)
		if subjectText != "" {
			subject, ok := subjectByName(subjects, subjectText)
			if !ok {
				issues = append(issues, store.ImportIssue{
					Severity: "blocking", Row: row.Number, Column: mapping[FieldCutoffSubject],
					Code: "unknown_subject", Args: []string{subjectText},
				})
				continue
			}
			key := subject + "\x00" + track
			if seenSubject[key] {
				issues = append(issues, store.ImportIssue{
					Severity: "blocking", Row: row.Number, Column: mapping[FieldCutoffSubject],
					Code: "duplicate_cutoff", Args: []string{subjectText, trackText},
				})
				continue
			}
			seenSubject[key] = true
			data.SubjectCutoffs = append(data.SubjectCutoffs, store.ImportSubjectCutoff{
				Subject: subject, Track: track, Value: value,
			})
			continue
		}
		if tierText == "" {
			issues = append(issues, store.ImportIssue{
				Severity: "blocking", Row: row.Number, Column: mapping[FieldCutoffValue],
				Code: "missing_field", Args: []string{FieldCutoffSubject},
			})
			continue
		}
		tier := tierKeyFromText(tierText)
		if tier == "" {
			issues = append(issues, store.ImportIssue{
				Severity: "blocking", Row: row.Number, Column: mapping[FieldCutoffTier],
				Code: "unknown_tier", Args: []string{tierText},
			})
			continue
		}
		key := tier + "\x00" + track
		if seenTier[key] {
			issues = append(issues, store.ImportIssue{
				Severity: "blocking", Row: row.Number, Column: mapping[FieldCutoffTier],
				Code: "duplicate_cutoff", Args: []string{tierText, trackText},
			})
			continue
		}
		seenTier[key] = true
		data.TierCutoffs = append(data.TierCutoffs, store.ImportTierCutoff{
			TierKey: tier, Track: track, Value: value,
		})
	}
	if len(data.SubjectCutoffs) == 0 && len(data.TierCutoffs) == 0 {
		issues = append(issues, store.ImportIssue{
			Severity: "blocking", Row: table.HeaderRow, Column: mapping[FieldCutoffValue],
			Code: "no_rows",
		})
	}
	return data, issues, nil
}

// wideCutoffTable 判断是不是横向排列的分数线表：1 个或多个「科目」列，每组后面跟本组各条线（兼容分科后双栏与分科前单栏）。
func wideCutoffTable(table excel.Table) bool {
	subjectColumns := 0
	lineColumns := 0
	for _, header := range table.Headers {
		switch strings.TrimSpace(header) {
		case "科目":
			subjectColumns++
		case "本科线", "特控线", "分数线", "总分线", "985线", "211线", "清北线", "C9线", "本科", "特控", "985", "211", "清北", "C9":
			lineColumns++
		}
	}
	return subjectColumns >= 1 && lineColumns >= 1
}

// tierKeyFromHeaderText 从「特控线」这类列名读出档位。
func tierKeyFromHeaderText(text string) string {
	text = strings.TrimSpace(text)
	if text == "" {
		return ""
	}
	for _, tier := range assessment.DefaultConfig().Tiers {
		label := tierLabel(tier.Key)
		if label == "" {
			continue
		}
		if text == label || strings.HasPrefix(text, label) {
			return tier.Key
		}
	}
	return ""
}

// wideCutoffGroupTrack 从分组上方的「总分(物理)」行识别类别，识别不出时按科目推断。
func wideCutoffGroupTrack(table excel.Table, start, end int) string {
	for _, row := range table.LeadRows {
		for column := start; column < end; column++ {
			text := strings.TrimSpace(valueAt(row.Values, column))
			if text == "" {
				continue
			}
			if strings.Contains(text, "历史") {
				return "history"
			}
			if strings.Contains(text, "物理") {
				return "physics"
			}
		}
	}
	seen := map[string]bool{}
	for _, row := range table.Rows {
		seen[strings.TrimSpace(valueAt(row.Values, start))] = true
	}
	hasPhysics := seen["物理"]
	hasHistory := seen["历史"]
	if hasPhysics && hasHistory {
		return "common"
	}
	if hasPhysics {
		return "physics"
	}
	if hasHistory {
		return "history"
	}
	return ""
}

func parseWideCutoffSheet(table excel.Table, subjects []store.Subject) (store.ImportData, []store.ImportIssue, error) {
	type lineColumn struct {
		header string
		column int
		tier   string
	}
	type group struct {
		subjectColumn int
		track         string
		lines         []lineColumn
	}
	var groups []group
	subjectPositions := []int{}
	for index, header := range table.Headers {
		if strings.TrimSpace(header) == "科目" {
			subjectPositions = append(subjectPositions, index)
		}
	}
	for i, start := range subjectPositions {
		end := len(table.Headers)
		if i+1 < len(subjectPositions) {
			end = subjectPositions[i+1]
		}
		group := group{subjectColumn: start}
		for column := start + 1; column < end; column++ {
			tier := tierKeyFromHeaderText(table.Headers[column])
			if tier == "" {
				continue
			}
			group.lines = append(group.lines, lineColumn{header: table.Headers[column], column: column, tier: tier})
		}
		if len(group.lines) == 0 {
			continue
		}
		group.track = wideCutoffGroupTrack(table, start, end)
		if group.track == "" {
			if len(subjectPositions) == 1 {
				group.track = "common"
			} else {
				return store.ImportData{}, nil, fmt.Errorf("工作表 %s 的分组没有标注类别，需要「总分(物理)」这样的分组行", table.Sheet)
			}
		}
		groups = append(groups, group)
	}
	if len(groups) == 0 {
		return store.ImportData{}, nil, fmt.Errorf("工作表 %s 没有可识别的分数线分组", table.Sheet)
	}
	data := store.ImportData{}
	var issues []store.ImportIssue
	seenSubject := map[string]bool{}
	seenTier := map[string]bool{}
	seenSkipped := map[string]bool{}
	variantsBySubject := map[string]map[string]bool{}
	enabledSubjects := map[string]bool{}
	for _, subject := range subjects {
		if subject.Enabled && isAssessedSubjectForImport(subjects, subject) {
			enabledSubjects[subject.Key] = true
		}
	}
	for _, row := range table.Rows {
		for _, group := range groups {
			subjectText := strings.TrimSpace(valueAt(row.Values, group.subjectColumn))
			if subjectText == "" {
				continue
			}
			for _, line := range group.lines {
				text := strings.TrimSpace(valueAt(row.Values, line.column))
				if text == "" {
					continue
				}
				value, status := parseNumber(text)
				if status == numberFlag || status == numberEmpty {
					// 真实分数线表中常用 "/" 或 "-" 占位表示该类别该档位不划线，跳过而不阻断。
					continue
				}
				if status != numberOK {
					issues = append(issues, invalidNumberIssue(row.Number, line.header, text))
					continue
				}
				if value <= 0 {
					// 真实分数线表中常用 0 表示该组合该档位无对应人数/不划线（如历史类化学线），跳过而不阻断。
					continue
				}
				if subjectText == "总分" {
					key := line.tier + "\x00" + group.track
					if seenTier[key] {
						issues = append(issues, store.ImportIssue{
							Severity: "blocking", Row: row.Number, Column: line.header,
							Code: "duplicate_cutoff", Args: []string{subjectText, group.track},
						})
						continue
					}
					seenTier[key] = true
					data.TierCutoffs = append(data.TierCutoffs, store.ImportTierCutoff{
						TierKey: line.tier, Track: group.track, Value: value,
					})
					continue
				}
				subject, variant, ok := subjectAndVariantByName(subjects, subjectText)
				if !ok || !enabledSubjects[subject] {
					skipKey := fmt.Sprintf("%d\x00%s", row.Number, subjectText)
					if !seenSkipped[skipKey] {
						seenSkipped[skipKey] = true
						issues = append(issues, store.ImportIssue{
							Severity: "warning", Row: row.Number, Column: table.Headers[group.subjectColumn],
							Code: "cutoff_subject_skipped", Args: []string{subjectText},
						})
					}
					continue
				}
				key := subject + "\x00" + line.tier + "\x00" + group.track + "\x00" + variant
				if seenSubject[key] {
					issues = append(issues, store.ImportIssue{
						Severity: "blocking", Row: row.Number, Column: table.Headers[group.subjectColumn],
						Code: "duplicate_cutoff", Args: []string{subjectText, group.track},
					})
					continue
				}
				seenSubject[key] = true
				if variant != "" {
					if variantsBySubject[subject] == nil {
						variantsBySubject[subject] = map[string]bool{}
					}
					variantsBySubject[subject][variant] = true
				}
				data.SubjectCutoffs = append(data.SubjectCutoffs, store.ImportSubjectCutoff{
					Subject: subject, TierKey: line.tier, Track: group.track, Variant: variant, Value: value,
				})
			}
		}
	}
	for subj, vars := range variantsBySubject {
		if len(vars) > 1 {
			names := make([]string, 0, len(vars))
			for v := range vars {
				names = append(names, v)
			}
			sort.Strings(names)
			issues = append(issues, store.ImportIssue{
				Severity: "warning", Row: table.HeaderRow, Column: "科目",
				Code: "cutoff_subject_variants", Args: []string{subjectLabel(subjects, subj), strings.Join(names, "/")},
			})
		}
	}
	if len(data.SubjectCutoffs) == 0 && len(data.TierCutoffs) == 0 {
		issues = append(issues, store.ImportIssue{
			Severity: "blocking", Row: table.HeaderRow, Column: "科目",
			Code: "no_rows",
		})
	}
	return data, issues, nil
}

func parseExamTargetSheet(table excel.Table, mapping map[string]string, tiers []string) (store.ImportData, []store.ImportIssue, error) {
	classColumn := columnIndex(table, mapping, FieldClassName)
	if classColumn < 0 {
		return store.ImportData{}, nil, fmt.Errorf("工作表 %s 缺少行政班列", table.Sheet)
	}
	type tierColumn struct {
		key   string
		index int
	}
	var columns []tierColumn
	hasSingleCol := false
	for _, tier := range tiers {
		if tier == "single_subject" {
			hasSingleCol = true
		}
		if index := columnIndex(table, mapping, "tier:"+tier); index >= 0 {
			columns = append(columns, tierColumn{key: tier, index: index})
		}
	}
	if !hasSingleCol {
		if index := columnIndex(table, mapping, "tier:single_subject"); index >= 0 {
			columns = append(columns, tierColumn{key: "single_subject", index: index})
		}
	}
	if len(columns) == 0 {
		return store.ImportData{}, nil, fmt.Errorf("工作表 %s 没有档位目标列", table.Sheet)
	}
	data := store.ImportData{}
	var issues []store.ImportIssue
	seen := map[string]bool{}
	for _, row := range table.Rows {
		className := normalizeClassName(valueAt(row.Values, classColumn))
		if className == "" {
			continue
		}
		if skipSummaryRow(className) {
			continue
		}
		if seen[className] {
			issues = append(issues, store.ImportIssue{
				Severity: "blocking", Row: row.Number, Column: mapping[FieldClassName],
				Code: "duplicate_target", Args: []string{className},
			})
			continue
		}
		seen[className] = true
		target := store.ImportClassTarget{ClassName: className, Counts: map[string]*float64{}}
		hasValue := false
		for _, column := range columns {
			text := strings.TrimSpace(valueAt(row.Values, column.index))
			if text == "" {
				continue
			}
			number, status := parseNumber(text)
			if status != numberOK {
				issues = append(issues, invalidNumberIssue(row.Number,
					mapping["tier:"+column.key], text))
				continue
			}
			if number < 0 {
				issues = append(issues, store.ImportIssue{
					Severity: "blocking", Row: row.Number, Column: mapping["tier:"+column.key],
					Code: "negative_target", Args: []string{className, column.key},
				})
				continue
			}
			copied := number
			target.Counts[column.key] = &copied
			hasValue = true
		}
		// 学校目标表通常只填该班型承担任务的档位，其余留空单元格按 0 处理；
		// 仅整行全部留空时保留缺失状态，交由计算前的零目标拦截处理。
		if hasValue {
			for _, column := range columns {
				if column.key == "single_subject" {
					continue
				}
				if _, exists := target.Counts[column.key]; !exists {
					zero := 0.0
					target.Counts[column.key] = &zero
				}
			}
		}
		data.ClassTargets = append(data.ClassTargets, target)
	}
	if len(data.ClassTargets) == 0 {
		issues = append(issues, store.ImportIssue{
			Severity: "blocking", Row: table.HeaderRow, Column: mapping[FieldClassName],
			Code: "no_rows",
		})
	}
	return data, issues, nil
}

func subjectAndVariantByName(subjects []store.Subject, text string) (subjectKey, variant string, ok bool) {
	clean := strings.TrimSpace(text)
	if clean == "" {
		return "", "", false
	}
	if key, found := subjectByName(subjects, clean); found {
		return key, "", true
	}
	// 支持带教材/试卷版本后缀的科目名（如「地理湘教」「地理人教」「地理（湘教版）」）。
	for _, s := range subjects {
		if s.Name != "" && strings.HasPrefix(clean, s.Name) {
			suffix := strings.TrimSpace(strings.TrimPrefix(clean, s.Name))
			suffix = strings.Trim(suffix, "()（）-—· ")
			if suffix != "" {
				return s.Key, suffix, true
			}
		}
	}
	for alias, key := range subjectAliases {
		if strings.HasPrefix(clean, alias) {
			suffix := strings.TrimSpace(strings.TrimPrefix(clean, alias))
			suffix = strings.Trim(suffix, "()（）-—· ")
			if suffix != "" {
				return key, suffix, true
			}
		}
	}
	return "", "", false
}

func tierKeyFromText(text string) string {
	text = strings.TrimSpace(text)
	if text == "" {
		return ""
	}
	for _, tier := range assessment.DefaultConfig().Tiers {
		label := tierLabel(tier.Key)
		if text == label {
			return tier.Key
		}
	}
	return ""
}

func uniqueStrings(values []string) []string {
	seen := map[string]bool{}
	result := make([]string, 0, len(values))
	for _, value := range values {
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		result = append(result, value)
	}
	sort.Strings(result)
	return result
}

func normalizeClassName(name string) string {
	text := strings.TrimSpace(name)
	replacer := strings.NewReplacer("（", "(", "）", ")", "　", "")
	return replacer.Replace(text)
}

// SheetPreview 返回工作表前几行，用于向导展示。
func SheetPreview(table excel.Table, limit int) [][]string {
	if limit <= 0 || limit > len(table.Rows) {
		limit = len(table.Rows)
	}
	rows := make([][]string, 0, limit)
	for _, row := range table.Rows[:limit] {
		rows = append(rows, row.Values)
	}
	return rows
}

// MappingDescription 返回列名映射的中文说明，供导入记录和问题清单使用。
func MappingDescription(mapping map[string]string) string {
	keys := make([]string, 0, len(mapping))
	for key, header := range mapping {
		if header == "" {
			continue
		}
		keys = append(keys, key+"="+header)
	}
	sort.Strings(keys)
	return strings.Join(keys, "; ")
}

// TemplateHeaders 返回模板的第一行表头。
func TemplateHeaders(kind string, subjects []store.Subject) []string {
	headers := make([]string, 0)
	for _, field := range Fields(kind, subjects) {
		if strings.HasPrefix(field.Key, "ratio:") {
			continue
		}
		headers = append(headers, FieldHeader(field.Key, subjects))
	}
	return headers
}

// FieldHeader 返回字段在模板和界面上的中文表头。
func FieldHeader(key string, subjects []store.Subject) string {
	switch key {
	case FieldClassName:
		return "行政班"
	case FieldStudentNo:
		return "学号"
	case FieldName:
		return "姓名"
	case FieldTrack:
		return "选科类别"
	case FieldElective:
		return "选科组合"
	case FieldStatus:
		return "状态"
	case FieldTotalScore:
		return "入口总分"
	case FieldNote:
		return "备注"
	case FieldWalking:
		return "是否走班"
	case FieldJapanese:
		return "日语"
	case FieldTeacherName:
		return "教师姓名"
	case FieldTeacherNo:
		return "工号"
	case FieldSubject:
		return "学科"
	case FieldGrade:
		return "年级"
	case FieldClassType:
		return "类型"
	case FieldHeadTeacher:
		return "班主任"
	}
	if strings.HasPrefix(key, "subject:") || strings.HasPrefix(key, "entry:") {
		subjKey := strings.TrimPrefix(strings.TrimPrefix(key, "subject:"), "entry:")
		if subject := subjectByKey(subjects, subjKey); subject != nil {
			return subject.Name
		}
	}
	if strings.HasPrefix(key, "ratio:") {
		if subject := subjectByKey(subjects, strings.TrimPrefix(key, "ratio:")); subject != nil {
			return subject.Name + "比值"
		}
	}
	return key
}

// TemplateExample 返回模板的示例行。
func TemplateExample(kind string, subjects []store.Subject) []string {
	values := make([]string, 0)
	for _, field := range Fields(kind, subjects) {
		if strings.HasPrefix(field.Key, "ratio:") {
			continue
		}
		switch {
		case field.Key == FieldClassName:
			values = append(values, "1班")
		case field.Key == FieldStudentNo:
			values = append(values, "2026001")
		case field.Key == FieldName:
			values = append(values, "示例学生")
		case field.Key == FieldTrack:
			values = append(values, "物理类")
		case field.Key == FieldElective:
			values = append(values, "物理、化学、生物")
		case field.Key == FieldStatus:
			values = append(values, "在读")
		case field.Key == FieldTotalScore:
			values = append(values, "620.5")
		case field.Key == FieldNote:
			values = append(values, "")
		case field.Key == FieldWalking:
			values = append(values, "否")
		case field.Key == FieldJapanese:
			values = append(values, "否")
		case field.Key == FieldTeacherName:
			values = append(values, "示例教师")
		case field.Key == FieldTeacherNo:
			values = append(values, "T001")
		case field.Key == FieldSubject:
			values = append(values, "数学")
		case field.Key == FieldGrade:
			values = append(values, "高一")
		case field.Key == FieldClassType:
			values = append(values, "重点")
		case field.Key == FieldHeadTeacher:
			values = append(values, "示例班主任")
		case strings.HasPrefix(field.Key, "subject:"), strings.HasPrefix(field.Key, "entry:"):
			values = append(values, "102.5")
		default:
			values = append(values, "")
		}
	}
	return values
}

// TemplateDescription 返回模板说明工作表的行。
func TemplateDescription(kind string, subjects []store.Subject) [][]string {
	rows := [][]string{{"字段", "是否必需", "说明"}}
	for _, field := range Fields(kind, subjects) {
		if strings.HasPrefix(field.Key, "ratio:") {
			continue
		}
		required := "否"
		if field.Required {
			required = "是"
		}
		rows = append(rows, []string{FieldHeader(field.Key, subjects), required, fieldDescription(field.Key, subjects)})
	}
	return rows
}

func fieldDescription(key string, subjects []store.Subject) string {
	switch key {
	case FieldClassName:
		return "行政班名称，同一阶段内不能重复"
	case FieldStudentNo:
		return "按文本保存，保留前导零"
	case FieldName:
		return "学生姓名"
	case FieldTrack:
		return "物理类或者历史类"
	case FieldElective:
		return "选科组合，例如物理、化学、生物"
	case FieldStatus:
		return "在读、转学、休学、借读或者退学"
	case FieldTotalScore:
		return "入口考试总分，可以留空"
	case FieldNote:
		return "学生备注或学籍异动说明，如转入时间"
	case FieldWalking:
		return "填写是或者否"
	case FieldJapanese:
		return "日语考生填写是"
	case FieldTeacherName:
		return "教师姓名"
	case FieldTeacherNo:
		return "教师工号，可以为空"
	case FieldSubject:
		return "学科名称，必须是设置中已经存在的学科"
	case FieldGrade:
		return "年级阶段，例如高一、高二、高三"
	case FieldClassType:
		return "班型，例如小班、精英、重点、平行"
	case FieldHeadTeacher:
		return "班主任姓名"
	}
	if strings.HasPrefix(key, "subject:") {
		if subject := subjectByKey(subjects, strings.TrimPrefix(key, "subject:")); subject != nil {
			return subject.Name + "入口均分"
		}
	}
	if strings.HasPrefix(key, "entry:") {
		if subject := subjectByKey(subjects, strings.TrimPrefix(key, "entry:")); subject != nil {
			return subject.Name + "入学/中考成绩，可以留空"
		}
	}
	return ""
}

// FormatNumber 按模板要求把分数写成文本。
func FormatNumber(value float64) string {
	return strconv.FormatFloat(value, 'f', -1, 64)
}
