package store

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/plugins/sqlite"

	"tally/internal/school"
)

// SchoolRosterAliasNote 记录全校任课表解析时从学科后缀提取出的教师别名说明。
type SchoolRosterAliasNote struct {
	Original    string
	BaseName    string
	Subject     string
	SubjectName string
	Alias       string
}

// SchoolRosterTypoCandidate 记录同班班主任与任课教师姓名仅差一字的疑似错字候选。
type SchoolRosterTypoCandidate struct {
	Key                string
	Grade              string
	ClassName          string
	Row                int
	HeadTeacherName    string
	Subject            string
	SubjectName        string
	SubjectTeacherName string
}

// SchoolRosterAssignment 描述全校任课表中一个班级的单科任课记录。
type SchoolRosterAssignment struct {
	Subject     string
	TeacherName string
	Alias       string
	SourceRow   int
}

// SchoolRosterClass 描述全校任课表中解析出的单个行政班行（含班型、选科、班主任与全部学科任课）。
type SchoolRosterClass struct {
	Grade              string // g1 | g2 | g3
	ClassName          string
	ClassType          string
	TrackHint          string
	ElectiveHint       string
	WalkingHint        bool
	HeadTeacherName    string
	HeadTeacherSubject string
	HeadTeacherAlias   string
	Assignments        []SchoolRosterAssignment
	SourceSheet        string
	SourceRow          int
}

// SchoolRosterData 是全校任课教师一览表的完整解析结果。
type SchoolRosterData struct {
	Classes              []SchoolRosterClass
	AliasNotes           []SchoolRosterAliasNote
	TypoCandidates       []SchoolRosterTypoCandidate
	IgnoredColumns       []string
	SuggestedAcademicYr  int
	SuggestedTerm        string
	SuggestedUnsplitHint bool
}

// SchoolRosterImportRequest 是全校任课表校验与导入的请求参数。
type SchoolRosterImportRequest struct {
	Data                 SchoolRosterData
	Report               ImportReport
	Mapping              map[string]string
	Issues               []ImportIssue
	CreateMissingCohorts bool
	// TargetAcademicYearStart 可选指定本任课表对应的学年起始年（例如 2025 表示 2025-2026 学年）；
	// 设置后会优先按该学年反推对应届与历史阶段，支持在 2026-2027 学年直接补录 2025-2026 春季任课表。
	TargetAcademicYearStart int
	// TargetTerm 指定本任课表对应的学期（"" | "autumn" | "spring"）。
	TargetTerm string
	// TargetRosterKey 可选显式指定分班分期（如 "" 分科前 / "post_split" 分科后）；未显式指定时按阶段激活分期处理。
	TargetRosterKey string
	// UseExplicitRosterKey 为 true 时严格使用 TargetRosterKey（允许显式指定 "" 写入分科前）。
	UseExplicitRosterKey bool
	// KeepExistingAssignments 为 true 时仅追加不替换同教学班同学期已有主讲老师；默认 false（自动替换旧老师并记入回滚账本）。
	KeepExistingAssignments bool
	// TypoMergeDecisions 按 TypoCandidate.Key 指定错字处理策略："use_subject"、"use_head" 或 "" / "separate"。
	TypoMergeDecisions map[string]string
}

// SchoolRosterGradePreview 描述全校任课表预检中单个年级的统计与目标届匹配情况。
type SchoolRosterGradePreview struct {
	Grade                   string // g1 | g2 | g3
	CohortID                int64
	CohortName              string
	SuggestedEnrollmentYear int
	MissingCohort           bool
	ClassesTotal            int
	ClassesNew              int
	ClassesUpdate           int
	HeadTeachers            int
	AssignmentsTotal        int
	AssignmentsNew          int
	AssignmentsUpdate       int
}

// SchoolRosterPreview 是全校任课表写入前的结构化预检结果。
type SchoolRosterPreview struct {
	Preview            ImportPreview
	Grades             []SchoolRosterGradePreview
	TotalClasses       int
	TotalHeadTeachers  int
	TotalAssignments   int
	DistinctTeachers   int
	CrossGradeTeachers []string
	AliasNotes         []SchoolRosterAliasNote
	IgnoredColumns     []string
	TypoCandidates     []SchoolRosterTypoCandidate
}

// SchoolRosterSummary 是全校任课表原子导入完成后的结果摘要。
type SchoolRosterSummary struct {
	ImportRunID         int64
	CohortsCreated      int
	ClassesCreated      int
	ClassesUpdated      int
	TeachersCreated     int
	TeachersUpdated     int
	HeadTeachersSet     int
	GroupsCreated       int
	AssignmentsAdded    int
	AssignmentsReplaced int
	Grades              []SchoolRosterGradePreview
	Warnings            []string
}

type resolvedRosterTeacher struct {
	key        string
	name       string
	subject    string
	aliases    []string
	existingID int64
	sourceRow  int
	sheet      string
	grades     map[string]bool
}

