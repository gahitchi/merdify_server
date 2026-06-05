// Package library is the single gateway to the music data stored in SQLite.
// The API layer uses it to read artists, albums and songs; the scanner uses it
// to store the tracks it discovers. Centralising every query here keeps SQL
// out of the rest of the codebase.
package library

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"musicserver/internal/models"
)

// ErrNotFound is returned when a requested record does not exist.
var ErrNotFound = errors.New("not found")

// Library provides read and write access to the music database.
type Library struct {
	db *sql.DB
}

// New wires a Library to an open database connection.
func New(db *sql.DB) *Library {
	return &Library{db: db}
}

// Artists returns every artist ordered by name.
func (l *Library) Artists(ctx context.Context) ([]models.Artist, error) {
	rows, err := l.db.QueryContext(ctx, `SELECT id, name FROM artists ORDER BY name`)
	if err != nil {
		return nil, fmt.Errorf("query artists: %w", err)
	}
	defer rows.Close()

	artists := []models.Artist{}
	for rows.Next() {
		var a models.Artist
		if err := rows.Scan(&a.ID, &a.Name); err != nil {
			return nil, fmt.Errorf("scan artist: %w", err)
		}
		artists = append(artists, a)
	}
	return artists, rows.Err()
}

// SongDetail is a song enriched with the denormalised artist/album names (and
// the album's cover path) that the client needs but the songs table does not
// store directly.
type SongDetail struct {
	models.Song
	ArtistName        string
	AlbumTitle        string
	AlbumCoverArtPath string
}

// AlbumDetail is an album enriched with its artist's name.
type AlbumDetail struct {
	models.Album
	ArtistName string
}

// songDetailColumns / scanSongDetail keep the SELECT list and the Scan in sync
// for every query that returns a SongDetail.
const songDetailColumns = `
	s.id, s.title, s.artist_id, s.album_id, s.duration_seconds, s.track_number, s.play_count, s.file_path,
	ar.name AS artist_name, al.title AS album_title, al.cover_art_path AS album_cover`

func scanSongDetail(rows *sql.Rows) (SongDetail, error) {
	var d SongDetail
	err := rows.Scan(&d.ID, &d.Title, &d.ArtistID, &d.AlbumID, &d.DurationSeconds,
		&d.TrackNumber, &d.PlayCount, &d.FilePath,
		&d.ArtistName, &d.AlbumTitle, &d.AlbumCoverArtPath)
	return d, err
}

// ArtistAlbums returns the albums of one artist, ordered by year then title.
func (l *Library) ArtistAlbums(ctx context.Context, artistID int64) ([]AlbumDetail, error) {
	rows, err := l.db.QueryContext(ctx,
		`SELECT al.id, al.title, al.artist_id, al.cover_art_path, al.year, ar.name
		 FROM albums al
		 JOIN artists ar ON ar.id = al.artist_id
		 WHERE al.artist_id = ?
		 ORDER BY al.year, al.title`, artistID)
	if err != nil {
		return nil, fmt.Errorf("query artist albums: %w", err)
	}
	defer rows.Close()

	albums := []AlbumDetail{}
	for rows.Next() {
		var a AlbumDetail
		if err := rows.Scan(&a.ID, &a.Title, &a.ArtistID, &a.CoverArtPath, &a.Year, &a.ArtistName); err != nil {
			return nil, fmt.Errorf("scan album detail: %w", err)
		}
		albums = append(albums, a)
	}
	return albums, rows.Err()
}

// AlbumSongs returns the songs of one album, ordered by track number then title.
func (l *Library) AlbumSongs(ctx context.Context, albumID int64) ([]SongDetail, error) {
	rows, err := l.db.QueryContext(ctx,
		`SELECT `+songDetailColumns+`
		 FROM songs s
		 JOIN artists ar ON ar.id = s.artist_id
		 JOIN albums  al ON al.id = s.album_id
		 WHERE s.album_id = ?
		 ORDER BY s.track_number, s.title`, albumID)
	if err != nil {
		return nil, fmt.Errorf("query album songs: %w", err)
	}
	defer rows.Close()

	return collectSongDetails(rows)
}

