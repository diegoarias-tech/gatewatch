package main

import (
	"fmt"
	"runtime"

	"github.com/spf13/cobra"
)

func newVersionCmd(e *env) *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print the version and build details",
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			t := e.theme
			row := func(k, v string) { fmt.Fprintf(e.stdout, "%s %s\n", t.Muted.Render(fmt.Sprintf("%-8s", k)), v) }
			row("version", version)
			row("commit", orUnknown(commit))
			row("built", orUnknown(date))
			row("go", runtime.Version())
			row("platform", runtime.GOOS+"/"+runtime.GOARCH)
			return nil
		},
	}
}

func orUnknown(s string) string {
	if s == "" {
		return "unknown"
	}
	return s
}
