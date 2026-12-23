import { useState } from 'react'
import { BarChart3, Loader2, RefreshCw } from 'lucide-react'
import { api } from '../api/client'

interface AnalyticsPageProps {
  onNotify: (type: 'success' | 'error' | 'info', msg: string) => void
}

export function AnalyticsPage({ onNotify }: AnalyticsPageProps) {
  const [days, setDays] = useState<7 | 30>(7)
  const [loading, setLoading] = useState(false)
  const [stats, setStats] = useState<any>(null)

  const loadStats = async (d = days) => {
    setLoading(true)
    try {
      const res = await api.getCreatorStats(d)
      setStats(res)
      onNotify('success', `已拉取近 ${d} 天创作者数据`)
    } catch (e: any) {
      onNotify('error', e?.message || '获取数据看板失败')
    } finally {
      setLoading(false)
    }
  }

  const overviewEntries = stats?.overview ? Object.entries(stats.overview) : []
  const notes: any[] = stats?.notes || []

  return (
    <div className="space-y-6">
      <div className="rounded-2xl bg-white border border-slate-200/90 px-6 py-4 shadow-xs flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="text-base font-semibold text-slate-900">创作者中心数据看板</h2>
          <p className="text-xs text-slate-500 mt-0.5">
            获取当前登录账号的曝光、观看、互动、涨粉与近期笔记表现（需已登录创作者中心）
          </p>
        </div>
        <div className="flex items-center gap-2.5">
          <div className="inline-flex rounded-xl bg-slate-100 p-1 text-xs font-medium">
            {[7, 30].map((d) => (
              <button
                key={d}
                onClick={() => setDays(d as 7 | 30)}
                className={`rounded-lg px-3 py-1 transition cursor-pointer ${
                  days === d ? 'bg-white text-slate-900 shadow-xs' : 'text-slate-500'
                }`}
              >
                近 {d} 天
              </button>
            ))}
          </div>
          <button
            onClick={() => loadStats(days)}
            disabled={loading}
            className="inline-flex items-center gap-1.5 rounded-xl bg-[#FF2442] px-4 py-2 text-xs font-medium text-white hover:bg-[#E61E3B] disabled:opacity-50 cursor-pointer"
          >
            {loading ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <RefreshCw className="h-3.5 w-3.5" />}
            拉取最新数据
          </button>
        </div>
      </div>

      {!stats ? (
        <div className="rounded-2xl bg-white border border-dashed border-slate-200 py-16 text-center text-slate-400">
          <BarChart3 className="h-10 w-10 mx-auto mb-2 opacity-35" />
          <p className="text-sm">点击右上角「拉取最新数据」加载创作者数据看板</p>
        </div>
      ) : (
        <>
          {overviewEntries.length > 0 && (
            <div className="grid grid-cols-2 sm:grid-cols-3 lg:grid-cols-5 gap-4">
              {overviewEntries.map(([k, v]) => (
                <div
                  key={k}
                  className="rounded-2xl bg-white border border-slate-200/90 p-4 shadow-xs"
                >
                  <div className="text-xs text-slate-500">{k}</div>
                  <div className="mt-1.5 text-2xl font-semibold text-slate-900 tabular-nums">
                    {String(v)}
                  </div>
                </div>
              ))}
            </div>
          )}

          {notes.length > 0 && (
            <div className="rounded-2xl bg-white border border-slate-200/90 shadow-xs overflow-hidden">
              <div className="px-6 py-4 border-b border-slate-100 text-sm font-semibold text-slate-900">
                近期笔记表现（共 {notes.length} 篇）
              </div>
              <div className="overflow-x-auto">
                <table className="w-full text-left text-xs border-collapse">
                  <thead>
                    <tr className="bg-slate-50 border-b border-slate-200 text-slate-600">
                      <th className="py-3 px-4">笔记标题</th>
                      <th className="py-3 px-4">发布时间</th>
                      <th className="py-3 px-3 text-right">曝光</th>
                      <th className="py-3 px-3 text-right">观看</th>
                      <th className="py-3 px-3 text-right">点赞</th>
                      <th className="py-3 px-3 text-right">评论</th>
                      <th className="py-3 px-3 text-right">收藏</th>
                      <th className="py-3 px-3 text-right">涨粉</th>
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-slate-100 tabular-nums">
                    {notes.map((n) => (
                      <tr key={n.note_id} className="hover:bg-slate-50/60">
                        <td className="py-3 px-4 font-medium text-slate-900 max-w-[260px] truncate">
                          {n.title || n.note_id}
                        </td>
                        <td className="py-3 px-4 text-slate-500">{n.post_time}</td>
                        <td className="py-3 px-3 text-right">{n['曝光'] ?? '-'}</td>
                        <td className="py-3 px-3 text-right">{n['观看'] ?? '-'}</td>
                        <td className="py-3 px-3 text-right">{n['点赞'] ?? '-'}</td>
                        <td className="py-3 px-3 text-right">{n['评论'] ?? '-'}</td>
                        <td className="py-3 px-3 text-right">{n['收藏'] ?? '-'}</td>
                        <td className="py-3 px-3 text-right">{n['涨粉'] ?? '-'}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </div>
          )}
        </>
      )}
    </div>
  )
}
