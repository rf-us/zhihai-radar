export const STAGES = [
  { key: 'dialogue', label: '对话' },
  { key: 'validate', label: '验证' },
  { key: 'cost', label: '测算' },
  { key: 'supply', label: '比价' },
  { key: 'decide', label: '决策' },
] as const

export type StageKey = typeof STAGES[number]['key']
export type StepperFacts = {
  current: StageKey
  analyzed?: boolean
  costDone?: boolean
  supplyDone?: boolean
  adopted?: boolean
}

export function stageState(stage: StageKey, facts: StepperFacts) {
  const complete = {
    dialogue: facts.analyzed,
    validate: facts.analyzed,
    cost: facts.costDone,
    supply: facts.supplyDone,
    decide: facts.adopted,
  }
  return {
    current: stage === facts.current,
    complete: Boolean(complete[stage]),
    reachable: stage === 'dialogue' || facts.analyzed === true,
  }
}
