@echo off
setlocal
cd /d "%~dp0..\.."
powershell.exe -NoProfile -ExecutionPolicy Bypass -File "%~dp0Start-CustomerDemo.ps1"
set "demo_exit=%errorlevel%"
if not "%demo_exit%"=="0" pause
endlocal & exit /b %demo_exit%
