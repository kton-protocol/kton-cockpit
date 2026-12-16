package oxigraph

// queryslots.go: a cap on the queries one index daemon evaluates at once, across processes (MH 16.12.). A window
// polls with four queries every 30 s, several windows and lanes read one daemon, and a query the cockpit gave up on
// runs on in the engine until its own timeout (MaxQueryTimeout): with no cap a busy daemon took every poll's
// queries on top of the ones it was still evaluating. So a /query request holds one of MaxQueriesInFlight lock
// slots in the index directory (query-slot-<i>) while it is with the daemon, and one that finds every slot held
// waits for one. The wait is a wait for the index, like the one for a flush or restart (budget.go): not counted in
// the query's timeout, bounded on its own by the same length, and refused as index.busy past it.
//
// A slot is the engine's, not the caller's: a query the cockpit gives up on (its timeout spent, or its caller's
// context ended) is still evaluated by the engine until its answer or the engine's own timeout (--timeout-s,
// MaxQueryTimeout; measured: 100 % CPU 8 s after the client left), and a query sent through it is not cancelled
// with its caller. So the caller is answered at once, and the request goes on, detached, until the engine answers
// (the answer is read and dropped) or MaxQueryTimeout and abandonedGrace pass; only then is its slot let go
// (sendHoldingSlot). busy.lock is let go with the caller, so a flush or restart does not wait for an abandoned
// query (a restart ends its evaluation). The slots are flocks: a process that ends lets its own go.
//
// The number is the daemon's, not a repository's: every repository whose index directory is the same shares the
// daemon, and a configuration key per repository would let two of them disagree about one daemon's slots. So it is
// a constant.

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sync/atomic"
	"time"

	"github.com/kton-protocol/kton-cockpit/internal/flock"
)

// MaxQueriesInFlight is how many /query requests one index daemon is sent at once, by every cockpit on the machine
// together.
const MaxQueriesInFlight = 4

// querySlots is MaxQueriesInFlight; a variable so a test can lower it.
var querySlots = MaxQueriesInFlight

// slotEvery is how often a query that found every slot held looks again.
var slotEvery = 20 * time.Millisecond

// QuerySlotFile is the lock file of slot i in an index directory.
func QuerySlotFile(dir string, i int) string {
	return filepath.Join(dir, fmt.Sprintf("query-slot-%d", i))
}

// querySlot holds one of the daemon's query slots for a request to path until the returned func is called: only a
// /query request to a daemon with an index directory, and none made under the daemon lock (a start's or restart's
// own check, which every slot holder may be waiting for behind busy.lock). A slot that cannot be taken at all (the
// directory cannot be written) is not waited for: the request goes uncapped, as busy does. The func is nil when the
// request takes no slot. It waits while ctx lasts, and fails with ctx's error when it ends.
func (d *Daemon) querySlot(ctx context.Context, path string) (func(), error) {
	if d.Dir == "" || path != "/query" || ctx.Value(underDaemonLock{}) != nil {
		return nil, nil
	}
	n := max(querySlots, 1)
	first := os.Getpid() % n // processes start at different slots, so the first try usually finds one free
	for {
		for k := range n {
			unlock, held, err := flock.TryLock(QuerySlotFile(d.Dir, (first+k)%n))
			if err != nil {
				return nil, nil
			}
			if !held {
				return unlock, nil
			}
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(slotEvery):
		}
	}
}

// abandonedGrace is how long past MaxQueryTimeout an abandoned query holds its slot at most, for an engine that does
// not end it at its own timeout or a connection that hangs; abandonedWait is the two together, a variable so a test
// can lower it.
const abandonedGrace = 10 * time.Second

var abandonedWait = MaxQueryTimeout + abandonedGrace

// sendHoldingSlot is sendCounted for a request that holds a query slot: the request is sent detached from its
// context's cancellation, so it goes on when the caller gives up, and the slot is let go only when the engine has
// answered (the answer read whole) or abandonedWait has passed. The caller is answered when its context ends (its
// budget spent, or its own context), with that context's error, as a cancelled request was before.
func sendHoldingSlot(b *budget, req *http.Request, slot func()) ([]byte, httpStatus, error) {
	ctx := req.Context()
	dctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), abandonedWait)
	detached := req.Clone(dctx)
	type result struct {
		body   []byte
		status httpStatus
		err    error
	}
	got := make(chan result, 1)
	if b != nil {
		b.run()
		defer b.pause()
	}
	go func() {
		defer slot()
		defer cancel()
		body, status, err := send(detached)
		got <- result{body, status, err}
	}()
	select {
	case r := <-got:
		return r.body, r.status, r.err
	case <-ctx.Done():
		abandoned.Add(1)
		return nil, httpStatus{}, fmt.Errorf("%s %s: %w", req.Method, req.URL.Path, context.Cause(ctx))
	}
}

// abandoned counts the queries whose caller gave up before the engine answered, for a test.
var abandoned atomic.Int64
