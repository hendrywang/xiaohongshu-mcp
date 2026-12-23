package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	_ "modernc.org/sqlite"
)

const studioDataDirname = "studio_data"

// studioDataDir 返回持久数据目录。指定了 COOKIES_PATH 时与 cookies 同级，
// 这样 Docker 部署会落在已挂载的数据卷内。
func studioDataDir() string {
	if path := os.Getenv("COOKIES_PATH"); path != "" {
		return filepath.Join(filepath.Dir(path), studioDataDirname)
	}
	return studioDataDirname
}

// studioMigrations 按顺序执行，已发布的条目不可修改，只能追加。时间均为毫秒时间戳。
var studioMigrations = []string{`
CREATE TABLE customers (
	id         INTEGER PRIMARY KEY,
	wechat     TEXT NOT NULL UNIQUE,
	remark     TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL
);
CREATE TABLE accounts (
	user_id     TEXT PRIMARY KEY,
	red_id      TEXT NOT NULL,
	nickname    TEXT NOT NULL,
	ip_location TEXT NOT NULL,
	updated_at  INTEGER NOT NULL
);
CREATE TABLE notes (
	feed_id            TEXT PRIMARY KEY,
	user_id            TEXT NOT NULL DEFAULT '',
	title              TEXT NOT NULL DEFAULT '',
	description        TEXT NOT NULL DEFAULT '',
	publish_time       INTEGER NOT NULL DEFAULT 0,
	original_url       TEXT NOT NULL,
	explore_url        TEXT NOT NULL,
	xsec_token         TEXT NOT NULL,
	cover_batch_id     TEXT NOT NULL DEFAULT '',
	cover_asset        TEXT NOT NULL DEFAULT '',
	indexed            INTEGER NOT NULL DEFAULT 0,
	index_checked      INTEGER NOT NULL DEFAULT 0,
	unavailable_reason TEXT NOT NULL DEFAULT '',
	checked_at         INTEGER NOT NULL
);
CREATE TABLE batches (
	id         TEXT PRIMARY KEY,
	status     TEXT NOT NULL,
	created_at INTEGER NOT NULL,
	data       TEXT NOT NULL
);
CREATE TABLE batch_items (
	batch_id    TEXT NOT NULL REFERENCES batches(id) ON DELETE CASCADE,
	idx         INTEGER NOT NULL,
	customer_id INTEGER REFERENCES customers(id),
	feed_id     TEXT NOT NULL,
	data        TEXT NOT NULL,
	PRIMARY KEY (batch_id, idx)
);
CREATE INDEX batch_items_customer ON batch_items(customer_id, feed_id);
CREATE INDEX batch_items_feed ON batch_items(feed_id);
CREATE TABLE snapshots (
	feed_id         TEXT NOT NULL REFERENCES notes(feed_id),
	collected_at    INTEGER NOT NULL,
	liked           INTEGER NOT NULL,
	collected       INTEGER NOT NULL,
	commented       INTEGER NOT NULL,
	shared          INTEGER NOT NULL,
	total           INTEGER NOT NULL,
	liked_text      TEXT NOT NULL,
	collected_text  TEXT NOT NULL,
	commented_text  TEXT NOT NULL,
	shared_text     TEXT NOT NULL,
	PRIMARY KEY (feed_id, collected_at)
);
`, `
-- 改名或合并后的旧微信号，之后再采集到时仍归到同一用户
CREATE TABLE customer_aliases (
	wechat      TEXT PRIMARY KEY,
	customer_id INTEGER NOT NULL REFERENCES customers(id) ON DELETE CASCADE
);
CREATE TABLE refresh_runs (
	id          INTEGER PRIMARY KEY,
	kind        TEXT NOT NULL,
	due_at      INTEGER NOT NULL,
	status      TEXT NOT NULL,
	error       TEXT NOT NULL DEFAULT '',
	started_at  INTEGER NOT NULL,
	finished_at INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE refresh_items (
	run_id  INTEGER NOT NULL REFERENCES refresh_runs(id) ON DELETE CASCADE,
	feed_id TEXT NOT NULL,
	status  TEXT NOT NULL,
	error   TEXT NOT NULL,
	PRIMARY KEY (run_id, feed_id)
);
`, trackingMigration}

// StudioStore 持久化采集批次、用户、笔记与互动数据快照。
type StudioStore struct {
	db  *sql.DB
	dir string
}

func OpenStudioStore(dir string) (*StudioStore, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("创建数据目录失败: %w", err)
	}
	dsn := filepath.Join(dir, "studio.db") + "?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	// 写入量很小，单连接可避免 SQLite 的锁冲突。
	db.SetMaxOpenConns(1)
	s := &StudioStore{db: db, dir: dir}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, fmt.Errorf("初始化数据库失败: %w", err)
	}
	return s, nil
}

