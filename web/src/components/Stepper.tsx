import { Link } from '../router'
import { STAGES, stageState, type StageKey } from './stepperState'

// #27 阶段条：识别 → 验证 → 测算 → 比价 → 决策。
//
// 放在验证卡 / 成本 / 比价 / 决策四张页面顶部，让流程长在界面上，
// 用户不再需要记住"下一步去哪"。完成状态由数据推导（是否有成本、
// 是否选定报价、是否已采纳），传入的页面只知道多少就传多少：
// 未知的阶段保持 todo，不假装打勾。
//
// 阶段条是导航不是门禁：允许自由跳转，但"当前"阶段始终高亮。
// 状态推导在 stepperState.ts，是纯函数，有单测覆盖。

type Props = {
  id: string
  current: StageKey
  costDone?: boolean
  supplyDone?: boolean
  adopted?: boolean
}

export default function Stepper({ id, current, costDone, supplyDone, adopted }: Props) {
  const base = `/opportunity/${encodeURIComponent(id)}`
  return (
    <nav className="stepper" aria-label="选品流程进度">
      <ol>
        {STAGES.map((stage) => {
          const state = stageState(stage.key, { current, costDone, supplyDone, adopted })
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