// ValidateSchoolRosterImport 在写入前校验全校/单年级任课教师一览表，返回按年级分组的预检摘要、
// 缺失届建议年份、去重教师数、跨年级兼任教师、别名说明与疑似错字候选。
func (s *Store) ValidateSchoolRosterImport(ctx context.Context, academicYearStart int, req SchoolRosterImportRequest) (SchoolRosterPreview, error) {
	if req.TargetAcademicYearStart > 0 {
		academicYearStart = req.TargetAcademicYearStart
	}
	if academicYearStart <= 0 {
		var err error
		academicYearStart, err = s.AcademicYear(ctx)
		if err != nil {
			return SchoolRosterPreview{}, err
		}
	}
	targetTerm := strings.TrimSpace(req.TargetTerm)
	subjects, err := s.subjectFullMarksMap(ctx)
	if err != nil {
		return SchoolRosterPreview{}, err
	}
	cohorts, err := s.ListCohorts(ctx)
	if err != nil {
		return SchoolRosterPreview{}, err
	}
	activeByPhase := map[string]Cohort{}
	byEnrollYear := map[int]Cohort{}
	for _, c := range cohorts {
		byEnrollYear[c.EnrollmentYear] = c
		if ValidSchoolPhase(c.CurrentPhase) {
			if prev, exists := activeByPhase[c.CurrentPhase]; !exists || c.EnrollmentYear > prev.EnrollmentYear {
				activeByPhase[c.CurrentPhase] = c
			}
		}
	}

	resolveCohortForGrade := func(grade string, suggestedYear int) (Cohort, bool) {
		if req.TargetAcademicYearStart > 0 {
			if c, ok := byEnrollYear[suggestedYear]; ok {
				return c, true
			}
		}
		if c, ok := activeByPhase[grade]; ok {
			return c, true
		}
		return Cohort{}, false
	}

	resolveRosterKeyFor := func(cohortID int64, grade string) (string, error) {
		if req.UseExplicitRosterKey || strings.TrimSpace(req.TargetRosterKey) != "" {
			return strings.TrimSpace(req.TargetRosterKey), nil
		}
		return s.ActiveRosterKey(ctx, cohortID, grade)
	}

	classes := applySchoolRosterTypoDecisions(req.Data, req.TypoMergeDecisions)
	out := SchoolRosterPreview{
		Preview: ImportPreview{
			Kind:   "school_roster",
			Issues: append([]ImportIssue(nil), req.Issues...),
		},
		AliasNotes:     append([]SchoolRosterAliasNote(nil), req.Data.AliasNotes...),
		IgnoredColumns: append([]string(nil), req.Data.IgnoredColumns...),
		TypoCandidates: append([]SchoolRosterTypoCandidate(nil), req.Data.TypoCandidates...),
	}
	if len(classes) == 0 {
		out.Preview.Issues = append(out.Preview.Issues, ImportIssue{
			Severity: "blocking", Column: "class_name", Code: "no_rows",
		})
		finalizeImportPreviewCounts(&out.Preview)
		return out, nil
	}

	gradeOrder := []string{PhaseG1, PhaseG2, PhaseG3}
	gradeMap := map[string]*SchoolRosterGradePreview{}
	existingClassesByGrade := map[string]map[string]int64{}
	existingAssignByGrade := map[string]map[string]bool{}
	seenClassByGrade := map[string]map[string]bool{}
	seenAssignByGrade := map[string]map[string]bool{}

	ensureGrade := func(grade string) (*SchoolRosterGradePreview, error) {
		if gp, ok := gradeMap[grade]; ok {
			return gp, nil
		}
		suggestedYear := suggestedEnrollmentYearForGrade(academicYearStart, grade)
		gp := &SchoolRosterGradePreview{
			Grade:                   grade,
			SuggestedEnrollmentYear: suggestedYear,
		}
		if c, ok := resolveCohortForGrade(grade, suggestedYear); ok {
			gp.CohortID = c.ID
			gp.CohortName = c.Name
			gp.MissingCohort = false
			rk, rkErr := resolveRosterKeyFor(c.ID, grade)
			if rkErr != nil {
				return nil, rkErr
			}
			clsMap, err := s.phaseClassIDMapForPeriod(ctx, c.ID, grade, rk)
			if err != nil {
				return nil, err
			}
			existingClassesByGrade[grade] = clsMap
			aRows, err := s.db.Query(ctx, `SELECT tg.subject, COALESCE(c.name, tg.name), t.name
				FROM teaching_assignments ta
				JOIN teaching_groups tg ON tg.id = ta.teaching_group_id
				JOIN teachers t ON t.id = ta.teacher_id
				LEFT JOIN classes c ON c.id = tg.admin_class_id
				WHERE ta.cohort_id = ? AND ta.phase = ? AND tg.roster_key = ? AND ta.term = ? AND ta.status = 'active'`,
				c.ID, grade, rk, targetTerm)
			if err != nil {
				return nil, err
			}
			aSet := make(map[string]bool, len(aRows.Values))
			for _, r := range aRows.Values {
				aSet[stringValue(r[0])+"\x00"+ClassNameMatchKey(stringValue(r[1]))+"\x00"+NormalizeTeacherName(stringValue(r[2]))] = true
			}
			existingAssignByGrade[grade] = aSet
		} else {
			gp.MissingCohort = true
			gp.CohortName = formatCohortLabel(suggestedYear)
			existingClassesByGrade[grade] = map[string]int64{}
			existingAssignByGrade[grade] = map[string]bool{}
			if conflict, exists := byEnrollYear[suggestedYear]; exists {
				out.Preview.Issues = append(out.Preview.Issues, ImportIssue{
					Severity: "blocking", Column: "grade", Code: "cohort_enrollment_conflict",
					Args: []string{grade, strconv.Itoa(suggestedYear), conflict.CurrentPhase},
				})
			} else if !req.CreateMissingCohorts {
				out.Preview.Issues = append(out.Preview.Issues, ImportIssue{
					Severity: "blocking", Column: "grade", Code: "missing_cohort",
					Args: []string{grade, strconv.Itoa(suggestedYear)},
				})
			} else {
				out.Preview.Issues = append(out.Preview.Issues, ImportIssue{
					Severity: "warning", Column: "grade", Code: "cohort_will_be_created",
					Args: []string{grade, strconv.Itoa(suggestedYear)},
				})
			}
		}
		seenClassByGrade[grade] = map[string]bool{}
		seenAssignByGrade[grade] = map[string]bool{}
		gradeMap[grade] = gp
		return gp, nil
	}

	// Pass 1: 校验班级与任课行，收集去重后的有效班级与学科教师集合。
	rosterTeachers := map[string]*resolvedRosterTeacher{}
	subjectsByName := map[string]map[string]bool{}
	acceptedClasses := make([]SchoolRosterClass, 0, len(classes))

	for _, cls := range classes {
		grade := strings.TrimSpace(cls.Grade)
		if !ValidSchoolPhase(grade) {
			out.Preview.Issues = append(out.Preview.Issues, ImportIssue{
				Severity: "blocking", Row: cls.SourceRow, Column: "grade", Code: "missing_grade", Args: []string{cls.ClassName},
			})
			continue
		}
		cleanedCls, _ := NormalizeRosterClassName(cls.ClassName)
		cname := normalizeClassName(cleanedCls)
		if cname == "" {
			out.Preview.Issues = append(out.Preview.Issues, ImportIssue{
				Severity: "blocking", Row: cls.SourceRow, Column: "class_name", Code: "missing_field",
			})
			continue
		}
		gp, err := ensureGrade(grade)
		if err != nil {
			return SchoolRosterPreview{}, err
		}

		cKey := ClassNameMatchKey(cname)
		if seenClassByGrade[grade][cKey] {
			out.Preview.Issues = append(out.Preview.Issues, ImportIssue{
				Severity: "warning", Row: cls.SourceRow, Column: "class_name", Code: "duplicate_class", Args: []string{cname},
			})
			out.Preview.Skip++
			continue
		}
		seenClassByGrade[grade][cKey] = true
		acceptedClasses = append(acceptedClasses, cls)
		gp.ClassesTotal++
		out.TotalClasses++
		if lookupClassID(existingClassesByGrade[grade], cname) > 0 {
			gp.ClassesUpdate++
			out.Preview.Update++
		} else {
			gp.ClassesNew++
			out.Preview.New++
		}

		if headName := NormalizeTeacherName(cls.HeadTeacherName); headName != "" {
			gp.HeadTeachers++
			out.TotalHeadTeachers++
		}

		for _, a := range cls.Assignments {
			subj := strings.TrimSpace(a.Subject)
			tname := NormalizeTeacherName(a.TeacherName)
			if subj == "" || tname == "" {
				continue
			}
			if _, ok := subjects[subj]; !ok {
				out.Preview.Issues = append(out.Preview.Issues, ImportIssue{
					Severity: "blocking", Row: a.SourceRow, Column: "subject", Code: "unknown_subject", Args: []string{subj},
				})
				continue
			}
			aKey := subj + "\x00" + cKey + "\x00" + tname
			if seenAssignByGrade[grade][aKey] {
				out.Preview.Skip++
				continue
			}
			seenAssignByGrade[grade][aKey] = true
			gp.AssignmentsTotal++
			out.TotalAssignments++
			if existingAssignByGrade[grade][aKey] {
				gp.AssignmentsUpdate++
				out.Preview.Update++
			} else {
				gp.AssignmentsNew++
				out.Preview.New++
			}

			tKey := tname + "\x00" + subj
			rt, ok := rosterTeachers[tKey]
			if !ok {
				existingID := s.lookupTeacherID(ctx, "", tname, subj)
				if existingID == 0 && a.Alias != "" {
					existingID = s.lookupTeacherID(ctx, "", a.Alias, subj)
				}
				rt = &resolvedRosterTeacher{
					key:        tKey,
					name:       tname,
					subject:    subj,
					existingID: existingID,
					sourceRow:  a.SourceRow,
					sheet:      cls.SourceSheet,
					grades:     map[string]bool{},
				}
				rosterTeachers[tKey] = rt
			}
			if a.Alias != "" {
				rt.aliases = mergeAliases(rt.aliases, []string{a.Alias})
			}
			rt.grades[grade] = true
			if subjectsByName[tname] == nil {
				subjectsByName[tname] = map[string]bool{}
			}
			subjectsByName[tname][subj] = true
		}
	}

	// Pass 2: 仅对去重后的有效班级解析班主任教师实体（优先同班消歧，其次全表唯一学科，再次库内唯一匹配，否则新建纯班主任）。
	for _, cls := range acceptedClasses {
		grade := strings.TrimSpace(cls.Grade)
		headName := NormalizeTeacherName(cls.HeadTeacherName)
		if headName == "" {
			continue
		}
		rt := s.resolveRosterHeadTeacher(ctx, cls, headName, rosterTeachers, subjectsByName)
		rt.grades[grade] = true
	}

	// 汇总去重教师与跨年级教师。
	out.DistinctTeachers = len(rosterTeachers)
	crossSet := map[string]bool{}
	for _, rt := range rosterTeachers {
		if len(rt.grades) >= 2 {
			crossSet[rt.name] = true
			continue
		}
		if rt.existingID > 0 {
			for grade := range rt.grades {
				gp := gradeMap[grade]
				if gp == nil || gp.CohortID <= 0 {
					continue
				}
				if warn, wErr := s.DetectCrossGradeWarnings(ctx, rt.existingID, gp.CohortID); wErr == nil && warn != nil {
					crossSet[rt.name] = true
				}
			}
		}
	}
	for name := range crossSet {
		out.CrossGradeTeachers = append(out.CrossGradeTeachers, name)
	}
	sort.Strings(out.CrossGradeTeachers)

	for _, grade := range gradeOrder {
		if gp, ok := gradeMap[grade]; ok {
			out.Grades = append(out.Grades, *gp)
		}
	}
	finalizeImportPreviewCounts(&out.Preview)
	return out, nil
}

