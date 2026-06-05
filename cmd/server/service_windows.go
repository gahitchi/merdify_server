//go:build windows

// Windows service integration. When launched by the Service Control Manager the
// server runs under svc.Run; when launched from a console it runs in the
// foreground. The install/uninstall/start/stop commands manage the service via
// the SCM so no external tools (sc.exe, NSSM) are needed.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"time"

	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

const (
	serviceName    = "MusicServer"
	serviceDisplay = "Self-hosted Music Server"
	serviceDesc    = "Streams a personal music library over HTTP (intended for use behind WireGuard)."
)

// dispatch runs the requested command on Windows.
func dispatch(cmd string, logger *slog.Logger) error {
	switch cmd {
	case "run", "":
		return runDefault(logger)
	case "install":
		return installService(logger)
	case "uninstall":
		return uninstallService(logger)
	case "start":
		return startService(logger)
	case "stop":
		return stopService(logger)
	default:
		return fmt.Errorf("unknown command %q (use: run, install, uninstall, start, stop)", cmd)
	}
}

// runDefault runs under the SCM when started as a service, otherwise in the
// foreground (Ctrl+C to stop).
func runDefault(logger *slog.Logger) error {
	isService, err := svc.IsWindowsService()
	if err != nil {
		return fmt.Errorf("determine session type: %w", err)
	}
	if isService {
		return svc.Run(serviceName, &windowsService{logger: logger})
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	return Run(ctx, logger)
}

// windowsService adapts Run to the svc.Handler interface.
type windowsService struct {
	logger *slog.Logger
}

// Execute is called by the SCM. It starts Run on a cancellable context and
// cancels it when a Stop or Shutdown control arrives.
func (m *windowsService) Execute(_ []string, r <-chan svc.ChangeRequest, changes chan<- svc.Status) (bool, uint32) {
	const accepted = svc.AcceptStop | svc.AcceptShutdown
	changes <- svc.Status{State: svc.StartPending}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	done := make(chan error, 1)
	go func() { done <- Run(ctx, m.logger) }()

	changes <- svc.Status{State: svc.Running, Accepts: accepted}

	for {
		select {
		case err := <-done:
			if err != nil {
				m.logger.Error("service run failed", "error", err)
				return false, 1
			}
			return false, 0
		case c := <-r:
			switch c.Cmd {
			case svc.Interrogate:
				changes <- c.CurrentStatus
			case svc.Stop, svc.Shutdown:
				changes <- svc.Status{State: svc.StopPending}
				cancel()
				<-done // wait for graceful shutdown
				return false, 0
			default:
				m.logger.Warn("unexpected service control request", "cmd", c.Cmd)
			}
		}
	}
}

func installService(logger *slog.Logger) error {
	exepath, err := os.Executable()
	if err != nil {
		return fmt.Errorf("locate executable: %w", err)
	}

	m, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("connect to service manager: %w", err)
	}
	defer m.Disconnect()

	if s, err := m.OpenService(serviceName); err == nil {
		s.Close()
		return fmt.Errorf("service %q is already installed", serviceName)
	}

	s, err := m.CreateService(serviceName, exepath, mgr.Config{
		DisplayName: serviceDisplay,
		Description: serviceDesc,
		StartType:   mgr.StartAutomatic,
	}, "run")
	if err != nil {
		return fmt.Errorf("create service: %w", err)
	}
	defer s.Close()

	// Auto-restart on crash: after the first two failures wait 5s, thereafter
	// 30s; reset the failure counter once the service has run cleanly for a day.
	recovery := []mgr.RecoveryAction{
		{Type: mgr.ServiceRestart, Delay: 5 * time.Second},
		{Type: mgr.ServiceRestart, Delay: 5 * time.Second},
		{Type: mgr.ServiceRestart, Delay: 30 * time.Second},
	}
	if err := s.SetRecoveryActions(recovery, uint32((24 * time.Hour).Seconds())); err != nil {
		return fmt.Errorf("set recovery actions: %w", err)
	}

	logger.Info("service installed", "name", serviceName, "exe", exepath)
	logger.Info("set MUSIC_HOST/MUSIC_DIR/MUSIC_DB_PATH as machine environment variables (absolute paths) before starting")
	return nil
}

func uninstallService(logger *slog.Logger) error {
	m, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("connect to service manager: %w", err)
	}
	defer m.Disconnect()

	s, err := m.OpenService(serviceName)
	if err != nil {
		return fmt.Errorf("service %q is not installed: %w", serviceName, err)
	}
	defer s.Close()

	if err := s.Delete(); err != nil {
		return fmt.Errorf("delete service: %w", err)
	}
	logger.Info("service uninstalled", "name", serviceName)
	return nil
}

func startService(logger *slog.Logger) error {
	m, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("connect to service manager: %w", err)
	}
	defer m.Disconnect()

	s, err := m.OpenService(serviceName)
	if err != nil {
		return fmt.Errorf("service %q is not installed: %w", serviceName, err)
	}
	defer s.Close()

	if err := s.Start("run"); err != nil {
		return fmt.Errorf("start service: %w", err)
	}
	logger.Info("service started", "name", serviceName)
	return nil
}

func stopService(logger *slog.Logger) error {
	m, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("connect to service manager: %w", err)
	}
	defer m.Disconnect()

	s, err := m.OpenService(serviceName)
	if err != nil {
		return fmt.Errorf("service %q is not installed: %w", serviceName, err)
	}
	defer s.Close()

	if _, err := s.Control(svc.Stop); err != nil {
		return fmt.Errorf("stop service: %w", err)
	}
	logger.Info("service stop requested", "name", serviceName)
	return nil
}
