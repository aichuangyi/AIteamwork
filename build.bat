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

REM Stability gate (搭子建议 2026-12): 全量测试连跑 5 次全绿才继续——
REM 基于时间的断言（TimeoutSec 类）在并发/负载下偶发抖动，门禁说了算，不靠事后复跑。
echo Stability gate: go test x5 ...
set /a GREEN=0
for /l %%i in (1,1,5) do (
    go test -count=1 . >nul 2>&1
    if not errorlevel 1 set /a GREEN+=1
)
if %GREEN% neq 5 (
    echo [ERROR] stability gate failed: %GREEN%/5 green runs
    pause
    exit /b 1
)
echo [OK] stability gate passed: %GREEN%/5 green runs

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
    echo [ERROR] could not copy to aiteamwork.exe
    pause
    exit /b 1
) else (
    echo Copied to aiteamwork.exe
)

REM Version self-check: every built binary must carry the injected version string.
REM Anchor is window.AITEAMWORK_VERSION (injected by server.go from version.go) so the
REM version has a single source; a bare version string could also match static HTML text.
REM [char]34 is used to build the needle so no double quotes appear inside this batch line.
powershell -NoProfile -Command "$m = Select-String -Path version.go -Pattern 'Version = [^0-9]*([0-9][0-9.]*)' -AllMatches; if (-not $m -or $m.Matches.Count -eq 0) { Write-Host '[ERROR] version self-check: cannot read Version from version.go'; exit 1 }; $ver = $m.Matches[0].Groups[1].Value; $needle = 'window.AITEAMWORK_VERSION=' + [char]34 + $ver + [char]34; $ok = $true; foreach ($p in @('dist\aiteamwork.exe','aiteamwork.exe')) { if (-not (Test-Path $p)) { Write-Host ('[ERROR] missing ' + $p); $ok = $false; continue }; $bytes = [System.IO.File]::ReadAllBytes((Resolve-Path $p).Path); $text = [System.Text.Encoding]::ASCII.GetString($bytes); if ($text.Contains($needle)) { Write-Host ($p + ' carries version ' + $ver) } else { Write-Host ('[ERROR] ' + $p + ' does NOT carry version ' + $ver); $ok = $false } }; if (-not $ok) { exit 1 }; Write-Host ('[OK] version self-check passed: ' + $ver)"
if errorlevel 1 (
    echo [ERROR] version self-check failed: binary version string does not match version.go
    pause
    exit /b 1
)

REM VCS provenance check: binary must come from a clean HEAD, not a dirty worktree.
REM "Dirty" covers tracked modifications in the working tree AND staged-but-uncommitted
REM changes (git status --porcelain --untracked-files=no); untracked files such as the
REM buddy's own .dumate working dir do not change the binary and must not block a rebuild.
powershell -NoProfile -Command "$rev = (git rev-parse HEAD).Trim(); $nl = [char]96 + 'n'; $m = (go version -m aiteamwork.exe) -join $nl; $st = (git status --porcelain --untracked-files=no 2>$null) -join ''; if ($st -ne '') { Write-Host '[ERROR] tracked worktree changes (staged or unstaged): binary built from a dirty HEAD'; exit 1 }; if ($m -match 'vcs.revision=' -and $rev -ne '') { if ($m -notmatch [regex]::Escape($rev)) { Write-Host ('[ERROR] binary revision != HEAD: ' + $rev); exit 1 } }; Write-Host ('[OK] vcs provenance check passed, revision=' + $rev)"
if errorlevel 1 (
    echo [ERROR] vcs provenance check failed: binary does not match HEAD
    pause
    exit /b 1
)
echo.
echo [OK] dist\aiteamwork.exe
echo Run: double-click aiteamwork.exe
echo.
pause
