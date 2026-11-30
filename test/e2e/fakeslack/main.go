// Command fakeslack answers the Slack Web API calls gatewatch makes and records each one, for the end-to-end tests.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"sync"
	"time"
)

const maxBody = 1 << 20

type record struct {
	Seq        int             `json:"seq"`
	Time       time.Time       `json:"time"`
	Method     string          `json:"method"`
	Authorized bool            `json:"authorized"`
	Body       json.RawMessage `json:"body"`
	TS         string          `json:"ts,omitempty"`
}

type server struct {
	token   string
	channel string
	logPath string

	mu  sync.Mutex
	seq int
	ts  int
}

func main() {
	addr := flag.String("addr", "127.0.0.1:8099", "address to listen on")
	logPath := flag.String("log", "fakeslack.jsonl", "file that receives one JSON line per API call")
	token := flag.String("token", "", "bot token every call must carry; empty accepts any")
	channel := flag.String("channel", "C0123456789", "channel ID the fake workspace reports")
	flag.Parse()

	s := &server{token: *token, channel: *channel, logPath: *logPath}
	if err := s.truncate(); err != nil {
		slog.Error("open log", "err", err)
		os.Exit(1)
	}
	srv := &http.Server{Addr: *addr, Handler: s.routes(), ReadHeaderTimeout: 5 * time.Second}
	slog.Info("fakeslack listening", "addr", *addr, "log", *logPath)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		slog.Error("serve", "err", err)
		os.Exit(1)
	}
}

func (s *server) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "ok\n") })
	mux.HandleFunc("GET /requests", s.requests)
	mux.HandleFunc("POST /reset", s.reset)
	mux.HandleFunc("POST /api/{method}", s.api)
	mux.HandleFunc("POST /{method}", s.api)
	return mux
}

func (s *server) api(w http.ResponseWriter, r *http.Request) {
	method := r.PathValue("method")
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxBody))
	if err != nil {
		http.Error(w, "read body", http.StatusBadRequest)
		return
	}
	var form url.Values
	if r.Header.Get("Content-Type") == "application/x-www-form-urlencoded" {
		form, _ = url.ParseQuery(string(raw))
	}
	if !json.Valid(raw) {
		raw, _ = json.Marshal(string(raw))
	}
	authorized := s.token == "" || r.Header.Get("Authorization") == "Bearer "+s.token

	s.mu.Lock()
	defer s.mu.Unlock()
	s.seq++
	rec := record{Seq: s.seq, Time: time.Now().UTC(), Method: method, Authorized: authorized, Body: raw}

	var resp map[string]any
	switch {
	case !authorized:
		resp = map[string]any{"ok": false, "error": "invalid_auth"}
	case method == "auth.test":
		resp = map[string]any{"ok": true, "url": "https://e2e.slack.com/", "team": "e2e", "user": "gatewatch", "team_id": "T0E2E", "user_id": "U0E2E", "bot_id": "B0E2E"}
	case method == "conversations.info" && form.Get("channel") == "":
		resp = map[string]any{"ok": false, "error": "invalid_arguments", "response_metadata": map[string]any{"messages": []string{"[ERROR] missing required field: channel"}}}
	case method == "conversations.info":
		resp = map[string]any{"ok": true, "channel": map[string]any{"id": s.channel, "name": "gatewatch-e2e", "is_member": true}}
	case method == "chat.postMessage":
		s.ts++
		rec.TS = fmt.Sprintf("1700000000.%06d", s.ts)
		resp = map[string]any{"ok": true, "channel": s.channel, "ts": rec.TS}
	case method == "chat.update":
		var in struct {
			TS string `json:"ts"`
		}
		_ = json.Unmarshal(raw, &in)
		rec.TS = in.TS
		resp = map[string]any{"ok": true, "channel": s.channel, "ts": in.TS}
	default:
		resp = map[string]any{"ok": false, "error": "unknown_method"}
	}

	if err := s.append(&rec); err != nil {
		http.Error(w, "record request", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(resp)
}

func (s *server) append(rec *record) error {
	line, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(s.logPath, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(append(line, '\n')); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

func (s *server) truncate() error {
	return os.WriteFile(s.logPath, nil, 0o600)
}

func (s *server) requests(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, err := os.ReadFile(s.logPath)
	if err != nil {
		http.Error(w, "read log", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/x-ndjson")
	_, _ = w.Write(b)
}

func (s *server) reset(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.truncate(); err != nil {
		http.Error(w, "reset log", http.StatusInternalServerError)
		return
	}
	s.seq = 0
	_, _ = io.WriteString(w, "ok\n")
}
