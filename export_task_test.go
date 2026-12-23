package main

import (
	"archive/zip"
	"bytes"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestExtractXHSLinks(t *testing.T) {
	raw := `
大一会计生，要不要提前跟着学初会？ https://xhslink.com/o/3U7ePlqSpHk 去【小红书】逛逛！
重复链接 https://xhslink.com/o/3U7ePlqSpHk。
直接长链 https://www.xiaohongshu.com/explore/6b2a4271000000000a03f88e?xsec_token=abc123&xsec_source=app_share）
`
	got := ExtractXHSLinks(raw)
	assert.Equal(t, []string{
		"https://xhslink.com/o/3U7ePlqSpHk",
		"https://www.xiaohongshu.com/explore/6b2a4271000000000a03f88e?xsec_token=abc123&xsec_source=app_share",
	}, got)
}

func TestExtractXHSLinkEntriesWithWechat(t *testing.T) {
	raw := `
冷雨夜
大一会计生，要不要提前跟着学初会？ https://xhslink.com/o/3U7ePlqSpHk 去【小红书】逛逛！
isssssy
官方教材和奇兵买哪个？ https://xhslink.com/o/599G0d95CGg 复制这段话
另一条同微信 https://xhslink.com/o/AchcWK2R2vk 打开【小红书】
-u-
二战初会怎么选老师？ https://xhslink.com/o/7F1ll2l8hm2
`
	got := ExtractXHSLinkEntries(raw)
	assert.Equal(t, []ExtractedLink{
		{URL: "https://xhslink.com/o/3U7ePlqSpHk", Wechat: "冷雨夜"},
		{URL: "https://xhslink.com/o/599G0d95CGg", Wechat: "isssssy"},
		{URL: "https://xhslink.com/o/AchcWK2R2vk", Wechat: "isssssy"},
		{URL: "https://xhslink.com/o/7F1ll2l8hm2", Wechat: "-u-"},
	}, got)
}

func TestParseInteractCount(t *testing.T) {
	assert.Equal(t, 0, parseInteractCount(""))
	assert.Equal(t, 0, parseInteractCount("-"))
	assert.Equal(t, 42, parseInteractCount("42"))
	assert.Equal(t, 12000, parseInteractCount("1.2万"))
	assert.Equal(t, 100, parseInteractCount("100+"))
	assert.Equal(t, 100000, parseInteractCount("10万+"))
	assert.Equal(t, 1000, parseInteractCount("1千+"))
	assert.Equal(t, 0, parseInteractCount("赞"))
}

func TestIndexedLabel(t *testing.T) {
	assert.Equal(t, "是", indexedLabel(&ExportNoteItem{Indexed: true, IndexChecked: true}))
	assert.Equal(t, "否", indexedLabel(&ExportNoteItem{IndexChecked: true}))
	assert.Equal(t, "未检测", indexedLabel(&ExportNoteItem{}), "检测失败不能写成未收录")
}

func TestRunTaskSafelySurvivesPanic(t *testing.T) {
	task := &ExportTask{
		Status: "running",
		Items:  []*ExportNoteItem{{Status: "done"}, {Status: "running"}, {Status: "pending"}},
	}
	m := &ExportTaskManager{run: func(*ExportTask) { panic("page timeout") }}

	require.NotPanics(t, func() { m.runTaskSafely(task) })

	assert.Equal(t, "failed", task.Status)
	assert.Contains(t, task.Error, "page timeout")
	assert.Equal(t, "done", task.Items[0].Status)
	assert.Equal(t, "error", task.Items[1].Status)
	assert.Equal(t, 2, task.Failed)
}

func TestExportImagesShareHeight(t *testing.T) {
	dir := t.TempDir()
	convert := func(name string, w, h int) string {
		src, dst := filepath.Join(dir, name), filepath.Join(dir, name+".png")
		var buf bytes.Buffer
		require.NoError(t, jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, w, h)), nil))
		require.NoError(t, os.WriteFile(src, buf.Bytes(), 0o644))
		require.NoError(t, convertImageToPNG(src, dst, exportImageHeight))
		return dst
	}
	item := &ExportNoteItem{
		coverPNGPath:      convert("cover", 540, 720),
		screenshotPNGPath: convert("screenshot", 2134, 1672),
	}

	coverPx, screenshotPx := exportImageColumns([]*ExportNoteItem{item})
	for path, columnPx := range map[string]int{item.coverPNGPath: coverPx, item.screenshotPNGPath: screenshotPx} {
		data, err := os.ReadFile(path)
		require.NoError(t, err)
		w, h, ok := pngDimensions(data)
		require.True(t, ok)
		assert.Equal(t, exportImageHeight, h, "插图与截图像素高度应一致")

		_, shown, _, _ := fitEMUBox(w, h, columnPx-2*exportCellPadPx, exportRowPx-2*exportCellPadPx)
		assert.InDelta(t, exportRowPx-2*exportCellPadPx, shown, 1, "列宽应足以让图片占满行高")
	}
}

func TestWriteExportXLSX(t *testing.T) {
	out := filepath.Join(t.TempDir(), "test.xlsx")
	items := []*ExportNoteItem{
		{
			Index:         1,
			Title:         "测试标题",
			Desc:          "测试文案 #初级会计",
			Nickname:      "测试账号",
			RedID:         "123456",
			IPLocation:    "山东",
			ExploreURL:    "https://www.xiaohongshu.com/explore/abc?xsec_token=tok",
			Indexed:       true,
			TotalInteract: 15,
		},
	}
	require.NoError(t, WriteExportXLSX(items, out))

	zr, err := zip.OpenReader(out)
	require.NoError(t, err)
	defer zr.Close()

	names := make(map[string]bool)
	for _, f := range zr.File {
		names[f.Name] = true
	}
	assert.True(t, names["[Content_Types].xml"])
	assert.True(t, names["xl/workbook.xml"])
	assert.True(t, names["xl/worksheets/sheet1.xml"])
	assert.True(t, names["xl/styles.xml"])
}

func TestExportAndCreatorRoutesRegistered(t *testing.T) {
	router := setupRoutes(newTestAppServer(t, ""))
	registered := make(map[string]bool)
	for _, r := range router.Routes() {
		registered[r.Method+" "+r.Path] = true
	}
	for _, want := range []string{
		"GET /api/v1/creator/stats",
		"GET /api/v1/creator/note-stats",
		"POST /api/v1/export/tasks",
		"GET /api/v1/export/tasks",
		"GET /api/v1/export/tasks/:id",
		"GET /api/v1/export/tasks/:id/download",
		"GET /api/v1/export/tasks/:id/assets/:file",
	} {
		assert.True(t, registered[want], "路由 %s 应已注册", want)
	}
}
