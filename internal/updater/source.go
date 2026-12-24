package updater

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/netproxy"
)

const (
	defaultProbeTimeout = 10 * time.Second
	cachedMetaFile      = "cached.json"
	cachedManifestFile  = "manifest.json"
)

// CachedUpdate 描述已下载并验签落盘的待安装更新包元数据。
type CachedUpdate struct {
	Version     string    `json:"version"`
	Notes       string    `json:"notes,omitempty"`
	Date        time.Time `json:"date,omitempty"`
	AssetURL    string    `json:"asset_url"`
	FileName    string    `json:"file_name"`
	Size        int64     `json:"size"`
	Signature   string    `json:"signature"`
	IsDelta     bool      `json:"is_delta"`
	Channel     string    `json:"channel"`
	ManifestRaw []byte    `json:"-"`
	FilePath    string    `json:"-"`
}

// SourceConfig 配置双渠道 + 本地缓存更新源。
type SourceConfig struct {
	Repo         string
	Target       string
	PublicKey    string
	CacheDir     string
	GitHubOrigin string
	MirrorPrefix string
	Channel      func() string
	HTTPClient   *http.Client
	ProbeTimeout time.Duration
}

// Source 实现 mygo.UpdateSource：支持镜像优先/回退双渠道、本地签名缓存命中及离线缓存安装。
type Source struct {
	repo         string
	target       string
	pubKey       ed25519.PublicKey
	pubKeyErr    error
	cacheDir     string
	githubOrigin string
	mirrorPrefix string
	channelFn    func() string
	client       *http.Client
	probeTimeout time.Duration

	mu              sync.RWMutex
	lastManifest    *Manifest
	lastManifestRaw []byte
	lastChannel     string
	cached          *CachedUpdate
	preferCached    bool
}

// NewSource 创建双渠道更新源。
func NewSource(cfg SourceConfig) *Source {
	target := strings.TrimSpace(cfg.Target)
	if target == "" {
		target = runtime.GOOS + "-" + runtime.GOARCH
	}
	ghOrigin := strings.TrimSpace(cfg.GitHubOrigin)
	if ghOrigin == "" {
		ghOrigin = DefaultGitHubOrigin
	}
	if !strings.HasSuffix(ghOrigin, "/") {
		ghOrigin += "/"
	}
	mirrorPrefix := strings.TrimSpace(cfg.MirrorPrefix)
	if mirrorPrefix == "" {
		mirrorPrefix = DefaultMirrorPrefix
	}
	if !strings.HasSuffix(mirrorPrefix, "/") {
		mirrorPrefix += "/"
	}
	probeTimeout := cfg.ProbeTimeout
	if probeTimeout <= 0 {
		probeTimeout = defaultProbeTimeout
	}
	client := cfg.HTTPClient
	if client == nil {
		client = &http.Client{
			Transport: netproxy.Transport().Clone(),
		}
	}
	pub, pubErr := ParsePublicKey(cfg.PublicKey)
	return &Source{
		repo:         strings.Trim(strings.TrimSpace(cfg.Repo), "/"),
		target:       target,
		pubKey:       pub,
		pubKeyErr:    pubErr,
		cacheDir:     strings.TrimSpace(cfg.CacheDir),
		githubOrigin: ghOrigin,
		mirrorPrefix: mirrorPrefix,
		channelFn:    cfg.Channel,
		client:       client,
		probeTimeout: probeTimeout,
	}
}

func (s *Source) currentChannel() string {
	if s.channelFn == nil {
		return ChannelAuto
	}
	return NormalizeChannel(s.channelFn())
}

// LastManifest 返回最近一次成功拉取的清单及其命中渠道。
func (s *Source) LastManifest() (*Manifest, []byte, string) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.lastManifest == nil {
		return nil, nil, s.lastChannel
	}
	cp := *s.lastManifest
	raw := append([]byte(nil), s.lastManifestRaw...)
	return &cp, raw, s.lastChannel
}

// SetPreferCached 控制 Manifest() 是否优先返回已验证缓存的清单（用于断网或确认安装阶段快速衔接）。
func (s *Source) SetPreferCached(on bool) {
	s.mu.Lock()
	s.preferCached = on
	s.mu.Unlock()
}

// SetCached 登记当前已下载并验证通过的缓存更新。
func (s *Source) SetCached(c *CachedUpdate) {
	s.mu.Lock()
	if c == nil {
		s.cached = nil
	} else {
		cp := *c
		s.cached = &cp
	}
	s.mu.Unlock()
}

