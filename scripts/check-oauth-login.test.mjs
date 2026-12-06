// 回归测试：知乎 OAuth 入口必须真正接到后端，且回放层字段与后端一致。
// 现状曾出现"后端实现完整但前端从未读取 /api/auth/config"的漂移，这里钉死。
// 用法：node --test scripts/check-oauth-login.test.mjs
import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { dirname, join } from 'node:path'

const root = dirname(dirname(fileURLToPath(import.meta.url)))
const login = readFileSync(join(root, 'web', 'src', 'pages', 'LoginPage.tsx'), 'utf8')
const replay = readFileSync(join(root, 'demo', 'replay.js'), 'utf8')

test('登录页读取 /api/auth/config 并按 enabled 显示入口', () => {
  assert.ok(login.includes("'/api/auth/config'"), '登录页必须探测 OAuth 配置')
  assert.ok(login.includes('res.enabled'), '必须读取后端 enabled 字段')
  assert.ok(login.includes('/api/auth/zhihu/start'), '必须有跳转授权页的入口')
})

test('回放层 auth/config 与后端同形', () => {
  assert.match(replay, /\/api\/auth\/config'\)\s*return json\(\{\s*enabled:\s*false\s*\}/,
    '回放层必须返回 { enabled: false }，不能是旧的 { zhihu: false }')
})
