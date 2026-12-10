package main

import (
	"context"
	"fmt"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/glass"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"tally/internal/school"
	"tally/internal/store"
	"tally/locales"
)

// settingsSidebarWidth 是设置窗口左侧分类的宽度。
const settingsSidebarWidth = 236

// openSettings 打开设置窗口；已打开时把它带到前台。
func (a *app) openSettings() {
	if a.win == nil {
		a.page = pageOverview
		a.settingsPageID = "school"
		a.bump()
		return
	}
	if a.settingsWin != nil {
		a.settingsWin.Show()
		a.settingsWin.Focus()
		a.bumpSettings()
		return
	}
	a.settingsPageID = "school"
	a.sofficeDraft = a.sofficePath
	a.refreshSofficeStatus()
	if !a.syncLoaded && a.store != nil {
		if cfg, err := a.store.GetSyncSettings(context.Background()); err == nil {
			a.syncSettings = cfg
		}
		a.loadSyncSecrets()
		a.syncLoaded = true
	}
	a.syncBaseline = a.syncSettings
	a.syncBaselineSet = true
	a.syncWebDAVPassBase = a.syncWebDAVPassword
	a.syncPkgPassBase = a.syncPackagePassword
	a.settingsWin = mygo.NewWindow(mygo.WindowOptions{
		Title:                locales.NavSettings(),
		Width:                800,
		Height:               620,
		MinWidth:             640,
		MinHeight:            440,
		TitleBarStyle:        mygo.TitleBarHidden,
		TitleBarHeight:       int(topStripHeight),
		TrafficLightPosition: &mygo.Point{X: 20, Y: 20},
		StateKey:             "tally-settings",
		DisableMinimize:      true,
		AutoHideMenuBar:      true,
		Content:              ui.View(a.settingsView),
	})
	a.settingsWin.OnClose(func(e *mygo.CloseEvent) {
		if a.settingsDirty() {
			e.PreventDefault()
			a.settingsPendingClose = true
			a.settingsPendingTab = ""
			a.settingsGuardOpen = true
			a.invalidateSettings()
		}
	})
	a.settingsWin.OnClosed(func() {
		a.settingsWin = nil
	})
}

func (a *app) settingsWindow() *mygo.Window {
	return a.settingsWin
}

func (a *app) settingsDirty() bool {
	if len(a.subjectDrafts) == len(a.subjects) {
		for i := range a.subjectDrafts {
			if a.subjectDrafts[i] != a.subjects[i] {
				return true
			}
		}
	}
	if len(a.trackDrafts) == len(a.tracks) {
		for i := range a.trackDrafts {
			if a.trackDrafts[i] != a.tracks[i] {
				return true
			}
		}
	}
	if strings.TrimSpace(a.sofficeDraft) != strings.TrimSpace(a.sofficePath) {
		return true
	}
	if a.syncLoaded && !a.syncBaselineSet {
		a.syncBaseline = a.syncSettings
		a.syncWebDAVPassBase = a.syncWebDAVPassword
		a.syncPkgPassBase = a.syncPackagePassword
		a.syncBaselineSet = true
	}
	if a.syncLoaded && a.syncBaselineSet {
		if a.syncSettings.WebDAVURL != a.syncBaseline.WebDAVURL ||
			a.syncSettings.Username != a.syncBaseline.Username ||
			a.syncSettings.RemoteDir != a.syncBaseline.RemoteDir ||
			a.syncSettings.DeviceName != a.syncBaseline.DeviceName ||
			a.syncSettings.EncryptEnabled != a.syncBaseline.EncryptEnabled ||
			a.syncWebDAVPassword != a.syncWebDAVPassBase ||
			a.syncPackagePassword != a.syncPkgPassBase {
			return true
		}
	}
	return false
}

func (a *app) switchSettingsTab(nextID string) {
	if nextID == "" || nextID == a.settingsPageID {
		return
	}
	if a.settingsDirty() {
		a.settingsPendingTab = nextID
		a.settingsPendingClose = false
		a.settingsGuardOpen = true
		a.invalidateSettings()
		return
	}
	a.settingsPageID = nextID
	a.invalidateSettings()
}

