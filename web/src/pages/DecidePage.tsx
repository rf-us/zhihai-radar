import { useContext, useEffect, useRef, useState } from 'react'
import { api, ApiError } from '../api/client'
import Stepper, { WorkflowAdoption } from '../components/Stepper'
import { HASH_MODE, Link, useQuery } from '../router'
import type { OpportunityDetail } from '../types'
import AdoptPanel from './AdoptPanel'
import { ReportArticle, type ReportDocument } from './ReportArticle'
import '../styles/decision.css'

export default function DecidePage({ id }: { id: string }) {
  const sections = useQuery('sections')
  const { confirm } = useContext(WorkflowAdoption)
  const [detail, setDetail] = useState<OpportunityDetail>()
  const [report, setReport] = useState<ReportDocument | null>()
  const [error, setError] = useState('')
  const [reportError, setReportError] = useState('')
  const [attempt, setAttempt] = useState(0)
  const [current, setCurrent] = useState('')
  const [importOpen, setImportOpen] = useState(() => !window.matchMedia('(max-width: 680px)').matches)
  const article = useRef<HTMLElement>(null)
  const jumpPosition = useRef<number | null>(null)
  const path = `/api/opportunities/${encodeURIComponent(id)}/report`
  const query = new URLSearchParams({
    sections: sections ?? detail?.opportunity.analysis?.plan?.sections?.join(',') ?? '',
  })
  const downloadUrl = `${path}?${query}`

  useEffect(() => {
    let live = true
    setError('')
    setDetail(undefined)
    setReport(undefined)
    api.get<OpportunityDetail>(`/api/opportunity?id=${encodeURIComponent(id)}`)
      .then(data => { if (live) setDetail(data) })
      .catch(err => { if (live) setError(err.message) })
    return () => { live = false }
  }, [id, attempt])

  useEffect(() => {
    if (!detail) return
    let live = true
    setReport(undefined)
    setReportError('')
    api.get<ReportDocument>(`${downloadUrl}&format=document`)
      .then(data => { if (live) setReport(data) })
      .catch(err => {
        if (!live) return
        if (HASH_MODE && err instanceof ApiError && err.status === 404) setReport(null)
        else setReportError(err.message)
      })
    return () => { live = false }
  }, [detail, downloadUrl])

  useEffect(() => {
    if (!report || !article.current) return
    const headings = Array.from(article.current.querySelectorAll<HTMLElement>('h2[id]'))
    jumpPosition.current = null
    function update() {
      if (jumpPosition.current === window.scrollY) return
      jumpPosition.current = null
      const end = document.documentElement.scrollHeight - window.innerHeight
      if (end > 0 && window.scrollY >= end - 2) {
        setCurrent(headings.at(-1)?.id ?? '')
        return
      }
      let active = headings[0]?.id ?? ''
      const scrollPadding = parseFloat(getComputedStyle(document.documentElement).scrollPaddingTop) || 0
      for (const heading of headings) {
        if (heading.getBoundingClientRect().top > scrollPadding + 78) break
        active = heading.id
      }
      setCurrent(active)
    }
    function resize() {
      jumpPosition.current = null
      update()
    }
    update()
    window.addEventListener('scroll', update, { passive: true })
    window.addEventListener('resize', resize)
    return () => {
      window.removeEventListener('scroll', update)
      window.removeEventListener('resize', resize)
    }
  }, [report])

  useEffect(() => {
    const narrow = window.matchMedia('(max-width: 680px)')
    const resize = (event: MediaQueryListEvent) => setImportOpen(!event.matches)
    narrow.addEventListener('change', resize)
    return () => narrow.removeEventListener('change', resize)
  }, [])

  function jump(anchor: string) {
    const heading = document.getElementById(anchor)
    if (!heading) return
    heading.scrollIntoView({ block: 'start', behavior: 'instant' })
    jumpPosition.current = window.scrollY
    heading.focus({ preventScroll: true })
    setCurrent(anchor)
  }

  return (
    <section className="stack decision-page">
      <div className="page-masthead">
        <header className="page-head">
          <h1 className="page-head__title">{detail?.opportunity.name ?? '调研报告'}</h1>
          <p className="page-head__lede">调研报告与导入</p>
        </header>
        <Stepper id={id} current="decide" analyzed={detail ? true : undefined} />
      </div>
      <div className="decision-workspace">
        <nav className="decision-toc" aria-label="报告目录">
          {report && (
            <>
              <h2>报告目录</h2>
              <ul>
                {report.Sections.map(section => {
                  const anchor = `report-${section.Key}`
                  return <li key={anchor}><button type="button" aria-current={current === anchor ? 'location' : undefined}
                    onClick={() => jump(anchor)}>{section.Heading}</button></li>
                })}
              </ul>
              <select aria-label="跳到报告章节" value={current} onChange={event => jump(event.target.value)}>
                {report.Sections.map(section => <option key={section.Key} value={`report-${section.Key}`}>{section.Heading}</option>)}
              </select>
            </>
          )}
        </nav>
        {detail && <aside className="decision-import" aria-label="导入 RFERP">
          <details open={importOpen} className="decision-import__details"
            onToggle={event => setImportOpen(event.currentTarget.open)}>
            <summary>导入 RFERP</summary>
            <AdoptPanel key={id} id={id} onAdopted={() => confirm(id)} />
          </details>
        </aside>}
        <article className="decision-report" ref={article} aria-label="调研报告正文">
          {(error || reportError) && <div className="notice notice--danger" role="alert">
            {error || reportError} <button className="btn btn--ghost" type="button" onClick={() => setAttempt(value => value + 1)}>重试</button>
          </div>}
          {report ? <ReportArticle report={report} downloadUrl={downloadUrl} isReplay={HASH_MODE} /> : HASH_MODE && detail && (report === null || reportError) ? (
            <header className="decision-report__header">
              <div>
                <h2>调研报告归档</h2>
                {report === null && <p>此品类提供归档 PDF。</p>}
              </div>
              <a className="btn btn--ghost" href={downloadUrl}>下载 PDF</a>
            </header>
          ) : !error && !reportError && <p role="status">正在读取报告…</p>}
        </article>
      </div>
      <nav className="workflow-actions" aria-label="阶段操作">
        <Link className="btn btn--ghost" to={`/opportunity/${encodeURIComponent(id)}/supply`}>返回比价</Link>
        {!HASH_MODE && detail && <Link className="btn btn--ghost" to={`/?editOpportunity=${encodeURIComponent(id)}`}>修改选品条件</Link>}
      </nav>
    </section>
  )
}
