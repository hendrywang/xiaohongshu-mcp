import { useState } from 'react'
import { Download, Loader2, RefreshCw } from 'lucide-react'
import { isUpdating, UpdateControl } from '../hooks/useUpdate'

interface UpdateCardProps {
  update: UpdateControl
  onNotify: (type: 'success' | 'error' | 'info', msg: string) => void
}

export function UpdateCard({ update, onNotify }: UpdateCardProps) {
  const { status, check, apply } = update
  const [checking, setChecking] = useState(false)
  const [confirming, setConfirming] = useState(false)
  const [starting, setStarting] = useState(false)

  const handleCheck = async () => {
    setChecking(true)
    try {
      const next = await check()
      if (next.latest) setConfirming(true)
      else onNotify('success', '当前已是最新版本')
    } catch (e: any) {
      onNotify('error', e?.message || '检查更新失败')
    } finally {
      setChecking(false)
    }
  }

  const handleApply = async () => {
    setStarting(true)
    try {
      await apply()
      setConfirming(false)
    } catch (e: any) {
      onNotify('error', e?.message || '更新失败')
    } finally {
      setStarting(false)
    }
  }

  const updating = isUpdating(status)
  const progressText =
    status?.state === 'downloading'
      ? `正在下载 ${status.progress}%`
      : status?.state === 'waiting'
        ? '已下载，等待当前任务结束后安装...'
        : '正在重启，页面会自动刷新...'

  return (
    <div className="rounded-2xl bg-white border border-slate-200/90 p-6 shadow-xs space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="text-base font-semibold text-slate-900">版本更新</h2>
          <p className="text-xs text-slate-500 mt-0.5">
            当前版本 {status?.current || '-'}
            {status && !status.enabled && '，当前运行方式不支持自动更新'}
          </p>
        </div>
        {updating ? (
          <span className="inline-flex items-center gap-1.5 text-xs font-medium text-blue-700">
            <Loader2 className="h-3.5 w-3.5 animate-spin" />
            {progressText}
          </span>
        ) : status?.latest ? (
          <button
            onClick={() => setConfirming(true)}
            disabled={confirming}
            className="inline-flex items-center gap-1.5 rounded-xl bg-blue-600 px-4 py-2 text-xs font-medium text-white hover:bg-blue-700 disabled:opacity-45 cursor-pointer"
          >
            <Download className="h-3.5 w-3.5" />
            更新到 {status.latest}
          </button>
        ) : (
          <button
            onClick={handleCheck}
            disabled={checking || !status?.enabled}
            className="inline-flex items-center gap-1.5 rounded-xl border border-slate-200 bg-white px-4 py-2 text-xs font-medium text-slate-700 hover:bg-slate-50 disabled:opacity-45 disabled:cursor-not-allowed cursor-pointer"
          >
            <RefreshCw className={`h-3.5 w-3.5 ${checking ? 'animate-spin' : ''}`} />
            {checking ? '正在检查...' : '检查更新'}
          </button>
        )}
      </div>

      {!updating && status?.rolled_back && (
        <p className="text-xs text-amber-700">上次更新后程序无法启动，已自动退回当前版本。</p>
      )}
      {status?.state === 'failed' && <p className="text-xs text-rose-600">更新失败：{status.error}</p>}

      {!updating && confirming && status?.latest && (
        <div className="rounded-xl bg-blue-50 border border-blue-200 p-4 space-y-3 text-xs text-slate-700">
          <div className="text-sm font-semibold text-slate-900">确认更新到 {status.latest}？</div>
          {status.notes && <div className="whitespace-pre-line">{status.notes}</div>}
          <div>
            更新后程序会自动重启，登录和飞书配置会保留。采集任务列表会清空，请先下载需要的 Excel。
          </div>
          <div className="flex gap-2">
            <button
              onClick={handleApply}
              disabled={starting}
              className="rounded-xl bg-blue-600 px-4 py-2 font-medium text-white hover:bg-blue-700 disabled:opacity-45 cursor-pointer"
            >
              确认更新
            </button>
            <button
              onClick={() => setConfirming(false)}
              className="rounded-xl border border-slate-200 bg-white px-4 py-2 font-medium text-slate-600 hover:bg-slate-50 cursor-pointer"
            >
              稍后再说
            </button>
          </div>
        </div>
      )}
    </div>
  )
}
