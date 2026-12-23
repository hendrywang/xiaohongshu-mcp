package main

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	myerrors "github.com/xpzouying/xiaohongshu-mcp/errors"
)

type fakeFetcher struct {
	calls []string
	fetch func(*refreshNote) (*ExportNoteItem, error)
}

func (f *fakeFetcher) Fetch(n *refreshNote) (*ExportNoteItem, error) {
	f.calls = append(f.calls, n.FeedID)
	return f.fetch(n)
}

func (f *fakeFetcher) Close() {}

func freshItem(n *refreshNote, liked string) *ExportNoteItem {
	return collectedNote("", n.FeedID, "u1", liked, time.Now())
}

// newRefreshManager 准备 count 条上次刷新时间之前采集的笔记。
func newRefreshManager(t *testing.T, count int, fetch func(*refreshNote) (*ExportNoteItem, error)) (*ExportTaskManager, *fakeFetcher) {
	t.Helper()
	store := newTestStore(t)
	old := weeklyDue(time.Now()).Add(-24 * time.Hour)
	var items []*ExportNoteItem
	for i := range count {
		items = append(items, collectedNote("甲", fmt.Sprintf("n%02d", i), "u1", "10", old))
	}
	saveBatch(t, store, "b1", old, items...)
	f := &fakeFetcher{fetch: fetch}
	m := NewExportTaskManager(store)
	m.openFetcher = func() (noteFetcher, error) { return f, nil }
	m.refreshGap = func(int) time.Duration { return 0 }
	m.quietUntil = func(time.Time) time.Time { return time.Time{} }
	return m, f
}

func latestRun(t *testing.T, m *ExportTaskManager) *RefreshRun {
	t.Helper()
	run, err := m.store.LatestRefreshRun()
	require.NoError(t, err)
	require.NotNil(t, run)
	return run
}

func TestWeeklyDue(t *testing.T) {
	at := func(day, hour, minute int) time.Time { return time.Date(2026, 12, day, hour, minute, 0, 0, time.Local) }
	assert.Equal(t, at(17, 18, 0), weeklyDue(at(23, 12, 0)), "周三属于上一轮")
	assert.Equal(t, at(17, 18, 0), weeklyDue(at(24, 17, 59)))
	assert.Equal(t, at(24, 18, 0), weeklyDue(at(24, 18, 0)))
	assert.Equal(t, at(24, 18, 0), weeklyDue(at(25, 9, 0)))
}

func TestWeeklyRefreshCoversEveryNoteOnce(t *testing.T) {
	m, f := newRefreshManager(t, 3, func(n *refreshNote) (*ExportNoteItem, error) { return freshItem(n, "25"), nil })
	now := time.Now()

	require.True(t, m.refreshOnce(now))
	run := latestRun(t, m)
	assert.Equal(t, refreshCompleted, run.Status)
	assert.Equal(t, "weekly", run.Kind)
	assert.Equal(t, []int{3, 3}, []int{run.Total, run.Done})
	assert.Equal(t, 75, customersByWechat(t, m.store)["甲"].TotalInteract)

	assert.False(t, m.refreshOnce(now.Add(time.Second)), "同一周不重复刷新")
	assert.Len(t, f.calls, 3)
}

func TestRecentlyCollectedNotesWaitForNextThursday(t *testing.T) {
	m, f := newRefreshManager(t, 0, nil)
	saveBatch(t, m.store, "b2", time.Now(), collectedNote("甲", "n1", "u1", "1", time.Now()))
	assert.False(t, m.refreshOnce(time.Now()))
	assert.Empty(t, f.calls)
}

func TestRefreshStopsOnLoginRequiredAndResumes(t *testing.T) {
	blocked := true
	m, f := newRefreshManager(t, 3, nil)
	f.fetch = func(n *refreshNote) (*ExportNoteItem, error) {
		if blocked && n.FeedID == "n01" {
			return nil, myerrors.ErrLoginRequired
		}
		return freshItem(n, "11"), nil
	}
	assert.False(t, m.refreshOnce(time.Now()))
	run := latestRun(t, m)
	assert.Equal(t, refreshBlocked, run.Status)
	assert.Equal(t, []string{"n00", "n01"}, f.calls, "登录失效后不再继续请求")
	assert.False(t, m.refreshOnce(time.Now()), "需要用户手动继续")
	assert.Len(t, f.calls, 2)

	blocked = false
	require.NoError(t, m.store.ResumeRefreshRun(run.ID))
	require.True(t, m.refreshOnce(time.Now()))
	assert.Equal(t, []string{"n00", "n01", "n01", "n02"}, f.calls, "从中断处继续")
	assert.Equal(t, refreshCompleted, latestRun(t, m).Status)
}

