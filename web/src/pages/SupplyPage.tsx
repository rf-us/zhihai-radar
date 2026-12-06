import { useCallback, useEffect, useMemo, useRef, useState, type FormEvent } from 'react'
import { api, ApiError } from '../api/client'
import { Link } from '../router'
import Stepper from '../components/Stepper'
import type { Comparison, Quote, Supplier } from '../types'

// #11 供应链比价：总价按整数分计算，与后端 supply.Compare 同一口径，
// 改目标数量时本地重算，不反复请求（issue 技术要点）。

function toCents(amount: number): number {
  return Math.round(amount * 100)
}
const amountFormat = new Intl.NumberFormat('zh-CN', { minimumFractionDigits: 2, maximumFractionDigits: 2 })
const quantityFormat = new Intl.NumberFormat('zh-CN')
function money(cents: number, currency: string): string {
  const amount = amountFormat.format(cents / 100)
  return currency === 'CNY' ? `¥${amount}` : `${currency} ${amount}`
}

type Props = { id: string }

export default function SupplyPage({ id }: Props) {
  const opportunityId = Number(id)
  const [quotes, setQuotes] = useState<Quote[]>([])
  const [suppliers, setSuppliers] = useState<Supplier[]>([])
  const [qty, setQty] = useState(1000)
  const [selected, setSelected] = useState<number | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [selectionError, setSelectionError] = useState<{ quoteId: number; message: string } | null>(null)
  const [selecting, setSelecting] = useState<number | null>(null)
  const receipt = useRef<HTMLSpanElement>(null)
  const focusSelection = useRef(false)
  const [busy, setBusy] = useState(false)
  const [expanded, setExpanded] = useState<number | null>(null)
  const [formOpen, setFormOpen] = useState(false)
  const [form, setForm] = useState({ supplier_id: 0, part_name: '', unit_price: '', moq: '1', lead_time_days: '0' })
  const [fieldErrors, setFieldErrors] = useState<Record<string, string>>({})

  const load = useCallback(async () => {
    if (!Number.isFinite(opportunityId) || opportunityId <= 0) {
      setError('无效的候选编号')
      setLoading(false)
      return
    }
    setLoading(true)
    setError('')
    try {
      const [q, s] = await Promise.all([
        api.get<Quote[]>(`/api/opportunities/${opportunityId}/quotes`),
        api.get<Supplier[]>('/api/suppliers'),
      ])
      setQuotes(q ?? [])
      setSuppliers(s ?? [])
      const current = (q ?? []).find((item) => item.selected)
      setSelected(current?.id ?? null)
    } catch (err) {
      setError(err instanceof Error ? err.message : '加载失败')
    } finally {
      setLoading(false)
    }
  }, [opportunityId])

  useEffect(() => { void load() }, [load])

  useEffect(() => {
    if (focusSelection.current) receipt.current?.focus()
    focusSelection.current = false
  }, [selected])

  // 本地按整数分重算排序与推荐，口径与后端 compare 一致。
  const comparisons = useMemo<Comparison[]>(() => {
    const out: Comparison[] = quotes.map((q) => {
      const effectiveQty = Math.max(qty, q.moq)
      let unit = q.unit_price
      let matched: number | undefined
      q.tiers?.forEach((t, i) => {
        if (effectiveQty >= t.min_qty && (matched === undefined || t.min_qty > q.tiers[matched].min_qty)) {
          unit = t.unit_price
          matched = i
        }
      })
      const cents = toCents(unit) * effectiveQty
      return {
        quote_id: q.id, supplier_id: q.supplier_id,
        supplier_name: q.supplier_name || suppliers.find((s) => s.id === q.supplier_id)?.name || `供应商 ${q.supplier_id}`,
        unit_price: unit, total_cents: cents, total: cents / 100,
        currency: q.currency, lead_time_days: q.lead_time_days, moq: q.moq,
        matched_tier: matched, reason: '', recommended: false,
      }
    })
    out.sort((a, b) => a.total_cents - b.total_cents || a.lead_time_days - b.lead_time_days || a.moq - b.moq)
    if (out.length) {
      out[0].recommended = true
      out[0].reason = out[1]?.total_cents === out[0].total_cents ? '总价并列最低，交期与 MOQ 优先' : '实付总价最低'
      for (let i = 1; i < out.length; i++) {
        out[i].reason = out[i].total_cents === out[0].total_cents
          ? '与推荐项同价，交期或 MOQ 略逊'
          : `比推荐项高 ${money(out[i].total_cents - out[0].total_cents, out[i].currency)}`
      }
    }
    return out
  }, [quotes, suppliers, qty])

  const onSelect = async (quoteId: number) => {
    if (busy || selecting !== null || selected === quoteId) return
    setSelecting(quoteId)
    setSelectionError(null)
    try {
      await api.post(`/api/opportunities/${opportunityId}/quotes/${quoteId}/select`)
      focusSelection.current = true
      setSelected(quoteId)
    } catch (err) {
      setSelectionError({ quoteId, message: err instanceof Error ? `选定失败：${err.message}` : '选定失败，请重试。' })
    } finally {
      setSelecting(null)
    }
  }

  const onCreate = async (e: FormEvent) => {
    e.preventDefault()
    const errs: Record<string, string> = {}
    const price = Number(form.unit_price)
    if (!form.supplier_id) errs.supplier_id = '请选择供应商'
    if (!form.part_name.trim()) errs.part_name = '请填零件名'
    if (!Number.isFinite(price) || price <= 0) errs.unit_price = '单价必须大于 0'
    if (Number(form.moq) < 1) errs.moq = 'MOQ 必须 ≥ 1'
    if (Number(form.lead_time_days) < 0) errs.lead_time_days = '交期不能为负'
    setFieldErrors(errs)
    if (Object.keys(errs).length) return
    setBusy(true)
    setError('')
    try {
      await api.post(`/api/opportunities/${opportunityId}/quotes`, {
        supplier_id: form.supplier_id, part_name: form.part_name.trim(),
        unit_price: price, currency: 'CNY', moq: Number(form.moq),
        lead_time_days: Number(form.lead_time_days),
      })
      setFormOpen(false)
      setForm({ supplier_id: 0, part_name: '', unit_price: '', moq: '1', lead_time_days: '0' })
      await load()
    } catch (err) {
      if (err instanceof ApiError && err.status === 400) {
        setFieldErrors({ general: err.message })
      } else {
        setError(err instanceof Error ? err.message : '新增失败')
      }
    } finally {
      setBusy(false)
    }
  }

  const onAddSupplier = async () => {
    const name = window.prompt('供应商名称')
    if (!name?.trim()) return
    try {
      const created = await api.post<Supplier>('/api/suppliers', { name: name.trim() })
      setSuppliers((prev) => [...prev, created])
      setForm((f) => ({ ...f, supplier_id: created.id }))
    } catch (err) {
      setError(err instanceof Error ? err.message : '新增供应商失败')
    }
  }

  if (loading) return <p className="muted">加载报价…</p>

  return (
    <section className="stack supply-page">
      <div className="page-masthead">
        <header className="page-head">
          <h1 className="page-head__title">供应链比价</h1>
          <p className="page-head__lede">按目标数量比较实付总价、起订量和交期。</p>
        </header>
        <Stepper id={id} current="supply" supplyDone={selected !== null ? true : error ? undefined : false} />
      </div>

      {error ? <div className="notice notice--danger" role="alert">{error}</div> : null}

      <div className="row row--between supply-tools">
        <label className="field field--inline">
          目标数量
          <input className="input" type="number" min={1} value={qty}
            onChange={(e) => setQty(Math.max(1, Number(e.target.value) || 1))} />
        </label>
        <div className="row">
          <button className="btn btn--ghost" type="button" onClick={() => void onAddSupplier()}>+ 供应商</button>
          <button className="btn" type="button" aria-expanded={formOpen} onClick={() => setFormOpen((v) => !v)}>+ 新增报价</button>
        </div>
      </div>

      {formOpen ? (
        <form className="card form-grid" onSubmit={(e) => void onCreate(e)}>
          <label className="field">供应商
            <select className="input" value={form.supplier_id} onChange={(e) => setForm({ ...form, supplier_id: Number(e.target.value) })}>
              <option value={0}>选择…</option>
              {suppliers.map((s) => <option key={s.id} value={s.id}>{s.name}</option>)}
            </select>
            {fieldErrors.supplier_id ? <span className="field__err">{fieldErrors.supplier_id}</span> : null}
          </label>
          <label className="field">零件名
            <input className="input" value={form.part_name} onChange={(e) => setForm({ ...form, part_name: e.target.value })} />
            {fieldErrors.part_name ? <span className="field__err">{fieldErrors.part_name}</span> : null}
          </label>
          <label className="field">单价（元）
            <input className="input" type="number" step="0.01" value={form.unit_price} onChange={(e) => setForm({ ...form, unit_price: e.target.value })} />
            {fieldErrors.unit_price ? <span className="field__err">{fieldErrors.unit_price}</span> : null}
          </label>
          <label className="field">MOQ
            <input className="input" type="number" min={1} value={form.moq} onChange={(e) => setForm({ ...form, moq: e.target.value })} />
            {fieldErrors.moq ? <span className="field__err">{fieldErrors.moq}</span> : null}
          </label>
          <label className="field">交期（天）
            <input className="input" type="number" min={0} value={form.lead_time_days} onChange={(e) => setForm({ ...form, lead_time_days: e.target.value })} />
            {fieldErrors.lead_time_days ? <span className="field__err">{fieldErrors.lead_time_days}</span> : null}
          </label>
          <div className="form-actions">
            {fieldErrors.general ? <span className="field__err" role="alert">{fieldErrors.general}</span> : null}
            <button className="btn" type="submit" disabled={busy || selecting !== null}>{busy ? '保存中…' : '保存报价'}</button>
            <button className="btn btn--ghost" type="button" onClick={() => setFormOpen(false)}>取消</button>
          </div>
        </form>
      ) : null}

      {comparisons.length === 0 ? (
        <div className="card empty">
          <p>还没有报价。</p>
        </div>
      ) : (
        <div className="card workflow-records">
          <table className="table workflow-table quote-table" role="table" aria-label="供应商报价">
            <thead role="rowgroup">
              <tr role="row"><th scope="col">供应商</th><th scope="col" className="num">实付总价</th><th scope="col">单价</th><th scope="col">MOQ</th><th scope="col">交期</th><th scope="col">说明</th><th scope="col">操作</th></tr>
            </thead>
            <tbody role="rowgroup">
              {comparisons.map((c) => {
                const q = quotes.find((item) => item.id === c.quote_id)!
                const isSelected = selected === c.quote_id
                return (
                  <tr key={c.quote_id} role="row" className={isSelected ? 'quote-selected' : undefined}>
                    <th scope="row" role="rowheader" className="quote-supplier">
                      <span>{c.supplier_name}</span>
                      {c.recommended && <span className="badge badge--ok">推荐</span>}
                    </th>
                    <td role="cell" className="quote-total num">
                      <span className="workflow-cell-label">实付总价</span>
                      <strong>{money(c.total_cents, c.currency)}</strong>
                      {c.moq > qty && <span className="quote-quantity">按 {quantityFormat.format(c.moq)} 件计价</span>}
                    </td>
                    <td role="cell" className="quote-unit"><span className="workflow-cell-label">单价</span>
                      {money(toCents(c.unit_price), c.currency)}
                      {q.tiers?.length ? (
                        <button className="linklike quote-tiers" type="button" aria-expanded={expanded === q.id}
                          onClick={() => setExpanded(expanded === q.id ? null : q.id)}>
                          {expanded === q.id ? '收起阶梯价' : `${q.tiers.length} 档价`}
                        </button>
                      ) : null}
                      {expanded === q.id ? (
                        <ul className="tier-list">
                          {q.tiers.map((t, i) => (
                            <li key={t.min_qty} className={c.matched_tier === i ? 'tier--hit' : ''}>
                              ≥ {quantityFormat.format(t.min_qty)}：{money(toCents(t.unit_price), c.currency)}
                            </li>
                          ))}
                        </ul>
                      ) : null}
                    </td>
                    <td role="cell" className="quote-moq"><span className="workflow-cell-label">MOQ</span>{quantityFormat.format(c.moq)} 件</td>
                    <td role="cell" className="quote-lead"><span className="workflow-cell-label">交期</span>{c.lead_time_days} 天</td>
                    <td role="cell" className="quote-reason muted">{c.reason}</td>
                    <td role="cell" className="quote-action">
                      {isSelected ? (
                        <>
                          <span className="badge badge--ok" role="status" tabIndex={-1} ref={receipt}>
                            <span className="quote-selection-name">{c.supplier_name} </span>已选定
                          </span>
                        </>
                      ) : (
                        <button className="btn btn--sm" type="button" aria-disabled={busy || selecting !== null}
                          aria-label={`选定 ${c.supplier_name}`} onClick={() => void onSelect(c.quote_id)}>
                          {selecting === c.quote_id ? '选定中…' : '选定'}
                        </button>
                      )}
                      {selectionError?.quoteId === c.quote_id && (
                        <p className="field__err" role="alert">{selectionError.message}</p>
                      )}
                    </td>
                  </tr>
                )
              })}
            </tbody>
          </table>
        </div>
      )}

      <nav className="workflow-actions" aria-label="阶段操作">
        <Link className="btn btn--ghost" to={`/opportunity/${encodeURIComponent(id)}/cost`}>返回测算</Link>
        <Link className={`btn ${selected !== null ? 'btn--primary' : 'btn--ghost'}`}
          to={`/opportunity/${encodeURIComponent(id)}/decide`}>去决策</Link>
      </nav>
    </section>
  )
}
