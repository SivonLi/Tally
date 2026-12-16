package main

import (
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"weak"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"tally/internal/importer"
	"tally/internal/school"
	"tally/internal/store"
	"tally/locales"
)

const (
	importScopeSchool = 0
	importScopeStage  = 1
	importScopeExam   = 2
)

type importCenterUIState struct {
	examCohortID int64
}

var (
	importCenterStateMu sync.Mutex
	importCenterStates  = map[weak.Pointer[app]]*importCenterUIState{}
)

func (a *app) importCenterState() *importCenterUIState {
	wp := weak.Make(a)
	importCenterStateMu.Lock()
	defer importCenterStateMu.Unlock()
	st, ok := importCenterStates[wp]
	if !ok {
		st = &importCenterUIState{}
		importCenterStates[wp] = st
		runtime.AddCleanup(a, func(key weak.Pointer[app]) {
			importCenterStateMu.Lock()
			delete(importCenterStates, key)
			importCenterStateMu.Unlock()
		}, wp)
	}
	return st
}

// importsPage 是独立的「数据导入」中心页，统一承载：
// 1. 新建导入（文件拖拽/选择 + 多 Sheet 自动分类 + 快捷数据类型入口）
// 2. 准备清单（从总览迁移出的基础数据就绪清单）
// 3. 导入记录（工作区级基础数据与考试类导入的详情查看与安全撤销）
func (a *app) importsPage(p uiPalette) {
	t := p.theme
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Gap(t.Space(3))).Children(func() {
		if a.importReturn != nil {
			ctxText := fmt.Sprintf(locales.ImportCenterReturnContext(), a.importReturn.Label)
			retLabel := fmt.Sprintf(locales.ImportCenterReturnButton(), a.importReturn.Label)
			returnContextBanner(p, ctxText, retLabel, func() {
				a.returnFromImport()
			})
		}
		pageHeading(p, locales.ImportCenterTitle(), "", nil)
		if !a.dataStageReady() && len(a.cohorts) > 0 {
			target := a.cohorts[0]
			for _, cohort := range a.cohorts {
				if cohort.CurrentPhase != store.PhaseGraduated {
					target = cohort
					break
				}
			}
			a.switchWorkspaceCohort(target.ID)
		}
		if a.dataError != "" {
			notice(p, noticeDanger, a.dataError)
		}
		if a.dataMessage != "" {
			notice(p, noticeSuccess, a.dataMessage)
		}
		tabs := []string{
			locales.ImportCenterTabNew(),
			locales.ImportCenterTabGuide(),
			locales.ImportCenterTabHistory(),
		}
		if a.importCenterTab < 0 || a.importCenterTab >= len(tabs) {
			a.importCenterTab = 0
		}
		tabBar(p, "import-center-tabs", &a.importCenterTab, tabs, locales.ImportCenterTitle(), a.bump)
		ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
			switch a.importCenterTab {
			case 1:
				a.importCenterGuideTab(p)
			case 2:
				a.importCenterHistoryTab(p)
			default:
				a.importCenterNewTab(p)
			}
		})
	})
}

func (a *app) importCenterCohortStagePickers(p uiPalette) {
	if len(a.cohorts) == 0 {
		return
	}
	t := p.theme
	cohortLabels := make([]string, 0, len(a.cohorts))
	chosenCohort := ""
	curCohort := a.selectedCohort()
	for _, cohort := range a.cohorts {
		lbl := a.cohortName(cohort.EnrollmentYear)
		cohortLabels = append(cohortLabels, lbl)
		if curCohort != nil && cohort.ID == curCohort.ID {
			chosenCohort = lbl
		}
	}
	if chosenCohort == "" {
		chosenCohort = cohortLabels[0]
	}
	nextCohort := chosenCohort
	selectField("import-center-cohort", &nextCohort, cohortLabels, locales.ImportTargetCohortLabel(), func() {
		if nextCohort != chosenCohort {
			a.selectCohort(nextCohort)
			a.bump()
		}
	}).Style(s.Width(t.Space(36)))
	stageLabels, _ := a.stageOptions()
	if len(stageLabels) > 0 {
		chosenStage := ""
		curStage := a.selectedStage()
		for _, st := range a.cohortStages {
			if curStage != nil && st.ID == curStage.ID {
				chosenStage = fmt.Sprintf(locales.StageOption(), a.stageName(st.GradeLevel),
					school.AcademicYearLabel(st.AcademicYearStart))
				break
			}
		}
		if chosenStage == "" {
			chosenStage = stageLabels[0]
		}
		nextStage := chosenStage
		selectField("import-center-stage", &nextStage, stageLabels, locales.HelpTermStage(), func() {
			if nextStage != chosenStage {
				a.selectStage(nextStage)
				a.bump()
			}
		}).Style(s.Width(t.Space(48)))
	}
}

