package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math"
	mrand "math/rand"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/proto"
	"github.com/sirupsen/logrus"
	"github.com/xpzouying/xiaohongshu-mcp/browser"
	"github.com/xpzouying/xiaohongshu-mcp/configs"
	"github.com/xpzouying/xiaohongshu-mcp/cookies"
	myerrors "github.com/xpzouying/xiaohongshu-mcp/errors"
	"github.com/xpzouying/xiaohongshu-mcp/xiaohongshu"
)

const (
	exportExcelFilename = "export.xlsx"
	// maxListedTasks 任务列表最多返回的批次数，更早的批次仍可按 ID 读取。
	maxListedTasks = 50
)

// CreateExportTaskRequest 创建批量采集导表任务的请求参数。
type CreateExportTaskRequest struct {
	RawText            string `json:"raw_text" binding:"required"`
	FetchProfile       *bool  `json:"fetch_profile"`
	CaptureScreenshot  *bool  `json:"capture_screenshot"`
	CheckIndex         *bool  `json:"check_index"`
	CustomIndexKeyword string `json:"custom_index_keyword"`
}

// ExportNoteItem 单条笔记的采集状态与结果。
type ExportNoteItem struct {
	Index          int      `json:"index"`
	Wechat         string   `json:"wechat"`
	OriginalURL    string   `json:"original_url"`
	ExploreURL     string   `json:"explore_url"`
	FeedID         string   `json:"feed_id"`
	XsecToken      string   `json:"xsec_token"`
	Status         string   `json:"status"` // pending / running / done / error
	Error          string   `json:"error,omitempty"`
	Title          string   `json:"title"`
	Desc           string   `json:"desc"`
	PublishTime    int64    `json:"publish_time,omitempty"` // 发布时间，毫秒时间戳
	Tags           []string `json:"tags"`
	CoverURL       string   `json:"cover_url"`
	CoverAsset     string   `json:"cover_asset,omitempty"`
	Screenshot     string   `json:"screenshot_asset,omitempty"`
	UserID         string   `json:"user_id"`
	Nickname       string   `json:"nickname"`
	RedID          string   `json:"red_id"`
	IPLocation     string   `json:"ip_location"`
	LikedCount     string   `json:"liked_count"`
	CollectedCount string   `json:"collected_count"`
	CommentCount   string   `json:"comment_count"`
	SharedCount    string   `json:"shared_count"`
	TotalInteract  int      `json:"total_interact"`
	Indexed        bool     `json:"indexed"`
	IndexedBy      string   `json:"indexed_by,omitempty"`
	IndexChecked   bool     `json:"index_checked"`        // 收录检测是否成功完成；false 时 Indexed 不代表未收录
	CheckedAt      int64    `json:"checked_at,omitempty"` // 读到详情或确认不可访问的时间，毫秒时间戳
	Unavailable    bool     `json:"unavailable,omitempty"`

	coverPNGPath      string
	screenshotPNGPath string
}

// ExportTask 批量采集任务对象。
type ExportTask struct {
	ID                 string            `json:"id"`
	Status             string            `json:"status"` // queued / running / completed / failed
	Stage              string            `json:"stage"`
	Total              int               `json:"total"`
	Completed          int               `json:"completed"`
	Failed             int               `json:"failed"`
	FetchProfile       bool              `json:"fetch_profile"`
	CaptureScreenshot  bool              `json:"capture_screenshot"`
	CheckIndex         bool              `json:"check_index"`
	CustomIndexKeyword string            `json:"custom_index_keyword,omitempty"`
	ExcelReady         bool              `json:"excel_ready"`
	Error              string            `json:"error,omitempty"`
	CreatedAt          time.Time         `json:"created_at"`
	UpdatedAt          time.Time         `json:"updated_at"`
	Items              []*ExportNoteItem `json:"items"`

	dir       string
	excelPath string
}

// ExportTaskManager 管理批量采集导表任务，保证全局串行访问浏览器避免触发风控。
type ExportTaskManager struct {
	mu    sync.RWMutex
	tasks map[string]*ExportTask // 已载入的任务，其余按需从数据库读取
	queue chan string
	store *StudioStore
	run   func(*ExportTask)

	refreshWake chan struct{}
	openFetcher func() (noteFetcher, error)
	refreshGap  func(failures int) time.Duration
	quietUntil  func(time.Time) time.Time
	// refreshResumeAt 下一条笔记的最早刷新时间，毫秒时间戳，同时供页面显示。
	refreshResumeAt atomic.Int64
}

