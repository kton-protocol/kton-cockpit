package oxigraph

// queryslots.go: a cap on the queries one index daemon evaluates at once, across processes (MH 16.12.). A window
// polls with four queries every 30 s, several windows and lanes read one daemon, and a query the cockpit gave up on
// runs on in the engine until its own timeout (MaxQueryTimeout): with no cap a busy daemon took every poll's
// queries on top of the ones it was still evaluating. So a /query request holds one of MaxQueriesInFlight lock
// slots in the index directory (query-slot-<i>) while it is with the daemon, and one that finds every slot held
// waits for one. The wait is a wait for the index, like the one for a flush or restart (budget.go): not counted in
// the query's timeout, bounded on its own by the same length, and refused as index.busy past it.
//
// The number is the daemon's, not a repository's: every repository whose index directory is the same shares the
// daemon, and a configuration key per repository would let two of them disagree about one daemon's slots. So it is
// a constant.

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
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
// directory cannot be written) is not waited for: the request goes uncapped, as busy does. It waits while ctx
// lasts, and fails with ctx's error when it ends.
func (d *Daemon) querySlot(ctx context.Context, path string) (func(), error) {
	if d.Dir == "" || path != "/query" || ctx.Value(underDaemonLock{}) != nil {
		return func() {}, nil
	}
	n := max(querySlots, 1)
	first := os.Getpid() % n // processes start at different slots, so the first try usually finds one free
	for {
		for k := range n {
			unlock, held, err := flock.TryLock(QuerySlotFile(d.Dir, (first+k)%n))
			if err != nil {
				return func() {}, nil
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
