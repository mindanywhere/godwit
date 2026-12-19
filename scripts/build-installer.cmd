@echo off
chcp 65001 >nul
title Godwit Installer Build
powershell -NoProfile -ExecutionPolicy Bypass -File "%~dp0build-installer.ps1" %*
set "EXITCODE=%ERRORLEVEL%"
echo.
if "%EXITCODE%"=="0" (
  echo Build finished. Installer path is shown above.
) else (
  echo Build failed with exit code %EXITCODE%. See the messages above.
)
echo.
pause
exit /b %EXITCODE%
