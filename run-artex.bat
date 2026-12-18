@echo off
rem ============================================================
rem  ARTEX launcher (used by Scheduled Task / desktop shortcut)
rem  Fixed working dir + env, then exec artex.exe
rem
rem  NO-AUTH MODE (local single-user):
rem    ARTEX_GATE=off      disable the nginx decoy gate
rem    ARTEX_NO_AUTH=1     skip JWT login (frontend built with NEXT_PUBLIC_NO_AUTH=1)
rem  To restore login: comment out the two lines below AND rebuild the
rem  frontend without NEXT_PUBLIC_NO_AUTH. See README-DEPLOY-ZH.md.
rem ============================================================
chcp 65001 >nul 2>&1
cd /d "E:\Pentest\tools\artex-ymh"

rem Callback address for reverse shell / tunnel (change to your attack host LAN IP)
set "ARTEX_CALLBACK_ADDR=192.168.110.175:8787"

rem Extra tool bin appended to worker Bash PATH (nuclei/xray/ffuf/... live here)
set "ARTEX_EXTRA_PATH=E:\Pentest\bin"

rem Offline knowledge corpora searchable via search_knowledge (semicolon-separated)
set "ARTEX_KNOWLEDGE_DIRS=E:\Pentest\knowledge\web;E:\Pentest\knowledge\ai"

rem nuclei template library indexed by template_search (nuclei -t <path>)
set "ARTEX_TEMPLATE_DIRS=E:\Pentest\templates\nuclei-templates-main"

rem Data dir: traffic recorder, jwt.key, gate.key, tools
set "ARTEX_DATA=E:\Pentest\tools\artex-ymh\data"

rem ---- no-auth mode ----
set "ARTEX_GATE=off"
set "ARTEX_NO_AUTH=1"

rem ---- wait for PostgreSQL (service ARTEX-Postgres16) ----
rem artex.exe exits immediately when the DB is down. At boot the task can fire
rem before the PG service is ready (or after the service died), so start it when
rem needed and poll 127.0.0.1:5432 for up to ~60s before launching.
sc query ARTEX-Postgres16 | find "RUNNING" >nul
if errorlevel 1 sc start ARTEX-Postgres16 >nul 2>&1
set "PGWAIT=0"
:waitpg
netstat -ano | findstr /R /C:":5432 .*LISTENING" >nul
if not errorlevel 1 goto pgready
set /a PGWAIT+=1
if %PGWAIT% geq 30 goto pgready
ping -n 3 127.0.0.1 >nul
goto waitpg
:pgready

rem ---- rotate artex.log at 20MB (keep one previous generation) ----
if exist "E:\Pentest\tools\artex-ymh\artex.log" for %%A in ("E:\Pentest\tools\artex-ymh\artex.log") do if %%~zA gtr 20971520 (
  if exist "E:\Pentest\tools\artex-ymh\artex.log.1" del /q "E:\Pentest\tools\artex-ymh\artex.log.1"
  move /y "E:\Pentest\tools\artex-ymh\artex.log" "E:\Pentest\tools\artex-ymh\artex.log.1" >nul
)

"E:\Pentest\tools\artex-ymh\artex.exe" -addr 0.0.0.0:8787 -proxy 127.0.0.1:8788 >> "E:\Pentest\tools\artex-ymh\artex.log" 2>&1
