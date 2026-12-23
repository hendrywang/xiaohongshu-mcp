package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// submitted 测试中笔记的提交时间：testDue 前两天。
var submitted = testDue.AddDate(0, 0, -2)

func trackedOn(t *testing.T, store *StudioStore, week int) int {
	t.Helper()
	count, err := store.CountTrackedAt(testDue.AddDate(0, 0, 7*week))
	require.NoError(t, err)
	return count
}

func noteState(t *testing.T, store *StudioStore, due time.Time) TrackState {
	t.Helper()
	detail, err := store.GetCustomer(1, due)
	require.NoError(t, err)
	require.NotEmpty(t, detail.Notes)
	return detail.Notes[0].TrackState
}

// newRefreshRun 建立 SaveRefreshResult 所需的轮次，编号为 1。
func newRefreshRun(t *testing.T, store *StudioStore) {
	t.Helper()
	started, err := store.StartRefreshRun(refreshWeekly, testDue, testDue)
	require.NoError(t, err)
	require.True(t, started)
}

func TestTrackingLastsDefaultFivePeriods(t *testing.T) {
	store := newTestStore(t)
	saveBatch(t, store, "b1", submitted, collectedNote("甲", "n1", "u1", "1", submitted))
	newRefreshRun(t, store)

	for week := range 5 {
		assert.Equal(t, 1, trackedOn(t, store, week), "第 %d 期", week+1)
	}
	assert.Zero(t, trackedOn(t, store, 5), "第 6 个周四不再刷新")

	last := testDue.AddDate(0, 0, 28)
	assert.Equal(t, TrackState{Status: trackActive, Periods: 5, Passed: 5}, noteState(t, store, last), "最后一期还没刷新")
	require.NoError(t, store.SaveRefreshResult(1, "n1", collectedNote("", "n1", "u1", "9", last.Add(time.Hour)), refreshItemDone, ""))
	assert.Equal(t, trackEnded, noteState(t, store, last).Status, "刷新完最后一期即结束")
}

func TestTrackingPeriodsPriority(t *testing.T) {
	store := newTestStore(t)
	saveBatch(t, store, "b1", submitted, collectedNote("甲", "n1", "u1", "1", submitted))
	forever, two := trackForever, 2

	require.NoError(t, store.SetDefaultTrackPeriods(3))
	assert.Equal(t, []int{1, 0}, []int{trackedOn(t, store, 2), trackedOn(t, store, 3)}, "默认值对已有笔记立即生效")
	require.NoError(t, store.SetCustomerTrackPeriods(1, &forever))
	assert.Equal(t, 1, trackedOn(t, store, 200))
	require.NoError(t, store.TrackNote("n1", two, submitted))
	assert.Equal(t, []int{1, 0}, []int{trackedOn(t, store, 1), trackedOn(t, store, 2)}, "单条设置优先于用户")
	require.NoError(t, store.StopTrackingNote("n1"))
	assert.Zero(t, trackedOn(t, store, 0))
	assert.Equal(t, trackStopped, noteState(t, store, testDue).Status)
}

func TestSharedNoteUsesLongestCustomerPeriods(t *testing.T) {
	store := newTestStore(t)
	saveBatch(t, store, "b1", submitted, collectedNote("甲", "n1", "u1", "1", submitted), collectedNote("乙", "n1", "u1", "1", submitted))
	one, eight, forever := 1, 8, trackForever
	require.NoError(t, store.SetCustomerTrackPeriods(1, &one))
	require.NoError(t, store.SetCustomerTrackPeriods(2, &eight))
	assert.Equal(t, []int{1, 0}, []int{trackedOn(t, store, 7), trackedOn(t, store, 8)})
	require.NoError(t, store.SetCustomerTrackPeriods(1, &forever))
	assert.Equal(t, 1, trackedOn(t, store, 100))
}

