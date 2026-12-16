package main

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"tally/internal/importer"
	"tally/internal/store"
	"tally/locales"
)

func (a *app) dataStageReady() bool {
	return a.selectedCohort() != nil && a.selectedStage() != nil
}

func (a *app) noStageState(p uiPalette, icon *ui.SVG) {
	title := locales.CohortEmptyActive()
	body := locales.CohortEmptyActiveHint()
	actionLabel := locales.NewCohort()
	if a.selectedCohort() != nil {
		title = locales.DataNoStage()
		body = locales.DataNoStageHint()
	}
	emptyState(p, icon, title, body, func() {
		labelledButton(actionLabel, iconPlus, true).OnClick(func() {
			a.openNewCohort()
			a.bump()
		})
	})
}

func (a *app) studentsPage(p uiPalette) {
	t := p.theme
	filterRev := ui.NewSignal[uint64](0)
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Gap(t.Space(4))).Children(func() {
		pageHeading(p, locales.NavStudents(), "", func() {
			button := labelledButton(locales.ImportStudents(), iconImports, false)
			button.Disabled(a.dataBusy || !a.stageEditable())
			button.OnClick(func() {
				a.openDataImport(importer.KindStudents, 0, 0)
			})
		})
		if !a.dataStageReady() {
			a.noStageState(p, iconStudents)
			return
		}
		if !a.stageEditable() {
			notice(p, noticeInfo, locales.StageReadOnly())
		}
		a.studentFilters(p, filterRev)
		if a.dataError != "" {
			notice(p, noticeDanger, a.dataError)
		}
		delayedBusy(a.dataBusy, func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(t.Space(2))).Children(func() {
				ui.Spinner().Label(locales.ImportBusy())
				ui.Text(locales.ImportBusy()).Style(s.FontSize(bodySize(t)), s.TextColor(p.muted))
			})
		})
		if a.dataMessage != "" {
			notice(p, noticeSuccess, a.dataMessage)
		}
		mainW := a.mainContentWidth(t)
		narrowDrawer := mainW > 0 && mainW < 900
		ui.Dynamic(func() {
			filterRev.Get()
			ui.Row().Style(s.Grow(1), s.Shrink(1), s.MinHeight(0), s.MinWidth(0), s.Align(s.Stretch), s.Gap(t.Space(3))).Children(func() {
				ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinHeight(0), s.MinWidth(0), s.Height(s.Fill), s.Gap(t.Space(2))).Children(func() {
					if len(a.students) == 0 {
						hasFilter := strings.TrimSpace(a.dataQuery) != "" || a.dataClassFilter != 0 ||
							a.dataTrackFilter != "" || a.dataStatusFilter != ""
						if hasFilter {
							emptyState(p, iconStudents, locales.FilterEmptyTitle(), locales.FilterEmptyHint(), func() {
								plainButton(locales.ClearFilters()).OnClick(func() {
									a.dataQuery = ""
									a.dataClassFilter = 0
									a.dataTrackFilter = ""
									a.dataStatusFilter = ""
									a.studentPage = 0
									a.reloadStudents(context.Background())
									a.bump()
								})
							})
							return
						}
						emptyState(p, iconStudents, locales.StudentsEmpty(), locales.StudentsEmptyHint(), func() {
							btn := labelledButton(locales.ImportStudents(), iconImports, true)
							btn.Disabled(a.dataBusy || !a.stageEditable())
							btn.OnClick(func() {
								a.openDataImport(importer.KindStudents, 0, 0)
							})
						})
						return
					}
					selSig := ui.NewSignal(a.selectedStudentID)
					table := ui.Table(a.students, func(student store.DataStudent) int64 { return student.ID }, studentColumns(t), func(student store.DataStudent, col int) {
						switch col {
						case 0:
							cellText(p, student.StudentNo).Style(s.FontFeatures("tnum"))
						case 1:
							cellText(p, student.Name)
						case 2:
							cellText(p, student.ClassName)
						case 3:
							cellText(p, a.trackName(student.Track, student.Track))
						case 4:
							cellText(p, a.statusName(student.Status))
						case 5:
							if student.TotalScore == nil {
								ui.Text("-").Style(s.TextColor(p.muted))
							} else {
								ui.Text(formatScore(*student.TotalScore)).Style(s.FontFeatures("tnum"))
							}
						}
					}).RowHeight(tableRowHeight(t)).KeepScrollbars(true).Select(selSig).Label(locales.NavStudents()).
						Style(s.Grow(1), s.Shrink(1), s.MinHeight(0), s.Width(s.Fill), s.Height(s.Fill))
					table.OnChange(func() {
						if id := selSig.Peek(); id != 0 {
							a.selectStudent(id)
							a.bump()
						}
					})
					paginationBar(p, "students", &a.studentPage, &a.studentPageSize, a.studentsTotal, func() {
						a.selectedStudentID = 0
						a.reloadStudents(context.Background())
						a.bump()
					})
				})
				if a.studentDetailOpen && !narrowDrawer {
					ui.Column().Key("student-detail-panel").Style(
						s.Width(t.Space(80)),
						s.NoShrink(true),
						s.Height(s.Fill),
						s.MinHeight(0),
						s.Enter(s.X(24), s.Opacity(0)),
						s.Exit(s.X(24), s.Opacity(0)),
						ui.Animate(&ui.Transition{
							Pose:      true,
							Opacity:   true,
							Animation: ui.Animation{Duration: uiDurationDrawer, Ease: ui.EaseOut},
						}),
					).Children(func() {
						a.studentPanel(p)
					})
				}
			})
			if narrowDrawer {
				sideDrawer(&a.studentDetailOpen, sideDrawerProps{
					Key:         "student-detail-drawer",
					Title:       locales.StudentDetailTitle(),
					Subtitle:    a.studentDetail.StudentNo,
					ScrollState: a.scrollState("drawer-student-detail"),
				}, func() {
					a.studentDetailBody(p)
				}, func() {
					ui.Row().Style(s.Width(s.Fill), s.Justify(s.End)).Children(func() {
						plainButton(locales.StudentCloseDetail()).OnClick(func() {
							a.studentDetailOpen = false
							a.selectedStudentID = 0
							a.bump()
						})
					})
				}, func() {
					a.selectedStudentID = 0
					a.bump()
				})
			}
		})
	})
}

