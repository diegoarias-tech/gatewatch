package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"charm.land/fang/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/term"
	"github.com/spf13/cobra"

	"github.com/diegoarias-tech/gatewatch/internal/daemon"
	"github.com/diegoarias-tech/gatewatch/internal/system"
	"github.com/diegoarias-tech/gatewatch/internal/tui"
)

const (
	exitInvalid  = 1
	exitRejected = 2
)

type exitError struct {
	code int
	err  error
}

func (e *exitError) Error() string { return e.err.Error() }
func (e *exitError) Unwrap() error { return e.err }

func invalid(format string, a ...any) error {
	return &exitError{code: exitInvalid, err: fmt.Errorf(format, a...)}
}

type env struct {
	stdin          io.Reader
	stdout, stderr io.Writer
	getenv         func(string) string
	hostname       func() (string, error)
	root           string
	run            system.Runner
	http           *http.Client
	isRoot         func() bool
	isTTY          func() bool
	hasInterface   func(string) bool
	theme          tui.Theme
	now            func() time.Time
	activeTimeout  time.Duration
	daemonRun      func(context.Context, daemon.Options) error
	readStatus     func(string) (daemon.Status, error)
	interactive    func(context.Context, tui.Deps) (tui.Settings, error)
}

func newEnv() *env {
	tty := term.IsTerminal(os.Stdin.Fd()) && term.IsTerminal(os.Stdout.Fd())
	_, noColor := os.LookupEnv("NO_COLOR")
	dark := tty && lipgloss.HasDarkBackground(os.Stdin, os.Stdout)
	return &env{
		stdin:    os.Stdin,
		stdout:   os.Stdout,
		stderr:   os.Stderr,
		getenv:   os.Getenv,
		hostname: os.Hostname,
		root:     "/",
		run:      system.ExecRunner{},
		http:     &http.Client{Timeout: 15 * time.Second},
		isRoot:   func() bool { return os.Geteuid() == 0 },
		isTTY:    func() bool { return tty },
		hasInterface: func(name string) bool {
			_, err := net.InterfaceByName(name)
			return err == nil
		},
		theme:      tui.NewTheme(dark, noColor || !term.IsTerminal(os.Stdout.Fd())),
		now:        time.Now,
		daemonRun:  daemon.Run,
		readStatus: daemon.ReadStatus,
		interactive: func(ctx context.Context, deps tui.Deps) (tui.Settings, error) {
			return tui.Run(ctx, deps, tui.OptionsFromEnv())
		},
	}
}

func (e *env) path(p string) string { return filepath.Join(e.root, p) }

func newRoot(e *env) *cobra.Command {
	root := &cobra.Command{
		Use:           "gatewatch",
		Short:         "Send SSH login and intrusion alerts to Slack",
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	root.SetIn(e.stdin)
	root.SetOut(e.stdout)
	root.SetErr(e.stderr)
	root.AddCommand(
		newSetupCmd(e),
		newRunCmd(e),
		newTestCmd(e),
		newDoctorCmd(e),
		newStatusCmd(e),
		newUninstallCmd(e),
		newPAMHookCmd(e),
		newVersionCmd(e),
	)
	return root
}

func execute(ctx context.Context, e *env, args []string) int {
	root := newRoot(e)
	root.SetArgs(args)
	err := fang.Execute(ctx, root,
		fang.WithVersion(version),
		fang.WithCommit(commit),
		fang.WithoutManpage(),
		fang.WithErrorHandler(errorHandler),
	)
	if err == nil {
		return 0
	}
	if ee, ok := errors.AsType[*exitError](err); ok {
		return ee.code
	}
	return exitInvalid
}

func errorHandler(w io.Writer, s fang.Styles, err error) {
	s.ErrorText = s.ErrorText.UnsetTransform()
	fang.DefaultErrorHandler(w, s, err)
}

func requireRoot(e *env, cmd string) error {
	if !e.isRoot() {
		return invalid("%s needs root: run sudo gatewatch %s", cmd, cmd)
	}
	return nil
}
