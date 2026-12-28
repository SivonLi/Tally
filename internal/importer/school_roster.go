package importer

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"tally/internal/excel"
	"tally/internal/store"
)

var nonAssessedSubjectKeys = map[string]bool{
	"music": true,
	"pe":    true,
	"art":   true,
	"it":    true,
	"tech":  true,
}

var rosterSubjectAliases = map[string]string{
	"语文":   "chinese",
	"数学":   "math",
	"英语":   "english",
	"外语":   "english",
	"日语":   "japanese",
	"物理":   "physics",
	"化学":   "chemistry",
	"生物":   "biology",
	"历史":   "history",
	"地理":   "geography",
	"政治":   "politics",
	"音乐":   "music",
	"体育":   "pe",
	"美术":   "art",
	"信息":   "it",
	"信息技术": "it",
	"通用":   "tech",
	"通用技术": "tech",
}

var subjectPinyinInitial = map[string]rune{
	"chinese":   'y',
	"math":      's',
	"english":   'y',
	"japanese":  'r',
	"physics":   'w',
	"chemistry": 'h',
	"biology":   's',
	"history":   's',
	"politics":  'z',
	"geography": 'd',
	"music":     'y',
	"pe":        't',
	"art":       'm',
	"it":        'x',
	"tech":      't',
}

func isAssessedSubjectForImport(subjects []store.Subject, subject store.Subject) bool {
	hasExplicitAssessed := false
	for _, s := range subjects {
		if s.Assessed {
			hasExplicitAssessed = true
			break
		}
	}
	if hasExplicitAssessed {
		return subject.Assessed
	}
	return !nonAssessedSubjectKeys[subject.Key]
}

// NormalizeRosterTeacherCell 规范化任课表单元格中的教师姓名：
// 先移除汉字间多余空格，再按方案 A 判断是否为「汉字姓名 + 匹配当前学科拼音首字母的单 ASCII 字母」
// （例如英语列的「林青y」、物理列的「林青w」），命中时拆分出基准姓名与别名；
// 非学科首字母后缀（如「许哲1」「许哲2」「许哲A」「许哲B」）保持原样不拆分。
func NormalizeRosterTeacherCell(raw, subjectKey string) (baseName, alias string, stripped bool) {
	norm := store.NormalizeTeacherName(raw)
	if isBlankRosterCell(norm) {
		return "", "", false
	}
	initial, hasInitial := subjectPinyinInitial[strings.TrimSpace(subjectKey)]
	if !hasInitial {
		return norm, "", false
	}
	runes := []rune(norm)
	if len(runes) < 3 {
		return norm, "", false
	}
	last := runes[len(runes)-1]
	if !((last >= 'a' && last <= 'z') || (last >= 'A' && last <= 'Z')) {
		return norm, "", false
	}
	if unicode.ToLower(last) != initial {
		return norm, "", false
	}
	for _, r := range runes[:len(runes)-1] {
		if !unicode.Is(unicode.Han, r) {
			return norm, "", false
		}
	}
	return string(runes[:len(runes)-1]), norm, true
}

func isBlankRosterCell(text string) bool {
	switch strings.TrimSpace(text) {
	case "", "/", "-", "—", "－", "无", "空":
		return true
	default:
		return false
	}
}

// ParseSchoolRosterSheet 从工作簿的指定工作表解析全校或单年级任课教师一览表。
func ParseSchoolRosterSheet(workbook *Workbook, sheet string, mapping map[string]string, subjects []store.Subject, defaultGrade string) (store.SchoolRosterData, []store.ImportIssue, error) {
	table, ok := workbook.Sheet(sheet)
	if !ok {
		return store.SchoolRosterData{}, nil, fmt.Errorf("工作簿中没有工作表 %q", sheet)
	}
	return ParseSchoolRosterTable(table, mapping, subjects, defaultGrade)
}

