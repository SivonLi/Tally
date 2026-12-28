package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/sqlite"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"tally/internal/store"
	syncpkg "tally/internal/sync"
	"tally/locales"
)

type secretStore interface {
	Get(key string) ([]byte, error)
	Set(key string, value []byte) error
	Delete(key string) error
}

type systemSecrets struct{}

func (systemSecrets) Get(key string) ([]byte, error) {
	return mygo.Secrets.Get(key)
}

func (systemSecrets) Set(key string, value []byte) error {
	return mygo.Secrets.Set(key, value)
}

func (systemSecrets) Delete(key string) error {
	return mygo.Secrets.Delete(key)
}

type memorySecrets struct {
	mu sync.RWMutex
	m  map[string][]byte
}

func newMemorySecrets() *memorySecrets {
	return &memorySecrets{m: make(map[string][]byte)}
}

func (m *memorySecrets) Get(key string) ([]byte, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if val, ok := m.m[key]; ok {
		return val, nil
	}
	return nil, mygo.ErrSecretNotFound
}

func (m *memorySecrets) Set(key string, value []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.m == nil {
		m.m = make(map[string][]byte)
	}
	m.m[key] = value
	return nil
}

func (m *memorySecrets) Delete(key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.m == nil {
		return mygo.ErrSecretNotFound
	}
	if _, ok := m.m[key]; !ok {
		return mygo.ErrSecretNotFound
	}
	delete(m.m, key)
	return nil
}

func (a *app) secretsStore() secretStore {
	if a.secrets == nil {
		if testing.Testing() {
			a.secrets = newMemorySecrets()
		} else {
			a.secrets = systemSecrets{}
		}
	}
	return a.secrets
}

func (a *app) loadSyncSecrets() {
	if pass, err := a.secretsStore().Get("webdav-password"); err == nil {
		a.syncWebDAVPassword = string(pass)
	}
	if pass, err := a.secretsStore().Get("sync-password"); err == nil {
		a.syncPackagePassword = string(pass)
	}
}

func (a *app) saveSyncSecretKey(key, value string) error {
	store := a.secretsStore()
	if value != "" {
		return store.Set(key, []byte(value))
	}
	err := store.Delete(key)
	if err != nil && !errors.Is(err, mygo.ErrSecretNotFound) && !errors.Is(err, errors.ErrUnsupported) {
		return err
	}
	return nil
}

func (a *app) saveSyncSecrets() error {
	if err := a.saveSyncSecretKey("webdav-password", a.syncWebDAVPassword); err != nil {
		return err
	}
	return a.saveSyncSecretKey("sync-password", a.syncPackagePassword)
}

func (a *app) validateSyncInputs(requirePassword bool) error {
	rawURL := strings.TrimSpace(a.syncSettings.WebDAVURL)
	if rawURL == "" {
		return errors.New(locales.SettingsSyncWebDAVURLRequired())
	}
	if _, err := syncpkg.NewClient(rawURL, a.syncSettings.Username, a.syncWebDAVPassword); err != nil {
		return err
	}
	if err := syncpkg.ValidateRemoteDir(a.syncSettings.RemoteDir); err != nil {
		return err
	}
	if requirePassword && a.syncSettings.EncryptEnabled && a.syncPackagePassword == "" {
		return fmt.Errorf("%s: %s", locales.SettingsSyncPassword(), locales.SettingsSyncPasswordHint())
	}
	return nil
}

func (a *app) saveSyncSettings() {
	if a.store == nil {
		return
	}
	if err := a.validateSyncInputs(false); err != nil {
		a.syncError = err.Error()
		a.syncMessage = ""
		a.invalidateSettings()
		return
	}
	ctx := context.Background()
	if err := a.store.SaveSyncSettings(ctx, a.syncSettings); err != nil {
		a.syncError = err.Error()
		a.syncMessage = ""
		a.invalidateSettings()
		return
	}
	if err := a.saveSyncSecrets(); err != nil {
		a.syncError = err.Error()
		a.syncMessage = ""
		a.invalidateSettings()
		return
	}
	a.syncBaseline = a.syncSettings
	a.syncBaselineSet = true
	a.syncWebDAVPassBase = a.syncWebDAVPassword
	a.syncPkgPassBase = a.syncPackagePassword
	a.syncMessage = locales.SettingsSyncSaved()
	a.syncError = ""
	a.notifySettings(a.syncMessage)
}

