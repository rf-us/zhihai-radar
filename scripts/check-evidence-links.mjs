// 校验 demo 回放数据里的证据链接：必须是真实知乎问答，不能是合成假链或搜索页。
// 用法：node scripts/check-evidence-links.mjs
import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { dirname, join } from 'node:path'

const root = dirname(dirname(fileURLToPath(import.meta.url)))
const dataPath = process.env.REPLAY_DATA || join(root, 'demo', 'data', 'replay.json')
const data = JSON.parse(readFileSync(dataPath, 'utf8'))

// 只接受 zhihu.com/question/<长号>（可带 /answer/<号>）。
const QA = /^https:\/\/(?:www\.)?zhihu\.com\/question\/\d{6,}(?:\/answer\/\d+)?$/

let checked = 0
const errors = []
for (const cat of data.categories) {
  const visit = (ev, seen) => {
    if (!ev || typeof ev.url !== 'string') return
    checked++
    if (!QA.test(ev.url)) {
      if (ev.url.includes('/search?')) errors.push(`${cat.keyword}: 仍是搜索页 ${ev.url}`)
      else if (/\/question\/\d{1,6}(?:\/|$)/.test(ev.url)) errors.push(`${cat.keyword}: 合成短号问题链接 ${ev.url}`)
      else errors.push(`${cat.keyword}: 不是知乎问答链接 ${ev.url}`)
    }
    if (seen.has(ev.url)) errors.push(`${cat.keyword}: 重复链接 ${ev.url}`)
    seen.add(ev.url)
  }
  for (const key of ['detail', 'detail_after_cost']) {
    // 每个列表内单独查重；detail 与 detail_after_cost 内容相同属正常状态差异。
    const seen = new Set()
    for (const ev of cat[key]?.evidence || []) visit(ev, seen)
  }
}
if (errors.length) {
  console.error('证据链接校验失败：\n  ' + errors.slice(0, 20).join('\n  '))
  process.exit(1)
}
console.log(`证据链接校验通过：${checked} 条，均为真实知乎问答链接`)