func (a *app) importCenterNewTab(p uiPalette) {
	t := p.theme
	if a.importCenterScope < importScopeSchool || a.importCenterScope > importScopeExam {
		a.importCenterScope = importScopeSchool
	}
	scope := "school"
	switch a.importCenterScope {
	case importScopeStage:
		scope = "stage"
	case importScopeExam:
		scope = "exam"
	}
	targetExamCohortID := int64(0)
	if scope == "exam" && a.importCenterExamID == 0 && len(a.exams) > 0 {
		a.importCenterExamID = a.exams[0].ID
	}
	icState := a.importCenterState()

	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Gap(t.Space(3))).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.MinHeight(controlHeight(t)), s.Wrap(true), s.Align(s.Center), s.Gap(t.Space(3))).Children(func() {
			segmentedField(&a.importCenterScope, []string{
				locales.ImportCenterScopeSchool(),
				locales.ImportCenterScopeStage(),
				locales.ImportCenterScopeExam(),
			}, locales.ImportCenterTitle(), func() {
				if a.importCenterWorkbook != nil {
					a.reclassifyCenterWorkbook()
				}
				a.bump()
			})
			ui.Spacer()
			if a.importCenterScope == importScopeStage {
				a.importCenterCohortStagePickers(p)
			}
			if a.importCenterScope == importScopeExam {
				if len(a.exams) == 0 {
					labelledButton(locales.OverviewQuickNewExam(), iconPlus, false).OnClick(func() {
						a.navigateTo(pageExams)
						a.openNewExam()
						a.bump()
					})
				} else {
					labels := make([]string, 0, len(a.exams))
					chosen := ""
					var selectedExam store.Exam
					for _, exam := range a.exams {
						lbl := a.examBatchLabel(exam)
						labels = append(labels, lbl)
						if exam.ID == a.importCenterExamID {
							chosen = lbl
							selectedExam = exam
						}
					}
					if chosen == "" && len(labels) > 0 {
						chosen = labels[0]
						a.importCenterExamID = a.exams[0].ID
						selectedExam = a.exams[0]
					}
					next := chosen
					selectField("import-center-exam", &next, labels, locales.NavExamHub(), func() {
						if next != chosen {
							for idx, lbl := range labels {
								if lbl == next {
									a.importCenterExamID = a.exams[idx].ID
									a.bump()
									break
								}
							}
						}
					}).Style(s.Width(t.Space(64)))
					if len(selectedExam.Cohorts) > 0 {
						if icState.examCohortID == 0 {
							icState.examCohortID = selectedExam.Cohorts[0].CohortID
						}
						cohortLabels := make([]string, 0, len(selectedExam.Cohorts))
						chosenCohortLbl := ""
						matched := false
						for _, ec := range selectedExam.Cohorts {
							lbl := a.examCohortLabel(ec)
							cohortLabels = append(cohortLabels, lbl)
							if ec.CohortID == icState.examCohortID {
								chosenCohortLbl = lbl
								matched = true
							}
						}
						if !matched {
							icState.examCohortID = selectedExam.Cohorts[0].CohortID
							if cur := a.selectedCohort(); cur != nil {
								for idx, ec := range selectedExam.Cohorts {
									if ec.CohortID == cur.ID {
										icState.examCohortID = ec.CohortID
										chosenCohortLbl = cohortLabels[idx]
										matched = true
										break
									}
								}
							}
							if !matched {
								chosenCohortLbl = cohortLabels[0]
							}
						}
						targetExamCohortID = icState.examCohortID
						nextCohortLbl := chosenCohortLbl
						examCohorts := selectedExam.Cohorts
						sel := selectField("import-center-exam-cohort", &nextCohortLbl, cohortLabels,
							locales.ImportTargetExamCohortLabel(), func() {
								if nextCohortLbl != chosenCohortLbl {
									for idx, lbl := range cohortLabels {
										if lbl == nextCohortLbl {
											icState.examCohortID = examCohorts[idx].CohortID
											a.bump()
											break
										}
									}
								}
							}).Style(s.Width(t.Space(56)))
						sel.Disabled(len(selectedExam.Cohorts) == 1)
					}
				}
			}
		})

		pageScroll(p, "import-center-new", a.scrollState("import-center-new"), func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space(4)), s.Padding(0, 0, t.Space(4), 0)).Children(func() {
				if a.importCenterScope == importScopeStage {
					if !a.dataStageReady() {
						notice(p, noticeInfo, locales.ImportCenterNoCohortStageHint())
					} else if !a.stageEditable() {
						notice(p, noticeInfo, locales.StageReadOnly())
					}
				}
				if a.importCenterError != "" {
					notice(p, noticeDanger, a.importCenterError)
				}
				delayedBusy(a.importCenterReading, func() {
					ui.Row().Style(s.Align(s.Center), s.Gap(t.Space(2))).Children(func() {
						ui.Spinner().Label(locales.ImportWizardReadingFile())
						ui.Text(locales.ImportWizardReadingFile()).Style(s.FontSize(bodySize(t)), s.TextColor(p.muted))
					})
				})

				canDrop := a.importCenterScope == importScopeSchool ||
					(a.importCenterScope == importScopeStage && (a.stageEditable() || !a.dataStageReady())) ||
					(a.importCenterScope == importScopeExam && a.importCenterExamID != 0 && targetExamCohortID != 0)
				if canDrop {
					fileDropZone(p, fileDropZoneProps{
						Key:         "import-center-drop",
						Title:       locales.ImportCenterDropTitle(),
						ActiveTitle: locales.ImportCenterDropActive(),
						ButtonLabel: locales.ImportCenterBrowseFile(),
						OnClick: func() {
							a.chooseImportCenterFile()
						},
						OnDrop: func(files []string) {
							if len(files) > 0 {
								a.loadImportCenterWorkbook(files[0])
							}
						},
					})
				}

				if a.importCenterWorkbook != nil && len(a.importCenterSheets) > 0 {
					a.importCenterDetectedSheets(p, targetExamCohortID)
				}

				a.importCenterKindGrid(p, scope, targetExamCohortID)
			})
		})
	})
}

