// 用法：node --test scripts/check-erp-demo.test.mjs
import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync, readdirSync } from 'node:fs'

const demo = new URL('../demo/', import.meta.url)
const erp = new URL('erp/', demo)
const replay = JSON.parse(readFileSync(new URL('data/replay.json', demo), 'utf8'))
const pages = new URL('https://example.test/zhihai-radar/')
const location = new URL('erp/index.html?c=便携咖啡机', pages)
let moduleInstance = 0

async function loadMock(t, serveReplay = async () => Response.json(replay)) {
  const calls = []
  const banner = { textContent: '', style: {} }
  const originalFetch = async (input, init) => {
    const url = new URL(input instanceof Request ? input.url : input, location)
    calls.push({ url: url.href, method: init?.method ?? input.method ?? 'GET', credentials: init?.credentials, redirect: init?.redirect })
    return url.pathname.endsWith('/data/replay.json') ? serveReplay() : new Response('asset')
  }
  const globals = {
    location,
    window: { fetch: originalFetch },
    document: { getElementById: () => banner },
    setTimeout: () => 0,
    clearTimeout: () => {},
  }
  for (const [key, value] of Object.entries(globals)) {
    const descriptor = Object.getOwnPropertyDescriptor(globalThis, key)
    Object.defineProperty(globalThis, key, { configurable: true, writable: true, value })
    t.after(() => {
      if (descriptor) Object.defineProperty(globalThis, key, descriptor)
      else delete globalThis[key]
    })
  }
  const module = await import(new URL(`mock.js?test=${++moduleInstance}`, erp))
  return { ...module, browser: globals.window, originalFetch, calls, banner }
}

function post(token) {
  return { method: 'POST', body: JSON.stringify({ token }) }
}

async function assertBlocked(response) {
  assert.equal(response.status, 403)
  const body = await response.json()
  assert.equal(body.code, 'DEMO_READONLY')
  assert.match(body.error, /演示版未开放/)
  assert.equal('token' in body, false)
}

