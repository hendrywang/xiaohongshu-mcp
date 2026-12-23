package main

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// setupRoutes 设置路由配置
func setupRoutes(appServer *AppServer) *gin.Engine {
	// 设置 Gin 模式
	gin.SetMode(gin.ReleaseMode)

	router := gin.New()
	router.Use(gin.Logger())
	router.Use(gin.Recovery())

	// 添加中间件
	router.Use(errorHandlingMiddleware())
	router.Use(corsMiddleware())

	// 健康检查与飞书 OAuth 回调（由飞书浏览器重定向触发，不走 Bearer Token）
	router.GET("/health", healthHandler)
	router.GET("/api/v1/feishu/oauth/callback", appServer.feishuOAuthCallbackHandler)

	// MCP 端点 - 使用官方 SDK 的 Streamable HTTP Handler
	mcpHandler := mcp.NewStreamableHTTPHandler(
		func(r *http.Request) *mcp.Server {
			return appServer.mcpServer
		},
		&mcp.StreamableHTTPOptions{
			JSONResponse: true, // 支持 JSON 响应
			// 换取客户端可跳过 initialize 握手直接调工具。代价是服务端无法反向
			// 请求客户端（sampling / elicitation / roots），眼下一处都没用到；
			// 要用得先摘掉这行。
			Stateless: true,
		},
	)
	// 使用标准库中间件拒绝跨站 MCP 请求。
	mcpHTTPHandler := http.NewCrossOriginProtection().Handler(mcpHandler)
	protected := router.Group("")
	protected.Use(authMiddleware(appServer.authToken), appServer.trackRequests)

	protected.Any("/mcp", gin.WrapH(mcpHTTPHandler))
	protected.Any("/mcp/*path", gin.WrapH(mcpHTTPHandler))

	// API 路由组
	api := protected.Group("/api/v1")
	api.Use(crossOriginMiddleware(appServer.authToken))
	{
		api.GET("/update", appServer.getUpdateHandler)
		api.POST("/update", appServer.applyUpdateHandler)
		api.POST("/update/check", appServer.checkUpdateHandler)
		api.GET("/login/status", appServer.checkLoginStatusHandler)
		api.GET("/login/qrcode", appServer.getLoginQrcodeHandler)
		api.GET("/login/session", appServer.getLoginSessionHandler)
		api.DELETE("/login/cookies", appServer.deleteCookiesHandler)
		api.POST("/publish", appServer.publishHandler)
		api.POST("/publish_video", appServer.publishVideoHandler)
		api.GET("/feeds/list", appServer.listFeedsHandler)
		api.GET("/feeds/search", appServer.searchFeedsHandler)
		api.POST("/feeds/search", appServer.searchFeedsHandler)
		api.POST("/feeds/detail", appServer.getFeedDetailHandler)
		api.POST("/user/profile", appServer.userProfileHandler)
		api.POST("/feeds/comment", appServer.postCommentHandler)
		api.POST("/feeds/comment/reply", appServer.replyCommentHandler)
		api.POST("/feeds/like", appServer.likeFeedHandler)
		api.POST("/feeds/favorite", appServer.favoriteFeedHandler)
		api.GET("/user/me", appServer.myProfileHandler)
		api.GET("/notifications/unread", appServer.getUnreadCountHandler)
		api.GET("/notifications/list", appServer.listNotificationsHandler)
		api.POST("/notifications/list", appServer.listNotificationsHandler)
		api.POST("/notifications/reply", appServer.replyNotificationHandler)
		api.POST("/notifications/like", appServer.likeNotificationHandler)
		api.GET("/creator/stats", appServer.getCreatorStatsHandler)
		api.GET("/creator/note-stats", appServer.getNoteStatsHandler)
		api.POST("/export/tasks", appServer.createExportTaskHandler)
		api.GET("/export/tasks", appServer.listExportTasksHandler)
		api.GET("/export/tasks/:id", appServer.getExportTaskHandler)
		api.GET("/export/tasks/:id/download", appServer.downloadExportTaskHandler)
		api.GET("/export/tasks/:id/assets/:file", appServer.getExportAssetHandler)
		api.POST("/export/tasks/:id/sync-feishu", appServer.syncExportTaskToFeishuHandler)
		api.GET("/customers", appServer.listCustomersHandler)
		api.GET("/customers/:id", appServer.getCustomerHandler)
		api.POST("/customers/:id", appServer.updateCustomerHandler)
		api.POST("/customers/:id/merge", appServer.mergeCustomerHandler)
		api.DELETE("/customers/:id", appServer.deleteCustomerHandler)
		api.POST("/customers/:id/tracking", appServer.updateCustomerTrackingHandler)
		api.POST("/notes/:feed_id/tracking", appServer.updateNoteTrackingHandler)
		api.POST("/tracking/settings", appServer.updateSettingsHandler)
		api.GET("/refresh", appServer.getRefreshHandler)
		api.POST("/refresh/:action", appServer.controlRefreshHandler)
		api.GET("/reports/weekly", appServer.weeklyReportHandler)
		api.GET("/reports/weekly/download", appServer.downloadWeeklyReportHandler)
		api.GET("/feishu/config", appServer.getFeishuConfigHandler)
		api.POST("/feishu/config", appServer.updateFeishuConfigHandler)
		api.GET("/feishu/oauth/url", appServer.getFeishuOAuthURLHandler)
		api.DELETE("/feishu/auth", appServer.deleteFeishuAuthHandler)
	}

	registerWebStaticRoutes(router)

	return router
}
