package journal

import (
	"errors"
	"testing"
)

func TestExecRunnerMissingJournalctl(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	_, err := ExecRunner(t.Context(), "--version")
	if !errors.Is(err, ErrNoJournalctl) {
		t.Fatalf("ExecRunner = %v, want ErrNoJournalctl", err)
	}
}
