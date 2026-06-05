// Package scanner walks the music directory, extracts metadata from audio
// files and stores the results through the library. It never serves HTTP and
// it is the only package that reads music files from disk.
package scanner

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"

	"github.com/dhowden/tag"

	"musicserver/internal/library"
)

// ErrScanInProgress is returned by Scan when another scan is already running.
// Only one scan may run at a time so the music directory is walked once.
var ErrScanInProgress = errors.New("scan already in progress")

// supportedExtensions are the audio formats the scanner recognises.
var supportedExtensions = map[string]bool{
	".mp3":  true,
	".flac": true,
}

// commonCoverNames are filenames treated as album cover art when found next to
// audio files.
var commonCoverNames = []string{"cover.jpg", "cover.png", "folder.jpg", "folder.png"}

// Scanner discovers audio files and persists them via the library.
type Scanner struct {
	lib     *library.Library
	logger  *slog.Logger
	running atomic.Bool // guards against concurrent scans
}

// New creates a Scanner that stores tracks through lib.
func New(lib *library.Library, logger *slog.Logger) *Scanner {
	return &Scanner{lib: lib, logger: logger}
}

// Running reports whether a scan is currently in progress. It is a best-effort
// hint for callers that want to reject a duplicate request early; Scan itself
// is the authoritative guard.
func (s *Scanner) Running() bool {
	return s.running.Load()
}

// Result summarises a completed scan.
type Result struct {
	Scanned int // audio files seen
	Saved   int // tracks written to the database
	Failed  int // files that could not be stored
}

// Scan walks root recursively and stores every supported audio file it finds.
// Errors on individual files are logged and counted, not returned, so one bad
// file never aborts the whole scan.
func (s *Scanner) Scan(ctx context.Context, root string) (Result, error) {
	// Claim the single scan slot; release it when we're done.
	if !s.running.CompareAndSwap(false, true) {
		return Result{}, ErrScanInProgress
	}
	defer s.running.Store(false)

	var result Result

	s.logger.Info("scan started", "dir", root)

	walkErr := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			s.logger.Warn("skip unreadable path", "path", path, "error", err)
			return nil // keep going
		}
		if d.IsDir() || !supportedExtensions[strings.ToLower(extension(path))] {
			return nil
		}

		result.Scanned++

		track, err := s.readTrack(path)
		if err != nil {
			result.Failed++
			s.logger.Warn("skip file", "path", path, "error", err)
			return nil
		}

		if err := s.lib.SaveTrack(ctx, track); err != nil {
			result.Failed++
			s.logger.Warn("store failed", "path", path, "error", err)
			return nil
		}

		result.Saved++
		return nil
	})

	if walkErr != nil {
		return result, fmt.Errorf("walk %q: %w", root, walkErr)
	}

	s.logger.Info("scan finished",
		"dir", root,
		"scanned", result.Scanned,
		"saved", result.Saved,
		"failed", result.Failed,
	)
	return result, nil
}

// readTrack opens a single audio file and builds a library.Track from its
// metadata, falling back to filesystem-derived values where tags are missing.
func (s *Scanner) readTrack(path string) (library.Track, error) {
	f, err := os.Open(path)
	if err != nil {
		return library.Track{}, fmt.Errorf("open: %w", err)
	}
	defer f.Close()

	track := library.Track{
		FilePath:        path,
		DurationSeconds: durationSeconds(path),
		CoverArtPath:    findCover(path),
	}

	meta, err := tag.ReadFrom(f)
	if err != nil {
		// No readable tags: derive everything from the filesystem layout.
		track.Artist = fallbackArtist(path)
		track.Album = fallbackAlbum(path)
		track.Title = fallbackTitle(path)
		return track, nil
	}

	track.Artist = firstNonEmpty(meta.Artist(), fallbackArtist(path))
	track.Album = firstNonEmpty(meta.Album(), fallbackAlbum(path))
	track.Title = firstNonEmpty(meta.Title(), fallbackTitle(path))
	trackNumber, _ := meta.Track() // (number, total) – we only want the number
	track.TrackNumber = trackNumber
	track.Year = meta.Year()
	return track, nil
}

// findCover looks for a well-known cover image in the file's directory.
// Returns an empty string when none is present.
func findCover(path string) string {
	dir := filepath.Dir(path)
	for _, name := range commonCoverNames {
		candidate := filepath.Join(dir, name)
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate
		}
	}
	return ""
}

// --- filesystem fallbacks -------------------------------------------------
//
// Layout assumed: <root>/<artist>/<album>/<title>.<ext>

// fallbackTitle uses the filename without its extension.
func fallbackTitle(path string) string {
	base := filepath.Base(path)
	return strings.TrimSuffix(base, extension(base))
}

// fallbackAlbum uses the parent folder name.
func fallbackAlbum(path string) string {
	album := filepath.Base(filepath.Dir(path))
	if album == "." || album == string(filepath.Separator) || album == "" {
		return "Unknown Album"
	}
	return album
}

// fallbackArtist uses the grandparent folder name.
func fallbackArtist(path string) string {
	artist := filepath.Base(filepath.Dir(filepath.Dir(path)))
	if artist == "." || artist == string(filepath.Separator) || artist == "" {
		return "Unknown Artist"
	}
	return artist
}

// extension returns the lower-cased file extension including the dot.
func extension(path string) string {
	return strings.ToLower(filepath.Ext(path))
}

// firstNonEmpty returns a if it is non-empty after trimming, otherwise b.
func firstNonEmpty(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}
