package main

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// testDue 测试用的本周刷新时间：2026-12-24 是周四。
var testDue = time.Date(2026, 12, 24, 18, 0, 0, 0, time.Local)

func newTestStore(t *testing.T) *StudioStore {
	t.Helper()
	store, err := OpenStudioStore(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })
	return store
}

func newTestAppServer(t *testing.T, authToken string) *AppServer {
	t.Helper()
	return NewAppServer(NewXiaohongshuService(), authToken, newTestStore(t))
}

func collectedNote(wechat, feedID, userID, liked string, at time.Time) *ExportNoteItem {
	return &ExportNoteItem{
		Wechat: wechat, FeedID: feedID, UserID: userID, Nickname: "昵称" + userID, Title: "标题" + feedID,
		Status: "done", LikedCount: liked, TotalInteract: parseInteractCount(liked), CheckedAt: at.UnixMilli(),
	}
}

func saveBatch(t *testing.T, store *StudioStore, id string, at time.Time, items ...*ExportNoteItem) {
	t.Helper()
	for i, item := range items {
		item.Index = i + 1
	}
	task := &ExportTask{ID: id, Status: "completed", CreatedAt: at, Total: len(items), Items: items}
	require.NoError(t, store.SaveTask(task))
	// 采集过程中会重复保存，不应产生重复数据
	require.NoError(t, store.SaveTask(task))
}

func customersByWechat(t *testing.T, store *StudioStore) map[string]Customer {
	t.Helper()
	list, err := store.ListCustomers(testDue)
	require.NoError(t, err)
	out := make(map[string]Customer)
	for _, c := range list {
		out[c.Wechat] = c
	}
	return out
}

func TestCustomersMergeAcrossBatches(t *testing.T) {
	store := newTestStore(t)
	now := testDue.Add(10 * time.Minute)
	first := testDue.AddDate(0, 0, -7).Add(5 * time.Minute)
	saveBatch(t, store, "b1", first,
		collectedNote("甲", "n1", "u1", "100", first),
		collectedNote("甲", "n1", "u1", "100", first), // 短链与长链指向同一笔记
		collectedNote("甲", "n2", "u2", "1.2万", first),
		collectedNote("乙", "n3", "u3", "5", first),
	)
	saveBatch(t, store, "b2", now,
		collectedNote("甲", "n1", "u1", "130", now),
		collectedNote("乙", "n2", "u2", "1.2万", now),
	)

	got := customersByWechat(t, store)
	require.Len(t, got, 2)
	jia := got["甲"]
	assert.Equal(t, 2, jia.BatchCount)
	assert.Equal(t, 2, jia.NoteCount, "同一笔记只算一次")
	assert.Equal(t, 2, jia.AccountCount)
	assert.Equal(t, 12130, jia.TotalInteract, "只累计每条笔记最近一次的数据")
	require.NotNil(t, jia.WeekGrowth)
	assert.Equal(t, 30, *jia.WeekGrowth)
	assert.Equal(t, now.UnixMilli(), jia.LastSubmittedAt)

	detail, err := store.GetCustomer(jia.ID, testDue)
	require.NoError(t, err)
	assert.Len(t, detail.Accounts, 2)
	require.Len(t, detail.Batches, 2)
	assert.Equal(t, 3, detail.Batches[1].LinkCount)
	others := map[string]int{}
	for _, n := range detail.Notes {
		others[n.FeedID] = n.OtherCustomers
	}
	assert.Equal(t, map[string]int{"n1": 0, "n2": 1}, others)
}

func TestCustomerGrowthOnlyComparesAdjacentWeeks(t *testing.T) {
	store := newTestStore(t)
	now := testDue.Add(time.Hour)
	old := now.Add(-30 * 24 * time.Hour)
	saveBatch(t, store, "b1", old, collectedNote("甲", "n1", "u1", "10", old))
	saveBatch(t, store, "b2", now, collectedNote("甲", "n1", "u1", "500", now))

	jia := customersByWechat(t, store)["甲"]
	assert.Nil(t, jia.WeekGrowth, "30 天的涨幅不能算成一周")
	assert.Equal(t, 500, jia.TotalInteract)
}

