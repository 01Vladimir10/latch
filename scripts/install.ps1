<#
.SYNOPSIS
  Installs Latch for the current user (no administrator rights needed) and
  adds it to the Start menu. Run again to update. -Uninstall removes the app
  but keeps your vault.
#>
param([switch]$Uninstall)
$ErrorActionPreference = 'Stop'
$source = Join-Path (Split-Path $PSScriptRoot) 'build\bin\Latch.exe'
$folder = Join-Path $env:LOCALAPPDATA 'Programs\Latch'
$target = Join-Path $folder 'Latch.exe'
$shortcut = Join-Path ([Environment]::GetFolderPath('Programs')) 'Latch.lnk'

if (-not $Uninstall -and -not (Test-Path $source)) {
    throw "Build the app first: scripts\build.ps1"
}

# Every change is already on disk, so stopping the app cannot lose data.
Get-Process Latch -ErrorAction SilentlyContinue | Where-Object { $_.Path -eq $target -or -not $_.Path } | Stop-Process -Force
Start-Sleep -Milliseconds 700

if ($Uninstall) {
    Remove-ItemProperty 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Run' -Name Latch -ErrorAction SilentlyContinue
    foreach ($file in $shortcut, $target) { if (Test-Path $file) { Remove-Item $file } }
    if ((Test-Path $folder) -and -not (Get-ChildItem $folder -Force)) { Remove-Item $folder }
    Write-Host "Latch was removed. Your encrypted vault is still in $env:APPDATA\Latch"
    return
}

New-Item -ItemType Directory -Force $folder | Out-Null
Copy-Item $source $target -Force
$link = (New-Object -ComObject WScript.Shell).CreateShortcut($shortcut)
$link.TargetPath = $target
$link.WorkingDirectory = $folder
$link.Description = 'Two-factor codes on your desktop'
$link.Save()
Write-Host "Installed. Open Latch from the Start menu."
Start-Process $target