func studentColumns(t ui.Theme) []ui.TableColumn {
	return []ui.TableColumn{
		{Title: locales.ColumnStudentNo(), Width: tableColWidth(t.Space(24), locales.ColumnStudentNo(), "20260001", 0), Frozen: true},
		{Title: locales.ColumnName(), Width: tableColWidth(t.Space(28), locales.ColumnName(), "欧阳同学", 0), Frozen: true},
		{Title: locales.ColumnClass(), Width: tableColWidth(t.Space(24), locales.ColumnClass(), "高三(12)班", 0)},
		{Title: locales.ColumnTrack(), Width: tableColWidth(t.Space(24), locales.ColumnTrack(), locales.TrackPhysics(), 0)},
		{Title: locales.ColumnStatus(), Width: tableColWidth(t.Space(28), locales.ColumnStatus(), locales.StudentStatusTransferred(), 0)},
		{Title: locales.ColumnStudentTotal(), Width: 0, Align: s.End},
	}
}

func (a *app) studentFilters(p uiPalette, filterRev *ui.Signal[uint64]) {
	t := p.theme
	ui.Row().Style(s.Width(s.Fill), s.MinHeight(controlHeight(t)), s.Wrap(true), s.Align(s.Center), s.Gap(t.Space(2))).Children(func() {
		ui.Column().Style(s.MinWidth(240), s.MaxWidth(360), s.Grow(1), s.Gap(0)).Children(func() {
			searchField(&a.dataQuery, locales.DataSearchStudents(), locales.SearchStudentsPlaceholder(), func() {
				a.studentPage = 0
				a.selectedStudentID = 0
				a.studentDetailOpen = false
				a.reloadStudents(context.Background())
				filterRev.Update(func(n uint64) uint64 { return n + 1 })
			})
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
		selectField("students-class", &nextClass, labels, locales.DataFilterClass(), func() {
			for index, label := range labels {
				if label == nextClass {
					a.dataClassFilter = ids[index]
					break
				}
			}
			a.studentPage = 0
			a.selectedStudentID = 0
			a.reloadStudents(context.Background())
			a.bump()
		}).Style(s.Width(t.Space(40)))
		trackLabels := a.trackLabels()
		chosenTrack := trackLabels[0]
		for index, track := range a.tracks {
			if track.Key == a.dataTrackFilter {
				chosenTrack = trackLabels[index+1]
				break
			}
		}
		nextTrack := chosenTrack
		selectField("students-track", &nextTrack, trackLabels, locales.DataFilterTrack(), func() {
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
			a.bump()
		}).Style(s.Width(t.Space(32)))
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
		selectField("students-status", &nextStatus, statusLabels, locales.DataFilterStatus(), func() {
			for index, label := range statusLabels {
				if label == nextStatus {
					a.dataStatusFilter = statusCodes[index]
					break
				}
			}
			a.studentPage = 0
			a.selectedStudentID = 0
			a.reloadStudents(context.Background())
			a.bump()
		}).Style(s.Width(t.Space(40)))
		ui.Spacer()
		ui.Text(func() string {
			filterRev.Get()
			return pluralCount(a.studentsTotal, locales.DataStudentCountOne(), locales.DataStudentCount())
		}).Style(s.FontSize(captionSize(t)), s.TextColor(p.muted), s.FontFeatures("tnum"), s.NoShrink(true))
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

func (a *app) studentPanel(p uiPalette) {
	t := p.theme
	student := a.studentDetail
	panel(p).Style(s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0), s.Padding(t.Space(4)), s.Gap(t.Space(3))).
		Role(ui.RoleComplementary).Label(locales.StudentDetailTitle()).
		Children(func() {
			detailInspectorHeader(p, locales.StudentDetailTitle(), student.StudentNo, func() {
				a.studentDetailOpen = false
				a.selectedStudentID = 0
				a.bump()
			})
			rule()
			panelScroll(p, "student-detail-scroll", a.scrollState("student-detail"), func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space(3))).Children(func() {
					a.studentDetailBody(p)
				})
			})
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.End)).Children(func() {
				plainButton(locales.StudentCloseDetail()).OnClick(func() {
					a.studentDetailOpen = false
					a.selectedStudentID = 0
					a.bump()
				})
			})
		})
}