func TestRefreshStopsAfterConsecutiveFailures(t *testing.T) {
	m, f := newRefreshManager(t, 8, func(*refreshNote) (*ExportNoteItem, error) {
		return nil, fmt.Errorf("%w: 当前笔记暂时无法浏览", myerrors.ErrNoteUnavailable)
	})
	m.refreshOnce(time.Now())
	assert.Len(t, f.calls, maxRefreshFailures)
	run := latestRun(t, m)
	assert.Equal(t, refreshBlocked, run.Status)
	assert.Equal(t, 8, run.Total)
	assert.Zero(t, customersByWechat(t, m.store)["甲"].UnavailableNote, "整批打不开时不能认定笔记失效")

	f.calls = nil
	f.fetch = func(n *refreshNote) (*ExportNoteItem, error) { return freshItem(n, "11"), nil }
	require.NoError(t, m.store.ResumeRefreshRun(run.ID))
	m.refreshOnce(time.Now())
	assert.Len(t, f.calls, 8, "继续后之前打不开的也要重试")
	assert.Equal(t, 8, latestRun(t, m).Done)
}

func TestRefreshConfirmsUnavailableNote(t *testing.T) {
	for _, gone := range []string{"n00", "n02"} { // 后面有成功的，以及最后一条
		m, _ := newRefreshManager(t, 3, func(n *refreshNote) (*ExportNoteItem, error) {
			if n.FeedID == gone {
				return nil, fmt.Errorf("%w: 该笔记已被删除", myerrors.ErrNoteUnavailable)
			}
			return freshItem(n, "11"), nil
		})
		m.refreshOnce(time.Now())
		run := latestRun(t, m)
		assert.Equal(t, []int{2, 1, 0}, []int{run.Done, run.Unavailable, run.Failed})
		assert.Equal(t, 1, customersByWechat(t, m.store)["甲"].UnavailableNote)
	}
}

func TestRefreshRetriesOnlyFailedNotes(t *testing.T) {
	fail := true
	m, f := newRefreshManager(t, 3, nil)
	f.fetch = func(n *refreshNote) (*ExportNoteItem, error) {
		if fail && n.FeedID == "n01" {
			return nil, errors.New("超时")
		}
		return freshItem(n, "11"), nil
	}
	m.refreshOnce(time.Now())
	run := latestRun(t, m)
	assert.Equal(t, refreshCompleted, run.Status)
	assert.Equal(t, 1, run.Failed)

	fail, f.calls = false, nil
	require.NoError(t, m.store.ResumeRefreshRun(run.ID))
	m.refreshOnce(time.Now())
	assert.Equal(t, []string{"n01"}, f.calls)
	assert.Zero(t, latestRun(t, m).Failed)
}

func TestRefreshPacer(t *testing.T) {
	p := &refreshPacer{}
	rests := 0
	for range 200 {
		gap := p.next(0)
		require.GreaterOrEqual(t, gap, refreshGapMin)
		if gap > refreshGapMax {
			require.GreaterOrEqual(t, gap, refreshRestMin)
			rests++
		}
	}
	assert.GreaterOrEqual(t, rests, 200/refreshBatchMax, "每批之后要休息")
	assert.GreaterOrEqual(t, (&refreshPacer{}).next(3), 8*refreshGapMin, "失败后逐次放慢")
}

