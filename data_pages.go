package main

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"

	"tally/internal/importer"
	"tally/internal/store"
	"tally/locales"
)

func (a *app) dataStageReady() bool {
	return a.selectedCohort() != nil && a.selectedStage() != nil
}

func (a *app) noStageState(c *ui.Context, p uiPalette, icon *ui.SVG) {
	title := locales.CohortEmptyActive()
	body := locales.CohortEmptyActiveHint()
	actionLabel := locales.NewCohort()
	if a.selectedCohort() != nil {
		title = locales.DataNoStage()
		body = locales.DataNoStageHint()
	}
	emptyState(c, p, icon, title, body, func() {
		if labelledButton(c, actionLabel, iconPlus, true).Clicked() {
			a.openNewCohort()
		}
	})
}

func (a *app) studentsPage(c *ui.Context, p uiPalette) {
	t := p.theme
	ui.Column(c).Fill().Gap(t.Space(4)).Children(func() {
		pageHeading(c, p, locales.NavStudents(), locales.StudentsPageSubtitle(), func() {
			button := labelledButton(c, locales.ImportStudents(), iconImports, false)
			button.Disabled(a.dataBusy || !a.stageEditable())
			if button.Clicked() {
				a.openDataImport(importer.KindStudents, 0, 0)
			}
		})
		if !a.dataStageReady() {
			a.noStageState(c, p, iconStudents)
			return
		}
		if !a.stageEditable() {
			notice(c, p, noticeInfo, locales.StageReadOnly())
		}
		a.studentFilters(c, p)
		if a.dataError != "" {
			notice(c, p, noticeDanger, a.dataError)
		}
		if showDelayedBusy(c, "students-busy", a.dataBusy) {
			ui.Row(c).AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
				ui.Spinner(c).Label(locales.ImportBusy())
				ui.Text(c, locales.ImportBusy()).FontSize(bodySize(t)).TextColor(p.muted)
			})
		}
		if a.dataMessage != "" {
			notice(c, p, noticeSuccess, a.dataMessage)
		}
		mainRow := ui.Row(c).Grow(1).Shrink(1).MinHeight(0).MinWidth(0).AlignItems(ui.Stretch).Gap(t.Space(3))
		narrowDrawer := mainRow.Bounds().W > 0 && mainRow.Bounds().W < 900
		mainRow.Children(func() {
			ui.Column(c).Grow(1).Shrink(1).MinHeight(0).MinWidth(0).FillHeight().Gap(t.Space(2)).Children(func() {
				a.studentTable.RowHeight = tableRowHeight(t)
				selected := -1
				for index, student := range a.students {
					if student.ID == a.selectedStudentID {
						selected = index
						break
					}
				}
				if len(a.students) == 0 {
					hasFilter := strings.TrimSpace(a.dataQuery) != "" || a.dataClassFilter != 0 ||
						a.dataTrackFilter != "" || a.dataStatusFilter != ""
					if hasFilter {
						emptyState(c, p, iconStudents, locales.FilterEmptyTitle(), locales.FilterEmptyHint(), func() {
							if plainButton(c, locales.ClearFilters()).Clicked() {
								a.dataQuery = ""
								a.dataClassFilter = 0
								a.dataTrackFilter = ""
								a.dataStatusFilter = ""
								a.studentPage = 0
								a.reloadStudents(context.Background())
							}
						})
						return
					}
					emptyState(c, p, iconStudents, locales.StudentsEmpty(), locales.StudentsEmptyHint(), func() {
						btn := labelledButton(c, locales.ImportStudents(), iconImports, true)
						btn.Disabled(a.dataBusy || !a.stageEditable())
						if btn.Clicked() {
							a.openDataImport(importer.KindStudents, 0, 0)
						}
					})
					return
				}
				a.studentTable.Selected = &selected
				a.studentTable.Key = func(row int) any { return a.students[row].ID }
				table := ui.Table(c, &a.studentTable, studentColumns(c, t), len(a.students), func(row, col int) {
					student := a.students[row]
					switch col {
					case 0:
						cellText(c, p, student.StudentNo).FontFeatures("tnum")
					case 1:
						cellText(c, p, student.Name)
					case 2:
						cellText(c, p, student.ClassName)
					case 3:
						cellText(c, p, a.trackName(student.Track, student.Track))
					case 4:
						cellText(c, p, a.statusName(student.Status))
					case 5:
						if student.TotalScore == nil {
							ui.Text(c, "-").TextColor(p.muted)
						} else {
							ui.Text(c, formatScore(*student.TotalScore)).FontFeatures("tnum")
						}
					}
				}).Label(locales.NavStudents()).Grow(1).Shrink(1).MinHeight(0).Fill()
				if table.Changed() && selected >= 0 {
					a.selectStudent(a.students[selected].ID)
				}
				paginationBar(c, p, "students", &a.studentPage, &a.studentPageSize, a.studentsTotal, func() {
					a.selectedStudentID = 0
					a.reloadStudents(context.Background())
				})
			})
			if a.studentDetailOpen && !narrowDrawer {
				ui.Column(c.Key("student-detail-panel")).Width(t.Space(80)).Shrink(0).FillHeight().MinHeight(0).
					Transition(drawerTransition).Children(func() {
					a.studentPanel(c, p)
				})
			}
		})
		if narrowDrawer {
			wasDrawerOpen := a.studentDetailOpen
			sideDrawer(c, &a.studentDetailOpen, sideDrawerProps{
				Key:      "student-detail-drawer",
				Title:    locales.StudentDetailTitle(),
				Subtitle: a.studentDetail.StudentNo,
			}, func() {
				a.studentDetailBody(c, p)
			}, func() {
				ui.Row(c).FillWidth().Justify(ui.End).Children(func() {
					if plainButton(c, locales.StudentCloseDetail()).Clicked() {
						a.studentDetailOpen = false
						a.selectedStudentID = 0
					}
				})
			})
			if wasDrawerOpen && !a.studentDetailOpen {
				a.selectedStudentID = 0
			}
		}
	})
}

