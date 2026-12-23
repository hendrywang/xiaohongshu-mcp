package main

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"fmt"
	"image"
	_ "image/jpeg"
	"image/png"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

const (
	// exportImageHeight 插图与截图统一的像素高度，保证放大后文字清晰。
	exportImageHeight = 1200
	// 表格中图片行的高度与留白（像素）。插图与截图同高，列宽按各自宽高比计算。
	exportRowPx     = 200
	exportCellPadPx = 5
)

// convertImageToPNG 将常见图片（含小红书 WebP）转换为指定高度的 PNG，宽度等比缩放。
func convertImageToPNG(srcPath, dstPath string, height int) error {
	if err := encodeScaledPNG(srcPath, dstPath, height); err == nil {
		return nil
	}

	// 标准解码器不支持的格式（如 HEIC、AVIF）再借助系统工具
	if runtime.GOOS == "darwin" {
		cmd := exec.Command("sips", "-s", "format", "png", "--resampleHeight", strconv.Itoa(height), srcPath, "--out", dstPath)
		if err := cmd.Run(); err == nil {
			return nil
		}
	}
	if _, err := exec.LookPath("ffmpeg"); err == nil {
		cmd := exec.Command("ffmpeg", "-y", "-i", srcPath, "-vf", fmt.Sprintf("scale=-2:%d", height), dstPath)
		if err := cmd.Run(); err == nil {
			return nil
		}
	}
	return fmt.Errorf("无法将图片 %s 转换为 PNG", filepath.Base(srcPath))
}

// encodeScaledPNG 解码 PNG/JPEG/WebP，等比缩放到指定高度后写成 PNG。
func encodeScaledPNG(srcPath, dstPath string, height int) error {
	f, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	defer f.Close()
	src, _, err := image.Decode(f)
	if err != nil {
		return err
	}

	bounds := src.Bounds()
	if bounds.Dy() != height {
		scaled := image.NewRGBA(image.Rect(0, 0, max(1, bounds.Dx()*height/bounds.Dy()), height))
		draw.CatmullRom.Scale(scaled, scaled.Bounds(), src, bounds, draw.Src, nil)
		src = scaled
	}

	var buf bytes.Buffer
	if err := png.Encode(&buf, src); err != nil {
		return err
	}
	return os.WriteFile(dstPath, buf.Bytes(), 0644)
}

