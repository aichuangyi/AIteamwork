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

echo.
echo [OK] dist\aiteamwork.exe
echo Run: double-click dist\aiteamwork.exe
echo.
pause
