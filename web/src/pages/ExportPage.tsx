import { useEffect, useMemo, useState } from 'react'
import {
  AlertCircle,
  CheckCircle2,
  Clock,
  CloudUpload,
  Download,
  ExternalLink,
  FileSpreadsheet,
  Image as ImageIcon,
  Loader2,
  Play,
  Sparkles,
  Trash2,
  X,
} from 'lucide-react'
import {
  api,
  downloadExportExcel,
  ExportTask,
  FeishuConfig,
  getExportAssetUrl,
} from '../api/client'

const LINK_REGEX =
  /https?:\/\/(?:xhslink\.com\/[^\s\u4e00-\u9fff]+|(?:www\.)?xiaohongshu\.com\/(?:explore|discovery\/item)\/[^\s\u4e00-\u9fff]+)/g

interface ParsedLinkEntry {
  index: number
  url: string
  wechat: string
}

function extractLinkEntriesClient(raw: string): ParsedLinkEntry[] {
  const seen = new Set<string>()
  const out: ParsedLinkEntry[] = []
  let currentWechat = ''

  for (const line of raw.split('\n')) {
    const trimmed = line.trim()
    if (!trimmed) continue
    const matches = trimmed.match(LINK_REGEX) || []
    if (matches.length === 0) {
      currentWechat = trimmed
      continue
    }
    for (const m of matches) {
      const clean = m.replace(/[.,;!?)'"】》」，。！？）]+$/, '')
      if (clean && !seen.has(clean)) {
        seen.add(clean)
        out.push({
          index: out.length + 1,
          url: clean,
          wechat: currentWechat,
        })
      }
    }
  }
  return out
}

// 任务记录会跨天保留，需要带上日期
function taskTimeLabel(createdAt: string): string {
  return new Date(createdAt).toLocaleString('zh-CN', {
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    hour12: false,
  })
}

interface ExportPageProps {
  initialText?: string
  onConsumeInitialText?: () => void
  onOpenSettings?: () => void
  onNotify: (type: 'success' | 'error' | 'info', msg: string) => void
}

export function ExportPage({
  initialText,
  onConsumeInitialText,
  onOpenSettings,
  onNotify,
}: ExportPageProps) {
  const [rawText, setRawText] = useState('')
  const [fetchProfile, setFetchProfile] = useState(true)
  const [captureScreenshot, setCaptureScreenshot] = useState(true)
  const [checkIndex, setCheckIndex] = useState(true)
  const [customKeyword, setCustomKeyword] = useState('')
  const [submitting, setSubmitting] = useState(false)

  const [tasks, setTasks] = useState<ExportTask[]>([])
  const [activeTaskId, setActiveTaskId] = useState<string>('')
  const [activeTask, setActiveTask] = useState<ExportTask | null>(null)
  const [lightboxUrl, setLightboxUrl] = useState<string>('')

  const [feishuCfg, setFeishuCfg] = useState<FeishuConfig | null>(null)
  const [feishuSheetUrl, setFeishuSheetUrl] = useState('')
  const [syncingFeishu, setSyncingFeishu] = useState(false)

  useEffect(() => {
    if (initialText) {
      setRawText((prev) => (prev ? `${prev}\n${initialText}` : initialText))
      onConsumeInitialText?.()
    }
  }, [initialText])

  const detectedEntries = useMemo(() => extractLinkEntriesClient(rawText), [rawText])
  const wechatSummary = useMemo(() => {
    const map = new Map<string, number>()
    for (const e of detectedEntries) {
      if (e.wechat) {
        map.set(e.wechat, (map.get(e.wechat) || 0) + 1)
      }
    }
    return Array.from(map.entries())
  }, [detectedEntries])
  const uniqueWechatCount = wechatSummary.length
  const missingWechatEntries = useMemo(
    () => detectedEntries.filter((e) => !e.wechat),
    [detectedEntries],
  )

  const refreshTaskList = async () => {
    try {
      const res = await api.listExportTasks()
      const list = res.tasks || []
      setTasks(list)
      if (!activeTaskId && list.length > 0) {
        setActiveTaskId(list[0].id)
        setActiveTask(list[0])
      }
    } catch {
      // 忽略初次加载错误
    }
  }

  useEffect(() => {
    refreshTaskList()
    api
      .getFeishuConfig()
      .then((cfg) => {
        setFeishuCfg(cfg)
        if (cfg.default_sheet_url) setFeishuSheetUrl(cfg.default_sheet_url)
      })
      .catch(() => {})
  }, [])

  // 轮询当前选中任务状态
  useEffect(() => {
    if (!activeTaskId) return
    let cancelled = false

    const poll = async () => {
      try {
        const t = await api.getExportTask(activeTaskId)
        if (!cancelled) {
          setActiveTask(t)
          setTasks((prev) => {
            const idx = prev.findIndex((x) => x.id === t.id)
            if (idx === -1) return [t, ...prev]
            const next = [...prev]
            next[idx] = t
            return next
          })
        }
      } catch {
        // ignore
      }
    }

    poll()
    const timer = window.setInterval(() => {
      if (activeTask && (activeTask.status === 'completed' || activeTask.status === 'failed')) {
        return
      }
      poll()
    }, 2000)

    return () => {
      cancelled = true
      window.clearInterval(timer)
    }
  }, [activeTaskId, activeTask?.status])

  const handleStart = async () => {
    if (detectedEntries.length === 0) {
      onNotify('error', '请先粘贴包含小红书链接的文本')
      return
    }
    if (missingWechatEntries.length > 0) {
      onNotify(
        'error',
        `有 ${missingWechatEntries.length} 条链接缺少微信号（第 ${missingWechatEntries.map((e) => e.index).join('、')} 条），请补充后再开始采集`,
      )
      return
    }
    setSubmitting(true)
    try {
      const created = await api.createExportTask({
        raw_text: rawText,
        fetch_profile: fetchProfile,
        capture_screenshot: captureScreenshot,
        check_index: checkIndex,
        custom_index_keyword: customKeyword.trim() || undefined,
      })
      setActiveTaskId(created.id)
      setActiveTask(created)
      setTasks((prev) => [created, ...prev])
      onNotify('success', `已创建采集任务（共 ${created.total} 条链接），正在后台串行执行`)
    } catch (e: any) {
      onNotify('error', e?.message || '创建任务失败')
    } finally {
      setSubmitting(false)
    }
  }

  const handleDownload = async (taskId: string) => {
    try {
      await downloadExportExcel(taskId)
      onNotify('success', 'Excel 文件已开始下载')
    } catch (e: any) {
      onNotify('error', e?.message || '下载 Excel 失败')
    }
  }

  const handleSyncFeishu = async (taskId: string) => {
    if (!feishuCfg?.connected) {
      onNotify('info', '请先在「账号与设置」中完成飞书 OAuth 授权')
      onOpenSettings?.()
      return
    }
    setSyncingFeishu(true)
    try {
      const res = await api.syncExportTaskToFeishu(taskId, feishuSheetUrl.trim())
      onNotify(
        'success',
        `已写入飞书表格：追加 ${res.synced_rows} 行，上传 ${res.images_uploaded} 张图片` +
          (res.missing_columns?.length ? `；表格没有这些列，已跳过：${res.missing_columns.join('、')}` : ''),
      )
    } catch (e: any) {
      onNotify('error', e?.message || '写入飞书表格失败')
    } finally {
      setSyncingFeishu(false)
    }
  }

  const progressPercent = useMemo(() => {
    if (!activeTask || activeTask.total === 0) return 0
    if (activeTask.status === 'completed') return 100
    const processed = activeTask.items.filter(
      (i) => i.status === 'done' || i.status === 'error' || Boolean(i.title || i.desc),
    ).length
    return Math.min(95, Math.round((processed / activeTask.total) * 100))
  }, [activeTask])

  return (
    <div className="space-y-6">
      {/* 顶部输入卡片 */}
      <div className="rounded-2xl bg-white border border-slate-200/90 shadow-xs overflow-hidden">
        <div className="px-6 py-4 border-b border-slate-100 flex flex-wrap items-center justify-between gap-3">
          <div>
            <h2 className="text-base font-semibold text-slate-900 flex items-center gap-2">
              <FileSpreadsheet className="h-4.5 w-4.5 text-[#FF2442]" />
              批量链接采集与 Excel 导出
            </h2>
            <p className="text-xs text-slate-500 mt-0.5">
              直接粘贴小红书分享口令、xhslink 短链或笔记详情链接，自动提取并串行抓取标题、文案、插图、账号信息、截图、收录与互动数
            </p>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            {detectedEntries.length > 0 && (
              <>
                <span className="inline-flex items-center gap-1.5 rounded-full bg-emerald-50 border border-emerald-200 px-3 py-1 text-xs font-medium text-emerald-700 tabular-nums">
                  <Sparkles className="h-3.5 w-3.5" />
                  已识别 {detectedEntries.length} 条有效链接
                </span>
                <span
                  className={`inline-flex items-center gap-1.5 rounded-full px-3 py-1 text-xs font-medium tabular-nums border ${
                    missingWechatEntries.length > 0
                      ? 'bg-rose-50 border-rose-200 text-rose-700'
                      : 'bg-sky-50 border-sky-200 text-sky-700'
                  }`}
                >
                  已识别 {uniqueWechatCount} 个微信号
                </span>
              </>
            )}
            {rawText && (
              <button
                onClick={() => setRawText('')}
                className="inline-flex items-center gap-1 rounded-lg px-2.5 py-1.5 text-xs text-slate-500 hover:bg-slate-100 hover:text-slate-700 transition"
              >
                <Trash2 className="h-3.5 w-3.5" />
                清空
              </button>
            )}
          </div>
        </div>

        <div className="p-6 space-y-4">
          <textarea
            value={rawText}
            onChange={(e) => setRawText(e.target.value)}
            rows={10}
            placeholder={
              '直接把「微信号 + 分享文本」整段粘进来即可，非链接行会自动识别为下一条笔记的微信，例如：\n冷雨夜\n大一会计生，要不要提前跟着学初会？ https://xhslink.com/o/3U7ePlqSpHk 去【小红书】逛逛...\nisssssy\n官方教材和奇兵买哪个？ https://xhslink.com/o/599G0d95CGg 复制这段话...'
            }
            className="w-full rounded-xl border border-slate-200 bg-slate-50/60 px-4 py-3 text-sm text-slate-800 placeholder:text-slate-400 focus:border-[#FF2442] focus:bg-white focus:outline-none focus:ring-4 focus:ring-[#FF2442]/10 transition resize-y"
          />

          {missingWechatEntries.length > 0 && (
            <div className="flex items-start gap-2.5 rounded-xl bg-rose-50 border border-rose-200 px-4 py-3 text-xs text-rose-700">
              <AlertCircle className="h-4 w-4 shrink-0 mt-0.5 text-rose-500" />
              <div>
                <span className="font-semibold">
                  检测到 {missingWechatEntries.length} 条链接未匹配到微信号
                </span>
                （第 {missingWechatEntries.map((e) => e.index).join('、')} 条链接）。请在对应链接上方单独一行填写微信号后再开始采集。
              </div>
            </div>
          )}

          {missingWechatEntries.length === 0 && wechatSummary.length > 0 && (
            <div className="flex flex-wrap items-center gap-1.5 text-xs text-slate-600">
              <span className="text-slate-400">归属预览：</span>
              {wechatSummary.map(([wx, cnt]) => (
                <span
                  key={wx}
                  className="inline-flex items-center gap-1 rounded-md bg-slate-100 border border-slate-200/80 px-2 py-0.5 text-xs text-slate-700"
                >
                  <span className="font-medium">{wx}</span>
                  <span className="text-slate-400 tabular-nums">×{cnt}</span>
                </span>
              ))}
            </div>
          )}

          {/* 采集选项与操作栏 */}
          <div className="flex flex-wrap items-center justify-between gap-4 pt-1">
            <div className="flex flex-wrap items-center gap-3">
              <label className="inline-flex items-center gap-2 text-xs font-medium text-slate-700 cursor-pointer select-none bg-slate-50 border border-slate-200 rounded-lg px-3 py-2 hover:bg-slate-100/70 transition">
                <input
                  type="checkbox"
                  checked={fetchProfile}
                  onChange={(e) => setFetchProfile(e.target.checked)}
                  className="accent-[#FF2442] rounded"
                />
                抓取小红书号 / IP属地
              </label>

              <label className="inline-flex items-center gap-2 text-xs font-medium text-slate-700 cursor-pointer select-none bg-slate-50 border border-slate-200 rounded-lg px-3 py-2 hover:bg-slate-100/70 transition">
                <input
                  type="checkbox"
                  checked={captureScreenshot}
                  onChange={(e) => setCaptureScreenshot(e.target.checked)}
                  className="accent-[#FF2442] rounded"
                />
                自动截取详情页截图
              </label>

              <label className="inline-flex items-center gap-2 text-xs font-medium text-slate-700 cursor-pointer select-none bg-slate-50 border border-slate-200 rounded-lg px-3 py-2 hover:bg-slate-100/70 transition">
                <input
                  type="checkbox"
                  checked={checkIndex}
                  onChange={(e) => setCheckIndex(e.target.checked)}
                  className="accent-[#FF2442] rounded"
                />
                检测搜索收录
              </label>

              {checkIndex && (
                <input
                  type="text"
                  value={customKeyword}
                  onChange={(e) => setCustomKeyword(e.target.value)}
                  placeholder="可选：指定收录检测关键词/Tag"
                  className="rounded-lg border border-slate-200 bg-white px-3 py-1.5 text-xs text-slate-700 placeholder:text-slate-400 focus:border-[#FF2442] focus:outline-none w-52"
                />
              )}
            </div>

            <button
              onClick={handleStart}
              disabled={submitting || detectedEntries.length === 0 || missingWechatEntries.length > 0}
              className="inline-flex items-center gap-2 rounded-xl bg-[#FF2442] px-5 py-2.5 text-sm font-medium text-white shadow-sm hover:bg-[#E61E3B] disabled:opacity-45 disabled:cursor-not-allowed transition cursor-pointer"
            >
              {submitting ? (
                <Loader2 className="h-4 w-4 animate-spin" />
              ) : (
                <Play className="h-4 w-4 fill-current" />
              )}
              开始批量采集
            </button>
          </div>
        </div>
      </div>

      {/* 历史任务切换条 */}
      {tasks.length > 0 && (
        <div className="flex items-center gap-2 overflow-x-auto pb-1">
          <span className="text-xs font-medium text-slate-500 shrink-0 mr-1">任务记录：</span>
          {tasks.map((t) => {
            const active = t.id === activeTaskId
            return (
              <button
                key={t.id}
                onClick={() => {
                  setActiveTaskId(t.id)
                  setActiveTask(t)
                }}
                className={`shrink-0 inline-flex items-center gap-2 rounded-lg px-3 py-1.5 text-xs font-medium border transition cursor-pointer ${
                  active
                    ? 'bg-slate-900 text-white border-slate-900'
                    : 'bg-white text-slate-600 border-slate-200 hover:bg-slate-50'
                }`}
              >
                {t.status === 'running' || t.status === 'queued' ? (
                  <Loader2 className="h-3.5 w-3.5 animate-spin text-[#FF2442]" />
                ) : t.status === 'completed' ? (
                  <CheckCircle2 className="h-3.5 w-3.5 text-emerald-500" />
                ) : (
                  <AlertCircle className="h-3.5 w-3.5 text-rose-500" />
                )}
                <span className="tabular-nums">{taskTimeLabel(t.created_at)}</span>
                <span className="opacity-75 tabular-nums">({t.total}条)</span>
              </button>
            )
          })}
        </div>
      )}

      {/* 当前任务进度与结果表 */}
      {activeTask && (
        <div className="rounded-2xl bg-white border border-slate-200/90 shadow-xs overflow-hidden">
          <div className="px-6 py-4 border-b border-slate-100 flex flex-wrap items-center justify-between gap-4">
            <div className="space-y-1 flex-1 min-w-[260px]">
              <div className="flex items-center gap-2.5">
                <span className="text-sm font-semibold text-slate-900">
                  任务 {activeTask.id}
                </span>
                <StatusBadge status={activeTask.status} />
                <span className="text-xs text-slate-500">{activeTask.stage}</span>
              </div>
              <div className="w-full max-w-md h-2 rounded-full bg-slate-100 overflow-hidden">
                <div
                  className={`h-full transition-all duration-500 rounded-full ${
                    activeTask.status === 'failed'
                      ? 'bg-rose-500'
                      : activeTask.status === 'completed'
                        ? 'bg-emerald-500'
                        : 'bg-[#FF2442]'
                  }`}
                  style={{ width: `${progressPercent}%` }}
                />
              </div>
              {activeTask.error && (
                <p className="text-xs text-rose-600 pt-1">{activeTask.error}</p>
              )}
            </div>

            <div className="flex flex-wrap items-center gap-3">
              <div className="text-right text-xs text-slate-500 tabular-nums">
                <div>
                  成功 <span className="font-semibold text-emerald-600">{activeTask.completed}</span> /{' '}
                  {activeTask.total}
                </div>
                {activeTask.failed > 0 && (
                  <div className="text-rose-500">失败 {activeTask.failed}</div>
                )}
              </div>
              <button
                onClick={() => handleDownload(activeTask.id)}
                disabled={!activeTask.excel_ready}
                className="inline-flex items-center gap-2 rounded-xl bg-emerald-600 px-4 py-2.5 text-sm font-medium text-white shadow-xs hover:bg-emerald-700 disabled:bg-slate-200 disabled:text-slate-400 disabled:cursor-not-allowed transition cursor-pointer"
              >
                <Download className="h-4 w-4" />
                下载 Excel
              </button>
              <button
                onClick={() => handleSyncFeishu(activeTask.id)}
                disabled={activeTask.status !== 'completed' || syncingFeishu}
                className="inline-flex items-center gap-2 rounded-xl bg-[#3370FF] px-4 py-2.5 text-sm font-medium text-white shadow-xs hover:bg-[#245BDB] disabled:bg-slate-200 disabled:text-slate-400 disabled:cursor-not-allowed transition cursor-pointer"
              >
                {syncingFeishu ? (
                  <Loader2 className="h-4 w-4 animate-spin" />
                ) : (
                  <CloudUpload className="h-4 w-4" />
                )}
                {feishuCfg?.connected ? '写入飞书表格' : '连接并写入飞书'}
              </button>
            </div>
          </div>

          {/* 飞书目标表格快捷栏 */}
          <div className="px-6 py-2.5 bg-slate-50/70 border-b border-slate-100 flex flex-wrap items-center gap-2.5 text-xs">
            <span className="font-medium text-slate-600 shrink-0">目标飞书表格：</span>
            <input
              type="text"
              value={feishuSheetUrl}
              onChange={(e) => setFeishuSheetUrl(e.target.value)}
              className="flex-1 min-w-[260px] rounded-lg border border-slate-200 bg-white px-2.5 py-1 text-xs font-mono text-slate-700 focus:border-[#3370FF] focus:outline-none"
            />
            <a
              href={feishuSheetUrl || undefined}
              target="_blank"
              rel="noreferrer"
              className="inline-flex items-center gap-1 text-[#3370FF] hover:underline shrink-0"
            >
              打开表格 <ExternalLink className="h-3 w-3" />
            </a>
            {feishuCfg?.connected ? (
              <span className="text-emerald-600 shrink-0">
                · 已授权{feishuCfg.user_name ? `(${feishuCfg.user_name})` : ''}
              </span>
            ) : (
              <button
                onClick={onOpenSettings}
                className="text-amber-600 hover:underline shrink-0 cursor-pointer"
              >
                · 未授权，点此配置飞书 OAuth
              </button>
            )}
          </div>

          {/* 结果预览表格 */}
          <div className="overflow-x-auto">
            <table className="w-full text-left border-collapse">
              <thead>
                <tr className="bg-slate-50/80 border-b border-slate-200 text-xs font-semibold text-slate-600">
                  <th className="py-3 px-4 w-10 text-center">#</th>
                  <th className="py-3 px-4 min-w-[180px]">标题</th>
                  <th className="py-3 px-4 min-w-[240px]">文案</th>
                  <th className="py-3 px-3 w-24 text-center">插图</th>
                  <th className="py-3 px-3 w-24 text-center">微信</th>
                  <th className="py-3 px-4 min-w-[170px]">账号信息</th>
                  <th className="py-3 px-3 w-28 text-center">截图</th>
                  <th className="py-3 px-3 w-20 text-center">收录</th>
                  <th className="py-3 px-3 w-24 text-center">互动数据</th>
                  <th className="py-3 px-3 w-20 text-center">链接</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-slate-100 text-xs text-slate-700">
                {activeTask.items.map((item) => (
                  <tr key={item.index} className="hover:bg-slate-50/60 transition align-middle">
                    <td className="py-3 px-4 text-center font-medium text-slate-400 tabular-nums">
                      {item.index}
                    </td>
                    <td className="py-3 px-4">
                      {item.status === 'error' ? (
                        <span className="text-rose-600">{item.error || '抓取失败'}</span>
                      ) : item.title ? (
                        <div className="font-medium text-slate-900 line-clamp-3">{item.title}</div>
                      ) : item.status === 'pending' || item.status === 'running' ? (
                        <span className="inline-flex items-center gap-1.5 text-slate-400">
                          <Loader2 className="h-3.5 w-3.5 animate-spin" />
                          {item.status === 'running' ? '采集中...' : '排队中'}
                        </span>
                      ) : (
                        <span className="text-slate-400 italic">无标题</span>
                      )}
                    </td>
                    <td className="py-3 px-4">
                      <div className="text-slate-600 whitespace-pre-line line-clamp-4 leading-relaxed">
                        {item.desc || '-'}
                      </div>
                    </td>
                    <td className="py-3 px-3 text-center">
                      {item.cover_asset ? (
                        <img
                          src={getExportAssetUrl(activeTask.id, item.cover_asset)}
                          alt="插图"
                          onClick={() =>
                            setLightboxUrl(getExportAssetUrl(activeTask.id, item.cover_asset!))
                          }
                          className="h-16 w-16 mx-auto rounded-lg object-cover border border-slate-200 cursor-zoom-in hover:opacity-90 transition"
                        />
                      ) : (
                        <div className="h-16 w-16 mx-auto rounded-lg bg-slate-100 flex items-center justify-center text-slate-300">
                          <ImageIcon className="h-5 w-5" />
                        </div>
                      )}
                    </td>
                    <td className="py-3 px-3 text-center font-medium text-slate-800">
                      {item.wechat || <span className="text-slate-300">-</span>}
                    </td>
                    <td className="py-3 px-4">
                      {item.nickname || item.red_id ? (
                        <div className="space-y-0.5">
                          <div className="font-medium text-slate-900">{item.nickname}</div>
                          {item.red_id && (
                            <div className="text-slate-500 tabular-nums">小红书号: {item.red_id}</div>
                          )}
                          {item.ip_location && (
                            <div className="text-slate-400">IP属地: {item.ip_location}</div>
                          )}
                        </div>
                      ) : (
                        <span className="text-slate-400">-</span>
                      )}
                    </td>
                    <td className="py-3 px-3 text-center">
                      {item.screenshot_asset ? (
                        <img
                          src={getExportAssetUrl(activeTask.id, item.screenshot_asset)}
                          alt="截图"
                          onClick={() =>
                            setLightboxUrl(
                              getExportAssetUrl(activeTask.id, item.screenshot_asset!),
                            )
                          }
                          className="h-16 w-24 mx-auto rounded-lg object-cover border border-slate-200 cursor-zoom-in hover:opacity-90 transition"
                        />
                      ) : (
                        <span className="text-slate-300">-</span>
                      )}
                    </td>
                    <td className="py-3 px-3 text-center">
                      {item.status === 'done' ? (
                        item.indexed ? (
                          <span
                            title={item.indexed_by}
                            className="inline-flex items-center rounded-full bg-emerald-50 border border-emerald-200 px-2.5 py-0.5 text-xs font-medium text-emerald-700"
                          >
                            是
                          </span>
                        ) : !item.index_checked ? (
                          <span
                            title="未开启收录检测，或检测时搜索失败"
                            className="inline-flex items-center rounded-full bg-amber-50 px-2.5 py-0.5 text-xs font-medium text-amber-700"
                          >
                            未检测
                          </span>
                        ) : (
                          <span className="inline-flex items-center rounded-full bg-slate-100 px-2.5 py-0.5 text-xs font-medium text-slate-500">
                            否
                          </span>
                        )
                      ) : (
                        <span className="text-slate-300">-</span>
                      )}
                    </td>
                    <td className="py-3 px-3 text-center">
                      <div
                        className="font-semibold text-slate-900 tabular-nums text-sm"
                        title={`赞 ${item.liked_count || 0} · 藏 ${item.collected_count || 0} · 评 ${item.comment_count || 0} · 转 ${item.shared_count || 0}`}
                      >
                        {item.total_interact}
                      </div>
                      <div className="text-[11px] text-slate-400 tabular-nums">
                        赞{item.liked_count || 0} 评{item.comment_count || 0}
                      </div>
                    </td>
                    <td className="py-3 px-3 text-center">
                      <a
                        href={item.explore_url || item.original_url}
                        target="_blank"
                        rel="noreferrer"
                        className="inline-flex items-center gap-1 text-[#FF2442] hover:underline font-medium"
                      >
                        打开
                        <ExternalLink className="h-3 w-3" />
                      </a>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </div>
      )}

      {/* 大图灯箱 */}
      {lightboxUrl && (
        <div
          onClick={() => setLightboxUrl('')}
          className="fixed inset-0 z-50 flex items-center justify-center bg-slate-950/75 p-6 backdrop-blur-xs"
        >
          <button
            onClick={() => setLightboxUrl('')}
            className="absolute top-5 right-5 rounded-full bg-white/15 p-2 text-white hover:bg-white/25"
          >
            <X className="h-5 w-5" />
          </button>
          <img
            src={lightboxUrl}
            alt="大图预览"
            onClick={(e) => e.stopPropagation()}
            className="max-h-[88vh] max-w-[90vw] rounded-xl shadow-2xl object-contain bg-white"
          />
        </div>
      )}
    </div>
  )
}

function StatusBadge({ status }: { status: ExportTask['status'] }) {
  if (status === 'completed') {
    return (
      <span className="inline-flex items-center gap-1 rounded-full bg-emerald-50 border border-emerald-200 px-2.5 py-0.5 text-xs font-medium text-emerald-700">
        <CheckCircle2 className="h-3 w-3" />
        已完成
      </span>
    )
  }
  if (status === 'failed') {
    return (
      <span className="inline-flex items-center gap-1 rounded-full bg-rose-50 border border-rose-200 px-2.5 py-0.5 text-xs font-medium text-rose-700">
        <AlertCircle className="h-3 w-3" />
        失败
      </span>
    )
  }
  if (status === 'running') {
    return (
      <span className="inline-flex items-center gap-1 rounded-full bg-[#FF2442]/10 border border-[#FF2442]/20 px-2.5 py-0.5 text-xs font-medium text-[#FF2442]">
        <Loader2 className="h-3 w-3 animate-spin" />
        采集中
      </span>
    )
  }
  return (
    <span className="inline-flex items-center gap-1 rounded-full bg-slate-100 px-2.5 py-0.5 text-xs font-medium text-slate-600">
      <Clock className="h-3 w-3" />
      排队中
    </span>
  )
}
