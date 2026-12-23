@echo off
chcp 65001 >nul
cd /d "%~dp0"
if not defined PORT set PORT=18060

curl.exe -fs -o nul --max-time 2 http://127.0.0.1:%PORT%/health
if not errorlevel 1 (
  start "" http://localhost:%PORT%
  exit /b 0
)

if exist ".update\pending" (
  call :rollback
  if errorlevel 1 goto end
)

if not exist "xiaohongshu-mcp.exe" (
  echo xiaohongshu-mcp.exe not found. Extract the whole zip to a folder first, then run start.bat there.
  echo If it was extracted already, check whether antivirus software quarantined it.
  pause
  exit /b 1
)

start "" /b powershell -NoProfile -Command "for($i=0;$i -lt 60;$i++){try{Invoke-WebRequest -UseBasicParsing -TimeoutSec 2 http://127.0.0.1:%PORT%/health | Out-Null; Start-Process http://localhost:%PORT%; break}catch{Start-Sleep 1}}"

echo Starting. The page opens automatically. Keep this window open while using it.
set XHS_SELF_UPDATE=1

:run
xiaohongshu-mcp.exe -port 127.0.0.1:%PORT%
rem Exit code 75 means an update was installed and the program must run again.
if "%errorlevel%"=="75" goto run
if exist ".update\pending" (
  call :rollback
  if not errorlevel 1 goto run
)
:end
pause
exit /b

rem Restore the previous version. The folder layout is defined in update/install.go.
rem A program that just exited can stay locked for a moment, so retry before giving up.
rem The pending mark is removed only after everything is restored.
:rollback
echo The new version did not start. Restoring the previous version.
set TRIES=0
:restore
if exist ".update\backup\xiaohongshu-mcp.exe" move /y ".update\backup\xiaohongshu-mcp.exe" "xiaohongshu-mcp.exe" >nul 2>nul
if exist ".update\backup\xiaohongshu-mcp.exe" goto retry
if not exist ".update\backup\web\dist" goto restored
if exist "web\dist" rmdir /s /q "web\dist" 2>nul
if exist "web\dist" goto retry
move ".update\backup\web\dist" "web\dist" >nul 2>nul
if exist ".update\backup\web\dist" goto retry
:restored
echo failed>".update\failed"
del ".update\pending"
exit /b 0
:retry
set /a TRIES+=1
if %TRIES% geq 30 (
  echo Could not restore the previous version. Close this window and run start.bat again.
  exit /b 1
)
ping -n 2 127.0.0.1 >nul
goto restore
