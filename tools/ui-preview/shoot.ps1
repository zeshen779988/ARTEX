# 无头浏览器截图工具：先用 /__seed 注入主题 cookie 再跳转目标页。
# 用法: .\shoot.ps1 -Routes "/dashboard/,/function/tasks/" -Mode dark -OutDir shots\dark [-Port 8799]
param(
  [string[]]$Routes = @("/dashboard/"),
  [string]$Mode = "light",
  [string]$Preset = "",
  [string]$OutDir = "shots",
  [int]$Port = 8799,
  [int]$Width = 1600,
  [int]$Height = 1000,
  [int]$LoadTimeoutMs = 20000,
  [int]$KillAfterSec = 45,
  [int]$BudgetMs = 0
)

$ErrorActionPreference = "Stop"
$chrome = "C:\Program Files\Google\Chrome\Application\chrome.exe"
$edge = "C:\Program Files (x86)\Microsoft\Edge\Application\msedge.exe"
if (Test-Path $chrome) { $browser = $chrome } elseif (Test-Path $edge) { $browser = $edge } else { throw "no browser" }
New-Item -ItemType Directory -Force $OutDir | Out-Null
$outAbs = (Resolve-Path $OutDir).Path
$profileDir = Join-Path $env:TEMP ("shot-" + [guid]::NewGuid().ToString("N").Substring(0, 8))

$i = 0
foreach ($r in $Routes) {
  $i++
  $name = ($r.Trim("/") -replace "[^A-Za-z0-9._-]", "_")
  if (-not $name) { $name = "root" }
  $file = Join-Path $outAbs ("{0:d2}-{1}.png" -f $i, $name)
  if (Test-Path $file) { Remove-Item $file -Force }
  $seed = "http://127.0.0.1:$Port/__seed?mode=$Mode&to=$r"
  if ($Preset) { $seed += "&preset=$Preset" }
  $browserArgs = @(
    "--headless=new", "--disable-gpu", "--no-first-run", "--no-default-browser-check",
    "--disable-extensions", "--disable-sync", "--mute-audio",
    "--user-data-dir=$profileDir", "--hide-scrollbars", "--force-device-scale-factor=1",
    "--window-size=$Width,$Height",
    "--screenshot=$file", $seed
  )
  if ($BudgetMs -gt 0) { $browserArgs = @("--virtual-time-budget=$BudgetMs") + $browserArgs }
  $p = Start-Process -FilePath $browser -ArgumentList $browserArgs.Replace($seed, "`"$seed`"") -WindowStyle Hidden -PassThru
  try { Wait-Process -Id $p.Id -Timeout $KillAfterSec -ErrorAction Stop } catch {
    Stop-Process -Id $p.Id -Force -ErrorAction SilentlyContinue
  }
  # 顺手清理该实例拉起的子进程（同名且带本 profile 目录）
  Get-CimInstance Win32_Process -Filter "Name='chrome.exe' OR Name='msedge.exe'" |
    Where-Object { $_.CommandLine -and $_.CommandLine.Contains($profileDir) } |
    ForEach-Object { Stop-Process -Id $_.ProcessId -Force -ErrorAction SilentlyContinue }
  if (Test-Path $file) { "ok  $Mode $r -> $file ($((Get-Item $file).Length) bytes)" }
  else { "ERR $Mode $r -> no file" }
}
try { Remove-Item -Recurse -Force $profileDir -ErrorAction SilentlyContinue } catch {}