// ParseSchoolRosterTable 解析全校或单年级任课教师一览表（宽表矩阵）：
// 支持年级/班型/选科向下填充、教师姓名去内部空格、学科拼音后缀别名提取、
// 同班班主任消歧以及 1 字差异的错字候选识别。
func ParseSchoolRosterTable(table excel.Table, mapping map[string]string, subjects []store.Subject, defaultGrade string) (store.SchoolRosterData, []store.ImportIssue, error) {
	if len(mapping) == 0 {
		mapping = AutoMappingFor(KindSchoolRoster, table, subjects, nil)
	}
	classCol := columnIndex(table, mapping, FieldClassName)
	if classCol < 0 {
		classCol = findHeader(table.Headers, "班级", "行政班", "班级名称")
	}
	if classCol < 0 {
		return store.SchoolRosterData{}, nil, fmt.Errorf("工作表 %s 缺少班级列", table.Sheet)
	}
	gradeCol := columnIndex(table, mapping, FieldGrade)
	if gradeCol < 0 {
		gradeCol = gradeColumnIndex(table)
	}
	typeCol := columnIndex(table, mapping, FieldClassType)
	if typeCol < 0 {
		typeCol = findHeader(table.Headers, "类型", "班型", "班级类型")
	}
	electiveCol := columnIndex(table, mapping, FieldElective)
	if electiveCol < 0 {
		electiveCol = findHeader(table.Headers, "选科", "选科组合", "科目组合")
	}
	headCol := columnIndex(table, mapping, FieldHeadTeacher)
	if headCol < 0 {
		headCol = findHeader(table.Headers, "班主任")
	}

	type subjectColumn struct {
		subject string
		name    string
		column  int
	}
	usedCols := map[int]bool{
		classCol: true,
	}
	for _, col := range []int{gradeCol, typeCol, electiveCol, headCol} {
		if col >= 0 {
			usedCols[col] = true
		}
	}

	var subjectCols []subjectColumn
	seenSubjCol := map[string]bool{}
	for _, subj := range subjects {
		if !subj.Enabled {
			continue
		}
		col := columnIndex(table, mapping, "subject:"+subj.Key)
		if col < 0 {
			col = findRosterSubjectColumn(table.Headers, subj)
		}
		if col < 0 || usedCols[col] || seenSubjCol[subj.Key] {
			continue
		}
		seenSubjCol[subj.Key] = true
		usedCols[col] = true
		subjectCols = append(subjectCols, subjectColumn{
			subject: subj.Key,
			name:    subj.Name,
			column:  col,
		})
	}
	// 若调用方传入精简或空 subjects，补扫标准表头别名以保证基础可用。
	if len(subjects) == 0 {
		for idx, header := range table.Headers {
			if usedCols[idx] {
				continue
			}
			clean := strings.TrimSpace(header)
			if key, ok := rosterSubjectAliases[clean]; ok && !seenSubjCol[key] {
				seenSubjCol[key] = true
				usedCols[idx] = true
				subjectCols = append(subjectCols, subjectColumn{
					subject: key,
					name:    clean,
					column:  idx,
				})
			}
		}
	}

	if len(subjectCols) == 0 && headCol < 0 {
		return store.SchoolRosterData{}, nil, fmt.Errorf("工作表 %s 没有可识别的学科列或班主任列", table.Sheet)
	}

	var ignoredColumns []string
	for idx, header := range table.Headers {
		clean := strings.TrimSpace(header)
		if clean == "" || usedCols[idx] {
			continue
		}
		ignoredColumns = append(ignoredColumns, clean)
	}

	inferredDefaultGrade := parseGradeText(defaultGrade)
	if inferredDefaultGrade == "" {
		inferredDefaultGrade = inferTableGrade(table)
	}
	inferredYear, inferredTerm, inferredUnsplit := inferRosterMeta(table)

	data := store.SchoolRosterData{
		IgnoredColumns:       ignoredColumns,
		SuggestedAcademicYr:  inferredYear,
		SuggestedTerm:        inferredTerm,
		SuggestedUnsplitHint: inferredUnsplit,
	}
	var issues []store.ImportIssue
	seenAliasNotes := map[string]bool{}
	seenTypoKeys := map[string]bool{}

	curGrade := inferredDefaultGrade
	curClassType := ""
	curElective := ""

	for _, row := range table.Rows {
		rawGrade := ""
		if gradeCol >= 0 {
			rawGrade = strings.TrimSpace(valueAt(row.Values, gradeCol))
		}
		rawType := ""
		if typeCol >= 0 {
			rawType = strings.TrimSpace(valueAt(row.Values, typeCol))
		}
		rawElective := ""
		if electiveCol >= 0 {
			rawElective = strings.TrimSpace(valueAt(row.Values, electiveCol))
		}
		rawClassName := normalizeClassName(valueAt(row.Values, classCol))
		className, classWalking := store.NormalizeRosterClassName(rawClassName)

		// 更新向下填充状态：年级变化时清空班型和选科。
		if rawGrade != "" {
			if parsed := parseGradeText(rawGrade); parsed != "" {
				if parsed != curGrade {
					curGrade = parsed
					curClassType = ""
					curElective = ""
				}
			}
		}
		if rawType != "" && !skipSummaryRow(rawType) {
			curClassType = rawType
		}
		if rawElective != "" && !skipSummaryRow(rawElective) {
			curElective = rawElective
		}

		if className == "" || skipSummaryRow(className) || className == "班级" || className == "行政班" {
			continue
		}

		var assignments []store.SchoolRosterAssignment
		for _, sc := range subjectCols {
			rawCell := valueAt(row.Values, sc.column)
			baseName, alias, stripped := NormalizeRosterTeacherCell(rawCell, sc.subject)
			if baseName == "" {
				continue
			}
			if stripped {
				noteKey := alias + "\x00" + baseName + "\x00" + sc.subject
				if !seenAliasNotes[noteKey] {
					seenAliasNotes[noteKey] = true
					data.AliasNotes = append(data.AliasNotes, store.SchoolRosterAliasNote{
						Original:    alias,
						BaseName:    baseName,
						Subject:     sc.subject,
						SubjectName: sc.name,
						Alias:       alias,
					})
				}
			}
			assignments = append(assignments, store.SchoolRosterAssignment{
				Subject:     sc.subject,
				TeacherName: baseName,
				Alias:       alias,
				SourceRow:   row.Number,
			})
		}

		headRaw := ""
		if headCol >= 0 {
			headRaw = valueAt(row.Values, headCol)
		}
		headName := store.NormalizeTeacherName(headRaw)
		if isBlankRosterCell(headName) {
			headName = ""
		}
		headSubject := ""
		headAlias := ""

		// 同班班主任消歧：精确命中同班某科任课教师（或别名），避免同名多科教师产生重复建档。
		if headName != "" {
			var exactMatches []store.SchoolRosterAssignment
			for _, a := range assignments {
				if a.TeacherName == headName || (a.Alias != "" && a.Alias == headName) {
					exactMatches = append(exactMatches, a)
				}
			}
			if len(exactMatches) > 0 {
				uniqueSubj := map[string]store.SchoolRosterAssignment{}
				for _, m := range exactMatches {
					uniqueSubj[m.Subject] = m
				}
				if len(uniqueSubj) == 1 {
					for _, m := range uniqueSubj {
						headName = m.TeacherName
						headSubject = m.Subject
						headAlias = m.Alias
					}
				}
			} else if len([]rune(headName)) >= 2 {
				// 检查同班任课教师中是否存在等长且仅差 1 字的疑似错字。
				headHeader := "head_teacher"
				if headCol >= 0 && headCol < len(table.Headers) && strings.TrimSpace(table.Headers[headCol]) != "" {
					headHeader = strings.TrimSpace(table.Headers[headCol])
				}
				for _, a := range assignments {
					if !isHeadTeacherTypoCandidate(headName, a.TeacherName) {
						continue
					}
					candKey := fmt.Sprintf("%s|%s|%s|%s|%s", curGrade, store.ClassNameMatchKey(className), headName, a.Subject, a.TeacherName)
					if seenTypoKeys[candKey] {
						continue
					}
					seenTypoKeys[candKey] = true
					subjName := subjectLabel(subjects, a.Subject)
					data.TypoCandidates = append(data.TypoCandidates, store.SchoolRosterTypoCandidate{
						Key:                candKey,
						Grade:              curGrade,
						ClassName:          className,
						Row:                row.Number,
						HeadTeacherName:    headName,
						Subject:            a.Subject,
						SubjectName:        subjName,
						SubjectTeacherName: a.TeacherName,
					})
					issues = append(issues, store.ImportIssue{
						Severity: "warning",
						Row:      row.Number,
						Column:   headHeader,
						Code:     "head_teacher_typo_candidate",
						Args:     []string{className, headName, subjName, a.TeacherName},
					})
				}
			}
		}

		// 若本行既无班主任也无任何任课教师（如底部备注行），跳过不入表。
		if headName == "" && len(assignments) == 0 {
			continue
		}

		electiveHint := curElective
		walkingHint := classWalking || strings.Contains(electiveHint, "走班")
		trackHint := trackFromElective(electiveHint)
		if trackHint == "" {
			trackHint = trackFromText(electiveHint)
		}

		data.Classes = append(data.Classes, store.SchoolRosterClass{
			Grade:              curGrade,
			ClassName:          className,
			ClassType:          curClassType,
			TrackHint:          trackHint,
			ElectiveHint:       electiveHint,
			WalkingHint:        walkingHint,
			HeadTeacherName:    headName,
			HeadTeacherSubject: headSubject,
			HeadTeacherAlias:   headAlias,
			Assignments:        assignments,
			SourceSheet:        table.Sheet,
			SourceRow:          row.Number,
		})
	}

	if len(data.Classes) == 0 {
		issues = append(issues, store.ImportIssue{
			Severity: "blocking", Row: table.HeaderRow, Column: mapping[FieldClassName],
			Code: "no_rows",
		})
	}
	return data, issues, nil
}

