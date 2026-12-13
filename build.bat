@echo off
cd /d "%~dp0"
echo ========================================
echo   AIteamwork build script
echo ========================================

where go >nul 2>&1
if errorlevel 1 (
    echo [ERROR] Go not found. Install: https://go.dev/dl/
    pause
    exit /b 1
)

if not exist "dist" mkdir "dist"

REM Syntax gate: a JS syntax error kills the whole UI (Go tests cannot catch it).
where node >nul 2>&1
if not errorlevel 1 (
    node --check ui\app.js
    if errorlevel 1 (
        echo [ERROR] ui/app.js syntax check failed
        pause
        exit /b 1
    )
) else (
    echo [WARN] node not found, skipped ui/app.js syntax check
)

REM App icon: assets\app.ico (drawn by tools\make_icon.ps1) -> rsrc_windows_amd64.syso.
REM The .syso is committed, so machines without rsrc still build the icon in.
set "RSRC="
where rsrc >nul 2>&1
if not errorlevel 1 set "RSRC=rsrc"
if not defined RSRC if exist "%USERPROFILE%\go\bin\rsrc.exe" set "RSRC=%USERPROFILE%\go\bin\rsrc.exe"
if defined RSRC if exist "assets\app.ico" (
    echo Building rsrc_windows_amd64.syso from assets\app.ico ...
    "%RSRC%" -ico "assets\app.ico" -o "rsrc_windows_amd64.syso"
    if errorlevel 1 echo [WARN] rsrc failed, keeping the committed rsrc_windows_amd64.syso
) else (
    echo [WARN] rsrc or assets\app.ico missing, using the committed rsrc_windows_amd64.syso
)

echo Building dist\aiteamwork.exe ...
set GOOS=windows
set GOARCH=amd64
set CGO_ENABLED=0
go build -ldflags "-s -w -H windowsgui" -o "dist\aiteamwork.exe" .
if errorlevel 1 (
    echo [ERROR] build failed
    pause
    exit /b 1
)

REM Green build: the user double-clicks the exe next to this script, keep it in sync.
copy /y "dist\aiteamwork.exe" "aiteamwork.exe" >nul
if errorlevel 1 (
    echo [WARN] could not copy to aiteamwork.exe
) else (
    echo Copied to aiteamwork.exe
)

echo.
echo [OK] dist\aiteamwork.exe
echo Run: double-click aiteamwork.exe
echo.
pause
