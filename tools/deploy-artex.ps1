# ARTEX 一键构建部署：web 静态导出 → server/webui/dist → go build(embedui) → 计划任务重启 → 健康检查
# 用法: .\deploy-artex.ps1 [-SkipWebBuild] [-SkipGoBuild]
param(
  [switch]$SkipWebBuild,
  [switch]$SkipGoBuild
)
$ErrorActionPreference = "Stop"
$repo = "E:\Pentest\tools\artex-ymh"
$exe = Join-Path $repo "artex.exe"
$ts = Get-Date -Format "yyyyMMdd-HHmmss"

if (-not $SkipWebBuild) {
  Write-Host "== [1/6] next build (static export) ==" -ForegroundColor Cyan
  Push-Location (Join-Path $repo "web")
  try {
    $env:NEXT_EXPORT = "1"
    $env:NEXT_PUBLIC_NO_AUTH = "1"
    npx next build | Out-Host
    if ($LASTEXITCODE -ne 0) { throw "next build failed: $LASTEXITCODE" }
  } finally { Pop-Location }
}

Write-Host "== [2/6] robocopy out -> server/webui/dist ==" -ForegroundColor Cyan
robocopy (Join-Path $repo "web\out") (Join-Path $repo "server\webui\dist") /MIR /NFL /NDL /NJH /NJS | Out-Null
if ($LASTEXITCODE -gt 7) { throw "robocopy failed: $LASTEXITCODE" }

if (-not $SkipGoBuild) {
  Write-Host "== [3/6] go build -tags embedui ==" -ForegroundColor Cyan
  Push-Location $repo
  try {
    & "C:\Go\bin\go.exe" build -tags embedui -o artex.exe.new ./cmd/artex
    if ($LASTEXITCODE -ne 0) { throw "go build failed: $LASTEXITCODE" }
  } finally { Pop-Location }
} else {
  throw "SkipGoBuild 时 artex.exe.new 必须已存在";
}

Write-Host "== [4/6] 停任务 + 停进程 ==" -ForegroundColor Cyan
Stop-ScheduledTask -TaskName "ARTEX-Platform" -ErrorAction SilentlyContinue
$proc = Get-Process -Name artex -ErrorAction SilentlyContinue | Where-Object { $_.Path -eq $exe }
if ($proc) { $proc | Stop-Process -Force; Start-Sleep -Milliseconds 800 }

Write-Host "== [5/6] 备份并替换 exe ==" -ForegroundColor Cyan
$bak = "$exe.bak-$ts"
Copy-Item $exe $bak -Force
Remove-Item $exe -Force
Move-Item (Join-Path $repo "artex.exe.new") $exe -Force
Write-Host "backup: $bak"

Write-Host "== [6/6] 启动 + 健康检查 ==" -ForegroundColor Cyan
Start-ScheduledTask -TaskName "ARTEX-Platform"
$ok = $false
for ($i = 0; $i -lt 40; $i++) {
  Start-Sleep -Seconds 1
  try {
    $h = Invoke-RestMethod -Uri "http://127.0.0.1:8787/api/health" -TimeoutSec 2
    if ($h.ok) { $ok = $true; break }
  } catch {}
}
if ($ok) {
  $p = Get-Process -Name artex -ErrorAction SilentlyContinue | Where-Object { $_.Path -eq $exe }
  Write-Host "OK health=$($h.ok) pid=$($p.Id) version=$($h.version)" -ForegroundColor Green
} else {
  Write-Host "FAIL: health check 超时，检查 artex.log / 任务状态" -ForegroundColor Red
  exit 1
}
