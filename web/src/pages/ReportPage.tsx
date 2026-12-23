import { useEffect, useRef, useState } from 'react'
import { AlertCircle, Download, Loader2, Pause, Play, RefreshCw } from 'lucide-react'
import { api, downloadWeeklyReport, RefreshState, WeeklyReport } from '../api/client'
import { Growth, GROWTH_HINT } from '../components/Growth'
import { DefaultPeriods } from '../components/Tracking'

interface ReportPageProps {
  onNotify: (type: 'success' | 'error' | 'info', msg: string) => void
}

function formatDateTime(ms: number): string {
  return new Date(ms).toLocaleString('zh-CN', {
    month: 'numeric',
    day: 'numeric',
    weekday: 'short',
    hour: '2-digit',
    minute: '2-digit',
    hour12: false,
  })
}

export function ReportPage({ onNotify }: ReportPageProps) {
  const [report, setReport] = useState<WeeklyReport | null>(null)
  const [week, setWeek] = useState('')
  const [error, setError] = useState('')
  const [downloading, setDownloading] = useState(false)

  const load = async () => {
    try {
      setReport(await api.getWeeklyReport(week))
      setError('')
    } catch (e: any) {
      setError(e?.message || '获取周报失败')
    }
  }

  useEffect(() => {
    load()
  }, [week])

  const download = async () => {
    setDownloading(true)
    try {
      await downloadWeeklyReport(report!.week)
      onNotify('success', '周报已开始下载')
    } catch (e: any) {
      onNotify('error', e?.message || '下载周报失败')
    } finally {
      setDownloading(false)
    }
  }

  return (
    <div className="space-y-6">
      <RefreshCard onFinished={load} onNotify={onNotify} />

      <div className="rounded-2xl bg-white border border-slate-200/90 shadow-xs overflow-hidden">
        <div className="px-6 py-4 border-b border-slate-100 flex flex-wrap items-center justify-between gap-3">
          <div>
            <h2 className="text-base font-semibold text-slate-900">周报</h2>
            <p className="text-xs text-slate-500 mt-0.5">以周四统一刷新的数据为准，与上周四对比；周四 18:00 之后提交的笔记计入下一周</p>
          </div>
          <div className="flex items-center gap-2.5">
            <select
              value={report?.week || ''}
              onChange={(e) => setWeek(e.target.value)}
              disabled={!report}
              aria-label="选择周"
              className="rounded-lg border border-slate-200 bg-white px-3 py-2 text-xs text-slate-700 focus:border-[#FF2442] focus:outline-none"
            >
              {report?.weeks.map((w) => (
                <option key={w} value={w}>
                  {w}（周四）
                </option>
              ))}
            </select>
            <button
              onClick={download}
              disabled={!report || report.notes.length === 0 || downloading}
              className="inline-flex items-center gap-2 rounded-xl bg-emerald-600 px-4 py-2 text-xs font-medium text-white hover:bg-emerald-700 disabled:bg-slate-200 disabled:text-slate-400 disabled:cursor-not-allowed transition cursor-pointer"
            >
              {downloading ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <Download className="h-3.5 w-3.5" />}
              下载 Excel
            </button>
          </div>
        </div>

        {error ? (
          <p className="py-16 text-center text-sm text-rose-600">
            {error}
            <button onClick={load} className="ml-3 underline cursor-pointer">
              重试
            </button>
          </p>
        ) : !report ? (
          <div className="py-16 flex justify-center text-slate-400">
            <Loader2 className="h-5 w-5 animate-spin" />
          </div>
        ) : report.customers.length === 0 ? (
          <p className="py-16 text-center text-sm text-slate-400">这一周还没有数据。周四 18:00 之后提交的笔记会计入下一周</p>
        ) : (
          <>
            {report.overall.not_updated > 0 && (
              <div className="mx-6 mt-4 flex items-start gap-2.5 rounded-xl bg-amber-50 border border-amber-200 px-4 py-3 text-xs text-amber-800">
                <AlertCircle className="h-4 w-4 shrink-0" />
                有 {report.overall.not_updated} 篇笔记还没有这一周的数据，下面的总互动沿用之前的数值，周增量不含这些笔记。
              </div>
            )}
            <div className="overflow-x-auto">
              <table className="w-full text-left border-collapse mt-2">
                <thead>
                  <tr className="border-b border-slate-200 text-xs font-semibold text-slate-600 whitespace-nowrap">
                    <th className="py-3 px-6">微信号</th>
                    <th className="py-3 px-4 text-right">累计笔记</th>
                    <th className="py-3 px-4 text-right">跟踪中</th>
                    <th className="py-3 px-4 text-right" title="上周四之后才首次提交的笔记">
                      本周新增
                    </th>
                    <th className="py-3 px-4 text-right">总互动</th>
                    <th className="py-3 px-4 text-right" title={GROWTH_HINT}>
                      周增量
                    </th>
                    <th className="py-3 px-4 text-right">失效</th>
                    <th className="py-3 px-6 text-right">未更新</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-slate-100 text-xs text-slate-700 tabular-nums">
                  {report.customers.map((c) => (
                    <tr key={c.id} className="hover:bg-slate-50/60 transition">
                      <td className="py-3 px-6">
                        <div className="text-sm font-medium text-slate-900">{c.wechat}</div>
                        {c.remark && <div className="text-slate-400 mt-0.5">{c.remark}</div>}
                      </td>
                      <SummaryCells summary={c} />
                    </tr>
                  ))}
                </tbody>
                <tfoot className="border-t-2 border-slate-200 bg-slate-50/80 text-xs font-semibold text-slate-900 tabular-nums">
                  <tr>
                    <td className="py-3 px-6" title="多个微信号提交过的同一笔记只计一次">
                      合计（笔记去重）
                    </td>
                    <SummaryCells summary={report.overall} />
                  </tr>
                </tfoot>
              </table>
            </div>
            <FinalNotes notes={report.notes.filter((n) => n.final)} />
          </>
        )}
      </div>
    </div>
  )
}

