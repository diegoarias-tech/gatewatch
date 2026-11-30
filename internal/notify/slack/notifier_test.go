package slack

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/diegoarias-tech/gatewatch/internal/event"
	"github.com/diegoarias-tech/gatewatch/internal/notify"
)

type fakeSlack struct {
	mu      sync.Mutex
	calls   []string
	bodies  []map[string]any
	forms   []url.Values
	handler func(w http.ResponseWriter, method string, n int)
}

func (f *fakeSlack) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	var body map[string]any
	var form url.Values
	if r.Header.Get("Content-Type") == "application/x-www-form-urlencoded" {
		form, _ = url.ParseQuery(string(raw))
	} else {
		_ = json.Unmarshal(raw, &body)
	}
	f.mu.Lock()
	method := strings.TrimPrefix(r.URL.Path, "/")
	f.calls = append(f.calls, method)
	f.bodies = append(f.bodies, body)
	f.forms = append(f.forms, form)
	n := len(f.calls)
	f.mu.Unlock()
	f.handler(w, method, n)
}

func newBot(t *testing.T, f *fakeSlack) (*Notifier, *[]time.Duration) {
	t.Helper()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	var slept []time.Duration
	n, err := New(Options{
		Token: "xoxb-secret", Channel: "C0GATE", BaseURL: srv.URL,
		Now:   func() time.Time { return t0 },
		Sleep: func(_ context.Context, d time.Duration) error { slept = append(slept, d); return nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	return n, &slept
}

func ok(w http.ResponseWriter, extra string) {
	_, _ = io.WriteString(w, `{"ok":true`+extra+`}`)
}

// tsFor answers each post with its own ts.
func tsFor(w http.ResponseWriter, method string, n int) {
	if method == "chat.update" {
		ok(w, `,"channel":"C0GATE"`)
		return
	}
	ok(w, fmt.Sprintf(`,"channel":"C0GATE","ts":"1795971852.%06d"`, n))
}

func TestOpenThenUpdateEditsInPlace(t *testing.T) {
	f := &fakeSlack{handler: tsFor}
	n, _ := newBot(t, f)
	r, err := n.Open(context.Background(), goldenIncidents()["login_critical_open"])
	if err != nil {
		t.Fatal(err)
	}
	if r != (notify.Receipt{Channel: "C0GATE", ID: "1795971852.000001"}) {
		t.Fatalf("receipt = %+v", r)
	}
	updated, err := n.Update(context.Background(), r, goldenIncidents()["login_critical_updated"])
	if err != nil {
		t.Fatal(err)
	}
	if updated != r {
		t.Errorf("receipt after edit = %+v, want %+v", updated, r)
	}
	if got := strings.Join(f.calls, ","); got != "chat.postMessage,chat.update" {
		t.Errorf("calls = %s", got)
	}
	if f.bodies[1]["ts"] != r.ID || f.bodies[0]["text"] != nil || f.bodies[0]["unfurl_links"] != false || f.bodies[0]["unfurl_media"] != false {
		t.Errorf("unexpected bodies: %v", f.bodies)
	}
}

func TestUpdateRepostsAGoneMessage(t *testing.T) {
	f := &fakeSlack{handler: func(w http.ResponseWriter, method string, n int) {
		if method == "chat.update" {
			_, _ = io.WriteString(w, `{"ok":false,"error":"message_not_found"}`)
			return
		}
		tsFor(w, method, n)
	}}
	n, _ := newBot(t, f)
	old := notify.Receipt{Channel: "C0GATE", ID: "1795971852.000100"}
	r, err := n.Update(context.Background(), old, goldenIncidents()["login_critical_updated"])
	if err != nil {
		t.Fatal(err)
	}
	if r != (notify.Receipt{Channel: "C0GATE", ID: "1795971852.000002"}) {
		t.Errorf("receipt = %+v, want the new message", r)
	}
	if got := strings.Join(f.calls, ","); got != "chat.update,chat.postMessage" {
		t.Errorf("calls = %s", got)
	}
}

func TestErrorMapping(t *testing.T) {
	tests := []struct {
		name string
		code string
		meta string
		want string
		is   error
	}{
		{"not_in_channel", "not_in_channel", "", "invite the gatewatch app to the channel", notify.ErrNotInChannel},
		{"channel_not_found", "channel_not_found", "", "check the channel ID", nil},
		{"invalid_auth", "invalid_auth", "", "bot token is invalid or revoked", nil},
		{"missing_scope", "missing_scope", "", "reinstall it from the gatewatch manifest", nil},
		{"unknown code", "something_new", "", "something_new: unexpected Slack error", nil},
		{"unknown code with Slack's reason", "invalid_arguments", `["[ERROR] missing required field: channel"]`, "invalid_arguments: missing required field: channel", nil},
		{"control characters dropped", "invalid_arguments", `["bad\u001b[31m field"]`, "invalid_arguments: bad[31m field", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := &fakeSlack{handler: func(w http.ResponseWriter, _ string, _ int) {
				meta := ""
				if tt.meta != "" {
					meta = `,"response_metadata":{"messages":` + tt.meta + `}`
				}
				_, _ = io.WriteString(w, `{"ok":false,"error":"`+tt.code+`"`+meta+`}`)
			}}
			n, _ := newBot(t, f)
			_, err := n.Open(context.Background(), goldenIncidents()["login_critical_open"])
			var apiErr *APIError
			if !errors.As(err, &apiErr) || apiErr.Code != tt.code {
				t.Fatalf("err = %v, want APIError %s", err, tt.code)
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Errorf("err = %q, want it to contain %q", err, tt.want)
			}
			if tt.is != nil && !errors.Is(err, tt.is) {
				t.Errorf("errors.Is(%v, %v) = false", err, tt.is)
			}
			if strings.Contains(err.Error(), "xoxb-secret") {
				t.Error("error leaks the token")
			}
		})
	}
}

func TestRetryAfter429(t *testing.T) {
	f := &fakeSlack{handler: func(w http.ResponseWriter, _ string, n int) {
		if n < 3 {
			w.Header().Set("Retry-After", "7")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		ok(w, `,"channel":"C0GATE","ts":"1.2"`)
	}}
	n, slept := newBot(t, f)
	if _, err := n.Open(context.Background(), goldenIncidents()["login_critical_open"]); err != nil {
		t.Fatal(err)
	}
	if len(f.calls) != 3 {
		t.Errorf("calls = %d, want 3", len(f.calls))
	}
	var retries int
	for _, d := range *slept {
		if d == 7*time.Second {
			retries++
		}
	}
	if retries != 2 {
		t.Errorf("slept %v, want two 7s waits", *slept)
	}
}

func TestRetryGivesUp(t *testing.T) {
	f := &fakeSlack{handler: func(w http.ResponseWriter, _ string, _ int) { w.WriteHeader(http.StatusTooManyRequests) }}
	n, _ := newBot(t, f)
	_, err := n.Open(context.Background(), goldenIncidents()["login_critical_open"])
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Code != "ratelimited" {
		t.Fatalf("err = %v, want ratelimited", err)
	}
}

func TestPacingPerChannel(t *testing.T) {
	f := &fakeSlack{handler: func(w http.ResponseWriter, _ string, _ int) { ok(w, `,"channel":"C0GATE","ts":"1.2"`) }}
	n, slept := newBot(t, f)
	for range 3 {
		if _, err := n.Open(context.Background(), goldenIncidents()["watcher_started"]); err != nil {
			t.Fatal(err)
		}
	}
	want := []time.Duration{0, time.Second, 2 * time.Second}
	if len(*slept) != 3 || (*slept)[1] != want[1] || (*slept)[2] != want[2] {
		t.Errorf("slept %v, want %v", *slept, want)
	}
}

func TestVerify(t *testing.T) {
	tests := []struct {
		name   string
		member bool
		err    error
	}{
		{"member", true, nil},
		{"not a member", false, notify.ErrNotInChannel},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := &fakeSlack{handler: func(w http.ResponseWriter, method string, _ int) {
				switch method {
				case "conversations.info":
					ok(w, `,"channel":{"id":"C0GATE","name":"ops-alerts","is_member":`+map[bool]string{true: "true", false: "false"}[tt.member]+`}`)
				case "auth.test":
					ok(w, `,"team":"Acme"`)
				default:
					ok(w, "")
				}
			}}
			n, _ := newBot(t, f)
			ws, err := n.VerifyWorkspace(context.Background())
			if !errors.Is(err, tt.err) {
				t.Errorf("VerifyWorkspace = %v, want %v", err, tt.err)
			}
			if want := map[bool]Workspace{true: {Team: "Acme", Channel: "ops-alerts"}}[tt.member]; ws != want {
				t.Errorf("workspace = %+v, want %+v", ws, want)
			}
			if got := strings.Join(f.calls, ","); got != "auth.test,conversations.info" {
				t.Errorf("calls = %s", got)
			}
			if got := f.forms[1].Get("channel"); got != "C0GATE" {
				t.Errorf("conversations.info form channel = %q, want C0GATE: Slack's read methods ignore a JSON body", got)
			}
		})
	}
}

func TestSendTestEditsOnce(t *testing.T) {
	f := &fakeSlack{handler: func(w http.ResponseWriter, _ string, _ int) { ok(w, `,"channel":"C0GATE","ts":"1.2"`) }}
	n, _ := newBot(t, f)
	if err := n.SendTest(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(f.calls, ","); got != "chat.postMessage,chat.update" {
		t.Errorf("calls = %s", got)
	}
}

func TestWebhookMode(t *testing.T) {
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Error("webhook request carries an Authorization header")
		}
		raw, _ := io.ReadAll(r.Body)
		got = append(got, string(raw))
		_, _ = io.WriteString(w, "ok")
	}))
	defer srv.Close()
	n, err := New(Options{WebhookURL: srv.URL + "/services/T/B/X", Sleep: func(context.Context, time.Duration) error { return nil }})
	if err != nil {
		t.Fatal(err)
	}
	r, err := n.Open(context.Background(), goldenIncidents()["login_critical_open"])
	if err != nil {
		t.Fatal(err)
	}
	if _, err := n.Update(context.Background(), r, goldenIncidents()["login_critical_updated"]); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || !strings.Contains(got[1], "+3:05") {
		t.Errorf("webhook bodies = %v, want a post and a short follow-up", got)
	}
}

func TestWebhookErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, "no_service")
	}))
	defer srv.Close()
	n, _ := New(Options{WebhookURL: srv.URL, Sleep: func(context.Context, time.Duration) error { return nil }})
	_, err := n.Open(context.Background(), goldenIncidents()["login_critical_open"])
	if err == nil || !strings.Contains(err.Error(), "webhook URL was revoked") {
		t.Errorf("err = %v", err)
	}
}

func TestNewRejectsBadOptions(t *testing.T) {
	for name, o := range map[string]Options{
		"empty":        {},
		"token only":   {Token: "x"},
		"channel only": {Channel: "C"},
		"both":         {Token: "x", Channel: "C", WebhookURL: "https://hooks.slack.com/x"},
	} {
		if _, err := New(o); err == nil {
			t.Errorf("%s: New accepted invalid options", name)
		}
	}
}

func TestEmptyDigestSendsNothing(t *testing.T) {
	f := &fakeSlack{handler: func(w http.ResponseWriter, _ string, _ int) { ok(w, "") }}
	n, _ := newBot(t, f)
	if err := n.Digest(context.Background(), event.Digest{Host: host}); err != nil {
		t.Fatal(err)
	}
	if len(f.calls) != 0 {
		t.Errorf("empty digest posted %d calls", len(f.calls))
	}
}
