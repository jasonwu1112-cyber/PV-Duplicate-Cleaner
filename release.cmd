@echo off
setlocal EnableDelayedExpansion
cd /d "%~dp0"
where git >nul 2>nul
if errorlevel 1 goto :nogit
git rev-parse --is-inside-work-tree >nul 2>nul
if errorlevel 1 goto :norepo

set DEFVER=
if exist "RELEASElogs.md" for /f "usebackq tokens=1-5" %%a in ("RELEASElogs.md") do if not defined DEFVER if "%%a"=="#" set DEFVER=%%e
if defined DEFVER goto :askdef
set /p VER=Version (e.g. v3.2): 
goto :verdone
:askdef
set /p VER=Version [!DEFVER!]: 
if "!VER!"=="" set VER=!DEFVER!
:verdone
if "!VER!"=="" goto :nover
set /p MSG=Commit message [!VER! update]: 
if "!MSG!"=="" set MSG=!VER! update

echo.
git status --short
echo.
set /p OK=Commit and push !VER!? (Y/N): 
if /i not "!OK!"=="Y" goto :cancel

git add .
if errorlevel 1 goto :fail
git diff --cached --quiet
if errorlevel 1 git commit -m "!MSG!"
if errorlevel 1 goto :fail
git push
if errorlevel 1 goto :fail
git tag !VER! 2>nul
if not errorlevel 1 git push origin !VER!

if exist "RELEASElogs.md" type "RELEASElogs.md" | clip
echo Release notes copied to clipboard.
start https://github.com/jasonwu1112-cyber/PV-Duplicate-Cleaner/releases/new?tag=!VER!
echo.
echo Done. In the browser: paste notes, attach PV-Duplicate-Cleaner-!VER!-plain.7z, Publish.
pause
exit /b 0

:nogit
echo [STOP] git not found in PATH
pause
exit /b 1
:norepo
echo [STOP] not a git repo: %cd%
pause
exit /b 1
:nover
echo [STOP] version required
pause
exit /b 1
:cancel
echo Cancelled.
pause
exit /b 0
:fail
echo [STOP] step failed, nothing else ran. Check output above.
pause
exit /b 1
