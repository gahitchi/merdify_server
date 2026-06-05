# Deployment: Windows server + Android client over WireGuard

This guide takes the built server from "it runs on my desk" to "I can play my
music from my phone anywhere." It covers the WireGuard tunnel, the Windows
firewall, and installing the server as a Windows service.

> **Already have a working tunnel?** You don't need most of this. The installer
> in [`../deploy/`](../deploy/) auto-detects your running WireGuard tunnel and
> configures the server (bind address, firewall scope, service start-order) from
> it — see [`../deploy/README.md`](../deploy/README.md). This guide is the
> reference for building a tunnel from scratch and for understanding what the
> installer does under the hood. The installer never creates or changes a tunnel.

## How the pieces fit together

```
 Android phone                         Windows desktop (home)
┌───────────────┐    encrypted UDP    ┌──────────────────────────┐
│ WireGuard app │  ===============>   │ WireGuard (UDP 51820)     │
│  10.0.0.2     │   port 51820/UDP    │  10.0.0.1                 │
│               │                     │                           │
│ music client  │ -- HTTP over the -- │ musicserver.exe           │
│ http://10.0.0.1:8080  tunnel ---->  │  listening on 10.0.0.1:8080│
└───────────────┘                     └──────────────────────────┘
```

Two **different** ports are involved, and it is easy to confuse them:

- **UDP 51820 — the WireGuard tunnel itself.** This is the only port that is
  ever exposed to the internet (forwarded on your home router to the desktop).
  All traffic through it is encrypted by WireGuard.
- **TCP 8080 — the music HTTP API.** This is *never* exposed to the internet. It
  only listens on the WireGuard address `10.0.0.1`, so it is reachable only by
  devices already inside the tunnel.

Because the tunnel already encrypts and authenticates both peers, the HTTP API
itself needs **no TLS and no login** — consistent with this being a private,
single-user service.

The addresses `10.0.0.0/24`, `10.0.0.1` (server) and `10.0.0.2` (phone) are
examples; use whatever private range you like, just keep them consistent below.

## 1. Install WireGuard on both devices

- **Windows:** install the official WireGuard client from <https://www.wireguard.com/install/>.
- **Android:** install "WireGuard" from the Play Store.

## 2. Generate keys

Each peer needs a private/public key pair. On the Windows machine you can use
the WireGuard GUI ("Add empty tunnel" generates a key pair), or from PowerShell
with `wg`:

```powershell
wg genkey | Tee-Object server_private.key | wg pubkey > server_public.key
wg genkey | Tee-Object phone_private.key  | wg pubkey > phone_public.key
```

Keep the private keys secret; you only ever share *public* keys between peers.

## 3. Server (Windows) tunnel config

In the WireGuard GUI, create a tunnel with this config (fill in the keys):

```ini
[Interface]
PrivateKey = <server_private.key>
Address    = 10.0.0.1/24
ListenPort = 51820

[Peer]
# the phone
PublicKey  = <phone_public.key>
AllowedIPs = 10.0.0.2/32
```

Activate the tunnel. The desktop now owns `10.0.0.1` on the WireGuard interface.

## 4. Android tunnel config

In the WireGuard Android app, create a tunnel:

```ini
[Interface]
PrivateKey = <phone_private.key>
Address    = 10.0.0.2/24
DNS        = 1.1.1.1            # optional

[Peer]
# the home desktop
PublicKey           = <server_public.key>
Endpoint            = <your-home-public-ip-or-ddns>:51820
AllowedIPs          = 10.0.0.1/32     # only route the server through the VPN
PersistentKeepalive = 25              # keeps the tunnel alive behind NAT
```

Notes:

- `Endpoint` is your home connection's public IP or a dynamic-DNS hostname. Your
  home router must forward **UDP 51820** to the desktop's LAN IP.
- `AllowedIPs = 10.0.0.1/32` sends only music-server traffic through the tunnel.
  Use `0.0.0.0/0` instead if you want to route *all* phone traffic through home.

## 5. Open the HTTP port to the tunnel only (Windows Firewall)

