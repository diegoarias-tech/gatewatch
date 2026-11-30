// Package files reports changes to the paths an intruder edits to get in or stay in.
package files

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"time"

	"github.com/fsnotify/fsnotify"

	"github.com/diegoarias-tech/gatewatch/internal/event"
	"github.com/diegoarias-tech/gatewatch/internal/source"
)

var _ source.Source = (*Source)(nil)

const sourceName = "files"

// DefaultDebounce is how long a burst of writes is left to settle before the paths are compared.
const DefaultDebounce = 500 * time.Millisecond

// Source watches the persistence and access paths of a host and emits event.KindFileChange.
type Source struct {
	root     string
	extra    []string
	debounce time.Duration
	now      func() time.Time
	log      *slog.Logger
}

// New returns a Source watching the host as seen under root, "/" in production.
func New(root string, extra []string, debounce time.Duration, now func() time.Time, log *slog.Logger) *Source {
	if debounce <= 0 {
		debounce = DefaultDebounce
	}
	return &Source{root: root, extra: extra, debounce: debounce, now: now, log: log}
}

// Name implements source.Source.
func (s *Source) Name() string { return sourceName }

// Run implements source.Source; the state at start is the baseline and produces no event.
func (s *Source) Run(ctx context.Context, emit func(event.Event)) error {
	w, err := fsnotify.NewWatcher()
	if err != nil {
		return fmt.Errorf("start watcher: %w", err)
	}
	defer w.Close()

	targets := s.targets()
	s.watch(w, targets)
	prev := take(s.root, targets)

	timer := time.NewTimer(s.debounce)
	timer.Stop()
	defer timer.Stop()
	var b batch
	for {
		select {
		case <-ctx.Done():
			return nil
		case err, ok := <-w.Errors:
			if !ok {
				return errors.New("watcher closed")
			}
			s.log.Warn("file watcher", "err", err)
			timer.Reset(s.debounce)
		case _, ok := <-w.Events:
			if !ok {
				return errors.New("watcher closed")
			}
			b.seen(s.root, s.now(), false)
			timer.Reset(s.debounce)
		case <-timer.C:
			b.seen(s.root, s.now(), true)
			targets = s.targets()
			s.watch(w, targets)
			cur := take(s.root, targets)
			evs := diff(prev, cur, s.now())
			b.tag(s.root, evs)
			for _, e := range evs {
				emit(e)
			}
			prev = cur
			b = batch{}
		}
	}
}

// batch is one burst of writes the debounce gathers, with the package manager seen running during it.
type batch struct {
	start   time.Time
	updater string
}

// seen looks for a running package manager when the burst starts and again when it settles.
func (b *batch) seen(root string, now time.Time, settled bool) {
	first := b.start.IsZero()
	if first {
		b.start = now
	}
	if b.updater == "" && (first || settled) {
		b.updater = runningUpdater(root)
	}
}

// tag marks evs as made during the package manager's run, naming what it installed.
func (b *batch) tag(root string, evs []event.Event) {
	if b.updater == "" || len(evs) == 0 {
		return
	}
	pkgs := recentPackages(root, b.updater, b.start.Add(-packageLookback))
	for i := range evs {
		evs[i].Updater, evs[i].Packages = b.updater, pkgs
	}
}

// targets recomputes the watch list, so accounts added to /etc/passwd are picked up.
func (s *Source) targets() []target {
	passwd, err := os.ReadFile(filepath.Join(s.root, "/etc/passwd"))
	if err != nil {
		s.log.Debug("read passwd", "err", err)
	}
	return buildTargets(loginAccounts(passwd), s.extra, s.wantsDirs())
}

func (s *Source) wantsDirs() []string {
	const base = "/etc/systemd/system"
	des, err := os.ReadDir(filepath.Join(s.root, base))
	if err != nil {
		return nil
	}
	var dirs []string
	for _, de := range des {
		if de.IsDir() && isWantsDir(de.Name()) {
			dirs = append(dirs, path.Join(base, de.Name()))
		}
	}
	return dirs
}

// watch adds every directory that holds a target, or its nearest existing ancestor, so atomic renames and new directories are seen.
func (s *Source) watch(w *fsnotify.Watcher, targets []target) {
	for _, t := range targets {
		dirs := []string{path.Dir(t.path)}
		if t.dir {
			dirs = append(dirs, t.path)
		}
		for _, d := range dirs {
			s.watchNearest(w, d)
		}
	}
}

func (s *Source) watchNearest(w *fsnotify.Watcher, dir string) {
	for {
		err := w.Add(filepath.Join(s.root, dir))
		if err == nil || !errors.Is(err, fs.ErrNotExist) || dir == "/" {
			if err != nil {
				s.log.Debug("watch directory", "path", dir, "err", err)
			}
			return
		}
		dir = path.Dir(dir)
	}
}
