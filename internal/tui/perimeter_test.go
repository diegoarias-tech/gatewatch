package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"
)

func TestPerimeterGolden(t *testing.T) {
	cases := []struct {
		name string
		at   float64
		w, h int
		calm bool
	}{
		{"start", 0, 40, 16, false},
		{"swept", 3.5, 40, 16, false},
		{"narrow", 1.7, 30, 11, false},
		{"calm", 1.3, 20, 9, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := drawPerimeter(c.at, c.w, c.h, c.calm)
			rows := f.rows()
			if len(rows) != c.h {
				t.Fatalf("%d rows, want %d", len(rows), c.h)
			}
			for i, r := range rows {
				if w := ansi.StringWidth(r); w != c.w {
					t.Errorf("row %d is %d wide, want %d", i, w, c.w)
				}
			}
			golden.RequireEqual(t, strings.Join(rows, "\n"))
		})
	}
}

func TestPerimeterIsPure(t *testing.T) {
	a := drawPerimeter(2.2, 40, 16, false).rows()
	b := drawPerimeter(2.2, 40, 16, false).rows()
	if strings.Join(a, "\n") != strings.Join(b, "\n") {
		t.Fatal("same time drew two different frames")
	}
	if strings.Join(a, "\n") == strings.Join(drawPerimeter(2.6, 40, 16, false).rows(), "\n") {
		t.Fatal("the sweep did not move")
	}
}

func TestPerimeterPlainHasNoColor(t *testing.T) {
	out := drawPerimeter(1, 30, 11, false).render(NewTheme(true, true), true)
	if strings.Contains(out, "\x1b[") {
		t.Fatal("plain perimeter carries escape codes")
	}
	colored := drawPerimeter(1, 30, 11, false).render(NewTheme(true, false), false)
	if !strings.Contains(colored, "\x1b[") {
		t.Fatal("colored perimeter carries no escape codes")
	}
}

func TestSplashReducedMotionIsStill(t *testing.T) {
	m := New(t.Context(), instantDeps(), Options{ReducedMotion: true})
	if cmd := m.screens[0].init(m); cmd != nil {
		t.Fatal("reduced motion started a tick")
	}
	first := m.screens[0].view(m)
	m.screens[0].update(m, revealMsg{})
	if m.screens[0].view(m) != first {
		t.Fatal("reduced motion splash changed between frames")
	}
}

func TestSplashAnimates(t *testing.T) {
	m := New(t.Context(), instantDeps(), Options{Plain: true})
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 24})
	if cmd := m.screens[0].init(m); cmd == nil {
		t.Fatal("motion splash started no tick")
	}
	first := m.screens[0].view(m)
	for range 5 {
		m.screens[0].update(m, revealMsg{})
	}
	if m.screens[0].view(m) == first {
		t.Fatal("splash did not move after five frames")
	}
}

func TestSplashFitsEveryWidth(t *testing.T) {
	for _, w := range []int{48, 60, 80, 100, 140} {
		m := New(t.Context(), instantDeps(), Options{Plain: true, ReducedMotion: true})
		m.Update(tea.WindowSizeMsg{Width: w, Height: 24})
		lines := strings.Split(ansi.Strip(m.View().Content), "\n")
		if len(lines) > 24 {
			t.Errorf("width %d: %d lines", w, len(lines))
		}
		for i, l := range lines {
			if lw := ansi.StringWidth(l); lw > w {
				t.Errorf("width %d: line %d is %d wide", w, i, lw)
			}
		}
	}
}
