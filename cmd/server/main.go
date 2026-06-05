// Command server is the entry point for the self-hosted music backend. It
// wires the config, database, library, scanner, media and API together and
// starts the HTTP server.
//
// Usage:
//
//	server [run]        start the server (default)
//	server install      install as a Windows service (Windows only)
//	server uninstall    remove the Windows service (Windows only)
//	server start|stop   start/stop the installed Windows service (Windows only)
//
// On Linux/macOS only "run" is meaningful; the service commands are Windows
// specific and implemented in service_windows.go.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strconv"
	"time"

	"musicserver/internal/api"
	"musicserver/internal/config"
	"musicserver/internal/database"
	"musicserver/internal/library"
	"musicserver/internal/media"
	"musicserver/internal/scanner"
)

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))

	cmd := "run"
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}

	// dispatch is platform specific (see service_windows.go / service_other.go).
	if err := dispatch(cmd, logger); err != nil {
		logger.Error("fatal", "error", err)
		os.Exit(1)
	}
}

// Run holds the real application logic. It blocks until ctx is cancelled (by a
// signal or a Windows service stop) and then shuts the HTTP server down
// gracefully. It returns errors instead of calling os.Exit so callers can wrap
// it (e.g. the Windows service handler).
func Run(ctx context.Context, logger *slog.Logger) error {
	cfg := config.Load()
	logger.Info("starting music server",
		"host", cfg.Host,
		"port", cfg.Port,
		"music_dir", cfg.MusicDir,
		"db_path", cfg.DBPath,
	)
	if cfg.Host == "" {
		logger.Warn("MUSIC_HOST not set: listening on all interfaces; " +
			"set it to your WireGuard IP (e.g. 10.0.0.1) to restrict access to the VPN")
	}

	// Database.
	db, err := database.Open(cfg.DBPath, logger)
	if err != nil {
		return err
	}
	defer db.Close()

	// Collaborators share the same database connection.
	lib := library.New(db)
	sc := scanner.New(lib, logger)
	mediaSvc := media.New(lib)

	// Scan in the background so the API is available immediately even for a
	// large library.
	go func() {
		if _, err := sc.Scan(ctx, cfg.MusicDir); err != nil && !errors.Is(err, scanner.ErrScanInProgress) {
			logger.Error("initial scan failed", "error", err)
		}
	}()

	// HTTP server.
	apiServer := api.New(lib, mediaSvc, sc, cfg.MusicDir, logger)
	srv := &http.Server{
		Addr:              listenAddr(cfg.Host, cfg.Port),
		Handler:           apiServer.Routes(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	// Run the server in a goroutine so we can wait on ctx cancellation.
	serverErr := make(chan error, 1)
	go func() {
		logger.Info("http server listening", "addr", srv.Addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverErr <- err
		}
	}()

	select {
	case err := <-serverErr:
		return err
	case <-ctx.Done():
		logger.Info("shutdown requested")
	}

	// Graceful shutdown with a short timeout.
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return err
	}
	logger.Info("server stopped cleanly")
	return nil
}

// listenAddr builds the listen address "host:port". An empty host binds to all
// interfaces.
func listenAddr(host string, port int) string {
	return net.JoinHostPort(host, strconv.Itoa(port))
}
