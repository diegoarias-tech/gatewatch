// Package source defines how gatewatch reads what happens on a host.
package source

import (
	"context"

	"github.com/diegoarias-tech/gatewatch/internal/event"
)

// Source watches one part of the host and emits events until its context ends.
type Source interface {
	Name() string
	// Run blocks until ctx is done; it returns an error only when the source cannot continue.
	Run(ctx context.Context, emit func(event.Event)) error
}
