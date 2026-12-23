import { useEffect, useMemo, useState } from 'react'
import {
  ArrowLeft,
  Check,
  ExternalLink,
  Image as ImageIcon,
  Loader2,
  Pencil,
  RefreshCw,
  Search,
  Users,
  X,
} from 'lucide-react'
import { api, Customer, CustomerDetail, getExportAssetUrl } from '../api/client'
import { CustomerActions } from '../components/CustomerActions'
import { Growth, GROWTH_HINT } from '../components/Growth'
import { CustomerPeriods, NoteTracking } from '../components/Tracking'

interface CustomersPageProps {
  onNotify: (type: 'success' | 'error' | 'info', msg: string) => void
}

type SortKey = 'last_submitted_at' | 'total_interact' | 'note_count'

const SORT_OPTIONS: Array<{ key: SortKey; label: string }> = [
  { key: 'last_submitted_at', label: '最近提交' },
  { key: 'total_interact', label: '互动最高' },
  { key: 'note_count', label: '笔记最多' },
]

const BATCH_STATUS: Record<string, string> = {
  queued: '排队中',
  running: '采集中',
  completed: '已完成',
  failed: '失败',
}

function formatTime(ms: number, withTime = true): string {
  if (!ms) return '-'
  const d = new Date(ms)
  const pad = (n: number) => String(n).padStart(2, '0')
  const date = `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`
  return withTime ? `${date} ${pad(d.getHours())}:${pad(d.getMinutes())}` : date
}

