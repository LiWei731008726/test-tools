Write-Host "===================================================" -ForegroundColor Cyan
Write-Host " gRPC Workbench Wails Compilation Script" -ForegroundColor Cyan
Write-Host "===================================================" -ForegroundColor Cyan

# Check if Wails is installed
$WailsCheck = Get-Command wails -ErrorAction SilentlyContinue
if (-not $WailsCheck) {
    Write-Host "[WARNING] Wails CLI is not installed or not in PATH." -ForegroundColor Yellow
    Write-Host "Trying to install Wails CLI using 'go install'..." -ForegroundColor Gray
    go install github.com/wailsapp/wails/v2/cmd/wails@latest
    
    $WailsCheck = Get-Command wails -ErrorAction SilentlyContinue
    if (-not $WailsCheck) {
        $StandardGoBin = Join-Path $env:USERPROFILE "go\bin"
        if (Test-Path (Join-Path $StandardGoBin "wails.exe")) {
            $env:PATH += ";$StandardGoBin"
            Write-Host "[INFO] Found wails at $StandardGoBin, added to session PATH." -ForegroundColor Green
        } else {
            Write-Host "[ERROR] Failed to install Wails. Please install it manually: https://wails.io/docs/gettingstarted/installation" -ForegroundColor Red
            Read-Host "Press Enter to exit"
            exit 1
        }
    }
}

# 切换到项目根目录执行构建
$ProjectRoot = Split-Path -Parent $PSScriptRoot
Push-Location $ProjectRoot

Write-Host "[INFO] Building gRPC Workbench..." -ForegroundColor Green
wails build -clean
$BuildExit = $LASTEXITCODE
Pop-Location

if ($BuildExit -eq 0) {
    Write-Host "===================================================" -ForegroundColor Green
    Write-Host " [SUCCESS] Compilation complete!" -ForegroundColor Green
    Write-Host " Executable location: build\bin\proto-api.exe" -ForegroundColor Green
    Write-Host "===================================================" -ForegroundColor Green
} else {
    Write-Host "[ERROR] Compilation failed. Please check build errors above." -ForegroundColor Red
}
Read-Host "Press Enter to exit"
