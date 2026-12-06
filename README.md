# 知海选品雷达 / Zhihai Radar

把知乎上的真实讨论，变成可验证的出海选品结论，并一键落到 RFERP 的产品与 BOM 里。

> 参赛作品：知乎黑客松 S3 · 湾区共创季 · 赛道 03「AI × 出海」
> 本仓库为独立实现，**不包含也不修改** [RFERP](https://github.com/Wu-Wh0/RFERP) 的任何源码；
> 两者通过公开 HTTP API 对接，契约见 [`contracts/reef-api.md`](contracts/reef-api.md)。

## 它解决什么

出海卖家选品靠拍脑袋：看什么火就上什么，没有证据、没有成本测算、结论落不了地。

这个工具做三件事：

1. **挖**：从知乎搜索、热榜、全网讨论里提取真实需求与抱怨；
2. **算**：五维模型（需求热度 / 痛点强度 / 趋势信号 / 竞争供给 / 成本可行性）打分，每个分数都能点开原文；
3. **落**：把候选产品采纳为 RFERP 的产品与 BOM，直接进入原有的批次追溯流程。

## 架构

```
浏览器 ──同源──▶ radar :8090 ──HTTP + Bearer──▶ reef :8080
                  │                              （MySQL / SQLite）
                  ├─ web（go:embed）
                  ├─ /api/analyze  知乎四接口 + 五维评分
                  ├─ /api/adopt    采纳 Saga（建产品 + 建 BOM + 回滚）
                  └─ radar.db      自有 SQLite：候选 / 证据 / 成本 / 采纳记录
```

三条纪律：

- 浏览器**永不直连** reef（避开 CORS，reef token 不落前端）；
- radar **不写** reef 的数据库，所有写入走 reef 的 API；
- reef token **只存进程内存**，不落盘、不入日志。

## 在线 Demo

浏览器录制回放见 <https://rf-us.github.io/zhihai-radar/demo/>。

静态站在浏览器中重放 100 个内置品类的分析流程和采纳结果，参数固定，采纳结果仅作展示。
要调整参数或运行新的分析，可以使用下面的客户端或服务器版本。

## 快速开始

```bash
# 1. 起一个 RFERP（另开一个终端；用一次性数据目录，别碰业务库）
mkdir -p tmp && printf '{"storage":"sqlite","sqlitePath":"./tmp/reef.db"}' > config.json
MES_DATA_DIR=./tmp ./rferp-server -addr :8080

# 2. 起 radar
export REEF_BASE=http://127.0.0.1:8080
go run ./cmd/radar
# → http://127.0.0.1:8090
```

### 桌面客户端与安装包

客户端使用内嵌前端构建产物。桌面构建需要 Go 和目标架构的 MinGW 工具链（含 `gcc` 和 `windres`），无需 Wails CLI：

```powershell
Push-Location web
npm ci
npm run build
Pop-Location
.\scripts\dev.ps1 -Task build-client -Version 0.1.0   # → bin\zhihai-radar.exe
```

同一个目录放 `rferp-server.exe`，客户端启动时会自动托管运行环境（含主机指纹发现）。

首次启动时，在「创建管理员」表单设置账号和密码。服务端会读取运行环境的一次性初始化令牌。
无人值守环境可显式设置 `RADAR_AUTO_BOOTSTRAP=1` 并通过进程环境提供 `RADAR_BOOTSTRAP_PASSWORD`，为新库创建 `admin`。

打安装包（需要 Inno Setup 6 的 `ISCC.exe`）：

```powershell
# 1) 备料：客户端 + 随附运行环境 + 离线快照
cp bin\zhihai-radar.exe installer\stage\
cp rferp-server.exe     installer\stage\
cp -r fixtures          installer\stage\
# 2) 编译
"C:\Program Files (x86)\Inno Setup 6\ISCC.exe" installer\zhihai-radar.iss
# → installer\Output\Setup-ZhihaiRadar-0.1.0.exe
```

安装包免管理员（装到 `%LocalAppData%`），卸载默认保留用户数据。

也可以在构建前端和桌面客户端后执行 `python -X utf8 scripts/make-release-bundle.py`，生成 `release/zhihai-radar-bundle-v<版本>.zip`。打包前将 `rferp-server.exe` 放入 `bin/`。ZIP 含两个可执行文件、`fixtures/*.json` 离线快照和启动说明。完整解压后双击 `zhihai-radar.exe`，按启动页提示登录，即可用示例品类离线分析。

## 环境变量

| 变量 | 默认 | 说明 |
|---|---|---|
| `RADAR_ADDR` | `:8090` | 监听地址 |
| `RADAR_DATA_DIR` | `./data` | SQLite 与缓存目录 |
| `REEF_BASE` | `http://127.0.0.1:8080` | RFERP 地址 |
| `REEF_DEVICE_ID` | 空 | RFERP 2.x 局域网版要求的设备指纹；对接 ≤ 4d73ae7 的旧版时留空 |
| `REEF_MANAGED` | 空 | `1` 时由 radar 托管运行环境子进程并自动发现主机指纹 |
| `REEF_BIN` | 空 | 托管模式下的运行环境可执行文件路径 |
| `REEF_PORT` | `8080` | 托管模式期望端口；被占用时依次顺延到 8084 |
| `ZHIHU_ACCESS_SECRET` | 空 | 知乎 Access Secret，**只从环境变量读** |
| `RADAR_SOURCE` | `zhihu` | `zhihu` / `fixture`（离线演示） |
| `REEF_DEMO_USER` / `REEF_DEMO_PASS` | 空 | OAuth 体验用的共享 ERP 账号（需管理员）；两项都配齐才显示知乎登录入口 |
| `REEF_UI_USER` / `REEF_UI_PASS` | 空 | 打开 ERP 网页时自动登录的账号（建议 viewer）；留空复用演示账号 |
| `RADAR_ERP_PUBLIC_BASE` | 空 | 公网 ERP UI 域名，例如 `https://erp.example.com/`；仅托管模式生效 |
| `RADAR_ERP_TICKET_SECRET` | 空 | 公网 ERP 一次性票据密钥；多实例必须显式配置 |

## 知乎 OAuth 体验

配置 `ZHIHU_OAUTH_APP_ID` / `APP_KEY` / `REDIRECT_URI` 与 `REEF_DEMO_USER` / `REEF_DEMO_PASS` 后，登录页显示「使用知乎账号登录」。OAuth 回调会用共享演示账号登录 RFERP，因此知乎用户拥有真实的 reef token：可以分析、采纳写回，打开 ERP 时由代理注入 token 自动登录。

- 演示账号必须是管理员；否则 `canAdopt` 为 false，只能只读体验。
- 浏览器自动登录建议单独配一个 viewer 账号（`REEF_UI_USER`），避免和雷达采纳用的管理员账号互相顶会话。
- 本机演示直接使用 `127.0.0.1:8085` 代理；公网演示配置 `RADAR_ERP_PUBLIC_BASE`，并把该域名反代到 `127.0.0.1:8085`（见 `deploy/public/`）。
- 自动登录依赖随包 RFERP 的 `patches/reef/0004-radar-demo-autologin.patch`；未打补丁时仍会停在 ERP 登录页。

## 仓库结构

```
cmd/radar/           入口
internal/reef/       RFERP 客户端 + 采纳 Saga + 契约测试
internal/reefhost/   运行环境托管：子进程生命周期 / 指纹发现 / 脱敏
internal/report/     报告模型 + PDF 渲染（嵌入中文字体子集）
internal/domain/     五维模型（纯函数，无 IO）
internal/source/     知乎适配（待建：四接口 / 缓存 / 配额 / fixture）
internal/store/      SQLite 仓储与版本化迁移
internal/httpapi/    HTTP 面
web/                 Vite + React 前端源码(产物输出到 internal/webassets/dist)
internal/webassets/  go:embed 的构建产物 + 未构建时的占位页
contracts/           对外可评审的接口契约
docs/                ADR 与合规披露
```

## 开发状态

开发顺序、范围与验收标准都在 [Issues](https://github.com/rf-us/zhihai-radar/issues)（编号即先后，置顶的是路线图索引）。

已完成：

- [x] 与 RFERP 的接口契约与客户端（含采纳 Saga：失败回滚、超时回查、重复采纳幂等）
- [x] 五维评分（纯函数，含缺失维度归一化与成本门禁）
- [x] 分析编排：`POST /api/analyze` 并发取数、痛点链接白名单、落库并返回证据链
- [x] 开放式对话与槽位抽取（`internal/dialogue`）：一句话说全即可开跑，缺什么问什么，离题不回答
- [x] 选品对话台：多轮追问、六槽位编辑、刷新恢复、四路分析进度与取消，完成后进入对应机会。见[对话 API 契约](contracts/dialogue-api.md)
- [x] 知乎开放平台四接口客户端（知乎搜索 / 全网搜索 / 热榜 / 直答），无凭证时回落离线快照
- [x] 离线快照与命令行分析工具 `cmd/analyze`
- [x] PDF 渲染引擎（纯 Go + 嵌入 Noto Sans SC 子集，缺字替换并计数告警）
- [x] 供应链数据模型与比价 API（阶梯价 / 整数分排序 / 选定唯一）
- [x] 成本测算 API 与 D5 回写（含成本门禁：未测算不判「值得验证」）
- [x] 报告组装与 PDF 导出 API（六节固定 + 问答顾虑触发条件章节）
- [x] 采纳写回 RFERP（建产品 + 建零件并写供应商 + 建 BOM，Saga 回滚）

进行中：

- [ ] 前端工程与业务界面联调（验证卡 / 比价 / 成本 / 报告）
- [ ] 客户端壳与安装包

## 合规

见 [`docs/compliance.md`](docs/compliance.md)。要点：本仓库代码为团队原创；RFERP 仅作为外部依赖被调用；
不抓取、不存储知乎用户隐私，仅使用公开内容摘要与原文链接。

## License

MIT
