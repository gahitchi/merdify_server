// Package database owns the SQLite connection and schema. It knows nothing
// about HTTP or music files: it only opens the database, applies the schema
// and hands back a *sql.DB for other packages to use.
package database

import (
	"database/sql"
	_ "embed"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	// Pure-Go SQLite driver (no CGO required). Registered under the name
	// "sqlite".
	_ "modernc.org/sqlite"
)

// migrations brings an older database created before these columns existed up
// to date. Columns are also present in schema.sql for fresh installs, so on a
// new database these ALTERs fail with "duplicate column name" and are ignored.
var migrations = []string{
	"ALTER TABLE albums ADD COLUMN year INTEGER NOT NULL DEFAULT 0",
	"ALTER TABLE songs ADD COLUMN track_number INTEGER NOT NULL DEFAULT 0",
	"ALTER TABLE songs ADD COLUMN play_count INTEGER NOT NULL DEFAULT 0",
}

//go:embed schema.sql
var schema string

// Open creates (if needed) and opens the SQLite database at path, applies the
// schema and returns a ready-to-use connection. The caller is responsible for
// closing the returned *sql.DB.
func Open(path string, logger *slog.Logger) (*sql.DB, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("create database directory: %w", err)
	}

	// _pragma options keep a single-user setup safe and snappy: foreign keys
	// enforced, WAL journal for concurrent reads, and a busy timeout so we
	// wait instead of failing on a momentarily locked file.
	dsn := path + "?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)"

	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}

	// Use exactly one connection. This is a single-user server, so there is no
	// throughput reason for a pool, and it removes a whole class of SQLite
	// problems: database/sql would otherwise open several connections on demand,
	// each re-applying the WAL/pragma setup, which can intermittently collide on
	// the database lock and surface as sporadic query failures. One connection
	// serialises every read and write cleanly.
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	db.SetConnMaxLifetime(0)

	if err := db.Ping(); err != nil {
		db.Close()
		return nil, fmt.Errorf("ping database: %w", err)
	}

	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("apply schema: %w", err)
	}

	if err := migrate(db); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate database: %w", err)
	}

	logger.Info("database ready", "path", path)
	return db, nil
}

// migrate applies additive column migrations, ignoring the error raised when a
// column already exists (which is the normal case for a fresh schema).
func migrate(db *sql.DB) error {
	for _, stmt := range migrations {
		if _, err := db.Exec(stmt); err != nil && !strings.Contains(err.Error(), "duplicate column name") {
			return err
		}
	}
	return nil
}
