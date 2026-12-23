package browser

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestResolve(t *testing.T) {
	const chrome, bundled = "/chrome", "/bundled"
	tests := []struct {
		name       string
		source     string
		chrome     string
		bundledErr error
		want       Binary
		wantErr    bool
	}{
		{name: "默认优先本机 Chrome", chrome: chrome, want: Binary{Path: chrome, System: true}},
		{name: "没有 Chrome 时用内置", want: Binary{Path: bundled}},
		{name: "可强制使用内置", source: sourceBundled, chrome: chrome, want: Binary{Path: bundled}},
		{name: "强制本机但未安装时报错", source: sourceSystem, wantErr: true},
		{name: "两者都没有时报错", bundledErr: errors.New("no browser"), wantErr: true},
		{name: "无效取值报错", source: "edge", chrome: chrome, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := resolve(tt.source,
				func() string { return tt.chrome },
				func() (string, error) { return bundled, tt.bundledErr })
			if tt.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestSystemChromePaths(t *testing.T) {
	env := map[string]string{"ProgramFiles": "PF", "LocalAppData": "LAD"}
	getenv := func(key string) string { return env[key] }
	suffix := filepath.Join("Google", "Chrome", "Application", "chrome.exe")

	assert.Equal(t, []string{filepath.Join("PF", suffix), filepath.Join("LAD", suffix)},
		systemChromePaths("windows", "", getenv))
	assert.Len(t, systemChromePaths("darwin", "/Users/test", getenv), 2)
	assert.Empty(t, systemChromePaths("linux", "/home/test", getenv))
}
