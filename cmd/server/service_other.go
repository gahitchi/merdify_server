//go:build !windows

// On non-Windows platforms the server only runs in the foreground. The Windows
// service subcommands are accepted but report that they are unsupported here.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
)

// dispatch runs the requested command. On Unix only "run" does real work.
func dispatch(cmd string, logger *slog.Logger) error {
	switch cmd {
	case "run", "":
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		return Run(ctx, logger)
	case "install", "uninstall", "start", "stop":
		return fmt.Errorf("command %q is only supported on Windows", cmd)
	default:
		return fmt.Errorf("unknown command %q (use: run, install, uninstall, start, stop)", cmd)
	}
}
