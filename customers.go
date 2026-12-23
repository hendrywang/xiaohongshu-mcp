package main

import (
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

// Customer 以微信号为主体的用户及其汇总数据。
type Customer struct {
	ID              int64  `json:"id"`
	Wechat          string `json:"wechat"`
	Remark          string `json:"remark"`
	BatchCount      int    `json:"batch_count"`
	AccountCount    int    `json:"account_count"`
	NoteCount       int    `json:"note_count"`
	UnavailableNote int    `json:"unavailable_count"`
	TotalInteract   int    `json:"total_interact"`
	// WeekGrowth 本周四刷新与上周四的互动差值；没有可对比的笔记时为 nil。
	WeekGrowth      *int  `json:"week_growth"`
	TrackingCount   int   `json:"tracking_count"`
	TrackPeriods    *int  `json:"track_periods"` // 该用户的跟踪期数，nil 为使用默认，0 为长期
	LastSubmittedAt int64 `json:"last_submitted_at"`
}

// CustomerAccount 用户名下的小红书账号。
type CustomerAccount struct {
	UserID     string `json:"user_id"`
	RedID      string `json:"red_id"`
	Nickname   string `json:"nickname"`
	IPLocation string `json:"ip_location"`
	NoteCount  int    `json:"note_count"`
}

// CustomerNote 用户提交过的笔记及最近一次采集到的数据。
type CustomerNote struct {
	FeedID            string `json:"feed_id"`
	Title             string `json:"title"`
	Desc              string `json:"desc"`
	Nickname          string `json:"nickname"`
	PublishTime       int64  `json:"publish_time"`
	URL               string `json:"url"`
	CoverBatchID      string `json:"cover_batch_id"`
	CoverAsset        string `json:"cover_asset"`
	Indexed           bool   `json:"indexed"`
	IndexChecked      bool   `json:"index_checked"`
	UnavailableReason string `json:"unavailable_reason"`
	CheckedAt         int64  `json:"checked_at"`
	LikedCount        string `json:"liked_count"`
	CollectedCount    string `json:"collected_count"`
	CommentCount      string `json:"comment_count"`
	SharedCount       string `json:"shared_count"`
	TotalInteract     int    `json:"total_interact"`
	WeekGrowth        *int   `json:"week_growth"`
	OtherCustomers    int    `json:"other_customers"` // 另有多少个微信号也提交过这条笔记
	TrackState
}

// CustomerBatch 用户参与的采集批次，数量只统计该用户的链接。
type CustomerBatch struct {
	ID        string `json:"id"`
	Status    string `json:"status"`
	CreatedAt int64  `json:"created_at"`
	LinkCount int    `json:"link_count"`
	Failed    int    `json:"failed"`
}

type CustomerDetail struct {
	Customer
	Aliases  []string          `json:"aliases"` // 改名或合并前的微信号
	Accounts []CustomerAccount `json:"accounts"`
	Notes    []CustomerNote    `json:"notes"`
	Batches  []CustomerBatch   `json:"batches"`
}

// noteStatsCTE 每条笔记的最近快照与周增量。参数依次为 cycleArgs 的返回值。
// 每个周期以其首次快照为准，这样周增量就是「本周四」与「上周四」两次统一刷新之差；
// 上个周期中途才收录的笔记，以收录时的数据为起点。
const noteStatsCTE = `
WITH customer_notes AS (
	SELECT DISTINCT customer_id, feed_id FROM batch_items WHERE customer_id IS NOT NULL
), latest AS (
	SELECT * FROM snapshots s
	WHERE collected_at = (SELECT MAX(collected_at) FROM snapshots WHERE feed_id = s.feed_id)
), previous_cycle AS (
	SELECT feed_id, MIN(collected_at), total FROM snapshots WHERE collected_at >= ? AND collected_at < ? GROUP BY feed_id
), current_cycle AS (
	SELECT feed_id, MIN(collected_at), total FROM snapshots WHERE collected_at >= ? AND collected_at < ? GROUP BY feed_id
), growth AS (
	SELECT c.feed_id, c.total - p.total AS delta
	FROM current_cycle c JOIN previous_cycle p ON p.feed_id = c.feed_id
)`

// cycleArgs 返回以 due 开始的统计周期及其上一周期的时间范围。
func cycleArgs(due time.Time) []any {
	start := due.UnixMilli()
	return []any{due.AddDate(0, 0, -7).UnixMilli(), start, start, due.AddDate(0, 0, 7).UnixMilli()}
}

var customerSelect = noteStatsCTE + `, submitted AS (
	SELECT i.customer_id, COUNT(DISTINCT i.batch_id) AS batches, MAX(b.created_at) AS last_at
	FROM batch_items i JOIN batches b ON b.id = i.batch_id
	GROUP BY i.customer_id
), totals AS (
	SELECT cn.customer_id, COUNT(*) AS notes, COUNT(DISTINCT NULLIF(n.user_id, '')) AS accounts,
		SUM(n.unavailable_reason <> '') AS unavailable, SUM(COALESCE(l.total, 0)) AS total, SUM(g.delta) AS delta,
		SUM(` + trackedSQL("?3") + `) AS tracking
	FROM customer_notes cn
	JOIN notes n ON n.feed_id = cn.feed_id
	JOIN note_tracking t ON t.feed_id = cn.feed_id
	LEFT JOIN latest l ON l.feed_id = cn.feed_id
	LEFT JOIN growth g ON g.feed_id = cn.feed_id
	GROUP BY cn.customer_id
)
SELECT c.id, c.wechat, c.remark, s.batches, COALESCE(t.accounts, 0), COALESCE(t.notes, 0),
	COALESCE(t.unavailable, 0), COALESCE(t.total, 0), t.delta, COALESCE(t.tracking, 0), c.track_periods, s.last_at
FROM customers c
JOIN submitted s ON s.customer_id = c.id
LEFT JOIN totals t ON t.customer_id = c.id`

func scanCustomer(rows *sql.Rows) (c Customer, err error) {
	err = rows.Scan(&c.ID, &c.Wechat, &c.Remark, &c.BatchCount, &c.AccountCount, &c.NoteCount,
		&c.UnavailableNote, &c.TotalInteract, &c.WeekGrowth, &c.TrackingCount, &c.TrackPeriods,
		&c.LastSubmittedAt)
	return c, err
}

func (s *StudioStore) ListCustomers(due time.Time) ([]Customer, error) {
	return queryAll(s.db, scanCustomer, customerSelect+` ORDER BY s.last_at DESC, c.id DESC`, cycleArgs(due)...)
}

// GetCustomer 返回用户详情，不存在时返回 sql.ErrNoRows。
func (s *StudioStore) GetCustomer(id int64, due time.Time) (*CustomerDetail, error) {
	args := append(cycleArgs(due), id)
	found, err := queryAll(s.db, scanCustomer, customerSelect+` WHERE c.id = ?`, args...)
	if err != nil {
		return nil, err
	}
	if len(found) == 0 {
		return nil, sql.ErrNoRows
	}
	d := &CustomerDetail{Customer: found[0]}

	d.Aliases, err = queryAll(s.db, scanString,
		`SELECT wechat FROM customer_aliases WHERE customer_id = ? ORDER BY wechat`, id)
	if err != nil {
		return nil, err
	}

	d.Accounts, err = queryAll(s.db, func(rows *sql.Rows) (a CustomerAccount, err error) {
		err = rows.Scan(&a.UserID, &a.RedID, &a.Nickname, &a.IPLocation, &a.NoteCount)
		return a, err
	}, `
		SELECT a.user_id, a.red_id, a.nickname, a.ip_location, COUNT(DISTINCT n.feed_id) AS notes
		FROM batch_items i
		JOIN notes n ON n.feed_id = i.feed_id
		JOIN accounts a ON a.user_id = n.user_id
		WHERE i.customer_id = ?
		GROUP BY a.user_id ORDER BY notes DESC, a.nickname`, id)
	if err != nil {
		return nil, err
	}

	d.Notes, err = queryAll(s.db, func(rows *sql.Rows) (n CustomerNote, err error) {
		var tracked, stopped, invalid bool
		var periods int
		var start int64
		err = rows.Scan(&n.FeedID, &n.Title, &n.Desc, &n.Nickname, &n.PublishTime, &n.URL, &n.CoverBatchID,
			&n.CoverAsset, &n.Indexed, &n.IndexChecked, &n.UnavailableReason, &n.CheckedAt, &n.LikedCount,
			&n.CollectedCount, &n.CommentCount, &n.SharedCount, &n.TotalInteract, &n.WeekGrowth, &n.OtherCustomers,
			&tracked, &stopped, &invalid, &periods, &start)
		n.TrackState = newTrackState(tracked, stopped, invalid, periods, start, due)
		return n, err
	}, noteStatsCTE+`
		SELECT n.feed_id, n.title, n.description, COALESCE(a.nickname, ''), n.publish_time, n.explore_url,
			n.cover_batch_id, n.cover_asset, n.indexed, n.index_checked, n.unavailable_reason, n.checked_at,
			COALESCE(l.liked_text, ''), COALESCE(l.collected_text, ''), COALESCE(l.commented_text, ''),
			COALESCE(l.shared_text, ''), COALESCE(l.total, 0), g.delta,
			(SELECT COUNT(*) - 1 FROM customer_notes o WHERE o.feed_id = n.feed_id),
			`+trackedSQL("?3")+`, t.track_stopped, t.invalid, t.periods, t.track_start
		FROM customer_notes cn
		JOIN notes n ON n.feed_id = cn.feed_id
		JOIN note_tracking t ON t.feed_id = n.feed_id
		LEFT JOIN accounts a ON a.user_id = n.user_id
		LEFT JOIN latest l ON l.feed_id = n.feed_id
		LEFT JOIN growth g ON g.feed_id = n.feed_id
		WHERE cn.customer_id = ?
		ORDER BY n.publish_time DESC, n.feed_id`, args...)
	if err != nil {
		return nil, err
	}

	d.Batches, err = queryAll(s.db, func(rows *sql.Rows) (b CustomerBatch, err error) {
		err = rows.Scan(&b.ID, &b.Status, &b.CreatedAt, &b.LinkCount, &b.Failed)
		return b, err
	}, `
		SELECT b.id, b.status, b.created_at, COUNT(*), SUM(i.data ->> '$.status' = 'error')
		FROM batch_items i JOIN batches b ON b.id = i.batch_id
		WHERE i.customer_id = ?
		GROUP BY b.id ORDER BY b.created_at DESC`, id)
	return d, err
}

var (
	errCustomerBusy = errors.New("该用户有正在采集的批次，请等采集结束后再操作")
	errWechatTaken  = errors.New("这个微信号已被另一个用户使用，如果是同一个人请用「合并」")
	errMergeSelf    = errors.New("不能合并到自己")
)

// lockCustomer 确认用户存在且没有未完成的批次。采集中的批次会反复保存，此时修改归属会被覆盖。
func lockCustomer(tx *sql.Tx, id int64) (wechat, remark string, err error) {
	if err = tx.QueryRow(`SELECT wechat, remark FROM customers WHERE id = ?`, id).Scan(&wechat, &remark); err != nil {
		return "", "", err
	}
	var busy bool
	err = tx.QueryRow(`
		SELECT EXISTS (SELECT 1 FROM batch_items i JOIN batches b ON b.id = i.batch_id
			WHERE i.customer_id = ? AND b.status IN ('queued', 'running'))`, id).Scan(&busy)
	if err == nil && busy {
		err = errCustomerBusy
	}
	return wechat, remark, err
}

func execAll(tx *sql.Tx, statements []string, args ...any) error {
	for _, statement := range statements {
		if _, err := tx.Exec(statement, args...); err != nil {
			return err
		}
	}
	return nil
}

func (s *StudioStore) UpdateCustomerRemark(id int64, remark string) error {
	return s.updateOne(`UPDATE customers SET remark = ? WHERE id = ?`, remark, id)
}

// RenameCustomer 修改微信号，旧微信号保留为别名。
func (s *StudioStore) RenameCustomer(id int64, wechat string) error {
	return s.inTx(func(tx *sql.Tx) error {
		old, _, err := lockCustomer(tx, id)
		if err != nil || old == wechat {
			return err
		}
		var taken bool
		if err := tx.QueryRow(`
			SELECT EXISTS (SELECT 1 FROM customers WHERE wechat = ?1)
				OR EXISTS (SELECT 1 FROM customer_aliases WHERE wechat = ?1 AND customer_id <> ?2)`,
			wechat, id).Scan(&taken); err != nil {
			return err
		}
		if taken {
			return errWechatTaken
		}
		return execAll(tx, []string{
			`DELETE FROM customer_aliases WHERE wechat = ?2 AND customer_id = ?1`,
			`INSERT INTO customer_aliases (wechat, customer_id) SELECT wechat, id FROM customers WHERE id = ?1`,
			`UPDATE customers SET wechat = ?2 WHERE id = ?1`,
		}, id, wechat)
	})
}

// MergeCustomer 把 id 的批次、笔记和微信号并入 target，然后删除 id。
func (s *StudioStore) MergeCustomer(id, target int64) error {
	if id == target {
		return errMergeSelf
	}
	return s.inTx(func(tx *sql.Tx) error {
		_, remark, err := lockCustomer(tx, id)
		if err != nil {
			return err
		}
		_, targetRemark, err := lockCustomer(tx, target)
		if err != nil {
			return err
		}
		if remark != "" && targetRemark != "" && remark != targetRemark {
			remark = targetRemark + "；" + remark
		} else if remark == "" {
			remark = targetRemark
		}
		if _, err := tx.Exec(`UPDATE customers SET remark = ? WHERE id = ?`, remark, target); err != nil {
			return err
		}
		return execAll(tx, []string{
			`UPDATE batch_items SET customer_id = ?2 WHERE customer_id = ?1`,
			`UPDATE customer_aliases SET customer_id = ?2 WHERE customer_id = ?1`,
			`INSERT INTO customer_aliases (wechat, customer_id) SELECT wechat, ?2 FROM customers WHERE id = ?1`,
			`DELETE FROM customers WHERE id = ?1`,
		}, id, target)
	})
}

// DeleteCustomer 删除用户，以及只有该用户提交过的笔记和历史数据。采集任务记录与 Excel 不受影响。
func (s *StudioStore) DeleteCustomer(id int64) error {
	return s.inTx(func(tx *sql.Tx) error {
		if _, _, err := lockCustomer(tx, id); err != nil {
			return err
		}
		const orphans = `(
			SELECT feed_id FROM batch_items WHERE customer_id = ?1
			EXCEPT SELECT feed_id FROM batch_items WHERE customer_id <> ?1)`
		return execAll(tx, []string{
			`DELETE FROM snapshots WHERE feed_id IN ` + orphans,
			`DELETE FROM notes WHERE feed_id IN ` + orphans,
			`UPDATE batch_items SET customer_id = NULL WHERE customer_id = ?1`,
			`DELETE FROM accounts WHERE user_id NOT IN (SELECT user_id FROM notes)`,
			`DELETE FROM customers WHERE id = ?1`,
		}, id)
	})
}

// ================ HTTP Handlers ================

func (s *AppServer) listCustomersHandler(c *gin.Context) {
	customers, err := s.store.ListCustomers(weeklyDue(time.Now()))
	if err != nil {
		respondError(c, http.StatusInternalServerError, "LIST_CUSTOMERS_FAILED", "获取用户列表失败", err.Error())
		return
	}
	respondSuccess(c, map[string]any{"customers": customers}, "获取用户列表成功")
}

func (s *AppServer) getCustomerHandler(c *gin.Context) {
	id, ok := customerIDParam(c)
	if !ok {
		return
	}
	detail, err := s.store.GetCustomer(id, weeklyDue(time.Now()))
	if err != nil {
		respondCustomerError(c, err)
		return
	}
	respondSuccess(c, detail, "获取用户详情成功")
}

func (s *AppServer) updateCustomerHandler(c *gin.Context) {
	id, ok := customerIDParam(c)
	if !ok {
		return
	}
	var req struct {
		Wechat *string `json:"wechat"`
		Remark *string `json:"remark"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		respondError(c, http.StatusBadRequest, "INVALID_REQUEST", "请求参数错误", err.Error())
		return
	}
	if req.Wechat == nil && req.Remark == nil {
		respondError(c, http.StatusBadRequest, "INVALID_REQUEST", "没有要修改的内容", nil)
		return
	}
	if req.Wechat != nil {
		wechat := strings.TrimSpace(*req.Wechat)
		if wechat == "" || strings.ContainsAny(wechat, "\r\n") {
			respondError(c, http.StatusBadRequest, "INVALID_REQUEST", "微信号不能为空或包含换行", nil)
			return
		}
		if err := s.store.RenameCustomer(id, wechat); err != nil {
			respondCustomerError(c, err)
			return
		}
	}
	if req.Remark != nil {
		if err := s.store.UpdateCustomerRemark(id, strings.TrimSpace(*req.Remark)); err != nil {
			respondCustomerError(c, err)
			return
		}
	}
	s.getCustomerHandler(c)
}

func (s *AppServer) mergeCustomerHandler(c *gin.Context) {
	id, ok := customerIDParam(c)
	if !ok {
		return
	}
	var req struct {
		TargetID int64 `json:"target_id" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		respondError(c, http.StatusBadRequest, "INVALID_REQUEST", "请求参数错误", err.Error())
		return
	}
	if err := s.store.MergeCustomer(id, req.TargetID); err != nil {
		respondCustomerError(c, err)
		return
	}
	respondSuccess(c, map[string]any{"id": req.TargetID}, "用户已合并")
}

func (s *AppServer) deleteCustomerHandler(c *gin.Context) {
	id, ok := customerIDParam(c)
	if !ok {
		return
	}
	if err := s.store.DeleteCustomer(id); err != nil {
		respondCustomerError(c, err)
		return
	}
	respondSuccess(c, map[string]any{"id": id}, "用户已删除")
}

func customerIDParam(c *gin.Context) (int64, bool) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		respondError(c, http.StatusBadRequest, "INVALID_REQUEST", "用户 ID 无效", nil)
		return 0, false
	}
	return id, true
}

func respondCustomerError(c *gin.Context, err error) {
	if errors.Is(err, sql.ErrNoRows) {
		respondError(c, http.StatusNotFound, "CUSTOMER_NOT_FOUND", "用户不存在", nil)
		return
	}
	if errors.Is(err, errCustomerBusy) || errors.Is(err, errWechatTaken) || errors.Is(err, errMergeSelf) {
		respondError(c, http.StatusConflict, "CUSTOMER_CONFLICT", err.Error(), nil)
		return
	}
	respondError(c, http.StatusInternalServerError, "CUSTOMER_FAILED", "读写用户数据失败", err.Error())
}
