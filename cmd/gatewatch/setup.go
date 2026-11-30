package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/diegoarias-tech/gatewatch/internal/config"
	"github.com/diegoarias-tech/gatewatch/internal/system"
	"github.com/diegoarias-tech/gatewatch/internal/tui"
)

var watchNames = []string{"logins", "failures", "privilege", "accounts", "files", "ports", "boot"}

type setupFlags struct {
	nonInteractive bool
	mode           string
	channel        string
	tokenFile      string
	webhookFile    string
	watch          string
	failureDigest  bool
	spikeAlert     bool
	quiet          []string
	hostName       string
	pamHook        bool
	output         string
	demo           bool
}

type setupResult struct {
	Changed bool   `json:"changed"`
	Config  string `json:"config"`
}

func newSetupCmd(e *env) *cobra.Command {
	var f setupFlags
	cmd := &cobra.Command{
		Use:   "setup",
		Short: "Connect Slack and install the service",
		Long:  "Set up gatewatch: check the host, connect Slack, choose what to watch, then install and start the service.",
		Example: "  sudo gatewatch setup\n" +
			"  printf %s \"$TOKEN\" | sudo gatewatch setup --non-interactive --slack-mode bot \\\n" +
			"    --slack-channel C0123456789 --slack-token-file - --output json",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if f.demo {
				return setupDemo(cmd.Context(), e)
			}
			if f.nonInteractive {
				return setupNonInteractive(cmd.Context(), e, f)
			}
			return setupInteractive(cmd.Context(), e)
		},
	}
	fl := cmd.Flags()
	fl.BoolVar(&f.nonInteractive, "non-interactive", false, "set up from flags, without the interface")
	fl.StringVar(&f.mode, "slack-mode", "bot", "how to post: bot or webhook")
	fl.StringVar(&f.channel, "slack-channel", "", "channel ID for bot mode, starting with C or G")
	fl.StringVar(&f.tokenFile, "slack-token-file", "", "file holding the bot token, or - for stdin")
	fl.StringVar(&f.webhookFile, "slack-webhook-file", "", "file holding the webhook URL, or - for stdin")
	fl.StringVar(&f.watch, "watch", strings.Join(watchNames, ","), "what to watch, comma separated")
	fl.BoolVar(&f.failureDigest, "failure-digest", false, "send a daily digest of failed logins (noisy on a server open to the internet)")
	fl.BoolVar(&f.spikeAlert, "spike-alert", false, "alert when failed logins pass 30 a minute (noisy on a server open to the internet)")
	fl.StringArrayVar(&f.quiet, "quiet-network", nil, "network whose logins stay quiet, as a CIDR (repeatable)")
	fl.StringVar(&f.hostName, "host-name", "", "name shown in alerts (default: the hostname)")
	fl.BoolVar(&f.pamHook, "pam-hook", false, "also detect logins through a PAM session hook")
	fl.StringVar(&f.output, "output", "text", "result format: text or json")
	fl.BoolVar(&f.demo, "demo", false, "run the interface against fakes that change nothing, for recordings")
	fl.Lookup("demo").Hidden = true
	return cmd
}

func setupDemo(ctx context.Context, e *env) error {
	if !e.isTTY() {
		return invalid("the demo needs a terminal")
	}
	return tui.RunDemo(ctx)
}

func setupInteractive(ctx context.Context, e *env) error {
	if !e.isTTY() {
		return invalid("setup needs a terminal: use setup --non-interactive for scripts")
	}
	if err := requireRoot(e, "setup"); err != nil {
		return err
	}
	host, err := e.hostname()
	if err != nil {
		return fmt.Errorf("read the hostname: %w", err)
	}
	deps := tui.Deps{
		Version:   version,
		Host:      host,
		Preflight: preflight{e: e},
		Slack:     verifier{e: e},
		Installer: installer{e: e, host: host},
	}
	if _, err := e.interactive(ctx, deps); err != nil {
		if errors.Is(err, tui.ErrAborted) {
			return &exitError{code: exitInvalid, err: err}
		}
		return fmt.Errorf("setup: %w", err)
	}
	return nil
}

