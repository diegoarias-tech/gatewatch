package files

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/diegoarias-tech/gatewatch/internal/event"
)

type recorder struct {
	mu     sync.Mutex
	events []event.Event
}

func (r *recorder) emit(e event.Event) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = append(r.events, e)
}

func (r *recorder) waitFor(t *testing.T, path string) event.Event {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		r.mu.Lock()
		for _, e := range r.events {
			if e.Path == path {
				r.mu.Unlock()
				return e
			}
		}
		r.mu.Unlock()
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("no event for %s", path)
	return event.Event{}
}

func write(t *testing.T, root, p, data string) {
	t.Helper()
	full := filepath.Join(root, p)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	tmp := full + ".tmp"
	if err := os.WriteFile(tmp, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmp, full); err != nil {
		t.Fatal(err)
	}
}

func TestRunReportsChangesAfterBaseline(t *testing.T) {
	root := t.TempDir()
	write(t, root, "/etc/passwd", "root:x:0:0:root:/root:/bin/bash\n")
	write(t, root, "/etc/shadow", "root:*:1::::::\n")
	write(t, root, "/root/.ssh/authorized_keys", "")
	for _, d := range []string{"/etc/sudoers.d", "/var/spool/cron/crontabs"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	rec := &recorder{}
	s := New(root, []string{"/opt/app/secret.env"}, 20*time.Millisecond, time.Now, slog.New(slog.NewTextHandler(io.Discard, nil)))
	done := make(chan error, 1)
	go func() { done <- s.Run(ctx, rec.emit) }()
	time.Sleep(100 * time.Millisecond)

	write(t, root, "/root/.ssh/authorized_keys", alice+"\n")
	e := rec.waitFor(t, "/root/.ssh/authorized_keys")
	if e.Service != categorySSHKeys || e.Change != event.ChangeModified || e.Detail != "added 1 key" || e.Key.Fingerprint != aliceFP || e.User != "root" {
		t.Errorf("authorized_keys event %+v", e)
	}

	write(t, root, "/etc/shadow", "root:$6$changed::::::\n")
	if e := rec.waitFor(t, "/etc/shadow"); e.Detail != "modified" || e.Service != categoryAccounts {
		t.Errorf("shadow event %+v", e)
	}

	write(t, root, "/etc/sudoers.d/90-backdoor", "x ALL=(ALL) NOPASSWD:ALL\n")
	if e := rec.waitFor(t, "/etc/sudoers.d/90-backdoor"); e.Change != event.ChangeCreated || e.Service != categorySudoers || e.Detail != "" || e.User != "" {
		t.Errorf("sudoers event %+v", e)
	}

	write(t, root, "/etc/passwd", "root:x:0:0:root:/root:/bin/bash\nmallory:x:1001:1001::/home/mallory:/bin/sh\n")
	rec.waitFor(t, "/etc/passwd")
	time.Sleep(50 * time.Millisecond)
	write(t, root, "/home/mallory/.ssh/authorized_keys", alice+"\n")
	if e := rec.waitFor(t, "/home/mallory/.ssh/authorized_keys"); e.Change != event.ChangeCreated || e.Detail != "added 1 key" || e.User != "mallory" {
		t.Errorf("new account key event %+v", e)
	}

	write(t, root, "/var/spool/cron/crontabs/mallory", "* * * * * /tmp/x\n")
	if e := rec.waitFor(t, "/var/spool/cron/crontabs/mallory"); e.Service != categoryCron || e.User != "mallory" {
		t.Errorf("crontab event %+v", e)
	}

	write(t, root, "/opt/app/secret.env", "TOKEN=1\n")
	if e := rec.waitFor(t, "/opt/app/secret.env"); e.Service != categoryExtra || e.Change != event.ChangeCreated {
		t.Errorf("extra path event %+v", e)
	}

	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	for _, e := range rec.events {
		if e.Path == "/etc/passwd" && e.Change == event.ChangeCreated {
			t.Error("baseline state was reported")
		}
	}
}

func TestDiff(t *testing.T) {
	at := time.Unix(100, 0)
	base := entry{category: categoryCron, mode: 0o644, size: 10, mtime: at}
	for _, tc := range []struct {
		name          string
		before, after snapshot
		want          event.Change
	}{
		{"created", snapshot{}, snapshot{"/etc/crontab": base}, event.ChangeCreated},
		{"removed", snapshot{"/etc/crontab": base}, snapshot{}, event.ChangeRemoved},
		{"permissions", snapshot{"/etc/crontab": base}, snapshot{"/etc/crontab": {category: categoryCron, mode: 0o666, size: 10, mtime: at}}, event.ChangePermissions},
		{"owner", snapshot{"/etc/crontab": base}, snapshot{"/etc/crontab": {category: categoryCron, mode: 0o644, owner: [2]uint32{1000, 1000}, size: 10, mtime: at}}, event.ChangePermissions},
		{"modified", snapshot{"/etc/crontab": base}, snapshot{"/etc/crontab": {category: categoryCron, mode: 0o644, size: 11, mtime: at}}, event.ChangeModified},
		{"unchanged", snapshot{"/etc/crontab": base}, snapshot{"/etc/crontab": base}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := diff(tc.before, tc.after, at)
			if tc.want == "" {
				if len(got) != 0 {
					t.Errorf("got %+v, want nothing", got)
				}
				return
			}
			if len(got) != 1 || got[0].Change != tc.want || got[0].Service != categoryCron || got[0].Kind != event.KindFileChange {
				t.Errorf("got %+v, want one %s", got, tc.want)
			}
		})
	}
}

func TestTakeMatchesHostKeysOnly(t *testing.T) {
	root := t.TempDir()
	for _, p := range []string{"/etc/ssh/ssh_host_ed25519_key.pub", "/etc/ssh/ssh_host_ed25519_key", "/etc/ssh/moduli"} {
		write(t, root, p, "x")
	}
	s := take(root, buildTargets(nil, nil, nil))
	if _, ok := s["/etc/ssh/ssh_host_ed25519_key.pub"]; !ok || len(s) != 1 {
		t.Errorf("snapshot %v, want only the public host key", s)
	}
}
