package main

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/diegoarias-tech/gatewatch/internal/daemon"
	"github.com/diegoarias-tech/gatewatch/internal/system"
)

func newStatusCmd(e *env) *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "Show whether the service runs and what it last sent",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			out, _ := e.run.Run(cmd.Context(), "systemctl", "is-active", system.UnitName)
			state := strings.TrimSpace(string(out))
			if state == "" {
				state = "unknown"
			}
			t := e.theme
			style := t.Danger
			if state == "active" {
				style = t.Success
			}
			row := func(k, v string) { fmt.Fprintf(e.stdout, "  %s %s\n", t.Muted.Render(fmt.Sprintf("%-11s", k)), v) }
			row("service", style.Render(state))
			st, err := e.readStatus(e.stateDir())
			if errors.Is(err, daemon.ErrNeverRan) {
				row("daemon", t.Muted.Render("no status written yet"))
				return nil
			}
			if err != nil {
				return fmt.Errorf("read status: %w", err)
			}
			row("version", st.Version)
			row("started", e.when(st.Started))
			row("last alert", e.when(st.LastSent))
			row("pending", fmt.Sprint(st.Pending))
			row("dropped", fmt.Sprint(st.Dropped))
			return nil
		},
	}
}

func (e *env) when(t time.Time) string {
	if t.IsZero() {
		return "never"
	}
	ago := e.now().Sub(t).Round(time.Second)
	return fmt.Sprintf("%s (%s ago)", t.Local().Format("2006-01-02 15:04"), ago)
}
