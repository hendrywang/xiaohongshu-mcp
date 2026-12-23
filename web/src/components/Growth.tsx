export const GROWTH_HINT =
  '本周四刷新与上周四的互动差值；上周中途才收录的笔记，从收录时算起。没有可对比的数据时显示 -'

export function Growth({ value }: { value: number | null }) {
  if (value === null) return <span className="text-slate-300">-</span>
  if (value === 0) return <span className="text-slate-500">0</span>
  return (
    <span className={value > 0 ? 'text-emerald-600' : 'text-rose-600'}>
      {value > 0 && '+'}
      {value.toLocaleString()}
    </span>
  )
}
