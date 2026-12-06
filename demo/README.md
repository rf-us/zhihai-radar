# 静态回放站（公网 Demo）

纯静态：没有后端、没有数据库、没有凭证。挂到 GitHub Pages 就能给任何人点。

## 它是什么，不是什么

| 是 | 不是 |
|---|---|
| 录制 100 个内置品类的后端响应（`data/replay.json` 与配套 PDF） | 实时分析需要运行客户端或服务器版本 |
| 原版前端产物（`app/`）在浏览器里重放这些响应 | 参数不可改（成本、报价都是录制值） |
| 能走完：对话 → 验证卡 → 成本 → 比价 → 采纳 → PDF | 采纳是回放结果，不会写入任何系统 |

顶部标明「静态回放站」，并提供 RFERP 官网和体验入口。
有独立网页版服务时，配置仓库的 Actions 变量 `RADAR_EXPERIENCE_URL` 为已确认的 HTTPS 地址，入口显示「实际体验（网页版）」。
本地生成时可以提供同名环境变量。地址留空时，入口显示「下载体验包」，指向 GitHub Release 最新版。

## 内置品类

内置 100 个品类（`assets/catalog.json` 是唯一数据源）：97 个由
`scripts/make_fixtures.py` 生成的离线快照，外加 3 个真实录制的首发品类
（便携咖啡机 / 折叠露营灯 / 宠物饮水机）。对话页示例问句「换一批」轮换浏览，
顶部演示条下拉可直达任意品类。

输入内置品类以外的词会得到明确的拒答，不会假装分析。

## 演示 ERP

采纳成功后，「在新标签页打开 ERP」会进入
`erp/index.html?c=<品类 ID>&open=bom&product_id=<写回产品 ID>`。
品类由请求中的机会编号选择，目标产品 ID 取自该品类的采纳回执。
页面运行 **RFERP（仁风仓库管理系统）的 React 前端构建产物**，
并通过模拟只读会话使用原生 BOM 入口。`erp/mock.js` 在 bundle 前拦截 `fetch`：

- 开放只读接口（登录、产品、零件、BOM、工作台数据），演示数据取自当前品类的回放快照；
- 所有写操作（库存批次调整、出入库、审批、新增/修改/删除）返回 403 与
  「演示版未开放」提示，不做假交互。

`erp.html` 提供导入回执诊断入口。更新真实 UI 时，从应用 Radar 补丁的同一个
Reef 构建复制 `internal/webassets/dist/{assets,favicon.ico,favicon.png}` 到 `demo/erp/`。
构建前端时使用 `--base=./`，使品牌图可从 `/demo/erp/` 子目录加载。
并按新 bundle 的哈希文件名更新 `demo/erp/boot.js` 的 import 和 `demo/erp/index.html` 的样式引用。
回归测试：`node --test scripts/check-erp-demo.test.mjs`（CI 的 demo-drift job 会跑），
会同时检查品牌图文件存在、bundle 里没有绝对 `/assets/rferp-mark-` 引用。

## 本地预览

```bash
cd demo
python -m http.server 8099        # 只验证内部跳转
# 验证深链接（模拟 Pages 的 404 回退）：用带 404.html 的静态服务，或直接看部署后的站点
```

## 重新录制

数据不是手写的，全部来自真实运行（fixture 模式 + 托管 RFERP）：

1. 生成快照与目录：`PYTHONUTF8=1 python scripts/make_fixtures.py`；
2. 编译服务端：`go build -o .tmp/capture/radar-server.exe ./cmd/radar`；
3. 起服务（fixture 模式，REEF_MANAGED=1 指向 rferp-server.exe）；
4. 跑 `PYTHONUTF8=1 python scripts/capture_replay.py`（逐品类走完
   对话 → 分析 → 比价 → 成本 → 报告 PDF → 采纳写回）；
5. 补网页报告：`go run ./cmd/replaydoc -file demo/data/replay.json`。
   它从已录制的机会/证据/成本/报价现场组装 `report_document`；
   静态站决策页会直接渲染这份网页报告，缺失的品类退回 PDF 归档；
6. 产物落到 `data/`，再按下节重新构建静态前端。

## 重新构建静态前端

CI 和 Pages 使用 Node.js 22。前端依赖由 `web/package-lock.json` 锁定。
从仓库根目录运行：

```bash
cd web
npm ci
npm run build -- --base=./ --outDir ../demo/app --emptyOutDir
cd ..
rm -f -- demo/favicon.ico demo/favicon.svg demo/apple-touch-icon.png
node scripts/make-demo-index.mjs
```

`make-demo-index.mjs` 读取 `demo/app/index.html` 及其中的站点图标，生成
`demo/index.html`、`demo/404.html` 和 `demo/` 根目录的图标副本。
CI 将这些文件和整个 `demo/app/` 与当前提交比较。更新前端后，请一并提交生成文件的增删改。

## 部署

推到 `main` 后由 `.github/workflows/demo-pages.yml` 自动构建并发布；
首次需要在仓库 Settings → Pages 里把 Source 设为 **GitHub Actions**。

深链接（`/demo/opportunity/4/report`）由 `404.html` 转成 `?p=` 再回到入口，
`replay.js` 在应用挂载前还原地址栏，因此刷新不会 404。

### 挂到自己的域名

- **同机 Caddy（推荐）**：把整个 `demo/` 传到服务器，用
  `deploy/public/Caddyfile` 里的 `static.example.com` 段托管；
  域名根就是站点根，`try_files {path} /404.html` 负责深链接回退。
- **GitHub Pages + 自定义域名**：在仓库 Settings → Pages 里填子域名，
  DNS 加 CNAME 指向 `rf-us.github.io`。GitHub Actions 部署不需要产物里带 `CNAME` 文件。

静态站没有后端，**不能**承担知乎 OAuth 回调。把 `RADAR_EXPERIENCE_URL`
设为实际服务地址（如 `https://radar.example.com/`），顶栏「实际体验（网页版）」
才会把评委导回可登录的 live 版本。完整步骤见 `deploy/public/README.md` 的 5.2。
