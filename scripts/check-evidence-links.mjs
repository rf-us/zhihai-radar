// 校验 demo 回放数据里的证据链接：必须是真实知乎域，不含合成假链。
// 用法：node scripts/check-evidence-links.mjs
import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { dirname, join } from 'node:path'

const root = dirname(dirname(fileURLToPath(import.meta.url)))
const dataPath = process.env.REPLAY_DATA || join(root, 'demo', 'data', 'replay.json')
const data = JSON.parse(readFileSync(dataPath, 'utf8'))

let checked = 0
const errors = []
for (const cat of data.categories) {
  const visit = (ev, seen) => {
    if (!ev || typeof ev.url !== 'string') return
    checked++
    let u
    try { u = new URL(ev.url) } catch { errors.push(`${cat.keyword}: URL 非法 ${ev.url}`); return }
    if (u.hostname !== 'www.zhihu.com' && u.hostname !== 'zhihu.com') {
      errors.push(`${cat.keyword}: 非知乎域名 ${ev.url}`)
    }
    // 合成假链：question/1001~1003、2101、3101 这类短号 + 固定 answer 号。
    if (/\/(1001|1002|1003|2101|2102|3101)\//.test(u.pathname)) {
      errors.push(`${cat.keyword}: 仍是合成假链 ${ev.url}`)
    }
    // 同一品类内重复 URL 没有意义（共享引用改动时会暴露）。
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
console.log(`证据链接校验通过：${checked} 条，均为真实知乎域、无合成假链`)
