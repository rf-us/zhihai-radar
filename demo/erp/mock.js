const realFetch = window.fetch.bind(window)
const replayUrl = new URL('../data/replay.json', location.href)

export async function loadReplay(categoryId) {
  const response = await realFetch(replayUrl, { credentials: 'omit', redirect: 'error' })
  if (!response.ok) throw new Error('Replay data unavailable')
  const { categories } = await response.json()
  const category = categoryId === null
    ? categories[0]
    : categories.find(entry => entry.id === categoryId)
  const preview = category?.adopt_preview
  const receipt = category?.adopt_result
  const opportunity = category?.detail?.opportunity
  const rows = (category?.cost?.cost ?? category?.cost)?.bom
  if (!preview?.code || !preview.name || !opportunity?.category || receipt?.status !== 'ok' ||
      !Number.isSafeInteger(receipt.product_id) || receipt.product_id <= 0 ||
      !Array.isArray(rows) || rows.length !== receipt.bom_created) {
    throw new Error('Replay data does not match receipt')
  }
  const product = {
    id: receipt.product_id, code: preview.code, name: preview.name, spec: opportunity.category,
    unit: preview.unit, status: 1, version: 1, kind: 1, lot_qty: 0, operator: '演示',
  }
  const partIds = new Map()
  const parts = []
  const bom = rows.map((row, index) => {
    if (!partIds.has(row.part_name)) {
      const id = parts.length + 1
      const part = {
        id, code: `DEMO-${id}`, name: row.part_name, unit: '个', stock_qty: 0,
        warn_qty: 0, status: 1, version: 1, in_transit: 0,
      }
      partIds.set(row.part_name, part)
      parts.push(part)
    }
    const part = partIds.get(row.part_name)
    return {
      id: index + 1, product_id: product.id, part_id: part.id, part_code: part.code,
      part_name: part.name, quantity: row.qty, loss_rate: row.loss_rate, use_mode: row.use_mode,
      remark: row.remark ?? '', replaceable: row.replaceable ?? 0, version: 1,
    }
  })
  const session = { id: 1, username: 'radar-replay', display_name: '只读演示', role: 'admin' }
  return { product, parts, bom, session }
}

export function installMock({ product, parts, bom, session }) {
  const rememberToken = 'static-radar-replay-remember'
  const sessionToken = 'static-radar-replay-session'

  function json(body, status) {
    return new Response(JSON.stringify(body), {
      status: status || 200,
      headers: { 'Content-Type': 'application/json' },
    })
  }
  function blocked(path) {
    var msg = '演示版未开放：' + path + ' 需要真实 RFERP 后端。'
    showBanner(msg)
    return json({ error: msg, code: 'DEMO_READONLY' }, 403)
  }
  function showBanner(msg) {
    var bar = document.getElementById('demo-erp-notice')
    if (!bar) {
      bar = document.createElement('div')
      bar.id = 'demo-erp-notice'
      bar.style.cssText =
        'position:fixed;left:0;right:0;bottom:0;z-index:99999;padding:10px 16px;' +
        'background:#fef3c7;color:#92400e;border-top:1px solid #f59e0b;' +
        'font:13px/1.5 system-ui,sans-serif;text-align:center;box-shadow:0 -2px 8px #0001'
      document.body.appendChild(bar)
    }
    bar.textContent = msg
    bar.style.display = ''
    clearTimeout(bar._t)
    bar._t = setTimeout(function () { bar.style.display = 'none' }, 5000)
  }

  // 入口全部可见、数据只读：真实 RFERP 的界面完整呈现；
  // 任何写操作（新增/修改/删除/出入库/审批/批次调整）由 fetch 拦截提示未开放。
  var DEMO_PERMS = {
    dashboard: 'read', stats: 'read', products: 'read', parts: 'read', bom: 'read',
    contacts: 'read', quotations: 'read', sales: 'read', outbound: 'read',
    suppliers: 'read', purchase: 'read', outsourcing: 'read', finance: 'read',
    batch: 'read', equipment: 'read', audit: 'read', backup: 'read', users: 'read',
  }

  async function handle(url, method, input, init) {
    const q = url.pathname
    const productId = url.searchParams.get('product_id')
    if (method === 'GET') {
      if (q === '/api/v1/serverinfo')
        return json({ appVersion: '演示版', uiLanguage: 'zh-CN', installerLanguage: 'zh-CN' })
      if (q === '/api/users/count') return json({ count: 1 })
      if (q === '/api/remember/load')
        return json({ token: rememberToken, username: session.username })
      if (q === '/api/me') return json(session)
      if (q === '/api/me/permissions')
        return json({
          modules: DEMO_PERMS,
          hostOperations: false,
          canViewReports: true,
          priceCaps: {},
          businessMode: 'manufacturing',
          edition: { code: 'demo', name: '演示版', trial: true },
          outsourcingEnabled: false,
          capabilities: {},
        })
      if (q === '/api/products') return json([product])
      if (q === '/api/parts') return json(parts)
      if (q === '/api/bom') return json(productId === String(product.id) ? bom : [])
      if (/^\/api\/products\/\d+\/bom-tree$/.test(q)) return json([])
      if (q === '/api/settings/business-mode') return json({ mode: 'manufacturing' })
      if (q === '/api/settings/outsourcing') return json({ enabled: false })
      if (q === '/api/settings/price-grants') return json({ enabled: false })
      if (q === '/api/backup/autoschedule') return json({ enabled: false })
      if (q === '/api/lan/status') return json({ mode: 'single' })
      if (q === '/api/setup/status') return json({ complete: true })
      if (q === '/api/update/check') return json({ available: false })
      // 工作台会无条件拉这些只读列表。返回空表而不是 403：
      // 避免横幅刷屏；真正未开放的入口已由 /api/me/permissions 隐藏。
      return json([])
    }
    if (method === 'POST') {
      if (q === '/api/startup/ui-ready') return json({ ok: true })
      if (q === '/api/remember/exchange') {
        const body = await new Request(url, init ?? input).json().catch(() => null)
        if (body?.token === rememberToken) return json({ token: sessionToken, user: session })
      }
    }
    // 所有写操作（库存批次调整、出入库、审批、新增/修改/删除等）一律拦截，
    // 明确提示演示版未开放，绝不伪造成功。
    return blocked(method + ' ' + q)
  }

  window.fetch = function (input, init) {
    var url = input instanceof URL ? input.href : typeof input === 'string' ? input : input.url
    var method = ((init && init.method) || (input && input.method) || 'GET').toUpperCase()
    var u
    try { u = new URL(url, location.href) } catch { return blocked(url) }
    if (u.origin === location.origin && u.pathname.indexOf('/api/') === 0) {
      return handle(u, method, input, init)
    }
    if (u.origin === location.origin && method === 'GET') {
      return realFetch(input, { ...init, credentials: 'omit', redirect: 'error' })
    }
    return Promise.resolve(blocked(method + ' ' + u.pathname))
  }
  return sessionToken
}
