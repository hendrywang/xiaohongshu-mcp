package main

import (
	"context"
	"net"
	"net/http"
	"os"
	"os/signal"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/sirupsen/logrus"
	"github.com/xpzouying/xiaohongshu-mcp/update"
)

// AppServer 应用服务器结构体，封装所有服务和处理器
type AppServer struct {
	xiaohongshuService *XiaohongshuService
	store              *StudioStore
	exportManager      *ExportTaskManager
	feishuManager      *FeishuManager
	mcpServer          *mcp.Server
	router             *gin.Engine
	httpServer         *http.Server
	authToken          string
	updater            *update.Updater
	restart            chan struct{}
	activeRequests     atomic.Int64
}

// NewAppServer 创建新的应用服务器实例
func NewAppServer(xiaohongshuService *XiaohongshuService, authToken string, store *StudioStore) *AppServer {
	appServer := &AppServer{
		xiaohongshuService: xiaohongshuService,
		store:              store,
		exportManager:      NewExportTaskManager(store),
		feishuManager:      NewFeishuManager(),
		authToken:          authToken,
		restart:            make(chan struct{}, 1),
	}
	appServer.updater = update.New(version, appServer.busy, func() { appServer.restart <- struct{}{} })

	// 初始化 MCP Server（需要在创建 appServer 之后，因为工具注册需要访问 appServer）
	appServer.mcpServer = InitMCPServer(appServer)

	return appServer
}

// busy 判断是否有正在处理的请求或采集任务，更新会等它们结束再重启。
func (s *AppServer) busy() bool {
	return s.activeRequests.Load() > 0 || s.exportManager.HasActive()
}

// Start 启动服务器并阻塞到退出。restart 为 true 表示更新已安装，需要重新运行程序。
func (s *AppServer) Start(port string) (restart bool, err error) {
	s.router = setupRoutes(s)

	s.httpServer = &http.Server{
		Addr:    port,
		Handler: s.router,
	}

	listener, err := net.Listen("tcp", port)
	if err != nil {
		return false, err
	}
	if err := preventSleep(); err != nil {
		logrus.Warnf("无法阻止系统休眠，请在系统设置中关闭自动休眠: %v", err)
	}
	s.exportManager.Start()
	logrus.Infof("启动 HTTP 服务器: %s", port)
	s.updater.Started()

	// 启动服务器的 goroutine
	go func() {
		if err := s.httpServer.Serve(listener); err != nil && err != http.ErrServerClosed {
			logrus.Errorf("服务器启动失败: %v", err)
			os.Exit(1)
		}
	}()

	// 等待中断信号
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	select {
	case <-quit:
	case <-s.restart:
		restart = true
	}

	logrus.Infof("正在关闭服务器...")

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := s.httpServer.Shutdown(ctx); err != nil {
		logrus.Warnf("等待连接关闭超时，强制退出: %v", err)
	} else {
		logrus.Infof("服务器已优雅关闭")
	}

	return restart, nil
}
