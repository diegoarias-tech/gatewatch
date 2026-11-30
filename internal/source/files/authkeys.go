package files

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"strings"

	"github.com/diegoarias-tech/gatewatch/internal/event"
)

// ParseAuthorizedKeys returns the keys of an authorized_keys file, skipping comments, blank lines and anything unparseable.
func ParseAuthorizedKeys(data []byte) []event.Key {
	var keys []event.Key
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if k, ok := parseKeyLine(line); ok {
			keys = append(keys, k)
		}
	}
	return keys
}

// parseKeyLine finds the "type blob" pair after any options prefix and checks the blob names the same type.
func parseKeyLine(line string) (event.Key, bool) {
	tokens := splitOptions(line)
	for i := 0; i+1 < len(tokens); i++ {
		blob, err := base64.StdEncoding.DecodeString(tokens[i+1])
		if err != nil || blobType(blob) != tokens[i] {
			continue
		}
		return event.Key{Type: tokens[i], Fingerprint: Fingerprint(blob)}, true
	}
	return event.Key{}, false
}

// Fingerprint formats a key blob the way ssh-keygen -l does.
func Fingerprint(blob []byte) string {
	sum := sha256.Sum256(blob)
	return "SHA256:" + base64.RawStdEncoding.EncodeToString(sum[:])
}

func blobType(blob []byte) string {
	if len(blob) < 4 {
		return ""
	}
	n, rest := binary.BigEndian.Uint32(blob), blob[4:]
	if n == 0 || int64(n) > int64(len(rest)) {
		return ""
	}
	return string(rest[:n])
}

// splitOptions splits on spaces and commas outside double quotes, so options like command="a b" stay one token.
func splitOptions(line string) []string {
	var tokens []string
	var cur strings.Builder
	quoted := false
	for i := 0; i < len(line); i++ {
		c := line[i]
		switch {
		case c == '\\' && quoted && i+1 < len(line):
			cur.WriteByte(c)
			i++
			cur.WriteByte(line[i])
		case c == '"':
			quoted = !quoted
			cur.WriteByte(c)
		case !quoted && (c == ' ' || c == '\t' || c == ','):
			if cur.Len() > 0 {
				tokens = append(tokens, cur.String())
				cur.Reset()
			}
		default:
			cur.WriteByte(c)
		}
	}
	if cur.Len() > 0 {
		tokens = append(tokens, cur.String())
	}
	return tokens
}

// diffKeys returns the keys present in only one of the two sets, by fingerprint.
func diffKeys(before, after []event.Key) (added, removed []event.Key) {
	in := func(set []event.Key) map[string]bool {
		m := make(map[string]bool, len(set))
		for _, k := range set {
			m[k.Fingerprint] = true
		}
		return m
	}
	b, a := in(before), in(after)
	for _, k := range after {
		if !b[k.Fingerprint] {
			added = append(added, k)
			b[k.Fingerprint] = true
		}
	}
	for _, k := range before {
		if !a[k.Fingerprint] {
			removed = append(removed, k)
			a[k.Fingerprint] = true
		}
	}
	return added, removed
}
