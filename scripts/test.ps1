<#
.SYNOPSIS
  Runs all checks. Add -E2E to also drive the real app (opens a window for
  about two minutes and overwrites the clipboard), or -Desktop to test the global
  shortcut and tray menu with real key presses and clicks (keep your hands off
  the mouse and keyboard for half a minute).
#>
param([switch]$E2E, [switch]$Desktop)
$ErrorActionPreference = 'Stop'
Set-Location (Split-Path $PSScriptRoot)
function Invoke-Check($name, [scriptblock]$run) {
    Write-Host "== $name"
    & $run
    if ($LASTEXITCODE) { throw "$name failed" }
}
if (-not (Test-Path frontend\node_modules)) {
    Invoke-Check 'pnpm install' { pnpm --dir frontend install --frozen-lockfile }
}
Invoke-Check 'go vet' { go vet ./... }
Invoke-Check 'go test' { go test ./... }
Invoke-Check 'typecheck' { pnpm --dir frontend run typecheck }
Invoke-Check 'known vulnerabilities (Go)' { go run golang.org/x/vuln/cmd/govulncheck@latest ./... }
Invoke-Check 'known vulnerabilities (npm)' { pnpm --dir frontend audit }
if ($E2E -or $Desktop) { & (Join-Path $PSScriptRoot 'build.ps1') -TestHooks }
if ($E2E) {
    Invoke-Check 'end-to-end' { node e2e/run.mjs }
    Invoke-Check 'end-to-end: sync' { node e2e/sync.mjs }
}
if ($Desktop) { Invoke-Check 'desktop' { node e2e/desktop.mjs } }
Write-Host "`nAll checks passed."
