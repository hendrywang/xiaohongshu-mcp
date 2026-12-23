package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/go-rod/rod"
	"github.com/sirupsen/logrus"
	myerrors "github.com/xpzouying/xiaohongshu-mcp/errors"
	"github.com/xpzouying/xiaohongshu-mcp/xiaohongshu"
)

const (
	refreshWeekday = time.Thursday
	refreshHour    = 18

	// maxRefreshFailures 连续失败达到此数即停止整轮，避免在登录失效、令牌过期或风控时继续请求。
	maxRefreshFailures = 5
)

// 刷新来源。
const (
	refreshWeekly = "weekly"
	refreshManual = "manual"
)

// 刷新轮次状态。
const (
	refreshRunning    = "running"
	refreshPaused     = "paused"
	refreshBlocked    = "blocked" // 需要用户处理后手动继续
	refreshCompleted  = "completed"
	refreshSuperseded = "superseded" // 未跑完就被新一轮取代
)

// 单条笔记的刷新结果。
const (
	refreshItemDone        = "done"
	refreshItemUnavailable = "unavailable"
	refreshItemFailed      = "failed"
)

// weeklyDue 返回不晚于 now 的最近一次统一刷新时间（本地时区）。
func weeklyDue(now time.Time) time.Time {
	days := (int(now.Weekday()) - int(refreshWeekday) + 7) % 7
	due := time.Date(now.Year(), now.Month(), now.Day()-days, refreshHour, 0, 0, 0, now.Location())
	if due.After(now) {
		due = due.AddDate(0, 0, -7)
	}
	return due
}

// RefreshRun 一轮统一刷新及其进度。
type RefreshRun struct {
	ID          int64  `json:"id"`
	Kind        string `json:"kind"` // weekly / manual
	DueAt       int64  `json:"due_at"`
	Status      string `json:"status"`
	Error       string `json:"error,omitempty"`
	StartedAt   int64  `json:"started_at"`
	FinishedAt  int64  `json:"finished_at,omitempty"`
	Total       int    `json:"total"`
	Done        int    `json:"done"`
	Unavailable int    `json:"unavailable"`
	Failed      int    `json:"failed"`
}

// refreshNote 待刷新的笔记。
type refreshNote struct {
	FeedID      string
	XsecToken   string
	OriginalURL string
	ExploreURL  string
	Unavailable bool // 刷新前已标记为不可访问
}

// ================ 存储 ================

// pendingNotes 本轮还没刷新的跟踪中笔记，参数为 pendingArgs 的返回值。
// 一轮只要求数据不早于 due_at，因此中断后可直接续跑。
var pendingNotes = `
FROM notes n JOIN note_tracking t ON t.feed_id = n.feed_id JOIN refresh_runs r ON r.id = ?1
WHERE n.checked_at < r.due_at AND ` + trackedSQL("?2") + `
	AND NOT EXISTS (SELECT 1 FROM refresh_items i WHERE i.run_id = r.id AND i.feed_id = n.feed_id)`

func (r *RefreshRun) pendingArgs() []any {
	return []any{r.ID, weeklyDue(time.UnixMilli(r.DueAt)).UnixMilli()}
}

// LatestRefreshRun 返回最近一轮刷新，从未刷新过时返回 nil。
func (s *StudioStore) LatestRefreshRun() (*RefreshRun, error) {
	r := &RefreshRun{}
	err := s.db.QueryRow(`
		SELECT r.id, r.kind, r.due_at, r.status, r.error, r.started_at, r.finished_at,
			(SELECT COUNT(*) FROM refresh_items WHERE run_id = r.id AND status = 'done'),
			(SELECT COUNT(*) FROM refresh_items WHERE run_id = r.id AND status = 'unavailable'),
			(SELECT COUNT(*) FROM refresh_items WHERE run_id = r.id AND status = 'failed')
		FROM refresh_runs r ORDER BY r.id DESC LIMIT 1`).
		Scan(&r.ID, &r.Kind, &r.DueAt, &r.Status, &r.Error, &r.StartedAt, &r.FinishedAt, &r.Done, &r.Unavailable, &r.Failed)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	r.Total = r.Done + r.Unavailable + r.Failed
	if r.Status == refreshCompleted {
		return r, nil
	}
	var pending int
	if err := s.db.QueryRow(`SELECT COUNT(*) `+pendingNotes, r.pendingArgs()...).Scan(&pending); err != nil {
		return nil, err
	}
	r.Total += pending
	return r, nil
}

