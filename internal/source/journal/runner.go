package journal

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
)

// ErrNoJournalctl reports that journalctl is not installed, the one condition the source cannot recover from.
var ErrNoJournalctl = errors.New("journalctl not found")

// Process is a started journalctl whose output is read until it exits.
type Process interface {
	Stdout() io.Reader
	Wait() error
}

// Runner starts journalctl with args; it returns ErrNoJournalctl when the binary is missing.
type Runner func(ctx context.Context, args ...string) (Process, error)

// ExecRunner runs the journalctl found on PATH.
func ExecRunner(ctx context.Context, args ...string) (Process, error) {
	cmd := exec.CommandContext(ctx, "journalctl", args...) //nolint:gosec // G204: the binary is fixed and the source builds every flag
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("journalctl stdout: %w", err)
	}
	if err := cmd.Start(); err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return nil, fmt.Errorf("%w: %w", ErrNoJournalctl, err)
		}
		return nil, fmt.Errorf("start journalctl: %w", err)
	}
	return execProcess{cmd: cmd, out: out}, nil
}

type execProcess struct {
	cmd *exec.Cmd
	out io.Reader
}

func (p execProcess) Stdout() io.Reader { return p.out }
func (p execProcess) Wait() error       { return p.cmd.Wait() }
