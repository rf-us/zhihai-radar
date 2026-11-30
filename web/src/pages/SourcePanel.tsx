import { useCallback, useEffect, useRef, useState } from 'react'
import { api } from '../api/client'
import type { SourceSettings } from '../types'

// 数据源切换：示例快照 ⇄ 实时知乎。
//
// 放在状态栏里，因为它和"RFERP 就绪"一样属于运行前置条件：
// 用户必须一眼看出现在的数字是实时抓的，还是离线快照回放的。
export default function SourcePanel() {
  const [open, setOpen] = useState(false)
  const [state, setState] = useState<SourceSettings | null>(null)
  const [mode, setMode] = useState<'fixture' | 'zhihu'>('fixture')
  const [secret, setSecret] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [saved, setSaved] = useState('')
  const wrapRef = useRef<HTMLDivElement | null>(null)

  const load = useCallback(async () => {
    try {
      const next = await api.get<SourceSettings>('/api/settings/source')
      setState(next)
      setMode(next.mode)
    } catch {
      setState(null)
    }
  }, [])

  useEffect(() => { void load() }, [load])

  // 点面板外面收起：状态栏是个小地方，别让浮层挡住页面。
  useEffect(() => {
    if (!open) return
    const onDown = (e: MouseEvent) => {
      if (wrapRef.current && !wrapRef.current.contains(e.target as Node)) setOpen(false)
    }
    document.addEventListener('mousedown', onDown)
    return () => document.removeEventListener('mousedown', onDown)
  }, [open])

  async function save() {
    setError('')
    setSaved('')
    setBusy(true)
    try {
      const next = await api.put<SourceSettings>('/api/settings/source', { mode, secret: secret.trim() })
      setState(next)
      setSecret('')
      setSaved(next.mode === 'zhihu' ? '已切到实时知乎，下一个分析会用实时数据' : '已切回示例快照')
    } catch (err) {
      setError(err instanceof Error ? err.message : '保存失败')
    } finally {
      setBusy(false)
    }
  }

  const live = state?.mode === 'zhihu'
  const keywords = state?.builtinKeywords ?? []

  return (
    <div className="source-panel-wrap" ref={wrapRef}>
      <button
        type="button"
        className={live ? 'badge badge--ok source-trigger' : 'badge badge--muted source-trigger'}
        onClick={() => setOpen((v) => !v)}
        aria-expanded={open}
      >
        数据源：{live ? '实时知乎' : '示例快照'}
      </button>

      {open ? (
        <div className="source-panel" role="dialog" aria-label="数据源设置">
          <p className="source-panel__title">数据源</p>

          <label className="source-option">
            <input type="radio" name="source-mode" checked={mode === 'fixture'}
              onChange={() => { setMode('fixture'); setError(''); setSaved('') }} />
            <span>
              <b>示例快照</b>
              <em>断网可用，只覆盖内置品类</em>
            </span>
          </label>

          <label className="source-option">
            <input type="radio" name="source-mode" checked={mode === 'zhihu'}
              onChange={() => { setMode('zhihu'); setError(''); setSaved('') }} />
            <span>
              <b>实时知乎</b>
              <em>可查任意品类，需要 Access Secret</em>
            </span>
          </label>

          {mode === 'fixture' && keywords.length > 0 ? (
            <p className="source-panel__hint">
              内置品类：{keywords.join('、')}。其他品类会取不到数据。
            </p>
          ) : null}

          {mode === 'zhihu' ? (
            <div className="field source-panel__secret">
              <label htmlFor="zhihu-secret">知乎 Access Secret</label>
              <input
                id="zhihu-secret"
                type="password"
                autoComplete="off"
                value={secret}
                onChange={(e) => setSecret(e.target.value)}
                placeholder={state?.hasSecret ? `已配置（${state.secretHint ?? '来自环境变量'}），留空表示不改` : '粘贴开放平台的 Access Secret'}
              />
              <span className="source-panel__hint">
                只存本机（0600），不回传前端、不进日志。切换前会先试打一次接口。
              </span>
            </div>
          ) : null}

          <div className="row">
            <button className="btn btn--primary btn--sm" type="button" onClick={() => void save()} disabled={busy}>
              {busy ? '保存中…' : '保存'}
            </button>
            {saved ? <span className="source-panel__ok">{saved}</span> : null}
          </div>
          {error ? <p className="form__error" role="alert">{error}</p> : null}
        </div>
      ) : null}
    </div>
  )
}
