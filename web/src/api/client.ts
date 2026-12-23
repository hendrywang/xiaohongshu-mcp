export interface ApiResponse<T> {
  success: boolean
  data: T
  message?: string
  error?: string
  code?: string
}

export interface LoginStatus {
  is_logged_in: boolean
  username?: string
  user_id?: string
}

export interface LoginQrcode {
  timeout: string
  is_logged_in: boolean
  img?: string
}

export interface FeishuConfig {
  app_id: string
  has_secret: boolean
  default_sheet_url: string
  connected: boolean
  user_name?: string
  expires_at?: string
  callback_url: string
}

export interface FeishuSyncResult {
  synced_rows: number
  images_uploaded: number
  spreadsheet_token: string
  sheet_id: string
  updated_range: string
  missing_columns?: string[]
  sheet_url: string
}

export interface ExportNoteItem {
  index: number
  wechat?: string
  original_url: string
  explore_url: string
  feed_id: string
  xsec_token: string
  status: 'pending' | 'running' | 'done' | 'error'
  error?: string
  title: string
  desc: string
  tags?: string[]
  cover_url?: string
  cover_asset?: string
  screenshot_asset?: string
  user_id: string
  nickname: string
  red_id: string
  ip_location: string
  liked_count: string
  collected_count: string
  comment_count: string
  shared_count: string
  total_interact: number
  indexed: boolean
  indexed_by?: string
  index_checked: boolean
}

export interface ExportTask {
  id: string
  status: 'queued' | 'running' | 'completed' | 'failed'
  stage: string
  total: number
  completed: number
  failed: number
  fetch_profile: boolean
  capture_screenshot: boolean
  check_index: boolean
  custom_index_keyword?: string
  excel_ready: boolean
  error?: string
  created_at: string
  updated_at: string
  items: ExportNoteItem[]
}

export interface TrackState {
  track_status: 'tracking' | 'ended' | 'stopped' | 'invalid'
  track_periods: number // 0 表示长期
  track_passed: number
}

export interface Customer {
  id: number
  wechat: string
  remark: string
  batch_count: number
  account_count: number
  note_count: number
  unavailable_count: number
  total_interact: number
  week_growth: number | null
  tracking_count: number
  track_periods: number | null
  last_submitted_at: number
}

export interface CustomerDetail extends Customer {
  aliases: string[]
  accounts: Array<{
    user_id: string
    red_id: string
    nickname: string
    ip_location: string
    note_count: number
  }>
  notes: Array<TrackState & {
    feed_id: string
    title: string
    desc: string
    nickname: string
    publish_time: number
    url: string
    cover_batch_id: string
    cover_asset: string
    indexed: boolean
    index_checked: boolean
    unavailable_reason: string
    checked_at: number
    liked_count: string
    collected_count: string
    comment_count: string
    shared_count: string
    total_interact: number
    week_growth: number | null
    other_customers: number
  }>
  batches: Array<{
    id: string
    status: string
    created_at: number
    link_count: number
    failed: number
  }>
}

export interface RefreshState {
  next_at: number
  resume_at?: number
  finish_at?: number
  next_count: number
  next_finish_at: number
  track_periods: number
  run: {
    kind: 'weekly' | 'manual'
    status: 'running' | 'paused' | 'blocked' | 'completed'
    error?: string
    started_at: number
    total: number
    done: number
    unavailable: number
    failed: number
  } | null
}

interface ReportSummary {
  notes: number
  tracked: number
  new_notes: number
  total: number
  growth: number | null
  unavailable: number
  not_updated: number
}

export interface WeeklyReport {
  week: string
  weeks: string[]
  overall: ReportSummary
  customers: Array<ReportSummary & { id: number; wechat: string; remark: string }>
  notes: Array<{
    wechat: string
    feed_id: string
    title: string
    url: string
    total: number
    final: boolean
    total_growth: number | null
  }>
}

export interface UpdateStatus {
  enabled: boolean
  current: string
  latest?: string
  notes?: string
  state: 'idle' | 'downloading' | 'waiting' | 'restarting' | 'failed'
  progress: number
  error?: string
  rolled_back: boolean
}

export interface NotificationItem {
  id: string
  type: string
  title: string
  time: number
  from: { user_id: string; nickname: string }
  comment_id?: string
  comment_text?: string
  liked: boolean
  feed_id?: string
  feed_title?: string
}

export interface FeedItem {
  id: string
  xsecToken: string
  modelType: string
  noteCard: {
    type: string
    displayTitle: string
    user: {
      userId: string
      nickname?: string
      nickName?: string
      avatar?: string
    }
    interactInfo: {
      liked?: boolean
      likedCount?: string
      collectedCount?: string
      commentCount?: string
      sharedCount?: string
    }
    cover?: {
      urlDefault?: string
      urlPre?: string
      url?: string
    }
  }
}

