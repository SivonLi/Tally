package updater

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
)

// Phase 描述更新器的当前状态阶段。
type Phase int

const (
	// PhaseDisabled 表示当前构建不支持应用内自动更新（如开发构建或安装目录不可写）。
	PhaseDisabled Phase = iota
	// PhaseIdle 表示空闲且尚未触发过检查。
	PhaseIdle
	// PhaseChecking 表示正在检查远端新版本。
	PhaseChecking
	// PhaseUpToDate 表示当前已是最新版本。
	PhaseUpToDate
	// PhaseAvailable 表示已发现新版本，尚未下载（仅手动模式）。
	PhaseAvailable
	// PhaseDownloading 表示正在后台或手动下载更新包到缓存目录。
	PhaseDownloading
	// PhaseReadyToInstall 表示更新包已下载并验签完成，等待用户确认安装。
	PhaseReadyToInstall
	// PhaseInstalling 表示用户已确认，正在安装更新并准备重启。
	PhaseInstalling
	// PhaseError 表示检查、下载或安装过程出错。
	PhaseError
)

// Snapshot 是供界面只读消费的线程安全状态快照。
type Snapshot struct {
	Phase          Phase
	CurrentVersion string
	LatestVersion  string
	Enabled        bool
	AutoCheck      bool
	Channel        string
	ActiveChannel  string
	LastCheckAt    time.Time
	Version        string
	Notes          string
	ReleaseDate    time.Time
	Downloaded     int64
	Total          int64
	IsDelta        bool
	ErrorMessage   string
}

// Backend 抽象底层 mygo.Updater 与重启调用，便于在单元测试中替换。
type Backend interface {
	Enabled() bool
	SetSource(src mygo.UpdateSource)
	Check(ctx context.Context) (*mygo.Update, error)
	Install(ctx context.Context, up *mygo.Update, progress func(downloaded, total int64)) error
	Relaunch()
}

// MyGoBackend 使用真实的 mygo.Updater 与 mygo.App.Relaunch。
type MyGoBackend struct{}

func (MyGoBackend) Enabled() bool {
	return mygo.Updater.Enabled()
}

func (MyGoBackend) SetSource(src mygo.UpdateSource) {
	mygo.Updater.SetSource(src)
}

func (MyGoBackend) Check(ctx context.Context) (*mygo.Update, error) {
	return mygo.Updater.Check(ctx)
}

func (MyGoBackend) Install(ctx context.Context, up *mygo.Update, progress func(downloaded, total int64)) error {
	return up.Install(ctx, progress)
}

func (MyGoBackend) Relaunch() {
	mygo.App.Relaunch()
}

// ManagerConfig 配置更新控制器。
type ManagerConfig struct {
	CurrentVersion string
	PrefsPath      string
	Source         *Source
	Backend        Backend
	InitialDelay   time.Duration
	CheckInterval  time.Duration
	Now            func() time.Time
	OnChange       func(Snapshot)
}

// Manager 协调后台自动检查、静默下载缓存与用户确认后的安装重启。
type Manager struct {
	mu             sync.Mutex
	currentVersion string
	prefsPath      string
	prefs          Preferences
	source         *Source
	backend        Backend
	initialDelay   time.Duration
	checkInterval  time.Duration
	now            func() time.Time
	onChange       func(Snapshot)

	enabled       bool
	phase         Phase
	activeChannel string
	pendingUpdate *mygo.Update
	pendingMan    *Manifest
	pendingRaw    []byte
	cached        *CachedUpdate
	version       string
	notes         string
	releaseDate   time.Time
	downloaded    int64
	total         int64
	isDelta       bool
	errMsg        string

	opCancel   context.CancelFunc
	opSeq      uint64
	schedStop  chan struct{}
	schedAlive bool
	stopped    bool
}

