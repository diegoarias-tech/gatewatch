package files

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"
)

const (
	// packageLookback is how far back the package log is read for what an update installed.
	packageLookback = 10 * time.Minute
	packageLogTail  = 64 << 10
	maxPackages     = 20
)

// packageManagers write a package's files; apt and unattended-upgrade run dpkg to do it, so dpkg is what shows.
var packageManagers = map[string]string{
	"dpkg":   "/var/log/dpkg.log",
	"pacman": "/var/log/pacman.log",
}

var (
	packageName    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9+._@-]*$`)
	packageVersion = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9+.~:_-]*$`)
	pacmanLine     = regexp.MustCompile(`^\[([^\]]+)\] \[ALPM\] (installed|reinstalled|upgraded|downgraded|removed) (\S+) \(([^)]*)\)$`)
)

// runningUpdater names the package manager running under root's /proc, or "" when none is.
func runningUpdater(root string) string {
	fsys := os.DirFS(root)
	des, err := fs.ReadDir(fsys, "proc")
	if err != nil {
		return ""
	}
	for _, de := range des {
		if !de.IsDir() || !isPID(de.Name()) {
			continue
		}
		b, err := fs.ReadFile(fsys, path.Join("proc", de.Name(), "comm"))
		if err != nil {
			continue
		}
		if name := strings.TrimSpace(string(b)); packageManagers[name] != "" {
			return name
		}
	}
	return ""
}

func isPID(s string) bool {
	return s != "" && strings.Trim(s, "0123456789") == ""
}

// recentPackages lists what updater installed, upgraded or removed since, from the end of its log, as "name version, name version".
func recentPackages(root, updater string, since time.Time) string {
	logPath, ok := packageManagers[updater]
	if !ok {
		return ""
	}
	tail, err := readTail(root, strings.TrimPrefix(logPath, "/"), packageLogTail)
	if err != nil {
		return ""
	}
	var out []string
	for line := range strings.Lines(tail) {
		at, pkg, ok := parsePackageLine(updater, strings.TrimSpace(line))
		if ok && !at.Before(since) && !slices.Contains(out, pkg) {
			out = append(out, pkg)
		}
	}
	if len(out) > maxPackages {
		out = append(out[:maxPackages], fmt.Sprintf("and %d more", len(out)-maxPackages))
	}
	return strings.Join(out, ", ")
}

// readTail reads the last n bytes of name, a path inside root that cannot leave it.
func readTail(root, name string, n int64) (string, error) {
	r, err := os.OpenRoot(root)
	if err != nil {
		return "", err
	}
	defer r.Close()
	f, err := r.Open(name)
	if err != nil {
		return "", err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return "", err
	}
	if off := st.Size() - n; off > 0 {
		if _, err := f.Seek(off, io.SeekStart); err != nil {
			return "", err
		}
	}
	b, err := io.ReadAll(io.LimitReader(f, n))
	return string(b), err
}

func parsePackageLine(updater, line string) (at time.Time, pkg string, ok bool) {
	var name, version string
	switch updater {
	case "dpkg":
		at, name, version, ok = parseDpkgLine(line)
	case "pacman":
		at, name, version, ok = parsePacmanLine(line)
	}
	if !ok || !packageName.MatchString(name) || (version != "removed" && !packageVersion.MatchString(version)) {
		return time.Time{}, "", false
	}
	return at, name + " " + version, true
}

// parseDpkgLine reads "2026-11-30 07:05:49 upgrade libpam0g:amd64 1.5.3-5ubuntu5.6 1.5.3-5ubuntu5.7", in local time.
func parseDpkgLine(line string) (at time.Time, name, version string, ok bool) {
	f := strings.Fields(line)
	if len(f) != 6 {
		return time.Time{}, "", "", false
	}
	at, err := time.ParseInLocation(time.DateTime, f[0]+" "+f[1], time.Local)
	if err != nil {
		return time.Time{}, "", "", false
	}
	name, _, _ = strings.Cut(f[3], ":")
	switch f[2] {
	case "install", "upgrade":
		return at, name, f[5], true
	case "remove", "purge":
		return at, name, "removed", true
	}
	return time.Time{}, "", "", false
}

// parsePacmanLine reads "[2026-11-30T07:05:49+0000] [ALPM] upgraded pam (1.6.0-1 -> 1.6.1-1)".
func parsePacmanLine(line string) (at time.Time, name, version string, ok bool) {
	m := pacmanLine.FindStringSubmatch(line)
	if m == nil {
		return time.Time{}, "", "", false
	}
	at, err := time.Parse("2006-01-02T15:04:05-0700", m[1])
	if err != nil {
		if at, err = time.ParseInLocation("2006-01-02 15:04", m[1], time.Local); err != nil {
			return time.Time{}, "", "", false
		}
	}
	version = m[4]
	if _, after, found := strings.Cut(version, " -> "); found {
		version = after
	}
	if m[2] == "removed" {
		version = "removed"
	}
	return at, m[3], version, true
}
