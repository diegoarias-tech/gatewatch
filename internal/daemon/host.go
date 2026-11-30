package daemon

import (
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/diegoarias-tech/gatewatch/internal/config"
	"github.com/diegoarias-tech/gatewatch/internal/enrich"
	"github.com/diegoarias-tech/gatewatch/internal/notify"
	"github.com/diegoarias-tech/gatewatch/internal/notify/slack"
	"github.com/diegoarias-tech/gatewatch/internal/source"
	"github.com/diegoarias-tech/gatewatch/internal/source/files"
	"github.com/diegoarias-tech/gatewatch/internal/source/journal"
	"github.com/diegoarias-tech/gatewatch/internal/source/pam"
	"github.com/diegoarias-tech/gatewatch/internal/source/ports"
	"github.com/diegoarias-tech/gatewatch/internal/system"
)

func hostDeps() deps {
	return deps{
		now:          time.Now,
		load:         config.Load,
		notifier:     hostNotifier,
		sources:      hostSources,
		geo:          hostGeo,
		hostFS:       os.DirFS("/"),
		readFile:     os.ReadFile,
		hostname:     os.Hostname,
		notifySocket: os.Getenv("NOTIFY_SOCKET"),
		wait:         sleep,
		backoff:      backoff{min: time.Second, max: time.Minute},
		tickEvery:    time.Second,
		statusEvery:  30 * time.Second,
		policyEvery:  5 * time.Minute,
		flushTimeout: 5 * time.Second,
	}
}

func hostNotifier(cfg config.Config, log *slog.Logger) (notify.Notifier, error) {
	name, err := system.SecretName(cfg.Slack.Mode)
	if err != nil {
		return nil, err
	}
	secret, err := config.Secret(name)
	if err != nil {
		return nil, err
	}
	o := slack.Options{BaseURL: os.Getenv("GATEWATCH_SLACK_API_URL"), Logger: log}
	switch cfg.Slack.Mode {
	case config.ModeBot:
		o.Token, o.Channel = secret, cfg.Slack.Channel
	case config.ModeWebhook:
		o.WebhookURL = secret
	}
	return slack.New(o)
}

func hostSources(cfg config.Config, stateDir, runtimeDir string, log *slog.Logger) ([]source.Source, error) {
	w := cfg.Watch
	var srcs []source.Source
	if w.Logins || w.Failures || w.Privilege || w.Accounts || w.Boot {
		if _, err := exec.LookPath("journalctl"); err != nil {
			return nil, fmt.Errorf("%w: gatewatch reads the systemd journal and needs journalctl on PATH", journal.ErrNoJournalctl)
		}
		j, err := journal.New(journal.Config{StateDir: stateDir, Logger: log})
		if err != nil {
			return nil, fmt.Errorf("journal source: %w", err)
		}
		srcs = append(srcs, j)
	}
	if w.Files {
		srcs = append(srcs, files.New("/", w.ExtraPaths, files.DefaultDebounce, time.Now, log))
	}
	if w.Ports {
		srcs = append(srcs, ports.New(os.DirFS("/"), ports.DefaultInterval, time.Now, log))
	}
	if w.PAM {
		srcs = append(srcs, pam.New(filepath.Join(runtimeDir, "pam"), log))
	}
	return srcs, nil
}

func hostGeo(cfg config.Config, log *slog.Logger) (lookup geoLookup, closeDB func() error) {
	g := enrich.OpenGeoIP(log, cfg.GeoIP.Databases...)
	return g, g.Close
}
