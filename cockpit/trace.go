package cockpit

import (
	"io"

	"github.com/kton-protocol/kton-cockpit/internal/trace"
)

// A trace of a verb's phases with their durations, on stderr, when COCKPIT_TRACE is set: where a slow say
// or ask spends its time in a registry or an index nobody else can measure (internal/trace). Off, it
// costs nothing.

// traceOut is where a trace goes, stderr when nil (as it is when the trace starts); a test replaces it.
var traceOut io.Writer

func newTrace(what string) *trace.T { return trace.New(what, traceOut) }