func TestResubmittingNote(t *testing.T) {
	store := newTestStore(t)
	saveBatch(t, store, "b1", submitted, collectedNote("甲", "n1", "u1", "1", submitted))

	again := submitted.AddDate(0, 0, 14)
	saveBatch(t, store, "b2", again, collectedNote("甲", "n1", "u1", "2", again))
	assert.Zero(t, trackedOn(t, store, 5), "同一用户在跟踪期内重复提交不延期")

	saveBatch(t, store, "b3", again, collectedNote("乙", "n1", "u1", "2", again))
	assert.Equal(t, []int{1, 0}, []int{trackedOn(t, store, 6), trackedOn(t, store, 7)}, "另一个用户首次提交，重新计期")

	require.NoError(t, store.StopTrackingNote("n1"))
	later := submitted.AddDate(0, 0, 70)
	saveBatch(t, store, "b4", later, collectedNote("甲", "n1", "u1", "3", later))
	assert.Equal(t, []int{1, 0}, []int{trackedOn(t, store, 14), trackedOn(t, store, 15)}, "已停止的再次提交，重新开始一轮")
}

func TestNoteInvalidAfterTwoPeriods(t *testing.T) {
	store := newTestStore(t)
	saveBatch(t, store, "b1", submitted, collectedNote("甲", "n1", "u1", "1", submitted))
	newRefreshRun(t, store)
	fail := func(at time.Time) {
		require.NoError(t, store.SaveRefreshResult(1, "n1", &ExportNoteItem{
			FeedID: "n1", Unavailable: true, Error: "笔记不可访问", CheckedAt: at.UnixMilli(),
		}, refreshItemUnavailable, ""))
	}
	fail(testDue.Add(time.Hour))
	fail(testDue.Add(2 * time.Hour))
	assert.Equal(t, 1, trackedOn(t, store, 1), "同一期内多次打不开只算一次")
	fail(testDue.AddDate(0, 0, 7).Add(time.Hour))
	assert.Zero(t, trackedOn(t, store, 2))
	assert.Equal(t, trackInvalid, noteState(t, store, testDue.AddDate(0, 0, 7)).Status)

	require.NoError(t, store.TrackNote("n1", 5, testDue.AddDate(0, 0, 8)))
	assert.Equal(t, 1, trackedOn(t, store, 2), "可以手动恢复")
}

func TestRefreshSkipsEndedNotes(t *testing.T) {
	m, f := newRefreshManager(t, 3, func(n *refreshNote) (*ExportNoteItem, error) { return freshItem(n, "11"), nil })
	require.NoError(t, m.store.StopTrackingNote("n01"))
	m.refreshOnce(time.Now())
	assert.ElementsMatch(t, []string{"n00", "n02"}, f.calls)
	assert.Equal(t, 2, latestRun(t, m).Total)

	require.NoError(t, m.store.StopTrackingNote("n00"))
	require.NoError(t, m.store.StopTrackingNote("n02"))
	started, err := m.store.StartRefreshRun(refreshManual, time.Now().Add(time.Second), time.Now())
	require.NoError(t, err)
	assert.False(t, started, "全部结束后没有可刷新的")
}

func TestReportSeparatesEndedNotes(t *testing.T) {
	store := newTestStore(t)
	saveBatch(t, store, "b1", submitted, collectedNote("甲", "n1", "u1", "10", submitted), collectedNote("甲", "n2", "u1", "5", submitted))
	newRefreshRun(t, store)
	last := testDue.AddDate(0, 0, 28)
	require.NoError(t, store.SaveRefreshResult(1, "n1", collectedNote("", "n1", "u1", "90", last.Add(time.Hour)), refreshItemDone, ""))

	r, err := store.WeeklyReport(last)
	require.NoError(t, err)
	assert.Equal(t, 2, r.Overall.Tracked)
	assert.Equal(t, 1, r.Overall.NotUpdated)
	byID := map[string]ReportNote{}
	for _, n := range r.Notes {
		byID[n.FeedID] = n
	}
	assert.True(t, byID["n1"].Final)
	assert.Equal(t, 80, *byID["n1"].TotalGrowth)

	next, err := store.WeeklyReport(last.AddDate(0, 0, 7))
	require.NoError(t, err)
	assert.Zero(t, next.Overall.NotUpdated, "已结束的不算未更新")
	assert.Equal(t, 95, next.Overall.Total, "累计数据保留")
	assert.Equal(t, "已结束", next.Notes[0].status())
}

