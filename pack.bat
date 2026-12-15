@echo off
cd /d "%~dp0"
echo ========================================
echo   AIteamwork - green version packaging
echo ========================================

where go >nul 2>&1
if errorlevel 1 (
    echo [ERROR] Go not found. Install: https://go.dev/dl/
    pause
    exit /b 1
)

REM Version single source: version.go const Version
set "VER="
for /f "usebackq tokens=4 delims= " %%v in (`findstr /c:"const Version" version.go`) do set "VER=%%v"
if not defined VER set "VER=0.0.0"
set "VER=%VER:"=%"

REM Build first (build.bat includes version self-check + vcs provenance)
REM 出包前置条件（缺一不可）：ui/app.js 语法门 + 全量测试连跑 5 次全绿（稳定性门禁）+
REM 二进制版本自检 + vcs 溯源（HEAD 干净）。build.bat 任一环节失败即中止出包。
echo Running build.bat ...
call build.bat < NUL
if errorlevel 1 (
    echo [ERROR] build.bat failed
    pause
    exit /b 1
)

REM Package into green version zip
set "TMP=%TEMP%\ait-%VER%"
if exist "%TMP%" rmdir /s /q "%TMP%"
mkdir "%TMP%"

echo Copying exe ...
copy /y "aiteamwork.exe" "%TMP%\aiteamwork.exe" >nul
if errorlevel 1 (
    echo [ERROR] copy exe failed
    rmdir /s /q "%TMP%"
    pause
    exit /b 1
)

echo Copying docs ...
copy /y "README.md" "%TMP%\README.md" >nul
copy /y "CHANGELOG.md" "%TMP%\CHANGELOG.md" >nul

REM SHA256 of the exe
echo Computing SHA256 ...
powershell -NoProfile -Command "$h = Get-FileHash '%TMP%\aiteamwork.exe' -Algorithm SHA256; $h.Hash.ToLower() | Out-File -Encoding ascii '%TMP%\aiteamwork.exe.sha256'"

echo Creating AIteamwork-v%VER%.zip ...
powershell -NoProfile -Command "Compress-Archive -Path '%TMP%\*' -DestinationPath 'AIteamwork-v%VER%.zip' -Force"
if errorlevel 1 (
    echo [ERROR] zip failed
    rmdir /s /q "%TMP%"
    pause
    exit /b 1
)

rmdir /s /q "%TMP%"

echo.
echo [OK] AIteamwork-v%VER%.zip
echo.
pause