// syncTransferTimeout 根据待传输文件数量动态计算超时时间（基础 60s + 每文件 5s，封顶 10 分钟）。
func syncTransferTimeout(fileCount int) time.Duration {
	if fileCount <= 0 {
		return 60 * time.Second
	}
	d := 60*time.Second + time.Duration(fileCount)*5*time.Second
	if d > 10*time.Minute {
		return 10 * time.Minute
	}
	return d
}

func countSyncFiles(dir string) int {
	if dir == "" {
		return 0
	}
	count := 0
	_ = filepath.WalkDir(dir, func(_ string, d os.DirEntry, err error) error {
		if err != nil || d == nil || d.IsDir() {
			return nil
		}
		count++
		return nil
	})
	return count
}

func (a *app) runSyncAsync(work func() func()) {
	if a.syncBusy {
		return
	}
	a.syncBusy = true
	a.syncError = ""
	a.syncMessage = ""
	a.invalidateSettings()
	if a.settingsWin == nil && a.win == nil {
		apply := work()
		a.syncBusy = false
		if apply != nil {
			apply()
		}
		a.invalidateSettings()
		return
	}
	go func() {
		apply := work()
		finish := func() {
			a.syncBusy = false
			if apply != nil {
				apply()
			}
			a.invalidateSettings()
		}
		if a.settingsWin != nil {
			a.settingsWin.Update(finish)
			return
		}
		if a.win != nil {
			a.win.Update(finish)
			return
		}
		finish()
	}()
}