func (a *app) studentDetailBody(p uiPalette) {
	t := p.theme
	student := a.studentDetail
	ui.Text(student.Name).Style(s.FontSize(sectionSize(t)), s.FontWeight(600), s.SingleLine(true)).Tooltip(student.Name)
	a.detailRow(p, locales.ColumnClass(), student.ClassName)
	a.detailRow(p, locales.ColumnTrack(), a.trackName(student.Track, student.Track))
	a.detailRow(p, locales.ColumnStatus(), a.statusName(student.Status))
	if student.TotalScore != nil {
		a.detailRow(p, locales.ColumnTotal(), formatScore(*student.TotalScore))
	}
	rule()
	ui.Text(locales.StudentTeachingGroups()).Style(s.FontSize(captionSize(t)), s.TextColor(p.muted))
	if len(student.TeachingGroups) == 0 {
		ui.Text(locales.StudentNoGroups()).Style(s.FontSize(bodySize(t)), s.TextColor(p.muted), s.Pretty(true))
	}
	for _, group := range student.TeachingGroups {
		parts := strings.SplitN(group, ":", 2)
		label := group
		if len(parts) == 2 {
			label = fmt.Sprintf(locales.LabelQualifier(), a.subjectName(parts[0], parts[0]), parts[1])
		}
		ui.Text(label).Style(s.FontSize(bodySize(t)))
	}
	rule()
	ui.Text(locales.StudentSource()).Style(s.FontSize(captionSize(t)), s.TextColor(p.muted))
	ui.Text(a.studentSource(student)).Style(s.FontSize(bodySize(t)), s.TextColor(p.inkSecondary), s.Pretty(true)).Selectable()
}

