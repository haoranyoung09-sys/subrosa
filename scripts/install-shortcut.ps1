param(
    [switch]$Rebuild,
    [switch]$StartMenu
)

$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot

$serverExe = Join-Path $root 'subrosa.exe'
$desktopExe = Join-Path $root 'subrosa-desktop.exe'
$iconPath = Join-Path $root 'assets\subrosa.ico'

if ($Rebuild -or -not (Test-Path $serverExe) -or -not (Test-Path $desktopExe)) {
    Write-Host "==> Binaries missing or -Rebuild requested; running build.ps1..."
    & (Join-Path $PSScriptRoot 'build.ps1')
}

if (-not (Test-Path $serverExe)) {
    throw "Missing server executable: $serverExe"
}
if (-not (Test-Path $desktopExe)) {
    throw "Missing desktop launcher executable: $desktopExe"
}
if (-not (Test-Path $iconPath)) {
    throw "Missing application icon: $iconPath"
}

function New-SubrosaShortcut {
    param(
        [Parameter(Mandatory = $true)][string]$ShortcutPath
    )
    $parentDir = Split-Path -Parent $ShortcutPath
    if (-not (Test-Path $parentDir)) {
        New-Item -ItemType Directory -Path $parentDir -Force | Out-Null
    }
    $shell = New-Object -ComObject WScript.Shell
    $shortcut = $shell.CreateShortcut($ShortcutPath)
    $shortcut.TargetPath = $desktopExe
    $shortcut.WorkingDirectory = $root
    $shortcut.IconLocation = "$iconPath,0"
    $shortcut.Description = 'Subrosa — 端到端加密 · 阅后即焚'
    $shortcut.Save()
    Write-Host "==> Shortcut created: $ShortcutPath"
}

$desktopDir = [Environment]::GetFolderPath('Desktop')
if ([string]::IsNullOrWhiteSpace($desktopDir)) {
    $desktopDir = Join-Path $env:USERPROFILE 'Desktop'
}
New-SubrosaShortcut -ShortcutPath (Join-Path $desktopDir 'Subrosa.lnk')

if ($StartMenu) {
    $programsDir = [Environment]::GetFolderPath('Programs')
    if ([string]::IsNullOrWhiteSpace($programsDir)) {
        $programsDir = Join-Path $env:APPDATA 'Microsoft\Windows\Start Menu\Programs'
    }
    New-SubrosaShortcut -ShortcutPath (Join-Path $programsDir 'Subrosa.lnk')
}
