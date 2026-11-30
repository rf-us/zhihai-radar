import { Link } from '../router'

// #27 全流程阶段导航。
// 六个阶段固定：识别 → 验证 → 测算 → 比价 → 报告 → 采纳。
// 阶段之间存在"成本先行、比价可选"的关系：测算完成后才算走过测算，
// 比价与报告/采纳在成本未完成时仍可进入，但会标出未完成的阶段。
// current 为当前阶段索引（0 起）；done 为已经完成的阶段索引集合。
// 已完成的阶段可点击回跳，当前阶段高亮，未完成阶段只作展示（避免跳步造成误解）。

const STEPS = ['识别', '验证', '测算', '比价', '报告', '采纳'] as const

type Props = {
  id?: string | number
  current: number
  done?: number[]
  /** 未登录/加载中的对话页传空；业务页传机会 id 以生成各阶段链接。 */
  compact?: boolean
}

export default function FlowSteps({ id, current, done = [], compact = false }: Props) {
  const base = id !== undefined ? `/opportunity/${encodeURIComponent(String(id))}` : ''
  const href = (index: number): string | null => {
    if (index === 0) return '/'
    if (!base) return null
    switch (index) {
      case 1: return base
      case 2: return `${base}/cost`
      case 3: return `${base}/supply`
      case 4: return `${base}/report`
      default: return null // 采纳是验证卡上的动作，不作为独立路由
    }
  }

  return (
    <nav className={compact ? 'flow-steps flow-steps--compact' : 'flow-steps'} aria-label="选品流程阶段">
      <ol className="flow-steps__list">
        {STEPS.map((label, index) => {
          const state = index === current ? 'current' : done.includes(index) ? 'done' : 'todo'
          const target = done.includes(index) ? href(index) : null
          const content = (
            <>
              <span className="flow-steps__dot" aria-hidden="true">{state === 'done' ? '✓' : index + 1}</span>
              <span className="flow-steps__label">{label}</span>
            </>
          )
          return (
            <li className={`flow-steps__item flow-steps__item--${state}`} key={label}>
              {target ? <Link className="flow-steps__link" to={target}>{content}</Link>
                : <span className="flow-steps__link flow-steps__link--static">{content}</span>}
              {index < STEPS.length - 1 ? <span className="flow-steps__line" aria-hidden="true" /> : null}
            </li>
          )
        })}
      </ol>
      <p className="flow-steps__hint muted">
        当前：{STEPS[current]} · {current === 5 ? '落地动作' : '按步骤推进即可，已完成的阶段可点回去查看'}
      </p>
    </nav>
  )
}
