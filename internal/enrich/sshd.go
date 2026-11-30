package enrich

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"strings"
)

// SSHDConfig is where sshd reads its configuration, relative to the filesystem root.
const SSHDConfig = "etc/ssh/sshd_config"

const maxIncludeDepth = 16

// SSHPolicy is whether sshd may accept a password, directly or through keyboard-interactive prompts.
type SSHPolicy struct {
	Password            bool
	KeyboardInteractive bool
}

// KeyOnly reports whether every password-based method is off.
func (p SSHPolicy) KeyOnly() bool { return !p.Password && !p.KeyboardInteractive }

// ReadSSHPolicy parses sshd_config and its Includes from fsys; a method enabled in any Match block counts as enabled.
func ReadSSHPolicy(fsys fs.FS) (SSHPolicy, error) {
	p := &policyParser{fsys: fsys}
	if err := p.file(SSHDConfig, 0); err != nil {
		return SSHPolicy{}, err
	}
	return SSHPolicy{
		Password:            p.password.enabled(),
		KeyboardInteractive: p.kbd.enabled(),
	}, nil
}

type setting struct {
	global, set, inMatch bool
}

func (s setting) enabled() bool { return s.inMatch || !s.set || s.global }

type scope int

const (
	scopeGlobal scope = iota
	scopeMatch
	scopeMatchAll
)

func (s *setting) apply(value bool, sc scope) {
	if sc != scopeGlobal && value {
		s.inMatch = true
		return
	}
	if sc != scopeMatch && !s.set {
		s.set, s.global = true, value
	}
}

type policyParser struct {
	fsys          fs.FS
	password, kbd setting
}

func (p *policyParser) file(name string, depth int) error {
	data, err := fs.ReadFile(p.fsys, name)
	if err != nil {
		return fmt.Errorf("read %s: %w", name, err)
	}
	return p.parse(data, depth)
}

func (p *policyParser) parse(data []byte, depth int) error {
	in := scopeGlobal
	lines := bufio.NewScanner(bytes.NewReader(data))
	for lines.Scan() {
		key, args := splitDirective(lines.Text())
		switch key {
		case "":
		case "match":
			in = scopeMatch
			if len(args) == 1 && strings.EqualFold(args[0], "all") {
				in = scopeMatchAll
			}
		case "include":
			if err := p.include(args, depth, in); err != nil {
				return err
			}
		case "passwordauthentication":
			p.password.apply(yes(args), in)
		case "kbdinteractiveauthentication", "challengeresponseauthentication":
			p.kbd.apply(yes(args), in)
		}
	}
	if err := lines.Err(); err != nil {
		return fmt.Errorf("scan sshd config: %w", err)
	}
	return nil
}

func (p *policyParser) include(patterns []string, depth int, in scope) error {
	if depth >= maxIncludeDepth {
		return errors.New("sshd config includes nest too deep")
	}
	for _, pat := range patterns {
		if !path.IsAbs(pat) {
			pat = path.Join("/etc/ssh", pat)
		}
		matches, err := fs.Glob(p.fsys, strings.TrimPrefix(path.Clean(pat), "/"))
		if err != nil {
			return fmt.Errorf("include %q: %w", pat, err)
		}
		for _, m := range matches {
			if in != scopeGlobal {
				sub := &policyParser{fsys: p.fsys}
				if err := sub.file(m, depth+1); err != nil {
					return err
				}
				p.password.apply(sub.password.set && sub.password.global || sub.password.inMatch, scopeMatch)
				p.kbd.apply(sub.kbd.set && sub.kbd.global || sub.kbd.inMatch, scopeMatch)
				continue
			}
			if err := p.file(m, depth+1); err != nil {
				return err
			}
		}
	}
	return nil
}

func splitDirective(line string) (directive string, args []string) {
	line = strings.TrimSpace(line)
	if line == "" || line[0] == '#' {
		return "", nil
	}
	if i := strings.IndexAny(line, " \t="); i > 0 {
		key, rest := line[:i], strings.TrimLeft(line[i:], " \t")
		rest = strings.TrimLeft(strings.TrimPrefix(rest, "="), " \t")
		return strings.ToLower(key), fields(rest)
	}
	return strings.ToLower(line), nil
}

func fields(s string) []string {
	var out []string
	for s = strings.TrimSpace(s); s != ""; s = strings.TrimSpace(s) {
		if s[0] == '#' {
			break
		}
		if s[0] == '"' {
			if end := strings.IndexByte(s[1:], '"'); end >= 0 {
				out = append(out, s[1:end+1])
				s = s[end+2:]
				continue
			}
			s = s[1:]
		}
		end := strings.IndexAny(s, " \t")
		if end < 0 {
			end = len(s)
		}
		out = append(out, s[:end])
		s = s[end:]
	}
	return out
}

func yes(args []string) bool {
	return len(args) == 0 || !strings.EqualFold(args[0], "no")
}
