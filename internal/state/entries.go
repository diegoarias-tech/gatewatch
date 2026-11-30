package state

import "time"

type seen struct {
	First time.Time `json:"first"`
	Last  time.Time `json:"last"`
}

type entries map[string]seen

// touch records key as seen at, evicting the least recently seen entries beyond limit.
func (e entries) touch(key string, at time.Time, limit int) entries {
	if e == nil {
		e = entries{}
	}
	cur, ok := e[key]
	switch {
	case !ok:
		cur = seen{First: at, Last: at}
	case at.After(cur.Last):
		cur.Last = at
	}
	e[key] = cur
	for len(e) > limit {
		oldest := ""
		for k, v := range e {
			if k != key && (oldest == "" || v.Last.Before(e[oldest].Last)) {
				oldest = k
			}
		}
		delete(e, oldest)
	}
	return e
}