func findRosterSubjectColumn(headers []string, subj store.Subject) int {
	for idx, header := range headers {
		clean := strings.TrimSpace(header)
		if clean == "" {
			continue
		}
		if clean == subj.Name || clean == subj.Key {
			return idx
		}
		if aliasKey, ok := rosterSubjectAliases[clean]; ok && aliasKey == subj.Key {
			return idx
		}
	}
	return -1
}

func parseGradeText(text string) string {
	clean := strings.TrimSpace(text)
	if clean == "" {
		return ""
	}
	// 去除全角/半角空格与空白字符，兼容学校表格中「高   一」「高   二」「高   三」等居中空格写法。
	compact := strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, clean)
	lower := strings.ToLower(clean)
	switch {
	case lower == "g1" || strings.Contains(compact, "高一") || lower == "grade 10" || compact == "10":
		return store.PhaseG1
	case lower == "g2" || strings.Contains(compact, "高二") || lower == "grade 11" || compact == "11":
		return store.PhaseG2
	case lower == "g3" || strings.Contains(compact, "高三") || lower == "grade 12" || compact == "12":
		return store.PhaseG3
	default:
		return ""
	}
}

func inferTableGrade(table excel.Table) string {
	if g := parseGradeText(table.Sheet); g != "" {
		return g
	}
	for _, lead := range table.LeadRows {
		for _, cell := range lead.Values {
			if g := parseGradeText(cell); g != "" {
				return g
			}
		}
	}
	return ""
}

