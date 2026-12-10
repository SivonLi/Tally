package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"tally/internal/excel"
	"tally/internal/importer"
	"tally/internal/store"
	"tally/locales"
)

const (
	wizardStepItem = iota
	wizardStepFile
	wizardStepSheet
	wizardStepMapping
	wizardStepValidate
	wizardStepResult
)

type importWizardState struct {
	Kind                     string
	Step                     int
	ExamID                   int64
	ExamCohortID             int64
	Workbook                 *importer.Workbook
	FilePath                 string
	FileName                 string
	Sheet                    string
	Mapping                  map[string]string
	Data                     store.ImportData
	Report                   store.ImportReport
	Issues                   []store.ImportIssue
	Preview                  store.ImportPreview
	ConfirmedWarnings        bool
	Error                    string
	Busy                     bool
	Reading                  bool
	Summary                  *store.ImportSummary
	ArchiveInspect           *importer.ArchiveInspectResult
	ArchiveSummary           *store.ArchivedImportSummary
	RosterSkipped            int
	SchoolRosterData         store.SchoolRosterData
	SchoolRosterParseIssues  []store.ImportIssue
	SchoolRosterPreview      *store.SchoolRosterPreview
	SchoolRosterSummary      *store.SchoolRosterSummary
	CreateMissingCohorts     bool
	TypoMergeDecisions       map[string]string
	WorkbookRemarks          store.WorkbookRemarks
	SelectedMergeSuggestions map[int]bool
	AppliedMergesCount       int
}

func (a *app) importWizardActive() bool {
	return a.importWizard != nil
}

func (a *app) openImportWizard(kind string) {
	if kind != "" && kind != importer.KindSchoolRoster && !a.stageEditable() {
		a.dataError = locales.StageReadOnly()
		a.bump()
		return
	}
	step := wizardStepItem
	if kind != "" {
		step = wizardStepFile
	}
	a.importWizard = &importWizardState{
		Kind:                     kind,
		Step:                     step,
		CreateMissingCohorts:     true,
		TypoMergeDecisions:       map[string]string{},
		SelectedMergeSuggestions: map[int]bool{},
	}
	a.bump()
}

func (a *app) openExamImportWizard(kind string, examID, cohortID int64) {
	if a.importWizard != nil {
		return
	}
	a.importWizard = &importWizardState{
		Kind: kind, Step: wizardStepFile, ExamID: examID, ExamCohortID: cohortID,
	}
	a.bump()
}

func (a *app) closeImportWizard() {
	a.importWizard = nil
	a.bump()
}

func (a *app) wizardExam() bool {
	return a.importWizard != nil && a.importWizard.ExamID != 0
}

func (a *app) wizardTierKeys() []string {
	if a.wizardExam() && len(a.examTierKeys) > 0 {
		return a.examTierKeys
	}
	return importer.DefaultTiers()
}

func (a *app) wizardFields() []importer.Field {
	if a.importWizard == nil {
		return nil
	}
	if a.importWizard.Workbook != nil && a.importWizard.Sheet != "" {
		if table, ok := a.importWizard.Workbook.Sheet(a.importWizard.Sheet); ok {
			return importer.FieldsForTable(a.importWizard.Kind, table, a.subjects, a.wizardTierKeys())
		}
	}
	return importer.FieldsFor(a.importWizard.Kind, a.subjects, a.wizardTierKeys())
}

func (a *app) wizardSelectKind(kind string) {
	a.importWizard.Kind = kind
	a.importWizard.Step = wizardStepFile
	a.importWizard.Workbook = nil
	a.importWizard.SchoolRosterData = store.SchoolRosterData{}
	a.importWizard.SchoolRosterParseIssues = nil
	a.importWizard.SchoolRosterPreview = nil
	a.importWizard.SchoolRosterSummary = nil
	a.importWizard.CreateMissingCohorts = true
	a.importWizard.TypoMergeDecisions = map[string]string{}
	a.importWizard.WorkbookRemarks = store.WorkbookRemarks{}
	a.importWizard.SelectedMergeSuggestions = map[int]bool{}
	a.importWizard.AppliedMergesCount = 0
	a.importWizard.Error = ""
	a.bump()
}

// wizardGrade 返回当前导入所属的阶段年级。考试导入没有阶段，返回空。
func (a *app) wizardGrade() string {
	if a.importWizard == nil || a.importWizard.ExamID != 0 {
		return ""
	}
	return a.displayStage().GradeLevel
}

func (a *app) wizardContinueKind(kind string) {
	wizard := a.importWizard
	if wizard == nil {
		return
	}
	defer a.bump()
	wizard.Kind = kind
	wizard.Step = wizardStepSheet
	wizard.Data = store.ImportData{}
	wizard.Preview = store.ImportPreview{}
	wizard.Issues = nil
	wizard.Summary = nil
	wizard.SchoolRosterData = store.SchoolRosterData{}
	wizard.SchoolRosterParseIssues = nil
	wizard.SchoolRosterPreview = nil
	wizard.SchoolRosterSummary = nil
	wizard.CreateMissingCohorts = true
	wizard.TypoMergeDecisions = map[string]string{}
	wizard.WorkbookRemarks = store.WorkbookRemarks{}
	wizard.SelectedMergeSuggestions = map[int]bool{}
	wizard.AppliedMergesCount = 0
	wizard.ConfirmedWarnings = false
	wizard.Error = ""
	if wizard.Workbook == nil {
		wizard.Step = wizardStepFile
		return
	}
	wizard.Sheet = importer.BestSheet(kind, wizard.Workbook)
	if wizard.Sheet == "" {
		wizard.Mapping = nil
		return
	}
	table, ok := wizard.Workbook.Sheet(wizard.Sheet)
	if !ok {
		wizard.Mapping = nil
		return
	}
	wizard.Mapping = importer.AutoMappingFor(kind, table, a.subjects, a.wizardTierKeys())
}

var errArchiveMissingStage = errors.New("archive missing stage")

func inspectAndValidateArchive(ctx context.Context, st *store.Store, opts importer.Options, subjects []store.Subject, examID, examCohortID int64, path string) (*importer.ArchiveInspectResult, store.ImportPreview, error) {
	inspectRes, err := importer.InspectArchiveWorkbook(path, opts, subjects)
	if err != nil {
		return nil, store.ImportPreview{}, err
	}
	if st == nil || examID == 0 || examCohortID == 0 {
		return inspectRes, store.ImportPreview{}, errArchiveMissingStage
	}
	preview, valErr := st.ValidateArchivedResultImportForExamCohort(ctx, examID, examCohortID, store.ArchivedResultImportRequest{
		Data:   inspectRes.Data,
		Report: inspectRes.Report,
		Issues: inspectRes.Issues,
	})
	if valErr != nil {
		return inspectRes, store.ImportPreview{}, valErr
	}
	return inspectRes, preview, nil
}

func (a *app) wizardChooseFile() {
	wizard := a.importWizard
	if wizard == nil || wizard.Reading {
		return
	}
	win := a.win
	st := a.store
	kind := wizard.Kind
	examID := wizard.ExamID
	examCohortID := wizard.ExamCohortID
	subjects := append([]store.Subject(nil), a.subjects...)
	opts := importer.Options{
		ConversionDir: filepath.Join(a.dataDir, "converted"),
		SofficePath:   a.sofficePath,
	}
	dialogTitle := locales.ImportWizardChooseFile()
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Title:   dialogTitle,
			Filters: []mygo.FileFilter{{Name: "Excel / CSV", Extensions: []string{"xlsx", "xls", "csv"}}},
		})
		if err != nil || len(paths) == 0 || win == nil {
			return
		}
		path := paths[0]
		win.Update(func() {
			if a.importWizard != wizard {
				return
			}
			wizard.Reading = true
			wizard.Error = ""
			wizard.FilePath = path
			wizard.FileName = filepath.Base(path)
			a.bump()
		})
		if kind == importer.KindArchivedResults {
			inspectRes, preview, inspectErr := inspectAndValidateArchive(context.Background(), st, opts, subjects, examID, examCohortID, path)
			win.Update(func() {
				if a.importWizard != wizard {
					return
				}
				wizard.Reading = false
				a.applyWizardArchiveInspectResult(wizard, path, inspectRes, preview, inspectErr)
				a.bump()
			})
			return
		}
		workbook, inspectErr := importer.InspectWorkbook(path, opts)
		win.Update(func() {
			if a.importWizard != wizard {
				return
			}
			wizard.Reading = false
			a.applyWizardWorkbook(wizard, path, workbook, inspectErr)
			a.bump()
		})
	}()
}

func (a *app) loadWizardFile(wizard *importWizardState, path string) {
	if wizard == nil || wizard.Reading {
		return
	}
	win := a.win
	st := a.store
	kind := wizard.Kind
	examID := wizard.ExamID
	examCohortID := wizard.ExamCohortID
	subjects := append([]store.Subject(nil), a.subjects...)
	opts := importer.Options{
		ConversionDir: filepath.Join(a.dataDir, "converted"),
		SofficePath:   a.sofficePath,
	}
	if win == nil {
		wizard.Error = ""
		if kind == importer.KindArchivedResults {
			inspectRes, preview, err := inspectAndValidateArchive(context.Background(), st, opts, subjects, examID, examCohortID, path)
			a.applyWizardArchiveInspectResult(wizard, path, inspectRes, preview, err)
			a.bump()
			return
		}
		workbook, err := importer.InspectWorkbook(path, opts)
		a.applyWizardWorkbook(wizard, path, workbook, err)
		a.bump()
		return
	}
	wizard.Reading = true
	wizard.Error = ""
	wizard.FilePath = path
	wizard.FileName = filepath.Base(path)
	a.bump()
	go func() {
		if kind == importer.KindArchivedResults {
			inspectRes, preview, inspectErr := inspectAndValidateArchive(context.Background(), st, opts, subjects, examID, examCohortID, path)
			win.Update(func() {
				if a.importWizard != wizard {
					return
				}
				wizard.Reading = false
				a.applyWizardArchiveInspectResult(wizard, path, inspectRes, preview, inspectErr)
				a.bump()
			})
			return
		}
		workbook, inspectErr := importer.InspectWorkbook(path, opts)
		win.Update(func() {
			if a.importWizard != wizard {
				return
			}
			wizard.Reading = false
			a.applyWizardWorkbook(wizard, path, workbook, inspectErr)
			a.bump()
		})
	}()
}

func (a *app) applyWizardArchiveInspectResult(wizard *importWizardState, path string, inspectRes *importer.ArchiveInspectResult, preview store.ImportPreview, err error) {
	if wizard == nil {
		return
	}
	defer a.bump()
	if err != nil && !errors.Is(err, errArchiveMissingStage) {
		wizard.Error = localizeErrorMessage(err.Error())
		return
	}
	wizard.Workbook = nil
	wizard.Sheet = ""
	wizard.Mapping = nil
	wizard.Data = store.ImportData{}
	wizard.Summary = nil
	wizard.ArchiveSummary = nil
	wizard.ConfirmedWarnings = false
	wizard.FilePath = path
	wizard.FileName = filepath.Base(path)
	wizard.ArchiveInspect = inspectRes
	if inspectRes != nil {
		wizard.Report = inspectRes.Report
		wizard.Issues = inspectRes.Issues
	}
	if errors.Is(err, errArchiveMissingStage) {
		wizard.Error = locales.ImportNoStage()
		return
	}
	wizard.Error = ""
	wizard.Preview = preview
	wizard.Issues = preview.Issues
	wizard.Step = wizardStepValidate
}

func (a *app) applyWizardWorkbook(wizard *importWizardState, path string, workbook *importer.Workbook, err error) {
	if wizard == nil {
		return
	}
	defer a.bump()
	if err != nil {
		wizard.Error = err.Error()
		return
	}
	wizard.Workbook = workbook
	wizard.FilePath = path
	wizard.FileName = filepath.Base(path)
	wizard.Sheet = importer.BestSheet(wizard.Kind, workbook)
	wizard.Mapping = nil
	wizard.Data = store.ImportData{}
	wizard.Preview = store.ImportPreview{}
	wizard.Issues = nil
	wizard.Summary = nil
	wizard.SchoolRosterData = store.SchoolRosterData{}
	wizard.SchoolRosterParseIssues = nil
	wizard.SchoolRosterPreview = nil
	wizard.SchoolRosterSummary = nil
	wizard.TypoMergeDecisions = map[string]string{}
	wizard.WorkbookRemarks = store.WorkbookRemarks{}
	wizard.SelectedMergeSuggestions = map[int]bool{}
	wizard.AppliedMergesCount = 0
	wizard.ConfirmedWarnings = false
	if wizard.Sheet != "" {
		if table, ok := workbook.Sheet(wizard.Sheet); ok {
			wizard.Mapping = importer.AutoMappingFor(wizard.Kind, table, a.subjects, a.wizardTierKeys())
		}
	}
	wizard.Step = wizardStepSheet
}

func (a *app) wizardChooseSheet(sheet string) {
	wizard := a.importWizard
	if wizard == nil || wizard.Workbook == nil {
		return
	}
	defer a.bump()
	wizard.Sheet = sheet
	table, ok := wizard.Workbook.Sheet(sheet)
	if !ok {
		wizard.Error = locales.ImportWizardSheetMissing()
		return
	}
	wizard.Mapping = importer.AutoMappingFor(wizard.Kind, table, a.subjects, a.wizardTierKeys())
	wizard.Error = ""
}

