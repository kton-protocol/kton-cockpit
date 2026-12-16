package oxigraph

// budget.go: a free query's timeout counts the query, not a wait for the index (a window's poll on ai1, 16.12.). A request
// waits for busy.lock while another process's flush or restart holds it exclusively (idleflush.go), and a request the
// daemon dropped waits for that restart before it is sent again (afterRestart). Counted against the query's timeout,
// such a wait read as "the query ran longer than its timeout" though the query never reached the engine: a window
// polling every 30 s saw that while its own daemon sat idle. So the timeout runs only while the query is with the
// daemon (sent, evaluated, its answer read); a wait for the index is bounded on its own, by the same length, and a
// query that waited that long is refused as the index being busy (ErrBusy), not as a query that ran too long.

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/kton-protocol/kton-cockpit/internal/trace"
)

// ErrBusy is a free query that was not sent: the index was restarting or flushing (another process's, or this
// one's), or every query slot of its daemon was held (queryslots.go), for longer than the query's timeout.
var ErrBusy = errors.New("the index was busy (a flush or a restart of its daemon, or as many queries as it is sent at once) for longer than the query's timeout; the query was not run")

// errSpent is the cause a budget's context ends with when the query used its timeout up.
var errSpent = errors.New("the query's timeout is spent")

// budget is a query's timeout, counted only between run and pause: while a request is with the daemon.
type budget struct {
	ctx     context.Context
	cancel  context.CancelCauseFunc
	timeout time.Duration

	mu      sync.Mutex
	spent   time.Duration
	started time.Time
	timer   *time.Timer
}

type budgetKey struct{}

// withBudget is ctx carrying a budget of timeout for the requests made under it, which do counts (do). The budget's
// own context is the returned one: it ends with ctx, or when the query used timeout up (spentOut).
func withBudget(ctx context.Context, timeout time.Duration) (context.Context, *budget) {
	c, cancel := context.WithCancelCause(ctx)
	b := &budget{cancel: cancel, timeout: timeout}
	b.ctx = context.WithValue(c, budgetKey{}, b)
	return b.ctx, b
}

func budgetOf(ctx context.Context) *budget {
	b, _ := ctx.Value(budgetKey{}).(*budget)
	return b
}

// run counts the budget from now on; when the rest of it is gone, the context ends with errSpent.
func (b *budget) run() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.timer != nil {
		return
	}
	b.started = time.Now()
	b.timer = time.AfterFunc(max(b.timeout-b.spent, 0), func() { b.cancel(errSpent) })
}

// pause stops counting until run is called again.
func (b *budget) pause() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.timer == nil {
		return
	}
	b.timer.Stop()
	b.timer = nil
	b.spent += time.Since(b.started)
}

// spentOut says the query used its timeout up.
func (b *budget) spentOut() bool { return errors.Is(context.Cause(b.ctx), errSpent) }

// end lets the budget go.
func (b *budget) end() {
	b.pause()
	b.cancel(context.Canceled)
}

// waitBusy is d.busy for a request to path, and for a /query request one of the daemon's query slots after it
// (queryslots.go): under a budget, the wait for another's flush or restart and the wait for a slot are not counted,
// and are bounded together by the budget's length on their own (ErrBusy past it). It notes each wait on the trace
// (traceWait). done lets busy.lock go; slot is the query slot held, nil for none (sendHoldingSlot lets it go).
func (d *Daemon) waitBusy(ctx context.Context, path string) (done, slot func(), err error) {
	b := budgetOf(ctx)
	wctx := ctx
	if b != nil {
		var cancel context.CancelFunc
		wctx, cancel = context.WithTimeout(ctx, b.timeout)
		defer cancel()
	}
	began := time.Now()
	done, err = d.busy(wctx)
	if b != nil {
		traceWait(ctx, time.Since(began))
	}
	if err == nil {
		began = time.Now()
		if slot, err = d.querySlot(wctx, path); err != nil {
			done()
		} else if b != nil && time.Since(began) >= 50*time.Millisecond {
			trace.From(ctx).Mark("wait for a query slot (other queries on the index)")
		}
	}
	if err != nil {
		if b != nil && ctx.Err() == nil && errors.Is(err, context.DeadlineExceeded) {
			return nil, nil, ErrBusy
		}
		return nil, nil, err
	}
	return done, slot, nil
}

// traceWait marks a wait for busy.lock on the trace as its own phase, when there was one to speak of, so a slow
// ask's phases say how much of it was the index's restart rather than the engine.
func traceWait(ctx context.Context, waited time.Duration) {
	if waited >= 50*time.Millisecond {
		trace.From(ctx).Mark("wait for the index (a flush or restart)")
	}
}
