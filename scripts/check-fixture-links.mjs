// 校验 fixtures/*.json 离线快照里的链接：必须可点开，不能是合成假链。
// 用法：node scripts/check-fixture-links.mjs
import { readFileSync, readdirSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { dirname, join } from 'node:path'

const root = dirname(dirname(fileURLToPath(import.meta.url)))
const dir = process.env.FIXTURES_DIR || join(root, 'fixtures')
const ALLOWED_HOSTS = new Set(['www.zhihu.com', 'zhihu.com', 'www.bing.com'])

let checked = 0
const errors = []
const files = readdirSync(dir).filter((f) => f.endsWith('.json'))
for (const file of files) {
  let data
  try {
    data = JSON.parse(readFileSync(join(dir, file), 'utf8'))
  } catch (e) {
    errors.push(`${file}: JSON 解析失败 ${e.message}`)
    continue
  }
  const zhihuUrls = new Set()
  for (const key of ['zhihu', 'global', 'hot']) {
    for (const item of data[key] || []) {
      if (!item || typeof item.url !== 'string') continue
      checked++
      let u
      try {
        u = new URL(item.url)
      } catch {
        errors.push(`${file}: URL 非法 ${item.url}`)
        continue
      }
      if (!ALLOWED_HOSTS.has(u.hostname)) {
        errors.push(`${file}: 非允许域名 ${item.url}`)
      }
      if (u.hostname === 'example.com' || u.hostname.endsWith('.example.com')) {
        errors.push(`${file}: 仍是合成假链 ${item.url}`)
      }
      if (/^\/question\/\d{1,6}(?:\/|$)/.test(u.pathname)) {
        errors.push(`${file}: 合成短号问题链接 ${item.url}`)
      }
      if (/^\/hot\/\d+/.test(u.pathname)) {
        errors.push(`${file}: 合成热搜链接 ${item.url}`)
      }
      if (key === 'zhihu') zhihuUrls.add(item.url)
    }
  }
  // answer 里的证据链接必须指向本快照 zhihu 列表中的地址，否则验证卡点开会 404。
  if (typeof data.answer === 'string' && data.answer.trim()) {
    let answer
    try {
      answer = JSON.parse(data.answer)
    } catch (e) {
      errors.push(`${file}: answer 解析失败 ${e.message}`)
      continue
    }
    for (const pp of answer.pain_points || []) {
      if (!pp || typeof pp.evidence_url !== 'string') continue
      checked++
      if (!zhihuUrls.has(pp.evidence_url)) {
        errors.push(`${file}: evidence_url 不在 zhihu 列表 ${pp.evidence_url}`)
      }
    }
  }
}
if (errors.length) {
  console.error('fixtures 链接校验失败：\n  ' + errors.slice(0, 20).join('\n  '))
  process.exit(1)
}
console.log(`fixtures 链接校验通过：${files.length} 个快照、${checked} 条链接，均可点开`)
