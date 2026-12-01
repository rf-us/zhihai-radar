import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { api } from '../api/client'
import { Link, useQuery } from '../router'
import Stepper from '../components/Stepper'
import AdoptPanel from './AdoptPanel'
import type { OpportunityDetail, ReportSection } from '../types'

// #27 决策页（流程终点）：上半"报告区"回答为什么值得做（只读），
// 下半"动作区"是全流程唯一的写回入口（采纳到 ERP，含预检 → 确认 → 结果）。
// 报告与采纳曾分居两页且入口混杂，现在职责分离、就地决策。
// 章节结构由后端 /api/opportunity 的机会数据推导（六节固定 + 顾虑触发条件节）。

type Props = { id: string }

const SECTION_TITLES: Record<string, string> = {
  summary: '结论摘要',
  demand: '需求与痛点',
  words: '文本洞察',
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
    // 与后端 Assemble 的固定章节顺序保持一致（含 #28 新增的文本洞察）。
    const fixed = ['summary', 'demand', 'words', 'competition', 'cost', 'supply', 'risk']
    const cond = sectionsParam.split(',').map((s) => s.trim()).filter(Boolean)
    return [...fixed, ...cond].map((key) => ({
      key,
      heading: SECTION_TITLES[key] ?? key,
      lead: '',
      conditional: cond.includes(key),
    }))
  }, [sectionsParam])

  const loadDetail = useCallback(async () => {
    setLoading(true)
    setError('')
    try {
      const data = await api.get<OpportunityDetail>(`/api/opportunity?id=${encodeURIComponent(id)}`)
      setDetail(data)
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
    <section className="report-layout">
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
        <Stepper id={id} current="decide" />

        <header className="page-head">
          <p className="page-head__eyebrow">候选 · 决策</p>
          <h1 className="page-head__title">{detail?.opportunity?.name ?? '调研报告'}</h1>
          <p className="page-head__lede">
            结论：{detail?.opportunity?.verdict || '—'} · 数据快照 {detail?.opportunity?.created_at?.slice(0, 10) || '—'}
          </p>
        </header>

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

        <section className="card decide-actions" aria-label="决策动作区">
        <h2 className="card__title">决策</h2>
        <p className="muted">报告是依据，采纳是动作：确认后依次创建产品、零件与 BOM 并写回 ERP。
          暂不推进可挂起，随时回来继续。</p>
        <AdoptPanel id={id} />
          <p className="muted decide-actions__back">
            <Link to={`/opportunity/${encodeURIComponent(id)}/supply`}>← 上一步：供应链比价</Link>
          </p>
        </section>
      </div>
    </section>
  )
}
