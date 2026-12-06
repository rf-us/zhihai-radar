import { useEffect, useRef, useState, type FormEvent, type ReactNode } from 'react'
import { dialogueApi, type Dialogue, type Question, type SlotKey, type SourceKey, type SourceProgress } from '../api/dialogue'
import { HASH_MODE, Link, useQuery } from '../router'
import { useDialogue } from './useDialogue'
import DialogueHistory from './DialogueHistory'
import { CATALOG } from '../data/catalog.generated'
import Stepper from '../components/Stepper'
import '../styles/dialogue.css'

const slots: { key: SlotKey; title: string }[] = [
  { key: 'direction', title: '品类方向' },
  { key: 'market', title: '目标市场' },
  { key: 'price', title: '目标零售价带' },
  { key: 'supply', title: '供应链基础' },
  { key: 'concerns', title: '主要顾虑' },
  { key: 'depth', title: '验证深度' },
]

// 与 internal/dialogue/dialogue.go 的固定档位保持一致。这里只把价格带
// 解释清楚，不回写任何业务字段；原话仍留在对话记录里。
const priceBands: Record<string, { label: string; representative: number }> = {
  usd_lt30: { label: '低于 $30', representative: 25 },
  usd_30_80: { label: '$30–80', representative: 55 },
  usd_80_150: { label: '$80–150', representative: 115 },
  usd_gt150: { label: '高于 $150', representative: 180 },
}

const usdToCny = 7.2
const priceMentionRe =
  /(?:(?:\$|usd|美元|美金)\s*(\d+(?:\.\d+)?)(?:\s*(?:-|~|–|到|至)\s*(\d+(?:\.\d+)?))?)|(?:(\d+(?:\.\d+)?)(?:\s*(?:-|~|–|到|至)\s*(\d+(?:\.\d+)?))?\s*(?:美元|美金|usd|\$))/i

// 示例问句来自静态产品目录（assets/catalog.json 生成）：一屏展示一批，
// 「换一批」轮换。示例句即真实可分析的输入，点一下直接进输入框。
const EXAMPLE_BATCH = 6

const sources: { key: SourceKey; label: string }[] = [
  { key: 'zhihu_search', label: '知乎搜索' },
  { key: 'global_search', label: '全网搜索' },
  { key: 'hot', label: '热榜' },
  { key: 'answer', label: '直答' },
]

const progressLabels: Record<SourceProgress['status'], string> = {
  pending: '待取数', running: '取数中', succeeded: '已完成', failed: '未取得数据', canceled: '已取消',
}