func (a *app) wizardParse() bool {
	wizard := a.importWizard
	if wizard == nil || wizard.Workbook == nil {
		return false
	}
	table, ok := wizard.Workbook.Sheet(wizard.Sheet)
	if !ok {
		wizard.Error = locales.ImportWizardSheetMissing()
		return false
	}
	data, issues, err := importer.ParseSheetForGrade(wizard.Workbook, wizard.Sheet, wizard.Kind,
		wizard.Mapping, a.subjects, a.wizardTierKeys(), a.wizardGrade())
	if err != nil {
		wizard.Error = err.Error()
		return false
	}
	wizard.Data = data
	wizard.Issues = issues
	wizard.Report = store.ImportReport{
		FileHash: wizard.Workbook.FileHash,
		Path:     wizard.FilePath,
		Format:   wizard.Workbook.Format,
		RowCount: len(table.Rows),
		Sheets: []store.ImportSheet{{
			Name: wizard.Sheet, Role: wizard.Kind,
			HeaderRow: table.HeaderRow, Rows: len(table.Rows),
		}},
	}
	if wizard.Workbook.ConvertedPath != "" {
		wizard.Report.ConvertedPath = wizard.Workbook.ConvertedPath
		wizard.Report.Conversion = wizard.Workbook.Conversion
	}
	wizard.Error = ""
	return true
}

func (a *app) wizardValidate() {
	wizard := a.importWizard
	if wizard == nil || wizard.Busy || wizard.Workbook == nil {
		return
	}
	if wizard.Kind == importer.KindSchoolRoster {
		a.wizardValidateSchoolRoster(wizard)
		return
	}
	win := a.win
	st := a.store
	wb := wizard.Workbook
	sheet := wizard.Sheet
	kind := wizard.Kind
	examID := wizard.ExamID
	examCohortID := wizard.ExamCohortID
	filePath := wizard.FilePath
	subjects := append([]store.Subject(nil), a.subjects...)
	tiers := append([]string(nil), a.wizardTierKeys()...)
	grade := a.wizardGrade()
	mapping := make(map[string]string, len(wizard.Mapping))
	for k, v := range wizard.Mapping {
		mapping[k] = v
	}
	cohort := a.selectedCohort()
	stage := a.selectedStage()
	sheetMissingMsg := locales.ImportWizardSheetMissing()
	noStageMsg := locales.ImportNoStage()

	work := func() (store.ImportData, store.ImportReport, []store.ImportIssue, store.ImportPreview, store.WorkbookRemarks, error) {
		table, ok := wb.Sheet(sheet)
		if !ok {
			return store.ImportData{}, store.ImportReport{}, nil, store.ImportPreview{}, store.WorkbookRemarks{}, errors.New(sheetMissingMsg)
		}
		data, issues, err := importer.ParseSheetForGrade(wb, sheet, kind, mapping, subjects, tiers, grade)
		if err != nil {
			return store.ImportData{}, store.ImportReport{}, nil, store.ImportPreview{}, store.WorkbookRemarks{}, err
		}
		var remarks store.WorkbookRemarks
		if kind == importer.KindStudents {
			remarks = importer.ParseWorkbookRemarks(wb, subjects)
		}
		report := store.ImportReport{
			FileHash: wb.FileHash,
			Path:     filePath,
			Format:   wb.Format,
			RowCount: len(table.Rows),
			Sheets: []store.ImportSheet{{
				Name: sheet, Role: kind,
				HeaderRow: table.HeaderRow, Rows: len(table.Rows),
			}},
		}
		if wb.ConvertedPath != "" {
			report.ConvertedPath = wb.ConvertedPath
			report.Conversion = wb.Conversion
		}
		var preview store.ImportPreview
		if examID != 0 {
			preview, err = st.ValidateExamImport(context.Background(), store.ExamImportRequest{
				ExamID: examID, CohortID: examCohortID, Kind: examImportKind(kind),
				Data: data, Report: report, Mapping: mapping, Issues: issues,
			})
		} else {
			if cohort == nil || stage == nil {
				return data, report, issues, store.ImportPreview{}, remarks, errors.New(noStageMsg)
			}
			preview, err = st.ValidateStageImport(context.Background(), cohort.ID, stage.ID,
				store.StageImportRequest{
					Kind: kind, Data: data, Report: report,
					Mapping: mapping, Issues: issues,
				})
		}
		return data, report, issues, preview, remarks, err
	}
	finish := func(data store.ImportData, report store.ImportReport, issues []store.ImportIssue, preview store.ImportPreview, remarks store.WorkbookRemarks, err error) {
		defer a.bump()
		wizard.Busy = false
		if err != nil {
			wizard.Error = err.Error()
			return
		}
		wizard.Data = data
		wizard.Report = report
		wizard.Preview = preview
		wizard.Issues = preview.Issues
		if wizard.Issues == nil {
			wizard.Issues = issues
		}
		wizard.WorkbookRemarks = remarks
		wizard.SelectedMergeSuggestions = make(map[int]bool, len(remarks.MergeSuggestions))
		for i := range remarks.MergeSuggestions {
			wizard.SelectedMergeSuggestions[i] = true
		}
		wizard.AppliedMergesCount = 0
		wizard.ConfirmedWarnings = false
		wizard.Error = ""
		wizard.Step = wizardStepValidate
	}
	if win == nil {
		data, report, issues, preview, remarks, err := work()
		finish(data, report, issues, preview, remarks, err)
		return
	}
	wizard.Busy = true
	wizard.Error = ""
	a.bump()
	go func() {
		data, report, issues, preview, remarks, err := work()
		win.Update(func() {
			if a.importWizard != wizard {
				return
			}
			finish(data, report, issues, preview, remarks, err)
			a.bump()
		})
	}()
}

func (a *app) wizardValidateSchoolRoster(wizard *importWizardState) {
	if wizard == nil || wizard.Busy || wizard.Workbook == nil {
		return
	}
	win := a.win
	st := a.store
	wb := wizard.Workbook
	sheet := wizard.Sheet
	filePath := wizard.FilePath
	subjects := append([]store.Subject(nil), a.subjects...)
	defaultGrade := ""
	if a.selectedStage() != nil {
		defaultGrade = a.wizardGrade()
	}
	mapping := cloneStringMap(wizard.Mapping)
	createMissing := wizard.CreateMissingCohorts
	decisions := cloneStringMap(wizard.TypoMergeDecisions)
	academicYearStart := a.academicYearStart
	sheetMissingMsg := locales.ImportWizardSheetMissing()

	work := func() (store.SchoolRosterData, store.ImportReport, []store.ImportIssue, store.SchoolRosterPreview, error) {
		table, ok := wb.Sheet(sheet)
		if !ok {
			return store.SchoolRosterData{}, store.ImportReport{}, nil, store.SchoolRosterPreview{}, errors.New(sheetMissingMsg)
		}
		rosterData, parseIssues, err := importer.ParseSchoolRosterSheet(wb, sheet, mapping, subjects, defaultGrade)
		if err != nil {
			return store.SchoolRosterData{}, store.ImportReport{}, nil, store.SchoolRosterPreview{}, err
		}
		report := store.ImportReport{
			FileHash: wb.FileHash,
			Path:     filePath,
			Format:   wb.Format,
			RowCount: len(table.Rows),
			Sheets: []store.ImportSheet{{
				Name: sheet, Role: importer.KindSchoolRoster,
				HeaderRow: table.HeaderRow, Rows: len(table.Rows),
			}},
		}
		if wb.ConvertedPath != "" {
			report.ConvertedPath = wb.ConvertedPath
			report.Conversion = wb.Conversion
		}
		rp, valErr := st.ValidateSchoolRosterImport(context.Background(), academicYearStart, store.SchoolRosterImportRequest{
			Data:                 rosterData,
			Report:               report,
			Mapping:              mapping,
			Issues:               parseIssues,
			CreateMissingCohorts: createMissing,
			TypoMergeDecisions:   decisions,
		})
		return rosterData, report, parseIssues, rp, valErr
	}
	finish := func(rosterData store.SchoolRosterData, report store.ImportReport, parseIssues []store.ImportIssue, rp store.SchoolRosterPreview, err error) {
		defer a.bump()
		wizard.Busy = false
		if err != nil {
			wizard.Error = err.Error()
			return
		}
		wizard.SchoolRosterData = rosterData
		wizard.SchoolRosterParseIssues = append([]store.ImportIssue(nil), parseIssues...)
		rpCopy := rp
		wizard.SchoolRosterPreview = &rpCopy
		wizard.Report = report
		wizard.Preview = rp.Preview
		wizard.Issues = rp.Preview.Issues
		if wizard.Issues == nil {
			wizard.Issues = parseIssues
		}
		wizard.ConfirmedWarnings = false
		wizard.Error = ""
		wizard.Step = wizardStepValidate
	}
	if win == nil {
		rosterData, report, parseIssues, rp, err := work()
		finish(rosterData, report, parseIssues, rp, err)
		return
	}
	wizard.Busy = true
	wizard.Error = ""
	a.bump()
	go func() {
		rosterData, report, parseIssues, rp, err := work()
		win.Update(func() {
			if a.importWizard != wizard {
				return
			}
			finish(rosterData, report, parseIssues, rp, err)
			a.bump()
		})
	}()
}

func (a *app) wizardRevalidateSchoolRoster(wizard *importWizardState) {
	if wizard == nil || wizard.Busy || a.store == nil {
		return
	}
	win := a.win
	st := a.store
	req := store.SchoolRosterImportRequest{
		Data:                 wizard.SchoolRosterData,
		Report:               wizard.Report,
		Mapping:              cloneStringMap(wizard.Mapping),
		Issues:               append([]store.ImportIssue(nil), wizard.SchoolRosterParseIssues...),
		CreateMissingCohorts: wizard.CreateMissingCohorts,
		TypoMergeDecisions:   cloneStringMap(wizard.TypoMergeDecisions),
	}
	academicYearStart := a.academicYearStart

	work := func() (store.SchoolRosterPreview, error) {
		return st.ValidateSchoolRosterImport(context.Background(), academicYearStart, req)
	}
	finish := func(rp store.SchoolRosterPreview, err error) {
		defer a.bump()
		wizard.Busy = false
		if err != nil {
			wizard.Error = err.Error()
			return
		}
		rpCopy := rp
		wizard.SchoolRosterPreview = &rpCopy
		wizard.Preview = rp.Preview
		wizard.Issues = rp.Preview.Issues
		if wizard.Preview.Warnings == 0 {
			wizard.ConfirmedWarnings = false
		}
		wizard.Error = ""
	}
	if win == nil {
		rp, err := work()
		finish(rp, err)
		return
	}
	wizard.Busy = true
	wizard.Error = ""
	a.bump()
	go func() {
		rp, err := work()
		win.Update(func() {
			if a.importWizard != wizard {
				return
			}
			finish(rp, err)
			a.bump()
		})
	}()
}

// wizardZeroScoreCount 统计成绩数据里按未参加处理的单科 0 分数。
func wizardZeroScoreCount(wizard *importWizardState) int {
	count := 0
	for _, student := range wizard.Data.Students {
		for _, flag := range student.Flags {
			if flag == "zero" {
				count++
			}
		}
	}
	return count
}

// wizardUnknownRosterCount 统计报名名单之外的成绩行数。
func (a *app) wizardUnknownRosterCount(wizard *importWizardState) int {
	count := 0
	for _, issue := range wizard.Issues {
		if issue.Code == "unknown_roster" {
			count++
		}
	}
	return count
}

// wizardUnknownRosterEntries 从成绩数据里取出报名名单之外的考生。
func (a *app) wizardUnknownRosterEntries(wizard *importWizardState) []store.ImportStudent {
	unknown := map[string]bool{}
	for _, issue := range wizard.Issues {
		if issue.Code == "unknown_roster" && len(issue.Args) > 0 {
			unknown[issue.Args[0]] = true
		}
	}
	if len(unknown) == 0 {
		return nil
	}
	entries := []store.ImportStudent{}
	for _, student := range wizard.Data.Students {
		if unknown[student.StudentNo] {
			entries = append(entries, student)
		}
	}
	return entries
}

// wizardSkipUnknownRoster 把报名名单之外的行从本次导入中移除并重新校验。
func (a *app) wizardSkipUnknownRoster(wizard *importWizardState) {
	entries := a.wizardUnknownRosterEntries(wizard)
	if len(entries) == 0 {
		return
	}
	unknown := map[string]bool{}
	for _, entry := range entries {
		unknown[entry.StudentNo] = true
	}
	kept := wizard.Data.Students[:0]
	for _, student := range wizard.Data.Students {
		if !unknown[student.StudentNo] {
			kept = append(kept, student)
		}
	}
	wizard.Data.Students = kept
	wizard.RosterSkipped = len(entries)
	a.wizardValidate()
}

