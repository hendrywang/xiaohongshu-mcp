package browser

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"runtime"
	"strconv"
	"strings"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/launcher"
	"github.com/go-rod/rod/lib/launcher/flags"
	"github.com/go-rod/rod/lib/proto"
	"github.com/sirupsen/logrus"
)

const acceptLanguage = "zh-CN,zh"

// Browser 是一个已启动的浏览器进程。
type Browser struct {
	browser  *rod.Browser
	launcher *launcher.Launcher
	// identity 套用到每个新页面，替换 go-rod 默认的固定旧版 UA。
	identity *proto.NetworkSetUserAgentOverride
}

// NewPage 新建页面。
func (b *Browser) NewPage() *rod.Page {
	page := b.browser.MustPage()
	if b.identity != nil {
		if err := b.identity.Call(page); err != nil {
			logrus.Warnf("设置页面标识失败: %v", err)
		}
	}
	return page
}

// Close 关闭浏览器并清理临时配置目录。
func (b *Browser) Close() {
	b.browser.MustClose()
	b.launcher.Cleanup()
}

func newLauncher(goos string, bin Binary, headless bool, cfg *browserConfig) *launcher.Launcher {
	l := launcher.New().
		Bin(bin.Path).
		Headless(headless).
		NoSandbox(true).
		// leakless.exe 会被 Windows Defender 当作有害软件拦截，导致浏览器无法启动。
		// Windows 改用 Job Object 清理浏览器进程，见 process_windows.go。
		Leakless(goos != "windows")

	if bin.System {
		l.Set("disable-blink-features", "AutomationControlled")
	} else {
		platform := "windows"
		if goos == "darwin" {
			platform = "macos"
		}
		seed := cfg.fingerprintSeed
		if seed <= 0 {
			seed = rand.Intn(89999) + 10000
		}
		// hardware-concurrency 不设，交给 seed 派生。
		l.Set("fingerprint", strconv.Itoa(seed)).
			Set("fingerprint-platform", platform).
			Set("fingerprint-brand", "Chrome")
		logrus.Infof("fingerprint enabled: platform=%s seed=%d", platform, seed)
	}

	if cfg.proxy != "" {
		l.Set(flags.ProxyServer, cfg.proxy)
		logrus.Infof("Using proxy: %s", maskProxyCredentials(cfg.proxy))
	}
	return l
}

func launch(bin Binary, headless bool, cfg *browserConfig, cookiesJSON []byte) *Browser {
	killChildrenOnExit()

	l := newLauncher(runtime.GOOS, bin, headless, cfg)
	b := &Browser{launcher: l}
	b.browser = rod.New().ControlURL(l.MustLaunch()).MustConnect()

	if len(cookiesJSON) > 0 {
		var cookies []*proto.NetworkCookie
		if err := json.Unmarshal(cookiesJSON, &cookies); err != nil {
			logrus.Warnf("failed to unmarshal cookies: %v", err)
		} else {
			b.browser.MustSetCookies(cookies...)
		}
	}

	load := loadBundledIdentity
	if bin.System {
		load = loadSystemIdentity
	}
	identity, err := load(b)
	if err != nil {
		if bin.System {
			b.Close()
			panic(fmt.Sprintf("读取本机 Chrome 标识失败，可设置 %s=%s 改用内置浏览器: %v", sourceEnv, sourceBundled, err))
		}
		logrus.Warnf("build UA override failed, skip: %v", err)
	}
	b.identity = identity
	return b
}

// loadBundledIdentity 补回内置浏览器在 go-rod 新建页面时丢失的版本信息。
func loadBundledIdentity(b *Browser) (*proto.NetworkSetUserAgentOverride, error) {
	version, err := b.browser.Version()
	if err != nil {
		return nil, err
	}
	full := strings.TrimPrefix(version.Product, "Chrome/")
	major, _, _ := strings.Cut(full, ".")
	brands := func(placeholder, version string) []*proto.EmulationUserAgentBrandVersion {
		return []*proto.EmulationUserAgentBrandVersion{
			{Brand: "Not:A-Brand", Version: placeholder},
			{Brand: "Google Chrome", Version: version},
			{Brand: "Chromium", Version: version},
		}
	}
	return &proto.NetworkSetUserAgentOverride{
		UserAgent:      version.UserAgent,
		AcceptLanguage: acceptLanguage,
		// 平台字段留空，由内置浏览器的指纹引擎填充。
		UserAgentMetadata: &proto.EmulationUserAgentMetadata{
			Brands:          brands("99", major),
			FullVersionList: brands("99.0.0.0", full),
			FullVersion:     full,
		},
	}, nil
}
