import { createContext, useContext, useEffect, useState, type ReactNode } from 'react'
import { api } from '../api/client'
import { HASH_MODE, Link } from '../router'
import type { CostRecord, OpportunityDetail, Quote } from '../types'
import { STAGES, stageState, type StageKey, type StepperFacts } from './stepperState'

const icons: Record<StageKey, React.ReactNode> = {
  dialogue: <path d="M20 11a7 7 0 0 1-7 7H5l1.9-3A7 7 0 1 1 20 11Z" />,
  validate: <><circle cx="12" cy="12" r="8" /><circle cx="12" cy="12" r="3" /><path d="M12 2v3m0 14v3M2 12h3m14 0h3" /></>,
  cost: <><rect x="6" y="3" width="12" height="18" rx="2" /><path d="M9 8h6m-6 4h1m4 0h1m-6 4h1m4 0h1" /></>,
  supply: <path d="M4 7h15m-3-3 3 3-3 3M20 17H5m3-3-3 3 3 3" />,
  decide: <path d="M8 3h6l4 4v14H6V3h2Zm6 0v5h4m-9 5h6m-6 4h6" />,
}

type Props = Omit<StepperFacts, 'adopted'> & { id?: string }

export const WorkflowAdoption = createContext({
  confirmed: new Set<string>(),
  confirm: (_id: string) => {},
})

export function WorkflowAdoptionProvider({ children }: { children: ReactNode }) {
  const [confirmed, setConfirmed] = useState(() => new Set<string>())
  return (
    <WorkflowAdoption.Provider value={{
      confirmed,
      confirm: (id) => setConfirmed((previous) => new Set(previous).add(id)),
    }}>
      {children}
    </WorkflowAdoption.Provider>
  )
}

export default function Stepper(props: Props) {
  return <OpportunityStepper key={props.id} {...props} />
}

function OpportunityStepper({ id, current, analyzed, costDone, supplyDone }: Props) {
  const [facts, setFacts] = useState<Omit<StepperFacts, 'current'>>({})
  const { confirmed } = useContext(WorkflowAdoption)
  const confirmedHere = id ? confirmed.has(id) : false
  const [adopted, setAdopted] = useState(false)
  const base = id ? `/opportunity/${encodeURIComponent(id)}` : ''

  useEffect(() => {
    if (!id) return
    let active = true
    const endpoint = `/api/opportunities/${encodeURIComponent(id)}`
    function read<Result>(url: string, key: 'analyzed' | 'costDone' | 'supplyDone', check: (value: Result) => boolean) {
      void api.get<Result>(url).then((value) => {
        if (active) setFacts((previous) => ({ ...previous, [key]: check(value) }))
      }).catch(() => undefined)
    }
    if (analyzed === undefined) {
      read<OpportunityDetail>(`/api/opportunity?id=${encodeURIComponent(id)}`, 'analyzed',
        ({ opportunity }) => String(opportunity?.id) === id && Number.isFinite(opportunity.scores?.overall))
    }
    if (costDone === undefined) {
      read<CostRecord | { cost: null }>(`${endpoint}/cost`, 'costDone', (record) => 'bom' in record)
    }
    if (supplyDone === undefined) {
      read<Quote[] | null>(`${endpoint}/quotes`, 'supplyDone', (quotes) => quotes?.some(({ selected }) => selected) ?? false)
    }
    return () => { active = false }
  }, [id, analyzed, costDone, supplyDone])

  useEffect(() => {
    if (!id || HASH_MODE) return
    let active = true
    void api.get<{ adoption: unknown }>(`/api/opportunities/${encodeURIComponent(id)}/adoption`)
      .then((response) => { if (active) setAdopted(Boolean(response.adoption)) })
      .catch(() => { if (active) setAdopted(false) })
    return () => { active = false }
  }, [id, confirmedHere])

  return (
    <nav className="stepper" aria-label="选品流程进度">
      <ol>
        {STAGES.map(({ key, label }) => {
          const state = stageState(key, {
            current, adopted: HASH_MODE ? confirmedHere : adopted,
            analyzed: analyzed ?? facts.analyzed,
            costDone: costDone ?? facts.costDone,
            supplyDone: supplyDone ?? facts.supplyDone,
          })
          const content = <>
            <svg viewBox="0 0 24 24" aria-hidden="true">{icons[key]}</svg>
            <span className="stepper__label">{label}</span>
            {state.complete && <span className="stepper__sr">，已完成</span>}
          </>
          const to = key === 'dialogue'
            ? (id && !HASH_MODE ? `/?editOpportunity=${encodeURIComponent(id)}` : '/')
            : key === 'validate' ? base : `${base}/${key}`
          return (
            <li key={key} data-complete={state.complete || undefined}>
              {state.current || (!state.reachable && key !== 'dialogue') ? (
                <span className="stepper__stage" aria-current={state.current ? 'step' : undefined}
                  aria-disabled={!state.current || undefined}>{content}</span>
              ) : (
                <Link className="stepper__stage" to={to}>{content}</Link>
              )}
            </li>
          )
        })}
      </ol>
    </nav>
  )
}
