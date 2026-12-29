package main

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"sync"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"tally/internal/updater"
	"tally/locales"
)

//go:embed mygo.json
var embeddedMyGoConfig []byte

//go:embed resources/icon.png
var embeddedAppIconPNG []byte

type embeddedBuildConfig struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Updates struct {
		PublicKey string `json:"publicKey"`
		GitHub    string `json:"github"`
	} `json:"updates"`
}

var (
	buildMetaOnce sync.Once
	buildMetaVal  embeddedBuildConfig
	appIconOnce   sync.Once
	appIconBmp    *ui.Bitmap
)

func appIconBitmap() *ui.Bitmap {
	appIconOnce.Do(func() {
		if bmp, err := ui.DecodeBitmapScaled(embeddedAppIconPNG, 128); err == nil {
			appIconBmp = bmp
		}
	})
	return appIconBmp
}

func appBuildMeta() embeddedBuildConfig {
	buildMetaOnce.Do(func() {
		_ = json.Unmarshal(embeddedMyGoConfig, &buildMetaVal)
	})
	return buildMetaVal
}

func currentAppVersion() string {
	if v := strings.TrimPrefix(strings.TrimSpace(mygo.App.Version()), "v"); v != "" {
		return v
	}
	if v := strings.TrimPrefix(strings.TrimSpace(appBuildMeta().Version), "v"); v != "" {
		return v
	}
	return "0.0.0"
}

func (a *app) initUpdater() {
	if a.updaterMgr != nil {
		a.updateSnapshot = a.updaterMgr.Snapshot()
		return
	}
	meta := appBuildMeta()
	prefsPath := ""
	if a.dataDir != "" {
		prefsPath = filepath.Join(a.dataDir, "update_settings.json")
	}
	cacheDir := ""
	if dir, err := mygo.App.Path(mygo.PathCache); err == nil && dir != "" {
		cacheDir = filepath.Join(dir, "updates")
	} else if a.dataDir != "" {
		cacheDir = filepath.Join(a.dataDir, "update-cache")
	}

	var mgr *updater.Manager
	src := updater.NewSource(updater.SourceConfig{
		Repo:      meta.Updates.GitHub,
		PublicKey: meta.Updates.PublicKey,
		CacheDir:  cacheDir,
		Channel: func() string {
			if mgr == nil {
				return updater.ChannelAuto
			}
			return mgr.Channel()
		},
	})
	mgr = updater.NewManager(updater.ManagerConfig{
		CurrentVersion: currentAppVersion(),
		PrefsPath:      prefsPath,
		Source:         src,
		Now:            a.nowValue,
		OnChange:       a.handleUpdateSnapshot,
	})
	a.updaterMgr = mgr
	a.updateSnapshot = mgr.Snapshot()
}

func (a *app) startUpdater() {
	if a.updaterMgr != nil {
		a.updaterMgr.Start()
	}
}

func (a *app) stopUpdater() {
	if a.updaterMgr != nil {
		a.updaterMgr.Stop()
	}
}

func (a *app) currentUpdateSnapshot() updater.Snapshot {
	if a.updaterMgr != nil {
		return a.updaterMgr.Snapshot()
	}
	if a.updateSnapshot.CurrentVersion != "" {
		return a.updateSnapshot
	}
	return updater.Snapshot{
		Phase:          updater.PhaseDisabled,
		CurrentVersion: currentAppVersion(),
		Enabled:        false,
		AutoCheck:      true,
		Channel:        updater.ChannelAuto,
	}
}

func (a *app) handleUpdateSnapshot(snap updater.Snapshot) {
	apply := func() {
		a.updateSnapshot = snap
		if snap.Phase == updater.PhaseReadyToInstall && snap.Version != "" && a.updateNotifiedVersion != snap.Version {
			a.updateNotifiedVersion = snap.Version
			if a.mainCtx != nil {
				ver := snap.Version
				a.mainCtx.AddToast(ui.Toast{
					Title:  fmt.Sprintf(locales.AboutReadyToastTitle(), "v"+ver),
					Action: locales.AboutReadyToastAction(),
					OnAction: func() {
						a.openSettingsAt("about")
					},
				})
			}
		}
		a.bump()
		a.bumpSettings()
	}
	switch {
	case a.mainCtx != nil || a.win != nil:
		a.postMain(apply)
	case a.settingsCtx != nil || a.settingsWin != nil:
		a.postSettings(apply)
	default:
		apply()
	}
}

