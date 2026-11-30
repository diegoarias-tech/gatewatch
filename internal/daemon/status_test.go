package daemon

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestStatusRoundTrip(t *testing.T) {
	dir := t.TempDir()
	want := Status{Version: "1.2.3", Started: time.Date(2026, 11, 29, 18, 0, 0, 0, time.UTC), LastSent: time.Date(2026, 11, 29, 18, 5, 0, 0, time.UTC), Pending: 2, Dropped: 1}
	if err := writeStatus(dir, want); err != nil {
		t.Fatalf("writeStatus: %v", err)
	}
	got, err := ReadStatus(dir)
	if err != nil {
		t.Fatalf("ReadStatus: %v", err)
	}
	if got != want {
		t.Errorf("ReadStatus = %+v, want %+v", got, want)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Errorf("state dir holds %d files, want only %s", len(entries), statusFile)
	}
}

func TestReadStatusNeverRan(t *testing.T) {
	if _, err := ReadStatus(t.TempDir()); !errors.Is(err, ErrNeverRan) {
		t.Fatalf("ReadStatus = %v, want ErrNeverRan", err)
	}
}

func TestReadStatusCorrupt(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, statusFile), []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadStatus(dir); err == nil || errors.Is(err, ErrNeverRan) {
		t.Fatalf("ReadStatus = %v, want a parse error", err)
	}
}
