package main

import (
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/diegoarias-tech/gatewatch/internal/config"
	"github.com/diegoarias-tech/gatewatch/internal/daemon"
)

func newRunCmd(e *env) *cobra.Command {
	var configPath string
	cmd := &cobra.Command{
		Use:   "run",
		Short: "Run the watcher in the foreground, as systemd does",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx, stop := signal.NotifyContext(cmd.Context(), syscall.SIGTERM, os.Interrupt)
			defer stop()
			hup := make(chan os.Signal, 1)
			signal.Notify(hup, syscall.SIGHUP)
			defer signal.Stop(hup)
			return e.daemonRun(ctx, daemon.Options{
				ConfigPath: configPath,
				StateDir:   e.stateDir(),
				RuntimeDir: firstDir(e.getenv("RUNTIME_DIRECTORY"), daemon.DefaultRuntimeDir),
				Version:    version,
				Logger:     slog.New(slog.NewTextHandler(e.stderr, nil)),
				Reload:     hup,
			})
		},
	}
	cmd.Flags().StringVar(&configPath, "config", config.DefaultPath, "configuration file")
	return cmd
}

func (e *env) stateDir() string {
	return firstDir(e.getenv("STATE_DIRECTORY"), daemon.DefaultStateDir)
}

// firstDir takes the first entry, since systemd joins several directories with colons.
func firstDir(v, fallback string) string {
	if first, _, _ := strings.Cut(v, ":"); first != "" {
		return first
	}
	return fallback
}