// imageColumnPx 返回图片列宽（像素），使该列最宽的图片也能占满行高。
// 上限用于避免个别超宽图片撑坏表格。
func imageColumnPx(minAspect float64, paths []string) int {
	const maxAspect = 2.0
	aspect := minAspect
	for _, path := range paths {
		if path == "" {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		if w, h, ok := pngDimensions(data); ok {
			aspect = max(aspect, float64(w)/float64(h))
		}
	}
	return int(math.Ceil(float64(exportRowPx-2*exportCellPadPx)*min(aspect, maxAspect))) + 2*exportCellPadPx
}

// exportImageColumns 返回插图列与截图列的宽度（像素）。
func exportImageColumns(items []*ExportNoteItem) (coverPx, screenshotPx int) {
	var covers, screenshots []string
	for _, item := range items {
		covers = append(covers, item.coverPNGPath)
		screenshots = append(screenshots, item.screenshotPNGPath)
	}
	return imageColumnPx(0.75, covers), imageColumnPx(1.3, screenshots)
}

func isPNGBytes(b []byte) bool {
	return len(b) >= 24 && bytes.Equal(b[:8], []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'})
}

func pngDimensions(b []byte) (int, int, bool) {
	if !isPNGBytes(b) {
		return 0, 0, false
	}
	w := int(binary.BigEndian.Uint32(b[16:20]))
	h := int(binary.BigEndian.Uint32(b[20:24]))
	if w <= 0 || h <= 0 {
		return 0, 0, false
	}
	return w, h, true
}

func xmlEscape(s string) string {
	var buf bytes.Buffer
	_ = xml.EscapeText(&buf, []byte(s))
	return buf.String()
}

func xlsxColLetter(idx int) string {
	res := ""
	n := idx + 1
	for n > 0 {
		n--
		res = string(rune('A'+n%26)) + res
		n /= 26
	}
	return res
}

func fitEMUBox(imgW, imgH, maxW, maxH int) (w, h, offX, offY int) {
	scaleW := float64(maxW) / float64(imgW)
	scaleH := float64(maxH) / float64(imgH)
	scale := scaleW
	if scaleH < scale {
		scale = scaleH
	}
	w = int(float64(imgW) * scale)
	h = int(float64(imgH) * scale)
	offX = (maxW - w) / 2
	offY = (maxH - h) / 2
	return
}

type xlsxMediaItem struct {
	arcName  string
	filePath string
	relID    string
	colIdx   int
	rowIdx0  int
	wPx      int
	hPx      int
}

// WriteExportXLSX 将采集到的笔记列表写成带样式、超链接与内嵌图片（插图+截图）的标准 .xlsx 文件。
func WriteExportXLSX(items []*ExportNoteItem, outPath string) error {
	const emuPerPx = 9525
	headers := []string{"标题", "文案", "插图", "微信", "平台", "账号", "链接", "截图", "收录", "数据"}
	colWidths := []int{24, 42, 18, 14, 10, 22, 42, 26, 10, 10}
	const rowHeightPt = exportRowPx * 0.75
	coverPx, screenshotPx := exportImageColumns(items)
	// 默认字体下每个字符宽约 7 像素
	colWidths[2] = int(math.Ceil(float64(coverPx) / 7))
	colWidths[7] = int(math.Ceil(float64(screenshotPx) / 7))

	cellHEMU := (exportRowPx - 2*exportCellPadPx) * emuPerPx
	coverWEMU := (coverPx - 2*exportCellPadPx) * emuPerPx
	ssWEMU := (screenshotPx - 2*exportCellPadPx) * emuPerPx

	var media []xlsxMediaItem
	mediaSeq := 1
	addMedia := func(path string, colIdx, row0 int) {
		if path == "" {
			return
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return
		}
		w, h, ok := pngDimensions(data)
		if !ok {
			return
		}
		media = append(media, xlsxMediaItem{
			arcName:  fmt.Sprintf("xl/media/image%d.png", mediaSeq),
			filePath: path,
			relID:    fmt.Sprintf("rId%d", mediaSeq),
			colIdx:   colIdx,
			rowIdx0:  row0,
			wPx:      w,
			hPx:      h,
		})
		mediaSeq++
	}

	var rowsBuf strings.Builder
	var hyperlinksBuf strings.Builder
	var sheetRelsBuf strings.Builder
	relSeq := 1

	// 表头行
	rowsBuf.WriteString(`<row r="1" ht="30" customHeight="1">`)
	for cIdx, h := range headers {
		fmt.Fprintf(&rowsBuf, `<c r="%s1" t="inlineStr" s="1"><is><t>%s</t></is></c>`, xlsxColLetter(cIdx), xmlEscape(h))
	}
	rowsBuf.WriteString(`</row>`)

	for i, item := range items {
		rNum := i + 2
		row0 := i + 1

		addMedia(item.coverPNGPath, 2, row0)
		addMedia(item.screenshotPNGPath, 7, row0)

		var acctLines []string
		if item.Nickname != "" {
			acctLines = append(acctLines, item.Nickname)
		}
		if item.RedID != "" {
			acctLines = append(acctLines, "小红书号: "+item.RedID)
		}
		if item.IPLocation != "" {
			acctLines = append(acctLines, "IP属地: "+item.IPLocation)
		}
		acctText := strings.Join(acctLines, "\n")

		linkURL := item.ExploreURL
		if linkURL == "" {
			linkURL = item.OriginalURL
		}
		if linkURL != "" {
			rid := fmt.Sprintf("rId%d", relSeq)
			relSeq++
			fmt.Fprintf(&sheetRelsBuf,
				`<Relationship Id="%s" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/hyperlink" Target="%s" TargetMode="External"/>`,
				rid, xmlEscape(linkURL))
			fmt.Fprintf(&hyperlinksBuf, `<hyperlink ref="G%d" r:id="%s"/>`, rNum, rid)
		}

		fmt.Fprintf(&rowsBuf, `<row r="%d" ht="%.1f" customHeight="1">`, rNum, rowHeightPt)
		fmt.Fprintf(&rowsBuf, `<c r="A%d" t="inlineStr" s="2"><is><t>%s</t></is></c>`, rNum, xmlEscape(item.Title))
		fmt.Fprintf(&rowsBuf, `<c r="B%d" t="inlineStr" s="2"><is><t>%s</t></is></c>`, rNum, xmlEscape(item.Desc))
		fmt.Fprintf(&rowsBuf, `<c r="C%d" s="3"/>`, rNum)
		fmt.Fprintf(&rowsBuf, `<c r="D%d" t="inlineStr" s="3"><is><t>%s</t></is></c>`, rNum, xmlEscape(item.Wechat))
		fmt.Fprintf(&rowsBuf, `<c r="E%d" t="inlineStr" s="3"><is><t>小红书</t></is></c>`, rNum)
		fmt.Fprintf(&rowsBuf, `<c r="F%d" t="inlineStr" s="2"><is><t>%s</t></is></c>`, rNum, xmlEscape(acctText))
		fmt.Fprintf(&rowsBuf, `<c r="G%d" t="inlineStr" s="4"><is><t>%s</t></is></c>`, rNum, xmlEscape(linkURL))
		fmt.Fprintf(&rowsBuf, `<c r="H%d" s="3"/>`, rNum)
		fmt.Fprintf(&rowsBuf, `<c r="I%d" t="inlineStr" s="3"><is><t>%s</t></is></c>`, rNum, indexedLabel(item))
		fmt.Fprintf(&rowsBuf, `<c r="J%d" s="3"><v>%d</v></c>`, rNum, item.TotalInteract)
		rowsBuf.WriteString(`</row>`)
	}

	drawingRID := fmt.Sprintf("rId%d", relSeq)
	if len(media) > 0 {
		fmt.Fprintf(&sheetRelsBuf,
			`<Relationship Id="%s" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/drawing" Target="../drawings/drawing1.xml"/>`,
			drawingRID)
	}

	var colsBuf strings.Builder
	colsBuf.WriteString("<cols>")
	for i, w := range colWidths {
		fmt.Fprintf(&colsBuf, `<col min="%d" max="%d" width="%d" customWidth="1"/>`, i+1, i+1, w)
	}
	colsBuf.WriteString("</cols>")

	hyperlinksXML := ""
	if hyperlinksBuf.Len() > 0 {
		hyperlinksXML = "<hyperlinks>" + hyperlinksBuf.String() + "</hyperlinks>"
	}
	drawingTag := ""
	if len(media) > 0 {
		drawingTag = fmt.Sprintf(`<drawing r:id="%s"/>`, drawingRID)
	}

	sheet1XML := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"
           xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">
  <sheetViews>
    <sheetView workbookViewId="0">
      <pane ySplit="1" topLeftCell="A2" activePane="bottomLeft" state="frozen"/>
    </sheetView>
  </sheetViews>
  <sheetFormatPr defaultRowHeight="20"/>
  %s
  <sheetData>%s</sheetData>
  %s
  %s
</worksheet>`, colsBuf.String(), rowsBuf.String(), hyperlinksXML, drawingTag)

	sheet1RelsXML := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">%s</Relationships>`, sheetRelsBuf.String())

	var anchorsBuf strings.Builder
	var drawingRelsBuf strings.Builder
	pad := exportCellPadPx * emuPerPx
	for idx, m := range media {
		boxW := coverWEMU
		if m.colIdx == 7 {
			boxW = ssWEMU
		}
		imgW, imgH, offX, offY := fitEMUBox(m.wPx, m.hPx, boxW, cellHEMU)
		fmt.Fprintf(&anchorsBuf, `
  <xdr:oneCellAnchor>
    <xdr:from>
      <xdr:col>%d</xdr:col>
      <xdr:colOff>%d</xdr:colOff>
      <xdr:row>%d</xdr:row>
      <xdr:rowOff>%d</xdr:rowOff>
    </xdr:from>
    <xdr:ext cx="%d" cy="%d"/>
    <xdr:pic>
      <xdr:nvPicPr>
        <xdr:cNvPr id="%d" name="Picture %d"/>
        <xdr:cNvPicPr><a:picLocks noChangeAspect="1"/></xdr:cNvPicPr>
      </xdr:nvPicPr>
      <xdr:blipFill>
        <a:blip r:embed="%s"/>
        <a:stretch><a:fillRect/></a:stretch>
      </xdr:blipFill>
      <xdr:spPr>
        <a:xfrm><a:off x="0" y="0"/><a:ext cx="%d" cy="%d"/></a:xfrm>
        <a:prstGeom prst="rect"><a:avLst/></a:prstGeom>
      </xdr:spPr>
    </xdr:pic>
    <xdr:clientData/>
  </xdr:oneCellAnchor>`, m.colIdx, pad+offX, m.rowIdx0, pad+offY, imgW, imgH, idx+2, idx+1, m.relID, imgW, imgH)
		fmt.Fprintf(&drawingRelsBuf,
			`<Relationship Id="%s" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/image" Target="../media/%s"/>`,
			m.relID, filepath.Base(m.arcName))
	}

	drawing1XML := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<xdr:wsDr xmlns:xdr="http://schemas.openxmlformats.org/drawingml/2006/spreadsheetDrawing"
          xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"
          xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">%s</xdr:wsDr>`, anchorsBuf.String())

	drawing1RelsXML := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">%s</Relationships>`, drawingRelsBuf.String())

	const stylesXML = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<styleSheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
  <fonts count="3">
    <font><sz val="11"/><name val="PingFang SC"/></font>
    <font><b/><sz val="11"/><color rgb="FF111111"/><name val="PingFang SC"/></font>
    <font><u/><sz val="10"/><color rgb="FF0563C1"/><name val="PingFang SC"/></font>
  </fonts>
  <fills count="3">
    <fill><patternFill patternType="none"/></fill>
    <fill><patternFill patternType="gray125"/></fill>
    <fill><patternFill patternType="solid"><fgColor rgb="FF64E0C8"/><bgColor indexed="64"/></patternFill></fill>
  </fills>
  <borders count="2">
    <border><left/><right/><top/><bottom/><diagonal/></border>
    <border>
      <left style="thin"><color rgb="FFD9D9D9"/></left>
      <right style="thin"><color rgb="FFD9D9D9"/></right>
      <top style="thin"><color rgb="FFD9D9D9"/></top>
      <bottom style="thin"><color rgb="FFD9D9D9"/></bottom>
      <diagonal/>
    </border>
  </borders>
  <cellStyleXfs count="1">
    <xf numFmtId="0" fontId="0" fillId="0" borderId="0"/>
  </cellStyleXfs>
  <cellXfs count="5">
    <xf numFmtId="0" fontId="0" fillId="0" borderId="0" xfId="0"/>
    <xf numFmtId="0" fontId="1" fillId="2" borderId="1" xfId="0" applyFont="1" applyFill="1" applyBorder="1" applyAlignment="1">
      <alignment horizontal="center" vertical="center" wrapText="1"/>
    </xf>
    <xf numFmtId="0" fontId="0" fillId="0" borderId="1" xfId="0" applyFont="1" applyBorder="1" applyAlignment="1">
      <alignment horizontal="left" vertical="center" wrapText="1"/>
    </xf>
    <xf numFmtId="0" fontId="0" fillId="0" borderId="1" xfId="0" applyFont="1" applyBorder="1" applyAlignment="1">
      <alignment horizontal="center" vertical="center" wrapText="1"/>
    </xf>
    <xf numFmtId="0" fontId="2" fillId="0" borderId="1" xfId="0" applyFont="1" applyBorder="1" applyAlignment="1">
      <alignment horizontal="left" vertical="center" wrapText="1"/>
    </xf>
  </cellXfs>
</styleSheet>`

	const workbookXML = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"
          xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">
  <sheets>
    <sheet name="小红书笔记汇总" sheetId="1" r:id="rId1"/>
  </sheets>
</workbook>`

	const workbookRelsXML = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/>
  <Relationship Id="rId2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/>
</Relationships>`

	const rootRelsXML = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/>
</Relationships>`

	drawingOverride := ""
	if len(media) > 0 {
		drawingOverride = `<Override PartName="/xl/drawings/drawing1.xml" ContentType="application/vnd.openxmlformats-officedocument.drawing+xml"/>`
	}
	contentTypesXML := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">
  <Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>
  <Default Extension="xml" ContentType="application/xml"/>
  <Default Extension="png" ContentType="image/png"/>
  <Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/>
  <Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/>
  <Override PartName="/xl/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.styles+xml"/>
  %s
</Types>`, drawingOverride)

	if err := os.MkdirAll(filepath.Dir(outPath), 0755); err != nil {
		return err
	}
	f, err := os.Create(outPath)
	if err != nil {
		return err
	}
	defer f.Close()

	zw := zip.NewWriter(f)
	writeEntry := func(name, content string) error {
		w, err := zw.Create(name)
		if err != nil {
			return err
		}
		_, err = w.Write([]byte(content))
		return err
	}

	entries := []struct{ name, content string }{
		{"[Content_Types].xml", contentTypesXML},
		{"_rels/.rels", rootRelsXML},
		{"xl/workbook.xml", workbookXML},
		{"xl/_rels/workbook.xml.rels", workbookRelsXML},
		{"xl/styles.xml", stylesXML},
		{"xl/worksheets/sheet1.xml", sheet1XML},
		{"xl/worksheets/_rels/sheet1.xml.rels", sheet1RelsXML},
	}
	if len(media) > 0 {
		entries = append(entries,
			struct{ name, content string }{"xl/drawings/drawing1.xml", drawing1XML},
			struct{ name, content string }{"xl/drawings/_rels/drawing1.xml.rels", drawing1RelsXML},
		)
	}
	for _, e := range entries {
		if err := writeEntry(e.name, e.content); err != nil {
			return err
		}
	}
	for _, m := range media {
		data, err := os.ReadFile(m.filePath)
		if err != nil {
			return err
		}
		w, err := zw.Create(m.arcName)
		if err != nil {
			return err
		}
		if _, err := w.Write(data); err != nil {
			return err
		}
	}

	return zw.Close()
}
