import { useEffect, useState } from 'react'
import { api } from '../api/client'
import { Link } from '../router'
import type { OpportunityDetail, OpportunityEvidence, OpportunityScores } from '../types'
import Stepper from '../components/Stepper'
import OpportunityRadar, { dimensions } from './OpportunityRadar'
import '../styles/opportunity.css'

const verdictReasons: Record<string, string> = {
  值得验证: '综合分与痛点强度达到验证门槛，且已有成本测算。',
  需进一步验证: '当前评分仍有条件未达到验证门槛。',
  不建议: '综合分偏低或同类供给拥挤。',
}

const sourceLabels: Record<string, string> = {
  zhihu_search: '知乎搜索',
  global_search: '全网搜索',
  hot: '知乎热榜',
  answer: '知乎直答',
}

const percent = new Intl.NumberFormat('zh-CN', { style: 'percent' })
const snapshotTime = new Intl.DateTimeFormat('zh-CN', { dateStyle: 'medium', timeStyle: 'short' })

export default function OpportunityPage({ id }: { id: string }) {
  const [detail, setDetail] = useState<OpportunityDetail>()
  const [error, setError] = useState('')

  useEffect(() => {
    let active = true
    void api.get<OpportunityDetail>(`/api/opportunity?id=${encodeURIComponent(id)}`)
      .then((response) => { if (active) setDetail(response) })
      .catch((err: Error) => { if (active) setError(err.message) })
    return () => { active = false }
  }, [id])

  if (error) return <p className="notice notice--danger" role="alert">{error}</p>
  if (!detail) return <p className="muted" role="status">正在读取验证卡…</p>

  const { opportunity, evidence, reasons, degraded, degraded_reason } = detail
  const { scores, verdict } = opportunity
  const missingCost = scores.cost === null
  const base = `/opportunity/${opportunity.id}`
  const isFixture = opportunity.analysis?.mode === 'fixture'
  const summaryReason = missingCost
    ? '成本可行性（D5）尚未测算。'
    : verdictReasons[verdict]
  const covered = dimensions.filter(({ key }) => scores[key] !== null).length

  return (
    <article className="opportunity">
      <div className="page-masthead">
        <header className="page-head opportunity__header">
          <h1 className="page-head__title">{opportunity.name}</h1>
          <p className="page-head__lede">
            验证卡 #{opportunity.id}{opportunity.category ? ` · ${opportunity.category}` : ''}
            {isFixture ? ' · 离线快照' : ''}
          </p>
        </header>
        <Stepper id={id} current="validate" analyzed />
      </div>
      {degraded && <p className="notice notice--warn" role="status">{degraded_reason || '部分数据源不可用。'}</p>}
      <section className="opportunity__summary" aria-labelledby="opportunity-summary-title">
        <div className="opportunity__summary-main">
          <h2 id="opportunity-summary-title">{verdict || '验证结论'}</h2>
          {summaryReason && <p className="opportunity__summary-reason">{summaryReason}</p>}
        </div>
        <div className="opportunity__summary-score">
          <div>
            <strong>{scores.overall}</strong>
            <span>综合分</span>
          </div>
          <p>覆盖权重 {percent.format(scores.confidence)} · {covered}/5 维已测算</p>
        </div>
        <Link className="btn btn--primary opportunity__summary-primary" to={`${base}/${missingCost ? 'cost' : 'decide'}`}>
          {missingCost ? '去测算成本' : '去决策'}
        </Link>
      </section>
      <div className="opportunity__body">
        <section className="card opportunity__reasons" id="score-reasons">
          <div className="opportunity__section-head">
            <h2>评分依据</h2>
            <p className="muted">综合分为已测算维度的加权平均。展开各项可查看计算依据。</p>
          </div>
          <ScoreReasons scores={scores} reasons={reasons ?? []} />
        </section>
        <section className="card opportunity__chart">
          <div className="opportunity__section-head">
            <h2>五维评分</h2>
          </div>
          <OpportunityRadar scores={scores} />
        </section>
      </div>
      <EvidenceChain evidence={evidence} collectedAt={opportunity.created_at} />
    </article>
  )
}

function ScoreReasons({ scores, reasons }: { scores: OpportunityScores; reasons: string[] }) {
  const ordered = dimensions.map((dimension) => {
    const score = scores[dimension.key]
    const shortfall = score === null ? Infinity : dimension.key === 'competition' ? score : 100 - score
    const reason = reasons.find((text) => text.startsWith(`${dimension.code}=`) || text.startsWith(`${dimension.code} `))
    return { ...dimension, score, shortfall, reason }
  }).sort((left, right) => right.shortfall - left.shortfall)

  return (
    <div className="opportunity__reasons-list">
      {ordered.map(({ key, label, code, color, score, reason }) => (
        <details key={key} className="opportunity__disclosure">
          <summary>
            <span className="opportunity__dimension-label">
              <span className="opportunity__dimension" style={{ color: score === null ? undefined : color }}>{code}</span>
              <span>{label}</span>
            </span>
            <span className={`opportunity__meter${score === null ? ' opportunity__meter--missing' : ''}`} aria-hidden="true">
              <span style={{ width: `${score ?? 0}%`, background: score === null ? undefined : color }} />
            </span>
            <span className="opportunity__score">{score ?? '未测算'}</span>
          </summary>
          <p>
            {key === 'cost' && score === null
              ? '保存成本后纳入综合分。'
              : reason ? reason.replace(/^D[1-5](?:=[^：]*| 未测算)：/, '')
                : (score === null ? '本次未取得该维度分数。' : '暂无计算依据。')}
          </p>
        </details>
      ))}
    </div>
  )
}

function EvidenceChain({ evidence, collectedAt }: { evidence: OpportunityEvidence[]; collectedAt: string }) {
  const groups = new Map<string, OpportunityEvidence[]>()
  for (const item of evidence) {
    const group = groups.get(item.source) ?? []
    group.push(item)
    groups.set(item.source, group)
  }
  const time = snapshotTime.format(new Date(collectedAt))

  return (
    <section className="card opportunity__evidence" id="evidence">
      <div className="opportunity__section-head opportunity__evidence-head">
        <div>
          <h2>证据链 <span className="muted">{evidence.length} 条</span></h2>
          <p className="muted">默认收起，展开核对原文与来源。</p>
        </div>
        <span className="muted">采集于 {time}</span>
      </div>
      {evidence.length === 0 && <p className="muted">本次分析未记录原文证据。</p>}
      {[...groups].map(([source, items]) => {
        const label = sourceLabels[source] ?? source
        return (
          <details className="opportunity__disclosure" key={source}>
            <summary><span>{label}</span><span className="muted">{items.length} 条</span></summary>
            <ul className="opportunity__evidence-list">
              {items.map((item) => (
                <li key={item.rank_no}>
                  {/^[ \t]*https?:\/\//i.test(item.url)
                    ? <a href={item.url.trim()} target="_blank" rel="noopener noreferrer">{item.title || item.url}</a>
                    : <strong>{item.title || '原文链接不可用'}</strong>}
                  {item.snippet && <p>{item.snippet}</p>}
                  <small>
                    {label} · 采集批次 <time dateTime={collectedAt}>{time}</time>
                    {item.published_at && <> · 发布于 <time dateTime={item.published_at}>{snapshotTime.format(new Date(item.published_at))}</time></>}
                  </small>
                </li>
              ))}
            </ul>
          </details>
        )
      })}
    </section>
  )
}
