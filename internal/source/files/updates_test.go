package files

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"
)

func TestRunningUpdater(t *testing.T) {
	tests := []struct {
		name  string
		procs map[string]string
		want  string
	}{
		{"dpkg", map[string]string{"1": "systemd\n", "42": "dpkg\n", "self": "dpkg\n"}, "dpkg"},
		{"pacman", map[string]string{"7": "pacman\n"}, "pacman"},
		{"apt alone", map[string]string{"9": "apt-get\n", "10": "unattended-upgr\n"}, ""},
		{"none", map[string]string{"1": "systemd\n"}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			for pid, comm := range tt.procs {
				write(t, root, "/proc/"+pid+"/comm", comm)
			}
			if got := runningUpdater(root); got != tt.want {
				t.Errorf("runningUpdater = %q, want %q", got, tt.want)
			}
		})
	}
	if got := runningUpdater(t.TempDir()); got != "" {
		t.Errorf("no /proc: %q, want none", got)
	}
}

func TestRecentPackagesFromDpkg(t *testing.T) {
	root := t.TempDir()
	since := time.Date(2026, 11, 30, 7, 0, 0, 0, time.Local)
	write(t, root, "/var/log/dpkg.log", strings.Join([]string{
		"2026-11-30 06:59:59 upgrade bash:amd64 5.2.21-2ubuntu4 5.2.21-2ubuntu5",
		"2026-11-30 07:05:49 startup packages configure",
		"2026-11-30 07:05:49 upgrade libpam0g:amd64 1.5.3-5ubuntu5.6 1.5.3-5ubuntu5.7",
		"2026-11-30 07:05:49 status half-configured libpam0g:amd64 1.5.3-5ubuntu5.7",
		"2026-11-30 07:05:50 upgrade libpam-runtime:all 1.5.3-5ubuntu5.6 1.5.3-5ubuntu5.7",
		"2026-11-30 07:05:51 install fwupd-signed:amd64 <none> 1.51-1",
		"2026-11-30 07:05:52 remove snapd:amd64 2.66 <none>",
		"2026-11-30 07:05:53 upgrade libpam0g:amd64 1.5.3-5ubuntu5.6 1.5.3-5ubuntu5.7",
		"2026-11-30 07:05:54 upgrade evil:amd64 1.0 `rm`",
	}, "\n")+"\n")
	want := "libpam0g 1.5.3-5ubuntu5.7, libpam-runtime 1.5.3-5ubuntu5.7, fwupd-signed 1.51-1, snapd removed"
	if got := recentPackages(root, "dpkg", since); got != want {
		t.Errorf("recentPackages =\n%q\nwant\n%q", got, want)
	}
}

func TestRecentPackagesFromPacman(t *testing.T) {
	root := t.TempDir()
	since := time.Date(2026, 11, 30, 7, 0, 0, 0, time.UTC)
	write(t, root, "/var/log/pacman.log", strings.Join([]string{
		"[2026-11-30T06:58:00+0000] [ALPM] upgraded bash (5.2.026-2 -> 5.2.037-1)",
		"[2026-11-30T07:05:49+0000] [PACMAN] Running 'pacman -Syu'",
		"[2026-11-30T07:05:49+0000] [ALPM] upgraded pam (1.6.0-1 -> 1.6.1-1)",
		"[2026-11-30T07:05:50+0000] [ALPM] installed openssh (9.9p1-1)",
		"[2026-11-30T07:05:51+0000] [ALPM] removed nano (8.2-1)",
	}, "\n")+"\n")
	want := "pam 1.6.1-1, openssh 9.9p1-1, nano removed"
	if got := recentPackages(root, "pacman", since); got != want {
		t.Errorf("recentPackages = %q, want %q", got, want)
	}
}

func TestRecentPackagesIsBounded(t *testing.T) {
	root := t.TempDir()
	var lines []string
	for i := range maxPackages + 5 {
		lines = append(lines, "2026-11-30 07:05:49 upgrade pkg"+string(rune('a'+i))+":amd64 1 2")
	}
	write(t, root, "/var/log/dpkg.log", strings.Join(lines, "\n")+"\n")
	got := recentPackages(root, "dpkg", time.Date(2026, 11, 30, 7, 0, 0, 0, time.Local))
	if !strings.HasSuffix(got, ", and 5 more") || strings.Count(got, ", ") != maxPackages {
		t.Errorf("recentPackages = %q, want %d packages and the rest counted", got, maxPackages)
	}
	if recentPackages(root, "rpm", time.Time{}) != "" || recentPackages(t.TempDir(), "dpkg", time.Time{}) != "" {
		t.Error("an unknown manager or a missing log listed packages")
	}
}

func TestRunTagsChangesMadeDuringAnUpdate(t *testing.T) {
	root := t.TempDir()
	write(t, root, "/etc/passwd", "root:x:0:0:root:/root:/bin/bash\n")
	write(t, root, "/etc/pam.d/common-auth", "auth required pam_unix.so\n")
	write(t, root, "/etc/ssh/sshd_config", "PermitRootLogin no\n")
	now := time.Now()
	write(t, root, "/var/log/dpkg.log", now.Format(time.DateTime)+" upgrade libpam-runtime:all 1.5.3-5ubuntu5.6 1.5.3-5ubuntu5.7\n")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	rec := &recorder{}
	s := New(root, nil, 20*time.Millisecond, time.Now, slog.New(slog.NewTextHandler(io.Discard, nil)))
	done := make(chan error, 1)
	go func() { done <- s.Run(ctx, rec.emit) }()
	time.Sleep(100 * time.Millisecond)

	write(t, root, "/etc/ssh/sshd_config", "PermitRootLogin yes\n")
	if e := rec.waitFor(t, "/etc/ssh/sshd_config"); e.Updater != "" || e.Packages != "" {
		t.Errorf("a change with no package manager running was tagged: %+v", e)
	}

	write(t, root, "/proc/4242/comm", "dpkg\n")
	write(t, root, "/etc/pam.d/common-auth", "auth required pam_unix.so nullok\n")
	e := rec.waitFor(t, "/etc/pam.d/common-auth")
	if e.Updater != "dpkg" || e.Packages != "libpam-runtime 1.5.3-5ubuntu5.7" {
		t.Errorf("update change = updater %q packages %q, want dpkg and libpam-runtime", e.Updater, e.Packages)
	}

	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
