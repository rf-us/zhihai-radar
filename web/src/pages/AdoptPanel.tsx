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
      if (res.status === 'failed') {
        setError(res.message || '写回失败，已回滚')
      } else {
        // 采纳成功即跳转 ERP：写回的产品与 BOM 立刻能看到。
        // 桌面 WebView 里 window.open 会被拦，走后端开系统默认浏览器。
        void openErp()
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : '采纳失败')
    } finally {
      setBusy(false)
    }
  }

  // 打开 ERP 界面。静态回放站通过 __RADAR_ERP_URL__ 指向模拟页；
  // 真实客户端请求后端 /api/reef/open-ui——托管模式下后端会打开浏览器代理
  // 地址（注入主机指纹，完整 RFERP web UI），外部模式退回运行环境地址。
  async function openErp() {
    const hook = (window as unknown as { __RADAR_ERP_URL__?: string }).__RADAR_ERP_URL__
    if (hook) {
      window.open(hook, '_blank')
      return
    }
    try {
      await api.post<{ opened: string }>('/api/reef/open-ui', {})
    } catch (err) {
      // 后端开浏览器失败时退回前端 window.open，至少浏览器形态还能用。
      try {
        const status = await api.get<{ reefBase?: string; uiBase?: string }>('/api/reef/status')
        const url = status.uiBase || status.reefBase
        if (url) {
          window.open(url, '_blank')
          return
        }
      } catch {
        /* 忽略，走统一报错 */
      }
      setError(err instanceof Error ? err.message : '无法打开 ERP 界面')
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
            <>
              <div className={result.status === 'failed' ? 'notice notice--danger' : 'notice notice--ok'} role="status">
                {result.status === 'exists'
                  ? `之前已采纳过，未重复创建（产品 ID ${result.product_id}）。`
                  : result.status === 'failed'
                    ? `写回失败：${result.message || '已回滚'}`
                    : `已写入 ERP：产品 ID ${result.product_id}，新建 BOM ${result.bom_created} 行，跳过 ${result.bom_skipped} 行，新建零件 ${result.parts_created ?? 0} 个。`}
              </div>
              {result.status !== 'failed' && (
                <div className="row">
                  <button className="btn btn--primary" type="button" onClick={() => void openErp()}>
                    打开 ERP 界面 ↗
                  </button>
                </div>
              )}
            </>
          ) : null}
        </section>
      ) : null}
    </>
  )
}
