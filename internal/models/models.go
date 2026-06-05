// Package models holds the plain data structures shared across the
// application. These types map closely to the database tables and are also
// what the API serialises to JSON. Keeping them in one small package avoids
// import cycles between the database, library and api packages.
package models

// Artist is a performer that owns one or more albums.
type Artist struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// Album belongs to a single artist and groups songs together. Year is 0 when
// unknown.
type Album struct {
	ID           int64  `json:"id"`
	Title        string `json:"title"`
	ArtistID     int64  `json:"artist_id"`
	CoverArtPath string `json:"cover_art_path"`
	Year         int    `json:"year"`
}

// Song is a single audio file on disk together with its metadata. TrackNumber
// is 0 when unknown; PlayCount is maintained by the API.
type Song struct {
	ID              int64  `json:"id"`
	Title           string `json:"title"`
	ArtistID        int64  `json:"artist_id"`
	AlbumID         int64  `json:"album_id"`
	DurationSeconds int    `json:"duration_seconds"`
	TrackNumber     int    `json:"track_number"`
	PlayCount       int    `json:"play_count"`
	FilePath        string `json:"file_path"`
}
