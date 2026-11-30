// Package slack delivers gatewatch incidents and digests to Slack with Block Kit.
package slack

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/diegoarias-tech/gatewatch/internal/event"
	"github.com/diegoarias-tech/gatewatch/internal/notify"
)

// DefaultBaseURL is the Slack Web API root.
const DefaultBaseURL = "https://slack.com/api"

// Options configures a Notifier; set Token and Channel for bot mode or WebhookURL for webhook mode.
type Options struct {
	Token      string
	Channel    string
	WebhookURL string
	BaseURL    string
	HTTPClient *http.Client
	Logger     *slog.Logger
	Now        func() time.Time
	Sleep      func(context.Context, time.Duration) error
}

// Notifier posts to Slack through a bot token or an incoming webhook.
type Notifier struct {
	token   string
	channel string
	webhook string
	baseURL string
	http    *http.Client
	log     *slog.Logger
	now     func() time.Time
	sleep   func(context.Context, time.Duration) error
	pace    *pacer
}

var (
	_ notify.Notifier = (*Notifier)(nil)
	_ notify.Tester   = (*Notifier)(nil)
)

// New validates o and returns a Notifier.
func New(o Options) (*Notifier, error) {
	bot := o.Token != "" || o.Channel != ""
	switch {
	case bot && o.WebhookURL != "":
		return nil, errors.New("slack: set a bot token and channel, or a webhook URL, not both")
	case bot && (o.Token == "" || o.Channel == ""):
		return nil, errors.New("slack: bot mode needs both a token and a channel")
	case !bot && o.WebhookURL == "":
		return nil, errors.New("slack: set a bot token and channel, or a webhook URL")
	}
	n := &Notifier{
		token:   o.Token,
		channel: o.Channel,
		webhook: o.WebhookURL,
		baseURL: strings.TrimRight(o.BaseURL, "/"),
		http:    o.HTTPClient,
		log:     o.Logger,
		now:     o.Now,
		sleep:   o.Sleep,
		pace:    &pacer{next: map[string]time.Time{}},
	}
	if n.baseURL == "" {
		n.baseURL = DefaultBaseURL
	}
	if n.http == nil {
		n.http = &http.Client{Timeout: 15 * time.Second}
	}
	if n.log == nil {
		n.log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	if n.now == nil {
		n.now = time.Now
	}
	if n.sleep == nil {
		n.sleep = sleepCtx
	}
	return n, nil
}

// Name reports the destination kind.
func (n *Notifier) Name() string {
	if n.webhook != "" {
		return "slack-webhook"
	}
	return "slack"
}

// Workspace names what a bot token reaches, as Slack reported it.
type Workspace struct {
	Team    string
	Channel string
}

// Verify checks the token with auth.test and that the bot is a member of the channel.
func (n *Notifier) Verify(ctx context.Context) error {
	_, err := n.VerifyWorkspace(ctx)
	return err
}

// VerifyWorkspace runs Verify and returns the team and channel names Slack gave, empty in webhook mode.
func (n *Notifier) VerifyWorkspace(ctx context.Context) (Workspace, error) {
	if n.webhook != "" {
		return Workspace{}, nil
	}
	var auth struct {
		Team string `json:"team"`
	}
	if err := n.call(ctx, "auth.test", struct{}{}, &auth); err != nil {
		return Workspace{}, err
	}
	var info struct {
		Channel struct {
			Name     string `json:"name"`
			IsMember bool   `json:"is_member"`
		} `json:"channel"`
	}
	if err := n.call(ctx, "conversations.info", url.Values{"channel": {n.channel}}, &info); err != nil {
		return Workspace{}, err
	}
	if !info.Channel.IsMember {
		return Workspace{}, fmt.Errorf("slack conversations.info: %w: %s", notify.ErrNotInChannel, inviteHint)
	}
	return Workspace{Team: auth.Team, Channel: info.Channel.Name}, nil
}

// Open posts a new incident as one message.
func (n *Notifier) Open(ctx context.Context, inc event.Incident) (notify.Receipt, error) {
	return n.send(ctx, n.renderIncident(inc))
}

// Update edits the incident's message in bot mode, reposting it if deleted, and posts a follow-up in webhook mode.
func (n *Notifier) Update(ctx context.Context, r notify.Receipt, inc event.Incident) (notify.Receipt, error) {
	if n.webhook != "" {
		if _, err := n.send(ctx, n.renderFollowUp(inc)); err != nil {
			return notify.Receipt{}, err
		}
		return r, nil
	}
	if r.ID == "" {
		return n.send(ctx, n.renderIncident(inc))
	}
	err := n.edit(ctx, r, n.renderIncident(inc))
	if uneditable(err) {
		return n.send(ctx, n.renderIncident(inc))
	}
	if err != nil {
		return notify.Receipt{}, err
	}
	return r, nil
}

func uneditable(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && (apiErr.Code == "message_not_found" || apiErr.Code == "cant_update_message")
}

// Digest posts the periodic summary, or nothing when it is empty.
func (n *Notifier) Digest(ctx context.Context, d event.Digest) error {
	if d.Total == 0 && len(d.Failures) == 0 && len(d.Other) == 0 {
		return nil
	}
	_, err := n.send(ctx, n.renderDigest(d))
	return err
}

// SendTest posts a test message and edits it once, to check both calls.
func (n *Notifier) SendTest(ctx context.Context) error {
	r, err := n.send(ctx, n.renderTest())
	if err != nil {
		return err
	}
	if n.webhook != "" {
		return nil
	}
	return n.edit(ctx, r, n.renderTestEdited())
}

func (n *Notifier) send(ctx context.Context, m message) (notify.Receipt, error) {
	key := n.channel
	if n.webhook != "" {
		key = "webhook"
	}
	if err := n.pace.wait(ctx, key, n.now, n.sleep); err != nil {
		return notify.Receipt{}, err
	}
	if n.webhook != "" {
		_, err := n.post(ctx, "webhook", n.webhook, m)
		return notify.Receipt{}, err
	}
	m.Channel = n.channel
	var out struct {
		Channel string `json:"channel"`
		TS      string `json:"ts"`
	}
	if err := n.call(ctx, "chat.postMessage", m, &out); err != nil {
		return notify.Receipt{}, err
	}
	return notify.Receipt{Channel: out.Channel, ID: out.TS}, nil
}

func (n *Notifier) edit(ctx context.Context, r notify.Receipt, m message) error {
	if err := n.pace.wait(ctx, r.Channel, n.now, n.sleep); err != nil {
		return err
	}
	m.Channel, m.TS = r.Channel, r.ID
	return n.call(ctx, "chat.update", m, nil)
}
