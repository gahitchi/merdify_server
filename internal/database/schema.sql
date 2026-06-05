-- Schema for the music library. Executed on every startup; all statements are
-- idempotent so it is safe to run repeatedly.

CREATE TABLE IF NOT EXISTS artists (
    id   INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL UNIQUE
);

CREATE TABLE IF NOT EXISTS albums (
    id             INTEGER PRIMARY KEY AUTOINCREMENT,
    title          TEXT NOT NULL,
    artist_id      INTEGER NOT NULL REFERENCES artists(id) ON DELETE CASCADE,
    cover_art_path TEXT NOT NULL DEFAULT '',
    year           INTEGER NOT NULL DEFAULT 0,
    UNIQUE (title, artist_id)
);

CREATE TABLE IF NOT EXISTS songs (
    id               INTEGER PRIMARY KEY AUTOINCREMENT,
    title            TEXT NOT NULL,
    artist_id        INTEGER NOT NULL REFERENCES artists(id) ON DELETE CASCADE,
    album_id         INTEGER NOT NULL REFERENCES albums(id) ON DELETE CASCADE,
    duration_seconds INTEGER NOT NULL DEFAULT 0,
    track_number     INTEGER NOT NULL DEFAULT 0,
    play_count       INTEGER NOT NULL DEFAULT 0,
    file_path        TEXT NOT NULL UNIQUE
);

CREATE INDEX IF NOT EXISTS idx_albums_artist ON albums (artist_id);
CREATE INDEX IF NOT EXISTS idx_songs_artist ON songs (artist_id);
CREATE INDEX IF NOT EXISTS idx_songs_album  ON songs (album_id);
