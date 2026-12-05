import { lazy, Suspense, useCallback, useEffect, useRef, useState } from 'react'
import { api } from '../api/client'
import { HASH_MODE, Link, useQuery } from '../router'
import Stepper from '../components/Stepper'
import AdoptPanel from './AdoptPanel'
import type { OpportunityDetail } from '../types'
import type { PreviewChapter } from './ReportPreview'

// #27 决策页（流程终点）：上半"报告区"回答为什么值得做（只读），
// 下半"动作区"是全流程唯一的写回入口（采纳到 ERP，含预检 → 确认 → 结果）。
// 报告与采纳曾分居两页且入口混杂，现在职责分离、就地决策。

type Props = { id: string }

const ReportPreview = lazy(() => import('./ReportPreview'))

export default function ReportPage({ id }: Props) {
  const sectionsQuery = useQuery('sections')
  const [detail, setDetail] = useState<OpportunityDetail | null>(null)
  const sectionsParam = sectionsQuery ?? detail?.opportunity.analysis?.plan?.sections?.join(',') ?? ''
  const reportUrl = `/api/opportunities/${encodeURIComponent(id)}/report?sections=${encodeURIComponent(sectionsParam)}`
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(true)
  const [pdfBytes, setPdfBytes] = useState<Uint8Array | null>(null)
  const [chapters, setChapters] = useState<PreviewChapter[] | null>(null)
  const [selectedChapter, setSelectedChapter] = useState<number | null>(null)
  const [previewError, setPreviewError] = useState('')
  const [renderError, setRenderError] = useState('')
  const [generating, setGenerating] = useState(false)
  const request = useRef<AbortController | null>(null)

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

  const generate = useCallback(async () => {
    request.current?.abort()
    const controller = new AbortController()
    request.current = controller
    const { signal } = controller
    setGenerating(true)
    setPreviewError('')
    try {
      const res = await fetch(reportUrl, {
        credentials: 'same-origin',
        signal,
      })
      if (!res.ok) {
        const body = await res.json().catch(() => ({})) as { error?: string }
        throw new Error(body.error || `生成失败（HTTP ${res.status}）`)
      }
      const bytes = new Uint8Array(await res.arrayBuffer())
      if (signal.aborted) return
      setChapters(null)
      setSelectedChapter(null)
      setRenderError('')
      setPdfBytes(bytes)
    } catch (err) {
      if (!signal.aborted) setPreviewError(err instanceof Error ? err.message : '预览生成失败')
    } finally {
      if (!signal.aborted) setGenerating(false)
    }
  }, [reportUrl])

  useEffect(() => {
    if (detail) void generate()
    return () => request.current?.abort()
  }, [detail, generate])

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
      <nav className="report-nav" aria-label="报告目录">
        <h2>报告目录</h2>
        {chapters?.length ? (
          <ul>
            {chapters.map((chapter, index) => (
              <li key={chapter.title}>
                <button className="report-nav__item" type="button"
                  aria-current={index === selectedChapter ? 'location' : undefined}
                  onClick={() => {
                    setSelectedChapter(index)
                    chapter.jump()
                  }}>
                  {chapter.title}
                </button>
              </li>
            ))}
          </ul>
        ) : (
          <p className="muted">
            {error || previewError || renderError ? '目录暂不可用' : chapters ? '本报告没有章节目录' : '正在读取目录…'}
          </p>
        )}
      </nav>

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
          {pdfBytes && previewError && !renderError && <span className="badge badge--warn">正在显示上一版报告</span>}
        </div>

        {(renderError || previewError) && (
          <p className="notice notice--danger" role="alert">无法更新预览：{renderError || previewError}。可下载 PDF 后查看。</p>
        )}
        <Suspense fallback={<p className="muted" role="status">正在打开 PDF…</p>}>
          {pdfBytes && !renderError && <ReportPreview bytes={pdfBytes} onReady={setChapters} onError={setRenderError} />}
        </Suspense>
        {!pdfBytes && !previewError && !error && <p className="muted" role="status">正在生成预览…</p>}

        <section className="card decide-actions" aria-label="决策动作区">
          <h2 className="card__title">决策</h2>
          <p className="muted">报告是依据，采纳是动作：确认后依次创建产品、零件与 BOM 并写回 ERP。
            暂不推进可挂起，随时回来继续。</p>
          <AdoptPanel id={id} />
          <p className="muted decide-actions__back">
            <Link to={`/opportunity/${encodeURIComponent(id)}/supply`}>← 上一步：供应链比价</Link>
            {!HASH_MODE && detail && (
              <>
                <span aria-hidden="true"> · </span>
                <Link to={`/?editOpportunity=${encodeURIComponent(id)}`}>修改选品条件 →</Link>
              </>
            )}
          </p>
        </section>
      </div>
    </section>
  )
}
