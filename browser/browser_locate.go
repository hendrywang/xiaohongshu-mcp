package browser

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	"github.com/sirupsen/logrus"
)

// 浏览器来源，由环境变量 XHS_BROWSER 指定；留空时优先本机 Chrome，没有再用内置浏览器。
const (
	sourceEnv     = "XHS_BROWSER"
	sourceSystem  = "system"
	sourceBundled = "bundled"
)

// Binary 是选定的浏览器。System 表示本机安装的 Chrome，它不认识内置浏览器的指纹参数。
type Binary struct {
	Path   string
	System bool
}

// Resolve 选定要使用的浏览器，必要时下载内置浏览器。
func Resolve() (Binary, error) {
	return resolve(os.Getenv(sourceEnv), findSystemChrome, EnsureBrowser)
}

func resolve(source string, findSystem func() string, ensureBundled func() (string, error)) (Binary, error) {
	switch source {
	case "", sourceSystem, sourceBundled:
	default:
		return Binary{}, fmt.Errorf("%s=%q 无效，可选值为 %s 或 %s", sourceEnv, source, sourceSystem, sourceBundled)
	}

	if source != sourceBundled {
		if path := findSystem(); path != "" {
			return Binary{Path: path, System: true}, nil
		}
		if source == sourceSystem {
			return Binary{}, fmt.Errorf("%s=%s，但未找到本机 Chrome", sourceEnv, sourceSystem)
		}
	}

	path, err := ensureBundled()
	if err != nil {
		return Binary{}, err
	}
	return Binary{Path: path}, nil
}

func findSystemChrome() string {
	home, _ := os.UserHomeDir()
	for _, path := range systemChromePaths(runtime.GOOS, home, os.Getenv) {
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			return path
		}
	}
	return ""
}

// systemChromePaths 返回 Chrome 的标准安装位置。Linux 部署沿用内置浏览器，不查找。
func systemChromePaths(goos, home string, getenv func(string) string) []string {
	var paths []string
	switch goos {
	case "darwin":
		const app = "Applications/Google Chrome.app/Contents/MacOS/Google Chrome"
		paths = append(paths, "/"+app)
		if home != "" {
			paths = append(paths, filepath.Join(home, app))
		}
	case "windows":
		for _, key := range []string{"ProgramFiles", "ProgramFiles(x86)", "LocalAppData"} {
			if base := getenv(key); base != "" {
				paths = append(paths, filepath.Join(base, "Google", "Chrome", "Application", "chrome.exe"))
			}
		}
	}
	return paths
}

// packagedBrowserDir 返回随程序分发的浏览器目录，即可执行文件旁的 browser/。
func packagedBrowserDir() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		exe = real
	} else {
		logrus.Debugf("解析可执行文件路径失败: %v", err)
	}
	return filepath.Join(filepath.Dir(exe), "browser")
}
