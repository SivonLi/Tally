// Package updater 实现 Tally 的双渠道自动更新、本地签名预检缓存与两阶段安装控制器。
package updater

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	// ChannelAuto 默认渠道：优先使用中国镜像站加速，失败或超时自动回退 GitHub 直连。
	ChannelAuto = "auto"
	// ChannelMirror 固定使用中国镜像站（gh-proxy.com）。
	ChannelMirror = "mirror"
	// ChannelGitHub 固定直连 GitHub Releases。
	ChannelGitHub = "github"
)

// Preferences 保存本机设备级更新偏好（存于独立 JSON，不随业务数据库跨设备同步）。
type Preferences struct {
	AutoCheck         bool      `json:"auto_check"`
	Channel           string    `json:"channel"`
	LastCheckAt       time.Time `json:"last_check_at,omitempty"`
	LastLatestVersion string    `json:"last_latest_version,omitempty"`
	SkippedVersion    string    `json:"skipped_version,omitempty"`
}

// DefaultPreferences 返回默认更新设置：默认开启自动检查并静默下载，默认自动渠道（镜像优先）。
func DefaultPreferences() Preferences {
	return Preferences{
		AutoCheck: true,
		Channel:   ChannelAuto,
	}
}

// NormalizeChannel 将渠道值规范化为合法枚举，非法或空值回退为 ChannelAuto。
func NormalizeChannel(ch string) string {
	switch strings.TrimSpace(strings.ToLower(ch)) {
	case ChannelMirror:
		return ChannelMirror
	case ChannelGitHub:
		return ChannelGitHub
	default:
		return ChannelAuto
	}
}

// LoadPreferences 从指定路径读取更新偏好；文件不存在时返回默认配置。
func LoadPreferences(path string) (Preferences, error) {
	def := DefaultPreferences()
	if strings.TrimSpace(path) == "" {
		return def, nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return def, nil
		}
		return def, err
	}
	prefs := def
	if err := json.Unmarshal(raw, &prefs); err != nil {
		return def, err
	}
	prefs.Channel = NormalizeChannel(prefs.Channel)
	return prefs, nil
}

// SavePreferences 以原子重命名方式保存更新偏好。
func SavePreferences(path string, prefs Preferences) error {
	if strings.TrimSpace(path) == "" {
		return nil
	}
	prefs.Channel = NormalizeChannel(prefs.Channel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(prefs, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}
