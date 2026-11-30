package main

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/diegoarias-tech/gatewatch/internal/config"
	"github.com/diegoarias-tech/gatewatch/internal/system"
)

func newDoctorCmd(e *env) *cobra.Command {
	return &cobra.Command{
		Use:   "doctor",
		Short: "Check the install and say what to fix",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			d := system.Doctor{Root: e.root, Run: e.run, Slack: e.doctorSlack}
			failed := 0
			for _, c := range d.Checks(cmd.Context()) {
				printCheck(e.stdout, e.theme, c)
				if c.Status == system.Fail {
					failed++
				}
			}
			if failed > 0 {
				return &exitError{code: exitInvalid, err: fmt.Errorf("%d %s failed", failed, plural(failed, "check", "checks"))}
			}
			fmt.Fprintln(e.stdout, e.theme.Success.Render("\nAll good."))
			return nil
		},
	}
}

func (e *env) doctorSlack(ctx context.Context, cfg config.Config) error {
	secret, err := e.secret(cfg.Slack.Mode)
	if err != nil {
		return err
	}
	n, err := e.notifier(cfg.Slack.Mode, cfg.Slack.Channel, secret)
	if err != nil {
		return err
	}
	return n.Verify(ctx)
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}
