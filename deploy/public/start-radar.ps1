# 公网 Demo 部署件（Windows Server）
#
# 这套脚本假设目录结构如下（和 installer/stage 一致）：
#   <root>\radar-server.exe      radar 的 HTTP 服务（纯 Go，无 GUI）
#   <root>\rferp-server.exe      运行环境（Windows 控制台程序）
#   <root>\fixtures\             离线快照
#   <root>\data\                 radar 与运行环境的数据（可删了重置）
#
# 与桌面安装包的区别：这里没有 Wails 窗口，只有一个 Web 服务，
# 适合挂 Caddy/NSSM 长期跑。

param(
    [string]$Root = (Split-Path -Parent $PSScriptRoot),
    [string]$Addr = "127.0.0.1:8090",   # 只监听本机，对外由 Caddy 终止 TLS
    [int]$ReefPort = 8080,
    [switch]$ReadOnly = $true,
    [switch]$LiveData,                  # 打开后允许面板切实时（消耗知乎配额）
    [switch]$Check                      # 只做自检：打印解析结果后退出，不启动服务
)

$ErrorActionPreference = "Stop"
Set-Location $Root

if (-not (Test-Path ".\radar-server.exe")) { throw "缺少 radar-server.exe（用 scripts\dev.ps1 -Task build-server 生成）" }
if (-not (Test-Path ".\rferp-server.exe")) { throw "缺少 rferp-server.exe" }

New-Item -ItemType Directory -Force -Path ".\data" | Out-Null

# 托管模式：radar 自己拉起运行环境，省一个服务；
# 数据目录固定在 .\data，和运行环境自己的 %AppData% 配置隔离。
$env:REEF_MANAGED = "1"
$env:REEF_BIN = (Resolve-Path ".\rferp-server.exe").Path
$env:REEF_PORT = "$ReefPort"
$env:RADAR_ADDR = $Addr
$env:RADAR_DATA_DIR = (Resolve-Path ".\data").Path
$env:RADAR_SOURCE = "fixture"
$env:RADAR_FIXTURE_DIR = (Resolve-Path ".\fixtures").Path
# 公网只读：任何人都能看，但不能把脏数据写进运行环境。
if ($ReadOnly) { $env:RADAR_READONLY = "1" }
# 首次启动在登录页创建管理员；无人值守部署可提前设置 RADAR_BOOTSTRAP_PASSWORD。
# 没有密码时 AUTO_BOOTSTRAP 不会建号，避免再出现公开默认密码。
$env:RADAR_AUTO_BOOTSTRAP = "1"

if ($LiveData) {
    # 实时数据：首次启动后可到面板里贴 Access Secret。
    # 注意额度是账号级共享的（热榜/直答各 100/天），公网放开等于送给陌生人烧。
    Write-Host "实时数据已允许：请在面板里配置 Access Secret，并确认限流足够严。" -ForegroundColor Yellow
}

if ($Check) {
    Write-Host "自检通过：" -ForegroundColor Green
    "  root      = $Root"
    "  reef      = $env:REEF_BIN"
    "  data      = $env:RADAR_DATA_DIR"
    "  fixtures  = $env:RADAR_FIXTURE_DIR（$((Get-ChildItem $env:RADAR_FIXTURE_DIR -Filter *.json).Count) 份）"
    "  listen    = $Addr"
    "  readonly  = $($env:RADAR_READONLY -eq '1')"
    "  liveData  = $([bool]$LiveData)"
    return
}

Write-Host "radar 监听 $Addr（对外请用 Caddy 反代并终止 TLS）" -ForegroundColor Green
Write-Host "数据目录 $env:RADAR_DATA_DIR" -ForegroundColor Green
& ".\radar-server.exe"