export function CustomersPage({ onNotify }: CustomersPageProps) {
  const [customers, setCustomers] = useState<Customer[] | null>(null)
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(false)
  const [keyword, setKeyword] = useState('')
  const [sort, setSort] = useState<SortKey>('last_submitted_at')
  const [selectedId, setSelectedId] = useState<number | null>(null)

  const load = async () => {
    setLoading(true)
    setError('')
    try {
      setCustomers((await api.listCustomers()).customers)
    } catch (e: any) {
      setError(e?.message || '获取用户列表失败')
    } finally {
      setLoading(false)
    }
  }

  // 从详情返回时重新加载，备注等修改能立即反映到列表
  useEffect(() => {
    if (selectedId === null) load()
  }, [selectedId])

  const visible = useMemo(() => {
    const q = keyword.trim().toLowerCase()
    return (customers || [])
      .filter((c) => !q || `${c.wechat}\n${c.remark}`.toLowerCase().includes(q))
      .sort((a, b) => b[sort] - a[sort])
  }, [customers, keyword, sort])

  if (selectedId !== null) {
    return (
      <CustomerDetailView
        id={selectedId}
        onOpen={setSelectedId}
        onBack={() => setSelectedId(null)}
        onNotify={onNotify}
      />
    )
  }

  return (
    <div className="rounded-2xl bg-white border border-slate-200/90 shadow-xs overflow-hidden">
      <div className="px-6 py-4 border-b border-slate-100 flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="text-base font-semibold text-slate-900">
            全部用户
            {customers && (
              <span className="ml-2 text-xs font-normal text-slate-400 tabular-nums">
                {customers.length} 个微信号
              </span>
            )}
          </h2>
          <p className="text-xs text-slate-500 mt-0.5">批量采集的链接会按微信号自动归并到这里</p>
        </div>
        <div className="flex flex-wrap items-center gap-2.5">
          <div className="relative">
            <Search className="h-3.5 w-3.5 absolute left-3 top-1/2 -translate-y-1/2 text-slate-400" />
            <input
              value={keyword}
              onChange={(e) => setKeyword(e.target.value)}
              placeholder="搜索微信号或备注"
              aria-label="搜索微信号或备注"
              className="rounded-lg border border-slate-200 bg-white pl-8 pr-3 py-1.5 text-xs text-slate-700 placeholder:text-slate-400 focus:border-[#FF2442] focus:outline-none w-52"
            />
          </div>
          <div className="inline-flex rounded-xl bg-slate-100 p-1 text-xs font-medium">
            {SORT_OPTIONS.map((o) => (
              <button
                key={o.key}
                onClick={() => setSort(o.key)}
                className={`rounded-lg px-3 py-1 transition cursor-pointer ${
                  sort === o.key ? 'bg-white text-slate-900 shadow-xs' : 'text-slate-500'
                }`}
              >
                {o.label}
              </button>
            ))}
          </div>
          <button
            onClick={load}
            disabled={loading}
            title="重新加载列表"
            className="rounded-lg p-2 text-slate-400 hover:bg-slate-100 hover:text-slate-600 transition cursor-pointer"
          >
            <RefreshCw className={`h-4 w-4 ${loading ? 'animate-spin' : ''}`} />
          </button>
        </div>
      </div>

      {error ? (
        <LoadError message={error} onRetry={load} />
      ) : !customers ? (
        <Loading />
      ) : visible.length === 0 ? (
        <div className="py-16 text-center text-slate-400">
          <Users className="h-10 w-10 mx-auto mb-2 opacity-35" />
          <p className="text-sm">
            {customers.length === 0
              ? '还没有用户，先到「批量采集导表」采集一批链接'
              : '没有匹配的用户'}
          </p>
        </div>
      ) : (
        <div className="overflow-x-auto">
          <table className="w-full text-left border-collapse">
            <thead>
              <tr className="bg-slate-50/80 border-b border-slate-200 text-xs font-semibold text-slate-600 whitespace-nowrap">
                <th className="py-3 px-6">微信号</th>
                <th className="py-3 px-4 text-right">小红书账号</th>
                <th className="py-3 px-4 text-right">笔记</th>
                <th className="py-3 px-4 text-right">跟踪中</th>
                <th className="py-3 px-4 text-right">总互动</th>
                <th className="py-3 px-4 text-right" title={GROWTH_HINT}>
                  周增量
                </th>
                <th className="py-3 px-4 text-right">失效</th>
                <th className="py-3 px-4 text-right">批次</th>
                <th className="py-3 px-6 text-right">最近提交</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-slate-100 text-xs text-slate-700 tabular-nums">
              {visible.map((c) => (
                <tr
                  key={c.id}
                  onClick={() => setSelectedId(c.id)}
                  className="hover:bg-slate-50/60 transition cursor-pointer"
                >
                  <td className="py-3 px-6">
                    <button className="text-sm font-medium text-slate-900 hover:text-[#FF2442] cursor-pointer text-left">
                      {c.wechat}
                    </button>
                    {c.remark && <div className="text-slate-400 mt-0.5 line-clamp-1">{c.remark}</div>}
                  </td>
                  <td className="py-3 px-4 text-right">{c.account_count}</td>
                  <td className="py-3 px-4 text-right">{c.note_count}</td>
                  <td className="py-3 px-4 text-right">{c.tracking_count}</td>
                  <td className="py-3 px-4 text-right font-semibold text-slate-900">
                    {c.total_interact.toLocaleString()}
                  </td>
                  <td className="py-3 px-4 text-right">
                    <Growth value={c.week_growth} />
                  </td>
                  <td className={`py-3 px-4 text-right ${c.unavailable_count ? 'text-rose-600' : 'text-slate-300'}`}>
                    {c.unavailable_count}
                  </td>
                  <td className="py-3 px-4 text-right">{c.batch_count}</td>
                  <td className="py-3 px-6 text-right text-slate-500 whitespace-nowrap">
                    {formatTime(c.last_submitted_at)}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </div>
  )
}

function CustomerDetailView({
  id,
  onOpen,
  onBack,
  onNotify,
}: CustomersPageProps & { id: number; onOpen: (id: number) => void; onBack: () => void }) {
  const [detail, setDetail] = useState<CustomerDetail | null>(null)
  const [error, setError] = useState('')

  const load = async () => {
    setError('')
    try {
      setDetail(await api.getCustomer(id))
    } catch (e: any) {
      setError(e?.message || '获取用户详情失败')
    }
  }

  useEffect(() => {
    load()
  }, [id])

  return (
    <div className="space-y-6">
      <button
        onClick={onBack}
        className="inline-flex items-center gap-1.5 text-xs font-medium text-slate-500 hover:text-slate-900 cursor-pointer"
      >
        <ArrowLeft className="h-3.5 w-3.5" />
        返回用户列表
      </button>

      {error ? (
        <LoadError message={error} onRetry={load} />
      ) : !detail ? (
        <Loading />
      ) : (
        <>
          <div className="rounded-2xl bg-white border border-slate-200/90 shadow-xs px-6 py-5 space-y-5">
            <div className="flex flex-wrap items-start justify-between gap-4">
              <div>
                <h2 className="text-lg font-semibold text-slate-900">{detail.wechat}</h2>
                {detail.aliases.length > 0 && (
                  <p className="text-xs text-slate-400 mt-0.5">曾用：{detail.aliases.join('、')}</p>
                )}
                <RemarkEditor
                  value={detail.remark}
                  onSave={async (remark) => {
                    try {
                      setDetail(await api.updateCustomer(id, { remark }))
                      onNotify('success', '备注已保存')
                      return true
                    } catch (e: any) {
                      onNotify('error', e?.message || '保存备注失败')
                      return false
                    }
                  }}
                />
              </div>
              <CustomerActions
                customer={detail}
                onRenamed={setDetail}
                onMerged={onOpen}
                onDeleted={onBack}
                onNotify={onNotify}
              />
            </div>
            <CustomerPeriods
              value={detail.track_periods}
              onChange={async (periods) => {
                try {
                  setDetail(await api.setCustomerPeriods(id, periods))
                  onNotify('success', '跟踪期数已保存')
                } catch (e: any) {
                  onNotify('error', e?.message || '保存跟踪期数失败')
                }
              }}
            />
            <dl className="grid grid-cols-2 sm:grid-cols-5 gap-4 tabular-nums">
              <Stat label="笔记">{detail.note_count}</Stat>
              <Stat label="跟踪中">{detail.tracking_count}</Stat>
              <Stat label="总互动">{detail.total_interact.toLocaleString()}</Stat>
              <Stat label="周增量" hint={GROWTH_HINT}>
                <Growth value={detail.week_growth} />
              </Stat>
              <Stat label="失效笔记">{detail.unavailable_count}</Stat>
            </dl>
          </div>

          <div className="grid lg:grid-cols-2 gap-6">
            <Section title="小红书账号" count={detail.accounts.length}>
              {detail.accounts.map((a) => (
                <li key={a.user_id} className="px-6 py-3 flex items-center justify-between gap-3">
                  <div className="min-w-0">
                    <div className="font-medium text-slate-900 truncate">{a.nickname || a.user_id}</div>
                    <div className="text-slate-400 mt-0.5">
                      {[a.red_id && `小红书号 ${a.red_id}`, a.ip_location].filter(Boolean).join(' · ') ||
                        '未抓取主页信息'}
                    </div>
                  </div>
                  <span className="shrink-0 text-slate-500">{a.note_count} 篇</span>
                </li>
              ))}
            </Section>
            <Section title="采集批次" count={detail.batches.length}>
              {detail.batches.map((b) => (
                <li key={b.id} className="px-6 py-3 flex items-center justify-between gap-3">
                  <div>
                    <div className="font-medium text-slate-900">{formatTime(b.created_at)}</div>
                    <div className="text-slate-400 mt-0.5">{BATCH_STATUS[b.status] || b.status}</div>
                  </div>
                  <span className="shrink-0 text-slate-500">
                    {b.link_count} 条链接
                    {b.failed > 0 && <span className="text-rose-600">，{b.failed} 条失败</span>}
                  </span>
                </li>
              ))}
            </Section>
          </div>

          <NotesTable detail={detail} onChanged={load} onNotify={onNotify} />
        </>
      )}
    </div>
  )
}

function NotesTable({
  detail,
  onChanged,
  onNotify,
}: CustomersPageProps & { detail: CustomerDetail; onChanged: () => void }) {
  return (
    <div className="rounded-2xl bg-white border border-slate-200/90 shadow-xs overflow-hidden">
      <h3 className="px-6 py-4 border-b border-slate-100 text-sm font-semibold text-slate-900">
        全部笔记
      </h3>
      {detail.notes.length === 0 ? (
        <p className="py-10 text-center text-sm text-slate-400">还没有成功采集到笔记</p>
      ) : (
        <div className="overflow-x-auto">
          <table className="w-full text-left border-collapse">
            <thead>
              <tr className="bg-slate-50/80 border-b border-slate-200 text-xs font-semibold text-slate-600 whitespace-nowrap">
                <th className="py-3 px-6 min-w-[280px]">笔记</th>
                <th className="py-3 px-4">跟踪</th>
                <th className="py-3 px-4">发布时间</th>
                <th className="py-3 px-4 text-right">赞</th>
                <th className="py-3 px-4 text-right">藏</th>
                <th className="py-3 px-4 text-right">评</th>
                <th className="py-3 px-4 text-right">转</th>
                <th className="py-3 px-4 text-right">总互动</th>
                <th className="py-3 px-4 text-right" title={GROWTH_HINT}>
                  周增量
                </th>
                <th className="py-3 px-4 text-center">收录</th>
                <th className="py-3 px-6">最近采集</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-slate-100 text-xs text-slate-700 tabular-nums">
              {detail.notes.map((n) => (
                <tr key={n.feed_id} className="hover:bg-slate-50/60 transition">
                  <td className="py-3 px-6">
                    <div className="flex items-center gap-3">
                      {n.cover_asset ? (
                        <img
                          src={getExportAssetUrl(n.cover_batch_id, n.cover_asset)}
                          alt=""
                          loading="lazy"
                          className="h-12 w-12 shrink-0 rounded-lg object-cover border border-slate-200"
                        />
                      ) : (
                        <div className="h-12 w-12 shrink-0 rounded-lg bg-slate-100 flex items-center justify-center text-slate-300">
                          <ImageIcon className="h-4 w-4" />
                        </div>
                      )}
                      <div className="min-w-0">
                        <a
                          href={n.url}
                          target="_blank"
                          rel="noreferrer"
                          className="font-medium text-slate-900 hover:text-[#FF2442] line-clamp-2"
                        >
                          {n.title || n.desc.slice(0, 40) || '无标题'}
                          <ExternalLink className="inline h-3 w-3 ml-1 text-slate-300" />
                        </a>
                        <div className="text-slate-400 mt-0.5">
                          {n.nickname}
                          {n.other_customers > 0 && (
                            <span className="text-amber-700">
                              {n.nickname && ' · '}另有 {n.other_customers} 个微信号也提交过
                            </span>
                          )}
                        </div>
                        {n.unavailable_reason && (
                          <div className="text-rose-600 mt-0.5">{n.unavailable_reason}</div>
                        )}
                      </div>
                    </div>
                  </td>
                  <td className="py-3 px-4 whitespace-nowrap">
                    <NoteTracking feedId={n.feed_id} state={n} onChanged={onChanged} onNotify={onNotify} />
                  </td>
                  <td className="py-3 px-4 whitespace-nowrap text-slate-500">
                    {formatTime(n.publish_time, false)}
                  </td>
                  <td className="py-3 px-4 text-right whitespace-nowrap">{n.liked_count || '-'}</td>
                  <td className="py-3 px-4 text-right whitespace-nowrap">{n.collected_count || '-'}</td>
                  <td className="py-3 px-4 text-right whitespace-nowrap">{n.comment_count || '-'}</td>
                  <td className="py-3 px-4 text-right whitespace-nowrap">{n.shared_count || '-'}</td>
                  <td className="py-3 px-4 text-right font-semibold text-slate-900">
                    {n.total_interact.toLocaleString()}
                  </td>
                  <td className="py-3 px-4 text-right">
                    <Growth value={n.week_growth} />
                  </td>
                  <td className="py-3 px-4 text-center whitespace-nowrap">
                    {n.indexed ? '是' : n.index_checked ? '否' : <span className="text-slate-400">未检测</span>}
                  </td>
                  <td className="py-3 px-6 whitespace-nowrap text-slate-500">{formatTime(n.checked_at)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </div>
  )
}

function RemarkEditor({
  value,
  onSave,
}: {
  value: string
  onSave: (remark: string) => Promise<boolean>
}) {
  const [draft, setDraft] = useState<string | null>(null)
  const [saving, setSaving] = useState(false)

  if (draft === null) {
    return (
      <button
        onClick={() => setDraft(value)}
        className="mt-1 inline-flex items-center gap-1.5 text-xs text-slate-500 hover:text-slate-900 cursor-pointer text-left"
      >
        {value || '添加备注'}
        <Pencil className="h-3 w-3 shrink-0 text-slate-400" />
      </button>
    )
  }
  return (
    <form
      onSubmit={async (e) => {
        e.preventDefault()
        setSaving(true)
        const ok = await onSave(draft)
        setSaving(false)
        if (ok) setDraft(null)
      }}
      className="mt-1 flex items-center gap-1.5"
    >
      <input
        autoFocus
        value={draft}
        onChange={(e) => setDraft(e.target.value)}
        onKeyDown={(e) => e.key === 'Escape' && setDraft(null)}
        aria-label="备注"
        className="w-72 max-w-full rounded-lg border border-slate-200 px-2.5 py-1 text-xs text-slate-700 focus:border-[#FF2442] focus:outline-none"
      />
      <button
        type="submit"
        disabled={saving}
        title="保存"
        className="rounded-lg p-1.5 text-emerald-600 hover:bg-emerald-50 cursor-pointer"
      >
        {saving ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <Check className="h-3.5 w-3.5" />}
      </button>
      <button
        type="button"
        onClick={() => setDraft(null)}
        title="取消"
        className="rounded-lg p-1.5 text-slate-400 hover:bg-slate-100 cursor-pointer"
      >
        <X className="h-3.5 w-3.5" />
      </button>
    </form>
  )
}

function Stat({ label, hint, children }: { label: string; hint?: string; children: React.ReactNode }) {
  return (
    <div title={hint}>
      <dt className="text-xs text-slate-500">{label}</dt>
      <dd className="mt-1 text-xl font-semibold text-slate-900">{children}</dd>
    </div>
  )
}

function Section({ title, count, children }: { title: string; count: number; children: React.ReactNode }) {
  return (
    <div className="rounded-2xl bg-white border border-slate-200/90 shadow-xs overflow-hidden">
      <h3 className="px-6 py-4 border-b border-slate-100 text-sm font-semibold text-slate-900">
        {title}
        <span className="ml-2 text-xs font-normal text-slate-400 tabular-nums">{count}</span>
      </h3>
      {count === 0 ? (
        <p className="py-8 text-center text-xs text-slate-400">暂无数据</p>
      ) : (
        <ul className="divide-y divide-slate-100 text-xs tabular-nums max-h-72 overflow-y-auto">{children}</ul>
      )}
    </div>
  )
}

function Loading() {
  return (
    <div className="py-16 flex justify-center text-slate-400">
      <Loader2 className="h-5 w-5 animate-spin" />
    </div>
  )
}

function LoadError({ message, onRetry }: { message: string; onRetry: () => void }) {
  return (
    <div className="py-16 text-center text-sm text-rose-600">
      {message}
      <button onClick={onRetry} className="ml-3 underline cursor-pointer">
        重试
      </button>
    </div>
  )
}