func (a *app) discardSettingsChanges() {
	if len(a.subjects) > 0 {
		a.subjectDrafts = append([]store.Subject(nil), a.subjects...)
	}
	if len(a.tracks) > 0 {
		a.trackDrafts = append([]store.Track(nil), a.tracks...)
	}
	a.sofficeDraft = a.sofficePath
	a.refreshSofficeStatus()
	if a.syncLoaded && !a.syncBaselineSet {
		a.syncBaseline = a.syncSettings
		a.syncWebDAVPassBase = a.syncWebDAVPassword
		a.syncPkgPassBase = a.syncPackagePassword
		a.syncBaselineSet = true
	}
	if a.syncLoaded && a.syncBaselineSet {
		a.syncSettings = a.syncBaseline
		a.syncWebDAVPassword = a.syncWebDAVPassBase
		a.syncPackagePassword = a.syncPkgPassBase
	}
	a.settingsError = ""
	a.syncError = ""
}

func (a *app) saveCurrentSettingsTab() bool {
	switch a.settingsPageID {
	case "subjects":
		a.saveSchoolSettings()
		return a.settingsError == ""
	case "data":
		a.saveSofficePath()
		return a.settingsError == ""
	case "sync":
		a.saveSyncSettings()
		return a.syncError == ""
	default:
		a.saveSchoolSettings()
		if a.settingsError != "" {
			return false
		}
		if strings.TrimSpace(a.sofficeDraft) != strings.TrimSpace(a.sofficePath) {
			a.saveSofficePath()
			if a.settingsError != "" {
				return false
			}
		}
		if a.syncLoaded && (a.syncSettings != a.syncBaseline || a.syncWebDAVPassword != a.syncWebDAVPassBase || a.syncPackagePassword != a.syncPkgPassBase) {
			a.saveSyncSettings()
			if a.syncError != "" {
				return false
			}
		}
		return true
	}
}

func (a *app) settingsUnsavedGuard(p uiPalette) {
	if !a.settingsGuardOpen {
		return
	}
	unsavedGuardModal(p, "settings-unsaved", &a.settingsGuardOpen,
		locales.SettingsUnsavedTitle(), locales.SettingsUnsavedBody(), func(act unsavedGuardAction) {
			switch act {
			case unsavedGuardStay:
				a.settingsPendingTab = ""
				a.settingsPendingClose = false
			case unsavedGuardDiscard:
				a.discardSettingsChanges()
				a.applyPendingSettingsAction()
			case unsavedGuardSave:
				if a.saveCurrentSettingsTab() {
					a.applyPendingSettingsAction()
				} else {
					a.settingsPendingTab = ""
					a.settingsPendingClose = false
				}
			default:
				a.settingsPendingTab = ""
				a.settingsPendingClose = false
			}
			a.invalidateSettings()
		})
}

func (a *app) applyPendingSettingsAction() {
	tab := a.settingsPendingTab
	closeWin := a.settingsPendingClose
	a.settingsPendingTab = ""
	a.settingsPendingClose = false
	if closeWin && a.settingsWin != nil {
		a.settingsWin.Close()
		return
	}
	if tab != "" {
		a.settingsPageID = tab
	}
}

func (a *app) settingsView() {
	a.ensureSignals()
	applyNativeTheme()
	c := ui.Current()
	a.settingsCtx = c
	ui.OnCleanup(func() {
		if a.settingsCtx == c {
			a.settingsCtx = nil
		}
	})
	ui.Watch(a.settingsRev.Get, func(_, _ uint64) {
		if a.settingsToast != "" {
			msg := a.settingsToast
			a.settingsToast = ""
			c.AddToast(ui.Toast{Title: msg})
		}
	})
	ui.Dynamic(func() {
		a.settingsRev.Get()
		_ = c.Locale()
		_ = c.Preferences()
		_ = c.Size().Get()
		_ = c.TitleBar().Get()
		a.renderSettingsShell()
	})
}

