// 把软件前端构建产物同步到静态站 demo/app，并重新生成 demo/index.html。
//
// 背景（issue #37-9）：软件窗口用 internal/webassets/dist 里 go:embed 的产物，
// 静态站用 demo/app 里的另一份拷贝。两份一旦不同步，两边体验就会漂移。
// 这个脚本把"同步"收敛成一条命令：构建完前端后跑它即可。
//
// 用法：node scripts/sync-demo.mjs
//   （前置：cd web && npm run build 已生成 internal/webassets/dist）
import { cpSync, existsSync, mkdirSync, readdirSync, rmSync } from 'node:fs'
import { execFileSync } from 'node:child_process'
import { fileURLToPath } from 'node:url'
import { dirname, join } from 'node:path'

const root = dirname(dirname(fileURLToPath(import.meta.url)))
const dist = join(root, 'internal', 'webassets', 'dist')
const demoApp = join(root, 'demo', 'app')

if (!existsSync(join(dist, 'index.html'))) {
  console.error('找不到前端构建产物：请先 cd web && npm run build')
  process.exit(1)
}

// 清掉旧产物再复制，避免内容哈希变化后残留旧文件。
rmSync(demoApp, { recursive: true, force: true })
mkdirSync(demoApp, { recursive: true })
cpSync(dist, demoApp, { recursive: true })

const copied = readdirSync(join(demoApp, 'assets')).filter((f) => f.endsWith('.js') || f.endsWith('.css'))
console.log('已同步静态站产物：', copied.join(', '))

// 重新生成 demo/index.html（插入 replay.js 与 demo.css）。
execFileSync(process.execPath, [join(root, 'scripts', 'make-demo-index.mjs')], { stdio: 'inherit' })
console.log('静态站与软件前端已同步')
