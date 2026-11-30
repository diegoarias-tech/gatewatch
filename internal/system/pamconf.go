package system

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
)

const (
	// PAMLine is the session line that runs the gatewatch PAM hook.
	PAMLine   = "session optional pam_exec.so quiet /usr/bin/gatewatch pam-hook"
	pamMarker = "# gatewatch"
)

// withPAMLine returns conf with the marked gatewatch line appended once.
func withPAMLine(conf string) string {
	if hasPAMLine(conf) {
		return conf
	}
	if conf != "" && !strings.HasSuffix(conf, "\n") {
		conf += "\n"
	}
	return conf + pamMarker + "\n" + PAMLine + "\n"
}

// withoutPAMLine returns conf with the gatewatch line and its marker removed.
func withoutPAMLine(conf string) string {
	lines := strings.SplitAfter(conf, "\n")
	out := make([]string, 0, len(lines))
	for i, l := range lines {
		t := strings.TrimSpace(l)
		if t == PAMLine {
			continue
		}
		if t == pamMarker && i+1 < len(lines) && strings.TrimSpace(lines[i+1]) == PAMLine {
			continue
		}
		out = append(out, l)
	}
	return strings.Join(out, "")
}

func hasPAMLine(conf string) bool {
	for _, l := range strings.Split(conf, "\n") {
		if strings.TrimSpace(l) == PAMLine {
			return true
		}
	}
	return false
}

// editPAM rewrites the PAM file at path through edit, keeping its mode, and reports whether it changed.
func editPAM(path string, edit func(string) string) (bool, error) {
	b, err := os.ReadFile(path) //nolint:gosec // G304: the sshd PAM file under the host root
	if errors.Is(err, fs.ErrNotExist) {
		return false, fmt.Errorf("%s not found: is OpenSSH installed?", path)
	}
	if err != nil {
		return false, fmt.Errorf("read %s: %w", path, err)
	}
	next := edit(string(b))
	if next == string(b) {
		return false, nil
	}
	fi, err := os.Stat(path)
	if err != nil {
		return false, fmt.Errorf("stat %s: %w", path, err)
	}
	return writeFile(path, []byte(next), fi.Mode().Perm())
}