func (a *app) renderSettingsShell() {
	c := ui.Current()
	if a.syncLoaded && !a.syncBaselineSet {
		a.syncBaseline = a.syncSettings
		a.syncWebDAVPassBase = a.syncWebDAVPassword
		a.syncPkgPassBase = a.syncPackagePassword
		a.syncBaselineSet = true
	}
	p := uiPaletteFor()
	t := p.theme
	pages := a.settingsPages()
	current := pages[0]
	currentIdx := 0
	for idx, item := range pages {
		if item.id == a.settingsPageID {
			current = item
			currentIdx = idx
		}
	}
	winW := c.Size().Peek().Width
	narrow := winW > 0 && winW < 700
	tb := c.TitleBar().Peek()
	top := t.Space(4)
	if tb.Left > 0 {
		top = max(tb.Height, topNavBarHeight) + 4
	}
	if narrow {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(p.canvas)).Children(func() {
			ui.Row().Style(
				s.Width(s.Fill), s.Height(topStrip()), s.NoShrink(true),
				s.Background(p.canvas), s.Padding(0, t.Space(5)), s.Align(s.Center),
			).DragWindow().Children(func() {
				ui.Text(current.title).Style(
					s.FontSize(bodySize(t)), s.FontWeight(s.Semibold),
					s.SingleLine(true), s.MinWidth(0), s.Shrink(1),
				).Tooltip(current.title)
			})
			labels := make([]string, len(pages))
			for i, item := range pages {
				labels[i] = item.navTitle
			}
			nextIdx := currentIdx
			ui.Row().Style(s.Width(s.Fill), s.Padding(t.Space(1), t.Space(5), t.Space(2), t.Space(5))).Children(func() {
				segmentedField(&nextIdx, labels, locales.NavSettings(), func() {
					if nextIdx >= 0 && nextIdx < len(pages) {
						a.switchSettingsTab(pages[nextIdx].id)
					}
				})
			})
			rule()
			ui.ScrollView().Style(
				s.Overflow(s.Clip), s.Grow(1), s.Shrink(1), s.MinHeight(0),
				s.Width(s.Fill), s.Padding(t.Space(4), t.Space(5), t.Space(6), t.Space(5)),
			).Children(func() {
				current.build(p)
			})
		})
	} else {
		ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Stretch), s.Background(p.canvas)).Children(func() {
			ui.Column().Style(
				s.Width(settingsSidebarWidth), s.NoShrink(true), s.Height(s.Fill),
				s.Padding(top, t.Space(3), t.Space(4), t.Space(3)), s.Gap(2),
			).Material(glass.Glass{Clarity: 0.2}).DragWindow().Children(func() {
				for _, item := range pages {
					item := item
					a.settingsNavItem(p, item, item.id == current.id)
				}
			})
			ui.Box().Style(s.Width(1), s.Height(s.Fill), s.Background(p.border), s.NoShrink(true))
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Height(s.Fill), s.Background(p.canvas)).Children(func() {
				ui.Row().Style(
					s.Width(s.Fill), s.Height(topStrip()), s.NoShrink(true),
					s.Background(p.canvas), s.Padding(0, t.Space(7)), s.Align(s.Center),
				).DragWindow().Children(func() {
					ui.Text(current.title).Style(
						s.FontSize(bodySize(t)), s.FontWeight(s.Semibold),
						s.SingleLine(true), s.MinWidth(0), s.Shrink(1),
					).Tooltip(current.title)
				})
				rule()
				ui.Box().Style(s.Grow(1), s.Shrink(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
					ui.ScrollView().Style(
						s.Overflow(s.Clip), s.Width(s.Fill), s.Height(s.Fill),
						s.Padding(t.Space(5), t.Space(7), t.Space(8), t.Space(7)),
					).Children(func() {
						current.build(p)
					})
					ui.Box().Style(
						s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Height(t.Space(5)),
					).Material(glass.ScrollEdge{})
				})
			})
		})
	}
	a.restoreDialog(p)
	a.syncConflictDialog(p)
	a.syncUploadConflictDialog(p)
	a.settingsUnsavedGuard(p)
}

type settingsPage struct {
	id       string
	navTitle string
	title    string
	icon     *ui.SVG
	build    func(p uiPalette)
}

