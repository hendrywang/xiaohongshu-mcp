package main

import (
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/gin-gonic/gin"
)

// registerWebStaticRoutes 在 web/dist 已构建时托管前端 SPA 静态资源。
// 不拦截 /api/ 与 /mcp 路径，避免把接口 404 吞成 HTML。
func registerWebStaticRoutes(router *gin.Engine) {
	distDir := os.Getenv("WEB_DIST_DIR")
	if distDir == "" {
		distDir = filepath.Join("web", "dist")
	}

	// Windows 会用注册表覆盖扩展名对应的类型，被其他软件改错时浏览器会拒绝加载脚本和样式。
	_ = mime.AddExtensionType(".js", "text/javascript; charset=utf-8")
	_ = mime.AddExtensionType(".css", "text/css; charset=utf-8")

	router.NoRoute(func(c *gin.Context) {
		reqPath := c.Request.URL.Path
		if strings.HasPrefix(reqPath, "/api/") || reqPath == "/mcp" || strings.HasPrefix(reqPath, "/mcp/") {
			c.JSON(http.StatusNotFound, ErrorResponse{
				Error: "not found",
				Code:  "NOT_FOUND",
			})
			return
		}

		indexFile := filepath.Join(distDir, "index.html")
		if _, err := os.Stat(indexFile); err != nil {
			c.JSON(http.StatusNotFound, ErrorResponse{
				Error: "Web UI 尚未构建，请先在 web 目录运行 npm run build",
				Code:  "WEB_UI_NOT_BUILT",
			})
			return
		}

		cleanPath := filepath.Clean(strings.TrimPrefix(reqPath, "/"))
		if cleanPath != "." && !strings.HasPrefix(cleanPath, "..") {
			candidate := filepath.Join(distDir, cleanPath)
			if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
				c.File(candidate)
				return
			}
		}

		c.File(indexFile)
	})
}
