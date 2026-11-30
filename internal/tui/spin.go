package tui

import (
	"time"

	tea "charm.land/bubbletea/v2"
)

type spinMsg struct{ id int }

type spinner struct {
	id    int
	frame int
}

func (s *spinner) start() tea.Cmd {
	s.id++
	return s.tick()
}

func (s *spinner) tick() tea.Cmd {
	id := s.id
	return tea.Tick(80*time.Millisecond, func(time.Time) tea.Msg { return spinMsg{id: id} })
}

func (s *spinner) step(msg spinMsg, running bool) tea.Cmd {
	if msg.id != s.id || !running {
		return nil
	}
	s.frame = (s.frame + 1) % len(spinnerFrames)
	return s.tick()
}

func (s *spinner) view(t Theme) string { return t.Accent.Render(spinnerFrames[s.frame]) }
