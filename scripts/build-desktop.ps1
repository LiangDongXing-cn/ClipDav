$ErrorActionPreference = "Stop"

$Root = Split-Path -Parent $PSScriptRoot
$DesktopDir = Join-Path $Root "desktop"
$DistDir = Join-Path $Root "dist"

New-Item -ItemType Directory -Force -Path $DistDir | Out-Null

Push-Location $DesktopDir
try {
    $env:CGO_ENABLED = "0"

    Write-Host "Building Windows amd64 (GUI tray)..."
    $env:GOOS = "windows"
    $env:GOARCH = "amd64"
    go build -trimpath -ldflags "-s -w -H windowsgui" -o (Join-Path $DistDir "clipdav-windows-amd64.exe") ./cmd/clipdav
    if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

    Write-Host "Building Linux amd64..."
    $env:GOOS = "linux"
    $env:GOARCH = "amd64"
    go build -trimpath -ldflags "-s -w" -o (Join-Path $DistDir "clipdav-linux-amd64") ./cmd/clipdav
    if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

    Write-Host "Building Linux arm64..."
    $env:GOOS = "linux"
    $env:GOARCH = "arm64"
    go build -trimpath -ldflags "-s -w" -o (Join-Path $DistDir "clipdav-linux-arm64") ./cmd/clipdav
    if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

    Write-Host "Done! Outputs in $DistDir"
}
finally {
    Remove-Item Env:GOOS -ErrorAction SilentlyContinue
    Remove-Item Env:GOARCH -ErrorAction SilentlyContinue
    Remove-Item Env:CGO_ENABLED -ErrorAction SilentlyContinue
    Pop-Location
}
