package journal

import (
	"encoding/json"
	"fmt"
	"strconv"
	"time"
)

// entry is the subset of a journalctl JSON record the source reads.
type entry struct {
	Cursor     string  `json:"__CURSOR"`
	Realtime   string  `json:"__REALTIME_TIMESTAMP"`
	Identifier string  `json:"SYSLOG_IDENTIFIER"`
	PID        string  `json:"_PID"`
	Message    message `json:"MESSAGE"`
}

// message accepts MESSAGE as a string or, for non-UTF-8 text, as an array of bytes.
type message string

func (m *message) UnmarshalJSON(b []byte) error {
	if string(b) == "null" {
		*m = ""
		return nil
	}
	if len(b) > 0 && b[0] == '[' {
		var raw []byte
		var ints []int
		if err := json.Unmarshal(b, &ints); err != nil {
			return fmt.Errorf("decode MESSAGE bytes: %w", err)
		}
		raw = make([]byte, len(ints))
		for i, v := range ints {
			if v < 0 || v > 255 {
				return fmt.Errorf("decode MESSAGE bytes: value %d out of range", v)
			}
			raw[i] = byte(v)
		}
		*m = message(raw)
		return nil
	}
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return fmt.Errorf("decode MESSAGE: %w", err)
	}
	*m = message(s)
	return nil
}

func parseEntry(line []byte) (entry, error) {
	var e entry
	if err := json.Unmarshal(line, &e); err != nil {
		return entry{}, fmt.Errorf("decode journal entry: %w", err)
	}
	return e, nil
}

func (e entry) time() time.Time {
	us, err := strconv.ParseInt(e.Realtime, 10, 64)
	if err != nil {
		return time.Time{}
	}
	return time.UnixMicro(us).UTC()
}

func (e entry) pid() int {
	pid, err := strconv.Atoi(e.PID)
	if err != nil {
		return 0
	}
	return pid
}
