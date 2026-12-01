// 由 demo/app/index.html 生成 demo/index.html：插入回放脚本与演示样式。
//
// 为什么要生成而不是手写：前端产物带内容哈希，手写 index.html 每次构建都得改。
import { readFileSync, writeFileSync } from 'node:fs'

const src = new URL('../demo/app/index.html', import.meta.url)
const out = new URL('../demo/index.html', import.meta.url)

let html = readFileSync(src, 'utf8')
// 产物在 demo/app/ 下，入口在 demo/：把资源路径重写为 ./app/assets/。
// Vite 产物可能是 ./assets/ 或 /assets/（绝对路径在子路径部署下会 404），两种都处理。
html = html.replaceAll('./assets/', './app/assets/')
html = html.replaceAll('/assets/', './app/assets/')
if (!html.includes('replay.js')) {
  html = html.replace(
    '</head>',
    '    <link rel="stylesheet" href="./demo.css" />\n' +
      '    <script src="./replay.js"></script>\n' +
      '    <link rel="icon" href="data:," />\n' +
      '  </head>',
  )
}
html = html.replace('<body>', '<body>\n    <noscript>这是静态回放站，需要启用 JavaScript。</noscript>')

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
