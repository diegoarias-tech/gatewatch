package main

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"sync"

	"github.com/diegoarias-tech/gatewatch/internal/config"
	"github.com/diegoarias-tech/gatewatch/internal/enrich"
	"github.com/diegoarias-tech/gatewatch/internal/system"
	"github.com/diegoarias-tech/gatewatch/internal/tui"
)

type preflight struct{ e *env }

func (p preflight) Checks() []tui.Check {
	return []tui.Check{
		{Name: "System", Run: p.distro},
		{Name: "SSH server", Run: p.ssh},
		{Name: "Journal", Run: p.journal},
		{Name: "Logins", Run: p.keyOnly},
		{Name: "Existing setup", Run: p.existing},
	}
}

func (p preflight) HasInterface(name string) bool { return p.e.hasInterface(name) }

func (p preflight) distro(context.Context) tui.Result {
	d, err := system.DetectDistro(p.e.root)
	if err != nil {
		return tui.Result{Detail: err.Error(), Fix: "gatewatch runs on Debian, Ubuntu and Arch Linux"}
	}
	return tui.Result{OK: true, Detail: d.Pretty}
}

func (p preflight) ssh(ctx context.Context) tui.Result {
	d, err := system.DetectDistro(p.e.root)
	if err != nil {
		return tui.Result{Detail: err.Error()}
	}
	s, err := system.DetectSSH(ctx, p.e.root, p.e.run, d)
	if err != nil {
		return tui.Result{Detail: err.Error(), Fix: "Install openssh-server"}
	}
	unit := s.Unit.Service
	if s.Unit.Socket != "" {
		unit = s.Unit.Socket
	}
	return tui.Result{OK: true, Detail: fmt.Sprintf("OpenSSH %s via %s", s.Version, unit)}
}

func (p preflight) journal(ctx context.Context) tui.Result {
	c := system.CheckJournal(ctx, p.e.root, p.e.run)
	switch c.Status {
	case system.OK:
		return tui.Result{OK: true, Detail: "readable"}
	case system.Warn:
		return tui.Result{Warn: true, Detail: c.Detail, Fix: c.Fix}
	}
	return tui.Result{Detail: c.Detail, Fix: c.Fix}
}

func (p preflight) keyOnly(context.Context) tui.Result {
	pol, err := enrich.ReadSSHPolicy(os.DirFS(p.e.root))
	if err != nil {
		return tui.Result{Warn: true, Detail: "unknown", Fix: "Could not read sshd_config: " + err.Error()}
	}
	if !pol.KeyOnly() {
		return tui.Result{
			Warn:   true,
			Detail: "passwords allowed",
			Fix:    "Turn off PasswordAuthentication and KbdInteractiveAuthentication",
		}
	}
	return tui.Result{OK: true, Detail: "keys only"}
}

func (p preflight) existing(context.Context) tui.Result {
	if _, err := os.Stat(p.e.path(config.DefaultPath)); err == nil {
		return tui.Result{OK: true, Warn: true, Detail: "found, will be replaced"}
	}
	return tui.Result{OK: true, Detail: "none"}
}

type verifier struct{ e *env }

func (v verifier) Verify(ctx context.Context, s tui.Settings) (tui.Workspace, error) {
	ws, err := v.e.verifySlack(ctx, s)
	if err != nil {
		return tui.Workspace{}, err
	}
	return tui.Workspace{Team: ws.Team, Channel: cmp.Or(ws.Channel, s.Channel)}, nil
}

func (v verifier) SendTest(ctx context.Context, s tui.Settings) error {
	n, err := v.e.notifier(s.Mode, s.Channel, s.Secret)
	if err != nil {
		return err
	}
	return sendTest(ctx, n)
}

type installer struct {
	e    *env
	host string
}

func (in installer) Steps(s tui.Settings) []tui.Step {
	names := system.InstallSteps()
	progress := make(chan system.Step, len(names)+1)
	var once sync.Once
	start := func(ctx context.Context) {
		once.Do(func() {
			go func() {
				failed := false
				_, err := in.e.install(ctx, system.Plan{Config: s.Config(in.host), Secret: s.Secret}, func(st system.Step) {
					failed = failed || st.Err != nil
					progress <- st
				})
				if err != nil && !failed {
					progress <- system.Step{Err: err}
				}
			}()
		})
	}
	steps := make([]tui.Step, len(names))
	for i, name := range names {
		steps[i] = tui.Step{Name: name, Run: func(ctx context.Context) error {
			start(ctx)
			select {
			case st := <-progress:
				return st.Err
			case <-ctx.Done():
				return ctx.Err()
			}
		}}
	}
	return steps
}
