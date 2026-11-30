package system

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// Family groups the distributions that share packaging and unit names.
type Family string

// The distribution families gatewatch supports.
const (
	FamilyDebian Family = "debian"
	FamilyUbuntu Family = "ubuntu"
	FamilyArch   Family = "arch"
)

// ErrUnsupported reports a distribution gatewatch does not support.
var ErrUnsupported = errors.New("unsupported system")

// Distro is what /etc/os-release says about the host.
type Distro struct {
	ID      string
	Version string
	Family  Family
	Pretty  string
}

// ParseOSRelease reads the KEY=value lines of an os-release file.
func ParseOSRelease(data string) map[string]string {
	fields := make(map[string]string)
	sc := bufio.NewScanner(strings.NewReader(data))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok || key == "" {
			continue
		}
		fields[key] = unquote(value)
	}
	return fields
}

func unquote(v string) string {
	if len(v) >= 2 && (v[0] == '"' || v[0] == '\'') && v[len(v)-1] == v[0] {
		v = v[1 : len(v)-1]
	}
	return strings.NewReplacer(`\"`, `"`, `\\`, `\`, `\$`, `$`, "\\`", "`").Replace(v)
}

// DistroFrom classifies parsed os-release fields, returning ErrUnsupported for anything else.
func DistroFrom(fields map[string]string) (Distro, error) {
	d := Distro{ID: fields["ID"], Version: fields["VERSION_ID"], Pretty: fields["PRETTY_NAME"]}
	switch d.ID {
	case "debian":
		d.Family = FamilyDebian
	case "ubuntu":
		d.Family = FamilyUbuntu
	case "arch":
		d.Family = FamilyArch
	default:
		name := d.Pretty
		if name == "" {
			name = d.ID
		}
		return d, fmt.Errorf("%w: %q (gatewatch supports Debian, Ubuntu and Arch Linux)", ErrUnsupported, name)
	}
	return d, nil
}

// DetectDistro reads etc/os-release, then usr/lib/os-release, under root.
func DetectDistro(root string) (Distro, error) {
	for _, p := range []string{"etc/os-release", "usr/lib/os-release"} {
		b, err := os.ReadFile(filepath.Join(root, p)) //nolint:gosec // G304: the two fixed os-release paths under the host root
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return Distro{}, fmt.Errorf("read os-release: %w", err)
		}
		return DistroFrom(ParseOSRelease(string(b)))
	}
	return Distro{}, fmt.Errorf("%w: no os-release file", ErrUnsupported)
}

// SSHUnit is the systemd unit that runs the SSH server.
type SSHUnit struct {
	Service string
	// Socket is set when sshd starts by socket activation.
	Socket string
}

// SSHUnitFor picks the SSH unit by family, and detects socket activation from the unit files under root.
func SSHUnitFor(root string, d Distro) SSHUnit {
	if d.Family == FamilyArch {
		return SSHUnit{Service: "sshd.service"}
	}
	u := SSHUnit{Service: "ssh.service"}
	if d.Family != FamilyUbuntu {
		return u
	}
	if exists(filepath.Join(root, "etc/systemd/system/sockets.target.wants/ssh.socket")) {
		u.Socket = "ssh.socket"
		return u
	}
	if ubuntuSocketDefault(d.Version) && (exists(filepath.Join(root, "usr/lib/systemd/system/ssh.socket")) || exists(filepath.Join(root, "lib/systemd/system/ssh.socket"))) {
		u.Socket = "ssh.socket"
	}
	return u
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func ubuntuSocketDefault(version string) bool {
	major, minor, ok := strings.Cut(version, ".")
	if !ok {
		return false
	}
	y, err1 := strconv.Atoi(major)
	m, err2 := strconv.Atoi(minor)
	if err1 != nil || err2 != nil {
		return false
	}
	return y > 22 || (y == 22 && m >= 10)
}

var openSSHVersion = regexp.MustCompile(`OpenSSH_(\d+\.\d+(?:p\d+)?)`)

// ParseOpenSSHVersion extracts the version from the banner `sshd -V` or `ssh -V` prints.
func ParseOpenSSHVersion(out string) (string, error) {
	m := openSSHVersion.FindStringSubmatch(out)
	if m == nil {
		return "", fmt.Errorf("no OpenSSH version in %q", strings.TrimSpace(out))
	}
	return m[1], nil
}

// SSH describes the installed OpenSSH server.
type SSH struct {
	Path    string
	Version string
	Unit    SSHUnit
}

// DetectSSH finds sshd under root and asks it, or ssh, for its version.
func DetectSSH(ctx context.Context, root string, run Runner, d Distro) (SSH, error) {
	s := SSH{Unit: SSHUnitFor(root, d)}
	for _, p := range []string{"/usr/sbin/sshd", "/usr/bin/sshd"} {
		if exists(filepath.Join(root, p)) {
			s.Path = p
			break
		}
	}
	if s.Path == "" {
		return s, errors.New("sshd not found in /usr/sbin or /usr/bin")
	}
	var errs []error
	for _, cmd := range [][]string{{s.Path, "-V"}, {"ssh", "-V"}} {
		out, err := run.Run(ctx, cmd[0], cmd[1:]...)
		v, perr := ParseOpenSSHVersion(string(out))
		if perr == nil {
			s.Version = v
			return s, nil
		}
		errs = append(errs, fmt.Errorf("%s: %w", strings.Join(cmd, " "), errors.Join(err, perr)))
	}
	return s, fmt.Errorf("openssh version: %w", errors.Join(errs...))
}
