package spool

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"slices"
	"time"

	"github.com/diegoarias-tech/gatewatch/internal/event"
)

// Run delivers queued messages in order, paced and retried, until ctx ends.
func (s *Spool) Run(ctx context.Context) error {
	var backoff time.Duration
	for {
		seq, ok := s.head()
		if !ok {
			select {
			case <-ctx.Done():
				return nil
			case <-s.wake:
				continue
			}
		}
		msg, err := s.load(seq)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if err := s.deliver(ctx, msg); err != nil {
			if ctx.Err() != nil {
				return nil
			}
			backoff = nextBackoff(backoff, s.opts.MinBackoff, s.opts.MaxBackoff)
			slog.WarnContext(ctx, "deliver message", "seq", seq, "retry_in", backoff, "err", err)
			if s.opts.Wait(ctx, backoff+s.opts.Jitter(backoff)) != nil {
				return nil
			}
			continue
		}
		backoff = 0
		if err := s.done(seq); err != nil {
			return err
		}
		if s.opts.Sent != nil {
			s.opts.Sent(msg)
		}
		if s.opts.Wait(ctx, s.opts.Pace) != nil {
			return nil
		}
	}
}

func nextBackoff(cur, lo, hi time.Duration) time.Duration {
	if cur == 0 {
		return lo
	}
	return min(cur*2, hi)
}

func (s *Spool) head() (uint64, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.queue) == 0 {
		return 0, false
	}
	return s.queue[0], true
}

func (s *Spool) deliver(ctx context.Context, msg Message) error {
	if msg.Digest != nil {
		if err := s.notifier.Digest(ctx, *msg.Digest); err != nil {
			return fmt.Errorf("send digest %d: %w", msg.Seq, err)
		}
		return nil
	}
	inc := *msg.Incident
	s.mu.Lock()
	r, known := s.receipts[inc.Key]
	s.mu.Unlock()
	if known && inc.State != event.StateOpen {
		rec, err := s.notifier.Update(ctx, r.Receipt, inc)
		if err != nil {
			return fmt.Errorf("update incident %s: %w", inc.Key, err)
		}
		if rec == r.Receipt {
			return nil
		}
		return s.saveReceipt(inc.Key, receipt{Receipt: rec, Opened: r.Opened})
	}
	rec, err := s.notifier.Open(ctx, inc)
	if err != nil {
		return fmt.Errorf("open incident %s: %w", inc.Key, err)
	}
	return s.saveReceipt(inc.Key, receipt{Receipt: rec, Opened: s.opts.Now()})
}

func (s *Spool) saveReceipt(key string, r receipt) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cutoff := s.opts.Now().Add(-s.opts.ReceiptTTL)
	next := maps.Clone(s.receipts)
	maps.DeleteFunc(next, func(_ string, r receipt) bool { return r.Opened.Before(cutoff) })
	next[key] = r
	if err := writeAtomic(s.dir, receiptsFile, next); err != nil {
		return err
	}
	s.receipts = next
	return nil
}

func (s *Spool) done(seq uint64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.remove(seq); err != nil {
		return err
	}
	if i := slices.Index(s.queue, seq); i >= 0 {
		s.queue = slices.Delete(s.queue, i, i+1)
	}
	delete(s.info, seq)
	s.settle()
	return nil
}
