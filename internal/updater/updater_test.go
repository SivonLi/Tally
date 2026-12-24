package updater

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo"
)

func generateTestKeyPair(t *testing.T) (string, ed25519.PrivateKey) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	return base64.StdEncoding.EncodeToString(pub), priv
}

func signPayload(priv ed25519.PrivateKey, payload []byte) string {
	digest := sha256.Sum256(payload)
	return base64.StdEncoding.EncodeToString(ed25519.Sign(priv, digest[:]))
}

type fakeBackend struct {
	mu            sync.Mutex
	enabled       bool
	src           mygo.UpdateSource
	currentVer    string
	installCalls  int
	relaunchCalls int
	installErr    error
	lastInstalled []byte
	onRelaunch    chan struct{}
}

func (f *fakeBackend) Enabled() bool { return f.enabled }

func (f *fakeBackend) SetSource(src mygo.UpdateSource) {
	f.mu.Lock()
	f.src = src
	f.mu.Unlock()
}

func (f *fakeBackend) Check(ctx context.Context) (*mygo.Update, error) {
	f.mu.Lock()
	src := f.src
	cur := f.currentVer
	f.mu.Unlock()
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
	var m Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	if CompareVersions(m.Version, cur) <= 0 {
		return nil, nil
	}
	dt, _ := time.Parse(time.RFC3339, m.Date)
	return &mygo.Update{
		Version: m.Version,
		Notes:   m.Notes,
		Date:    dt,
	}, nil
}

func (f *fakeBackend) Install(ctx context.Context, up *mygo.Update, progress func(downloaded, total int64)) error {
	f.mu.Lock()
	src := f.src
	installErr := f.installErr
	f.mu.Unlock()
	if installErr != nil {
		return installErr
	}
	// 通过 Source.Manifest + Source.Open 模拟 MyGo 原生安装读取，验证缓存命中。
	rc, err := src.Manifest(ctx, false)
	if err != nil {
		return err
	}
	raw, err := io.ReadAll(rc)
	rc.Close()
	if err != nil {
		return err
	}
	var m Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return err
	}
	assetURL := m.URL
	if d := m.FindDelta(f.currentVer); d != nil {
		assetURL = d.URL
	}
	body, err := src.Open(ctx, assetURL)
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
	f.mu.Lock()
	f.installCalls++
	f.lastInstalled = data
	f.mu.Unlock()
	return nil
}

func (f *fakeBackend) Relaunch() {
	f.mu.Lock()
	f.relaunchCalls++
	ch := f.onRelaunch
	f.mu.Unlock()
	if ch != nil {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

func TestPreferencesDefaultsAndRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "update_settings.json")

	got, err := LoadPreferences(path)
	if err != nil {
		t.Fatalf("load default prefs: %v", err)
	}
	if !got.AutoCheck || got.Channel != ChannelAuto {
		t.Fatalf("unexpected defaults: %+v", got)
	}

	want := Preferences{
		AutoCheck:         false,
		Channel:           ChannelMirror,
		LastCheckAt:       time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC),
		LastLatestVersion: "0.6.0",
		SkippedVersion:    "0.6.0",
	}
	if err := SavePreferences(path, want); err != nil {
		t.Fatalf("save prefs: %v", err)
	}
	reloaded, err := LoadPreferences(path)
	if err != nil {
		t.Fatalf("reload prefs: %v", err)
	}
	if reloaded.AutoCheck != want.AutoCheck || reloaded.Channel != want.Channel || reloaded.LastLatestVersion != want.LastLatestVersion || reloaded.SkippedVersion != want.SkippedVersion || !reloaded.LastCheckAt.Equal(want.LastCheckAt) {
		t.Fatalf("roundtrip mismatch: got %+v want %+v", reloaded, want)
	}
}

