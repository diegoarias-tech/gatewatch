package tui

import (
	"context"
	"errors"
)

// ErrAborted is returned by Run when the user quits before the install finishes.
var ErrAborted = errors.New("setup canceled")

// Result is the outcome of one preflight check.
type Result struct {
	OK     bool
	Warn   bool
	Detail string
	Fix    string
}

// Check is one named preflight check.
type Check struct {
	Name string
	Run  func(ctx context.Context) Result
}

// Preflight lists the checks run before setup and answers questions about the host.
type Preflight interface {
	Checks() []Check
	HasInterface(name string) bool
}

// Workspace names what a Slack credential reaches.
type Workspace struct {
	Team    string
	Channel string
}

// String reads "Connected to <team>, #<channel>", leaving out a team Slack did not name.
func (w Workspace) String() string {
	if w.Team == "" {
		return "Connected to #" + w.Channel
	}
	return "Connected to " + w.Team + ", #" + w.Channel
}

// SlackVerifier checks the Slack settings before anything is installed; Verify wraps notify.ErrNotInChannel when the app was never invited.
type SlackVerifier interface {
	Verify(ctx context.Context, s Settings) (Workspace, error)
	SendTest(ctx context.Context, s Settings) error
}

// Step is one ordered install step.
type Step struct {
	Name string
	Run  func(ctx context.Context) error
}

// Installer turns settings into the ordered steps that install gatewatch.
type Installer interface {
	Steps(s Settings) []Step
}

// Deps holds the preflight, Slack and install backends.
type Deps struct {
	Version   string
	Host      string
	Preflight Preflight
	Slack     SlackVerifier
	Installer Installer
}