Allow inbound TCP on the music port, but scoped so it is reachable only from the
WireGuard subnet — not from your LAN or anywhere else. In an **Administrator**
PowerShell:

```powershell
New-NetFirewallRule `
  -DisplayName "Music Server (WireGuard only)" `
  -Direction Inbound `
  -Action Allow `
  -Protocol TCP `
  -LocalPort 8080 `
  -RemoteAddress 10.0.0.0/24
```

`-RemoteAddress 10.0.0.0/24` is the key line: only peers on the WireGuard subnet
may connect. (Binding the server to `MUSIC_HOST=10.0.0.1` already restricts it;
this rule is defence in depth.)

## 6. Build and install the server

**Easiest:** use the installer in [`../deploy/`](../deploy/). With the tunnel
active, from an Administrator PowerShell run
`.\install-windows.ps1 -MusicDir "D:\Music"`. It detects this tunnel, reads its
IP and subnet, sets the environment variables for you, scopes the firewall, and
installs the service ordered after the tunnel. The manual steps below are the
equivalent done by hand.

Build the binary (on the Windows box, or cross-compiled elsewhere — see the
README), placing `musicserver.exe` somewhere permanent, e.g. `C:\MusicServer\`.

Set machine-wide environment variables (absolute paths — a service has no notion
of "current folder"). Replace `10.0.0.1` with **your** tunnel's interface IP. In
an **Administrator** PowerShell:

```powershell
[Environment]::SetEnvironmentVariable("MUSIC_HOST",    "10.0.0.1",                       "Machine")
[Environment]::SetEnvironmentVariable("MUSIC_PORT",    "8080",                            "Machine")
[Environment]::SetEnvironmentVariable("MUSIC_DIR",     "C:\Users\You\Music",              "Machine")
[Environment]::SetEnvironmentVariable("MUSIC_DB_PATH", "C:\MusicServer\data\library.db",  "Machine")
```

Then install and start the service (Administrator console):

```bat
C:\MusicServer\musicserver.exe install
C:\MusicServer\musicserver.exe start
```

Because the server binds to the tunnel IP, make the service start after the
tunnel so the bind succeeds on boot (the installer does this automatically):

```powershell
sc.exe config MusicServer depend= WireGuardTunnel$home   :: use your tunnel name
```

The service auto-starts on boot and is configured to restart automatically if it
crashes. Use `stop` / `uninstall` to manage it. Logs go to the Windows
application event log / service output.

> Tip: if you change a `MUSIC_*` environment variable, restart the service
> (`musicserver.exe stop` then `start`) so it picks up the new value.

## 7. Test it

1. On the desktop, confirm it is up locally:
   `curl http://10.0.0.1:8080/status` → `{"status":"online"}`.
2. On the phone, activate the WireGuard tunnel.
3. In a phone browser, open `http://10.0.0.1:8080/status` — you should see the
   same JSON. Then try `http://10.0.0.1:8080/api/artists` and open a
   `http://10.0.0.1:8080/api/songs/1/stream` URL in a media player to confirm
   playback and seeking.
4. Open the **merdify** app. It calls `http://10.0.0.1:8080/api/` by default, so
   if `MUSIC_HOST=10.0.0.1` and the port is `8080` it just works; otherwise edit
   `baseUrl` in the app's `MusicViewModel.kt`.

When you add new music to `MUSIC_DIR`, either restart the service or call
`POST http://10.0.0.1:8080/api/scan` to pick it up without a restart.

> The library API lives under the **`/api/`** path (e.g.
> `http://10.0.0.1:8080/api/artists`). Only `/status` is at the root.

## Troubleshooting

- **No tunnel handshake:** check router port-forward for UDP 51820, the
  `Endpoint` address, and that both peers list each other's *public* keys.
- **Tunnel up but `/status` times out:** the firewall rule or `MUSIC_HOST` is
  wrong. Verify the server logs say `http server listening addr=10.0.0.1:8080`
  (not `:8080`, which means `MUSIC_HOST` was not set).
- **Works on Wi-Fi at home but not on mobile data:** your public IP/DDNS or
  router port-forward is the issue, not the server.
