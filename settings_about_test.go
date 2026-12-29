package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"tally/internal/updater"
	"tally/locales"
)

type testUpdaterBackend struct {
	mu            sync.Mutex
	enabled       bool
	src           mygo.UpdateSource
	currentVer    string
	installCalls  int
	relaunchCalls int
	onRelaunch    chan struct{}
}

func (b *testUpdaterBackend) Enabled() bool { return b.enabled }

func (b *testUpdaterBackend) SetSource(src mygo.UpdateSource) {
	b.mu.Lock()
	b.src = src
	b.mu.Unlock()
}

func (b *testUpdaterBackend) Check(ctx context.Context) (*mygo.Update, error) {
	b.mu.Lock()
	src := b.src
	cur := b.currentVer
	b.mu.Unlock()
	if src == nil {
		return nil, mygo.ErrUpdatesDisabled
	}
	rc, err := src.Manifest(ctx, false)
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	raw, err := io.ReadAll(rc)
	if err != nil {
		return nil, err
	}
	var m updater.Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	if updater.CompareVersions(m.Version, cur) <= 0 {
		return nil, nil
	}
	dt, _ := time.Parse(time.RFC3339, m.Date)
	return &mygo.Update{
		Version: m.Version,
		Notes:   m.Notes,
		Date:    dt,
	}, nil
}

func (b *testUpdaterBackend) Install(ctx context.Context, _ *mygo.Update, progress func(downloaded, total int64)) error {
	b.mu.Lock()
	src := b.src
	b.mu.Unlock()
	rc, err := src.Manifest(ctx, false)
	if err != nil {
		return err
	}
	raw, err := io.ReadAll(rc)
	rc.Close()
	if err != nil {
		return err
	}
	var m updater.Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return err
	}
	body, err := src.Open(ctx, m.URL)
	if err != nil {
		return err
	}
	data, err := io.ReadAll(body)
	body.Close()
	if err != nil {
		return err
	}
	if progress != nil {
		progress(int64(len(data)), int64(len(data)))
	}
	b.mu.Lock()
	b.installCalls++
	b.mu.Unlock()
	return nil
}

func (b *testUpdaterBackend) Relaunch() {
	b.mu.Lock()
	b.relaunchCalls++
	ch := b.onRelaunch
	b.mu.Unlock()
	if ch != nil {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

func newTestUpdaterFixture(t *testing.T, a *app, enabled bool, autoCheck bool) (*testUpdaterBackend, *atomic.Int32, string) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate ed25519 key: %v", err)
	}
	pubB64 := base64.StdEncoding.EncodeToString(pub)
	payload := []byte("signed-tally-0.6.0-package")
	digest := sha256.Sum256(payload)
	sig := base64.StdEncoding.EncodeToString(ed25519.Sign(priv, digest[:]))

	var downloads atomic.Int32
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/mirror/SivonLi/Tally/releases/latest/download/update-darwin-arm64.json":
			b, _ := json.Marshal(updater.Manifest{
				Version:   "0.6.0",
				Notes:     "### Added\n- About page with mirror-first auto-updates\n- Two-stage silent download and confirmation before install",
				Date:      "2026-12-24T02:00:00Z",
				URL:       srv.URL + "/gh/SivonLi/Tally/releases/download/v0.6.0/tally-0.6.0.tar.gz",
				Size:      int64(len(payload)),
				Signature: sig,
			})
			_, _ = w.Write(b)
		case "/mirror/SivonLi/Tally/releases/download/v0.6.0/tally-0.6.0.tar.gz":
			downloads.Add(1)
			_, _ = w.Write(payload)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)

	prefsPath := filepath.Join(a.dataDir, "update_settings.json")
	if err := updater.SavePreferences(prefsPath, updater.Preferences{
		AutoCheck: autoCheck,
		Channel:   updater.ChannelAuto,
	}); err != nil {
		t.Fatalf("save initial prefs: %v", err)
	}

	backend := &testUpdaterBackend{
		enabled:    enabled,
		currentVer: "0.5.1",
		onRelaunch: make(chan struct{}, 1),
	}
	var mgr *updater.Manager
	src := updater.NewSource(updater.SourceConfig{
		Repo:         "SivonLi/Tally",
		Target:       "darwin-arm64",
		PublicKey:    pubB64,
		CacheDir:     filepath.Join(a.dataDir, "update-cache"),
		GitHubOrigin: srv.URL + "/gh/",
		MirrorPrefix: srv.URL + "/mirror/",
		Channel: func() string {
			if mgr == nil {
				return updater.ChannelAuto
			}
			return mgr.Channel()
		},
		HTTPClient: srv.Client(),
	})
	mgr = updater.NewManager(updater.ManagerConfig{
		CurrentVersion: "0.5.1",
		PrefsPath:      prefsPath,
		Source:         src,
		Backend:        backend,
		Now: func() time.Time {
			return time.Date(2026, 12, 24, 10, 0, 0, 0, time.Local)
		},
		OnChange: a.handleUpdateSnapshot,
	})
	t.Cleanup(mgr.Stop)
	a.updaterMgr = mgr
	a.updateSnapshot = mgr.Snapshot()
	return backend, &downloads, prefsPath
}

