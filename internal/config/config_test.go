package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func write(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLoad(t *testing.T) {
	tests := []struct {
		name    string
		body    string
		wantErr string
		check   func(t *testing.T, c Config)
	}{
		{
			name: "minimal bot file keeps the defaults",
			body: "[slack]\nchannel = \"C0123456789\"\n",
			check: func(t *testing.T, c Config) {
				if c.Slack.Mode != ModeBot || !c.Watch.Logins || c.Alerts.MediumEvery.D() != 10*time.Minute {
					t.Errorf("defaults lost: %+v", c)
				}
				if c.Alerts.DigestEvery != 0 || c.Alerts.FailureSpike != 0 {
					t.Errorf("the noisy alerts are on by default: digest %v, spike %d", c.Alerts.DigestEvery, c.Alerts.FailureSpike)
				}
			},
		},
		{
			name: "the digest and spike alert turn on when asked",
			body: "[slack]\nchannel = \"C0123456789\"\n[alerts]\ndigest_every = \"24h\"\nfailure_spike = 30\n",
			check: func(t *testing.T, c Config) {
				if c.Alerts.DigestEvery != OnDigestEvery || c.Alerts.FailureSpike != OnFailureSpike {
					t.Errorf("digest %v spike %d", c.Alerts.DigestEvery, c.Alerts.FailureSpike)
				}
			},
		},
		{
			name: "off reads as zero",
			body: "[slack]\nchannel = \"C0123456789\"\n[alerts]\ndigest_every = \"off\"\n",
			check: func(t *testing.T, c Config) {
				if c.Alerts.DigestEvery != 0 {
					t.Errorf("digest %v, want off", c.Alerts.DigestEvery)
				}
			},
		},
		{
			name: "quiet networks are parsed and masked",
			body: "[slack]\nchannel = \"C0123456789\"\n[alerts]\nquiet_networks = [\"100.64.1.2/10\"]\n",
			check: func(t *testing.T, c Config) {
				if got := c.Alerts.QuietNetworks[0].String(); got != "100.64.0.0/10" {
					t.Errorf("prefix = %s", got)
				}
			},
		},
		{
			name: "geoip databases default to the country and asn files",
			body: "[slack]\nchannel = \"C0123456789\"\n",
			check: func(t *testing.T, c Config) {
				if len(c.GeoIP.Databases) != 2 || !strings.HasSuffix(c.GeoIP.Databases[0], "dbip-country-lite.mmdb") || !strings.HasSuffix(c.GeoIP.Databases[1], "dbip-asn-lite.mmdb") {
					t.Errorf("databases = %q", c.GeoIP.Databases)
				}
			},
		},
		{
			name: "geoip databases are replaced, not appended",
			body: "[slack]\nchannel = \"C0123456789\"\n[geoip]\ndatabases = [\"/srv/city.mmdb\"]\n",
			check: func(t *testing.T, c Config) {
				if len(c.GeoIP.Databases) != 1 || c.GeoIP.Databases[0] != "/srv/city.mmdb" {
					t.Errorf("databases = %q", c.GeoIP.Databases)
				}
			},
		},
		{name: "unknown key is rejected", body: "[slack]\nchannel = \"C0123456789\"\nchanel = \"x\"\n", wantErr: "unknown keys: slack.chanel"},
		{name: "bot mode needs a channel ID", body: "[slack]\nchannel = \"#alerts\"\n", wantErr: "not a channel ID"},
		{name: "webhook mode needs no channel", body: "[slack]\nmode = \"webhook\"\n"},
		{name: "bad mode", body: "[slack]\nmode = \"email\"\n", wantErr: "slack.mode"},
		{name: "relative extra path", body: "[slack]\nmode = \"webhook\"\n[watch]\nextra_paths = [\"etc/x\"]\n", wantErr: "not an absolute path"},
		{name: "bad duration", body: "[slack]\nmode = \"webhook\"\n[alerts]\ndigest_every = \"soon\"\n", wantErr: "digest_every"},
		{name: "too short a digest", body: "[slack]\nmode = \"webhook\"\n[alerts]\ndigest_every = \"1m\"\n", wantErr: "digest_every"},
		{name: "negative spike", body: "[slack]\nmode = \"webhook\"\n[alerts]\nfailure_spike = -1\n", wantErr: "failure_spike"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, err := Load(write(t, tt.body))
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want it to contain %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if tt.check != nil {
				tt.check(t, c)
			}
		})
	}
}

func TestSecret(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CREDENTIALS_DIRECTORY", dir)
	if err := os.WriteFile(filepath.Join(dir, SecretSlackToken), []byte("xoxb-test\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if v, err := Secret(SecretSlackToken); err != nil || v != "xoxb-test" {
		t.Fatalf("Secret = %q, %v", v, err)
	}
	if _, err := Secret(SecretSlackWebhook); err == nil {
		t.Fatal("missing secret did not fail")
	}
}

func TestSecretFallsBack(t *testing.T) {
	empty, fallback := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(fallback, SecretSlackToken), []byte("xoxb-file\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name    string
		dirs    []string
		want    string
		wantErr bool
	}{
		{name: "credentials directory without the secret", dirs: []string{empty, fallback}, want: "xoxb-file"},
		{name: "credentials directory that does not exist", dirs: []string{filepath.Join(empty, "gone"), fallback}, want: "xoxb-file"},
		{name: "missing everywhere", dirs: []string{empty, filepath.Join(empty, "gone")}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := secretFrom(tt.dirs, SecretSlackToken)
			if (err != nil) != tt.wantErr || got != tt.want {
				t.Fatalf("secretFrom = %q, %v", got, err)
			}
		})
	}
}

func TestValidChannelID(t *testing.T) {
	for id, want := range map[string]bool{
		"C0123456789": true,
		"G0123456789": true,
		"#alerts":     false,
		"C012":        false,
		"c0123456789": false,
		"D0123456789": false,
	} {
		if got := ValidChannelID(id); got != want {
			t.Errorf("ValidChannelID(%q) = %v, want %v", id, got, want)
		}
	}
}

func TestDurationText(t *testing.T) {
	for in, want := range map[time.Duration]string{
		10 * time.Minute:           "10m",
		time.Hour:                  "1h",
		90 * time.Minute:           "1h30m",
		90 * time.Second:           "1m30s",
		45 * time.Second:           "45s",
		time.Hour + 30*time.Second: "1h0m30s",
		24 * time.Hour:             "24h",
		0:                          "off",
	} {
		b, err := Duration(in).MarshalText()
		if err != nil || string(b) != want {
			t.Errorf("%s: got %q, %v, want %q", in, b, err, want)
		}
		var back Duration
		if err := back.UnmarshalText(b); err != nil || back.D() != in {
			t.Errorf("%q does not read back as %s: %s, %v", b, in, back.D(), err)
		}
	}
}