test('默认 ERP 页从 Pages 子路径加载入口，等待回放并先安装 mock 再加载原 bundle', () => {
  const html = readFileSync(new URL('index.html', erp), 'utf8')
  const boot = readFileSync(new URL('boot.js', erp), 'utf8')
  assert.match(html, /<script type="module" src="\.\/boot\.js"><\/script>/)
  assert.match(html, /href="\.\/assets\/index-[\w-]+\.css"/)
  assert.match(html, /<div id="root"[^>]*\binert\b/)
  assert.match(html, /id="back" href="\.\.\/index\.html"/)
  assert.match(html, /connect-src 'self'; form-action 'none'/)
  assert.doesNotMatch(html, /(?:src|href)="\/|view=app|readback\.(?:js|css)/)
  assert.match(boot, /import \{ loadReplay, installMock \} from '\.\/mock\.js'/)
  assert.match(boot, /const replay = await loadReplay\(categoryId\)\s+window\.__RADAR_ERP_TOKEN__ = installMock\(replay\)[\s\S]*import\('\.\/assets\/index-[\w-]+\.js'\)/)
  assert.doesNotMatch(boot, /requestSubmit|\.click\(/)
  assert.match(boot, /returnUrl\.searchParams\.set\('c', categoryId\)/)
  for (const asset of [...html.matchAll(/href="(\.\/assets\/[^"]+)"/g), ...boot.matchAll(/import\('(\.\/assets\/[^']+)'\)/g)]) {
    assert.ok(readFileSync(new URL(asset[1], erp)).length > 0)
  }
})

test('ERP 品牌图使用相对路径，子目录部署不丢左上角 logo', () => {
  const assets = readdirSync(new URL('assets/', erp))
  const mark = assets.find((f) => f.startsWith('rferp-mark-'))
  assert.ok(mark, '品牌图文件应存在')
  for (const f of assets.filter((f) => /\.(js|css)$/.test(f))) {
    const s = readFileSync(new URL(`assets/${f}`, erp), 'utf8')
    // 真实 UI 构建默认写死 /assets/...，子目录部署会 404，左上角 logo 空白。
    assert.ok(!s.includes('/assets/rferp-mark-'), `${f} 不能引用绝对路径 /assets/rferp-mark-`)
  }
})

const cases = [
  { id: 1, name: '便携咖啡机', spec: '家居小家电', otherId: 2, rows: [['不锈钢滤网', 1, 3], ['食品级 PP 外壳', 1, 5]] },
  { id: 2, name: '折叠露营灯', spec: '户外装备', otherId: 1, rows: [['ABS 灯壳', 1, 4], ['LED 灯板', 1, 2]] },
]

for (const entry of cases) {
  test(`OPP-${entry.id} 的产品、零件和 BOM 来自同一条回放`, async (t) => {
    const mock = await loadMock(t)
    mock.installMock(await mock.loadReplay(entry.name))
    const get = async (path) => {
      const response = await mock.browser.fetch(path)
      assert.equal(response.status, 200, path)
      return response.json()
    }
    const products = await get('/api/products')
    assert.deepEqual(products.map(({ id, code, name, spec }) => ({ id, code, name, spec })), [
      { id: entry.id, code: `OPP-${entry.id}`, name: entry.name, spec: entry.spec },
    ])
    const parts = await get('/api/parts')
    const bom = await get(`/api/bom?product_id=${entry.id}`)
    assert.deepEqual(bom.map(row => [row.part_name, row.quantity, row.loss_rate]), entry.rows)
    assert.deepEqual(bom.map(row => row.product_id), [entry.id, entry.id])
    assert.deepEqual(parts.map(part => [part.id, part.code, part.name]), bom.map(row => [row.part_id, row.part_code, row.part_name]))
    assert.deepEqual(await get(`/api/bom?product_id=${entry.otherId}`), [])
    assert.deepEqual(mock.calls, [{
      url: new URL('data/replay.json', pages).href, method: 'GET', credentials: 'omit', redirect: 'error',
    }])
  })
}

test('延迟回放保持未启动，完成后才暴露对应品类', async (t) => {
  let releaseReplay
  const pendingResponse = new Promise(resolve => { releaseReplay = resolve })
  const mock = await loadMock(t, () => pendingResponse)
  const startup = mock.loadReplay('折叠露营灯').then(mock.installMock)
  assert.equal(mock.browser.fetch, mock.originalFetch)
  releaseReplay(Response.json(replay))
  await startup
  const response = await mock.browser.fetch('/api/products')
  assert.deepEqual((await response.json()).map(product => product.code), ['OPP-2'])
})

test('未知品类、回执不符、异步失败均不启动 mock', async (t) => {
  let response = Response.json(replay)
  const mock = await loadMock(t, async () => {
    if (!response) throw new Error('network failed')
    return response
  })
  const start = name => mock.loadReplay(name).then(mock.installMock)
  await assert.rejects(start('未知品类'), /does not match receipt/)
  assert.equal(mock.browser.fetch, mock.originalFetch)
  const invalid = structuredClone(replay.categories[1])
  invalid.adopt_result.bom_created += 1
  response = Response.json({ categories: [invalid] })
  await assert.rejects(start('折叠露营灯'), /does not match receipt/)
  assert.equal(mock.browser.fetch, mock.originalFetch)
  response = new Response(null, { status: 503 })
  await assert.rejects(start('折叠露营灯'), /Replay data unavailable/)
  response = null
  await assert.rejects(start('折叠露营灯'), /network failed/)
  assert.equal(mock.browser.fetch, mock.originalFetch)
})

test('回放目录使用 ERP 回执 ID，与机会编号分开', async (t) => {
  const category = structuredClone(replay.categories.find(entry => entry.id === '折叠露营灯'))
  category.adopt_result.product_id = 42
  const mock = await loadMock(t, async () => Response.json({ categories: [category] }))
  const data = await mock.loadReplay(category.id)
  assert.equal(data.product.code, `OPP-${category.detail.opportunity.id}`)
  assert.equal(data.product.id, 42)
  assert.deepEqual(data.bom.map(row => row.product_id), [42, 42])
})

test('本页仅接受模拟记住登录，权限为只读', async (t) => {
  const mock = await loadMock(t)
  const replayData = await mock.loadReplay(null)
  const injected = mock.installMock(replayData)
  const { fetch } = mock.browser
  const remembered = await fetch('/api/remember/load')
  assert.equal(remembered.status, 200)
  const { token, username } = await remembered.json()
  assert.ok(token)
  assert.equal(username, replayData.session.username)
  const login = await fetch('/api/remember/exchange', post(token))
  assert.equal(login.status, 200)
  const session = await login.json()
  assert.equal(session.token, injected)
  assert.deepEqual(session.user, replayData.session)
  const identity = await fetch('/api/me')
  assert.equal(identity.status, 200)
  assert.deepEqual(await identity.json(), session.user)
  const permissions = await fetch('/api/me/permissions')
  assert.equal(permissions.status, 200)
  const grants = await permissions.json()
  assert.equal(grants.hostOperations, false)
  for (const module of ['products', 'parts', 'bom']) assert.equal(grants.modules[module], 'read')
  assert.equal((await fetch('/api/startup/ui-ready', { method: 'POST' })).status, 200)
  await assertBlocked(await fetch('/api/remember/exchange', post('unexpected-token')))
  assert.equal(mock.calls.length, 1)
})

test('业务写操作和外站登录/API 均为 403，只有同来源静态 GET 透传', async (t) => {
  const mock = await loadMock(t)
  mock.installMock(await mock.loadReplay('便携咖啡机'))
  const { fetch } = mock.browser
  const { token } = await (await fetch('/api/remember/load')).json()
  for (const [path, method] of [
    ['/api/parts/stock-in', 'POST'], ['/api/parts/adjust-inbounds', 'POST'],
    ['/api/products/lots/adjust', 'POST'], ['/api/approvals', 'POST'],
    ['/api/bom', 'POST'], ['/api/bom', 'PUT'], ['/api/bom?id=1', 'DELETE'],
    ['/api/login', 'POST'], ['../data/replay.json', 'POST'],
    ['https://other.test/api/remember/load', 'GET'], ['https://other.test/api/me', 'GET'],
    ['https://other.test/api/remember/exchange', 'POST'], ['https://other.test/api/bom', 'POST'],
  ]) {
    await assertBlocked(await fetch(path, method === 'POST' ? post(token) : { method }))
  }
  await assertBlocked(await fetch(new Request('https://other.test/api/remember/exchange', post(token))))
  await assertBlocked(await fetch(new URL('https://other.test/api/remember/load')))
  const asset = './assets/index-x.js'
  assert.equal(await (await fetch(asset)).text(), 'asset')
  assert.deepEqual(mock.calls.map(call => [call.url, call.method, call.credentials, call.redirect]), [
    [new URL('data/replay.json', pages).href, 'GET', 'omit', 'error'],
    [new URL(asset, location).href, 'GET', 'omit', 'error'],
  ])
  assert.match(mock.banner.textContent, /演示版未开放/)
})

test('主站按实际采纳机会更新 ERP 新标签地址并保留 Pages 子路径', () => {
  const replayScript = readFileSync(new URL('replay.js', demo), 'utf8')
  const panel = readFileSync(new URL('../web/src/pages/AdoptPanel.tsx', demo), 'utf8')
  assert.match(replayScript, /catByOpportunity\(query\.get\('opportunity_id'\)\)/)
  const expression = replayScript.match(/new URL\('(erp\/index\.html)', SELF_DIR\)\s+erpUrl\.searchParams\.set\('c', erpCategory\.id\)/)
  assert.ok(expression)
  const url = new URL(expression[1], pages)
  url.searchParams.set('c', cases[1].name)
  assert.equal(url.pathname, '/zhihai-radar/erp/index.html')
  assert.equal(url.searchParams.get('c'), cases[1].name)
  assert.match(panel, /receipt\?\.product_id/)
  assert.match(panel, /url\.searchParams\.set\('open', 'bom'\)\s+url\.searchParams\.set\('product_id', String\(productID\)\)/)
  assert.match(panel, /href=\{erpUrl\} target="_blank" rel="noopener noreferrer"/)
})
