package main

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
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
	a.openSettingsAt("school")
}

// openSettingsAt 打开设置窗口并定位到指定分类页签。
func (a *app) openSettingsAt(pageID string) {
	if pageID == "" {
		pageID = "school"
	}
	if a.win == nil {
		a.page = pageOverview
		a.settingsPageID = pageID
		a.bump()
		return
	}
	if a.settingsWin != nil {
		a.switchSettingsTab(pageID)
		a.settingsWin.Show()
		a.settingsWin.Focus()
		a.bumpSettings()
		return
	}
	a.settingsPageID = pageID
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
	a.resetSettingsTransientModals()
	a.settingsWin = mygo.NewWindow(mygo.WindowOptions{
		Title:                locales.NavSettings(),
		Width:                800,
		Height:               680,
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
		a.resetSettingsTransientModals()
	})
}

// resetSettingsTransientModals 重置设置窗口内的临时子弹窗与未保存守卫状态。
func (a *app) resetSettingsTransientModals() {
	a.resetDBOpen = false
	a.restoreOpen = false
	a.importDBOpen = false
	a.settingsGuardOpen = false
	a.syncConflictOpen = false
	a.syncUploadConflictOpen = false
	a.aboutInstallConfirmOpen = false
	a.settingsPendingTab = ""
	a.settingsPendingClose = false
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

type settingsLayoutKey struct {
	narrow bool
	chrome shellChromeKey
}

func (a *app) normalizedSettingsPageID() string {
	pages := a.settingsPages()
	for _, item := range pages {
		if item.id == a.settingsPageID {
			return item.id
		}
	}
	return pages[0].id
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

	if a.syncLoaded && !a.syncBaselineSet {
		a.syncBaseline = a.syncSettings
		a.syncWebDAVPassBase = a.syncWebDAVPassword
		a.syncPkgPassBase = a.syncPackagePassword
		a.syncBaselineSet = true
	}

	layoutSig := ui.NewMemo(func() settingsLayoutKey {
		prefs := c.Preferences()
		tb := c.TitleBar().Get()
		winW := c.Size().Get().Width
		return settingsLayoutKey{
			narrow: winW > 0 && winW < 700,
			chrome: shellChromeKey{
				locale:       c.Locale(),
				textScale:    prefs.TextScale,
				highContrast: prefs.HighContrast,
				tbHeight:     tb.Height,
				tbLeft:       tb.Left,
				tbRight:      tb.Right,
			},
		}
	})
	activeID := ui.NewMemo(func() string {
		a.settingsRev.Get()
		return a.normalizedSettingsPageID()
	})
	titleSig := ui.NewMemo(func() string {
		id := activeID.Get()
		_ = c.Locale()
		for _, item := range a.settingsPages() {
			if item.id == id {
				return item.title
			}
		}
		return a.settingsPages()[0].title
	})

	ui.DynamicOn(layoutSig.Get, func(lk settingsLayoutKey) {
		a.renderSettingsChrome(lk, activeID, titleSig)
	})

	mountModalSlot(func() bool { return a.restoreOpen }, a.settingsRev, a.restoreDialog)
	mountModalSlot(func() bool { return a.importDBOpen }, a.settingsRev, a.importDBDialog)
	mountModalSlot(func() bool { return a.resetDBOpen }, a.settingsRev, a.resetDBDialog)
	mountModalSlot(func() bool { return a.syncConflictOpen }, a.settingsRev, a.syncConflictDialog)
	mountModalSlot(func() bool { return a.syncUploadConflictOpen }, a.settingsRev, a.syncUploadConflictDialog)
	mountModalSlot(func() bool { return a.aboutInstallConfirmOpen }, a.settingsRev, a.aboutInstallConfirmDialog)
	mountModalSlot(func() bool { return a.settingsGuardOpen }, a.settingsRev, a.settingsUnsavedGuard)
}

func (a *app) renderSettingsChrome(lk settingsLayoutKey, activeID *ui.Memo[string], titleSig *ui.Memo[string]) {
	c := ui.Current()
	p := uiPaletteFor()
	t := p.theme
	pages := a.settingsPages()
	top := t.Space(4)
	if lk.chrome.tbLeft > 0 {
		top = max(lk.chrome.tbHeight, topNavBarHeight) + 4
	}
	renderContentPane := func(pad s.Attr) {
		ui.Box().Style(s.Grow(1), s.Shrink(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
			ui.DynamicOn(activeID.Get, func(pageID string) {
				ui.Box().Style(
					s.Width(s.Fill), s.Height(s.Fill),
				).Children(func() {
					ui.ScrollView().Key("settings-scroll-"+pageID).KeepScrollbars(true).TrackScroll(a.scrollState("settings-"+pageID)).Style(
						s.Width(s.Fill), s.Height(s.Fill), pad,
					).Children(func() {
						ui.Dynamic(func() {
							a.settingsRev.Get()
							_ = c.Locale()
							_ = c.Preferences()
							if a.syncLoaded && !a.syncBaselineSet {
								a.syncBaseline = a.syncSettings
								a.syncWebDAVPassBase = a.syncWebDAVPassword
								a.syncPkgPassBase = a.syncPackagePassword
								a.syncBaselineSet = true
							}
							curP := uiPaletteFor()
							for _, item := range a.settingsPages() {
								if item.id == pageID {
									item.build(curP)
									return
								}
							}
							a.settingsPages()[0].build(curP)
						})
					})
				})
			})
		})
	}
	if lk.narrow {
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(p.canvas)).Children(func() {
			ui.Row().Style(
				s.Width(s.Fill), s.Height(topStrip()), s.NoShrink(true),
				s.Background(p.panel), s.Padding(0, spaceLG(t)), s.Align(s.Center),
			).DragWindow().Children(func() {
				ui.Text(titleSig).Style(
					s.FontSize(sectionSize(t)), s.FontWeight(s.Semibold),
					s.SingleLine(true), s.MinWidth(0), s.Shrink(1),
				).Tooltip(titleSig)
			})
			labels := make([]string, len(pages))
			for i, item := range pages {
				labels[i] = item.navTitle
			}
			ui.Row().Style(s.Width(s.Fill), s.Padding(spaceSM(t), spaceLG(t))).Children(func() {
				ui.Dynamic(func() {
					curID := activeID.Get()
					nextIdx := 0
					for idx, item := range pages {
						if item.id == curID {
							nextIdx = idx
							break
						}
					}
					segmentedField(&nextIdx, labels, locales.NavSettings(), func() {
						if nextIdx >= 0 && nextIdx < len(pages) {
							a.switchSettingsTab(pages[nextIdx].id)
						}
					})
				})
			})
			rule()
			renderContentPane(s.Padding(spaceLG(t), spaceLG(t), spaceXL(t), spaceLG(t)))
		})
		return
	}
	ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Stretch), s.Background(p.canvas)).Children(func() {
		ui.Column().Style(
			s.Width(settingsSidebarWidth), s.NoShrink(true), s.Height(s.Fill),
			s.Padding(top, spaceMD(t), spaceLG(t), spaceMD(t)), s.Gap(spaceXS(t)),
			s.Background(p.panel),
		).DragWindow().Children(func() {
			for _, item := range pages {
				item := item
				a.settingsNavItem(p, item, activeID)
			}
		})
		ui.Box().Style(s.Width(1), s.Height(s.Fill), s.Background(p.border), s.NoShrink(true))
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Height(s.Fill), s.Background(p.canvas)).Children(func() {
			ui.Row().Style(
				s.Width(s.Fill), s.Height(topStrip()), s.NoShrink(true),
				s.Background(p.panel), s.Padding(0, spaceXL(t)), s.Align(s.Center),
			).DragWindow().Children(func() {
				ui.Text(titleSig).Style(
					s.FontSize(sectionSize(t)), s.FontWeight(s.Semibold),
					s.SingleLine(true), s.MinWidth(0), s.Shrink(1),
				).Tooltip(titleSig)
			})
			rule()
			renderContentPane(s.Padding(spaceLG(t), spaceXL(t), space2XL(t), spaceXL(t)))
		})
	})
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
		{"about", locales.SettingsAbout(), locales.SettingsAbout(), iconInfo, a.settingsAboutSection},
	}
}