export default function ConversationPage({ enabled }: { enabled: boolean }) {
  const reportID = useQuery('editOpportunity')
  const { snapshot, busy, recovering, syncError, actionError, action, resync, history, historyState,
    legacyState, continueReport, switchTo, refreshHistory, draftConflict, resolveDraftConflict } = useDialogue(enabled, reportID)
  const [draft, setDraft] = useState('')
  const [editing, setEditing] = useState<SlotKey | null>(null)
  const [exampleBatch, setExampleBatch] = useState(0)
  const [supplementing, setSupplementing] = useState(false)
  const input = useRef<HTMLTextAreaElement>(null)
  const supplementButton = useRef<HTMLButtonElement>(null)
  const analyzeButton = useRef<HTMLButtonElement>(null)
  const thread = useRef<HTMLDivElement>(null)
  const messages = snapshot?.messages
  const phase = snapshot?.status ?? 'collecting'
  const opportunityID = snapshot?.opportunity_id
  const available = enabled && !recovering && !busy && !syncError && !draftConflict && (!reportID || !!snapshot)
  const editable = available && (phase === 'collecting' || phase === 'ready')
  const slotsEditable = !HASH_MODE && (editable || (available && phase === 'done'))
  const analysis = snapshot?.analysis
  const filled = slots.slice(0, 4).filter(({ key }) => snapshot?.slots[key]).length

  useEffect(() => {
    const element = thread.current
    if (element) element.scrollTop = element.scrollHeight
  }, [messages])

  const sessionID = snapshot?.session_id
  useEffect(() => {
    setDraft(snapshot?.draft ?? '')
    setEditing(null)
    setSupplementing(Boolean(snapshot?.draft))
  }, [sessionID])

  function frame(lede: string, stepperID: string | undefined, content: ReactNode, className = '') {
    const head = (controls?: { history: ReactNode; create: ReactNode }) => (
      <div className="page-masthead dialogue__masthead">
        <header className="page-head">
          <div className="dialogue__head-row">
            <div className="dialogue__head-copy">
              <h1 className="page-head__title" tabIndex={-1}>选品对话</h1>
              <p className="page-head__lede">{lede}</p>
            </div>
            {controls && <div className="dialogue__head-actions">{controls.history}{controls.create}</div>}
          </div>
        </header>
        <Stepper id={stepperID} current="dialogue" />
      </div>
    )
    if (HASH_MODE || !enabled) {
      return <div className={`dialogue ${className}`}>{head()}{content}</div>
    }
    return (
      <DialogueHistory entries={history} state={historyState} selected={sessionID} disabled={busy || recovering || !!draftConflict} error={actionError}
        select={(id) => switchTo(id, draft)} retry={() => void refreshHistory()} head={head}>
        <div className={`dialogue ${className}`}>
          {draftConflict && <div className="notice notice--warn" role="alert">
            <p>另一标签页更新了这段对话。请选择切换前要保留的草稿。</p>
            <p>已保存的草稿</p><p style={{ whiteSpace: 'pre-wrap' }}>{draftConflict.draft || '（空）'}</p>
            <p>当前标签页的草稿</p><p style={{ whiteSpace: 'pre-wrap' }}>{draft || '（空）'}</p>
            <button className="btn btn--ghost" type="button" onClick={() => {
              setDraft(draftConflict.draft ?? '')
              setSupplementing(Boolean(draftConflict.draft))
              resolveDraftConflict()
            }}>使用已保存草稿</button>
            {(draftConflict.status === 'ready' || draftConflict.status === 'collecting') &&
              <button className="btn btn--ghost" type="button" onClick={resolveDraftConflict}>保留当前草稿</button>}
          </div>}
          {content}
        </div>
      </DialogueHistory>
    )
  }

  const reportContext = reportID && opportunityID && reportID !== String(opportunityID) && (
    <p className="notice" role="status">
      已打开原对话，以下显示最近保存的条件。 <Link to={`/opportunity/${reportID}/decide`}>返回所选报告</Link>
    </p>
  )
  const legacyNotice = snapshot?.legacy && (
    <p className="notice" role="status">旧报告的原始对话未保存。此处从已保存的选品条件继续。</p>
  )

  async function send(event?: FormEvent) {
    event?.preventDefault()
    const text = draft.trim()
    if (!text || !editable) return
    if (await action((session) => dialogueApi.turn(session, text))) {
      setDraft('')
      setSupplementing(false)
      requestAnimationFrame(() => {
        const nextFocus = input.current ?? (phase === 'ready' ? supplementButton.current : analyzeButton.current)
        nextFocus?.focus()
      })
    }
  }

  async function reset() {
    if (await action(dialogueApi.reset)) {
      setDraft('')
      setEditing(null)
      setSupplementing(false)
      requestAnimationFrame(() => input.current?.focus())
    }
  }

  async function openSlot(key: SlotKey) {
    if (snapshot || await action(async (session) => session)) setEditing(key)
  }

  if (enabled && reportID && !snapshot) {
    return frame('从已保存的条件继续这次选品。', available && opportunityID ? String(opportunityID) : undefined, <>
      <section className="dialogue__main dialogue__report-entry" aria-label="报告对应的对话">
        {recovering ? <p role="status">正在查找报告对应的对话…</p> :
          syncError ? <p role="alert">{syncError} <button className="btn btn--ghost" type="button" onClick={resync}>重新读取</button></p> :
            <p>这份旧报告没有原始对话{legacyState === 'available' ? '，可以从已保存的选品条件继续。' : '，也没有可继续编辑的完整条件。'}</p>}
        <div className="dialogue__report-actions">
          {legacyState === 'available' && <button type="button" className="btn btn--primary" disabled={busy}
            onClick={() => void continueReport()}>从已保存条件继续</button>}
          <Link className="btn btn--ghost" to={`/opportunity/${reportID}/decide`}>返回报告</Link>
        </div>
        {actionError && <p className="dialogue__error" role="alert">{actionError}</p>}
      </section>
    </>)
  }

  if (phase === 'ready') {
    const priceBand = snapshot?.slots.price ? priceBands[snapshot.slots.price] : undefined
    const priceMention = findPriceMention(messages, snapshot?.slots.price)
    const hasPriceHistory = hasAnyPriceMention(messages)
    return frame('先核对四项必填条件，再开始分析。', available && opportunityID ? String(opportunityID) : undefined, <>
      {reportContext}
      {legacyNotice}
        <div className="dialogue__layout dialogue__layout--ready">
          <section className="dialogue__main" aria-label="选品对话">
            <section className="dialogue__review" aria-labelledby="dialogue-review-title">
              <div className="dialogue__review-head">
                <h2 id="dialogue-review-title">核对条件</h2>
                <span className="badge badge--ok">{filled} / 4 项必填</span>
              </div>
              <ul className="dialogue__review-grid">
                {slots.slice(0, 4).map(({ key, title }) => {
                  const question = snapshot?.questions.find((item) => key === item.key)
                  const value = snapshot?.slots[key] ?? ''
                  const display = key === 'price' && priceBand ? priceBand.label : slotLabel(question, value)
                  return (
                    <li key={key} className="dialogue__review-cell">
                      <button className="dialogue__review-item" type="button" disabled={!slotsEditable}
                        aria-label={`修改${title}`} aria-expanded={editing === key}
                        onClick={() => { if (editing === key) setEditing(null); else void openSlot(key) }}>
                        <span className="dialogue__review-label">{title}</span>
                        <span className={value ? 'dialogue__review-value' : 'muted'}>{display}</span>
                        {!HASH_MODE && <span className="dialogue__review-edit" aria-hidden="true">修改</span>}
                      </button>
                      {editing === key && question && <SlotEditor question={question} value={value} disabled={!slotsEditable}
                        close={() => setEditing(null)} save={async (next) => {
                          if (await action((session) => dialogueApi.edit(session, key, next))) setEditing(null)
                        }} />}
                    </li>
                  )
                })}
              </ul>
              {priceBand && (
                <section className="dialogue__price-note" aria-label="价格口径">
                  <div className="dialogue__price-head">
                    <strong>价格口径</strong>
                    <span className="muted">用于分析与测算</span>
                  </div>
                  <dl className="dialogue__price-grid">
                    <div>
                      <dt>聊天原话</dt>
                      <dd>{priceMention || '未出现对应原话'}</dd>
                    </div>
                    <div>
                      <dt>识别档位</dt>
                      <dd>{priceBand.label}</dd>
                    </div>
                    <div>
                      <dt>档位代表价</dt>
                      <dd>${priceBand.representative}</dd>
                    </div>
                    <div>
                      <dt>约合人民币</dt>
                      <dd>¥{Math.round(priceBand.representative * usdToCny)}<small>测算参考</small></dd>
                    </div>
                  </dl>
                  <p className="dialogue__price-foot">
                    人民币按 $1≈¥7.2 换算，仅作测算参考；业务条件只保存价格档位
                    {hasPriceHistory ? '，对话记录保留历史原话。' : '。'}
                  </p>
                </section>
              )}
              <div className="dialogue__review-actions">
                <button className="btn btn--primary dialogue__review-primary" type="button" ref={analyzeButton}
                  disabled={!editable} onClick={() => void action(dialogueApi.analyze, true)}>
                  {analysis?.status === 'failed' || analysis?.status === 'canceled' ? '重试分析' : '开始分析'}
                </button>
                <button className="btn btn--ghost" type="button" ref={supplementButton} disabled={!editable}
                  aria-expanded={supplementing} onClick={() => {
                    setSupplementing(!supplementing)
                    if (!supplementing) requestAnimationFrame(() => input.current?.focus())
                  }}>{supplementing ? '收起输入' : '继续补充'}</button>
                <button className="btn btn--ghost" type="button" disabled={!editable}
                  onClick={() => void reset()}>重置对话</button>
              </div>
              <p className="dialogue__optional-label">可选条件</p>
              <ul className="dialogue__review-optional">
                {slots.slice(4).map(({ key, title }) => {
                  const question = snapshot?.questions.find((item) => key === item.key)
                  const value = snapshot?.slots[key] ?? ''
                  return (
                    <li key={key}>
                      <button className="dialogue__review-optional-item" type="button" disabled={!slotsEditable}
                        aria-label={`修改${title}`} aria-expanded={editing === key}
                        onClick={() => { if (editing === key) setEditing(null); else void openSlot(key) }}>
                        <span>{title}</span>
                        <span className={value ? 'dialogue__review-value' : 'muted'}>{slotLabel(question, value)}</span>
                        {!HASH_MODE && <span className="dialogue__review-edit" aria-hidden="true">修改</span>}
                      </button>
                      {editing === key && question && <SlotEditor question={question} value={value} disabled={!slotsEditable}
                        close={() => setEditing(null)} save={async (next) => {
                          if (await action((session) => dialogueApi.edit(session, key, next))) setEditing(null)
                        }} />}
                    </li>
                  )
                })}
              </ul>
            </section>

            {analysis && analysis.status !== 'succeeded' && (
              <section className="dialogue__analysis dialogue__analysis--ready" aria-label="分析状态">
                <div className="dialogue__analysis-heading">
                  <div>
                    <h2>{analysisTitle(phase, analysis.status)}</h2>
                    {analysis.mode === 'fixture' && <span className="muted">数据来源 · 离线快照</span>}
                  </div>
                </div>
                {analysis.error && <p className="dialogue__error" role="alert">{analysis.error}</p>}
                <AnalysisProgress analysis={analysis} />
              </section>
            )}

            {supplementing && (
              <form className="dialogue__composer dialogue__composer--ready" onSubmit={(event) => void send(event)}>
                <textarea aria-label="补充选品条件" ref={input} value={draft} rows={2} maxLength={1000} disabled={!editable}
                  placeholder="还想补充哪些选品条件？" onChange={(event) => setDraft(event.target.value)}
                  onKeyDown={(event) => {
                    if (event.key !== 'Enter' || event.shiftKey || event.nativeEvent.isComposing || event.keyCode === 229) return
                    event.preventDefault()
                    void send()
                  }} />
                <div className="dialogue__composer-bottom">
                  <span className="muted">Enter 发送 · Shift + Enter 换行</span>
                  <button className="btn btn--ghost" type="submit" disabled={!draft.trim() || !editable}>发送</button>
                </div>
              </form>
            )}

            <details className="dialogue__record">
              <summary>
                <span>对话记录</span>
                <span className="muted">{messages?.length ?? 0} 条</span>
              </summary>
              {messages?.length ? (
                <ol className="dialogue__messages" aria-label="对话消息">
                  {messages.map((message, index) => (
                    <DialogueMessageRow key={`${index}-${message.text}`} message={message}
                      previousKind={messages[index - 1]?.kind} latest={index === messages.length - 1} />
                  ))}
                </ol>
              ) : <p className="muted dialogue__record-empty">暂无对话消息。</p>}
            </details>

            {!HASH_MODE && opportunityID && (
              <div className="dialogue__review-foot">
                <Link className="btn btn--ghost btn--sm" to={`/opportunity/${opportunityID}/decide`}>查看上次报告</Link>
              </div>
            )}

            {(recovering || syncError || actionError) && (
              <div className="dialogue__notice">
                {recovering && <span className="muted" role="status">正在恢复对话…</span>}
                {!recovering && syncError && (
                  <p className="dialogue__error" role="alert">{syncError} <button
                    className="btn btn--ghost btn--sm" type="button" onClick={resync}>重新读取</button></p>
                )}
                {actionError && <p className="dialogue__error" role="alert">{actionError}</p>}
              </div>
            )}
          </section>
        </div>
    </>, 'dialogue--ready')
  }

  return frame('描述你的选品想法，补齐条件后开始分析。', available && opportunityID ? String(opportunityID) : undefined, <>
      {reportContext}
      {legacyNotice}
      <div className="dialogue__layout">
        <section className="dialogue__main" aria-label="选品对话">
          <div className="dialogue__thread" ref={thread}>
            {messages?.length ? (
              <ol className="dialogue__messages" aria-label="对话消息" aria-live="polite">
                {messages.map((message, index) => (
                  <DialogueMessageRow key={`${index}-${message.text}`} message={message}
                    previousKind={messages[index - 1]?.kind} latest={index === messages.length - 1} />
                ))}
              </ol>
            ) : (
              <div className="dialogue__empty">
                <h2>这次想验证什么产品？</h2>
                <p className="muted">可以直接说品类、目标市场、售价和供应链，也可以从下面的例子开始。</p>
                <div className="dialogue__empty-head">
                  <span className="muted">内置 {CATALOG.length} 个品类示例</span>
                  <button type="button" className="btn btn--ghost btn--sm" disabled={!editable}
                    onClick={() => setExampleBatch((batch) => batch + 1)}>
                    换一批 ↻
                  </button>
                </div>
                <ul className="dialogue__examples" aria-label="示例问句">
                  {Array.from({ length: Math.min(EXAMPLE_BATCH, CATALOG.length) }, (_, i) => {
                    const item = CATALOG[(exampleBatch * EXAMPLE_BATCH + i) % CATALOG.length]
                    return (
                      <li key={item.keyword}>
                        <button type="button" disabled={!editable} onClick={() => {
                          setDraft(item.sentence)
                          input.current?.focus()
                        }}>
                          <strong>{item.keyword}</strong>
                          <span>{item.sentence}</span>
                          <span className="dialogue__example-arrow" aria-hidden="true">↗</span>
                        </button>
                      </li>
                    )
                  })}
                </ul>
              </div>
            )}
          </div>

          {phase !== 'collecting' && (
            <section className="dialogue__analysis" aria-label="分析状态">
              <div className="dialogue__analysis-heading">
                <div>
                  <h2>{analysisTitle(phase, analysis?.status)}</h2>
                  {analysis?.mode === 'fixture' && <span className="muted">数据来源 · 离线快照</span>}
                </div>
                {phase === 'analyzing' && (
                  <button className="btn btn--ghost" type="button" disabled={!available}
                    onClick={() => void action(dialogueApi.cancel, true)}>取消分析</button>
                )}
                {phase === 'done' && snapshot?.opportunity_id && (
                  <Link className="btn btn--primary" to={`/opportunity/${snapshot.opportunity_id}`}>查看验证卡</Link>
                )}
              </div>
              {analysis?.error && <p className="dialogue__error" role="alert">{analysis.error}</p>}
              {analysis && <AnalysisProgress analysis={analysis} />}
            </section>
          )}
          {!HASH_MODE && opportunityID && phase === 'collecting' ? (
            <Link className="btn btn--ghost" to={`/opportunity/${opportunityID}/decide`}>查看上次报告</Link>
          ) : null}

          {(recovering || syncError || actionError) && (
            <div className="dialogue__notice">
              {recovering && <span className="muted" role="status">正在恢复对话…</span>}
              {!recovering && syncError && (
                <p className="dialogue__error" role="alert">{syncError} <button
                  className="btn btn--ghost btn--sm" type="button" onClick={resync}>重新读取</button></p>
              )}
              {actionError && <p className="dialogue__error" role="alert">{actionError}</p>}
            </div>
          )}

          {HASH_MODE && phase === 'done' ? (
            <div className="dialogue__composer dialogue__new">
              <button className="btn btn--ghost" type="button" disabled={!available}
                onClick={() => void action(dialogueApi.next)}>新建对话</button>
            </div>
          ) : null}

          {phase !== 'done' && (
            <form className="dialogue__composer" onSubmit={(event) => void send(event)}>
              <textarea aria-label="描述你的选品想法" ref={input} value={draft}
                rows={2} maxLength={1000} disabled={!editable}
                placeholder="例如：我想看看便携咖啡机，主要卖到北美……"
                onChange={(event) => setDraft(event.target.value)}
                onKeyDown={(event) => {
                  if (event.key !== 'Enter' || event.shiftKey || event.nativeEvent.isComposing || event.keyCode === 229) return
                  event.preventDefault()
                  void send()
                }} />
              <div className="dialogue__composer-bottom">
                <span className="muted">Enter 发送 · Shift + Enter 换行</span>
                <button className="btn btn--primary" type="submit" disabled={!draft.trim() || !editable}>发送</button>
              </div>
            </form>
          )}
        </section>

        <aside className="dialogue__slots" aria-labelledby="dialogue-slots">
          <div className="dialogue__slot-header">
            <h2 id="dialogue-slots">选品条件</h2>
            <span className="muted">{filled} / 4 项必填</span>
          </div>
          <ul>
            {slots.map(({ key, title }, index) => {
              const question = snapshot?.questions.find((item) => key === item.key)
              const value = snapshot?.slots[key] ?? ''
              return (
                <li key={key}>
                  <button className="dialogue__slot" type="button" disabled={!slotsEditable}
                    aria-label={`修改${title}`} aria-expanded={editing === key}
                    onClick={() => { if (editing === key) setEditing(null); else void openSlot(key) }}>
                    <span>
                      <strong>{title}{index >= 4 && <small>可选</small>}</strong>
                      <span className={value ? 'dialogue__slot-value' : 'muted'}>{slotLabel(question, value)}</span>
                    </span>
                    {!HASH_MODE && <span className="dialogue__slot-edit" aria-hidden="true">编辑</span>}
                  </button>
                  {editing === key && question && <SlotEditor question={question} value={value} disabled={!slotsEditable}
                    close={() => setEditing(null)} save={async (next) => {
                      if (await action((session) => dialogueApi.edit(session, key, next))) setEditing(null)
                    }} />}
                </li>
              )
            })}
          </ul>
        </aside>
      </div>
    </>)
}

