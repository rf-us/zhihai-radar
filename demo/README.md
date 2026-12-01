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
本地生成时可以提供同名环境变量。地址留空时，入口显示「本地体验指南」，指向桌面客户端使用说明。

## 内置品类

内置 100 个品类（`assets/catalog.json` 是唯一数据源）：97 个由
`scripts/make_fixtures.py` 生成的离线快照，外加 3 个真实录制的首发品类
（便携咖啡机 / 折叠露营灯 / 宠物饮水机）。对话页示例问句「换一批」轮换浏览，
顶部演示条下拉可直达任意品类。

输入内置品类以外的词会得到明确的拒答，不会假装分析。

## 模拟 ERP

采纳成功后「打开 ERP 界面」进入 `erp.html`：模拟 RFERP（仁风仓库管理系统）
的界面，可查看产品 / BOM / 报价；生产批次与库存未开放。与知海选品雷达出自
同一团队，完整功能见 RFERP 桌面版（www.rferp.cn）。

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
5. 产物落到 `data/`，再按下节重新构建静态前端。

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