func studentColumns(c *ui.Context, t ui.Theme) []ui.TableColumn {
	return []ui.TableColumn{
		{Title: locales.ColumnStudentNo(), Width: tableColWidth(c, t.Space(24), locales.ColumnStudentNo(), "20260001", 0)},
		{Title: locales.ColumnName(), Width: tableColWidth(c, t.Space(28), locales.ColumnName(), "欧阳同学", 0)},
		{Title: locales.ColumnClass(), Width: tableColWidth(c, t.Space(24), locales.ColumnClass(), "高三(12)班", 0)},
		{Title: locales.ColumnTrack(), Width: tableColWidth(c, t.Space(24), locales.ColumnTrack(), locales.TrackPhysics(), 0)},
		{Title: locales.ColumnStatus(), Width: tableColWidth(c, t.Space(28), locales.ColumnStatus(), locales.StudentStatusTransferred(), 0)},
		{Title: locales.ColumnStudentTotal(), Width: 0, Align: ui.End},
	}
}

func (a *app) studentFilters(c *ui.Context, p uiPalette) {
	t := p.theme
	ui.Row(c).FillWidth().Wrap().AlignItems(ui.End).Gap(t.Space(2)).Children(func() {
		ui.Column(c).MinWidth(240).MaxWidth(360).Grow(1).Gap(0).Children(func() {
			nextQuery := a.dataQuery
			searchField(c, &nextQuery, locales.DataSearchStudents(), locales.SearchStudentsPlaceholder())
			if nextQuery != a.dataQuery {
				a.dataQuery = nextQuery
				a.studentPage = 0
				a.selectedStudentID = 0
				a.reloadStudents(context.Background())
			}
		})
		labels, ids := a.classFilterLabels()
		chosenClass := labels[0]
		for index, id := range ids {
			if id == a.dataClassFilter {
				chosenClass = labels[index]
				break
			}
		}
		nextClass := chosenClass
		selectField(c, "students-class", &nextClass, labels, locales.DataFilterClass()).Width(t.Space(40))
		if nextClass != chosenClass {
			for index, label := range labels {
				if label == nextClass {
					a.dataClassFilter = ids[index]
					break
				}
			}
			a.studentPage = 0
			a.selectedStudentID = 0
			a.reloadStudents(context.Background())
		}
		trackLabels := a.trackLabels()
		chosenTrack := trackLabels[0]
		for index, track := range a.tracks {
			if track.Key == a.dataTrackFilter {
				chosenTrack = trackLabels[index+1]
				break
			}
		}
		nextTrack := chosenTrack
		selectField(c, "students-track", &nextTrack, trackLabels, locales.DataFilterTrack()).Width(t.Space(32))
		if nextTrack != chosenTrack {
			a.dataTrackFilter = ""
			for index, track := range a.tracks {
				if trackLabels[index+1] == nextTrack {
					a.dataTrackFilter = track.Key
					break
				}
			}
			a.studentPage = 0
			a.selectedStudentID = 0
			a.reloadStudents(context.Background())
		}
		statusLabels := a.statusLabels()
		statusCodes := []string{"", "active", "transferred", "suspended", "borrowed", "left_school"}
		chosenStatus := statusLabels[0]
		for index, code := range statusCodes {
			if code == a.dataStatusFilter {
				chosenStatus = statusLabels[index]
				break
			}
		}
		nextStatus := chosenStatus
		selectField(c, "students-status", &nextStatus, statusLabels, locales.DataFilterStatus()).Width(t.Space(40))
		if nextStatus != chosenStatus {
			for index, label := range statusLabels {
				if label == nextStatus {
					a.dataStatusFilter = statusCodes[index]
					break
				}
			}
			a.studentPage = 0
			a.selectedStudentID = 0
			a.reloadStudents(context.Background())
		}
		ui.Spacer(c)
		ui.Text(c, pluralCount(a.studentsTotal, locales.DataStudentCountOne(), locales.DataStudentCount())).
			FontSize(captionSize(t)).TextColor(p.muted).FontFeatures("tnum").Shrink(0)
	})
}