function FinalNotes({ notes }: { notes: WeeklyReport['notes'] }) {
  if (notes.length === 0) return null
  return (
    <div className="border-t border-slate-200">
      <h3 className="px-6 pt-4 pb-2 text-sm font-semibold text-slate-900">
        本周结束跟踪
        <span className="ml-2 text-xs font-normal text-slate-400 tabular-nums">{notes.length}</span>
      </h3>
      <ul className="divide-y divide-slate-100 text-xs text-slate-700 tabular-nums max-h-80 overflow-y-auto">
        {notes.map((n) => (
          <li key={`${n.wechat}-${n.feed_id}`} className="px-6 py-2.5 flex items-center justify-between gap-4">
            <div className="min-w-0">
              <a href={n.url} target="_blank" rel="noreferrer" className="block truncate font-medium text-slate-900 hover:text-[#FF2442]">
                {n.title || '无标题'}
              </a>
              <span className="text-slate-400">{n.wechat}</span>
            </div>
            <span className="shrink-0">
              最终 {n.total.toLocaleString()}，跟踪期增长 <Growth value={n.total_growth} />
            </span>
          </li>
        ))}
      </ul>
      <p className="px-6 py-3 text-xs text-slate-400">需要继续跟踪的，到「用户管理」的用户详情里重新跟踪</p>
    </div>
  )
}

function SummaryCells({ summary: s }: { summary: WeeklyReport['overall'] }) {
  return (
    <>
      <td className="py-3 px-4 text-right">{s.notes}</td>
      <td className="py-3 px-4 text-right">{s.tracked}</td>
      <td className="py-3 px-4 text-right">{s.new_notes}</td>
      <td className="py-3 px-4 text-right font-semibold text-slate-900">{s.total.toLocaleString()}</td>
      <td className="py-3 px-4 text-right">
        <Growth value={s.growth} />
      </td>
      <td className={`py-3 px-4 text-right ${s.unavailable ? 'text-rose-600' : 'text-slate-300'}`}>{s.unavailable}</td>
      <td className={`py-3 px-6 text-right ${s.not_updated ? 'text-amber-700' : 'text-slate-300'}`}>{s.not_updated}</td>
    </>
  )
}

const RUN_LABEL: Record<string, string> = {
  running: '正在刷新',
  paused: '已暂停',
  blocked: '已中止，处理后可继续',
  completed: '已完成',
}

