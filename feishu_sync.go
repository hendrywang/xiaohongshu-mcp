package main

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"
)

const (
	feishuConfigFilename = "feishu_config.json"
	feishuOAuthScopes    = "wiki:wiki:readonly sheets:spreadsheet offline_access"
)

// FeishuConfig 本地持久化的飞书应用与 OAuth 会话配置。
type FeishuConfig struct {
	AppID           string    `json:"app_id"`
	AppSecret       string    `json:"app_secret"`
	DefaultSheetURL string    `json:"default_sheet_url"`
	AccessToken     string    `json:"access_token,omitempty"`
	RefreshToken    string    `json:"refresh_token,omitempty"`
	ExpiresAt       time.Time `json:"expires_at,omitempty"`
	UserName        string    `json:"user_name,omitempty"`
}

// FeishuPublicConfig 返回给前端的安全配置视图（不含密钥和原始 Token）。
type FeishuPublicConfig struct {
	AppID           string `json:"app_id"`
	HasSecret       bool   `json:"has_secret"`
	DefaultSheetURL string `json:"default_sheet_url"`
	Connected       bool   `json:"connected"`
	UserName        string `json:"user_name,omitempty"`
	ExpiresAt       string `json:"expires_at,omitempty"`
	CallbackURL     string `json:"callback_url"`
}

// FeishuSyncResult 同步到飞书表格的结果摘要。
type FeishuSyncResult struct {
	SyncedRows       int      `json:"synced_rows"`
	ImagesUploaded   int      `json:"images_uploaded"`
	SpreadsheetToken string   `json:"spreadsheet_token"`
	SheetID          string   `json:"sheet_id"`
	UpdatedRange     string   `json:"updated_range"`
	SheetURL         string   `json:"sheet_url"`
	MissingColumns   []string `json:"missing_columns,omitempty"` // 表格中没有、因此未写入的列
}

type FeishuManager struct {
	mu          sync.RWMutex
	configPath  string
	cfg         FeishuConfig
	states      map[string]time.Time
	redirectURI string
	httpClient  *http.Client
}

func NewFeishuManager() *FeishuManager {
	m := &FeishuManager{
		configPath: feishuConfigFilename,
		states:     make(map[string]time.Time),
		httpClient: &http.Client{Timeout: 30 * time.Second},
	}
	m.loadConfig()
	return m
}

func (m *FeishuManager) loadConfig() {
	m.mu.Lock()
	defer m.mu.Unlock()
	data, err := os.ReadFile(m.configPath)
	if err != nil {
		return
	}
	var loaded FeishuConfig
	if err := json.Unmarshal(data, &loaded); err == nil {
		m.cfg = loaded
	}
}

func (m *FeishuManager) saveConfigLocked() error {
	data, err := json.MarshalIndent(m.cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(m.configPath, data, 0600)
}

func (m *FeishuManager) PublicConfig(callbackURL string) FeishuPublicConfig {
	m.mu.RLock()
	defer m.mu.RUnlock()
	connected := m.cfg.AccessToken != "" || m.cfg.RefreshToken != ""
	exp := ""
	if !m.cfg.ExpiresAt.IsZero() {
		exp = m.cfg.ExpiresAt.Format(time.RFC3339)
	}
	return FeishuPublicConfig{
		AppID:           m.cfg.AppID,
		HasSecret:       m.cfg.AppSecret != "",
		DefaultSheetURL: m.cfg.DefaultSheetURL,
		Connected:       connected,
		UserName:        m.cfg.UserName,
		ExpiresAt:       exp,
		CallbackURL:     callbackURL,
	}
}

func (m *FeishuManager) UpdateConfig(appID, appSecret, defaultURL string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if strings.TrimSpace(appID) != "" {
		m.cfg.AppID = strings.TrimSpace(appID)
	}
	if strings.TrimSpace(appSecret) != "" {
		m.cfg.AppSecret = strings.TrimSpace(appSecret)
	}
	if strings.TrimSpace(defaultURL) != "" {
		m.cfg.DefaultSheetURL = strings.TrimSpace(defaultURL)
	}
	return m.saveConfigLocked()
}

func (m *FeishuManager) Disconnect() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.cfg.AccessToken = ""
	m.cfg.RefreshToken = ""
	m.cfg.ExpiresAt = time.Time{}
	m.cfg.UserName = ""
	return m.saveConfigLocked()
}