func (a *app) chooseImportCenterFile() {
	if a.importCenterReading {
		return
	}
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Title: locales.ImportWizardChooseFile(),
			Filters: []mygo.FileFilter{{
				Name:       "Excel / CSV",
				Extensions: []string{"xlsx", "xls", "csv"},
			}},
		})
		if err != nil || len(paths) == 0 {
			return
		}
		path := paths[0]
		if a.win == nil {
			a.loadImportCenterWorkbook(path)
			return
		}
		a.win.Update(func() {
			a.importCenterReading = true
			a.importCenterError = ""
			a.importCenterFilePath = path
			a.importCenterFileName = filepath.Base(path)
			a.bump()
		})
		wb, inspectErr := importer.InspectWorkbook(path, importer.Options{
			ConversionDir: filepath.Join(a.dataDir, "converted"),
			SofficePath:   a.sofficePath,
		})
		a.win.Update(func() {
			a.importCenterReading = false
			a.applyImportCenterWorkbook(path, wb, inspectErr)
			a.bump()
		})
	}()
}

func (a *app) loadImportCenterWorkbook(path string) {
	if a.win == nil {
		a.importCenterError = ""
		wb, err := importer.InspectWorkbook(path, importer.Options{
			ConversionDir: filepath.Join(a.dataDir, "converted"),
			SofficePath:   a.sofficePath,
		})
		a.applyImportCenterWorkbook(path, wb, err)
		return
	}
	if a.importCenterReading {
		return
	}
	win := a.win
	opts := importer.Options{
		ConversionDir: filepath.Join(a.dataDir, "converted"),
		SofficePath:   a.sofficePath,
	}
	a.importCenterReading = true
	a.importCenterError = ""
	a.importCenterFilePath = path
	a.importCenterFileName = filepath.Base(path)
	a.bump()
	go func() {
		wb, inspectErr := importer.InspectWorkbook(path, opts)
		win.Update(func() {
			a.importCenterReading = false
			a.applyImportCenterWorkbook(path, wb, inspectErr)
			a.bump()
		})
	}()
}

func (a *app) applyImportCenterWorkbook(path string, wb *importer.Workbook, err error) {
	if err != nil {
		a.importCenterError = err.Error()
		a.importCenterWorkbook = nil
		a.importCenterSheets = nil
		a.bump()
		return
	}
	a.importCenterWorkbook = wb
	a.importCenterFilePath = path
	a.importCenterFileName = filepath.Base(path)
	a.importCenterError = ""
	a.reclassifyCenterWorkbook()
	a.bump()
}

func (a *app) reclassifyCenterWorkbook() {
	if a.importCenterWorkbook == nil {
		a.importCenterSheets = nil
		return
	}
	scope := "stage"
	tiers := importer.DefaultTiers()
	if a.importCenterScope == importScopeExam {
		scope = "exam"
		if len(a.examTierKeys) > 0 {
			tiers = a.examTierKeys
		}
	}
	a.importCenterSheets = importer.ClassifyWorkbookSheets(
		a.importCenterWorkbook, scope, a.subjects, tiers, 3,
	)
}