func TestTrackingMigrationKeepsExistingNotes(t *testing.T) {
	dir := t.TempDir()
	all := studioMigrations
	studioMigrations = all[:2]
	store, err := OpenStudioStore(dir)
	studioMigrations = all
	require.NoError(t, err)
	at := submitted.UnixMilli()
	for _, q := range []string{
		`INSERT INTO customers (id, wechat, created_at) VALUES (1, '甲', ?1)`,
		`INSERT INTO batches VALUES ('b1', 'completed', ?1, '{}')`,
		`INSERT INTO batch_items VALUES ('b1', 1, 1, 'n1', '{}')`,
		`INSERT INTO notes (feed_id, original_url, explore_url, xsec_token, checked_at) VALUES ('n1', '', '', '', ?1 + 60000)`,
	} {
		if strings.Contains(q, "?1") {
			_, err = store.db.Exec(q, at)
		} else {
			_, err = store.db.Exec(q)
		}
		require.NoError(t, err)
	}
	require.NoError(t, store.Close())

	store, err = OpenStudioStore(dir)
	require.NoError(t, err)
	defer store.Close()
	assert.FileExists(t, filepath.Join(dir, "studio.db"))
	assert.Equal(t, []int{1, 0}, []int{trackedOn(t, store, 4), trackedOn(t, store, 5)})
}

func TestRefreshFinishAt(t *testing.T) {
	assert.True(t, refreshFinishAt(testDue, 100).Before(testDue.Add(2*time.Hour)))
	finish := refreshFinishAt(testDue, 1000)
	assert.Equal(t, 25, finish.Day(), "刷不完的从早上 8 点继续")
	assert.GreaterOrEqual(t, finish.Hour(), 8)
	assert.Equal(t, testDue.Add(estimateRefresh(1000)+4*time.Hour), finish)
}

func TestTrackingRoutes(t *testing.T) {
	server := newTestAppServer(t, "")
	router := setupRoutes(server)
	saveBatch(t, server.store, "b1", time.Now(), collectedNote("甲", "n1", "u1", "1", time.Now()))
	post := func(path, body string) (int, string) {
		req := httptest.NewRequest(http.MethodPost, "/api/v1"+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w.Code, w.Body.String()
	}
	for _, tc := range []struct {
		path, body string
		code       int
	}{
		{"/tracking/settings", `{"track_periods":0}`, http.StatusBadRequest},
		{"/tracking/settings", `{"track_periods":53}`, http.StatusBadRequest},
		{"/customers/1/tracking", `{"periods":-1}`, http.StatusBadRequest},
		{"/customers/1/tracking", `{"periods":null}`, http.StatusOK},
		{"/customers/9/tracking", `{"periods":1}`, http.StatusNotFound},
		{"/notes/n1/tracking", `{}`, http.StatusBadRequest},
		{"/notes/n1/tracking", `{"stop":true}`, http.StatusOK},
		{"/notes/nope/tracking", `{"periods":5}`, http.StatusNotFound},
		{"/notes/n1/tracking", `{"periods":0}`, http.StatusOK},
	} {
		code, body := post(tc.path, tc.body)
		assert.Equal(t, tc.code, code, fmt.Sprintf("%s %s: %s", tc.path, tc.body, body))
	}
	code, body := post("/tracking/settings", `{"track_periods":4}`)
	assert.Equal(t, http.StatusOK, code)
	assert.Contains(t, body, `"track_periods":4`)
	assert.Contains(t, body, `"next_count":1`)
}

func TestUnavailableOnFirstSubmission(t *testing.T) {
	store := newTestStore(t)
	saveBatch(t, store, "b1", submitted,
		&ExportNoteItem{Wechat: "甲", FeedID: "n1", Status: "error", Error: "笔记不可访问", Unavailable: true, CheckedAt: submitted.UnixMilli()},
		&ExportNoteItem{Wechat: "甲", Status: "error", Error: "链接无效"})
	assert.Equal(t, []int{1, 0}, []int{trackedOn(t, store, 4), trackedOn(t, store, 5)}, "打不开的笔记也会在之后几期重试")
}
