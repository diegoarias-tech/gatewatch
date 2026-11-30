package files

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/diegoarias-tech/gatewatch/internal/event"
)

var update = flag.Bool("update", false, "rewrite golden files")

const (
	alice   = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIJrqiwCGQUC3pR+DjigpClufrd/yeZYZ5UN+wtZ9ifeJ alice@laptop"
	aliceFP = "SHA256:LsGWEXj06KXP8g1N4IeeWn+JWWhP6XfFWIqZPoX1KKs"
	bobFP   = "SHA256:737tXvpGPClFQj059kt9Wm+YoKt+1VMXd3vrL6A2U5I"
)

func TestParseAuthorizedKeysGolden(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "authorized_keys"))
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for _, k := range ParseAuthorizedKeys(data) {
		fmt.Fprintf(&b, "%s %s\n", k.Type, k.Fingerprint)
	}
	golden := filepath.Join("testdata", "authorized_keys.golden")
	if *update {
		if err := os.WriteFile(golden, []byte(b.String()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if b.String() != string(want) {
		t.Errorf("got\n%s\nwant\n%s", b.String(), want)
	}
}

func TestParseAuthorizedKeys(t *testing.T) {
	for _, tc := range []struct {
		name string
		in   string
		want []string
	}{
		{"plain key", alice, []string{aliceFP}},
		{"options prefix", `restrict,command="echo hi there" ` + alice, []string{aliceFP}},
		{"comment only", "# " + alice, nil},
		{"blank", "\n\n   \n", nil},
		{"type without blob", "ssh-ed25519", nil},
		{"blob of another type", "ssh-rsa AAAAC3NzaC1lZDI1NTE5AAAAIJrqiwCGQUC3pR+DjigpClufrd/yeZYZ5UN+wtZ9ifeJ", nil},
		{"invalid base64", "ssh-ed25519 !!!!", nil},
		{"truncated blob", "ssh-ed25519 AAAA", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got []string
			for _, k := range ParseAuthorizedKeys([]byte(tc.in)) {
				got = append(got, k.Fingerprint)
			}
			if fmt.Sprint(got) != fmt.Sprint(tc.want) {
				t.Errorf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestKeysDetail(t *testing.T) {
	a, b := event.Key{Fingerprint: aliceFP}, event.Key{Fingerprint: bobFP}
	for _, tc := range []struct {
		before, after []event.Key
		want          string
	}{
		{nil, []event.Key{a}, "added 1 key"},
		{[]event.Key{a, b}, nil, "removed 2 keys"},
		{[]event.Key{a}, []event.Key{b}, "added 1 key, removed 1 key"},
		{[]event.Key{a}, []event.Key{a}, "no key changed"},
	} {
		added, removed := diffKeys(tc.before, tc.after)
		if got := keysDetail(len(added), len(removed)); got != tc.want {
			t.Errorf("%v to %v: got %q, want %q", tc.before, tc.after, got, tc.want)
		}
	}
}

func FuzzParseAuthorizedKeys(f *testing.F) {
	data, err := os.ReadFile(filepath.Join("testdata", "authorized_keys"))
	if err != nil {
		f.Fatal(err)
	}
	f.Add(data)
	f.Add([]byte(`command="\" ` + alice))
	f.Fuzz(func(t *testing.T, in []byte) {
		for _, k := range ParseAuthorizedKeys(in) {
			if !strings.HasPrefix(k.Fingerprint, "SHA256:") || k.Type == "" {
				t.Errorf("malformed key %+v", k)
			}
		}
	})
}
