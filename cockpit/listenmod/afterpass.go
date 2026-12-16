package listenmod

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

// AfterPassCap bounds one call of a function registered with AfterPass, whatever its every: a call gets
// min(every, AfterPassCap), so work that stalls delays the next pass by at most that much (SPEC §12.7).
var AfterPassCap = 20 * time.Second

// afterPassClock is the time the after-pass schedule reads; a test gives it a clock that moves per pass.
var afterPassClock = time.Now

// AfterPassResultRunes bounds the result a call reports (AfterPassResult): a longer one is cut to this many
// characters, the last of them "…", so a module cannot flood a pass's line (SPEC §12.7).
const AfterPassResultRunes = 200

// AfterPassRun is one call of a function registered with AfterPass or AfterPassResult, as a pass's line reports
// it: its name, the error it returned or the panic it raised (no error is a call that succeeded), and the result
// it returned, trimmed and cut at AfterPassResultRunes (empty is left out). A call that failed keeps the result
// it returned along with its error; a panic or a call that did not return has none.
type AfterPassRun struct {
	Name   string `json:"name"`
	Error  string `json:"error,omitempty"`
	Result string `json:"result,omitempty"`
}

// afterPassEntry is one registration. mu makes it run one call at a time, also across two listeners of one
// process; last is when its last call started.
type afterPassEntry struct {
	name  string
	every time.Duration
	f     func(ctx context.Context) (string, error)
	mu    sync.Mutex
	last  time.Time
}

type afterPassRegistry struct {
	mu      sync.Mutex
	started bool // a listener has started: a registration now is a programming error
	entries []*afterPassEntry
}

// afterPasses is the registry; a test replaces it with a fresh one.
var afterPasses = &afterPassRegistry{}

// AfterPass registers work a module wants done by the host listener (`listen run`, Go Listen) after a pass:
// f is called after a pass at most once per every, the first time after the listener's first pass, one
// registration after the other in the order registered, never two calls of it at once, under the listener's
// context bounded by min(every, AfterPassCap). An error or a panic of f is reported in that pass's line
// (afterPass: name and error) and never stops the listener. A registration keeps `listen run` on without
// listen.rules: its passes then only do this work. It is called from a module's init: an empty or
// duplicate name, a non-positive every, a nil f, or a registration after a listener started panics.
func AfterPass(name string, every time.Duration, f func(ctx context.Context) error) {
	var g func(ctx context.Context) (string, error)
	if f != nil {
		g = func(ctx context.Context) (string, error) { return "", f(ctx) }
	}
	if err := afterPasses.register(name, every, g); err != nil {
		panic("listenmod.AfterPass: " + err.Error())
	}
}

// AfterPassResult is AfterPass for work that says what it did: f returns a short result ("released 2, left held
// 1") the pass's line carries as afterPass's result, and listen run's stderr shows, so an operator sees the work
// doing something. The result is trimmed and cut at AfterPassResultRunes; an empty one is left out. A result f
// returns with an error is kept beside the error. Everything else is as AfterPass, which is this with no result.
func AfterPassResult(name string, every time.Duration, f func(ctx context.Context) (string, error)) {
	if err := afterPasses.register(name, every, f); err != nil {
		panic("listenmod.AfterPassResult: " + err.Error())
	}
}

func (r *afterPassRegistry) register(name string, every time.Duration, f func(ctx context.Context) (string, error)) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.started {
		return fmt.Errorf("%q registered after a listener started; register from init", name)
	}
	if name == "" || every <= 0 || f == nil {
		return fmt.Errorf("%q needs a name, a positive every and a function (every %s)", name, every)
	}
	for _, e := range r.entries {
		if e.name == name {
			return fmt.Errorf("%q is registered twice", name)
		}
	}
	r.entries = append(r.entries, &afterPassEntry{name: name, every: every, f: f})
	return nil
}

// start marks the registry started and returns its entries.
func (r *afterPassRegistry) start() []*afterPassEntry {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.started = true
	return append([]*afterPassEntry(nil), r.entries...)
}

// runAfterPass calls each entry that is due, one after the other, and returns the calls it made. An entry
// another listener of the process is calling right now is not due. Nothing is called once ctx has ended.
func runAfterPass(ctx context.Context, entries []*afterPassEntry) []AfterPassRun {
	var out []AfterPassRun
	for _, e := range entries {
		if ctx.Err() != nil {
			return out
		}
		if !e.mu.TryLock() {
			continue
		}
		now := afterPassClock()
		if !e.last.IsZero() && now.Sub(e.last) < e.every {
			e.mu.Unlock()
			continue
		}
		e.last = now
		result, err := e.call(ctx)
		run := AfterPassRun{Name: e.name, Result: boundResult(result)}
		if err != nil {
			run.Error = err.Error()
		}
		out = append(out, run)
	}
	return out
}

// boundResult is a call's result trimmed and cut at AfterPassResultRunes characters, the last of them "…".
func boundResult(s string) string {
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > AfterPassResultRunes {
		s = strings.TrimSpace(string(r[:AfterPassResultRunes-1])) + "…"
	}
	return s
}

// afterPassAnswer is what a call of f handed back.
type afterPassAnswer struct {
	result string
	err    error
}

// call runs f, which holds e.mu until it returns, under ctx bounded by min(every, AfterPassCap), turning a panic
// into an error (and no result). A call that does not return within the bound (it ignores its context) is reported and left to
// end on its own: it keeps the entry locked, so it is not called again until it has returned, and the listener
// goes on.
func (e *afterPassEntry) call(ctx context.Context) (string, error) {
	bound := min(e.every, AfterPassCap)
	cctx, cancel := context.WithTimeout(ctx, bound)
	done := make(chan afterPassAnswer, 1)
	defer cancel()
	go func() {
		var a afterPassAnswer
		func() {
			defer func() {
				if p := recover(); p != nil {
					a = afterPassAnswer{err: fmt.Errorf("panicked: %v", p)}
				}
			}()
			a.result, a.err = e.f(cctx)
		}()
		// Unlocked before the answer is handed over, so the entry is free again when the listener sees it.
		e.mu.Unlock()
		done <- a
	}()
	returned := func(a afterPassAnswer) (string, error) {
		if a.err != nil && ctx.Err() == nil && errors.Is(cctx.Err(), context.DeadlineExceeded) {
			return a.result, fmt.Errorf("timed out after %s: %w", bound, a.err)
		}
		return a.result, a.err
	}
	select {
	case a := <-done:
		return returned(a)
	case <-cctx.Done():
	}
	// The bound or the listener's context ended: a call that honours its context returns at once.
	select {
	case a := <-done:
		return returned(a)
	case <-time.After(afterPassGrace):
		return "", fmt.Errorf("did not return within %s; it is not called again until it has", bound)
	}
}

// afterPassGrace is how long the listener waits, once a call's context has ended, for the call to return.
var afterPassGrace = time.Second

// afterPassError is the calls that failed, as one error a failed pass's report carries along.
func afterPassError(runs []AfterPassRun) string {
	s := ""
	for _, r := range runs {
		if r.Error == "" {
			continue
		}
		if s != "" {
			s += "; "
		}
		s += r.Name + ": " + r.Error
	}
	return s
}