func (a *app) settingsPages() []settingsPage {
	return []settingsPage{
		{"school", locales.SettingsNavSchoolShort(), locales.SettingsSchool(), iconSchool, a.settingsSchoolSection},
		{"subjects", locales.SettingsSubjects(), locales.SettingsSubjects(), iconSubjects, a.settingsSubjectsSection},
		{"data", locales.SettingsData(), locales.SettingsData(), iconDatabase, a.settingsDataSection},
		{"sync", locales.SettingsSync(), locales.SettingsSync(), iconSync, a.settingsSyncSection},
		{"appearance", locales.SettingsNavAppearanceShort(), locales.SettingsAppearance(), iconAppearance, a.settingsAppearanceSection},
	}
}

func (a *app) settingsNavItem(p uiPalette, item settingsPage, selected bool) {
	t := p.theme
	bgAttr := s.Of(s.Background(s.Transparent), s.Hover(s.Background(p.hover)), s.Pressed(s.Background(p.pressed)))
	iconColor := p.muted
	textColor := p.inkSecondary
	weight := s.Regular
	if selected {
		bgAttr = s.Of(s.Background(p.fill))
		iconColor = p.ink
		textColor = p.ink
		weight = s.Medium
	}
	ui.ButtonBase().Key(item.id).Label(item.navTitle).Tooltip(item.navTitle).Style(
		s.Height(36), s.Padding(0, 10), s.Gap(10), s.Radius(uiRadiusLG),
		s.Align(s.Center), s.Justify(s.Start), s.Cursor(s.CursorPointer),
		bgAttr,
	).FocusRing(false).OnClick(func() {
		a.switchSettingsTab(item.id)
	}).Children(func() {
		ui.Icon(item.icon).Style(s.Width(16), s.Height(16), s.TextColor(iconColor), s.NoShrink(true))
		ui.Text(item.navTitle).Style(
			s.FontSize(bodySize(t)), s.FontWeight(weight), s.TextColor(textColor),
			s.SingleLine(true), s.MinWidth(0), s.Shrink(1),
		).Tooltip(item.navTitle)
	})
}

func (a *app) settingsSchoolSection(p uiPalette) {
	t := p.theme
	ui.Column().Style(s.Width(s.Fill), s.MaxWidth(t.Space(170)), s.Gap(t.Space(5))).Children(func() {
		formGroup(p, "", "", nil, func() {
			formFieldItem(p, locales.SettingsAcademicYear(), locales.SettingsAcademicYearHint(), false, func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space(1))).Children(func() {
					a.academicYearSelect(p)
					ui.Text(locales.SettingsAcademicYearScopeHint()).Style(s.FontSize(captionSize(t)), s.TextColor(p.muted), s.Pretty(true))
				})
			})
		})
		if a.settingsError != "" {
			notice(p, noticeDanger, a.settingsError)
		}
	})
}

func (a *app) settingsSubjectsSection(p uiPalette) {
	t := p.theme
	ui.Column().Style(s.Width(s.Fill), s.MaxWidth(t.Space(170)), s.Gap(t.Space(5))).Children(func() {
		formGroup(p, locales.SettingsSubjects(), locales.SettingsSubjectsHint(), nil, func() {
			for index := range a.subjectDrafts {
				index := index
				subject := &a.subjectDrafts[index]
				ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space(2))).Children(func() {
					ui.Row().Style(s.Align(s.Center), s.Gap(t.Space(2))).Children(func() {
						ui.Text(a.subjectName(subject.Key, subject.Name)).Style(s.FontSize(bodySize(t)), s.FontWeight(s.Medium), s.TextColor(p.ink))
						if !subject.Assessed {
							badge(p, locales.SubjectNonAssessedBadge(), toneNeutral)
						}
					})
					ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(t.Space(2))).Children(func() {
						ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Align(s.Stretch)).Children(func() {
							textField(&subject.Name, locales.SubjectName(), "")
						})
						numberField(&subject.FullMark, 1, 300, 1, locales.SubjectFullMark()).
							Style(s.NoShrink(true))
						switchField(&subject.Enabled, locales.SubjectEnabled()).Style(s.NoShrink(true))
					})
				})
			}
		})
		formGroup(p, locales.SettingsTracks(), locales.SettingsTracksHint(), nil, func() {
			for index := range a.trackDrafts {
				index := index
				track := &a.trackDrafts[index]
				formFieldItem(p, a.trackName(track.Key, track.Name), "", false, func() {
					ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(t.Space(2))).Children(func() {
						ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Align(s.Stretch)).Children(func() {
							textField(&track.Name, locales.TrackName(), "")
						})
						switchField(&track.Enabled, locales.TrackEnabled()).Style(s.NoShrink(true))
					})
				})
			}
		})
		ui.Row().Children(func() {
			labelledButton(locales.SettingsSaveSchool(), nil, true).OnClick(func() {
				a.saveSchoolSettings()
				a.invalidateSettings()
			})
		})
		if a.settingsError != "" {
			notice(p, noticeDanger, a.settingsError)
		}
	})
}