// StartRefreshRun 新建一轮刷新，取代未完成的旧轮次。没有需要刷新的笔记时返回 false。
func (s *StudioStore) StartRefreshRun(kind string, due, now time.Time) (started bool, err error) {
	err = s.inTx(func(tx *sql.Tx) error {
		if err := tx.QueryRow(`SELECT EXISTS (SELECT 1 FROM note_tracking t WHERE t.checked_at < ?1 AND `+trackedSQL("?2")+`)`,
			due.UnixMilli(), weeklyDue(due).UnixMilli()).Scan(&started); err != nil || !started {
			return err
		}
		if _, err := tx.Exec(`UPDATE refresh_runs SET status = ?, finished_at = ? WHERE status IN (?, ?, ?)`,
			refreshSuperseded, now.UnixMilli(), refreshRunning, refreshPaused, refreshBlocked); err != nil {
			return err
		}
		_, err := tx.Exec(`INSERT INTO refresh_runs (kind, due_at, status, started_at) VALUES (?, ?, ?, ?)`,
			kind, due.UnixMilli(), refreshRunning, now.UnixMilli())
		return err
	})
	return started, err
}

func (s *StudioStore) SetRefreshStatus(id int64, status, reason string) error {
	finished := int64(0)
	if status == refreshCompleted {
		finished = time.Now().UnixMilli()
	}
	_, err := s.db.Exec(`UPDATE refresh_runs SET status = ?, error = ?, finished_at = ? WHERE id = ?`,
		status, reason, finished, id)
	return err
}

// ResumeRefreshRun 继续一轮刷新，失败过的笔记会重新尝试。
func (s *StudioStore) ResumeRefreshRun(id int64) error {
	return s.inTx(func(tx *sql.Tx) error {
		if _, err := tx.Exec(`DELETE FROM refresh_items WHERE run_id = ? AND status = ?`, id, refreshItemFailed); err != nil {
			return err
		}
		_, err := tx.Exec(`UPDATE refresh_runs SET status = ?, error = '', finished_at = 0 WHERE id = ?`, refreshRunning, id)
		return err
	})
}

// NextRefreshNote 返回下一条待刷新的笔记，全部处理完时返回 nil。
// 新发布的优先，早已失效的放最后，这样当晚刷不完时先保证变化大的数据。
func (s *StudioStore) NextRefreshNote(run *RefreshRun) (*refreshNote, error) {
	n := &refreshNote{}
	err := s.db.QueryRow(`SELECT n.feed_id, n.xsec_token, n.original_url, n.explore_url, n.unavailable_reason <> '' `+
		pendingNotes+` ORDER BY n.unavailable_reason <> '', n.publish_time DESC, n.feed_id LIMIT 1`, run.pendingArgs()...).
		Scan(&n.FeedID, &n.XsecToken, &n.OriginalURL, &n.ExploreURL, &n.Unavailable)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return n, err
}

// SaveRefreshResult 保存单条刷新结果。item 为 nil 表示本次没有取到数据。
func (s *StudioStore) SaveRefreshResult(runID int64, feedID string, item *ExportNoteItem, status, reason string) error {
	return s.inTx(func(tx *sql.Tx) error {
		// 刷新期间笔记可能随用户一起被删除，不能重新写回来。
		var exists bool
		if err := tx.QueryRow(`SELECT EXISTS (SELECT 1 FROM notes WHERE feed_id = ?)`, feedID).Scan(&exists); err != nil || !exists {
			return err
		}
		if _, err := tx.Exec(`INSERT OR REPLACE INTO refresh_items (run_id, feed_id, status, error) VALUES (?, ?, ?, ?)`,
			runID, feedID, status, reason); err != nil {
			return err
		}
		if item == nil {
			return nil
		}
		if err := recordAccess(tx, feedID, item.Unavailable, item.CheckedAt); err != nil {
			return err
		}
		switch {
		case item.Unavailable:
			return saveUnavailableNote(tx, item)
		default:
			return saveNote(tx, "", item)
		}
	})
}

