@echo off
rem ============================================================
rem  ARTEX one-click launcher: ensure backend is running, open browser
rem  Pure ASCII on purpose - cmd.exe reads .bat as GBK, non-ASCII
rem  characters can break line parsing.
rem ============================================================
setlocal
chcp 65001 >nul 2>&1
set "ARTEX_URL=http://127.0.0.1:8787"

rem Detect listener; if absent, start the scheduled task and wait up to 25s.
powershell -NoProfile -ExecutionPolicy Bypass -Command "$ok=$false; if (Get-NetTCPConnection -LocalPort 8787 -State Listen -ErrorAction SilentlyContinue) { $ok=$true }; if (-not $ok) { Start-ScheduledTask -TaskName 'ARTEX-Platform'; for ($i=0; $i -lt 25; $i++) { Start-Sleep -Seconds 1; if (Get-NetTCPConnection -LocalPort 8787 -State Listen -ErrorAction SilentlyContinue) { $ok=$true; break } } }; if ($ok) { exit 0 } else { exit 1 }"

if errorlevel 1 (
    echo [ARTEX] backend did not start. Check task ARTEX-Platform and artex.log
    pause
    exit /b 1
)

start "" "%ARTEX_URL%"
exit /b 0
