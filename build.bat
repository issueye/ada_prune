@echo off
rem ===========================================================================
rem  AdaPrune - Windows build
rem
rem  Just double-click it, or run it from any shell:
rem
rem    build.bat                 desktop app + headless service
rem    build.bat plain           plain go build (no mygo icon/manifest pass)
rem    build.bat -Version 0.2.0  stamp another version into both binaries
rem    build.bat -Arch arm64     build for another windows architecture
rem    build.bat help            this text
rem
rem  This file is only a launcher. The build itself -- trimpath, the
rem  mygo_noinspector tag, the version/commit ldflags, the GUI-subsystem check
rem  on AdaPrune.exe -- lives in scripts/build-windows.ps1, so both entry
rem  points share one definition and cannot drift apart.
rem ===========================================================================
setlocal EnableExtensions EnableDelayedExpansion

rem UTF-8, so the PowerShell script's output renders in this console.
chcp 65001 >nul 2>nul

set "ROOT=%~dp0"
if "%ROOT:~-1%"=="\" set "ROOT=%ROOT:~0,-1%"
cd /d "%ROOT%" 2>nul || goto :no_root

set "PS1=%ROOT%\scripts\build-windows.ps1"
if not exist "%PS1%" goto :no_script

rem Forward the arguments to the PowerShell script. A bare "plain" is the one
rem shorthand worth accepting, because it is by far the most common usage.
set "ARGS="
set "ARGC=0"
:args
if "%~1"=="" goto :have_args
if /I "%~1"=="plain"   (set ARGS=!ARGS! -Plain & set /a ARGC+=1 & shift & goto :args)
if /I "%~1"=="/plain"  (set ARGS=!ARGS! -Plain & set /a ARGC+=1 & shift & goto :args)
if /I "%~1"=="help"    goto :usage
if /I "%~1"=="-h"      goto :usage
if /I "%~1"=="--help"  goto :usage
if /I "%~1"=="/?"      goto :usage
set ARGS=!ARGS! %~1
set /a ARGC+=1
shift
goto :args

:have_args
where go >nul 2>nul || goto :no_go

rem pwsh (PowerShell 7) when present, else the Windows PowerShell that ships
rem with every supported release.
set "PS_EXE=powershell.exe"
where pwsh >nul 2>nul && set "PS_EXE=pwsh.exe"

"%PS_EXE%" -NoLogo -NoProfile -ExecutionPolicy Bypass -File "%PS1%" !ARGS!
if errorlevel 1 goto :failed

call :hold_if_double_clicked
exit /b 0

rem ---------------------------------------------------------------------------
:failed
echo.
echo  Build failed. See the message above.
call :hold_if_double_clicked
exit /b 1

rem ---------------------------------------------------------------------------
rem A console opened for this script closes the moment it ends, throwing the
rem result away before it can be read. That happens exactly when Explorer
rem starts it: no arguments, and the command line names the full path. Any
rem shell invocation -- "build.bat", "build.bat plain" -- has arguments or a
rem bare name, and already owns a console, so it must not stop to wait.
rem
rem When run non-interactively (CI, a pipe), stdin is not a console and the
rem pause returns at once, so this is safe there too.
:hold_if_double_clicked
if not "%ARGC%"=="0" exit /b 0
echo %cmdcmdline% | find /i "%~f0" >nul || exit /b 0
pause
exit /b 0

rem ---------------------------------------------------------------------------
:usage
echo.
echo  AdaPrune - Windows build
echo.
echo    build.bat                 desktop app + headless service
echo    build.bat plain           plain go build (no mygo icon/manifest pass)
echo    build.bat -Version 0.2.0  stamp another version into both binaries
echo    build.bat -Arch arm64     build for another windows architecture
echo.
echo  Output: build\windows-amd64\AdaPrune.exe        (GUI, no console)
echo          build\windows-amd64\prune-server.exe   (headless service)
echo.
exit /b 0

rem ---------------------------------------------------------------------------
:no_go
echo.
echo  [error] the Go toolchain is not on PATH.
echo          Install Go 1.27+ from https://go.dev/dl/ and open a new terminal.
echo.
call :hold_if_double_clicked
exit /b 1

:no_script
echo.
echo  [error] scripts\build-windows.ps1 is missing.
echo          This launcher only forwards to it; restore that file first.
echo.
call :hold_if_double_clicked
exit /b 1

:no_root
echo.
echo  [error] cannot enter the repository root: %ROOT%
echo.
call :hold_if_double_clicked
exit /b 1