func NewExportTaskManager(store *StudioStore) *ExportTaskManager {
	m := &ExportTaskManager{
		tasks: make(map[string]*ExportTask),
		queue: make(chan string, 32),
		store: store,

		refreshWake: make(chan struct{}, 1),
		openFetcher: openNoteFetcher,
		refreshGap:  new(refreshPacer).next,
		quietUntil:  quietUntil,
	}
	m.run = m.runTask
	return m
}

// Start 处理上次未完成的任务并开始执行队列。
// 须在端口监听成功后调用，避免与另一个运行中的实例同时操作同一份数据。
func (m *ExportTaskManager) Start() {
	if err := m.RecoverInterrupted(); err != nil {
		logrus.Errorf("处理上次未完成的采集任务失败: %v", err)
	}
	go m.workerLoop()
}

var (
	xhsURLRe     = regexp.MustCompile(`https?://(?:xhslink\.com/[^\s\p{Han}]+|(?:www\.)?xiaohongshu\.com/(?:explore|discovery/item)/[^\s\p{Han}]+)`)
	exportNoteID = regexp.MustCompile(`/(?:explore|discovery/item)/([0-9a-fA-F]+)`)
	xhsTopicRe   = regexp.MustCompile(`#([^#\s\[]+)\[话题\]#`)
	xhsHashTagRe = regexp.MustCompile(`#([^\s#]+)`)
)

// ExtractedLink 表示从粘贴文本中提取出的一条链接及其对应的微信号。
type ExtractedLink struct {
	URL    string
	Wechat string
}

// ExtractXHSLinkEntries 按行解析粘贴文本：不含链接的非空行视为当前微信号，
// 后续紧跟的一条或多条小红书链接都会归属到该微信号，同时按链接去重。
func ExtractXHSLinkEntries(raw string) []ExtractedLink {
	seen := make(map[string]bool)
	var out []ExtractedLink
	currentWechat := ""

	for _, line := range strings.Split(raw, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		matches := xhsURLRe.FindAllString(trimmed, -1)
		if len(matches) == 0 {
			currentWechat = trimmed
			continue
		}
		for _, m := range matches {
			u := strings.TrimRight(m, `.,;!?)'"】》」，。！？）`)
			if u == "" || seen[u] {
				continue
			}
			seen[u] = true
			out = append(out, ExtractedLink{
				URL:    u,
				Wechat: currentWechat,
			})
		}
	}
	return out
}

// ExtractXHSLinks 从任意粘贴文本（含小红书分享口令）中提取并去重笔记链接。
func ExtractXHSLinks(raw string) []string {
	entries := ExtractXHSLinkEntries(raw)
	out := make([]string, len(entries))
	for i, e := range entries {
		out[i] = e.URL
	}
	return out
}

func newTaskID() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return time.Now().Format("20060102-150405") + "-" + hex.EncodeToString(b)
}

func boolOrDefault(p *bool, def bool) bool {
	if p == nil {
		return def
	}
	return *p
}

func (m *ExportTaskManager) CreateTask(req CreateExportTaskRequest) (*ExportTask, error) {
	entries := ExtractXHSLinkEntries(req.RawText)
	if len(entries) == 0 {
		return nil, fmt.Errorf("未识别到有效的小红书链接（支持 xhslink.com 短链或 xiaohongshu.com/explore/ 链接）")
	}

	id := newTaskID()
	taskDir := m.store.taskDir(id)
	if err := os.MkdirAll(taskDir, 0755); err != nil {
		return nil, err
	}

	now := time.Now()
	items := make([]*ExportNoteItem, len(entries))
	for i, e := range entries {
		items[i] = &ExportNoteItem{
			Index:       i + 1,
			Wechat:      e.Wechat,
			OriginalURL: e.URL,
			Status:      "pending",
		}
	}

	task := &ExportTask{
		ID:                 id,
		Status:             "queued",
		Stage:              "已入队，等待执行",
		Total:              len(entries),
		FetchProfile:       boolOrDefault(req.FetchProfile, true),
		CaptureScreenshot:  boolOrDefault(req.CaptureScreenshot, true),
		CheckIndex:         boolOrDefault(req.CheckIndex, true),
		CustomIndexKeyword: strings.TrimSpace(req.CustomIndexKeyword),
		CreatedAt:          now,
		UpdatedAt:          now,
		Items:              items,
		dir:                taskDir,
		excelPath:          filepath.Join(taskDir, exportExcelFilename),
	}

	if err := m.store.SaveTask(task); err != nil {
		return nil, fmt.Errorf("保存采集任务失败: %w", err)
	}
	created := m.cloneTask(task)

	m.mu.Lock()
	m.tasks[id] = task
	m.mu.Unlock()

	select {
	case m.queue <- id:
	default:
		m.mu.Lock()
		delete(m.tasks, id)
		m.mu.Unlock()
		if err := m.store.DeleteTask(id); err != nil {
			logrus.Errorf("撤销采集任务 %s 失败: %v", id, err)
		}
		return nil, fmt.Errorf("任务队列已满，请稍后再试")
	}

	return created, nil
}

