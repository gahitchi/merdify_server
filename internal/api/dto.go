package api

import (
	"net/http"
	"strconv"

	"musicserver/internal/library"
	"musicserver/internal/models"
)

// The DTO structs below mirror exactly what the merdify Android client expects
// (see model/Models.kt): camelCase field names, string ids, durations in
// milliseconds, and absolute URLs for streaming and cover art. Optional fields
// are pointers so they serialise to JSON null when absent.

type artistDTO struct {
	ID       string  `json:"id"`
	Name     string  `json:"name"`
	ImageURL *string `json:"imageUrl"`
}

type albumDTO struct {
	ID          string  `json:"id"`
	Title       string  `json:"title"`
	ArtistID    string  `json:"artistId"`
	ArtistName  string  `json:"artistName"`
	CoverArtURL *string `json:"coverArtUrl"`
	Year        *int    `json:"year"`
}

type songDTO struct {
	ID          string  `json:"id"`
	Title       string  `json:"title"`
	ArtistID    string  `json:"artistId"`
	ArtistName  string  `json:"artistName"`
	AlbumID     string  `json:"albumId"`
	AlbumTitle  string  `json:"albumTitle"`
	DurationMs  int64   `json:"durationMs"`
	TrackNumber int     `json:"trackNumber"`
	StreamURL   string  `json:"streamUrl"`
	CoverArtURL *string `json:"coverArtUrl"`
	PlayCount   int     `json:"playCount"`
}

// baseURL reconstructs the scheme+host the client connected on, so generated
// stream/cover URLs point back at the same address (e.g. the WireGuard IP)
// without any extra configuration.
func baseURL(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

func idStr(id int64) string { return strconv.FormatInt(id, 10) }

func toArtistDTO(a models.Artist) artistDTO {
	return artistDTO{ID: idStr(a.ID), Name: a.Name, ImageURL: nil}
}

func toAlbumDTO(base string, a library.AlbumDetail) albumDTO {
	dto := albumDTO{
		ID:         idStr(a.ID),
		Title:      a.Title,
		ArtistID:   idStr(a.ArtistID),
		ArtistName: a.ArtistName,
	}
	if a.CoverArtPath != "" {
		url := base + "/api/albums/" + idStr(a.ID) + "/cover"
		dto.CoverArtURL = &url
	}
	if a.Year > 0 {
		year := a.Year
		dto.Year = &year
	}
	return dto
}

func toSongDTO(base string, s library.SongDetail) songDTO {
	dto := songDTO{
		ID:          idStr(s.ID),
		Title:       s.Title,
		ArtistID:    idStr(s.ArtistID),
		ArtistName:  s.ArtistName,
		AlbumID:     idStr(s.AlbumID),
		AlbumTitle:  s.AlbumTitle,
		DurationMs:  int64(s.DurationSeconds) * 1000,
		TrackNumber: s.TrackNumber,
		StreamURL:   base + "/api/songs/" + idStr(s.ID) + "/stream",
		PlayCount:   s.PlayCount,
	}
	if s.AlbumCoverArtPath != "" {
		url := base + "/api/albums/" + idStr(s.AlbumID) + "/cover"
		dto.CoverArtURL = &url
	}
	return dto
}

func toSongDTOs(base string, songs []library.SongDetail) []songDTO {
	out := make([]songDTO, 0, len(songs))
	for _, s := range songs {
		out = append(out, toSongDTO(base, s))
	}
	return out
}

func toAlbumDTOs(base string, albums []library.AlbumDetail) []albumDTO {
	out := make([]albumDTO, 0, len(albums))
	for _, a := range albums {
		out = append(out, toAlbumDTO(base, a))
	}
	return out
}

func toArtistDTOs(artists []models.Artist) []artistDTO {
	out := make([]artistDTO, 0, len(artists))
	for _, a := range artists {
		out = append(out, toArtistDTO(a))
	}
	return out
}
