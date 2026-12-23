import { useEffect, useState } from 'react'
import { GitMerge, Loader2, Pencil, Trash2 } from 'lucide-react'
import { api, Customer, CustomerDetail } from '../api/client'

interface CustomerActionsProps {
  customer: CustomerDetail
  onRenamed: (updated: CustomerDetail) => void
  onMerged: (targetId: number) => void
  onDeleted: () => void
  onNotify: (type: 'success' | 'error' | 'info', msg: string) => void
}

type Action = 'rename' | 'merge' | 'delete'

const ACTIONS: Array<{ key: Action; label: string; icon: any }> = [
  { key: 'rename', label: '改名', icon: Pencil },
  { key: 'merge', label: '合并', icon: GitMerge },
  { key: 'delete', label: '删除', icon: Trash2 },
]

const INPUT_CLASS =
  'w-full rounded-lg border border-slate-200 bg-white px-3 py-2 text-sm text-slate-800 focus:border-[#FF2442] focus:outline-none'

export function CustomerActions({
  customer,
  onRenamed,
  onMerged,
  onDeleted,
  onNotify,
}: CustomerActionsProps) {
  const [action, setAction] = useState<Action | null>(null)
  const [wechat, setWechat] = useState('')
  const [targetId, setTargetId] = useState('')
  const [others, setOthers] = useState<Customer[]>([])
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  const open = (next: Action) => {
    setAction(next)
    setWechat(customer.wechat)
    setTargetId('')
    setError('')
  }

  useEffect(() => {
    if (action !== 'merge') return
    api
      .listCustomers()
      .then((res) => setOthers(res.customers.filter((c) => c.id !== customer.id)))
      .catch((e: any) => setError(e?.message || '获取用户列表失败'))
  }, [action, customer.id])

  useEffect(() => {
    if (!action) return
    const onKey = (e: KeyboardEvent) => e.key === 'Escape' && setAction(null)
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [action])

  const submit = async () => {
    setBusy(true)
    setError('')
    try {
      if (action === 'rename') {
        const updated = await api.updateCustomer(customer.id, { wechat: wechat.trim() })
        onNotify('success', '微信号已修改')
        onRenamed(updated)
      } else if (action === 'merge') {
        await api.mergeCustomer(customer.id, Number(targetId))
        onNotify('success', '用户已合并')
        onMerged(Number(targetId))
      } else {
        await api.deleteCustomer(customer.id)
        onNotify('success', `已删除用户「${customer.wechat}」`)
        onDeleted()
      }
      setAction(null)
    } catch (e: any) {
      setError(e?.message || '操作失败')
    } finally {
      setBusy(false)
    }
  }

  const disabled =
    busy || (action === 'rename' && (!wechat.trim() || wechat.trim() === customer.wechat)) ||
    (action === 'merge' && !targetId)

  return (
    <div className="flex items-center gap-2">
      {ACTIONS.map(({ key, label, icon: Icon }) => (
        <button
          key={key}
          onClick={() => open(key)}
          className={`inline-flex items-center gap-1.5 rounded-lg border border-slate-200 px-3 py-1.5 text-xs font-medium transition cursor-pointer ${
            key === 'delete' ? 'text-rose-600 hover:bg-rose-50' : 'text-slate-600 hover:bg-slate-50'
          }`}
        >
          <Icon className="h-3.5 w-3.5" />
          {label}
        </button>
      ))}

      {action && (
        <div
          onClick={() => !busy && setAction(null)}
          className="fixed inset-0 z-50 flex items-center justify-center bg-slate-950/50 p-6"
        >
          <form
            role="dialog"
            aria-modal="true"
            aria-labelledby="customer-action-title"
            onClick={(e) => e.stopPropagation()}
            onSubmit={(e) => {
              e.preventDefault()
              submit()
            }}
            className="w-full max-w-md rounded-2xl bg-white p-6 shadow-2xl space-y-4"
          >
            <h3 id="customer-action-title" className="text-base font-semibold text-slate-900">
              {action === 'rename' && '修改微信号'}
              {action === 'merge' && `把「${customer.wechat}」合并到`}
              {action === 'delete' && `删除「${customer.wechat}」？`}
            </h3>

            {action === 'rename' && (
              <>
                <input
                  autoFocus
                  value={wechat}
                  onChange={(e) => setWechat(e.target.value)}
                  aria-label="新的微信号"
                  className={INPUT_CLASS}
                />
                <p className="text-xs text-slate-500 leading-relaxed">
                  以后采集时再出现「{customer.wechat}」，仍会归到这个用户。
                </p>
              </>
            )}
            {action === 'merge' && (
              <>
                <select
                  autoFocus
                  value={targetId}
                  onChange={(e) => setTargetId(e.target.value)}
                  aria-label="合并到的用户"
                  className={INPUT_CLASS}
                >
                  <option value="">选择要保留的用户</option>
                  {others.map((c) => (
                    <option key={c.id} value={c.id}>
                      {c.wechat}
                      {c.remark && `（${c.remark}）`} · {c.note_count} 篇笔记
                    </option>
                  ))}
                </select>
                <p className="text-xs text-slate-500 leading-relaxed">
                  笔记、批次和备注会并入所选用户，以后采集时再出现「{customer.wechat}」也归到那里。合并后无法拆分。
                </p>
              </>
            )}
            {action === 'delete' && (
              <p className="text-sm text-slate-600 leading-relaxed">
                只有该用户提交过的笔记及其历史数据会一并删除，不再参与每周刷新，且无法恢复。采集任务记录和 Excel
                会保留。
              </p>
            )}

            {error && <p className="text-xs text-rose-600">{error}</p>}

            <div className="flex justify-end gap-2">
              <button
                type="button"
                onClick={() => setAction(null)}
                disabled={busy}
                className="rounded-xl px-4 py-2 text-sm font-medium text-slate-600 hover:bg-slate-100 cursor-pointer"
              >
                取消
              </button>
              <button
                type="submit"
                disabled={disabled}
                className="inline-flex items-center gap-2 rounded-xl bg-[#FF2442] px-4 py-2 text-sm font-medium text-white hover:bg-[#E61E3B] disabled:opacity-45 disabled:cursor-not-allowed cursor-pointer"
              >
                {busy && <Loader2 className="h-4 w-4 animate-spin" />}
                {action === 'rename' ? '保存' : action === 'merge' ? '合并' : '删除'}
              </button>
            </div>
          </form>
        </div>
      )}
    </div>
  )
}