func (a *app) toggleAutoCheckUpdates(enabled bool) {
	if a.updaterMgr == nil {
		a.updateSnapshot.AutoCheck = enabled
		a.invalidateSettings()
		return
	}
	if err := a.updaterMgr.SetAutoCheck(enabled); err != nil {
		a.aboutError = fmt.Sprintf(locales.AboutSettingsSaveFailed(), err)
	} else {
		a.aboutError = ""
		a.updateSnapshot = a.updaterMgr.Snapshot()
	}
	a.invalidateSettings()
}

func (a *app) setUpdateChannel(channel string) {
	if a.updaterMgr == nil {
		a.updateSnapshot.Channel = updater.NormalizeChannel(channel)
		a.invalidateSettings()
		return
	}
	if err := a.updaterMgr.SetChannel(channel); err != nil {
		a.aboutError = fmt.Sprintf(locales.AboutSettingsSaveFailed(), err)
	} else {
		a.aboutError = ""
		a.updateSnapshot = a.updaterMgr.Snapshot()
	}
	a.invalidateSettings()
}

func (a *app) checkForUpdatesNow() {
	a.aboutError = ""
	if a.updaterMgr != nil {
		a.updaterMgr.CheckManual()
		a.updateSnapshot = a.updaterMgr.Snapshot()
	}
	a.invalidateSettings()
}

func (a *app) downloadUpdateNow() {
	a.aboutError = ""
	if a.updaterMgr != nil {
		a.updaterMgr.DownloadAvailable()
		a.updateSnapshot = a.updaterMgr.Snapshot()
	}
	a.invalidateSettings()
}

func (a *app) cancelUpdateOp() {
	if a.updaterMgr != nil {
		a.updaterMgr.Cancel()
		a.updateSnapshot = a.updaterMgr.Snapshot()
	}
	a.invalidateSettings()
}

func (a *app) skipAvailableUpdate() {
	if a.updaterMgr == nil {
		return
	}
	if err := a.updaterMgr.SkipCurrentAvailable(); err != nil {
		a.aboutError = fmt.Sprintf(locales.AboutSettingsSaveFailed(), err)
	} else {
		a.aboutError = ""
		a.updateSnapshot = a.updaterMgr.Snapshot()
	}
	a.bump()
	a.invalidateSettings()
}

func (a *app) requestInstallUpdate() {
	if a.hasUnsavedChanges() || a.settingsDirty() {
		a.aboutError = locales.AboutUnsavedBeforeInstall()
		a.invalidateSettings()
		return
	}
	a.aboutError = ""
	a.aboutInstallConfirmOpen = true
	a.invalidateSettings()
}

func (a *app) confirmInstallUpdate() {
	a.aboutInstallConfirmOpen = false
	a.aboutError = ""
	if a.updaterMgr != nil {
		a.updaterMgr.InstallReady()
		a.updateSnapshot = a.updaterMgr.Snapshot()
	}
	a.bump()
	a.invalidateSettings()
}

func (a *app) aboutInstallConfirmDialog(p uiPalette) {
	t := p.theme
	snap := a.currentUpdateSnapshot()
	verLabel := "v" + snap.Version
	modal(&a.aboutInstallConfirmOpen, modalProps{
		Key:        "about-install-confirm",
		Title:      fmt.Sprintf(locales.AboutInstallConfirmTitle(), verLabel),
		Width:      modalWidthCompact,
		CancelText: locales.AboutCancel(),
		OkText:     locales.AboutInstallAndRestart(),
		OnOk: func() {
			a.confirmInstallUpdate()
		},
		OnClose: func() {
			a.invalidateSettings()
		},
	}, func() {
		ui.Text(locales.AboutInstallConfirmBody()).Style(
			s.FontSize(bodySize(t)),
			s.LineHeight(1.5),
			s.TextColor(p.muted),
			s.Pretty(true),
		)
	})
}