// Manifest 实现 mygo.UpdateSource.Manifest。
func (s *Source) Manifest(ctx context.Context, _ bool) (io.ReadCloser, error) {
	s.mu.RLock()
	preferCached := s.preferCached
	cached := s.cached
	s.mu.RUnlock()
	if preferCached && cached != nil && len(cached.ManifestRaw) > 0 {
		return io.NopCloser(bytes.NewReader(cached.ManifestRaw)), nil
	}

	channels := s.channelOrder()
	var errs []error
	for _, ch := range channels {
		raw, manifest, err := s.fetchManifestFromChannel(ctx, ch)
		if err == nil {
			s.mu.Lock()
			mCopy := manifest
			s.lastManifest = &mCopy
			s.lastManifestRaw = append([]byte(nil), raw...)
			s.lastChannel = ch
			s.mu.Unlock()
			return io.NopCloser(bytes.NewReader(raw)), nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		errs = append(errs, fmt.Errorf("%s: %w", ch, err))
	}
	return nil, errors.Join(errs...)
}

func (s *Source) channelOrder() []string {
	switch s.currentChannel() {
	case ChannelMirror:
		return []string{ChannelMirror}
	case ChannelGitHub:
		return []string{ChannelGitHub}
	default:
		// 自动模式：优先使用镜像站加速，失败或超时自动回退 GitHub 直连。
		return []string{ChannelMirror, ChannelGitHub}
	}
}

func (s *Source) manifestURL(channel string) string {
	rel := fmt.Sprintf("%s/releases/latest/download/update-%s.json", s.repo, s.target)
	if channel == ChannelMirror {
		return s.mirrorPrefix + rel
	}
	return s.githubOrigin + rel
}

func (s *Source) fetchManifestFromChannel(ctx context.Context, channel string) ([]byte, Manifest, error) {
	reqCtx, cancel := context.WithTimeout(ctx, s.probeTimeout)
	defer cancel()

	body, err := s.httpGet(reqCtx, s.manifestURL(channel))
	if err != nil {
		return nil, Manifest{}, err
	}
	defer body.Close()

	raw, err := io.ReadAll(io.LimitReader(body, MaxManifestSize+1))
	if err != nil {
		return nil, Manifest{}, err
	}
	if int64(len(raw)) > MaxManifestSize {
		return nil, Manifest{}, errors.New("update manifest exceeds maximum size")
	}

	if channel == ChannelMirror {
		rewritten, manifest, err := RewriteManifestForMirror(raw, s.githubOrigin, s.mirrorPrefix)
		if err != nil {
			return nil, Manifest{}, err
		}
		return rewritten, manifest, nil
	}

	var m Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, Manifest{}, fmt.Errorf("parse manifest: %w", err)
	}
	if m.Version == "" || m.URL == "" || m.Signature == "" {
		return nil, Manifest{}, errors.New("incomplete update manifest")
	}
	return raw, m, nil
}

// Open 实现 mygo.UpdateSource.Open：优先命中已校验的本地缓存文件，未命中时走网络下载（自动模式支持镜像/直连互备）。
func (s *Source) Open(ctx context.Context, rawURL string) (io.ReadCloser, error) {
	if cachedPath := s.matchCachedFile(rawURL); cachedPath != "" {
		f, err := os.Open(cachedPath)
		if err == nil {
			return f, nil
		}
	}
	return s.openRemoteWithFallback(ctx, rawURL)
}

func (s *Source) matchCachedFile(rawURL string) string {
	s.mu.RLock()
	cached := s.cached
	s.mu.RUnlock()
	if cached == nil || cached.FilePath == "" {
		return ""
	}
	if cached.AssetURL != rawURL {
		// 兼容镜像地址与 GitHub 原地址指向同一资产文件的情况。
		altMirror := RewriteURLForMirror(rawURL, s.githubOrigin, s.mirrorPrefix)
		altGitHub := RewriteURLForGitHub(rawURL, s.githubOrigin, s.mirrorPrefix)
		if cached.AssetURL != altMirror && cached.AssetURL != altGitHub {
			return ""
		}
	}
	info, err := os.Stat(cached.FilePath)
	if err != nil || info.IsDir() || info.Size() != cached.Size {
		return ""
	}
	return cached.FilePath
}