func (a *app) settingsNavItem(p uiPalette, item settingsPage, activeID *ui.Memo[string]) {
	t := p.theme
	isSelected := func() bool {
		return activeID.Get() == item.id
	}
	ui.ButtonBase().Key(item.id).Label(item.navTitle).Tooltip(item.navTitle).Style(
		a.sidebarItemStyle(p, s.Of(s.Padding(0, spaceMD(t)), s.Gap(spaceSM(t)), s.Justify(s.Start)), isSelected),
	).FocusRing(false).OnClick(func() {
		a.switchSettingsTab(item.id)
	}).Children(func() {
		ui.Icon(item.icon).Style(
			s.Width(16), s.Height(16), s.NoShrink(true),
			s.TextColor(func() s.Color {
				if isSelected() {
					return p.accent
				}
				return p.muted
			}),
		)
		ui.Text(item.navTitle).Style(
			s.FontSize(bodySize(t)),
			s.FontWeight(func() s.Weight {
				if isSelected() {
					return s.Medium
				}
				return s.Regular
			}),
			s.TextColor(func() s.Color {
				if isSelected() {
					return p.accent
				}
				return p.ink
			}),
			s.SingleLine(true), s.MinWidth(0), s.Shrink(1),
		).Tooltip(item.navTitle)
	})
}

