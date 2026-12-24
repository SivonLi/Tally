package updater

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

const (
	// DefaultGitHubOrigin 是 GitHub 主站前缀。
	DefaultGitHubOrigin = "https://github.com/"
	// DefaultMirrorPrefix 是中国镜像（gh-proxy.com）前缀。
	DefaultMirrorPrefix = "https://gh-proxy.com/github.com/"
	// MaxManifestSize 与 MyGo 更新器保持一致（1 MiB）。
	MaxManifestSize = 1 << 20
	// MaxArchiveSize 与 MyGo 更新器保持一致（1 GiB）。
	MaxArchiveSize = 1 << 30
)

// Manifest 对应 MyGo `mygo build` 生成的 update-<target>.json 清单格式。
type Manifest struct {
	Version   string    `json:"version"`
	Notes     string    `json:"notes,omitempty"`
	Date      string    `json:"date,omitempty"`
	URL       string    `json:"url"`
	Size      int64     `json:"size"`
	Signature string    `json:"signature"`
	Deltas    []Delta   `json:"deltas,omitempty"`
	Previous  []Archive `json:"previous,omitempty"`
}

// Delta 描述从旧版本到新版本的增量补丁包。
type Delta struct {
	From      string `json:"from"`
	URL       string `json:"url"`
	Size      int64  `json:"size"`
	Signature string `json:"signature"`
}

// Archive 描述历史版本归档信息。
type Archive struct {
	Version   string `json:"version"`
	URL       string `json:"url"`
	Size      int64  `json:"size"`
	Signature string `json:"signature"`
}

// FindDelta 返回适用于当前运行版本的增量更新条目，无匹配时返回 nil。
func (m *Manifest) FindDelta(current string) *Delta {
	if m == nil {
		return nil
	}
	norm := strings.TrimPrefix(strings.TrimSpace(current), "v")
	for i := range m.Deltas {
		if strings.TrimPrefix(strings.TrimSpace(m.Deltas[i].From), "v") == norm {
			return &m.Deltas[i]
		}
	}
	return nil
}

// RewriteURLForMirror 将以 githubOrigin 开头的地址改写为 mirrorPrefix 开头。
func RewriteURLForMirror(rawURL, githubOrigin, mirrorPrefix string) string {
	if githubOrigin == "" {
		githubOrigin = DefaultGitHubOrigin
	}
	if mirrorPrefix == "" {
		mirrorPrefix = DefaultMirrorPrefix
	}
	if strings.HasPrefix(rawURL, githubOrigin) {
		return mirrorPrefix + strings.TrimPrefix(rawURL, githubOrigin)
	}
	return rawURL
}

// RewriteURLForGitHub 将镜像前缀地址还原为 GitHub 原地址。
func RewriteURLForGitHub(rawURL, githubOrigin, mirrorPrefix string) string {
	if githubOrigin == "" {
		githubOrigin = DefaultGitHubOrigin
	}
	if mirrorPrefix == "" {
		mirrorPrefix = DefaultMirrorPrefix
	}
	if strings.HasPrefix(rawURL, mirrorPrefix) {
		return githubOrigin + strings.TrimPrefix(rawURL, mirrorPrefix)
	}
	return rawURL
}

// RewriteManifestForMirror 改写清单中所有以 githubOrigin 开头的下载链接为镜像地址，
// 保持版本号、大小、签名、更新说明与发布日期原样不变。
func RewriteManifestForMirror(raw []byte, githubOrigin, mirrorPrefix string) ([]byte, Manifest, error) {
	var m Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, Manifest{}, fmt.Errorf("parse manifest: %w", err)
	}
	if m.Version == "" || m.URL == "" || m.Signature == "" {
		return nil, Manifest{}, errors.New("incomplete update manifest")
	}
	m.URL = RewriteURLForMirror(m.URL, githubOrigin, mirrorPrefix)
	for i := range m.Deltas {
		m.Deltas[i].URL = RewriteURLForMirror(m.Deltas[i].URL, githubOrigin, mirrorPrefix)
	}
	for i := range m.Previous {
		m.Previous[i].URL = RewriteURLForMirror(m.Previous[i].URL, githubOrigin, mirrorPrefix)
	}
	encoded, err := json.Marshal(m)
	if err != nil {
		return nil, Manifest{}, fmt.Errorf("encode rewritten manifest: %w", err)
	}
	return encoded, m, nil
}

// ParsePublicKey 解析 Base64 编码的 Ed25519 公钥。
func ParsePublicKey(pubKeyBase64 string) (ed25519.PublicKey, error) {
	b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(pubKeyBase64))
	if err != nil || len(b) != ed25519.PublicKeySize {
		return nil, errors.New("invalid update public key")
	}
	return ed25519.PublicKey(b), nil
}

// VerifyDigestSignature 使用 Ed25519 公钥验证文件 SHA-256 摘要签名。
func VerifyDigestSignature(pub ed25519.PublicKey, sha256Digest []byte, sigBase64 string) error {
	if len(pub) != ed25519.PublicKeySize {
		return errors.New("invalid update public key")
	}
	sig, err := base64.StdEncoding.DecodeString(strings.TrimSpace(sigBase64))
	if err != nil || !ed25519.Verify(pub, sha256Digest, sig) {
		return errors.New("update signature verification failed")
	}
	return nil
}

// CompareVersions 按语义化版本比较 a 与 b（返回 -1、0 或 1）。
func CompareVersions(a, b string) int {
	a = strings.TrimPrefix(strings.TrimSpace(a), "v")
	b = strings.TrimPrefix(strings.TrimSpace(b), "v")
	a, _, _ = strings.Cut(a, "+")
	b, _, _ = strings.Cut(b, "+")
	ar, apre, _ := strings.Cut(a, "-")
	br, bpre, _ := strings.Cut(b, "-")
	if c := compareNumericDot(ar, br); c != 0 {
		return c
	}
	switch {
	case apre == "" && bpre == "":
		return 0
	case apre == "":
		return 1
	case bpre == "":
		return -1
	default:
		return comparePreRelease(apre, bpre)
	}
}

func compareNumericDot(a, b string) int {
	as := strings.Split(a, ".")
	bs := strings.Split(b, ".")
	n := max(len(as), len(bs))
	for i := 0; i < n; i++ {
		var av, bv int
		if i < len(as) {
			av, _ = strconv.Atoi(as[i])
		}
		if i < len(bs) {
			bv, _ = strconv.Atoi(bs[i])
		}
		if av < bv {
			return -1
		}
		if av > bv {
			return 1
		}
	}
	return 0
}

func comparePreRelease(a, b string) int {
	as := strings.Split(a, ".")
	bs := strings.Split(b, ".")
	n := min(len(as), len(bs))
	for i := 0; i < n; i++ {
		ai, aErr := strconv.Atoi(as[i])
		bi, bErr := strconv.Atoi(bs[i])
		switch {
		case aErr == nil && bErr == nil:
			if ai < bi {
				return -1
			}
			if ai > bi {
				return 1
			}
		case aErr == nil:
			return -1
		case bErr == nil:
			return 1
		default:
			if as[i] < bs[i] {
				return -1
			}
			if as[i] > bs[i] {
				return 1
			}
		}
	}
	if len(as) < len(bs) {
		return -1
	}
	if len(as) > len(bs) {
		return 1
	}
	return 0
}
