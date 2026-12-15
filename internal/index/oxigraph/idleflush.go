package oxigraph

// idleflush.go gives an idle index its write-ahead log and memory back (cockpit-runtime 5206edf7). A build is
// answered without waiting for the flush of what it wrote (flushBeforeBuild): the next build pays it. An index
// that builds once and then sits idle (a window's view, built whole, then only read or not at all) kept that log
// and the daemon's memory until a restart: on ai1 ~450 MB of log and 736 MiB-1.02 GiB per daemon, 72 % of a 1g
// limit, with nothing running.
//
// So the end of a build that leaves the log above the threshold starts a waiter (FlushWhenIdle) and does not
// wait for it. The waiter flushes once the index is idle: no request to the daemon in flight, none for idleAfter,
// and no build running. In flight is what busy.lock says: every request to the daemon holds it shared while it is
// sent and its answer read, and touches it when done, so its time is the last request's end. The waiter takes it
// exclusively and keeps it through the restart, so a request made meanwhile waits before it is sent and is not
// dropped. A request made under the daemon lock (a start's schema check, the restart's own) does not take it:
// the waiter only tries the daemon lock, so neither waits for the other.
//
// Who waits: the module that runs the index decides (SetIdleWaiter). A command line command that ends after its
// answer starts a detached `cockpit index flush` for it, so whoever waits for the command to end does not wait
// for the flush; a process that stays (mcp, serve, listen run) waits in a goroutine.

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/kton-protocol/kton-cockpit/internal/flock"
)

var (
	// idleAfter is how long no request may have been made to the daemon before the waiter flushes it. A
	// restart stalls every reader for 9-26 s; a minute without a request is a window nobody is asking.
	idleAfter = time.Minute
	// idleEvery is how often the waiter looks again.
	idleEvery = 10 * time.Second
	// idleGiveUp is how long the waiter waits at most; an index asked all that time flushes before its next build.
	idleGiveUp = time.Hour
)

func busyLock(dir string) string      { return filepath.Join(dir, "busy.lock") }
func idleFlushLock(dir string) string { return filepath.Join(dir, "idleflush.lock") }

// FlushLog is the file in the index directory where a waiter says what it did, one line each.
const FlushLog = "flush.log"

// inFlight, set by a test, is called while a request holds busy.lock, before it is sent.
var inFlight func(path string)

