# Windows deployment

Everything needed to install the music server as a Windows service.

| File | Purpose |
|------|---------|
| `musicserver.exe` | Prebuilt server (Windows x86-64). Also a Windows service binary. |
| `install-windows.ps1` | One-shot install: copies the exe, sets env vars, opens the firewall, installs + starts the service. |
| `uninstall-windows.ps1` | Reverses the install. Leaves your music alone. |
| `build-windows.sh` | Rebuild `musicserver.exe` from source (needs Go; run on any OS). |

> If `musicserver.exe` is not present, build it with `deploy/build-windows.sh`
> (or, on Windows with Go installed: `go build -o deploy\musicserver.exe .\cmd\server`).

## Quick install (recommended)

1. Copy this `deploy` folder to the Windows machine (e.g. `C:\MusicServer\deploy`).
2. Open **PowerShell as Administrator**.
3. If scripts are blocked, allow them for this session:
   ```powershell
   Set-ExecutionPolicy -Scope Process Bypass
   ```
4. Run the installer, pointing it at your music folder:
   ```powershell
   cd C:\MusicServer\deploy
   .\install-windows.ps1 -MusicDir "D:\Music"
   ```

That sets `MUSIC_HOST=10.0.0.1`, `MUSIC_PORT=8080`, installs the `MusicServer`
service (auto-start + restart-on-crash), and opens TCP 8080 to the WireGuard
subnet only. Override defaults if needed:

```powershell
.\install-windows.ps1 -MusicDir "D:\Music" -BindHost 10.0.0.1 -Port 8080 -InstallDir "C:\MusicServer"
```

### Verify

```powershell
curl http://10.0.0.1:8080/status      # -> {"status":"online"}
curl http://10.0.0.1:8080/api/artists # after the first scan finishes
```

### Manage the service

```powershell
C:\MusicServer\musicserver.exe stop
C:\MusicServer\musicserver.exe start
Get-Service MusicServer
```

### Add music later

Drop files into `MUSIC_DIR`, then either restart the service or trigger a rescan:

```powershell
curl -Method POST http://10.0.0.1:8080/api/scan
```

### Uninstall

```powershell
.\uninstall-windows.ps1            # remove service + config, keep the database
.\uninstall-windows.ps1 -RemoveData  # also delete C:\MusicServer (database included)
```

## WireGuard and the phone

The HTTP API is **never** exposed to the internet — only the WireGuard tunnel
(UDP 51820) is. For the full tunnel setup (keys, router port-forward, the Android
side, and how the merdify app connects) see
[`../docs/wireguard-windows.md`](../docs/wireguard-windows.md).
