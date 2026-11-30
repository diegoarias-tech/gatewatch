package spool

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/diegoarias-tech/gatewatch/internal/event"
	"github.com/diegoarias-tech/gatewatch/internal/notify"
)

// Options tunes pacing, retries and size.
type Options struct {
	// MaxMessages bounds the queue; past it the oldest Info message is dropped first.
	MaxMessages int
	Pace        time.Duration
	MinBackoff  time.Duration
	MaxBackoff  time.Duration
	ReceiptTTL  time.Duration
	Now         func() time.Time
	// Wait blocks for d or until ctx ends; tests replace it to run without real time.
	Wait   func(ctx context.Context, d time.Duration) error
	Jitter func(d time.Duration) time.Duration
	// Sent, when set, is called by Run after each message is delivered and removed from the queue.
	Sent func(Message)
}

func (o *Options) defaults() {
	if o.MaxMessages <= 0 {
		o.MaxMessages = 1000
	}
	if o.Pace <= 0 {
		o.Pace = time.Second
	}
	if o.MinBackoff <= 0 {
		o.MinBackoff = time.Second
	}
	if o.MaxBackoff <= 0 {
		o.MaxBackoff = 5 * time.Minute
	}
	if o.ReceiptTTL <= 0 {
		o.ReceiptTTL = 24 * time.Hour
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Wait == nil {
		o.Wait = wait
	}
	if o.Jitter == nil {
		o.Jitter = func(d time.Duration) time.Duration { return rand.N(d/2 + 1) } //nolint:gosec // G404: retry jitter only spreads load and needs no crypto randomness
	}
}

func wait(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

const (
	seqFile      = "seq"
	receiptsFile = "receipts.json"
	msgPrefix    = "msg-"
	msgSuffix    = ".json"
)

type receipt struct {
	notify.Receipt
	Opened time.Time `json:"opened"`
}

// Spool is a directory of messages waiting to be delivered in order.
type Spool struct {
	dir      string
	notifier notify.Notifier
	opts     Options
	wake     chan struct{}

	mu       sync.Mutex
	seq      uint64
	queue    []uint64
	info     map[uint64]bool
	receipts map[string]receipt
	dropped  int
	// empty is closed while the queue is empty.
	empty chan struct{}
}

// Open loads the spool in dir, creating it if needed.
func Open(dir string, n notify.Notifier, opts Options) (*Spool, error) {
	opts.defaults()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("create spool %s: %w", dir, err)
	}
	s := &Spool{dir: dir, notifier: n, opts: opts, wake: make(chan struct{}, 1), info: make(map[uint64]bool), receipts: make(map[string]receipt), empty: make(chan struct{})}
	if err := readJSON(filepath.Join(dir, seqFile), &s.seq); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	if err := readJSON(filepath.Join(dir, receiptsFile), &s.receipts); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("read spool %s: %w", dir, err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") && strings.Contains(e.Name(), ".tmp-") {
			if err := os.Remove(filepath.Join(dir, e.Name())); err != nil {
				return nil, fmt.Errorf("remove leftover %s: %w", e.Name(), err)
			}
			continue
		}
		var seq uint64
		if _, err := fmt.Sscanf(e.Name(), msgPrefix+"%d"+msgSuffix, &seq); err != nil || !strings.HasSuffix(e.Name(), msgSuffix) {
			continue
		}
		m, err := s.load(seq)
		if err != nil {
			return nil, err
		}
		s.queue = append(s.queue, seq)
		s.info[seq] = m.info()
		s.seq = max(s.seq, seq)
	}
	slices.Sort(s.queue)
	s.settle()
	return s, nil
}

// settle keeps empty closed exactly while the queue is empty; the caller holds mu.
func (s *Spool) settle() {
	select {
	case <-s.empty:
		if len(s.queue) > 0 {
			s.empty = make(chan struct{})
		}
	default:
		if len(s.queue) == 0 {
			close(s.empty)
		}
	}
}

// Flush blocks until Run has delivered every queued message, or ctx ends.
func (s *Spool) Flush(ctx context.Context) error {
	s.mu.Lock()
	empty := s.empty
	s.mu.Unlock()
	select {
	case <-empty:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Dropped reports how many messages were discarded because the spool was full.
func (s *Spool) Dropped() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.dropped
}

// Len reports how many messages wait to be sent.
func (s *Spool) Len() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.queue)
}

// Enqueue stores msg durably and returns once it is on disk.
func (s *Spool) Enqueue(ctx context.Context, msg Message) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if (msg.Incident == nil) == (msg.Digest == nil) {
		return errors.New("spool: a message carries exactly one incident or digest")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	msg.Seq = s.seq + 1
	if err := writeAtomic(s.dir, seqFile, msg.Seq); err != nil {
		return err
	}
	s.seq = msg.Seq
	if err := writeAtomic(s.dir, msgName(msg.Seq), msg); err != nil {
		return err
	}
	s.queue = append(s.queue, msg.Seq)
	s.info[msg.Seq] = msg.info()
	for len(s.queue) > s.opts.MaxMessages {
		if err := s.dropOne(); err != nil {
			return err
		}
	}
	s.settle()
	select {
	case s.wake <- struct{}{}:
	default:
	}
	return nil
}

// Incident enqueues inc, so a Spool can stand as the rules engine's sink.
func (s *Spool) Incident(ctx context.Context, inc event.Incident) error {
	return s.Enqueue(ctx, IncidentMessage(inc))
}

// Digest enqueues d, so a Spool can stand as the rules engine's sink.
func (s *Spool) Digest(ctx context.Context, d event.Digest) error {
	return s.Enqueue(ctx, DigestMessage(d))
}

func (s *Spool) dropOne() error {
	i := slices.IndexFunc(s.queue, func(seq uint64) bool { return s.info[seq] })
	if i < 0 {
		i = 0
	}
	seq := s.queue[i]
	if err := s.remove(seq); err != nil {
		return err
	}
	s.queue = slices.Delete(s.queue, i, i+1)
	delete(s.info, seq)
	s.dropped++
	return nil
}

func msgName(seq uint64) string { return fmt.Sprintf("%s%020d%s", msgPrefix, seq, msgSuffix) }

func (s *Spool) load(seq uint64) (Message, error) {
	var m Message
	err := readJSON(filepath.Join(s.dir, msgName(seq)), &m)
	return m, err
}

func (s *Spool) remove(seq uint64) error {
	if err := os.Remove(filepath.Join(s.dir, msgName(seq))); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("remove message %d: %w", seq, err)
	}
	return syncDir(s.dir)
}