func (a *app) selectStudent(id int64) {
	a.selectedStudentID = id
	stage := a.selectedStage()
	if stage == nil || a.store == nil {
		return
	}
	detail, err := a.store.GetStudent(context.Background(), stage.ID, id)
	if err != nil {
		a.dataError = err.Error()
		return
	}
	a.studentDetail = detail
	a.studentDetailOpen = true
}

func (a *app) studentPanel(c *ui.Context, p uiPalette) {
	t := p.theme
	student := a.studentDetail
	panel(c, p).Fill().MinWidth(0).MinHeight(0).
		Padding(t.Space(4)).Gap(t.Space(3)).
		Role(ui.RoleComplementary).Label(locales.StudentDetailTitle()).
		Children(func() {
			detailInspectorHeader(c, p, locales.StudentDetailTitle(), student.StudentNo, func() {
				a.studentDetailOpen = false
				a.selectedStudentID = 0
			})
			rule(c)
			ui.Scroll(c).Grow(1).Shrink(1).MinHeight(0).FillWidth().Children(func() {
				ui.Column(c).FillWidth().Gap(t.Space(3)).Children(func() {
					a.studentDetailBody(c, p)
				})
			})
			ui.Row(c).FillWidth().Justify(ui.End).Children(func() {
				if plainButton(c, locales.StudentCloseDetail()).Clicked() {
					a.studentDetailOpen = false
					a.selectedStudentID = 0
				}
			})
		})
}

func (a *app) studentDetailBody(c *ui.Context, p uiPalette) {
	t := p.theme
	student := a.studentDetail
	ui.Text(c, student.Name).FontSize(sectionSize(t)).FontWeight(600).
		SingleLine().Tooltip(student.Name)
	a.detailRow(c, p, locales.ColumnClass(), student.ClassName)
	a.detailRow(c, p, locales.ColumnTrack(), a.trackName(student.Track, student.Track))
	a.detailRow(c, p, locales.ColumnStatus(), a.statusName(student.Status))
	if student.TotalScore != nil {
		a.detailRow(c, p, locales.ColumnTotal(), formatScore(*student.TotalScore))
	}
	rule(c)
	ui.Text(c, locales.StudentTeachingGroups()).FontSize(captionSize(t)).
		TextColor(p.muted)
	if len(student.TeachingGroups) == 0 {
		ui.Text(c, locales.StudentNoGroups()).FontSize(bodySize(t)).
			TextColor(p.muted).Pretty()
	}
	for _, group := range student.TeachingGroups {
		parts := strings.SplitN(group, ":", 2)
		label := group
		if len(parts) == 2 {
			label = fmt.Sprintf(locales.LabelQualifier(), a.subjectName(parts[0], parts[0]), parts[1])
		}
		ui.Text(c, label).FontSize(bodySize(t))
	}
	rule(c)
	ui.Text(c, locales.StudentSource()).FontSize(captionSize(t)).TextColor(p.muted)
	ui.Text(c, a.studentSource(student)).FontSize(bodySize(t)).
		TextColor(p.inkSecondary).Selectable().Pretty()
}