func (f setupFlags) settings(e *env) (tui.Settings, string, error) {
	s := tui.DefaultSettings()
	if f.output != "json" && f.output != "text" {
		return s, "", invalid("--output %q must be json or text", f.output)
	}
	secretFile := ""
	switch config.Mode(f.mode) {
	case config.ModeBot:
		if !config.ValidChannelID(f.channel) {
			return s, "", invalid("--slack-channel %q is not a channel ID: it starts with C or G", f.channel)
		}
		if f.webhookFile != "" {
			return s, "", invalid("--slack-webhook-file is for webhook mode")
		}
		if f.tokenFile == "" {
			return s, "", invalid("bot mode needs --slack-token-file")
		}
		secretFile = f.tokenFile
	case config.ModeWebhook:
		if f.tokenFile != "" || f.channel != "" {
			return s, "", invalid("--slack-token-file and --slack-channel are for bot mode")
		}
		if f.webhookFile == "" {
			return s, "", invalid("webhook mode needs --slack-webhook-file")
		}
		secretFile = f.webhookFile
	default:
		return s, "", invalid("--slack-mode %q must be bot or webhook", f.mode)
	}
	s.Mode, s.Channel = config.Mode(f.mode), f.channel

	w, err := parseWatch(f.watch)
	if err != nil {
		return s, "", err
	}
	w.PAM = f.pamHook
	s.Watch = w
	s.FailureDigest, s.SpikeAlert = f.failureDigest, f.spikeAlert

	for _, q := range f.quiet {
		p, err := netip.ParsePrefix(q)
		if err != nil {
			return s, "", invalid("--quiet-network %q is not a CIDR such as 10.0.0.0/8", q)
		}
		s.QuietNetworks = append(s.QuietNetworks, p.Masked())
	}

	secret, err := readSecret(e.stdin, secretFile)
	if err != nil {
		return s, "", err
	}
	if s.Mode == config.ModeWebhook && !strings.HasPrefix(secret, "https://") {
		return s, "", invalid("the webhook URL must start with https://")
	}
	s.Secret = secret

	host := f.hostName
	if host == "" {
		if host, err = e.hostname(); err != nil {
			return s, "", fmt.Errorf("read the hostname: %w", err)
		}
	}
	return s, host, nil
}

func parseWatch(list string) (config.Watch, error) {
	var w config.Watch
	set := map[string]*bool{
		"logins": &w.Logins, "failures": &w.Failures, "privilege": &w.Privilege, "accounts": &w.Accounts,
		"files": &w.Files, "ports": &w.Ports, "boot": &w.Boot,
	}
	chosen := false
	for name := range strings.SplitSeq(list, ",") {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		p, ok := set[name]
		if !ok {
			return w, invalid("--watch %q is unknown: choose from %s", name, strings.Join(watchNames, ", "))
		}
		*p, chosen = true, true
	}
	if !chosen {
		return w, invalid("--watch needs at least one of %s", strings.Join(watchNames, ", "))
	}
	return w, nil
}

func readSecret(stdin io.Reader, path string) (string, error) {
	var b []byte
	var err error
	if path == "-" {
		b, err = io.ReadAll(stdin)
	} else {
		b, err = os.ReadFile(path) //nolint:gosec // G304: the secret file the operator named on the command line
	}
	if err != nil {
		return "", invalid("read the Slack secret: %w", err)
	}
	v := strings.TrimSpace(string(b))
	if v == "" {
		return "", invalid("the Slack secret is empty")
	}
	return v, nil
}

func setupNonInteractive(ctx context.Context, e *env, f setupFlags) error {
	s, host, err := f.settings(e)
	if err != nil {
		return err
	}
	cfg := s.Config(host)
	if err := cfg.Validate(); err != nil {
		return &exitError{code: exitInvalid, err: err}
	}
	if err := requireRoot(e, "setup"); err != nil {
		return err
	}
	if _, err := e.verifySlack(ctx, s); err != nil {
		return &exitError{code: exitRejected, err: fmt.Errorf("settings rejected by Slack, nothing was written: %w", err)}
	}
	progress := func(st system.Step) {
		if f.output == "text" {
			printStep(e.stderr, e.theme, st)
		}
	}
	changed, err := e.install(ctx, system.Plan{Config: cfg, Secret: s.Secret}, progress)
	if err != nil {
		return err
	}
	if f.output == "json" {
		return json.NewEncoder(e.stdout).Encode(setupResult{Changed: changed, Config: config.DefaultPath})
	}
	if changed {
		fmt.Fprintln(e.stdout, "gatewatch is installed and running.")
	} else {
		fmt.Fprintln(e.stdout, "gatewatch is already set up this way. Nothing changed.")
	}
	return nil
}

func (e *env) installer(progress func(system.Step)) system.Installer {
	return system.Installer{Root: e.root, Run: e.run, Progress: progress, ActiveTimeout: e.activeTimeout}
}

func (e *env) install(ctx context.Context, p system.Plan, progress func(system.Step)) (bool, error) {
	if url := e.getenv(apiURLEnv); url != "" {
		p.Env = map[string]string{apiURLEnv: url}
	}
	changed, err := e.installer(progress).Install(ctx, p)
	if err != nil {
		return changed, fmt.Errorf("install: %w", err)
	}
	return changed, nil
}
