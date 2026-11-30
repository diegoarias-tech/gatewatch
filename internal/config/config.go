// Package config loads and validates gatewatch's configuration file.
package config

import (
	"errors"
	"fmt"
	"io/fs"
	"net/netip"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
)

const (
	// DefaultPath is where the daemon and the setup look for the configuration.
	DefaultPath = "/etc/gatewatch/config.toml"
	// CredentialDir holds the secrets when systemd does not pass them as credentials.
	CredentialDir = "/etc/gatewatch/credentials" //nolint:gosec // G101: a directory path, not a credential
	// SecretSlackToken is the file name of the Slack bot token.
	SecretSlackToken = "slack-token"
	// SecretSlackWebhook is the file name of the Slack incoming webhook URL.
	SecretSlackWebhook = "slack-webhook"
)

// Mode selects how gatewatch posts to Slack.
type Mode string

const (
	// ModeBot posts with a bot token, which can thread follow-ups under the first message.
	ModeBot Mode = "bot"
	// ModeWebhook posts to an incoming webhook, which needs no app but cannot thread.
	ModeWebhook Mode = "webhook"
)

// Config is the whole configuration file; secrets never live in it.
type Config struct {
	Host   Host   `toml:"host"`
	Slack  Slack  `toml:"slack"`
	Alerts Alerts `toml:"alerts"`
	Watch  Watch  `toml:"watch"`
	GeoIP  GeoIP  `toml:"geoip"`
}

// Host names the machine in every alert.
type Host struct {
	Name string `toml:"name"`
}

// Slack says where alerts go.
type Slack struct {
	Mode    Mode   `toml:"mode"`
	Channel string `toml:"channel"`
}

// Alerts tunes what is sent and how often.
type Alerts struct {
	QuietNetworks []Prefix `toml:"quiet_networks"`
	MediumEvery   Duration `toml:"medium_every"`
	// DigestEvery sums up failed logins and Info events this often; "off", the default, sends no digest.
	DigestEvery Duration `toml:"digest_every"`
	// FailureSpike alerts once when failed logins pass this many in a minute; 0, the default, never does.
	FailureSpike int `toml:"failure_spike"`
}

// Values the setup sets when the digest or the spike alert is turned on; both default to off.
const (
	OnDigestEvery  = Duration(24 * time.Hour)
	OnFailureSpike = 30
)

// Watch turns each family of signals on or off.
type Watch struct {
	Logins    bool `toml:"logins"`
	Failures  bool `toml:"failures"`
	Privilege bool `toml:"privilege"`
	Accounts  bool `toml:"accounts"`
	Files     bool `toml:"files"`
	Ports     bool `toml:"ports"`
	Boot      bool `toml:"boot"`
	// PAM adds the PAM session hook, so a login is seen even when the journal misses it; off by default.
	PAM        bool     `toml:"pam"`
	ExtraPaths []string `toml:"extra_paths"`
}

// GeoIP lists the offline databases that locate remote addresses; the first with a field wins.
type GeoIP struct {
	Databases []string `toml:"databases"`
}

// Default returns the configuration a fresh install starts from.
func Default() Config {
	return Config{
		Slack: Slack{Mode: ModeBot},
		Alerts: Alerts{
			MediumEvery: Duration(10 * time.Minute),
		},
		Watch: Watch{
			Logins: true, Failures: true, Privilege: true, Accounts: true,
			Files: true, Ports: true, Boot: true,
		},
		GeoIP: GeoIP{Databases: []string{
			"/usr/share/gatewatch/dbip-country-lite.mmdb",
			"/usr/share/gatewatch/dbip-asn-lite.mmdb",
		}},
	}
}

// Load reads the file at path over the defaults, rejecting unknown keys, then validates it.
func Load(path string) (Config, error) {
	cfg := Default()
	md, err := toml.DecodeFile(path, &cfg)
	if err != nil {
		return Config{}, fmt.Errorf("read %s: %w", path, err)
	}
	if undecoded := md.Undecoded(); len(undecoded) > 0 {
		keys := make([]string, len(undecoded))
		for i, k := range undecoded {
			keys[i] = k.String()
		}
		return Config{}, fmt.Errorf("%s: unknown keys: %s", path, strings.Join(keys, ", "))
	}
	if err := cfg.Validate(); err != nil {
		return Config{}, fmt.Errorf("%s: %w", path, err)
	}
	return cfg, nil
}

