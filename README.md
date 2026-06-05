# Music Server

A small, self-hosted music streaming backend for a **single user**.

- Backend: Go (standard library where possible)
- Database: SQLite (pure-Go driver, no CGO)
- API: HTTP + JSON
- Intended setup: runs on a Windows desktop PC, reached from an Android phone
  over a WireGuard tunnel

It scans your music, stores the library in SQLite, exposes a browse API that
matches the [merdify](https://github.com/gahitchi/merdify) Android client,
**streams audio with seek support**, and tracks **play counts**. It can run as a
**Windows service**.

For the full networking and Windows deployment guide see
[`docs/wireguard-windows.md`](docs/wireguard-windows.md).

## Project structure

```
server/
├── cmd/
│   └── server/
│       ├── main.go            # cross-platform entry + app logic (Run)
│       ├── service_windows.go # Windows service install/run (build-tagged)
│       └── service_other.go   # non-Windows foreground run (build-tagged)
├── internal/
│   ├── api/                   # HTTP handlers + router (JSON + media streaming)
│   ├── config/                # environment-based configuration
│   ├── database/              # SQLite connection + schema
│   ├── scanner/               # walks music dir, reads metadata, stores tracks
│   ├── media/                 # opens audio/cover files for streaming
│   ├── library/               # the only place that runs SQL queries
│   └── models/                # shared Artist/Album/Song structs
├── data/
│   └── library.db             # SQLite database (created on first run)
├── music/                     # your audio files live here
├── docs/
├── go.mod
└── README.md
```

### Design rules

- The **api** package never writes SQL and never opens files itself. To stream,
  it asks the **media** package for an opened file and copies it to the
  response, so file handling still lives outside the API.
- The **scanner** and **media** packages are the only ones that touch files on
  disk; the scanner never serves HTTP.
- The **database** package only manages the connection and schema.
- The **library** package is the single gateway to the data; all queries live
  there.

## Requirements

- Go 1.23 or newer

No C compiler is needed: the SQLite driver is pure Go.

## How to run

From the `server/` directory:

```bash
# 1. download dependencies (first time only)
go mod download

# 2. put some music in ./music (any folder layout works)

# 3. run
go run ./cmd/server
```

Or build a binary:

```bash
go build -o musicserver ./cmd/server
./musicserver          # "run" is the default command
```

On startup the server will:

1. Open (and create if needed) the SQLite database.
2. Start the HTTP server.
3. Scan the music directory in the background and populate the library.

A re-scan happens every time the server starts, and can also be triggered at any
time with `POST /scan`. Re-scanning is safe: existing tracks are updated in
place rather than duplicated, and only one scan runs at a time.

### Building for Windows

The whole project is pure Go, so you can cross-compile the Windows `.exe` from
any machine:

```bash
GOOS=windows GOARCH=amd64 go build -o musicserver.exe ./cmd/server
```

### Running as a Windows service

`musicserver.exe` is also a Windows service binary. The easiest path is the
one-shot installer in [`deploy/`](deploy/) — from an **Administrator**
PowerShell:

```powershell
cd deploy
.\install-windows.ps1 -MusicDir "D:\Music"
```

It copies the binary, sets the machine environment variables, opens the firewall
to the WireGuard subnet, and installs + starts the service. See
[`deploy/README.md`](deploy/README.md) for options and
[`docs/wireguard-windows.md`](docs/wireguard-windows.md) for the tunnel setup.

To manage the service by hand instead:

```bat
musicserver.exe install     :: register the service (auto-start + restart-on-crash)
musicserver.exe start       :: start it
musicserver.exe stop        :: stop it
musicserver.exe uninstall   :: remove it
```

A service does not inherit your shell's working directory or variables, so set
**absolute** paths as *machine* environment variables before starting it:
`MUSIC_DIR`, `MUSIC_DB_PATH`, and `MUSIC_HOST` (your WireGuard IP).

## Environment variables

All configuration is optional and has sane defaults.

| Variable        | Default            | Description                                              |
| --------------- | ------------------ | -------------------------------------------------------- |
| `MUSIC_HOST`    | _(all interfaces)_ | Address to bind to. Set to your WireGuard IP to restrict access to the VPN. |
| `MUSIC_PORT`    | `8080`             | TCP port the HTTP server listens on.                     |
| `MUSIC_DIR`     | `./music`          | Root folder scanned for audio files.                     |
| `MUSIC_DB_PATH` | `./data/library.db`| Path to the SQLite database file.                        |

When `MUSIC_HOST` is unset the server listens on every interface and logs a
warning. For the real deployment set it to the WireGuard address so the API is
reachable **only through the tunnel**.

Example:

```bash
MUSIC_HOST=10.0.0.1 MUSIC_PORT=8080 MUSIC_DIR=/srv/music MUSIC_DB_PATH=/srv/library.db go run ./cmd/server
```

## Supported audio formats

- `.mp3`
- `.flac`

Metadata (artist, album, title) is read from the file's tags. Duration is
computed from the audio stream. When tags are missing, the scanner falls back
to the folder layout:

```
<music_dir>/<artist>/<album>/<title>.<ext>
```

If an album folder contains `cover.jpg`, `cover.png`, `folder.jpg` or
`folder.png`, its path is stored as the album cover art.

## API

The library API is served under `/api` and is shaped to match the
[merdify](https://github.com/gahitchi/merdify) Android client: JSON is
**camelCase**, ids are **strings**, durations are in **milliseconds**, and each
song/album carries absolute `streamUrl`/`coverArtUrl` values (built from the
address the client connected on). `/status` stays at the root for health checks.
Errors use the shape `{"error": "message"}`.

### `GET /status`

Health check → `{ "status": "online" }`.

### `GET /api/artists`

All artists.

```json
[{ "id": "1", "name": "Pink Floyd", "imageUrl": null }]
```

### `GET /api/artists/{id}/albums`

Albums of one artist.

```json
[{
  "id": "1", "title": "The Dark Side of the Moon",
  "artistId": "1", "artistName": "Pink Floyd",
  "coverArtUrl": "http://10.0.0.1:8080/api/albums/1/cover",
  "year": 1973
}]
```

`coverArtUrl` is `null` when the album has no cover; `year` is `null` when
unknown.

### `GET /api/albums/{id}/songs`

Songs of one album, ordered by track number.

```json
[{
  "id": "1", "title": "Speak to Me",
  "artistId": "1", "artistName": "Pink Floyd",
  "albumId": "1", "albumTitle": "The Dark Side of the Moon",
  "durationMs": 67000, "trackNumber": 1,
  "streamUrl": "http://10.0.0.1:8080/api/songs/1/stream",
  "coverArtUrl": "http://10.0.0.1:8080/api/albums/1/cover",
  "playCount": 0
}]
```

### `GET /api/songs/most-played`

Up to 50 songs ordered by play count (descending). Same song shape as above.

### `POST /api/songs/{id}/play`

Increments a song's play count.

- `204 No Content` on success
- `400` for a non-integer id; `404` if no song has that id

### `GET /api/songs/{id}/stream`

Streams the raw audio bytes (this is what `streamUrl` points to). Supports HTTP
`Range`, so a player can seek and buffer progressively:

- `200` with the full file, or `206 Partial Content` for a `Range` request
- `Accept-Ranges: bytes` and the correct `Content-Type` (`audio/mpeg`, `audio/flac`)
- `400` for a non-integer id; `404` if the song or its file is missing

### `GET /api/albums/{id}/cover`

Returns the album cover image (this is what `coverArtUrl` points to).

- `200` with the image (`image/jpeg` or `image/png`)
- `404` if the album has no cover or the file is missing

### `POST /api/scan`

Triggers a background re-scan of the music directory.

- `202 Accepted` when a scan is started
- `409 Conflict` if a scan is already running

Play counts survive re-scans: only metadata is refreshed, never `play_count`.

## Database schema

```
artists(id, name)
albums (id, title, artist_id -> artists.id, cover_art_path, year)
songs  (id, title, artist_id -> artists.id, album_id -> albums.id,
        duration_seconds, track_number, play_count, file_path)
```

- An **artist** has many **albums**.
- An **album** has many **songs**.
- `file_path` is unique, so re-scanning updates a track instead of duplicating
  it. An existing database is migrated automatically (the `year`,
  `track_number` and `play_count` columns are added if missing).

## Client

The companion Android app is [merdify](https://github.com/gahitchi/merdify)
(Jetpack Compose + Media3). It targets `http://10.0.0.1:8080/api/` by default;
match that with `MUSIC_HOST=10.0.0.1` and port `8080`, or edit `baseUrl` in the
app's `MusicViewModel.kt`.

## Roadmap (not in this phase)

- Richer listening statistics (history, recently played)
- Playlists / queues

The schema and package boundaries are already shaped to make these additions
straightforward.
