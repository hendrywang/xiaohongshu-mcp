package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseFeishuSheetURL(t *testing.T) {
	kind, tok, err := ParseFeishuSheetURL("https://my.feishu.cn/wiki/wikcnExampleToken123")
	require.NoError(t, err)
	assert.Equal(t, "wiki", kind)
	assert.Equal(t, "wikcnExampleToken123", tok)

	kind, tok, err = ParseFeishuSheetURL("https://my.feishu.cn/sheets/shtcn1234567890?sheet=abc")
	require.NoError(t, err)
	assert.Equal(t, "sheet", kind)
	assert.Equal(t, "shtcn1234567890", tok)

	_, _, err = ParseFeishuSheetURL("https://example.com/other")
	assert.Error(t, err)
}

func TestParseUpdatedStartRow(t *testing.T) {
	row, err := ParseUpdatedStartRow("0b1234!A15:J23")
	require.NoError(t, err)
	assert.Equal(t, 15, row)

	row, err = ParseUpdatedStartRow("Q7PlXT!A2:J2")
	require.NoError(t, err)
	assert.Equal(t, 2, row)
}

func TestFeishuRoutesRegistered(t *testing.T) {
	router := setupRoutes(newTestAppServer(t, ""))
	registered := make(map[string]bool)
	for _, r := range router.Routes() {
		registered[r.Method+" "+r.Path] = true
	}
	for _, want := range []string{
		"GET /api/v1/feishu/config",
		"POST /api/v1/feishu/config",
		"GET /api/v1/feishu/oauth/url",
		"GET /api/v1/feishu/oauth/callback",
		"DELETE /api/v1/feishu/auth",
		"POST /api/v1/export/tasks/:id/sync-feishu",
	} {
		assert.True(t, registered[want], "路由 %s 应已注册", want)
	}
}

func TestFeishuRowFollowsHeader(t *testing.T) {
	header := []any{"  时间", "标题", "文案", "插图", "微信", "平台", "账号", "链接", "截图", "收录", "数据",
		"类别", "金额", "付款凭证", "备注", "高流奖励"}
	columns, missing, err := matchFeishuColumns(header)
	require.NoError(t, err)
	assert.Empty(t, missing)
	assert.Equal(t, 3, columns[feishuColCover])
	assert.Equal(t, 8, columns[feishuColScreenshot])

	item := &ExportNoteItem{
		PublishTime: 1766557800000, // 北京时间 2025-12-24 14:30
		Title:       "标题A", Desc: "文案A", Wechat: "wx", Nickname: "昵称", RedID: "123",
		ExploreURL: "https://example.com/a", IndexChecked: true, TotalInteract: 15,
	}
	link := map[string]any{"type": "url", "text": item.ExploreURL, "link": item.ExploreURL}
	assert.Equal(t, []any{"2025-12-24 14:30", "标题A", "文案A", "", "wx", "小红书", "昵称\n小红书号: 123", link, "", "否", 15,
		"", "", "", "", ""}, buildFeishuRow(item, columns, len(header)))
}

func TestMatchFeishuColumns(t *testing.T) {
	columns, missing, err := matchFeishuColumns([]any{"链接", nil, "标题", "标题"})
	require.NoError(t, err)
	assert.Equal(t, map[string]int{feishuColLink: 0, feishuColTitle: 2}, columns, "调换顺序后仍按名称定位，重名取第一列")
	assert.Contains(t, missing, feishuColTime)

	_, _, err = matchFeishuColumns([]any{"时间", "金额"})
	assert.Error(t, err, "不是目标表格时不应写入")
	_, _, err = matchFeishuColumns(nil)
	assert.Error(t, err)
}
