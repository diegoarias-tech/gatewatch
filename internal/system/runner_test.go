package system

import (
	"context"
	"strings"
	"sync"
	"testing"
)

type fakeRunner struct {
	mu      sync.Mutex
	calls   []string
	outputs map[string]string
	errs    map[string]error
}

func (f *fakeRunner) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	cmd := strings.Join(append([]string{name}, args...), " ")
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, cmd)
	return []byte(f.outputs[cmd]), f.errs[cmd]
}

func (f *fakeRunner) Calls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}

func fakeRun(t *testing.T, d *Doctor) *fakeRunner {
	t.Helper()
	f, ok := d.Run.(*fakeRunner)
	if !ok {
		t.Fatalf("doctor runs commands through %T, want *fakeRunner", d.Run)
	}
	return f
}
