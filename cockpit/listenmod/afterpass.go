package listenmod

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

// AfterPassCap bounds one call of a function registered with AfterPass, whatever its every: a call gets
// min(every, AfterPassCap), so work that stalls delays the next pass by at most that much (SPEC §12.7).
var AfterPassCap = 20 * time.Second

// afterPassClock is the time the after-pass schedule reads; a test gives it a clock that moves per pass.
var afterPassClock = time.Now

// AfterPassRun is one call of a function registered with AfterPass, as a pass's line reports it: its name, and
// the error it returned or the panic it raised; no error is a call that succeeded.
type AfterPassRun struct {
	Name  string `json:"name"`
	Error string `json:"error,omitempty"`
}

// afterPassEntry is one registration. mu makes it run one call at a time, also across two listeners of one
// process; last is when its last call started.
type afterPassEntry struct {
	name  string
	every time.Duration
	f     func(ctx context.Context) error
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
	if err := afterPasses.register(name, every, f); err != nil {
		panic("listenmod.AfterPass: " + err.Error())
	}
}

func (r *afterPassRegistry) register(name string, every time.Duration, f func(ctx context.Context) error) error {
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
		run := AfterPassRun{Name: e.name}
		if err := e.call(ctx); err != nil {
			run.Error = err.Error()
		}
		out = append(out, run)
	}
	return out
}

// call runs f, which holds e.mu until it returns, under ctx bounded by min(every, AfterPassCap), turning a panic
// into an error. A call that does not return within the bound (it ignores its context) is reported and left to
// end on its own: it keeps the entry locked, so it is not called again until it has returned, and the listener
// goes on.
func (e *afterPassEntry) call(ctx context.Context) error {
	bound := min(e.every, AfterPassCap)
	cctx, cancel := context.WithTimeout(ctx, bound)
	done := make(chan error, 1)
	defer cancel()
	go func() {
		var err error
		func() {
			defer func() {
				if p := recover(); p != nil {
					err = fmt.Errorf("panicked: %v", p)
				}
			}()
			err = e.f(cctx)
		}()
		// Unlocked before the answer is handed over, so the entry is free again when the listener sees it.
		e.mu.Unlock()
		done <- err
	}()
	returned := func(err error) error {
		if err != nil && ctx.Err() == nil && errors.Is(cctx.Err(), context.DeadlineExceeded) {
			return fmt.Errorf("timed out after %s: %w", bound, err)
		}
		return err
	}
	select {
	case err := <-done:
		return returned(err)
	case <-cctx.Done():
	}
	// The bound or the listener's context ended: a call that honours its context returns at once.
	select {
	case err := <-done:
		return returned(err)
	case <-time.After(afterPassGrace):
		return fmt.Errorf("did not return within %s; it is not called again until it has", bound)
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