// NewManager 初始化更新控制器：加载偏好、挂载更新源、清理旧缓存并恢复已就绪缓存。
func NewManager(cfg ManagerConfig) *Manager {
	backend := cfg.Backend
	if backend == nil {
		backend = MyGoBackend{}
	}
	nowFn := cfg.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	initialDelay := cfg.InitialDelay
	if initialDelay <= 0 {
		initialDelay = 10 * time.Second
	}
	checkInterval := cfg.CheckInterval
	if checkInterval <= 0 {
		checkInterval = 24 * time.Hour
	}

	prefs, _ := LoadPreferences(cfg.PrefsPath)
	enabled := backend.Enabled()
	m := &Manager{
		currentVersion: strings.TrimPrefix(strings.TrimSpace(cfg.CurrentVersion), "v"),
		prefsPath:      cfg.PrefsPath,
		prefs:          prefs,
		source:         cfg.Source,
		backend:        backend,
		initialDelay:   initialDelay,
		checkInterval:  checkInterval,
		now:            nowFn,
		onChange:       cfg.OnChange,
		enabled:        enabled,
		phase:          PhaseIdle,
	}
	if !enabled {
		m.phase = PhaseDisabled
	}
	if cfg.Source != nil {
		backend.SetSource(cfg.Source)
		if cached, err := cfg.Source.LoadCachedReady(m.currentVersion); err == nil && cached != nil {
			if enabled {
				m.cached = cached
				m.version = cached.Version
				m.notes = cached.Notes
				m.releaseDate = cached.Date
				m.downloaded = cached.Size
				m.total = cached.Size
				m.isDelta = cached.IsDelta
				m.activeChannel = cached.Channel
				m.phase = PhaseReadyToInstall
			}
		}
	}
	return m
}

// Snapshot 返回当前状态的只读副本。
func (m *Manager) Snapshot() Snapshot {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.snapshotLocked()
}

func (m *Manager) snapshotLocked() Snapshot {
	latest := m.version
	if latest == "" {
		latest = m.prefs.LastLatestVersion
	}
	if latest == "" && m.phase == PhaseUpToDate {
		latest = m.currentVersion
	}
	return Snapshot{
		Phase:          m.phase,
		CurrentVersion: m.currentVersion,
		LatestVersion:  latest,
		Enabled:        m.enabled,
		AutoCheck:      m.prefs.AutoCheck,
		Channel:        m.prefs.Channel,
		ActiveChannel:  m.activeChannel,
		LastCheckAt:    m.prefs.LastCheckAt,
		Version:        m.version,
		Notes:          m.notes,
		ReleaseDate:    m.releaseDate,
		Downloaded:     m.downloaded,
		Total:          m.total,
		IsDelta:        m.isDelta,
		ErrorMessage:   m.errMsg,
	}
}

func (m *Manager) emit(snap Snapshot) {
	if m.onChange != nil {
		m.onChange(snap)
	}
}

// Start 按当前偏好启动后台定时自动检查；若已禁用更新或关闭自动检查则为空操作。
func (m *Manager) Start() {
	m.mu.Lock()
	if m.stopped || !m.enabled || !m.prefs.AutoCheck || m.schedAlive {
		m.mu.Unlock()
		return
	}
	stopCh := make(chan struct{})
	m.schedStop = stopCh
	m.schedAlive = true
	delay := m.initialDelay
	interval := m.checkInterval
	m.mu.Unlock()

	go m.schedulerLoop(stopCh, delay, interval)
}

// Stop 停止后台定时检查并取消进行中的网络任务。
func (m *Manager) Stop() {
	m.mu.Lock()
	m.stopped = true
	if m.schedAlive && m.schedStop != nil {
		close(m.schedStop)
		m.schedAlive = false
		m.schedStop = nil
	}
	if m.opCancel != nil {
		m.opCancel()
		m.opCancel = nil
	}
	m.mu.Unlock()
}

func (m *Manager) schedulerLoop(stopCh <-chan struct{}, delay, interval time.Duration) {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-stopCh:
		return
	case <-timer.C:
		m.CheckBackground()
	}

	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-stopCh:
			return
		case <-ticker.C:
			m.CheckBackground()
		}
	}
}

