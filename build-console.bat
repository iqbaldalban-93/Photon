@echo off
setlocal

echo ============================================
echo   Photon Console - Windows Build
echo ============================================
echo.

where go >nul 2>nul
if errorlevel 1 (
    echo [ERROR] Go not found in PATH. Install it from https://go.dev/dl/
    pause
    exit /b 1
)

if not exist bin mkdir bin

set CGO_ENABLED=0
go build -tags console -trimpath -buildvcs=false -ldflags="-s -w" -o bin\Photon-Console.exe .\cmd\photon-console

if errorlevel 1 (
    echo.
    echo [ERROR] Build failed.
    pause
    exit /b 1
)

echo.
echo ============================================
echo   Build finished successfully.
echo   Run bin\Photon-Console.exe  (double-click works)
echo ============================================
pause
