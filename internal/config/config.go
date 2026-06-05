// Package config loads runtime configuration from environment variables and
// falls back to sane defaults so the server can run with zero configuration.
package config

import (
	"os"
	"strconv"
)

// Config holds every value the server needs to start.
type Config struct {
	// Host is the network address the HTTP server binds to. Empty means all
	// interfaces; set it to the WireGuard interface IP (e.g. "10.0.0.1") so the
	// API is only reachable through the VPN tunnel.
	Host string
	// Port is the TCP port the HTTP server listens on.
	Port int
	// MusicDir is the root folder that the scanner walks recursively.
	MusicDir string
	// DBPath is the path to the SQLite database file.
	DBPath string
}

// Environment variable names used by Load.
const (
	envHost     = "MUSIC_HOST"
	envPort     = "MUSIC_PORT"
	envMusicDir = "MUSIC_DIR"
	envDBPath   = "MUSIC_DB_PATH"
)

// Default values used when an environment variable is not set. They are
// relative to the working directory, which matches the project layout.
const (
	defaultHost     = "" // all interfaces
	defaultPort     = 8080
	defaultMusicDir = "./music"
	defaultDBPath   = "./data/library.db"
)

// Load reads configuration from the environment, applying defaults for any
// value that is missing. It never fails: an invalid port simply falls back to
// the default so the server can always start.
func Load() Config {
	return Config{
		Host:     getString(envHost, defaultHost),
		Port:     getInt(envPort, defaultPort),
		MusicDir: getString(envMusicDir, defaultMusicDir),
		DBPath:   getString(envDBPath, defaultDBPath),
	}
}

func getString(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func getInt(key string, fallback int) int {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return fallback
	}
	return n
}