// lookup 返回任务，内存中没有时从数据库载入。
func (m *ExportTaskManager) lookup(id string) (*ExportTask, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if t, ok := m.tasks[id]; ok {
		return t, true
	}
	t, err := m.store.LoadTask(id)
	if err != nil {
		logrus.Errorf("读取采集任务 %s 失败: %v", id, err)
	}
	if t == nil {
		return nil, false
	}
	m.tasks[id] = t
	return t, true
}

func (m *ExportTaskManager) ListTasks() ([]*ExportTask, error) {
	ids, err := m.store.RecentTaskIDs(maxListedTasks)
	if err != nil {
		return nil, err
	}
	list := make([]*ExportTask, 0, len(ids))
	for _, id := range ids {
		if t, ok := m.GetTask(id); ok {
			list = append(list, t)
		}
	}
	return list, nil
}

func (m *ExportTaskManager) GetTask(id string) (*ExportTask, bool) {
	t, ok := m.lookup(id)
	if !ok {
		return nil, false
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.cloneTask(t), true
}

// HasActive 是否有排队或执行中的任务。
func (m *ExportTaskManager) HasActive() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, t := range m.tasks {
		if t.Status == "queued" || t.Status == "running" {
			return true
		}
	}
	return false
}

func (m *ExportTaskManager) GetExcelPath(id string) (string, bool) {
	t, ok := m.GetTask(id)
	if !ok || !t.ExcelReady {
		return "", false
	}
	return t.excelPath, true
}

func (m *ExportTaskManager) GetAssetPath(id, file string) (string, bool) {
	clean := filepath.Base(file)
	if clean == "." || clean == ".." || clean != file {
		return "", false
	}
	t, ok := m.lookup(id)
	if !ok {
		return "", false
	}
	p := filepath.Join(t.dir, clean)
	if _, err := os.Stat(p); err != nil {
		return "", false
	}
	return p, true
}

func (m *ExportTaskManager) cloneTask(t *ExportTask) *ExportTask {
	cp := *t
	cp.Items = make([]*ExportNoteItem, len(t.Items))
	for i, it := range t.Items {
		itemCp := *it
		cp.Items[i] = &itemCp
	}
	return &cp
}

// workerLoop 串行执行手动采集与每周刷新，手动采集优先。
func (m *ExportTaskManager) workerLoop() {
	// 按分钟对照时钟，而不是一次睡到周四：电脑休眠期间计时器会停。
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case id := <-m.queue:
			m.runQueued(id)
			continue
		default:
		}
		if m.refreshOnce(time.Now()) {
			continue
		}
		select {
		case id := <-m.queue:
			m.runQueued(id)
		case <-m.refreshWake:
		case <-ticker.C:
		}
	}
}

func (m *ExportTaskManager) runQueued(id string) {
	m.mu.RLock()
	task, ok := m.tasks[id]
	m.mu.RUnlock()
	if !ok {
		return
	}
	m.runTaskSafely(task)
	m.persist(task)
}

// persist 保存任务当前进度。失败时不中断采集，但要让用户知道结果没有入库。
func (m *ExportTaskManager) persist(task *ExportTask) {
	m.mu.RLock()
	snapshot := m.cloneTask(task)
	m.mu.RUnlock()
	if err := m.store.SaveTask(snapshot); err != nil {
		logrus.Errorf("保存采集任务 %s 失败: %v", task.ID, err)
		m.updateTask(task, func() {
			task.Error = "采集结果未能写入数据库: " + err.Error()
		})
	}
}

// RecoverInterrupted 把上次退出时未完成的任务标为中断。
func (m *ExportTaskManager) RecoverInterrupted() error {
	ids, err := m.store.UnfinishedTaskIDs()
	if err != nil {
		return err
	}
	for _, id := range ids {
		task, err := m.store.LoadTask(id)
		if err != nil {
			return err
		}
		markInterrupted(task, "程序退出，任务中断", "程序在采集过程中退出，未完成的链接请重新采集")
		if err := m.store.SaveTask(task); err != nil {
			return err
		}
	}
	return nil
}

