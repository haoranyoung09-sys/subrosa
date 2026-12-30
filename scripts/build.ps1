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

Write-Host "==> Building Subrosa Go binaries..."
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
    $isWin = ($IsWindows -or $env:OS -eq 'Windows_NT')
    $out = if ($isWin) { 'subrosa.exe' } else { 'subrosa' }
    & $goBin build -trimpath -ldflags="-s -w" -o $out ./cmd/subrosa
    if ($LASTEXITCODE -ne 0) { throw "Go server build failed" }
    Write-Host "==> Build complete: $(Join-Path $root $out)"

    if ($isWin) {
        $desktopOut = 'subrosa-desktop.exe'
        & $goBin build -trimpath -ldflags="-H=windowsgui -s -w" -o $desktopOut ./cmd/subrosa-desktop
        if ($LASTEXITCODE -ne 0) { throw "Go desktop launcher build failed" }
        Write-Host "==> Build complete: $(Join-Path $root $desktopOut)"
    }
} finally {
    Pop-Location
}
