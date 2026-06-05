// Package api exposes the HTTP/JSON interface to the music library, shaped to
// match the merdify Android client. It talks to the library for data and to the
// media service for streaming; it never runs SQL or opens files itself.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"musicserver/internal/library"
	"musicserver/internal/media"
	"musicserver/internal/scanner"
)

// Server holds the dependencies shared by every handler.
type Server struct {
	lib      *library.Library
	media    *media.Service
	scanner  *scanner.Scanner
	musicDir string
	logger   *slog.Logger
}

// New creates an api.Server backed by the given collaborators. musicDir is the
// directory passed to the scanner when a re-scan is requested.
func New(lib *library.Library, mediaSvc *media.Service, sc *scanner.Scanner, musicDir string, logger *slog.Logger) *Server {
	return &Server{
		lib:      lib,
		media:    mediaSvc,
		scanner:  sc,
		musicDir: musicDir,
		logger:   logger,
	}
}

// mostPlayedLimit caps how many songs the most-played endpoint returns.
const mostPlayedLimit = 50

// Routes builds the HTTP handler with every endpoint registered. Go 1.22+
// pattern routing lets us match method and path without a third-party router.
// The library API lives under /api to match the merdify Android client; /status
// stays at the root for health checks.
func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /status", s.handleStatus)

	mux.HandleFunc("GET /api/artists", s.handleArtists)
	mux.HandleFunc("GET /api/artists/{id}/albums", s.handleArtistAlbums)
	mux.HandleFunc("GET /api/albums/{id}/songs", s.handleAlbumSongs)
	mux.HandleFunc("GET /api/songs/most-played", s.handleMostPlayed)
	mux.HandleFunc("POST /api/songs/{id}/play", s.handlePlay)
	mux.HandleFunc("GET /api/songs/{id}/stream", s.handleStream)
	mux.HandleFunc("GET /api/albums/{id}/cover", s.handleCover)
	mux.HandleFunc("POST /api/scan", s.handleScan)

	return s.logRequests(mux)
}

// handleStatus reports that the server is up.
func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "online"})
}

// handleArtists returns every artist.
func (s *Server) handleArtists(w http.ResponseWriter, r *http.Request) {
	artists, err := s.lib.Artists(r.Context())
	if err != nil {
		s.serverError(w, "list artists", err)
		return
	}
	writeJSON(w, http.StatusOK, toArtistDTOs(artists))
}

// handleArtistAlbums returns the albums belonging to one artist.
func (s *Server) handleArtistAlbums(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r, "artist id")
	if !ok {
		return
	}
	albums, err := s.lib.ArtistAlbums(r.Context(), id)
	if err != nil {
		s.serverError(w, "list artist albums", err)
		return
	}
	writeJSON(w, http.StatusOK, toAlbumDTOs(baseURL(r), albums))
}

// handleAlbumSongs returns the songs belonging to one album.
func (s *Server) handleAlbumSongs(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r, "album id")
	if !ok {
		return
	}
	songs, err := s.lib.AlbumSongs(r.Context(), id)
	if err != nil {
		s.serverError(w, "list album songs", err)
		return
	}
	writeJSON(w, http.StatusOK, toSongDTOs(baseURL(r), songs))
}

// handleMostPlayed returns the most-played songs, highest count first.
func (s *Server) handleMostPlayed(w http.ResponseWriter, r *http.Request) {
	songs, err := s.lib.MostPlayedSongs(r.Context(), mostPlayedLimit)
	if err != nil {
		s.serverError(w, "list most played", err)
		return
	}
	writeJSON(w, http.StatusOK, toSongDTOs(baseURL(r), songs))
}

// handlePlay increments a song's play count.
func (s *Server) handlePlay(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r, "song id")
	if !ok {
		return
	}
	err := s.lib.IncrementPlayCount(r.Context(), id)
	if errors.Is(err, library.ErrNotFound) {
		writeError(w, http.StatusNotFound, "song not found")
		return
	}
	if err != nil {
		s.serverError(w, "increment play count", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleStream serves the raw audio bytes for a song. http.ServeContent adds
// Accept-Ranges and answers Range requests with 206 Partial Content, which is
// what lets the Android player seek and buffer progressively.
func (s *Server) handleStream(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r, "song id")
	if !ok {
		return
	}

	file, err := s.media.OpenSong(r.Context(), id)
	if err != nil {
		s.serveMediaError(w, "stream song", err)
		return
	}
	defer file.Content.Close()

	w.Header().Set("Content-Type", file.ContentType)
	http.ServeContent(w, r, "", file.ModTime, file.Content)
}

// handleCover serves an album's cover image, if one was found during scanning.
func (s *Server) handleCover(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r, "album id")
	if !ok {
		return
	}

	file, err := s.media.OpenCover(r.Context(), id)
	if err != nil {
		s.serveMediaError(w, "serve cover", err)
		return
	}
	defer file.Content.Close()

	w.Header().Set("Content-Type", file.ContentType)
	http.ServeContent(w, r, "", file.ModTime, file.Content)
}

// handleScan triggers a library re-scan in the background. It returns
// immediately so a large library does not block the request.
func (s *Server) handleScan(w http.ResponseWriter, r *http.Request) {
	if s.scanner.Running() {
		writeError(w, http.StatusConflict, "scan already in progress")
		return
	}
	go func() {
		// Detached from the request context so the scan is not cancelled when
		// the client disconnects.
		if _, err := s.scanner.Scan(context.Background(), s.musicDir); err != nil &&
			!errors.Is(err, scanner.ErrScanInProgress) {
			s.logger.Error("rescan failed", "error", err)
		}
	}()
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "scan started"})
}

// parseID reads the {id} path value as an int64, writing a 400 response and
// returning ok=false when it is not a valid integer.
func parseID(w http.ResponseWriter, r *http.Request, name string) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, name+" must be an integer")
		return 0, false
	}
	return id, true
}

// serveMediaError maps media/library errors to the right HTTP status. A missing
// record or missing file is a 404; anything else is a logged 500.
func (s *Server) serveMediaError(w http.ResponseWriter, op string, err error) {
	if errors.Is(err, library.ErrNotFound) || errors.Is(err, media.ErrFileMissing) {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	s.serverError(w, op, err)
}

// serverError logs the underlying error and returns a generic 500 so internal
// details never leak to the client.
func (s *Server) serverError(w http.ResponseWriter, op string, err error) {
	s.logger.Error("request failed", "op", op, "error", err)
	writeError(w, http.StatusInternalServerError, "internal server error")
}

// logRequests is a small middleware that logs method, path, status and latency.
func (s *Server) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		s.logger.Info("request",
			"method", r.Method,
			"path", r.URL.Path,
			"status", rec.status,
			"duration_ms", time.Since(start).Milliseconds(),
		)
	})
}

// statusRecorder captures the response status code for logging.
type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

// writeJSON serialises v as JSON with the given status code.
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	// At this point the status is already sent; an encode error can only be
	// logged by the caller's logger, which it cannot reach here, so we ignore
	// it intentionally (the connection will simply be cut short).
	_ = json.NewEncoder(w).Encode(v)
}

// writeError sends a JSON error body: {"error": "..."}.
func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}