func (a *app) detailRow(c *ui.Context, p uiPalette, label, value string) {
	t := p.theme
	shown := dashOr(value)
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
		ui.Text(c, label).FontSize(captionSize(t)).TextColor(p.muted).
			Width(t.Space(30)).Shrink(0).SingleLine().Tooltip(label)
		text := ui.Text(c, shown).FontSize(bodySize(t)).Grow(1).Shrink(1).MinWidth(0).SingleLine()
		if strings.TrimSpace(value) == "" {
			text.TextColor(p.muted)
		} else {
			text.Tooltip(value)
		}
	})
}

// summaryMetricRow 渲染左右对齐的弹性键值汇总行：左侧标签按剩余宽度自适应，右侧数值不收缩且等宽对齐，避免窄列截断长标签。
func (a *app) summaryMetricRow(c *ui.Context, p uiPalette, label, value string) {
	t := p.theme
	shown := dashOr(value)
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(3)).Children(func() {
		ui.Text(c, label).FontSize(bodySize(t)).TextColor(p.inkSecondary).
			Grow(1).Shrink(1).MinWidth(0).Pretty()
		text := ui.Text(c, shown).FontSize(bodySize(t)).FontWeight(600).
			FontFeatures("tnum").Shrink(0).SingleLine()
		if strings.TrimSpace(value) == "" {
			text.TextColor(p.muted)
		} else {
			text.TextColor(p.ink)
		}
	})
}

func (a *app) detailPathRow(c *ui.Context, p uiPalette, label, path string) {
	t := p.theme
	shown := dashOr(path)
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
		ui.Text(c, label).FontSize(captionSize(t)).TextColor(p.muted).
			Width(t.Space(30)).Shrink(0).SingleLine().Tooltip(label)
		text := ui.Text(c, shown).FontSize(bodySize(t)).Grow(1).Shrink(1).MinWidth(0).SingleLine().TruncateMiddle()
		if strings.TrimSpace(path) == "" {
			text.TextColor(p.muted)
		} else {
			text.Tooltip(path)
		}
	})
}

func (a *app) studentSource(student store.DataStudent) string {
	if student.ImportRunID == 0 {
		return locales.StudentSourceManual()
	}
	if student.SourceSheet == "" {
		return fmt.Sprintf(locales.StudentSourceRun(), student.ImportRunID)
	}
	return fmt.Sprintf(locales.StudentSourceSheet(), student.SourceSheet, student.SourceRow)
}

