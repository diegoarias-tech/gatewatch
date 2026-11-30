package main

import (
	"bufio"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func call(t *testing.T, url, token, body string) map[string]any {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if !strings.HasPrefix(body, "{") {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestAPI(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "calls.jsonl")
	s := &server{token: "xoxb-test", channel: "C0123456789", logPath: logPath}
	if err := s.truncate(); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(s.routes())
	defer srv.Close()

	tests := []struct {
		name   string
		path   string
		token  string
		body   string
		wantOK bool
		check  func(t *testing.T, out map[string]any)
	}{
		{name: "auth.test", path: "/api/auth.test", token: "xoxb-test", body: `{}`, wantOK: true},
		{name: "wrong token", path: "/api/auth.test", token: "xoxb-wrong", body: `{}`},
		{name: "lookup sent as JSON", path: "/api/conversations.info", token: "xoxb-test", body: `{"channel":"C0123456789"}`},
		{name: "member", path: "/api/conversations.info", token: "xoxb-test", body: `channel=C0123456789`, wantOK: true, check: func(t *testing.T, out map[string]any) {
			t.Helper()
			if ch, _ := out["channel"].(map[string]any); ch["is_member"] != true {
				t.Errorf("is_member = %v, want true", ch["is_member"])
			}
		}},
		{name: "post", path: "/api/chat.postMessage", token: "xoxb-test", body: `{"text":"hi"}`, wantOK: true, check: func(t *testing.T, out map[string]any) {
			t.Helper()
			if out["ts"] != "1700000000.000001" {
				t.Errorf("ts = %v, want the first stable ts", out["ts"])
			}
		}},
		{name: "update without prefix", path: "/chat.update", token: "xoxb-test", body: `{"ts":"1700000000.000001"}`, wantOK: true, check: func(t *testing.T, out map[string]any) {
			t.Helper()
			if out["ts"] != "1700000000.000001" {
				t.Errorf("ts = %v, want the edited message's ts", out["ts"])
			}
		}},
		{name: "unknown method", path: "/api/users.list", token: "xoxb-test", body: `{}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out := call(t, srv.URL+tt.path, tt.token, tt.body)
			if out["ok"] != tt.wantOK {
				t.Fatalf("ok = %v, want %v (%v)", out["ok"], tt.wantOK, out)
			}
			if tt.check != nil {
				tt.check(t, out)
			}
		})
	}

	f, err := os.Open(logPath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var recs []record
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var r record
		if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
			t.Fatalf("log line %q: %v", sc.Text(), err)
		}
		recs = append(recs, r)
	}
	if len(recs) != len(tests) {
		t.Fatalf("recorded %d calls, want %d", len(recs), len(tests))
	}
	if recs[1].Authorized {
		t.Error("a call with the wrong token was recorded as authorized")
	}

	resp, err := http.Post(srv.URL+"/reset", "text/plain", http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if b, _ := os.ReadFile(logPath); len(b) != 0 {
		t.Errorf("log after reset has %d bytes, want 0", len(b))
	}
}
