$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot

Write-Host "==> Building Subrosa frontend..."
Push-Location (Join-Path $root 'web')
try {
    npm run build
    if ($LASTEXITCODE -ne 0) { throw "Frontend build failed" }
} finally {
    Pop-Location
}

Write-Host "==> Building Subrosa single Go binary..."
Push-Location $root
try {
    $goCmd = Get-Command 'go' -ErrorAction SilentlyContinue
    $goBin = if ($goCmd) {
        $goCmd.Source
    } elseif (Test-Path 'C:\Program Files\Go\bin\go.exe') {
        'C:\Program Files\Go\bin\go.exe'
    } else {
        throw "Go toolchain not found on PATH or at C:\Program Files\Go\bin\go.exe"
    }
    $out = if ($IsWindows -or $env:OS -eq 'Windows_NT') { 'subrosa.exe' } else { 'subrosa' }
    & $goBin build -trimpath -ldflags="-s -w" -o $out ./cmd/subrosa
    if ($LASTEXITCODE -ne 0) { throw "Go build failed" }
    Write-Host "==> Build complete: $(Join-Path $root $out)"
} finally {
    Pop-Location
}
