package main

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/diegoarias-tech/gatewatch/internal/config"
	"github.com/diegoarias-tech/gatewatch/internal/notify"
)

func newTestCmd(e *env) *cobra.Command {
	return &cobra.Command{
		Use:   "test",
		Short: "Post a test message to Slack and edit it once",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := e.loadConfig()
			if err != nil {
				return err
			}
			secret, err := e.secret(cfg.Slack.Mode)
			if err != nil {
				return err
			}
			n, err := e.notifier(cfg.Slack.Mode, cfg.Slack.Channel, secret)
			if err != nil {
				return err
			}
			if err := sendTest(cmd.Context(), n); err != nil {
				return &exitError{code: exitInvalid, err: err}
			}
			if cfg.Slack.Mode == config.ModeWebhook {
				fmt.Fprintln(e.stdout, "Posted a test message through the webhook.")
			} else {
				fmt.Fprintf(e.stdout, "Posted a test message to %s and edited it once.\n", cfg.Slack.Channel)
			}
			return nil
		},
	}
}

func sendTest(ctx context.Context, t notify.Tester) error {
	if err := t.SendTest(ctx); err != nil {
		return fmt.Errorf("send the test message: %w", err)
	}
	return nil
}
