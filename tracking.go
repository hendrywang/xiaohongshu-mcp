package main

import (
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
)

// 跟踪周期按「期」计算，一期对应一个周四。笔记从提交后的第一个周四起，连续刷新 periods 期后自动停止。
// 期数取值优先级：单条笔记 > 用户 > 全局默认。
const (
	weekMs = 7 * 24 * 60 * 60 * 1000

	trackForever    = 0 // 长期跟踪
	maxTrackPeriods = 52
)

// 笔记的跟踪状态。
const (
	trackActive  = "tracking"
	trackEnded   = "ended"   // 到期
	trackStopped = "stopped" // 手动停止
	trackInvalid = "invalid" // 连续打不开
)

const trackingMigration = `
CREATE TABLE settings (
	key   TEXT PRIMARY KEY,
	value INTEGER NOT NULL
);
INSERT INTO settings (key, value) VALUES ('track_periods', 5);
-- track_periods：NULL 表示沿用上一级设置，0 表示长期
ALTER TABLE customers ADD COLUMN track_periods INTEGER;
ALTER TABLE notes ADD COLUMN track_periods INTEGER;
ALTER TABLE notes ADD COLUMN track_start INTEGER NOT NULL DEFAULT 0;
ALTER TABLE notes ADD COLUMN track_batch_id TEXT NOT NULL DEFAULT '';
ALTER TABLE notes ADD COLUMN track_stopped INTEGER NOT NULL DEFAULT 0;
ALTER TABLE notes ADD COLUMN invalid_periods INTEGER NOT NULL DEFAULT 0;
ALTER TABLE notes ADD COLUMN invalid_due INTEGER NOT NULL DEFAULT 0;
UPDATE notes SET track_start = COALESCE((
	SELECT MIN(b.created_at) FROM batch_items i JOIN batches b ON b.id = i.batch_id WHERE i.feed_id = notes.feed_id
), checked_at);
-- 多个用户提交同一笔记时取最长的期数
CREATE VIEW note_tracking AS
SELECT feed_id, checked_at, track_start, periods, track_stopped, invalid_periods >= 2 AS invalid, -- 连续两期打不开

	track_start + (CASE periods WHEN 0 THEN 100000 ELSE periods END) * 604800000 AS track_end
FROM (
	SELECT n.*, COALESCE(n.track_periods, (
		SELECT CASE WHEN MIN(p) = 0 THEN 0 ELSE MAX(p) END FROM (
			SELECT COALESCE(c.track_periods, (SELECT value FROM settings WHERE key = 'track_periods')) AS p
			FROM batch_items i JOIN customers c ON c.id = i.customer_id WHERE i.feed_id = n.feed_id)
	), (SELECT value FROM settings WHERE key = 'track_periods')) AS periods
	FROM (SELECT feed_id, checked_at, track_start, track_periods, track_stopped, invalid_periods FROM notes) n
);
`

// trackedSQL 判断 note_tracking（别名 t）中的笔记是否仍在跟踪。due 是最近一个周四刷新时间的占位符。
// 已到最后一期但本期还没刷新的，仍算跟踪中。
func trackedSQL(due string) string {
	return fmt.Sprintf(`(NOT t.track_stopped AND NOT t.invalid AND
		(%[1]s + %[2]d < t.track_end OR (t.checked_at < %[1]s AND %[1]s < t.track_end)))`, due, weekMs)
}

// TrackState 单条笔记的跟踪进度。
type TrackState struct {
	Status  string `json:"track_status"`
	Periods int    `json:"track_periods"` // 0 表示长期
	Passed  int    `json:"track_passed"`  // 已经过的期数
}

func newTrackState(tracked, stopped, invalid bool, periods int, start int64, due time.Time) TrackState {
	s := TrackState{Status: trackEnded, Periods: periods}
	switch {
	case tracked:
		s.Status = trackActive
	case stopped:
		s.Status = trackStopped
	case invalid:
		s.Status = trackInvalid
	}
	if since := due.UnixMilli() - start; since >= 0 {
		s.Passed = int(since/weekMs) + 1
	}
	if periods != trackForever {
		s.Passed = min(s.Passed, periods)
	}
	return s
}

// startTracking 在笔记被提交时调用。已停止跟踪的重新开始；首次由某个用户提交的，从现在起重新计期；
// 同一用户在跟踪期内重复提交不延期。每个批次只处理一次。
func startTracking(tx *sql.Tx, batchID string, item *ExportNoteItem) error {
	due := weeklyDue(time.UnixMilli(item.CheckedAt)).UnixMilli()
	var applied, tracked, newCustomer bool
	err := tx.QueryRow(`
		SELECT n.track_batch_id = ?1, `+trackedSQL("?3")+`, EXISTS (
			SELECT 1 FROM batch_items i WHERE i.batch_id = ?1 AND i.feed_id = ?2 AND i.customer_id IS NOT NULL
				AND NOT EXISTS (SELECT 1 FROM batch_items e WHERE e.feed_id = ?2 AND e.batch_id <> ?1 AND e.customer_id = i.customer_id))
		FROM notes n JOIN note_tracking t ON t.feed_id = n.feed_id WHERE n.feed_id = ?2`,
		batchID, item.FeedID, due).Scan(&applied, &tracked, &newCustomer)
	if err != nil || applied {
		return err
	}
	if _, err := tx.Exec(`UPDATE notes SET track_batch_id = ? WHERE feed_id = ?`, batchID, item.FeedID); err != nil {
		return err
	}
	if !tracked {
		_, err = tx.Exec(`UPDATE notes SET track_start = ?, track_periods = NULL, track_stopped = 0,
			invalid_periods = 0, invalid_due = 0 WHERE feed_id = ?`, item.CheckedAt, item.FeedID)
	} else if newCustomer {
		_, err = tx.Exec(`UPDATE notes SET track_start = ? WHERE feed_id = ?`, item.CheckedAt, item.FeedID)
	}
	return err
}