function slotLabel(question: Question | undefined, value: string) {
  if (!value) return question?.key === 'depth' ? '待填写 · 默认先看结论' : '待填写'
  if (!question || question.free_text) return value
  return value.split(',').map((key) => question.options.find((item) => item.value === key)?.label ?? key).join('、')
}

function findPriceMention(messages: Dialogue['messages'] | undefined, expectedBand: string | undefined) {
  if (!messages?.length || !expectedBand) return ''
  for (let index = messages.length - 1; index >= 0; index -= 1) {
    const message = messages[index]
    if (message.kind !== 'user') continue
    const match = message.text.match(priceMentionRe)
    if (!match) continue
    const low = Number(match[1] ?? match[3])
    const high = Number(match[2] ?? match[4])
    if (!Number.isFinite(low)) continue
    const value = Number.isFinite(high) && high > low ? (low + high) / 2 : low
    if (priceBandForUSD(value) === expectedBand) return match[0].trim()
  }
  return ''
}

function hasAnyPriceMention(messages: Dialogue['messages'] | undefined) {
  return messages?.some((message) => message.kind === 'user' && priceMentionRe.test(message.text)) ?? false
}

function priceBandForUSD(value: number) {
  if (value < 30) return 'usd_lt30'
  if (value < 80) return 'usd_30_80'
  if (value < 150) return 'usd_80_150'
  return 'usd_gt150'
}

