//go:build docker

package oxigraph_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/index/oxigraph"
)

// idleIndex is a daemon whose store holds one built view, its log above the threshold the test sets; it returns
// the store and the daemon's container id.
func idleIndex(t *testing.T) (*testrepo.Repo, *config.Config, string, string, func(string) *oxigraph.Answer) {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	t.Setenv("COCKPIT_INDEX_DIR", dir)
	r := testrepo.New(t)
	cfg := indexed(t, r)
	d, err := oxigraph.Ensure(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { oxigraph.Stop(context.Background(), cfg) })
	store := filepath.Join(dir, "store")
	t.Cleanup(oxigraph.SetFlushThreshold(oxigraph.WALSize(store) + 1))
	f := author(t, r, cfg, "one")
	if a := query(t, d, cfg, attributed); !holds(a, "a", f) {
		t.Fatalf("want f read in: %+v", a)
	}
	_, l, _ := oxigraph.Running(ctx)
	if l == nil {
		t.Fatal("want a lock")
	}
	return r, cfg, dir, containerID(t, l.Container), func(q string) *oxigraph.Answer { return query(t, d, cfg, q) }
}

// An index that builds once and then sits idle gives its write-ahead log and memory back (cockpit-runtime
// 5206edf7): the end of the build starts a waiter and is answered without it; once nothing has been asked for a
// while, the waiter restarts the daemon flushed, without any ask, and says so in flush.log.
func TestOxigraph_AnIdleIndexAboveTheThresholdIsFlushedWithoutAnAsk(t *testing.T) {
	ctx := context.Background()
	defer oxigraph.SetIdle(time.Second, 50*time.Millisecond, time.Minute)()
	defer oxigraph.SetIdleWaiterForTest(func(dir, repo string) { oxigraph.GoFlushWhenIdle(dir) })()
	t.Cleanup(oxigraph.StopIdleFlushes)
	runs, waits := oxigraph.FlushRuns(), oxigraph.IdleWaitsStarted()
	dir := t.TempDir()
	t.Setenv("COCKPIT_INDEX_DIR", dir)
	r := testrepo.New(t)
	cfg := indexed(t, r)
	d, err := oxigraph.Ensure(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { oxigraph.Stop(context.Background(), cfg) })
	store := filepath.Join(dir, "store")
	defer oxigraph.SetFlushThreshold(oxigraph.WALSize(store) + 1)()
	f := author(t, r, cfg, "one")
	if a := query(t, d, cfg, attributed); !holds(a, "a", f) {
		t.Fatalf("want f read in: %+v", a)
	}
	if n := oxigraph.FlushRuns() - runs; n != 0 {
		t.Fatalf("want the build answered before any flush, got %d restarts", n)
	}
	if n := oxigraph.IdleWaitsStarted() - waits; n != 1 {
		t.Fatalf("want the build to start one wait for an idle index, got %d", n)
	}
	built := oxigraph.WALSize(store)
	_, l, _ := oxigraph.Running(ctx)
	id := containerID(t, l.Container)
	// Nothing is asked from here on.
	deadline := time.Now().Add(90 * time.Second)
	for oxigraph.FlushRuns() == runs {
		if time.Now().After(deadline) {
			t.Fatalf("want the idle index flushed without an ask; log %d bytes", oxigraph.WALSize(store))
		}
		time.Sleep(100 * time.Millisecond)
	}
	oxigraph.StopIdleFlushes() // the restart it is in is finished
	if n := oxigraph.WALSize(store); n >= built {
		t.Fatalf("want the log flushed (%d bytes after the build), got %d bytes", built, n)
	}
	if containerID(t, l.Container) == id {
		t.Fatal("want the daemon restarted")
	}
	b, _ := os.ReadFile(filepath.Join(dir, oxigraph.FlushLog))
	if !strings.Contains(string(b), "idle flush") || !strings.Contains(string(b), "flushed") {
		t.Fatalf("want the flush in flush.log, got %q", b)
	}
	// The restart's flush of the store says so too, so a waiter's line can be read against it.
	if !strings.Contains(string(b), "flush at start (pid ") {
		t.Fatalf("want the restart's flush at start in flush.log, got %q", b)
	}
	if a := query(t, d, cfg, attributed); !holds(a, "a", f) || !a.Kept {
		t.Fatalf("want f answered from the kept view after the idle flush: %+v", a)
	}
}

