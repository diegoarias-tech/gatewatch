package main

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/diegoarias-tech/gatewatch/internal/config"
	"github.com/diegoarias-tech/gatewatch/internal/notify/slack"
	"github.com/diegoarias-tech/gatewatch/internal/tui"
)

const apiURLEnv = "GATEWATCH_SLACK_API_URL"

func (e *env) notifier(mode config.Mode, channel, secret string) (*slack.Notifier, error) {
	o := slack.Options{BaseURL: e.getenv(apiURLEnv), HTTPClient: e.http}
	if mode == config.ModeWebhook {
		o.WebhookURL = secret
	} else {
		o.Token, o.Channel = secret, channel
	}
	n, err := slack.New(o)
	if err != nil {
		return nil, fmt.Errorf("slack: %w", err)
	}
	return n, nil
}

func (e *env) secret(mode config.Mode) (string, error) {
	name := config.SecretSlackToken
	if mode == config.ModeWebhook {
		name = config.SecretSlackWebhook
	}
	dir := e.getenv("CREDENTIALS_DIRECTORY")
	if dir == "" {
		dir = e.path(config.CredentialDir)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", fmt.Errorf("read the Slack secret: %w", err)
	}
	defer root.Close()
	b, err := root.ReadFile(name)
	if err != nil {
		return "", fmt.Errorf("read the Slack secret: %w", err)
	}
	v := strings.TrimSpace(string(b))
	if v == "" {
		return "", fmt.Errorf("the Slack secret %s is empty", name)
	}
	return v, nil
}

func (e *env) loadConfig() (config.Config, error) {
	return config.Load(e.path(config.DefaultPath))
}

func (e *env) verifySlack(ctx context.Context, s tui.Settings) (slack.Workspace, error) {
	n, err := e.notifier(s.Mode, s.Channel, s.Secret)
	if err != nil {
		return slack.Workspace{}, err
	}
	return n.VerifyWorkspace(ctx)
}
