package daemon

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/diegoarias-tech/gatewatch/internal/event"
	"github.com/diegoarias-tech/gatewatch/internal/source"
	"github.com/diegoarias-tech/gatewatch/internal/source/journal"
)

type backoff struct {
	min, max time.Duration
}

func supervise(ctx context.Context, src source.Source, emit func(event.Event), b backoff, wait func(context.Context, time.Duration) error, log *slog.Logger) error {
	delay := b.min
	for {
		err := src.Run(ctx, emit)
		if ctx.Err() != nil {
			return nil
		}
		if errors.Is(err, journal.ErrNoJournalctl) {
			return fmt.Errorf("source %s: %w: install systemd's journalctl or run gatewatch on a systemd host", src.Name(), err)
		}
		log.Warn("source stopped, restarting", "source", src.Name(), "err", err, "in", delay)
		if err := wait(ctx, delay); err != nil {
			return nil
		}
		delay = min(delay*2, b.max)
	}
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