func (s *Source) openRemoteWithFallback(ctx context.Context, rawURL string) (io.ReadCloser, error) {
	rc, err := s.httpGet(ctx, rawURL)
	if err == nil || ctx.Err() != nil {
		return rc, err
	}
	if s.currentChannel() != ChannelAuto {
		return nil, err
	}
	var fallbackURL string
	switch {
	case strings.HasPrefix(rawURL, s.mirrorPrefix):
		fallbackURL = RewriteURLForGitHub(rawURL, s.githubOrigin, s.mirrorPrefix)
	case strings.HasPrefix(rawURL, s.githubOrigin):
		fallbackURL = RewriteURLForMirror(rawURL, s.githubOrigin, s.mirrorPrefix)
	}
	if fallbackURL == "" || fallbackURL == rawURL {
		return nil, err
	}
	fallbackRC, fbErr := s.httpGet(ctx, fallbackURL)
	if fbErr != nil {
		return nil, errors.Join(err, fbErr)
	}
	return fallbackRC, nil
}

func (s *Source) httpGet(ctx context.Context, rawURL string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "mygo-updater")
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("GET %s: %s", rawURL, resp.Status)
	}
	return resp.Body, nil
}

// DownloadToCache 将新版本包体下载到缓存目录并完成大小与 Ed25519 签名预校验。
// 下载与校验过程不修改应用程序安装目录。
func (s *Source) DownloadToCache(
	ctx context.Context,
	currentVersion string,
	manifest Manifest,
	manifestRaw []byte,
	channel string,
	progress func(downloaded, total int64, isDelta bool),
) (*CachedUpdate, error) {
	if s.pubKeyErr != nil {
		return nil, s.pubKeyErr
	}
	if s.cacheDir == "" {
		return nil, errors.New("update cache directory is not configured")
	}

	assetURL := manifest.URL
	assetSize := manifest.Size
	assetSig := manifest.Signature
	isDelta := false
	if d := manifest.FindDelta(currentVersion); d != nil && d.URL != "" && d.Size > 0 && d.Signature != "" {
		assetURL = d.URL
		assetSize = d.Size
		assetSig = d.Signature
		isDelta = true
	}
	if assetSize <= 0 || assetSize > MaxArchiveSize {
		return nil, fmt.Errorf("invalid update asset size: %d", assetSize)
	}

	fileName := safeAssetFileName(assetURL, isDelta)
	verDir := filepath.Join(s.cacheDir, sanitizeVersionDir(manifest.Version))
	if err := os.MkdirAll(verDir, 0o755); err != nil {
		return nil, err
	}
	finalPath := filepath.Join(verDir, fileName)

	// 若本地已有同版本且通过验签的完整缓存，直接复用。
	if verifyCachedFile(finalPath, assetSize, assetSig, s.pubKey) == nil {
		if progress != nil {
			progress(assetSize, assetSize, isDelta)
		}
		return s.persistCacheMeta(verDir, manifest, manifestRaw, assetURL, fileName, finalPath, assetSize, assetSig, isDelta, channel)
	}

	partPath := finalPath + ".part"
	_ = os.Remove(partPath)

	body, err := s.openRemoteWithFallback(ctx, assetURL)
	if err != nil {
		return nil, err
	}
	defer body.Close()

	f, err := os.Create(partPath)
	if err != nil {
		return nil, err
	}
	hasher := sha256.New()
	reader := &progressReader{
		r:       io.LimitReader(body, assetSize+1),
		total:   assetSize,
		isDelta: isDelta,
		fn:      progress,
	}
	written, copyErr := io.Copy(io.MultiWriter(f, hasher), reader)
	closeErr := f.Close()
	if copyErr != nil {
		_ = os.Remove(partPath)
		return nil, copyErr
	}
	if closeErr != nil {
		_ = os.Remove(partPath)
		return nil, closeErr
	}
	if written != assetSize {
		_ = os.Remove(partPath)
		return nil, fmt.Errorf("downloaded %d bytes, expected %d", written, assetSize)
	}
	if err := VerifyDigestSignature(s.pubKey, hasher.Sum(nil), assetSig); err != nil {
		_ = os.Remove(partPath)
		return nil, err
	}
	if err := os.Rename(partPath, finalPath); err != nil {
		_ = os.Remove(partPath)
		return nil, err
	}
	return s.persistCacheMeta(verDir, manifest, manifestRaw, assetURL, fileName, finalPath, assetSize, assetSig, isDelta, channel)
}

