import { useEffect, useRef, useState, type ReactNode } from 'react'
import type { DialogueSummary } from '../api/dialogue'

const narrow = '(max-width: 1050px)'
const labels: Record<DialogueSummary['status'], string> = {
  collecting: '草稿', ready: '待分析', analyzing: '分析中', done: '已出报告',
}
const timestamp = new Intl.DateTimeFormat('zh-CN', {
  year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', hour12: false,
})
const shortDate = new Intl.DateTimeFormat('zh-CN', { month: 'numeric', day: 'numeric' })
const shortTime = new Intl.DateTimeFormat('zh-CN', { hour: '2-digit', minute: '2-digit', hour12: false })

export default function DialogueHistory({ entries, state, selected, disabled, error, select, retry, head, children }: {
  entries: DialogueSummary[]
  state: 'loading' | 'ready' | 'error'
  selected?: string
  disabled: boolean
  error: string
  select: (id: string | null) => Promise<boolean>
  retry: () => void
  head: (controls: { history: ReactNode; create: ReactNode }) => ReactNode
  children: ReactNode
}) {
  const [expanded, setExpanded] = useState(true)
  const [mobile, setMobile] = useState(() => window.matchMedia(narrow).matches)
  const [drawerOpen, setDrawerOpen] = useState(false)
  const drawer = useRef<HTMLDialogElement>(null)
  const trigger = useRef<HTMLButtonElement>(null)
  const content = useRef<HTMLDivElement>(null)
  const focusContentOnClose = useRef(false)

  useEffect(() => {
    const media = window.matchMedia(narrow)
    const change = () => {
      setMobile(media.matches)
      if (!media.matches) drawer.current?.close()
    }
    media.addEventListener('change', change)
    return () => media.removeEventListener('change', change)
  }, [])

  async function choose(id: string | null) {
    const drawerWasOpen = Boolean(drawer.current?.open)
    if (drawerWasOpen) focusContentOnClose.current = true
    if (!await select(id)) {
      focusContentOnClose.current = false
      return
    }
    if (drawer.current?.open) {
      drawer.current.close()
    }
    focusHeading()
  }

  function focusHeading() {
    let tries = 0
    const focus = () => {
      const heading = document.querySelector<HTMLElement>('.dialogue-workspace .page-head__title, .dialogue .page-head__title')
      if (heading) {
        heading.focus()
        if (tries++ < 20) window.setTimeout(focus, 40)
        return
      }
      if (tries++ < 50) window.setTimeout(focus, 40)
    }
    window.setTimeout(focus, 0)
  }

  function toggle() {
    if (!mobile) {
      setExpanded(!expanded)
      return
    }
    drawer.current?.showModal()
    setDrawerOpen(true)
  }

  const list = (
    <nav aria-label="历史对话">
      {state === 'loading' && <p className="muted" role="status">正在读取对话…</p>}
      {state === 'error' && (
        <p role="status" className="muted">无法读取历史对话 <button type="button" className="btn btn--ghost btn--sm" onClick={retry}>重试</button></p>
      )}
      {state === 'ready' && entries.length === 0 && <p className="muted">开始填写后，对话会显示在这里。</p>}
      {entries.length > 0 && (
        <ul className="dialogue-history__list">
          {entries.map((entry) => {
            const date = new Date(entry.updated_at)
            return (
              <li key={entry.session_id}>
                <button type="button" className="dialogue-history__item"
                  aria-current={selected === entry.session_id ? 'true' : undefined}
                  disabled={disabled} onClick={() => void choose(entry.session_id)}>
                  <strong title={entry.title}>{entry.title}</strong>
                  <span>{labels[entry.status]}</span>
                  <time dateTime={entry.updated_at} aria-label={timestamp.format(date)} title={timestamp.format(date)}>
                    {date.toDateString() === new Date().toDateString() ? shortTime.format(date) : shortDate.format(date)}
                  </time>
                </button>
              </li>
            )
          })}
        </ul>
      )}
    </nav>
  )

  const historyControl = (
    <button type="button" className="icon-btn dialogue-history__toggle" ref={trigger} onClick={toggle}
      aria-label="历史对话" title={mobile || !expanded ? '展开历史对话' : '收起历史对话'}
      aria-expanded={mobile ? drawerOpen : expanded}
      aria-controls={mobile ? 'history-drawer' : 'history-panel'}
      aria-haspopup={mobile ? 'dialog' : undefined}>
      <svg viewBox="0 0 20 20" aria-hidden="true">
        <rect x="2.75" y="3.25" width="14.5" height="13.5" rx="2.25" />
        <path d="M7.4 3.5v13M4.9 6.8h.1m0 3h.1m0 3h.1" />
      </svg>
    </button>
  )
  const createControl = (
    <button type="button" className="icon-btn" aria-label="新建对话" title="新建对话"
      disabled={disabled} onClick={() => void choose(null)}>
      <svg viewBox="0 0 20 20" aria-hidden="true">
        <path d="M10 4.25v11.5M4.25 10h11.5" />
      </svg>
    </button>
  )

  return (
    <div className={`dialogue-workspace${expanded ? ' dialogue-workspace--expanded' : ''}`}>
      <div className="dialogue-workspace__head">
        {head({ history: historyControl, create: createControl })}
      </div>
      {!mobile && expanded && (
        <aside className="dialogue-history" aria-label="对话切换">
          <div className="dialogue-history__label" aria-hidden="true">对话历史</div>
          <div id="history-panel">
            {error && <p className="dialogue__error" role="alert">{error}</p>}
            {list}
          </div>
        </aside>
      )}
      <div className="dialogue-workspace__content" ref={content}>{children}</div>
      {mobile && (
        <dialog id="history-drawer" className="dialogue-history__drawer" ref={drawer} aria-labelledby="history-drawer-title"
          onClose={() => {
            setDrawerOpen(false)
            if (focusContentOnClose.current) {
              focusContentOnClose.current = false
              focusHeading()
            } else {
              trigger.current?.focus()
            }
          }}>
          <div className="dialogue-history__drawer-head">
            <h2 id="history-drawer-title">历史对话</h2>
            <button type="button" className="btn btn--ghost" onClick={() => drawer.current?.close()}>关闭</button>
          </div>
          {error && <p className="dialogue__error" role="alert">{error}</p>}
          {list}
        </dialog>
      )}
    </div>
  )
}
