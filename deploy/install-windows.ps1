<#
.SYNOPSIS
    Installs the music server as a Windows service and configures it.

.DESCRIPTION
    One-shot deployment for the single-user music server. It:
      1. copies musicserver.exe into an install folder,
      2. sets the MUSIC_* machine environment variables (absolute paths),
      3. opens the HTTP port in Windows Firewall, scoped to the WireGuard subnet,
      4. installs the "MusicServer" service (auto-start + restart-on-crash) and
         starts it.

    Re-running is safe: an existing service is stopped and removed first.

    Run from an **Administrator** PowerShell. The service runs as LocalSystem and
    therefore reads *machine-level* environment variables, which this script sets.

.PARAMETER MusicDir
    Folder that holds your mp3/flac files (scanned recursively). Required.

.PARAMETER BindHost
    Address the server binds to. Default 10.0.0.1 (the WireGuard IP), so the API
    is reachable only through the tunnel. Use 0.0.0.0 to listen on every NIC.

.PARAMETER Port
    TCP port for the HTTP API. Default 8080 (what the merdify app expects).

.PARAMETER InstallDir
    Where musicserver.exe and the database live. Default C:\MusicServer.

.PARAMETER ExePath
    Path to the musicserver.exe to install. Default: musicserver.exe next to this
    script.

.PARAMETER WireGuardSubnet
    Subnet allowed through the firewall rule. Default 10.0.0.0/24.

.EXAMPLE
    .\install-windows.ps1 -MusicDir "D:\Music"

.EXAMPLE
    .\install-windows.ps1 -MusicDir "D:\Music" -BindHost 10.0.0.1 -Port 8080
#>
[CmdletBinding()]
param(
    [Parameter(Mandatory = $true)]
    [string]$MusicDir,

    [string]$BindHost = "10.0.0.1",
    [int]$Port = 8080,
    [string]$InstallDir = "C:\MusicServer",
    [string]$ExePath = (Join-Path $PSScriptRoot "musicserver.exe"),
    [string]$WireGuardSubnet = "10.0.0.0/24"
)

$ErrorActionPreference = "Stop"
$ServiceName = "MusicServer"

function Assert-Admin {
    $id = [Security.Principal.WindowsIdentity]::GetCurrent()
    $principal = New-Object Security.Principal.WindowsPrincipal($id)
    if (-not $principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) {
        throw "This script must be run from an Administrator PowerShell."
    }
}

Assert-Admin

if (-not (Test-Path -LiteralPath $ExePath)) {
    throw "musicserver.exe not found at '$ExePath'. Pass -ExePath or put the binary next to this script."
}
if (-not (Test-Path -LiteralPath $MusicDir)) {
    throw "Music folder '$MusicDir' does not exist. Create it or point -MusicDir at your library."
}

# Resolve to absolute paths (a service has no working directory).
$MusicDir   = (Resolve-Path -LiteralPath $MusicDir).Path
$InstallDir = [System.IO.Path]::GetFullPath($InstallDir)
$DataDir    = Join-Path $InstallDir "data"
$DbPath     = Join-Path $DataDir "library.db"
$TargetExe  = Join-Path $InstallDir "musicserver.exe"

Write-Host "==> Creating $InstallDir and $DataDir" -ForegroundColor Cyan
New-Item -ItemType Directory -Force -Path $InstallDir | Out-Null
New-Item -ItemType Directory -Force -Path $DataDir    | Out-Null

# If the service already exists, stop and remove it before replacing the binary.
$existing = Get-Service -Name $ServiceName -ErrorAction SilentlyContinue
if ($existing) {
    Write-Host "==> Existing service found; stopping and uninstalling" -ForegroundColor Yellow
    if ($existing.Status -ne "Stopped") {
        & $TargetExe stop 2>$null | Out-Null
        # Give the SCM a moment to actually stop it before we replace the file.
        for ($i = 0; $i -lt 10 -and (Get-Service -Name $ServiceName).Status -ne "Stopped"; $i++) {
            Start-Sleep -Milliseconds 500
        }
    }
    & $TargetExe uninstall 2>$null | Out-Null
}

Write-Host "==> Copying binary to $TargetExe" -ForegroundColor Cyan
Copy-Item -LiteralPath $ExePath -Destination $TargetExe -Force

Write-Host "==> Setting machine environment variables" -ForegroundColor Cyan
[Environment]::SetEnvironmentVariable("MUSIC_HOST",    $BindHost,           "Machine")
[Environment]::SetEnvironmentVariable("MUSIC_PORT",    [string]$Port,       "Machine")
[Environment]::SetEnvironmentVariable("MUSIC_DIR",     $MusicDir,           "Machine")
[Environment]::SetEnvironmentVariable("MUSIC_DB_PATH", $DbPath,             "Machine")
Write-Host "    MUSIC_HOST    = $BindHost"
Write-Host "    MUSIC_PORT    = $Port"
Write-Host "    MUSIC_DIR     = $MusicDir"
Write-Host "    MUSIC_DB_PATH = $DbPath"

Write-Host "==> Configuring Windows Firewall (TCP $Port from $WireGuardSubnet only)" -ForegroundColor Cyan
$ruleName = "Music Server (WireGuard only)"
Get-NetFirewallRule -DisplayName $ruleName -ErrorAction SilentlyContinue | Remove-NetFirewallRule
New-NetFirewallRule `
    -DisplayName $ruleName `
    -Direction Inbound `
    -Action Allow `
    -Protocol TCP `
    -LocalPort $Port `
    -RemoteAddress $WireGuardSubnet | Out-Null

Write-Host "==> Installing and starting the service" -ForegroundColor Cyan
& $TargetExe install
& $TargetExe start

Start-Sleep -Seconds 1
$svc = Get-Service -Name $ServiceName -ErrorAction SilentlyContinue
Write-Host ""
if ($svc -and $svc.Status -eq "Running") {
    Write-Host "Done. '$ServiceName' is running." -ForegroundColor Green
    Write-Host "Test it on this machine:  curl http://$BindHost`:$Port/status" -ForegroundColor Green
} else {
    Write-Warning "Service installed but not running. Check status with: Get-Service $ServiceName"
    Write-Warning "View logs in Event Viewer > Windows Logs > Application (source: $ServiceName)."
}