// wizardAddUnknownRoster 把报名名单之外的考生补建并加入本场考试报名名单，然后重新校验。
func (a *app) wizardAddUnknownRoster(wizard *importWizardState) {
	if wizard == nil || wizard.Busy {
		return
	}
	entries := a.wizardUnknownRosterEntries(wizard)
	if len(entries) == 0 {
		return
	}
	win := a.win
	st := a.store
	examID := wizard.ExamID
	examCohortID := wizard.ExamCohortID
	kind := wizard.Kind
	data := wizard.Data
	report := wizard.Report
	mapping := make(map[string]string, len(wizard.Mapping))
	for k, v := range wizard.Mapping {
		mapping[k] = v
	}
	issues := append([]store.ImportIssue(nil), wizard.Issues...)

	work := func() (store.ImportPreview, error) {
		ctx := context.Background()
		exam, err := st.GetExamCohort(ctx, examID, examCohortID)
		if err != nil {
			return store.ImportPreview{}, err
		}
		if _, _, err := st.AddExamRosterStudents(ctx, exam, entries); err != nil {
			return store.ImportPreview{}, err
		}
		return st.ValidateExamImport(ctx, store.ExamImportRequest{
			ExamID: examID, CohortID: examCohortID, Kind: examImportKind(kind),
			Data: data, Report: report, Mapping: mapping, Issues: issues,
		})
	}
	finish := func(preview store.ImportPreview, err error) {
		defer a.bump()
		wizard.Busy = false
		if err != nil {
			wizard.Error = err.Error()
			return
		}
		a.reloadExamData(context.Background())
		wizard.Preview = preview
		wizard.Issues = preview.Issues
		wizard.ConfirmedWarnings = false
		wizard.Error = ""
		wizard.Step = wizardStepValidate
	}
	if win == nil {
		preview, err := work()
		finish(preview, err)
		return
	}
	wizard.Busy = true
	wizard.Error = ""
	a.bump()
	go func() {
		preview, err := work()
		win.Update(func() {
			if a.importWizard != wizard {
				return
			}
			finish(preview, err)
			a.bump()
		})
	}()
}

// wizardExportIssues 把当前问题清单保存为 Excel。
func (a *app) wizardExportIssues(wizard *importWizardState) {
	if len(wizard.Issues) == 0 {
		return
	}
	win := a.win
	title := locales.ImportWizardExportIssues()
	go func() {
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Title:       title,
			DefaultPath: "tally-import-issues.xlsx",
			Filters:     []mygo.FileFilter{{Name: "Excel", Extensions: []string{"xlsx"}}},
		})
		if err != nil || path == "" {
			return
		}
		if win == nil {
			a.writeWizardIssues(wizard, path)
			return
		}
		win.Update(func() {
			if a.importWizard != wizard {
				return
			}
			a.writeWizardIssues(wizard, path)
			a.bump()
		})
	}()
}

func (a *app) writeWizardIssues(wizard *importWizardState, path string) {
	header := []string{
		locales.ImportIssueColItem(), locales.ImportIssueColFile(), locales.ImportIssueColSheet(),
		locales.ImportIssueColRow(), locales.ImportIssueColColumn(), locales.ImportIssueColSeverity(),
		locales.ImportIssueColIssue(),
	}
	rows := make([][]string, 0, len(wizard.Issues))
	for _, issue := range wizard.Issues {
		severity := locales.SeverityWarning()
		if issue.Severity == "blocking" {
			severity = locales.SeverityBlocking()
		}
		row := ""
		if issue.Row > 0 {
			row = strconv.Itoa(issue.Row)
		}
		rows = append(rows, []string{
			importKindName(wizard.Kind), wizard.FileName, wizard.Sheet, row,
			a.importColumnName(issue.Column), severity, a.importIssueText(issue),
		})
	}
	if err := importer.WriteIssueList(path, header, rows); err != nil {
		wizard.Error = err.Error()
		a.bump()
		return
	}
	a.notifyMain(fmt.Sprintf(locales.ImportWizardIssuesExported(), filepath.Base(path)))
}
func (a *app) wizardApply() {
	wizard := a.importWizard
	if wizard == nil || wizard.Preview.Blocking > 0 ||
		(wizard.Preview.Warnings > 0 && !wizard.ConfirmedWarnings) || wizard.Busy {
		return
	}
	wizard.Busy = true
	if wizard.Kind == importer.KindArchivedResults {
		a.wizardApplyArchive(wizard)
		return
	}
	if wizard.Kind == importer.KindSchoolRoster {
		a.wizardApplySchoolRoster(wizard)
		return
	}
	win := a.win
	st := a.store
	filePath := wizard.FilePath
	report := wizard.Report
	examID := wizard.ExamID
	examCohortID := wizard.ExamCohortID
	kind := wizard.Kind
	data := wizard.Data
	mapping := wizard.Mapping
	issues := wizard.Issues
	cohort := a.selectedCohort()
	stage := a.selectedStage()
	noStageMsg := locales.ImportNoStage()
	var selectedMerges []store.BaselineMergeSuggestion
	if kind == importer.KindStudents && examID == 0 {
		for idx, ms := range wizard.WorkbookRemarks.MergeSuggestions {
			if wizard.SelectedMergeSuggestions[idx] {
				selectedMerges = append(selectedMerges, ms)
			}
		}
	}

	work := func() (store.ImportSummary, string, int, error) {
		stored, err := st.StoreImportFile(filePath, report.FileHash)
		if err != nil {
			return store.ImportSummary{}, "", 0, err
		}
		reqReport := report
		reqReport.StoredPath = stored
		if examID != 0 {
			sum, applyErr := st.ApplyExamImport(context.Background(), store.ExamImportRequest{
				ExamID: examID, CohortID: examCohortID, Kind: examImportKind(kind),
				Data: data, Report: reqReport, Mapping: mapping, Issues: issues,
			})
			return sum, stored, 0, applyErr
		}
		if cohort == nil || stage == nil {
			return store.ImportSummary{}, stored, 0, errors.New(noStageMsg)
		}
		ctx := context.Background()
		sum, applyErr := st.ApplyStageImport(ctx, cohort.ID, stage.ID,
			store.StageImportRequest{
				Kind: kind, Data: data, Report: reqReport,
				Mapping: mapping, Issues: issues,
			})
		if applyErr != nil {
			return sum, stored, 0, applyErr
		}
		appliedMerges := 0
		if kind == importer.KindStudents && len(selectedMerges) > 0 {
			if classes, cErr := st.ListClasses(ctx, cohort.ID, stage.ID); cErr == nil {
				classByKey := make(map[string]int64, len(classes))
				for _, cls := range classes {
					classByKey[store.ClassNameMatchKey(cls.Name)] = cls.ID
				}
				for _, ms := range selectedMerges {
					leadID := classByKey[store.ClassNameMatchKey(ms.LeadClassName)]
					memberID := classByKey[store.ClassNameMatchKey(ms.MemberClassName)]
					if leadID > 0 && memberID > 0 && leadID != memberID {
						if _, mErr := st.UpsertCohortWalkingMerge(ctx, cohort.ID, stage.GradeLevel,
							ms.Subject, leadID, memberID, ms.RawText); mErr == nil {
							appliedMerges++
						}
					}
				}
			}
		}
		return sum, stored, appliedMerges, nil
	}
	finish := func(summary store.ImportSummary, stored string, appliedMerges int, err error) {
		defer a.bump()
		wizard.Busy = false
		if stored != "" {
			wizard.Report.StoredPath = stored
		}
		if errors.Is(err, store.ErrDuplicateImport) {
			wizard.Error = locales.ImportWizardAlreadyImported()
			return
		}
		if err != nil {
			wizard.Error = err.Error()
			return
		}
		wizard.Summary = &summary
		wizard.AppliedMergesCount = appliedMerges
		wizard.Error = ""
		wizard.Step = wizardStepResult
		ctx := context.Background()
		a.reloadCohorts(ctx)
		if examID != 0 {
			a.reloadExamData(ctx)
		} else {
			a.reloadDataPages(ctx)
		}
		a.reloadExams(ctx)
		a.reloadAssessments(ctx)
		a.reloadWorkspaceSummary(ctx)
	}
	if win == nil {
		summary, stored, appliedMerges, err := work()
		finish(summary, stored, appliedMerges, err)
		return
	}
	a.bump()
	go func() {
		summary, stored, appliedMerges, err := work()
		win.Update(func() {
			if a.importWizard != wizard {
				return
			}
			finish(summary, stored, appliedMerges, err)
			a.bump()
		})
	}()
}

func (a *app) wizardApplySchoolRoster(wizard *importWizardState) {
	win := a.win
	st := a.store
	filePath := wizard.FilePath
	report := wizard.Report
	rosterData := wizard.SchoolRosterData
	mapping := cloneStringMap(wizard.Mapping)
	issues := append([]store.ImportIssue(nil), wizard.SchoolRosterParseIssues...)
	createMissing := wizard.CreateMissingCohorts
	decisions := cloneStringMap(wizard.TypoMergeDecisions)
	academicYearStart := a.academicYearStart

	work := func() (store.SchoolRosterSummary, string, error) {
		stored, err := st.StoreImportFile(filePath, report.FileHash)
		if err != nil {
			return store.SchoolRosterSummary{}, "", err
		}
		reqReport := report
		reqReport.StoredPath = stored
		sum, applyErr := st.ApplySchoolRosterImport(context.Background(), academicYearStart, store.SchoolRosterImportRequest{
			Data:                 rosterData,
			Report:               reqReport,
			Mapping:              mapping,
			Issues:               issues,
			CreateMissingCohorts: createMissing,
			TypoMergeDecisions:   decisions,
		})
		return sum, stored, applyErr
	}
	finish := func(summary store.SchoolRosterSummary, stored string, err error) {
		defer a.bump()
		wizard.Busy = false
		if stored != "" {
			wizard.Report.StoredPath = stored
		}
		if errors.Is(err, store.ErrDuplicateImport) {
			wizard.Error = locales.ImportWizardAlreadyImported()
			return
		}
		if err != nil {
			wizard.Error = err.Error()
			return
		}
		sumCopy := summary
		wizard.SchoolRosterSummary = &sumCopy
		wizard.Error = ""
		wizard.Step = wizardStepResult
		ctx := context.Background()
		a.reloadCohorts(ctx)
		if a.selectedCohort() == nil && len(a.cohorts) > 0 {
			target := a.cohorts[0]
			for _, co := range a.cohorts {
				if co.CurrentPhase != store.PhaseGraduated {
					target = co
					break
				}
			}
			a.selectedCohortID = strconv.FormatInt(target.ID, 10)
			a.selectedStageID = 0
			a.reloadSelectedCohort(ctx)
		}
		a.reloadDataPages(ctx)
		a.reloadSchoolOverview(ctx)
		a.reloadTeacherDirectory(ctx)
		a.reloadExams(ctx)
		a.reloadAssessments(ctx)
		a.reloadWorkspaceSummary(ctx)
	}
	if win == nil {
		summary, stored, err := work()
		finish(summary, stored, err)
		return
	}
	a.bump()
	go func() {
		summary, stored, err := work()
		win.Update(func() {
			if a.importWizard != wizard {
				return
			}
			finish(summary, stored, err)
			a.bump()
		})
	}()
}

func (a *app) wizardApplyArchive(wizard *importWizardState) {
	win := a.win
	st := a.store
	inspect := wizard.ArchiveInspect
	filePath := wizard.FilePath
	examID := wizard.ExamID
	examCohortID := wizard.ExamCohortID
	noStageMsg := locales.ImportNoStage()

	work := func() (store.ArchivedImportSummary, error) {
		if inspect == nil || st == nil {
			return store.ArchivedImportSummary{}, errors.New(noStageMsg)
		}
		report := inspect.Report
		stored, err := st.StoreImportFile(filePath, report.FileHash)
		if err != nil {
			return store.ArchivedImportSummary{}, err
		}
		report.StoredPath = stored
		ctx := context.Background()
		ec, err := st.GetExamCohort(ctx, examID, examCohortID)
		if err != nil {
			return store.ArchivedImportSummary{}, err
		}
		assess, err := st.AssessmentForExamCohort(ctx, ec.ID)
		if err != nil {
			return store.ArchivedImportSummary{}, err
		}
		return st.ApplyArchivedResultImport(ctx, store.ArchivedResultImportRequest{
			AssessmentID: assess.ID,
			Data:         inspect.Data,
			Report:       report,
			Issues:       inspect.Issues,
		})
	}
	finish := func(summary store.ArchivedImportSummary, err error) {
		defer a.bump()
		wizard.Busy = false
		if errors.Is(err, store.ErrDuplicateImport) {
			wizard.Error = locales.ImportWizardAlreadyImported()
			return
		}
		if err != nil {
			wizard.Error = localizeErrorMessage(err.Error())
			return
		}
		wizard.ArchiveSummary = &summary
		wizard.Error = ""
		wizard.Step = wizardStepResult
		ctx := context.Background()
		a.reloadCohorts(ctx)
		if examID != 0 {
			a.reloadExamData(ctx)
		}
		a.reloadExams(ctx)
		a.reloadAssessments(ctx)
		a.reloadWorkspaceSummary(ctx)
	}
	if win == nil {
		summary, err := work()
		finish(summary, err)
		return
	}
	a.bump()
	go func() {
		summary, err := work()
		win.Update(func() {
			if a.importWizard != wizard {
				return
			}
			finish(summary, err)
			a.bump()
		})
	}()
}

func (a *app) wizardDownloadTemplate() {
	wizard := a.importWizard
	if wizard == nil {
		return
	}
	win := a.win
	title := locales.ImportWizardDownloadTemplate()
	defaultPath := "tally-" + wizard.Kind + ".xlsx"
	go func() {
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Title:       title,
			DefaultPath: defaultPath,
			Filters:     []mygo.FileFilter{{Name: "Excel", Extensions: []string{"xlsx"}}},
		})
		if err != nil || path == "" {
			return
		}
		if win == nil {
			a.writeWizardTemplate(wizard, path)
			return
		}
		win.Update(func() {
			if a.importWizard != wizard {
				return
			}
			a.writeWizardTemplate(wizard, path)
			a.bump()
		})
	}()
}

