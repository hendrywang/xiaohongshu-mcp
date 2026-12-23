import { useEffect, useState } from 'react'
import { CheckCircle2, Loader2, QrCode, RefreshCw, X } from 'lucide-react'
import { api } from '../api/client'

interface LoginModalProps {
  open: boolean
  onClose: () => void
  onLoggedIn: () => void
}

export function LoginModal({ open, onClose, onLoggedIn }: LoginModalProps) {
  const [loading, setLoading] = useState(false)
  const [qrImg, setQrImg] = useState<string>('')
  const [error, setError] = useState<string>('')
  const [loggedIn, setLoggedIn] = useState(false)

  const fetchQr = async () => {
    setLoading(true)
    setError('')
    setLoggedIn(false)
    setQrImg('')
    try {
      const res = await api.getLoginQrcode()
      if (res.is_logged_in) {
        setLoggedIn(true)
        onLoggedIn()
        setTimeout(onClose, 900)
        return
      }
      setQrImg(res.img || '')
    } catch (e: any) {
      setError(e?.message || '获取二维码失败')
    } finally {
      setLoading(false)
    }
  }

  useEffect(() => {
    if (!open) return
    fetchQr()
  }, [open])

  useEffect(() => {
    if (!open || !qrImg || loggedIn) return
    let cancelled = false
    let timer = 0
    // 只查扫码会话状态，不触发浏览器；上一次返回后才安排下一次
    const poll = async () => {
      try {
        const { status } = await api.getLoginSession()
        if (cancelled) return
        if (status === 'success') {
          setLoggedIn(true)
          onLoggedIn()
          window.setTimeout(onClose, 900)
          return
        }
        if (status === 'ended') {
          setQrImg('')
          setError('二维码已过期，请重新获取')
          return
        }
      } catch {
        // 忽略轮询偶发错误
      }
      if (!cancelled) timer = window.setTimeout(poll, 2000)
    }
    timer = window.setTimeout(poll, 2000)
    return () => {
      cancelled = true
      window.clearTimeout(timer)
    }
  }, [open, qrImg, loggedIn])

  if (!open) return null

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-slate-900/45 backdrop-blur-[2px] p-4">
      <div className="w-full max-w-sm rounded-2xl bg-white shadow-2xl border border-slate-200 overflow-hidden">
        <div className="flex items-center justify-between px-5 py-4 border-b border-slate-100">
          <div className="flex items-center gap-2">
            <span className="flex h-8 w-8 items-center justify-center rounded-lg bg-[#FF2442]/10 text-[#FF2442]">
              <QrCode className="h-4 w-4" />
            </span>
            <div>
              <h3 className="text-sm font-semibold text-slate-900">小红书扫码登录</h3>
              <p className="text-xs text-slate-500">使用小红书 App 或微信扫一扫</p>
            </div>
          </div>
          <button
            onClick={onClose}
            className="rounded-lg p-1.5 text-slate-400 hover:bg-slate-100 hover:text-slate-600 transition"
          >
            <X className="h-4 w-4" />
          </button>
        </div>

        <div className="p-6 flex flex-col items-center">
          {loggedIn ? (
            <div className="py-10 flex flex-col items-center text-emerald-600 gap-2">
              <CheckCircle2 className="h-12 w-12" />
              <p className="text-sm font-medium">登录成功，正在同步状态...</p>
            </div>
          ) : loading ? (
            <div className="h-52 w-52 rounded-xl border border-dashed border-slate-200 bg-slate-50 flex flex-col items-center justify-center gap-2 text-slate-400">
              <Loader2 className="h-7 w-7 animate-spin text-[#FF2442]" />
              <span className="text-xs">正在加载二维码...</span>
            </div>
          ) : error ? (
            <div className="w-full rounded-xl bg-rose-50 border border-rose-200 p-4 text-center">
              <p className="text-xs text-rose-600 mb-3">{error}</p>
              <button
                onClick={fetchQr}
                className="inline-flex items-center gap-1.5 rounded-lg bg-white px-3 py-1.5 text-xs font-medium text-slate-700 border border-slate-200 hover:bg-slate-50"
              >
                <RefreshCw className="h-3.5 w-3.5" />
                重新获取
              </button>
            </div>
          ) : qrImg ? (
            <>
              <div className="p-3 rounded-2xl bg-white border border-slate-200 shadow-sm">
                <img src={qrImg} alt="小红书登录二维码" className="h-48 w-48 object-contain" />
              </div>
              <p className="mt-4 text-xs text-slate-500 text-center">
                扫码后在手机端确认登录，页面将自动检测并保存 Cookie
              </p>
              <button
                onClick={fetchQr}
                className="mt-3 inline-flex items-center gap-1.5 text-xs text-slate-500 hover:text-slate-800"
              >
                <RefreshCw className="h-3.5 w-3.5" />
                刷新二维码
              </button>
            </>
          ) : null}
        </div>
      </div>
    </div>
  )
}
