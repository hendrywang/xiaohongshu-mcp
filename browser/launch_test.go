package browser

import (
	"testing"

	"github.com/go-rod/rod/lib/launcher/flags"
	"github.com/stretchr/testify/assert"
)

func TestNewLauncher(t *testing.T) {
	cfg := &browserConfig{fingerprintSeed: 12345, proxy: "http://127.0.0.1:8080"}

	win := newLauncher("windows", Binary{Path: "chrome.exe", System: true}, true, cfg)
	assert.False(t, win.Has(flags.Leakless), "leakless.exe 会被 Defender 拦截，Windows 不能启用")
	assert.False(t, win.Has("fingerprint"), "本机 Chrome 不认识指纹参数")
	assert.Equal(t, cfg.proxy, win.Get(flags.ProxyServer))

	mac := newLauncher("darwin", Binary{Path: "Chromium"}, false, cfg)
	assert.True(t, mac.Has(flags.Leakless))
	assert.False(t, mac.Has(flags.Headless))
	assert.Equal(t, "12345", mac.Get("fingerprint"))
	assert.Equal(t, "macos", mac.Get("fingerprint-platform"))

	assert.Equal(t, "windows", newLauncher("linux", Binary{Path: "chrome"}, true, cfg).Get("fingerprint-platform"))
}