// ================ 执行 ================

// noteFetcher 读取单条笔记的最新数据。
type noteFetcher interface {
	Fetch(note *refreshNote) (*ExportNoteItem, error)
	Close()
}

// refreshOnce 按需开始并执行一轮刷新。返回 true 表示状态有变化，应立即再检查一次队列。
func (m *ExportTaskManager) refreshOnce(now time.Time) bool {
	run, err := m.nextRefreshRun(now)
	if err != nil {
		logrus.Errorf("读取刷新计划失败: %v", err)
		return false
	}
	if run == nil {
		return false
	}
	// 手动发起的刷新由用户自己决定时间，不受深夜限制。
	if run.Kind == refreshWeekly {
		if until := m.quietUntil(time.Now()); !until.IsZero() {
			m.refreshResumeAt.Store(until.UnixMilli())
			return false
		}
	}
	err = safely(func() error { return m.runRefresh(run) })
	if err == nil {
		return true
	}
	logrus.Errorf("刷新中止: %v", err)
	m.refreshResumeAt.Store(0)
	if err := m.store.SetRefreshStatus(run.ID, refreshBlocked, err.Error()); err != nil {
		logrus.Errorf("保存刷新状态失败: %v", err)
	}
	return false
}

// nextRefreshRun 返回应执行的轮次；到了每周时间就先新建。错过时间的，在下次运行时补上。
func (m *ExportTaskManager) nextRefreshRun(now time.Time) (*RefreshRun, error) {
	run, err := m.store.LatestRefreshRun()
	if err != nil {
		return nil, err
	}
	due := weeklyDue(now)
	if run == nil || run.DueAt < due.UnixMilli() {
		started, err := m.store.StartRefreshRun(refreshWeekly, due, now)
		if err != nil {
			return nil, err
		}
		if started {
			logrus.Infof("开始每周统一刷新，计划时间 %s", due.Format("2006-01-02 15:04"))
			return m.store.LatestRefreshRun()
		}
	}
	if run == nil || run.Status != refreshRunning {
		return nil, nil
	}
	return run, nil
}

