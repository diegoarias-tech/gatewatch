package tui

import (
	"context"
	"fmt"
	"os"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/term"
)

// OptionsFromEnv reads NO_COLOR, GATEWATCH_REDUCED_MOTION and whether stdout is a terminal.
func OptionsFromEnv() Options {
	_, noColor := os.LookupEnv("NO_COLOR")
	_, reduced := os.LookupEnv("GATEWATCH_REDUCED_MOTION")
	return Options{Plain: noColor, ReducedMotion: reduced || !term.IsTerminal(os.Stdout.Fd())}
}

// Run runs the interactive setup and returns the chosen settings.
func Run(ctx context.Context, deps Deps, opts Options) (Settings, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	m := New(ctx, deps, opts)
	if _, err := tea.NewProgram(m, tea.WithContext(ctx)).Run(); err != nil {
		return Settings{}, fmt.Errorf("run setup: %w", err)
	}
	if m.aborted || !m.finished {
		return Settings{}, ErrAborted
	}
	return m.Settings(), nil
}

// RunDemo runs the whole setup against the demo implementations, for recordings.
func RunDemo(ctx context.Context) error {
	if _, err := Run(ctx, DemoDeps(), OptionsFromEnv()); err != nil {
		return fmt.Errorf("demo: %w", err)
	}
	return nil
}