// busy marks a request to the daemon of d.Dir in flight until the returned func is called, which also records
// its end. Nothing for an index without a directory, and nothing under the daemon lock. A restart holds busy.lock
// exclusively through its optimize (a minute or two): the request waits for it while ctx lasts, and fails with
// ctx's error when it ends (kton-review N2 on #689).
func (d *Daemon) busy(ctx context.Context) (func(), error) {
	if d.Dir == "" || ctx.Value(underDaemonLock{}) != nil {
		return func() {}, nil
	}
	p := busyLock(d.Dir)
	for {
		unlock, held, err := flock.TryShared(p)
		if err != nil {
			return func() {}, nil
		}
		if !held {
			return func() {
				now := time.Now()
				_ = os.Chtimes(p, now, now)
				unlock()
			}, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// idleWaiter starts the wait for an idle index in dir; repo is the repository the build was for.
var idleWaiter func(dir, repo string)

// SetIdleWaiter sets how the end of a build starts the wait for an idle index (the index module's choice: a
// detached command or a goroutine). Unset, nothing waits, and the next build flushes as before.
func SetIdleWaiter(f func(dir, repo string)) { idleWaiter = f }

// idleWaitsStarted counts the waits the end of a build started, for a test.
var idleWaitsStarted atomic.Int64

// startIdleFlush starts the wait when the build leaves the log above the threshold and no waiter is there yet.
// It never waits itself.
func (d *Daemon) startIdleFlush(repo string) {
	if idleWaiter == nil || d.Dir == "" {
		return
	}
	wal := walSize(filepath.Join(d.Dir, "store"))
	if wal <= flushThreshold {
		return
	}
	if l, ok := readLock(d.Dir); !ok || l.Container == "" || wal <= flushAbove(l.MemoryOrDefault()) {
		return
	}
	unlock, held, err := flock.TryLock(idleFlushLock(d.Dir))
	if err != nil || held {
		return
	}
	unlock()
	idleWaitsStarted.Add(1)
	idleWaiter(d.Dir, repo)
}

// waiters are the goroutines this process waits in (GoFlushWhenIdle), so a test can stop them.
var (
	waitersMu     sync.Mutex
	waiters       sync.WaitGroup
	waitersCancel = map[*int]context.CancelFunc{}
)

// GoFlushWhenIdle waits for the index in dir to be idle in a goroutine of this process, for a process that stays.
func GoFlushWhenIdle(dir string) {
	ctx, cancel := context.WithCancel(context.Background())
	key := new(int)
	waitersMu.Lock()
	waitersCancel[key] = cancel
	waiters.Add(1)
	waitersMu.Unlock()
	go func() {
		defer waiters.Done()
		defer func() { waitersMu.Lock(); delete(waitersCancel, key); waitersMu.Unlock(); cancel() }()
		_, _ = FlushWhenIdle(ctx, dir)
	}()
}

// StopIdleFlushes stops the goroutines GoFlushWhenIdle started and waits for them. A restart one is in the
// middle of is finished first.
func StopIdleFlushes() {
	waitersMu.Lock()
	for _, c := range waitersCancel {
		c()
	}
	waitersMu.Unlock()
	waiters.Wait()
}

// FlushWhenIdle waits until the index in dir is idle (see the top of this file) and then restarts its daemon
// with its write-ahead log flushed, when the log is above the threshold. It returns what it flushed, nil when it
// did not: the log was below the threshold, the daemon or the directory went, another waiter is there, ctx was
// done, or the index was not idle within idleGiveUp. It says what it did in the directory's flush.log.
func FlushWhenIdle(ctx context.Context, dir string) (*Flushed, error) {
	if _, err := os.Stat(dir); err != nil {
		return nil, nil
	}
	unlock, held, err := flock.TryLock(idleFlushLock(dir))
	if err != nil || held {
		return nil, err
	}
	defer unlock()
	began := time.Now()
	store := filepath.Join(dir, "store")
	atStart := walSize(store)
	for {
		if _, err := os.Stat(store); err != nil {
			logFlush(dir, began, nil, "the index directory went")
			return nil, nil
		}
		l, ok := readLock(dir)
		if !ok || l.Container == "" {
			logFlush(dir, began, nil, "no daemon of this index")
			return nil, nil
		}
		if wal := walSize(store); wal <= flushAbove(l.MemoryOrDefault()) {
			why := fmt.Sprintf("the write-ahead log is %d bytes, below the threshold", wal)
			if wal < atStart {
				why += fmt.Sprintf(": flushed meanwhile by a start or a build (%.2f GB when the wait began)", float64(atStart)/(1<<30))
			}
			logFlush(dir, began, nil, why)
			return nil, nil
		}
		if f := flushIfIdle(ctx, dir, l); f != nil {
			logFlush(dir, began, f, "")
			return f, nil
		}
		if time.Since(began) >= idleGiveUp {
			logFlush(dir, began, nil, "never idle: the next build flushes it")
			return nil, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(idleEvery):
		}
	}
}

// quiet says no request to the daemon of dir ended within idleAfter.
func quiet(dir string) bool {
	fi, err := os.Stat(busyLock(dir))
	return err != nil || time.Since(fi.ModTime()) >= idleAfter
}

// flushIfIdle flushes when nothing is in flight, nothing was asked within idleAfter and no build runs; nil when
// it did not.
func flushIfIdle(ctx context.Context, dir string, l lock) *Flushed {
	if !quiet(dir) || len(BuildsRunning(dir, "")) > 0 {
		return nil
	}
	unlock, held, err := flock.TryLock(busyLock(dir))
	if err != nil || held {
		return nil
	}
	defer unlock()
	if !quiet(dir) { // a request ended between the look and the lock
		return nil
	}
	d := &Daemon{URL: l.URL, Dir: dir}
	return d.flushIfLarge(context.WithValue(context.WithoutCancel(ctx), underBusyLock{}, true), -1)
}

// logFlush appends what a waiter did to the directory's flush.log.
func logFlush(dir string, began time.Time, f *Flushed, why string) {
	line := fmt.Sprintf("%s idle flush (pid %d, waited %.0f s): ", time.Now().UTC().Format(time.RFC3339), os.Getpid(), time.Since(began).Seconds())
	if f != nil {
		line += fmt.Sprintf("flushed %.2f GB of write-ahead log, the daemon was away %.0f s\n", float64(f.WAL)/(1<<30), f.Seconds)
	} else {
		line += "nothing flushed: " + why + "\n"
	}
	appendFlushLog(dir, line)
}

// appendFlushLog appends one line to dir's flush.log: a waiter's outcome, and every flush of the store at a
// start (optimizeStore, so a build's restart and a waiter's too), so a waiter that finds the log gone can be
// read against the flush that took it (cockpit-runtime e06d9c27).
func appendFlushLog(dir, line string) {
	p := filepath.Join(dir, FlushLog)
	if fi, err := os.Stat(p); err == nil && fi.Size() > 1<<20 { // a few lines per build at most: kept small
		_ = os.Rename(p, p+".1")
	}
	fh, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return
	}
	defer fh.Close()
	_, _ = fh.WriteString(line)
}
