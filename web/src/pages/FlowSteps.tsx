import { Link } from '../router'

// #27 全流程阶段导航。
// 六个阶段固定：识别 → 验证 → 测算 → 比价 → 报告 → 采纳。
//
// 完成状态只认真实事实，绝不硬编码：
//   识别/验证 = 机会已创建；测算 = scores.cost 非空；比价 = 有选定报价；
//   采纳 = 有成功写回（前端暂无该数据源，拿不到就不标，避免骗人）。
// 报告是可重复生成的产出、不是门槛，所以既不标完成，也不因它改变其他步。
// 当前步由 current 高亮；其余步按事实判定，拿不到事实就按未完成处理。

const STEPS = ['识别', '验证', '测算', '比价', '报告', '采纳'] as const

export type FlowProgress = {
  /** 机会已创建：识别与验证两步完成。 */
  detail?: boolean
  /** scores.cost 非空，成本已测算并回写。 */
  cost?: boolean
  /** 存在选定的供应商报价。 */
  quote?: boolean
  /** 成功采纳写回 RFERP；前端拿不到时留空，不标完成。 */
  adopted?: boolean
}

type Props = {
  id?: string | number
  current: number
  progress?: FlowProgress
  /** 对话页用紧凑版：只展示链条，不显示阶段说明。 */
  compact?: boolean
}

export default function FlowSteps({ id, current, progress = {}, compact = false }: Props) {
  const base = id !== undefined ? `/opportunity/${encodeURIComponent(String(id))}` : ''
  const hasDetail = !!progress.detail

  const done: number[] = []
  if (hasDetail) done.push(0, 1)
  if (progress.cost) done.push(2)
  if (progress.quote) done.push(3)
  if (progress.adopted) done.push(5)

  // 报告随时可看（验证卡、成本页都有报告入口），不是"完成"门槛；
  // 采纳是验证卡上的动作而非独立路由，所以没有可跳链接。
  const href = (index: number): string | null => {
    if (index === 0) return '/'
    if (!base) return null
    switch (index) {
      case 1: return base
      case 2: return progress.cost ? `${base}/cost` : null
      case 3: return progress.quote ? `${base}/supply` : null
      case 4: return base ? `${base}/report` : null
      default: return null
    }
  }
  const canVisit = (index: number): boolean => {
    if (index === 0) return true
    if (!hasDetail) return false
    if (index === 1 || index === 4) return true
    return done.includes(index)
  }

  return (
    <nav className={compact ? 'flow-steps flow-steps--compact' : 'flow-steps'} aria-label="选品流程阶段">
      <ol className="flow-steps__list">
        {STEPS.map((label, index) => {
          const state = index === current ? 'current' : done.includes(index) ? 'done' : 'todo'
          const target = canVisit(index) ? href(index) : null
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
        当前：{STEPS[current]} · {current === 5 ? '落地动作' : '按步骤推进即可，已完成或可查看的阶段可点'}
      </p>
    </nav>
  )
}