func (a *app) facultyPage(c *ui.Context, p uiPalette) {
	t := p.theme
	ui.Column(c).Fill().Gap(t.Space(4)).Children(func() {
		pageHeading(c, p, locales.NavFaculty(), locales.FacultyPageSubtitle(), func() {
			teacherButton := plainButton(c, locales.ImportTeachers())
			teacherButton.Disabled(a.dataBusy || !a.stageEditable())
			if teacherButton.Clicked() {
				a.openDataImport(importer.KindTeachers, 0, 0)
			}
			button := labelledButton(c, locales.ImportAssignments(), iconImports, false)
			button.Disabled(a.dataBusy || !a.stageEditable())
			if button.Clicked() {
				a.openDataImport(importer.KindAssignments, 0, 0)
			}
		})
		if !a.dataStageReady() {
			a.noStageState(c, p, iconFaculty)
			return
		}
		if !a.stageEditable() {
			notice(c, p, noticeInfo, locales.StageReadOnly())
		}
		if a.dataError != "" {
			notice(c, p, noticeDanger, a.dataError)
		}
		if showDelayedBusy(c, "students-busy", a.dataBusy) {
			ui.Row(c).AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
				ui.Spinner(c).Label(locales.ImportBusy())
				ui.Text(c, locales.ImportBusy()).FontSize(bodySize(t)).TextColor(p.muted)
			})
		}
		if a.dataMessage != "" {
			notice(c, p, noticeSuccess, a.dataMessage)
		}
		ui.Row(c).Children(func() {
			segmentedField(c, &a.facultyTab,
				[]string{locales.FacultyTabTeachers(), locales.FacultyTabAssignments()},
				locales.FacultyViewLabel())
		})
		a.facultyFilters(c, p)
		if a.facultyTab == 1 {
			a.teachingGroupTable(c, p, locales.FacultyAssignmentsTitle())
			return
		}
		if len(a.teachers) == 0 {
			if strings.TrimSpace(a.teacherQuery) != "" {
				emptyState(c, p, iconFaculty, locales.FilterEmptyTitle(), locales.FilterEmptyHint(), func() {
					if plainButton(c, locales.ClearFilters()).Clicked() {
						a.teacherQuery = ""
						a.reloadDataPages(context.Background())
					}
				})
				return
			}
			emptyState(c, p, iconFaculty, locales.FacultyEmpty(), locales.FacultyEmptyHint(), func() {
				btn := labelledButton(c, locales.ImportAssignments(), iconImports, true)
				btn.Disabled(a.dataBusy || !a.stageEditable())
				if btn.Clicked() {
					a.openDataImport(importer.KindAssignments, 0, 0)
				}
			})
			return
		}
		a.teacherTable.RowHeight = tableRowHeight(t)
		a.teacherTable.Key = func(row int) any { return a.teachers[row].ID }
		columns := []ui.TableColumn{
			{Title: locales.ColumnName(), Width: tableColWidth(c, t.Space(24), locales.ColumnName(), "欧阳老师", 0)},
			{Title: locales.TeacherNo(), Width: tableColWidth(c, t.Space(18), locales.TeacherNo(), "T2026001", 0)},
			{Title: locales.TeacherSubject(), Width: tableColWidth(c, t.Space(18), locales.TeacherSubject(), "思想政治", 0)},
			{Title: locales.TeacherGroups(), Width: 0, Align: ui.End},
			{Title: locales.TeacherAssignments(), Width: 0, Align: ui.End},
			{Title: locales.ColumnSource(), Width: tableColWidth(c, t.Space(28), locales.ColumnSource(), "Sheet1 #999", 0)},
		}
		ui.Table(c, &a.teacherTable, columns, len(a.teachers), func(row, col int) {
			teacher := a.teachers[row]
			switch col {
			case 0:
				cellText(c, p, teacher.Name)
			case 1:
				mutedCellText(c, p, teacher.TeacherNo).FontFeatures("tnum")
			case 2:
				cellText(c, p, a.subjectName(teacher.Subject, teacher.Subject))
			case 3:
				ui.Text(c, formatInt(teacher.Groups)).FontFeatures("tnum")
			case 4:
				ui.Text(c, formatInt(teacher.Assignments)).FontFeatures("tnum")
			case 5:
				mutedCellText(c, p, dataSourceLabel(teacher.ImportRunID, teacher.SourceSheet, teacher.SourceRow))
			}
		}).Label(locales.NavFaculty()).Grow(1).Shrink(1).MinHeight(0).Fill()
	})
}

func (a *app) facultyFilters(c *ui.Context, p uiPalette) {
	t := p.theme
	ui.Row(c).FillWidth().Wrap().AlignItems(ui.End).Gap(t.Space(2)).Children(func() {
		ui.Column(c).MinWidth(240).MaxWidth(360).Grow(1).Children(func() {
			if a.facultyTab == 1 {
				nextQuery := a.groupQuery
				searchField(c, &nextQuery, locales.DataSearchGroups(), "")
				if nextQuery != a.groupQuery {
					a.groupQuery = nextQuery
					a.reloadDataPages(context.Background())
				}
				return
			}
			nextQuery := a.teacherQuery
			searchField(c, &nextQuery, locales.DataSearchFaculty(), "")
			if nextQuery != a.teacherQuery {
				a.teacherQuery = nextQuery
				a.reloadDataPages(context.Background())
			}
		})
		ui.Spacer(c)
		if a.facultyTab == 1 {
			ui.Text(c, pluralCount(len(a.teachingGroups), locales.DataRecordCountOne(), locales.DataRecordCount())).
				FontSize(captionSize(t)).TextColor(p.muted).FontFeatures("tnum").Shrink(0)
		} else {
			ui.Text(c, pluralCount(len(a.teachers), locales.DataRecordCountOne(), locales.DataRecordCount())).
				FontSize(captionSize(t)).TextColor(p.muted).FontFeatures("tnum").Shrink(0)
		}
	})
}

func (a *app) teachingGroupTable(c *ui.Context, p uiPalette, label string) {
	if len(a.teachingGroups) == 0 {
		if strings.TrimSpace(a.groupQuery) != "" {
			emptyState(c, p, iconGroups, locales.FilterEmptyTitle(), locales.FilterEmptyHint(), func() {
				if plainButton(c, locales.ClearFilters()).Clicked() {
					a.groupQuery = ""
					a.reloadDataPages(context.Background())
				}
			})
			return
		}
		emptyState(c, p, iconGroups, locales.GroupsEmpty(), locales.GroupsEmptyHint(), func() {
			btn := labelledButton(c, locales.ImportAssignments(), iconImports, true)
			btn.Disabled(a.dataBusy || !a.stageEditable())
			if btn.Clicked() {
				a.openDataImport(importer.KindAssignments, 0, 0)
			}
		})
		return
	}
	a.groupTableWith(c, p, label, a.teachingGroups)
}