func (a *app) settingsAboutSection(p uiPalette) {
	t := p.theme
	snap := a.currentUpdateSnapshot()
	verText := fmt.Sprintf(locales.AboutVersionLabel(), "v"+snap.CurrentVersion)

	ui.Column().Style(s.Width(s.Fill), s.MaxWidth(t.Space(170)), s.Gap(spaceLG(t))).Children(func() {
		// 应用标识与版本号卡片
		formGroup(p, "", "", nil, func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(spaceMD(t))).Children(func() {
				if iconBmp := appIconBitmap(); iconBmp != nil {
					ui.Image(iconBmp).Fit(ui.Contain).Label(locales.AppTitle()).Style(
						s.Width(48), s.Height(48), s.NoShrink(true),
					)
				} else {
					ui.Box().Style(
						s.Width(48), s.Height(48), s.NoShrink(true),
						s.Radius(uiRadiusLG), s.Background(p.accentSoft),
						s.Align(s.Center), s.Justify(s.Center),
					).Children(func() {
						ui.Icon(iconMark).Style(s.Width(iconSizeMD), s.Height(iconSizeMD), s.TextColor(p.accent))
					})
				}
				ui.Column().Style(s.Grow(1), s.Shrink(1), s.MinWidth(0), s.Gap(spaceXS(t))).Children(func() {
					ui.Row().Style(s.Align(s.Center), s.Gap(spaceSM(t)), s.Wrap(true)).Children(func() {
						ui.Text(locales.AppTitle()).Style(
							s.FontSize(sectionSize(t)), s.FontWeight(s.Semibold),
							s.TextColor(p.ink), s.SingleLine(true),
						)
						if !snap.Enabled {
							badge(p, locales.AboutDevBuild(), toneNeutral)
						}
					})
					ui.Text(verText).Style(
						s.FontSize(bodySize(t)), s.TextColor(p.muted),
						s.FontFeatures("tnum"), s.SingleLine(true),
					).Selectable()
				})
			})
		})

		// 软件更新状态与偏好卡片
		formGroup(p, locales.AboutUpdateTitle(), "", func() {
			a.aboutUpdateHeaderAction(snap)
		}, func() {
			a.aboutUpdateStatusBody(p, snap)

			rule()

			autoCheck := snap.AutoCheck
			formFieldItem(p, locales.AboutAutoCheckLabel(), locales.AboutAutoCheckDesc(), true, func() {
				bareSwitchField(&autoCheck, locales.AboutAutoCheckLabel(), func() {
					a.toggleAutoCheckUpdates(autoCheck)
				}).Key("about-auto-check-switch")
			})

			channels := []string{updater.ChannelAuto, updater.ChannelMirror, updater.ChannelGitHub}
			channelLabels := []string{
				locales.AboutChannelAuto(),
				locales.AboutChannelMirror(),
				locales.AboutChannelGitHub(),
			}
			chosen := 0
			for i, ch := range channels {
				if ch == updater.NormalizeChannel(snap.Channel) {
					chosen = i
					break
				}
			}
			next := chosen
			formFieldItem(p, locales.AboutChannelLabel(), "", false, func() {
				ui.Row().Style(s.Align(s.Center)).Children(func() {
					segmentedField(&next, channelLabels, locales.AboutChannelLabel(), func() {
						if next >= 0 && next < len(channels) {
							a.setUpdateChannel(channels[next])
						}
					}).Key("about-update-channel")
				})
			})
		})

		if a.aboutError != "" {
			notice(p, noticeDanger, a.aboutError)
		}
	})
}