// The idle path never restarts a daemon that is being asked: not while a request is in flight, not within
// idleAfter of the last request's end, and not while a build runs. Once none of these holds, it flushes.
func TestOxigraph_AnIndexWithAQueryInFlightIsNotRestartedByTheIdlePath(t *testing.T) {
	ctx := context.Background()
	runs := oxigraph.FlushRuns()
	_, _, dir, id, ask := idleIndex(t)
	_, l, _ := oxigraph.Running(ctx)

	// A query in flight: held after it took busy.lock, before it is sent.
	defer oxigraph.SetIdle(time.Millisecond, 20*time.Millisecond, time.Second)()
	held, release := make(chan struct{}), make(chan struct{})
	var first atomic.Bool
	undo := oxigraph.SetInFlight(func(path string) {
		if path == "/query" && first.CompareAndSwap(false, true) {
			close(held)
			<-release
		}
	})
	var releaseOnce sync.Once
	letGo := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(letGo) // a failure below never leaves the query held
	t.Cleanup(undo)
	done := make(chan struct{})
	go func() { defer close(done); ask(attributed) }()
	<-held
	f, err := oxigraph.FlushWhenIdle(ctx, dir)
	letGo()
	<-done
	undo()
	if err != nil || f != nil {
		t.Fatalf("want no flush while a query is in flight: %+v, %v", f, err)
	}
	if oxigraph.FlushRuns() != runs || containerID(t, l.Container) != id {
		t.Fatal("want the daemon left running while a query was in flight")
	}

	// A request that ended within idleAfter.
	defer oxigraph.SetIdle(time.Hour, 20*time.Millisecond, time.Second)()
	ask(attributed)
	if f, _ := oxigraph.FlushWhenIdle(ctx, dir); f != nil || oxigraph.FlushRuns() != runs {
		t.Fatalf("want no flush within idleAfter of the last request: %+v", f)
	}

	// Nothing asked for idleAfter, nothing in flight, nothing building: flushed.
	defer oxigraph.SetIdle(time.Millisecond, 20*time.Millisecond, time.Second)()
	time.Sleep(10 * time.Millisecond)
	f, err = oxigraph.FlushWhenIdle(ctx, dir)
	if err != nil || f == nil || oxigraph.FlushRuns()-runs != 1 || containerID(t, l.Container) == id {
		t.Fatalf("want the idle index flushed once: %+v, %v", f, err)
	}
	if a := ask(attributed); !a.Kept || len(a.Rows) == 0 {
		t.Fatalf("want the kept view answered after the flush: %+v", a)
	}
}

// A build that is running, between its requests, keeps the idle path off as well.
func TestOxigraph_ABuildRunningIsNotRestartedByTheIdlePath(t *testing.T) {
	ctx := context.Background()
	runs := oxigraph.FlushRuns()
	r, cfg, dir, id, ask := idleIndex(t)
	_, l, _ := oxigraph.Running(ctx)
	defer oxigraph.SetIdle(time.Millisecond, 20*time.Millisecond, time.Second)()
	// The next query builds (a new record moved its registry) and is held right after it marked itself building.
	author(t, r, cfg, "two")
	inBuild, release := make(chan struct{}), make(chan struct{})
	var first atomic.Bool
	oxigraph.SetDuringBuild(func() {
		if first.CompareAndSwap(false, true) {
			close(inBuild)
			<-release
		}
	})
	defer oxigraph.SetDuringBuild(nil)
	var releaseOnce sync.Once
	letGo := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(letGo)
	done := make(chan struct{})
	go func() { defer close(done); ask(claims) }()
	<-inBuild
	time.Sleep(10 * time.Millisecond) // past idleAfter since the last request
	f, err := oxigraph.FlushWhenIdle(ctx, dir)
	letGo()
	<-done
	if err != nil || f != nil {
		t.Fatalf("want no flush while a build runs: %+v, %v", f, err)
	}
	if oxigraph.FlushRuns() != runs || containerID(t, l.Container) != id {
		t.Fatal("want the daemon left running while a build ran")
	}
}