func (a *app) groupsPage(c *ui.Context, p uiPalette) {
	t := p.theme
	ui.Column(c).Fill().Gap(t.Space(4)).Children(func() {
		pageHeading(c, p, locales.NavGroups(), locales.GroupsPageSubtitle(), nil)
		if !a.dataStageReady() {
			a.noStageState(c, p, iconGroups)
			return
		}
		if a.dataError != "" {
			notice(c, p, noticeDanger, a.dataError)
		}
		if showDelayedBusy(c, "students-busy", a.dataBusy) {
			ui.Row(c).AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
				ui.Spinner(c).Label(locales.ImportBusy())
				ui.Text(c, locales.ImportBusy()).FontSize(bodySize(t)).TextColor(p.muted)
			})
		}
		if a.dataMessage != "" {
			notice(c, p, noticeSuccess, a.dataMessage)
		}
		if len(a.teachingGroups) == 0 && strings.TrimSpace(a.groupQuery) == "" {
			emptyState(c, p, iconGroups, locales.GroupsEmpty(), locales.GroupsEmptyHint(), func() {
				btn := labelledButton(c, locales.ImportAssignments(), iconImports, true)
				btn.Disabled(a.dataBusy || !a.stageEditable())
				if btn.Clicked() {
					a.openDataImport(importer.KindAssignments, 0, 0)
				}
			})
			return
		}
		a.groupFilters(c, p)
		groups := a.visibleTeachingGroups()
		if len(groups) == 0 {
			emptyState(c, p, iconGroups, locales.FilterEmptyTitle(), locales.FilterEmptyHint(), func() {
				if plainButton(c, locales.ClearFilters()).Clicked() {
					a.groupQuery = ""
					a.groupSubjectFilter = ""
					a.reloadDataPages(context.Background())
				}
			})
			return
		}
		ui.Row(c).AlignItems(ui.Center).Children(func() {
			ui.Text(c, pluralCount(len(groups), locales.GroupsCountOne(), locales.GroupsCount())).
				FontSize(bodySize(t)).TextColor(p.muted).FontFeatures("tnum")
		})
		a.groupTableWith(c, p, locales.NavGroups(), groups)
	})
}

func (a *app) groupFilters(c *ui.Context, p uiPalette) {
	t := p.theme
	ui.Row(c).FillWidth().Wrap().AlignItems(ui.End).Gap(t.Space(2)).Children(func() {
		ui.Column(c).MinWidth(240).MaxWidth(360).Grow(1).Children(func() {
			nextQuery := a.groupQuery
			searchField(c, &nextQuery, locales.DataSearchGroups(), "")
			if nextQuery != a.groupQuery {
				a.groupQuery = nextQuery
				a.reloadDataPages(context.Background())
			}
		})
		labels := []string{locales.DataAllSubjects()}
		codes := []string{""}
		chosen := labels[0]
		for _, subject := range a.subjects {
			labels = append(labels, a.subjectName(subject.Key, subject.Name))
			codes = append(codes, subject.Key)
			if subject.Key == a.groupSubjectFilter {
				chosen = a.subjectName(subject.Key, subject.Name)
			}
		}
		next := chosen
		selectField(c, "groups-subject", &next, labels, locales.DataFilterSubject()).Width(t.Space(40))
		if next != chosen {
			for index, label := range labels {
				if label == next {
					a.groupSubjectFilter = codes[index]
					break
				}
			}
		}
	})
}

func (a *app) visibleTeachingGroups() []store.DataTeachingGroup {
	if a.groupSubjectFilter == "" {
		return a.teachingGroups
	}
	groups := make([]store.DataTeachingGroup, 0, len(a.teachingGroups))
	for _, group := range a.teachingGroups {
		if group.Subject == a.groupSubjectFilter {
			groups = append(groups, group)
		}
	}
	return groups
}

