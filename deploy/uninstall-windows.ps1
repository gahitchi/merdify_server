<#
.SYNOPSIS
    Stops and removes the MusicServer Windows service and its configuration.

.DESCRIPTION
    Reverses install-windows.ps1: stops and uninstalls the service, removes the
    firewall rule, and clears the MUSIC_* machine environment variables.

    By default it leaves your music, the install folder and the database alone.
    Pass -RemoveData to also delete the install folder (including the database).
    Your music library (MUSIC_DIR) is never touched.

    Run from an **Administrator** PowerShell.

.PARAMETER InstallDir
    Install folder used by install-windows.ps1. Default C:\MusicServer.

.PARAMETER RemoveData
    Also delete the install folder and the SQLite database.
#>
[CmdletBinding()]
param(
    [string]$InstallDir = "C:\MusicServer",
    [switch]$RemoveData
)

$ErrorActionPreference = "Stop"
$ServiceName = "MusicServer"

$id = [Security.Principal.WindowsIdentity]::GetCurrent()
$principal = New-Object Security.Principal.WindowsPrincipal($id)
if (-not $principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) {
    throw "This script must be run from an Administrator PowerShell."
}

$TargetExe = Join-Path ([System.IO.Path]::GetFullPath($InstallDir)) "musicserver.exe"

$svc = Get-Service -Name $ServiceName -ErrorAction SilentlyContinue
if ($svc) {
    Write-Host "==> Stopping and uninstalling the service" -ForegroundColor Cyan
    if ($svc.Status -ne "Stopped") {
        & $TargetExe stop 2>$null | Out-Null
        for ($i = 0; $i -lt 10 -and (Get-Service -Name $ServiceName).Status -ne "Stopped"; $i++) {
            Start-Sleep -Milliseconds 500
        }
    }
    & $TargetExe uninstall 2>$null | Out-Null
} else {
    Write-Host "Service '$ServiceName' is not installed." -ForegroundColor Yellow
}

Write-Host "==> Removing firewall rule" -ForegroundColor Cyan
Get-NetFirewallRule -DisplayName "Music Server (WireGuard only)" -ErrorAction SilentlyContinue | Remove-NetFirewallRule

Write-Host "==> Clearing machine environment variables" -ForegroundColor Cyan
foreach ($v in "MUSIC_HOST", "MUSIC_PORT", "MUSIC_DIR", "MUSIC_DB_PATH") {
    [Environment]::SetEnvironmentVariable($v, $null, "Machine")
}

if ($RemoveData) {
    Write-Host "==> Removing install folder $InstallDir (database included)" -ForegroundColor Yellow
    Remove-Item -LiteralPath $InstallDir -Recurse -Force -ErrorAction SilentlyContinue
}

Write-Host "Done. Your music library and your WireGuard tunnel were not touched." -ForegroundColor Green