func TestCompareVersionsAndMirrorRewrite(t *testing.T) {
	cases := [][3]any{
		{"0.5.1", "0.5.1", 0},
		{"v0.5.2", "0.5.1", 1},
		{"0.5.1", "0.6.0", -1},
		{"1.0.0-beta.2", "1.0.0-beta.10", -1},
		{"1.0.0", "1.0.0-beta.10", 1},
	}
	for _, tc := range cases {
		a, b, want := tc[0].(string), tc[1].(string), tc[2].(int)
		if got := CompareVersions(a, b); got != want {
			t.Errorf("CompareVersions(%q, %q) = %d, want %d", a, b, got, want)
		}
	}

	raw := []byte(`{
		"version":"0.6.0",
		"notes":"## 0.6.0\n- New about page",
		"date":"2026-12-24T00:00:00Z",
		"url":"https://github.com/SivonLi/Tally/releases/download/v0.6.0/tally.tar.gz",
		"size":1234,
		"signature":"sig-main",
		"deltas":[{"from":"0.5.1","url":"https://github.com/SivonLi/Tally/releases/download/v0.6.0/tally.delta","size":200,"signature":"sig-delta"}]
	}`)
	rewritten, m, err := RewriteManifestForMirror(raw, DefaultGitHubOrigin, DefaultMirrorPrefix)
	if err != nil {
		t.Fatalf("rewrite manifest: %v", err)
	}
	if m.URL != "https://gh-proxy.com/github.com/SivonLi/Tally/releases/download/v0.6.0/tally.tar.gz" {
		t.Fatalf("unexpected rewritten main URL: %s", m.URL)
	}
	if len(m.Deltas) != 1 || m.Deltas[0].URL != "https://gh-proxy.com/github.com/SivonLi/Tally/releases/download/v0.6.0/tally.delta" {
		t.Fatalf("unexpected rewritten delta URL: %+v", m.Deltas)
	}
	if m.Size != 1234 || m.Signature != "sig-main" || m.Deltas[0].Signature != "sig-delta" {
		t.Fatalf("signature or size altered: %+v", m)
	}
	if len(rewritten) == 0 {
		t.Fatal("expected non-empty rewritten JSON")
	}
}

