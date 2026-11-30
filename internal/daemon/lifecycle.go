package daemon

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/diegoarias-tech/gatewatch/internal/event"
)

const (
	lifecycleFile = "lifecycle.json"
	// foldWindow is how close a stop and the next start, or a restart and the next stop, must be to share one message.
	foldWindow = 2 * time.Minute
	// maxSteps starts a new message once a run of restarts holds this many starts and stops.
	maxSteps = 200
)

// lifecycle is the watcher's current start and stop message, kept across restarts so the next process can edit it.
type lifecycle struct {
	Key   string          `json:"key"`
	Steps []lifecycleStep `json:"steps"`
}

type lifecycleStep struct {
	Detail string    `json:"detail"`
	Time   time.Time `json:"time"`
}

// loadLifecycle reads the message the previous process left; a missing or unreadable file starts afresh.
func loadLifecycle(stateDir string) lifecycle {
	var l lifecycle
	b, err := os.ReadFile(filepath.Join(stateDir, lifecycleFile)) //nolint:gosec // G304: a constant file name under the state directory
	if err != nil || json.Unmarshal(b, &l) != nil {
		return lifecycle{}
	}
	return l
}

func (l lifecycle) save(stateDir string) error {
	return writeJSON(stateDir, lifecycleFile, l, 0o600)
}

// announce returns the message for detail at now, folding a stop and a quick restart into one message.
func (l *lifecycle) announce(host event.Host, detail string, now time.Time) event.Incident {
	if !l.folds(detail, now) {
		l.Key = "watcher-" + detail + "-" + strconv.FormatInt(now.UnixNano(), 36)
		l.Steps = nil
	}
	l.Steps = append(l.Steps, lifecycleStep{Detail: detail, Time: now})

	inc := event.Incident{
		Key:      l.Key,
		Severity: event.Info,
		State:    event.StateOpen,
		Host:     host,
		Opened:   l.Steps[0].Time,
		Updated:  now,
	}
	if len(l.Steps) > 1 {
		inc.State = event.StateUpdated
	}
	for _, s := range l.Steps {
		inc.Events = append(inc.Events, event.Event{Kind: event.KindWatcher, Time: s.Time, Source: "gatewatch", Detail: s.Detail})
	}
	return inc
}

func (l *lifecycle) folds(detail string, now time.Time) bool {
	if l.Key == "" || len(l.Steps) == 0 || len(l.Steps) >= maxSteps {
		return false
	}
	last := l.Steps[len(l.Steps)-1]
	if since := now.Sub(last.Time); since < 0 || since > foldWindow {
		return false
	}
	switch detail {
	case event.WatcherStarted:
		return last.Detail == event.WatcherStopped
	case event.WatcherStopped:
		return last.Detail == event.WatcherStarted && len(l.Steps) > 1
	}
	return false
}