var channelID = regexp.MustCompile(`^[CG][A-Z0-9]{8,}$`)

// ValidChannelID reports whether id looks like a Slack channel ID, which starts with C or G.
func ValidChannelID(id string) bool { return channelID.MatchString(id) }

// Validate reports every problem in the configuration at once.
func (c Config) Validate() error {
	var errs []error
	switch c.Slack.Mode {
	case ModeBot:
		if !ValidChannelID(c.Slack.Channel) {
			errs = append(errs, fmt.Errorf("slack.channel %q is not a channel ID (it starts with C or G)", c.Slack.Channel))
		}
	case ModeWebhook:
	default:
		errs = append(errs, fmt.Errorf("slack.mode %q must be %q or %q", c.Slack.Mode, ModeBot, ModeWebhook))
	}
	if c.Alerts.MediumEvery.D() < time.Minute {
		errs = append(errs, errors.New("alerts.medium_every must be at least 1m"))
	}
	if d := c.Alerts.DigestEvery.D(); d != 0 && d < 5*time.Minute {
		errs = append(errs, errors.New(`alerts.digest_every must be "off" or at least 5m`))
	}
	if c.Alerts.FailureSpike < 0 {
		errs = append(errs, errors.New("alerts.failure_spike must be 0 (off) or more"))
	}
	for _, p := range c.Watch.ExtraPaths {
		if !strings.HasPrefix(p, "/") {
			errs = append(errs, fmt.Errorf("watch.extra_paths: %q is not an absolute path", p))
		}
	}
	return errors.Join(errs...)
}

// Secret reads a secret from the systemd credentials directory, falling back to CredentialDir when systemd did not provide it.
func Secret(name string) (string, error) {
	dirs := []string{CredentialDir}
	if d := os.Getenv("CREDENTIALS_DIRECTORY"); d != "" {
		dirs = []string{d, CredentialDir}
	}
	return secretFrom(dirs, name)
}

func secretFrom(dirs []string, name string) (string, error) {
	var missing []error
	for _, dir := range dirs {
		v, err := readSecret(dir, name)
		if err == nil {
			return v, nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		missing = append(missing, err)
	}
	return "", errors.Join(missing...)
}

func readSecret(dir, name string) (string, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", fmt.Errorf("secret %s: %w", name, err)
	}
	defer root.Close()
	b, err := root.ReadFile(name)
	if err != nil {
		return "", fmt.Errorf("secret %s: %w", name, err)
	}
	v := strings.TrimSpace(string(b))
	if v == "" {
		return "", fmt.Errorf("secret %s is empty", name)
	}
	return v, nil
}

// Duration is a time.Duration written as "10m" or "1h" in the file.
type Duration time.Duration

// D returns the value as a time.Duration.
func (d Duration) D() time.Duration { return time.Duration(d) }

// UnmarshalText parses a Go duration string such as "10m", or "off" for zero.
func (d *Duration) UnmarshalText(b []byte) error {
	if string(b) == "off" {
		*d = 0
		return nil
	}
	v, err := time.ParseDuration(string(b))
	if err != nil {
		return err
	}
	*d = Duration(v)
	return nil
}

// MarshalText writes the shortest form UnmarshalText reads, such as "10m" rather than "10m0s".
func (d Duration) MarshalText() ([]byte, error) {
	if d == 0 {
		return []byte("off"), nil
	}
	s := time.Duration(d).String()
	if strings.HasSuffix(s, "m0s") {
		s = strings.TrimSuffix(s, "0s")
	}
	if strings.HasSuffix(s, "h0m") {
		s = strings.TrimSuffix(s, "0m")
	}
	return []byte(s), nil
}

// Prefix is a network written as "100.64.0.0/10" in the file.
type Prefix struct{ netip.Prefix }

// UnmarshalText parses a CIDR prefix and masks off any host bits.
func (p *Prefix) UnmarshalText(b []byte) error {
	v, err := netip.ParsePrefix(string(b))
	if err != nil {
		return err
	}
	p.Prefix = v.Masked()
	return nil
}

// MarshalText writes the prefix in CIDR notation.
func (p Prefix) MarshalText() ([]byte, error) { return []byte(p.String()), nil }
