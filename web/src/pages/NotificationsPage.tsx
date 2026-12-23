import { useEffect, useState } from 'react'
import { Bell, Heart, Loader2, RefreshCw, Reply } from 'lucide-react'
import { api, NotificationItem } from '../api/client'

interface NotificationsPageProps {
  onNotify: (type: 'success' | 'error' | 'info', msg: string) => void
}

export function NotificationsPage({ onNotify }: NotificationsPageProps) {
  const [tab, setTab] = useState<'mentions' | 'likes' | 'connections'>('mentions')
  const [loading, setLoading] = useState(false)
  const [items, setItems] = useState<NotificationItem[]>([])
  const [replyOpenId, setReplyOpenId] = useState<string>('')
  const [replyText, setReplyText] = useState('')
  const [busyId, setBusyId] = useState('')

  const load = async (targetTab = tab) => {
    setLoading(true)
    try {
      const res = await api.listNotifications(targetTab, 20)
      setItems(res.data?.items || [])
    } catch (e: any) {
      onNotify('error', e?.message || '获取通知失败')
    } finally {
      setLoading(false)
    }
  }

  useEffect(() => {
    load(tab)
  }, [tab])

  const handleReply = async (commentId: string) => {
    if (!replyText.trim()) return
    setBusyId(commentId)
    try {
      await api.replyNotification(commentId, replyText.trim())
      setReplyText('')
      setReplyOpenId('')
      onNotify('success', '回复成功')
    } catch (e: any) {
      onNotify('error', e?.message || '回复失败')
    } finally {
      setBusyId('')
    }
  }

  const handleLike = async (commentId: string) => {
    setBusyId(commentId)
    try {
      await api.likeNotification(commentId, false)
      onNotify('success', '已点赞该评论')
    } catch (e: any) {
      onNotify('error', e?.message || '点赞失败')
    } finally {
      setBusyId('')
    }
  }

  return (
    <div className="rounded-2xl bg-white border border-slate-200/90 shadow-xs overflow-hidden">
      <div className="px-6 py-4 border-b border-slate-100 flex flex-wrap items-center justify-between gap-3">
        <div className="inline-flex rounded-xl bg-slate-100 p-1 text-xs font-medium">
          {[
            { id: 'mentions', label: '评论和 @' },
            { id: 'likes', label: '赞和收藏' },
            { id: 'connections', label: '新增关注' },
          ].map((t) => (
            <button
              key={t.id}
              onClick={() => setTab(t.id as any)}
              className={`rounded-lg px-3.5 py-1.5 transition cursor-pointer ${
                tab === t.id ? 'bg-white text-slate-900 shadow-xs' : 'text-slate-500'
              }`}
            >
              {t.label}
            </button>
          ))}
        </div>
        <button
          onClick={() => load(tab)}
          disabled={loading}
          className="inline-flex items-center gap-1.5 rounded-lg border border-slate-200 px-3 py-1.5 text-xs font-medium text-slate-600 hover:bg-slate-50 cursor-pointer"
        >
          <RefreshCw className={`h-3.5 w-3.5 ${loading ? 'animate-spin' : ''}`} />
          刷新
        </button>
      </div>

      {loading ? (
        <div className="py-16 flex flex-col items-center gap-2 text-slate-400">
          <Loader2 className="h-6 w-6 animate-spin text-[#FF2442]" />
          <span className="text-xs">正在获取消息列表...</span>
        </div>
      ) : items.length === 0 ? (
        <div className="py-16 text-center text-slate-400">
          <Bell className="h-9 w-9 mx-auto mb-2 opacity-35" />
          <p className="text-sm">暂无消息记录</p>
        </div>
      ) : (
        <div className="divide-y divide-slate-100">
          {items.map((item, idx) => {
            const commentId = item.comment_id || ''
            const user = item.from?.nickname || '小红书用户'
            return (
              <div key={item.id || idx} className="px-6 py-4 hover:bg-slate-50/50 transition">
                <div className="flex items-start justify-between gap-4">
                  <div className="space-y-1">
                    <div className="text-sm font-medium text-slate-900">
                      {user}
                      {item.title && (
                        <span className="ml-2 text-xs font-normal text-slate-400">{item.title}</span>
                      )}
                    </div>
                    {item.comment_text && (
                      <p className="text-sm text-slate-700">{item.comment_text}</p>
                    )}
                    {item.feed_title && (
                      <p className="text-xs text-slate-400">来自笔记：{item.feed_title}</p>
                    )}
                  </div>
                  {tab === 'mentions' && commentId && (
                    <div className="flex items-center gap-2 shrink-0">
                      <button
                        onClick={() => handleLike(commentId)}
                        disabled={busyId === commentId}
                        className="inline-flex items-center gap-1 rounded-lg border border-slate-200 px-2.5 py-1 text-xs text-slate-600 hover:bg-slate-100 cursor-pointer"
                      >
                        <Heart className="h-3.5 w-3.5" />
                        赞
                      </button>
                      <button
                        onClick={() =>
                          setReplyOpenId(replyOpenId === commentId ? '' : commentId)
                        }
                        className="inline-flex items-center gap-1 rounded-lg border border-slate-200 px-2.5 py-1 text-xs text-slate-600 hover:bg-slate-100 cursor-pointer"
                      >
                        <Reply className="h-3.5 w-3.5" />
                        回复
                      </button>
                    </div>
                  )}
                </div>

                {commentId && replyOpenId === commentId && (
                  <div className="mt-3 flex gap-2">
                    <input
                      type="text"
                      value={replyText}
                      onChange={(e) => setReplyText(e.target.value)}
                      placeholder={`回复 ${user}...`}
                      className="flex-1 rounded-lg border border-slate-200 px-3 py-1.5 text-xs focus:border-[#FF2442] focus:outline-none"
                    />
                    <button
                      onClick={() => handleReply(commentId)}
                      disabled={busyId === commentId || !replyText.trim()}
                      className="rounded-lg bg-[#FF2442] px-3.5 py-1.5 text-xs font-medium text-white hover:bg-[#E61E3B] disabled:opacity-45 cursor-pointer"
                    >
                      发送
                    </button>
                  </div>
                )}
              </div>
            )
          })}
        </div>
      )}
    </div>
  )
}
