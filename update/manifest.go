// Package update 实现免安装包的自动更新：检查、校验、替换与失败回退。
package update

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

const (
	// Repo 存放安装包的 GitCode 仓库。
	Repo = "gcw_HR1gBBWY/xhs-studio-release"

	// LatestName 是仓库 main 分支上指向最新版本的文件，内容为 SignedManifest。
	LatestName = "latest.json"

	// 以下附件供 v1.0.0 客户端读取，新客户端使用 LatestName。
	ManifestName  = "manifest.json"
	SignatureName = "manifest.json.sig"
)

// 以下变量可在构建时通过 -ldflags -X 覆盖，仅用于搭建测试环境。
var (
	rawBase      = "https://raw.gitcode.com/" + Repo + "/raw/main"
	downloadBase = "https://gitcode.com/" + Repo + "/releases/download"
	publicKey    = "9SBAac8Teu5zAs4f3PQeIpvNddRPknzu+cOvipZ+AZY="
)

// Manifest 描述一个版本的更新包。签名覆盖文件原始字节，更新包再由其中的 SHA256 保证完整。
type Manifest struct {
	Version  string             `json:"version"`
	Notes    string             `json:"notes"`
	Packages map[string]Package `json:"packages"` // 键为 GOOS
}

// SignedManifest 把清单原始字节与签名放在同一文件，避免两者更新不同步。
type SignedManifest struct {
	Manifest  []byte `json:"manifest"`
	Signature string `json:"signature"`
}

// Package 是单个平台的更新包。
type Package struct {
	File   string `json:"file"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

// ParseManifest 验证签名后解析清单。
func ParseManifest(data, signature []byte) (*Manifest, error) {
	key, err := base64.StdEncoding.DecodeString(publicKey)
	if err != nil || len(key) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("更新公钥无效")
	}
	sig, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(signature)))
	if err != nil || !ed25519.Verify(key, data, sig) {
		return nil, fmt.Errorf("更新清单签名验证失败")
	}
	var m Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("解析更新清单失败: %w", err)
	}
	if _, ok := parseVersion(m.Version); !ok {
		return nil, fmt.Errorf("更新清单版本号无效: %q", m.Version)
	}
	return &m, nil
}

// ValidVersion 判断是否为 vX.Y.Z 格式的正式版本号。
func ValidVersion(v string) bool {
	_, ok := parseVersion(v)
	return ok
}

func parseVersion(v string) (parts [3]int, ok bool) {
	rest, found := strings.CutPrefix(v, "v")
	fields := strings.Split(rest, ".")
	if !found || len(fields) != 3 {
		return parts, false
	}
	for i, field := range fields {
		n, err := strconv.Atoi(field)
		if err != nil || n < 0 || strconv.Itoa(n) != field {
			return parts, false
		}
		parts[i] = n
	}
	return parts, true
}

// newer 判断 candidate 是否高于 current，任一无效时返回 false。
func newer(candidate, current string) bool {
	a, okA := parseVersion(candidate)
	b, okB := parseVersion(current)
	if !okA || !okB {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return a[i] > b[i]
		}
	}
	return false
}