// runRefresh 逐条刷新，直到完成、被暂停、进入深夜或有手动采集在等待。返回错误表示需要用户处理。
func (m *ExportTaskManager) runRefresh(run *RefreshRun) error {
	var fetcher noteFetcher
	closeFetcher := func() {
		if fetcher != nil {
			fetcher.Close()
			fetcher = nil
		}
	}
	defer closeFetcher()
	failures := 0
	// 令牌过期或风控时页面同样提示「无法浏览」。新出现的失效先记为失败，
	// 等后面有笔记能正常打开，或本轮正常跑完，再认定为失效；中途停止则留待重试。
	var suspects []*ExportNoteItem
	confirmSuspects := func() error {
		for _, item := range suspects {
			if err := m.store.SaveRefreshResult(run.ID, item.FeedID, item, refreshItemUnavailable, item.Error); err != nil {
				return fmt.Errorf("保存刷新结果失败: %w", err)
			}
		}
		suspects = nil
		return nil
	}
	for {
		current, err := m.store.LatestRefreshRun()
		if err != nil {
			return err
		}
		if len(m.queue) > 0 || current.ID != run.ID || current.Status != refreshRunning {
			return nil
		}
		note, err := m.store.NextRefreshNote(run)
		if err != nil {
			return err
		}
		if note == nil {
			if err := confirmSuspects(); err != nil {
				return err
			}
			m.refreshResumeAt.Store(0)
			return m.store.SetRefreshStatus(run.ID, refreshCompleted, "")
		}
		if wait := time.Until(time.UnixMilli(m.refreshResumeAt.Load())); wait > 0 {
			if wait > refreshCloseAfter {
				closeFetcher()
			}
			m.waitRefresh(wait)
			continue
		}
		if run.Kind == refreshWeekly && !m.quietUntil(time.Now()).IsZero() {
			return nil
		}
		if fetcher == nil {
			if fetcher, err = m.openFetcher(); err != nil {
				return err
			}
		}

		item, err := fetcher.Fetch(note)
		status, reason := refreshItemDone, ""
		switch {
		case errors.Is(err, myerrors.ErrLoginRequired), errors.Is(err, myerrors.ErrVerificationRequired):
			return err
		case errors.Is(err, myerrors.ErrNoteUnavailable):
			status, reason = refreshItemUnavailable, err.Error()
			item = &ExportNoteItem{
				FeedID: note.FeedID, OriginalURL: note.OriginalURL, ExploreURL: note.ExploreURL, XsecToken: note.XsecToken,
				Unavailable: true, Error: reason, CheckedAt: time.Now().UnixMilli(),
			}
			if !note.Unavailable {
				suspects = append(suspects, item)
				status, item = refreshItemFailed, nil
			}
		case err != nil:
			status, reason, item = refreshItemFailed, err.Error(), nil
		}
		if err := m.store.SaveRefreshResult(run.ID, note.FeedID, item, status, reason); err != nil {
			return fmt.Errorf("保存刷新结果失败: %w", err)
		}

		switch {
		case status == refreshItemDone:
			failures = 0
			if err := confirmSuspects(); err != nil {
				return err
			}
		case !note.Unavailable: // 早已失效的笔记再次失败属正常，不计入
			failures++
		}
		if failures >= maxRefreshFailures {
			return fmt.Errorf("连续 %d 条笔记刷新失败，已停止。最近一次原因：%s", failures, reason)
		}
		m.refreshResumeAt.Store(time.Now().Add(m.refreshGap(failures)).UnixMilli())
	}
}

// waitRefresh 等待到可以刷新下一条；有手动采集排队或用户操作刷新时提前返回。
func (m *ExportTaskManager) waitRefresh(d time.Duration) {
	timer := time.NewTimer(d)
	defer timer.Stop()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-timer.C:
			return
		case <-m.refreshWake:
			return
		case <-ticker.C:
			if len(m.queue) > 0 {
				return
			}
		}
	}
}

func (m *ExportTaskManager) wakeRefresh() {
	select {
	case m.refreshWake <- struct{}{}:
	default:
	}
}

type pageNoteFetcher struct {
	page   *rod.Page
	close  func()
	client *http.Client
}

func openNoteFetcher() (noteFetcher, error) {
	page, closePage := openCollectPage()
	if collectLoggedIn(context.Background(), page) {
		return &pageNoteFetcher{page: page, close: closePage, client: newLinkClient()}, nil
	}
	defer closePage()
	if err := xiaohongshu.CheckPageBlocked(page); err != nil {
		return nil, err
	}
	return nil, errors.New("无法确认小红书登录状态，请检查网络并确认已登录，然后点「继续」")
}

func (f *pageNoteFetcher) Close() { f.close() }

// Fetch 只读详情页，不截图、不下载封面、不检测收录。
func (f *pageNoteFetcher) Fetch(note *refreshNote) (*ExportNoteItem, error) {
	item, err := f.read(note, note.XsecToken)
	if !errors.Is(err, myerrors.ErrNoteUnavailable) && !errors.Is(err, myerrors.ErrNoFeedDetail) {
		return item, err
	}
	// 访问令牌过期时页面同样提示无法浏览，重新解析原短链换取新令牌后再确认一次。
	feedID, token, resolveErr := resolveNoteLink(f.client, note.OriginalURL)
	if resolveErr != nil || feedID != note.FeedID || token == "" || token == note.XsecToken {
		return item, err
	}
	exportJitter(5000, 10000)
	return f.read(note, token)
}

