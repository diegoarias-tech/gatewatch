package tui

import (
	"net/netip"

	"github.com/diegoarias-tech/gatewatch/internal/config"
)

// Settings is everything the setup collects: the configuration plus the Slack secret.
type Settings struct {
	Mode          config.Mode
	Channel       string
	Secret        string
	Watch         config.Watch
	QuietNetworks []netip.Prefix
	// FailureDigest and SpikeAlert are off by default: on a server open to the internet they post all day.
	FailureDigest bool
	SpikeAlert    bool
}

// DefaultSettings starts from the configuration defaults, every watch on.
func DefaultSettings() Settings {
	d := config.Default()
	return Settings{Mode: d.Slack.Mode, Watch: d.Watch}
}

// Config maps the settings onto a configuration for host, leaving the secret out.
func (s Settings) Config(host string) config.Config {
	c := config.Default()
	c.Host.Name = host
	c.Slack.Mode = s.Mode
	c.Slack.Channel = s.Channel
	c.Watch = s.Watch
	if s.FailureDigest {
		c.Alerts.DigestEvery = config.OnDigestEvery
	}
	if s.SpikeAlert {
		c.Alerts.FailureSpike = config.OnFailureSpike
	}
	c.Alerts.QuietNetworks = make([]config.Prefix, 0, len(s.QuietNetworks))
	for _, p := range s.QuietNetworks {
		c.Alerts.QuietNetworks = append(c.Alerts.QuietNetworks, config.Prefix{Prefix: p})
	}
	return c
}

// SecretName is the credential file the secret is stored under.
func (s Settings) SecretName() string {
	if s.Mode == config.ModeWebhook {
		return config.SecretSlackWebhook
	}
	return config.SecretSlackToken
}