func (a *app) writeWizardTemplate(wizard *importWizardState, path string) {
	if wizard == nil {
		return
	}
	if err := importer.WriteTemplate(wizard.Kind, a.subjects, path); err != nil {
		wizard.Error = err.Error()
		a.bump()
		return
	}
	wizard.Error = ""
	a.notifyMain(fmt.Sprintf(locales.ImportWizardTemplateSaved(), filepath.Base(path)))
}

func (a *app) importWizardPage(p uiPalette) {
	wizard := a.importWizard
	if wizard == nil {
		return
	}
	t := p.theme
	ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill), style.Gap(t.Space(4))).Children(func() {
		ui.Row().Style(style.Align(style.Center), style.Gap(t.Space(3))).Children(func() {
			backButton(p).OnClick(func() {
				if a.importReturn != nil {
					a.returnFromImport()
					return
				}
				a.closeImportWizard()
			})
			ui.Column().Style(style.Grow(1), style.Gap(0)).Children(func() {
				ui.Text(locales.ImportWizardTitle()).Style(style.FontSize(titleSize(t)), style.FontWeight(500)).
					Level(1).Role(ui.RoleHeading)
				if wizard.Kind != "" {
					ui.Text(importKindName(wizard.Kind)).Style(style.FontSize(bodySize(t)), style.TextColor(p.muted))
				}
			})
		})
		a.wizardSteps(p, wizard.Step)
		if wizard.Error != "" {
			notice(p, noticeDanger, wizard.Error)
		}
		delayedBusy(wizard.Reading, func() {
			ui.Row().Style(style.Align(style.Center), style.Gap(t.Space(2))).Children(func() {
				ui.Spinner().Label(locales.ImportWizardReadingFile())
				ui.Text(locales.ImportWizardReadingFile()).Style(style.FontSize(bodySize(t)), style.TextColor(p.muted))
			})
		})
		delayedBusy(wizard.Busy, func() {
			ui.Row().Style(style.Align(style.Center), style.Gap(t.Space(2))).Children(func() {
				ui.Spinner().Label(locales.ImportBusy())
				ui.Text(locales.ImportBusy()).Style(style.FontSize(bodySize(t)), style.TextColor(p.muted))
			})
		})
		switch wizard.Step {
		case wizardStepItem:
			a.wizardItemStep(p)
		case wizardStepFile:
			a.wizardFileStep(p, wizard)
		case wizardStepSheet:
			a.wizardSheetStep(p, wizard)
		case wizardStepMapping:
			a.wizardMappingStep(p, wizard)
		case wizardStepValidate:
			a.wizardValidateStep(p, wizard)
		default:
			a.wizardResultStep(p, wizard)
		}
	})
}

func (a *app) wizardSteps(p uiPalette, step int) {
	if a.importWizard != nil && a.importWizard.Kind == importer.KindArchivedResults {
		labels := []string{
			locales.ImportStepItem(), locales.ImportStepFile(),
			locales.ImportStepValidate(), locales.ImportStepResult(),
		}
		mapped := step
		switch step {
		case wizardStepValidate:
			mapped = 2
		case wizardStepResult:
			mapped = 3
		}
		stepsBar(p, labels, mapped)
		return
	}
	labels := []string{
		locales.ImportStepItem(), locales.ImportStepFile(), locales.ImportStepSheet(),
		locales.ImportStepMapping(), locales.ImportStepValidate(), locales.ImportStepResult(),
	}
	stepsBar(p, labels, step)
}

func (a *app) wizardItemStep(p uiPalette) {
	t := p.theme
	kinds := []string{
		importer.KindClasses, importer.KindStudents, importer.KindTeachers,
		importer.KindAssignments, importer.KindBaselines,
	}
	if a.wizardExam() {
		kinds = []string{importer.KindRoster, importer.KindScores,
			importer.KindCutoffs, importer.KindTargets, importer.KindArchivedResults}
	}
	ui.ScrollView().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
		ui.Column().Style(style.Width(style.Fill), style.Gap(t.Space(2))).Children(func() {
			if a.wizardExam() {
				if exam := a.selectedExam(); exam != nil {
					ui.Text(exam.Name).Style(style.FontSize(captionSize(t)), style.TextColor(p.muted))
				}
			} else if cohort := a.selectedCohort(); cohort != nil {
				stage := a.displayStage()
				ui.Textf(locales.CohortContext(), a.cohortName(cohort.EnrollmentYear),
					a.stageName(stage.GradeLevel), a.classOfName(cohort.GraduationYear)).
					Style(style.FontSize(captionSize(t)), style.TextColor(p.muted))
			}
			for _, kind := range kinds {
				kind := kind
				rule()
				ui.Column().Style(style.Width(style.Fill), style.Padding(t.Space(3), 0), style.Gap(t.Space(1))).Children(func() {
					ui.Row().Style(style.Align(style.Center), style.Gap(t.Space(3))).Children(func() {
						ui.Column().Style(style.Grow(1), style.Gap(0)).Children(func() {
							ui.Row().Style(style.Align(style.Center), style.Gap(t.Space(2))).Children(func() {
								ui.Text(importKindName(kind)).Style(style.FontSize(bodySize(t)), style.FontWeight(600))
								if a.importKindCount(kind) > 0 {
									badge(p, locales.ReadinessReady(), toneNeutral)
								} else {
									badge(p, locales.ReadinessMissing(), toneNeutral)
								}
							})
							ui.Text(importKindPurpose(kind)).Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.Pretty(true))
						})
						labelledButton(locales.PrepImport(), iconArrowRight, false).OnClick(func() {
							a.wizardSelectKind(kind)
						})
					})
				})
			}
		})
	})
}

func (a *app) wizardFileStep(p uiPalette, wizard *importWizardState) {
	t := p.theme
	ui.Column().Style(style.Width(style.Fill), style.Gap(t.Space(3))).Children(func() {
		ui.Text(importKindPurpose(wizard.Kind)).Style(style.FontSize(bodySize(t)), style.TextColor(p.inkSecondary), style.Pretty(true))
		if cols := a.importKindColumns(wizard.Kind); cols != "" {
			ui.Text(cols).Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.Pretty(true))
		}
		fileDropZone(p, fileDropZoneProps{
			Key:         "wizard-file-drop",
			Title:       locales.ImportCenterDropTitle(),
			ActiveTitle: locales.ImportCenterDropActive(),
			Hint:        locales.ImportCenterDropHint(),
			ButtonLabel: locales.ImportCenterBrowseFile(),
			OnClick: func() {
				if !wizard.Reading {
					a.wizardChooseFile()
				}
			},
			OnDrop: func(files []string) {
				if len(files) > 0 && !wizard.Reading {
					a.loadWizardFile(wizard, files[0])
				}
			},
		})
		ui.Row().Style(style.Gap(t.Space(2))).Children(func() {
			choose := labelledButton(locales.ImportWizardChooseFile(), iconImports, true)
			choose.Disabled(wizard.Reading)
			choose.OnClick(func() {
				a.wizardChooseFile()
			})
			if wizard.Kind != importer.KindArchivedResults && wizard.Kind != importer.KindSchoolRoster {
				plainButton(locales.ImportWizardDownloadTemplate()).OnClick(func() {
					a.wizardDownloadTemplate()
				})
			}
		})
		if wizard.FileName != "" {
			shown := fmt.Sprintf(locales.ImportWizardSelectedFile(), wizard.FileName)
			ui.Text(shown).Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.SingleLine(true), style.MinWidth(0)).TruncateMiddle().Tooltip(wizard.FilePath)
		}
	})
}

func (a *app) wizardSheetStep(p uiPalette, wizard *importWizardState) {
	t := p.theme
	if wizard.Workbook == nil {
		a.wizardFileStep(p, wizard)
		return
	}
	names := wizard.Workbook.SheetNames()
	chosen := wizard.Sheet
	panel(p).Style(style.Width(style.Fill), style.Padding(t.Space(4)), style.Gap(t.Space(3))).Children(func() {
		next := chosen
		selectField("wizard-sheet", &next, names, locales.ImportWizardSheetLabel(), func() {
			if next != chosen {
				a.wizardChooseSheet(next)
			}
		}).Style(style.Width(t.Space(72)))
		if table, ok := wizard.Workbook.Sheet(wizard.Sheet); ok {
			ui.Textf(locales.ImportWizardSheetRows(), formatInt(len(table.Rows)), formatInt(len(table.Headers))).
				Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.FontFeatures("tnum"))
			headers := table.Headers
			if len(headers) > 12 {
				headers = headers[:12]
			}
			ui.Text(strings.Join(headers, locales.ListSeparator())).Style(style.FontSize(captionSize(t)), style.TextColor(p.inkSecondary))
		}
		ui.Row().Style(style.Gap(t.Space(2))).Children(func() {
			plainButton(locales.ImportWizardReselectFile()).OnClick(func() {
				wizard.Workbook = nil
				wizard.Sheet = ""
				wizard.Mapping = nil
				wizard.Error = ""
				wizard.Step = wizardStepFile
				a.bump()
			})
			button := labelledButton(locales.Next(), iconArrowRight, true)
			button.Disabled(wizard.Sheet == "")
			button.OnClick(func() {
				wizard.Step = wizardStepMapping
				a.bump()
			})
		})
	})
}

func (a *app) wizardMappingStep(p uiPalette, wizard *importWizardState) {
	if wizard.Workbook == nil {
		wizard.Step = wizardStepFile
		return
	}
	t := p.theme
	table, ok := wizard.Workbook.Sheet(wizard.Sheet)
	if !ok {
		wizard.Error = locales.ImportWizardSheetMissing()
		return
	}
	if wizard.Mapping == nil {
		wizard.Mapping = importer.AutoMappingFor(wizard.Kind, table, a.subjects, a.wizardTierKeys())
	}
	fields := a.wizardFields()
	missing := 0
	for _, field := range fields {
		if field.Required && wizard.Mapping[field.Key] == "" {
			missing++
		}
	}
	ui.Column().Style(style.Width(style.Fill), style.Grow(1), style.Shrink(1), style.MinHeight(0), style.Gap(t.Space(3))).Children(func() {
		ui.ScrollView().Key("wizard-mapping-scroll").Style(style.Width(style.Fill), style.Grow(1), style.Shrink(1), style.MinHeight(0)).Children(func() {
			ui.Column().Style(style.Width(style.Fill), style.Gap(t.Space(2)), style.Padding(0, 0, t.Space(2), 0)).Children(func() {
				if len(fields) == 0 {
					ui.Text(locales.ImportWizardAutoColumns()).Style(style.FontSize(bodySize(t)), style.TextColor(p.muted), style.Pretty(true))
				}
				for _, field := range fields {
					field := field
					ui.Row().Style(style.Width(style.Fill), style.Align(style.End), style.Gap(t.Space(2))).Children(func() {
						label := a.importFieldLabel(field.Key)
						if field.Required {
							label += " *"
						}
						ui.Column().Style(style.Width(t.Space(40)), style.Gap(0)).Children(func() {
							ui.Text(label).Style(style.FontSize(bodySize(t)), style.SingleLine(true))
							sample := importFieldSample(field.Key, table, wizard.Mapping, a.subjects)
							sampleText := ui.Text(sample).
								Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.SingleLine(true), style.MinWidth(0), style.Shrink(1))
							if sample != "" {
								sampleText.Tooltip(sample)
							}
						})
						labels := append([]string{locales.ImportWizardUnmapped()}, table.Headers...)
						chosen := wizard.Mapping[field.Key]
						if chosen == "" {
							chosen = labels[0]
						}
						next := chosen
						selectField("wizard-map-"+field.Key, &next, labels, label, func() {
							if next != chosen {
								if next == labels[0] {
									delete(wizard.Mapping, field.Key)
								} else {
									wizard.Mapping[field.Key] = next
								}
								a.bump()
							}
						}).Style(style.Grow(1))
					})
				}
			})
		})
		if missing > 0 {
			notice(p, noticeWarning, fmt.Sprintf(locales.ImportWizardMissingColumns(), formatInt(missing)))
		}
		colCounts := make(map[string]int, len(fields))
		var dupCols []string
		seenDup := make(map[string]bool)
		for _, field := range fields {
			colName := wizard.Mapping[field.Key]
			if colName == "" {
				continue
			}
			colCounts[colName]++
			if colCounts[colName] == 2 && !seenDup[colName] {
				seenDup[colName] = true
				dupCols = append(dupCols, colName)
			}
		}
		if len(dupCols) > 0 {
			notice(p, noticeDanger, fmt.Sprintf(locales.ImportDuplicateColumnError(),
				strings.Join(dupCols, locales.ListSeparator())))
		}
		ui.Row().Style(style.Width(style.Fill), style.Gap(t.Space(2))).Children(func() {
			plainButton(locales.ImportWizardBackStep()).OnClick(func() {
				wizard.Step = wizardStepSheet
				a.bump()
			})
			button := labelledButton(locales.ImportWizardCheck(), iconArrowRight, true)
			button.Disabled(missing > 0 || len(dupCols) > 0)
			button.OnClick(func() {
				a.wizardValidate()
			})
		})
	})
}

