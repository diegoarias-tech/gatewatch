package main

import (
	"github.com/spf13/cobra"

	"github.com/diegoarias-tech/gatewatch/internal/source/pam"
)

func newPAMHookCmd(e *env) *cobra.Command {
	return &cobra.Command{
		Use:    "pam-hook",
		Short:  "Record an SSH session for the watcher (called by PAM)",
		Hidden: true,
		RunE: func(*cobra.Command, []string) error {
			_ = pam.Hook(pam.DefaultInbox, e.getenv, e.now())
			return nil
		},
		DisableFlagParsing: true,
	}
}
