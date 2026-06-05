# Windows deployment

Installs the music server as a Windows service that **rides on your existing
WireGuard tunnel**. It does not create keys, tunnel configs, or anything on your
phone — it assumes WireGuard is already working on both ends and configures the
server to match.

| File | Purpose |
|------|---------|
| `musicserver.exe` | Prebuilt server (Windows x86-64). Also a Windows service binary. |
| `install-windows.ps1` | Detects your tunnel, creates folders, sets env vars, opens the firewall, installs + starts the service (ordered after the tunnel). |
| `uninstall-windows.ps1` | Reverses the install. Leaves your music and tunnel alone. |
| `build-windows.sh` | Rebuild `musicserver.exe` from source (needs Go; runs on any OS). |

> If `musicserver.exe` is missing, build it with `deploy/build-windows.sh`
> (or, on Windows with Go: `go build -o deploy\musicserver.exe .\cmd\server`).

## Install

1. Make sure your **WireGuard tunnel is active** on the desktop.
2. Copy this `deploy` folder to the Windows machine.
3. Open **PowerShell as Administrator**.
4. Allow scripts for this session (once per window):
   ```powershell
   Set-ExecutionPolicy -Scope Process Bypass
   ```
5. Run the installer, pointing it at your music folder:
   ```powershell
   .\install-windows.ps1 -MusicDir "D:\Music"
   ```

The installer finds your running WireGuard tunnel, reads its interface IP and
subnet, and uses them automatically — so `MUSIC_HOST` and the firewall scope are
**never hard-coded**. It prints what it detected, e.g.:

```
==> Detecting WireGuard tunnel
    Tunnel : home
    Bind   : 10.0.0.1
    Port   : 8080
    Subnet : 10.0.0.0/24  (firewall scope)
```

### Options

| Parameter | When to use |
|-----------|-------------|
| `-MusicDir <path>` | **Required.** Your audio folder (created if missing). |
| `-TunnelName <name>` | Only if you have **more than one** WireGuard tunnel — pick which to bind to. |
| `-BindHost <ip>` | Skip tunnel detection and bind to this address. Use `0.0.0.0` for local testing on all interfaces. |
| `-Subnet <cidr>` | Override the firewall scope (auto-derived from the tunnel otherwise). |
| `-Port <n>` | HTTP port. Default `8080` (what the merdify app expects). |
| `-InstallDir <path>` | Where the exe + database live. Default `C:\MusicServer`. |

### What it configures

- **Bind address** = your tunnel's IP, so the API is reachable **only through
  WireGuard** (not the LAN, not the internet).
- **Service start order**: the `MusicServer` service is set to depend on the
  `WireGuardTunnel$<name>` service, so on boot the tunnel comes up first and the
  bind always succeeds.
- **Auto-start on boot + restart on crash** (configured by the service binary).

### About the firewall rule

Windows Firewall blocks inbound connections by default, so without a rule your
phone could not reach the server on TCP 8080 **even through the tunnel**. The
installer adds an inbound *allow* rule for that port, but scopes it with
`-RemoteAddress <tunnel subnet>` so only source addresses inside the WireGuard
subnet — i.e. tunnel peers like your phone — may connect. Your home LAN and the
public internet still cannot. Together with binding the server to the tunnel IP,
this means the API is reachable **only** over WireGuard.

## Verify

```powershell
curl http://10.0.0.1:8080/status        # -> {"status":"online"}  (use your tunnel IP)
curl http://10.0.0.1:8080/api/artists    # after the first scan finishes
Get-Service MusicServer                  # Running
sc.exe qc MusicServer                    # DEPENDENCIES : WireGuardTunnel$<name>
```

Then open the **merdify** app on the phone (tunnel connected). If the detected
bind IP/port differ from the app's default `http://10.0.0.1:8080/api/`, edit
`baseUrl` in the app's `MusicViewModel.kt` to match.

## Manage / update / uninstall

```powershell
C:\MusicServer\musicserver.exe stop
C:\MusicServer\musicserver.exe start
Get-Service MusicServer

# add music later, then rescan without restarting:
curl -Method POST http://10.0.0.1:8080/api/scan

# remove the service + firewall rule + env vars (keeps the database):
.\uninstall-windows.ps1
# ...and also delete C:\MusicServer (database included):
.\uninstall-windows.ps1 -RemoveData
```

## Tunnel reference

This setup assumes a working tunnel. If you ever need to (re)build one from
scratch — keys, router port-forward, the Android side — see
[`../docs/wireguard-windows.md`](../docs/wireguard-windows.md). The installer
here does **not** create a tunnel; it only detects and rides on the one you have.