function formatChange(change: string) {
  return change.replace(/^目标零售价=/, '目标零售价带=')
}

function DialogueMessageRow({ message, previousKind, latest }: {
  message: Dialogue['messages'][number]
  previousKind?: Dialogue['messages'][number]['kind']
  latest: boolean
}) {
  const assistant = message.kind !== 'user'
  const speaker = assistant ? '选品雷达' : '你'
  const nextStep = latest && assistant && message.kind !== 'refused'
  return (
    <li className={`dialogue__message dialogue__message--${assistant ? 'assistant' : 'user'}${
      previousKind === message.kind ? ' dialogue__message--grouped' : ''}`}>
      <span className="dialogue__avatar" aria-hidden="true">
        {assistant ? (
          <svg viewBox="0 0 20 20">
            <circle cx="10" cy="10" r="6.5" />
            <circle cx="10" cy="10" r="2.8" />
            <path d="M10 10l4.4-4.4M10 3.5v1.1M10 15.4v1.1M3.5 10h1.1M15.4 10h1.1" />
          </svg>
        ) : (
          <svg viewBox="0 0 20 20">
            <circle cx="10" cy="7" r="3.1" />
            <path d="M4.2 16.7c1.2-3 3.2-4.5 5.8-4.5s4.6 1.5 5.8 4.5" />
          </svg>
        )}
      </span>
      <div className="dialogue__bubble">
        <span className="sr-only">{speaker}：</span>
        {message.changed?.length ? (
          <div className="dialogue__changes" aria-label="已识别条件">
            <span className="dialogue__changes-label">已识别</span>
            <ul>
              {message.changed.map((change) => {
                const [label, ...value] = formatChange(change).split('=')
                return <li key={change}><span>{label}</span><strong>{value.join('=')}</strong></li>
              })}
            </ul>
          </div>
        ) : null}
        {nextStep ? (
          <p className="dialogue__next"><span>下一步</span>{message.text}</p>
        ) : <p>{message.text}</p>}
      </div>
    </li>
  )
}