export interface FeedDetailData {
  note: {
    noteId: string
    xsecToken: string
    title: string
    desc: string
    type: string
    time: number
    ipLocation: string
    user: {
      userId: string
      nickname?: string
      nickName?: string
      avatar?: string
    }
    interactInfo: {
      liked: boolean
      likedCount: string
      collected: boolean
      collectedCount: string
      commentCount: string
      sharedCount: string
    }
    imageList?: Array<{
      urlDefault?: string
      urlPre?: string
    }>
  }
  comments: {
    list?: Array<{
      id: string
      content: string
      likeCount: string
      ipLocation?: string
      userInfo?: {
        userId: string
        nickname?: string
        nickName?: string
      }
    }>
  }
}

export interface UserProfileData {
  userBasicInfo: {
    nickname: string
    redId: string
    ipLocation: string
    desc: string
    images?: string
    imageb?: string
  }
  interactions: Array<{
    type: string
    name: string
    count: string
  }>
  feeds: FeedItem[]
}

const TOKEN_STORAGE_KEY = 'xhs_studio_auth_token'

export function getAuthToken(): string {
  return localStorage.getItem(TOKEN_STORAGE_KEY) || ''
}

export function setAuthToken(token: string) {
  if (token.trim()) {
    localStorage.setItem(TOKEN_STORAGE_KEY, token.trim())
  } else {
    localStorage.removeItem(TOKEN_STORAGE_KEY)
  }
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const headers = new Headers(init?.headers || {})
  if (!headers.has('Content-Type') && init?.body) {
    headers.set('Content-Type', 'application/json')
  }
  const token = getAuthToken()
  if (token) {
    headers.set('Authorization', `Bearer ${token}`)
  }

  const resp = await fetch(path, { ...init, headers })
  const payload = await resp.json().catch(() => null)
  if (!resp.ok) {
    const msg = payload?.error || payload?.message || `请求失败 (${resp.status})`
    throw new Error(msg)
  }
  if (payload && typeof payload === 'object' && 'data' in payload) {
    return payload.data as T
  }
  return payload as T
}

export function getExportAssetUrl(taskId: string, filename: string): string {
  return `/api/v1/export/tasks/${encodeURIComponent(taskId)}/assets/${encodeURIComponent(filename)}`
}

async function downloadFile(path: string, filename: string) {
  const headers = new Headers()
  const token = getAuthToken()
  if (token) {
    headers.set('Authorization', `Bearer ${token}`)
  }
  const resp = await fetch(path, { headers })
  if (!resp.ok) {
    throw new Error(`下载失败 (${resp.status})`)
  }
  const url = URL.createObjectURL(await resp.blob())
  const a = document.createElement('a')
  a.href = url
  a.download = filename
  document.body.appendChild(a)
  a.click()
  a.remove()
  URL.revokeObjectURL(url)
}

export const downloadExportExcel = (taskId: string) =>
  downloadFile(
    `/api/v1/export/tasks/${encodeURIComponent(taskId)}/download`,
    `xiaohongshu_notes_${taskId}.xlsx`,
  )

export const downloadWeeklyReport = (week: string) =>
  downloadFile(`/api/v1/reports/weekly/download?week=${week}`, `小红书周报_${week}.xlsx`)