func (m *FeishuManager) BuildAuthorizeURL(callbackURL string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.cfg.AppID == "" || m.cfg.AppSecret == "" {
		return "", fmt.Errorf("请先配置飞书应用的 App ID 和 App Secret")
	}

	b := make([]byte, 12)
	_, _ = rand.Read(b)
	state := hex.EncodeToString(b)
	m.states[state] = time.Now().Add(10 * time.Minute)
	m.redirectURI = callbackURL

	q := url.Values{}
	q.Set("client_id", m.cfg.AppID)
	q.Set("redirect_uri", callbackURL)
	q.Set("scope", feishuOAuthScopes)
	q.Set("state", state)

	return "https://accounts.feishu.cn/open-apis/authen/v1/authorize?" + q.Encode(), nil
}

func (m *FeishuManager) HandleOAuthCallback(code, state, fallbackCallbackURL string) error {
	m.mu.Lock()
	exp, ok := m.states[state]
	if ok {
		delete(m.states, state)
	}
	appID := m.cfg.AppID
	appSecret := m.cfg.AppSecret
	redirectURI := m.redirectURI
	if redirectURI == "" {
		redirectURI = fallbackCallbackURL
	}
	m.mu.Unlock()

	if !ok || time.Now().After(exp) {
		return fmt.Errorf("授权 state 无效或已过期，请重新点击连接飞书")
	}

	tok, err := m.exchangeOAuthToken(map[string]string{
		"grant_type":    "authorization_code",
		"client_id":     appID,
		"client_secret": appSecret,
		"code":          code,
		"redirect_uri":  redirectURI,
	})
	if err != nil {
		return err
	}

	userName := m.fetchUserName(tok.AccessToken)

	m.mu.Lock()
	m.cfg.AccessToken = tok.AccessToken
	if tok.RefreshToken != "" {
		m.cfg.RefreshToken = tok.RefreshToken
	}
	if tok.ExpiresIn > 0 {
		m.cfg.ExpiresAt = time.Now().Add(time.Duration(tok.ExpiresIn) * time.Second)
	} else {
		m.cfg.ExpiresAt = time.Now().Add(90 * time.Minute)
	}
	if userName != "" {
		m.cfg.UserName = userName
	}
	err = m.saveConfigLocked()
	m.mu.Unlock()
	return err
}

type feishuTokenResp struct {
	Code             int    `json:"code"`
	Error            string `json:"error"`
	ErrorDescription string `json:"error_description"`
	Msg              string `json:"msg"`
	AccessToken      string `json:"access_token"`
	RefreshToken     string `json:"refresh_token"`
	ExpiresIn        int    `json:"expires_in"`
	Data             *struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		ExpiresIn    int    `json:"expires_in"`
	} `json:"data"`
}

func (m *FeishuManager) exchangeOAuthToken(payload map[string]string) (*feishuTokenResp, error) {
	body, _ := json.Marshal(payload)
	req, err := http.NewRequest(http.MethodPost, "https://open.feishu.cn/open-apis/authen/v2/oauth/token", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")

	resp, err := m.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("请求飞书令牌接口失败: %w", err)
	}
	defer resp.Body.Close()

	raw, _ := io.ReadAll(resp.Body)
	var out feishuTokenResp
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("解析飞书令牌响应失败: %w", err)
	}
	if out.Data != nil {
		if out.AccessToken == "" {
			out.AccessToken = out.Data.AccessToken
		}
		if out.RefreshToken == "" {
			out.RefreshToken = out.Data.RefreshToken
		}
		if out.ExpiresIn == 0 {
			out.ExpiresIn = out.Data.ExpiresIn
		}
	}
	if out.Code != 0 || out.Error != "" || out.AccessToken == "" {
		msg := out.ErrorDescription
		if msg == "" {
			msg = out.Msg
		}
		if msg == "" {
			msg = out.Error
		}
		return nil, fmt.Errorf("飞书 OAuth 授权失败 (code=%d): %s", out.Code, msg)
	}
	return &out, nil
}

