import { useEffect, useState, type FormEvent } from 'react'
import { api } from '../api/client'
import { useAuth } from '../auth'
import { useQuery } from '../router'

type SetupStatus = {
  reachable: boolean
  needsSetup: boolean
  tokenRequired?: boolean
  /** 桌面端已自动建好演示账号时返回，用于预填，评委只需点登录。 */
  demoAccount?: { username: string; password: string }
}

/** 知乎 OAuth 是否可用：app_id/key/回调三者齐全时后端才返回 true。 */
type AuthConfig = { enabled: boolean }

// 登录页兼首次使用向导。
//
// 全新安装的运行环境里没有账号，此时登录必然失败。页面先问一句
// /api/setup/status：需要初始化就把表单切成"创建管理员"，
// 一次性令牌由服务端自己读文件，不下发前端、也不需要用户去翻目录。
export default function LoginPage() {
  const { login, setupAdmin } = useAuth()
  const next = useQuery('next')
  const [mode, setMode] = useState<'checking' | 'login' | 'setup'>('checking')
  const [username, setUsername] = useState('')
  const [password, setPassword] = useState('')
  const [confirm, setConfirm] = useState('')
  const [displayName, setDisplayName] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const [prefilled, setPrefilled] = useState(false)
  const [oauthEnabled, setOauthEnabled] = useState(false)

  useEffect(() => {
    let alive = true
    api
      .get<SetupStatus>('/api/setup/status', { skipAuthRedirect: true })
      .then((res) => {
        if (!alive) return
        if (res.needsSetup) {
          setMode('setup')
          setUsername('admin')
        } else {
          // 演示账号由客户端首启自动创建：直接填好，评委点一下就能进。
          if (res.demoAccount) {
            setUsername(res.demoAccount.username)
            setPassword(res.demoAccount.password)
            setPrefilled(true)
          }
          setMode('login')
        }
      })
      // 问不到就按普通登录处理：不能因为探测失败把用户挡在门外。
      .catch(() => { if (alive) setMode('login') })
    // 后端没配 App ID/Key 时返回 enabled=false，入口保持隐藏；探测失败按隐藏处理。
    api
      .get<AuthConfig>('/api/auth/config', { skipAuthRedirect: true })
      .then((res) => { if (alive) setOauthEnabled(!!res.enabled) })
      .catch(() => { if (alive) setOauthEnabled(false) })
    return () => { alive = false }
  }, [])

  async function onSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    setError('')
    if (mode === 'setup' && password !== confirm) {
      setError('两次输入的密码不一致')
      return
    }
    setBusy(true)
    try {
      if (mode === 'setup') {
        await setupAdmin(username.trim(), password, displayName.trim())
      } else {
        await login(username.trim(), password)
      }
      // 成功后由 App 的守卫按 ?next= 回跳。
    } catch (err) {
      setError(err instanceof Error ? err.message : mode === 'setup' ? '创建管理员失败' : '登录失败')
    } finally {
      setBusy(false)
    }
  }

  const setup = mode === 'setup'

  return (
    <div className="login">
      <div className="login__card">
        <div className="brand">
          <img className="brand__mark" src={`${import.meta.env.BASE_URL}favicon.svg`} alt="" />
          <div>
            <h1 className="brand__name">知海选品雷达</h1>
            <p className="brand__tagline">把知乎上的真实讨论,变成可验证的出海选品结论。</p>
          </div>
        </div>

        {mode === 'checking' ? <p className="muted">正在检查运行环境…</p> : null}

        {prefilled ? (
          <p className="login__setup-hint">
            演示账号已填好，直接点「登录」即可。密码可在 ERP 的用户管理里改。
          </p>
        ) : null}

        {setup ? (
          <p className="login__setup-hint">
            这台机器的运行环境还没有账号。先建一个管理员，建完直接进入，不用再登录一次。
          </p>
        ) : null}

        {mode !== 'checking' ? (
          <form className="form" onSubmit={onSubmit}>
            <div className="field">
              <label htmlFor="username">{setup ? '管理员账号' : 'RFERP 账号'}</label>
              <input
                id="username"
                name="username"
                autoComplete="username"
                autoFocus
                value={username}
                onChange={(e) => setUsername(e.target.value)}
                placeholder={setup ? '至少 3 个字符，例如 admin' : '例如 admin'}
              />
            </div>

            {setup ? (
              <div className="field">
                <label htmlFor="display-name">显示名称（可选）</label>
                <input
                  id="display-name"
                  name="display-name"
                  value={displayName}
                  onChange={(e) => setDisplayName(e.target.value)}
                  placeholder="例如 演示管理员"
                />
              </div>
            ) : null}

            <div className="field">
              <label htmlFor="password">{setup ? '设置密码（至少 8 位）' : '密码'}</label>
              <input
                id="password"
                name="password"
                type="password"
                autoComplete={setup ? 'new-password' : 'current-password'}
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                placeholder={setup ? '至少 8 位' : '仅用于换取会话,不落盘'}
              />
            </div>

            {setup ? (
              <div className="field">
                <label htmlFor="confirm">确认密码</label>
                <input
                  id="confirm"
                  name="confirm"
                  type="password"
                  autoComplete="new-password"
                  value={confirm}
                  onChange={(e) => setConfirm(e.target.value)}
                  placeholder="再输一次"
                />
              </div>
            ) : null}

            <button className="btn btn--primary btn--block" type="submit" disabled={busy}>
              {busy ? (setup ? '正在创建…' : '正在登录…') : setup ? '创建管理员并进入' : '登录'}
            </button>
            <p className="form__error" role="alert">{error}</p>
          </form>
        ) : null}

        {oauthEnabled && !setup ? (
          <div className="login__oauth">
            <span className="login__oauth-divider">或</span>
            {/* 普通跳转而非 fetch：OAuth 授权在知乎域名完成，回调由服务端处理并写会话 Cookie。 */}
            <a className="btn btn--ghost btn--block" href="/api/auth/zhihu/start">
              使用知乎账号登录
            </a>
            <p className="login__oauth-hint">授权后只读取公开昵称与头像，不发布任何内容。</p>
          </div>
        ) : null}

        {setup ? (
          <p className="login__next">
            已经有账号了？<button type="button" className="linklike" onClick={() => { setMode('login'); setError('') }}>改用登录</button>
          </p>
        ) : null}

        {next && !setup ? <p className="login__next">登录后将返回:{next}</p> : null}
      </div>
    </div>
  )
}
