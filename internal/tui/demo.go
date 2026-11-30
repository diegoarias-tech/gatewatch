package tui

import (
	"context"
	"fmt"
	"time"
)

// DemoDeps returns implementations with realistic delays and no side effects.
func DemoDeps() Deps {
	return Deps{Version: "v0.1.2", Host: "web-1", Preflight: demoPreflight{scale: 1}, Slack: demoSlack{scale: 1}, Installer: demoInstaller{scale: 1}}
}

func wait(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return fmt.Errorf("wait: %w", ctx.Err())
	case <-t.C:
		return nil
	}
}

type demoPreflight struct{ scale time.Duration }

func (p demoPreflight) Checks() []Check {
	ok := func(name, detail string, ms time.Duration) Check {
		return Check{Name: name, Run: func(ctx context.Context) Result {
			if err := wait(ctx, ms*time.Millisecond*p.scale); err != nil {
				return Result{Detail: "interrupted"}
			}
			return Result{OK: true, Detail: detail}
		}}
	}
	return []Check{
		ok("System", "Ubuntu 24.04.4 LTS", 160),
		ok("SSH server", "OpenSSH 9.6p1 via ssh.socket", 220),
		ok("Journal", "readable", 180),
		{Name: "Logins", Run: func(ctx context.Context) Result {
			if err := wait(ctx, 200*time.Millisecond*p.scale); err != nil {
				return Result{Detail: "interrupted"}
			}
			return Result{Warn: true, Detail: "passwords allowed", Fix: "Turn off PasswordAuthentication and KbdInteractiveAuthentication"}
		}},
		ok("Existing setup", "none", 130),
	}
}

func (p demoPreflight) HasInterface(name string) bool { return name == "tailscale0" }

type demoSlack struct{ scale time.Duration }

func (s demoSlack) Verify(ctx context.Context, _ Settings) (Workspace, error) {
	if err := wait(ctx, 900*time.Millisecond*s.scale); err != nil {
		return Workspace{}, err
	}
	return Workspace{Team: "Acme", Channel: "ops-alerts"}, nil
}

func (s demoSlack) SendTest(ctx context.Context, _ Settings) error {
	return wait(ctx, 700*time.Millisecond*s.scale)
}

type demoInstaller struct{ scale time.Duration }

func (i demoInstaller) Steps(s Settings) []Step {
	step := func(name string, ms time.Duration) Step {
		return Step{Name: name, Run: func(ctx context.Context) error { return wait(ctx, ms*time.Millisecond*i.scale) }}
	}
	steps := []Step{
		step("Write the configuration", 250),
		step("Store the Slack secret", 300),
		step("Install the systemd unit", 400),
		step("Start gatewatch", 600),
	}
	if s.Watch.PAM {
		steps = append(steps[:3], append([]Step{step("Add the PAM hook", 300)}, steps[3:]...)...)
	}
	return append(steps, step("Send the first heartbeat", 500))
}
