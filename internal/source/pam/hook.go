package pam

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
	"time"
)

// Hook writes an sshd session's Record into inbox; the caller must exit 0 so a failure never blocks a login.
func Hook(inbox string, getenv func(string) string, now time.Time) error {
	if getenv("PAM_TYPE") != "open_session" || getenv("PAM_SERVICE") != "sshd" {
		return nil
	}
	r := Record{
		User:    getenv("PAM_USER"),
		RHost:   getenv("PAM_RHOST"),
		TTY:     getenv("PAM_TTY"),
		Service: getenv("PAM_SERVICE"),
		Time:    now.UTC(),
	}
	b, err := json.Marshal(r)
	if err != nil {
		return fmt.Errorf("encode record: %w", err)
	}
	if len(b) > maxRecord {
		return fmt.Errorf("record is %d bytes, over %d", len(b), maxRecord)
	}
	var suffix [8]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		return fmt.Errorf("record name: %w", err)
	}
	name := strconv.FormatInt(now.UnixNano(), 10) + "-" + hex.EncodeToString(suffix[:])
	tmp := filepath.Join(inbox, "."+name+".tmp")
	// The inbox belongs to the service user, so never follow a link it may have planted.
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, 0o600) //nolint:gosec // G304: a name the hook generated under the inbox
	if err != nil {
		return fmt.Errorf("pam inbox: %w", err)
	}
	if _, err := f.Write(b); err != nil {
		f.Close()
		os.Remove(tmp)
		return fmt.Errorf("pam inbox: %w", err)
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return fmt.Errorf("pam inbox: %w", err)
	}
	if err := os.Rename(tmp, filepath.Join(inbox, name+".json")); err != nil {
		os.Remove(tmp)
		return fmt.Errorf("pam inbox: %w", err)
	}
	return nil
}
