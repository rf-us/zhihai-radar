// 回归测试：证据链接校验器必须真的能抓到坏链，且当前 demo 数据必须通过。
// 用法：node --test scripts/check-evidence-links.test.mjs
import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync, writeFileSync, mkdtempSync, rmSync } from 'node:fs'
import { execFileSync } from 'node:child_process'
import { tmpdir } from 'node:os'
import { join, dirname } from 'node:path'
import { fileURLToPath } from 'node:url'

const root = dirname(dirname(fileURLToPath(import.meta.url)))
const checker = join(root, 'scripts', 'check-evidence-links.mjs')
const realData = join(root, 'demo', 'data', 'replay.json')

function runCheck(dataPath) {
  try {
    const out = execFileSync(process.execPath, [checker], {
      env: { ...process.env, REPLAY_DATA: dataPath },
      encoding: 'utf8', stdio: ['ignore', 'pipe', 'pipe'],
    })
    return { ok: true, out }
  } catch (e) {
    return { ok: false, out: (e.stdout || '') + (e.stderr || '') }
  }
}

test('当前 demo 数据全部通过校验', () => {
  const data = JSON.parse(readFileSync(realData, 'utf8'))
  let expected = 0
  for (const cat of data.categories) {
    for (const key of ['detail', 'detail_after_cost']) {
      expected += (cat[key]?.evidence || []).length
    }
  }
  const r = runCheck(realData)
  assert.equal(r.ok, true, r.out)
  assert.match(r.out, new RegExp(`${expected} 条`))
})

test('合成假链必须被抓到', () => {
  const dir = mkdtempSync(join(tmpdir(), 'linkcheck-'))
  try {
    const data = JSON.parse(readFileSync(realData, 'utf8'))
    data.categories[0].detail.evidence[0].url = 'https://www.zhihu.com/question/1001/answer/2001'
    const p = join(dir, 'bad.json')
    writeFileSync(p, JSON.stringify(data))
    const r = runCheck(p)
    assert.equal(r.ok, false)
    assert.match(r.out, /合成短号问题链接/)
  } finally { rmSync(dir, { recursive: true, force: true }) }
})

test('非知乎域名必须被抓到', () => {
  const dir = mkdtempSync(join(tmpdir(), 'linkcheck-'))
  try {
    const data = JSON.parse(readFileSync(realData, 'utf8'))
    data.categories[0].detail.evidence[0].url = 'https://evil.example.com/x'
    const p = join(dir, 'bad.json')
    writeFileSync(p, JSON.stringify(data))
    const r = runCheck(p)
    assert.equal(r.ok, false)
    assert.match(r.out, /不是知乎问答链接/)
  } finally { rmSync(dir, { recursive: true, force: true }) }
})

test('搜索页链接必须被抓到', () => {
  const dir = mkdtempSync(join(tmpdir(), 'linkcheck-'))
  try {
    const data = JSON.parse(readFileSync(realData, 'utf8'))
    data.categories[0].detail.evidence[0].url = 'https://www.zhihu.com/search?type=content&q=%E4%B9%A6%E5%8C%85'
    const p = join(dir, 'bad.json')
    writeFileSync(p, JSON.stringify(data))
    const r = runCheck(p)
    assert.equal(r.ok, false)
    assert.match(r.out, /仍是搜索页/)
  } finally { rmSync(dir, { recursive: true, force: true }) }
})

test('非法 URL 必须被抓到', () => {
  const dir = mkdtempSync(join(tmpdir(), 'linkcheck-'))
  try {
    const data = JSON.parse(readFileSync(realData, 'utf8'))
    data.categories[0].detail.evidence[0].url = 'not-a-url'
    const p = join(dir, 'bad.json')
    writeFileSync(p, JSON.stringify(data))
    const r = runCheck(p)
    assert.equal(r.ok, false)
    assert.match(r.out, /不是知乎问答链接/)
  } finally { rmSync(dir, { recursive: true, force: true }) }
})
