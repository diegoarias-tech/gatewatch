package main

import (
	"fmt"
	"io"

	"github.com/diegoarias-tech/gatewatch/internal/system"
	"github.com/diegoarias-tech/gatewatch/internal/tui"
)

func printStep(w io.Writer, t tui.Theme, s system.Step) {
	switch {
	case s.Err != nil:
		fmt.Fprintf(w, "  %s %s\n", t.Danger.Render("✗"), s.Name)
	case s.Changed:
		fmt.Fprintf(w, "  %s %s\n", t.Success.Render("✓"), s.Name)
	default:
		fmt.Fprintf(w, "  %s %s\n", t.Muted.Render("○"), t.Muted.Render(s.Name))
	}
}

func printCheck(w io.Writer, t tui.Theme, c system.Check) {
	glyph := t.Success.Render("✓")
	switch c.Status {
	case system.Warn:
		glyph = t.Warning.Render("!")
	case system.Fail:
		glyph = t.Danger.Render("✗")
	}
	fmt.Fprintf(w, "  %s %s\n", glyph, t.Text.Render(c.Name))
	if c.Detail != "" {
		fmt.Fprintf(w, "    %s\n", t.Muted.Render(c.Detail))
	}
	if c.Fix != "" {
		fmt.Fprintf(w, "    %s %s\n", t.Accent.Render("fix"), c.Fix)
	}
}
