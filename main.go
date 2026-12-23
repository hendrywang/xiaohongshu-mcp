package main

import (
	"flag"
	"os"
	_ "time/tzdata" // 精简镜像没有时区数据，缺失时每周刷新会按 UTC 触发

	"github.com/sirupsen/logrus"
	"github.com/xpzouying/xiaohongshu-mcp/browser"
	"github.com/xpzouying/xiaohongshu-mcp/configs"
	"github.com/xpzouying/xiaohongshu-mcp/cookies"
	"github.com/xpzouying/xiaohongshu-mcp/update"
)

// version 构建版本号，发布时通过 -ldflags "-X main.version=vX.Y.Z" 注入。
var version = "dev"

func main() {
	var (
		headless bool
		port     string
		token    string
	)
	flag.BoolVar(&headless, "headless", true, "是否无头模式")
	flag.StringVar(&port, "port", ":18060", "端口")
	flag.StringVar(&token, "token", "", "鉴权 Token，留空则读取 AUTH_TOKEN")
	flag.Parse()
	if token == "" {
		token = os.Getenv("AUTH_TOKEN")
	}

	logrus.Infof("xiaohongshu-mcp version: %s", version)

	// 启动时就选定并备好浏览器，缺它直接退出，不拖到第一个请求才失败。
	bin, err := browser.Resolve()
	if err != nil {
		logrus.Fatalf("%v", err)
	}
	logrus.Infof("using browser binary: %s (system=%t)", bin.Path, bin.System)

	configs.InitHeadless(headless)
	// 入口层解析出 seed 和代理，经 configs 透传给浏览器工厂。
	// seed 取值：环境变量 > 会话文件 > 新生成并写回，保证同一账号每次启动一致。
	configs.SetFingerprintSeed(configs.ResolveFingerprintSeed(
		cookies.NewLoadCookie(cookies.GetCookiesFilePath())))
	configs.SetProxy(configs.ProxyFromEnv())

	// 初始化服务
	xiaohongshuService := NewXiaohongshuService()

	// 创建并启动应用服务器
	store, err := OpenStudioStore(studioDataDir())
	if err != nil {
		logrus.Fatalf("%v", err)
	}
	appServer := NewAppServer(xiaohongshuService, token, store)
	restart, err := appServer.Start(port)
	if err != nil {
		logrus.Fatalf("failed to run server: %v", err)
	}
	if restart {
		os.Exit(update.RestartExitCode)
	}
}
