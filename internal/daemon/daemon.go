// Package daemon runs gatewatch's watch loop: the sources, the pipeline, the spool and the notifier.
package daemon

import (
	"context"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/diegoarias-tech/gatewatch/internal/config"
	"github.com/diegoarias-tech/gatewatch/internal/enrich"
	"github.com/diegoarias-tech/gatewatch/internal/event"
	"github.com/diegoarias-tech/gatewatch/internal/notify"
	"github.com/diegoarias-tech/gatewatch/internal/rules"
	"github.com/diegoarias-tech/gatewatch/internal/source"
	"github.com/diegoarias-tech/gatewatch/internal/source/files"
	"github.com/diegoarias-tech/gatewatch/internal/spool"
	"github.com/diegoarias-tech/gatewatch/internal/state"
	"github.com/diegoarias-tech/gatewatch/internal/system"
)

const (
	// DefaultStateDir is used when systemd does not set STATE_DIRECTORY.
	DefaultStateDir = "/var/lib/gatewatch"
	// DefaultRuntimeDir is used when systemd does not set RUNTIME_DIRECTORY.
	DefaultRuntimeDir = "/run/gatewatch"
)

// Options configures one run of the daemon.
type Options struct {
	ConfigPath string
	StateDir   string
	RuntimeDir string
	Version    string
	Logger     *slog.Logger
	// Reload, when set, makes the daemon reload its configuration on every value, such as a SIGHUP.
	Reload <-chan os.Signal
}

type deps struct {
	now          func() time.Time
	load         func(path string) (config.Config, error)
	notifier     func(cfg config.Config, log *slog.Logger) (notify.Notifier, error)
	sources      func(cfg config.Config, stateDir, runtimeDir string, log *slog.Logger) ([]source.Source, error)
	geo          func(cfg config.Config, log *slog.Logger) (geoLookup, func() error)
	hostFS       fs.FS
	readFile     func(path string) ([]byte, error)
	hostname     func() (string, error)
	notifySocket string
	wait         func(ctx context.Context, d time.Duration) error
	backoff      backoff
	// tickEvery must stay well under the engine's root grace period, or held changes are sent late.
	tickEvery    time.Duration
	statusEvery  time.Duration
	policyEvery  time.Duration
	flushTimeout time.Duration
	spool        spool.Options
}

// Run watches the host until ctx ends, then announces the stop and returns.
func Run(ctx context.Context, opts Options) error {
	return run(ctx, opts, hostDeps())
}

func run(ctx context.Context, opts Options, d deps) (err error) {
	log := opts.Logger
	if log == nil {
		log = slog.Default()
	}
	configPath := firstSet(opts.ConfigPath, config.DefaultPath)
	stateDir := firstSet(opts.StateDir, systemdDir("STATE_DIRECTORY"), DefaultStateDir)
	runtimeDir := firstSet(opts.RuntimeDir, systemdDir("RUNTIME_DIRECTORY"), DefaultRuntimeDir)

	cfg, err := d.load(configPath)
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		return fmt.Errorf("state directory: %w", err)
	}
	host, err := d.host(cfg, opts.Version)
	if err != nil {
		return err
	}
	n, err := d.notifier(cfg, log)
	if err != nil {
		return fmt.Errorf("notifier: %w", err)
	}

	started := d.now()
	var (
		mu       sync.Mutex
		lastSent time.Time
	)
	kick := make(chan struct{}, 1)
	spOpts := d.spool
	spOpts.Now = d.now
	spOpts.Sent = func(spool.Message) {
		mu.Lock()
		lastSent = d.now()
		mu.Unlock()
		select {
		case kick <- struct{}{}:
		default:
		}
	}
	sp, err := spool.Open(filepath.Join(stateDir, "spool"), n, spOpts)
	if err != nil {
		return fmt.Errorf("spool: %w", err)
	}
	store, err := state.Open(stateDir, state.Options{Now: d.now, Logger: log})
	if err != nil {
		return fmt.Errorf("history: %w", err)
	}
	defer func() {
		if cerr := store.Close(); cerr != nil {
			log.Error("save history", "err", cerr)
		}
	}()
	geo, closeGeo := d.geo(cfg, log)
	defer func() {
		if cerr := closeGeo(); cerr != nil {
			log.Error("close geoip", "err", cerr)
		}
	}()

	enr := &enricher{geo: geo, store: store, quiet: cfg.Alerts.QuietNetworks}
	refreshPolicy := func() {
		p, err := enrich.ReadSSHPolicy(d.hostFS)
		if err != nil {
			log.Warn("read sshd policy", "err", err)
			return
		}
		enr.setKeyOnly(p.KeyOnly())
	}
	refreshPolicy()

	eng := rules.New(rules.Options{
		Host:         host,
		MediumEvery:  cfg.Alerts.MediumEvery.D(),
		DigestEvery:  cfg.Alerts.DigestEvery.D(),
		FailureSpike: cfg.Alerts.FailureSpike,
		Now:          d.now,
	}, enr, sp)

	srcs, err := d.sources(cfg, stateDir, runtimeDir, log)
	if err != nil {
		return err
	}

	spoolCtx, stopSpool := context.WithCancel(context.WithoutCancel(ctx))
	spoolDone := make(chan struct{})
	go func() {
		defer close(spoolDone)
		if err := sp.Run(spoolCtx); err != nil && spoolCtx.Err() == nil {
			log.Error("spool stopped", "err", err)
		}
	}()
	defer func() {
		stopSpool()
		<-spoolDone
	}()

	status := func() {
		mu.Lock()
		st := Status{Version: opts.Version, Started: started, LastSent: lastSent, Pending: sp.Len(), Dropped: sp.Dropped()}
		mu.Unlock()
		if err := writeStatus(stateDir, st); err != nil {
			log.Warn("write status", "err", err)
		}
	}
	lc := loadLifecycle(stateDir)
	announce := func(ctx context.Context, detail string) {
		inc := watcherIncident(host, detail, d.now())
		if detail != event.WatcherConfigChanged {
			inc = lc.announce(host, detail, d.now())
			if err := lc.save(stateDir); err != nil {
				log.Warn("save watcher notice", "err", err)
			}
		}
		if err := sp.Incident(ctx, inc); err != nil {
			log.Error("queue watcher notice", "detail", detail, "err", err)
		}
	}

	runCtx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)

	announce(runCtx, event.WatcherStarted)
	status()

	watch := cfg.Watch
	emit := func(ev event.Event) {
		if !wanted(watch, ev.Kind) {
			return
		}
		if ev.Kind == event.KindFileChange && ev.Service == files.CategorySSHConfig {
			refreshPolicy()
		}
		if err := eng.Handle(runCtx, ev); err != nil && runCtx.Err() == nil {
			log.Error("handle event", "kind", ev.Kind, "source", ev.Source, "err", err)
		}
	}

	var wg sync.WaitGroup
	for _, src := range srcs {
		wg.Go(func() {
			if err := supervise(runCtx, src, emit, d.backoff, d.wait, log); err != nil {
				cancel(err)
			}
		})
	}
	wg.Go(func() {
		tick := time.NewTicker(d.tickEvery)
		defer tick.Stop()
		if err := eng.Run(runCtx, tick.C); err != nil && runCtx.Err() == nil {
			log.Error("rules engine stopped", "err", err)
		}
	})
	wg.Go(func() {
		t := time.NewTicker(d.statusEvery)
		defer t.Stop()
		for {
			select {
			case <-runCtx.Done():
				return
			case <-t.C:
			case <-kick:
			}
			status()
		}
	})

	if err := system.Notify(d.notifySocket, system.Ready); err != nil {
		log.Warn("tell systemd we are ready", "err", err)
	}
	log.Info("watching", "host", host.Name, "sources", len(srcs))

	policy := time.NewTicker(d.policyEvery)
	defer policy.Stop()