func TestDuplicateLinksInBatchShareOneSnapshot(t *testing.T) {
	store := newTestStore(t)
	now := time.Now()
	first := collectedNote("甲", "n1", "u1", "10", now)
	dup := &ExportNoteItem{Wechat: "乙", FeedID: "n1", OriginalURL: "https://xhslink.com/o/b", Status: "pending"}
	other := &ExportNoteItem{Wechat: "乙", FeedID: "n2", Status: "pending"}
	task := &ExportTask{Items: []*ExportNoteItem{first, dup, other}}

	require.True(t, task.reuseCollected(dup))
	assert.False(t, task.reuseCollected(other))
	assert.Equal(t, "乙", dup.Wechat)
	assert.Equal(t, "https://xhslink.com/o/b", dup.OriginalURL)
	assert.Equal(t, 1, task.Completed)

	saveBatch(t, store, "b1", now, first, dup)
	got := customersByWechat(t, store)
	assert.Equal(t, 10, got["乙"].TotalInteract)
	assert.Nil(t, got["甲"].WeekGrowth, "只采集过一次，不应显示增量")
}

func TestPartialRecollectKeepsKnownData(t *testing.T) {
	store := newTestStore(t)
	now := time.Now()
	full := collectedNote("甲", "n1", "u1", "10", now.Add(-2*time.Hour))
	full.RedID, full.Indexed, full.IndexChecked, full.CoverAsset = "red1", true, true, "cover_01.png"
	saveBatch(t, store, "b1", now.Add(-2*time.Hour), full)
	// 第二次关闭了主页抓取与收录检测
	saveBatch(t, store, "b2", now.Add(-time.Hour), collectedNote("甲", "n1", "u1", "20", now.Add(-time.Hour)))

	id := customersByWechat(t, store)["甲"].ID
	detail, err := store.GetCustomer(id, testDue)
	require.NoError(t, err)
	assert.Equal(t, "red1", detail.Accounts[0].RedID)
	assert.True(t, detail.Notes[0].Indexed)
	assert.Equal(t, "b1", detail.Notes[0].CoverBatchID)
	assert.Equal(t, 20, detail.Notes[0].TotalInteract)

	gone := &ExportNoteItem{Wechat: "甲", FeedID: "n1", Status: "error", Error: "笔记不可访问", Unavailable: true, CheckedAt: now.UnixMilli()}
	saveBatch(t, store, "b3", now, gone)
	detail, err = store.GetCustomer(id, testDue)
	require.NoError(t, err)
	assert.Equal(t, 1, detail.UnavailableNote)
	assert.Equal(t, "标题n1", detail.Notes[0].Title, "失效后保留原有内容")
	assert.Equal(t, 20, detail.Notes[0].TotalInteract)
	assert.Equal(t, 1, detail.Batches[0].Failed)

	later := now.Add(time.Minute)
	saveBatch(t, store, "b4", later, collectedNote("甲", "n1", "u1", "21", later))
	assert.Zero(t, customersByWechat(t, store)["甲"].UnavailableNote, "恢复访问后清除失效标记")
}