func (a *app) wizardValidateStep(p uiPalette, wizard *importWizardState) {
	t := p.theme
	panel(p).Style(style.Width(style.Fill), style.Grow(1), style.Shrink(1), style.MinHeight(0), style.Padding(t.Space(4)), style.Gap(t.Space(3))).Children(func() {
		if wizard.Kind == importer.KindSchoolRoster && wizard.SchoolRosterPreview != nil {
			ui.ScrollView().Key("school-roster-validate-scroll").Style(style.Width(style.Fill), style.Grow(1), style.Shrink(1), style.MinHeight(0)).Children(func() {
				ui.Column().Style(style.Width(style.Fill), style.Gap(t.Space(3)), style.Padding(0, 0, t.Space(2), 0)).Children(func() {
					a.schoolRosterPreviewPanel(p, wizard, wizard.SchoolRosterPreview)
					rule()
					a.wizardPreviewCountBadges(p, wizard)
					if len(wizard.Issues) == 0 {
						a.wizardNoIssuesPreview(p, wizard)
					} else {
						ui.Column().Style(style.Width(style.Fill), style.Gap(t.Space(1.5))).Children(func() {
							for _, issue := range wizard.Issues {
								tone := p.warning
								if issue.Severity == "blocking" {
									tone = p.danger
								}
								ui.Row().Style(style.Width(style.Fill), style.Align(style.Start), style.Gap(t.Space(2)), style.Padding(t.Space(1), 0)).Children(func() {
									ui.Box().Style(style.Width(t.Space(1)), style.Height(t.Space(4)), style.Radius(t.Space(1)), style.NoShrink(true), style.Background(tone))
									ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(0)).Children(func() {
										ui.Text(a.importIssueText(issue)).Style(style.FontSize(bodySize(t)), style.Pretty(true))
										if issue.Row > 0 {
											ui.Textf(locales.ImportIssueLocation(), issue.Row,
												a.importColumnName(issue.Column)).Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.FontFeatures("tnum"))
										}
									})
								})
							}
						})
					}
				})
			})
		} else {
			renderBody := func(listGrow bool) {
				if wizard.Kind == importer.KindArchivedResults && wizard.ArchiveInspect != nil {
					a.archivePreviewPanel(p, wizard.ArchiveInspect)
				}
				a.wizardPreviewCountBadges(p, wizard)
				if wizard.Kind == importer.KindStudents {
					a.wizardStudentSummaryAndRemarks(p, wizard)
				}
				if zero := wizardZeroScoreCount(wizard); zero > 0 {
					ui.Textf(locales.ImportWizardZeroScores(), zero).Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.Pretty(true))
				}
				if wizard.RosterSkipped > 0 {
					ui.Textf(locales.ImportWizardRosterSkipped(), wizard.RosterSkipped).Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.Pretty(true))
				}
				if len(wizard.Issues) == 0 {
					a.wizardNoIssuesPreview(p, wizard)
				} else {
					type indexedImportIssue struct {
						index int
						issue store.ImportIssue
					}
					indexedIssues := make([]indexedImportIssue, len(wizard.Issues))
					for i, issue := range wizard.Issues {
						indexedIssues[i] = indexedImportIssue{index: i, issue: issue}
					}
					issuesList := ui.List(indexedIssues, func(it indexedImportIssue) string {
						return fmt.Sprintf("%d:%s:%d:%s", it.index, it.issue.Code, it.issue.Row, it.issue.Column)
					}, func(it indexedImportIssue, _ ui.ListRow) {
						issue := it.issue
						tone := p.warning
						if issue.Severity == "blocking" {
							tone = p.danger
						}
						ui.Row().Style(style.Width(style.Fill), style.Align(style.Start), style.Gap(t.Space(2)), style.Padding(t.Space(1), 0)).Children(func() {
							ui.Box().Style(style.Width(t.Space(1)), style.Height(t.Space(4)), style.Radius(t.Space(1)), style.NoShrink(true), style.Background(tone))
							ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(0)).Children(func() {
								ui.Text(a.importIssueText(issue)).Style(style.FontSize(bodySize(t)), style.Pretty(true))
								if issue.Row > 0 {
									ui.Textf(locales.ImportIssueLocation(), issue.Row,
										a.importColumnName(issue.Column)).Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.FontFeatures("tnum"))
								}
							})
						})
					}).Label(locales.ImportStepValidate())
					if listGrow {
						issuesList.Style(style.Grow(1), style.Shrink(1), style.MinHeight(0), style.Width(style.Fill), style.Height(style.Fill))
					} else {
						issuesList.Style(style.Width(style.Fill), style.Height(min(float32(len(wizard.Issues))*52+t.Space(2), t.Space(56))))
					}
					if wizard.Kind == importer.KindScores && a.wizardUnknownRosterCount(wizard) > 0 {
						ui.Column().Style(style.Width(style.Fill), style.Gap(t.Space(1))).Children(func() {
							ui.Row().Style(style.Gap(t.Space(2)), style.Wrap(true)).Children(func() {
								plainButton(fmt.Sprintf(locales.ImportWizardAddToRoster(),
									formatInt(a.wizardUnknownRosterCount(wizard)))).OnClick(func() {
									a.wizardAddUnknownRoster(wizard)
								})
								plainButton(fmt.Sprintf(locales.ImportWizardSkipRows(),
									formatInt(a.wizardUnknownRosterCount(wizard)))).OnClick(func() {
									a.wizardSkipUnknownRoster(wizard)
								})
							})
						})
					}
				}
			}
			hasRemarks := wizard.Kind == importer.KindStudents &&
				(len(wizard.WorkbookRemarks.MergeSuggestions) > 0 ||
					len(wizard.WorkbookRemarks.WalkingNotes) > 0 ||
					len(wizard.WorkbookRemarks.BaselineNotes) > 0)
			if hasRemarks {
				ui.ScrollView().Key("student-validate-scroll").Style(style.Width(style.Fill), style.Grow(1), style.Shrink(1), style.MinHeight(0)).Children(func() {
					ui.Column().Style(style.Width(style.Fill), style.Gap(t.Space(3)), style.Padding(0, 0, t.Space(2), 0)).Children(func() {
						renderBody(false)
					})
				})
			} else {
				renderBody(true)
			}
		}
		ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Align(style.Center), style.Gap(t.Space(2))).Children(func() {
			if wizard.Kind == importer.KindArchivedResults {
				plainButton(locales.Back()).OnClick(func() {
					wizard.Step = wizardStepFile
					a.bump()
				})
			} else {
				plainButton(locales.ImportWizardBackToMapping()).OnClick(func() {
					wizard.Step = wizardStepMapping
					a.bump()
				})
			}
			if len(wizard.Issues) > 0 {
				plainButton(locales.ImportWizardExportIssues()).OnClick(func() {
					a.wizardExportIssues(wizard)
				})
			}
			if wizard.Preview.Warnings > 0 {
				checkboxField(&wizard.ConfirmedWarnings,
					fmt.Sprintf(locales.ImportWizardConfirmWarnings(), formatInt(wizard.Preview.Warnings)),
					a.bump)
			}
			importCount := wizard.Preview.New + wizard.Preview.Update
			button := labelledButton(
				fmt.Sprintf(locales.ImportWizardImportRows(), formatInt(importCount)),
				iconCheck, true)
			button.Disabled(wizard.Preview.Blocking > 0 || wizard.Busy ||
				(wizard.Preview.Warnings > 0 && !wizard.ConfirmedWarnings))
			button.OnClick(func() {
				a.wizardApply()
			})
		})
	})
}

func (a *app) wizardPreviewCountBadges(p uiPalette, wizard *importWizardState) {
	t := p.theme
	ui.Row().Style(style.Gap(t.Space(2)), style.Wrap(true)).Children(func() {
		badge(p, fmt.Sprintf(locales.ImportWizardNew(), formatInt(wizard.Preview.New)), toneAccent)
		badge(p, fmt.Sprintf(locales.ImportWizardUpdate(), formatInt(wizard.Preview.Update)), toneSuccess)
		badge(p, fmt.Sprintf(locales.ImportWizardSkip(), formatInt(wizard.Preview.Skip)), toneNeutral)
		blockingTone := toneDanger
		if wizard.Preview.Blocking == 0 {
			blockingTone = toneNeutral
		}
		warningTone := toneWarning
		if wizard.Preview.Warnings == 0 {
			warningTone = toneNeutral
		}
		badge(p, fmt.Sprintf(locales.ImportWizardBlocking(), formatInt(wizard.Preview.Blocking)), blockingTone)
		badge(p, fmt.Sprintf(locales.ImportWizardWarnings(), formatInt(wizard.Preview.Warnings)), warningTone)
	})
}

func (a *app) wizardNoIssuesPreview(p uiPalette, wizard *importWizardState) {
	t := p.theme
	ui.Column().Style(style.Width(style.Fill), style.Grow(1), style.Shrink(1), style.MinHeight(0), style.Gap(t.Space(3))).Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(t.Space(2)), style.Padding(t.Space(2.5), t.Space(3.5)), style.Radius(uiRadiusLG), style.Background(p.fill)).Children(func() {
			ui.Icon(iconCheck).Style(style.Width(16), style.Height(16), style.TextColor(p.success), style.NoShrink(true))
			ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(t.Space(0.5))).Children(func() {
				ui.Text(locales.ImportWizardNoIssues()).Style(style.FontSize(bodySize(t)), style.FontWeight(500), style.TextColor(p.ink))
				ui.Text(locales.ImportWizardPassedHint()).Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.Pretty(true))
			})
		})
		if wizard.Workbook == nil || wizard.Sheet == "" {
			return
		}
		table, ok := wizard.Workbook.Sheet(wizard.Sheet)
		if !ok || len(table.Headers) == 0 || len(table.Rows) == 0 {
			return
		}
		// 优先展示已映射列，最多展示 6 列 × 前 5 行抽样。
		type previewCol struct {
			index int
			title string
		}
		headerIndex := make(map[string]int, len(table.Headers))
		for idx, h := range table.Headers {
			headerIndex[h] = idx
		}
		seenIdx := map[int]bool{}
		cols := make([]previewCol, 0, 6)
		for _, field := range a.wizardFields() {
			if colName := wizard.Mapping[field.Key]; colName != "" {
				if idx, exists := headerIndex[colName]; exists && !seenIdx[idx] {
					seenIdx[idx] = true
					cols = append(cols, previewCol{index: idx, title: colName})
					if len(cols) >= 6 {
						break
					}
				}
			}
		}
		if len(cols) < 6 {
			for idx, h := range table.Headers {
				if seenIdx[idx] || strings.TrimSpace(h) == "" {
					continue
				}
				seenIdx[idx] = true
				cols = append(cols, previewCol{index: idx, title: h})
				if len(cols) >= 6 {
					break
				}
			}
		}
		if len(cols) == 0 {
			return
		}
		sampleCount := min(len(table.Rows), 5)
		ui.Textf(locales.ImportWizardPreviewHeading(), formatInt(sampleCount)).
			Style(style.FontSize(captionSize(t)), style.FontWeight(500), style.TextColor(p.muted))
		ui.Column().Style(style.Width(style.Fill), style.Radius(uiRadiusLG), style.BorderWidth(1), style.BorderColor(p.border), style.Gap(0)).Children(func() {
			ui.Row().Style(style.Width(style.Fill), style.Padding(t.Space(2), t.Space(3)), style.Gap(t.Space(3)), style.Background(p.panelMuted)).Children(func() {
				for _, col := range cols {
					ui.Text(col.title).Style(style.FontSize(captionSize(t)), style.FontWeight(600), style.TextColor(p.muted), style.Grow(1), style.Shrink(1), style.MinWidth(0), style.SingleLine(true)).Tooltip(col.title)
				}
			})
			for rIdx := 0; rIdx < sampleCount; rIdx++ {
				rule()
				rowVals := table.Rows[rIdx].Values
				ui.Row().Style(style.Width(style.Fill), style.Padding(t.Space(2), t.Space(3)), style.Gap(t.Space(3))).Children(func() {
					for _, col := range cols {
						val := ""
						if col.index < len(rowVals) {
							val = strings.TrimSpace(rowVals[col.index])
						}
						ui.Text(dashOr(val)).Style(style.FontSize(bodySize(t)), style.TextColor(p.ink), style.FontFeatures("tnum"), style.Grow(1), style.Shrink(1), style.MinWidth(0), style.SingleLine(true))
					}
				})
			}
		})
	})
}

func wizardStudentCounts(students []store.ImportStudent) (withEntry, missingEntry, withNote int) {
	for _, s := range students {
		hasScore := (s.TotalScore != nil && *s.TotalScore > 0) || len(s.Scores) > 0
		if hasScore {
			withEntry++
		} else {
			missingEntry++
		}
		if strings.TrimSpace(s.Note) != "" {
			withNote++
		}
	}
	return withEntry, missingEntry, withNote
}

