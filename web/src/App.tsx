import { useEffect, useState } from 'react'
import {
  BarChart3,
  Bell,
  CalendarClock,
  Compass,
  FileSpreadsheet,
  PenSquare,
  QrCode,
  RefreshCw,
  Settings,
  Users,
} from 'lucide-react'
import { api, LoginStatus } from './api/client'
import { LoginModal } from './components/LoginModal'
import { UpdateBanner } from './components/UpdateBanner'
import { useUpdate } from './hooks/useUpdate'
import { ExportPage } from './pages/ExportPage'
import { CustomersPage } from './pages/CustomersPage'
import { ExplorePage } from './pages/ExplorePage'
import { ReportPage } from './pages/ReportPage'
import { PublishPage } from './pages/PublishPage'
import { NotificationsPage } from './pages/NotificationsPage'
import { AnalyticsPage } from './pages/AnalyticsPage'
import { SettingsPage } from './pages/SettingsPage'

type NavKey = 'export' | 'customers' | 'report' | 'explore' | 'publish' | 'notifications' | 'analytics' | 'settings'

const NAV_ITEMS: Array<{ key: NavKey; label: string; desc: string; icon: any }> = [
  { key: 'export', label: '批量采集导表', desc: '粘贴链接自动出 Excel', icon: FileSpreadsheet },
  { key: 'customers', label: '用户管理', desc: '按微信号汇总笔记数据', icon: Users },
  { key: 'report', label: '每周汇报', desc: '周四刷新与周报导出', icon: CalendarClock },
  { key: 'explore', label: '搜索与探索', desc: '检索笔记与互动管理', icon: Compass },
  { key: 'publish', label: '内容发布台', desc: '图文与视频笔记发布', icon: PenSquare },
  { key: 'notifications', label: '消息中心', desc: '评论回复与点赞提醒', icon: Bell },
  { key: 'analytics', label: '数据看板', desc: '创作者中心指标分析', icon: BarChart3 },
  { key: 'settings', label: '账号与设置', desc: '登录、飞书与版本更新', icon: Settings },
]