loop:
	for {
		select {
		case <-runCtx.Done():
			break loop
		case <-opts.Reload:
			next, err := d.load(configPath)
			if err != nil {
				log.Error("reload config, keeping the running one", "err", err)
				continue
			}
			enr.setQuiet(next.Alerts.QuietNetworks)
			refreshPolicy()
			announce(runCtx, event.WatcherConfigChanged)
			log.Info("configuration reloaded")
		case <-policy.C:
			refreshPolicy()
		}
	}

	var fatal error
	if ctx.Err() == nil {
		fatal = context.Cause(runCtx)
	}
	wg.Wait()

	if err := eng.Drain(context.WithoutCancel(ctx)); err != nil {
		log.Warn("send held changes", "err", err)
	}
	announce(context.WithoutCancel(ctx), event.WatcherStopped)
	if err := system.Notify(d.notifySocket, system.Stopping); err != nil {
		log.Warn("tell systemd we are stopping", "err", err)
	}
	drain(sp, d.flushTimeout)
	status()
	return fatal
}

func drain(sp *spool.Spool, timeout time.Duration) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	_ = sp.Flush(ctx)
}

func (d deps) host(cfg config.Config, version string) (event.Host, error) {
	name := cfg.Host.Name
	if name == "" {
		h, err := d.hostname()
		if err != nil {
			return event.Host{}, fmt.Errorf("host name: %w", err)
		}
		name = h
	}
	osName := runtime.GOOS
	if b, err := d.readFile("/etc/os-release"); err == nil {
		if pretty := system.ParseOSRelease(string(b))["PRETTY_NAME"]; pretty != "" {
			osName = pretty
		}
	}
	return event.Host{Name: name, OS: osName, Version: version}, nil
}

func watcherIncident(host event.Host, detail string, at time.Time) event.Incident {
	return event.Incident{
		Key:      "watcher-" + detail + "-" + strconv.FormatInt(at.UnixNano(), 36),
		Severity: event.Info,
		State:    event.StateOpen,
		Host:     host,
		Events:   []event.Event{{Kind: event.KindWatcher, Time: at, Source: "gatewatch", Detail: detail}},
		Opened:   at,
		Updated:  at,
	}
}

func wanted(w config.Watch, k event.Kind) bool {
	switch k {
	case event.KindLogin:
		return w.Logins
	case event.KindLoginFailure:
		return w.Failures
	case event.KindPrivilegeGrant, event.KindPrivilegeFailure:
		return w.Privilege
	case event.KindAccountChange:
		return w.Accounts
	case event.KindFileChange:
		return w.Files
	case event.KindPortOpen:
		return w.Ports
	case event.KindBoot:
		return w.Boot
	}
	return true
}

func firstSet(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

func systemdDir(env string) string {
	dir, _, _ := strings.Cut(os.Getenv(env), ":")
	return dir
}