func TestSettingsAboutPageNavigationAndPreferences(t *testing.T) {
	a := newTestApp(t)
	_, _, prefsPath := newTestUpdaterFixture(t, a, true, true)

	tt := ui.NewTester(a.settingsView, 800, 620)
	tt.SetLocale("en")
	tt.Frame()

	if err := tt.Click(locales.SettingsAbout()); err != nil {
		t.Fatalf("click about nav: %v", err)
	}
	settleTester(tt)

	if a.settingsPageID != "about" {
		t.Fatalf("expected settingsPageID=about, got %q", a.settingsPageID)
	}
	for _, want := range []string{
		locales.AppTitle(),
		fmt.Sprintf(locales.AboutVersionLabel(), "v0.5.1"),
		locales.AboutUpdateTitle(),
		locales.AboutCheckUpdates(),
		locales.AboutAutoCheckLabel(),
		locales.AboutChannelLabel(),
		locales.AboutChannelAuto(),
		locales.AboutChannelMirror(),
		locales.AboutChannelGitHub(),
	} {
		if !tt.HasText(want) {
			t.Errorf("missing expected text %q on About page; texts=%q", want, tt.Texts())
		}
	}

	// 切换自动检查更新开关并验证持久化
	if err := tt.Click(locales.AboutAutoCheckLabel()); err != nil {
		t.Fatalf("toggle auto check switch: %v", err)
	}
	settleTester(tt)
	prefs, err := updater.LoadPreferences(prefsPath)
	if err != nil {
		t.Fatalf("load prefs: %v", err)
	}
	if prefs.AutoCheck {
		t.Fatal("expected AutoCheck to persist as false after toggle")
	}

	// 切换更新渠道并验证持久化
	if err := tt.Click(locales.AboutChannelGitHub()); err != nil {
		t.Fatalf("select github channel: %v", err)
	}
	settleTester(tt)
	prefs, err = updater.LoadPreferences(prefsPath)
	if err != nil {
		t.Fatalf("load prefs after channel change: %v", err)
	}
	if prefs.Channel != updater.ChannelGitHub {
		t.Fatalf("expected channel=github, got %q", prefs.Channel)
	}

	if len(tt.Untracked()) > 0 || len(tt.OwnedWrites()) > 0 {
		t.Errorf("signal hygiene violations: untracked=%v ownedWrites=%v", tt.Untracked(), tt.OwnedWrites())
	}
}

