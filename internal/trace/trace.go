// Package trace prints a verb's phases with their durations on stderr when COCKPIT_TRACE is set: where a
// slow say or ask spends its time in a registry or an index nobody else can measure (userinterface, T12;
// MH 03.12. for ask). Off, a trace is nil and every method on it returns at once: it costs nothing.
package trace

import (
	"context"
	"fmt"
	"io"
	"os"
	"sync"
	"time"
)

// T is one verb's trace. A nil *T is a trace that is off.
type T struct {
	what        string
	mu          sync.Mutex
	start, last time.Time
	w           io.Writer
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

// Mark ends the phase named, since the last mark. The phases of a trace add up to its total.
func (t *T) Mark(phase string) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	now := time.Now()
	fmt.Fprintf(t.w, "trace %s: %-40s %8.3fs\n", t.what, phase, now.Sub(t.last).Seconds())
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
	fmt.Fprintf(t.w, "trace %s: · %-38s %8.3fs\n", t.what, item, d.Seconds())
}

// End prints the total since New.
func (t *T) End() {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	fmt.Fprintf(t.w, "trace %s: %-40s %8.3fs\n", t.what, "total", time.Since(t.start).Seconds())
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
