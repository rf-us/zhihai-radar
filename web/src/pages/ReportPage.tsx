import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { api } from '../api/client'
import { Link, useQuery } from '../router'
import type { OpportunityDetail, Quote, ReportSection } from '../types'
import FlowSteps from './FlowSteps'

// #13 报告页：章节导航 + PDF 预览 + 导出。
// 章节结构由后端 /api/opportunity 的机会数据推导（六节固定 + 顾虑触发条件节）；
// 条件章节的触发理由与 PDF 中一致，读者知道为什么多出一节。

type Props = { id: string }

const SECTION_TITLES: Record<string, string> = {
  summary: '结论摘要',
  demand: '需求与痛点',
  competition: '竞争格局',
  cost: '成本与定价',
  supply: '供应链方案',
  risk: '风险与下一步',
  compliance: '合规与认证',
  logistics: '物流与包装',
  aftersales: '售后与退换',
}

const TRIGGER: Record<string, string> = {
  compliance: '认证门槛', logistics: '物流成本', aftersales: '售后退换',
}

export default function ReportPage({ id }: Props) {
  const sectionsQuery = useQuery('sections')
  const [detail, setDetail] = useState<OpportunityDetail | null>(null)
  const sectionsParam = sectionsQuery ?? detail?.opportunity.analysis?.plan?.sections?.join(',') ?? ''
  const reportUrl = `/api/opportunities/${encodeURIComponent(id)}/report?sections=${encodeURIComponent(sectionsParam)}`
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(true)
  const [pdfUrl, setPdfUrl] = useState<string | null>(null)
  const [previewError, setPreviewError] = useState('')
  const [generating, setGenerating] = useState(false)
  const [dirty, setDirty] = useState(false)
  const urlRef = useRef<string | null>(null)

  const sections = useMemo<ReportSection[]>(() => {
    const fixed = ['summary', 'demand', 'competition', 'cost', 'supply', 'risk']
    const cond = sectionsParam.split(',').map((s) => s.trim()).filter(Boolean)
    return [...fixed, ...cond].map((key) => ({
      key,
      heading: SECTION_TITLES[key] ?? key,
      lead: '',
      conditional: cond.includes(key),
    }))
  }, [sectionsParam])

  const [quoteSelected, setQuoteSelected] = useState(false)

  const loadDetail = useCallback(async () => {
    setLoading(true)
    setError('')
    try {
      const [data, quotes] = await Promise.all([
        api.get<OpportunityDetail>(`/api/opportunity?id=${encodeURIComponent(id)}`),
        // 与验证卡/成本/比价页同一口径：阶段条「比价完成」看是否存在选定报价。
        api.get<Quote[]>(`/api/opportunities/${encodeURIComponent(id)}/quotes`).catch(() => []),
      ])
      setDetail(data)
      setQuoteSelected((quotes ?? []).some((q) => q.selected))
    } catch (err) {
      setError(err instanceof Error ? err.message : '读取候选失败')
    } finally {
      setLoading(false)
    }
  }, [id])

  useEffect(() => { void loadDetail() }, [loadDetail])

  // 数据变化时提示重新生成，不静默覆盖旧预览。
  useEffect(() => { if (pdfUrl) setDirty(true) }, [detail, sectionsParam]) // eslint-disable-line react-hooks/exhaustive-deps

  useEffect(() => () => {
    if (urlRef.current) URL.revokeObjectURL(urlRef.current)
  }, [])

  const generate = useCallback(async () => {
    setGenerating(true)
    setPreviewError('')
    try {
      const res = await fetch(reportUrl, {
        credentials: 'same-origin',
      })
      if (!res.ok) {
        const body = await res.json().catch(() => ({})) as { error?: string }
        throw new Error(body.error || `生成失败（HTTP ${res.status}）`)
      }
      const blob = await res.blob()
      if (urlRef.current) URL.revokeObjectURL(urlRef.current)
      const url = URL.createObjectURL(blob)
      urlRef.current = url
      setPdfUrl(url)
      setDirty(false)
    } catch (err) {
      // 失败时降级为"下载后查看"说明，不显示空白（验收标准）。
      setPreviewError(err instanceof Error ? err.message : '预览生成失败')
    } finally {
      setGenerating(false)
    }
  }, [reportUrl])

  useEffect(() => { if (detail) void generate() }, [detail, generate])

  const download = () => {
    const a = document.createElement('a')
    a.href = reportUrl
    a.download = `report-${id}.pdf`
    document.body.appendChild(a)
    a.click()
    a.remove()
  }

  if (loading) return <p className="muted">加载报告…</p>

  return (
    <section className="stack">
      {/* 只按本页确凿事实标记：机会存在 + 成本已回写。
          报告页不拉报价列表，比价是否完成不在此页断言，避免进度状态跳变。 */}
      <FlowSteps id={id} current={4} progress={{
        detail: !!detail,
        cost: detail?.opportunity.scores.cost != null,
        quote: quoteSelected,
      }} />

      <div className="report-layout">
      <aside className="report-nav">
        <p className="page-head__eyebrow">目录</p>
        <ul>
          {sections.map((s) => (
            <li key={s.key}>
              <span className="report-nav__item report-nav__item--static">
                {s.heading}
                {s.conditional ? <span className="badge badge--muted badge--sm">条件节</span> : null}
              </span>
            </li>
          ))}
        </ul>
        <p className="muted report-nav__hint">
          这是 PDF 的章节清单：预览里用工具栏翻页，下载后支持全文搜索。
        </p>
      </aside>

      <div className="report-main">
        <header className="page-head">
          <p className="page-head__eyebrow">候选 · 报告 · 决策依据</p>
          <h1 className="page-head__title">{detail?.opportunity?.name ?? '调研报告'}</h1>
          <p className="page-head__lede">
            本报告汇总验证结论与全部证据，是「要不要做」的决策依据；采纳到 ERP 是单独的落地动作，不在这里执行。
          </p>
        </header>

        {/* 报告页突出"结论 + 依据"，让读者不翻 PDF 也能先看到判定。 */}
        <div className="card report-summary">
          <div>
            <span className="muted">验证结论</span>
            <strong>{detail?.opportunity?.verdict || '—'}</strong>
          </div>
          <div>
            <span className="muted">综合分</span>
            <strong>{detail?.opportunity?.scores?.overall ?? '—'}</strong>
          </div>
          <div>
            <span className="muted">覆盖权重</span>
            <strong>{detail?.opportunity?.scores?.confidence != null
              ? `${Math.round(detail.opportunity.scores.confidence * 100)}%` : '—'}</strong>
          </div>
          <div>
            <span className="muted">数据快照</span>
            <strong>{detail?.opportunity?.created_at?.slice(0, 10) || '—'}</strong>
          </div>
        </div>

        {error ? <div className="notice notice--danger" role="alert">{error}</div> : null}

        <div className="row">
          <button className="btn" type="button" onClick={() => void generate()} disabled={generating || !detail}>
            {generating ? '生成中…' : '重新生成预览'}
          </button>
          <button className="btn btn--ghost" type="button" onClick={download} disabled={!detail}>下载 PDF</button>
          {dirty ? <span className="badge badge--warn">内容已更新，建议重新生成</span> : null}
        </div>

        {sections.filter((s) => s.conditional).map((s) => (
          <div key={s.key} className="notice notice--muted" id={`section-${s.key}`}>
            <b>{s.heading}</b>：因你提到「{TRIGGER[s.key] ?? s.key}」而生成。
          </div>
        ))}

        {pdfUrl ? (
          <iframe className="report-preview" src={pdfUrl} title="报告预览" />
        ) : (
          <div className="card empty">
            <p>{previewError ? `预览不可用：${previewError}` : '正在生成预览…'}</p>
            <p className="muted">预览失败时可直接「下载 PDF」后查看，不影响报告内容。</p>
          </div>
        )}

        {/* 报告的下一步：明确指向采纳，而不是让用户猜"看完报告该干嘛"。 */}
        <div className="notice notice--muted flow-next">
          <p className="flow-next__text">
            <b>看完报告，决定要不要落地</b>
            <span>采纳是独立动作，会在验证卡上完成写回；报告只负责给判断依据。</span>
          </p>
          <Link className="btn" to={`/opportunity/${encodeURIComponent(id)}`}>去验证卡采纳或调整 →</Link>
        </div>

        <p className="muted">
          <Link to={`/opportunity/${encodeURIComponent(id)}`}>← 返回验证卡</Link>
        </p>
      </div>
      </div>
    </section>
  )
}