// SetAutoCheck 切换自动检查更新开关并立即持久化。
func (m *Manager) SetAutoCheck(enabled bool) error {
	m.mu.Lock()
	m.prefs.AutoCheck = enabled
	prefsCopy := m.prefs
	shouldStart := !m.stopped && m.enabled && enabled && !m.schedAlive
	shouldStop := !enabled && m.schedAlive && m.schedStop != nil
	var stopCh chan struct{}
	if shouldStop {
		stopCh = m.schedStop
		m.schedAlive = false
		m.schedStop = nil
	}
	snap := m.snapshotLocked()
	m.mu.Unlock()

	if stopCh != nil {
		close(stopCh)
	}
	err := SavePreferences(m.prefsPath, prefsCopy)
	if shouldStart {
		m.Start()
	}
	m.emit(snap)
	return err
}

// SetChannel 切换更新下载渠道并立即持久化。
func (m *Manager) SetChannel(channel string) error {
	m.mu.Lock()
	m.prefs.Channel = NormalizeChannel(channel)
	prefsCopy := m.prefs
	snap := m.snapshotLocked()
	m.mu.Unlock()

	err := SavePreferences(m.prefsPath, prefsCopy)
	m.emit(snap)
	return err
}

// Channel 返回当前配置的更新渠道（供 Source 动态读取）。
func (m *Manager) Channel() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.prefs.Channel
}

// CheckManual 由用户主动触发检查更新。
func (m *Manager) CheckManual() {
	m.startCheck(false)
}

// CheckBackground 由定时调度器静默触发检查更新（发现新版且开启自动检查时自动下载）。
func (m *Manager) CheckBackground() {
	m.startCheck(true)
}

func (m *Manager) startCheck(background bool) {
	m.mu.Lock()
	if !m.enabled || m.stopped {
		m.mu.Unlock()
		return
	}
	if m.phase == PhaseChecking || m.phase == PhaseDownloading || m.phase == PhaseInstalling {
		m.mu.Unlock()
		return
	}
	if background && !m.prefs.AutoCheck {
		m.mu.Unlock()
		return
	}
	if background && m.phase == PhaseReadyToInstall {
		// 已有下载完成待安装的版本，后台静默巡检不覆盖当前就绪提示。
		m.mu.Unlock()
		return
	}

	ctx, cancel := context.WithCancel(context.Background())
	m.opSeq++
	seq := m.opSeq
	m.opCancel = cancel
	prevPhase := m.phase
	if !background {
		m.phase = PhaseChecking
		m.errMsg = ""
	}
	snap := m.snapshotLocked()
	m.mu.Unlock()

	if !background {
		m.emit(snap)
	}

	go m.runCheck(ctx, seq, background, prevPhase)
}