function SlotEditor({ question, value, disabled, close, save }: {
  question: Question
  value: string
  disabled: boolean
  close: () => void
  save: (next: string) => Promise<void>
}) {
  const [draft, setDraft] = useState(value)
  const selected = draft ? draft.split(',') : []
  return (
    <form className="dialogue__slot-editor" onSubmit={(event) => { event.preventDefault(); void save(draft) }}>
      {question.free_text ? <>
        <input aria-label={question.title} value={draft} maxLength={40} list="dialogue-directions"
          onChange={(event) => setDraft(event.target.value)} disabled={disabled} />
        <datalist id="dialogue-directions">
          {question.options.map((option) => <option key={option.value} value={option.label} />)}
        </datalist>
      </> : question.multiple ? (
        <fieldset disabled={disabled} aria-label={question.title}>
          {question.options.map((option) => <label key={option.value}>
            <input type="checkbox" checked={selected.includes(option.value)} onChange={(event) => {
              const next = event.target.checked ? [...selected, option.value] : selected.filter((item) => item !== option.value)
              setDraft(next.join(','))
            }} /> {option.label}
          </label>)}
        </fieldset>
      ) : (
        <select aria-label={question.title} value={draft} disabled={disabled} onChange={(event) => setDraft(event.target.value)}>
          <option value="">待填写</option>
          {question.options.map((option) => <option key={option.value} value={option.value}>{option.label}</option>)}
        </select>
      )}
      <div className="dialogue__slot-actions">
        <button className="btn btn--ghost btn--sm" type="button" onClick={close}>取消</button>
        <button className="btn btn--primary btn--sm" type="submit" disabled={disabled}>保存</button>
      </div>
    </form>
  )
}

