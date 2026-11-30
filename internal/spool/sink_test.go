package spool_test

import (
	"github.com/diegoarias-tech/gatewatch/internal/rules"
	"github.com/diegoarias-tech/gatewatch/internal/spool"
)

var _ rules.Sink = (*spool.Spool)(nil)
