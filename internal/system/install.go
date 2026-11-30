package system

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/diegoarias-tech/gatewatch/internal/config"
)

// Plan is what the setup decided to install.
type Plan struct {
	Config config.Config
	// Secret is the Slack bot token or webhook URL, as the config's mode requires.
	Secret string
	// Env is set in the service's environment by a drop-in, which is removed when Env is empty.
	Env map[string]string
}

// Step is one install or uninstall step as it finishes.
type Step struct {
	Name    string
	Changed bool
	Err     error
}

// Installer installs and removes gatewatch under Root.
type Installer struct {
	Root     string
	Run      Runner
	Progress func(Step)
	// ActiveTimeout bounds the wait for the unit to become active.
	ActiveTimeout time.Duration
	PollEvery     time.Duration
}

// Layout is where gatewatch's files live on the host, relative to the root.
type Layout struct {
	Config, Credentials, PackagedUnit, LocalUnit, DropInDir, DropIn, EnvDropIn, PAM, State, PrivateState string
}

// DefaultLayout is the layout docs/architecture.md describes.
func DefaultLayout() Layout {
	return Layout{
		Config:       config.DefaultPath,
		Credentials:  config.CredentialDir,
		PackagedUnit: "/usr/lib/systemd/system/" + UnitName,
		LocalUnit:    "/etc/systemd/system/" + UnitName,
		DropInDir:    "/etc/systemd/system/" + UnitName + ".d",
		DropIn:       "/etc/systemd/system/" + UnitName + ".d/credentials.conf",
		EnvDropIn:    "/etc/systemd/system/" + UnitName + ".d/environment.conf",
		PAM:          "/etc/pam.d/sshd",
		State:        "/var/lib/gatewatch",
		PrivateState: "/var/lib/private/gatewatch",
	}
}

// SecretName returns the credential file the Slack mode needs.
func SecretName(m config.Mode) (string, error) {
	switch m {
	case config.ModeBot:
		return config.SecretSlackToken, nil
	case config.ModeWebhook:
		return config.SecretSlackWebhook, nil
	}
	return "", fmt.Errorf("slack mode %q has no secret", m)
}

func (in Installer) path(p string) string { return filepath.Join(in.Root, p) }

type step struct {
	name string
	do   func(context.Context) (bool, error)
}

func (in Installer) runSteps(ctx context.Context, steps []step) (bool, error) {
	changed := false
	for _, s := range steps {
		if err := ctx.Err(); err != nil {
			return changed, err
		}
		c, err := s.do(ctx)
		changed = changed || c
		if in.Progress != nil {
			in.Progress(Step{Name: s.name, Changed: c, Err: err})
		}
		if err != nil {
			return changed, fmt.Errorf("%s: %w", s.name, err)
		}
	}
	return changed, nil
}

