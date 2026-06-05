<#
.SYNOPSIS
    Installs the music server as a Windows service, riding on your existing
    WireGuard tunnel.

.DESCRIPTION
    Professional one-shot deployment for the single-user music server. It does
    NOT create or modify any WireGuard tunnel or touch your phone -- it assumes
    you already have a working tunnel and configures the server to ride on it:

      1. Detects your running WireGuard tunnel and reads its interface IP and
         subnet (so nothing is hard-coded).
      2. Creates the install, data and music folders.
      3. Sets the MUSIC_* machine environment variables (absolute paths). The
         server binds to the tunnel IP, so it is reachable only through WireGuard.
      4. Opens the HTTP port in Windows Firewall, scoped to the tunnel subnet.
      5. Installs the "MusicServer" service (auto-start + restart-on-crash), makes
         it depend on the tunnel service (so it starts after the tunnel at boot),
         and starts it.

    Re-running is safe: an existing service is stopped and removed first.

    Run from an **Administrator** PowerShell with the tunnel **active**. The
    service runs as LocalSystem and reads machine-level environment variables,
    which this script sets.

.PARAMETER MusicDir
    Folder that holds your mp3/flac files (scanned recursively). Created if it
    does not exist. Required.

.PARAMETER TunnelName
    Name of the WireGuard tunnel to bind to. Only needed if you have more than
    one tunnel; otherwise the single active tunnel is detected automatically.

.PARAMETER BindHost
    Manual override for the bind address. Supplying this SKIPS tunnel
    auto-detection. Use it for local testing (e.g. 0.0.0.0 to listen on every
    NIC). When set, the service is not made to depend on the tunnel.

.PARAMETER Subnet
    Manual override (CIDR, e.g. 10.0.0.0/24) for the firewall scope. Auto-derived
    from the tunnel when omitted.

.PARAMETER Port
    TCP port for the HTTP API. Default 8080 (what the merdify app expects).

.PARAMETER InstallDir
    Where musicserver.exe and the database live. Default C:\MusicServer.

.PARAMETER ExePath
    Path to musicserver.exe to install. Default: the exe next to this script.

.EXAMPLE
    .\install-windows.ps1 -MusicDir "D:\Music"
    Auto-detects the tunnel and configures everything from it.

.EXAMPLE
    .\install-windows.ps1 -MusicDir "D:\Music" -TunnelName home
    Same, but picks the "home" tunnel when several exist.

.EXAMPLE
    .\install-windows.ps1 -MusicDir "D:\Music" -BindHost 0.0.0.0
    Local testing: listen on all interfaces, no tunnel dependency.
#>
[CmdletBinding()]
param(
    [Parameter(Mandatory = $true)]
    [string]$MusicDir,

    [string]$TunnelName,
    [string]$BindHost,
    [string]$Subnet,
    [int]$Port = 8080,
    [string]$InstallDir = "C:\MusicServer",
    [string]$ExePath = (Join-Path $PSScriptRoot "musicserver.exe")
)

$ErrorActionPreference = "Stop"
$ServiceName = "MusicServer"
$FirewallRuleName = "Music Server (WireGuard only)"

function Assert-Admin {
    $id = [Security.Principal.WindowsIdentity]::GetCurrent()
    $principal = New-Object Security.Principal.WindowsPrincipal($id)
    if (-not $principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) {
        throw "This script must be run from an Administrator PowerShell."
    }
}

# Resolve-Tunnel returns the bare name of the WireGuard tunnel to use. WireGuard
# for Windows registers each tunnel as a service named 'WireGuardTunnel$<name>'.
function Resolve-Tunnel {
    param([string]$Name)
    $services = @(Get-Service -Name 'WireGuardTunnel$*' -ErrorAction SilentlyContinue)
    if ($services.Count -eq 0) {
        throw "No WireGuard tunnel found. Activate your tunnel in the WireGuard app first, or pass -BindHost to skip tunnel detection."
    }
    if ($Name) {
        $svc = $services | Where-Object { $_.Name -eq "WireGuardTunnel`$$Name" }
        if (-not $svc) {
            $avail = ($services | ForEach-Object { ($_.Name -split '\$', 2)[1] }) -join ', '
            throw "Tunnel '$Name' not found. Available tunnels: $avail"
        }
    } elseif ($services.Count -eq 1) {
        $svc = $services[0]
    } else {
        $avail = ($services | ForEach-Object { ($_.Name -split '\$', 2)[1] }) -join ', '
        throw "Multiple WireGuard tunnels found ($avail). Re-run with -TunnelName <name>."
    }
    return ($svc.Name -split '\$', 2)[1]
}