func (a *app) importCenterDetectedSheets(p uiPalette, targetExamCohortID int64) {
	t := p.theme
	panel(p).Style(s.Width(s.Fill), s.Padding(t.Space(4)), s.Gap(t.Space(3))).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(t.Space(2))).Children(func() {
			ui.Icon(iconSpreadsheet).Style(s.Width(20), s.Height(20), s.TextColor(p.ink), s.NoShrink(true))
			ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(t.Space(0.5))).Children(func() {
				ui.Textf(locales.ImportCenterSheetsDetected(), formatInt(len(a.importCenterSheets))).
					Style(s.FontSize(bodySize(t)), s.FontWeight(600), s.TextColor(p.ink), s.SingleLine(true))
				ui.Text(a.importCenterFileName).Style(s.FontSize(captionSize(t)), s.TextColor(p.muted), s.SingleLine(true)).TruncateMiddle().Tooltip(a.importCenterFilePath)
			})
			textButton(locales.Close()).OnClick(func() {
				a.importCenterWorkbook = nil
				a.importCenterSheets = nil
				a.importCenterFilePath = ""
				a.importCenterFileName = ""
				a.bump()
			})
		})
		primaryUsed := false
		for idx, sheet := range a.importCenterSheets {
			sheet := sheet
			if idx > 0 {
				rule()
			}
			ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Align(s.Center), s.Gap(t.Space(3)), s.Padding(t.Space(1.5), 0)).Children(func() {
				ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(t.Space(50)), s.Gap(t.Space(1))).Children(func() {
					ui.Row().Style(s.Align(s.Center), s.Wrap(true), s.Gap(t.Space(2))).Children(func() {
						ui.Text(sheet.Sheet).Style(s.FontSize(bodySize(t)), s.FontWeight(600), s.TextColor(p.ink), s.SingleLine(true))
						if sheet.Kind != "" {
							badge(p, importKindName(sheet.Kind), toneAccent)
						} else if sheet.SuggestedScope == "exam" && sheet.SuggestedKind != "" {
							badge(p, fmt.Sprintf(locales.ImportCenterSheetExamScope(), importKindName(sheet.SuggestedKind)), toneNeutral)
						} else {
							badge(p, locales.ImportCenterSheetUnrecognized(), toneNeutral)
						}
						if sheet.Recommended {
							badge(p, locales.ImportCenterSheetRecommended(), toneSuccess)
						}
						ui.Textf(locales.ImportCenterSheetRows(), formatInt(sheet.RowCount)).
							Style(s.FontSize(captionSize(t)), s.TextColor(p.muted), s.FontFeatures("tnum"))
					})
					if sheet.Kind != "" && len(sheet.MissingRequired) > 0 {
						missing := make([]string, 0, len(sheet.MissingRequired))
						for _, key := range sheet.MissingRequired {
							missing = append(missing, a.importFieldLabel(key))
						}
						ui.Row().Style(s.Align(s.Center), s.Gap(t.Space(1))).Children(func() {
							ui.Icon(iconAlert).Style(s.Width(iconSizeXS), s.Height(iconSizeXS), s.TextColor(p.warning), s.NoShrink(true))
							ui.Textf(locales.ImportCenterSheetMissingCols(),
								strings.Join(missing, locales.ListSeparator())).
								Style(s.FontSize(captionSize(t)), s.TextColor(p.inkSecondary), s.Pretty(true))
						})
					}
				})
				if sheet.Kind != "" {
					isPrimary := sheet.Recommended && !primaryUsed
					if isPrimary {
						primaryUsed = true
					}
					btn := labelledButton(locales.ImportCenterGoImport(), iconArrowRight, isPrimary)
					btn.Label(locales.ImportCenterGoImport() + " " + sheet.Sheet)
					btn.OnClick(func() {
						a.startWizardFromDetectedSheet(sheet, targetExamCohortID)
					})
				} else if sheet.SuggestedScope == "exam" {
					switchBtn := plainButton(locales.ImportCenterSwitchToExamScope()).Key("switch-exam-scope-" + sheet.Sheet)
					switchBtn.OnClick(func() {
						a.importCenterScope = importScopeExam
						a.reclassifyCenterWorkbook()
						a.bump()
					})
				}
			})
		}
	})
}

func (a *app) startWizardFromDetectedSheet(sheet importer.SheetClassification, targetExamCohortID int64) {
	if a.importCenterWorkbook == nil || sheet.Kind == "" {
		return
	}
	var wizard *importWizardState
	switch {
	case sheet.Kind == importer.KindSchoolRoster:
		wizard = &importWizardState{
			Kind:                 importer.KindSchoolRoster,
			Step:                 wizardStepMapping,
			Workbook:             a.importCenterWorkbook,
			FilePath:             a.importCenterFilePath,
			FileName:             a.importCenterFileName,
			Sheet:                sheet.Sheet,
			Mapping:              cloneStringMap(sheet.Mapping),
			CreateMissingCohorts: true,
			TypoMergeDecisions:   map[string]string{},
		}
	case a.importCenterScope == importScopeExam:
		if targetExamCohortID == 0 || a.importCenterExamID == 0 {
			return
		}
		wizard = &importWizardState{
			Kind:         sheet.Kind,
			Step:         wizardStepMapping,
			ExamID:       a.importCenterExamID,
			ExamCohortID: targetExamCohortID,
			Workbook:     a.importCenterWorkbook,
			FilePath:     a.importCenterFilePath,
			FileName:     a.importCenterFileName,
			Sheet:        sheet.Sheet,
			Mapping:      cloneStringMap(sheet.Mapping),
		}
	default:
		if !a.dataStageReady() {
			a.dataError = locales.ImportNoStage()
			a.bump()
			return
		}
		if !a.stageEditable() {
			a.dataError = locales.StageReadOnly()
			a.bump()
			return
		}
		wizard = &importWizardState{
			Kind:                     sheet.Kind,
			Step:                     wizardStepMapping,
			Workbook:                 a.importCenterWorkbook,
			FilePath:                 a.importCenterFilePath,
			FileName:                 a.importCenterFileName,
			Sheet:                    sheet.Sheet,
			Mapping:                  cloneStringMap(sheet.Mapping),
			SelectedMergeSuggestions: map[int]bool{},
		}
	}
	a.importWizard = wizard
	a.bump()
}

