@echo off
setlocal
chcp 65001 >nul
for %%I in ("%~dp0..\..") do set "REPO_ROOT=%%~fI"
set "PATH=D:\Develop\SDK\go_sdk\bin;D:\Develop\SDK\git_sdk\cmd;D:\Develop\SDK\node_js;C:\Program Files\nodejs;%APPDATA%\npm;%LOCALAPPDATA%\pnpm;%LOCALAPPDATA%\Programs\Inno Setup 6;%PATH%"
if exist "%USERPROFILE%\go\pkg\mod\golang.org" (
    for /d %%D in ("%USERPROFILE%\go\pkg\mod\golang.org\toolchain@*") do set "PATH=%%D\bin;%PATH%"
)

go -C "%REPO_ROOT%\backend" run ./cmd/motehalo-cli windows build-installer %*
set "EXIT_CODE=%ERRORLEVEL%"

echo.
if not "%EXIT_CODE%"=="0" goto :failed
echo [OK] MoteHalo desktop installer build succeeded.
exit /b 0

:failed
echo [ERROR] MoteHalo desktop installer build failed (exit code: %EXIT_CODE%).
pause
exit /b %EXIT_CODE%
