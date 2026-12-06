import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { api } from '../api/client'
import { Link } from '../router'
import Stepper from '../components/Stepper'
import type { CostExtras, CostLine, CostRecord, OpportunityDetail, Quote } from '../types'

// #12 成本测算：use_mode=1 表示"每 Qty 台用 1 个"，单台成本 = 单价 / Qty。
// 草稿存 localStorage，刷新不丢；保存成功后显示综合分变化。

const DRAFT_PREFIX = 'radar-cost-draft-'
// 单台成本可能是 0.003 这种量级：小于一分钱时保留 4 位，否则两位。
function formatMoney(v: number): string {
  return v > 0 && v < 0.01 ? v.toFixed(4) : v.toFixed(2)
}

const MARGIN_WARN = 0.2

type Props = { id: string }

type Draft = {
  bom: CostLine[]
  extras: CostExtras
  targetPrice: string | null
  competitorMean?: number
}

function emptyDraft(): Draft {
  return {
    bom: [{ part_name: '', qty: 1, unit_price: 0, loss_rate: 0, use_mode: 0 }],
    extras: { packaging: 0, freight: 0, commission_rate: 0 },
    targetPrice: null,
  }
}

function computeLocal(draft: Draft) {
  let bomTotal = 0
  for (const l of draft.bom) {
    const perUnit = l.use_mode === 1 ? (l.qty > 0 ? 1 / l.qty : 0) : l.qty
    if (perUnit > 0 && l.unit_price >= 0) {
      bomTotal += l.unit_price * perUnit * (1 + l.loss_rate / 100)
    }
  }
  const total = bomTotal + (draft.extras.packaging || 0) + (draft.extras.freight || 0)
  const target = Number(draft.targetPrice)
  const suggested = target > 0 ? target : draft.competitorMean
    ? draft.competitorMean * 0.8 : (total > 0 ? total / 0.6 : 0)
  const net = suggested * (1 - (draft.extras.commission_rate || 0) / 100)
  const margin = suggested > 0 ? (net - total) / suggested : 0
  return { total, suggested, margin, gross: net - total }
}

// 空表不落盘：否则下次进入会读到一个"空草稿"，把服务端已存的成本挡住。
function hasContent(d: Draft): boolean {
  if ((d.targetPrice ?? '').trim()) return true
  if (d.extras.packaging || d.extras.freight || d.extras.commission_rate) return true
  return d.bom.some((l) => l.part_name.trim() !== '' || l.unit_price > 0 || l.loss_rate > 0)
}