func cloneStringMap(src map[string]string) map[string]string {
	dst := make(map[string]string, len(src))
	for k, v := range src {
		dst[k] = v
	}
	return dst
}

func (a *app) importCenterKindGrid(p uiPalette, scope string, targetExamCohortID int64) {
	t := p.theme
	var kinds []string
	var editable bool
	switch scope {
	case "school":
		kinds = []string{
			importer.KindSchoolRoster,
		}
		editable = true
	case "exam":
		kinds = []string{
			importer.KindScores,
			importer.KindCutoffs,
			importer.KindTargets,
			importer.KindArchivedResults,
		}
		editable = a.importCenterExamID != 0 && targetExamCohortID != 0
	default:
		kinds = []string{
			importer.KindClasses,
			importer.KindStudents,
			importer.KindTeachers,
			importer.KindAssignments,
			importer.KindBaselines,
		}
		editable = a.dataStageReady() && a.stageEditable()
	}

	panel(p).Style(s.Width(s.Fill), s.Padding(t.Space(4)), s.Gap(t.Space(2))).Children(func() {
		sectionHeading(p, locales.ImportStepItem(), len(kinds))
		for idx, kind := range kinds {
			kind := kind
			if idx > 0 {
				rule()
			}
			count := a.importKindCount(kind)
			ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Align(s.Center), s.Gap(t.Space(3)), s.Padding(t.Space(1.5), 0)).Children(func() {
				ui.Row().Style(s.Grow(1), s.Shrink(1), s.MinWidth(t.Space(50)), s.Align(s.Center), s.Gap(t.Space(2))).Children(func() {
					ui.Text(importKindName(kind)).Style(s.FontSize(bodySize(t)), s.FontWeight(600), s.TextColor(p.ink))
					if count > 0 {
						badge(p, locales.ImportCenterChecklistReady(), toneSuccess)
					} else {
						badge(p, locales.ImportCenterChecklistMissing(), toneNeutral)
					}
				})
				btn := labelledButton(locales.ImportCenterGoImport(), iconArrowRight, false)
				btn.Label(locales.ImportCenterGoImport() + " " + importKindName(kind))
				btn.Disabled(!editable)
				btn.OnClick(func() {
					if scope == "exam" {
						a.openExamImportWizard(kind, a.importCenterExamID, targetExamCohortID)
					} else {
						a.openImportWizard(kind)
					}
				})
			})
		}
	})
}

func (a *app) importCenterGuideTab(p uiPalette) {
	t := p.theme
	if !a.dataStageReady() {
		panel(p).Style(s.Width(s.Fill), s.Padding(t.Space(5))).Children(func() {
			emptyState(p, iconImports, locales.ImportCenterGuideEmptyTitle(), locales.ImportCenterGuideEmptyHint(), func() {
				ui.Row().Style(s.Wrap(true), s.Align(s.Center), s.Justify(s.Center), s.Gap(t.Space(2))).Children(func() {
					labelledButton(locales.ImportKindSchoolRoster(), iconImport, true).OnClick(func() {
						a.importCenterTab = 0
						a.importCenterScope = importScopeSchool
						a.openImportWizard(importer.KindSchoolRoster)
						a.bump()
					})
					labelledButton(locales.NewCohort(), iconPlus, false).OnClick(func() {
						a.openNewCohort()
						a.bump()
					})
				})
			})
		})
		return
	}
	steps := a.prepSteps()
	done := 0
	next := -1
	for idx, step := range steps {
		if step.Count > 0 {
			done++
		} else if next < 0 {
			next = idx
		}
	}
	editable := a.stageEditable()

	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Gap(t.Space(3))).Children(func() {
		if len(a.cohorts) > 0 {
			ui.Row().Style(s.Width(s.Fill), s.MinHeight(controlHeight(t)), s.Wrap(true), s.Align(s.Center), s.Justify(s.End), s.Gap(t.Space(2))).Children(func() {
				a.importCenterCohortStagePickers(p)
			})
		}
		pageScroll(p, "import-center-guide", a.scrollState("import-center-guide"), func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space(4)), s.Padding(0, 0, t.Space(4), 0)).Children(func() {
				panel(p).Style(s.Width(s.Fill), s.Padding(t.Space(5)), s.Gap(t.Space(3))).Children(func() {
					ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(t.Space(2))).Children(func() {
						sectionHeading(p, locales.ImportCenterChecklistTitle(), -1)
						ui.Spacer()
						ui.Textf(locales.ReadinessProgress(), formatInt(done), formatInt(len(steps))).
							Style(s.FontSize(bodySize(t)), s.TextColor(p.inkSecondary), s.FontFeatures("tnum"), s.NoShrink(true))
					})
					percent := float32(0)
					if len(steps) > 0 {
						percent = float32(done) / float32(len(steps)) * 100
					}
					progressBar(p, percent, locales.ReadinessTitle()).Style(s.Width(s.Fill))
					if !editable {
						inlineNotice(p, noticeInfo, locales.StageReadOnly())
					}
					for idx, step := range steps {
						idx := idx
						step := step
						rule()
						ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Align(s.Center), s.Gap(t.Space(3)), s.Padding(t.Space(2), 0)).Children(func() {
							ui.Textf("%d", idx+1).Style(s.FontSize(captionSize(t)), s.TextColor(p.muted), s.FontFeatures("tnum"), s.Width(t.Space(4)))
							ui.Row().Style(s.Grow(1), s.Shrink(1), s.MinWidth(t.Space(48)), s.Align(s.Center), s.Gap(t.Space(2))).Children(func() {
								ui.Text(step.Title).Style(s.FontSize(bodySize(t)), s.FontWeight(600), s.TextColor(p.ink))
								if step.Count > 0 {
									badge(p, locales.ImportCenterChecklistReady(), toneSuccess)
								} else {
									badge(p, locales.ImportCenterChecklistMissing(), toneWarning)
								}
							})
							if step.Count > 0 {
								ui.Text(formatInt(step.Count)).Style(s.FontSize(captionSize(t)), s.TextColor(p.muted), s.FontFeatures("tnum"))
								viewBtn := plainButton(locales.PrepView())
								viewBtn.Label(locales.PrepView() + " " + step.Title)
								viewBtn.OnClick(func() {
									a.openBaseDataTabForKind(step.Kind)
								})
							}
							if editable {
								primary := step.Count == 0 && idx == next
								impBtn := labelledButton(locales.ImportCenterGoImport(), iconImport, primary)
								impBtn.Label(locales.ImportCenterGoImport() + " " + step.Title)
								impBtn.OnClick(func() {
									a.openImportWizard(step.Kind)
								})
							}
						})
					}
				})
			})
		})
	})
}