func TestQuietUntil(t *testing.T) {
	at := func(hour int) time.Time { return time.Date(2026, 12, 25, hour, 0, 0, 0, time.Local) }
	assert.True(t, quietUntil(at(23)).IsZero())
	assert.True(t, quietUntil(at(8)).IsZero())
	assert.True(t, quietUntil(at(0)).IsZero())
	assert.True(t, quietUntil(at(3)).IsZero(), "周四的刷新可以持续到凌晨 4 点")
	assert.Equal(t, at(8), quietUntil(at(4)))
	assert.Equal(t, at(8), quietUntil(at(7)))
}

func TestWeeklyRefreshPausesOvernightButManualDoesNot(t *testing.T) {
	m, f := newRefreshManager(t, 2, func(n *refreshNote) (*ExportNoteItem, error) { return freshItem(n, "11"), nil })
	morning := time.Now().Add(time.Hour)
	m.quietUntil = func(time.Time) time.Time { return morning }
	assert.False(t, m.refreshOnce(time.Now()))
	assert.Empty(t, f.calls)
	assert.Equal(t, refreshRunning, latestRun(t, m).Status, "早上自动继续")
	assert.Equal(t, morning.UnixMilli(), m.refreshResumeAt.Load())

	_, err := m.store.StartRefreshRun(refreshManual, time.Now(), time.Now())
	require.NoError(t, err)
	m.refreshResumeAt.Store(0)
	assert.True(t, m.refreshOnce(time.Now()))
	assert.Len(t, f.calls, 2)
}

func TestRefreshWaitsBetweenNotesAndStopsWhenPaused(t *testing.T) {
	m, f := newRefreshManager(t, 3, func(n *refreshNote) (*ExportNoteItem, error) { return freshItem(n, "11"), nil })
	m.refreshGap = func(int) time.Duration { return time.Hour }
	done := make(chan struct{})
	go func() {
		defer close(done)
		m.refreshOnce(time.Now())
	}()
	require.Eventually(t, func() bool { return m.refreshResumeAt.Load() > 0 }, 5*time.Second, 10*time.Millisecond)
	require.NoError(t, m.store.SetRefreshStatus(latestRun(t, m).ID, refreshPaused, ""))
	m.wakeRefresh()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("暂停后应立即结束等待")
	}
	assert.Len(t, f.calls, 1)
}

func TestRefreshYieldsToManualCollection(t *testing.T) {
	m, f := newRefreshManager(t, 3, nil)
	f.fetch = func(n *refreshNote) (*ExportNoteItem, error) {
		if len(f.calls) == 1 {
			m.queue <- "manual"
		}
		return freshItem(n, "11"), nil
	}
	assert.True(t, m.refreshOnce(time.Now()))
	assert.Len(t, f.calls, 1)
	assert.Equal(t, refreshRunning, latestRun(t, m).Status)

	<-m.queue
	m.refreshOnce(time.Now())
	assert.Len(t, f.calls, 3)
}

func TestRefreshDoesNotRestoreDeletedNote(t *testing.T) {
	m, f := newRefreshManager(t, 1, nil)
	f.fetch = func(n *refreshNote) (*ExportNoteItem, error) {
		require.NoError(t, m.store.DeleteCustomer(1))
		return freshItem(n, "11"), nil
	}
	m.refreshOnce(time.Now())
	assert.Equal(t, refreshCompleted, latestRun(t, m).Status)
	feeds, err := queryAll(m.store.db, scanString, `SELECT feed_id FROM notes`)
	require.NoError(t, err)
	assert.Empty(t, feeds)
}

