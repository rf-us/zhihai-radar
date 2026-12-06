// 回归测试：静态站默认显示只读回执，完整 ERP 演示继续拦截未开放接口。
// 用法：node --test scripts/check-erp-demo.test.mjs
import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { dirname, join } from 'node:path'
import vm from 'node:vm'

const root = dirname(dirname(fileURLToPath(import.meta.url)))
const erpDir = join(root, 'demo', 'erp')

function loadMock() {
  const calls = []
  const realFetch = (input) => {
    calls.push(String(input))
    return Promise.resolve({ ok: true, status: 200 })
  }
  const listeners = {}
  const banner = { textContent: '', style: {}, _t: null }
  const sandbox = {
    window: { fetch: realFetch },
    location: { search: '?c=coffee', href: 'http://localhost/erp/index.html?c=coffee', origin: 'http://localhost' },
    document: {
      body: { appendChild() {} },
      getElementById() { return banner },
      createElement() { return { style: {}, set textContent(v) { banner.textContent = v } } },
      addEventListener(k, fn) { listeners[k] = fn },
    },
    URL, URLSearchParams, Response, setTimeout, clearTimeout,
  }
  sandbox.window.window = sandbox.window
  vm.createContext(sandbox)
  vm.runInContext(readFileSync(join(erpDir, 'mock.js'), 'utf8'), sandbox)
  return { fetch: sandbox.window.fetch, calls, banner }
}

test('演示页默认加载只读回执，完整界面先加载 mock 再加载 ERP bundle', () => {
  const html = readFileSync(join(erpDir, 'index.html'), 'utf8')
  const views = html.match(/if \(params\.get\('view'\) === 'app'\) \{([\s\S]+?)\} else \{([\s\S]+?)^\s*\}/m)
  assert.ok(views, '完整 ERP 界面须由 view=app 显式开启')
  const [, app, readback] = views
  assert.match(app, /assets\/index-[A-Za-z0-9_-]+\.css/)
  assert.match(app, /await import\('\.\/mock\.js'\)[\s\S]+await import\('\.\/assets\/index-[A-Za-z0-9_-]+\.js'\)/)
  assert.match(readback, /import\('\.\/readback\.js'\)/)
  assert.match(readback, /showReadback\(params\.get\('c'\)\)/)
  // 路径必须是相对的，GitHub Pages 子目录部署才不会 404。
  assert.ok(!html.includes('src="/assets/'), '不能用绝对路径 /assets/')
})

test('只读接口开放：产品、零件、BOM、登录', async () => {
  const { fetch } = loadMock()
  for (const [path, method] of [
    ['/api/products', 'GET'], ['/api/parts', 'GET'], ['/api/bom', 'GET'],
    ['/api/login', 'POST'], ['/api/me', 'GET'], ['/api/me/permissions', 'GET'],
  ]) {
    const r = await fetch(path, { method })
    assert.equal(r.status, 200, `${method} ${path} 应开放`)
    await r.json()
  }
})

test('演示产品来自回放数据，不是硬编码空壳', async () => {
  const { fetch } = loadMock()
  const r = await fetch('/api/products')
  const products = await r.json()
  assert.ok(Array.isArray(products) && products.length > 0)
  assert.match(products[0].name, /\S/, '产品应有名称')
  assert.match(products[0].code, /^OPP-/)
})

test('写操作被拦截：403 + 明确提示（库存/出入库/审批等）', async () => {
  const { fetch, banner } = loadMock()
  for (const path of ['/api/parts/stock-in', '/api/parts/adjust-inbounds', '/api/products/lots/adjust', '/api/bom']) {
    const r = await fetch(path, { method: 'POST', body: '{}' })
    assert.equal(r.status, 403, `${path} 必须拦截`)
    const body = await r.json()
    assert.equal(body.code, 'DEMO_READONLY')
    assert.match(body.error, /演示版未开放/)
  }
  assert.match(banner.textContent, /演示版未开放/, '应显示可见提示横幅')
})

test('非 API 请求透传，不破坏静态资源', async () => {
  const { fetch, calls } = loadMock()
  await fetch('./assets/index-x.js')
  assert.ok(calls.includes('./assets/index-x.js'), '静态资源必须走真实 fetch')
  assert.ok(!calls.some((u) => u.includes('/api/')), 'API 请求不能被透传')
})

test('主站采纳后跳转指向当前品类的只读回执', () => {
  const js = readFileSync(join(root, 'demo', 'replay.js'), 'utf8')
  assert.match(js, /__RADAR_ERP_URL__\s*=\s*'erp\/index\.html\?c='\s*\+\s*encodeURIComponent\(category\.id\)/)
})