func (a *app) openBaseDataTabForKind(kind string) {
	switch kind {
	case importer.KindTeachers, importer.KindSchoolRoster:
		a.teacherProfileOpen = false
		a.teacherProfileReturnCohort = 0
		a.navigateTo(pageFaculty)
		return
	case importer.KindAssignments:
		a.cohortDetailTab = 1
		a.cohortDangerState().classView = 1
		if a.selectedCohort() != nil {
			a.cohortDetailOpen = true
		}
		a.navigateTo(pageCohorts)
		return
	default:
		a.openBaseDataTabForPage(importKindPage(kind))
	}
}

func (a *app) openBaseDataTabForPage(page pageID) {
	switch page {
	case pageCohorts:
		a.cohortDetailTab = 1
		a.cohortDangerState().classView = 0
	case pageStudents:
		a.cohortDetailTab = 2
	case pageFaculty:
		a.teacherProfileOpen = false
		a.teacherProfileReturnCohort = 0
		a.navigateTo(pageFaculty)
		return
	case pageGroups:
		a.cohortDetailTab = 1
		a.cohortDangerState().classView = 1
	case pageBaseline:
		a.cohortDetailTab = 1
		a.cohortDangerState().classView = 2
	default:
		a.navigateTo(page)
		return
	}
	if a.selectedCohort() != nil {
		a.cohortDetailOpen = true
	}
	a.navigateTo(pageCohorts)
}

func (a *app) importDetailUsesDrawer(t ui.Theme) bool {
	contentW := ui.Current().Size().Peek().Width - a.effectiveSidebarWidth(t) - pagePadding*2
	return contentW > 0 && contentW < 900
}

func (a *app) importDetailDrawerOpen() bool {
	if a.normalizedPage() != pageImports || a.importCenterTab != 2 || a.importWizardActive() || a.importDetail == nil {
		return false
	}
	return a.importDetailUsesDrawer(uiPaletteFor().theme)
}

func (a *app) importDetailDrawerModal(p uiPalette) {
	detail := a.importDetail
	if detail == nil {
		return
	}
	drawerOpen := true
	canUndo := a.importCanUndo[detail.Run.ID]
	sideDrawer(&drawerOpen, sideDrawerProps{
		Key:         "import-detail-drawer",
		Title:       locales.ImportDetailTitle(),
		Subtitle:    importFileLabel(detail.Run),
		Width:       440,
		ScrollState: a.scrollState("drawer-import-detail"),
	}, func() {
		a.importDetailBody(p)
	}, func() {
		undoBtn := labelledButton(locales.ImportUndo(), iconUndo, false)
		undoBtn.Disabled(!canUndo)
		undoBtn.OnClick(func() {
			a.importUndoConfirmOpen = true
			a.bump()
		})
		plainButton(locales.Close()).OnClick(func() {
			a.importRunID = 0
			a.importDetail = nil
			a.bump()
		})
	}, func() {
		a.importRunID = 0
		a.importDetail = nil
		a.bump()
	})
}