func (m *Manager) runCheck(ctx context.Context, seq uint64, background bool, prevPhase Phase) {
	if m.source != nil {
		m.source.SetPreferCached(false)
	}
	up, err := m.backend.Check(ctx)

	m.mu.Lock()
	if seq != m.opSeq || m.stopped {
		m.mu.Unlock()
		return
	}
	m.opCancel = nil
	if err != nil {
		if errors.Is(err, context.Canceled) {
			m.phase = prevPhase
			if m.phase == PhaseChecking {
				m.phase = PhaseIdle
			}
			snap := m.snapshotLocked()
			m.mu.Unlock()
			m.emit(snap)
			return
		}
		if background {
			// 后台静默检查失败不打扰用户，保留既有状态。
			m.phase = prevPhase
			m.mu.Unlock()
			return
		}
		m.phase = PhaseError
		m.errMsg = err.Error()
		snap := m.snapshotLocked()
		m.mu.Unlock()
		m.emit(snap)
		return
	}

	var manifest *Manifest
	var manifestRaw []byte
	var hitChannel string
	if m.source != nil {
		manifest, manifestRaw, hitChannel = m.source.LastManifest()
	}

	latestVer := ""
	switch {
	case up != nil && strings.TrimSpace(up.Version) != "":
		latestVer = strings.TrimPrefix(strings.TrimSpace(up.Version), "v")
	case manifest != nil && strings.TrimSpace(manifest.Version) != "":
		latestVer = strings.TrimPrefix(strings.TrimSpace(manifest.Version), "v")
	default:
		latestVer = m.currentVersion
	}

	m.prefs.LastCheckAt = m.now()
	if latestVer != "" {
		m.prefs.LastLatestVersion = latestVer
	}
	prefsCopy := m.prefs
	m.mu.Unlock()
	_ = SavePreferences(m.prefsPath, prefsCopy)

	m.mu.Lock()
	if seq != m.opSeq || m.stopped {
		m.mu.Unlock()
		return
	}
	m.activeChannel = hitChannel
	if up == nil {
		m.pendingUpdate = nil
		m.pendingMan = nil
		m.pendingRaw = nil
		m.version = ""
		m.notes = ""
		m.releaseDate = time.Time{}
		m.errMsg = ""
		if m.cached != nil && CompareVersions(m.cached.Version, m.currentVersion) > 0 {
			m.phase = PhaseReadyToInstall
			m.version = m.cached.Version
			m.notes = m.cached.Notes
			m.releaseDate = m.cached.Date
		} else {
			m.phase = PhaseUpToDate
		}
		snap := m.snapshotLocked()
		m.mu.Unlock()
		m.emit(snap)
		return
	}

	if background && m.prefs.SkippedVersion != "" && CompareVersions(up.Version, m.prefs.SkippedVersion) == 0 {
		m.phase = prevPhase
		m.mu.Unlock()
		return
	}

	m.pendingUpdate = up
	m.pendingMan = manifest
	m.pendingRaw = manifestRaw
	m.version = up.Version
	m.notes = up.Notes
	m.releaseDate = up.Date
	m.errMsg = ""

	// 如果已有该版本的本地已验签缓存，直接进入待确认安装状态。
	if m.cached != nil && CompareVersions(m.cached.Version, up.Version) == 0 {
		m.downloaded = m.cached.Size
		m.total = m.cached.Size
		m.isDelta = m.cached.IsDelta
		m.phase = PhaseReadyToInstall
		snap := m.snapshotLocked()
		m.mu.Unlock()
		m.emit(snap)
		return
	}

	autoDownload := m.prefs.AutoCheck
	if !autoDownload {
		m.phase = PhaseAvailable
		snap := m.snapshotLocked()
		m.mu.Unlock()
		m.emit(snap)
		return
	}

	// 开启自动检查更新时，自动在后台下载更新包并验签缓存，完成后再提示用户确认安装。
	m.mu.Unlock()
	m.startDownload(background)
}

// DownloadAvailable 下载当前已发现的新版本到缓存目录。
func (m *Manager) DownloadAvailable() {
	m.startDownload(false)
}

