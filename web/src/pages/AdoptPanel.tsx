import { useState } from 'react'
import { api } from '../api/client'

type Preview = {
  code: string
  name: string
  unit: string
  marker: string
  product_exists: boolean
  code_taken: boolean
  bom_count: number
  bom_skipped: number
  parts_to_create: number
}

type Result = {
  status: string
  product_id?: number
  bom_created: number
  bom_skipped: number
  parts_created?: number
  message?: string
}

// 采纳写回：预检 → 确认 → 结果。
//
// 预检是只读的，先把"要建什么、编码是否冲突、要不要新建零件"摊开给用户看；
// 确认后才调写接口。写接口本身是 Saga（建产品→建零件→建 BOM），失败会回滚。
export default function AdoptPanel({ id }: { id: string }) {
  const [open, setOpen] = useState(false)
  const [preview, setPreview] = useState<Preview | null>(null)
  const [result, setResult] = useState<Result | null>(null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  async function loadPreview() {
    setError('')
    setResult(null)
    setBusy(true)
    try {
      const next = await api.post<Preview>(`/api/opportunities/${encodeURIComponent(id)}/adopt/preview`, {})
      setPreview(next)
      setOpen(true)
    } catch (err) {
      setError(err instanceof Error ? err.message : '预检失败')
      setOpen(true)
    } finally {
      setBusy(false)
    }
  }

  async function confirm() {
    setBusy(true)
    setError('')
    try {
      const res = await api.post<Result>(`/api/opportunities/${encodeURIComponent(id)}/adopt`, {})
      setResult(res)
      if (res.status === 'failed') setError(res.message || '写回失败，已回滚')
    } catch (err) {
      setError(err instanceof Error ? err.message : '采纳失败')
    } finally {
      setBusy(false)
    }
  }

  return (
    <>
      <button className="btn btn--ghost" type="button" onClick={() => void loadPreview()} disabled={busy}>
        {busy && !open ? '预检中…' : '采纳到 ERP'}
      </button>

      {open ? (
        <section className="card adopt-panel" aria-label="采纳写回">
          <h2 className="card__title">
            采纳写回
            <button className="linklike" type="button" onClick={() => { setOpen(false); setPreview(null); setResult(null) }}>
              收起
            </button>
          </h2>

          {error ? <p className="notice notice--danger" role="alert">{error}</p> : null}

          {preview && !result ? (
            <>
              <p className="muted">预检只读，还没有写入任何数据。确认后会依次创建产品、零件与 BOM。</p>
              <dl className="adopt-facts">
                <div><dt>产品编码</dt><dd>{preview.code}{preview.code_taken ? '（已被占用）' : ''}</dd></div>
                <div><dt>名称 / 单位</dt><dd>{preview.name} / {preview.unit}</dd></div>
                <div><dt>来源标记</dt><dd>{preview.marker}</dd></div>
                <div><dt>BOM 行</dt><dd>{preview.bom_count} 行（缺零件 {preview.bom_skipped} 行）</dd></div>
                <div><dt>将新建零件</dt><dd>{preview.parts_to_create} 个</dd></div>
                <div><dt>产品是否已存在</dt><dd>{preview.product_exists ? '是，将复用' : '否，将新建'}</dd></div>
              </dl>
              <div className="row">
                <button className="btn btn--primary" type="button" onClick={() => void confirm()} disabled={busy}>
                  {busy ? '写入中…' : '确认采纳'}
                </button>
                <button className="btn btn--ghost" type="button" onClick={() => setOpen(false)} disabled={busy}>取消</button>
              </div>
            </>
          ) : null}

          {result ? (
            <div className={result.status === 'failed' ? 'notice notice--danger' : 'notice notice--ok'} role="status">
              <p>
                {result.status === 'exists'
                  ? `之前已采纳过，未重复创建（产品 ID ${result.product_id}）。`
                  : result.status === 'failed'
                    ? `写回失败：${result.message || '已回滚'}`
                    : `已写入 ERP：产品 ID ${result.product_id}，新建 BOM ${result.bom_created} 行，跳过 ${result.bom_skipped} 行，新建零件 ${result.parts_created ?? 0} 个。`}
              </p>
              {result.status !== 'failed' ? (
                <div className="row adopt-actions">
                  <button className="btn btn--sm" type="button" onClick={() => {
                    // 桌面端：Wails 绑定的 OpenReef 打开 RFERP 本地地址；
                    // 静态站：没有 Wails 绑定，跳到模拟 ERP 页面。
                    const open = (window as unknown as {
                      go?: { main?: { App?: { OpenReef?: () => Promise<string> } } }
                    }).go?.main?.App?.OpenReef
                    if (typeof open === 'function') {
                      void open().catch(() => { window.location.href = 'erp.html' })
                    } else {
                      window.location.href = 'erp.html'
                    }
                  }}>在 RFERP 中查看 →</button>
                  <a className="btn btn--ghost btn--sm" href="erp.html">打开 ERP 视图</a>
                </div>
              ) : null}
            </div>
          ) : null}
        </section>
      ) : null}
    </>
  )
}