func (a *app) settingsDataSection(p uiPalette) {
	t := p.theme
	ui.Column().Style(s.Width(s.Fill), s.MaxWidth(t.Space(170)), s.Gap(t.Space(4))).Children(func() {
		formGroup(p, "", "", nil, func() {
			formFieldItem(p, locales.SettingsDataDir(), "", false, func() {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(t.Space(2))).Children(func() {
					ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0)).Children(func() {
						a.settingsDataDirText(p)
					})
					if a.dataDir != "" {
						textButton(locales.SettingsOpenFolderBtn()).OnClick(func() {
							if err := mygo.Shell.OpenPath(a.dataDir); err != nil {
								a.settingsError = err.Error()
								a.invalidateSettings()
							}
						})
					}
				})
			})
		})
		items := make([]actionListItem, 0, len(a.backups))
		for _, backup := range a.backups {
			backup := backup
			items = append(items, actionListItem{
				Key:         backup.Name,
				Label:       formatTime(backup.CreatedAt),
				Description: formatBytes(backup.Size),
				Actions: func() {
					plainButton(locales.SettingsRestore()).OnClick(func() {
						a.restoreBackupName = backup.Name
						a.restoreOpen = true
						a.invalidateSettings()
					})
				},
			})
		}
		formGroup(p, locales.SettingsBackups(), "", func() {
			labelledButton(locales.SettingsBackupNow(), iconImports, false).OnClick(func() {
				a.backupNow()
			})
		}, func() {
			if len(items) == 0 {
				smallEmptyState(p, locales.SettingsBackupsEmpty())
				return
			}
			actionList(p, items, true, func(key string) {
				a.restoreBackupName = key
				a.restoreOpen = true
				a.invalidateSettings()
			})
		})
		formGroup(p, locales.SettingsSofficeTitle(), locales.SettingsSofficeDesc(), nil, func() {
			status := a.sofficeStatus
			statusTone := toneWarning
			badgeLabel := locales.SettingsSofficeNotFound()
			if status.Found {
				statusTone = toneSuccess
				badgeLabel = locales.ImportCenterChecklistReady()
			}
			statusText := a.sofficeStatusText()
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(t.Space(2))).Children(func() {
				badge(p, badgeLabel, statusTone)
				ui.Text(statusText).Style(
					s.FontSize(captionSize(t)), s.TextColor(p.inkSecondary),
					s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Pretty(true),
				).Selectable()
			})
			formFieldItem(p, locales.SettingsSofficePathLabel(), "", false, func() {
				ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Align(s.Center), s.Gap(t.Space(2))).Children(func() {
					ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(t.Space(32)), s.Align(s.Stretch)).Children(func() {
						textField(&a.sofficeDraft, locales.SettingsSofficePathLabel(), locales.SettingsSofficePathPlaceholder())
					})
					ui.Row().Style(s.NoShrink(true), s.Align(s.Center), s.Gap(t.Space(2))).Children(func() {
						plainButton(locales.SettingsSofficePick()).OnClick(func() {
							a.chooseSofficeExecutable()
						})
						plainButton(locales.SettingsSofficeTest()).OnClick(func() {
							a.refreshSofficeStatus()
							a.notifySettings(a.sofficeStatusText())
						})
						primaryButton(locales.Save()).OnClick(func() {
							a.saveSofficePath()
						})
					})
				})
			})
		})
		if a.settingsError != "" {
			notice(p, noticeDanger, a.settingsError)
		}
	})
}

