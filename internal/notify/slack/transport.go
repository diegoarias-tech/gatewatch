package slack

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

const (
	maxRetries = 3
	perChannel = time.Second
	maxBody    = 1 << 20
	maxDetail  = 200
)

type envelope struct {
	OK    bool   `json:"ok"`
	Error string `json:"error"`
	Meta  struct {
		Messages []string `json:"messages"`
	} `json:"response_metadata"`
}

func (e envelope) apiError(method string) *APIError {
	return &APIError{Method: method, Code: e.Error, Detail: detail(e.Meta.Messages)}
}

// detail turns Slack's response_metadata messages into one printable line.
func detail(messages []string) string {
	var parts []string
	for _, m := range messages {
		m = strings.Map(func(r rune) rune {
			if unicode.IsControl(r) {
				return -1
			}
			return r
		}, m)
		if m = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(m), "[ERROR]")); m != "" {
			parts = append(parts, m)
		}
	}
	s := strings.Join(parts, "; ")
	if r := []rune(s); len(r) > maxDetail {
		s = string(r[:maxDetail]) + "..."
	}
	return s
}

// encode sends url.Values as form fields, since Slack's read methods ignore a JSON body, and anything else as JSON.
func encode(payload any) (body []byte, contentType string, err error) {
	if v, ok := payload.(url.Values); ok {
		return []byte(v.Encode()), "application/x-www-form-urlencoded", nil
	}
	body, err = json.Marshal(payload)
	return body, "application/json; charset=utf-8", err
}

type pacer struct {
	mu   sync.Mutex
	next map[string]time.Time
}

// wait blocks until channel may receive another message, keeping about one per second.
func (p *pacer) wait(ctx context.Context, channel string, now func() time.Time, sleep func(context.Context, time.Duration) error) error {
	p.mu.Lock()
	t := now()
	at := p.next[channel]
	if at.Before(t) {
		at = t
	}
	p.next[channel] = at.Add(perChannel)
	p.mu.Unlock()
	return sleep(ctx, at.Sub(t))
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// post sends payload to endpoint, retrying on 429, and returns the raw body of the final answer.
func (n *Notifier) post(ctx context.Context, method, endpoint string, payload any) ([]byte, error) {
	body, contentType, err := encode(payload)
	if err != nil {
		return nil, fmt.Errorf("slack %s: encode: %w", method, err)
	}
	for attempt := 0; ; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
		if err != nil {
			return nil, fmt.Errorf("slack %s: %w", method, err)
		}
		req.Header.Set("Content-Type", contentType)
		if n.token != "" {
			req.Header.Set("Authorization", "Bearer "+n.token)
		}
		resp, err := n.http.Do(req)
		if err != nil {
			return nil, fmt.Errorf("slack %s: %w", method, redact(err, n.token, n.webhook))
		}
		raw, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
		resp.Body.Close()
		if err != nil {
			return nil, fmt.Errorf("slack %s: read: %w", method, err)
		}
		if resp.StatusCode == http.StatusTooManyRequests && attempt < maxRetries {
			wait := retryAfter(resp.Header.Get("Retry-After"))
			n.log.WarnContext(ctx, "slack rate limited", "method", method, "retry_after", wait)
			if err := n.sleep(ctx, wait); err != nil {
				return nil, fmt.Errorf("slack %s: %w", method, err)
			}
			continue
		}
		if resp.StatusCode == http.StatusTooManyRequests {
			return nil, &APIError{Method: method, Code: "ratelimited"}
		}
		if resp.StatusCode >= 300 {
			return raw, statusError(method, resp.StatusCode, raw)
		}
		return raw, nil
	}
}

func statusError(method string, status int, raw []byte) error {
	var r envelope
	if json.Unmarshal(raw, &r) == nil && r.Error != "" {
		return r.apiError(method)
	}
	if s := strings.TrimSpace(string(raw)); s != "" && !strings.ContainsAny(s, " <{") {
		return &APIError{Method: method, Code: s}
	}
	return fmt.Errorf("slack %s: HTTP %d", method, status)
}

func retryAfter(h string) time.Duration {
	s, err := strconv.Atoi(strings.TrimSpace(h))
	if err != nil || s < 1 {
		return time.Second
	}
	return time.Duration(s) * time.Second
}

// call runs a Web API method into out and fails on ok:false even when the status was 200.
func (n *Notifier) call(ctx context.Context, method string, payload, out any) error {
	raw, err := n.post(ctx, method, n.baseURL+"/"+method, payload)
	if err != nil {
		return err
	}
	var e envelope
	if err := json.Unmarshal(raw, &e); err != nil {
		return fmt.Errorf("slack %s: decode: %w", method, err)
	}
	if !e.OK {
		return e.apiError(method)
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("slack %s: decode: %w", method, err)
	}
	return nil
}

type redacted struct{ msg string }

func (r redacted) Error() string { return r.msg }

func redact(err error, secrets ...string) error {
	msg := err.Error()
	changed := false
	for _, s := range secrets {
		if s != "" && strings.Contains(msg, s) {
			msg = strings.ReplaceAll(msg, s, "[redacted]")
			changed = true
		}
	}
	if !changed {
		return err
	}
	return redacted{msg}
}