// ApplySchoolRosterImport 在单个原子事务内写入全校/单年级任课教师一览表：
// 可选自动创建缺失届，更新或新建班级、教师（含别名）、班主任、常规教学班与任课关系，
// 并完整记录 import_runs / import_sheets / import_issues / import_changes 以支持 UndoImportRun 完整回滚。
func (s *Store) ApplySchoolRosterImport(ctx context.Context, academicYearStart int, req SchoolRosterImportRequest) (SchoolRosterSummary, error) {
	if req.TargetAcademicYearStart > 0 {
		academicYearStart = req.TargetAcademicYearStart
	}
	if academicYearStart <= 0 {
		var err error
		academicYearStart, err = s.AcademicYear(ctx)
		if err != nil {
			return SchoolRosterSummary{}, err
		}
	}
	targetTerm := strings.TrimSpace(req.TargetTerm)
	preview, err := s.ValidateSchoolRosterImport(ctx, academicYearStart, req)
	if err != nil {
		return SchoolRosterSummary{}, err
	}
	if preview.Preview.Blocking > 0 {
		return SchoolRosterSummary{}, fmt.Errorf("%w: %s", ErrImportBlocked, issueCodeSummary(preview.Preview.Issues))
	}

	hash := strings.TrimSpace(req.Report.FileHash)
	if hash == "" {
		hash = fmt.Sprintf("manual-%d", s.now().UnixNano())
	}
	dupRows, err := s.db.Query(ctx, `SELECT id, status FROM import_runs
		WHERE scope_type = 'school' AND scope_id = 0 AND kind = 'school_roster' AND file_hash = ? LIMIT 1`, hash)
	if err != nil {
		return SchoolRosterSummary{}, err
	}

	alloc := newTableIDAllocator(s)
	now := s.now().Format(time.RFC3339Nano)
	mapJSON := "{}"
	if len(req.Mapping) > 0 {
		if raw, mErr := json.Marshal(req.Mapping); mErr == nil {
			mapJSON = string(raw)
		}
	}

	var statements []sqlite.Statement
	var changes []importChange
	var runID int64

	if len(dupRows.Values) > 0 {
		existingID := intValue(dupRows.Values[0][0])
		status := stringValue(dupRows.Values[0][1])
		if status == "applied" {
			return SchoolRosterSummary{}, ErrDuplicateImport
		}
		runID = existingID
		statements = append(statements, sqlite.Statement{
			SQL: `UPDATE import_runs SET relative_path = ?, stored_path = ?, converted_path = ?,
				file_format = ?, row_count = ?, inserted_count = ?, updated_count = ?, skipped_count = ?,
				blocking_count = ?, warning_count = ?, status = 'applied', mapping_json = ?, created_at = ?
				WHERE id = ?`,
			Args: []any{
				req.Report.Path, req.Report.StoredPath, req.Report.ConvertedPath, req.Report.Format,
				req.Report.RowCount, preview.Preview.New, preview.Preview.Update, preview.Preview.Skip,
				preview.Preview.Blocking, preview.Preview.Warnings, mapJSON, now, runID,
			},
		})
	} else {
		runID, err = alloc.Next(ctx, "import_runs")
		if err != nil {
			return SchoolRosterSummary{}, err
		}
		statements = append(statements, sqlite.Statement{
			SQL: `INSERT INTO import_runs(
				id, scope_type, scope_id, kind, file_hash, relative_path, stored_path, converted_path,
				file_format, row_count, inserted_count, updated_count, skipped_count, blocking_count, warning_count,
				status, mapping_json, created_at)
				VALUES (?, 'school', 0, 'school_roster', ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'applied', ?, ?)`,
			Args: []any{
				runID, hash, req.Report.Path, req.Report.StoredPath, req.Report.ConvertedPath, req.Report.Format,
				req.Report.RowCount, preview.Preview.New, preview.Preview.Update, preview.Preview.Skip,
				preview.Preview.Blocking, preview.Preview.Warnings, mapJSON, now,
			},
		})
	}

	summary := SchoolRosterSummary{
		ImportRunID: runID,
		Grades:      append([]SchoolRosterGradePreview(nil), preview.Grades...),
	}
	for _, iss := range preview.Preview.Issues {
		if iss.Severity == "warning" {
			summary.Warnings = append(summary.Warnings, iss.Code)
		}
	}

	// 1. 解析并按需创建缺失届（cohorts）。
	cohortIDByGrade := map[string]int64{}
	for idx := range summary.Grades {
		gp := &summary.Grades[idx]
		if !gp.MissingCohort && gp.CohortID > 0 {
			cohortIDByGrade[gp.Grade] = gp.CohortID
			continue
		}
		if !req.CreateMissingCohorts {
			return SchoolRosterSummary{}, fmt.Errorf("%w: missing_cohort", ErrImportBlocked)
		}
		enrollYear := gp.SuggestedEnrollmentYear
		if err := school.ValidateEnrollmentYear(enrollYear, academicYearStart); err != nil {
			return SchoolRosterSummary{}, err
		}
		cid, err := alloc.Next(ctx, "cohorts")
		if err != nil {
			return SchoolRosterSummary{}, err
		}
		gradYear := enrollYear + 3
		gradeAcademicStart := enrollYear + PhaseIndex(gp.Grade) - 1
		statements = append(statements, sqlite.Statement{
			SQL: `INSERT INTO cohorts(
				id, enrollment_year, graduation_year, current_phase, current_academic_year_start, graduated_at, created_at)
				VALUES (?, ?, ?, ?, ?, NULL, ?)`,
			Args: []any{cid, enrollYear, gradYear, gp.Grade, gradeAcademicStart, now},
		})
		changes = append(changes, importChange{
			TableName: "cohorts", RowID: cid, Action: "insert",
			Before: map[string]any{"enrollment_year": enrollYear, "phase": gp.Grade},
		})
		gp.CohortID = cid
		gp.MissingCohort = false
		cohortIDByGrade[gp.Grade] = cid
		summary.CohortsCreated++
	}

	classes := dedupeValidSchoolRosterClasses(applySchoolRosterTypoDecisions(req.Data, req.TypoMergeDecisions))

	// 2. 收集全部教师实体（Pass 1 学科教师，Pass 2 班主任），统一建档或补充别名。
	rosterTeachers := map[string]*resolvedRosterTeacher{}
	subjectsByName := map[string]map[string]bool{}
	for _, cls := range classes {
		for _, a := range cls.Assignments {
			subj := strings.TrimSpace(a.Subject)
			tname := NormalizeTeacherName(a.TeacherName)
			if subj == "" || tname == "" {
				continue
			}
			tKey := tname + "\x00" + subj
			rt, ok := rosterTeachers[tKey]
			if !ok {
				existingID := s.lookupTeacherID(ctx, "", tname, subj)
				if existingID == 0 && a.Alias != "" {
					existingID = s.lookupTeacherID(ctx, "", a.Alias, subj)
				}
				rt = &resolvedRosterTeacher{
					key:        tKey,
					name:       tname,
					subject:    subj,
					existingID: existingID,
					sourceRow:  a.SourceRow,
					sheet:      cls.SourceSheet,
					grades:     map[string]bool{},
				}
				rosterTeachers[tKey] = rt
			}
			if a.Alias != "" {
				rt.aliases = mergeAliases(rt.aliases, []string{a.Alias})
			}
			rt.grades[cls.Grade] = true
			if subjectsByName[tname] == nil {
				subjectsByName[tname] = map[string]bool{}
			}
			subjectsByName[tname][subj] = true
		}
	}

	headTeacherKeyByClass := make([]string, len(classes))
	for i, cls := range classes {
		headName := NormalizeTeacherName(cls.HeadTeacherName)
		if headName == "" {
			continue
		}
		rt := s.resolveRosterHeadTeacher(ctx, cls, headName, rosterTeachers, subjectsByName)
		rt.grades[cls.Grade] = true
		headTeacherKeyByClass[i] = rt.key
	}

	// 按确定性顺序写入 teachers，避免 map 遍历顺序波动。
	teacherKeys := make([]string, 0, len(rosterTeachers))
	for k := range rosterTeachers {
		teacherKeys = append(teacherKeys, k)
	}
	sort.Strings(teacherKeys)

	teacherIDByKey := make(map[string]int64, len(teacherKeys))
	updatedTeacherIDs := map[int64]bool{}
	for _, k := range teacherKeys {
		rt := rosterTeachers[k]
		if rt.existingID > 0 {
			teacherIDByKey[k] = rt.existingID
			if !updatedTeacherIDs[rt.existingID] {
				prevRows, err := s.db.Query(ctx, `SELECT primary_subject, aliases_json FROM teachers WHERE id = ?`, rt.existingID)
				if err != nil {
					return SchoolRosterSummary{}, err
				}
				if len(prevRows.Values) > 0 {
					oldSubj := stringValue(prevRows.Values[0][0])
					oldAliasesJSON := stringValue(prevRows.Values[0][1])
					newSubj := oldSubj
					if newSubj == "" && rt.subject != "" {
						newSubj = rt.subject
					}
					mergedAliases := mergeAliases(parseAliasesJSON(oldAliasesJSON), rt.aliases)
					newAliasesJSON := encodeAliasesJSON(mergedAliases)
					if newSubj != oldSubj || newAliasesJSON != oldAliasesJSON {
						changes = append(changes, importChange{
							TableName: "teachers", RowID: rt.existingID, Action: "update",
							Before: map[string]any{"primary_subject": oldSubj, "aliases_json": oldAliasesJSON},
						})
						statements = append(statements, sqlite.Statement{
							SQL:  `UPDATE teachers SET primary_subject = ?, aliases_json = ?, updated_at = ? WHERE id = ?`,
							Args: []any{newSubj, newAliasesJSON, now, rt.existingID},
						})
						summary.TeachersUpdated++
						updatedTeacherIDs[rt.existingID] = true
					}
				}
			}
			continue
		}
		tid, err := alloc.Next(ctx, "teachers")
		if err != nil {
			return SchoolRosterSummary{}, err
		}
		statements = append(statements, sqlite.Statement{
			SQL: `INSERT INTO teachers(
				id, teacher_no, name, primary_subject, aliases_json, status, note, import_run_id, source_sheet, source_row, created_at, updated_at)
				VALUES (?, '', ?, ?, ?, 'active', '', ?, ?, ?, ?, ?)`,
			Args: []any{tid, rt.name, rt.subject, encodeAliasesJSON(rt.aliases), runID, rt.sheet, rt.sourceRow, now, now},
		})
		changes = append(changes, importChange{
			TableName: "teachers", RowID: tid, Action: "insert",
			Before: map[string]any{"name": rt.name, "primary_subject": rt.subject},
		})
		teacherIDByKey[k] = tid
		summary.TeachersCreated++
	}

	// 3. 按年级写入行政班、班主任、常规教学班与任课关系（支持分期 roster_key 与分学期 term，自动替换同教学班旧主讲老师）。
	rosterKeyByGrade := map[string]string{}
	existingClassesCache := map[string]map[string]int64{}
	seenClass := map[string]int64{}
	pendingGroups := map[string]int64{}
	pendingAssign := map[string]bool{}
	replacedGroups := map[string]bool{}
	affectedScopes := map[string]bool{}

	for idx, cls := range classes {
		grade := strings.TrimSpace(cls.Grade)
		cohortID := cohortIDByGrade[grade]
		cleanedCls, clsWalk := NormalizeRosterClassName(cls.ClassName)
		cname := normalizeClassName(cleanedCls)
		if clsWalk {
			cls.WalkingHint = true
		}
		if cohortID <= 0 || cname == "" {
			continue
		}
		rk, hasRK := rosterKeyByGrade[grade]
		if !hasRK {
			if req.UseExplicitRosterKey || strings.TrimSpace(req.TargetRosterKey) != "" {
				rk = strings.TrimSpace(req.TargetRosterKey)
			} else {
				var rkErr error
				rk, rkErr = s.ActiveRosterKey(ctx, cohortID, grade)
				if rkErr != nil {
					return SchoolRosterSummary{}, rkErr
				}
			}
			rosterKeyByGrade[grade] = rk
		}
		affectedScopes[fmt.Sprintf("cohort:%d:%s", cohortID, grade)] = true

		if _, ok := existingClassesCache[grade]; !ok {
			cm, err := s.phaseClassIDMapForPeriod(ctx, cohortID, grade, rk)
			if err != nil {
				return SchoolRosterSummary{}, err
			}
			existingClassesCache[grade] = cm
		}
		classScopeKey := fmt.Sprintf("%d\x00%s\x00%s\x00%s", cohortID, grade, rk, ClassNameMatchKey(cname))
		if _, dup := seenClass[classScopeKey]; dup {
			continue
		}

		classID := lookupClassID(existingClassesCache[grade], cname)
		if classID > 0 {
			cRows, err := s.db.Query(ctx, `SELECT class_type, track_hint, elective_hint, walking_hint FROM classes WHERE id = ?`, classID)
			if err != nil {
				return SchoolRosterSummary{}, err
			}
			if len(cRows.Values) > 0 {
				oldType := stringValue(cRows.Values[0][0])
				oldTrack := stringValue(cRows.Values[0][1])
				oldElective := stringValue(cRows.Values[0][2])
				oldWalking := intValue(cRows.Values[0][3])
				newType := oldType
				if strings.TrimSpace(cls.ClassType) != "" {
					newType = strings.TrimSpace(cls.ClassType)
				}
				newTrack := oldTrack
				if strings.TrimSpace(cls.TrackHint) != "" {
					newTrack = strings.TrimSpace(cls.TrackHint)
				}
				newElective := oldElective
				if strings.TrimSpace(cls.ElectiveHint) != "" {
					newElective = strings.TrimSpace(cls.ElectiveHint)
				}
				newWalking := oldWalking
				if cls.WalkingHint {
					newWalking = 1
				} else if strings.TrimSpace(cls.ElectiveHint) != "" {
					newWalking = 0
				}
				if newType != oldType || newTrack != oldTrack || newElective != oldElective || newWalking != oldWalking {
					changes = append(changes, importChange{
						TableName: "classes", RowID: classID, Action: "update",
						Before: map[string]any{
							"class_type":    oldType,
							"track_hint":    oldTrack,
							"elective_hint": oldElective,
							"walking_hint":  oldWalking,
						},
					})
					statements = append(statements, sqlite.Statement{
						SQL:  `UPDATE classes SET class_type = ?, track_hint = ?, elective_hint = ?, walking_hint = ? WHERE id = ?`,
						Args: []any{newType, newTrack, newElective, newWalking, classID},
					})
				}
				summary.ClassesUpdated++
			}
		} else {
			classID, err = alloc.Next(ctx, "classes")
			if err != nil {
				return SchoolRosterSummary{}, err
			}
			statements = append(statements, sqlite.Statement{
				SQL: `INSERT INTO classes(
					id, cohort_id, phase, roster_key, name, track_hint, class_type, elective_hint, walking_hint,
					status, import_run_id, source_sheet, source_row, created_at)
					VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 'active', ?, ?, ?, ?)`,
				Args: []any{
					classID, cohortID, grade, rk, cname,
					strings.TrimSpace(cls.TrackHint), strings.TrimSpace(cls.ClassType),
					strings.TrimSpace(cls.ElectiveHint), boolInt(cls.WalkingHint),
					runID, cls.SourceSheet, cls.SourceRow, now,
				},
			})
			changes = append(changes, importChange{
				TableName: "classes", RowID: classID, Action: "insert",
				Before: map[string]any{"cohort_id": cohortID, "phase": grade, "name": cname},
			})
			existingClassesCache[grade][cname] = classID
			if mk := ClassNameMatchKey(cname); mk != "" {
				existingClassesCache[grade][mk] = classID
			}
			summary.ClassesCreated++
		}
		seenClass[classScopeKey] = classID

		// 3a. 班主任（按学期维度检查，如有替换则先结束旧任期，再插入新任期，便于逆序 Undo 时无唯一约束冲突）。
		if htKey := headTeacherKeyByClass[idx]; htKey != "" {
			if htTeacherID := teacherIDByKey[htKey]; htTeacherID > 0 {
				htRows, err := s.db.Query(ctx, `SELECT id, teacher_id, status, ended_at, end_reason
					FROM class_head_teachers WHERE class_id = ? AND term = ? AND status = 'active' LIMIT 1`, classID, targetTerm)
				if err != nil {
					return SchoolRosterSummary{}, err
				}
				alreadySame := false
				if len(htRows.Values) > 0 {
					prevID := intValue(htRows.Values[0][0])
					prevTID := intValue(htRows.Values[0][1])
					if prevTID == htTeacherID {
						alreadySame = true
					} else {
						changes = append(changes, importChange{
							TableName: "class_head_teachers", RowID: prevID, Action: "update",
							Before: map[string]any{
								"status":     stringValue(htRows.Values[0][2]),
								"ended_at":   htRows.Values[0][3],
								"end_reason": stringValue(htRows.Values[0][4]),
							},
						})
						statements = append(statements, sqlite.Statement{
							SQL:  `UPDATE class_head_teachers SET status = 'ended', ended_at = ?, end_reason = 'replaced' WHERE id = ?`,
							Args: []any{now, prevID},
						})
					}
				}
				if !alreadySame {
					htID, err := alloc.Next(ctx, "class_head_teachers")
					if err != nil {
						return SchoolRosterSummary{}, err
					}
					statements = append(statements, sqlite.Statement{
						SQL: `INSERT INTO class_head_teachers(id, class_id, teacher_id, cohort_id, phase, term, status, started_at)
							VALUES (?, ?, ?, ?, ?, ?, 'active', ?)`,
						Args: []any{htID, classID, htTeacherID, cohortID, grade, targetTerm, now},
					})
					changes = append(changes, importChange{
						TableName: "class_head_teachers", RowID: htID, Action: "insert",
						Before: map[string]any{"class_id": classID, "teacher_id": htTeacherID, "term": targetTerm},
					})
					summary.HeadTeachersSet++
				}
			}
		}

		// 3b. 常规教学班与任课关系（涵盖全部已启用学科，含音/体/美/信/通；自动替换同教学班同学期旧主讲老师）。
		for _, a := range cls.Assignments {
			subj := strings.TrimSpace(a.Subject)
			tname := NormalizeTeacherName(a.TeacherName)
			if subj == "" || tname == "" {
				continue
			}
			tid := teacherIDByKey[tname+"\x00"+subj]
			if tid <= 0 {
				continue
			}
			tgKey := fmt.Sprintf("%d\x00%s\x00%s\x00%s\x00%d", cohortID, grade, rk, subj, classID)
			tgID, ok := pendingGroups[tgKey]
			if !ok {
				tgRows, err := s.db.Query(ctx, `SELECT id FROM teaching_groups
					WHERE cohort_id = ? AND phase = ? AND roster_key = ? AND subject = ? AND (admin_class_id = ? OR name = ?) LIMIT 1`,
					cohortID, grade, rk, subj, classID, cname)
				if err != nil {
					return SchoolRosterSummary{}, err
				}
				if len(tgRows.Values) > 0 {
					tgID = intValue(tgRows.Values[0][0])
				} else {
					tgID, err = alloc.Next(ctx, "teaching_groups")
					if err != nil {
						return SchoolRosterSummary{}, err
					}
					statements = append(statements, sqlite.Statement{
						SQL: `INSERT INTO teaching_groups(
							id, cohort_id, phase, roster_key, subject, name, kind, admin_class_id, status, import_run_id, source_sheet, source_row, created_at)
							VALUES (?, ?, ?, ?, ?, ?, 'admin', ?, 'active', ?, ?, ?, ?)`,
						Args: []any{tgID, cohortID, grade, rk, subj, cname, classID, runID, cls.SourceSheet, a.SourceRow, now},
					})
					changes = append(changes, importChange{
						TableName: "teaching_groups", RowID: tgID, Action: "insert",
						Before: map[string]any{"cohort_id": cohortID, "phase": grade, "roster_key": rk, "subject": subj, "name": cname},
					})
					summary.GroupsCreated++
				}
				pendingGroups[tgKey] = tgID
			}

			assignKey := fmt.Sprintf("%d\x00%d\x00%s\x00primary", tid, tgID, targetTerm)
			if pendingAssign[assignKey] {
				continue
			}
			pendingAssign[assignKey] = true

			groupTermKey := fmt.Sprintf("%d\x00%s", tgID, targetTerm)
			if !req.KeepExistingAssignments && !replacedGroups[groupTermKey] {
				replacedGroups[groupTermKey] = true
				prevRows, err := s.db.Query(ctx, `SELECT id, teacher_id, status, ended_at, end_reason
					FROM teaching_assignments
					WHERE teaching_group_id = ? AND term = ? AND role = 'primary' AND status = 'active'`,
					tgID, targetTerm)
				if err != nil {
					return SchoolRosterSummary{}, err
				}
				for _, pr := range prevRows.Values {
					prevID := intValue(pr[0])
					prevTID := intValue(pr[1])
					if prevTID == tid {
						continue
					}
					changes = append(changes, importChange{
						TableName: "teaching_assignments", RowID: prevID, Action: "update",
						Before: map[string]any{
							"status":     stringValue(pr[2]),
							"ended_at":   pr[3],
							"end_reason": stringValue(pr[4]),
						},
					})
					statements = append(statements, sqlite.Statement{
						SQL:  `UPDATE teaching_assignments SET status = 'ended', ended_at = ?, end_reason = 'replaced' WHERE id = ?`,
						Args: []any{now, prevID},
					})
					summary.AssignmentsReplaced++
				}
			}

			exAssign, err := s.db.Query(ctx, `SELECT id FROM teaching_assignments
				WHERE teacher_id = ? AND teaching_group_id = ? AND term = ? AND role = 'primary' AND status = 'active' LIMIT 1`,
				tid, tgID, targetTerm)
			if err != nil {
				return SchoolRosterSummary{}, err
			}
			if len(exAssign.Values) == 0 {
				taID, err := alloc.Next(ctx, "teaching_assignments")
				if err != nil {
					return SchoolRosterSummary{}, err
				}
				statements = append(statements, sqlite.Statement{
					SQL: `INSERT INTO teaching_assignments(
						id, teacher_id, cohort_id, phase, term, teaching_group_id, role, status, started_at,
						import_run_id, source_sheet, source_row)
						VALUES (?, ?, ?, ?, ?, ?, 'primary', 'active', ?, ?, ?, ?)`,
					Args: []any{taID, tid, cohortID, grade, targetTerm, tgID, now, runID, cls.SourceSheet, a.SourceRow},
				})
				changes = append(changes, importChange{
					TableName: "teaching_assignments", RowID: taID, Action: "insert",
					Before: map[string]any{"teacher_id": tid, "teaching_group_id": tgID, "term": targetTerm},
				})
				summary.AssignmentsAdded++
			}
		}
	}

	// 4. 账本、工作表与审计日志。
	statements = append(statements, s.importChangeStatements(runID, changes)...)
	statements = append(statements, s.importIssueStatements(runID, preview.Preview.Issues)...)
	statements = append(statements, s.importSheetStatements(runID, req.Report)...)
	for scope := range affectedScopes {
		statements = append(statements, bumpRevisionStatement(scope, now))
	}
	statements = append(statements,
		bumpRevisionStatement("school:faculty", now),
		auditLogStatement("import_school_roster", "school", 0, map[string]any{
			"run":             runID,
			"cohorts_created": summary.CohortsCreated,
			"classes_created": summary.ClassesCreated,
			"classes_updated": summary.ClassesUpdated,
			"teachers_new":    summary.TeachersCreated,
			"assignments":     summary.AssignmentsAdded,
		}, now),
	)

	if _, err := s.db.Transaction(ctx, statements); err != nil {
		return SchoolRosterSummary{}, err
	}
	for grade, cid := range cohortIDByGrade {
		if cid > 0 && ValidSchoolPhase(grade) {
			if err := s.SyncCohortWalkingGroupsForPeriod(ctx, cid, grade, rosterKeyByGrade[grade]); err != nil {
				return SchoolRosterSummary{}, err
			}
		}
	}
	return summary, nil
}