func (a *app) groupTableWith(c *ui.Context, p uiPalette, label string, groups []store.DataTeachingGroup) {
	t := p.theme
	a.groupTable.RowHeight = tableRowHeight(t)
	a.groupTable.Key = func(row int) any { return groups[row].ID }
	columns := []ui.TableColumn{
		{Title: locales.GroupSubject(), Width: tableColWidth(c, t.Space(18), locales.GroupSubject(), "思想政治", 0)},
		{Title: locales.GroupName(), Width: tableColWidth(c, t.Space(20), locales.GroupName(), "高三(12)班", 0)},
		{Title: locales.GroupClasses(), Width: 0},
		{Title: locales.GroupTeachers(), Width: 0},
		{Title: locales.GroupStudents(), Width: tableColWidth(c, t.Space(18), locales.GroupStudents(), "1,000", 0), Align: ui.End},
		{Title: locales.ColumnSource(), Width: tableColWidth(c, t.Space(28), locales.ColumnSource(), "Sheet1 #999", 0)},
	}
	ui.Table(c, &a.groupTable, columns, len(groups), func(row, col int) {
		group := groups[row]
		switch col {
		case 0:
			cellText(c, p, a.subjectName(group.Subject, group.Subject))
		case 1:
			cellText(c, p, group.Name)
		case 2:
			mutedCellText(c, p, group.ClassNames)
		case 3:
			mutedCellText(c, p, group.Teachers)
		case 4:
			ui.Text(c, formatInt(group.Students)).FontFeatures("tnum")
		case 5:
			mutedCellText(c, p, dataSourceLabel(group.ImportRunID, group.SourceSheet, group.SourceRow))
		}
	}).Label(label).Grow(1).Shrink(1).MinHeight(0).Fill()
}

func (a *app) baselinePage(c *ui.Context, p uiPalette) {
	t := p.theme
	ui.Column(c).Fill().Gap(t.Space(4)).Children(func() {
		pageHeading(c, p, locales.NavBaseline(), locales.BaselinePageSubtitle(), func() {
			button := labelledButton(c, locales.ImportBaselines(), iconImports, false)
			button.Disabled(a.dataBusy || !a.stageEditable())
			if button.Clicked() {
				a.openDataImport(importer.KindBaselines, 0, 0)
			}
		})
		if !a.dataStageReady() {
			a.noStageState(c, p, iconBaseline)
			return
		}
		if !a.stageEditable() {
			notice(c, p, noticeInfo, locales.StageReadOnly())
		}
		if a.dataError != "" {
			notice(c, p, noticeDanger, a.dataError)
		}
		if showDelayedBusy(c, "students-busy", a.dataBusy) {
			ui.Row(c).AlignItems(ui.Center).Gap(t.Space(2)).Children(func() {
				ui.Spinner(c).Label(locales.ImportBusy())
				ui.Text(c, locales.ImportBusy()).FontSize(bodySize(t)).TextColor(p.muted)
			})
		}
		if a.dataMessage != "" {
			notice(c, p, noticeSuccess, a.dataMessage)
		}
		a.baselineFilters(c, p)
		if len(a.baselines) == 0 {
			if strings.TrimSpace(a.baselineQuery) != "" || a.baselineClassFilter != 0 {
				emptyState(c, p, iconBaseline, locales.FilterEmptyTitle(), locales.FilterEmptyHint(), func() {
					if plainButton(c, locales.ClearFilters()).Clicked() {
						a.baselineQuery = ""
						a.baselineClassFilter = 0
						a.reloadDataPages(context.Background())
					}
				})
				return
			}
			emptyState(c, p, iconBaseline, locales.BaselineEmpty(), locales.BaselineEmptyHint(), func() {
				btn := labelledButton(c, locales.ImportBaselines(), iconImports, true)
				btn.Disabled(a.dataBusy || !a.stageEditable())
				if btn.Clicked() {
					a.openDataImport(importer.KindBaselines, 0, 0)
				}
			})
			return
		}
		a.baselineTable.RowHeight = tableRowHeight(t)
		a.baselineTable.Key = func(row int) any {
			item := a.baselines[row]
			return fmt.Sprintf("%s:%s:%s", item.ClassName, item.Subject, item.SetName)
		}
		columns := []ui.TableColumn{
			{Title: locales.ColumnClass(), Width: tableColWidth(c, t.Space(18), locales.ColumnClass(), "高三(12)班", 0)},
			{Title: locales.BaselineSubject(), Width: tableColWidth(c, t.Space(20), locales.BaselineSubject(), "思想政治", 0)},
			{Title: locales.BaselineAverage(), Width: 0, Align: ui.End},
			{Title: locales.BaselineCount(), Width: tableColWidth(c, t.Space(18), locales.BaselineCount(), "1,000", 0), Align: ui.End},
			{Title: locales.BaselineRatio(), Width: tableColWidth(c, t.Space(18), locales.BaselineRatio(), "1.0000", 0), Align: ui.End},
			{Title: locales.BaselineSet(), Width: 0},
			{Title: locales.ColumnSource(), Width: tableColWidth(c, t.Space(28), locales.ColumnSource(), "Sheet1 #999", 0)},
		}
		ui.Table(c, &a.baselineTable, columns, len(a.baselines), func(row, col int) {
			item := a.baselines[row]
			switch col {
			case 0:
				cellText(c, p, item.ClassName)
			case 1:
				cellText(c, p, a.subjectName(item.Subject, item.Subject))
			case 2:
				ui.Text(c, formatScore(item.Average)).FontFeatures("tnum")
			case 3:
				ui.Text(c, formatInt(item.Count)).FontFeatures("tnum")
			case 4:
				ui.Text(c, formatBaselineRatio(item.Ratio)).FontFeatures("tnum")
			case 5:
				mutedCellText(c, p, item.SetName)
			case 6:
				mutedCellText(c, p, dataSourceLabel(item.ImportRunID, item.SourceSheet, item.SourceRow))
			}
		}).Label(locales.NavBaseline()).Grow(1).Shrink(1).MinHeight(0).Fill()
	})
}

