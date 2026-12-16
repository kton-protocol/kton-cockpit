package cockpit

import (
	"io"
	"time"

	"github.com/kton-protocol/kton-cockpit/internal/trace"
)

// A trace of a verb's phases with their durations, on stderr, when COCKPIT_TRACE is set: where a slow say
// or ask spends its time in a registry or an index nobody else can measure (internal/trace). Off, it
// costs nothing.

// traceOut is where a trace goes, stderr when nil (as it is when the trace starts); a test replaces it.
var traceOut io.Writer

func newTrace(what string) *trace.T { return trace.New(what, traceOut) }

// slowAsk is how long an ask may take before it says on stderr, in one line, where its time went (the phases its
// trace notes), without COCKPIT_TRACE: every ask, at the command line, over MCP and under serve. A test lowers it.
var slowAsk = 5 * time.Second

func slowTrace(what string) *trace.T { return trace.Slow(what, traceOut, slowAsk) }
