/* RFERP 演示版 API 拦截（issue #45，方案 A）。
 *
 * 静态站没有后端。这里在 reef 真实 React UI 加载前替换 window.fetch：
 * - 白名单内的只读接口返回演示数据（来自 ../data/replay.json 的当前品类）；
 * - 写操作与未开放模块（库存批次、出入库、审批等）返回 403 + 明确提示，
 *   并在页面上显示「演示版未开放」横幅，绝不伪造成功。
 *
 * 关键约束： reef 前端把 token 只放内存，启动必进登录页。
 * /api/login 接受任意账号密码并返回假 token，让用户直接体验真实界面。
 */
(function () {
  'use strict'

  var REAL_FETCH = window.fetch.bind(window)
  var params = new URLSearchParams(location.search)
  var catId = params.get('c') || ''
  var DATA = null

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

  // 从回放数据里挑当前品类（默认第一个）。
  function currentCat() {
    if (!DATA || !DATA.categories) return null
    return (
      DATA.categories.find(function (c) { return c.id === catId }) ||
      DATA.categories[0]
    )
  }
  function opportunity(cat) {
    return (cat && cat.detail && cat.detail.opportunity) || {}
  }
  function demoProducts(cat) {
    var opp = opportunity(cat)
    return [
      {
        id: opp.id || 4,
        code: 'OPP-' + (opp.id || 4),
        name: cat ? cat.keyword : '便携咖啡机',
        spec: opp.category || '',
        unit: '台',
        status: 1,
        version: 1,
        kind: 1,
        lot_qty: 0,
        created_at: '2026-12-01T00:00:00Z',
        updated_at: '2026-12-01T00:00:00Z',
        operator: '演示',
      },
    ]
  }
  function demoParts(cat) {
    var opp = opportunity(cat)
    return [
      { id: 1, code: 'P-001', name: '主控板', unit: '片', stock_qty: 0, warn_qty: 10, status: 1, version: 1, in_transit: 0 },
      { id: 2, code: 'P-002', name: '外壳组件', unit: '套', stock_qty: 0, warn_qty: 10, status: 1, version: 1, in_transit: 0 },
      { id: 3, code: 'P-003', name: '电源模块', unit: '个', stock_qty: 0, warn_qty: 10, status: 1, version: 1, in_transit: 0 },
    ]
  }
  function demoBom(cat) {
    var opp = opportunity(cat)
    return [
      { id: 1, product_id: opp.id || 4, part_id: 1, quantity: 1, loss_rate: 0, remark: '', replaceable: 0, use_mode: 1, version: 1, part_code: 'P-001', part_name: '主控板' },
      { id: 2, product_id: opp.id || 4, part_id: 2, quantity: 1, loss_rate: 0, remark: '', replaceable: 0, use_mode: 1, version: 1, part_code: 'P-002', part_name: '外壳组件' },
      { id: 3, product_id: opp.id || 4, part_id: 3, quantity: 1, loss_rate: 0, remark: '', replaceable: 0, use_mode: 1, version: 1, part_code: 'P-003', part_name: '电源模块' },
    ]
  }

  // 入口全部可见、数据只读：真实 RFERP 的界面完整呈现；
  // 任何写操作（新增/修改/删除/出入库/审批/批次调整）由 fetch 拦截提示未开放。
  var DEMO_PERMS = {
    dashboard: 'read', stats: 'read', products: 'read', parts: 'read', bom: 'read',
    contacts: 'read', quotations: 'read', sales: 'read', outbound: 'read',
    suppliers: 'read', purchase: 'read', outsourcing: 'read', finance: 'read',
    batch: 'read', equipment: 'read', audit: 'read', backup: 'read', users: 'read',
  }

  function handle(path, method) {
    var q = path.split('?')[0]
    if (method === 'GET') {
      if (q === '/api/v1/serverinfo')
        return json({ appVersion: '演示版', uiLanguage: 'zh-CN', installerLanguage: 'zh-CN' })
      if (q === '/api/users/count') return json({ count: 1 })
      // 登录页探测「记住登录」：没有保存的凭证，返回 null 是正常的空状态，
      // 不该被当成未开放接口弹提示。
      if (q === '/api/remember/load') return json({ token: null })
      if (q === '/api/me')
        return json({ id: 1, username: 'demo', display_name: '演示用户', role: 'admin' })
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
      if (q === '/api/products') return json(demoProducts(currentCat()))
      if (q === '/api/parts') return json(demoParts(currentCat()))
      if (q === '/api/bom') return json(demoBom(currentCat()))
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
      if (q === '/api/login')
        return json({ token: 'demo-token', user: { id: 1, username: 'demo', display_name: '演示用户', role: 'admin' } })
      if (q === '/api/startup/ui-ready') return json({ ok: true })
    }
    // 所有写操作（库存批次调整、出入库、审批、新增/修改/删除等）一律拦截，
    // 明确提示演示版未开放，绝不伪造成功。
    return blocked(method + ' ' + path)
  }

  window.fetch = function (input, init) {
    var url = typeof input === 'string' ? input : (input && input.url) || ''
    var method = ((init && init.method) || (input && input.method) || 'GET').toUpperCase()
    var u
    try { u = new URL(url, location.href) } catch { return blocked(url) }
    // 只拦截本机相对 /api/ 请求；外链、静态资源照常。
    if (u.origin === location.origin && u.pathname.indexOf('/api/') === 0) {
      return Promise.resolve(handle(u.pathname + u.search, method))
    }
    return REAL_FETCH(input, init)
  }

  // 预加载回放数据；reef bundle 是异步 module，fetch 拦截已在上面装好。
  REAL_FETCH(new URL('../data/replay.json', location.href).href)
    .then(function (r) { return r.json() })
    .then(function (d) { DATA = d })
    .catch(function () { /* 数据加载失败就用内置兜底 */ })

  // 给静态站一个返回入口，不污染 reef 界面主体。
  document.addEventListener('DOMContentLoaded', function () {
    var a = document.createElement('a')
    a.href = '../index.html'
    a.textContent = '← 返回知海雷达'
    a.style.cssText =
      'position:fixed;right:12px;top:8px;z-index:99999;padding:5px 10px;' +
      'background:#18181b;color:#fff;border-radius:5px;font:12px system-ui;text-decoration:none'
    document.body.appendChild(a)
  })
})()
