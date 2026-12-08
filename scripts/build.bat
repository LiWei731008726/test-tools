@echo off
pushd "%~dp0.."
echo ===================================================
echo  gRPC Workbench Wails Compilation Script
echo ===================================================

:: Check if Wails is installed
where wails >nul 2>&1
if %errorlevel% neq 0 (
    echo [WARNING] Wails CLI is not installed or not in PATH.
    echo Trying to install Wails CLI using go install...
    go install github.com/wailsapp/wails/v2/cmd/wails@latest
    
    :: Try checking again
    where wails >nul 2>&1
    if %errorlevel% neq 0 (
        :: Try checking GOBIN or standard GOPATH bin folder
        if exist "%USERPROFILE%\go\bin\wails.exe" (
            set "PATH=%PATH%;%USERPROFILE%\go\bin"
            echo [INFO] Found wails at %%USERPROFILE%%\go\bin, added to local PATH.
        ) else (
            echo [ERROR] Failed to install or locate Wails. Please install it manually:
            echo https://wails.io/docs/gettingstarted/installation
            popd
            pause
            exit /b 1
        )
    )
)

echo [INFO] Building gRPC Workbench...
wails build -clean

if %errorlevel% equ 0 (
    echo ===================================================
    echo  [SUCCESS] Compilation complete!
    echo  Executable location: build\bin\proto-api.exe
    echo ===================================================
) else (
    echo [ERROR] Compilation failed. Please check build errors above.
)
popd
pause
