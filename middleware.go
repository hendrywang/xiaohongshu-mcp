package main

import (
	"crypto/subtle"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"
)

// authMiddleware 静态 Bearer Token 鉴权中间件，Token 为空时关闭鉴权。
func authMiddleware(token string) gin.HandlerFunc {
	expectedToken := []byte(token)

	return func(c *gin.Context) {
		if token == "" {
			c.Next()
			return
		}

		scheme, credentials, found := strings.Cut(c.GetHeader("Authorization"), " ")
		credentials = strings.TrimLeft(credentials, " ")
		if !found || !strings.EqualFold(scheme, "Bearer") ||
			subtle.ConstantTimeCompare([]byte(credentials), expectedToken) != 1 {
			c.Header("WWW-Authenticate", "Bearer")
			respondError(c, http.StatusUnauthorized, "UNAUTHORIZED", "未授权", nil)
			c.Abort()
			return
		}

		c.Next()
	}
}

// crossOriginMiddleware 未启用鉴权时拒绝跨站调用，避免任意网页读写本机服务。
// 启用鉴权后由 Token 把关，保留跨域调用能力。
func crossOriginMiddleware(token string) gin.HandlerFunc {
	protection := http.NewCrossOriginProtection()

	return func(c *gin.Context) {
		if token == "" {
			// 标准库放行 GET，但本服务的 GET 会返回账号与采集数据，因此统一按写请求检查。
			request := c.Request.Clone(c.Request.Context())
			request.Method = http.MethodPost
			if err := protection.Check(request); err != nil {
				respondError(c, http.StatusForbidden, "CROSS_ORIGIN_FORBIDDEN", "拒绝跨站请求", nil)
				c.Abort()
				return
			}
		}
		c.Next()
	}
}

// trackRequests 统计正在处理的请求，更新相关接口除外，避免更新等待自己的状态查询。
func (s *AppServer) trackRequests(c *gin.Context) {
	if c.FullPath() != updatePath {
		s.activeRequests.Add(1)
		defer s.activeRequests.Add(-1)
	}
	c.Next()
}

// corsMiddleware CORS 中间件
func corsMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Access-Control-Allow-Origin", "*")
		c.Header("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		c.Header("Access-Control-Allow-Headers", "Content-Type, Authorization")

		if c.Request.Method == "OPTIONS" {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}

		c.Next()
	}
}

// errorHandlingMiddleware 错误处理中间件
func errorHandlingMiddleware() gin.HandlerFunc {
	return gin.CustomRecovery(func(c *gin.Context, recovered any) {
		logrus.Errorf("服务器内部错误: %v, path: %s", recovered, c.Request.URL.Path)

		respondError(c, http.StatusInternalServerError, "INTERNAL_ERROR",
			"服务器内部错误", recovered)
	})
}
