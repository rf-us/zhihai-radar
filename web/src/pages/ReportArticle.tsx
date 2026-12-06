import { isExternalHttpUrl } from '../external-links-core'

type ReportSection = {
  Key: string
  Heading: string
  Lead: string
  Bullets: string[] | null
  Metrics: string[] | null
  NextStep: string
  Table: { Headers: string[]; Rows: string[][]; Note: string } | null
  Chart: { Type: string; Title: string; Labels: string[]; Values: number[]; Missing: boolean[] | null } | null
  Evidence: { Title: string; URL: string; Summary: string; CollectedAt: string }[] | null
}

export type ReportDocument = {
  Title: string
  Meta: { Market: string; Source: string; SnapshotAt: string }
  Sections: ReportSection[]
}

export function ReportArticle({ report, downloadUrl, isReplay }: { report: ReportDocument; downloadUrl: string; isReplay: boolean }) {
  return (
    <>
      <header className="decision-report__header">
        <div>
          <h2>{report.Title}</h2>
          <p>{[isReplay && '静态回放示例', report.Meta.Market, report.Meta.Source, report.Meta.SnapshotAt.slice(0, 10)].filter(Boolean).join(' · ')}</p>
        </div>
        <a className="btn btn--ghost" href={downloadUrl}>下载 PDF</a>
      </header>
      {report.Sections.map(section => (
        <section className="decision-report__chapter" key={section.Key} aria-labelledby={`report-${section.Key}`}>
          <h2 id={`report-${section.Key}`} tabIndex={-1}>{section.Heading}</h2>
          {section.Lead && <p className="decision-report__lead">{section.Lead}</p>}
          {!!section.Metrics?.length && <ul className="decision-report__metrics">
            {section.Metrics.map((metric, index) => <li key={index}>{metric}</li>)}
          </ul>}
          {section.NextStep && <p className="decision-report__next"><strong>下一步</strong> {section.NextStep}</p>}
          {!!section.Bullets?.length && <ul>{section.Bullets.map((bullet, index) => <li key={index}>{bullet}</li>)}</ul>}
          {section.Table && (
            <>
              <div className="decision-report__table" tabIndex={0} role="region" aria-label={`${section.Heading}明细`}>
                <table>
                  <thead><tr>{section.Table.Headers.map((header, index) => <th scope="col" key={index}>{header}</th>)}</tr></thead>
                  <tbody>{section.Table.Rows.map((row, index) => <tr key={index}>{row.map((cell, column) => <td key={column}>{cell}</td>)}</tr>)}</tbody>
                </table>
              </div>
              {section.Table.Note && <p className="muted">{section.Table.Note}</p>}
            </>
          )}
          {section.Chart && (section.Chart.Type === 'radar' || !section.Table) && (
            <div className="decision-report__chart">
              <h3>{section.Chart.Title}</h3>
              <dl>
                {section.Chart.Labels.map((label, index) => <div key={index}>
                  <dt>{label}</dt>
                  <dd>{section.Chart!.Missing?.[index] ? '未测算' : section.Chart!.Values[index]?.toLocaleString('zh-CN')}</dd>
                </div>)}
              </dl>
            </div>
          )}
          {!!section.Evidence?.length && <ul className="decision-report__evidence">
            {section.Evidence.map((evidence, index) => <li key={index}>
              <h3>{evidence.Title}</h3>
              {evidence.Summary && <p>{evidence.Summary}</p>}
              <div className="decision-report__source">
                {evidence.CollectedAt && <span>采集于 {evidence.CollectedAt.slice(0, 10)}</span>}
                {isExternalHttpUrl(evidence.URL) && <a href={evidence.URL} target="_blank" rel="noopener noreferrer">查看原文</a>}
              </div>
            </li>)}
          </ul>}
        </section>
      ))}
    </>
  )
}
