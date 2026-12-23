package main

import (
	"archive/zip"
	"bytes"
	"database/sql"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

const (
	weekLayout = "2006-01-02"
	// maxReportWeeks 可选的历史周数上限。
	maxReportWeeks = 26
)

// ReportNote 周报中的一条笔记。同一笔记被多个用户提交时，每个用户各有一行。
type ReportNote struct {
	CustomerID  int64  `json:"-"`
	Wechat      string `json:"wechat"`
	FeedID      string `json:"feed_id"`
	Title       string `json:"title"`
	Nickname    string `json:"nickname"`
	URL         string `json:"url"`
	PublishTime int64  `json:"publish_time"`
	Unavailable bool   `json:"unavailable"`
	New         bool   `json:"new"`     // 上周四之后才首次提交
	Updated     bool   `json:"updated"` // 本周已取到新数据
	Previous    *int   `json:"previous"`
	Total       int    `json:"total"` // 未更新时为之前最近一次的数据
	Growth      *int   `json:"growth"`
	Tracked     bool   `json:"tracked"`      // 本期仍在跟踪
	Final       bool   `json:"final"`        // 本期是最后一期
	TotalGrowth *int   `json:"total_growth"` // 本轮跟踪开始至今的增长
}

func (n ReportNote) status() string {
	switch {
	case n.Unavailable:
		return "失效"
	case n.Updated:
		return "已更新"
	case n.Tracked:
		return "未更新"
	default:
		return "已结束"
	}
}

// ReportSummary 一组笔记的汇总。
type ReportSummary struct {
	Notes       int  `json:"notes"`
	NewNotes    int  `json:"new_notes"`
	Total       int  `json:"total"`
	Growth      *int `json:"growth"`
	Unavailable int  `json:"unavailable"`
	NotUpdated  int  `json:"not_updated"` // 跟踪中但本周没有取到新数据
	Tracked     int  `json:"tracked"`
}

func (s *ReportSummary) add(n ReportNote) {
	s.Notes++
	s.Total += n.Total
	if n.New {
		s.NewNotes++
	}
	if n.Unavailable {
		s.Unavailable++
	} else if n.Tracked && !n.Updated {
		s.NotUpdated++
	}
	if n.Tracked {
		s.Tracked++
	}
	if n.Growth != nil {
		sum := *n.Growth
		if s.Growth != nil {
			sum += *s.Growth
		}
		s.Growth = &sum
	}
}

type ReportCustomer struct {
	ID     int64  `json:"id"`
	Wechat string `json:"wechat"`
	Remark string `json:"remark"`
	ReportSummary
}

// WeeklyReport 以某个周四的统一刷新为准的周报，只包含刷新时间之前提交的笔记，之后提交的计入下一周。
type WeeklyReport struct {
	Week      string           `json:"week"`
	Weeks     []string         `json:"weeks"`
	Overall   ReportSummary    `json:"overall"` // 按笔记去重
	Customers []ReportCustomer `json:"customers"`
	Notes     []ReportNote     `json:"notes"`
}

func (s *StudioStore) WeeklyReport(due time.Time) (*WeeklyReport, error) {
	remarks := make(map[int64]string)
	notes, err := queryAll(s.db, func(rows *sql.Rows) (n ReportNote, err error) {
		var remark string
		var current *int
		err = rows.Scan(&n.CustomerID, &n.Wechat, &remark, &n.FeedID, &n.Title, &n.Nickname, &n.URL, &n.PublishTime,
			&n.Unavailable, &n.New, &n.Previous, &current, &n.Total, &n.Growth,
			&n.Tracked, &n.Final, &n.TotalGrowth)
		n.Updated = current != nil
		remarks[n.CustomerID] = remark
		return n, err
	}, noteStatsCTE+`, submitted AS (
			SELECT i.customer_id, i.feed_id, MIN(b.created_at) AS first_at
			FROM batch_items i JOIN batches b ON b.id = i.batch_id
			WHERE i.customer_id IS NOT NULL GROUP BY i.customer_id, i.feed_id
		)
		SELECT c.id, c.wechat, c.remark, n.feed_id,
			COALESCE(NULLIF(n.title, ''), SUBSTR(n.description, 1, 40)), COALESCE(a.nickname, ''), n.explore_url,
			n.publish_time, n.unavailable_reason <> '', s.first_at >= ?1, p.total, cur.total,
			COALESCE(cur.total, (SELECT total FROM snapshots x WHERE x.feed_id = n.feed_id AND x.collected_at < ?2
				ORDER BY x.collected_at DESC LIMIT 1), 0), g.delta,
			NOT t.track_stopped AND NOT t.invalid AND ?3 < t.track_end,
			NOT t.track_stopped AND NOT t.invalid AND ?3 < t.track_end AND ?4 >= t.track_end,
			cur.total - (SELECT total FROM snapshots x WHERE x.feed_id = n.feed_id AND x.collected_at >= t.track_start
				ORDER BY x.collected_at LIMIT 1)
		FROM submitted s
		JOIN customers c ON c.id = s.customer_id
		JOIN notes n ON n.feed_id = s.feed_id
		JOIN note_tracking t ON t.feed_id = n.feed_id
		LEFT JOIN accounts a ON a.user_id = n.user_id
		LEFT JOIN previous_cycle p ON p.feed_id = n.feed_id
		LEFT JOIN current_cycle cur ON cur.feed_id = n.feed_id
		LEFT JOIN growth g ON g.feed_id = n.feed_id
		WHERE s.first_at < ?3
		ORDER BY c.wechat, n.publish_time DESC, n.feed_id`, cycleArgs(due)...)
	if err != nil {
		return nil, err
	}

	r := &WeeklyReport{Week: due.Format(weekLayout), Notes: notes, Customers: []ReportCustomer{}}
	index := make(map[int64]int)
	unique := make(map[string]ReportNote)
	for _, n := range notes {
		i, ok := index[n.CustomerID]
		if !ok {
			i = len(r.Customers)
			index[n.CustomerID] = i
			r.Customers = append(r.Customers, ReportCustomer{ID: n.CustomerID, Wechat: n.Wechat, Remark: remarks[n.CustomerID]})
		}
		r.Customers[i].add(n)
		// 只要有人更早提交过，对整体而言就不是新增
		if seen, ok := unique[n.FeedID]; ok {
			n.New = n.New && seen.New
		}
		unique[n.FeedID] = n
	}
	for _, n := range unique {
		r.Overall.add(n)
	}
	growth := func(c ReportCustomer) int {
		if c.Growth == nil {
			return 0
		}
		return *c.Growth
	}
	sort.SliceStable(r.Customers, func(i, j int) bool { return growth(r.Customers[i]) > growth(r.Customers[j]) })
	return r, nil
}

// ReportWeeks 返回有数据的周四日期，最近的在前。
func (s *StudioStore) ReportWeeks(now time.Time) ([]string, error) {
	var first sql.NullInt64
	if err := s.db.QueryRow(`SELECT MIN(collected_at) FROM snapshots`).Scan(&first); err != nil {
		return nil, err
	}
	due := weeklyDue(now)
	weeks := []string{due.Format(weekLayout)}
	for due = due.AddDate(0, 0, -7); first.Valid && due.UnixMilli() > first.Int64 && len(weeks) < maxReportWeeks; due = due.AddDate(0, 0, -7) {
		weeks = append(weeks, due.Format(weekLayout))
	}
	return weeks, nil
}

// ================ Excel ================

type xlsxSheet struct {
	name   string
	widths []int
	rows   [][]any // 首行为表头；nil 写成空单元格，int 写成数字
}

// writeXLSX 生成只含文字和数字的多工作表文件。
func writeXLSX(sheets []xlsxSheet) ([]byte, error) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	const header = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n"
	add := func(name, content string) error {
		w, err := zw.Create(name)
		if err != nil {
			return err
		}
		_, err = w.Write([]byte(header + content))
		return err
	}

	var types, list, rels strings.Builder
	for i, sheet := range sheets {
		id := i + 1
		fmt.Fprintf(&types, `<Override PartName="/xl/worksheets/sheet%d.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/>`, id)
		fmt.Fprintf(&list, `<sheet name="%s" sheetId="%d" r:id="rId%d"/>`, xmlEscape(sheet.name), id, id)
		fmt.Fprintf(&rels, `<Relationship Id="rId%d" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet%d.xml"/>`, id, id)

		var body strings.Builder
		body.WriteString(`<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetViews><sheetView workbookViewId="0"><pane ySplit="1" topLeftCell="A2" activePane="bottomLeft" state="frozen"/></sheetView></sheetViews><cols>`)
		for c, width := range sheet.widths {
			fmt.Fprintf(&body, `<col min="%d" max="%d" width="%d" customWidth="1"/>`, c+1, c+1, width)
		}
		body.WriteString(`</cols><sheetData>`)
		for r, row := range sheet.rows {
			style := ""
			if r == 0 {
				style = ` s="1"`
			}
			fmt.Fprintf(&body, `<row r="%d">`, r+1)
			for c, value := range row {
				ref := fmt.Sprintf("%s%d", xlsxColLetter(c), r+1)
				switch v := value.(type) {
				case nil:
				case int:
					fmt.Fprintf(&body, `<c r="%s"%s><v>%d</v></c>`, ref, style, v)
				default:
					fmt.Fprintf(&body, `<c r="%s"%s t="inlineStr"><is><t>%s</t></is></c>`, ref, style, xmlEscape(fmt.Sprint(v)))
				}
			}
			body.WriteString(`</row>`)
		}
		body.WriteString(`</sheetData></worksheet>`)
		if err := add(fmt.Sprintf("xl/worksheets/sheet%d.xml", id), body.String()); err != nil {
			return nil, err
		}
	}
	fmt.Fprintf(&rels, `<Relationship Id="rId%d" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/>`, len(sheets)+1)

	for _, part := range [][2]string{
		{"[Content_Types].xml", `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/><Override PartName="/xl/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.styles+xml"/>` + types.String() + `</Types>`},
		{"_rels/.rels", `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/></Relationships>`},
		{"xl/workbook.xml", `<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets>` + list.String() + `</sheets></workbook>`},
		{"xl/_rels/workbook.xml.rels", `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` + rels.String() + `</Relationships>`},
		{"xl/styles.xml", `<styleSheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><fonts count="2"><font><sz val="11"/><name val="Calibri"/></font><font><b/><sz val="11"/><name val="Calibri"/></font></fonts><fills count="2"><fill><patternFill patternType="none"/></fill><fill><patternFill patternType="gray125"/></fill></fills><borders count="1"><border/></borders><cellStyleXfs count="1"><xf/></cellStyleXfs><cellXfs count="2"><xf xfId="0"/><xf xfId="0" fontId="1" applyFont="1"/></cellXfs></styleSheet>`},
	} {
		if err := add(part[0], part[1]); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func optionalInt(v *int) any {
	if v == nil {
		return nil
	}
	return *v
}

func (r *WeeklyReport) xlsx() ([]byte, error) {
	summary := func(name, remark string, s ReportSummary) []any {
		return []any{name, remark, s.Notes, s.Tracked, s.NewNotes, s.Total, optionalInt(s.Growth), s.Unavailable, s.NotUpdated}
	}
	customers := [][]any{{"微信号", "备注", "累计笔记", "跟踪中", "本周新增", "总互动", "周增量", "失效", "未更新"}}
	for _, c := range r.Customers {
		customers = append(customers, summary(c.Wechat, c.Remark, c.ReportSummary))
	}
	customers = append(customers, summary("合计（同一笔记只计一次）", "", r.Overall))

	notes := [][]any{{"微信号", "标题", "小红书账号", "发布日期", "上周互动", "本周互动", "周增量", "状态", "链接"}}
	finals := [][]any{{"微信号", "标题", "小红书账号", "发布日期", "最终互动", "跟踪期总增长", "状态", "链接"}}
	for _, n := range r.Notes {
		published := ""
		if n.PublishTime > 0 {
			published = time.UnixMilli(n.PublishTime).Format(weekLayout)
		}
		notes = append(notes, []any{n.Wechat, n.Title, n.Nickname, published, optionalInt(n.Previous), n.Total,
			optionalInt(n.Growth), n.status(), n.URL})
		if n.Final {
			finals = append(finals, []any{n.Wechat, n.Title, n.Nickname, published, n.Total, optionalInt(n.TotalGrowth), n.status(), n.URL})
		}
	}
	return writeXLSX([]xlsxSheet{
		{name: "用户汇总", widths: []int{26, 24, 10, 10, 10, 12, 12, 8, 10}, rows: customers},
		{name: "笔记明细", widths: []int{18, 44, 20, 12, 12, 12, 12, 10, 50}, rows: notes},
		{name: "本周结束跟踪", widths: []int{18, 44, 20, 12, 12, 14, 10, 50}, rows: finals},
	})
}

// ================ HTTP Handlers ================

// loadWeeklyReport 按 week 参数读取周报，出错时已写好响应并返回 nil。
func (s *AppServer) loadWeeklyReport(c *gin.Context) *WeeklyReport {
	now := time.Now()
	due := weeklyDue(now)
	if week := c.Query("week"); week != "" {
		day, err := time.ParseInLocation(weekLayout, week, now.Location())
		if err != nil || day.Weekday() != refreshWeekday || day.Add(refreshHour*time.Hour).After(now) {
			respondError(c, http.StatusBadRequest, "INVALID_REQUEST", "week 应为已到刷新时间的周四日期，如 2026-12-24", nil)
			return nil
		}
		due = weeklyDue(day.Add((refreshHour + 1) * time.Hour))
	}
	report, err := s.store.WeeklyReport(due)
	if err == nil {
		report.Weeks, err = s.store.ReportWeeks(now)
	}
	if err != nil {
		respondError(c, http.StatusInternalServerError, "WEEKLY_REPORT_FAILED", "生成周报失败", err.Error())
		return nil
	}
	return report
}

func (s *AppServer) weeklyReportHandler(c *gin.Context) {
	if report := s.loadWeeklyReport(c); report != nil {
		respondSuccess(c, report, "获取周报成功")
	}
}

func (s *AppServer) downloadWeeklyReportHandler(c *gin.Context) {
	report := s.loadWeeklyReport(c)
	if report == nil {
		return
	}
	data, err := report.xlsx()
	if err != nil {
		respondError(c, http.StatusInternalServerError, "WEEKLY_REPORT_FAILED", "生成周报失败", err.Error())
		return
	}
	c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="weekly_report_%s.xlsx"`, report.Week))
	c.Data(http.StatusOK, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", data)
}