# Get-NetworkCidr returns the network address in CIDR form (e.g. 10.0.0.0/24) for
# an IP + prefix length. Done byte-wise to avoid 32-bit overflow pitfalls.
function Get-NetworkCidr {
    param([string]$IPAddress, [int]$Prefix)
    $ipBytes = ([System.Net.IPAddress]::Parse($IPAddress)).GetAddressBytes()
    $netBytes = New-Object byte[] 4
    for ($i = 0; $i -lt 4; $i++) {
        $bits = [Math]::Min(8, [Math]::Max(0, $Prefix - ($i * 8)))
        $maskByte = [byte](((0xFF -shl (8 - $bits)) -band 0xFF))
        $netBytes[$i] = [byte]($ipBytes[$i] -band $maskByte)
    }
    $network = ([System.Net.IPAddress]::new($netBytes)).ToString()
    return "$network/$Prefix"
}

Assert-Admin

if (-not (Test-Path -LiteralPath $ExePath)) {
    throw "musicserver.exe not found at '$ExePath'. Pass -ExePath or put the binary next to this script."
}

# --- Determine where the server binds and which subnet may reach it ----------
Write-Host "==> Detecting WireGuard tunnel" -ForegroundColor Cyan
$tunnel = $null
if ($BindHost) {
    Write-Host "    -BindHost given ($BindHost); skipping tunnel auto-detection." -ForegroundColor Yellow
    if (-not $Subnet) {
        if ($BindHost -eq "0.0.0.0") {
            $Subnet = "Any"
            Write-Warning "Binding to 0.0.0.0 and no -Subnet given: firewall will allow TCP $Port from ANY source that can reach this machine."
        } else {
            $Subnet = Get-NetworkCidr -IPAddress $BindHost -Prefix 24
        }
    }
} else {
    $tunnel = Resolve-Tunnel -Name $TunnelName
    $ipInfo = Get-NetIPAddress -InterfaceAlias $tunnel -AddressFamily IPv4 -ErrorAction Stop | Select-Object -First 1
    $BindHost = $ipInfo.IPAddress
    if (-not $Subnet) {
        $Subnet = Get-NetworkCidr -IPAddress $BindHost -Prefix $ipInfo.PrefixLength
    }
    Write-Host "    Tunnel : $tunnel" -ForegroundColor Green
}
Write-Host "    Bind   : $BindHost" -ForegroundColor Green
Write-Host "    Port   : $Port" -ForegroundColor Green
Write-Host "    Subnet : $Subnet  (firewall scope)" -ForegroundColor Green

# --- Folders -----------------------------------------------------------------
$InstallDir = [System.IO.Path]::GetFullPath($InstallDir)
$DataDir    = Join-Path $InstallDir "data"
$DbPath     = Join-Path $DataDir "library.db"
$TargetExe  = Join-Path $InstallDir "musicserver.exe"

$musicCreated = $false
if (-not (Test-Path -LiteralPath $MusicDir)) {
    New-Item -ItemType Directory -Force -Path $MusicDir | Out-Null
    $musicCreated = $true
}
$MusicDir = (Resolve-Path -LiteralPath $MusicDir).Path

Write-Host "==> Creating folders" -ForegroundColor Cyan
New-Item -ItemType Directory -Force -Path $InstallDir | Out-Null
New-Item -ItemType Directory -Force -Path $DataDir    | Out-Null
Write-Host "    Install: $InstallDir"
Write-Host "    Data   : $DataDir"
Write-Host "    Music  : $MusicDir"