func (a *app) detailRow(p uiPalette, label, value string) {
	t := p.theme
	shown := dashOr(value)
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(t.Space(2))).Children(func() {
		ui.Text(label).Style(s.FontSize(captionSize(t)), s.TextColor(p.muted), s.Width(t.Space(30)), s.NoShrink(true), s.SingleLine(true)).Tooltip(label)
		attrs := []s.Attr{s.FontSize(bodySize(t)), s.Grow(1), s.Shrink(1), s.MinWidth(0), s.SingleLine(true)}
		if strings.TrimSpace(value) == "" {
			attrs = append(attrs, s.TextColor(p.muted))
		}
		text := ui.Text(shown).Style(attrs...)
		if strings.TrimSpace(value) != "" {
			text.Tooltip(value)
		}
	})
}

// summaryMetricRow 渲染左右对齐的弹性键值汇总行：左侧标签按剩余宽度自适应，右侧数值不收缩且等宽对齐，避免窄列截断长标签。
func (a *app) summaryMetricRow(p uiPalette, label, value string) {
	t := p.theme
	shown := dashOr(value)
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(t.Space(3))).Children(func() {
		ui.Text(label).Style(s.FontSize(bodySize(t)), s.TextColor(p.inkSecondary), s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Pretty(true))
		textColor := p.ink
		if strings.TrimSpace(value) == "" {
			textColor = p.muted
		}
		ui.Text(shown).Style(s.FontSize(bodySize(t)), s.FontWeight(600), s.FontFeatures("tnum"), s.TextColor(textColor), s.NoShrink(true), s.SingleLine(true))
	})
}

