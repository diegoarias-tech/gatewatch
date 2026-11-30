package system

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestDistroFrom(t *testing.T) {
	tests := []struct {
		name    string
		data    string
		want    Distro
		wantErr error
	}{
		{"debian", "PRETTY_NAME=\"Debian GNU/Linux 12 (bookworm)\"\nID=debian\nVERSION_ID=\"12\"\n", Distro{ID: "debian", Version: "12", Family: FamilyDebian, Pretty: "Debian GNU/Linux 12 (bookworm)"}, nil},
		{"ubuntu", "ID=ubuntu\nID_LIKE=debian\nVERSION_ID=\"24.04\"\n", Distro{ID: "ubuntu", Version: "24.04", Family: FamilyUbuntu}, nil},
		{"arch", "NAME=\"Arch Linux\"\nID=arch\nBUILD_ID=rolling\n", Distro{ID: "arch", Family: FamilyArch}, nil},
		{"comments and blanks", "# a comment\n\n  ID='debian'  \nVERSION_ID=13\n", Distro{ID: "debian", Version: "13", Family: FamilyDebian}, nil},
		{"fedora", "ID=fedora\nVERSION_ID=41\nPRETTY_NAME=\"Fedora Linux 41\"\n", Distro{}, ErrUnsupported},
		{"debian derivative", "ID=raspbian\nID_LIKE=debian\n", Distro{}, ErrUnsupported},
		{"empty", "", Distro{}, ErrUnsupported},
		{"garbage", "not a key value file", Distro{}, ErrUnsupported},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := DistroFrom(ParseOSRelease(tt.data))
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if tt.wantErr == nil && got != tt.want {
				t.Fatalf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestDetectDistroFallsBackToUsrLib(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, root, "usr/lib/os-release", "ID=arch\n", 0o644)
	d, err := DetectDistro(root)
	if err != nil || d.Family != FamilyArch {
		t.Fatalf("got %+v, %v", d, err)
	}
	if _, err := DetectDistro(t.TempDir()); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("missing os-release: err = %v", err)
	}
}

func TestSSHUnitFor(t *testing.T) {
	tests := []struct {
		name  string
		d     Distro
		files []string
		want  SSHUnit
	}{
		{"debian", Distro{Family: FamilyDebian, Version: "12"}, []string{"lib/systemd/system/ssh.socket"}, SSHUnit{Service: "ssh.service"}},
		{"arch", Distro{Family: FamilyArch}, nil, SSHUnit{Service: "sshd.service"}},
		{"ubuntu 22.04", Distro{Family: FamilyUbuntu, Version: "22.04"}, []string{"usr/lib/systemd/system/ssh.socket"}, SSHUnit{Service: "ssh.service"}},
		{"ubuntu 22.04 socket enabled", Distro{Family: FamilyUbuntu, Version: "22.04"}, []string{"etc/systemd/system/sockets.target.wants/ssh.socket"}, SSHUnit{Service: "ssh.service", Socket: "ssh.socket"}},
		{"ubuntu 24.04", Distro{Family: FamilyUbuntu, Version: "24.04"}, []string{"usr/lib/systemd/system/ssh.socket"}, SSHUnit{Service: "ssh.service", Socket: "ssh.socket"}},
		{"ubuntu 22.10", Distro{Family: FamilyUbuntu, Version: "22.10"}, []string{"lib/systemd/system/ssh.socket"}, SSHUnit{Service: "ssh.service", Socket: "ssh.socket"}},
		{"ubuntu 24.04 no socket unit", Distro{Family: FamilyUbuntu, Version: "24.04"}, nil, SSHUnit{Service: "ssh.service"}},
		{"ubuntu bad version", Distro{Family: FamilyUbuntu, Version: "noble"}, []string{"usr/lib/systemd/system/ssh.socket"}, SSHUnit{Service: "ssh.service"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			for _, f := range tt.files {
				writeTestFile(t, root, f, "", 0o644)
			}
			if got := SSHUnitFor(root, tt.d); got != tt.want {
				t.Fatalf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestParseOpenSSHVersion(t *testing.T) {
	tests := []struct {
		in, want string
		ok       bool
	}{
		{"OpenSSH_9.6p1 Ubuntu-3ubuntu13, OpenSSL 3.0.13 30 Jan 2024", "9.6p1", true},
		{"unknown option -- V\nOpenSSH_10.0p2, OpenSSL 3.5.0", "10.0p2", true},
		{"OpenSSH_9.9", "9.9", true},
		{"Dropbear v2022.83", "", false},
		{"", "", false},
	}
	for _, tt := range tests {
		got, err := ParseOpenSSHVersion(tt.in)
		if (err == nil) != tt.ok || got != tt.want {
			t.Errorf("ParseOpenSSHVersion(%q) = %q, %v", tt.in, got, err)
		}
	}
}

func TestDetectSSH(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, root, "usr/sbin/sshd", "", 0o755)
	run := &fakeRunner{
		outputs: map[string]string{"ssh -V": "OpenSSH_9.2p1 Debian-2+deb12u3, OpenSSL 3.0.15"},
		errs:    map[string]error{"/usr/sbin/sshd -V": errors.New("exit status 1")},
	}
	s, err := DetectSSH(context.Background(), root, run, Distro{Family: FamilyDebian})
	if err != nil {
		t.Fatal(err)
	}
	if s.Path != "/usr/sbin/sshd" || s.Version != "9.2p1" || s.Unit.Service != "ssh.service" {
		t.Fatalf("got %+v", s)
	}
	if _, err := DetectSSH(context.Background(), t.TempDir(), run, Distro{}); err == nil {
		t.Fatal("want an error without sshd")
	}
}

func FuzzParseOSRelease(f *testing.F) {
	f.Add("ID=debian\nVERSION_ID=\"12\"\n")
	f.Add("ID='ubuntu'\n# c\n=x\nNAME=\"a \\\"b\\\"\"")
	f.Add("\"")
	f.Fuzz(func(t *testing.T, data string) {
		fields := ParseOSRelease(data)
		d, err := DistroFrom(fields)
		if err == nil && d.Family == "" {
			t.Fatalf("supported distro without a family: %+v", d)
		}
	})
}

func FuzzParseOpenSSHVersion(f *testing.F) {
	f.Add("OpenSSH_9.6p1 Ubuntu")
	f.Fuzz(func(t *testing.T, s string) {
		if v, err := ParseOpenSSHVersion(s); err == nil && v == "" {
			t.Fatal("empty version without an error")
		}
	})
}

func writeTestFile(t *testing.T, root, rel, data string, mode os.FileMode) {
	t.Helper()
	p := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(data), mode); err != nil {
		t.Fatal(err)
	}
}
