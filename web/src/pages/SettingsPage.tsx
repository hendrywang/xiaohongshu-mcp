import { useEffect, useState } from 'react'
import {
  CheckCircle2,
  Copy,
  ExternalLink,
  KeyRound,
  Link2,
  Loader2,
  LogOut,
  QrCode,
  ShieldAlert,
  Unlink,
} from 'lucide-react'
import { api, FeishuConfig, getAuthToken, LoginStatus, setAuthToken } from '../api/client'
import { UpdateCard } from '../components/UpdateCard'
import { UpdateControl } from '../hooks/useUpdate'

interface SettingsPageProps {
  loginStatus: LoginStatus | null
  onOpenLogin: () => void
  onRefreshLogin: () => void
  update: UpdateControl
  onNotify: (type: 'success' | 'error' | 'info', msg: string) => void
}

export function SettingsPage({
  loginStatus,
  onOpenLogin,
  onRefreshLogin,
  update,
  onNotify,
}: SettingsPageProps) {
  const [token, setToken] = useState(getAuthToken())
  const [clearing, setClearing] = useState(false)

  // 飞书 OAuth 配置
  const [feishuCfg, setFeishuCfg] = useState<FeishuConfig | null>(null)
  const [appId, setAppId] = useState('')
  const [appSecret, setAppSecret] = useState('')
  const [sheetUrl, setSheetUrl] = useState('')
  const [savingFeishu, setSavingFeishu] = useState(false)
  const [connectingFeishu, setConnectingFeishu] = useState(false)

  const loadFeishu = async () => {
    try {
      const cfg = await api.getFeishuConfig()
      setFeishuCfg(cfg)
      setAppId(cfg.app_id || '')
      setSheetUrl(cfg.default_sheet_url || '')
    } catch {
      // ignore
    }
  }

  useEffect(() => {
    loadFeishu()
  }, [])

  const handleSaveToken = () => {
    setAuthToken(token)
    onNotify('success', token.trim() ? 'API Token 已保存到本地浏览器' : '已清除 API Token')
    onRefreshLogin()
  }

  const handleDeleteCookies = async () => {
    setClearing(true)
    try {
      await api.deleteCookies()
      onNotify('success', '已清除服务端 Cookies，登录态已重置')
      onRefreshLogin()
    } catch (e: any) {
      onNotify('error', e?.message || '清除失败')
    } finally {
      setClearing(false)
    }
  }

  const handleSaveFeishu = async () => {
    setSavingFeishu(true)
    try {
      const cfg = await api.updateFeishuConfig({
        app_id: appId.trim(),
        app_secret: appSecret.trim() || undefined,
        default_sheet_url: sheetUrl.trim(),
      })
      setFeishuCfg(cfg)
      setAppSecret('')
      onNotify('success', '飞书应用配置已保存')
    } catch (e: any) {
      onNotify('error', e?.message || '保存飞书配置失败')
    } finally {
      setSavingFeishu(false)
    }
  }

  const handleConnectFeishu = async () => {
    setConnectingFeishu(true)
    try {
      if (appId.trim() && (appSecret.trim() || feishuCfg?.has_secret)) {
        await api.updateFeishuConfig({
          app_id: appId.trim(),
          app_secret: appSecret.trim() || undefined,
          default_sheet_url: sheetUrl.trim(),
        })
      }
      const res = await api.getFeishuOAuthUrl()
      window.location.href = res.authorize_url
    } catch (e: any) {
      onNotify('error', e?.message || '无法发起飞书授权')
      setConnectingFeishu(false)
    }
  }

  const handleDisconnectFeishu = async () => {
    try {
      const cfg = await api.disconnectFeishu()
      setFeishuCfg(cfg)
      onNotify('success', '已断开飞书账号授权')
    } catch (e: any) {
      onNotify('error', e?.message || '断开失败')
    }
  }

  const handleCopyCallback = async () => {
    if (!feishuCfg?.callback_url) return
    await navigator.clipboard.writeText(feishuCfg.callback_url)
    onNotify('success', '重定向回调地址已复制')
  }

  return (
    <div className="max-w-3xl space-y-6">
      {/* 账号登录状态 */}
      <div className="rounded-2xl bg-white border border-slate-200/90 p-6 shadow-xs space-y-4">
        <h2 className="text-base font-semibold text-slate-900">小红书账号会话</h2>
        <div className="flex flex-wrap items-center justify-between gap-4 rounded-xl bg-slate-50 border border-slate-200/80 p-4">
          <div className="flex items-center gap-3">
            {loginStatus?.is_logged_in ? (
              <CheckCircle2 className="h-6 w-6 text-emerald-500" />
            ) : (
              <ShieldAlert className="h-6 w-6 text-amber-500" />
            )}
            <div>
              <div className="text-sm font-semibold text-slate-900">
                {loginStatus?.is_logged_in
                  ? `已登录：${loginStatus.username || '小红书账号'}`
                  : '当前未登录或会话已过期'}
              </div>
              <div className="text-xs text-slate-500">
                {loginStatus?.user_id ? `UserID: ${loginStatus.user_id}` : '扫码后自动保存 cookies.json'}
              </div>
            </div>
          </div>

          <div className="flex items-center gap-2">
            <button
              onClick={onOpenLogin}
              className="inline-flex items-center gap-1.5 rounded-xl bg-[#FF2442] px-4 py-2 text-xs font-medium text-white hover:bg-[#E61E3B] cursor-pointer"
            >
              <QrCode className="h-3.5 w-3.5" />
              扫码登录
            </button>
            <button
              onClick={handleDeleteCookies}
              disabled={clearing}
              className="inline-flex items-center gap-1.5 rounded-xl border border-slate-200 bg-white px-3.5 py-2 text-xs font-medium text-slate-600 hover:bg-rose-50 hover:text-rose-600 hover:border-rose-200 transition cursor-pointer"
            >
              <LogOut className="h-3.5 w-3.5" />
              重置 Cookie
            </button>
          </div>
        </div>
      </div>

      <UpdateCard update={update} onNotify={onNotify} />

      {/* 飞书 OAuth 授权与表格同步 */}
      <div className="rounded-2xl bg-white border border-slate-200/90 p-6 shadow-xs space-y-5">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div>
            <h2 className="text-base font-semibold text-slate-900 flex items-center gap-2">
              <span className="inline-flex h-6 w-6 items-center justify-center rounded-lg bg-[#3370FF]/10 text-[#3370FF] text-xs font-bold">
                飞
              </span>
              飞书 OAuth 授权与表格同步
            </h2>
            <p className="text-xs text-slate-500 mt-0.5">
              通过 OAuth 复用你 Chrome 里已登录的飞书身份，一键将采集结果（含插图和截图）追加写入飞书电子表格
            </p>
          </div>
          {feishuCfg?.connected ? (
            <span className="inline-flex items-center gap-1.5 rounded-full bg-emerald-50 border border-emerald-200 px-3 py-1 text-xs font-medium text-emerald-700">
              <CheckCircle2 className="h-3.5 w-3.5" />
              已连接{feishuCfg.user_name ? `：${feishuCfg.user_name}` : ''}
            </span>
          ) : (
            <span className="inline-flex items-center gap-1.5 rounded-full bg-amber-50 border border-amber-200 px-3 py-1 text-xs font-medium text-amber-700">
              未授权
            </span>
          )}
        </div>

        {/* 简要 3 步配置指引 */}
        <div className="rounded-xl bg-[#3370FF]/5 border border-[#3370FF]/15 p-4 text-xs text-slate-700 space-y-1.5 leading-relaxed">
          <div className="font-semibold text-[#3370FF]">首次配置指引（1 分钟完成）</div>
          <div>
            1. 打开{' '}
            <a
              href="https://open.feishu.cn/app"
              target="_blank"
              rel="noreferrer"
              className="text-[#3370FF] underline inline-flex items-center gap-0.5"
            >
              飞书开放平台 <ExternalLink className="h-3 w-3" />
            </a>{' '}
            创建企业自建应用，在「凭证与基础信息」复制 <b>App ID</b> 和 <b>App Secret</b>。
          </div>
          <div>
            2. 在「权限管理」为用户身份（User Access Token）开通权限：
            <code className="mx-1 bg-white px-1.5 py-0.5 rounded border border-slate-200">
              wiki:wiki:readonly
            </code>
            <code className="mx-1 bg-white px-1.5 py-0.5 rounded border border-slate-200">
              sheets:spreadsheet
            </code>
            <code className="mx-1 bg-white px-1.5 py-0.5 rounded border border-slate-200">
              offline_access
            </code>
            （开通后发布一个版本即可生效）。
          </div>
          <div className="flex flex-wrap items-center gap-1.5">
            <span>3. 在「安全设置 → 重定向 URL」添加本机回调地址：</span>
            <code className="bg-white px-2 py-0.5 rounded border border-slate-200 font-mono text-[11px]">
              {feishuCfg?.callback_url || 'http://localhost:18060/api/v1/feishu/oauth/callback'}
            </code>
            <button
              onClick={handleCopyCallback}
              className="inline-flex items-center gap-1 rounded-md bg-white border border-slate-200 px-2 py-0.5 text-[11px] text-slate-600 hover:bg-slate-50 cursor-pointer"
            >
              <Copy className="h-3 w-3" />
              复制
            </button>
          </div>
        </div>

        <div className="grid grid-cols-1 sm:grid-cols-2 gap-4">
          <div>
            <label className="block text-xs font-medium text-slate-700 mb-1.5">App ID</label>
            <input
              type="text"
              value={appId}
              onChange={(e) => setAppId(e.target.value)}
              placeholder="cli_xxxxxxxxxxxxx"
              className="w-full rounded-xl border border-slate-200 px-3.5 py-2 text-sm font-mono focus:border-[#3370FF] focus:outline-none"
            />
          </div>
          <div>
            <label className="block text-xs font-medium text-slate-700 mb-1.5">
              App Secret {feishuCfg?.has_secret && <span className="text-emerald-600 font-normal">（已保存，留空不修改）</span>}
            </label>
            <input
              type="password"
              value={appSecret}
              onChange={(e) => setAppSecret(e.target.value)}
              placeholder={feishuCfg?.has_secret ? '••••••••••••••••' : '填写 App Secret'}
              className="w-full rounded-xl border border-slate-200 px-3.5 py-2 text-sm font-mono focus:border-[#3370FF] focus:outline-none"
            />
          </div>
        </div>

        <div>
          <label className="block text-xs font-medium text-slate-700 mb-1.5">
            默认目标飞书表格链接（支持 /wiki/ 或 /sheets/）
          </label>
          <input
            type="text"
            value={sheetUrl}
            onChange={(e) => setSheetUrl(e.target.value)}
            placeholder="https://my.feishu.cn/wiki/..."
            className="w-full rounded-xl border border-slate-200 px-3.5 py-2 text-xs font-mono focus:border-[#3370FF] focus:outline-none"
          />
        </div>

        <div className="flex flex-wrap items-center justify-between gap-3 pt-2 border-t border-slate-100">
          <div className="flex items-center gap-2">
            <button
              onClick={handleSaveFeishu}
              disabled={savingFeishu}
              className="rounded-xl bg-slate-900 px-4 py-2 text-xs font-medium text-white hover:bg-slate-800 disabled:opacity-50 cursor-pointer"
            >
              {savingFeishu ? '保存中...' : '保存配置'}
            </button>
            {feishuCfg?.connected && (
              <button
                onClick={handleDisconnectFeishu}
                className="inline-flex items-center gap-1.5 rounded-xl border border-slate-200 px-3.5 py-2 text-xs font-medium text-slate-600 hover:bg-rose-50 hover:text-rose-600 cursor-pointer"
              >
                <Unlink className="h-3.5 w-3.5" />
                断开授权
              </button>
            )}
          </div>

          <button
            onClick={handleConnectFeishu}
            disabled={connectingFeishu || !appId.trim() || (!appSecret.trim() && !feishuCfg?.has_secret)}
            className="inline-flex items-center gap-2 rounded-xl bg-[#3370FF] px-5 py-2 text-xs font-medium text-white hover:bg-[#245BDB] disabled:opacity-45 disabled:cursor-not-allowed transition cursor-pointer"
          >
            {connectingFeishu ? (
              <Loader2 className="h-3.5 w-3.5 animate-spin" />
            ) : (
              <Link2 className="h-3.5 w-3.5" />
            )}
            {feishuCfg?.connected ? '重新授权飞书账号' : '连接飞书账号 (OAuth)'}
          </button>
        </div>
      </div>

      {/* Bearer Token 配置 */}
      <div className="rounded-2xl bg-white border border-slate-200/90 p-6 shadow-xs space-y-3">
        <div className="flex items-center gap-2">
          <KeyRound className="h-4 w-4 text-slate-500" />
          <h3 className="text-sm font-semibold text-slate-900">接口鉴权 Token（可选）</h3>
        </div>
        <p className="text-xs text-slate-500">
          如果启动服务端时配置了 <code className="bg-slate-100 px-1.5 py-0.5 rounded">-token</code> 或{' '}
          <code className="bg-slate-100 px-1.5 py-0.5 rounded">AUTH_TOKEN</code>，请在此填写对应 Bearer Token。
        </p>
        <div className="flex gap-2">
          <input
            type="password"
            value={token}
            onChange={(e) => setToken(e.target.value)}
            placeholder="留空则不发送 Authorization 请求头"
            className="flex-1 rounded-xl border border-slate-200 px-3.5 py-2 text-sm focus:border-[#FF2442] focus:outline-none"
          />
          <button
            onClick={handleSaveToken}
            className="rounded-xl bg-slate-900 px-4 py-2 text-xs font-medium text-white hover:bg-slate-800 cursor-pointer"
          >
            保存
          </button>
        </div>
      </div>
    </div>
  )
}