function analysisTitle(phase: Dialogue['status'], status?: NonNullable<Dialogue['analysis']>['status']) {
  if (phase === 'analyzing') return '正在取数与分析'
  if (phase === 'done') return '分析已完成'
  if (status === 'failed') return '本次分析未完成'
  if (status === 'canceled') return '分析已取消'
  return '选品条件已齐备'
}

function AnalysisProgress({ analysis }: { analysis: NonNullable<Dialogue['analysis']> }) {
  if (analysis.status === 'succeeded') {
    return (
      <details className="dialogue__sources">
        <summary>
          <span>数据来源</span>
          <span className="muted">4 路已完成</span>
        </summary>
        <SourceList analysis={analysis} />
      </details>
    )
  }
  return <SourceList analysis={analysis} />
}

function SourceList({ analysis }: { analysis: NonNullable<Dialogue['analysis']> }) {
  return (
    <ul className="dialogue__progress" aria-label="四路取数进度">
      {sources.map(({ key, label }) => {
        const progress = analysis.sources[key]
        return (
          <li key={key} className={`dialogue__source dialogue__source--${progress.status}`}>
            <strong>{label}</strong>
            <span>{progressLabels[progress.status]}</span>
            {progress.reason && <small>{progress.reason}</small>}
          </li>
        )
      })}
    </ul>
  )
}
