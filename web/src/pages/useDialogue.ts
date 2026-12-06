import { useCallback, useEffect, useRef, useState } from 'react'
import { ApiError } from '../api/client'
import { dialogueApi, type Dialogue, type DialogueSummary } from '../api/dialogue'
import { HASH_MODE, useRouter } from '../router'

const storageKey = 'radar.dialogue.session_id'

function storedID() {
  try {
    return localStorage.getItem(storageKey)
  } catch {
    return null
  }
}

function storeID(id: string | null) {
  try {
    if (id) localStorage.setItem(storageKey, id)
    else localStorage.removeItem(storageKey)
  } catch {
    // 会话仍可在当前页面内使用。
  }
}

export function useDialogue(enabled: boolean, reportOpportunityID: string | null = null) {
  const { navigate } = useRouter()
  const [snapshot, setSnapshot] = useState<Dialogue | null>(null)
  const [busy, setBusy] = useState(false)
  const [recovering, setRecovering] = useState(enabled && !HASH_MODE)
  const [syncError, setSyncError] = useState('')
  const [actionError, setActionError] = useState('')
  const [draftConflict, setDraftConflict] = useState<Dialogue | null>(null)
  const [history, setHistory] = useState<DialogueSummary[]>([])
  const [historyState, setHistoryState] = useState<'loading' | 'ready' | 'error'>('loading')
  const [legacyState, setLegacyState] = useState<'available' | 'unavailable' | null>(null)
  const writing = useRef(false)
  const active = useRef(false)
  const request = useRef(0)
  const historyRequest = useRef(0)
  const autoResult = useRef(false)
  const current = useRef<Dialogue | null>(null)

  const refreshHistory = useCallback(async () => {
    if (HASH_MODE) return []
    const sequence = ++historyRequest.current
    try {
      const list = await dialogueApi.list()
      if (active.current && sequence === historyRequest.current) {
        setHistory(list)
        setHistoryState('ready')
      }
      return list
    } catch {
      if (active.current && sequence === historyRequest.current) setHistoryState('error')
      return []
    }
  }, [])

  const accept = useCallback((next: Dialogue, openResult = false) => {
    if (!active.current) return
    const previous = current.current
    if (previous?.session_id === next.session_id && previous.revision > next.revision) return
    current.current = next
    storeID(next.session_id)
    setSnapshot(next)
    if (openResult && next.status === 'done' && next.opportunity_id) {
      navigate(`/opportunity/${next.opportunity_id}`)
    }
  }, [navigate])

  const restore = useCallback(async (reportID: string | null) => {
    const sequence = ++request.current
    const valid = () => active.current && sequence === request.current
    setRecovering(true)
    setSyncError('')
    setActionError('')
    setDraftConflict(null)
    setLegacyState(null)
    autoResult.current = HASH_MODE
    if (reportID) {
      current.current = null
      setSnapshot(null)
    }
    try {
      const listPromise = refreshHistory()
      if (reportID) {
        const result = await dialogueApi.fromReport(reportID)
        if (!valid()) return
        if (result.dialogue) accept(result.dialogue)
        else setLegacyState(result.can_continue ? 'available' : 'unavailable')
        return
      }
      const id = current.current?.session_id ?? storedID()
      if (id) {
        try {
          const next = await dialogueApi.read(id)
          if (valid()) accept(next)
          return
        } catch (err) {
          if (!(err instanceof ApiError && err.status === 404)) throw err
        }
      }
      const recent = (await listPromise)[0]
      if (!valid()) return
      const next = recent ? await dialogueApi.read(recent.session_id) : !HASH_MODE ? await dialogueApi.open() : null
      if (next && valid()) accept(next)
    } catch (err) {
      if (valid()) setSyncError(err instanceof Error ? err.message : '无法恢复对话')
    } finally {
      if (valid()) setRecovering(false)
    }
  }, [accept, refreshHistory])

  useEffect(() => {
    active.current = enabled
    return () => {
      active.current = false
      request.current++
      historyRequest.current++
    }
  }, [enabled])

  useEffect(() => {
    if (!enabled) return
    if (!HASH_MODE || storedID()) void restore(reportOpportunityID)
  }, [enabled, reportOpportunityID, restore])

  const pollingID = snapshot?.status === 'analyzing' ? snapshot.session_id : ''
  useEffect(() => {
    if (!pollingID || busy || recovering || syncError) return
    let alive = true
    let timer: number
    async function poll() {
      try {
        const next = await dialogueApi.read(pollingID)
        if (!alive || writing.current) return
        if (current.current?.session_id !== pollingID) return
        accept(next, autoResult.current)
        if (next.status === 'analyzing') timer = window.setTimeout(poll, 350)
        else void refreshHistory()
      } catch (err) {
        if (!alive || writing.current) return
        setSyncError(err instanceof Error ? err.message : '无法读取分析进度')
      }
    }
    timer = window.setTimeout(poll, 350)
    return () => { alive = false; window.clearTimeout(timer) }
  }, [accept, busy, pollingID, recovering, refreshHistory, syncError])

  async function action(fn: (session: Dialogue) => Promise<Dialogue>, openResult = false) {
    if (!enabled || recovering || writing.current || draftConflict) return false
    writing.current = true
    const sequence = request.current
    setBusy(true)
    setActionError('')
    try {
      const initial = current.current ?? await dialogueApi.open()
      if (sequence !== request.current) return false
      accept(initial)
      const next = await fn(initial)
      if (sequence !== request.current) return false
      autoResult.current = openResult
      accept(next, openResult)
      setSyncError('')
      void refreshHistory()
      return true
    } catch (err) {
      if (sequence !== request.current) return false
      if (err instanceof ApiError && [0, 404, 409].includes(err.status)) {
        const id = current.current?.session_id
        if (id) {
          try {
            const next = await dialogueApi.read(id)
            if (sequence !== request.current) return false
            accept(next, openResult)
            setSyncError('')
            if (openResult && (next.status === 'analyzing' || next.status === 'done')) return true
          } catch (readErr) {
            setSyncError(readErr instanceof Error ? readErr.message : '无法读取对话')
          }
        }
      }
      setActionError(err instanceof Error ? err.message : '操作未完成，请重试')
      return false
    } finally {
      writing.current = false
      setBusy(false)
    }
  }

  async function switchTo(id: string | null, draft: string) {
    if (!enabled || recovering || writing.current || draftConflict) return false
    if (id && id === current.current?.session_id && !reportOpportunityID) return true
    writing.current = true
    const sequence = request.current
    setBusy(true)
    setActionError('')
    let savingDraft = false
    try {
      const previous = current.current
      if (previous && (previous.status === 'collecting' || previous.status === 'ready') && draft !== (previous.draft ?? '')) {
        savingDraft = true
        const saved = await dialogueApi.draft(previous, draft)
        savingDraft = false
        if (sequence !== request.current) return false
        accept(saved)
      }
      const next = id ? await dialogueApi.read(id) : await dialogueApi.open()
      if (sequence !== request.current) return false
      autoResult.current = false
      accept(next)
      setSyncError('')
      setLegacyState(null)
      void refreshHistory()
      if (reportOpportunityID) navigate('/', { replace: true })
      return true
    } catch (err) {
      if (sequence === request.current) {
        const previousID = current.current?.session_id
        if (savingDraft && previousID && err instanceof ApiError && err.status === 409) {
          try {
            const latest = await dialogueApi.read(previousID)
            if (sequence === request.current) {
              setDraftConflict(latest)
              return false
            }
          } catch (readErr) {
            if (sequence === request.current) setSyncError(readErr instanceof Error ? readErr.message : '无法读取对话')
          }
        }
        if (sequence !== request.current) return false
        setActionError(err instanceof Error ? err.message : '无法切换对话')
        void refreshHistory()
      }
      return false
    } finally {
      writing.current = false
      setBusy(false)
    }
  }

  function resolveDraftConflict() {
    if (!draftConflict) return
    accept(draftConflict)
    setDraftConflict(null)
    setActionError('')
    void refreshHistory()
  }

  async function continueReport() {
    if (!reportOpportunityID || legacyState !== 'available' || writing.current) return
    writing.current = true
    const sequence = request.current
    setBusy(true)
    setActionError('')
    try {
      const result = await dialogueApi.continueReport(reportOpportunityID)
      if (sequence !== request.current) return
      if (result.dialogue) accept(result.dialogue)
      setLegacyState(result.dialogue ? null : 'unavailable')
      void refreshHistory()
    } catch (err) {
      if (sequence === request.current) setActionError(err instanceof Error ? err.message : '无法读取已保存条件')
    } finally {
      writing.current = false
      setBusy(false)
    }
  }

  function resync() {
    void restore(reportOpportunityID)
  }

  return { snapshot, busy, recovering, syncError, actionError, history, historyState, legacyState,
    action, resync, switchTo, continueReport, refreshHistory, draftConflict, resolveDraftConflict }
}