func (a *app) importCenterHistoryTab(p uiPalette) {
	t := p.theme
	querySig := ui.NewSignal(a.importQuery)
	useDrawer := a.importDetailUsesDrawer(t)

	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Gap(t.Space(3))).Children(func() {
		a.importFilters(p, querySig)
		ui.Dynamic(func() {
			query := querySig.Get()
			runs := a.visibleImportRuns()
			if len(runs) == 0 {
				panel(p).Style(s.Width(s.Fill), s.Grow(1), s.Padding(t.Space(5))).Children(func() {
					if strings.TrimSpace(query) != "" {
						emptyState(p, iconImports, locales.FilterEmptyTitle(), locales.FilterEmptyHint(), func() {
							plainButton(locales.ClearFilters()).OnClick(func() {
								a.importQuery = ""
								querySig.Set("")
								a.bump()
							})
						})
						return
					}
					emptyState(p, iconImports, locales.ImportsEmpty(), locales.ImportCenterHistoryEmpty(), func() {
						labelledButton(locales.ImportCenterTabNew(), iconImport, true).OnClick(func() {
							a.importCenterTab = 0
							a.bump()
						})
					})
				})
				return
			}
			ui.Row().Style(s.Grow(1), s.Shrink(1), s.MinHeight(0), s.MinWidth(0), s.Width(s.Fill), s.Align(s.Stretch), s.Gap(t.Space(3))).Children(func() {
				historyStyle := []s.Attr{s.Grow(1), s.Shrink(1), s.MinHeight(0), s.MinWidth(0), s.Height(s.Fill)}
				if a.importDetail != nil && !useDrawer {
					historyStyle = append(historyStyle, s.Padding(0, t.Space(3.5), 0, 0))
				} else {
					historyStyle = append(historyStyle, s.Margin(0, -t.Space(4)), s.Padding(0, t.Space(4)))
				}
				ui.ScrollView().Key("import-history-scroll").TrackScroll(a.scrollState("import-history")).Style(historyStyle...).Children(func() {
					listCard(p, func() {
						for _, run := range runs {
							run := run
							fileLabel := importFileLabel(run)
							ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(t.Space(3)), s.Padding(t.Space(2.5), t.Space(4))).Children(func() {
								ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(t.Space(0.5))).Children(func() {
									ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(t.Space(2))).Children(func() {
										ui.Text(fileLabel).Style(s.FontSize(bodySize(t)), s.FontWeight(500), s.SingleLine(true), s.Shrink(1), s.MinWidth(0)).TruncateMiddle().
											Tooltip(fileLabel)
										badge(p, importKindName(run.DataKind), toneNeutral)
										if run.Status == "undone" {
											badge(p, locales.ImportStatusUndone(), toneNeutral)
										}
									})
									ui.Textf(locales.ImportRunMeta(), formatTime(run.CreatedAt),
										formatInt(run.RowCount)).Style(s.FontSize(captionSize(t)), s.TextColor(p.muted), s.FontFeatures("tnum"), s.SingleLine(true), s.MinWidth(0))
								})
								if run.Warnings > 0 {
									badge(p, pluralCount(run.Warnings, locales.ImportWarningCountOne(), locales.ImportWarningCount()), toneWarning)
								}
								detailButton := plainButton(locales.ImportViewDetail()).
									Label(locales.ImportViewDetail() + " " + importKindName(run.DataKind))
								detailButton.OnClick(func() {
									a.selectImportRun(run.ID)
									a.bump()
								})
							})
						}
					})
				})
				if a.importDetail != nil && !useDrawer {
					panel(p).Key("import-detail-panel").Style(
						s.Width(t.Space(84)), s.NoShrink(true), s.Height(s.Fill), s.MinHeight(0),
						s.Padding(t.Space(4)),
						s.Enter(s.X(24), s.Opacity(0)),
						s.Exit(s.X(24), s.Opacity(0)),
						ui.Animate(&ui.Transition{
							Pose:      true,
							Opacity:   true,
							Animation: ui.Animation{Duration: uiDurationDrawer, Ease: ui.EaseOut},
						}),
					).Children(func() {
						a.importDetailPanel(p)
					})
				}
			})
		})
	})
}

func (a *app) importDetailPanel(p uiPalette) {
	detail := a.importDetail
	if detail == nil {
		return
	}
	listPanel(p, locales.ImportDetailTitle(), len(detail.Issues), func() {
		panelScroll(p, "import-detail-scroll", a.scrollState("import-detail"), func() {
			a.importDetailContent(p)
		})
	})
}

