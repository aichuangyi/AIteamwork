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
