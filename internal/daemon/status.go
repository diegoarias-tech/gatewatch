package daemon

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

const statusFile = "status.json"

// ErrNeverRan reports that the state directory holds no status because the daemon has never run there.
var ErrNeverRan = errors.New("gatewatch has never run on this host")

// Status is what the running daemon last wrote to its state directory, for `gatewatch status`.
type Status struct {
	Version  string    `json:"version"`
	Started  time.Time `json:"started"`
	LastSent time.Time `json:"last_sent,omitzero"`
	Pending  int       `json:"pending"`
	Dropped  int       `json:"dropped"`
}

// ReadStatus reads the status file the daemon keeps in stateDir.
func ReadStatus(stateDir string) (Status, error) {
	path := filepath.Join(stateDir, statusFile)
	b, err := os.ReadFile(path) //nolint:gosec // G304: a constant file name under the configured state directory
	if errors.Is(err, fs.ErrNotExist) {
		return Status{}, fmt.Errorf("%w: no %s", ErrNeverRan, path)
	}
	if err != nil {
		return Status{}, fmt.Errorf("read status: %w", err)
	}
	var st Status
	if err := json.Unmarshal(b, &st); err != nil {
		return Status{}, fmt.Errorf("parse %s: %w", path, err)
	}
	return st, nil
}

func writeStatus(stateDir string, st Status) error {
	if err := writeJSON(stateDir, statusFile, st, 0o644); err != nil {
		return fmt.Errorf("write status: %w", err)
	}
	return nil
}

// writeJSON replaces dir/name with v in one rename, so a reader never sees half a file.
func writeJSON(dir, name string, v any, mode os.FileMode) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, name+".*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(append(b, '\n')); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), filepath.Join(dir, name))
}
