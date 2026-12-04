// 回归测试：fixtures 链接校验器必须能抓到坏链，且当前快照必须通过。
// 用法：node --test scripts/check-fixture-links.test.mjs
import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync, writeFileSync, mkdtempSync, rmSync, cpSync } from 'node:fs'
import { execFileSync } from 'node:child_process'
import { tmpdir } from 'node:os'
import { join, dirname } from 'node:path'
import { fileURLToPath } from 'node:url'

const root = dirname(dirname(fileURLToPath(import.meta.url)))
const checker = join(root, 'scripts', 'check-fixture-links.mjs')
const fixtures = join(root, 'fixtures')

function runCheck(dir) {
  try {
    const out = execFileSync(process.execPath, [checker], {
      env: { ...process.env, FIXTURES_DIR: dir },
      encoding: 'utf8', stdio: ['ignore', 'pipe', 'pipe'],
    })
    return { ok: true, out }
  } catch (e) {
    return { ok: false, out: (e.stdout || '') + (e.stderr || '') }
  }
}

function withCopy(fn) {
  const dir = mkdtempSync(join(tmpdir(), 'fixturecheck-'))
  try {
    cpSync(fixtures, dir, { recursive: true })
    return fn(dir)
  } finally {
    rmSync(dir, { recursive: true, force: true })
  }
}

function mutate(dir, keyword, fn) {
  const p = join(dir, `${keyword}.json`)
  const data = JSON.parse(readFileSync(p, 'utf8'))
  fn(data)
  writeFileSync(p, JSON.stringify(data, null, 2) + '\n')
}

test('当前 fixtures 全部通过校验', () => {
  const r = runCheck(fixtures)
  assert.equal(r.ok, true, r.out)
  assert.match(r.out, /100 个快照/)
})

test('example.com 假链必须被抓到', () => {
  withCopy((dir) => {
    mutate(dir, '书包', (d) => { d.global[0].url = 'https://example.com/reviews/1' })
    const r = runCheck(dir)
    assert.equal(r.ok, false)
    assert.match(r.out, /不是知乎问答链接/)
  })
})

test('搜索页链接必须被抓到', () => {
  withCopy((dir) => {
    mutate(dir, '书包', (d) => { d.zhihu[0].url = 'https://www.zhihu.com/search?type=content&q=%E4%B9%A6%E5%8C%85' })
    const r = runCheck(dir)
    assert.equal(r.ok, false)
    assert.match(r.out, /仍是搜索页/)
  })
})

test('合成短号问题链接必须被抓到', () => {
  withCopy((dir) => {
    mutate(dir, '书包', (d) => { d.zhihu[0].url = 'https://www.zhihu.com/question/8701/answer/3701' })
    const r = runCheck(dir)
    assert.equal(r.ok, false)
    assert.match(r.out, /合成短号问题链接/)
  })
})

test('answer 证据链接不在 zhihu 列表必须被抓到', () => {
  withCopy((dir) => {
    mutate(dir, '书包', (d) => {
      const a = JSON.parse(d.answer)
      a.pain_points[0].evidence_url = 'https://www.zhihu.com/question/1234567890123456789/answer/1'
      d.answer = JSON.stringify(a)
    })
    const r = runCheck(dir)
    assert.equal(r.ok, false)
    assert.match(r.out, /evidence_url 不在 zhihu 列表/)
  })
})