// markInterrupted 结束未跑完的任务：已读到详情的条目保留结果，其余标为失败。
func markInterrupted(task *ExportTask, stage, reason string) {
	task.Status = "failed"
	task.Stage = stage
	task.Error = reason
	task.Completed, task.Failed = 0, 0
	for _, item := range task.Items {
		if item.Status == "pending" || item.Status == "running" {
			if item.CheckedAt > 0 {
				item.Status = "done"
			} else {
				item.Status = "error"
				item.Error = "任务中断，未完成采集"
			}
		}
		if item.Status == "done" {
			task.Completed++
		} else {
			task.Failed++
		}
	}
}

func (m *ExportTaskManager) updateTask(t *ExportTask, fn func()) {
	m.mu.Lock()
	defer m.mu.Unlock()
	fn()
	t.UpdatedAt = time.Now()
}

// safely 把页面操作的 panic 转成 error。go-rod 的 Must 系列在超时时会 panic，
// 而采集跑在独立 goroutine，未捕获会让整个服务退出。
func safely(fn func() error) (err error) {
	defer func() {
		if r := recover(); r != nil {
			logrus.Errorf("页面操作异常: %v\n%s", r, debug.Stack())
			err = fmt.Errorf("页面操作异常: %v", r)
		}
	}()
	return fn()
}

// runTaskSafely 执行任务，意外中断时把任务标为失败，不影响后续任务。
func (m *ExportTaskManager) runTaskSafely(task *ExportTask) {
	err := safely(func() error {
		m.run(task)
		return nil
	})
	if err == nil {
		return
	}
	m.updateTask(task, func() {
		markInterrupted(task, "任务意外中断", err.Error())
	})
}

func noteExploreURL(feedID, xsecToken string) string {
	return fmt.Sprintf("https://www.xiaohongshu.com/explore/%s?xsec_token=%s&xsec_source=app_share",
		feedID, url.QueryEscape(xsecToken))
}