# --- Replace any existing service before swapping the binary -----------------
$existing = Get-Service -Name $ServiceName -ErrorAction SilentlyContinue
if ($existing) {
    Write-Host "==> Existing service found; stopping and uninstalling" -ForegroundColor Yellow
    if ($existing.Status -ne "Stopped") {
        & $TargetExe stop 2>$null | Out-Null
        for ($i = 0; $i -lt 10 -and (Get-Service -Name $ServiceName).Status -ne "Stopped"; $i++) {
            Start-Sleep -Milliseconds 500
        }
    }
    & $TargetExe uninstall 2>$null | Out-Null
}

Write-Host "==> Copying binary to $TargetExe" -ForegroundColor Cyan
Copy-Item -LiteralPath $ExePath -Destination $TargetExe -Force

# --- Machine environment variables (a service has no working directory) ------
Write-Host "==> Setting machine environment variables" -ForegroundColor Cyan
[Environment]::SetEnvironmentVariable("MUSIC_HOST",    $BindHost,     "Machine")
[Environment]::SetEnvironmentVariable("MUSIC_PORT",    [string]$Port, "Machine")
[Environment]::SetEnvironmentVariable("MUSIC_DIR",     $MusicDir,     "Machine")
[Environment]::SetEnvironmentVariable("MUSIC_DB_PATH", $DbPath,       "Machine")
Write-Host "    MUSIC_HOST=$BindHost  MUSIC_PORT=$Port"
Write-Host "    MUSIC_DIR=$MusicDir"
Write-Host "    MUSIC_DB_PATH=$DbPath"

# --- Firewall ----------------------------------------------------------------
# Windows blocks inbound connections by default, so without this rule the phone
# could not reach the server even through the tunnel. The rule ALLOWS inbound
# TCP $Port but -RemoteAddress restricts it to the tunnel subnet, so only tunnel
# peers (your phone) can connect -- not the LAN, not the internet.
Write-Host "==> Configuring Windows Firewall (allow inbound TCP $Port from $Subnet)" -ForegroundColor Cyan
Get-NetFirewallRule -DisplayName $FirewallRuleName -ErrorAction SilentlyContinue | Remove-NetFirewallRule
$fw = @{
    DisplayName = $FirewallRuleName
    Direction   = "Inbound"
    Action      = "Allow"
    Protocol    = "TCP"
    LocalPort   = $Port
}
if ($Subnet -ne "Any") { $fw["RemoteAddress"] = $Subnet }
New-NetFirewallRule @fw | Out-Null

# --- Service -----------------------------------------------------------------
Write-Host "==> Installing the service" -ForegroundColor Cyan
& $TargetExe install

if ($tunnel) {
    # Bind address only exists once the tunnel is up, so start the server after
    # the tunnel service. (The 'depend=' value's '$' must stay literal.)
    Write-Host "==> Making the service start after the tunnel ($tunnel)" -ForegroundColor Cyan
    & sc.exe config $ServiceName depend= ('WireGuardTunnel${0}' -f $tunnel) | Out-Null
}

Write-Host "==> Starting the service" -ForegroundColor Cyan
& $TargetExe start

Start-Sleep -Seconds 1
$svc = Get-Service -Name $ServiceName -ErrorAction SilentlyContinue
Write-Host ""
if ($svc -and $svc.Status -eq "Running") {
    Write-Host "Done. '$ServiceName' is running." -ForegroundColor Green
    Write-Host "Test it on this machine:  curl http://${BindHost}:${Port}/status" -ForegroundColor Green
    if ($musicCreated) {
        Write-Host "Note: $MusicDir was empty/just created -- add your music, then:" -ForegroundColor Yellow
        Write-Host "      curl -Method POST http://${BindHost}:${Port}/api/scan" -ForegroundColor Yellow
    }
} else {
    Write-Warning "Service installed but not running. Check: Get-Service $ServiceName"
    Write-Warning "If you bound to a tunnel IP, make sure the tunnel is active, then: $TargetExe start"
    Write-Warning "Logs: Event Viewer > Windows Logs > Application (source: $ServiceName)."
}