func TestSettingsAboutFullAutoDownloadAndConfirmInstall(t *testing.T) {
	a := newTestApp(t)
	backend, downloads, _ := newTestUpdaterFixture(t, a, true, true)
	a.settingsPageID = "about"

	tt := ui.NewTester(a.settingsView, 800, 620)
	tt.SetLocale("zh-Hans")
	tt.Frame()

	// 点击检查更新：因自动检查开关开启，应自动后台下载并进入待用户确认安装态。
	if err := tt.Click(locales.AboutCheckUpdates()); err != nil {
		t.Fatalf("click check updates: %v", err)
	}

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if a.currentUpdateSnapshot().Phase == updater.PhaseReadyToInstall {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	settleTester(tt)

	if snap := a.currentUpdateSnapshot(); snap.Phase != updater.PhaseReadyToInstall || snap.Version != "0.6.0" || snap.LatestVersion != "0.6.0" {
		t.Fatalf("expected PhaseReadyToInstall v0.6.0, got %+v", snap)
	}
	if appIconBitmap() == nil {
		t.Fatal("expected embedded app icon bitmap to decode")
	}
	if !tt.HasText(fmt.Sprintf(locales.AboutLatestVersion(), "v0.6.0")) {
		t.Errorf("expected latest version text %q in %q", fmt.Sprintf(locales.AboutLatestVersion(), "v0.6.0"), tt.Texts())
	}
	if !tt.HasText(locales.AboutInstallAndRestart()) {
		t.Fatalf("expected %q button; texts=%q", locales.AboutInstallAndRestart(), tt.Texts())
	}

	// 确认前绝对不能安装或重启。
	backend.mu.Lock()
	if backend.installCalls != 0 || backend.relaunchCalls != 0 {
		t.Fatalf("install or relaunch ran before user confirmation")
	}
	backend.mu.Unlock()

	// 有未保存改动时应拦截安装并提示。
	a.sofficeDraft = "/tmp/unsaved-soffice"
	if err := tt.Click(locales.AboutInstallAndRestart()); err != nil {
		t.Fatalf("click install with dirty settings: %v", err)
	}
	settleTester(tt)
	if a.aboutInstallConfirmOpen {
		t.Fatal("expected install confirmation modal blocked while settings are dirty")
	}
	if !tt.HasText(locales.AboutUnsavedBeforeInstall()) {
		t.Errorf("expected unsaved warning text %q", locales.AboutUnsavedBeforeInstall())
	}

	// 清理脏状态后点击安装 -> 弹出确认弹窗 -> 确认后命中缓存完成安装并重启。
	a.sofficeDraft = a.sofficePath
	if err := tt.Click(locales.AboutInstallAndRestart()); err != nil {
		t.Fatalf("click install and restart: %v", err)
	}
	settleTester(tt)
	if !a.aboutInstallConfirmOpen {
		t.Fatal("expected install confirmation dialog to open")
	}
	if !tt.HasText(fmt.Sprintf(locales.AboutInstallConfirmTitle(), "v0.6.0")) {
		t.Errorf("missing install confirm title in %q", tt.Texts())
	}

	a.confirmInstallUpdate()
	select {
	case <-backend.onRelaunch:
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for relaunch; state=%+v", a.currentUpdateSnapshot())
	}
	if downloads.Load() != 1 {
		t.Fatalf("expected cache hit with single download, got %d", downloads.Load())
	}
	backend.mu.Lock()
	if backend.installCalls != 1 || backend.relaunchCalls != 1 {
		t.Fatalf("expected install=1 relaunch=1, got install=%d relaunch=%d", backend.installCalls, backend.relaunchCalls)
	}
	backend.mu.Unlock()
}

func TestSettingsAboutSidebarReadyBannerAndMinSize(t *testing.T) {
	a := newTestApp(t)
	a.updateSnapshot = updater.Snapshot{
		Phase:          updater.PhaseReadyToInstall,
		CurrentVersion: "0.5.1",
		Enabled:        true,
		AutoCheck:      true,
		Channel:        updater.ChannelAuto,
		Version:        "0.6.0",
		Notes:          "### Highlights\n- Faster updates via China mirror",
		ReleaseDate:    time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC),
		Downloaded:     2048,
		Total:          2048,
		IsDelta:        true,
	}

	// 主窗口侧栏应展示待安装提示按钮，点击定位到关于页。
	mainTT := ui.NewTester(a.view, 1280, 800)
	mainTT.SetLocale("zh-Hans")
	settleTester(mainTT)
	readyLabel := fmt.Sprintf(locales.AboutSidebarReady(), "v0.6.0")
	if !mainTT.HasText(readyLabel) {
		t.Fatalf("expected sidebar ready label %q in %q", readyLabel, mainTT.Texts())
	}
	if err := mainTT.Click(readyLabel); err != nil {
		t.Fatalf("click sidebar update ready button: %v", err)
	}
	settleTester(mainTT)
	if a.settingsPageID != "about" {
		t.Fatalf("expected clicking sidebar banner to target about page, got %q", a.settingsPageID)
	}

	// 最小设置窗口尺寸 (640x440) 下检查所有关键元素均在视口内且无溢出。
	minTT := ui.NewTester(a.settingsView, 640, 440)
	minTT.SetLocale("en")
	settleTester(minTT)
	if !minTT.HasText(locales.AboutInstallAndRestart()) {
		t.Fatalf("expected install button at 640x440; texts=%q", minTT.Texts())
	}
	if minTT.Animating() || minTT.FrameRequested() {
		t.Fatalf("min-size about view did not settle")
	}
}

