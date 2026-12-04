/* 静态回放层：让原版前端在没有后端的 GitHub Pages 上跑起来。
 *
 * 做法不是"另画一套界面"，而是把真实后端的响应录下来，在这里按同样的
 * 路径、状态码和状态机回放——看到的 UI 就是产品本身。
 *
 * 限制（页面上也会写明）：
 *   - 只分析已录制的品类；输入别的词会得到"示例站点不覆盖"的回复；
 *   - 参数不可改（成本、报价都是录制值），采纳写回是回放结果。
 */
;(function () {
  'use strict'

  // GitHub Pages 对 /opportunity/4 这类路径会 404，404.html 把原路径塞进 ?p=，
  // 这里在应用挂载前恢复地址栏，路由就能落在正确的页面上。
  // 以脚本自身地址为基准：演示站可能挂在 /<repo>/demo/、自定义域名根路径，
  // 也可能由 404.html 在任意深路径下加载，相对路径都不可靠。
  var SELF = (document.currentScript && document.currentScript.src) || location.href
  var SELF_DIR = new URL('./', SELF).href
  var DEMO_ROOT = new URL('./', SELF).pathname
  // 静态托管没有 SPA 回退：让前端改用 hash 路由，刷新/直链都不会 404。
  window.__RADAR_HASH_ROUTER__ = true
  var bootParams = new URLSearchParams(location.search)
  var deep = bootParams.get('p')
  if (deep && deep.charAt(0) === '/') {
    try { history.replaceState(null, '', DEMO_ROOT + '#' + deep) } catch (e) { /* 忽略 */ }
  }
  var params = new URLSearchParams(location.search)
  var state = {
    catId: params.get('c') || '',
    phase: 'start', // start | ready | analyzing | done
    revisionOffset: 0,
    costSaved: false,
    polled: 0,
    q1Batch: 0,
    snap: null,
    lastText: ''
  }

  function cat() {
    for (var i = 0; i < DATA.categories.length; i++) {
      if (DATA.categories[i].id === state.catId) return DATA.categories[i]
    }
    return DATA.categories[0]
  }
  function catByOpportunity(id) {
    for (var i = 0; i < DATA.categories.length; i++) {
      var c = DATA.categories[i]
      if (String(c.detail.opportunity.id) === String(id)) return c
    }
    return null
  }
  function catByKeyword(text) {
    for (var i = 0; i < DATA.categories.length; i++) {
      var c = DATA.categories[i]
      if (text.indexOf(c.keyword) >= 0) return c
    }
    return null
  }

  var DATA = null
  var readyResolve
  var ready = new Promise(function (r) { readyResolve = r })

  function json(body, status) {
    return new Response(JSON.stringify(body), {
      status: status || 200,
      headers: { 'Content-Type': 'application/json; charset=utf-8' }
    })
  }
  function empty(status) {
    return new Response(null, { status: status || 204 })
  }

  // 把槽位值翻成「标题=标签」，用于编辑后追加的 ready 消息。
  function slotLabel(questions, key, value) {
    var list = questions || []
    for (var i = 0; i < list.length; i++) {
      if (list[i].key !== key) continue
      var options = list[i].options || []
      var labels = String(value || '').split(',').map(function (v) {
        for (var j = 0; j < options.length; j++) {
          if (options[j].value === v) return options[j].label
        }
        return v
      })
      return list[i].title + '=' + labels.join('、')
    }
    return key + '=' + value
  }

  function snapshotFor(name) {
    var c = cat()
    var snap
    if (name === 'start') snap = JSON.parse(JSON.stringify(c.start))
    else if (name === 'ready') snap = JSON.parse(JSON.stringify(c.after_turn))
    else snap = JSON.parse(JSON.stringify(c.done))
    trimQ1(snap)
    snap.revision += state.revisionOffset
    return snap
  }

  // Q1（品类方向）选项在采集时已清空（避免快照里内嵌上百条）；
  // 回放层按当前批次动态生成 9 条，新会话轮换（配合对话页「换一批」）。
  function trimQ1(snap) {
    var qs = snap.questions || []
    for (var i = 0; i < qs.length; i++) {
      if (qs[i].key !== 'direction') continue
      var base = state.q1Batch * Q1_BATCH % DATA.categories.length
      var batch = []
      for (var k = 0; k < Q1_BATCH; k++) {
        var c = DATA.categories[(base + k) % DATA.categories.length]
        batch.push({ value: c.id, label: c.keyword, hint: c.detail.opportunity.category || '' })
      }
      qs[i].options = batch
      break
    }
  }
  var Q1_BATCH = 9

  // 用户输入了内置品类以外的词：给一条明确的拒答，不假装分析。
  function refused(text) {
    var snap = snapshotFor('start')
    snap.revision += 1
    snap.status = 'collecting'
    snap.messages = [
      { kind: 'user', text: text },
      {
        kind: 'refused',
        text: '这个和选品无关，我就不展开了。内置了 100 个品类示例，可以点「换一批」浏览，' +
          '或直接说一个品类、目标市场、售价和供应链。'
      }
    ]
    return snap
  }

  function analyzingSnapshot() {
    var snap = snapshotFor('done')
    snap.status = 'analyzing'
    snap.analysis = JSON.parse(JSON.stringify(cat().done.analysis || {}))
    snap.analysis.status = 'running'
    var sources = snap.analysis.sources || {}
    Object.keys(sources).forEach(function (k) {
      sources[k] = { status: 'running' }
    })
    return snap
  }

  function route(path, method, body) {
    var c = cat()

    // --- 会话 ---
    if (path === '/api/session') {
      if (method === 'DELETE') return empty(200)
      return json({ user: { id: 1, username: 'demo', display_name: '评委会员', role: 'admin' }, reefBase: 'static-demo' })
    }
    if (path === '/api/setup/status') return json({ reachable: true, needsSetup: false, tokenRequired: false })
    if (path === '/api/reef/status') {
      return json({
        connected: true, compatible: true, canAdopt: true, reefBase: 'static-demo',
        reef: { appVersion: 'demo', apiVersion: 1, schemaVersion: 41, databaseId: 'demo', storage: 'sqlite' },
        user: { id: 1, username: 'demo', display_name: '评委会员', role: 'admin' }
      })
    }
    if (path === '/api/settings/source') {
      return json({
        mode: 'fixture', fixtureReady: true, hasSecret: false,
        builtinKeywords: DATA.categories.map(function (x) { return x.keyword })
      })
    }
    if (path === '/api/auth/config') return json({ zhihu: false })
    if (path === '/api/opportunities') {
      return json(DATA.categories.map(function (x) { return x.detail.opportunity }))
    }

    // --- 对话 ---
    if (path === '/api/dialogue/sessions' && method === 'POST') {
      if (state.phase === 'analyzing') return json(state.snap, 200)
      state.q1Batch += 1 // 新会话换一批品类选项，配合对话页的「换一批」
      state.snap = snapshotFor(state.phase === 'ready' ? 'ready' : 'start')
      return json(state.snap, 200)
    }
    var mSess = path.match(/^\/api\/dialogue\/sessions\/([^/]+)$/)
    if (mSess && method === 'GET') {
      if (state.phase === 'analyzing') {
        state.polled += 1
        if (state.polled >= 2) {
          state.phase = 'done'
          state.snap = snapshotFor('done')
          return json(state.snap)
        }
        return json(analyzingSnapshot())
      }
      return json(state.snap || snapshotFor('start'))
    }
    var mTurns = path.match(/^\/api\/dialogue\/sessions\/([^/]+)\/turns$/)
    if (mTurns && method === 'POST') {
      var text = (body && body.text) || ''
      var hit = catByKeyword(text)
      if (!hit && state.phase === 'ready') return json({ error: '静态回放使用固定选品条件' }, 400)
      if (!hit) return json(refused(text))
      state.catId = hit.id
      state.phase = 'ready'
      state.snap = snapshotFor('ready')
      // 把最后一条用户消息换成用户实际输入的那句，避免"问 A 答 B"的错位。
      var msgs = state.snap.messages || []
      for (var i = msgs.length - 1; i >= 0; i--) {
        if (msgs[i].kind === 'user') { msgs[i].text = text; break }
      }
      return json(state.snap)
    }
    var mEditTurn = path.match(/^\/api\/dialogue\/sessions\/([^/]+)\/turns\/(\d+)$/)
    if (mEditTurn && method === 'PUT') {
      var turnText = (body && body.text) || ''
      var turnHit = catByKeyword(turnText)
      if (!turnHit) return json({ error: '静态回放只覆盖内置品类' }, 400)
      var turnIndex = Number(mEditTurn[2])
      state.catId = turnHit.id
      state.phase = 'ready'
      var turnSnap = snapshotFor('ready')
      var turnMsgs = turnSnap.messages || []
      if (turnIndex >= 0 && turnIndex < turnMsgs.length && turnMsgs[turnIndex].kind === 'user') {
        turnMsgs[turnIndex].text = turnText
      }
      state.snap = turnSnap
      return json(state.snap)
    }
    var mSlots = path.match(/^\/api\/dialogue\/sessions\/([^/]+)\/slots\/([^/]+)$/)
    if (mSlots && method === 'PUT') {
      // 之前的实现忽略提交值，直接回到录制快照——演示站里点了「保存」会弹回原值。
      // 这里把值真正写进快照，并像真实后端一样追加一条 ready 消息。
      var slotKey = decodeURIComponent(mSlots[2])
      var nextValue = body && typeof body.value === 'string' ? body.value : ''
      var snap = snapshotFor('ready')
      var prevValue = snap.slots[slotKey] || ''
      if (prevValue !== nextValue) {
        snap.slots[slotKey] = nextValue
        snap.messages.push({
          kind: 'ready',
          text: '已更新选品条件，可以重新分析。',
          changed: [slotLabel(snap.questions, slotKey, nextValue)]
        })
        snap.revision += 1
      }
      state.phase = 'ready'
      state.snap = snap
      return json(state.snap)
    }
    var mAnalyze = path.match(/^\/api\/dialogue\/sessions\/([^/]+)\/analyze$/)
    if (mAnalyze && method === 'POST') {
      state.phase = 'analyzing'
      state.polled = 0
      state.snap = analyzingSnapshot()
      // 202 也要带快照：前端会把返回值当成当前会话状态，空体会报 session_id undefined。
      return json(state.snap, 202)
    }
    var mReset = path.match(/^\/api\/dialogue\/sessions\/([^/]+)\/reset$/)
    if (mReset && method === 'POST') {
      if (state.phase !== 'ready' || !body || body.revision !== state.snap.revision) {
        return json({ error: '当前无法重置对话' }, 409)
      }
      state.revisionOffset = state.snap.revision + 1 - c.start.revision
      state.phase = 'start'
      state.snap = snapshotFor('start')
      return json(state.snap)
    }
    var mNext = path.match(/^\/api\/dialogue\/sessions\/([^/]+)\/next$/)
    if (mNext && method === 'POST') {
      state.revisionOffset = state.snap.revision + 1 - c.start.revision
      state.phase = 'start'
      state.polled = 0
      state.costSaved = false
      state.snap = snapshotFor('start')
      return json(state.snap, 201)
    }

    // --- 机会 / 成本 / 供应链 ---
    if (path === '/api/opportunity') {
      var id = new URLSearchParams(path.split('?')[1] || '').get('id')
      var found = catByOpportunity(id) || c
      return json(state.costSaved ? found.detail_after_cost : found.detail)
    }
    var mCost = path.match(/^\/api\/opportunities\/(\d+)\/cost$/)
    if (mCost) {
      if (method === 'POST') state.costSaved = true
      return json(catByOpportunity(mCost[1]) ? (catByOpportunity(mCost[1]).cost) : c.cost)
    }
    if (path === '/api/suppliers') {
      if (method === 'POST') return json(Object.assign({ id: 999 }, body))
      return json(c.suppliers)
    }
    var mQuotes = path.match(/^\/api\/opportunities\/(\d+)\/quotes$/)
    if (mQuotes) {
      if (method === 'POST') return json(Object.assign({ id: 999 }, body))
      return json((catByOpportunity(mQuotes[1]) || c).quotes)
    }
    if (/^\/api\/opportunities\/\d+\/quotes\/compare/.test(path)) return json(c.compare)
    if (/^\/api\/opportunities\/\d+\/quotes\/\d+\/select$/.test(path)) return json({ status: 'ok' })
    var mReport = path.match(/^\/api\/opportunities\/(\d+)\/report$/)
    if (mReport) {
      var target = catByOpportunity(mReport[1]) || c
      return REAL_FETCH(new URL('data/' + target.report, SELF_DIR).href)
    }
    if (/^\/api\/opportunities\/\d+\/adopt\/preview$/.test(path)) return json(c.adopt_preview)
    if (/^\/api\/opportunities\/\d+\/adopt$/.test(path)) return json(c.adopt_result)

    return json({})
  }

  var REAL_FETCH = window.fetch.bind(window)
  window.fetch = function (input, init) {
    var url = typeof input === 'string' ? input : (input && input.url) || ''
    var method = ((init && init.method) || (input && input.method) || 'GET').toUpperCase()
    var path = url
    try { path = new URL(url, location.href).pathname } catch (e) { /* 相对路径 */ }
    if (path.indexOf('/api/') !== 0) return REAL_FETCH(input, init)
    var body = null
    try { body = init && init.body ? JSON.parse(init.body) : null } catch (e) { body = null }
    return ready.then(function () { return route(path, method, body) })
  }

  // 下载链接跳过 fetch，单独映射到同一个录制 PDF。
  function mapReport(value) {
    if (typeof value === 'string' && value.indexOf('/api/opportunities/') === 0 && value.indexOf('/report') > 0) {
      var m = value.match(/opportunities\/(\d+)\/report/)
      var target = m ? catByOpportunity(m[1]) : null
      return new URL('data/' + (target || cat()).report, SELF_DIR).href
    }
    return value
  }
  document.addEventListener('click', function (e) {
    var a = e.target && e.target.closest ? e.target.closest('a[href]') : null
    if (!a) return
    var mapped = mapReport(a.getAttribute('href'))
    if (mapped !== a.getAttribute('href')) {
      e.preventDefault()
      window.open(mapped, '_blank')
    }
  }, true)

  // --- 顶部演示条 ---
  // 使用下拉选择定位已录制的品类。
  function mountBanner() {
    var banner = document.querySelector('.demo-bar')
    var select = document.createElement('select')
    select.className = 'demo-bar__select'
    select.setAttribute('aria-label', '选择演示品类')
    DATA.categories.forEach(function (c) {
      var o = document.createElement('option')
      o.value = c.id
      o.textContent = c.keyword + ' · ' + (c.detail && c.detail.opportunity && c.detail.opportunity.category || '')
      if (c.id === state.catId) o.selected = true
      select.appendChild(o)
    })
    select.onchange = function () {
      location.href = DEMO_ROOT + '?c=' + encodeURIComponent(select.value)
    }
    banner.querySelector('.demo-bar__controls').appendChild(select)
    new ResizeObserver(function () {
      document.documentElement.style.setProperty('--demo-bar-height', banner.offsetHeight + 'px')
    }).observe(banner)

    // 采纳成功后的「打开 ERP 界面」跳到 RFERP 真实 UI 的演示页（携带当前品类）。
    // 旧 erp.html 保留为降级入口，但默认走真实构建产物版本。
    window.__RADAR_ERP_URL__ = 'erp/index.html?c=' + encodeURIComponent(state.catId)
  }

  // 离线回归测试钩子：暴露纯路由，不参与页面渲染。
  window.__RADAR_REPLAY_TEST__ = {
    setData: function (data) {
      DATA = data
      if (data && data.categories && data.categories.length) state.catId = data.categories[0].id
    },
    route: route
  }

  REAL_FETCH(new URL('data/replay.json', SELF_DIR).href)
    .then(function (r) { return r.json() })
    .then(function (data) {
      DATA = data
      if (!state.catId) state.catId = data.categories[0].id
      state.snap = snapshotFor('start')
      mountBanner()
      readyResolve()
    })
    .catch(function (err) {
      readyResolve()
      console.error('回放数据加载失败', err)
      var p = document.createElement('p')
      p.textContent = '回放数据加载失败：' + err
      document.body.appendChild(p)
    })
})()
