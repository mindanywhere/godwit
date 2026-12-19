<#
.SYNOPSIS
  Build the Windows installer that works for both fresh installs and in-place upgrades.

.DESCRIPTION
  Wraps the full manual packaging flow: locate the project root from the script's
  own path, stop running Godwit processes that lock dist/, clean old artifacts,
  run `mise run build`, and locate the generated installer. Every path is derived
  from the script's own location, so no absolute path is hard-coded and this works
  on any device with the repo checked out.

  The single setup.exe covers both a fresh install and an in-place upgrade (which
  is what "upgrade package" means here). This Var-Long fork intentionally has no
  automatic-update channel, so there is no separate upgrade artifact.

.PARAMETER SkipClean
  Skip stopping Godwit and cleaning dist/ (incremental build; only use when you
  are sure dist/ is not locked).

.EXAMPLE
  powershell -NoProfile -ExecutionPolicy Bypass -File scripts\build-installer.ps1
#>
param(
  [switch]$SkipClean
)

$ErrorActionPreference = 'Stop'

# Derive every path from the script's own location; never hard-code a drive/path.
$ProjectRoot = Split-Path -Parent $PSScriptRoot
$DistDir = Join-Path $ProjectRoot 'dist'
Set-Location -LiteralPath $ProjectRoot

if (-not $SkipClean) {
  # A running Godwit locks the exe under dist/, so stop it before cleaning.
  $running = Get-Process -Name 'Godwit*' -ErrorAction SilentlyContinue
  if ($running) {
    Write-Host "Stopping running Godwit processes: $($running.Id -join ', ')"
    $running | Stop-Process -Force
    Start-Sleep -Seconds 2
  }

  # A stale shell/cmd window cd'd into dist/ also prevents deletion.
  if (Test-Path -LiteralPath $DistDir) {
    try {
      Remove-Item -LiteralPath $DistDir -Recurse -Force
    } catch {
      throw "Cannot remove '$DistDir'. Close any shell/cmd window whose working directory is inside dist/, then retry. Details: $_"
    }
  }
}

if (-not (Get-Command mise -ErrorAction SilentlyContinue)) {
  throw 'mise not found. Install it from https://mise.jdx.dev and run "mise install" first.'
}

Write-Host 'Building installer (mise run build) ...'
mise run build
if ($LASTEXITCODE -ne 0) {
  throw "mise run build failed with exit code $LASTEXITCODE"
}

$installers = @(Get-ChildItem -LiteralPath $DistDir -Recurse -File -ErrorAction SilentlyContinue |
  Where-Object { $_.Name -match '-setup-' -and $_.Extension -eq '.exe' })
if ($installers.Count -eq 0) {
  Write-Warning "No setup installer found under '$DistDir'. Check the build output above."
} else {
  $installers | ForEach-Object { Write-Host "Installer: $($_.FullName)" }
}