// MostPlayedSongs returns up to limit songs ordered by play count (descending).
func (l *Library) MostPlayedSongs(ctx context.Context, limit int) ([]SongDetail, error) {
	rows, err := l.db.QueryContext(ctx,
		`SELECT `+songDetailColumns+`
		 FROM songs s
		 JOIN artists ar ON ar.id = s.artist_id
		 JOIN albums  al ON al.id = s.album_id
		 ORDER BY s.play_count DESC, s.title
		 LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("query most played: %w", err)
	}
	defer rows.Close()

	return collectSongDetails(rows)
}

func collectSongDetails(rows *sql.Rows) ([]SongDetail, error) {
	songs := []SongDetail{}
	for rows.Next() {
		d, err := scanSongDetail(rows)
		if err != nil {
			return nil, fmt.Errorf("scan song detail: %w", err)
		}
		songs = append(songs, d)
	}
	return songs, rows.Err()
}

// IncrementPlayCount adds one to a song's play count, returning ErrNotFound if
// the song does not exist.
func (l *Library) IncrementPlayCount(ctx context.Context, id int64) error {
	res, err := l.db.ExecContext(ctx,
		`UPDATE songs SET play_count = play_count + 1 WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("increment play count for song %d: %w", id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("rows affected: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// Album returns a single album by its id, or ErrNotFound if it does not exist.
func (l *Library) Album(ctx context.Context, id int64) (models.Album, error) {
	var a models.Album
	err := l.db.QueryRowContext(ctx,
		`SELECT id, title, artist_id, cover_art_path FROM albums WHERE id = ?`, id).
		Scan(&a.ID, &a.Title, &a.ArtistID, &a.CoverArtPath)
	if errors.Is(err, sql.ErrNoRows) {
		return models.Album{}, ErrNotFound
	}
	if err != nil {
		return models.Album{}, fmt.Errorf("query album %d: %w", id, err)
	}
	return a, nil
}

// Song returns a single song by its id, or ErrNotFound if it does not exist.
func (l *Library) Song(ctx context.Context, id int64) (models.Song, error) {
	var s models.Song
	err := l.db.QueryRowContext(ctx,
		`SELECT id, title, artist_id, album_id, duration_seconds, file_path
		 FROM songs WHERE id = ?`, id).
		Scan(&s.ID, &s.Title, &s.ArtistID, &s.AlbumID, &s.DurationSeconds, &s.FilePath)
	if errors.Is(err, sql.ErrNoRows) {
		return models.Song{}, ErrNotFound
	}
	if err != nil {
		return models.Song{}, fmt.Errorf("query song %d: %w", id, err)
	}
	return s, nil
}

// Track is the unit the scanner hands to the library to be stored. It carries
// human-readable names; the library resolves them to artist/album rows.
type Track struct {
	Artist          string
	Album           string
	Title           string
	DurationSeconds int
	TrackNumber     int
	Year            int
	FilePath        string
	CoverArtPath    string
}

// SaveTrack inserts or updates a single track and the artist/album it belongs
// to. It is safe to call repeatedly for the same file (re-scans) thanks to the
// UNIQUE constraints in the schema. Everything runs in one transaction so a
// failure never leaves a half-written track behind.
func (l *Library) SaveTrack(ctx context.Context, t Track) error {
	tx, err := l.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback() // no-op once committed

	artistID, err := upsertArtist(ctx, tx, t.Artist)
	if err != nil {
		return err
	}

	albumID, err := upsertAlbum(ctx, tx, t.Album, artistID, t.CoverArtPath, t.Year)
	if err != nil {
		return err
	}

	if err := upsertSong(ctx, tx, t, artistID, albumID); err != nil {
		return err
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit track %q: %w", t.FilePath, err)
	}
	return nil
}

func upsertArtist(ctx context.Context, tx *sql.Tx, name string) (int64, error) {
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO artists (name) VALUES (?) ON CONFLICT(name) DO NOTHING`, name); err != nil {
		return 0, fmt.Errorf("insert artist %q: %w", name, err)
	}
	var id int64
	if err := tx.QueryRowContext(ctx,
		`SELECT id FROM artists WHERE name = ?`, name).Scan(&id); err != nil {
		return 0, fmt.Errorf("select artist %q: %w", name, err)
	}
	return id, nil
}

func upsertAlbum(ctx context.Context, tx *sql.Tx, title string, artistID int64, cover string, year int) (int64, error) {
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO albums (title, artist_id, cover_art_path, year) VALUES (?, ?, ?, ?)
		 ON CONFLICT(title, artist_id) DO UPDATE SET
		     cover_art_path = CASE
		         WHEN excluded.cover_art_path <> '' THEN excluded.cover_art_path
		         ELSE albums.cover_art_path
		     END,
		     year = CASE
		         WHEN excluded.year > 0 THEN excluded.year
		         ELSE albums.year
		     END`,
		title, artistID, cover, year); err != nil {
		return 0, fmt.Errorf("insert album %q: %w", title, err)
	}
	var id int64
	if err := tx.QueryRowContext(ctx,
		`SELECT id FROM albums WHERE title = ? AND artist_id = ?`, title, artistID).Scan(&id); err != nil {
		return 0, fmt.Errorf("select album %q: %w", title, err)
	}
	return id, nil
}

func upsertSong(ctx context.Context, tx *sql.Tx, t Track, artistID, albumID int64) error {
	// play_count is deliberately left out of the UPDATE so re-scans never reset
	// a song's listening history.
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO songs (title, artist_id, album_id, duration_seconds, track_number, file_path)
		 VALUES (?, ?, ?, ?, ?, ?)
		 ON CONFLICT(file_path) DO UPDATE SET
		     title            = excluded.title,
		     artist_id        = excluded.artist_id,
		     album_id         = excluded.album_id,
		     duration_seconds = excluded.duration_seconds,
		     track_number     = excluded.track_number`,
		t.Title, artistID, albumID, t.DurationSeconds, t.TrackNumber, t.FilePath); err != nil {
		return fmt.Errorf("insert song %q: %w", t.FilePath, err)
	}
	return nil
}