func (a *app) wizardStudentSummaryAndRemarks(p uiPalette, wizard *importWizardState) {
	t := p.theme
	withEntry, missingEntry, withNote := wizardStudentCounts(wizard.Data.Students)
	ui.Textf(locales.ImportWizardStudentSummary(),
		formatInt(len(wizard.Data.Students)),
		formatInt(withEntry),
		formatInt(missingEntry),
		formatInt(withNote)).
		Style(style.FontSize(captionSize(t)), style.TextColor(p.inkSecondary), style.FontFeatures("tnum"), style.Pretty(true))

	remarks := wizard.WorkbookRemarks
	if len(remarks.MergeSuggestions) > 0 {
		if wizard.SelectedMergeSuggestions == nil {
			wizard.SelectedMergeSuggestions = map[int]bool{}
		}
		ui.Column().Style(style.Width(style.Fill), style.Radius(uiRadiusLG), style.Padding(t.Space(3), t.Space(4)), style.Gap(t.Space(2)), style.Background(p.fill)).Children(func() {
			ui.Text(locales.ImportWizardMergeSuggestionsTitle()).Style(style.FontSize(bodySize(t)), style.FontWeight(600), style.TextColor(p.ink))
			ui.Text(locales.ImportWizardMergeSuggestionsHint()).Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.Pretty(true))
			for idx, ms := range remarks.MergeSuggestions {
				idx := idx
				checked := wizard.SelectedMergeSuggestions[idx]
				label := fmt.Sprintf(locales.ImportWizardMergeSuggestionItem(),
					a.subjectName(ms.Subject, ms.Subject),
					ms.MemberClassName, ms.LeadClassName, ms.SourceSheet)
				scaledCheckbox(p, &checked, label, func() {
					wizard.SelectedMergeSuggestions[idx] = checked
					a.bump()
				}).Key(fmt.Sprintf("merge-suggestion-%d", idx))
			}
		})
	}
	if len(remarks.WalkingNotes) > 0 || len(remarks.BaselineNotes) > 0 {
		notes := make([]string, 0, len(remarks.WalkingNotes)+len(remarks.BaselineNotes))
		for _, n := range remarks.WalkingNotes {
			if n.ClassName != "" {
				notes = append(notes, fmt.Sprintf(locales.LabelQualifier(), n.ClassName, n.Detail))
			} else {
				notes = append(notes, n.Detail)
			}
		}
		for _, n := range remarks.BaselineNotes {
			notes = append(notes, n.Detail)
		}
		ui.Column().Style(style.Width(style.Fill), style.Gap(t.Space(1))).Children(func() {
			ui.Text(locales.ImportWizardWalkingNotesTitle()).Style(style.FontSize(captionSize(t)), style.FontWeight(500), style.TextColor(p.muted))
			ui.Text(strings.Join(notes, locales.ListSeparator())).Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.Pretty(true))
		})
	}
}

func (a *app) schoolRosterPreviewPanel(p uiPalette, wizard *importWizardState, rp *store.SchoolRosterPreview) {
	t := p.theme
	ui.Column().Style(style.Width(style.Fill), style.Gap(t.Space(3))).Children(func() {
		// 1. 顶部汇总指标
		ui.Column().Style(style.Width(style.Fill), style.Gap(t.Space(2))).Children(func() {
			ui.Text(locales.SchoolRosterPreviewTitle()).Style(style.FontSize(bodySize(t)), style.FontWeight(600), style.TextColor(p.ink))
			stats := []string{
				fmt.Sprintf(locales.SchoolRosterStatGrades(), formatInt(len(rp.Grades))),
				fmt.Sprintf(locales.SchoolRosterStatClasses(), formatInt(rp.TotalClasses)),
				fmt.Sprintf(locales.SchoolRosterStatHeadTeachers(), formatInt(rp.TotalHeadTeachers)),
				fmt.Sprintf(locales.SchoolRosterStatTeachers(), formatInt(rp.DistinctTeachers)),
				fmt.Sprintf(locales.SchoolRosterStatAssignments(), formatInt(rp.TotalAssignments)),
			}
			ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Align(style.Center), style.Gap(t.Space(2))).Children(func() {
				ui.Text(strings.Join(stats, " · ")).Style(style.FontSize(bodySize(t)), style.FontWeight(500), style.TextColor(p.inkSecondary), style.FontFeatures("tnum"), style.Pretty(true))
				if len(rp.CrossGradeTeachers) > 0 {
					crossLabel := fmt.Sprintf(locales.SchoolRosterStatCrossGrade(), formatInt(len(rp.CrossGradeTeachers)))
					ui.Box().Tooltip(strings.Join(rp.CrossGradeTeachers, locales.ListSeparator())).Children(func() {
						badge(p, crossLabel, toneWarning)
					})
				}
			})
		})

		// 2. 分年级明细与缺失年级自动建届勾选
		hasMissingCohort := false
		if len(rp.Grades) > 0 {
			ui.Column().Style(style.Width(style.Fill), style.Gap(t.Space(1.5))).Children(func() {
				for _, g := range rp.Grades {
					gradeLabel := a.stageName(g.Grade)
					cohortLabel := g.CohortName
					if cohortLabel == "" && g.SuggestedEnrollmentYear > 0 {
						cohortLabel = a.cohortName(g.SuggestedEnrollmentYear)
					}
					var targetText string
					var targetTone badgeTone
					if g.MissingCohort {
						hasMissingCohort = true
						targetText = fmt.Sprintf(locales.SchoolRosterGradeWillCreate(), gradeLabel, cohortLabel)
						targetTone = toneWarning
					} else {
						targetText = fmt.Sprintf(locales.SchoolRosterGradeExisting(), gradeLabel, cohortLabel)
						targetTone = toneSuccess
					}
					breakdown := fmt.Sprintf(locales.SchoolRosterGradeBreakdown(),
						formatInt(g.ClassesTotal), formatInt(g.ClassesNew), formatInt(g.ClassesUpdate),
						formatInt(g.HeadTeachers), formatInt(g.AssignmentsTotal))
					ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Align(style.Center), style.Gap(t.Space(2)), style.Padding(t.Space(1), 0)).Children(func() {
						badge(p, targetText, targetTone)
						ui.Text(breakdown).Style(style.FontSize(captionSize(t)), style.TextColor(p.inkSecondary), style.FontFeatures("tnum"))
					})
				}
			})
		}
		if hasMissingCohort {
			checkboxField(&wizard.CreateMissingCohorts, locales.SchoolRosterCreateMissingCohorts(), func() {
				a.wizardRevalidateSchoolRoster(wizard)
			}).Key("school-roster-create-missing")
		}

		// 3. 别名识别说明
		if len(rp.AliasNotes) > 0 {
			rule()
			ui.Column().Style(style.Width(style.Fill), style.Gap(t.Space(1.5))).Children(func() {
				ui.Row().Style(style.Align(style.Center), style.Gap(t.Space(2))).Children(func() {
					ui.Text(locales.SchoolRosterAliasesTitle()).Style(style.FontSize(bodySize(t)), style.FontWeight(600), style.TextColor(p.ink))
					badge(p, formatInt(len(rp.AliasNotes)), toneNeutral)
				})
				ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Gap(t.Space(1.5))).Children(func() {
					for _, note := range rp.AliasNotes {
						subjLabel := a.subjectName(note.Subject, note.SubjectName)
						itemText := fmt.Sprintf(locales.SchoolRosterAliasItem(), note.Original, note.BaseName, subjLabel, note.Alias)
						badge(p, itemText, toneNeutral)
					}
				})
			})
		}

		// 4. 疑似 1 字错字确认列表
		if len(rp.TypoCandidates) > 0 {
			rule()
			if wizard.TypoMergeDecisions == nil {
				wizard.TypoMergeDecisions = map[string]string{}
			}
			optKeep := locales.SchoolRosterTypoKeepSeparate()
			optSubj := locales.SchoolRosterTypoUseSubject()
			optHead := locales.SchoolRosterTypoUseHead()
			options := []string{optKeep, optSubj, optHead}
			ui.Column().Style(style.Width(style.Fill), style.Gap(t.Space(2))).Children(func() {
				ui.Row().Style(style.Align(style.Center), style.Gap(t.Space(2))).Children(func() {
					ui.Text(locales.SchoolRosterTypoTitle()).Style(style.FontSize(bodySize(t)), style.FontWeight(600), style.TextColor(p.ink))
					badge(p, formatInt(len(rp.TypoCandidates)), toneWarning)
				})
				ui.Text(locales.SchoolRosterTypoHint()).Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.Pretty(true))
				for _, cand := range rp.TypoCandidates {
					cand := cand
					subjLabel := a.subjectName(cand.Subject, cand.SubjectName)
					gradeLabel := a.stageName(cand.Grade)
					desc := fmt.Sprintf(locales.SchoolRosterTypoItem(),
						gradeLabel, cand.ClassName, formatInt(cand.Row),
						cand.HeadTeacherName, subjLabel, cand.SubjectTeacherName)
					curCode := wizard.TypoMergeDecisions[cand.Key]
					chosen := optKeep
					switch curCode {
					case "use_subject":
						chosen = optSubj
					case "use_head":
						chosen = optHead
					}
					next := chosen
					ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Align(style.Center), style.Gap(t.Space(2)), style.Padding(t.Space(1), 0)).Children(func() {
						ui.Text(desc).Style(style.FontSize(captionSize(t)), style.TextColor(p.inkSecondary), style.Grow(1), style.Shrink(1), style.MinWidth(t.Space(48)), style.Pretty(true))
						selectField("typo-dec-"+cand.Key, &next, options, desc, func() {
							if next != chosen {
								switch next {
								case optSubj:
									wizard.TypoMergeDecisions[cand.Key] = "use_subject"
								case optHead:
									wizard.TypoMergeDecisions[cand.Key] = "use_head"
								default:
									delete(wizard.TypoMergeDecisions, cand.Key)
								}
								a.wizardRevalidateSchoolRoster(wizard)
							}
						}).Style(style.Width(t.Space(46)))
					})
				}
			})
		}

		// 5. 未识别列提示
		if len(rp.IgnoredColumns) > 0 {
			inlineNotice(p, noticeInfo, fmt.Sprintf(locales.SchoolRosterIgnoredColumns(),
				strings.Join(rp.IgnoredColumns, locales.ListSeparator())))
		}
	})
}

func archiveSheetRoleLabel(role string) string {
	switch role {
	case importer.ArchiveRoleQuant:
		return locales.ArchiveSheetRoleQuant()
	case importer.ArchiveRoleRank:
		return locales.ArchiveSheetRoleRank()
	case importer.ArchiveRolePersonal:
		return locales.ArchiveSheetRolePersonal()
	default:
		return locales.ArchiveSheetRoleOther()
	}
}