func (a *app) aboutUpdateHeaderAction(snap updater.Snapshot) {
	switch snap.Phase {
	case updater.PhaseDisabled, updater.PhaseInstalling:
		return
	case updater.PhaseChecking, updater.PhaseDownloading:
		plainButton(locales.AboutCancel()).Key("about-cancel-update").OnClick(func() {
			a.cancelUpdateOp()
		})
	case updater.PhaseAvailable:
		plainButton(locales.AboutSkipVersion()).Key("about-skip-version").OnClick(func() {
			a.skipAvailableUpdate()
		})
		primaryButton(locales.AboutDownloadUpdate()).Key("about-download-update").OnClick(func() {
			a.downloadUpdateNow()
		})
	case updater.PhaseReadyToInstall:
		plainButton(locales.AboutSkipVersion()).Key("about-skip-version").OnClick(func() {
			a.skipAvailableUpdate()
		})
		primaryButton(locales.AboutInstallAndRestart()).Key("about-install-restart").OnClick(func() {
			a.requestInstallUpdate()
		})
	case updater.PhaseError:
		primaryButton(locales.AboutRetry()).Key("about-retry-update").OnClick(func() {
			a.checkForUpdatesNow()
		})
	default:
		primaryButton(locales.AboutCheckUpdates()).Key("about-check-updates").OnClick(func() {
			a.checkForUpdatesNow()
		})
	}
}

func (a *app) aboutUpdateMetaItems(p uiPalette, snap updater.Snapshot) {
	t := p.theme
	latest := strings.TrimPrefix(strings.TrimSpace(snap.LatestVersion), "v")
	if latest == "" {
		latest = strings.TrimPrefix(strings.TrimSpace(snap.Version), "v")
	}
	if latest == "" && snap.Phase == updater.PhaseUpToDate {
		latest = strings.TrimPrefix(strings.TrimSpace(snap.CurrentVersion), "v")
	}
	hasLatest := latest != ""
	hasTime := !snap.LastCheckAt.IsZero()
	if !hasLatest && !hasTime {
		return
	}
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(spaceMD(t)), s.Wrap(true)).Children(func() {
		if hasLatest {
			ui.Text(fmt.Sprintf(locales.AboutLatestVersion(), "v"+latest)).Style(
				s.FontSize(captionSize(t)), s.TextColor(p.muted), s.FontFeatures("tnum"),
			)
		}
		if hasTime {
			ui.Text(fmt.Sprintf(locales.AboutLastChecked(), formatTime(snap.LastCheckAt))).Style(
				s.FontSize(captionSize(t)), s.TextColor(p.muted), s.FontFeatures("tnum"),
			)
		}
	})
}