export const api = {
  // 自动更新
  getUpdateStatus: () => request<UpdateStatus>('/api/v1/update'),
  checkUpdate: () => request<UpdateStatus>('/api/v1/update/check', { method: 'POST' }),
  applyUpdate: () => request<UpdateStatus>('/api/v1/update', { method: 'POST' }),

  // 登录
  checkLoginStatus: () => request<LoginStatus>('/api/v1/login/status'),
  getLoginSession: () =>
    request<{ status: 'waiting' | 'success' | 'ended' }>('/api/v1/login/session'),
  getLoginQrcode: () => request<LoginQrcode>('/api/v1/login/qrcode'),
  deleteCookies: () => request<{ message: string }>('/api/v1/login/cookies', { method: 'DELETE' }),

  // 批量采集导表
  createExportTask: (body: {
    raw_text: string
    fetch_profile: boolean
    capture_screenshot: boolean
    check_index: boolean
    custom_index_keyword?: string
  }) =>
    request<ExportTask>('/api/v1/export/tasks', {
      method: 'POST',
      body: JSON.stringify(body),
    }),
  listExportTasks: () => request<{ tasks: ExportTask[] }>('/api/v1/export/tasks'),
  getExportTask: (id: string) => request<ExportTask>(`/api/v1/export/tasks/${encodeURIComponent(id)}`),
  syncExportTaskToFeishu: (id: string, sheet_url?: string) =>
    request<FeishuSyncResult>(`/api/v1/export/tasks/${encodeURIComponent(id)}/sync-feishu`, {
      method: 'POST',
      body: JSON.stringify({ sheet_url }),
    }),

  // 用户管理
  listCustomers: () => request<{ customers: Customer[] }>('/api/v1/customers'),
  getCustomer: (id: number) => request<CustomerDetail>(`/api/v1/customers/${id}`),
  updateCustomer: (id: number, body: { wechat?: string; remark?: string }) =>
    request<CustomerDetail>(`/api/v1/customers/${id}`, { method: 'POST', body: JSON.stringify(body) }),
  mergeCustomer: (id: number, target_id: number) =>
    request<{ id: number }>(`/api/v1/customers/${id}/merge`, {
      method: 'POST',
      body: JSON.stringify({ target_id }),
    }),
  deleteCustomer: (id: number) =>
    request<{ id: number }>(`/api/v1/customers/${id}`, { method: 'DELETE' }),

  // 跟踪周期
  setDefaultPeriods: (track_periods: number) =>
    request<RefreshState>('/api/v1/tracking/settings', {
      method: 'POST',
      body: JSON.stringify({ track_periods }),
    }),
  setCustomerPeriods: (id: number, periods: number | null) =>
    request<CustomerDetail>(`/api/v1/customers/${id}/tracking`, {
      method: 'POST',
      body: JSON.stringify({ periods }),
    }),
  updateNoteTracking: (feedId: string, body: { stop: true } | { periods: number }) =>
    request(`/api/v1/notes/${encodeURIComponent(feedId)}/tracking`, {
      method: 'POST',
      body: JSON.stringify(body),
    }),

  // 每周刷新与周报
  getRefresh: () => request<RefreshState>('/api/v1/refresh'),
  controlRefresh: (action: 'start' | 'pause' | 'resume') =>
    request<RefreshState>(`/api/v1/refresh/${action}`, { method: 'POST' }),
  getWeeklyReport: (week = '') =>
    request<WeeklyReport>(`/api/v1/reports/weekly${week && `?week=${week}`}`),

  // 飞书 OAuth 与表格配置
  getFeishuConfig: () => request<FeishuConfig>('/api/v1/feishu/config'),
  updateFeishuConfig: (body: {
    app_id?: string
    app_secret?: string
    default_sheet_url?: string
  }) =>
    request<FeishuConfig>('/api/v1/feishu/config', {
      method: 'POST',
      body: JSON.stringify(body),
    }),
  getFeishuOAuthUrl: () =>
    request<{ authorize_url: string; callback_url: string }>('/api/v1/feishu/oauth/url'),
  disconnectFeishu: () =>
    request<FeishuConfig>('/api/v1/feishu/auth', { method: 'DELETE' }),

  // 搜索与笔记
  listFeeds: () => request<{ feeds: FeedItem[]; count: number }>('/api/v1/feeds/list'),
  searchFeeds: (keyword: string, filters?: Record<string, string>) =>
    request<{ feeds: FeedItem[]; count: number }>('/api/v1/feeds/search', {
      method: 'POST',
      body: JSON.stringify({ keyword, filters }),
    }),
  getFeedDetail: (feed_id: string, xsec_token: string, load_all_comments = false) =>
    request<{ data: FeedDetailData }>('/api/v1/feeds/detail', {
      method: 'POST',
      body: JSON.stringify({ feed_id, xsec_token, load_all_comments }),
    }),
  likeFeed: (feed_id: string, xsec_token: string, unlike = false) =>
    request('/api/v1/feeds/like', {
      method: 'POST',
      body: JSON.stringify({ feed_id, xsec_token, unlike }),
    }),
  favoriteFeed: (feed_id: string, xsec_token: string, unfavorite = false) =>
    request('/api/v1/feeds/favorite', {
      method: 'POST',
      body: JSON.stringify({ feed_id, xsec_token, unfavorite }),
    }),
  postComment: (feed_id: string, xsec_token: string, content: string) =>
    request('/api/v1/feeds/comment', {
      method: 'POST',
      body: JSON.stringify({ feed_id, xsec_token, content }),
    }),
  getUserProfile: (user_id: string, xsec_token: string) =>
    request<{ data: UserProfileData }>('/api/v1/user/profile', {
      method: 'POST',
      body: JSON.stringify({ user_id, xsec_token }),
    }),

  // 发布
  publishContent: (body: Record<string, unknown>) =>
    request('/api/v1/publish', { method: 'POST', body: JSON.stringify(body) }),
  publishVideo: (body: Record<string, unknown>) =>
    request('/api/v1/publish_video', { method: 'POST', body: JSON.stringify(body) }),

  // 消息通知
  getUnreadCount: () => request<{ data: Record<string, number> }>('/api/v1/notifications/unread'),
  listNotifications: (tab = 'mentions', limit = 20) =>
    request<{ data: { items: NotificationItem[] | null } }>('/api/v1/notifications/list', {
      method: 'POST',
      body: JSON.stringify({ tab, limit }),
    }),
  replyNotification: (comment_id: string, content: string) =>
    request('/api/v1/notifications/reply', {
      method: 'POST',
      body: JSON.stringify({ comment_id, content }),
    }),
  likeNotification: (comment_id: string, unlike = false) =>
    request('/api/v1/notifications/like', {
      method: 'POST',
      body: JSON.stringify({ comment_id, unlike }),
    }),

  // 创作者数据看板
  getCreatorStats: (days = 7) => request<any>(`/api/v1/creator/stats?days=${days}`),
  getNoteStats: (noteId: string) =>
    request<any>(`/api/v1/creator/note-stats?note_id=${encodeURIComponent(noteId)}`),
}
