// Package journal reads SSH logins, privilege changes, account changes and boots from the systemd journal.
package journal

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/diegoarias-tech/gatewatch/internal/event"
)

// Name is the source name carried by every event this package emits.
const Name = "journal"

// Identifiers are the SYSLOG_IDENTIFIER values the source follows.
var Identifiers = []string{
	"sshd", "sshd-session", "sshd-auth",
	"sudo", "su",
	"useradd", "usermod", "userdel", "groupadd", "groupmod", "groupdel", "gpasswd",
	"passwd", "chpasswd", "chage",
}

const (
	cursorFile = "journal.cursor"
	// saveEvery bounds what a crash can replay: the position read is saved at least this often while entries arrive.
	saveEvery    = 5 * time.Second
	minBackoff   = time.Second
	maxBackoff   = time.Minute
	maxLineBytes = 1 << 20
)

// Config wires the source to the host; every field but StateDir defaults to the real host.
type Config struct {
	StateDir string
	Run      Runner
	BootID   func() (string, error)
	Now      func() time.Time
	Wait     func(ctx context.Context, d time.Duration) error
	Logger   *slog.Logger
}

// Source follows the journal and emits one event per message it understands.
type Source struct {
	cfg Config
}

// New returns a journal source; StateDir is required.
func New(cfg Config) (*Source, error) {
	if cfg.StateDir == "" {
		return nil, errors.New("journal: state directory is required")
	}
	if cfg.Run == nil {
		cfg.Run = ExecRunner
	}
	if cfg.BootID == nil {
		cfg.BootID = readBootID
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.Wait == nil {
		cfg.Wait = sleep
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	return &Source{cfg: cfg}, nil
}

// Name implements source.Source.
func (s *Source) Name() string { return Name }

// Run implements source.Source: it reports a new boot, then follows the journal, restarting journalctl with backoff when it exits.
func (s *Source) Run(ctx context.Context, emit func(event.Event)) error {
	if err := s.checkBoot(ctx, emit); err != nil {
		if errors.Is(err, ErrNoJournalctl) {
			return err
		}
		s.cfg.Logger.WarnContext(ctx, "boot check failed", "err", err)
	}
	var last string
	backoff := minBackoff
	for ctx.Err() == nil {
		cursor, err := s.follow(ctx, last, emit)
		if errors.Is(err, ErrNoJournalctl) {
			return err
		}
		if cursor != last {
			last = cursor
			backoff = minBackoff
		}
		if ctx.Err() != nil {
			break
		}
		s.cfg.Logger.WarnContext(ctx, "journalctl exited, restarting", "err", err, "backoff", backoff)
		if err := s.cfg.Wait(ctx, backoff); err != nil {
			break
		}
		backoff = min(backoff*2, maxBackoff)
	}
	return nil
}

// followArgs builds the journalctl command line; lines=0 on a first run keeps history from being replayed.
func followArgs(cursorPath string, firstRun bool) []string {
	args := []string{"--output=json", "--follow", "--cursor-file=" + cursorPath}
	if firstRun {
		args = append(args, "--lines=0")
	}
	for _, id := range Identifiers {
		args = append(args, "SYSLOG_IDENTIFIER="+id)
	}
	return args
}

// follow runs journalctl once and returns the last cursor it saw.
func (s *Source) follow(ctx context.Context, last string, emit func(event.Event)) (string, error) {
	path := filepath.Join(s.cfg.StateDir, cursorFile)
	firstRun, err := s.prepareCursor(path, last)
	if err != nil {
		return last, err
	}
	proc, err := s.cfg.Run(ctx, followArgs(path, firstRun)...)
	if err != nil {
		return last, fmt.Errorf("start journal follow: %w", err)
	}
	sc := bufio.NewScanner(proc.Stdout())
	sc.Buffer(make([]byte, 0, 64*1024), maxLineBytes)
	saved, savedAt := last, s.cfg.Now()
	for sc.Scan() {
		e, err := parseEntry(sc.Bytes())
		if err != nil {
			s.cfg.Logger.DebugContext(ctx, "skip journal line", "err", err)
			continue
		}
		if ev, ok := toEvent(e); ok {
			emit(ev)
		}
		if e.Cursor != "" {
			last = e.Cursor
		}
		if now := s.cfg.Now(); last != saved && now.Sub(savedAt) >= saveEvery {
			s.save(ctx, path, last)
			saved, savedAt = last, now
		}
	}
	scanErr := sc.Err()
	waitErr := proc.Wait()
	if last != saved {
		s.save(ctx, path, last)
	}
	return last, errors.Join(scanErr, waitErr)
}

// save writes the position read so a restart resumes after it; journalctl writes it only on a clean exit, and it is killed.
func (s *Source) save(ctx context.Context, path, cursor string) {
	if err := writeCursor(path, cursor); err != nil {
		s.cfg.Logger.WarnContext(ctx, "save journal position", "err", err)
	}
}

func writeCursor(path, cursor string) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), cursorFile+".*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.WriteString(cursor); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// prepareCursor puts the position read in memory over the file, and reports a first run when there is neither.
func (s *Source) prepareCursor(path, last string) (bool, error) {
	if last != "" {
		if err := writeCursor(path, last); err != nil {
			return false, fmt.Errorf("write cursor file: %w", err)
		}
		return false, nil
	}
	_, err := os.Stat(path)
	switch {
	case err == nil:
		return false, nil
	case errors.Is(err, fs.ErrNotExist):
		return true, nil
	default:
		return false, fmt.Errorf("stat cursor file: %w", err)
	}
}

func toEvent(e entry) (event.Event, bool) {
	ev, ok := Parse(e.Identifier, string(e.Message))
	if !ok {
		return event.Event{}, false
	}
	ev.Time = e.time()
	ev.Source = Name
	ev.PID = e.pid()
	ev.Cursor = e.Cursor
	return ev, true
}

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
