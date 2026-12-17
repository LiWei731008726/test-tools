Write-Host "===================================================" -ForegroundColor Cyan
Write-Host " Proto API Workbench (Viva Native) Build Script" -ForegroundColor Cyan
Write-Host "===================================================" -ForegroundColor Cyan

$ProjectRoot = Split-Path -Parent $PSScriptRoot
$OutputDir = Join-Path $ProjectRoot "build\bin"
$OutputExe = Join-Path $OutputDir "proto-api.exe"

New-Item -ItemType Directory -Force -Path $OutputDir | Out-Null

Push-Location $ProjectRoot
Write-Host "[INFO] Building pure Go + Viva native executable..." -ForegroundColor Green
go build -ldflags="-s -w -H windowsgui" -o $OutputExe .
$BuildExit = $LASTEXITCODE
Pop-Location

if ($BuildExit -eq 0 -and (Test-Path $OutputExe)) {
    $SizeMB = [Math]::Round((Get-Item $OutputExe).Length / 1MB, 2)
    Write-Host "===================================================" -ForegroundColor Green
    Write-Host " [SUCCESS] Compilation complete!" -ForegroundColor Green
    Write-Host " Executable: $OutputExe ($SizeMB MB)" -ForegroundColor Green
    Write-Host "===================================================" -ForegroundColor Green
} else {
    Write-Host "[ERROR] Compilation failed. Exit code: $BuildExit" -ForegroundColor Red
    exit $BuildExit
}
