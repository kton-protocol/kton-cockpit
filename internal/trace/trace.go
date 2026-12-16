// Package trace prints a verb's phases with their durations on stderr when COCKPIT_TRACE is set: where a
// slow say or ask spends its time in a registry or an index nobody else can measure (userinterface, T12;
// MH 03.12. for ask). Off, a trace is nil and every method on it returns at once: it costs nothing.
//
// A trace started with Slow is never nil: it notes its phases without printing them, and once it ends, if it took
// longer than its bound, prints them in one line (16.12.: a slow ask says where its time went
// without a second run under COCKPIT_TRACE). With COCKPIT_TRACE set it prints as New's does, and no line besides.
package trace

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"
)

// T is one verb's trace. A nil *T is a trace that is off.
type T struct {
	what        string
	mu          sync.Mutex
	start, last time.Time
	w           io.Writer
	quiet       bool          // noting phases for a slow line, not printing them (Slow without COCKPIT_TRACE)
	slow        time.Duration // the bound past which a quiet trace prints its line
	phases      []phase
}

type phase struct {
	name string
	took time.Duration
}

// New starts a trace of what, printed to w (stderr when nil), or nil when COCKPIT_TRACE is not set.
func New(what string, w io.Writer) *T {
	if os.Getenv("COCKPIT_TRACE") == "" {
		return nil
	}
	if w == nil {
		w = os.Stderr
	}
	now := time.Now()
	return &T{what: what, start: now, last: now, w: w}
}

// Slow starts a trace of what that prints its phases in one line to w (stderr when nil) when it took longer than
// slow by its End; with COCKPIT_TRACE set it is New's trace.
func Slow(what string, w io.Writer, slow time.Duration) *T {
	if t := New(what, w); t != nil {
		return t
	}
	if w == nil {
		w = os.Stderr
	}
	now := time.Now()
	return &T{what: what, start: now, last: now, w: w, quiet: true, slow: slow}
}

// Mark ends the phase named, since the last mark. The phases of a trace add up to its total.
func (t *T) Mark(name string) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	now := time.Now()
	if t.quiet {
		t.phases = append(t.phases, phase{name, now.Sub(t.last)})
	} else {
		fmt.Fprintf(t.w, "trace %s: %-40s %8.3fs\n", t.what, name, now.Sub(t.last).Seconds())
	}
	t.last = now
}

// Detail names one part of the phase in progress (one source of several) with its duration, as a line that
// starts with "· ". It is inside the next Mark's phase, not a phase of its own, and moves no mark.
func (t *T) Detail(item string, d time.Duration) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.quiet {
		return // a slow line names the phases only
	}
	fmt.Fprintf(t.w, "trace %s: · %-38s %8.3fs\n", t.what, item, d.Seconds())
}

// End prints the total since New.
func (t *T) End() {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	total := time.Since(t.start)
	if !t.quiet {
		fmt.Fprintf(t.w, "trace %s: %-40s %8.3fs\n", t.what, "total", total.Seconds())
		return
	}
	if total < t.slow {
		return
	}
	// One line: the phases of a hundredth of a second or more, in order, and what came after the last mark.
	var b strings.Builder
	fmt.Fprintf(&b, "slow %s: %.3fs:", t.what, total.Seconds())
	sep := " "
	for _, p := range append(t.phases, phase{"(after the last phase)", time.Since(t.last)}) {
		if p.took < 10*time.Millisecond {
			continue
		}
		fmt.Fprintf(&b, "%s%s %.3fs", sep, p.name, p.took.Seconds())
		sep = "; "
	}
	fmt.Fprintln(t.w, b.String())
}

type ctxKey struct{}

// With carries t to the code a verb calls, which marks its own phases with From(ctx). An off trace is not
// carried.
func With(ctx context.Context, t *T) context.Context {
	if t == nil {
		return ctx
	}
	return context.WithValue(ctx, ctxKey{}, t)
}

// From is the trace ctx carries, nil when none (a nil trace marks nothing).
func From(ctx context.Context) *T {
	t, _ := ctx.Value(ctxKey{}).(*T)
	return t
}