func TestExportTaskSurvivesRestart(t *testing.T) {
	dir := t.TempDir()
	store, err := OpenStudioStore(dir)
	require.NoError(t, err)
	m := &ExportTaskManager{tasks: map[string]*ExportTask{}, queue: make(chan string, 1), store: store}
	created, err := m.CreateTask(CreateExportTaskRequest{RawText: "甲\nhttps://xhslink.com/o/a\nhttps://xhslink.com/o/b"})
	require.NoError(t, err)

	// 第一条已采集完，第二条未开始时程序退出
	task := m.tasks[created.ID]
	task.Status = "running"
	item := task.Items[0]
	item.Status, item.FeedID, item.CoverAsset, item.CheckedAt = "running", "n1", "cover_01.png", time.Now().UnixMilli()
	require.NoError(t, os.WriteFile(task.dir+"/cover_01.png", []byte("x"), 0o600))
	m.persist(task)
	require.NoError(t, store.Close())

	store, err = OpenStudioStore(dir)
	require.NoError(t, err)
	defer store.Close()
	m = &ExportTaskManager{tasks: map[string]*ExportTask{}, store: store}
	require.NoError(t, m.RecoverInterrupted())

	list, err := m.ListTasks()
	require.NoError(t, err)
	require.Len(t, list, 1)
	got := list[0]
	assert.Equal(t, "failed", got.Status)
	assert.Equal(t, []int{1, 1}, []int{got.Completed, got.Failed})
	assert.Equal(t, "done", got.Items[0].Status)
	assert.Equal(t, "error", got.Items[1].Status)
	assert.FileExists(t, got.Items[0].coverPNGPath)
	_, ok := m.GetAssetPath(created.ID, "cover_01.png")
	assert.True(t, ok)
	assert.False(t, m.HasActive())
	assert.Equal(t, 1, customersByWechat(t, store)["甲"].NoteCount)
}

func TestCreateTaskQueueFullLeavesNoRecord(t *testing.T) {
	store := newTestStore(t)
	m := &ExportTaskManager{tasks: map[string]*ExportTask{}, queue: make(chan string), store: store}
	_, err := m.CreateTask(CreateExportTaskRequest{RawText: "甲\nhttps://xhslink.com/o/a"})
	require.ErrorContains(t, err, "队列已满")

	list, err := m.ListTasks()
	require.NoError(t, err)
	assert.Empty(t, list)
	assert.Empty(t, customersByWechat(t, store))
}

func TestCustomerRoutes(t *testing.T) {
	server := newTestAppServer(t, "")
	router := setupRoutes(server)
	call := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}

	assert.Contains(t, call(http.MethodGet, "/api/v1/customers", "").Body.String(), `"customers":[]`)

	saveBatch(t, server.store, "b1", time.Now(), collectedNote("甲", "n1", "u1", "3", time.Now()))
	assert.Equal(t, http.StatusOK, call(http.MethodPost, "/api/v1/customers/1", `{"remark":" 重点 "}`).Code)
	var got struct {
		Data CustomerDetail `json:"data"`
	}
	require.NoError(t, json.Unmarshal(call(http.MethodGet, "/api/v1/customers/1", "").Body.Bytes(), &got))
	assert.Equal(t, "重点", got.Data.Remark)
	assert.Equal(t, []string{}, got.Data.Aliases)
	assert.Len(t, got.Data.Notes, 1)

	assert.Equal(t, http.StatusOK, call(http.MethodPost, "/api/v1/customers/1", `{"remark":""}`).Code, "备注可以清空")
	assert.Equal(t, http.StatusBadRequest, call(http.MethodPost, "/api/v1/customers/1", `{}`).Code)
	assert.Equal(t, http.StatusNotFound, call(http.MethodGet, "/api/v1/customers/99", "").Code)
	assert.Equal(t, http.StatusNotFound, call(http.MethodPost, "/api/v1/customers/99", `{"remark":"x"}`).Code)
	assert.Equal(t, http.StatusBadRequest, call(http.MethodGet, "/api/v1/customers/abc", "").Code)
}

func TestRenameCustomerKeepsOldWechatAsAlias(t *testing.T) {
	store := newTestStore(t)
	now := time.Now()
	saveBatch(t, store, "b1", now, collectedNote("甲", "n1", "u1", "1", now), collectedNote("乙", "n2", "u2", "1", now))
	list := customersByWechat(t, store)
	id := list["甲"].ID

	require.ErrorIs(t, store.RenameCustomer(id, "乙"), errWechatTaken)
	require.NoError(t, store.RenameCustomer(id, "甲2"))
	require.ErrorIs(t, store.RenameCustomer(list["乙"].ID, "甲"), errWechatTaken, "旧微信号仍归原用户")

	later := now.Add(time.Hour)
	saveBatch(t, store, "b2", later, collectedNote("甲", "n3", "u1", "1", later))
	got := customersByWechat(t, store)
	assert.Len(t, got, 2, "再次用旧微信号采集不应产生新用户")
	assert.Equal(t, 2, got["甲2"].NoteCount)

	require.NoError(t, store.RenameCustomer(id, "甲"), "可以改回旧微信号")
	detail, err := store.GetCustomer(id, testDue)
	require.NoError(t, err)
	assert.Equal(t, []string{"甲2"}, detail.Aliases)
}