export default function App() {
  const [nav, setNav] = useState<NavKey>('export')
  const update = useUpdate()
  const [loginStatus, setLoginStatus] = useState<LoginStatus | null>(null)
  const [checkingLogin, setCheckingLogin] = useState(false)
  const [loginModalOpen, setLoginModalOpen] = useState(false)
  const [pendingExportText, setPendingExportText] = useState('')
  const [toast, setToast] = useState<{ type: 'success' | 'error' | 'info'; msg: string } | null>(
    null,
  )

  const notify = (type: 'success' | 'error' | 'info', msg: string) => {
    setToast({ type, msg })
    window.setTimeout(() => {
      setToast((prev) => (prev?.msg === msg ? null : prev))
    }, 3500)
  }

  const refreshLogin = async () => {
    setCheckingLogin(true)
    try {
      const st = await api.checkLoginStatus()
      setLoginStatus(st)
    } catch {
      setLoginStatus({ is_logged_in: false })
    } finally {
      setCheckingLogin(false)
    }
  }

  useEffect(() => {
    refreshLogin()
    const params = new URLSearchParams(window.location.search)
    if (params.get('feishu') === 'connected') {
      notify('success', '飞书账号 OAuth 授权成功，现在可以直接一键写入飞书表格！')
      params.delete('feishu')
      const next = params.toString()
      window.history.replaceState({}, '', next ? `/?${next}` : '/')
    }
  }, [])

  const currentNav = NAV_ITEMS.find((i) => i.key === nav)!

  return (
    <div className="min-h-screen flex bg-[#F7F8FA] text-slate-900">
      {/* 左侧导航栏 */}
      <aside className="w-60 shrink-0 bg-white border-r border-slate-200/90 flex flex-col sticky top-0 h-screen overflow-y-auto">
        <div className="h-16 px-5 flex items-center gap-2.5 border-b border-slate-100">
          <div className="h-8 w-8 rounded-xl bg-[#FF2442] text-white font-bold text-sm flex items-center justify-center shadow-sm">
            红
          </div>
          <div>
            <div className="text-sm font-bold tracking-tight text-slate-900">XHS Studio</div>
            <div className="text-[11px] text-slate-400">小红书运营工作台</div>
          </div>
        </div>

        <nav className="flex-1 p-3 space-y-1">
          {NAV_ITEMS.map((item) => {
            const Icon = item.icon
            const active = nav === item.key
            return (
              <button
                key={item.key}
                onClick={() => setNav(item.key)}
                className={`w-full flex items-center gap-3 rounded-xl px-3.5 py-2.5 text-left transition cursor-pointer ${
                  active
                    ? 'bg-[#FF2442]/8 text-[#FF2442] font-semibold'
                    : 'text-slate-600 hover:bg-slate-100/80 hover:text-slate-900 font-medium'
                }`}
              >
                <Icon className={`h-4 w-4 shrink-0 ${active ? 'text-[#FF2442]' : 'text-slate-400'}`} />
                <div className="min-w-0">
                  <div className="text-sm leading-tight truncate">{item.label}</div>
                  <div className="text-[11px] font-normal text-slate-400 truncate mt-0.5">
                    {item.desc}
                  </div>
                </div>
              </button>
            )
          })}
        </nav>

        <div className="p-4 border-t border-slate-100 text-[11px] text-slate-400">
          Powered by xiaohongshu-mcp
        </div>
      </aside>

      {/* 右侧主区域 */}
      <div className="flex-1 flex flex-col min-w-0">
        {/* 顶栏 */}
        <header className="h-16 bg-white/90 backdrop-blur-xs border-b border-slate-200/80 px-6 flex items-center justify-between sticky top-0 z-30">
          <div>
            <h1 className="text-base font-semibold text-slate-900">{currentNav.label}</h1>
          </div>

          <div className="flex items-center gap-2.5">
            {loginStatus?.is_logged_in ? (
              <div className="inline-flex items-center gap-2 rounded-full bg-emerald-50 border border-emerald-200 px-3.5 py-1.5 text-xs font-medium text-emerald-700">
                <span className="h-2 w-2 rounded-full bg-emerald-500" />
                {loginStatus.username || '已登录'}
              </div>
            ) : (
              <button
                onClick={() => setLoginModalOpen(true)}
                className="inline-flex items-center gap-1.5 rounded-full bg-[#FF2442]/10 border border-[#FF2442]/25 px-3.5 py-1.5 text-xs font-medium text-[#FF2442] hover:bg-[#FF2442]/15 transition cursor-pointer"
              >
                <QrCode className="h-3.5 w-3.5" />
                未登录 · 点击扫码
              </button>
            )}
            <button
              onClick={refreshLogin}
              disabled={checkingLogin}
              title="刷新登录态"
              className="rounded-lg p-2 text-slate-400 hover:bg-slate-100 hover:text-slate-600 transition cursor-pointer"
            >
              <RefreshCw className={`h-4 w-4 ${checkingLogin ? 'animate-spin' : ''}`} />
            </button>
          </div>
        </header>

        {nav !== 'settings' && (
          <UpdateBanner status={update.status} onOpenSettings={() => setNav('settings')} />
        )}

        {/* 主内容区 */}
        <main className="flex-1 p-6 max-w-[1440px] w-full mx-auto">
          {nav === 'export' && (
            <ExportPage
              initialText={pendingExportText}
              onConsumeInitialText={() => setPendingExportText('')}
              onOpenSettings={() => setNav('settings')}
              onNotify={notify}
            />
          )}
          {nav === 'customers' && <CustomersPage onNotify={notify} />}
          {nav === 'report' && <ReportPage onNotify={notify} />}
          {nav === 'explore' && (
            <ExplorePage
              onSendToExport={(links) => {
                setPendingExportText(links)
                setNav('export')
                notify('info', '已将选中笔记链接带入批量采集区')
              }}
              onNotify={notify}
            />
          )}
          {nav === 'publish' && <PublishPage onNotify={notify} />}
          {nav === 'notifications' && <NotificationsPage onNotify={notify} />}
          {nav === 'analytics' && <AnalyticsPage onNotify={notify} />}
          {nav === 'settings' && (
            <SettingsPage
              loginStatus={loginStatus}
              onOpenLogin={() => setLoginModalOpen(true)}
              onRefreshLogin={refreshLogin}
              update={update}
              onNotify={notify}
            />
          )}
        </main>
      </div>

      {/* 扫码登录弹窗 */}
      <LoginModal
        open={loginModalOpen}
        onClose={() => setLoginModalOpen(false)}
        onLoggedIn={() => {
          refreshLogin()
          notify('success', '小红书扫码登录成功')
        }}
      />

      {/* 全局 Toast */}
      {toast && (
        <div
          className={`fixed bottom-6 right-6 z-50 rounded-xl px-4 py-3 text-xs font-medium shadow-lg border transition ${
            toast.type === 'success'
              ? 'bg-emerald-600 text-white border-emerald-500'
              : toast.type === 'error'
                ? 'bg-rose-600 text-white border-rose-500'
                : 'bg-slate-900 text-white border-slate-800'
          }`}
        >
          {toast.msg}
        </div>
      )}
    </div>
  )
}