func (a *app) detailPathRow(p uiPalette, label, path string) {
	t := p.theme
	shown := dashOr(path)
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(t.Space(2))).Children(func() {
		ui.Text(label).Style(s.FontSize(captionSize(t)), s.TextColor(p.muted), s.Width(t.Space(30)), s.NoShrink(true), s.SingleLine(true)).Tooltip(label)
		attrs := []s.Attr{s.FontSize(bodySize(t)), s.Grow(1), s.Shrink(1), s.MinWidth(0), s.SingleLine(true)}
		if strings.TrimSpace(path) == "" {
			attrs = append(attrs, s.TextColor(p.muted))
		}
		text := ui.Text(shown).Style(attrs...).TruncateMiddle()
		if strings.TrimSpace(path) != "" {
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

func (a *app) facultyPage(p uiPalette) {
	t := p.theme
	filterRev := ui.NewSignal[uint64](0)
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Gap(t.Space(4))).Children(func() {
		pageHeading(p, locales.NavFaculty(), "", func() {
			teacherButton := plainButton(locales.ImportTeachers())
			teacherButton.Disabled(a.dataBusy || !a.stageEditable())
			teacherButton.OnClick(func() {
				a.openDataImport(importer.KindTeachers, 0, 0)
			})
			button := labelledButton(locales.ImportAssignments(), iconImports, false)
			button.Disabled(a.dataBusy || !a.stageEditable())
			button.OnClick(func() {
				a.openDataImport(importer.KindAssignments, 0, 0)
			})
		})
		if !a.dataStageReady() {
			a.noStageState(p, iconFaculty)
			return
		}
		if !a.stageEditable() {
			notice(p, noticeInfo, locales.StageReadOnly())
		}
		if a.dataError != "" {
			notice(p, noticeDanger, a.dataError)
		}
		delayedBusy(a.dataBusy, func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(t.Space(2))).Children(func() {
				ui.Spinner().Label(locales.ImportBusy())
				ui.Text(locales.ImportBusy()).Style(s.FontSize(bodySize(t)), s.TextColor(p.muted))
			})
		})
		if a.dataMessage != "" {
			notice(p, noticeSuccess, a.dataMessage)
		}
		ui.Row().Children(func() {
			segmentedField(&a.facultyTab,
				[]string{locales.FacultyTabTeachers(), locales.FacultyTabAssignments()},
				locales.FacultyViewLabel(), a.bump)
		})
		a.facultyFilters(p, filterRev)
		ui.Dynamic(func() {
			filterRev.Get()
			if a.facultyTab == 1 {
				a.teachingGroupTable(p, locales.FacultyAssignmentsTitle())
				return
			}
			if len(a.teachers) == 0 {
				if strings.TrimSpace(a.teacherQuery) != "" {
					emptyState(p, iconFaculty, locales.FilterEmptyTitle(), locales.FilterEmptyHint(), func() {
						plainButton(locales.ClearFilters()).OnClick(func() {
							a.teacherQuery = ""
							a.reloadDataPages(context.Background())
							a.bump()
						})
					})
					return
				}
				emptyState(p, iconFaculty, locales.FacultyEmpty(), locales.FacultyEmptyHint(), func() {
					btn := labelledButton(locales.ImportAssignments(), iconImports, true)
					btn.Disabled(a.dataBusy || !a.stageEditable())
					btn.OnClick(func() {
						a.openDataImport(importer.KindAssignments, 0, 0)
					})
				})
				return
			}
			columns := []ui.TableColumn{
				{Title: locales.ColumnName(), Width: tableColWidth(t.Space(24), locales.ColumnName(), "欧阳老师", 0), Frozen: true},
				{Title: locales.TeacherNo(), Width: tableColWidth(t.Space(18), locales.TeacherNo(), "T2026001", 0)},
				{Title: locales.TeacherSubject(), Width: tableColWidth(t.Space(18), locales.TeacherSubject(), "思想政治", 0)},
				{Title: locales.TeacherGroups(), Width: 0, Align: s.End},
				{Title: locales.TeacherAssignments(), Width: 0, Align: s.End},
				{Title: locales.ColumnSource(), Width: tableColWidth(t.Space(28), locales.ColumnSource(), "Sheet1 #999", 0)},
			}
			ui.Table(a.teachers, func(teacher store.DataTeacher) int64 { return teacher.ID }, columns, func(teacher store.DataTeacher, col int) {
				switch col {
				case 0:
					cellText(p, teacher.Name)
				case 1:
					mutedCellText(p, teacher.TeacherNo).Style(s.FontFeatures("tnum"))
				case 2:
					cellText(p, a.subjectName(teacher.Subject, teacher.Subject))
				case 3:
					ui.Text(formatInt(teacher.Groups)).Style(s.FontFeatures("tnum"))
				case 4:
					ui.Text(formatInt(teacher.Assignments)).Style(s.FontFeatures("tnum"))
				case 5:
					mutedCellText(p, dataSourceLabel(teacher.ImportRunID, teacher.SourceSheet, teacher.SourceRow))
				}
			}).RowHeight(tableRowHeight(t)).KeepScrollbars(true).Label(locales.NavFaculty()).
				Style(s.Grow(1), s.Shrink(1), s.MinHeight(0), s.Width(s.Fill), s.Height(s.Fill))
		})
	})
}

func (a *app) facultyFilters(p uiPalette, filterRev *ui.Signal[uint64]) {
	t := p.theme
	ui.Row().Style(s.Width(s.Fill), s.MinHeight(controlHeight(t)), s.Wrap(true), s.Align(s.Center), s.Gap(t.Space(2))).Children(func() {
		ui.Column().Style(s.MinWidth(240), s.MaxWidth(360), s.Grow(1)).Children(func() {
			if a.facultyTab == 1 {
				searchField(&a.groupQuery, locales.DataSearchGroups(), "", func() {
					a.reloadDataPages(context.Background())
					filterRev.Update(func(n uint64) uint64 { return n + 1 })
				})
				return
			}
			searchField(&a.teacherQuery, locales.DataSearchFaculty(), "", func() {
				a.reloadDataPages(context.Background())
				filterRev.Update(func(n uint64) uint64 { return n + 1 })
			})
		})
		ui.Spacer()
		ui.Text(func() string {
			filterRev.Get()
			if a.facultyTab == 1 {
				return pluralCount(len(a.teachingGroups), locales.DataRecordCountOne(), locales.DataRecordCount())
			}
			return pluralCount(len(a.teachers), locales.DataRecordCountOne(), locales.DataRecordCount())
		}).Style(s.FontSize(captionSize(t)), s.TextColor(p.muted), s.FontFeatures("tnum"), s.NoShrink(true))
	})
}

