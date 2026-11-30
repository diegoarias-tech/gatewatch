package rules

import (
	"bufio"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/diegoarias-tech/gatewatch/internal/event"
	"github.com/diegoarias-tech/gatewatch/internal/source/journal"
)

func TestOneAttemptPerConnection(t *testing.T) {
	journalData := filepath.Join("..", "source", "journal", "testdata")
	tests := []struct {
		name     string
		file     string
		from, to int
		attempts map[string]int
		invalid  int
	}{
		{name: "pam_unix, failed password and maximum attempts on one connection", file: filepath.Join(journalData, "debian12.jsonl"), from: 4, to: 6, attempts: map[string]int{"198.51.100.24": 1}},
		{name: "two invalid users a second apart on two ports", file: filepath.Join(journalData, "debian12.jsonl"), from: 2, to: 3, attempts: map[string]int{"198.51.100.23": 2}, invalid: 2},
		{name: "every failure in a debian 12 journal", file: filepath.Join(journalData, "debian12.jsonl"), from: 1, to: 14, attempts: map[string]int{"198.51.100.23": 2, "198.51.100.24": 1, "192.0.2.40": 1}, invalid: 2},
		{name: "sshd-session and sshd-auth lines a second apart from two addresses", file: filepath.Join(journalData, "debian13.jsonl"), from: 1, to: 99, attempts: map[string]int{"198.51.100.77": 1, "198.51.100.78": 1}, invalid: 1},
		{name: "connection closed by an invalid user", file: filepath.Join(journalData, "ubuntu2404.jsonl"), from: 1, to: 99, attempts: map[string]int{"203.0.113.99": 1}, invalid: 1},
		{name: "connection closed by an authenticating user", file: filepath.Join(journalData, "arch.jsonl"), from: 1, to: 99, attempts: map[string]int{"100.64.0.3": 1}},
		{name: "invalid user, pam_unix, failed password and connection closed", file: filepath.Join("testdata", "attempts.jsonl"), from: 1, to: 5, attempts: map[string]int{"203.0.113.50": 1}, invalid: 1},
		{name: "three tries on one connection until sshd gives up", file: filepath.Join("testdata", "attempts.jsonl"), from: 6, to: 12, attempts: map[string]int{"203.0.113.60": 1}},
		{name: "two invalid-user connections a second apart", file: filepath.Join("testdata", "attempts.jsonl"), from: 13, to: 20, attempts: map[string]int{"203.0.113.70": 2}, invalid: 2},
		{name: "two connections whose pam_unix lines come first", file: filepath.Join("testdata", "attempts.jsonl"), from: 21, to: 24, attempts: map[string]int{"203.0.113.80": 2}},
		{name: "the same source port minutes later", file: filepath.Join("testdata", "attempts.jsonl"), from: 25, to: 26, attempts: map[string]int{"203.0.113.90": 2}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e, sink, c := newTestEngine(&fakeEnricher{knownNet: true})
			for _, ev := range journalEvents(t, tt.file, tt.from, tt.to) {
				mustHandle(t, e, ev)
			}
			c.Advance(time.Hour)
			mustTick(t, e)
			if len(sink.digests) != 1 {
				t.Fatalf("want one digest, got %d", len(sink.digests))
			}
			got := make(map[string]int)
			total, invalid := 0, 0
			for _, g := range sink.digests[0].Failures {
				got[g.Remote.String()] = g.Attempts
				total += g.Attempts
				invalid += g.Invalid
			}
			if !maps.Equal(got, tt.attempts) || sink.digests[0].Total != total {
				t.Fatalf("attempts %v (total %d), want %v", got, sink.digests[0].Total, tt.attempts)
			}
			if invalid != tt.invalid {
				t.Fatalf("%d attempts on an unknown user, want %d", invalid, tt.invalid)
			}
		})
	}
}

// journalEvents parses the login failures on lines from to to of a journal export, as the journal source would.
func journalEvents(t *testing.T, path string, from, to int) []event.Event {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var evs []event.Event
	s := bufio.NewScanner(f)
	for n := 1; s.Scan(); n++ {
		if n < from || n > to {
			continue
		}
		var entry struct {
			Realtime   string          `json:"__REALTIME_TIMESTAMP"`
			Identifier string          `json:"SYSLOG_IDENTIFIER"`
			Message    json.RawMessage `json:"MESSAGE"`
		}
		var msg string
		if json.Unmarshal(s.Bytes(), &entry) != nil || json.Unmarshal(entry.Message, &msg) != nil {
			continue
		}
		ev, ok := journal.Parse(entry.Identifier, msg)
		if !ok || ev.Kind != event.KindLoginFailure {
			continue
		}
		us, err := strconv.ParseInt(entry.Realtime, 10, 64)
		if err != nil {
			t.Fatalf("%s:%d: %v", path, n, err)
		}
		ev.Time = time.UnixMicro(us)
		ev.Source = journal.Name
		evs = append(evs, ev)
	}
	if err := s.Err(); err != nil {
		t.Fatal(err)
	}
	if len(evs) == 0 {
		t.Fatalf("%s:%d-%d holds no failed login", path, from, to)
	}
	return evs
}
