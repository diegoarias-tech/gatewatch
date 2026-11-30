// Package pam receives login records from the PAM session hook and emits them as events.
package pam

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// DefaultInbox is where the hook drops records and the source reads them.
const DefaultInbox = "/run/gatewatch/pam"

// maxRecord bounds what the source reads from one file.
const maxRecord = 4 << 10

// Record is one session opened through PAM.
type Record struct {
	User    string    `json:"user"`
	RHost   string    `json:"rhost,omitempty"`
	TTY     string    `json:"tty,omitempty"`
	Service string    `json:"service"`
	Time    time.Time `json:"time"`
}

// ParseRecord decodes and checks one inbox file.
func ParseRecord(b []byte) (Record, error) {
	if len(b) > maxRecord {
		return Record{}, fmt.Errorf("record is %d bytes, over %d", len(b), maxRecord)
	}
	var r Record
	if err := json.Unmarshal(b, &r); err != nil {
		return Record{}, fmt.Errorf("decode record: %w", err)
	}
	if r.User == "" || r.Service == "" || r.Time.IsZero() {
		return Record{}, errors.New("record lacks user, service or time")
	}
	return r, nil
}
