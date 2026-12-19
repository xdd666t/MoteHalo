@echo off
setlocal
chcp 65001 >nul
for %%I in ("%~dp0..\..") do set "REPO_ROOT=%%~fI"
set "PATH=D:\Develop\SDK\go_sdk\bin;D:\Develop\SDK\git_sdk\cmd;D:\Develop\SDK\node_js;C:\Program Files\nodejs;%APPDATA%\npm;%LOCALAPPDATA%\pnpm;%PATH%"
if exist "%USERPROFILE%\go\pkg\mod\golang.org" (
    for /d %%D in ("%USERPROFILE%\go\pkg\mod\golang.org\toolchain@*") do set "PATH=%%D\bin;%PATH%"
)

go -C "%REPO_ROOT%\backend" run ./cmd/motehalo-cli release ship %*
set "EXIT_CODE=%ERRORLEVEL%"

echo.
if not "%EXIT_CODE%"=="0" goto :failed
echo [OK] Cloud 3-platform atomic release triggered.
exit /b 0

:failed
echo [ERROR] Cloud 3-platform release trigger failed (exit code: %EXIT_CODE%).
pause
exit /b %EXIT_CODE%