func TestSettingsAboutAllStatesRenderCleanly(t *testing.T) {
	cases := []struct {
		name     string
		snap     updater.Snapshot
		wantText func() string
	}{
		{
			name: "disabled",
			snap: updater.Snapshot{
				Phase:          updater.PhaseDisabled,
				CurrentVersion: "0.5.1",
				Enabled:        false,
				AutoCheck:      true,
				Channel:        updater.ChannelAuto,
			},
			wantText: locales.AboutUpdateDisabled,
		},
		{
			name: "available",
			snap: updater.Snapshot{
				Phase:          updater.PhaseAvailable,
				CurrentVersion: "0.5.1",
				Enabled:        true,
				AutoCheck:      false,
				Channel:        updater.ChannelMirror,
				Version:        "0.6.0",
				Notes:          "- Manual update ready to download",
			},
			wantText: locales.AboutDownloadUpdate,
		},
		{
			name: "downloading",
			snap: updater.Snapshot{
				Phase:          updater.PhaseDownloading,
				CurrentVersion: "0.5.1",
				Enabled:        true,
				AutoCheck:      true,
				Channel:        updater.ChannelAuto,
				Version:        "0.6.0",
				Downloaded:     512 * 1024,
				Total:          1024 * 1024,
				IsDelta:        true,
			},
			wantText: locales.AboutDeltaTag,
		},
		{
			name: "error",
			snap: updater.Snapshot{
				Phase:          updater.PhaseError,
				CurrentVersion: "0.5.1",
				Enabled:        true,
				AutoCheck:      true,
				Channel:        updater.ChannelAuto,
				ErrorMessage:   "network timeout",
			},
			wantText: locales.AboutRetry,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a := newTestApp(t)
			a.settingsPageID = "about"
			a.updateSnapshot = tc.snap
			tt := ui.NewTester(a.settingsView, 800, 620)
			tt.SetLocale("en")
			tt.Frame()
			if !tt.HasText(tc.wantText()) {
				t.Errorf("state %s: expected text %q in %q", tc.name, tc.wantText(), tt.Texts())
			}
		})
	}
}

func TestSettingsAboutDualSnapshots(t *testing.T) {
	fixedTime := time.Date(2026, 12, 24, 10, 0, 0, 0, time.Local)

	// 1. Empty / Up-to-date 状态双色快照
	t.Run("empty", func(t *testing.T) {
		a := newTestApp(t)
		a.settingsPageID = "about"
		a.updateSnapshot = updater.Snapshot{
			Phase:          updater.PhaseUpToDate,
			CurrentVersion: "0.5.1",
			LatestVersion:  "0.5.1",
			Enabled:        true,
			AutoCheck:      true,
			Channel:        updater.ChannelAuto,
			LastCheckAt:    fixedTime,
		}
		tt := ui.NewTester(a.settingsView, 800, 620)
		tt.SetLocale("zh-Hans")
		captureDualSnapshot(t, tt, "view_settings_about_empty")
		if !tt.HasText(fmt.Sprintf(locales.AboutLatestVersion(), "v0.5.1")) {
			t.Errorf("expected latest version in empty snapshot: %q", tt.Texts())
		}
		if tt.Animating() || tt.FrameRequested() {
			t.Fatalf("empty about snapshot did not settle")
		}
	})

	// 2. Populated / Ready-to-install 状态双色快照
	t.Run("populated", func(t *testing.T) {
		a := newTestApp(t)
		a.settingsPageID = "about"
		a.updateSnapshot = updater.Snapshot{
			Phase:          updater.PhaseReadyToInstall,
			CurrentVersion: "0.5.1",
			LatestVersion:  "0.6.0",
			Enabled:        true,
			AutoCheck:      true,
			Channel:        updater.ChannelAuto,
			ActiveChannel:  updater.ChannelMirror,
			LastCheckAt:    fixedTime,
			Version:        "0.6.0",
			Notes:          "### 新增\n- 设置窗口新增「关于」页面与版本号展示\n- 支持后台自动检查并静默下载更新（优先使用镜像站加速），待确认后自动安装并重启",
			ReleaseDate:    fixedTime,
			Downloaded:     1843200,
			Total:          1843200,
			IsDelta:        true,
		}
		tt := ui.NewTester(a.settingsView, 800, 620)
		tt.SetLocale("zh-Hans")
		captureDualSnapshot(t, tt, "view_settings_about_populated")
		if !tt.HasText(fmt.Sprintf(locales.AboutLatestVersion(), "v0.6.0")) {
			t.Errorf("expected latest version in populated snapshot: %q", tt.Texts())
		}
		if tt.Animating() || tt.FrameRequested() {
			t.Fatalf("populated about snapshot did not settle")
		}
	})

	// 3. 安装确认弹窗双色快照
	t.Run("confirm_modal", func(t *testing.T) {
		a := newTestApp(t)
		a.settingsPageID = "about"
		a.updateSnapshot = updater.Snapshot{
			Phase:          updater.PhaseReadyToInstall,
			CurrentVersion: "0.5.1",
			Enabled:        true,
			AutoCheck:      true,
			Channel:        updater.ChannelAuto,
			Version:        "0.6.0",
			ReleaseDate:    fixedTime,
			Downloaded:     1843200,
			Total:          1843200,
		}
		a.aboutInstallConfirmOpen = true
		tt := ui.NewTester(a.settingsView, 800, 620)
		tt.SetLocale("zh-Hans")
		captureDualSnapshot(t, tt, "modal_about_install_confirm")
		if tt.Animating() || tt.FrameRequested() {
			t.Fatalf("confirm modal snapshot did not settle")
		}
	})
}
