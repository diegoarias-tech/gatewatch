package journal

import (
	"bufio"
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/diegoarias-tech/gatewatch/internal/event"
)

var update = flag.Bool("update", false, "rewrite the golden files under testdata")

func TestGolden(t *testing.T) {
	for _, distro := range []string{"debian12", "ubuntu2404", "debian13", "arch"} {
		t.Run(distro, func(t *testing.T) {
			events := replay(t, filepath.Join("testdata", distro+".jsonl"))
			got, err := json.MarshalIndent(events, "", "  ")
			if err != nil {
				t.Fatal(err)
			}
			got = append(got, '\n')
			golden := filepath.Join("testdata", distro+".golden.json")
			if *update {
				if err := os.WriteFile(golden, got, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			want, err := os.ReadFile(golden)
			if err != nil {
				t.Fatalf("read golden (run with -update): %v", err)
			}
			if !bytes.Equal(got, want) {
				t.Errorf("events differ from %s:\n%s", golden, got)
			}
		})
	}
}

func replay(t *testing.T, path string) []event.Event {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var events []event.Event
	sc := bufio.NewScanner(strings.NewReader(string(b)))
	for sc.Scan() {
		e, err := parseEntry(sc.Bytes())
		if err != nil {
			continue
		}
		if ev, ok := toEvent(e); ok {
			events = append(events, ev)
		}
	}
	return events
}
