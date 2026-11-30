package main

import (
	"bufio"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/diegoarias-tech/gatewatch/internal/system"
)

func newUninstallCmd(e *env) *cobra.Command {
	var purge, yes bool
	cmd := &cobra.Command{
		Use:   "uninstall",
		Short: "Stop the service and remove what setup installed",
		Long:  "Stop gatewatch and remove what setup installed. Files the package owns stay; --purge also removes the configuration, the secret and the state.",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := requireRoot(e, "uninstall"); err != nil {
				return err
			}
			if !yes {
				ok, err := e.confirm(purge)
				if err != nil {
					return err
				}
				if !ok {
					fmt.Fprintln(e.stderr, "Nothing was removed.")
					return nil
				}
			}
			in := e.installer(func(s system.Step) { printStep(e.stderr, e.theme, s) })
			if _, err := in.Uninstall(cmd.Context(), purge); err != nil {
				return fmt.Errorf("uninstall: %w", err)
			}
			removed := "Removed the service, its drop-ins and the PAM hook."
			if purge {
				removed = "Removed the service, its drop-ins, the PAM hook, the configuration, the secret and the state."
			}
			fmt.Fprintln(e.stdout, removed)
			fmt.Fprintf(e.stdout, "The package stays installed: remove it with %s.\n", e.removeCommand())
			return nil
		},
	}
	cmd.Flags().BoolVar(&purge, "purge", false, "also remove the configuration, the secret and the state")
	cmd.Flags().BoolVar(&yes, "yes", false, "do not ask for confirmation")
	return cmd
}

func (e *env) confirm(purge bool) (bool, error) {
	if !e.isTTY() {
		return false, invalid("uninstall asks for confirmation: pass --yes to run it without a terminal")
	}
	q := "Remove gatewatch from this server?"
	if purge {
		q = "Remove gatewatch, its configuration, its secret and its state?"
	}
	fmt.Fprintf(e.stderr, "%s [y/N] ", q)
	line, err := bufio.NewReader(e.stdin).ReadString('\n')
	if err != nil && line == "" {
		return false, nil
	}
	a := strings.ToLower(strings.TrimSpace(line))
	return a == "y" || a == "yes", nil
}

func (e *env) removeCommand() string {
	d, err := system.DetectDistro(e.root)
	switch {
	case err != nil:
		return "apt remove gatewatch or pacman -R gatewatch"
	case d.Family == system.FamilyArch:
		return "pacman -R gatewatch"
	}
	return "apt remove gatewatch"
}
