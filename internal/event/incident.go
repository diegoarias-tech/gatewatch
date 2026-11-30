package event

import (
	"net/netip"
	"time"
)

// Severity ranks an incident and sets when it is sent and its bar color.
type Severity int

// Severities from least to most urgent.
const (
	Info Severity = iota
	Medium
	High
	Critical
)

func (s Severity) String() string {
	switch s {
	case Info:
		return "info"
	case Medium:
		return "medium"
	case High:
		return "high"
	case Critical:
		return "critical"
	default:
		return "unknown"
	}
}

// State says whether an incident is new, has grown, or is finished.
type State string

// The lifecycle of an incident as it is reported to Slack.
const (
	StateOpen    State = "open"
	StateUpdated State = "updated"
	StateClosed  State = "closed"
)

// Host identifies the machine gatewatch runs on and the gatewatch version watching it.
type Host struct {
	Name    string
	OS      string
	Version string
}

// Geo is what is known about a remote address, all of it optional.
type Geo struct {
	CountryCode string
	Country     string
	City        string
	ASN         uint32
	Org         string
	// Local is true for private, loopback, CGNAT, link-local and ULA addresses, which no database places.
	Local bool
}

// Context is what the pipeline learned about an incident beyond its events.
type Context struct {
	Geo              Geo
	FirstFromAddress bool
	FirstFromNetwork bool
	FirstFromCountry bool
	PriorFailures    int
	KeyOnlyHost      bool
	// Updater names the package manager whose run grouped this incident's file changes; empty for any other incident.
	Updater string
	// Reasons are plain-language phrases explaining the severity, in the order they apply.
	Reasons []string
}

// Incident groups related events, such as a login and what that session did next.
type Incident struct {
	Key      string
	Severity Severity
	State    State
	Host     Host
	Events   []Event
	Context  Context
	Opened   time.Time
	Updated  time.Time
	Sequence uint64
}

// FailureGroup summarizes failed logins from one address; it never names an account that does not exist.
type FailureGroup struct {
	Remote   netip.Addr
	Geo      Geo
	Attempts int
	Accounts []string
	Invalid  int
	Methods  []string
	First    time.Time
	Last     time.Time
}

// Digest is the periodic summary of failed logins and other low-severity events.
type Digest struct {
	Host     Host
	From     time.Time
	To       time.Time
	Failures []FailureGroup
	Total    int
	Other    []Event
}
