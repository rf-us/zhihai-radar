# 公网 Demo 部署（Windows Server）

radar 本身是跨平台的，但它托管的运行环境 `rferp-server.exe` **只有 Windows 版**，
所以公网 Demo 必须落在 Windows 主机上。三种落地方式，按投入从低到高：

| 方式 | 适用 | 代价 |
|---|---|---|
| A. 本机 + 隧道（cloudflared） | 今天就要给人看 | 你的机器必须开着；URL 每次重启会变 |
| B. Windows 云服务器 + 域名 + Caddy | 正式提报 / 长期可访问 | 一台 2C4G Windows VPS + 一个域名 |
| C. 放弃运行环境，只跑快照 | 只展示"分析"不展示"采纳" | 需要改代码（登录与采纳都依赖运行环境），不建议 |

下面写 B 的完整步骤。A 在最后。

## 1. 服务器

- Windows Server 2019/2022，2 核 4G 起（Go + SQLite + 运行环境够用）
- 安全组只放行 **80 / 443**；`8080`（运行环境）和 `8090`（radar）**不要对外**
- 域名 A 记录指向公网 IP

## 2. 上传这些文件

从开发机构建（在仓库根目录）：

```powershell
.\scripts\dev.ps1 -Task build-server -Version 0.1.0    # → bin\radar-server.exe
```

服务器上的目录结构：

```
C:\zhihai-radar\
  radar-server.exe
  rferp-server.exe
  fixtures\            （三份离线快照）
  data\                （首次启动自动创建：radar.db + 运行环境的库）
  deploy\public\       （本目录：start-radar.ps1 / install-service.ps1 / Caddyfile）
```

## 3. 启动

```powershell
cd C:\zhihai-radar
powershell -ExecutionPolicy Bypass -File .\deploy\public\start-radar.ps1
```

它会托管运行环境并在 `127.0.0.1:8090` 启动服务。可在启动前通过受保护的进程环境提供 `RADAR_BOOTSTRAP_PASSWORD`，让新库自动创建 `admin`。

先用浏览器在本机访问 `http://127.0.0.1:8090` 确认能登录、能分析，再往下走。

## 4. 常驻

```powershell
# 需要 nssm.exe（https://nssm.cc/download）放到 PATH
powershell -ExecutionPolicy Bypass -File .\deploy\public\install-service.ps1
```

没有 NSSM 时脚本会退化成计划任务（开机启动，但不崩溃自愈）。

## 5. HTTPS

```powershell
# caddy.exe（https://caddyserver.com/download）放到 C:\caddy\
# 改 deploy\public\Caddyfile 里的 demo.example.com 为你的域名
C:\caddy\caddy.exe run --config C:\zhihai-radar\deploy\public\Caddyfile
```

Caddy 会自动申请证书。80 需可达（ACME 校验）。

### 5.1 知乎 OAuth 体验（可选）

要让访客用知乎账号登录并体验 ERP：

1. 在知乎开放平台申请 OAuth，回调填 `https://demo.example.com/api/auth/zhihu/callback`。
2. 在隔离库创建两个账号：
   - `radar-demo`：管理员，Radar 用它换 reef token 供 OAuth 会话采纳；
   - `radar-viewer`：viewer，打开 ERP 网页时自动登录，只读查看。
   
   注意：0002 演示版会锁掉用户管理，**两个账号必须在应用演示版补丁之前创建**（或用隔离库直接预置）。只有一个账号时 `REEF_UI_USER` 留空会复用演示账号，但浏览器和雷达会抢同一个 RFERP 会话，不建议用于演示。
3. 进程环境配置：
   ```powershell
   $env:ZHIHU_OAUTH_APP_ID = "..."
   $env:ZHIHU_OAUTH_APP_KEY = "..."
   $env:ZHIHU_OAUTH_REDIRECT_URI = "https://demo.example.com/api/auth/zhihu/callback"
   $env:REEF_DEMO_USER = "radar-demo"
   $env:REEF_DEMO_PASS = "..."   # 只走进程环境，不写仓库
   $env:REEF_UI_USER = "radar-viewer"
   $env:REEF_UI_PASS = "..."
   $env:RADAR_ERP_PUBLIC_BASE = "https://erp.example.com/"
   $env:RADAR_ERP_TICKET_SECRET = "至少 32 字节随机串"
   ```
4. `erp.example.com` 的 A 记录指向同一台服务器；Caddyfile 里的 `erp.example.com` 反代到 `127.0.0.1:8085`。**不要**把 8085 直接暴露。
5. 随包 RFERP 需应用 `patches/reef/0004-radar-demo-autologin.patch`，否则 ERP 页面仍停在登录页。
6. `RADAR_READONLY=1` 会禁止采纳（包括 OAuth 会话）；要体验完整闭环需设为 0，并接受访客用共享演示账号写入演示库。

## 6. 安全默认值（已内置）

| 项 | 值 | 作用 |
|---|---|---|
| `RADAR_READONLY=1` | 只读 | 任何人都不能把候选写进运行环境；采纳按钮会返回"演示模式禁止写回" |
| 分析限流 | 单会话 1 次/分钟、**全局 30 次/小时** | 防扫描器刷接口 |
| 端口 | 只暴露 80/443 | 运行环境不直接对外 |
| 账号 | 首次启动时创建，或由部署者通过进程环境完成初始化 | 只用于演示数据 |

## 7. 数据与重置

```powershell
# 停服后删 data 目录再启动，即回到待初始化状态
Remove-Item -Recurse -Force C:\zhihai-radar\data
```

## 8. 实时数据要不要开

默认 `fixture`：零配额风险，但只有内置三个品类。

要开实时，两个前提：

1. 在面板里配置 Access Secret（会存到服务器的 `data\settings.json`）；
2. **接受额度是账号级的**：热榜/直答各 100 次/天，一次分析各消耗 1 次。
   公网放开等于把这 100 次送给任何打开页面的人——建议先做完"热榜 10 分钟缓存 + 直答降级"，
   并把全局限流收紧到 10 次/小时，再考虑开放。

## A. 今天就要给人看（隧道）

在开发机（或任何开着雷达客户端的 Windows 机器）上：

```powershell
# 1) 本地起服务（或直接用安装好的客户端）
powershell -File .\deploy\public\start-radar.ps1 -Root C:\zhihai-radar

# 2) 打隧道
cloudflared tunnel --url http://127.0.0.1:8090
# 输出形如 https://xxx-yyy.trycloudflare.com，直接发给别人
```

注意：隧道期间这台机器不能关机；quick tunnel 的域名每次重启都会变；
你的机器会直接暴露在公网扫描下，务必保持 `RADAR_READONLY=1`。