// recordAccess 按期统计笔记连续打不开的次数，同一期内多次刷新只算一次。
func recordAccess(tx *sql.Tx, feedID string, unavailable bool, checkedAt int64) error {
	if !unavailable {
		_, err := tx.Exec(`UPDATE notes SET invalid_periods = 0, invalid_due = 0 WHERE feed_id = ?`, feedID)
		return err
	}
	_, err := tx.Exec(`UPDATE notes SET invalid_periods = invalid_periods + 1, invalid_due = ?1
		WHERE feed_id = ?2 AND invalid_due < ?1`, weeklyDue(time.UnixMilli(checkedAt)).UnixMilli(), feedID)
	return err
}

// TrackNote 从现在起再跟踪 periods 期。
func (s *StudioStore) TrackNote(feedID string, periods int, now time.Time) error {
	return s.updateOne(`UPDATE notes SET track_start = ?, track_periods = ?, track_stopped = 0,
		invalid_periods = 0, invalid_due = 0 WHERE feed_id = ?`, now.UnixMilli(), periods, feedID)
}

func (s *StudioStore) StopTrackingNote(feedID string) error {
	return s.updateOne(`UPDATE notes SET track_stopped = 1 WHERE feed_id = ?`, feedID)
}

// SetCustomerTrackPeriods 设置用户的跟踪期数，nil 表示使用全局默认。
func (s *StudioStore) SetCustomerTrackPeriods(id int64, periods *int) error {
	return s.updateOne(`UPDATE customers SET track_periods = ? WHERE id = ?`, periods, id)
}

func (s *StudioStore) DefaultTrackPeriods() (periods int, err error) {
	err = s.db.QueryRow(`SELECT value FROM settings WHERE key = 'track_periods'`).Scan(&periods)
	return periods, err
}

func (s *StudioStore) SetDefaultTrackPeriods(periods int) error {
	return s.updateOne(`UPDATE settings SET value = ? WHERE key = 'track_periods'`, periods)
}

// updateOne 执行更新，没有匹配的行时返回 sql.ErrNoRows。
func (s *StudioStore) updateOne(query string, args ...any) error {
	res, err := s.db.Exec(query, args...)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return errors.Join(err, sql.ErrNoRows)
	}
	return nil
}

// CountTrackedAt 返回 due 这一期需要刷新的笔记数。
func (s *StudioStore) CountTrackedAt(due time.Time) (count int, err error) {
	err = s.db.QueryRow(`SELECT COUNT(*) FROM note_tracking
		WHERE NOT track_stopped AND NOT invalid AND ? < track_end`, due.UnixMilli()).Scan(&count)
	return count, err
}

// ================ HTTP Handlers ================

func (s *AppServer) updateSettingsHandler(c *gin.Context) {
	var req struct {
		TrackPeriods int `json:"track_periods"`
	}
	// 默认值不允许设为长期，否则刷新量会一直累积。
	if err := c.ShouldBindJSON(&req); err != nil || req.TrackPeriods < 1 || req.TrackPeriods > maxTrackPeriods {
		respondError(c, http.StatusBadRequest, "INVALID_REQUEST", fmt.Sprintf("默认期数应为 1 到 %d", maxTrackPeriods), nil)
		return
	}
	if err := s.store.SetDefaultTrackPeriods(req.TrackPeriods); err != nil {
		respondError(c, http.StatusInternalServerError, "SAVE_SETTINGS_FAILED", "保存设置失败", err.Error())
		return
	}
	s.getRefreshHandler(c)
}

// updateCustomerTrackingHandler 设置用户的跟踪期数，periods 为 null 时恢复默认。
func (s *AppServer) updateCustomerTrackingHandler(c *gin.Context) {
	id, ok := customerIDParam(c)
	if !ok {
		return
	}
	var req struct {
		Periods *int `json:"periods"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || (req.Periods != nil && !validPeriods(*req.Periods)) {
		respondInvalidPeriods(c)
		return
	}
	if err := s.store.SetCustomerTrackPeriods(id, req.Periods); err != nil {
		respondCustomerError(c, err)
		return
	}
	s.getCustomerHandler(c)
}

// updateNoteTrackingHandler 调整单条笔记：stop 为 true 时停止，否则从现在起再跟踪 periods 期。
func (s *AppServer) updateNoteTrackingHandler(c *gin.Context) {
	var req struct {
		Stop    bool `json:"stop"`
		Periods *int `json:"periods"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || (!req.Stop && (req.Periods == nil || !validPeriods(*req.Periods))) {
		respondInvalidPeriods(c)
		return
	}
	feedID := c.Param("feed_id")
	var err error
	if req.Stop {
		err = s.store.StopTrackingNote(feedID)
	} else {
		err = s.store.TrackNote(feedID, *req.Periods, time.Now())
	}
	switch {
	case errors.Is(err, sql.ErrNoRows):
		respondError(c, http.StatusNotFound, "NOTE_NOT_FOUND", "笔记不存在", nil)
	case err != nil:
		respondError(c, http.StatusInternalServerError, "UPDATE_TRACKING_FAILED", "保存跟踪设置失败", err.Error())
	default:
		respondSuccess(c, map[string]any{"feed_id": feedID}, "跟踪设置已保存")
	}
}

func validPeriods(periods int) bool { return periods >= trackForever && periods <= maxTrackPeriods }

func respondInvalidPeriods(c *gin.Context) {
	respondError(c, http.StatusBadRequest, "INVALID_REQUEST",
		fmt.Sprintf("期数应为 1 到 %d，长期跟踪为 0", maxTrackPeriods), nil)
}
