package rules

import (
	"strings"
	"testing"
	"time"

	"github.com/diegoarias-tech/gatewatch/internal/event"
)

func TestDigestAndSpikeOffByDefault(t *testing.T) {
	c := &clock{now: t0}
	sink := &recordingSink{}
	e := New(Options{Host: event.Host{Name: "web-1"}, MediumEvery: 10 * time.Minute, Now: c.Now}, &fakeEnricher{}, sink)

	for i := range 200 {
		mustHandle(t, e, failed(c.Now().Add(time.Duration(i)*100*time.Millisecond), "root", "203.0.113.7:4000"+itoa(int64(i%10))))
	}
	mustHandle(t, e, login(c.Now().Add(30*time.Second), "deploy", "203.0.113.7:51000", "journal", "publickey"))
	c.Advance(48 * time.Hour)
	mustTick(t, e)

	if len(sink.digests) != 0 {
		t.Errorf("a digest went out with the digest off")
	}
	for _, inc := range sink.incidents {
		if strings.HasPrefix(inc.Key, "spike/") {
			t.Errorf("a spike alert went out with the spike alert off")
		}
	}
	if got := severities(sink.incidents); len(got) != 1 || got[0] != event.Critical {
		t.Errorf("sent %v, want only the login, Critical after the failed attempts", got)
	}
	if e.digest.total != 0 || len(e.digest.groups) != 0 {
		t.Errorf("the digest off still gathered %d failures", e.digest.total)
	}
}
