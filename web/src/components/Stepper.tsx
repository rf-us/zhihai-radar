import { Link } from '../router'

// #27 阶段条：识别 → 验证 → 测算 → 比价 → 决策。
//
// 放在验证卡 / 成本 / 比价 / 决策四张页面顶部，让流程长在界面上，
// 用户不再需要记住"下一步去哪"。完成状态由数据推导（是否有成本、
// 是否选定报价、是否已采纳），传入的页面只知道多少就传多少：
// 未知的阶段保持 todo，不假装打勾。
//
// 阶段条是导航不是门禁：允许自由跳转，但"当前"阶段始终高亮。

type Stage = {
  key: 'validate' | 'cost' | 'supply' | 'decide'
  num: string
  label: string
  hint: string
}

// 编号从 2 起：1 是识别（对话页），阶段条只覆盖它之后的四步。
const STAGES: Stage[] = [
  { key: 'validate', num: '2', label: '验证', hint: '五维评分与结论' },
  { key: 'cost', num: '3', label: '测算', hint: '单台成本与毛利率' },
  { key: 'supply', num: '4', label: '比价', hint: '供应商报价' },
  { key: 'decide', num: '5', label: '决策', hint: '报告与采纳' },
]

type Props = {
  id: string
  current: Stage['key']
  costDone?: boolean
  supplyDone?: boolean
  adopted?: boolean
}

function stateOf(stage: Stage['key'], props: Props): 'done' | 'current' | 'todo' {
  if (stage === props.current) return 'current'
  if (stage === 'validate' || stage === 'cost') return props.costDone ? 'done' : 'todo'
  if (stage === 'supply') return props.supplyDone ? 'done' : 'todo'
  return props.adopted ? 'done' : 'todo'
}

export default function Stepper({ id, current, costDone, supplyDone, adopted }: Props) {
  const base = `/opportunity/${encodeURIComponent(id)}`
  return (
    <nav className="stepper" aria-label="选品流程进度">
      <ol>
        {STAGES.map((stage) => {
          const state = stateOf(stage.key, { id, current, costDone, supplyDone, adopted })
          return (
            <li key={stage.key} className={`stepper__item stepper__item--${state}`}>
              <Link to={stage.key === 'validate' ? base : `${base}/${stage.key}`}>
                <span className="stepper__dot" aria-hidden="true">
                  {state === 'done' ? '✓' : stage.num}
                </span>
                <span className="stepper__text">
                  <span className="stepper__label">{stage.label}</span>
                  <span className="stepper__hint">{stage.hint}</span>
                </span>
              </Link>
            </li>
          )
        })}
      </ol>
    </nav>
  )
}
