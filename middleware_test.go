package main

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
)

func newAuthTestRouter(token string) *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(authMiddleware(token))
	router.GET("/protected", func(c *gin.Context) {
		c.Status(http.StatusNoContent)
	})
	return router
}

func TestAuthMiddlewareAllowsRequestWhenDisabled(t *testing.T) {
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/protected", nil)

	newAuthTestRouter("").ServeHTTP(recorder, request)

	assert.Equal(t, http.StatusNoContent, recorder.Code)
}

func TestAuthMiddlewareAllowsValidBearerToken(t *testing.T) {
	tests := []struct {
		name          string
		authorization string
	}{
		{name: "standard scheme", authorization: "Bearer secret-token"},
		{name: "lowercase scheme", authorization: "bearer secret-token"},
		{name: "extra whitespace after scheme", authorization: "Bearer  secret-token"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			request := httptest.NewRequest(http.MethodGet, "/protected", nil)
			request.Header.Set("Authorization", tt.authorization)

			newAuthTestRouter("secret-token").ServeHTTP(recorder, request)

			assert.Equal(t, http.StatusNoContent, recorder.Code)
		})
	}
}

func TestAuthMiddlewareRejectsInvalidCredentials(t *testing.T) {
	tests := []struct {
		name          string
		authorization string
	}{
		{name: "missing header"},
		{name: "wrong scheme", authorization: "Basic secret-token"},
		{name: "missing token", authorization: "Bearer "},
		{name: "wrong token", authorization: "Bearer wrong-token"},
		// 下面两个头部两侧带空格的用例只在内存态成立：真实请求经 net/textproto
		// 解析时两侧 OWS 已被剥掉，客户端多打空格实际会放行，不会被拒。
		{name: "leading whitespace", authorization: " Bearer secret-token"},
		{name: "trailing whitespace", authorization: "Bearer secret-token "},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			request := httptest.NewRequest(http.MethodGet, "/protected", nil)
			if tt.authorization != "" {
				request.Header.Set("Authorization", tt.authorization)
			}

			newAuthTestRouter("secret-token").ServeHTTP(recorder, request)

			assert.Equal(t, http.StatusUnauthorized, recorder.Code)
			assert.Equal(t, "Bearer", recorder.Header().Get("WWW-Authenticate"))
			assert.JSONEq(t, `{"error":"未授权","code":"UNAUTHORIZED"}`, recorder.Body.String())
		})
	}
}

func TestCrossOriginMiddleware(t *testing.T) {
	tests := []struct {
		name       string
		token      string
		method     string
		origin     string
		fetchSite  string
		wantStatus int
	}{
		{name: "命令行客户端", method: http.MethodPost, wantStatus: http.StatusNoContent},
		{name: "同源页面", method: http.MethodPost, origin: "http://localhost:18060", fetchSite: "same-origin", wantStatus: http.StatusNoContent},
		{name: "跨站写入", method: http.MethodPost, origin: "https://untrusted.example", fetchSite: "cross-site", wantStatus: http.StatusForbidden},
		{name: "跨站读取", method: http.MethodGet, origin: "https://untrusted.example", fetchSite: "cross-site", wantStatus: http.StatusForbidden},
		{name: "仅有 Origin 的跨站读取", method: http.MethodGet, origin: "https://untrusted.example", wantStatus: http.StatusForbidden},
		{name: "启用鉴权后允许跨域", token: "secret", method: http.MethodPost, origin: "https://untrusted.example", fetchSite: "cross-site", wantStatus: http.StatusNoContent},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			router := gin.New()
			router.Use(crossOriginMiddleware(tt.token))
			router.Any("/data", func(c *gin.Context) { c.Status(http.StatusNoContent) })
			request := httptest.NewRequest(tt.method, "http://localhost:18060/data", nil)
			if tt.origin != "" {
				request.Header.Set("Origin", tt.origin)
			}
			if tt.fetchSite != "" {
				request.Header.Set("Sec-Fetch-Site", tt.fetchSite)
			}
			recorder := httptest.NewRecorder()

			router.ServeHTTP(recorder, request)

			assert.Equal(t, tt.wantStatus, recorder.Code)
		})
	}
}
