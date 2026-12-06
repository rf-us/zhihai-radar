import { useEffect, useRef, useState } from 'react'
import { api } from '../api/client'
import { isExternalHttpUrl } from '../external-links-core'
import { HASH_MODE } from '../router'

type Preview = {
  code: string
  name: string
  unit: string
  marker: string
  product_exists: boolean
  product_id?: number
  recoverable?: boolean
  code_taken: boolean
  bom_count: number
  bom_skipped: number
  parts_to_create: number
}

type Result = {
  status: string
  product_code?: string
  product_id?: number
  bom_created: number
  bom_skipped: number
  parts_created?: number
  message?: string
  adoption?: Receipt
}

type Receipt = {
  product_id: number
  code: string
  bom_created: number
  bom_skipped: number
  message?: string
  operator?: string
  created_at: string
}

type ReceiptResponse = { adoption: Receipt | null }

function formatReceiptTime(raw: string) {
  const date = new Date(raw)
  if (Number.isNaN(date.getTime())) return raw
  return date.toLocaleString('zh-CN', { hour12: false })
}

function ProductCode({ code }: { code: string }) {
  const [copyStatus, setCopyStatus] = useState('')

  async function copyCode() {
    try {
      await navigator.clipboard.writeText(code)
      setCopyStatus(`已复制 ${code}`)
    } catch {
      setCopyStatus(`复制失败，请手动选择 ${code}`)
    }
  }

  return <>
    <strong>{code}</strong>{' '}
    <button className="linklike" type="button" onClick={() => void copyCode()}>
      复制编码
    </button>
    <span className="decision-import__copy-status" role="status">{copyStatus}</span>
  </>
}

