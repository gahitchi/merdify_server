// Package media resolves library records to the actual files on disk and opens
// them for the API to stream. Together with the scanner it is the only place
// that touches audio and image files; the api package serves the returned
// reader but never opens a path itself.
package media

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"musicserver/internal/library"
)

// ErrFileMissing means the database row exists but the file it points at is no
// longer on disk (e.g. the music folder changed without a re-scan). It is kept
// distinct from library.ErrNotFound so the API can still answer 404 but the
// cause is clear in logs.
var ErrFileMissing = errors.New("file missing on disk")

// Service opens media files referenced by the library.
type Service struct {
	lib *library.Library
}

// New wires a Service to the library it reads paths from.
func New(lib *library.Library) *Service {
	return &Service{lib: lib}
}

// File is an opened media file ready to be served. The caller must Close it.
type File struct {
	Content     *os.File // an io.ReadSeeker, so http.ServeContent supports ranges
	ContentType string
	ModTime     time.Time
}

// OpenSong opens the audio file for the given song id. It returns
// library.ErrNotFound if the song does not exist and ErrFileMissing if the row
// exists but the file cannot be opened.
func (s *Service) OpenSong(ctx context.Context, id int64) (File, error) {
	song, err := s.lib.Song(ctx, id)
	if err != nil {
		return File{}, err // includes library.ErrNotFound
	}
	return openPath(song.FilePath)
}

// OpenCover opens the cover-art image for the given album id. It returns
// library.ErrNotFound if the album does not exist or has no cover, and
// ErrFileMissing if the recorded cover file cannot be opened.
func (s *Service) OpenCover(ctx context.Context, albumID int64) (File, error) {
	album, err := s.lib.Album(ctx, albumID)
	if err != nil {
		return File{}, err // includes library.ErrNotFound
	}
	if strings.TrimSpace(album.CoverArtPath) == "" {
		return File{}, library.ErrNotFound
	}
	return openPath(album.CoverArtPath)
}

// openPath opens path and builds a File, mapping a missing file to
// ErrFileMissing.
func openPath(path string) (File, error) {
	f, err := os.Open(path)
	if err != nil {
		return File{}, fmt.Errorf("open %q: %w", path, errors.Join(ErrFileMissing, err))
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return File{}, fmt.Errorf("stat %q: %w", path, errors.Join(ErrFileMissing, err))
	}
	return File{
		Content:     f,
		ContentType: contentType(path),
		ModTime:     info.ModTime(),
	}, nil
}

// contentType maps a file extension to its MIME type, defaulting to a generic
// binary type so the client still receives the bytes.
func contentType(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".mp3":
		return "audio/mpeg"
	case ".flac":
		return "audio/flac"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".png":
		return "image/png"
	default:
		return "application/octet-stream"
	}
}