func (a *app) aboutUpdateStatusBody(p uiPalette, snap updater.Snapshot) {
	t := p.theme
	switch snap.Phase {
	case updater.PhaseDisabled:
		notice(p, noticeInfo, locales.AboutUpdateDisabled())
	case updater.PhaseIdle:
		ui.Column().Style(s.Width(s.Fill), s.Gap(spaceSM(t))).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(spaceSM(t)), s.Wrap(true)).Children(func() {
				badge(p, locales.AboutNotChecked(), toneNeutral)
			})
			a.aboutUpdateMetaItems(p, snap)
		})
	case updater.PhaseChecking:
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(spaceSM(t))).Children(func() {
			ui.Spinner().Label(locales.AboutChecking())
			ui.Text(locales.AboutChecking()).Style(s.FontSize(bodySize(t)), s.TextColor(p.muted))
		})
	case updater.PhaseUpToDate:
		ui.Column().Style(s.Width(s.Fill), s.Gap(spaceSM(t))).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(spaceSM(t)), s.Wrap(true)).Children(func() {
				badge(p, locales.AboutUpToDate(), toneSuccess)
			})
			a.aboutUpdateMetaItems(p, snap)
		})
	case updater.PhaseAvailable:
		ui.Column().Style(s.Width(s.Fill), s.Gap(spaceSM(t))).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(spaceSM(t)), s.Wrap(true)).Children(func() {
				badge(p, fmt.Sprintf(locales.AboutUpdateAvailable(), "v"+snap.Version), toneAccent)
				if !snap.ReleaseDate.IsZero() {
					ui.Text(fmt.Sprintf(locales.AboutReleaseDate(), snap.ReleaseDate.Local().Format("2006-01-02"))).Style(
						s.FontSize(captionSize(t)), s.TextColor(p.muted), s.FontFeatures("tnum"),
					)
				}
			})
			a.aboutUpdateMetaItems(p, snap)
			a.aboutReleaseNotesBlock(p, snap.Notes)
		})
	case updater.PhaseDownloading:
		ratio := 0.0
		pct := 0
		if snap.Total > 0 {
			ratio = float64(snap.Downloaded) / float64(snap.Total)
			if ratio < 0 {
				ratio = 0
			}
			if ratio > 1 {
				ratio = 1
			}
			pct = int(ratio * 100)
		}
		ui.Column().Style(s.Width(s.Fill), s.Gap(spaceSM(t))).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(spaceSM(t)), s.Wrap(true)).Children(func() {
				ui.Text(fmt.Sprintf(locales.AboutDownloading(), "v"+snap.Version)).Style(
					s.FontSize(bodySize(t)), s.FontWeight(s.Medium), s.TextColor(p.ink),
				)
				if snap.IsDelta {
					badge(p, locales.AboutDeltaTag(), toneNeutral)
				}
				ui.Spacer()
				if snap.Total > 0 {
					ui.Text(fmt.Sprintf(locales.AboutDownloadProgress(), formatBytes(snap.Downloaded), formatBytes(snap.Total), pct)).Style(
						s.FontSize(captionSize(t)), s.TextColor(p.muted), s.FontFeatures("tnum"),
					)
				}
			})
			ui.ProgressBar(ratio).Label(fmt.Sprintf(locales.AboutDownloading(), "v"+snap.Version)).Style(
				s.Width(s.Fill), s.Height(t.Space(2)), s.Radius(uiRadiusSM),
			)
			a.aboutUpdateMetaItems(p, snap)
			a.aboutReleaseNotesBlock(p, snap.Notes)
		})
	case updater.PhaseReadyToInstall:
		ui.Column().Style(s.Width(s.Fill), s.Gap(spaceSM(t))).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(spaceSM(t)), s.Wrap(true)).Children(func() {
				badge(p, fmt.Sprintf(locales.AboutReadyToInstall(), "v"+snap.Version), toneAccent)
				if snap.IsDelta {
					badge(p, locales.AboutDeltaTag(), toneNeutral)
				}
				if !snap.ReleaseDate.IsZero() {
					ui.Text(fmt.Sprintf(locales.AboutReleaseDate(), snap.ReleaseDate.Local().Format("2006-01-02"))).Style(
						s.FontSize(captionSize(t)), s.TextColor(p.muted), s.FontFeatures("tnum"),
					)
				}
			})
			a.aboutUpdateMetaItems(p, snap)
			ui.Text(locales.AboutReadyHint()).Style(
				s.FontSize(bodySize(t)), s.TextColor(p.muted), s.Pretty(true),
			)
			a.aboutReleaseNotesBlock(p, snap.Notes)
		})
	case updater.PhaseInstalling:
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(spaceSM(t))).Children(func() {
			ui.Spinner().Label(locales.AboutInstalling())
			ui.Text(locales.AboutInstalling()).Style(s.FontSize(bodySize(t)), s.TextColor(p.ink))
		})
	case updater.PhaseError:
		ui.Column().Style(s.Width(s.Fill), s.Gap(spaceSM(t))).Children(func() {
			notice(p, noticeDanger, dashOr(snap.ErrorMessage))
			a.aboutUpdateMetaItems(p, snap)
		})
	}
}

func (a *app) aboutReleaseNotesBlock(p uiPalette, notes string) {
	trimmed := strings.TrimSpace(notes)
	if trimmed == "" {
		return
	}
	t := p.theme
	ui.Column().Style(
		s.Width(s.Fill), s.Padding(spaceMD(t)), s.Gap(spaceSM(t)),
		s.Radius(uiRadiusMD), s.Background(p.canvas),
		s.BorderWidth(1), s.BorderColor(p.border),
	).Children(func() {
		ui.Text(locales.AboutReleaseNotes()).Style(
			s.FontSize(captionSize(t)), s.FontWeight(s.Medium), s.TextColor(p.muted),
		)
		a.aboutMarkdownOpts.Theme = &markdown.Theme{
			FontSize: bodySize(t),
		}
		markdown.View(trimmed, &a.aboutMarkdownOpts)
	})
}
