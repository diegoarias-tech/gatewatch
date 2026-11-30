// Package notify defines where gatewatch sends what it finds.
package notify

import (
	"context"
	"errors"

	"github.com/diegoarias-tech/gatewatch/internal/event"
)

// ErrNotInChannel is wrapped when the channel exists but gatewatch is not a member.
var ErrNotInChannel = errors.New("the app is not in this channel")

// Receipt identifies a sent message so the same message can be updated later.
type Receipt struct {
	Channel string
	ID      string
}

// Notifier delivers incidents and digests to one destination.
type Notifier interface {
	Name() string
	// Verify checks the credentials and the destination without posting anything visible.
	Verify(ctx context.Context) error
	Open(ctx context.Context, inc event.Incident) (Receipt, error)
	// Update rewrites the message behind r and returns where it now lives; one that had to post a new message returns its receipt.
	Update(ctx context.Context, r Receipt, inc event.Incident) (Receipt, error)
	Digest(ctx context.Context, d event.Digest) error
}

// Tester is a Notifier that can post a visible test message, for `gatewatch test` and the setup.
type Tester interface {
	SendTest(ctx context.Context) error
}