func (a *app) archivePreviewPanel(p uiPalette, inspect *importer.ArchiveInspectResult) {
	t := p.theme
	matchedSheets := 0
	for _, s := range inspect.Sheets {
		if s.Role != "" && s.Recommended {
			matchedSheets++
		}
	}
	ui.Column().Style(style.Width(style.Fill), style.Gap(t.Space(2))).Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Wrap(true), style.Gap(t.Space(2))).Children(func() {
			ui.Text(locales.ArchivePreviewTitle()).Style(style.FontSize(bodySize(t)), style.FontWeight(600))
			badge(p, fmt.Sprintf(locales.ArchivePreviewSheetsBadge(), formatInt(matchedSheets)), toneAccent)
			badge(p, fmt.Sprintf(locales.ArchivePreviewResultRowsBadge(), formatInt(len(inspect.Data.Rows))), toneNeutral)
			badge(p, fmt.Sprintf(locales.ArchivePreviewPersonalBadge(), formatInt(len(inspect.Data.Personal))), toneNeutral)
		})
		for _, s := range inspect.Sheets {
			if s.Role == "" || !s.Recommended {
				continue
			}
			fmtLabel := locales.ArchiveFormatLong()
			if s.Format == "wide" {
				fmtLabel = locales.ArchiveFormatWide()
			}
			ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(t.Space(2))).Children(func() {
				badge(p, archiveSheetRoleLabel(s.Role), toneSuccess)
				ui.Textf(locales.ArchivePreviewSheetMeta(), s.Name, fmtLabel, formatInt(s.RowCount)).
					Style(style.FontSize(captionSize(t)), style.TextColor(p.inkSecondary), style.FontFeatures("tnum"))
			})
		}
		if len(inspect.Data.Rows) > 0 {
			ui.Text(locales.ArchivePreviewRowTitle()).Style(style.FontSize(captionSize(t)), style.FontWeight(600), style.TextColor(p.muted))
			ui.Row().Style(style.Width(style.Fill), style.Gap(t.Space(3)), style.Padding(t.Space(1), 0)).Children(func() {
				ui.Text(locales.ColumnClass()).Style(style.FontSize(captionSize(t)), style.FontWeight(500), style.TextColor(p.muted), style.Width(t.Space(22)))
				ui.Text(locales.ColumnSubject()).Style(style.FontSize(captionSize(t)), style.FontWeight(500), style.TextColor(p.muted), style.Width(t.Space(20)))
				ui.Text(locales.ColumnTotal()).Style(style.FontSize(captionSize(t)), style.FontWeight(500), style.TextColor(p.muted), style.Width(t.Space(18)), style.TextAlign(style.End))
				ui.Text(locales.ColumnRank()).Style(style.FontSize(captionSize(t)), style.FontWeight(500), style.TextColor(p.muted), style.Width(t.Space(16)), style.TextAlign(style.End))
				ui.Text(locales.ColumnTier()).Style(style.FontSize(captionSize(t)), style.FontWeight(500), style.TextColor(p.muted), style.Width(t.Space(16)))
				ui.Text(locales.ColumnPoints()).Style(style.FontSize(captionSize(t)), style.FontWeight(500), style.TextColor(p.muted), style.Width(t.Space(18)), style.TextAlign(style.End))
			})
			limit := min(len(inspect.Data.Rows), 4)
			for i := 0; i < limit; i++ {
				r := inspect.Data.Rows[i]
				tierIdx := -1
				if r.TierIndex != nil {
					tierIdx = *r.TierIndex
				}
				tierText := levelLabel(tierIdx)
				ui.Row().Style(style.Width(style.Fill), style.Gap(t.Space(3)), style.Padding(t.Space(0.5), 0)).Children(func() {
					ui.Text(r.ClassName).Style(style.FontSize(captionSize(t)), style.TextColor(p.inkSecondary), style.SingleLine(true), style.Width(t.Space(22)))
					ui.Text(a.subjectName(r.Subject, r.Subject)).Style(style.FontSize(captionSize(t)), style.TextColor(p.inkSecondary), style.SingleLine(true), style.Width(t.Space(20)))
					ui.Text(formatScore(r.Total)).Style(style.FontSize(captionSize(t)), style.TextColor(p.inkSecondary), style.FontFeatures("tnum"), style.Width(t.Space(18)), style.TextAlign(style.End))
					ui.Text(formatRank(r.Rank)).Style(style.FontSize(captionSize(t)), style.TextColor(p.inkSecondary), style.FontFeatures("tnum"), style.Width(t.Space(16)), style.TextAlign(style.End))
					ui.Text(tierText).Style(style.FontSize(captionSize(t)), style.TextColor(p.inkSecondary), style.SingleLine(true), style.Width(t.Space(16)))
					ui.Text(formatScore(r.Points)).Style(style.FontSize(captionSize(t)), style.TextColor(p.inkSecondary), style.FontFeatures("tnum"), style.Width(t.Space(18)), style.TextAlign(style.End))
				})
			}
		}
		if len(inspect.Data.Personal) > 0 {
			ui.Text(locales.ArchivePreviewPersonalTitle()).Style(style.FontSize(captionSize(t)), style.FontWeight(600), style.TextColor(p.muted))
			ui.Row().Style(style.Width(style.Fill), style.Gap(t.Space(3)), style.Padding(t.Space(1), 0)).Children(func() {
				ui.Text(locales.ColumnTeacherName()).Style(style.FontSize(captionSize(t)), style.FontWeight(500), style.TextColor(p.muted), style.Width(t.Space(24)))
				ui.Text(locales.ColumnSubject()).Style(style.FontSize(captionSize(t)), style.FontWeight(500), style.TextColor(p.muted), style.Width(t.Space(20)))
				ui.Text(locales.ExamScore()).Style(style.FontSize(captionSize(t)), style.FontWeight(500), style.TextColor(p.muted), style.Width(t.Space(18)), style.TextAlign(style.End))
			})
			limit := min(len(inspect.Data.Personal), 4)
			for i := 0; i < limit; i++ {
				ps := inspect.Data.Personal[i]
				ui.Row().Style(style.Width(style.Fill), style.Gap(t.Space(3)), style.Padding(t.Space(0.5), 0)).Children(func() {
					ui.Text(ps.TeacherName).Style(style.FontSize(captionSize(t)), style.TextColor(p.inkSecondary), style.SingleLine(true), style.Width(t.Space(24)))
					ui.Text(a.subjectName(ps.Subject, ps.Subject)).Style(style.FontSize(captionSize(t)), style.TextColor(p.inkSecondary), style.SingleLine(true), style.Width(t.Space(20)))
					ui.Text(formatScore(ps.Score)).Style(style.FontSize(captionSize(t)), style.TextColor(p.inkSecondary), style.FontFeatures("tnum"), style.Width(t.Space(18)), style.TextAlign(style.End))
				})
			}
		}
	})
}

func (a *app) wizardResultStep(p uiPalette, wizard *importWizardState) {
	t := p.theme
	summary := wizard.Summary
	panel(p).Style(style.Width(style.Fill), style.Padding(t.Space(5)), style.Gap(t.Space(3))).Children(func() {
		ui.Row().Style(style.Align(style.Center), style.Gap(t.Space(2))).Children(func() {
			ui.Box().Key("wizard-result-icon").Style(
				style.Enter(style.Scale(0.9), style.Opacity(0)),
				ui.Animate(&ui.Transition{
					Pose:      true,
					Opacity:   true,
					Animation: ui.Animation{Duration: uiDurationDialog, Ease: ui.EaseOut},
				}),
			).Children(func() {
				ui.Icon(iconCheck).Style(style.Width(iconSizeLG), style.Height(iconSizeLG), style.TextColor(p.success))
			})
			ui.Text(locales.ImportWizardFinished()).Style(style.FontSize(sectionSize(t)), style.FontWeight(500))
		})
		if wizard.SchoolRosterSummary != nil {
			s := wizard.SchoolRosterSummary
			ui.Textf(locales.ImportResultSchoolRoster(),
				formatInt(s.CohortsCreated),
				formatInt(s.ClassesCreated), formatInt(s.ClassesUpdated),
				formatInt(s.HeadTeachersSet),
				formatInt(s.TeachersCreated), formatInt(s.TeachersUpdated),
				formatInt(s.AssignmentsAdded)).
				Style(style.FontSize(bodySize(t)), style.Pretty(true))
		} else if wizard.ArchiveSummary != nil {
			ui.Textf(locales.ImportResultArchived(),
				formatInt(wizard.ArchiveSummary.ResultRows),
				formatInt(wizard.ArchiveSummary.PersonalScores)).
				Style(style.FontSize(bodySize(t)), style.Pretty(true))
		} else if summary != nil {
			ui.Text(importResultText(wizard.Kind, summary)).Style(style.FontSize(bodySize(t)), style.Pretty(true))
			if wizard.Kind == importer.KindStudents {
				_, missingCnt, _ := wizardStudentCounts(wizard.Data.Students)
				ui.Textf(locales.ImportWizardStudentResultExtra(),
					formatInt(missingCnt), formatInt(len(a.baselines)), formatInt(wizard.AppliedMergesCount)).
					Style(style.FontSize(captionSize(t)), style.TextColor(p.muted), style.FontFeatures("tnum"), style.Pretty(true))
			}
		}
		ui.Row().Style(style.Wrap(true), style.Gap(t.Space(2))).Children(func() {
			if a.importReturn != nil {
				retText := fmt.Sprintf(locales.ImportCenterDoneReturn(), a.importReturn.Label)
				labelledButton(retText, iconArrowLeft, true).OnClick(func() {
					a.returnFromImport()
				})
			}
			if wizard.Kind == importer.KindSchoolRoster {
				labelledButton(locales.SchoolRosterViewTeachers(), iconFaculty, a.importReturn == nil).OnClick(func() {
					a.importReturn = nil
					a.teacherProfileOpen = false
					a.teacherProfileReturnCohort = 0
					a.closeImportWizard()
					a.navigateTo(pageFaculty)
				})
				plainButton(locales.SchoolRosterViewCohorts()).OnClick(func() {
					a.importReturn = nil
					a.cohortDetailOpen = false
					a.closeImportWizard()
					a.navigateTo(pageCohorts)
				})
			} else {
				viewLbl := locales.ImportWizardViewData()
				if wizard.Kind == importer.KindStudents {
					viewLbl = locales.ImportWizardViewStudentsAndBaselines()
				}
				plainButton(viewLbl).OnClick(func() {
					a.importReturn = nil
					if wizard.Kind == importer.KindArchivedResults && a.examAssessment.ID != 0 {
						a.selectAssessment(a.examAssessment.ID)
					}
					a.openBaseDataTabForKind(wizard.Kind)
					a.closeImportWizard()
				})
			}
			if next := nextImportKind(wizard.Kind); next != "" {
				labelledButton(fmt.Sprintf(locales.ImportWizardNextKind(), importKindName(next)),
					iconArrowRight, a.importReturn == nil).OnClick(func() {
					a.wizardContinueKind(next)
				})
			}
			plainButton(locales.ImportWizardDone()).OnClick(func() {
				if a.importReturn != nil {
					a.returnFromImport()
					return
				}
				a.closeImportWizard()
			})
		})
	})
}

func importKindName(kind string) string {
	switch kind {
	case importer.KindSchoolRoster:
		return locales.ImportKindSchoolRoster()
	case importer.KindClasses:
		return locales.ImportKindClasses()
	case importer.KindStudents:
		return locales.ImportKindStudents()
	case importer.KindTeachers:
		return locales.ImportKindTeachers()
	case importer.KindAssignments:
		return locales.ImportKindAssignments()
	case importer.KindBaselines:
		return locales.ImportKindBaselines()
	case importer.KindRoster:
		return locales.ExamKindRoster()
	case importer.KindScores:
		return locales.ExamKindScores()
	case importer.KindCutoffs:
		return locales.ExamKindCutoffs()
	case importer.KindTargets:
		return locales.ExamKindTargets()
	case importer.KindArchivedResults, store.ExamImportArchivedResults:
		return locales.ExamKindArchivedResults()
	case store.ExamImportRoster, store.ExamImportScores, store.ExamImportCutoffs, store.ExamImportTargets:
		switch kind {
		case store.ExamImportRoster:
			return locales.ExamKindRoster()
		case store.ExamImportScores:
			return locales.ExamKindScores()
		case store.ExamImportCutoffs:
			return locales.ExamKindCutoffs()
		default:
			return locales.ExamKindTargets()
		}
	default:
		return kind
	}
}

func (a *app) importKindCount(kind string) int {
	switch kind {
	case importer.KindSchoolRoster:
		if len(a.teacherOccupancy) > 0 {
			return len(a.teacherOccupancy)
		}
		return a.stageCounts.Assignments
	case importer.KindClasses:
		return a.stageCounts.Classes
	case importer.KindStudents:
		return a.stageCounts.Students
	case importer.KindTeachers:
		return a.stageCounts.Teachers
	case importer.KindAssignments:
		return a.stageCounts.Assignments
	case importer.KindBaselines:
		return a.stageCounts.Baselines
	case importer.KindRoster:
		return a.examCohort.RosterCount
	case importer.KindScores:
		return a.examCohort.ScoreCount
	case importer.KindCutoffs:
		return len(a.examSubjectCutoffs) + len(a.examTierCutoffs)
	case importer.KindTargets:
		return a.examCohort.ClassTargetCount
	case importer.KindArchivedResults:
		if a.examAssessment.ID != 0 && a.examAssessment.ExamCohortID == a.examCohort.ID && a.examAssessment.Archived {
			return 1
		}
		if a.importCenterExamID != 0 {
			if cohort := a.selectedCohort(); cohort != nil {
				for _, ov := range a.assessments {
					if ov.ExamID == a.importCenterExamID && ov.CohortID == cohort.ID && ov.Archived {
						return 1
					}
				}
			}
		}
		return 0
	default:
		return 0
	}
}

func importKindPurpose(kind string) string {
	switch kind {
	case importer.KindSchoolRoster:
		return locales.ImportKindSchoolRosterPurpose()
	case importer.KindClasses:
		return locales.ImportKindClassesPurpose()
	case importer.KindStudents:
		return locales.ImportKindStudentsPurpose()
	case importer.KindTeachers:
		return locales.ImportKindTeachersPurpose()
	case importer.KindAssignments:
		return locales.ImportKindAssignmentsPurpose()
	case importer.KindBaselines:
		return locales.ImportKindBaselinesPurpose()
	case importer.KindRoster:
		return locales.ExamKindRosterPurpose()
	case importer.KindScores:
		return locales.ExamKindScoresPurpose()
	case importer.KindCutoffs:
		return locales.ExamKindCutoffsPurpose()
	case importer.KindTargets:
		return locales.ExamKindTargetsPurpose()
	case importer.KindArchivedResults:
		return locales.ExamKindArchivedResultsPurpose()
	default:
		return ""
	}
}

func importKindPage(kind string) pageID {
	switch kind {
	case importer.KindSchoolRoster:
		return pageFaculty
	case importer.KindClasses:
		return pageCohorts
	case importer.KindStudents:
		return pageStudents
	case importer.KindTeachers, importer.KindAssignments:
		return pageFaculty
	case importer.KindBaselines:
		return pageBaseline
	case importer.KindRoster, importer.KindScores, importer.KindCutoffs, importer.KindTargets:
		return pageExams
	case importer.KindArchivedResults:
		return pageAssessments
	default:
		return pageImports
	}
}

func nextImportKind(kind string) string {
	switch kind {
	case importer.KindClasses:
		return importer.KindStudents
	case importer.KindStudents:
		return importer.KindAssignments
	case importer.KindTeachers:
		return importer.KindAssignments
	case importer.KindAssignments:
		return importer.KindBaselines
	case importer.KindRoster:
		return importer.KindScores
	case importer.KindScores:
		return importer.KindCutoffs
	case importer.KindCutoffs:
		return importer.KindTargets
	default:
		return ""
	}
}

func examImportKind(kind string) string {
	switch kind {
	case importer.KindRoster:
		return store.ExamImportRoster
	case importer.KindScores:
		return store.ExamImportScores
	case importer.KindCutoffs:
		return store.ExamImportCutoffs
	case importer.KindTargets:
		return store.ExamImportTargets
	case importer.KindArchivedResults:
		return store.ExamImportArchivedResults
	default:
		return ""
	}
}

func (a *app) importKindColumns(kind string) string {
	names := make([]string, 0)
	for _, field := range importer.FieldsFor(kind, a.subjects, a.wizardTierKeys()) {
		if field.Required {
			names = append(names, a.importFieldLabel(field.Key))
		}
	}
	if len(names) == 0 {
		return ""
	}
	return fmt.Sprintf(locales.ImportWizardRequiredColumns(), strings.Join(names, locales.ListSeparator()))
}

