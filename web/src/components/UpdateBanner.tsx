import { UpdateStatus } from '../api/client'

interface UpdateBannerProps {
  status: UpdateStatus | null
  onOpenSettings: () => void
}

export function UpdateBanner({ status, onOpenSettings }: UpdateBannerProps) {
  if (!status?.latest) return null

  return (
    <div className="border-b border-blue-200 bg-blue-50 px-6 py-2 flex items-center gap-3 text-xs text-blue-900">
      <span>发现新版本 {status.latest}</span>
      <button onClick={onOpenSettings} className="font-medium text-blue-700 underline cursor-pointer">
        去更新
      </button>
    </div>
  )
}
