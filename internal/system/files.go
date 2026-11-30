package system

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// writeFile atomically replaces path with data at mode and reports whether anything changed.
func writeFile(path string, data []byte, mode fs.FileMode) (bool, error) {
	if old, err := os.ReadFile(path); err == nil { //nolint:gosec // G304: one of the fixed files setup installs under the host root
		if fi, err := os.Stat(path); err == nil && bytes.Equal(old, data) && fi.Mode().Perm() == mode {
			return false, nil
		}
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return false, fmt.Errorf("write %s: %w", path, err)
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		return false, fmt.Errorf("write %s: %w", path, err)
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return false, fmt.Errorf("write %s: %w", path, err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return false, fmt.Errorf("write %s: %w", path, err)
	}
	if err := tmp.Close(); err != nil {
		return false, fmt.Errorf("write %s: %w", path, err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return false, fmt.Errorf("write %s: %w", path, err)
	}
	return true, nil
}

// ensureDir creates path at mode, or corrects the mode of an existing one, and reports whether anything changed.
func ensureDir(path string, mode fs.FileMode) (bool, error) {
	fi, err := os.Stat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		if err := os.MkdirAll(path, mode); err != nil {
			return false, fmt.Errorf("create %s: %w", path, err)
		}
		return true, os.Chmod(path, mode)
	case err != nil:
		return false, fmt.Errorf("stat %s: %w", path, err)
	case !fi.IsDir():
		return false, fmt.Errorf("%s exists and is not a directory", path)
	case fi.Mode().Perm() != mode:
		return true, os.Chmod(path, mode)
	}
	return false, nil
}

// removeAll deletes path and everything under it, reporting whether it existed.
func removeAll(path string) (bool, error) {
	if _, err := os.Lstat(path); errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err := os.RemoveAll(path); err != nil {
		return false, fmt.Errorf("remove %s: %w", path, err)
	}
	return true, nil
}

// removeEmptyDir deletes path when it is an empty directory.
func removeEmptyDir(path string) {
	if entries, err := os.ReadDir(path); err == nil && len(entries) == 0 {
		_ = os.Remove(path)
	}
}
