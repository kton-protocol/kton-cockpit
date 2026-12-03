package oxigraph

// flush.go keeps the daemon's memory near what its store holds (MH 03.12., 219b929701; finding 17 of the lanes
// measurement). The engine keeps what it was written in memory until its write-ahead log is flushed into the
// store's tables, and a running daemon never flushes it: at ~93 lanes the daemon held 1.6-2.0 GB after a join
// while its live quads needed a tenth of that, and only a restart, which flushes at start (optimizeStore), took
// it back to 0.1 GB. The pinned image offers no flush over HTTP, and its `optimize` needs the store closed.
//
// So a sweep that finds the log above flushThreshold restarts the daemon on its store, flushed: under the daemon
// lock (the one every start takes, so no cockpit starts or uses a half-restarted daemon), the container goes, the
// image's `optimize` flushes the log, and the daemon is started again on the same port with the same image and
// memory. Nothing in the store changes, so no view, mark or epoch moves and nothing is read again.
//
// A request in flight when the daemon goes, or sent while it is gone, fails at the connection, or its answer is cut
// off while it is read (a query's rows stream; finding 27 of the lanes measurement). It waits for the
// daemon lock, so for the restart to be done, and is sent once more (Daemon.do) only when it cannot have changed
// the store: it never reached the daemon, or it is a query. A write dropped after it was sent is NOT sent again:
// it may have been applied, and some updates do something else the second time (a MOVE empties its target, a
// rebuild's DROP ALL empties the store under the epoch it set; kton-review F1 on #346). It fails with
// errDropped once the restart is done (it waits for the daemon lock as well), and a build that meets it is done again from the start, as a build the store was emptied under is
// (prepare): a build leaves no mark until it is whole. A request that is itself made under the daemon lock (a
// start's schema check) is not sent again: it would wait for itself.

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sync/atomic"
	"time"

	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/flock"
)

// flushThreshold is the write-ahead log above which a sweep restarts the daemon with its store flushed. The
// daemon's memory grows with the log (a 217 MB log: 291 MB used, 57 MB after the flush), and a flush takes
// about 15 s per 200 MB during which every query waits; 512 MiB keeps the daemon well under its 2 GB default
// without stopping the lanes every few minutes in a join. A variable so a test can lower it.
var flushThreshold int64 = 512 << 20

// flushAbove is the log a daemon with this memory limit flushes above: flushThreshold at the 2 GB default, and as
// much more as the limit is larger (a 4g daemon at 1 GiB), since the daemon's memory, not its log, is what has to
// stay under the limit, and it grows to about twice the log (finding 25 of the lanes measurement). A daemon given
// more memory so flushes less often; one at 2g or below as before.
func flushAbove(memory string) int64 {
	n, ok := config.MemoryBytes(memory)
	if !ok || n <= 2<<30 {
		return flushThreshold
	}
	return flushThreshold / 2 * (n >> 30)
}

// errDropped is a write the daemon dropped after it was sent, while a flush restarted it: it may or may not be in
// the store, so it is not sent again; the build it was part of is done again from the start. A write that hit
// the client's 2-minute timeout (daemon.go) counts as dropped too: it may have been applied all the same, so a
// slow store can cost up to two more full builds (prepare tries twice more), which is correct, only slow
// (kton-review's nit on #351).
var errDropped = errors.New("the index daemon dropped this write after it was sent (a flush may have restarted it)")

// dropWrite, set by a test, says the write about to be sent is dropped as a restart would drop it.
var dropWrite func() bool

// flushRuns counts the restarts a flush did, and resent the requests sent once more after one, for a test.
var flushRuns, resent atomic.Int64

// underDaemonLock marks the context of what runs while this process holds the daemon lock.
type underDaemonLock struct{}

// lockDaemon takes dir's daemon lock (waiting for it, or only trying when try is set) and marks ctx as under it.
func lockDaemon(ctx context.Context, dir string, try bool) (context.Context, func(), bool, error) {
	path := filepath.Join(dir, "daemon.lock")
	var unlock func()
	var err error
	if try {
		var held bool
		if unlock, held, err = flock.TryLock(path); err != nil || held {
			return ctx, nil, false, err
		}
	} else if unlock, err = flock.Lock(path); err != nil {
		return ctx, nil, false, err
	}
	return context.WithValue(ctx, underDaemonLock{}, true), unlock, true, nil
}

// Flushed is what a flush did: the write-ahead log it flushed, and how long the daemon was away.
type Flushed struct {
	WAL     int64   `json:"wal"`
	Seconds float64 `json:"seconds"`
}

// flushBeforeBuild is the sweep's flush (MH 03.12., 219b929701) at the start of a build rather than at its end
// (cockpit-runtime df51959f), of the log the asks before this one left (walBefore): a store whose log was above the
// threshold when this ask opened the index is flushed before this build writes into it. A flush takes about as long
// as the build that wrote the log (1.56 GB: 66 s on ai1), so after a build it doubled a cold read (v0.5.19:
// spec-lines 79.8 -> 147.1 s, a twelve-registry window 158.6 -> 275.7 s) to free memory the next build needs, and
// a read that is not a build never did. Now no ask waits for the flush of what it wrote itself (a cold build, or
// the graphs it loaded again for a derived index, 1.8 GB for one view): the next build pays it, on a daemon that
// then holds only what the store holds, and a reader whose view is kept never waits for one. Not cut off with the
// query that builds: a flush stopped halfway leaves the daemon down until the next query.
func (d *Daemon) flushBeforeBuild(ctx context.Context) *Flushed {
	if d.walBefore <= flushThreshold { // flushAbove is never below it
		return nil
	}
	return d.flushIfLarge(context.WithoutCancel(ctx), d.walBefore)
}

