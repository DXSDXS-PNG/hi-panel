# Hi Panel · Windows 本地开发脚本
# 用法：powershell -ExecutionPolicy Bypass -File scripts\dev.ps1
# 需要 Go 1.24+ 在 PATH 中。

$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
Set-Location $root

if (-not (Test-Path '.dev')) {
  New-Item -ItemType Directory -Path '.dev' | Out-Null
}

if (-not (Test-Path '.dev\config.json')) {
  Write-Host '首次运行，初始化开发配置…'
  go run ./cmd/panel init -config .dev\config.json -listen 127.0.0.1:8888 -json
  if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
}

$env:HELLO_PANEL_WEB_DIR = Join-Path $root 'web\static'
Write-Host '前端热更新已开启：' $env:HELLO_PANEL_WEB_DIR
Write-Host '打开 http://127.0.0.1:8888/ ，Ctrl+C 停止'
go run ./cmd/panel serve -config .dev\config.json
