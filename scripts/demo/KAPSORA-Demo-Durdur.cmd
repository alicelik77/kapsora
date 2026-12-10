@echo off
setlocal
cd /d "%~dp0..\.."
echo Bu komut KAPSORA tarafindan baslatilan gelistirme oturumunu durdurur.
powershell.exe -NoProfile -ExecutionPolicy Bypass -File "%~dp0..\dev.ps1" down
pause
endlocal