func (s *StudioStore) Close() error { return s.db.Close() }

func (s *StudioStore) inTx(fn func(*sql.Tx) error) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *StudioStore) migrate() error {
	var version int
	if err := s.db.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
		return err
	}
	for ; version < len(studioMigrations); version++ {
		err := s.inTx(func(tx *sql.Tx) error {
			if _, err := tx.Exec(studioMigrations[version]); err != nil {
				return err
			}
			_, err := tx.Exec(fmt.Sprintf(`PRAGMA user_version = %d`, version+1))
			return err
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *StudioStore) taskDir(id string) string {
	return filepath.Join(s.dir, "exports", id)
}

// SaveTask 保存批次及其已采集到的数据。可在采集过程中重复调用，同一次采集只产生一份快照。
func (s *StudioStore) SaveTask(t *ExportTask) error {
	return s.inTx(func(tx *sql.Tx) error {
		header := *t
		header.Items = nil
		data, err := json.Marshal(header)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`
			INSERT INTO batches (id, status, created_at, data) VALUES (?, ?, ?, ?)
			ON CONFLICT (id) DO UPDATE SET status = excluded.status, data = excluded.data`,
			t.ID, t.Status, t.CreatedAt.UnixMilli(), string(data)); err != nil {
			return err
		}
		for _, item := range t.Items {
			if err := saveBatchItem(tx, t, item); err != nil {
				return fmt.Errorf("保存第 %d 条笔记失败: %w", item.Index, err)
			}
		}
		return nil
	})
}

func saveBatchItem(tx *sql.Tx, t *ExportTask, item *ExportNoteItem) error {
	customerID, err := ensureCustomer(tx, item.Wechat, t.CreatedAt.UnixMilli())
	if err != nil {
		return err
	}
	data, err := json.Marshal(item)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(`
		INSERT INTO batch_items (batch_id, idx, customer_id, feed_id, data) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (batch_id, idx) DO UPDATE SET
			customer_id = excluded.customer_id, feed_id = excluded.feed_id, data = excluded.data`,
		t.ID, item.Index, customerID, item.FeedID, string(data)); err != nil {
		return err
	}

	switch {
	case item.FeedID == "" || item.CheckedAt == 0:
		return nil
	case item.Unavailable:
		err = saveUnavailableNote(tx, item)
	default:
		err = saveNote(tx, t.ID, item)
	}
	if err != nil {
		return err
	}
	return startTracking(tx, t.ID, item)
}

// ensureCustomer 返回微信号对应的用户，没有则新建。微信号为空时不归属任何用户。
func ensureCustomer(tx *sql.Tx, wechat string, createdAt int64) (id sql.NullInt64, err error) {
	if wechat == "" {
		return id, nil
	}
	err = tx.QueryRow(`SELECT customer_id FROM customer_aliases WHERE wechat = ?`, wechat).Scan(&id)
	if !errors.Is(err, sql.ErrNoRows) {
		return id, err
	}
	if _, err := tx.Exec(`INSERT INTO customers (wechat, created_at) VALUES (?, ?) ON CONFLICT DO NOTHING`,
		wechat, createdAt); err != nil {
		return id, err
	}
	err = tx.QueryRow(`SELECT id FROM customers WHERE wechat = ?`, wechat).Scan(&id)
	return id, err
}

// saveUnavailableNote 只记录不可访问的原因，保留之前采集到的内容。
func saveUnavailableNote(tx *sql.Tx, item *ExportNoteItem) error {
	_, err := tx.Exec(`
		INSERT INTO notes (feed_id, original_url, explore_url, xsec_token, unavailable_reason, checked_at)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (feed_id) DO UPDATE SET
			unavailable_reason = excluded.unavailable_reason, checked_at = excluded.checked_at
		WHERE excluded.checked_at >= notes.checked_at`,
		item.FeedID, item.OriginalURL, item.ExploreURL, item.XsecToken, item.Error, item.CheckedAt)
	return err
}

func saveNote(tx *sql.Tx, batchID string, item *ExportNoteItem) error {
	coverBatch := ""
	if item.CoverAsset != "" {
		coverBatch = batchID
	}
	// 本次没有取到封面或没有检测收录时，保留之前的结果。
	if _, err := tx.Exec(`
		INSERT INTO notes (feed_id, user_id, title, description, publish_time, original_url, explore_url,
			xsec_token, cover_batch_id, cover_asset, indexed, index_checked, checked_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (feed_id) DO UPDATE SET
			user_id = excluded.user_id,
			title = excluded.title,
			description = excluded.description,
			publish_time = excluded.publish_time,
			original_url = excluded.original_url,
			explore_url = excluded.explore_url,
			xsec_token = excluded.xsec_token,
			cover_batch_id = CASE WHEN excluded.cover_asset <> '' THEN excluded.cover_batch_id ELSE cover_batch_id END,
			cover_asset = CASE WHEN excluded.cover_asset <> '' THEN excluded.cover_asset ELSE cover_asset END,
			indexed = CASE WHEN excluded.index_checked THEN excluded.indexed ELSE indexed END,
			index_checked = index_checked OR excluded.index_checked,
			unavailable_reason = '',
			checked_at = excluded.checked_at
		WHERE excluded.checked_at >= notes.checked_at`,
		item.FeedID, item.UserID, item.Title, item.Desc, item.PublishTime, item.OriginalURL, item.ExploreURL,
		item.XsecToken, coverBatch, item.CoverAsset, item.Indexed, item.IndexChecked, item.CheckedAt); err != nil {
		return err
	}

	if item.UserID != "" {
		// 小红书号只有抓取主页时才有，未抓取时不能覆盖成空值。
		if _, err := tx.Exec(`
			INSERT INTO accounts (user_id, red_id, nickname, ip_location, updated_at) VALUES (?, ?, ?, ?, ?)
			ON CONFLICT (user_id) DO UPDATE SET
				red_id = CASE WHEN excluded.red_id <> '' THEN excluded.red_id ELSE red_id END,
				nickname = CASE WHEN excluded.nickname <> '' THEN excluded.nickname ELSE nickname END,
				ip_location = CASE WHEN excluded.ip_location <> '' THEN excluded.ip_location ELSE ip_location END,
				updated_at = excluded.updated_at
			WHERE excluded.updated_at >= accounts.updated_at`,
			item.UserID, item.RedID, item.Nickname, item.IPLocation, item.CheckedAt); err != nil {
			return err
		}
	}

	_, err := tx.Exec(`
		INSERT INTO snapshots (feed_id, collected_at, liked, collected, commented, shared, total,
			liked_text, collected_text, commented_text, shared_text)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT DO NOTHING`,
		item.FeedID, item.CheckedAt,
		parseInteractCount(item.LikedCount), parseInteractCount(item.CollectedCount),
		parseInteractCount(item.CommentCount), parseInteractCount(item.SharedCount), item.TotalInteract,
		item.LikedCount, item.CollectedCount, item.CommentCount, item.SharedCount)
	return err
}

func (s *StudioStore) DeleteTask(id string) error {
	_, err := s.db.Exec(`DELETE FROM batches WHERE id = ?`, id)
	return err
}

// LoadTask 读取批次，不存在时返回 nil。
func (s *StudioStore) LoadTask(id string) (*ExportTask, error) {
	var data string
	err := s.db.QueryRow(`SELECT data FROM batches WHERE id = ?`, id).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	t := &ExportTask{}
	if err := json.Unmarshal([]byte(data), t); err != nil {
		return nil, err
	}
	t.dir = s.taskDir(id)
	t.excelPath = filepath.Join(t.dir, exportExcelFilename)

	items, err := queryAll(s.db, func(rows *sql.Rows) (*ExportNoteItem, error) {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		item := &ExportNoteItem{}
		return item, json.Unmarshal([]byte(raw), item)
	}, `SELECT data FROM batch_items WHERE batch_id = ? ORDER BY idx`, id)
	if err != nil {
		return nil, err
	}
	for _, item := range items {
		if item.CoverAsset != "" {
			item.coverPNGPath = filepath.Join(t.dir, item.CoverAsset)
		}
		if item.Screenshot != "" {
			item.screenshotPNGPath = filepath.Join(t.dir, item.Screenshot)
		}
	}
	t.Items = items
	return t, nil
}

func (s *StudioStore) RecentTaskIDs(limit int) ([]string, error) {
	return queryAll(s.db, scanString, `SELECT id FROM batches ORDER BY created_at DESC, id DESC LIMIT ?`, limit)
}

func (s *StudioStore) UnfinishedTaskIDs() ([]string, error) {
	return queryAll(s.db, scanString, `SELECT id FROM batches WHERE status IN ('queued', 'running')`)
}

func scanString(rows *sql.Rows) (v string, err error) {
	err = rows.Scan(&v)
	return v, err
}

// queryAll 读完全部结果再返回，避免占住唯一的连接。结果为空时返回空切片。
func queryAll[T any](db *sql.DB, scan func(*sql.Rows) (T, error), query string, args ...any) ([]T, error) {
	rows, err := db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []T{}
	for rows.Next() {
		v, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
