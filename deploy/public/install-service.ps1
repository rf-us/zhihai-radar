# 把 radar 注册成 Windows 服务（开机自启、崩溃重启）。
#
# 依赖 NSSM（https://nssm.cc/download）：把 nssm.exe 放到 PATH 或本目录。
# 不用 NSSM 也可以：本脚本会退化成"计划任务"，但崩溃不会自动重启。

param(
    [string]$Root = (Split-Path -Parent (Split-Path -Parent $PSScriptRoot)),
    [string]$ServiceName = "ZhihaiRadarDemo",
    [switch]$Uninstall
)

$ErrorActionPreference = "Stop"

if ($Uninstall) {
    $nssm = Get-Command nssm.exe -ErrorAction SilentlyContinue
    if ($nssm) {
        & $nssm.Source stop $ServiceName 2>$null
        & $nssm.Source remove $ServiceName confirm 2>$null
    } else {
        schtasks /Delete /TN $ServiceName /F 2>$null | Out-Null
    }
    Write-Host "已卸载服务/任务 $ServiceName" -ForegroundColor Green
    return
}

$startScript = Join-Path $Root "deploy\public\start-radar.ps1"
if (-not (Test-Path $startScript)) { throw "找不到 $startScript" }

New-Item -ItemType Directory -Force -Path (Join-Path $Root "logs") | Out-Null

$nssm = Get-Command nssm.exe -ErrorAction SilentlyContinue
if ($nssm) {
    & $nssm.Source install $ServiceName "powershell.exe" `
        "-NoProfile -ExecutionPolicy Bypass -File `"$startScript`" -Root `"$Root`""
    & $nssm.Source set $ServiceName AppDirectory $Root
    & $nssm.Source set $ServiceName Start SERVICE_AUTO_START
    & $nssm.Source set $ServiceName AppStdout (Join-Path $Root "logs\radar.log")
    & $nssm.Source set $ServiceName AppStderr (Join-Path $Root "logs\radar.log")
    & $nssm.Source set $ServiceName AppRotateFiles 1
    & $nssm.Source set $ServiceName AppRotateBytes 10485760
    & $nssm.Source start $ServiceName
    Write-Host "已注册为服务 $ServiceName（日志 logs\radar.log）" -ForegroundColor Green
} else {
    Write-Warning "未找到 nssm.exe，退化为计划任务（不会崩溃自愈）。"
    schtasks /Create /TN $ServiceName /SC ONSTART /RU SYSTEM /RL HIGHEST `
        /TR "powershell.exe -NoProfile -ExecutionPolicy Bypass -File `"$startScript`" -Root `"$Root`"" /F | Out-Null
    schtasks /Run /TN $ServiceName | Out-Null
    Write-Host "已注册计划任务 $ServiceName" -ForegroundColor Green
}

Write-Host "提示：停服后若 8080 仍被占用，用 taskkill /IM rferp-server.exe /F 清理残留子进程。" -ForegroundColor Yellow
