param(
    [ValidateSet("vet", "test", "run", "build-server", "build-client", "web", "all")]
    [string]$Task = "test",
    [string]$Addr = "127.0.0.1:8090",
    [string]$ReefBase = "http://127.0.0.1:8080",
    [string]$ReefDeviceID = $env:REEF_DEVICE_ID,
    [string]$Version = "dev"
)

$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $PSScriptRoot
Set-Location $root

# 本机便携工具链（其他机器请把 go / gcc 放进 PATH，这里会自动跳过）
foreach ($p in @("C:\temp\gotool\go\bin", "C:\temp\mingw\mingw64\bin")) {
    if ((Test-Path $p) -and ($env:PATH -notlike "*$p*")) { $env:PATH = "$p;$env:PATH" }
}
$env:CGO_ENABLED = "1"
if (-not $env:CC) { $env:CC = "gcc" }
$env:GOPROXY = "https://goproxy.cn,direct"

function Invoke-All {
    Write-Host "== go vet" -ForegroundColor Cyan
    go vet ./...
    Write-Host "== go test" -ForegroundColor Cyan
    go test ./... -count=1
}

switch ($Task) {
    "vet"  { go vet ./... }
    "test" { Invoke-All }
    "all"  { Invoke-All; & $PSCommandPath -Task build-server }
    "build-server" {
        New-Item -ItemType Directory -Force -Path "bin" | Out-Null
        go build -trimpath -ldflags "-s -w -X main.version=$Version" -o "bin\radar-server.exe" ./cmd/radar
        Write-Host "→ bin\radar-server.exe" -ForegroundColor Green
    }
    "build-client" {
        # 桌面端不需要 wails CLI，也不需要把前端单独拷一份：
        # 窗口里的页面由内嵌服务提供（internal/webassets 里那份产物）。
        New-Item -ItemType Directory -Force -Path "bin" | Out-Null
        Push-Location build/windows
        try {
            windres --preprocessor "cmd.exe /d /c type" -i icon.rc -O coff -o ../../cmd/desktop/icon.syso
            if ($LASTEXITCODE -ne 0) { throw "Windows 图标资源生成失败（windres）" }
        } finally {
            Pop-Location
        }
        go build -tags "desktop,production" -trimpath `
            -ldflags "-H windowsgui -s -w -X main.version=$Version" -o "bin\zhihai-radar.exe" ./cmd/desktop
        if ($LASTEXITCODE -ne 0) { throw "桌面客户端构建失败（go build）" }
        Write-Host "→ bin\zhihai-radar.exe（同目录放 rferp-server.exe 即自动托管）" -ForegroundColor Green
    }
    "web" {
        # 起 Vite dev server;-Addr 同时作为代理目标(RADAR_DEV_URL),默认 127.0.0.1:8090。
        # 后端请先另开一个终端跑 dev.ps1 -Task run(-Addr 与这里保持一致)。
        $env:RADAR_DEV_URL = "http://$Addr"
        Push-Location (Join-Path $root "web")
        try {
            Write-Host "Vite dev server,proxy /api -> $Addr (backend: dev.ps1 -Task run)" -ForegroundColor Green
            npm run dev
        } finally {
            Pop-Location
        }
    }
    "run" {
        if (-not $ReefDeviceID) {
            Write-Warning "未设置 REEF_DEVICE_ID：连接 RFERP 2.x 时登录会返回 device_missing。"
            Write-Warning "取法:查询 RFERP 数据库 devices 表中 kind='host' 的 device_id_hash(步骤见 contracts/reef-api.md)。"
        }
        $env:REEF_BASE = $ReefBase
        $env:REEF_DEVICE_ID = $ReefDeviceID
        $env:RADAR_ADDR = $Addr
        $env:RADAR_DATA_DIR = "./data"
        $env:RADAR_SOURCE = "fixture"
        $env:RADAR_FIXTURE_DIR = "./fixtures"
        Write-Host "radar → http://$Addr  (REEF_BASE=$ReefBase)" -ForegroundColor Green
        go run ./cmd/radar
    }
}