export default function CostPage({ id }: Props) {
  const opportunityId = Number(id)
  const draftKey = DRAFT_PREFIX + id
  const hadLocalDraft = useRef(false)
  const receipt = useRef<HTMLParagraphElement>(null)
  const bomTable = useRef<HTMLTableElement>(null)
  const addButton = useRef<HTMLButtonElement>(null)
  const pendingLineFocus = useRef<number | null>(null)
  const [draft, setDraft] = useState<Draft>(() => {
    try {
      const raw = localStorage.getItem(draftKey)
      if (raw) {
        const parsed = JSON.parse(raw) as Draft
        if (Array.isArray(parsed.bom) && parsed.extras && hasContent(parsed)) {
          hadLocalDraft.current = true
          return parsed
        }
      }
    } catch { /* 草稿损坏则用空表 */ }
    return emptyDraft()
  })
  const [saved, setSaved] = useState<{ before?: number; after?: number } | null>(null)
  const [costStored, setCostStored] = useState<boolean>()
  const [plannedPrice, setPlannedPrice] = useState('')
  const [loadingPrice, setLoadingPrice] = useState(true)
  const [error, setError] = useState('')
  const [loadError, setLoadError] = useState('')
  const [bomError, setBomError] = useState('')
  const [fieldErrors, setFieldErrors] = useState<Record<string, string>>({})
  const [busy, setBusy] = useState(false)
  const [quotes, setQuotes] = useState<Quote[]>([])

  useEffect(() => {
    if (!hasContent(draft)) return
    try { localStorage.setItem(draftKey, JSON.stringify(draft)) } catch { /* 隐私模式忽略 */ }
  }, [draft, draftKey])

  useEffect(() => {
    if (!Number.isFinite(opportunityId) || opportunityId <= 0) return
    void api.get<OpportunityDetail>(`/api/opportunity?id=${opportunityId}`)
      .then(({ opportunity }) => {
        const target = opportunity.analysis?.plan?.target_cny
        if (target && target > 0) setPlannedPrice(String(target))
      })
      .catch((err: Error) => setLoadError(`未能读取分析售价，可手动填写目标售价。${err.message}`))
      .finally(() => setLoadingPrice(false))
    void api.get<Quote[]>(`/api/opportunities/${opportunityId}/quotes`)
      .then((q) => setQuotes(q ?? []))
      .catch(() => setQuotes([]))
  }, [opportunityId])

  const targetPrice = draft.targetPrice ?? plannedPrice
  const result = useMemo(() => computeLocal({ ...draft, targetPrice }), [draft, targetPrice])

  useEffect(() => {
    if (saved) receipt.current?.focus()
  }, [saved])

  useEffect(() => {
    if (pendingLineFocus.current === null) return
    const input = bomTable.current?.rows[pendingLineFocus.current + 1]?.querySelector('input')
    const control = input ?? addButton.current
    control?.focus()
    pendingLineFocus.current = null
  }, [draft.bom])

  const updateLine = (index: number, patch: Partial<CostLine>) => {
    setDraft((d) => ({ ...d, bom: d.bom.map((l, i) => i === index ? { ...l, ...patch } : l) }))
    setSaved(null)
  }
  const addLine = () => {
    pendingLineFocus.current = draft.bom.length
    setDraft((d) => ({ ...d, bom: [...d.bom, { part_name: '', qty: 1, unit_price: 0, loss_rate: 0, use_mode: 0 }] }))
    setSaved(null)
  }
  const removeLine = (index: number) => {
    pendingLineFocus.current = Math.min(index, draft.bom.length - 2)
    setDraft((d) => ({ ...d, bom: d.bom.filter((_, i) => i !== index) }))
    setFieldErrors({})
    setSaved(null)
  }

  const bringInPrice = () => {
    const selected = quotes.find((q) => q.selected)
    if (!selected) {
      setBomError('还没有选定报价，请先在供应链比价页选定')
      return
    }
    setDraft((d) => {
      const bom = d.bom.map((l) =>
        l.part_name.trim() === selected.part_name ? { ...l, unit_price: selected.unit_price } : l)
      const found = d.bom.some((l) => l.part_name.trim() === selected.part_name)
      if (!found) {
        const line = { part_name: selected.part_name, qty: 1, unit_price: selected.unit_price, loss_rate: 0, use_mode: 0 }
        const first = bom[0]
        if (bom.length === 1 && !first.part_name && !first.unit_price && first.qty === 1 && !first.loss_rate && !first.use_mode) {
          bom[0] = line
        } else {
          bom.push(line)
        }
      }
      return { ...d, bom }
    })
    setSaved(null)
    setBomError('')
  }

  const save = async () => {
    if (busy || loadingPrice) return
    setSaved(null)
    setFieldErrors({})
    setError('')
    if (!draft.bom.length) {
      setError('至少保留一行')
      return
    }
    const errs: Record<string, string> = {}
    draft.bom.forEach((l, i) => {
      if (l.unit_price < 0) errs[`price-${i}`] = '单价不能为负'
      if (l.loss_rate < 0) errs[`loss-${i}`] = '损耗率不能为负'
      if (l.use_mode === 1 && l.qty <= 0) errs[`qty-${i}`] = '每 N 台的 N 必须大于 0'
    })
    if (draft.extras.commission_rate < 0 || draft.extras.commission_rate > 100) {
      errs.commission = '佣金率必须在 0–100 之间'
    }
    setFieldErrors(errs)
    if (Object.keys(errs).length) {
      setError('请修正 BOM 或佣金率中标出的字段后重试。')
      return
    }

    setBusy(true)
    try {
      const detailUrl = `/api/opportunity?id=${opportunityId}`
      const before = await api.get<OpportunityDetail>(detailUrl).catch(() => undefined)
      await api.post(`/api/opportunities/${opportunityId}/cost`, {
        bom: draft.bom,
        extras: draft.extras,
        target_price: targetPrice ? Number(targetPrice) : undefined,
        competitor_prices: draft.competitorMean ? [draft.competitorMean] : undefined,
      })
      setCostStored(true)
      const after = await api.get<OpportunityDetail>(detailUrl).catch(() => undefined)
      setSaved({ before: before?.opportunity.scores.overall, after: after?.opportunity.scores.overall })
      try { localStorage.removeItem(draftKey) } catch { /* 忽略 */ }
    } catch (err) {
      // 保存失败不清草稿：用户已填内容保留（验收标准）。
      setError(err instanceof Error ? `保存失败：${err.message}。已填内容已保留。` : '保存失败，已填内容已保留。')
    } finally {
      setBusy(false)
    }
  }

  const loadSaved = useCallback(async (requested = false) => {
    if (requested) setBomError('')
    try {
      const rec = await api.get<CostRecord | { cost: null }>(
        `/api/opportunities/${opportunityId}/cost`)
      setCostStored('bom' in rec)
      if ('bom' in rec && rec.bom.length) {
        setDraft({
          bom: rec.bom,
          extras: rec.extras ?? { packaging: 0, freight: 0, commission_rate: 0 },
          targetPrice: rec.breakdown.price_source === '手工指定' ? String(rec.breakdown.suggested_price ?? '') : '',
          competitorMean: rec.breakdown.price_source === '竞品均价×0.8' ? rec.breakdown.suggested_price / 0.8 : undefined,
        })
        setSaved(null)
        setFieldErrors({})
      } else if (requested) {
        setBomError('还没有已存成本。')
      }
    } catch (err) {
      if (requested) setBomError(err instanceof Error ? `读取失败：${err.message}` : '读取已存成本失败。')
    }
  }, [opportunityId])

  // 首次进入且没有本地草稿时，自动带出已存成本：
  // 否则保存后刷新/换页回来会看到空表，还会误报"还没有 BOM 成本"。
  useEffect(() => {
    if (!hadLocalDraft.current) void loadSaved()
  }, [loadSaved])

  return (
    <section className="stack cost-page">
      <div className="page-masthead">
        <header className="page-head">
          <h1 className="page-head__title">成本与定价</h1>
          <p className="page-head__lede">保存后重算综合分。草稿留在本机。</p>
        </header>
        <Stepper id={id} current="cost" costDone={costStored}
          supplyDone={quotes.some(({ selected }) => selected) || undefined} />
      </div>

      {loadError ? <p className="notice notice--danger" role="alert">{loadError}</p> : null}
      <section className="card workflow-records" aria-labelledby="bom-title">
        <h2 className="card__title" id="bom-title">BOM 零件</h2>
        <table className="table workflow-table bom-table" ref={bomTable} role="table" aria-labelledby="bom-title">
          <thead role="rowgroup">
            <tr role="row"><th scope="col">零件名</th><th scope="col">数量</th><th scope="col">单价（元）</th><th scope="col">损耗率 %</th><th scope="col">计费方式</th><th scope="col" className="num">单台成本</th><th scope="col">操作</th></tr>
          </thead>
          <tbody role="rowgroup">
            {draft.bom.map((l, i) => {
              const perUnit = l.use_mode === 1 ? (l.qty > 0 ? 1 / l.qty : 0) : l.qty
              const cost = l.unit_price * perUnit * (1 + l.loss_rate / 100)
              const rowName = `第 ${i + 1} 行`
              return (
                <tr key={i} role="row">
                  <td role="cell" className="bom-part"><span className="workflow-cell-label" aria-hidden="true">零件名</span>
                    <input className="input input--sm" aria-label={`${rowName} 零件名`} value={l.part_name} placeholder="零件名"
                    onChange={(e) => updateLine(i, { part_name: e.target.value })} /></td>
                  <td role="cell"><span className="workflow-cell-label" aria-hidden="true">数量</span>
                    <input className="input input--sm" aria-label={`${rowName} 数量`}
                    aria-invalid={Boolean(fieldErrors[`qty-${i}`])} aria-describedby={fieldErrors[`qty-${i}`] ? `qty-${i}` : undefined}
                    type="number" min={0.01} step="any" value={l.qty}
                    onChange={(e) => updateLine(i, { qty: Number(e.target.value) })} />
                    {fieldErrors[`qty-${i}`] ? <span className="field__err" id={`qty-${i}`}>{fieldErrors[`qty-${i}`]}</span> : null}</td>
                  <td role="cell"><span className="workflow-cell-label" aria-hidden="true">单价（元）</span>
                    <input className="input input--sm" aria-label={`${rowName} 单价（元）`}
                    aria-invalid={Boolean(fieldErrors[`price-${i}`])} aria-describedby={fieldErrors[`price-${i}`] ? `price-${i}` : undefined}
                    type="number" min={0} step="0.01" value={l.unit_price}
                    onChange={(e) => updateLine(i, { unit_price: Number(e.target.value) })} />
                    {fieldErrors[`price-${i}`] ? <span className="field__err" id={`price-${i}`}>{fieldErrors[`price-${i}`]}</span> : null}</td>
                  <td role="cell"><span className="workflow-cell-label" aria-hidden="true">损耗率 %</span>
                    <input className="input input--sm" aria-label={`${rowName} 损耗率 %`}
                    aria-invalid={Boolean(fieldErrors[`loss-${i}`])} aria-describedby={fieldErrors[`loss-${i}`] ? `loss-${i}` : undefined}
                    type="number" min={0} step="any" value={l.loss_rate}
                    onChange={(e) => updateLine(i, { loss_rate: Number(e.target.value) })} />
                    {fieldErrors[`loss-${i}`] ? <span className="field__err" id={`loss-${i}`}>{fieldErrors[`loss-${i}`]}</span> : null}</td>
                  <td role="cell"><span className="workflow-cell-label" aria-hidden="true">计费方式</span>
                    <select className="input input--sm" aria-label={`${rowName} 计费方式`}
                      value={l.use_mode} onChange={(e) => updateLine(i, { use_mode: Number(e.target.value) })}>
                      <option value={0}>每台</option>
                      <option value={1}>每 1000 台 1 个</option>
                    </select>
                  </td>
                  <td role="cell" className="num bom-subtotal"><span className="workflow-cell-label">单台成本</span>¥{formatMoney(cost)}</td>
                  <td role="cell" className="bom-remove"><button className="btn btn--ghost btn--sm" type="button"
                    aria-label={`删除${rowName}${l.part_name ? ` ${l.part_name}` : ''}`} onClick={() => removeLine(i)}>删除</button></td>
                </tr>
              )
            })}
          </tbody>
        </table>
        <div className="row bom-tools">
          <button className="btn btn--ghost" type="button" onClick={addLine} ref={addButton}>+ 加一行</button>
          <button className="btn btn--ghost" type="button" onClick={bringInPrice}>从选定报价带入单价</button>
          <button className="btn btn--ghost" type="button" onClick={() => void loadSaved(true)}>读取已存成本</button>
        </div>
        {bomError ? <p className="notice notice--danger" role="alert">{bomError}</p> : null}
      </section>

      <div className="card form-grid" onChange={() => setSaved(null)}>
        <label className="field">包装（元）
          <input className="input" type="number" min={0} step="0.01" value={draft.extras.packaging}
            onChange={(e) => setDraft((d) => ({ ...d, extras: { ...d.extras, packaging: Number(e.target.value) } }))} />
        </label>
        <label className="field">头程运费（元）
          <input className="input" type="number" min={0} step="0.01" value={draft.extras.freight}
            onChange={(e) => setDraft((d) => ({ ...d, extras: { ...d.extras, freight: Number(e.target.value) } }))} />
        </label>
        <label className="field">平台佣金率 %
          <input className="input" type="number" min={0} max={100} step="0.1" value={draft.extras.commission_rate}
            onChange={(e) => setDraft((d) => ({ ...d, extras: { ...d.extras, commission_rate: Number(e.target.value) } }))} />
          {fieldErrors.commission ? <span className="field__err">{fieldErrors.commission}</span> : null}
        </label>
        <label className="field">目标售价（元，可留空自动建议）
          <input className="input" type="number" min={0} step="0.01" value={targetPrice}
            onChange={(e) => setDraft((d) => ({ ...d, targetPrice: e.target.value }))} />
        </label>
      </div>

      <section className="card cost-result" aria-labelledby="cost-result-title">
        <h2 className="card__title" id="cost-result-title">测算结果</h2>
        <div className="metrics">
          <div><span className="muted">单台成本</span><strong>¥ {result.total.toFixed(2)}</strong></div>
          <div><span className="muted">{Number(targetPrice) > 0 ? '测算售价' : '建议售价'}</span><strong>¥ {result.suggested.toFixed(2)}</strong></div>
          <div><span className="muted">毛利额</span><strong>¥ {result.gross.toFixed(2)}</strong></div>
          <div className={result.total > 0 && result.margin < MARGIN_WARN ? 'metric--warn' : ''}>
            <span className="muted">毛利率</span>
            <strong>{result.total > 0 ? `${(result.margin * 100).toFixed(2)}%` : '—'}</strong>
          </div>
        </div>
        {result.total <= 0 ? (
          <p className="muted">还没有 BOM 成本：填上零件单价后才会计算毛利率。</p>
        ) : null}
        <div className="row cost-actions">
          <button className="btn btn--primary" type="button" onClick={() => void save()} aria-disabled={busy || loadingPrice}>
            {busy ? '保存中…' : '保存并重算综合分'}
          </button>
        </div>
        {error ? <p className="notice notice--danger" role="alert">{error}</p> : null}
        <p ref={receipt} role="status" tabIndex={-1} className={saved ? 'notice notice--ok' : undefined}>
          {saved && (saved.after === undefined ? '成本已保存。返回验证卡查看综合分。'
            : `成本已保存。综合分已更新：${saved.before === undefined ? '' : `${saved.before} → `}${saved.after}。`)}
        </p>
      </section>
      <nav className="workflow-actions" aria-label="阶段操作">
        <Link className="btn btn--ghost" to={`/opportunity/${encodeURIComponent(id)}`}>返回验证卡</Link>
        <Link className="btn btn--ghost" to={`/opportunity/${encodeURIComponent(id)}/supply`}>去供应链比价</Link>
      </nav>
    </section>
  )
}