// flushIfLarge restarts the daemon of d.Dir on its store, flushed, when the store's write-ahead log is above
// flushThreshold. It does nothing for a daemon it did not start (index.url), for one that does not answer
// (the next query starts it, flushing at start), and while another cockpit holds the daemon lock (starting
// it, or flushing it already). A restart that fails leaves the daemon down, as a crash would: the next query
// starts it. Nil when nothing was flushed.
//
// judged, when not negative, is the log to judge instead of the one there now (the smaller of the two counts): a
// build judges what was there when its ask began.
func (d *Daemon) flushIfLarge(ctx context.Context, judged int64) *Flushed {
	if d.Dir == "" {
		return nil
	}
	store := filepath.Join(d.Dir, "store")
	if walSize(store) <= flushThreshold {
		return nil
	}
	ctx, unlock, ok, err := lockDaemon(ctx, d.Dir, true)
	if err != nil || !ok {
		return nil
	}
	defer unlock()
	l, ok := readLock(d.Dir)
	wal := walSize(store)
	judge := wal
	if judged >= 0 && judged < wal {
		judge = judged
	}
	if !ok || l.Container == "" || judge <= flushAbove(l.MemoryOrDefault()) || d.ping(ctx) != nil {
		return nil
	}
	u, err := url.Parse(l.URL)
	if err != nil {
		return nil
	}
	engine := l.Engine
	if engine == "" {
		engine = config.Execution{}.EngineOrDefault()
	}
	flushRuns.Add(1)
	began := time.Now()
	fmt.Fprintf(os.Stderr, "cockpit: restarting the index daemon to flush %.2f GB of write-ahead log; queries wait for it\n", float64(wal)/(1<<30))
	// The same port, so a cockpit that holds the daemon's address finds it there again.
	_, err = run(ctx, engine, d.Dir, l.Image, l.MemoryOrDefault(), l.MemoryFrom, u.Port(), flushThreshold)
	if err != nil && u.Port() != "" {
		// The port was taken meanwhile: one the engine picks. The lock names it, and a request sent again
		// after the restart goes there (afterRestart).
		_, err = run(ctx, engine, d.Dir, l.Image, l.MemoryOrDefault(), l.MemoryFrom, "", flushThreshold)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "cockpit: restarting the index daemon failed (%v); the next query starts it\n", err)
		return nil
	}
	return &Flushed{WAL: wal - walSize(store), Seconds: time.Since(began).Seconds()}
}

// waitForRestart waits for the daemon lock, so for a restart in progress to be done, unless ctx runs under it
// (it would wait for itself) or there is no lock of ours (index.url). It reports whether it waited.
func (d *Daemon) waitForRestart(ctx context.Context) bool {
	if d.Dir == "" || ctx.Value(underDaemonLock{}) != nil {
		return false
	}
	unlock, err := flock.Lock(filepath.Join(d.Dir, "daemon.lock"))
	if err != nil {
		return false
	}
	unlock()
	return true
}

// afterRestart is req to send once more when err says the daemon dropped it, nil when it is not to be. Only
// what cannot have changed the store is sent again: a request that never reached the daemon (the connection
// was refused: it was gone), and a query. A write dropped after it was sent may have been applied, and two of
// the index's updates do something else the second time (a MOVE empties its target, a rebuild's DROP ALL
// empties the store again under the epoch it set; kton-review F1 on #346): it fails as before, and the build
// it was part of leaves no mark, so the next query builds again. Not sent again either: a request whose own
// deadline passed (a query that ran away stays cut off), one made under the daemon lock, or one whose body
// cannot be read again. It waits for the daemon lock first, so a restart in progress is done, and sends it
// where the daemon answers now.
func (d *Daemon) afterRestart(req *http.Request, err error) *http.Request {
	ctx := req.Context()
	var ne net.Error
	if d.Dir == "" || ctx.Err() != nil || ctx.Value(underDaemonLock{}) != nil || (errors.As(err, &ne) && ne.Timeout()) {
		return nil
	}
	var op *net.OpError
	if notSent := errors.As(err, &op) && op.Op == "dial"; !notSent && req.URL.Path != "/query" {
		return nil
	}
	if req.Body != nil && req.Body != http.NoBody && req.GetBody == nil {
		return nil
	}
	if !d.waitForRestart(ctx) {
		return nil
	}
	again := req.Clone(ctx)
	if req.GetBody != nil {
		body, berr := req.GetBody()
		if berr != nil {
			return nil
		}
		again.Body = body
	}
	if l, ok := readLock(d.Dir); ok {
		if now, perr := url.Parse(l.URL); perr == nil && now.Host != "" {
			again.URL.Host = now.Host
			again.Host = ""
		}
	}
	resent.Add(1)
	return again
}
