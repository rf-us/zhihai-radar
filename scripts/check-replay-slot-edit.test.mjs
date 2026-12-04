// 回归测试：静态回放层必须真正应用槽位编辑，不能保存后弹回录制值。
// 用法：node --test scripts/check-replay-slot-edit.test.mjs
import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { dirname, join } from 'node:path'
import vm from 'node:vm'

const root = dirname(dirname(fileURLToPath(import.meta.url)))
const source = readFileSync(join(root, 'demo', 'replay.js'), 'utf8')

function boot() {
  const noop = () => {}
  const fakeElement = {
    style: { setProperty: noop },
    appendChild: noop,
    setAttribute: noop,
    querySelector: () => fakeElement,
    offsetHeight: 0,
    classList: { add: noop, remove: noop },
    set textContent(v) {},
    get textContent() { return '' },
  }
  const window = {
    fetch: () => new Promise(() => {}), // 数据加载挂起，测试直接调 route
    open: noop,
    __RADAR_ERP_URL__: '',
  }
  const document = {
    currentScript: { src: 'http://localhost/demo/replay.js' },
    addEventListener: noop,
    querySelector: () => fakeElement,
    createElement: () => ({ ...fakeElement }),
    documentElement: { style: { setProperty: noop } },
    body: { appendChild: noop },
  }
  const sandbox = {
    window, document,
    location: { href: 'http://localhost/demo/', search: '', pathname: '/demo/', hash: '' },
    history: { replaceState: noop },
    URL, URLSearchParams, Response,
    ResizeObserver: class { observe() {} },
    console,
    setTimeout, clearTimeout,
  }
  window.window = window
  vm.createContext(sandbox)
  vm.runInContext(source, sandbox)
  return window.__RADAR_REPLAY_TEST__
}

function sampleData() {
  return {
    categories: [{
      id: 'lamp',
      keyword: '折叠露营灯',
      start: { revision: 1, status: 'collecting', slots: {}, messages: [], questions: [] },
      after_turn: {
        revision: 2,
        status: 'ready',
        slots: { market: 'eu', price: 'usd_30_80' },
        messages: [{ kind: 'user', text: '旧文本' }, { kind: 'ready', text: '信息齐了' }],
        questions: [{
          key: 'market', title: '目标市场',
          options: [{ value: 'na', label: '北美' }, { value: 'eu', label: '欧洲' }, { value: 'jp', label: '日本' }],
        }],
      },
      done: { revision: 3, status: 'done', slots: {}, messages: [], questions: [] },
      detail: { opportunity: { id: 1 } },
    }],
  }
}

test('保存槽位编辑后值真正生效', async () => {
  const api = boot()
  api.setData(sampleData())
  const res = await api.route('/api/dialogue/sessions/1/slots/market', 'PUT', { value: 'jp' })
  const snap = await res.json()
  assert.equal(snap.slots.market, 'jp', '保存后应变成日本，而不是弹回录制值')
  assert.equal(snap.status, 'ready')
  assert.ok(snap.messages.some((m) => (m.changed || []).some((c) => c.includes('日本'))), '应追加变更消息')
})

test('值没变时不追加消息、不涨 revision', async () => {
  const api = boot()
  api.setData(sampleData())
  const first = await (await api.route('/api/dialogue/sessions/1/slots/market', 'PUT', { value: 'jp' })).json()
  const again = await (await api.route('/api/dialogue/sessions/1/slots/market', 'PUT', { value: 'jp' })).json()
  assert.equal(again.slots.market, 'jp')
  assert.equal(again.revision, first.revision)
  assert.equal(again.messages.length, first.messages.length)
})

test('编辑用户消息会替换文本并重算条件', async () => {
  const api = boot()
  api.setData(sampleData())
  const res = await api.route('/api/dialogue/sessions/1/turns/0', 'PUT', { text: '想把折叠露营灯卖到欧洲，售价 $35，自有工厂。' })
  const snap = await res.json()
  assert.equal(snap.status, 'ready')
  assert.equal(snap.messages[0].text, '想把折叠露营灯卖到欧洲，售价 $35，自有工厂。')
})