func (m *Manager) startDownload(background bool) {
	m.mu.Lock()
	if !m.enabled || m.stopped || m.source == nil || m.pendingMan == nil {
		m.mu.Unlock()
		return
	}
	if m.phase == PhaseDownloading || m.phase == PhaseInstalling {
		m.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.opSeq++
	seq := m.opSeq
	m.opCancel = cancel
	manifest := *m.pendingMan
	manifestRaw := append([]byte(nil), m.pendingRaw...)
	channel := m.activeChannel
	currentVer := m.currentVersion
	m.phase = PhaseDownloading
	m.downloaded = 0
	m.total = manifest.Size
	if d := manifest.FindDelta(currentVer); d != nil {
		m.total = d.Size
		m.isDelta = true
	} else {
		m.isDelta = false
	}
	m.errMsg = ""
	snap := m.snapshotLocked()
	m.mu.Unlock()

	m.emit(snap)

	go func() {
		cached, err := m.source.DownloadToCache(ctx, currentVer, manifest, manifestRaw, channel, func(downloaded, total int64, isDelta bool) {
			m.mu.Lock()
			if seq != m.opSeq || m.phase != PhaseDownloading {
				m.mu.Unlock()
				return
			}
			m.downloaded = downloaded
			m.total = total
			m.isDelta = isDelta
			pSnap := m.snapshotLocked()
			m.mu.Unlock()
			m.emit(pSnap)
		})

		m.mu.Lock()
		if seq != m.opSeq || m.stopped {
			m.mu.Unlock()
			return
		}
		m.opCancel = nil
		if err != nil {
			if errors.Is(err, context.Canceled) {
				if m.pendingUpdate != nil {
					m.phase = PhaseAvailable
				} else {
					m.phase = PhaseIdle
				}
				cSnap := m.snapshotLocked()
				m.mu.Unlock()
				m.emit(cSnap)
				return
			}
			if background {
				// 后台静默下载失败不弹告警，留在可手动下载状态等待下次重试。
				m.phase = PhaseAvailable
				m.errMsg = ""
				bSnap := m.snapshotLocked()
				m.mu.Unlock()
				m.emit(bSnap)
				return
			}
			m.phase = PhaseError
			m.errMsg = err.Error()
			eSnap := m.snapshotLocked()
			m.mu.Unlock()
			m.emit(eSnap)
			return
		}
		m.cached = cached
		m.version = cached.Version
		m.notes = cached.Notes
		m.releaseDate = cached.Date
		m.downloaded = cached.Size
		m.total = cached.Size
		m.isDelta = cached.IsDelta
		m.errMsg = ""
		m.phase = PhaseReadyToInstall
		rSnap := m.snapshotLocked()
		m.mu.Unlock()
		m.emit(rSnap)
	}()
}

// InstallReady 在用户明确确认后，使用 MyGo 原生更新器完成验签、安装并重启应用。
func (m *Manager) InstallReady() {
	m.mu.Lock()
	if !m.enabled || m.stopped || m.phase != PhaseReadyToInstall {
		m.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.opSeq++
	seq := m.opSeq
	m.opCancel = cancel
	up := m.pendingUpdate
	m.phase = PhaseInstalling
	m.errMsg = ""
	snap := m.snapshotLocked()
	m.mu.Unlock()

	m.emit(snap)

	go func() {
		targetUpdate := up
		if targetUpdate == nil {
			// 应用重启后直接从本地缓存恢复的场景：优先读取缓存清单构造 *mygo.Update，支持离线完成安装。
			if m.source != nil {
				m.source.SetPreferCached(true)
			}
			checked, err := m.backend.Check(ctx)
			if m.source != nil {
				m.source.SetPreferCached(false)
			}
			if err != nil || checked == nil {
				m.failInstall(seq, err)
				return
			}
			targetUpdate = checked
		}

		err := m.backend.Install(ctx, targetUpdate, func(downloaded, total int64) {
			m.mu.Lock()
			if seq != m.opSeq || m.phase != PhaseInstalling {
				m.mu.Unlock()
				return
			}
			m.downloaded = downloaded
			m.total = total
			pSnap := m.snapshotLocked()
			m.mu.Unlock()
			m.emit(pSnap)
		})
		if err != nil {
			m.failInstall(seq, err)
			return
		}

		m.mu.Lock()
		if seq != m.opSeq || m.stopped {
			m.mu.Unlock()
			return
		}
		m.opCancel = nil
		m.mu.Unlock()
		m.backend.Relaunch()
	}()
}

func (m *Manager) failInstall(seq uint64, err error) {
	m.mu.Lock()
	if seq != m.opSeq || m.stopped {
		m.mu.Unlock()
		return
	}
	m.opCancel = nil
	if err == nil {
		err = errors.New("cached update is no longer available")
	}
	m.phase = PhaseError
	m.errMsg = err.Error()
	snap := m.snapshotLocked()
	m.mu.Unlock()
	m.emit(snap)
}

// Cancel 取消正在进行的检查或下载操作。
func (m *Manager) Cancel() {
	m.mu.Lock()
	cancel := m.opCancel
	m.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// SkipCurrentAvailable 跳过当前待更新版本并清理对应缓存。
func (m *Manager) SkipCurrentAvailable() error {
	m.mu.Lock()
	ver := m.version
	if ver == "" {
		m.mu.Unlock()
		return nil
	}
	m.prefs.SkippedVersion = ver
	prefsCopy := m.prefs
	m.pendingUpdate = nil
	m.pendingMan = nil
	m.pendingRaw = nil
	m.cached = nil
	m.version = ""
	m.notes = ""
	m.releaseDate = time.Time{}
	m.phase = PhaseUpToDate
	snap := m.snapshotLocked()
	m.mu.Unlock()

	if m.source != nil {
		m.source.RemoveVersionCache(ver)
	}
	err := SavePreferences(m.prefsPath, prefsCopy)
	m.emit(snap)
	return err
}
