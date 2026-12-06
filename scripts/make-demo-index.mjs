// 由 demo/app/index.html 生成 demo/index.html：插入回放脚本与演示样式。
//
// 为什么要生成而不是手写：前端产物带内容哈希，手写 index.html 每次构建都得改。
import { readFileSync, writeFileSync, copyFileSync } from 'node:fs'

const src = new URL('../demo/app/index.html', import.meta.url)
const out = new URL('../demo/index.html', import.meta.url)
const experienceSetting = process.env.RADAR_EXPERIENCE_URL?.trim()
const experienceUrl = experienceSetting ? new URL(experienceSetting) : null
if (experienceUrl && (experienceUrl.protocol !== 'https:' || experienceUrl.username || experienceUrl.password)) {
  throw new Error('RADAR_EXPERIENCE_URL 必须是无需内嵌凭证的 HTTPS 地址')
}
if (experienceUrl?.origin === 'https://rf-us.github.io' &&
    /^\/zhihai-radar(?:\/demo)?\/?$/.test(experienceUrl.pathname)) {
  throw new Error('RADAR_EXPERIENCE_URL 应指向实际服务，不能指向静态回放站')
}
const experienceLink = experienceUrl
  ? `<a class="demo-bar__experience" href="${experienceUrl.href.replaceAll('&', '&amp;')}">实际体验（网页版）</a>`
  : '<a class="demo-bar__experience" href="https://github.com/rf-us/zhihai-radar/releases/latest">下载体验包</a>'

let html = readFileSync(src, 'utf8').replace(/\r/g, '')
// 产物在 demo/app/ 下，入口在 demo/：把 ./assets/ 重写为 ./app/assets/
html = html.replaceAll('./assets/', './app/assets/')
// favicon/触摸图标已在 demo/ 根引用（./favicon.*），从产物复制过来
for (const f of ['favicon.ico', 'favicon.svg', 'apple-touch-icon.png']) {
  try {
    copyFileSync(new URL(`../demo/app/${f}`, import.meta.url), new URL(`../demo/${f}`, import.meta.url))
  } catch {
    // 前端产物缺失该文件时跳过，不阻塞回放站生成
  }
}
if (!html.includes('replay.js')) {
  html = html.replace(
    '</head>',
    '    <link rel="stylesheet" href="./demo.css" />\n' +
      '    <script src="./replay.js"></script>\n' +
      '  </head>',
  )
}
html = html.replace('<body>', () => `<body>
    <header class="demo-bar">
      <div class="demo-bar__controls">
        <span class="demo-bar__label">静态回放站</span>
      </div>
      <nav class="demo-bar__links" aria-label="体验与相关产品">
        ${experienceLink}
        <a href="https://www.rferp.cn/">RFERP 官网</a>
      </nav>
      <div class="demo-bar__notes">
        <span>回放参数固定，采纳结果仅作展示。</span>
        <span>知海选品雷达基于 RFERP 的能力构建，两者由同一团队开发。</span>
      </div>
    </header>
    <noscript>这是静态回放站，需要启用 JavaScript。</noscript>`)

writeFileSync(out, html)

// Pages 对深链接没有 SPA 回退：用 404.html 把原路径转成 ?p= 再回首页，
// 由 replay.js 在挂载前还原地址栏。
const fallback = `<!doctype html>
<meta charset="utf-8" />
<title>知海选品雷达</title>
<script>
  ;(function () {
    var parts = location.pathname.split('/')
    var i = parts.indexOf('demo')
    var root = i >= 0 ? parts.slice(0, i + 1).join('/') + '/' : '/'
    // 防循环：search 已带 p= 却仍显示本页，说明回退没成功，直接回根。
    if (location.search.indexOf('p=') === 0) { location.replace(root); return }
    var rest = location.pathname.slice(root.length - 1)
    location.replace(root + '?p=' + encodeURIComponent(rest + location.search))
  })()
</script>
`
writeFileSync(new URL('../demo/404.html', import.meta.url), fallback)
console.log('已生成 demo/index.html 与 demo/404.html')
