package ports

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "rewrite golden files")

func TestParseRecorded(t *testing.T) {
	for _, tc := range []struct{ file, proto string }{
		{"tcp", "tcp"}, {"tcp6", "tcp"}, {"udp", "udp"}, {"udp6", "udp"},
	} {
		t.Run(tc.file, func(t *testing.T) {
			f, err := os.Open(filepath.Join("testdata", "proc", "net", tc.file))
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			socks, err := Parse(f, tc.proto)
			if err != nil {
				t.Fatal(err)
			}
			var b strings.Builder
			for _, s := range socks {
				fmt.Fprintf(&b, "%s %s %d\n", s.Proto, s.Addr, s.Inode)
			}
			golden := filepath.Join("testdata", tc.file+".golden")
			if *update {
				if err := os.WriteFile(golden, []byte(b.String()), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			want, err := os.ReadFile(golden)
			if err != nil {
				t.Fatal(err)
			}
			if got := b.String(); got != string(want) {
				t.Errorf("got\n%s\nwant\n%s", got, want)
			}
		})
	}
}

func TestParseRejectsMalformed(t *testing.T) {
	const header = "sl local rem st tx rx tr re uid timeout inode\n"
	for name, line := range map[string]string{
		"no port":    "0: 00000000 00000000:0000 0A 0 0 0 0 0 1",
		"odd hex":    "0: 0000000:0016 00000000:0000 0A 0 0 0 0 0 1",
		"short addr": "0: 0000:0016 00000000:0000 0A 0 0 0 0 0 1",
		"bad inode":  "0: 00000000:0016 00000000:0000 0A 0 0 0 0 0 x",
		"bad port":   "0: 00000000:ZZZZ 00000000:0000 0A 0 0 0 0 0 1",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Parse(strings.NewReader(header+line+"\n"), "tcp"); err == nil {
				t.Error("want an error")
			}
		})
	}
}

func FuzzParse(f *testing.F) {
	for _, name := range []string{"tcp", "tcp6", "udp", "udp6"} {
		b, err := os.ReadFile(filepath.Join("testdata", "proc", "net", name))
		if err != nil {
			f.Fatal(err)
		}
		f.Add(string(b), strings.TrimSuffix(name, "6"))
	}
	f.Fuzz(func(t *testing.T, table, proto string) {
		socks, err := Parse(strings.NewReader(table), proto)
		if err != nil {
			return
		}
		for _, s := range socks {
			if s.Addr.Addr().IsLoopback() {
				t.Errorf("loopback socket kept: %v", s.Addr)
			}
		}
	})
}
