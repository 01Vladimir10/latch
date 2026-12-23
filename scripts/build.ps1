<#
.SYNOPSIS
  Builds build\bin\LatchSetup.exe, a single file that installs Latch.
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

# Sync needs an OAuth client of type "Desktop app" from the Google Cloud
# console. Google does not consider its secret confidential, but it is kept out
# of the repository all the same.
if (Test-Path google-client.json) {
    $client = (Get-Content google-client.json -Raw | ConvertFrom-Json).installed
    if (-not $client.client_id -or -not $client.client_secret) { throw 'google-client.json is not a "Desktop app" client' }
    $options += '-ldflags', "-X main.googleClient=$($client.client_id)|$($client.client_secret)"
} else {
    Write-Warning 'google-client.json is missing: this build will not offer sync.'
}

$exe = Join-Path $PWD "build\bin\$name"
if (Test-Path $exe) {
    try { Remove-Item $exe } catch { throw "$exe is running. Quit it from the tray icon, then build again." }
}
& $wails @options | Out-Host
if ($LASTEXITCODE -or -not (Test-Path $exe)) { throw 'Build failed' }

# Setup carries the app and its own uninstaller inside.
$version = (Get-Content wails.json -Raw | ConvertFrom-Json).info.productVersion
$payload = Join-Path $PWD 'cmd\setup\payload'
$setup = Join-Path $PWD "build\bin\$($name -replace '^Latch', 'LatchSetup')"
if (Test-Path $setup) { Remove-Item $setup }
New-Item -ItemType Directory -Force $payload | Out-Null
$tags = if ($TestHooks) { 'latchtest' } else { '' }
$flags = '-trimpath', '-ldflags', "-s -w -H windowsgui -X main.version=$version"
go run ./cmd/setup/resources build/windows/icon.ico $version cmd/setup/rsrc_windows_amd64.syso
if ($LASTEXITCODE) { throw 'Could not write the setup icon and version' }
go build @flags -tags $tags -o "$payload\Uninstall.exe" ./cmd/setup
if ($LASTEXITCODE) { throw 'Could not build the uninstaller' }
Copy-Item $exe "$payload\Latch.exe" -Force
go build @flags -tags "payload,$tags" -o $setup ./cmd/setup
if ($LASTEXITCODE) { throw 'Could not build setup' }

Write-Host "`n$setup"
Write-Host "SHA-256 $((Get-FileHash $setup).Hash)"