func (s *Store) resolveRosterHeadTeacher(
	ctx context.Context,
	cls SchoolRosterClass,
	headName string,
	rosterTeachers map[string]*resolvedRosterTeacher,
	subjectsByName map[string]map[string]bool,
) *resolvedRosterTeacher {
	// 1. 优先采用同班消歧或错字确认绑定的学科。
	if subj := strings.TrimSpace(cls.HeadTeacherSubject); subj != "" {
		tKey := headName + "\x00" + subj
		if rt, ok := rosterTeachers[tKey]; ok {
			if cls.HeadTeacherAlias != "" {
				rt.aliases = mergeAliases(rt.aliases, []string{cls.HeadTeacherAlias})
			}
			return rt
		}
		existingID := s.lookupTeacherID(ctx, "", headName, subj)
		if existingID == 0 && cls.HeadTeacherAlias != "" {
			existingID = s.lookupTeacherID(ctx, "", cls.HeadTeacherAlias, subj)
		}
		rt := &resolvedRosterTeacher{
			key:        tKey,
			name:       headName,
			subject:    subj,
			aliases:    cleanAliases([]string{cls.HeadTeacherAlias}),
			existingID: existingID,
			sourceRow:  cls.SourceRow,
			sheet:      cls.SourceSheet,
			grades:     map[string]bool{},
		}
		rosterTeachers[tKey] = rt
		return rt
	}

	// 2. 若该姓名在本表仅任教单一学科，则直接归并到该学科教师。
	if subjs := subjectsByName[headName]; len(subjs) == 1 {
		for onlySubj := range subjs {
			if rt, ok := rosterTeachers[headName+"\x00"+onlySubj]; ok {
				return rt
			}
		}
	}

	// 3. 尝试在全校教师库中按姓名唯一匹配（若命中且该 DB 教师已出现在 rosterTeachers 则直接复用）。
	existingID := s.lookupTeacherID(ctx, "", headName, "")
	if existingID > 0 {
		for _, rt := range rosterTeachers {
			if rt.existingID == existingID {
				return rt
			}
		}
		tKey := fmt.Sprintf("existing:%d", existingID)
		if rt, ok := rosterTeachers[tKey]; ok {
			return rt
		}
		rt := &resolvedRosterTeacher{
			key:        tKey,
			name:       headName,
			existingID: existingID,
			sourceRow:  cls.SourceRow,
			sheet:      cls.SourceSheet,
			grades:     map[string]bool{},
		}
		rosterTeachers[tKey] = rt
		return rt
	}

	// 4. 纯班主任（空 primary_subject）。
	tKey := headName + "\x00"
	if rt, ok := rosterTeachers[tKey]; ok {
		return rt
	}
	rt := &resolvedRosterTeacher{
		key:       tKey,
		name:      headName,
		sourceRow: cls.SourceRow,
		sheet:     cls.SourceSheet,
		grades:    map[string]bool{},
	}
	rosterTeachers[tKey] = rt
	return rt
}