func (a *app) settingsSchoolSection(p uiPalette) {
	t := p.theme
	ui.Column().Style(s.Width(s.Fill), s.MaxWidth(t.Space(170)), s.Gap(spaceLG(t))).Children(func() {
		formGroup(p, "", "", nil, func() {
			formFieldItem(p, locales.SettingsAcademicYear(), "", false, func() {
				a.academicYearSelect(p)
			})
		})
		if a.settingsError != "" {
			notice(p, noticeDanger, a.settingsError)
		}
	})
}

func (a *app) settingsSubjectsSection(p uiPalette) {
	t := p.theme
	ui.Column().Style(s.Width(s.Fill), s.MaxWidth(t.Space(170)), s.Gap(spaceLG(t))).Children(func() {
		formGroup(p, "", "", nil, func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(0)).Dividers(s.Rule{Width: 1, Color: p.border}).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(spaceMD(t)), s.Padding(0, 0, spaceSM(t), 0)).Children(func() {
					ui.Text(locales.ColumnSubject()).Style(s.Width(t.Space(34)), s.NoShrink(true), s.FontSize(captionSize(t)), s.FontWeight(s.Medium), s.TextColor(p.muted), s.SingleLine(true))
					ui.Text(locales.SubjectName()).Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.FontSize(captionSize(t)), s.FontWeight(s.Medium), s.TextColor(p.muted), s.SingleLine(true))
					ui.Text(locales.SubjectFullMark()).Style(s.Width(t.Space(32)), s.NoShrink(true), s.FontSize(captionSize(t)), s.FontWeight(s.Medium), s.TextColor(p.muted), s.SingleLine(true))
					ui.Text(locales.SubjectEnabled()).Style(s.Width(t.Space(11)), s.NoShrink(true), s.FontSize(captionSize(t)), s.FontWeight(s.Medium), s.TextColor(p.muted), s.TextAlign(s.End), s.SingleLine(true))
				})
				for index := range a.subjectDrafts {
					index := index
					subject := &a.subjectDrafts[index]
					ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(spaceMD(t)), s.Padding(spaceSM(t), 0)).Children(func() {
						ui.Row().Style(s.Width(t.Space(34)), s.NoShrink(true), s.Align(s.Center), s.Gap(spaceSM(t))).Children(func() {
							ui.Text(a.subjectName(subject.Key, subject.Name)).Style(s.FontSize(bodySize(t)), s.FontWeight(s.Medium), s.TextColor(p.ink), s.SingleLine(true))
							if !subject.HasExam {
								badge(p, locales.SubjectNonExamBadge(), toneNeutral)
							} else if !subject.Assessed {
								badge(p, locales.SubjectScoreOnlyBadge(), toneNeutral)
							}
						})
						ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Align(s.Stretch)).Children(func() {
							textField(&subject.Name, locales.SubjectName(), "")
						})
						if subject.HasExam {
							numberField(&subject.FullMark, 1, 300, 1, locales.SubjectFullMark()).
								Style(s.Width(t.Space(32)), s.NoShrink(true))
						} else {
							ui.Box().Style(s.Width(t.Space(32)), s.NoShrink(true))
						}
						bareSwitchField(&subject.Enabled, locales.SubjectEnabled()).Style(s.NoShrink(true))
					})
				}
			})
		})
		formGroup(p, locales.SettingsTracks(), "", nil, func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(0)).Dividers(s.Rule{Width: 1, Color: p.border}).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(spaceMD(t)), s.Padding(0, 0, spaceSM(t), 0)).Children(func() {
					ui.Text(locales.ColumnTrack()).Style(s.Width(t.Space(34)), s.NoShrink(true), s.FontSize(captionSize(t)), s.FontWeight(s.Medium), s.TextColor(p.muted), s.SingleLine(true))
					ui.Text(locales.TrackName()).Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.FontSize(captionSize(t)), s.FontWeight(s.Medium), s.TextColor(p.muted), s.SingleLine(true))
					ui.Text(locales.TrackEnabled()).Style(s.Width(t.Space(11)), s.NoShrink(true), s.FontSize(captionSize(t)), s.FontWeight(s.Medium), s.TextColor(p.muted), s.TextAlign(s.End), s.SingleLine(true))
				})
				for index := range a.trackDrafts {
					index := index
					track := &a.trackDrafts[index]
					ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(spaceMD(t)), s.Padding(spaceSM(t), 0)).Children(func() {
						ui.Text(a.trackName(track.Key, track.Name)).Style(
							s.Width(t.Space(34)), s.NoShrink(true),
							s.FontSize(bodySize(t)), s.FontWeight(s.Medium), s.TextColor(p.ink), s.SingleLine(true),
						)
						ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Align(s.Stretch)).Children(func() {
							textField(&track.Name, locales.TrackName(), "")
						})
						bareSwitchField(&track.Enabled, locales.TrackEnabled()).Style(s.NoShrink(true))
					})
				}
			})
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
	ui.Column().Style(s.Width(s.Fill), s.MaxWidth(t.Space(170)), s.Gap(spaceLG(t))).Children(func() {
		formGroup(p, locales.SettingsDataDir(), "", func() {
			if a.dataDir != "" {
				plainButton(locales.SettingsOpenFolderBtn()).OnClick(func() {
					if err := mygo.Shell.OpenPath(a.dataDir); err != nil {
						a.settingsError = err.Error()
						a.invalidateSettings()
					}
				})
			}
		}, func() {
			a.settingsDataDirText(p)
			ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Align(s.Center), s.Gap(spaceSM(t))).Children(func() {
				labelledButton(locales.SettingsExportDB(), iconExport, false).Key("settings-export-db").OnClick(func() {
					a.exportDatabaseDialog()
				})
				labelledButton(locales.SettingsImportDB(), iconImports, false).Key("settings-import-db").OnClick(func() {
					a.importDatabaseDialog()
				})
				ui.Spacer()
				dangerButton(locales.SettingsResetDB()).Key("settings-reset-db").OnClick(func() {
					a.resetDBOpen = true
					a.invalidateSettings()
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
		formGroup(p, locales.SettingsSofficeTitle(), "", func() {
			plainButton(locales.SettingsSofficeTest()).OnClick(func() {
				a.refreshSofficeStatus()
				a.notifySettings(a.sofficeStatusText())
			})
			primaryButton(locales.Save()).OnClick(func() {
				a.saveSofficePath()
			})
		}, func() {
			status := a.sofficeStatus
			statusTone := toneWarning
			badgeLabel := locales.SettingsSofficeNotFound()
			if status.Found {
				statusTone = toneSuccess
				badgeLabel = locales.ImportCenterChecklistReady()
			}
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(t.Space(2))).Children(func() {
				badge(p, badgeLabel, statusTone)
				if status.Found {
					ui.Text(status.Path).Style(
						s.FontSize(captionSize(t)), s.TextColor(p.muted),
						s.Grow(1), s.Shrink(1), s.MinWidth(0), s.SingleLine(true),
					).Selectable().TruncateMiddle().Tooltip(status.Path)
				}
			})
			formFieldItem(p, locales.SettingsSofficePathLabel(), "", false, func() {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(t.Space(2))).Children(func() {
					ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Align(s.Stretch)).Children(func() {
						textField(&a.sofficeDraft, locales.SettingsSofficePathLabel(), locales.SettingsSofficePathPlaceholder())
					})
					plainButton(locales.SettingsSofficePick()).Style(s.NoShrink(true)).OnClick(func() {
						a.chooseSofficeExecutable()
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
	ui.Column().Style(s.Width(s.Fill), s.MaxWidth(t.Space(170)), s.Gap(spaceLG(t))).Children(func() {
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

func (a *app) importDBDialog(p uiPalette) {
	confirmDangerModal(p, "settings-import-db-confirm", &a.importDBOpen, locales.SettingsImportDBConfirmTitle(),
		fmt.Sprintf(locales.SettingsImportDBConfirmBody(), filepath.Base(a.importDBPath)),
		locales.PlanCancel(), locales.SettingsImportDB(), func() {
			a.confirmImportDatabase()
			a.invalidateSettings()
		}, a.invalidateSettings)
}

func (a *app) resetDBDialog(p uiPalette) {
	confirmDangerModal(p, "settings-reset-db-confirm", &a.resetDBOpen, locales.SettingsResetDBConfirmTitle(),
		locales.SettingsResetDBConfirmBody(),
		locales.PlanCancel(), locales.SettingsResetDB(), func() {
			a.confirmResetDatabase()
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