func TestWeeklyReport(t *testing.T) {
	store := newTestStore(t)
	lastWeek, thisWeek := testDue.AddDate(0, 0, -7).Add(time.Minute), testDue.Add(time.Minute)
	midweek := testDue.AddDate(0, 0, -2)
	saveBatch(t, store, "b1", lastWeek.Add(-time.Hour), collectedNote("甲", "n1", "u1", "90", lastWeek.Add(-time.Hour)))
	saveBatch(t, store, "b2", midweek,
		collectedNote("甲", "n2", "u1", "10", midweek), collectedNote("乙", "n1", "u1", "105", midweek), collectedNote("乙", "n3", "u2", "7", midweek))
	snapshot := func(feed, liked string, at time.Time) {
		require.NoError(t, store.SaveRefreshResult(1, feed, collectedNote("", feed, "u1", liked, at), "done", ""))
	}
	_, err := store.StartRefreshRun("weekly", testDue, thisWeek)
	require.NoError(t, err)
	_, err = store.db.Exec(`INSERT INTO snapshots SELECT feed_id, ?, 100, 0, 0, 0, 100, '100', '', '', '' FROM notes WHERE feed_id = 'n1'`, lastWeek.UnixMilli())
	require.NoError(t, err)
	snapshot("n1", "130", thisWeek)
	snapshot("n2", "14", thisWeek)
	snapshot("n1", "999", testDue.AddDate(0, 0, 3)) // 周四之后再次采集不改变周报

	after := testDue.Add(time.Hour)
	saveBatch(t, store, "b3", after, collectedNote("丙", "n4", "u3", "5", after)) // 计入下一周

	r, err := store.WeeklyReport(testDue)
	require.NoError(t, err)
	require.Len(t, r.Customers, 2)
	jia, yi := r.Customers[0], r.Customers[1]
	assert.Equal(t, "甲", jia.Wechat, "按周增量排序")
	assert.Equal(t, 34, *jia.Growth)
	assert.Equal(t, 144, jia.Total)
	assert.Equal(t, 1, jia.NewNotes)
	assert.Equal(t, 137, yi.Total, "没更新的笔记沿用之前的数据")
	assert.Equal(t, 1, yi.NotUpdated)
	assert.Equal(t, 34, *r.Overall.Growth, "合计中同一笔记只计一次")
	assert.Equal(t, []int{3, 151, 2}, []int{r.Overall.Notes, r.Overall.Total, r.Overall.NewNotes})

	next, err := store.WeeklyReport(testDue.AddDate(0, 0, 7))
	require.NoError(t, err)
	assert.Equal(t, []int{4, 1}, []int{next.Overall.Notes, next.Overall.NewNotes}, "每篇笔记只在一周内算新增")
	weeks, err := store.ReportWeeks(testDue.Add(time.Hour))
	require.NoError(t, err)
	assert.Equal(t, []string{"2026-12-24", "2026-12-17"}, weeks)

	data, err := r.xlsx()
	require.NoError(t, err)
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	require.NoError(t, err)
	f, err := zr.Open("xl/worksheets/sheet1.xml")
	require.NoError(t, err)
	sheet, err := io.ReadAll(f)
	require.NoError(t, err)
	assert.Contains(t, string(sheet), "<v>34</v>")
}

func TestRefreshAndReportRoutes(t *testing.T) {
	server := newTestAppServer(t, "")
	router := setupRoutes(server)
	code := func(method, path string) int {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(method, path, nil))
		return w.Code
	}
	assert.Equal(t, http.StatusOK, code(http.MethodGet, "/api/v1/refresh"))
	assert.Equal(t, http.StatusConflict, code(http.MethodPost, "/api/v1/refresh/start"), "没有笔记")
	old := time.Now().Add(-time.Hour)
	saveBatch(t, server.store, "b1", old, collectedNote("甲", "n1", "u1", "1", old))
	server.exportManager.refreshResumeAt.Store(time.Now().Add(time.Hour).UnixMilli())
	assert.Equal(t, http.StatusOK, code(http.MethodPost, "/api/v1/refresh/start"))
	assert.Zero(t, server.exportManager.refreshResumeAt.Load(), "手动开始不受之前的等待影响")
	assert.Equal(t, http.StatusConflict, code(http.MethodPost, "/api/v1/refresh/start"))
	assert.Equal(t, http.StatusOK, code(http.MethodPost, "/api/v1/refresh/pause"))
	assert.Equal(t, http.StatusOK, code(http.MethodPost, "/api/v1/refresh/resume"))
	assert.Equal(t, http.StatusNotFound, code(http.MethodPost, "/api/v1/refresh/other"))

	assert.Equal(t, http.StatusOK, code(http.MethodGet, "/api/v1/reports/weekly"))
	assert.Equal(t, http.StatusOK, code(http.MethodGet, "/api/v1/reports/weekly/download?week=2026-12-17"))
	assert.Equal(t, http.StatusBadRequest, code(http.MethodGet, "/api/v1/reports/weekly?week=2026-12-18"), "不是周四")
}