func (a *app) testWebDAVConnection() {
	rawURL := strings.TrimSpace(a.syncSettings.WebDAVURL)
	if rawURL == "" {
		a.syncError = locales.SettingsSyncWebDAVURLRequired()
		a.syncMessage = ""
		a.invalidateSettings()
		return
	}
	username := a.syncSettings.Username
	password := a.syncWebDAVPassword
	a.runSyncAsync(func() func() {
		client, err := syncpkg.NewClient(rawURL, username, password)
		if err != nil {
			return func() {
				a.syncError = err.Error()
				a.syncMessage = ""
			}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := client.Ping(ctx); err != nil {
			return func() {
				a.syncError = err.Error()
				a.syncMessage = ""
			}
		}
		return func() {
			a.syncMessage = locales.SettingsConnectionSuccess()
			a.syncError = ""
			a.notifySettings(a.syncMessage)
		}
	})
}

func (a *app) checkRemoteSync() {
	if a.store == nil {
		return
	}
	ctx := context.Background()
	dbID, err := a.store.GetDatabaseID(ctx)
	if err != nil {
		a.syncError = err.Error()
		a.syncMessage = ""
		a.invalidateSettings()
		return
	}
	localRev, localBatches, err := a.store.GetGlobalRevision(ctx)
	if err != nil {
		a.syncError = err.Error()
		a.syncMessage = ""
		a.invalidateSettings()
		return
	}
	cfg := a.syncSettings
	password := a.syncWebDAVPassword
	a.runSyncAsync(func() func() {
		client, err := syncpkg.NewClient(cfg.WebDAVURL, cfg.Username, password)
		if err != nil {
			return func() {
				a.syncError = err.Error()
				a.syncMessage = ""
			}
		}
		reqCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		status, err := syncpkg.CheckRemote(reqCtx, client, cfg.RemoteDir, dbID, localRev, cfg.LastSyncRev, cfg.LastPackageHash, localBatches)
		if err != nil {
			return func() {
				a.syncError = err.Error()
				a.syncMessage = ""
			}
		}
		return func() {
			a.syncRemoteStatus = status
			a.syncMessage = status.Message
			a.syncError = ""
			if status.Kind == syncpkg.StatusConflict {
				a.syncConflictOpen = true
			}
		}
	})
}

func (a *app) startSyncUpload(forceOverwrite bool) {
	if a.store == nil || a.syncBusy {
		return
	}
	if err := a.validateSyncInputs(true); err != nil {
		a.syncError = err.Error()
		a.syncMessage = ""
		a.invalidateSettings()
		return
	}
	ctx := context.Background()
	dbID, err := a.store.GetDatabaseID(ctx)
	if err != nil {
		a.syncError = err.Error()
		a.syncMessage = ""
		a.invalidateSettings()
		return
	}
	localRev, batchRevs, err := a.store.GetGlobalRevision(ctx)
	if err != nil {
		a.syncError = err.Error()
		a.syncMessage = ""
		a.invalidateSettings()
		return
	}

	if !forceOverwrite {
		cfg := a.syncSettings
		password := a.syncWebDAVPassword
		a.runSyncAsync(func() func() {
			client, err := syncpkg.NewClient(cfg.WebDAVURL, cfg.Username, password)
			if err != nil {
				return func() {
					a.syncError = err.Error()
					a.syncMessage = ""
				}
			}
			reqCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			status, err := syncpkg.CheckRemote(reqCtx, client, cfg.RemoteDir, dbID, localRev, cfg.LastSyncRev, cfg.LastPackageHash, batchRevs)
			if err != nil {
				return func() {
					a.syncError = err.Error()
					a.syncMessage = ""
				}
			}
			if status.Kind == syncpkg.StatusCanPull || status.Kind == syncpkg.StatusConflict {
				return func() {
					a.syncRemoteStatus = status
					a.syncUploadConflictDevice = status.RemoteDevice
					a.syncUploadConflictTime = ""
					if !status.RemoteExportedAt.IsZero() {
						a.syncUploadConflictTime = formatDateTime(status.RemoteExportedAt)
					}
					a.syncUploadConflictOpen = true
					a.syncError = ""
					a.syncMessage = ""
				}
			}
			return func() {
				a.syncRemoteStatus = status
				a.executeSyncUpload(dbID, localRev, batchRevs)
			}
		})
		return
	}

	a.executeSyncUpload(dbID, localRev, batchRevs)
}

func (a *app) executeSyncUpload(dbID string, localRev int64, batchRevs map[string]int64) {
	if a.store == nil || a.syncBusy {
		return
	}
	// 1. 刷新 SQLite WAL 缓存并创建本地备份快照
	if err := a.store.Close(); err != nil {
		a.syncError = err.Error()
		a.syncMessage = ""
		a.invalidateSettings()
		return
	}
	a.store = nil

	backupDir, err := store.CreateBackup(a.dataDir)
	if !a.reopenStore() {
		return
	}
	if err != nil {
		a.syncError = fmt.Sprintf(locales.SettingsSyncCreateSnapshotFailed(), err)
		a.syncMessage = ""
		a.invalidateSettings()
		return
	}

	dbSnapshotPath := filepath.Join(backupDir, "tally.db")
	dbBytes, err := os.ReadFile(dbSnapshotPath)
	if err != nil {
		a.syncError = fmt.Sprintf(locales.SettingsSyncReadSnapshotFailed(), err)
		a.syncMessage = ""
		a.invalidateSettings()
		return
	}

	// 2. 在后台执行加密打包与 WebDAV 上传
	cfg := a.syncSettings
	webdavPass := a.syncWebDAVPassword
	pkgPass := a.syncPackagePassword
	filesDir := filepath.Join(a.dataDir, "files")
	baseManifest := syncpkg.SyncManifest{
		DatabaseID:     dbID,
		Revision:       localRev,
		BaseRevision:   cfg.LastSyncRev,
		DeviceID:       cfg.DeviceID,
		DeviceName:     cfg.DeviceName,
		BatchRevisions: batchRevs,
	}

	a.runSyncAsync(func() func() {
		client, err := syncpkg.NewClient(cfg.WebDAVURL, cfg.Username, webdavPass)
		if err != nil {
			return func() {
				a.syncError = err.Error()
				a.syncMessage = ""
			}
		}
		reqCtx, cancel := context.WithTimeout(context.Background(), syncTransferTimeout(countSyncFiles(filesDir)))
		defer cancel()
		finalManifest, err := syncpkg.UploadSync(reqCtx, client, cfg.RemoteDir, dbBytes, filesDir, baseManifest, cfg.EncryptEnabled, pkgPass)
		if err != nil {
			return func() {
				a.syncError = err.Error()
				a.syncMessage = ""
			}
		}
		return func() {
			// 3. 记录本地同步状态
			a.syncSettings.LastSyncTime = finalManifest.ExportedAt.Local().Format("2006-01-02 15:04:05")
			a.syncSettings.LastSyncRev = finalManifest.Revision
			a.syncSettings.LastPackageHash = finalManifest.PackageHash
			a.syncSettings.LastSyncDevice = a.syncSettings.DeviceName
			if a.store != nil {
				if err := a.store.SaveSyncSettings(context.Background(), a.syncSettings); err != nil {
					a.syncError = err.Error()
					return
				}
			}
			if err := a.saveSyncSecrets(); err != nil {
				a.syncError = err.Error()
				return
			}

			a.syncMessage = locales.SettingsSyncSuccess()
			a.syncError = ""
			a.notifySettings(a.syncMessage)
			a.syncRemoteStatus = &syncpkg.RemoteStatus{
				Kind:             syncpkg.StatusUpToDate,
				StatusCode:       "up_to_date",
				Message:          a.syncMessage,
				RemoteManifest:   finalManifest,
				RemoteDevice:     a.syncSettings.DeviceName,
				RemoteExportedAt: finalManifest.ExportedAt,
			}
		}
	})
}

func (a *app) startSyncPull(force bool) {
	if a.store == nil || a.syncBusy {
		return
	}
	ctx := context.Background()
	var dbID string
	var localRev int64
	var localBatches map[string]int64
	if !force {
		var err error
		dbID, err = a.store.GetDatabaseID(ctx)
		if err != nil {
			a.syncError = err.Error()
			a.syncMessage = ""
			a.invalidateSettings()
			return
		}
		localRev, localBatches, err = a.store.GetGlobalRevision(ctx)
		if err != nil {
			a.syncError = err.Error()
			a.syncMessage = ""
			a.invalidateSettings()
			return
		}
	}
	cfg := a.syncSettings
	webdavPass := a.syncWebDAVPassword
	pkgPass := a.syncPackagePassword
	dataDir := a.dataDir
	filesDir := filepath.Join(dataDir, "files")
	knownRemoteFiles := -1
	if a.syncRemoteStatus != nil && a.syncRemoteStatus.RemoteManifest != nil {
		knownRemoteFiles = len(a.syncRemoteStatus.RemoteManifest.Files)
	}

	a.runSyncAsync(func() func() {
		client, err := syncpkg.NewClient(cfg.WebDAVURL, cfg.Username, webdavPass)
		if err != nil {
			return func() {
				a.syncError = err.Error()
				a.syncMessage = ""
			}
		}
		checkCtx, checkCancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer checkCancel()

		fileCount := knownRemoteFiles
		if !force {
			status, err := syncpkg.CheckRemote(checkCtx, client, cfg.RemoteDir, dbID, localRev, cfg.LastSyncRev, cfg.LastPackageHash, localBatches)
			if err != nil {
				return func() {
					a.syncError = err.Error()
					a.syncMessage = ""
				}
			}
			if status.RemoteManifest != nil {
				fileCount = len(status.RemoteManifest.Files)
			}
			if status.Kind == syncpkg.StatusConflict {
				return func() {
					a.syncRemoteStatus = status
					a.syncConflictOpen = true
				}
			}
			if status.Kind == syncpkg.StatusUpToDate {
				return func() {
					a.syncRemoteStatus = status
					a.syncMessage = locales.SettingsSyncStatusUpToDate()
					a.syncError = ""
				}
			}
		}

		downloadTimeout := 10 * time.Minute
		if fileCount >= 0 {
			downloadTimeout = syncTransferTimeout(fileCount)
		}
		reqCtx, cancel := context.WithTimeout(context.Background(), downloadTimeout)
		defer cancel()

		// 1. 创建临时解压目录并下载解密
		tempDir, err := os.MkdirTemp("", "tally-pull-*")
		if err != nil {
			return func() {
				a.syncError = err.Error()
				a.syncMessage = ""
			}
		}
		tempDB := filepath.Join(tempDir, "tally.db")
		manifest, err := syncpkg.DownloadSync(reqCtx, client, cfg.RemoteDir, pkgPass, tempDB, filesDir)
		if err != nil {
			_ = os.RemoveAll(tempDir)
			return func() {
				a.syncError = err.Error()
				a.syncMessage = ""
			}
		}

		// 2. SQLite 完整性校验
		verifyDB, err := sqlite.Open(reqCtx, tempDB, sqlite.OpenOptions{ReadOnly: true})
		if err != nil {
			_ = os.RemoveAll(tempDir)
			return func() {
				a.syncError = fmt.Sprintf(locales.SettingsSyncOpenTempDBFailed(), err)
				a.syncMessage = ""
			}
		}
		rows, err := verifyDB.Query(reqCtx, "PRAGMA integrity_check")
		verifyDB.Close()
		if err != nil || len(rows.Values) == 0 || rows.Values[0][0] != "ok" {
			_ = os.RemoveAll(tempDir)
			return func() {
				a.syncError = locales.SettingsSyncIntegrityCheckFailed()
				a.syncMessage = ""
			}
		}

		tempData, err := os.ReadFile(tempDB)
		_ = os.RemoveAll(tempDir)
		if err != nil {
			return func() {
				a.syncError = err.Error()
				a.syncMessage = ""
			}
		}

		return func() {
			if a.store == nil {
				return
			}
			uiCtx := context.Background()
			// 3. 关闭本地数据库并自动备份当前数据
			if err := a.store.Close(); err != nil {
				a.syncError = err.Error()
				a.syncMessage = ""
				return
			}
			a.store = nil

			if _, err := store.CreateBackup(a.dataDir); err != nil {
				a.syncError = fmt.Sprintf(locales.SettingsSyncBackupFailed(), err)
				a.reopenStore()
				return
			}

			// 4. 替换本地 tally.db 并重新打开
			dbCurrent := filepath.Join(a.dataDir, "tally.db")
			if err := os.WriteFile(dbCurrent, tempData, 0o644); err != nil {
				a.syncError = err.Error()
				a.reopenStore()
				return
			}
			if !a.reopenStore() {
				return
			}

			// 5. 记录对齐同步状态
			_ = a.store.SetDatabaseID(uiCtx, manifest.DatabaseID)
			a.syncSettings.LastSyncTime = manifest.ExportedAt.Local().Format("2006-01-02 15:04:05")
			a.syncSettings.LastSyncRev = manifest.Revision
			a.syncSettings.LastPackageHash = manifest.PackageHash
			a.syncSettings.LastSyncDevice = manifest.DeviceName
			_ = a.store.SaveSyncSettings(uiCtx, a.syncSettings)
			a.saveSyncSecrets()

			// 6. 重新加载应用界面数据
			a.reloadPlans(uiCtx)
			a.reloadCohorts(uiCtx)
			a.reloadExams(uiCtx)
			a.reloadAssessments(uiCtx)
			a.reloadSchoolSettings(uiCtx)

			a.syncMessage = locales.SettingsPullSuccess()
			a.syncError = ""
			a.notifySettings(a.syncMessage)
			a.syncRemoteStatus = &syncpkg.RemoteStatus{
				Kind:           syncpkg.StatusUpToDate,
				Message:        a.syncMessage,
				RemoteManifest: manifest,
			}
		}
	})
}

func (a *app) syncConflictDialog(p uiPalette) {
	confirmDangerModal(p, "sync-conflict", &a.syncConflictOpen, locales.SettingsSyncConflictModalTitle(),
		locales.SettingsSyncConflictModalBody(),
		locales.SettingsSyncConflictCancel(), locales.SettingsSyncConflictOverwrite(), func() {
			a.startSyncPull(true)
			a.invalidateSettings()
		}, a.invalidateSettings)
}

func (a *app) syncUploadConflictDialog(p uiPalette) {
	t := p.theme
	modal(&a.syncUploadConflictOpen, modalProps{
		Key:        "sync-upload-conflict",
		Title:      locales.SyncUploadConflictTitle(),
		OkText:     locales.SyncUploadForceOverwrite(),
		CancelText: locales.PlanCancel(),
		OnClose:    a.invalidateSettings,
		OnOk: func() {
			a.syncUploadConflictOpen = false
			a.startSyncUpload(true)
			a.invalidateSettings()
		},
	}, func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space(3))).Children(func() {
			ui.Text(locales.SyncUploadConflictBody()).Style(s.FontSize(bodySize(t)), s.TextColor(p.muted), s.Pretty(true))
			if a.syncUploadConflictDevice != "" {
				keyValueRow(p, locales.SettingsDeviceName(), a.syncUploadConflictDevice)
			}
			if a.syncUploadConflictTime != "" {
				keyValueRow(p, locales.SettingsSyncStatusTitle(), a.syncUploadConflictTime)
			}
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.Start)).Children(func() {
				plainButton(locales.SyncUploadPullFirst()).OnClick(func() {
					a.syncUploadConflictOpen = false
					a.startSyncPull(false)
					a.invalidateSettings()
				})
			})
		})
	})
}