func (a *app) importDetailBody(p uiPalette) {
	detail := a.importDetail
	if detail == nil {
		return
	}
	t := p.theme
	canUndo := a.importCanUndo[detail.Run.ID]
	reason := a.importUndoReason[detail.Run.ID]
	ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space(2))).Children(func() {
		a.detailRow(p, locales.ImportDetailKind(), importKindName(detail.Run.DataKind))
		a.detailPathRow(p, locales.ImportDetailFile(), importFileLabel(detail.Run))
		a.detailRow(p, locales.ImportDetailStatus(),
			importStatusName(detail.Run.Status))
		a.detailRow(p, locales.ImportDetailRows(), formatInt(detail.Run.RowCount))
		if detail.Run.RelativePath != "" {
			a.detailPathRow(p, locales.ImportSourcePath(), detail.Run.RelativePath)
		}
		for _, sheet := range detail.Run.Sheets {
			ui.Textf(locales.ImportSheetRow(), sheet.Name, importKindName(sheet.Role), sheet.Rows).
				Style(s.FontSize(captionSize(t)), s.TextColor(p.inkSecondary), s.FontFeatures("tnum"))
		}
		rule()
		if len(detail.Issues) == 0 {
			ui.Text(locales.ImportWizardNoIssues()).Style(s.FontSize(bodySize(t)), s.TextColor(p.muted))
		}
		seenIssues := map[string]bool{}
		for _, issue := range detail.Issues {
			issue := issue
			msg := a.importIssueText(issue)
			colName := a.importColumnName(issue.Column)
			dedupKey := fmt.Sprintf("%d|%s|%s", issue.Row, colName, msg)
			if seenIssues[dedupKey] {
				continue
			}
			seenIssues[dedupKey] = true
			ui.Column().Style(s.Width(s.Fill), s.Gap(0)).Children(func() {
				ui.Text(msg).Style(s.FontSize(bodySize(t)), s.Pretty(true))
				if issue.Row > 0 {
					ui.Textf(locales.ImportIssueLocation(), issue.Row, colName).
						Style(s.FontSize(captionSize(t)), s.TextColor(p.muted), s.FontFeatures("tnum"))
				} else if strings.TrimSpace(colName) != "" {
					ui.Text(colName).Style(s.FontSize(captionSize(t)), s.TextColor(p.muted))
				}
			})
		}
		if !canUndo {
			text := locales.ImportUndoNotImported()
			if reason == "newer_import" {
				text = locales.ImportUndoBlocked()
			} else if reason == "no_changes" {
				text = locales.ImportUndoNoChanges()
			}
			inlineNotice(p, noticeInfo, text)
		}
	})
}

func (a *app) importDetailContent(p uiPalette) {
	detail := a.importDetail
	if detail == nil {
		return
	}
	t := p.theme
	canUndo := a.importCanUndo[detail.Run.ID]
	ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space(2))).Children(func() {
		a.importDetailBody(p)
		rule()
		ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Justify(s.End), s.Gap(t.Space(2))).Children(func() {
			button := labelledButton(locales.ImportUndo(), iconUndo, false)
			button.Disabled(!canUndo)
			button.OnClick(func() {
				a.importUndoConfirmOpen = true
				a.bump()
			})
			plainButton(locales.Close()).OnClick(func() {
				a.importRunID = 0
				a.importDetail = nil
				a.bump()
			})
		})
	})
}

func (a *app) importUndoConfirmModal(p uiPalette) {
	name := ""
	if a.importDetail != nil {
		name = importFileLabel(a.importDetail.Run)
	}
	body := fmt.Sprintf(locales.ImportCenterUndoConfirmBody(), name)
	confirmDangerModal(p, "import-undo-confirm", &a.importUndoConfirmOpen,
		locales.ImportCenterUndoConfirmTitle(), body,
		locales.PlanCancel(), locales.ImportCenterUndoConfirmAction(),
		func() {
			a.undoSelectedImport()
			a.bump()
		}, a.bump)
}

func (a *app) importFilters(p uiPalette, querySig *ui.Signal[string]) {
	t := p.theme
	ui.Row().Style(s.Width(s.Fill), s.MinHeight(controlHeight(t)), s.Wrap(true), s.Align(s.Center), s.Gap(t.Space(2))).Children(func() {
		ui.Column().Style(s.MinWidth(200), s.MaxWidth(t.Space(72)), s.Grow(1)).Children(func() {
			searchField(&a.importQuery, locales.DataSearchImports(), locales.DataSearchImports(), func() {
				querySig.Set(a.importQuery)
			})
		})
		a.importCenterCohortStagePickers(p)
		ui.Spacer()
		ui.Text(func() string {
			querySig.Get()
			return pluralCount(len(a.visibleImportRuns()), locales.DataRecordCountOne(), locales.DataRecordCount())
		}).Style(s.FontSize(captionSize(t)), s.TextColor(p.muted), s.FontFeatures("tnum"), s.NoShrink(true))
	})
}

func (a *app) visibleImportRuns() []store.ImportRun {
	query := strings.ToLower(strings.TrimSpace(a.importQuery))
	if query == "" {
		return a.importRuns
	}
	runs := make([]store.ImportRun, 0, len(a.importRuns))
	for _, run := range a.importRuns {
		text := strings.ToLower(strings.Join([]string{
			importFileLabel(run), run.RelativePath, run.StoredPath, run.DataKind,
		}, " "))
		for _, sheet := range run.Sheets {
			text += " " + strings.ToLower(sheet.Name+" "+sheet.Role)
		}
		if strings.Contains(text, query) {
			runs = append(runs, run)
		}
	}
	return runs
}
