@echo off
REM Double-click to run the release script (asks for the version number).
cd /d "%~dp0"
powershell -NoProfile -ExecutionPolicy Bypass -File "%~dp0release.ps1" %*
pause
