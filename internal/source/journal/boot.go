package journal

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/diegoarias-tech/gatewatch/internal/event"
)

const (
	bootIDPath = "/proc/sys/kernel/random/boot_id"
	bootIDFile = "boot_id"
)

// orderlyShutdown lists the messages systemd writes only when a boot ends on purpose.
var orderlyShutdown = []string{
	"Journal stopped",
	"Reached target System Power Off",
	"Reached target System Reboot",
	"Reached target System Halt",
	"Reached target Power-Off",
	"Reached target Reboot",
	"Reached target Halt",
	"Reached target Kexec",
	"Reached target System Shutdown",
	"Reached target Shutdown",
}

func readBootID() (string, error) {
	b, err := os.ReadFile(bootIDPath)
	if err != nil {
		return "", fmt.Errorf("read boot id: %w", err)
	}
	return strings.TrimSpace(string(b)), nil
}

// checkBoot emits a boot event when the boot id differs from the one stored, then stores the current one.
func (s *Source) checkBoot(ctx context.Context, emit func(event.Event)) error {
	id, err := s.cfg.BootID()
	if err != nil {
		return err
	}
	path := filepath.Join(s.cfg.StateDir, bootIDFile)
	prev, err := os.ReadFile(path) //nolint:gosec // G304: a constant file name under the configured state directory
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("read stored boot id: %w", err)
	}
	stored := strings.TrimSpace(string(prev))
	if stored != "" && stored != id {
		detail, err := s.previousBootEnd(ctx)
		if errors.Is(err, ErrNoJournalctl) {
			return err
		}
		if err != nil {
			s.cfg.Logger.WarnContext(ctx, "previous boot unreadable", "err", err)
		}
		emit(event.Event{Kind: event.KindBoot, Time: s.cfg.Now().UTC(), Source: Name, Service: "systemd", Detail: detail})
	}
	if err := os.WriteFile(path, []byte(id+"\n"), 0o600); err != nil {
		return fmt.Errorf("store boot id: %w", err)
	}
	return nil
}

// previousBootEnd says how the last boot ended; a host with a volatile journal keeps no previous boot, so that reads as unknown.
func (s *Source) previousBootEnd(ctx context.Context) (string, error) {
	clean, err := s.previousBootClean(ctx)
	switch {
	case err != nil:
		return event.BootUnknown, err
	case clean:
		return event.BootClean, nil
	default:
		return event.BootUnclean, nil
	}
}

func (s *Source) previousBootClean(ctx context.Context) (bool, error) {
	proc, err := s.cfg.Run(ctx, "-b", "-1", "-n", "200", "-o", "json")
	if err != nil {
		return false, fmt.Errorf("read previous boot: %w", err)
	}
	clean := false
	sc := bufio.NewScanner(proc.Stdout())
	sc.Buffer(make([]byte, 0, 64*1024), maxLineBytes)
	for sc.Scan() {
		e, err := parseEntry(sc.Bytes())
		if err != nil {
			continue
		}
		if isOrderlyShutdown(string(e.Message)) {
			clean = true
		}
	}
	if err := errors.Join(sc.Err(), proc.Wait()); err != nil {
		return false, fmt.Errorf("read previous boot: %w", err)
	}
	return clean, nil
}

func isOrderlyShutdown(msg string) bool {
	for _, m := range orderlyShutdown {
		if strings.HasPrefix(msg, m) {
			return true
		}
	}
	return false
}