func (a *app) importFieldLabel(key string) string {
	switch key {
	case importer.FieldClassName:
		return locales.ImportFieldClassName()
	case importer.FieldStudentNo:
		return locales.ImportFieldStudentNo()
	case importer.FieldName:
		return locales.ImportFieldName()
	case importer.FieldTrack:
		return locales.ImportFieldTrack()
	case importer.FieldElective:
		return locales.ImportFieldElective()
	case importer.FieldStatus:
		return locales.ImportFieldStatus()
	case importer.FieldTotalScore:
		return locales.ImportFieldTotalScore()
	case importer.FieldNote:
		return locales.ImportFieldNote()
	case "student_name":
		return locales.ImportFieldName()
	case importer.FieldWalking:
		return locales.ImportFieldWalking()
	case importer.FieldJapanese:
		return locales.ImportFieldJapanese()
	case importer.FieldTeacherName:
		return locales.ImportFieldTeacherName()
	case importer.FieldTeacherNo:
		return locales.ImportFieldTeacherNo()
	case importer.FieldSubject:
		return locales.ImportFieldSubject()
	case importer.FieldGrade:
		return locales.ImportFieldGrade()
	case importer.FieldClassType:
		return locales.ImportFieldClassType()
	case importer.FieldHeadTeacher:
		return locales.ImportFieldHeadTeacher()
	case importer.FieldExamNo:
		return locales.ImportFieldExamNo()
	case importer.FieldCandidateNo:
		return locales.ImportFieldCandidateNo()
	case importer.FieldCutoffSubject:
		return locales.ImportFieldCutoffSubject()
	case importer.FieldCutoffTrack:
		return locales.ImportFieldCutoffTrack()
	case importer.FieldCutoffTier:
		return locales.ImportFieldCutoffTier()
	case importer.FieldCutoffValue:
		return locales.ImportFieldCutoffValue()
	case "tier":
		return locales.ImportFieldTier()
	case "points":
		return locales.ImportFieldPoints()
	case "rank":
		return locales.ImportFieldRank()
	case "quant_total_score":
		return locales.ImportFieldQuantTotalScore()
	case "personal_score":
		return locales.ImportFieldPersonalScore()
	case "stat_group":
		return locales.ImportFieldStatGroup()
	case "class_count":
		return locales.ImportFieldClassCount()
	case "class_average":
		return locales.ImportFieldClassAverage()
	case "grade_average":
		return locales.ImportFieldGradeAverage()
	case "baseline_average":
		return locales.ImportFieldBaselineAverage()
	case "baseline_ratio":
		return locales.ImportFieldBaselineRatio()
	case "improvement_raw":
		return locales.ImportFieldImprovementRaw()
	case "improvement_score":
		return locales.ImportFieldImprovementScore()
	case "pass_count":
		return locales.ImportFieldPassCount()
	case "pass_target":
		return locales.ImportFieldPassTarget()
	case "pass_raw":
		return locales.ImportFieldPassRaw()
	case "pass_score":
		return locales.ImportFieldPassScore()
	case "completion_score":
		return locales.ImportFieldCompletionScore()
	case "group_points":
		return locales.ImportFieldGroupPoints()
	}
	if strings.HasPrefix(key, "subject:") {
		subject := strings.TrimPrefix(key, "subject:")
		return a.subjectName(subject, subject)
	}
	if strings.HasPrefix(key, "ratio:") {
		subject := strings.TrimPrefix(key, "ratio:")
		return fmt.Sprintf(locales.ImportFieldRatio(), a.subjectName(subject, subject))
	}
	if strings.HasPrefix(key, "score:") {
		subject := strings.TrimPrefix(key, "score:")
		return a.subjectName(subject, subject)
	}
	if strings.HasPrefix(key, "entry:") {
		subject := strings.TrimPrefix(key, "entry:")
		return fmt.Sprintf(locales.ImportFieldEntrySubject(), a.subjectName(subject, subject))
	}
	if strings.HasPrefix(key, "tier:") {
		return a.tierName(strings.TrimPrefix(key, "tier:"))
	}
	if key == "ratio" {
		return locales.ImportFieldRatioGeneric()
	}
	return key
}

func (a *app) importColumnName(column string) string {
	return a.importFieldLabel(column)
}

func importFieldSample(key string, table excel.Table, mapping map[string]string, subjects []store.Subject) string {
	header := mapping[key]
	if header == "" {
		return ""
	}
	index := -1
	for position, value := range table.Headers {
		if value == header {
			index = position
			break
		}
	}
	if index < 0 || len(table.Rows) == 0 || index >= len(table.Rows[0].Values) {
		return ""
	}
	return table.Rows[0].Values[index]
}

func (a *app) importIssueText(issue store.ImportIssue) string {
	arg := func(index int) string {
		if index < len(issue.Args) {
			return issue.Args[index]
		}
		return ""
	}
	numberArg := func(index int) int {
		value, err := strconv.Atoi(arg(index))
		if err != nil {
			return 0
		}
		return value
	}
	subjectOrTier := func(text string) string {
		if label := a.tierLabel(text); label != text {
			return label
		}
		return a.subjectName(text, text)
	}
	switch issue.Code {
	case "missing_field":
		return fmt.Sprintf(locales.ImportIssueMissingField(), a.importFieldLabel(issue.Column))
	case "duplicate_class":
		return fmt.Sprintf(locales.ImportIssueDuplicateClass(), arg(0))
	case "duplicate_student":
		return fmt.Sprintf(locales.ImportIssueDuplicateStudent(), arg(0))
	case "duplicate_student_name_in_class":
		return fmt.Sprintf(locales.ImportIssueDuplicateStudentNameInClass(), arg(0), arg(1))
	case "missing_entry_scores":
		return fmt.Sprintf(locales.ImportIssueMissingEntryScores(), arg(0), arg(1))
	case "unknown_status":
		return fmt.Sprintf(locales.ImportIssueUnknownStatus(), arg(0))
	case "invalid_number":
		return fmt.Sprintf(locales.ImportIssueInvalidNumber(), arg(0))
	case "no_rows":
		return locales.ImportIssueNoRows()
	case "duplicate_teacher_no":
		return fmt.Sprintf(locales.ImportIssueDuplicateTeacherNo(), arg(0))
	case "teacher_name_conflict":
		return fmt.Sprintf(locales.ImportIssueTeacherNameConflict(), arg(0), arg(1))
	case "teacher_no_conflict":
		return fmt.Sprintf(locales.ImportIssueTeacherNoConflict(), arg(0), arg(1))
	case "teacher_identity_missing":
		return fmt.Sprintf(locales.ImportIssueTeacherIdentity(), arg(0))
	case "unknown_subject":
		return fmt.Sprintf(locales.ImportIssueUnknownSubject(), arg(0))
	case "duplicate_assignment":
		return fmt.Sprintf(locales.ImportIssueDuplicateAssignment(), arg(0), arg(1), arg(2))
	case "classes_created":
		return fmt.Sprintf(locales.ImportIssueClassesCreated(), formatInt(numberArg(0)))
	case "unknown_class":
		return fmt.Sprintf(locales.ImportIssueUnknownClass(), arg(0))
	case "score_out_of_range":
		return fmt.Sprintf(locales.ImportIssueScoreOutOfRange(), arg(0),
			a.subjectName(arg(1), arg(1)), arg(2))
	case "ratio_not_positive":
		return locales.ImportIssueRatioNotPositive()
	case "duplicate_baseline":
		return fmt.Sprintf(locales.ImportIssueDuplicateBaseline(), arg(0),
			a.subjectName(arg(1), arg(1)))
	case "unknown_student":
		return fmt.Sprintf(locales.ImportIssueUnknownStudent(), arg(0))
	case "duplicate_exam_no":
		return fmt.Sprintf(locales.ImportIssueDuplicateExamNo(), arg(0))
	case "missing_track":
		return fmt.Sprintf(locales.ImportIssueMissingTrack(), arg(0))
	case "unknown_roster":
		return fmt.Sprintf(locales.ImportIssueUnknownRoster(), arg(0))
	case "class_alias_inferred":
		return fmt.Sprintf(locales.ImportIssueClassAliasInferred(), arg(0), arg(1))
	case "no_scores":
		return fmt.Sprintf(locales.ImportIssueNoScores(), arg(0))
	case "unknown_exam_subject":
		return fmt.Sprintf(locales.ImportIssueUnknownExamSubject(), a.subjectName(arg(0), arg(0)))
	case "unknown_track":
		return fmt.Sprintf(locales.ImportIssueUnknownTrack(), a.trackName(arg(0), arg(0)))
	case "cutoff_not_positive":
		return fmt.Sprintf(locales.ImportIssueCutoffNotPositive(), subjectOrTier(arg(0)),
			a.trackName(arg(1), arg(1)))
	case "duplicate_cutoff":
		return fmt.Sprintf(locales.ImportIssueDuplicateCutoff(),
			subjectOrTier(arg(0)), a.trackName(arg(1), arg(1)))
	case "cutoff_zero":
		return fmt.Sprintf(locales.ImportIssueCutoffZero(), arg(0), a.trackName(arg(1), arg(1)))
	case "cutoff_subject_skipped":
		return fmt.Sprintf(locales.ImportIssueCutoffSubjectSkipped(), arg(0))
	case "unknown_tier":
		return fmt.Sprintf(locales.ImportIssueUnknownTier(), a.tierLabel(arg(0)))
	case "negative_target":
		return fmt.Sprintf(locales.ImportIssueNegativeTarget(), arg(0), a.tierLabel(arg(1)))
	case "duplicate_target":
		return fmt.Sprintf(locales.ImportIssueDuplicateTarget(), arg(0))
	case "archive_invalid_tier":
		return fmt.Sprintf(locales.ImportIssueArchiveInvalidTier(), arg(0))
	case "archive_missing_points":
		return fmt.Sprintf(locales.ImportIssueArchiveMissingPoints(), arg(0), a.subjectName(arg(1), arg(1)))
	case "archive_missing_total":
		return fmt.Sprintf(locales.ImportIssueArchiveMissingTotal(), arg(0), a.subjectName(arg(1), arg(1)))
	case "archive_missing_teacher":
		return fmt.Sprintf(locales.ImportIssueArchiveMissingTeacher(), arg(0), a.subjectName(arg(1), arg(1)))
	case "archive_missing_rank":
		return fmt.Sprintf(locales.ImportIssueArchiveMissingRank(), arg(0), a.subjectName(arg(1), arg(1)))
	case "archive_stat_group_duplicate":
		return fmt.Sprintf(locales.ImportIssueArchiveStatGroupDup(), arg(0), a.subjectName(arg(1), arg(1)))
	case "archive_personal_duplicate":
		return fmt.Sprintf(locales.ImportIssueArchivePersonalDup(), arg(0), a.subjectName(arg(1), arg(1)))
	case "head_teacher_typo_candidate":
		return fmt.Sprintf(locales.ImportIssueHeadTeacherTypo(), arg(0), arg(1), arg(2), arg(3))
	case "cohort_enrollment_conflict":
		return fmt.Sprintf(locales.ImportIssueCohortEnrollmentConflict(), a.stageName(arg(0)), arg(1), a.stageName(arg(2)))
	case "missing_cohort":
		return fmt.Sprintf(locales.ImportIssueMissingCohort(), a.stageName(arg(0)), arg(1))
	case "cohort_will_be_created":
		return fmt.Sprintf(locales.ImportIssueCohortWillBeCreated(), a.stageName(arg(0)), arg(1))
	case "missing_grade":
		return fmt.Sprintf(locales.ImportIssueMissingGrade(), arg(0))
	default:
		return issue.Code
	}
}

func importResultText(kind string, summary *store.ImportSummary) string {
	switch kind {
	case importer.KindClasses:
		return fmt.Sprintf(locales.ImportResultClasses(), formatInt(summary.Inserted+summary.Updated),
			formatInt(summary.Classes))
	case importer.KindStudents:
		return fmt.Sprintf(locales.ImportResultStudents(), formatInt(summary.Inserted+summary.Updated),
			formatInt(summary.Classes))
	case importer.KindTeachers:
		return fmt.Sprintf(locales.ImportResultTeachers(), formatInt(summary.Inserted+summary.Updated),
			formatInt(summary.Teachers))
	case importer.KindAssignments:
		return fmt.Sprintf(locales.ImportResultAssignments(), formatInt(summary.Inserted+summary.Updated),
			formatInt(summary.TeachingGroups), formatInt(summary.Assignments))
	case importer.KindBaselines:
		return fmt.Sprintf(locales.ImportResultBaselines(), formatInt(summary.Inserted+summary.Updated),
			formatInt(summary.Baselines))
	case importer.KindRoster:
		return fmt.Sprintf(locales.ImportResultRoster(), formatInt(summary.Inserted+summary.Updated),
			formatInt(summary.Students))
	case importer.KindScores:
		return fmt.Sprintf(locales.ImportResultScores(), formatInt(summary.Inserted+summary.Updated))
	case importer.KindCutoffs:
		return fmt.Sprintf(locales.ImportResultCutoffs(), formatInt(summary.SubjectCutoffs),
			formatInt(summary.TierCutoffs))
	case importer.KindTargets:
		return fmt.Sprintf(locales.ImportResultTargets(), formatInt(summary.ClassTargets))
	default:
		return ""
	}
}