function RefreshCard({ onFinished, onNotify }: ReportPageProps & { onFinished: () => void }) {
  const [state, setState] = useState<RefreshState | null>(null)
  const [busy, setBusy] = useState(false)
  const wasRunning = useRef(false)
  const finished = useRef(onFinished)
  finished.current = onFinished

  const apply = (next: RefreshState) => {
    const running = next.run?.status === 'running'
    if (wasRunning.current && !running) finished.current()
    wasRunning.current = running
    setState(next)
  }

  useEffect(() => {
    let cancelled = false
    const poll = () =>
      api
        .getRefresh()
        .then((s) => !cancelled && apply(s))
        .catch(() => {})
    poll()
    const timer = window.setInterval(poll, 5000)
    return () => {
      cancelled = true
      window.clearInterval(timer)
    }
  }, [])

  const control = async (action: 'start' | 'pause' | 'resume') => {
    setBusy(true)
    try {
      apply(await api.controlRefresh(action))
    } catch (e: any) {
      onNotify('error', e?.message || '操作失败')
    } finally {
      setBusy(false)
    }
  }

  const run = state?.run
  const processed = run ? run.done + run.unavailable + run.failed : 0
  const running = run?.status === 'running'
  // 超过 10 小时即跨过周五凌晨 4 点的停止时间
  const late = !!state && state.next_finish_at - state.next_at > 10 * 3600_000
  const resumable =
    run && (run.status === 'paused' || run.status === 'blocked' || (run.status === 'completed' && run.failed > 0))

  return (
    <div className="rounded-2xl bg-white border border-slate-200/90 shadow-xs px-6 py-5">
      <div className="flex flex-wrap items-start justify-between gap-4">
        <div>
          <h2 className="text-base font-semibold text-slate-900">每周四 18:00 统一刷新</h2>
          <p className="text-xs text-slate-500 mt-0.5">
            {state && `下次：${formatDateTime(state.next_at)}。`}
            到点时程序需要开着，错过会在下次打开时补上
          </p>
          <p className="text-xs text-slate-500 mt-0.5">
            为避免触发小红书限制，会随机间隔、分批休息，凌晨 4 点到 8 点暂停；遇到安全验证立即停止
          </p>
        </div>
        <div className="flex items-center gap-2">
          {running ? (
            <RefreshButton icon={Pause} label="暂停" onClick={() => control('pause')} disabled={busy} />
          ) : (
            <>
              {resumable && (
                <RefreshButton
                  icon={Play}
                  label={run.status === 'completed' ? '重试失败项' : '继续'}
                  onClick={() => control('resume')}
                  disabled={busy}
                  primary
                />
              )}
              <RefreshButton icon={RefreshCw} label="立即刷新全部" onClick={() => control('start')} disabled={busy} />
            </>
          )}
        </div>
      </div>

      {state && (
        <div className="mt-4 pt-4 border-t border-slate-100 space-y-2 text-xs text-slate-600 tabular-nums">
          <DefaultPeriods
            value={state.track_periods}
            onSave={async (periods) => {
              try {
                apply(await api.setDefaultPeriods(periods))
                finished.current()
                onNotify('success', '默认期数已保存')
              } catch (e: any) {
                onNotify('error', e?.message || '保存失败')
              }
            }}
          />
          {state.next_count > 0 && (
            <p>
              下次预计刷新 {state.next_count.toLocaleString()} 条，约 {formatDateTime(state.next_finish_at)} 完成
            </p>
          )}
          {late && (
            <p className="flex items-start gap-1.5 text-amber-800">
              <AlertCircle className="h-3.5 w-3.5 shrink-0 mt-px" />
              一晚刷不完，剩余的会从周五早上 8 点继续。如果影响周五汇报，可以减少跟踪期数，或停掉不重要的笔记
            </p>
          )}
        </div>
      )}

      {run && (
        <div className="mt-4 pt-4 border-t border-slate-100 space-y-2 text-xs text-slate-600 tabular-nums">
          <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
            <span className="font-medium text-slate-900">
              {run.kind === 'weekly' ? '每周刷新' : '手动刷新'} · {RUN_LABEL[run.status] || run.status}
            </span>
            <span className="text-slate-400">{formatDateTime(run.started_at)} 开始</span>
            <span>
              {processed} / {run.total}
            </span>
            {running && !!state?.finish_at && <span>预计 {formatDateTime(state.finish_at)} 完成</span>}
            {running && (state?.resume_at || 0) > Date.now() + 60_000 && (
              <span className="text-slate-400">休息中，{formatDateTime(state!.resume_at!)} 继续</span>
            )}
            {run.unavailable > 0 && <span className="text-rose-600">失效 {run.unavailable}</span>}
            {run.failed > 0 && <span className="text-amber-700">失败 {run.failed}</span>}
          </div>
          <div className="h-2 rounded-full bg-slate-100 overflow-hidden">
            <div
              className={`h-full rounded-full transition-all duration-500 ${
                run.status === 'completed' ? 'bg-emerald-500' : run.status === 'blocked' ? 'bg-rose-500' : 'bg-[#FF2442]'
              }`}
              style={{ width: `${run.total ? (processed / run.total) * 100 : 100}%` }}
            />
          </div>
          {run.error && <p className="text-rose-600 leading-relaxed">{run.error}</p>}
        </div>
      )}
    </div>
  )
}

function RefreshButton({
  icon: Icon,
  label,
  primary,
  ...props
}: { icon: any; label: string; primary?: boolean; onClick: () => void; disabled: boolean }) {
  return (
    <button
      {...props}
      className={`inline-flex items-center gap-1.5 rounded-xl px-4 py-2 text-xs font-medium transition disabled:opacity-50 cursor-pointer ${
        primary
          ? 'bg-[#FF2442] text-white hover:bg-[#E61E3B]'
          : 'border border-slate-200 text-slate-700 hover:bg-slate-50'
      }`}
    >
      <Icon className="h-3.5 w-3.5" />
      {label}
    </button>
  )
}
