import { useEffect, useState } from 'react'
import { Loader2 } from 'lucide-react'
import { api, TrackState } from '../api/client'

type Notify = (type: 'success' | 'error' | 'info', msg: string) => void

const MAX_PERIODS = 52
const INPUT_CLASS =
  'w-16 rounded-lg border border-slate-200 bg-white px-2 py-1 text-center text-xs tabular-nums text-slate-800 focus:border-[#FF2442] focus:outline-none'

const validPeriods = (v: string) => /^\d+$/.test(v) && Number(v) >= 1 && Number(v) <= MAX_PERIODS

// 默认期数设置，作用于没有单独设置过的用户和笔记
export function DefaultPeriods({
  value,
  onSave,
}: {
  value: number
  onSave: (periods: number) => Promise<void>
}) {
  const [draft, setDraft] = useState(String(value))
  const [saving, setSaving] = useState(false)
  useEffect(() => setDraft(String(value)), [value])
  const changed = draft !== String(value)

  return (
    <form
      onSubmit={async (e) => {
        e.preventDefault()
        setSaving(true)
        await onSave(Number(draft))
        setSaving(false)
      }}
      className="flex flex-wrap items-center gap-2 text-xs text-slate-700"
    >
      <label htmlFor="default-periods" className="font-medium text-slate-900">
        每条笔记默认跟踪
      </label>
      <input
        id="default-periods"
        type="number"
        min={1}
        max={MAX_PERIODS}
        value={draft}
        onChange={(e) => setDraft(e.target.value)}
        className={INPUT_CLASS}
      />
      <span>期（1 期 = 1 个周四），到期自动停止</span>
      {changed && (
        <button
          type="submit"
          disabled={saving || !validPeriods(draft)}
          className="inline-flex items-center gap-1 rounded-lg bg-[#FF2442] px-3 py-1 font-medium text-white hover:bg-[#E61E3B] disabled:opacity-45 cursor-pointer"
        >
          {saving && <Loader2 className="h-3 w-3 animate-spin" />}
          保存
        </button>
      )}
    </form>
  )
}

const CUSTOMER_PRESETS = [3, 5, 8, 12, 26]

export function CustomerPeriods({
  value,
  onChange,
}: {
  value: number | null
  onChange: (periods: number | null) => void
}) {
  const presets =
    value && !CUSTOMER_PRESETS.includes(value)
      ? [...CUSTOMER_PRESETS, value].sort((a, b) => a - b)
      : CUSTOMER_PRESETS
  return (
    <label className="inline-flex items-center gap-2 text-xs text-slate-600">
      跟踪期数
      <select
        value={value === null ? 'default' : String(value)}
        onChange={(e) => onChange(e.target.value === 'default' ? null : Number(e.target.value))}
        className="rounded-lg border border-slate-200 bg-white px-2 py-1 text-xs text-slate-800 focus:border-[#FF2442] focus:outline-none"
      >
        <option value="default">使用默认</option>
        {presets.map((n) => (
          <option key={n} value={n}>
            {n} 期
          </option>
        ))}
        <option value="0">长期</option>
      </select>
    </label>
  )
}

const STATUS_LABEL: Record<TrackState['track_status'], string> = {
  tracking: '跟踪中',
  ended: '已到期',
  stopped: '已停止',
  invalid: '连续打不开，已停止',
}

export function NoteTracking({
  feedId,
  state,
  onChanged,
  onNotify,
}: {
  feedId: string
  state: TrackState
  onChanged: () => void
  onNotify: Notify
}) {
  const [editing, setEditing] = useState(false)
  const [periods, setPeriods] = useState('5')
  const [busy, setBusy] = useState(false)
  const tracking = state.track_status === 'tracking'

  const save = async (body: { stop: true } | { periods: number }) => {
    setBusy(true)
    try {
      await api.updateNoteTracking(feedId, body)
      onNotify('success', '跟踪设置已保存')
      setEditing(false)
      onChanged()
    } catch (e: any) {
      onNotify('error', e?.message || '保存跟踪设置失败')
    } finally {
      setBusy(false)
    }
  }

  if (!editing) {
    return (
      <div>
        <div className={tracking ? 'text-emerald-700' : 'text-slate-500'}>
          {STATUS_LABEL[state.track_status]}
          {tracking && (
            <span className="text-slate-500">
              {state.track_periods === 0 ? ' · 长期' : ` · ${state.track_passed}/${state.track_periods} 期`}
            </span>
          )}
        </div>
        <button onClick={() => setEditing(true)} className="mt-0.5 text-slate-400 hover:text-slate-900 underline cursor-pointer">
          {tracking ? '调整' : '重新跟踪'}
        </button>
      </div>
    )
  }
  return (
    <form
      onSubmit={(e) => {
        e.preventDefault()
        save({ periods: Number(periods) })
      }}
      className="space-y-1.5"
    >
      <div className="flex items-center gap-1.5">
        从现在起
        <input
          autoFocus
          type="number"
          min={1}
          max={MAX_PERIODS}
          value={periods}
          onChange={(e) => setPeriods(e.target.value)}
          aria-label="从现在起再跟踪几期"
          className={INPUT_CLASS}
        />
        期
        <button
          type="submit"
          disabled={busy || !validPeriods(periods)}
          className="font-medium text-[#FF2442] disabled:opacity-45 cursor-pointer"
        >
          确定
        </button>
      </div>
      <div className="flex gap-3 text-slate-500">
        <button type="button" disabled={busy} onClick={() => save({ periods: 0 })} className="hover:text-slate-900 cursor-pointer">
          长期跟踪
        </button>
        {tracking && (
          <button type="button" disabled={busy} onClick={() => save({ stop: true })} className="text-rose-600 cursor-pointer">
            停止
          </button>
        )}
        <button type="button" onClick={() => setEditing(false)} className="hover:text-slate-900 cursor-pointer">
          取消
        </button>
      </div>
    </form>
  )
}