// 采纳写回：预检 → 确认 → 回执。
//
// 预检是只读的，先把"要建什么、编码是否冲突、要不要新建零件"摊开给用户看；
// 确认后才调写接口。写接口本身是 Saga（建产品→建零件→建 BOM），失败会回滚。
// 写入成功后不自动唤起浏览器：打开 ERP 是用户的下一步动作，失败也要和写入失败分开。
export default function AdoptPanel({ id, onAdopted }: { id: string; onAdopted?: () => void }) {
  const receiptPath = `/api/opportunities/${encodeURIComponent(id)}/adoption`
  const [open, setOpen] = useState(false)
  const [preview, setPreview] = useState<Preview | null>(null)
  const [receipt, setReceipt] = useState<Receipt | null>(null)
  const [busy, setBusy] = useState(false)
  const [erpUrl, setErpUrl] = useState('')
  const [erpLinkAttempt, setErpLinkAttempt] = useState(0)
  const [error, setError] = useState('')
  const [openError, setOpenError] = useState('')
  const [toast, setToast] = useState('')
  const submitting = useRef(false)
  const canViewErp = Boolean(receipt || preview?.product_exists)
  const productID = receipt?.product_id

  useEffect(() => {
    if (!canViewErp) return
    let alive = true
    setErpUrl('')
    setOpenError('')
    const path = `/api/reef/ui-url?opportunity_id=${encodeURIComponent(id)}`
    api.get<{ url?: string }>(path)
      .then((res) => {
        if (!res?.url || !isExternalHttpUrl(res.url)) throw new Error('未取得 ERP 页面地址')
        return res.url
      })
      .catch(() => api.get<{ reefBase?: string; uiBase?: string }>('/api/reef/status')
        .then((status) => status.uiBase || status.reefBase || ''))
      .then((base) => {
        if (!isExternalHttpUrl(base)) throw new Error('未取得 ERP 页面地址')
        const url = new URL(base)
        if (productID !== undefined && Number.isSafeInteger(productID) && productID > 0) {
          url.searchParams.set('open', 'bom')
          url.searchParams.set('product_id', String(productID))
        }
        if (alive) setErpUrl(url.href)
      })
      .catch((err) => {
        if (alive) setOpenError(err instanceof Error ? err.message : '无法取得 ERP 页面地址')
      })
    return () => { alive = false }
  }, [canViewErp, erpLinkAttempt, id, productID])

  useEffect(() => {
    let alive = true
    api.get<ReceiptResponse>(receiptPath)
      .then((data) => {
        if (alive && data.adoption) setReceipt(data.adoption)
      })
      .catch(() => {
        // 回执读取失败不挡住采纳；预检仍会给出当前事实。
      })
    return () => {
      alive = false
    }
  }, [receiptPath])

  useEffect(() => {
    if (!toast) return
    const timer = window.setTimeout(() => setToast(''), 6000)
    return () => window.clearTimeout(timer)
  }, [toast])

  async function loadPreview() {
    setError('')
    setPreview(null)
    setBusy(true)
    setOpen(true)
    try {
      const next = await api.post<Preview>(`/api/opportunities/${encodeURIComponent(id)}/adopt/preview`, {})
      setPreview(next)
    } catch (err) {
      setError(err instanceof Error ? err.message : '预检失败')
    } finally {
      setBusy(false)
    }
  }

  async function confirm() {
    if (!preview || busy || submitting.current || (preview.product_exists && !preview.recoverable) || preview.code_taken) return
    submitting.current = true
    setBusy(true)
    setError('')
    try {
      const path = `/api/opportunities/${encodeURIComponent(id)}/adopt${preview.product_exists ? '?recover=1' : ''}`
      const res = await api.post<Result>(path, {})
      if (res.adoption || (HASH_MODE && res.status === 'ok')) {
        const next: Receipt = res.adoption ?? {
          product_id: res.product_id ?? 0,
          code: res.product_code || preview.code,
          bom_created: res.bom_created,
          bom_skipped: res.bom_skipped,
          message: res.message,
          created_at: new Date().toISOString(),
        }
        setReceipt(next)
        setPreview(null)
        setOpen(false)
        setToast(res.status === 'ok'
          ? `已写入 ERP：${next.code} · 产品 #${next.product_id}`
          : `此前已写入，未重复创建：${next.code} · 产品 #${next.product_id}`)
        onAdopted?.()
      } else {
        setError(res.message || '暂未取得成功回执，请重新预检')
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : '采纳失败')
    } finally {
      submitting.current = false
      setBusy(false)
    }
  }

  const erpLink = erpUrl ? (
    <>
      <a className="btn btn--primary" href={erpUrl} target="_blank" rel="noopener noreferrer">
        在新标签页打开 ERP
      </a>
      <p className="muted">{HASH_MODE
        ? '在新标签页查看此示例的产品和 BOM。'
        : '如出现登录页，请先登录。也可以在「产品」或「BOM」中按回执编码搜索。'}</p>
    </>
  ) : openError ? (
    <div className="notice notice--warn" role="alert">
      无法打开 ERP：{openError}
      <button className="linklike" type="button" onClick={() => setErpLinkAttempt((attempt) => attempt + 1)}>
        重试
      </button>
    </div>
  ) : (
    <span role="status">正在取得 ERP 页面地址…</span>
  )

  return (
    <div className="decision-import__body">
      {toast ? (
        <div className="adopt-toast" role="status" aria-live="polite" aria-atomic="true">
          {toast}
        </div>
      ) : null}

      {receipt ? (
        <>
          <p className="decision-import__state" role="status">已写入 ERP</p>
          <dl className="decision-import__facts">
            <div><dt>产品编码</dt><dd><ProductCode key={receipt.code} code={receipt.code} /></dd></div>
            <div><dt>BOM</dt><dd>写入 {receipt.bom_created} 行{receipt.bom_skipped > 0 ? ` · 跳过 ${receipt.bom_skipped} 行` : ''}</dd></div>
            <div><dt>写入时间</dt><dd>{formatReceiptTime(receipt.created_at)}</dd></div>
          </dl>
          {erpLink}
        </>
      ) : open ? (
        <>
          {error ? <p className="notice notice--danger" role="alert">{error}</p> : null}
          {preview ? (
            <>
              <p className="decision-import__state">{preview.code_taken ? '编码冲突' : preview.product_exists ? '产品已存在' : '等待确认'}</p>
              <dl className="decision-import__facts">
                <div><dt>产品编码</dt><dd>{preview.product_exists
                  ? <ProductCode key={preview.code} code={preview.code} />
                  : `${preview.code}${preview.code_taken ? '（已被占用）' : ''}`}</dd></div>
                <div><dt>名称 / 单位</dt><dd>{preview.name} / {preview.unit}</dd></div>
                <div><dt>BOM</dt><dd>{preview.bom_count} 行{preview.bom_skipped > 0 ? ` · 缺零件 ${preview.bom_skipped} 行` : ''}</dd></div>
                <div><dt>将新建零件</dt><dd>{preview.parts_to_create} 个</dd></div>
              </dl>
              {preview.code_taken ? (
                <p className="notice notice--danger" role="alert">
                  编码 {preview.code} 已被 ERP 中的其它产品占用，当前候选不能直接写入。
                </p>
              ) : null}
              {preview.product_exists ? (
                <div className="notice notice--ok" role="status">
                  ERP 中已有 {preview.code}（产品 #{preview.product_id}）。请核对 BOM 和导入回执。
                </div>
              ) : null}
              {(!preview.product_exists || preview.recoverable) && !preview.code_taken ? (
                <button className="btn btn--primary" type="button" onClick={() => void confirm()} disabled={busy}>
                  {busy ? '处理中…' : preview.product_exists ? '核对并恢复回执' : '确认导入'}
                </button>
              ) : null}
              {preview.product_exists ? erpLink : null}
            </>
          ) : busy ? <p role="status">正在预检…</p> : (
            <button className="btn btn--primary" type="button" onClick={() => void loadPreview()}>重试预检</button>
          )}
          <button className="btn btn--ghost" type="button" onClick={() => { setOpen(false); setPreview(null); setError('') }} disabled={busy}>
            取消
          </button>
          {error && preview && <button className="btn btn--ghost" type="button" onClick={() => void loadPreview()} disabled={busy}>
            重新预检
          </button>}
        </>
      ) : (
        <>
          <p className="muted">先核对产品编码、零件和 BOM，再确认写入。</p>
          <button className="btn btn--primary" type="button" onClick={() => void loadPreview()}>预检导入</button>
        </>
      )}
    </div>
  )
}
