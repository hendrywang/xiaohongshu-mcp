import { useEffect, useRef, useState } from 'react'
import { api, UpdateStatus } from '../api/client'

const IDLE_POLL_MS = 60_000
const ACTIVE_POLL_MS = 1_500

export function isUpdating(status: UpdateStatus | null) {
  return !!status && ['downloading', 'waiting', 'restarting'].includes(status.state)
}

/** 跟踪更新状态，服务换成新版本后自动刷新页面。 */
export function useUpdate() {
  const [status, setStatus] = useState<UpdateStatus | null>(null)
  const initialVersion = useRef('')
  const updating = isUpdating(status)

  useEffect(() => {
    let cancelled = false
    let timer = 0
    const poll = async () => {
      try {
        const next = await api.getUpdateStatus()
        if (cancelled) return
        if (initialVersion.current && initialVersion.current !== next.current) {
          window.location.reload()
          return
        }
        initialVersion.current = next.current
        setStatus(next)
      } catch {
        // 重启期间请求会短暂失败，继续查询即可
      }
      if (!cancelled) timer = window.setTimeout(poll, updating ? ACTIVE_POLL_MS : IDLE_POLL_MS)
    }
    poll()
    return () => {
      cancelled = true
      window.clearTimeout(timer)
    }
  }, [updating])

  const check = async () => {
    const next = await api.checkUpdate()
    setStatus(next)
    return next
  }
  const apply = async () => setStatus(await api.applyUpdate())

  return { status, check, apply }
}

export type UpdateControl = ReturnType<typeof useUpdate>
