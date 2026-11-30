// Package state stores the addresses, networks, countries and keys each user has logged in with.
package state

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"github.com/diegoarias-tech/gatewatch/internal/event"
)

// FileName is the history file inside the state directory.
const FileName = "history.json"

const schemaVersion = 1

// Options tunes a Store; zero values take the defaults.
type Options struct {
	// MaxPerUser bounds each kind of entry kept for one user, the least recently seen evicted first.
	MaxPerUser int
	// FlushDelay is how long writes are coalesced before the file is rewritten.
	FlushDelay time.Duration
	Now        func() time.Time
	Logger     *slog.Logger
}

// Login is one successful login as the store records it.
type Login struct {
	User        string
	Addr        netip.Addr
	Geo         event.Geo
	Fingerprint string
	Time        time.Time
}

// Store is the persistent, concurrency-safe history kept in the state directory.
type Store struct {
	path  string
	opts  Options
	mu    sync.Mutex
	doc   document
	dirty bool
	timer *time.Timer
}

type document struct {
	Version int                 `json:"version"`
	Users   map[string]*history `json:"users"`
}

type history struct {
	Addresses entries `json:"addresses,omitempty"`
	Networks  entries `json:"networks,omitempty"`
	Countries entries `json:"countries,omitempty"`
	Keys      entries `json:"keys,omitempty"`
}

// Open loads the history from dir, moving a corrupt file aside and starting fresh.
func Open(dir string, opts Options) (*Store, error) {
	if opts.MaxPerUser <= 0 {
		opts.MaxPerUser = 256
	}
	if opts.FlushDelay <= 0 {
		opts.FlushDelay = 5 * time.Second
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	s := &Store{path: filepath.Join(dir, FileName), opts: opts, doc: emptyDocument()}
	if err := s.load(); err != nil {
		return nil, err
	}
	return s, nil
}

func emptyDocument() document {
	return document{Version: schemaVersion, Users: map[string]*history{}}
}

func (s *Store) load() error {
	data, err := os.ReadFile(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read history: %w", err)
	}
	var doc document
	err = json.Unmarshal(data, &doc)
	if err == nil && doc.Version != schemaVersion {
		err = fmt.Errorf("schema version %d, want %d", doc.Version, schemaVersion)
	}
	if err != nil {
		aside := s.path + ".corrupt-" + s.opts.Now().UTC().Format("20060102T150405Z")
		if rerr := os.Rename(s.path, aside); rerr != nil {
			return fmt.Errorf("move corrupt history aside: %w", rerr)
		}
		s.opts.Logger.Warn("history file unreadable, moved aside and starting fresh", "path", aside, "err", err)
		return nil
	}
	if doc.Users == nil {
		doc.Users = map[string]*history{}
	}
	for user, h := range doc.Users {
		if h == nil {
			delete(doc.Users, user)
		}
	}
	s.doc = doc
	return nil
}

// FirstFromAddress reports whether user has never logged in from addr.
func (s *Store) FirstFromAddress(user string, addr netip.Addr) bool {
	return s.first(user, func(h *history) entries { return h.Addresses }, addr.Unmap().String())
}

// FirstFromNetwork reports whether user has never logged in from the autonomous system asn.
func (s *Store) FirstFromNetwork(user string, asn uint32) bool {
	return asn != 0 && s.first(user, func(h *history) entries { return h.Networks }, networkKey(asn))
}

// FirstFromCountry reports whether user has never logged in from the country code.
func (s *Store) FirstFromCountry(user, code string) bool {
	return code != "" && s.first(user, func(h *history) entries { return h.Countries }, code)
}

// KnownKey reports whether user has logged in with the key fingerprint before.
func (s *Store) KnownKey(user, fingerprint string) bool {
	return fingerprint != "" && !s.first(user, func(h *history) entries { return h.Keys }, fingerprint)
}

func (s *Store) first(user string, pick func(*history) entries, key string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	h, ok := s.doc.Users[user]
	if !ok {
		return true
	}
	_, seen := pick(h)[key]
	return !seen
}

// Record stores a login and schedules a coalesced write.
func (s *Store) Record(l Login) {
	at := l.Time
	if at.IsZero() {
		at = s.opts.Now()
	}
	at = at.UTC()
	s.mu.Lock()
	defer s.mu.Unlock()
	h := s.doc.Users[l.User]
	if h == nil {
		h = &history{}
		s.doc.Users[l.User] = h
	}
	limit := s.opts.MaxPerUser
	if l.Addr.IsValid() {
		h.Addresses = h.Addresses.touch(l.Addr.Unmap().String(), at, limit)
	}
	if l.Geo.ASN != 0 {
		h.Networks = h.Networks.touch(networkKey(l.Geo.ASN), at, limit)
	}
	if l.Geo.CountryCode != "" {
		h.Countries = h.Countries.touch(l.Geo.CountryCode, at, limit)
	}
	if l.Fingerprint != "" {
		h.Keys = h.Keys.touch(l.Fingerprint, at, limit)
	}
	s.dirty = true
	if s.timer == nil {
		s.timer = time.AfterFunc(s.opts.FlushDelay, s.flushLogged)
	}
}

func (s *Store) flushLogged() {
	if err := s.Flush(); err != nil {
		s.opts.Logger.Error("write history", "err", err)
	}
}

// Flush writes pending changes now.
func (s *Store) Flush() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	if !s.dirty {
		return nil
	}
	data, err := json.MarshalIndent(s.doc, "", "  ")
	if err != nil {
		return fmt.Errorf("encode history: %w", err)
	}
	if err := writeAtomic(s.path, data); err != nil {
		return err
	}
	s.dirty = false
	return nil
}

// Close flushes pending changes.
func (s *Store) Close() error { return s.Flush() }

func networkKey(asn uint32) string { return "AS" + strconv.FormatUint(uint64(asn), 10) }