func (f *pageNoteFetcher) read(note *refreshNote, token string) (*ExportNoteItem, error) {
	var detail *xiaohongshu.FeedDetailResponse
	err := safely(func() (err error) {
		detail, err = xiaohongshu.NewFeedDetailAction(f.page).GetFeedDetail(
			context.Background(), note.FeedID, token, false, xiaohongshu.DefaultCommentLoadConfig())
		return err
	})
	if err != nil {
		if blocked := xiaohongshu.CheckPageBlocked(f.page); blocked != nil {
			return nil, blocked
		}
		return nil, err
	}
	item := &ExportNoteItem{
		FeedID: note.FeedID, OriginalURL: note.OriginalURL, XsecToken: token, ExploreURL: noteExploreURL(note.FeedID, token),
	}
	item.applyDetail(detail.Note)
	return item, nil
}

// ================ HTTP Handlers ================

func (s *AppServer) getRefreshHandler(c *gin.Context) {
	run, err := s.store.LatestRefreshRun()
	if err != nil {
		respondError(c, http.StatusInternalServerError, "REFRESH_STATUS_FAILED", "获取刷新状态失败", err.Error())
		return
	}
	now := time.Now()
	next := weeklyDue(now).AddDate(0, 0, 7)
	periods, err := s.store.DefaultTrackPeriods()
	if err != nil {
		respondError(c, http.StatusInternalServerError, "REFRESH_STATUS_FAILED", "获取跟踪设置失败", err.Error())
		return
	}
	count, err := s.store.CountTrackedAt(next)
	if err != nil {
		respondError(c, http.StatusInternalServerError, "REFRESH_STATUS_FAILED", "获取刷新计划失败", err.Error())
		return
	}
	state := map[string]any{
		"next_at":        next.UnixMilli(),
		"next_count":     count,
		"next_finish_at": refreshFinishAt(next, count).UnixMilli(),
		"track_periods":  periods,
		"run":            run,
	}
	if run != nil && run.Status == refreshRunning {
		pending := run.Total - run.Done - run.Unavailable - run.Failed
		state["resume_at"] = s.exportManager.refreshResumeAt.Load()
		state["finish_at"] = refreshFinishAt(now, pending).UnixMilli()
	}
	respondSuccess(c, state, "获取刷新状态成功")
}

func (s *AppServer) controlRefreshHandler(c *gin.Context) {
	run, err := s.store.LatestRefreshRun()
	if err != nil {
		respondError(c, http.StatusInternalServerError, "REFRESH_FAILED", "获取刷新状态失败", err.Error())
		return
	}
	conflict := func(message string) {
		respondError(c, http.StatusConflict, "REFRESH_CONFLICT", message, nil)
	}
	running := run != nil && run.Status == refreshRunning

	switch c.Param("action") {
	case "start":
		if running {
			conflict("正在刷新中")
			return
		}
		now := time.Now()
		started, startErr := s.store.StartRefreshRun(refreshManual, now, now)
		if startErr == nil && !started {
			conflict("还没有可刷新的笔记")
			return
		}
		err = startErr
	case "pause":
		if !running {
			conflict("当前没有正在进行的刷新")
			return
		}
		err = s.store.SetRefreshStatus(run.ID, refreshPaused, "")
	case "resume":
		if run == nil || running || (run.Status == refreshCompleted && run.Failed == 0) {
			conflict("没有需要继续的刷新")
			return
		}
		err = s.store.ResumeRefreshRun(run.ID)
	default:
		respondError(c, http.StatusNotFound, "NOT_FOUND", "未知操作", nil)
		return
	}
	if err != nil {
		respondError(c, http.StatusInternalServerError, "REFRESH_FAILED", "操作失败", err.Error())
		return
	}
	if c.Param("action") != "pause" {
		// 用户主动开始或继续时，不再沿用之前的等待（如深夜暂停到 8 点）。
		s.exportManager.refreshResumeAt.Store(0)
	}
	s.exportManager.wakeRefresh()
	s.getRefreshHandler(c)
}
