package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
)

type stepDoneMsg struct {
	index int
	err   error
}

type install struct {
	steps []Step
	done  int
	err   error
	spin  spinner
}

func (i *install) title() string { return "Install" }

func (i *install) keys() []hint {
	switch {
	case i.err != nil:
		return []hint{{"enter", "try again"}, keyBack, keyQuit}
	case i.running():
		return []hint{keyQuit}
	}
	return []hint{keyContinue}
}

func (i *install) running() bool { return i.err == nil && i.done < len(i.steps) }

func (i *install) init(m *Model) tea.Cmd {
	i.steps = m.deps.Installer.Steps(m.settings)
	i.done, i.err = 0, nil
	return tea.Batch(i.spin.start(), i.run(m, 0))
}

func (i *install) run(m *Model, n int) tea.Cmd {
	if n >= len(i.steps) {
		return nil
	}
	ctx, st := m.ctx, i.steps[n]
	return func() tea.Msg { return stepDoneMsg{index: n, err: st.Run(ctx)} }
}

func (i *install) update(m *Model, msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case spinMsg:
		return i.spin.step(msg, i.running())
	case stepDoneMsg:
		if msg.err != nil {
			i.err = msg.err
			return nil
		}
		i.done = msg.index + 1
		return i.run(m, i.done)
	case tea.KeyPressMsg:
		switch msg.String() {
		case "enter":
			if i.err != nil {
				return i.init(m)
			}
			if !i.running() {
				return next
			}
		case "esc":
			if i.err != nil {
				return back
			}
		}
	}
	return nil
}

func (i *install) view(m *Model) string {
	t := m.theme
	rows := make([][]string, len(i.steps))
	for n, st := range i.steps {
		name := sentence(st.Name)
		switch {
		case n < i.done:
			rows[n] = []string{t.Success.Render(glyphOK), t.Text.Render(name)}
		case n == i.done && i.err != nil:
			rows[n] = []string{t.Danger.Render(glyphFail), t.Text.Render(name)}
		case n == i.done:
			rows[n] = []string{i.spin.view(t), t.Text.Render(name)}
		default:
			rows[n] = []string{t.Muted.Render(glyphOff), t.Muted.Render(name)}
		}
	}
	var summary string
	switch {
	case i.err != nil:
		summary = t.Danger.Render(fmt.Sprintf("Stopped at step %d of %d", i.done+1, len(i.steps)))
	case i.running():
		summary = t.Muted.Render(fmt.Sprintf("Installing, step %d of %d", i.done+1, len(i.steps)))
	default:
		summary = t.Success.Render("Installed") + t.Muted.Render(", gatewatch is running")
	}
	lines := []string{summary, ""}
	for n, row := range columns(rows) {
		lines = append(lines, row)
		if n == i.done && i.err != nil {
			lines = append(lines, strings.Repeat(" ", 1+gutter)+t.Muted.Render(i.err.Error()))
		}
	}
	return strings.Join(lines, "\n")
}

func sentence(s string) string {
	r := []rune(s)
	if len(r) == 0 {
		return s
	}
	return strings.ToUpper(string(r[0])) + string(r[1:])
}
