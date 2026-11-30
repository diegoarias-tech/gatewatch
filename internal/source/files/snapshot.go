package files

import (
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"time"

	"github.com/diegoarias-tech/gatewatch/internal/event"
)

// entry is what is known about one watched file; only authorized_keys files have their contents read.
type entry struct {
	category string
	account  string
	mode     fs.FileMode
	owner    [2]uint32
	size     int64
	mtime    time.Time
	keys     []event.Key
}

// snapshot maps a host path, as seen from inside the root, to its entry.
type snapshot map[string]entry

// take records every target that exists under root.
func take(root string, targets []target) snapshot {
	s := make(snapshot)
	for _, t := range targets {
		if !t.dir {
			s.add(root, t.path, t.category, t.account)
			continue
		}
		des, err := os.ReadDir(filepath.Join(root, t.path))
		if err != nil {
			continue
		}
		for _, de := range des {
			if de.IsDir() {
				continue
			}
			if t.match != "" {
				if ok, _ := path.Match(t.match, de.Name()); !ok {
					continue
				}
			}
			owner := t.account
			if t.namedByAccount {
				owner = de.Name()
			}
			s.add(root, path.Join(t.path, de.Name()), t.category, owner)
		}
	}
	return s
}

func (s snapshot) add(root, p, category, account string) {
	info, err := os.Stat(filepath.Join(root, p))
	if err != nil || info.IsDir() {
		return
	}
	e := entry{category: category, account: account, mode: info.Mode(), owner: ownerOf(info), size: info.Size(), mtime: info.ModTime()}
	if category == categorySSHKeys {
		if data, err := os.ReadFile(filepath.Join(root, p)); err == nil { //nolint:gosec // G304: p is a watched path from the config, under the host root
			e.keys = ParseAuthorizedKeys(data)
		}
	}
	s[p] = e
}

// diff returns one event per path that was created, removed or changed between two snapshots, sorted by path.
func diff(before, after snapshot, now time.Time) []event.Event {
	var out []event.Event
	for p, a := range after {
		b, ok := before[p]
		switch {
		case !ok:
			out = append(out, changeEvent(p, a, event.ChangeCreated, nil, a.keys, now))
		case a.mode != b.mode || a.owner != b.owner:
			out = append(out, changeEvent(p, a, event.ChangePermissions, nil, nil, now))
		case !a.mtime.Equal(b.mtime) || a.size != b.size:
			out = append(out, changeEvent(p, a, event.ChangeModified, b.keys, a.keys, now))
		}
	}
	for p, b := range before {
		if _, ok := after[p]; !ok {
			out = append(out, changeEvent(p, b, event.ChangeRemoved, b.keys, nil, now))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}

func changeEvent(p string, e entry, c event.Change, before, after []event.Key, now time.Time) event.Event {
	ev := event.Event{
		Kind:    event.KindFileChange,
		Time:    now,
		Source:  sourceName,
		Service: e.category,
		User:    e.account,
		Path:    p,
		Change:  c,
	}
	switch {
	case contentsHidden(p):
		ev.Detail = string(event.ChangeModified)
	case e.category == categorySSHKeys && c != event.ChangePermissions:
		added, removed := diffKeys(before, after)
		ev.Detail = keysDetail(len(added), len(removed))
		if len(added) == 1 {
			ev.Key = added[0]
		}
	}
	return ev
}

func keysDetail(added, removed int) string {
	plural := func(n int) string {
		if n == 1 {
			return "1 key"
		}
		return fmt.Sprintf("%d keys", n)
	}
	switch {
	case added > 0 && removed > 0:
		return "added " + plural(added) + ", removed " + plural(removed)
	case added > 0:
		return "added " + plural(added)
	case removed > 0:
		return "removed " + plural(removed)
	}
	return "no key changed"
}
