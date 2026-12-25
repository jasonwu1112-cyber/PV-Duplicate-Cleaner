@echo off
setlocal
cd /d "%~dp0"
where git >nul 2>nul || (echo [STOP] git not found in PATH & pause & exit /b 1)
git rev-parse --is-inside-work-tree >nul 2>nul || (echo [STOP] not a git repo: %cd% & pause & exit /b 1)

set /p VER=Version (e.g. v3.1.5): 
if "%VER%"=="" (echo [STOP] version required & pause & exit /b 1)
set /p MSG=Commit message [%VER% update]: 
if "%MSG%"=="" set MSG=%VER% update

echo.
git status --short
echo.
set /p OK=Commit and push %VER%? (Y/N): 
if /i not "%OK%"=="Y" (echo Cancelled. & pause & exit /b 0)

git add . || goto :fail
git diff --cached --quiet && echo Nothing to commit, pushing existing commits only. || git commit -m "%MSG%" || goto :fail
git push || goto :fail
git tag %VER% 2>nul && git push origin %VER% || echo Tag %VER% already exists, skipped.

if exist "RELEASE-%VER%.md" (
  type "RELEASE-%VER%.md" | clip
  echo Release notes copied to clipboard.
)
start https://github.com/jasonwu1112-cyber/PV-Duplicate-Cleaner/releases/new?tag=%VER%
echo.
echo Done. In the browser: paste notes, attach PV-Duplicate-Cleaner-%VER%-plain.7z, Publish.
pause
exit /b 0

:fail
echo [STOP] step failed, nothing else ran. Check output above.
pause
exit /b 1