func newLinkClient() *http.Client {
	return &http.Client{
		Timeout: 20 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

// openCollectPage 启动采集用浏览器（复用当前登录态与指纹配置）。
func openCollectPage() (*rod.Page, func()) {
	var opts []browser.Option
	if proxy := configs.ProxyFromEnv(); proxy != "" {
		opts = append(opts, browser.WithProxy(proxy))
	}
	cookieStore := cookies.NewLoadCookie(cookies.GetCookiesFilePath())
	if seed := configs.ResolveFingerprintSeed(cookieStore); seed > 0 {
		opts = append(opts, browser.WithFingerprintSeed(seed))
	}
	b := browser.NewBrowser(configs.IsHeadless(), opts...)
	opened := false
	defer func() {
		if !opened {
			b.Close()
		}
	}()
	page := b.NewPage()
	_ = page.SetViewport(&proto.EmulationSetDeviceMetricsOverride{
		Width:             1440,
		Height:            900,
		DeviceScaleFactor: 1,
	})
	opened = true
	return page, b.Close
}

func collectLoggedIn(ctx context.Context, page *rod.Page) bool {
	var loggedIn bool
	err := safely(func() (err error) {
		loggedIn, err = xiaohongshu.NewLogin(page).CheckLoginStatus(ctx)
		return err
	})
	if err == nil && loggedIn {
		return true
	}
	_ = page.WaitStable(1500 * time.Millisecond)
	exists, _, _ := page.Has(`.main-container .user .link-wrapper .channel`)
	return exists
}

// applyDetail 写入详情页内容，并记录采集时间。
func (item *ExportNoteItem) applyDetail(note xiaohongshu.FeedDetail) {
	item.CheckedAt = time.Now().UnixMilli()
	item.Title = strings.TrimSpace(note.Title)
	item.Desc = cleanNoteDesc(note.Desc)
	item.PublishTime = note.Time
	item.Tags = extractNoteTags(item.Desc)
	item.UserID = note.User.UserID
	item.Nickname = note.User.Nickname
	if item.Nickname == "" {
		item.Nickname = note.User.NickName
	}
	item.IPLocation = note.IPLocation
	item.LikedCount = note.InteractInfo.LikedCount
	item.CollectedCount = note.InteractInfo.CollectedCount
	item.CommentCount = note.InteractInfo.CommentCount
	item.SharedCount = note.InteractInfo.SharedCount
	item.TotalInteract = parseInteractCount(item.LikedCount) + parseInteractCount(item.CollectedCount) +
		parseInteractCount(item.CommentCount) + parseInteractCount(item.SharedCount)
}

// reuseCollected 同一批内不同链接指向同一笔记时，沿用已有结果，不重复打开详情页。
func (t *ExportTask) reuseCollected(item *ExportNoteItem) bool {
	for _, prev := range t.Items {
		if prev == item || prev.FeedID != item.FeedID || prev.CheckedAt == 0 {
			continue
		}
		index, wechat, originalURL := item.Index, item.Wechat, item.OriginalURL
		*item = *prev
		item.Index, item.Wechat, item.OriginalURL = index, wechat, originalURL
		switch item.Status {
		case "done":
			t.Completed++
		case "error":
			t.Failed++
		}
		return true
	}
	return false
}

func (m *ExportTaskManager) runTask(task *ExportTask) {
	m.updateTask(task, func() {
		task.Status = "running"
		task.Stage = "正在解析短链..."
	})

	httpClient := newLinkClient()

	// Step 1: 解析所有链接的 feed_id 与 xsec_token
	for _, item := range task.Items {
		feedID, xsecToken, err := resolveNoteLink(httpClient, item.OriginalURL)
		m.updateTask(task, func() {
			if err != nil {
				item.Status = "error"
				item.Error = "链接解析失败: " + err.Error()
				task.Failed++
			} else {
				item.FeedID = feedID
				item.XsecToken = xsecToken
				item.ExploreURL = noteExploreURL(feedID, xsecToken)
			}
		})
		exportJitter(300, 700)
	}
	m.persist(task)

	page, closePage := openCollectPage()
	defer closePage()

	ctx := context.Background()

	// 验证登录态
	m.updateTask(task, func() {
		task.Stage = "正在验证小红书登录状态..."
	})
	if !collectLoggedIn(ctx, page) {
		m.updateTask(task, func() {
			task.Status = "failed"
			task.Stage = "登录态已失效"
			task.Error = "当前未登录或登录态已过期，请先在右上角点击「扫码登录」后再试"
		})
		return
	}

	// Step 2: 逐条抓取笔记详情、封面与截图
	profileTokens := make(map[string]string)
	for _, item := range task.Items {
		if item.FeedID == "" {
			continue
		}
		var reused bool
		m.updateTask(task, func() { reused = task.reuseCollected(item) })
		if reused {
			m.persist(task)
			continue
		}
		m.updateTask(task, func() {
			item.Status = "running"
			task.Stage = fmt.Sprintf("正在抓取第 %d/%d 条笔记详情与截图...", item.Index, task.Total)
		})

		var detail *xiaohongshu.FeedDetailResponse
		err := safely(func() (err error) {
			detail, err = xiaohongshu.NewFeedDetailAction(page).GetFeedDetail(
				ctx, item.FeedID, item.XsecToken, false, xiaohongshu.DefaultCommentLoadConfig(),
			)
			return err
		})
		if err != nil {
			m.updateTask(task, func() {
				item.Status = "error"
				item.Error = "抓取详情失败: " + err.Error()
				if errors.Is(err, myerrors.ErrNoteUnavailable) {
					item.Error = err.Error()
					item.Unavailable = true
					item.CheckedAt = time.Now().UnixMilli()
				}
				task.Failed++
			})
			m.persist(task)
			exportJitter(2000, 3500)
			continue
		}

		if tok := extractDetailAuthorToken(page, detail.Note.User.UserID); tok != "" {
			profileTokens[detail.Note.User.UserID] = tok
		} else if _, ok := profileTokens[detail.Note.User.UserID]; !ok {
			profileTokens[detail.Note.User.UserID] = item.XsecToken
		}

		var ssAsset, ssPNG string
		if task.CaptureScreenshot {
			time.Sleep(1000 * time.Millisecond)
			ssName := fmt.Sprintf("screenshot_%02d.png", item.Index)
			ssRaw := filepath.Join(task.dir, "raw_"+ssName)
			ssOut := filepath.Join(task.dir, ssName)
			if err := captureDetailScreenshot(page, ssRaw); err == nil {
				if err := convertImageToPNG(ssRaw, ssOut, exportImageHeight); err == nil {
					ssAsset = ssName
					ssPNG = ssOut
					_ = os.Remove(ssRaw)
				} else {
					ssAsset = "raw_" + ssName
					ssPNG = ssRaw
				}
			}
		}

		var coverURL, coverAsset, coverPNG string
		if len(detail.Note.ImageList) > 0 {
			coverURL = detail.Note.ImageList[0].URLDefault
			if coverURL == "" {
				coverURL = detail.Note.ImageList[0].URLPre
			}
			if coverURL != "" {
				rawCover := filepath.Join(task.dir, fmt.Sprintf("cover_%02d.raw", item.Index))
				coverName := fmt.Sprintf("cover_%02d.png", item.Index)
				coverOut := filepath.Join(task.dir, coverName)
				if err := downloadAsset(httpClient, coverURL, rawCover); err == nil {
					if err := convertImageToPNG(rawCover, coverOut, exportImageHeight); err == nil {
						coverAsset = coverName
						coverPNG = coverOut
					}
					_ = os.Remove(rawCover)
				}
			}
		}

		m.updateTask(task, func() {
			item.applyDetail(detail.Note)
			item.CoverURL = coverURL
			item.CoverAsset = coverAsset
			item.coverPNGPath = coverPNG
			item.Screenshot = ssAsset
			item.screenshotPNGPath = ssPNG
			if !task.FetchProfile && !task.CheckIndex {
				item.Status = "done"
				task.Completed++
			}
		})
		m.persist(task)

		exportJitter(2000, 3500)
	}

	// Step 3: 抓取作者主页（小红书号与 IP 属地），同作者去重
	if task.FetchProfile {
		profileCache := make(map[string]xiaohongshu.UserBasicInfo)
		for _, item := range task.Items {
			if item.UserID == "" || item.Status == "error" {
				continue
			}
			if info, ok := profileCache[item.UserID]; ok {
				m.updateTask(task, func() {
					applyProfileBasicInfo(item, info)
				})
				continue
			}
			m.updateTask(task, func() {
				task.Stage = fmt.Sprintf("正在获取作者「%s」的小红书号与 IP 属地...", item.Nickname)
			})
			var prof *xiaohongshu.UserProfileResponse
			err := safely(func() (err error) {
				prof, err = xiaohongshu.NewUserProfileAction(page).UserProfile(ctx, item.UserID, profileTokens[item.UserID], xiaohongshu.TabNotes)
				return err
			})
			if err != nil {
				logrus.Warnf("export task %s: fetch profile %s failed: %v", task.ID, item.UserID, err)
			} else {
				profileCache[item.UserID] = prof.UserBasicInfo
				m.updateTask(task, func() {
					applyProfileBasicInfo(item, prof.UserBasicInfo)
				})
			}
			exportJitter(2000, 3200)
		}
	}

	// Step 4: 检查搜索收录
	if task.CheckIndex {
		// 若用户指定了收录检查词，或存在高频共享 tag，先批量查一次以减少请求
		var batchKeywords []string
		if task.CustomIndexKeyword != "" {
			batchKeywords = append(batchKeywords, task.CustomIndexKeyword)
		} else {
			tagFreq := make(map[string]int)
			for _, it := range task.Items {
				seen := make(map[string]bool)
				for _, tg := range it.Tags {
					if !seen[tg] {
						tagFreq[tg]++
						seen[tg] = true
					}
				}
			}
			var bestTag string
			bestCount := 2
			for tg, cnt := range tagFreq {
				if cnt > bestCount && len([]rune(tg)) >= 5 {
					bestTag = tg
					bestCount = cnt
				}
			}
			if bestTag != "" {
				batchKeywords = append(batchKeywords, bestTag)
			}
		}

		for _, kw := range batchKeywords {
			m.updateTask(task, func() {
				task.Stage = fmt.Sprintf("正在按关键词「%s」批量检测收录...", kw)
			})
			feeds, err := searchForIndex(ctx, page, kw, xiaohongshu.FilterOption{SortBy: "最新"})
			if err != nil {
				logrus.Warnf("export task %s: 批量收录检测失败: %v", task.ID, err)
			} else {
				hit := make(map[string]bool, len(feeds))
				for _, f := range feeds {
					hit[f.ID] = true
				}
				m.updateTask(task, func() {
					for _, it := range task.Items {
						if !it.Indexed && hit[it.FeedID] {
							it.Indexed = true
							it.IndexChecked = true
							it.IndexedBy = "tag:" + kw
						}
					}
				})
			}
			exportJitter(2200, 3500)
		}

		for _, item := range task.Items {
			if item.FeedID == "" || item.Status == "error" || item.Indexed {
				continue
			}
			q := buildNoteSearchQuery(item)
			if q == "" {
				continue
			}
			m.updateTask(task, func() {
				task.Stage = fmt.Sprintf("正在检测第 %d/%d 条笔记收录状态...", item.Index, task.Total)
			})
			feeds, err := searchForIndex(ctx, page, q)
			if err != nil {
				logrus.Warnf("export task %s: 第 %d 条收录检测失败: %v", task.ID, item.Index, err)
			} else {
				m.updateTask(task, func() {
					item.IndexChecked = true
					for _, f := range feeds {
						if f.ID == item.FeedID {
							item.Indexed = true
							item.IndexedBy = "query:" + q
							break
						}
					}
				})
			}
			exportJitter(2200, 3500)
		}
	}

	// 收尾：把未出错的条目置为 done，生成 Excel
	m.updateTask(task, func() {
		done := 0
		for _, it := range task.Items {
			if it.Status != "error" {
				it.Status = "done"
				done++
			}
		}
		task.Completed = done
		task.Stage = "正在生成 Excel 表格..."
	})

	if err := WriteExportXLSX(task.Items, task.excelPath); err != nil {
		m.updateTask(task, func() {
			task.Status = "failed"
			task.Stage = "Excel 生成失败"
			task.Error = err.Error()
		})
		return
	}

	m.updateTask(task, func() {
		task.ExcelReady = true
		task.Status = "completed"
		task.Stage = fmt.Sprintf("已完成（成功 %d / %d 条），可下载 Excel", task.Completed, task.Total)
	})
}

func searchForIndex(ctx context.Context, page *rod.Page, keyword string, filters ...xiaohongshu.FilterOption) (feeds []xiaohongshu.Feed, err error) {
	err = safely(func() (err error) {
		feeds, err = xiaohongshu.NewSearchAction(page).Search(ctx, keyword, filters...)
		return err
	})
	return feeds, err
}

// indexedLabel 返回表格中的收录结果，区分「未收录」与「没有查到结果」。
func indexedLabel(item *ExportNoteItem) string {
	switch {
	case item.Indexed:
		return "是"
	case item.IndexChecked:
		return "否"
	default:
		return "未检测"
	}
}

func resolveNoteLink(client *http.Client, rawURL string) (feedID, xsecToken string, err error) {
	if u, parseErr := url.Parse(rawURL); parseErr == nil {
		if m := exportNoteID.FindStringSubmatch(u.Path); len(m) >= 2 {
			return m[1], u.Query().Get("xsec_token"), nil
		}
	}

	cur := rawURL
	for step := 0; step < 5; step++ {
		req, err := http.NewRequest(http.MethodGet, cur, nil)
		if err != nil {
			return "", "", err
		}
		req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Safari/537.36")
		resp, err := client.Do(req)
		if err != nil {
			return "", "", err
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		resp.Body.Close()

		loc := resp.Header.Get("Location")
		if loc == "" {
			break
		}
		u, err := url.Parse(loc)
		if err != nil {
			return "", "", err
		}
		if rp := u.Query().Get("redirectPath"); rp != "" {
			if ru, err := url.Parse(rp); err == nil {
				u = ru
				loc = rp
			}
		}
		if m := exportNoteID.FindStringSubmatch(u.Path); len(m) >= 2 {
			return m[1], u.Query().Get("xsec_token"), nil
		}
		cur = loc
	}
	return "", "", fmt.Errorf("无法从链接提取笔记 ID")
}

func cleanNoteDesc(s string) string {
	return strings.TrimSpace(xhsTopicRe.ReplaceAllString(s, "#$1"))
}

func extractNoteTags(desc string) []string {
	matches := xhsHashTagRe.FindAllStringSubmatch(desc, -1)
	var tags []string
	for _, m := range matches {
		if len(m) >= 2 && m[1] != "" {
			tags = append(tags, m[1])
		}
	}
	return tags
}

func extractDetailAuthorToken(page *rod.Page, userID string) string {
	if userID == "" {
		return ""
	}
	el, err := page.Timeout(2 * time.Second).Element(fmt.Sprintf(`a[href*="/user/profile/%s"]`, userID))
	if err != nil || el == nil {
		return ""
	}
	href, err := el.Attribute("href")
	if err != nil || href == nil {
		return ""
	}
	u, err := url.Parse(*href)
	if err != nil {
		return ""
	}
	return u.Query().Get("xsec_token")
}

func captureDetailScreenshot(page *rod.Page, outPath string) error {
	img, err := captureElement(page.Timeout(15*time.Second), "#noteContainer")
	if err != nil {
		logrus.Warnf("截取笔记区域失败，改为截取整个窗口: %v", err)
		img, err = page.Screenshot(false, &proto.PageCaptureScreenshot{
			Format: proto.PageCaptureScreenshotFormatPng,
		})
	}
	if err != nil {
		return err
	}
	return os.WriteFile(outPath, img, 0644)
}

// captureElement 以 2 倍清晰度截取元素。
// 倍率只作用于截图，不改页面的 devicePixelRatio，避免影响浏览器标识。
func captureElement(page *rod.Page, selector string) ([]byte, error) {
	el, err := page.Element(selector)
	if err != nil {
		return nil, err
	}
	shape, err := el.Shape()
	if err != nil {
		return nil, err
	}
	box := shape.Box()
	if box == nil || box.Width <= 0 || box.Height <= 0 {
		return nil, fmt.Errorf("元素 %s 不可见", selector)
	}
	// 元素坐标相对视口，截图区域相对整个文档，需要加上滚动距离。
	metrics, err := proto.PageGetLayoutMetrics{}.Call(page)
	if err != nil {
		return nil, err
	}
	return page.Screenshot(false, &proto.PageCaptureScreenshot{
		Format: proto.PageCaptureScreenshotFormatPng,
		Clip: &proto.PageViewport{
			X:      box.X + metrics.CSSVisualViewport.PageX,
			Y:      box.Y + metrics.CSSVisualViewport.PageY,
			Width:  box.Width,
			Height: box.Height,
			Scale:  2,
		},
	})
}

func downloadAsset(client *http.Client, rawURL, outPath string) error {
	req, err := http.NewRequest(http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Safari/537.36")
	req.Header.Set("Referer", "https://www.xiaohongshu.com/")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	f, err := os.Create(outPath)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.Copy(f, resp.Body)
	return err
}

func applyProfileBasicInfo(item *ExportNoteItem, info xiaohongshu.UserBasicInfo) {
	if info.Nickname != "" {
		item.Nickname = info.Nickname
	}
	if info.RedId != "" {
		item.RedID = info.RedId
	}
	if info.IpLocation != "" {
		item.IPLocation = info.IpLocation
	}
}

func buildNoteSearchQuery(item *ExportNoteItem) string {
	q := strings.TrimSpace(item.Title)
	if q == "" {
		firstLine := strings.Split(item.Desc, "\n")[0]
		firstLine = xhsHashTagRe.ReplaceAllString(firstLine, "")
		q = strings.TrimSpace(firstLine)
	}
	runes := []rune(q)
	if len(runes) > 20 {
		q = string(runes[:20])
	}
	return q
}

// parseInteractCount 解析页面上的互动数。「10万+」这类只给下限的值按下限计。
func parseInteractCount(s string) int {
	s = strings.TrimSuffix(strings.TrimSpace(s), "+")
	unit := 1.0
	for suffix, value := range map[string]float64{"千": 1e3, "万": 1e4, "亿": 1e8} {
		if number, ok := strings.CutSuffix(s, suffix); ok {
			s, unit = number, value
			break
		}
	}
	n, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0
	}
	return int(math.Round(n * unit))
}

func exportJitter(minMs, maxMs int) {
	time.Sleep(time.Duration(minMs+mrand.Intn(maxMs-minMs+1)) * time.Millisecond)
}

// ================ HTTP Handlers ================

func (s *AppServer) createExportTaskHandler(c *gin.Context) {
	var req CreateExportTaskRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		respondError(c, http.StatusBadRequest, "INVALID_REQUEST", "请求参数错误", err.Error())
		return
	}
	task, err := s.exportManager.CreateTask(req)
	if err != nil {
		respondError(c, http.StatusBadRequest, "CREATE_EXPORT_TASK_FAILED", err.Error(), nil)
		return
	}
	respondSuccess(c, task, "采集任务已创建")
}

func (s *AppServer) listExportTasksHandler(c *gin.Context) {
	tasks, err := s.exportManager.ListTasks()
	if err != nil {
		respondError(c, http.StatusInternalServerError, "LIST_EXPORT_TASKS_FAILED", "获取采集任务列表失败", err.Error())
		return
	}
	respondSuccess(c, map[string]any{"tasks": tasks}, "获取采集任务列表成功")
}

func (s *AppServer) getExportTaskHandler(c *gin.Context) {
	task, ok := s.exportManager.GetTask(c.Param("id"))
	if !ok {
		respondError(c, http.StatusNotFound, "TASK_NOT_FOUND", "采集任务不存在", nil)
		return
	}
	respondSuccess(c, task, "获取采集任务成功")
}

func (s *AppServer) downloadExportTaskHandler(c *gin.Context) {
	id := c.Param("id")
	excelPath, ok := s.exportManager.GetExcelPath(id)
	if !ok {
		respondError(c, http.StatusNotFound, "EXCEL_NOT_READY", "Excel 文件尚未生成或任务不存在", nil)
		return
	}
	filename := fmt.Sprintf("xiaohongshu_notes_%s.xlsx", id)
	c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	c.File(excelPath)
}

func (s *AppServer) getExportAssetHandler(c *gin.Context) {
	assetPath, ok := s.exportManager.GetAssetPath(c.Param("id"), c.Param("file"))
	if !ok {
		c.Status(http.StatusNotFound)
		return
	}
	c.File(assetPath)
}
