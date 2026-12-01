// 阶段条的状态推导：纯函数，方便单测。
//
// 规则：当前阶段永远高亮；已完成只看后端事实（有没有成本、有没有选定报价、
// 有没有采纳），拿不到就保持 todo，不假装打勾。

export type StageKey = 'validate' | 'cost' | 'supply' | 'decide'
export type StageState = 'done' | 'current' | 'todo'

export type Stage = {
	key: StageKey
	num: string
	label: string
	hint: string
}

// 编号从 2 起：1 是识别（对话页），阶段条只覆盖它之后的四步。
export const STAGES: Stage[] = [
	{ key: 'validate', num: '2', label: '验证', hint: '五维评分与结论' },
	{ key: 'cost', num: '3', label: '测算', hint: '单台成本与毛利率' },
	{ key: 'supply', num: '4', label: '比价', hint: '供应商报价' },
	{ key: 'decide', num: '5', label: '决策', hint: '报告与采纳' },
]

export type StepperFacts = {
	current: StageKey
	costDone?: boolean
	supplyDone?: boolean
	adopted?: boolean
}

export function stageState(stage: StageKey, facts: StepperFacts): StageState {
	if (stage === facts.current) return 'current'
	if (stage === 'validate' || stage === 'cost') return facts.costDone ? 'done' : 'todo'
	if (stage === 'supply') return facts.supplyDone ? 'done' : 'todo'
	return facts.adopted ? 'done' : 'todo'
}