func (a *app) teachingGroupTable(p uiPalette, label string) {
	if len(a.teachingGroups) == 0 {
		if strings.TrimSpace(a.groupQuery) != "" {
			emptyState(p, iconGroups, locales.FilterEmptyTitle(), locales.FilterEmptyHint(), func() {
				plainButton(locales.ClearFilters()).OnClick(func() {
					a.groupQuery = ""
					a.reloadDataPages(context.Background())
					a.bump()
				})
			})
			return
		}
		emptyState(p, iconGroups, locales.GroupsEmpty(), locales.GroupsEmptyHint(), func() {
			btn := labelledButton(locales.ImportAssignments(), iconImports, true)
			btn.Disabled(a.dataBusy || !a.stageEditable())
			btn.OnClick(func() {
				a.openDataImport(importer.KindAssignments, 0, 0)
			})
		})
		return
	}
	a.groupTableWith(p, label, a.teachingGroups)
}

func (a *app) groupsPage(p uiPalette) {
	t := p.theme
	filterRev := ui.NewSignal[uint64](0)
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Gap(t.Space(4))).Children(func() {
		pageHeading(p, locales.NavGroups(), "", nil)
		if !a.dataStageReady() {
			a.noStageState(p, iconGroups)
			return
		}
		if a.dataError != "" {
			notice(p, noticeDanger, a.dataError)
		}
		delayedBusy(a.dataBusy, func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(t.Space(2))).Children(func() {
				ui.Spinner().Label(locales.ImportBusy())
				ui.Text(locales.ImportBusy()).Style(s.FontSize(bodySize(t)), s.TextColor(p.muted))
			})
		})
		if a.dataMessage != "" {
			notice(p, noticeSuccess, a.dataMessage)
		}
		if len(a.teachingGroups) == 0 && strings.TrimSpace(a.groupQuery) == "" {
			emptyState(p, iconGroups, locales.GroupsEmpty(), locales.GroupsEmptyHint(), func() {
				btn := labelledButton(locales.ImportAssignments(), iconImports, true)
				btn.Disabled(a.dataBusy || !a.stageEditable())
				btn.OnClick(func() {
					a.openDataImport(importer.KindAssignments, 0, 0)
				})
			})
			return
		}
		a.groupFilters(p, filterRev)
		ui.Dynamic(func() {
			filterRev.Get()
			groups := a.visibleTeachingGroups()
			if len(groups) == 0 {
				emptyState(p, iconGroups, locales.FilterEmptyTitle(), locales.FilterEmptyHint(), func() {
					plainButton(locales.ClearFilters()).OnClick(func() {
						a.groupQuery = ""
						a.groupSubjectFilter = ""
						a.reloadDataPages(context.Background())
						a.bump()
					})
				})
				return
			}
			ui.Row().Style(s.Align(s.Center)).Children(func() {
				ui.Text(pluralCount(len(groups), locales.GroupsCountOne(), locales.GroupsCount())).
					Style(s.FontSize(bodySize(t)), s.TextColor(p.muted), s.FontFeatures("tnum"))
			})
			a.groupTableWith(p, locales.NavGroups(), groups)
		})
	})
}