func syncStatusDisplay(status *syncpkg.RemoteStatus) (noticeTone, string) {
	switch status.StatusCode {
	case "up_to_date":
		return noticeSuccess, locales.SettingsSyncStatusUpToDate()
	case "can_pull":
		return noticeInfo, locales.SettingsSyncStatusCanPull()
	case "can_upload", "remote_empty":
		return noticeInfo, locales.SettingsSyncStatusCanPush()
	case "conflict":
		return noticeWarning, locales.SettingsSyncStatusConflict()
	}
	switch status.Kind {
	case syncpkg.StatusUpToDate:
		return noticeSuccess, locales.SettingsSyncStatusUpToDate()
	case syncpkg.StatusCanPull:
		return noticeInfo, locales.SettingsSyncStatusCanPull()
	case syncpkg.StatusCanUpload:
		return noticeInfo, locales.SettingsSyncStatusCanPush()
	case syncpkg.StatusConflict:
		return noticeWarning, locales.SettingsSyncStatusConflict()
	default:
		return noticeInfo, locales.SettingsSyncStatusCanPush()
	}
}

func (a *app) settingsSyncSection(p uiPalette) {
	t := p.theme
	insecureHTTP := ui.NewSignal(strings.HasPrefix(strings.ToLower(strings.TrimSpace(a.syncSettings.WebDAVURL)), "http://"))
	ui.Column().Style(s.Width(s.Fill), s.MaxWidth(t.Space(170)), s.Gap(t.Space(4))).Children(func() {
		formGroup(p, "", "", nil, func() {
			// 1. WebDAV 服务器地址
			formFieldItem(p, locales.SettingsWebDAVURL(), "", false, func() {
				textField(&a.syncSettings.WebDAVURL, locales.SettingsWebDAVURL(), "https://dav.example.com/dav/", func() {
					insecureHTTP.Set(strings.HasPrefix(strings.ToLower(strings.TrimSpace(a.syncSettings.WebDAVURL)), "http://"))
				})
			})

			// 内网 HTTP 提示
			ui.Show(insecureHTTP, func() {
				inlineNotice(p, noticeWarning, locales.SettingsInsecureHTTPWarning())
			})

			// 2. 账号与密码（并排显示，减少垂直占用使主操作按钮落于首屏内）
			ui.Box().Style(s.Width(s.Fill), s.Columns(s.Tracks(s.Fr(1), s.Fr(1))), s.Gap(t.Space(3))).Children(func() {
				formFieldItem(p, locales.SettingsWebDAVUsername(), "", false, func() {
					textField(&a.syncSettings.Username, locales.SettingsWebDAVUsername(), "")
				})
				formFieldItem(p, locales.SettingsWebDAVPassword(), "", false, func() {
					passwordField(&a.syncWebDAVPassword, locales.SettingsWebDAVPassword(), "")
				})
			})

			// 3. 远端目录与设备名称
			ui.Box().Style(s.Width(s.Fill), s.Columns(s.Tracks(s.Fr(1), s.Fr(1))), s.Gap(t.Space(3))).Children(func() {
				formFieldItem(p, locales.SettingsRemoteDir(), "", false, func() {
					textField(&a.syncSettings.RemoteDir, locales.SettingsRemoteDir(), "Tally")
				})
				formFieldItem(p, locales.SettingsDeviceName(), "", false, func() {
					textField(&a.syncSettings.DeviceName, locales.SettingsDeviceName(), locales.SettingsDeviceNamePlaceholder())
				})
			})

			// 4. 数据包加密开关与同步密码
			formFieldItem(p, locales.SettingsEncryptSync(), "", true, func() {
				bareSwitchField(&a.syncSettings.EncryptEnabled, locales.SettingsEncryptSync(), a.invalidateSettings)
			})

			if a.syncSettings.EncryptEnabled {
				formFieldItem(p, locales.SettingsSyncPassword(), "", false, func() {
					passwordField(&a.syncPackagePassword, locales.SettingsSyncPassword(), "")
				})
			}
		})

		// 按钮行: 保存与测试连接
		ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(t.Space(2)), s.Align(s.Center)).Children(func() {
			labelledButton(locales.SettingsSaveSync(), nil, true).Disabled(a.syncBusy).OnClick(func() {
				a.saveSyncSettings()
			})
			plainButton(locales.SettingsTestConnection()).Disabled(a.syncBusy).OnClick(func() {
				a.testWebDAVConnection()
			})
		})

		// 5. 同步状态卡片与操作
		formGroup(p, locales.SettingsSyncStatusTitle(), "", func() {
			plainButton(locales.SettingsSyncCheckRemote()).Disabled(a.syncBusy).OnClick(func() {
				a.checkRemoteSync()
			})
		}, func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(t.Space(2))).Children(func() {
				if a.syncSettings.LastSyncTime != "" {
					ui.Text(fmt.Sprintf(locales.SettingsLastSyncTime(), a.syncSettings.LastSyncTime)).
						Style(s.FontSize(captionSize(t)), s.TextColor(p.muted), s.FontFeatures("tnum"))
				}
				if a.syncSettings.LastSyncDevice != "" {
					ui.Text(fmt.Sprintf(locales.SettingsLastSyncDevice(), a.syncSettings.LastSyncDevice)).
						Style(s.FontSize(captionSize(t)), s.TextColor(p.muted), s.SingleLine(true)).Tooltip(a.syncSettings.LastSyncDevice)
				}

				if a.syncBusy {
					ui.Row().Style(s.Align(s.Center), s.Gap(t.Space(2))).Children(func() {
						ui.Spinner().Label(locales.SettingsSyncBusy())
						ui.Text(locales.SettingsSyncBusy()).Style(s.FontSize(bodySize(t)), s.TextColor(p.muted))
					})
				}

				if a.syncRemoteStatus != nil {
					tone, statusText := syncStatusDisplay(a.syncRemoteStatus)
					inlineNotice(p, tone, statusText)
					if a.syncRemoteStatus.RemoteDevice != "" {
						ui.Text(fmt.Sprintf(locales.SettingsLastSyncDevice(), a.syncRemoteStatus.RemoteDevice)).
							Style(s.FontSize(captionSize(t)), s.TextColor(p.muted), s.SingleLine(true)).Tooltip(a.syncRemoteStatus.RemoteDevice)
					}
					if !a.syncRemoteStatus.RemoteExportedAt.IsZero() {
						ui.Text(fmt.Sprintf(locales.SettingsLastSyncTime(), formatDateTime(a.syncRemoteStatus.RemoteExportedAt))).
							Style(s.FontSize(captionSize(t)), s.TextColor(p.muted), s.FontFeatures("tnum"), s.SingleLine(true))
					}
				}

				ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(t.Space(2)), s.Align(s.Center)).Children(func() {
					labelledButton(locales.SettingsSyncNow(), iconSync, false).Disabled(a.syncBusy).OnClick(func() {
						a.startSyncUpload(false)
					})
					plainButton(locales.SettingsPullNow()).Disabled(a.syncBusy).OnClick(func() {
						a.startSyncPull(false)
					})
				})
			})
		})

		if a.syncMessage != "" {
			notice(p, noticeSuccess, a.syncMessage)
		}
		if a.syncError != "" {
			notice(p, noticeDanger, a.syncError)
		}
	})
}