func (m *FeishuManager) fetchUserName(accessToken string) string {
	req, err := http.NewRequest(http.MethodGet, "https://open.feishu.cn/open-apis/authen/v1/user_info", nil)
	if err != nil {
		return ""
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	resp, err := m.httpClient.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	var out struct {
		Code int `json:"code"`
		Data struct {
			Name string `json:"name"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err == nil && out.Code == 0 {
		return out.Data.Name
	}
	return ""
}

// ensureAccessToken 返回可用的 user_access_token；临近过期时自动用 refresh_token 刷新。
func (m *FeishuManager) ensureAccessToken() (string, error) {
	m.mu.RLock()
	token := m.cfg.AccessToken
	refresh := m.cfg.RefreshToken
	expiresAt := m.cfg.ExpiresAt
	appID := m.cfg.AppID
	appSecret := m.cfg.AppSecret
	m.mu.RUnlock()

	if token != "" && (expiresAt.IsZero() || time.Now().Add(5*time.Minute).Before(expiresAt)) {
		return token, nil
	}
	if refresh == "" {
		return "", fmt.Errorf("飞书尚未授权或授权已过期，请先在「账号与设置」中点击「连接飞书账号」")
	}

	tok, err := m.exchangeOAuthToken(map[string]string{
		"grant_type":    "refresh_token",
		"client_id":     appID,
		"client_secret": appSecret,
		"refresh_token": refresh,
	})
	if err != nil {
		return "", fmt.Errorf("飞书令牌自动刷新失败，请重新扫码/OAuth 授权: %w", err)
	}

	m.mu.Lock()
	m.cfg.AccessToken = tok.AccessToken
	if tok.RefreshToken != "" {
		m.cfg.RefreshToken = tok.RefreshToken
	}
	if tok.ExpiresIn > 0 {
		m.cfg.ExpiresAt = time.Now().Add(time.Duration(tok.ExpiresIn) * time.Second)
	}
	_ = m.saveConfigLocked()
	m.mu.Unlock()
	return tok.AccessToken, nil
}

var (
	feishuWikiRe  = regexp.MustCompile(`/wiki/([A-Za-z0-9]+)`)
	feishuSheetRe = regexp.MustCompile(`/sheets/([A-Za-z0-9]+)`)
	sheetRowRe    = regexp.MustCompile(`![A-Z]+(\d+):`)
)

// ParseFeishuSheetURL 解析飞书链接类型（wiki 或 sheet）与 token。
func ParseFeishuSheetURL(rawURL string) (kind string, token string, err error) {
	if m := feishuWikiRe.FindStringSubmatch(rawURL); len(m) >= 2 {
		return "wiki", m[1], nil
	}
	if m := feishuSheetRe.FindStringSubmatch(rawURL); len(m) >= 2 {
		return "sheet", m[1], nil
	}
	return "", "", fmt.Errorf("无法识别飞书表格链接，请提供飞书 /wiki/ 或 /sheets/ 链接")
}

// ParseUpdatedStartRow 从飞书返回的 updatedRange（如 "0b1234!A15:J23"）中提取起始行号。
func ParseUpdatedStartRow(updatedRange string) (int, error) {
	m := sheetRowRe.FindStringSubmatch(updatedRange)
	if len(m) < 2 {
		return 0, fmt.Errorf("无法解析起始行号: %s", updatedRange)
	}
	return strconv.Atoi(m[1])
}

func (m *FeishuManager) feishuJSON(method, endpoint, accessToken string, bodyObj any, out any) error {
	var reader io.Reader
	if bodyObj != nil {
		b, err := json.Marshal(bodyObj)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, endpoint, reader)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	if bodyObj != nil {
		req.Header.Set("Content-Type", "application/json; charset=utf-8")
	}
	resp, err := m.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	var envelope struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
	}
	_ = json.Unmarshal(raw, &envelope)
	if resp.StatusCode >= 400 || envelope.Code != 0 {
		return fmt.Errorf("飞书接口报错 (http=%d, code=%d): %s", resp.StatusCode, envelope.Code, envelope.Msg)
	}
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			return err
		}
	}
	return nil
}

// 程序负责填写的列。表格中的其他列（如类别、金额）留空，由人工维护。
const (
	feishuColTime       = "时间"
	feishuColTitle      = "标题"
	feishuColDesc       = "文案"
	feishuColCover      = "插图"
	feishuColWechat     = "微信"
	feishuColPlatform   = "平台"
	feishuColAccount    = "账号"
	feishuColLink       = "链接"
	feishuColScreenshot = "截图"
	feishuColIndexed    = "收录"
	feishuColInteract   = "数据"
)

var feishuColumns = []string{
	feishuColTime, feishuColTitle, feishuColDesc, feishuColCover, feishuColWechat, feishuColPlatform,
	feishuColAccount, feishuColLink, feishuColScreenshot, feishuColIndexed, feishuColInteract,
}

// matchFeishuColumns 按表头名称定位各列（从 0 开始），并返回表格中没有的列。
// 缺少标题或链接时多半选错了表格，直接报错，避免写乱。
func matchFeishuColumns(header []any) (columns map[string]int, missing []string, err error) {
	positions := make(map[string]int, len(header))
	for i, cell := range header {
		name, _ := cell.(string)
		name = strings.TrimSpace(name)
		if _, exists := positions[name]; name != "" && !exists {
			positions[name] = i
		}
	}

	columns = make(map[string]int, len(feishuColumns))
	for _, name := range feishuColumns {
		if i, ok := positions[name]; ok {
			columns[name] = i
		} else {
			missing = append(missing, name)
		}
	}
	for _, name := range []string{feishuColTitle, feishuColLink} {
		if _, ok := columns[name]; !ok {
			return nil, missing, fmt.Errorf("飞书表格第一行没有「%s」列，请检查表头或表格链接", name)
		}
	}
	return columns, missing, nil
}

// buildFeishuRow 按列位置生成一行，图片在写入后单独上传。
func buildFeishuRow(it *ExportNoteItem, columns map[string]int, width int) []any {
	var account []string
	if it.Nickname != "" {
		account = append(account, it.Nickname)
	}
	if it.RedID != "" {
		account = append(account, "小红书号: "+it.RedID)
	}
	if it.IPLocation != "" {
		account = append(account, "IP属地: "+it.IPLocation)
	}
	link := it.ExploreURL
	if link == "" {
		link = it.OriginalURL
	}

	row := make([]any, width)
	for i := range row {
		row[i] = ""
	}
	for name, value := range map[string]any{
		feishuColTime:     formatNoteTime(it.PublishTime),
		feishuColTitle:    it.Title,
		feishuColDesc:     it.Desc,
		feishuColWechat:   it.Wechat,
		feishuColPlatform: "小红书",
		feishuColAccount:  strings.Join(account, "\n"),
		feishuColLink:     map[string]any{"type": "url", "text": link, "link": link},
		feishuColIndexed:  indexedLabel(it),
		feishuColInteract: it.TotalInteract,
	} {
		if i, ok := columns[name]; ok {
			row[i] = value
		}
	}
	return row
}

// formatNoteTime 把毫秒时间戳格式化为北京时间，精确到分钟，与小红书页面一致。
func formatNoteTime(ms int64) string {
	if ms <= 0 {
		return ""
	}
	return time.UnixMilli(ms).In(time.FixedZone("CST", 8*3600)).Format("2006-01-02 15:04")
}

// SyncItemsToFeishu 将采集完成的笔记行（含插图和截图）追加写入目标飞书电子表格。
func (m *FeishuManager) SyncItemsToFeishu(items []*ExportNoteItem, sheetURL string) (*FeishuSyncResult, error) {
	if strings.TrimSpace(sheetURL) == "" {
		m.mu.RLock()
		sheetURL = m.cfg.DefaultSheetURL
		m.mu.RUnlock()
	}
	if strings.TrimSpace(sheetURL) == "" {
		return nil, fmt.Errorf("请先填写目标飞书表格链接")
	}
	kind, token, err := ParseFeishuSheetURL(sheetURL)
	if err != nil {
		return nil, err
	}

	accessToken, err := m.ensureAccessToken()
	if err != nil {
		return nil, err
	}

	spreadsheetToken := token
	if kind == "wiki" {
		var wikiResp struct {
			Data struct {
				Node struct {
					ObjToken string `json:"obj_token"`
					ObjType  string `json:"obj_type"`
				} `json:"node"`
			} `json:"data"`
		}
		if err := m.feishuJSON(
			http.MethodGet,
			"https://open.feishu.cn/open-apis/wiki/v2/spaces/get_node?token="+url.QueryEscape(token),
			accessToken,
			nil,
			&wikiResp,
		); err != nil {
			return nil, fmt.Errorf("解析飞书知识库节点失败: %w", err)
		}
		if wikiResp.Data.Node.ObjType != "sheet" {
			return nil, fmt.Errorf("该知识库文档类型为 %q，当前仅支持电子表格（sheet）", wikiResp.Data.Node.ObjType)
		}
		spreadsheetToken = wikiResp.Data.Node.ObjToken
	}

	// 查询工作表列表，取第一个工作表
	var sheetsResp struct {
		Data struct {
			Sheets []struct {
				SheetID        string `json:"sheet_id"`
				Title          string `json:"title"`
				GridProperties struct {
					ColumnCount int `json:"column_count"`
				} `json:"grid_properties"`
			} `json:"sheets"`
		} `json:"data"`
	}
	if err := m.feishuJSON(
		http.MethodGet,
		fmt.Sprintf("https://open.feishu.cn/open-apis/sheets/v3/spreadsheets/%s/sheets/query", spreadsheetToken),
		accessToken,
		nil,
		&sheetsResp,
	); err != nil {
		return nil, fmt.Errorf("获取飞书工作表失败: %w", err)
	}
	if len(sheetsResp.Data.Sheets) == 0 {
		return nil, fmt.Errorf("飞书表格中未找到任何工作表")
	}
	sheetID := sheetsResp.Data.Sheets[0].SheetID

	columnCount := sheetsResp.Data.Sheets[0].GridProperties.ColumnCount
	if columnCount <= 0 {
		return nil, fmt.Errorf("无法获取飞书工作表的列数")
	}
	lastCol := xlsxColLetter(columnCount - 1)

	var headerResp struct {
		Data struct {
			ValueRange struct {
				Values [][]any `json:"values"`
			} `json:"valueRange"`
		} `json:"data"`
	}
	if err := m.feishuJSON(
		http.MethodGet,
		fmt.Sprintf("https://open.feishu.cn/open-apis/sheets/v2/spreadsheets/%s/values/%s!A1:%s1?valueRenderOption=ToString",
			spreadsheetToken, sheetID, lastCol),
		accessToken,
		nil,
		&headerResp,
	); err != nil {
		return nil, fmt.Errorf("读取飞书表头失败: %w", err)
	}
	var header []any
	if len(headerResp.Data.ValueRange.Values) > 0 {
		header = headerResp.Data.ValueRange.Values[0]
	}
	columns, missing, err := matchFeishuColumns(header)
	if err != nil {
		return nil, err
	}

	var validItems []*ExportNoteItem
	var values [][]any
	for _, it := range items {
		if it.Status == "error" {
			continue
		}
		validItems = append(validItems, it)
		values = append(values, buildFeishuRow(it, columns, len(header)))
	}
	if len(values) == 0 {
		return nil, fmt.Errorf("没有可同步的成功记录")
	}

	var appendResp struct {
		Data struct {
			Updates struct {
				UpdatedRange string `json:"updatedRange"`
			} `json:"updates"`
		} `json:"data"`
	}
	if err := m.feishuJSON(
		http.MethodPost,
		fmt.Sprintf("https://open.feishu.cn/open-apis/sheets/v2/spreadsheets/%s/values_append?insertDataOption=INSERT_ROWS", spreadsheetToken),
		accessToken,
		map[string]any{
			"valueRange": map[string]any{
				"range":  sheetID + "!A:" + xlsxColLetter(len(header)-1),
				"values": values,
			},
		},
		&appendResp,
	); err != nil {
		return nil, fmt.Errorf("追加数据行到飞书表格失败: %w", err)
	}

	updatedRange := appendResp.Data.Updates.UpdatedRange
	startRow, err := ParseUpdatedStartRow(updatedRange)
	imagesUploaded := 0
	if err == nil && startRow > 0 {
		m.resizeForImages(spreadsheetToken, sheetID, accessToken, validItems, columns, startRow)
		for idx, it := range validItems {
			rowNum := startRow + idx
			for column, path := range map[string]string{
				feishuColCover:      it.coverPNGPath,
				feishuColScreenshot: it.screenshotPNGPath,
			} {
				col, ok := columns[column]
				if !ok || path == "" {
					continue
				}
				cell := fmt.Sprintf("%s%d", xlsxColLetter(col), rowNum)
				if err := m.uploadCellImage(spreadsheetToken, sheetID, cell, path, accessToken); err != nil {
					logrus.Warnf("feishu upload image %s failed: %v", cell, err)
				} else {
					imagesUploaded++
				}
			}
		}
	}

	return &FeishuSyncResult{
		SyncedRows:       len(validItems),
		ImagesUploaded:   imagesUploaded,
		SpreadsheetToken: spreadsheetToken,
		SheetID:          sheetID,
		UpdatedRange:     updatedRange,
		SheetURL:         sheetURL,
		MissingColumns:   missing,
	}, nil
}

// resizeForImages 调整新增行的行高和两个图片列的列宽，让插图与截图等高显示。
// 只影响外观，失败时不中断同步。
func (m *FeishuManager) resizeForImages(spreadsheetToken, sheetID, accessToken string, items []*ExportNoteItem, columns map[string]int, startRow int) {
	resize := func(dimension string, start, end, px int) {
		err := m.feishuJSON(
			http.MethodPut,
			fmt.Sprintf("https://open.feishu.cn/open-apis/sheets/v2/spreadsheets/%s/dimension_range", spreadsheetToken),
			accessToken,
			map[string]any{
				"dimension": map[string]any{
					"sheetId": sheetID, "majorDimension": dimension, "startIndex": start, "endIndex": end,
				},
				"dimensionProperties": map[string]any{"fixedSize": px},
			},
			nil,
		)
		if err != nil {
			logrus.Warnf("feishu resize %s %d-%d failed: %v", dimension, start, end, err)
		}
	}

	resize("ROWS", startRow, startRow+len(items)-1, exportRowPx)
	coverPx, screenshotPx := exportImageColumns(items)
	if col, ok := columns[feishuColCover]; ok {
		resize("COLUMNS", col+1, col+1, coverPx)
	}
	if col, ok := columns[feishuColScreenshot]; ok {
		resize("COLUMNS", col+1, col+1, screenshotPx)
	}
}

func (m *FeishuManager) uploadCellImage(spreadsheetToken, sheetID, cell, imgPath, accessToken string) error {
	data, err := os.ReadFile(imgPath)
	if err != nil {
		return err
	}
	b64 := base64.StdEncoding.EncodeToString(data)
	return m.feishuJSON(
		http.MethodPost,
		fmt.Sprintf("https://open.feishu.cn/open-apis/sheets/v2/spreadsheets/%s/values_image", spreadsheetToken),
		accessToken,
		map[string]any{
			"range": fmt.Sprintf("%s!%s:%s", sheetID, cell, cell),
			"image": b64,
			"name":  filepath.Base(imgPath),
		},
		nil,
	)
}

func buildFeishuCallbackURL(c *gin.Context) string {
	scheme := "http"
	if c.Request.TLS != nil || c.GetHeader("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	host := c.Request.Host
	if host == "" {
		host = "localhost:18060"
	}
	return fmt.Sprintf("%s://%s/api/v1/feishu/oauth/callback", scheme, host)
}

// ================ HTTP Handlers ================

func (s *AppServer) getFeishuConfigHandler(c *gin.Context) {
	respondSuccess(c, s.feishuManager.PublicConfig(buildFeishuCallbackURL(c)), "获取飞书配置成功")
}

func (s *AppServer) updateFeishuConfigHandler(c *gin.Context) {
	var req struct {
		AppID           string `json:"app_id"`
		AppSecret       string `json:"app_secret"`
		DefaultSheetURL string `json:"default_sheet_url"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		respondError(c, http.StatusBadRequest, "INVALID_REQUEST", "请求参数错误", err.Error())
		return
	}
	if err := s.feishuManager.UpdateConfig(req.AppID, req.AppSecret, req.DefaultSheetURL); err != nil {
		respondError(c, http.StatusInternalServerError, "SAVE_FEISHU_CONFIG_FAILED", "保存飞书配置失败", err.Error())
		return
	}
	respondSuccess(c, s.feishuManager.PublicConfig(buildFeishuCallbackURL(c)), "飞书配置已保存")
}

func (s *AppServer) getFeishuOAuthURLHandler(c *gin.Context) {
	authURL, err := s.feishuManager.BuildAuthorizeURL(buildFeishuCallbackURL(c))
	if err != nil {
		respondError(c, http.StatusBadRequest, "FEISHU_OAUTH_CONFIG_MISSING", err.Error(), nil)
		return
	}
	respondSuccess(c, map[string]string{
		"authorize_url": authURL,
		"callback_url":  buildFeishuCallbackURL(c),
	}, "生成飞书授权链接成功")
}

func (s *AppServer) feishuOAuthCallbackHandler(c *gin.Context) {
	code := c.Query("code")
	state := c.Query("state")
	if code == "" {
		c.Data(http.StatusBadRequest, "text/html; charset=utf-8", []byte(`<h3>飞书授权取消或缺少 code 参数</h3><p><a href="/">返回工作台</a></p>`))
		return
	}
	if err := s.feishuManager.HandleOAuthCallback(code, state, buildFeishuCallbackURL(c)); err != nil {
		c.Data(http.StatusBadRequest, "text/html; charset=utf-8",
			[]byte(fmt.Sprintf(`<h3>飞书授权失败</h3><p>%s</p><p><a href="/">返回工作台</a></p>`, xmlEscape(err.Error()))))
		return
	}
	c.Redirect(http.StatusFound, "/?feishu=connected")
}

func (s *AppServer) deleteFeishuAuthHandler(c *gin.Context) {
	if err := s.feishuManager.Disconnect(); err != nil {
		respondError(c, http.StatusInternalServerError, "FEISHU_DISCONNECT_FAILED", "断开飞书授权失败", err.Error())
		return
	}
	respondSuccess(c, s.feishuManager.PublicConfig(buildFeishuCallbackURL(c)), "已断开飞书授权")
}

func (s *AppServer) syncExportTaskToFeishuHandler(c *gin.Context) {
	id := c.Param("id")
	task, ok := s.exportManager.GetTask(id)
	if !ok {
		respondError(c, http.StatusNotFound, "TASK_NOT_FOUND", "采集任务不存在", nil)
		return
	}
	var req struct {
		SheetURL string `json:"sheet_url"`
	}
	_ = c.ShouldBindJSON(&req)

	res, err := s.feishuManager.SyncItemsToFeishu(task.Items, req.SheetURL)
	if err != nil {
		respondError(c, http.StatusBadRequest, "FEISHU_SYNC_FAILED", err.Error(), nil)
		return
	}
	respondSuccess(c, res, "已成功写入飞书表格")
}
