// Package spool is the durable outbox: every message is on disk before it is sent.
package spool

import "github.com/diegoarias-tech/gatewatch/internal/event"

// Message is one outgoing incident open, incident update or digest.
type Message struct {
	Seq      uint64          `json:"seq"`
	Incident *event.Incident `json:"incident,omitempty"`
	Digest   *event.Digest   `json:"digest,omitempty"`
}

// IncidentMessage wraps an incident for Enqueue.
func IncidentMessage(inc event.Incident) Message { return Message{Incident: &inc} }

// DigestMessage wraps a digest for Enqueue.
func DigestMessage(d event.Digest) Message { return Message{Digest: &d} }

func (m Message) info() bool {
	return m.Digest != nil || (m.Incident != nil && m.Incident.Severity == event.Info)
}