func dedupeValidSchoolRosterClasses(classes []SchoolRosterClass) []SchoolRosterClass {
	seen := map[string]bool{}
	out := make([]SchoolRosterClass, 0, len(classes))
	for _, cls := range classes {
		grade := strings.TrimSpace(cls.Grade)
		cname := normalizeClassName(cls.ClassName)
		if !ValidSchoolPhase(grade) || cname == "" {
			continue
		}
		key := grade + "\x00" + ClassNameMatchKey(cname)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, cls)
	}
	return out
}

func applySchoolRosterTypoDecisions(data SchoolRosterData, decisions map[string]string) []SchoolRosterClass {
	classes := make([]SchoolRosterClass, len(data.Classes))
	for i, cls := range data.Classes {
		copied := cls
		copied.Assignments = append([]SchoolRosterAssignment(nil), cls.Assignments...)
		classes[i] = copied
	}
	if len(decisions) == 0 || len(data.TypoCandidates) == 0 {
		return classes
	}
	for _, cand := range data.TypoCandidates {
		decision := strings.TrimSpace(decisions[cand.Key])
		if decision != "use_subject" && decision != "use_head" {
			continue
		}
		candClassKey := ClassNameMatchKey(cand.ClassName)
		candHead := NormalizeTeacherName(cand.HeadTeacherName)
		candSubjTeacher := NormalizeTeacherName(cand.SubjectTeacherName)
		for i := range classes {
			cls := &classes[i]
			if cls.Grade != cand.Grade || ClassNameMatchKey(cls.ClassName) != candClassKey {
				continue
			}
			if NormalizeTeacherName(cls.HeadTeacherName) != candHead {
				continue
			}
			switch decision {
			case "use_subject":
				cls.HeadTeacherName = candSubjTeacher
				cls.HeadTeacherSubject = cand.Subject
				for _, a := range cls.Assignments {
					if a.Subject == cand.Subject && NormalizeTeacherName(a.TeacherName) == candSubjTeacher {
						cls.HeadTeacherAlias = a.Alias
						break
					}
				}
			case "use_head":
				cls.HeadTeacherSubject = cand.Subject
				for j := range cls.Assignments {
					if cls.Assignments[j].Subject == cand.Subject &&
						NormalizeTeacherName(cls.Assignments[j].TeacherName) == candSubjTeacher {
						cls.Assignments[j].TeacherName = candHead
					}
				}
			}
		}
	}
	return classes
}

func suggestedEnrollmentYearForGrade(academicYearStart int, grade string) int {
	switch grade {
	case PhaseG1:
		return academicYearStart
	case PhaseG2:
		return academicYearStart - 1
	case PhaseG3:
		return academicYearStart - 2
	default:
		return academicYearStart
	}
}

func finalizeImportPreviewCounts(preview *ImportPreview) {
	preview.Blocking = 0
	preview.Warnings = 0
	for _, iss := range preview.Issues {
		if iss.Severity == "blocking" {
			preview.Blocking++
		} else {
			preview.Warnings++
		}
	}
}