func TestMergeCustomer(t *testing.T) {
	store := newTestStore(t)
	now := time.Now()
	saveBatch(t, store, "b1", now,
		collectedNote("甲", "n1", "u1", "1", now), collectedNote("甲甲", "n1", "u1", "1", now), collectedNote("甲甲", "n2", "u1", "1", now))
	list := customersByWechat(t, store)
	source, target := list["甲甲"].ID, list["甲"].ID
	require.NoError(t, store.UpdateCustomerRemark(source, "备注"))

	require.ErrorIs(t, store.MergeCustomer(target, target), errMergeSelf)
	require.ErrorIs(t, store.MergeCustomer(source, 99), sql.ErrNoRows)
	require.NoError(t, store.MergeCustomer(source, target))

	later := now.Add(time.Hour)
	saveBatch(t, store, "b2", later, collectedNote("甲甲", "n3", "u1", "1", later))
	got := customersByWechat(t, store)
	require.Len(t, got, 1)
	assert.Equal(t, 3, got["甲"].NoteCount, "共同提交的笔记只算一次")
	assert.Equal(t, "备注", got["甲"].Remark)
}

func TestDeleteCustomerKeepsSharedNotesAndTaskRecords(t *testing.T) {
	store := newTestStore(t)
	now := time.Now()
	saveBatch(t, store, "b1", now,
		collectedNote("甲", "shared", "u1", "1", now), collectedNote("乙", "shared", "u1", "1", now), collectedNote("甲", "own", "u2", "1", now))
	id := customersByWechat(t, store)["甲"].ID
	require.NoError(t, store.DeleteCustomer(id))
	require.ErrorIs(t, store.DeleteCustomer(id), sql.ErrNoRows)

	got := customersByWechat(t, store)
	require.Len(t, got, 1)
	assert.Equal(t, 1, got["乙"].NoteCount)
	feeds, err := queryAll(store.db, scanString, `SELECT feed_id FROM notes`)
	require.NoError(t, err)
	assert.Equal(t, []string{"shared"}, feeds, "只有该用户提交过的笔记不再参与刷新")
	task, err := store.LoadTask("b1")
	require.NoError(t, err)
	assert.Len(t, task.Items, 3)
}

func TestDeletedCustomerAliasIsReleased(t *testing.T) {
	store := newTestStore(t)
	now := time.Now()
	saveBatch(t, store, "b1", now, collectedNote("甲", "n1", "u1", "1", now))
	id := customersByWechat(t, store)["甲"].ID
	require.NoError(t, store.RenameCustomer(id, "乙"))
	require.NoError(t, store.DeleteCustomer(id))

	saveBatch(t, store, "b2", now, collectedNote("甲", "n1", "u1", "1", now))
	assert.Equal(t, 1, customersByWechat(t, store)["甲"].NoteCount, "删除后旧微信号可以重新建立用户")
}

func TestCustomerLockedWhileCollecting(t *testing.T) {
	store := newTestStore(t)
	now := time.Now()
	saveBatch(t, store, "b1", now, collectedNote("乙", "n2", "u1", "1", now))
	item := collectedNote("甲", "n1", "u1", "1", now)
	require.NoError(t, store.SaveTask(&ExportTask{ID: "b2", Status: "running", CreatedAt: now, Items: []*ExportNoteItem{item}}))
	list := customersByWechat(t, store)

	require.ErrorIs(t, store.DeleteCustomer(list["甲"].ID), errCustomerBusy)
	require.ErrorIs(t, store.RenameCustomer(list["甲"].ID, "丙"), errCustomerBusy)
	require.ErrorIs(t, store.MergeCustomer(list["乙"].ID, list["甲"].ID), errCustomerBusy)
}
