<#
.SYNOPSIS
  Builds build\bin\Latch.exe.
.DESCRIPTION
  Needs Go and pnpm. The Wails command line tool is installed into build\tools
  on first use, at the same version as the library in go.mod.
#>
param([switch]$TestHooks)
$ErrorActionPreference = 'Stop'
Set-Location (Split-Path $PSScriptRoot)

$version = go list -m -f '{{.Version}}' github.com/wailsapp/wails/v2
if ($LASTEXITCODE) { throw 'Go is required: https://go.dev/dl' }
$wails = Join-Path $PWD "build\tools\wails.exe"
if (-not (Test-Path $wails) -or -not ((& $wails version) -match [regex]::Escape($version))) {
    Write-Host "Installing Wails $version into build\tools..."
    $before = $env:GOBIN
    $env:GOBIN = Split-Path $wails
    try { go install "github.com/wailsapp/wails/v2/cmd/wails@$version" } finally { $env:GOBIN = $before }
    if ($LASTEXITCODE) { throw 'Could not install Wails' }
}

$name = if ($TestHooks) { 'Latch-test.exe' } else { 'Latch.exe' }
$options = @('build', '-trimpath', '-nocolour', '-webview2', 'browser', '-o', $name)
if ($TestHooks) { $options += '-tags', 'latchtest' }
$exe = Join-Path $PWD "build\bin\$name"
if (Test-Path $exe) { Remove-Item $exe }
& $wails @options | Out-Host
if ($LASTEXITCODE -or -not (Test-Path $exe)) { throw 'Build failed' }
Write-Host "`n$exe"
Write-Host "SHA-256 $((Get-FileHash $exe).Hash)"