var rosterYearPattern = regexp.MustCompile(`(20\d{2})\s*年?\s*(秋|春)`)

func inferRosterMeta(table excel.Table) (academicYearStart int, term string, unsplit bool) {
	texts := []string{table.Sheet}
	for _, lead := range table.LeadRows {
		texts = append(texts, lead.Values...)
	}
	combined := strings.Join(texts, " ")
	if strings.Contains(combined, "分科前") || strings.Contains(combined, "未分科") {
		unsplit = true
	}
	if m := rosterYearPattern.FindStringSubmatch(combined); len(m) == 3 {
		yr, err := strconv.Atoi(m[1])
		if err == nil && yr >= 2000 && yr <= 2100 {
			switch m[2] {
			case "秋":
				academicYearStart = yr
				term = store.ExamTermFirst
			case "春":
				academicYearStart = yr - 1
				term = store.ExamTermSecond
			}
		}
	}
	return academicYearStart, term, unsplit
}

func runeHammingDistance(a, b string) int {
	ra := []rune(a)
	rb := []rune(b)
	if len(ra) != len(rb) || len(ra) == 0 {
		return -1
	}
	diff := 0
	for i := range ra {
		if ra[i] != rb[i] {
			diff++
		}
	}
	return diff
}

// isHeadTeacherTypoCandidate 判断两个教师姓名是否同姓且仅差 1 字，
// 避免「张老师/李老师」「张伟/李伟」等不同姓教师产生误报。
func isHeadTeacherTypoCandidate(a, b string) bool {
	ra := []rune(a)
	rb := []rune(b)
	if len(ra) < 2 || len(ra) != len(rb) {
		return false
	}
	if ra[0] != rb[0] {
		return false
	}
	return runeHammingDistance(a, b) == 1
}