func (a *app) baselineFilters(c *ui.Context, p uiPalette) {
	t := p.theme
	ui.Row(c).FillWidth().Wrap().AlignItems(ui.End).Gap(t.Space(2)).Children(func() {
		ui.Column(c).MinWidth(240).MaxWidth(360).Grow(1).Children(func() {
			nextQuery := a.baselineQuery
			searchField(c, &nextQuery, locales.DataSearchBaseline(), locales.SearchBaselinesPlaceholder())
			if nextQuery != a.baselineQuery {
				a.baselineQuery = nextQuery
				a.reloadDataPages(context.Background())
			}
		})
		labels, ids := a.classFilterLabels()
		chosen := labels[0]
		for index, id := range ids {
			if id == a.baselineClassFilter {
				chosen = labels[index]
				break
			}
		}
		next := chosen
		selectField(c, "baseline-class", &next, labels, locales.DataFilterClass()).Width(t.Space(40))
		if next != chosen {
			for index, label := range labels {
				if label == next {
					a.baselineClassFilter = ids[index]
					a.reloadDataPages(context.Background())
					break
				}
			}
		}
		ui.Spacer(c)
		ui.Text(c, pluralCount(len(a.baselines), locales.DataRecordCountOne(), locales.DataRecordCount())).
			FontSize(captionSize(t)).TextColor(p.muted).FontFeatures("tnum").Shrink(0)
	})
}

func importStatusName(status string) string {
	switch status {
	case "undone":
		return locales.ImportStatusUndone()
	default:
		return locales.ImportStatusImported()
	}
}

func dataSourceLabel(runID int64, sheet string, row int) string {
	if runID == 0 {
		return locales.StudentSourceManual()
	}
	if sheet == "" {
		return fmt.Sprintf(locales.StudentSourceRun(), runID)
	}
	return fmt.Sprintf(locales.StudentSourceSheet(), sheet, row)
}

func importFileLabel(run store.ImportRun) string {
	if run.RelativePath != "" {
		parts := strings.Split(strings.ReplaceAll(run.RelativePath, "\\", "/"), "/")
		return parts[len(parts)-1]
	}
	if run.StoredPath != "" {
		parts := strings.Split(strings.ReplaceAll(run.StoredPath, "\\", "/"), "/")
		if base := parts[len(parts)-1]; !hashFileName(base) {
			return base
		}
	}
	// 归档文件按内容哈希命名，显示它对读者没有意义，改用工作表名。
	for _, sheet := range run.Sheets {
		if sheet.Name != "" {
			return sheet.Name
		}
	}
	return importKindName(run.DataKind)
}

// hashFileName 判断文件名是否只是 64 位内容哈希，例如归档后的导入文件。
func hashFileName(name string) bool {
	base := strings.TrimSuffix(name, filepath.Ext(name))
	if len(base) != 64 {
		return false
	}
	for _, char := range base {
		if !strings.ContainsRune("0123456789abcdef", char) {
			return false
		}
	}
	return true
}