func TestSourceMirrorFirstAndFallback(t *testing.T) {
	pubKey, priv := generateTestKeyPair(t)
	payload := []byte("signed-archive-bytes")
	sig := signPayload(priv, payload)

	var mirrorHits, githubHits atomic.Int32
	var mirrorFail atomic.Bool

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		manifestJSON := func() []byte {
			b, _ := json.Marshal(Manifest{
				Version:   "0.6.0",
				Notes:     "Mirror first test",
				Date:      "2026-12-24T00:00:00Z",
				URL:       srv.URL + "/gh/SivonLi/Tally/releases/download/v0.6.0/tally.tar.gz",
				Size:      int64(len(payload)),
				Signature: sig,
			})
			return b
		}
		switch r.URL.Path {
		case "/mirror/SivonLi/Tally/releases/latest/download/update-darwin-arm64.json":
			mirrorHits.Add(1)
			if mirrorFail.Load() {
				w.WriteHeader(http.StatusBadGateway)
				return
			}
			_, _ = w.Write(manifestJSON())
		case "/gh/SivonLi/Tally/releases/latest/download/update-darwin-arm64.json":
			githubHits.Add(1)
			_, _ = w.Write(manifestJSON())
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	src := NewSource(SourceConfig{
		Repo:         "SivonLi/Tally",
		Target:       "darwin-arm64",
		PublicKey:    pubKey,
		CacheDir:     t.TempDir(),
		GitHubOrigin: srv.URL + "/gh/",
		MirrorPrefix: srv.URL + "/mirror/",
		HTTPClient:   srv.Client(),
	})

	// 1. 默认自动渠道：优先命中镜像，不请求 GitHub。
	rc, err := src.Manifest(context.Background(), false)
	if err != nil {
		t.Fatalf("manifest via mirror: %v", err)
	}
	raw, _ := io.ReadAll(rc)
	rc.Close()
	if mirrorHits.Load() != 1 || githubHits.Load() != 0 {
		t.Fatalf("expected mirror=1 github=0, got mirror=%d github=%d", mirrorHits.Load(), githubHits.Load())
	}
	var m Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if m.URL != srv.URL+"/mirror/SivonLi/Tally/releases/download/v0.6.0/tally.tar.gz" {
		t.Fatalf("expected rewritten mirror URL, got %s", m.URL)
	}

	// 2. 镜像失败时，自动回退到 GitHub 直连。
	mirrorFail.Store(true)
	rc2, err := src.Manifest(context.Background(), false)
	if err != nil {
		t.Fatalf("manifest fallback to github: %v", err)
	}
	raw2, _ := io.ReadAll(rc2)
	rc2.Close()
	if mirrorHits.Load() != 2 || githubHits.Load() != 1 {
		t.Fatalf("expected mirror=2 github=1, got mirror=%d github=%d", mirrorHits.Load(), githubHits.Load())
	}
	var m2 Manifest
	if err := json.Unmarshal(raw2, &m2); err != nil {
		t.Fatalf("unmarshal fallback: %v", err)
	}
	if m2.URL != srv.URL+"/gh/SivonLi/Tally/releases/download/v0.6.0/tally.tar.gz" {
		t.Fatalf("expected github URL on fallback, got %s", m2.URL)
	}
}

func TestManagerAutoDownloadThenUserConfirmInstallUsesCache(t *testing.T) {
	pubKey, priv := generateTestKeyPair(t)
	deltaPayload := []byte("delta-patch-bytes-for-0.6.0")
	deltaSig := signPayload(priv, deltaPayload)
	archivePayload := []byte("full-archive-bytes-for-0.6.0")
	archiveSig := signPayload(priv, archivePayload)

	var deltaDownloads atomic.Int32
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/mirror/SivonLi/Tally/releases/latest/download/update-darwin-arm64.json":
			b, _ := json.Marshal(Manifest{
				Version:   "0.6.0",
				Notes:     "### Added\n- Auto-download update workflow",
				Date:      "2026-12-24T02:00:00Z",
				URL:       srv.URL + "/gh/SivonLi/Tally/releases/download/v0.6.0/tally.tar.gz",
				Size:      int64(len(archivePayload)),
				Signature: archiveSig,
				Deltas: []Delta{
					{
						From:      "0.5.1",
						URL:       srv.URL + "/gh/SivonLi/Tally/releases/download/v0.6.0/tally.delta",
						Size:      int64(len(deltaPayload)),
						Signature: deltaSig,
					},
				},
			})
			_, _ = w.Write(b)
		case "/mirror/SivonLi/Tally/releases/download/v0.6.0/tally.delta":
			deltaDownloads.Add(1)
			_, _ = w.Write(deltaPayload)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	cacheDir := filepath.Join(dir, "cache")
	prefsPath := filepath.Join(dir, "update_settings.json")

	readyCh := make(chan Snapshot, 1)
	relaunchCh := make(chan struct{}, 1)
	backend := &fakeBackend{
		enabled:    true,
		currentVer: "0.5.1",
		onRelaunch: relaunchCh,
	}

	var mgr *Manager
	src := NewSource(SourceConfig{
		Repo:         "SivonLi/Tally",
		Target:       "darwin-arm64",
		PublicKey:    pubKey,
		CacheDir:     cacheDir,
		GitHubOrigin: srv.URL + "/gh/",
		MirrorPrefix: srv.URL + "/mirror/",
		Channel: func() string {
			if mgr == nil {
				return ChannelAuto
			}
			return mgr.Channel()
		},
		HTTPClient: srv.Client(),
	})

	mgr = NewManager(ManagerConfig{
		CurrentVersion: "0.5.1",
		PrefsPath:      prefsPath,
		Source:         src,
		Backend:        backend,
		OnChange: func(snap Snapshot) {
			if snap.Phase == PhaseReadyToInstall {
				select {
				case readyCh <- snap:
				default:
				}
			}
		},
	})
	defer mgr.Stop()

	// 后台静默检查应自动下载 delta 并停留在待用户确认安装状态。
	mgr.CheckBackground()

	select {
	case snap := <-readyCh:
		if snap.Version != "0.6.0" || !snap.IsDelta || snap.Downloaded != int64(len(deltaPayload)) {
			t.Fatalf("unexpected ready snapshot: %+v", snap)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for ready state; current=%+v", mgr.Snapshot())
	}

	// 用户尚未确认前，绝不能触发安装或重启。
	backend.mu.Lock()
	if backend.installCalls != 0 || backend.relaunchCalls != 0 {
		t.Fatalf("install/relaunch triggered before user confirmation: install=%d relaunch=%d", backend.installCalls, backend.relaunchCalls)
	}
	backend.mu.Unlock()
	if deltaDownloads.Load() != 1 {
		t.Fatalf("expected exactly 1 network download, got %d", deltaDownloads.Load())
	}

	// 用户确认安装后，直接命中本地缓存（网络下载次数仍为 1），随后重启。
	mgr.InstallReady()
	select {
	case <-relaunchCh:
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for relaunch; current=%+v", mgr.Snapshot())
	}

	if deltaDownloads.Load() != 1 {
		t.Fatalf("expected cache hit on install without second download, got %d", deltaDownloads.Load())
	}
	backend.mu.Lock()
	if backend.installCalls != 1 || backend.relaunchCalls != 1 || string(backend.lastInstalled) != string(deltaPayload) {
		t.Fatalf("unexpected install result: calls=%d relaunch=%d payload=%q", backend.installCalls, backend.relaunchCalls, string(backend.lastInstalled))
	}
	backend.mu.Unlock()
}

func TestSourceRejectsTamperedSignatureAndCleansOldCache(t *testing.T) {
	pubKey, priv := generateTestKeyPair(t)
	validPayload := []byte("valid-update-data")
	validSig := signPayload(priv, validPayload)
	tamperedPayload := []byte("tampered-update-data")

	var serveTampered atomic.Bool
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if serveTampered.Load() {
			_, _ = w.Write(tamperedPayload)
			return
		}
		_, _ = w.Write(validPayload)
	}))
	defer srv.Close()

	cacheDir := t.TempDir()
	src := NewSource(SourceConfig{
		Repo:       "SivonLi/Tally",
		Target:     "darwin-arm64",
		PublicKey:  pubKey,
		CacheDir:   cacheDir,
		HTTPClient: srv.Client(),
	})

	manifest := Manifest{
		Version:   "0.6.0",
		URL:       srv.URL + "/tally.tar.gz",
		Size:      int64(len(validPayload)),
		Signature: validSig,
	}

	// 1. 篡改包体必须被签名校验拦截，不得落盘缓存。
	serveTampered.Store(true)
	manifestBad := manifest
	manifestBad.Size = int64(len(tamperedPayload))
	if _, err := src.DownloadToCache(context.Background(), "0.5.1", manifestBad, nil, ChannelMirror, nil); err == nil {
		t.Fatal("expected signature verification failure for tampered payload")
	}

	// 2. 合法包体正常缓存，且 LoadCachedReady 在旧版本下能恢复、升级到 0.6.0 后自动清理。
	serveTampered.Store(false)
	if _, err := src.DownloadToCache(context.Background(), "0.5.1", manifest, nil, ChannelMirror, nil); err != nil {
		t.Fatalf("download valid payload: %v", err)
	}
	cached, err := src.LoadCachedReady("0.5.1")
	if err != nil || cached == nil || cached.Version != "0.6.0" {
		t.Fatalf("expected cached 0.6.0, got %+v, err=%v", cached, err)
	}
	afterUpgrade, err := src.LoadCachedReady("0.6.0")
	if err != nil || afterUpgrade != nil {
		t.Fatalf("expected old cache cleaned after upgrading to 0.6.0, got %+v, err=%v", afterUpgrade, err)
	}
	if _, err := os.Stat(filepath.Join(cacheDir, "0.6.0")); !os.IsNotExist(err) {
		t.Fatalf("expected cache directory removed, stat err=%v", err)
	}
}

