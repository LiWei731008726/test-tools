@echo off
echo ===================================================
echo  Proto API Workbench (Viva Native) Build Script
echo ===================================================

set "PROJECT_ROOT=%~dp0.."
set "OUTPUT_EXE=%PROJECT_ROOT%\build\bin\proto-api.exe"

if not exist "%PROJECT_ROOT%\build\bin" mkdir "%PROJECT_ROOT%\build\bin"

pushd "%PROJECT_ROOT%"
echo [INFO] Building pure Go + Viva native executable...
go build -ldflags="-s -w -H windowsgui" -o "%OUTPUT_EXE%" .
set "BUILD_EXIT=%errorlevel%"
popd

if "%BUILD_EXIT%"=="0" (
    echo ===================================================
    echo  [SUCCESS] Compilation complete!
    echo  Executable: build\bin\proto-api.exe
    echo ===================================================
) else (
    echo [ERROR] Compilation failed. Exit code: %BUILD_EXIT%
    exit /b %BUILD_EXIT%
)
