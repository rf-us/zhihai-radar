# 静态回放站（公网 Demo）

纯静态：没有后端、没有数据库、没有凭证。挂到 GitHub Pages 就能给任何人点。

## 它是什么，不是什么

| 是 | 不是 |
|---|---|
| 用真实后端跑一遍三个品类，把响应录下来（`data/replay.json` + 三份 PDF） | 不是实时分析 |
| 原版前端产物（`app/`）在浏览器里重放这些响应 | 参数不可改（成本、报价都是录制值） |
| 能走完：对话 → 验证卡 → 成本 → 比价 → 采纳 → PDF | 采纳是回放结果，不会写入任何系统 |

顶部黑条会明说"静态回放站 · 数据来自真实运行；回放不写回任何系统，参数不可改"。

## 内置品类

- 便携咖啡机（北美，$50，长期代工，关注认证与售后）
- 折叠露营灯（欧洲，$35，自有工厂）
- 宠物饮水机（日本，$40，无固定供应商）

输入这三个以外的词会得到明确的拒答，不会假装分析。

## 本地预览

```bash
cd demo
python -m http.server 8099        # 只验证内部跳转
# 验证深链接（模拟 Pages 的 404 回退）：用带 404.html 的静态服务，或直接看部署后的站点
```

## 重新录制

数据不是手写的，全部来自真实运行：

1. 起一台带运行环境的 radar（`REEF_BASE` 指向它）；
2. 跑 `.tmp-ui/capture_demo.py`（仓库外的一次性脚本，逻辑见 `data/replay.json` 结构）；
3. 产物落到 `data/`，再重新构建前端：

```bash
cd web
npm run build -- --base=./ --outDir ../demo/app --emptyOutDir
cd ..
node scripts/make-demo-index.mjs
```

## 部署

推到 `main` 后由 `.github/workflows/demo-pages.yml` 自动构建并发布；
首次需要在仓库 Settings → Pages 里把 Source 设为 **GitHub Actions**。

深链接（`/demo/opportunity/4/report`）由 `404.html` 转成 `?p=` 再回到入口，
`replay.js` 在应用挂载前还原地址栏，因此刷新不会 404。