func TestManagerManualModeWaitsForDownloadClick(t *testing.T) {
	pubKey, priv := generateTestKeyPair(t)
	payload := []byte("manual-archive-bytes")
	sig := signPayload(priv, payload)

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/mirror/SivonLi/Tally/releases/latest/download/update-darwin-arm64.json":
			b, _ := json.Marshal(Manifest{
				Version:   "0.6.1",
				Notes:     "Manual mode notes",
				Date:      "2026-12-24T03:00:00Z",
				URL:       srv.URL + "/gh/SivonLi/Tally/releases/download/v0.6.1/tally.tar.gz",
				Size:      int64(len(payload)),
				Signature: sig,
			})
			_, _ = w.Write(b)
		case "/mirror/SivonLi/Tally/releases/download/v0.6.1/tally.tar.gz":
			_, _ = w.Write(payload)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	prefsPath := filepath.Join(dir, "update_settings.json")
	if err := SavePreferences(prefsPath, Preferences{AutoCheck: false, Channel: ChannelAuto}); err != nil {
		t.Fatal(err)
	}

	availCh := make(chan Snapshot, 1)
	readyCh := make(chan Snapshot, 1)
	backend := &fakeBackend{enabled: true, currentVer: "0.5.1"}
	src := NewSource(SourceConfig{
		Repo:         "SivonLi/Tally",
		Target:       "darwin-arm64",
		PublicKey:    pubKey,
		CacheDir:     filepath.Join(dir, "cache"),
		GitHubOrigin: srv.URL + "/gh/",
		MirrorPrefix: srv.URL + "/mirror/",
		HTTPClient:   srv.Client(),
	})

	mgr := NewManager(ManagerConfig{
		CurrentVersion: "0.5.1",
		PrefsPath:      prefsPath,
		Source:         src,
		Backend:        backend,
		OnChange: func(snap Snapshot) {
			switch snap.Phase {
			case PhaseAvailable:
				select {
				case availCh <- snap:
				default:
				}
			case PhaseReadyToInstall:
				select {
				case readyCh <- snap:
				default:
				}
			}
		},
	})
	defer mgr.Stop()

	mgr.CheckManual()
	select {
	case snap := <-availCh:
		if snap.Version != "0.6.1" {
			t.Fatalf("unexpected available version: %+v", snap)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for PhaseAvailable; current=%+v", mgr.Snapshot())
	}

	mgr.DownloadAvailable()
	select {
	case snap := <-readyCh:
		if snap.Version != "0.6.1" {
			t.Fatalf("unexpected ready version: %+v", snap)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for PhaseReadyToInstall; current=%+v", mgr.Snapshot())
	}
}
