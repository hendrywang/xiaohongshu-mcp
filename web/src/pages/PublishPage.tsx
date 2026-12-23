import { useState } from 'react'
import { Film, Hash, Image as ImageIcon, Loader2, Send, Smartphone } from 'lucide-react'
import { api } from '../api/client'

interface PublishPageProps {
  onNotify: (type: 'success' | 'error' | 'info', msg: string) => void
}

export function PublishPage({ onNotify }: PublishPageProps) {
  const [mode, setMode] = useState<'image' | 'video'>('image')
  const [title, setTitle] = useState('')
  const [content, setContent] = useState('')
  const [tagsInput, setTagsInput] = useState('')
  const [imagesText, setImagesText] = useState('')
  const [videoPath, setVideoPath] = useState('')
  const [visibility, setVisibility] = useState('公开可见')
  const [scheduleAt, setScheduleAt] = useState('')
  const [isOriginal, setIsOriginal] = useState(false)
  const [submitting, setSubmitting] = useState(false)

  const tags = tagsInput
    .split(/[\s,，#]+/)
    .map((s) => s.trim())
    .filter(Boolean)

  const images = imagesText
    .split('\n')
    .map((s) => s.trim())
    .filter(Boolean)

  const handlePublish = async () => {
    if (!title.trim() || !content.trim()) {
      onNotify('error', '请填写标题和正文')
      return
    }
    if (mode === 'image' && images.length === 0) {
      onNotify('error', '图文笔记请至少填写一张图片路径或 URL')
      return
    }
    if (mode === 'video' && !videoPath.trim()) {
      onNotify('error', '视频笔记请填写本地视频文件路径')
      return
    }

    setSubmitting(true)
    try {
      if (mode === 'image') {
        await api.publishContent({
          title: title.trim(),
          content: content.trim(),
          images,
          tags,
          visibility,
          schedule_at: scheduleAt || undefined,
          is_original: isOriginal,
        })
      } else {
        await api.publishVideo({
          title: title.trim(),
          content: content.trim(),
          video: videoPath.trim(),
          tags,
          visibility,
          schedule_at: scheduleAt || undefined,
        })
      }
      onNotify('success', '发布成功！')
      setTitle('')
      setContent('')
      setImagesText('')
      setVideoPath('')
    } catch (e: any) {
      onNotify('error', e?.message || '发布失败')
    } finally {
      setSubmitting(false)
    }
  }

  return (
    <div className="grid grid-cols-1 lg:grid-cols-12 gap-6 items-start">
      {/* 左侧表单 */}
      <div className="lg:col-span-8 rounded-2xl bg-white border border-slate-200/90 shadow-xs overflow-hidden">
        <div className="px-6 py-4 border-b border-slate-100 flex items-center justify-between">
          <h2 className="text-base font-semibold text-slate-900">内容发布台</h2>
          <div className="inline-flex rounded-xl bg-slate-100 p-1 text-xs font-medium">
            <button
              onClick={() => setMode('image')}
              className={`inline-flex items-center gap-1.5 rounded-lg px-3 py-1.5 transition cursor-pointer ${
                mode === 'image' ? 'bg-white text-slate-900 shadow-xs' : 'text-slate-500'
              }`}
            >
              <ImageIcon className="h-3.5 w-3.5" />
              图文笔记
            </button>
            <button
              onClick={() => setMode('video')}
              className={`inline-flex items-center gap-1.5 rounded-lg px-3 py-1.5 transition cursor-pointer ${
                mode === 'video' ? 'bg-white text-slate-900 shadow-xs' : 'text-slate-500'
              }`}
            >
              <Film className="h-3.5 w-3.5" />
              视频笔记
            </button>
          </div>
        </div>

        <div className="p-6 space-y-4">
          <div>
            <label className="block text-xs font-medium text-slate-700 mb-1.5">
              笔记标题 <span className="text-slate-400 font-normal">({title.length}/20)</span>
            </label>
            <input
              type="text"
              maxLength={20}
              value={title}
              onChange={(e) => setTitle(e.target.value)}
              placeholder="输入吸引眼球的标题（最多 20 字）"
              className="w-full rounded-xl border border-slate-200 px-3.5 py-2.5 text-sm focus:border-[#FF2442] focus:outline-none focus:ring-4 focus:ring-[#FF2442]/10"
            />
          </div>

          <div>
            <label className="block text-xs font-medium text-slate-700 mb-1.5">正文文案</label>
            <textarea
              rows={6}
              value={content}
              onChange={(e) => setContent(e.target.value)}
              placeholder="输入正文内容..."
              className="w-full rounded-xl border border-slate-200 px-3.5 py-2.5 text-sm focus:border-[#FF2442] focus:outline-none focus:ring-4 focus:ring-[#FF2442]/10"
            />
          </div>

          {mode === 'image' ? (
            <div>
              <label className="block text-xs font-medium text-slate-700 mb-1.5">
                图片地址（每行一个，支持本地绝对路径或 HTTP 图片链接）
              </label>
              <textarea
                rows={3}
                value={imagesText}
                onChange={(e) => setImagesText(e.target.value)}
                placeholder={'/Users/you/Pictures/cover.png\nhttps://example.com/photo.jpg'}
                className="w-full rounded-xl border border-slate-200 px-3.5 py-2.5 text-xs font-mono focus:border-[#FF2442] focus:outline-none"
              />
            </div>
          ) : (
            <div>
              <label className="block text-xs font-medium text-slate-700 mb-1.5">
                本地视频绝对路径
              </label>
              <input
                type="text"
                value={videoPath}
                onChange={(e) => setVideoPath(e.target.value)}
                placeholder="/Users/you/Movies/demo.mp4"
                className="w-full rounded-xl border border-slate-200 px-3.5 py-2.5 text-xs font-mono focus:border-[#FF2442] focus:outline-none"
              />
            </div>
          )}

          <div>
            <label className="block text-xs font-medium text-slate-700 mb-1.5">
              话题标签（空格或逗号分隔）
            </label>
            <div className="relative">
              <Hash className="h-3.5 w-3.5 text-slate-400 absolute left-3 top-1/2 -translate-y-1/2" />
              <input
                type="text"
                value={tagsInput}
                onChange={(e) => setTagsInput(e.target.value)}
                placeholder="初级会计 初会备考 经验分享"
                className="w-full rounded-xl border border-slate-200 pl-8 pr-3.5 py-2 text-sm focus:border-[#FF2442] focus:outline-none"
              />
            </div>
          </div>

          <div className="grid grid-cols-1 sm:grid-cols-2 gap-4 pt-1">
            <div>
              <label className="block text-xs font-medium text-slate-700 mb-1.5">可见范围</label>
              <select
                value={visibility}
                onChange={(e) => setVisibility(e.target.value)}
                className="w-full rounded-xl border border-slate-200 px-3 py-2 text-sm bg-white focus:border-[#FF2442] focus:outline-none"
              >
                <option value="公开可见">公开可见</option>
                <option value="仅自己可见">仅自己可见</option>
                <option value="仅互关好友可见">仅互关好友可见</option>
              </select>
            </div>
            <div>
              <label className="block text-xs font-medium text-slate-700 mb-1.5">
                定时发布（可选，ISO8601）
              </label>
              <input
                type="text"
                value={scheduleAt}
                onChange={(e) => setScheduleAt(e.target.value)}
                placeholder="例如 2026-12-24T10:00:00+08:00"
                className="w-full rounded-xl border border-slate-200 px-3 py-2 text-xs focus:border-[#FF2442] focus:outline-none"
              />
            </div>
          </div>

          <div className="flex items-center justify-between pt-3 border-t border-slate-100">
            <label className="inline-flex items-center gap-2 text-xs text-slate-600 cursor-pointer">
              <input
                type="checkbox"
                checked={isOriginal}
                onChange={(e) => setIsOriginal(e.target.checked)}
                className="accent-[#FF2442]"
              />
              声明原创
            </label>
            <button
              onClick={handlePublish}
              disabled={submitting}
              className="inline-flex items-center gap-2 rounded-xl bg-[#FF2442] px-6 py-2.5 text-sm font-medium text-white hover:bg-[#E61E3B] disabled:opacity-50 transition cursor-pointer"
            >
              {submitting ? <Loader2 className="h-4 w-4 animate-spin" /> : <Send className="h-4 w-4" />}
              立即发布
            </button>
          </div>
        </div>
      </div>

      {/* 右侧手机实时预览 */}
      <div className="lg:col-span-4 rounded-2xl bg-white border border-slate-200/90 p-5 shadow-xs">
        <div className="flex items-center gap-1.5 text-xs font-semibold text-slate-500 mb-4">
          <Smartphone className="h-3.5 w-3.5" />
          手机端卡片预览
        </div>
        <div className="mx-auto max-w-[280px] rounded-[28px] border-[6px] border-slate-900 bg-white overflow-hidden shadow-lg">
          <div className="aspect-[3/4] bg-slate-100 flex items-center justify-center overflow-hidden">
            {mode === 'image' && images[0]?.startsWith('http') ? (
              <img src={images[0]} alt="封面预览" className="h-full w-full object-cover" />
            ) : (
              <div className="text-center text-slate-400 px-4">
                {mode === 'image' ? (
                  <ImageIcon className="h-8 w-8 mx-auto mb-1 opacity-50" />
                ) : (
                  <Film className="h-8 w-8 mx-auto mb-1 opacity-50" />
                )}
                <p className="text-[11px]">
                  {mode === 'image'
                    ? images.length > 0
                      ? `已配置 ${images.length} 张图片`
                      : '封面预览区'
                    : videoPath || '视频封面预览区'}
                </p>
              </div>
            )}
          </div>
          <div className="p-3.5 space-y-1.5">
            <div className="text-sm font-semibold text-slate-900 line-clamp-2">
              {title || '这里显示笔记标题'}
            </div>
            <div className="text-xs text-slate-600 line-clamp-3 whitespace-pre-line">
              {content || '这里显示正文内容...'}
            </div>
            {tags.length > 0 && (
              <div className="flex flex-wrap gap-1 pt-1">
                {tags.map((t) => (
                  <span key={t} className="text-[11px] text-sky-600">
                    #{t}
                  </span>
                ))}
              </div>
            )}
          </div>
        </div>
      </div>
    </div>
  )
}