func (a *app) settingsDataDirText(p uiPalette) {
	ui.Text(dashOr(a.dataDir)).Style(
		s.FontSize(captionSize(p.theme)), s.TextColor(p.muted),
		s.SingleLine(true), s.MinWidth(0),
	).Selectable().TruncateMiddle().Tooltip(a.dataDir)
}

func (a *app) sofficeStatusText() string {
	status := a.sofficeStatus
	if !status.Found {
		return locales.SettingsSofficeStatusMissing()
	}
	sourceLabel := locales.SettingsSofficeSourceAuto()
	switch status.Source {
	case "configured", "custom":
		sourceLabel = locales.SettingsSofficeSourceCustom()
	case "env":
		sourceLabel = locales.SettingsSofficeSourceEnv()
	}
	return fmt.Sprintf(locales.SettingsSofficeStatusReady(), sourceLabel, status.Path)
}

func (a *app) settingsAppearanceSection(p uiPalette) {
	t := p.theme
	ui.Column().Style(s.Width(s.Fill), s.MaxWidth(t.Space(170)), s.Gap(t.Space(5))).Children(func() {
		formGroup(p, "", "", nil, func() {
			formFieldItem(p, locales.LanguageLabel(), "", true, func() {
				a.languageSwitch()
			})
			formFieldItem(p, locales.AppearanceTitle(), "", true, func() {
				values := []string{
					store.AppearanceSystem, store.AppearanceLight, store.AppearanceDark,
				}
				labels := []string{
					locales.AppearanceSystem(), locales.AppearanceLight(), locales.AppearanceDark(),
				}
				chosen := 0
				for index, value := range values {
					if value == a.appearance {
						chosen = index
					}
				}
				next := chosen
				segmentedField(&next, labels, locales.AppearanceTitle(), func() {
					if next >= 0 && next < len(values) {
						a.setAppearance(values[next])
					}
				})
			})
		})
	})
}

// setAppearance 保存外观并立即应用。
func (a *app) setAppearance(value string) {
	a.appearance = value
	source := mygo.ThemeSystem
	switch value {
	case store.AppearanceLight:
		source = mygo.ThemeLight
	case store.AppearanceDark:
		source = mygo.ThemeDark
	}
	if a.win != nil {
		mygo.Theme.SetSource(source)
	}
	if a.store == nil {
		a.bump()
		a.invalidateSettings()
		return
	}
	if err := a.store.SetAppearance(context.Background(), value); err != nil {
		a.settingsError = err.Error()
		a.invalidateSettings()
		return
	}
	a.settingsError = ""
	a.bump()
	a.invalidateSettings()
}

func (a *app) invalidateSettings() {
	a.bumpSettings()
}

func (a *app) restoreDialog(p uiPalette) {
	label := a.restoreBackupName
	for _, b := range a.backups {
		if b.Name == a.restoreBackupName {
			label = fmt.Sprintf("%s (%s)", formatTime(b.CreatedAt), formatBytes(b.Size))
			break
		}
	}
	confirmDangerModal(p, "settings-restore", &a.restoreOpen, locales.SettingsRestoreTitle(),
		fmt.Sprintf(locales.BackupRestoreReadableBody(), label),
		locales.PlanCancel(), locales.SettingsRestore(), func() {
			name := a.restoreBackupName
			a.restoreBackup(name)
			a.invalidateSettings()
		}, a.invalidateSettings)
}

func (a *app) academicYearSelect(p uiPalette) {
	t := p.theme
	years := make([]int, 0, 7)
	for year := a.systemAcademicYear - 3; year <= a.systemAcademicYear+3; year++ {
		years = append(years, year)
	}
	labels := make([]string, 0, len(years))
	chosen := a.academicYearLabel(a.academicYearStart)
	for _, year := range years {
		labels = append(labels, a.academicYearLabel(year))
	}
	if !containsString(labels, chosen) {
		labels = append(labels, chosen)
	}
	next := chosen
	selectField("settings-academic-year", &next, labels, locales.SettingsAcademicYear(), func() {
		start, err := school.ParseAcademicYearStart(next)
		if err == nil {
			a.setAcademicYear(start)
			a.bump()
			a.invalidateSettings()
		}
	}).Style(s.Width(t.Space(56)))
}