func (in Installer) systemctl(ctx context.Context, args ...string) error {
	out, err := in.Run.Run(ctx, "systemctl", args...)
	if err != nil {
		return fmt.Errorf("systemctl %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return nil
}

// Install applies p in order, each step idempotent, and reports whether anything changed.
func (in Installer) Install(ctx context.Context, p Plan) (bool, error) {
	if err := p.Config.Validate(); err != nil {
		return false, fmt.Errorf("config: %w", err)
	}
	secret, err := SecretName(p.Config.Slack.Mode)
	if err != nil {
		return false, err
	}
	if strings.TrimSpace(p.Secret) == "" {
		return false, fmt.Errorf("the %s secret is empty", secret)
	}
	var buf bytes.Buffer
	enc := toml.NewEncoder(&buf)
	enc.Indent = ""
	if err := enc.Encode(p.Config); err != nil {
		return false, fmt.Errorf("encode config: %w", err)
	}
	return in.runSteps(ctx, in.installSteps(p, secret, buf.Bytes()))
}

// InstallSteps returns the names of the steps Install runs, in order.
func InstallSteps() []string {
	steps := Installer{}.installSteps(Plan{}, "", nil)
	names := make([]string, len(steps))
	for i, s := range steps {
		names[i] = s.name
	}
	return names
}

func (in Installer) installSteps(p Plan, secret string, conf []byte) []step {
	l := DefaultLayout()
	filesChanged, unitChanged := false, false
	track := func(flag *bool, f func(context.Context) (bool, error)) func(context.Context) (bool, error) {
		return func(ctx context.Context) (bool, error) {
			c, err := f(ctx)
			*flag = *flag || c
			return c, err
		}
	}
	return []step{
		{"write the configuration", track(&filesChanged, func(context.Context) (bool, error) {
			if _, err := ensureDir(filepath.Dir(in.path(l.Config)), 0o755); err != nil {
				return false, err
			}
			return writeFile(in.path(l.Config), conf, 0o644)
		})},
		{"store the Slack secret", track(&filesChanged, func(context.Context) (bool, error) {
			return in.writeSecret(l, secret, p.Secret)
		})},
		{"install the systemd unit", track(&unitChanged, func(context.Context) (bool, error) {
			if exists(in.path(l.PackagedUnit)) {
				return false, nil
			}
			if _, err := ensureDir(filepath.Dir(in.path(l.LocalUnit)), 0o755); err != nil {
				return false, err
			}
			return writeFile(in.path(l.LocalUnit), []byte(UnitFile()), 0o644)
		})},
		{"pass the secret to the service", track(&unitChanged, func(context.Context) (bool, error) {
			if _, err := ensureDir(in.path(l.DropInDir), 0o755); err != nil {
				return false, err
			}
			return writeFile(in.path(l.DropIn), []byte(CredentialsDropIn(l.Credentials, secret)), 0o644)
		})},
		{"set the service environment", track(&unitChanged, func(context.Context) (bool, error) {
			if len(p.Env) == 0 {
				c, err := removeAll(in.path(l.EnvDropIn))
				removeEmptyDir(in.path(l.DropInDir))
				return c, err
			}
			return writeFile(in.path(l.EnvDropIn), []byte(EnvironmentDropIn(p.Env)), 0o644)
		})},
		{"configure the PAM session hook", func(context.Context) (bool, error) {
			if p.Config.Watch.PAM {
				return editPAM(in.path(l.PAM), withPAMLine)
			}
			if !exists(in.path(l.PAM)) {
				return false, nil
			}
			return editPAM(in.path(l.PAM), withoutPAMLine)
		}},
		{"reload systemd", func(ctx context.Context) (bool, error) {
			if !unitChanged {
				return false, nil
			}
			return true, in.systemctl(ctx, "daemon-reload")
		}},
		{"enable and start gatewatch", func(ctx context.Context) (bool, error) {
			if !filesChanged && !unitChanged {
				return false, in.systemctl(ctx, "enable", "--now", UnitName)
			}
			if err := in.systemctl(ctx, "enable", UnitName); err != nil {
				return false, err
			}
			return true, in.systemctl(ctx, "restart", UnitName)
		}},
		{"wait for gatewatch to be active", func(ctx context.Context) (bool, error) {
			return false, in.waitActive(ctx)
		}},
	}
}

func (in Installer) writeSecret(l Layout, name, value string) (bool, error) {
	dir := in.path(l.Credentials)
	changed, err := ensureDir(dir, 0o700)
	if err != nil {
		return false, err
	}
	c, err := writeFile(filepath.Join(dir, name), []byte(strings.TrimSpace(value)+"\n"), 0o600)
	if err != nil {
		return false, err
	}
	changed = changed || c
	for _, other := range []string{config.SecretSlackToken, config.SecretSlackWebhook} {
		if other == name {
			continue
		}
		removed, err := removeAll(filepath.Join(dir, other))
		if err != nil {
			return false, err
		}
		changed = changed || removed
	}
	return changed, nil
}

func (in Installer) waitActive(ctx context.Context) error {
	timeout, every := in.ActiveTimeout, in.PollEvery
	if timeout == 0 {
		timeout = 30 * time.Second
	}
	if every == 0 {
		every = 500 * time.Millisecond
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	t := time.NewTicker(every)
	defer t.Stop()
	last := ""
	for {
		out, _ := in.Run.Run(ctx, "systemctl", "is-active", UnitName)
		last = strings.TrimSpace(string(out))
		switch last {
		case "active":
			return nil
		case "failed":
			return fmt.Errorf("%s failed to start: see journalctl -u %s", UnitName, UnitName)
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("%s is %q after %s: %w", UnitName, last, timeout, ctx.Err())
		case <-t.C:
		}
	}
}

// Uninstall reverses Install; purge also removes the configuration, the secret and the state.
func (in Installer) Uninstall(ctx context.Context, purge bool) (bool, error) {
	l := DefaultLayout()
	steps := []step{
		{"stop and disable gatewatch", func(ctx context.Context) (bool, error) {
			if !exists(in.path(l.LocalUnit)) && !exists(in.path(l.PackagedUnit)) {
				return false, nil
			}
			return true, in.systemctl(ctx, "disable", "--now", UnitName)
		}},
		{"remove the PAM session hook", func(context.Context) (bool, error) {
			if !exists(in.path(l.PAM)) {
				return false, nil
			}
			return editPAM(in.path(l.PAM), withoutPAMLine)
		}},
		{"remove the drop-ins", func(context.Context) (bool, error) {
			var errs []error
			changed := false
			for _, p := range []string{l.DropIn, l.EnvDropIn} {
				c, err := removeAll(in.path(p))
				changed = changed || c
				errs = append(errs, err)
			}
			removeEmptyDir(in.path(l.DropInDir))
			return changed, errors.Join(errs...)
		}},
		{"remove the systemd unit", func(context.Context) (bool, error) {
			return removeAll(in.path(l.LocalUnit))
		}},
		{"reload systemd", func(ctx context.Context) (bool, error) {
			return false, in.systemctl(ctx, "daemon-reload")
		}},
	}
	if purge {
		steps = append(steps,
			step{"remove the configuration and the secret", func(context.Context) (bool, error) {
				var errs []error
				changed := false
				for _, p := range []string{l.Config, l.Credentials} {
					c, err := removeAll(in.path(p))
					changed = changed || c
					errs = append(errs, err)
				}
				removeEmptyDir(filepath.Dir(in.path(l.Config)))
				return changed, errors.Join(errs...)
			}},
			step{"remove the state", func(context.Context) (bool, error) {
				var errs []error
				changed := false
				for _, p := range []string{l.State, l.PrivateState} {
					c, err := removeAll(in.path(p))
					changed = changed || c
					errs = append(errs, err)
				}
				return changed, errors.Join(errs...)
			}},
		)
	}
	return in.runSteps(ctx, steps)
}