func (a *app) groupFilters(p uiPalette, filterRev *ui.Signal[uint64]) {
	t := p.theme
	ui.Row().Style(s.Width(s.Fill), s.MinHeight(controlHeight(t)), s.Wrap(true), s.Align(s.Center), s.Gap(t.Space(2))).Children(func() {
		ui.Column().Style(s.MinWidth(240), s.MaxWidth(360), s.Grow(1)).Children(func() {
			searchField(&a.groupQuery, locales.DataSearchGroups(), "", func() {
				a.reloadDataPages(context.Background())
				filterRev.Update(func(n uint64) uint64 { return n + 1 })
			})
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
		selectField("groups-subject", &next, labels, locales.DataFilterSubject(), func() {
			for index, label := range labels {
				if label == next {
					a.groupSubjectFilter = codes[index]
					a.bump()
					break
				}
			}
		}).Style(s.Width(t.Space(40)))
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

func (a *app) groupTableWith(p uiPalette, label string, groups []store.DataTeachingGroup) {
	t := p.theme
	columns := []ui.TableColumn{
		{Title: locales.GroupSubject(), Width: tableColWidth(t.Space(18), locales.GroupSubject(), "思想政治", 0), Frozen: true},
		{Title: locales.GroupName(), Width: tableColWidth(t.Space(20), locales.GroupName(), "高三(12)班", 0), Frozen: true},
		{Title: locales.GroupClasses(), Width: 0},
		{Title: locales.GroupTeachers(), Width: 0},
		{Title: locales.GroupStudents(), Width: tableColWidth(t.Space(18), locales.GroupStudents(), "1,000", 0), Align: s.End},
		{Title: locales.ColumnSource(), Width: tableColWidth(t.Space(28), locales.ColumnSource(), "Sheet1 #999", 0)},
	}
	ui.Table(groups, func(group store.DataTeachingGroup) int64 { return group.ID }, columns, func(group store.DataTeachingGroup, col int) {
		switch col {
		case 0:
			cellText(p, a.subjectName(group.Subject, group.Subject))
		case 1:
			cellText(p, group.Name)
		case 2:
			mutedCellText(p, group.ClassNames)
		case 3:
			mutedCellText(p, group.Teachers)
		case 4:
			ui.Text(formatInt(group.Students)).Style(s.FontFeatures("tnum"))
		case 5:
			mutedCellText(p, dataSourceLabel(group.ImportRunID, group.SourceSheet, group.SourceRow))
		}
	}).RowHeight(tableRowHeight(t)).KeepScrollbars(true).Label(label).
		Style(s.Grow(1), s.Shrink(1), s.MinHeight(0), s.Width(s.Fill), s.Height(s.Fill))
}

func (a *app) baselinePage(p uiPalette) {
	t := p.theme
	filterRev := ui.NewSignal[uint64](0)
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Gap(t.Space(4))).Children(func() {
		pageHeading(p, locales.NavBaseline(), "", func() {
			button := labelledButton(locales.ImportBaselines(), iconImports, false)
			button.Disabled(a.dataBusy || !a.stageEditable())
			button.OnClick(func() {
				a.openDataImport(importer.KindBaselines, 0, 0)
			})
		})
		if !a.dataStageReady() {
			a.noStageState(p, iconBaseline)
			return
		}
		if !a.stageEditable() {
			notice(p, noticeInfo, locales.StageReadOnly())
		}
		if a.dataError != "" {
			notice(p, noticeDanger, a.dataError)
		}
		delayedBusy(a.dataBusy, func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(t.Space(2))).Children(func() {
				ui.Spinner().Label(locales.ImportBusy())
				ui.Text(locales.ImportBusy()).Style(s.FontSize(bodySize(t)), s.TextColor(p.muted))
			})
		})
		if a.dataMessage != "" {
			notice(p, noticeSuccess, a.dataMessage)
		}
		a.baselineFilters(p, filterRev)
		ui.Dynamic(func() {
			filterRev.Get()
			if len(a.baselines) == 0 {
				if strings.TrimSpace(a.baselineQuery) != "" || a.baselineClassFilter != 0 {
					emptyState(p, iconBaseline, locales.FilterEmptyTitle(), locales.FilterEmptyHint(), func() {
						plainButton(locales.ClearFilters()).OnClick(func() {
							a.baselineQuery = ""
							a.baselineClassFilter = 0
							a.reloadDataPages(context.Background())
							a.bump()
						})
					})
					return
				}
				emptyState(p, iconBaseline, locales.BaselineEmpty(), locales.BaselineEmptyHint(), func() {
					btn := labelledButton(locales.ImportBaselines(), iconImports, true)
					btn.Disabled(a.dataBusy || !a.stageEditable())
					btn.OnClick(func() {
						a.openDataImport(importer.KindBaselines, 0, 0)
					})
				})
				return
			}
			columns := []ui.TableColumn{
				{Title: locales.ColumnClass(), Width: tableColWidth(t.Space(18), locales.ColumnClass(), "高三(12)班", 0), Frozen: true},
				{Title: locales.BaselineSubject(), Width: tableColWidth(t.Space(20), locales.BaselineSubject(), "思想政治", 0), Frozen: true},
				{Title: locales.BaselineAverage(), Width: 0, Align: s.End},
				{Title: locales.BaselineCount(), Width: tableColWidth(t.Space(18), locales.BaselineCount(), "1,000", 0), Align: s.End},
				{Title: locales.BaselineRatio(), Width: tableColWidth(t.Space(18), locales.BaselineRatio(), "1.0000", 0), Align: s.End},
				{Title: locales.BaselineSet(), Width: 0},
				{Title: locales.ColumnSource(), Width: tableColWidth(t.Space(28), locales.ColumnSource(), "Sheet1 #999", 0)},
			}
			ui.Table(a.baselines, func(item store.BaselineRow) string {
				return fmt.Sprintf("%s:%s:%s", item.ClassName, item.Subject, item.SetName)
			}, columns, func(item store.BaselineRow, col int) {
				switch col {
				case 0:
					cellText(p, item.ClassName)
				case 1:
					cellText(p, a.subjectName(item.Subject, item.Subject))
				case 2:
					ui.Text(formatScore(item.Average)).Style(s.FontFeatures("tnum"))
				case 3:
					ui.Text(formatInt(item.Count)).Style(s.FontFeatures("tnum"))
				case 4:
					ui.Text(formatBaselineRatio(item.Ratio)).Style(s.FontFeatures("tnum"))
				case 5:
					mutedCellText(p, item.SetName)
				case 6:
					mutedCellText(p, dataSourceLabel(item.ImportRunID, item.SourceSheet, item.SourceRow))
				}
			}).RowHeight(tableRowHeight(t)).KeepScrollbars(true).Label(locales.NavBaseline()).
				Style(s.Grow(1), s.Shrink(1), s.MinHeight(0), s.Width(s.Fill), s.Height(s.Fill))
		})
	})
}

func (a *app) baselineFilters(p uiPalette, filterRev *ui.Signal[uint64]) {
	t := p.theme
	ui.Row().Style(s.Width(s.Fill), s.MinHeight(controlHeight(t)), s.Wrap(true), s.Align(s.Center), s.Gap(t.Space(2))).Children(func() {
		ui.Column().Style(s.MinWidth(240), s.MaxWidth(360), s.Grow(1)).Children(func() {
			searchField(&a.baselineQuery, locales.DataSearchBaseline(), locales.SearchBaselinesPlaceholder(), func() {
				a.reloadDataPages(context.Background())
				filterRev.Update(func(n uint64) uint64 { return n + 1 })
			})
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
		selectField("baseline-class", &next, labels, locales.DataFilterClass(), func() {
			for index, label := range labels {
				if label == next {
					a.baselineClassFilter = ids[index]
					a.reloadDataPages(context.Background())
					a.bump()
					break
				}
			}
		}).Style(s.Width(t.Space(40)))
		ui.Spacer()
		ui.Text(func() string {
			filterRev.Get()
			return pluralCount(len(a.baselines), locales.DataRecordCountOne(), locales.DataRecordCount())
		}).Style(s.FontSize(captionSize(t)), s.TextColor(p.muted), s.FontFeatures("tnum"), s.NoShrink(true))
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