func (s *Source) persistCacheMeta(
	verDir string,
	manifest Manifest,
	manifestRaw []byte,
	assetURL, fileName, finalPath string,
	assetSize int64,
	assetSig string,
	isDelta bool,
	channel string,
) (*CachedUpdate, error) {
	if len(manifestRaw) == 0 {
		encoded, err := json.Marshal(manifest)
		if err != nil {
			return nil, err
		}
		manifestRaw = encoded
	}
	parsedDate, _ := time.Parse(time.RFC3339, manifest.Date)
	meta := &CachedUpdate{
		Version:     manifest.Version,
		Notes:       manifest.Notes,
		Date:        parsedDate,
		AssetURL:    assetURL,
		FileName:    fileName,
		Size:        assetSize,
		Signature:   assetSig,
		IsDelta:     isDelta,
		Channel:     channel,
		ManifestRaw: append([]byte(nil), manifestRaw...),
		FilePath:    finalPath,
	}
	if err := os.WriteFile(filepath.Join(verDir, cachedManifestFile), manifestRaw, 0o600); err != nil {
		return nil, err
	}
	metaBytes, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(verDir, cachedMetaFile), metaBytes, 0o600); err != nil {
		return nil, err
	}
	s.SetCached(meta)
	return meta, nil
}

// LoadCachedReady 扫描缓存目录：清理 <= currentVersion 的过时缓存，并返回版本最高且通过 Ed25519 验签的就绪缓存。
func (s *Source) LoadCachedReady(currentVersion string) (*CachedUpdate, error) {
	if s.cacheDir == "" || s.pubKeyErr != nil {
		return nil, nil
	}
	entries, err := os.ReadDir(s.cacheDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var best *CachedUpdate
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		verDir := filepath.Join(s.cacheDir, e.Name())
		metaRaw, err := os.ReadFile(filepath.Join(verDir, cachedMetaFile))
		if err != nil {
			continue
		}
		var meta CachedUpdate
		if err := json.Unmarshal(metaRaw, &meta); err != nil || meta.Version == "" || meta.FileName == "" {
			_ = os.RemoveAll(verDir)
			continue
		}
		if CompareVersions(meta.Version, currentVersion) <= 0 {
			_ = os.RemoveAll(verDir)
			continue
		}
		filePath := filepath.Join(verDir, filepath.Base(meta.FileName))
		if verifyCachedFile(filePath, meta.Size, meta.Signature, s.pubKey) != nil {
			_ = os.RemoveAll(verDir)
			continue
		}
		manifestRaw, err := os.ReadFile(filepath.Join(verDir, cachedManifestFile))
		if err != nil || len(manifestRaw) == 0 {
			_ = os.RemoveAll(verDir)
			continue
		}
		meta.FilePath = filePath
		meta.ManifestRaw = manifestRaw
		if best == nil || CompareVersions(meta.Version, best.Version) > 0 {
			cp := meta
			best = &cp
		}
	}
	s.SetCached(best)
	return best, nil
}

// RemoveVersionCache 删除指定版本的本地更新缓存。
func (s *Source) RemoveVersionCache(version string) {
	if s.cacheDir == "" || strings.TrimSpace(version) == "" {
		return
	}
	_ = os.RemoveAll(filepath.Join(s.cacheDir, sanitizeVersionDir(version)))
	s.mu.Lock()
	if s.cached != nil && s.cached.Version == version {
		s.cached = nil
	}
	s.mu.Unlock()
}

func verifyCachedFile(filePath string, expectedSize int64, signature string, pub ed25519.PublicKey) error {
	f, err := os.Open(filePath)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if info.Size() != expectedSize {
		return fmt.Errorf("cached file size %d != %d", info.Size(), expectedSize)
	}
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	return VerifyDigestSignature(pub, h.Sum(nil), signature)
}

func safeAssetFileName(rawURL string, isDelta bool) string {
	if u, err := url.Parse(rawURL); err == nil {
		base := path.Base(u.Path)
		if base != "" && base != "." && base != "/" {
			return base
		}
	}
	if isDelta {
		return "update.delta"
	}
	return "update.tar.gz"
}

func sanitizeVersionDir(version string) string {
	clean := strings.TrimPrefix(strings.TrimSpace(version), "v")
	clean = strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '-' || r == '_' {
			return r
		}
		return '_'
	}, clean)
	if clean == "" {
		return "unknown"
	}
	return clean
}

type progressReader struct {
	r       io.Reader
	n       int64
	total   int64
	isDelta bool
	fn      func(downloaded, total int64, isDelta bool)
	last    time.Time
}

func (p *progressReader) Read(b []byte) (int, error) {
	n, err := p.r.Read(b)
	p.n += int64(n)
	if p.fn != nil && (err != nil || p.n == p.total || time.Since(p.last) >= 80*time.Millisecond) {
		p.last = time.Now()
		p.fn(p.n, p.total, p.isDelta)
	}
	return n, err
}
