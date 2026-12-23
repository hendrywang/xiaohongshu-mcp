import { useState } from 'react'
import {
  Bookmark,
  CheckSquare,
  Compass,
  FileSpreadsheet,
  Heart,
  Loader2,
  MessageCircle,
  Search,
  Send,
  Square,
  User,
  X,
} from 'lucide-react'
import { api, FeedDetailData, FeedItem, UserProfileData } from '../api/client'

interface ExplorePageProps {
  onSendToExport: (linksText: string) => void
  onNotify: (type: 'success' | 'error' | 'info', msg: string) => void
}

export function ExplorePage({ onSendToExport, onNotify }: ExplorePageProps) {
  const [keyword, setKeyword] = useState('')
  const [sortBy, setSortBy] = useState('综合')
  const [noteType, setNoteType] = useState('不限')
  const [publishTime, setPublishTime] = useState('不限')
  const [loading, setLoading] = useState(false)
  const [feeds, setFeeds] = useState<FeedItem[]>([])
  const [selectedIds, setSelectedIds] = useState<Record<string, boolean>>({})

  // 详情抽屉
  const [drawerOpen, setDrawerOpen] = useState(false)
  const [detailLoading, setDetailLoading] = useState(false)
  const [detail, setDetail] = useState<FeedDetailData | null>(null)
  const [activeFeed, setActiveFeed] = useState<FeedItem | null>(null)
  const [commentText, setCommentText] = useState('')
  const [actionBusy, setActionBusy] = useState(false)
  const [profile, setProfile] = useState<UserProfileData | null>(null)
  const [profileLoading, setProfileLoading] = useState(false)

  const handleSearch = async () => {
    if (!keyword.trim()) {
      onNotify('info', '请输入搜索关键词，或点击「首页推荐」')
      return
    }
    setLoading(true)
    setSelectedIds({})
    try {
      const res = await api.searchFeeds(keyword.trim(), {
        sort_by: sortBy,
        note_type: noteType,
        publish_time: publishTime,
      })
      setFeeds(res.feeds || [])
      onNotify('success', `共搜索到 ${(res.feeds || []).length} 篇笔记`)
    } catch (e: any) {
      onNotify('error', e?.message || '搜索失败')
    } finally {
      setLoading(false)
    }
  }

  const handleLoadHome = async () => {
    setLoading(true)
    setSelectedIds({})
    try {
      const res = await api.listFeeds()
      setFeeds(res.feeds || [])
      onNotify('success', `已加载 ${(res.feeds || []).length} 篇首页推荐笔记`)
    } catch (e: any) {
      onNotify('error', e?.message || '加载推荐流失败')
    } finally {
      setLoading(false)
    }
  }

  const toggleSelect = (id: string) => {
    setSelectedIds((prev) => ({ ...prev, [id]: !prev[id] }))
  }

  const selectedFeeds = feeds.filter((f) => selectedIds[f.id])

  const handleExportSelected = () => {
    const links = selectedFeeds
      .map(
        (f) =>
          `https://www.xiaohongshu.com/explore/${f.id}?xsec_token=${encodeURIComponent(f.xsecToken)}&xsec_source=pc_feed`,
      )
      .join('\n')
    onSendToExport(links)
  }

  const openDetail = async (feed: FeedItem) => {
    setActiveFeed(feed)
    setDrawerOpen(true)
    setDetail(null)
    setProfile(null)
    setDetailLoading(true)
    try {
      const res = await api.getFeedDetail(feed.id, feed.xsecToken, false)
      setDetail(res.data)
    } catch (e: any) {
      onNotify('error', e?.message || '获取笔记详情失败')
    } finally {
      setDetailLoading(false)
    }
  }

  const handleFetchAuthorProfile = async () => {
    if (!detail || !activeFeed) return
    setProfileLoading(true)
    try {
      const res = await api.getUserProfile(detail.note.user.userId, activeFeed.xsecToken)
      setProfile(res.data)
    } catch (e: any) {
      onNotify('error', e?.message || '获取作者主页失败')
    } finally {
      setProfileLoading(false)
    }
  }

  const handleLike = async () => {
    if (!activeFeed || !detail) return
    setActionBusy(true)
    try {
      const unlike = detail.note.interactInfo.liked
      await api.likeFeed(activeFeed.id, activeFeed.xsecToken, unlike)
      setDetail({
        ...detail,
        note: {
          ...detail.note,
          interactInfo: { ...detail.note.interactInfo, liked: !unlike },
        },
      })
      onNotify('success', unlike ? '已取消点赞' : '点赞成功')
    } catch (e: any) {
      onNotify('error', e?.message || '操作失败')
    } finally {
      setActionBusy(false)
    }
  }

  const handleFavorite = async () => {
    if (!activeFeed || !detail) return
    setActionBusy(true)
    try {
      const unfav = detail.note.interactInfo.collected
      await api.favoriteFeed(activeFeed.id, activeFeed.xsecToken, unfav)
      setDetail({
        ...detail,
        note: {
          ...detail.note,
          interactInfo: { ...detail.note.interactInfo, collected: !unfav },
        },
      })
      onNotify('success', unfav ? '已取消收藏' : '收藏成功')
    } catch (e: any) {
      onNotify('error', e?.message || '操作失败')
    } finally {
      setActionBusy(false)
    }
  }

  const handleComment = async () => {
    if (!activeFeed || !commentText.trim()) return
    setActionBusy(true)
    try {
      await api.postComment(activeFeed.id, activeFeed.xsecToken, commentText.trim())
      setCommentText('')
      onNotify('success', '评论发表成功')
    } catch (e: any) {
      onNotify('error', e?.message || '评论失败')
    } finally {
      setActionBusy(false)
    }
  }

  return (
    <div className="space-y-5">
      {/* 搜索与筛选栏 */}
      <div className="rounded-2xl bg-white border border-slate-200/90 p-5 shadow-xs space-y-4">
        <div className="flex flex-wrap gap-3">
          <div className="relative flex-1 min-w-[240px]">
            <Search className="h-4 w-4 text-slate-400 absolute left-3.5 top-1/2 -translate-y-1/2" />
            <input
              type="text"
              value={keyword}
              onChange={(e) => setKeyword(e.target.value)}
              onKeyDown={(e) => e.key === 'Enter' && handleSearch()}
              placeholder="输入关键词或话题搜索小红书笔记..."
              className="w-full rounded-xl border border-slate-200 bg-slate-50/70 pl-10 pr-4 py-2.5 text-sm focus:border-[#FF2442] focus:bg-white focus:outline-none focus:ring-4 focus:ring-[#FF2442]/10 transition"
            />
          </div>
          <button
            onClick={handleSearch}
            disabled={loading}
            className="inline-flex items-center gap-2 rounded-xl bg-[#FF2442] px-5 py-2.5 text-sm font-medium text-white hover:bg-[#E61E3B] disabled:opacity-50 transition cursor-pointer"
          >
            {loading ? <Loader2 className="h-4 w-4 animate-spin" /> : <Search className="h-4 w-4" />}
            搜索笔记
          </button>
          <button
            onClick={handleLoadHome}
            disabled={loading}
            className="inline-flex items-center gap-2 rounded-xl bg-white border border-slate-200 px-4 py-2.5 text-sm font-medium text-slate-700 hover:bg-slate-50 transition cursor-pointer"
          >
            <Compass className="h-4 w-4 text-slate-500" />
            首页推荐
          </button>
        </div>

        <div className="flex flex-wrap items-center gap-3 text-xs">
          <FilterSelect
            label="排序"
            value={sortBy}
            onChange={setSortBy}
            options={['综合', '最新', '最多点赞', '最多评论', '最多收藏']}
          />
          <FilterSelect
            label="类型"
            value={noteType}
            onChange={setNoteType}
            options={['不限', '图文', '视频']}
          />
          <FilterSelect
            label="发布时间"
            value={publishTime}
            onChange={setPublishTime}
            options={['不限', '一天内', '一周内', '半年内']}
          />
        </div>
      </div>

      {/* 批量选中浮动条 */}
      {selectedFeeds.length > 0 && (
        <div className="sticky top-16 z-20 flex items-center justify-between rounded-xl bg-slate-900 text-white px-5 py-3 shadow-lg">
          <span className="text-sm font-medium">
            已选中 <span className="text-[#FF6B81] font-semibold tabular-nums">{selectedFeeds.length}</span> 篇笔记
          </span>
          <div className="flex items-center gap-3">
            <button
              onClick={() => setSelectedIds({})}
              className="text-xs text-slate-300 hover:text-white"
            >
              取消选择
            </button>
            <button
              onClick={handleExportSelected}
              className="inline-flex items-center gap-1.5 rounded-lg bg-[#FF2442] px-3.5 py-1.5 text-xs font-medium text-white hover:bg-[#E61E3B] cursor-pointer"
            >
              <FileSpreadsheet className="h-3.5 w-3.5" />
              一键送入批量导表
            </button>
          </div>
        </div>
      )}

      {/* 结果网格 */}
      {feeds.length === 0 ? (
        <div className="rounded-2xl bg-white border border-dashed border-slate-200 py-16 text-center text-slate-400">
          <Compass className="h-10 w-10 mx-auto mb-3 opacity-40" />
          <p className="text-sm">输入关键词搜索笔记，或点击「首页推荐」浏览内容</p>
          <p className="text-xs mt-1">支持多选笔记后直接送入「批量采集导表」生成 Excel</p>
        </div>
      ) : (
        <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-4 gap-4">
          {feeds.map((feed) => {
            const cover =
              feed.noteCard?.cover?.urlDefault ||
              feed.noteCard?.cover?.urlPre ||
              feed.noteCard?.cover?.url
            const author = feed.noteCard?.user?.nickname || feed.noteCard?.user?.nickName || '未知作者'
            const checked = Boolean(selectedIds[feed.id])
            return (
              <div
                key={feed.id}
                className={`group rounded-2xl bg-white border overflow-hidden shadow-xs hover:shadow-md transition flex flex-col ${
                  checked ? 'border-[#FF2442] ring-2 ring-[#FF2442]/15' : 'border-slate-200/90'
                }`}
              >
                <div className="relative aspect-[4/3] bg-slate-100 overflow-hidden">
                  {cover && (
                    <img
                      src={cover}
                      alt={feed.noteCard?.displayTitle}
                      referrerPolicy="no-referrer"
                      onClick={() => openDetail(feed)}
                      className="h-full w-full object-cover cursor-pointer group-hover:scale-[1.02] transition duration-300"
                    />
                  )}
                  <button
                    onClick={() => toggleSelect(feed.id)}
                    className="absolute top-2.5 left-2.5 rounded-lg bg-white/90 backdrop-blur-xs p-1.5 text-slate-700 shadow-xs hover:bg-white cursor-pointer"
                    title="勾选加入批量导表"
                  >
                    {checked ? (
                      <CheckSquare className="h-4 w-4 text-[#FF2442]" />
                    ) : (
                      <Square className="h-4 w-4 text-slate-400" />
                    )}
                  </button>
                  {feed.noteCard?.type === 'video' && (
                    <span className="absolute top-2.5 right-2.5 rounded-md bg-slate-900/70 px-2 py-0.5 text-[11px] font-medium text-white">
                      视频
                    </span>
                  )}
                </div>
                <div className="p-3.5 flex-1 flex flex-col justify-between gap-2.5">
                  <button
                    onClick={() => openDetail(feed)}
                    className="text-left text-sm font-medium text-slate-900 line-clamp-2 hover:text-[#FF2442] transition cursor-pointer"
                  >
                    {feed.noteCard?.displayTitle || '无标题笔记'}
                  </button>
                  <div className="flex items-center justify-between text-xs text-slate-500">
                    <span className="truncate max-w-[120px]">{author}</span>
                    <span className="inline-flex items-center gap-1 tabular-nums">
                      <Heart className="h-3.5 w-3.5 text-slate-400" />
                      {feed.noteCard?.interactInfo?.likedCount || 0}
                    </span>
                  </div>
                </div>
              </div>
            )
          })}
        </div>
      )}

      {/* 右侧详情抽屉 */}
      {drawerOpen && (
        <div className="fixed inset-0 z-50 flex justify-end bg-slate-900/40 backdrop-blur-[1px]">
          <div className="w-full max-w-xl bg-white h-full shadow-2xl flex flex-col overflow-hidden">
            <div className="px-5 py-4 border-b border-slate-100 flex items-center justify-between">
              <h3 className="text-sm font-semibold text-slate-900">笔记详情与互动</h3>
              <button
                onClick={() => setDrawerOpen(false)}
                className="rounded-lg p-1.5 text-slate-400 hover:bg-slate-100"
              >
                <X className="h-4 w-4" />
              </button>
            </div>

            <div className="flex-1 overflow-y-auto p-5 space-y-5">
              {detailLoading ? (
                <div className="py-20 flex flex-col items-center gap-2 text-slate-400">
                  <Loader2 className="h-6 w-6 animate-spin text-[#FF2442]" />
                  <span className="text-xs">正在加载笔记详情...</span>
                </div>
              ) : detail ? (
                <>
                  {detail.note.imageList && detail.note.imageList.length > 0 && (
                    <div className="flex gap-2 overflow-x-auto pb-1">
                      {detail.note.imageList.map((img, i) => (
                        <img
                          key={i}
                          src={img.urlDefault || img.urlPre}
                          alt=""
                          referrerPolicy="no-referrer"
                          className="h-44 rounded-xl object-cover border border-slate-200 shrink-0"
                        />
                      ))}
                    </div>
                  )}

                  <div>
                    <h4 className="text-base font-semibold text-slate-900">
                      {detail.note.title || '无标题'}
                    </h4>
                    <p className="mt-2 text-sm text-slate-700 whitespace-pre-line leading-relaxed">
                      {detail.note.desc}
                    </p>
                  </div>

                  {/* 作者卡片 */}
                  <div className="rounded-xl bg-slate-50 border border-slate-200/80 p-3.5 flex items-center justify-between gap-3">
                    <div className="text-xs space-y-0.5">
                      <div className="font-semibold text-slate-900 flex items-center gap-1.5">
                        <User className="h-3.5 w-3.5 text-slate-400" />
                        {detail.note.user.nickname || detail.note.user.nickName}
                      </div>
                      <div className="text-slate-500">
                        IP属地：{profile?.userBasicInfo?.ipLocation || detail.note.ipLocation || '-'}
                        {profile?.userBasicInfo?.redId && (
                          <span className="ml-2">· 小红书号：{profile.userBasicInfo.redId}</span>
                        )}
                      </div>
                    </div>
                    {!profile && (
                      <button
                        onClick={handleFetchAuthorProfile}
                        disabled={profileLoading}
                        className="rounded-lg bg-white border border-slate-200 px-3 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-100 cursor-pointer"
                      >
                        {profileLoading ? '查询中...' : '查看小红书号'}
                      </button>
                    )}
                  </div>

                  {/* 互动操作 */}
                  <div className="flex items-center gap-2.5">
                    <button
                      onClick={handleLike}
                      disabled={actionBusy}
                      className={`inline-flex items-center gap-1.5 rounded-xl px-4 py-2 text-xs font-medium border transition cursor-pointer ${
                        detail.note.interactInfo.liked
                          ? 'bg-[#FF2442]/10 border-[#FF2442]/30 text-[#FF2442]'
                          : 'bg-white border-slate-200 text-slate-700 hover:bg-slate-50'
                      }`}
                    >
                      <Heart className="h-3.5 w-3.5" />
                      点赞 ({detail.note.interactInfo.likedCount || 0})
                    </button>
                    <button
                      onClick={handleFavorite}
                      disabled={actionBusy}
                      className={`inline-flex items-center gap-1.5 rounded-xl px-4 py-2 text-xs font-medium border transition cursor-pointer ${
                        detail.note.interactInfo.collected
                          ? 'bg-amber-50 border-amber-300 text-amber-700'
                          : 'bg-white border-slate-200 text-slate-700 hover:bg-slate-50'
                      }`}
                    >
                      <Bookmark className="h-3.5 w-3.5" />
                      收藏 ({detail.note.interactInfo.collectedCount || 0})
                    </button>
                    <span className="inline-flex items-center gap-1.5 text-xs text-slate-500 ml-auto">
                      <MessageCircle className="h-3.5 w-3.5" />
                      评论 {detail.note.interactInfo.commentCount || 0}
                    </span>
                  </div>

                  {/* 评论列表 */}
                  {detail.comments?.list && detail.comments.list.length > 0 && (
                    <div className="space-y-2.5 pt-2 border-t border-slate-100">
                      <div className="text-xs font-semibold text-slate-500">热门评论</div>
                      {detail.comments.list.map((c) => (
                        <div key={c.id} className="rounded-xl bg-slate-50 px-3.5 py-2.5 text-xs">
                          <div className="flex items-center justify-between text-slate-500 mb-1">
                            <span className="font-medium text-slate-800">
                              {c.userInfo?.nickname || c.userInfo?.nickName || '用户'}
                            </span>
                            <span>{c.ipLocation}</span>
                          </div>
                          <p className="text-slate-700">{c.content}</p>
                        </div>
                      ))}
                    </div>
                  )}
                </>
              ) : null}
            </div>

            {/* 底部发表评论 */}
            {detail && (
              <div className="p-4 border-t border-slate-100 bg-slate-50/70 flex gap-2">
                <input
                  type="text"
                  value={commentText}
                  onChange={(e) => setCommentText(e.target.value)}
                  placeholder="输入评论内容..."
                  className="flex-1 rounded-xl border border-slate-200 bg-white px-3.5 py-2 text-xs focus:border-[#FF2442] focus:outline-none"
                />
                <button
                  onClick={handleComment}
                  disabled={actionBusy || !commentText.trim()}
                  className="inline-flex items-center gap-1.5 rounded-xl bg-[#FF2442] px-4 py-2 text-xs font-medium text-white hover:bg-[#E61E3B] disabled:opacity-45 cursor-pointer"
                >
                  <Send className="h-3.5 w-3.5" />
                  发送
                </button>
              </div>
            )}
          </div>
        </div>
      )}
    </div>
  )
}

function FilterSelect({
  label,
  value,
  onChange,
  options,
}: {
  label: string
  value: string
  onChange: (v: string) => void
  options: string[]
}) {
  return (
    <label className="inline-flex items-center gap-1.5 text-slate-600">
      <span>{label}</span>
      <select
        value={value}
        onChange={(e) => onChange(e.target.value)}
        className="rounded-lg border border-slate-200 bg-white px-2.5 py-1 text-xs text-slate-800 focus:border-[#FF2442] focus:outline-none"
      >
        {options.map((o) => (
          <option key={o} value={o}>
            {o}
          </option>
        ))}
      </select>
    </label>
  )
}
