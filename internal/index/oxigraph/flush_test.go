//go:build docker

package oxigraph_test

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/index/oxigraph"
)

// The daemon keeps what it was written in memory until its write-ahead log is flushed, which a running daemon never
// does (finding 17 of the lanes measurement). A sweep that finds the log above the threshold restarts the daemon on
// its store, flushed, at the same address; what the store held is still there, and a query answers as before.
func TestOxigraph_ASweepFlushesALargeWriteAheadLog(t *testing.T) {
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
	f := author(t, r, cfg, "one")
	if a := query(t, d, cfg, attributed); !holds(a, "a", f) {
		t.Fatalf("want f read in: %+v", a)
	}
	store := filepath.Join(dir, "store")
	if n := oxigraph.WALSize(store); n <= 1<<10 {
		t.Fatalf("want a write-ahead log above 1 KiB after the build, got %d bytes", n)
	}
	_, l, _ := oxigraph.Running(ctx)
	if l == nil {
		t.Fatal("want a lock")
	}
	id := containerID(t, l.Container)

	defer oxigraph.SetFlushThreshold(1 << 10)()
	before := oxigraph.FlushRuns()
	rep, err := d.Sweep(ctx, nil, nil, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Flushed == nil || rep.Flushed.WAL <= 0 || oxigraph.FlushRuns()-before != 1 {
		t.Fatalf("want the sweep to restart the daemon flushed once: %+v, %d restarts", rep.Flushed, oxigraph.FlushRuns()-before)
	}
	// An idle open writes a little log of its own (see AStartFlushesALargeWriteAheadLog): measured against 1 MiB.
	if n := oxigraph.WALSize(store); n > 1<<20 {
		t.Fatalf("want the log flushed, got %d bytes", n)
	}
	if containerID(t, l.Container) == id {
		t.Fatal("want the daemon restarted")
	}
	if _, l2, _ := oxigraph.Running(ctx); l2 == nil || l2.URL != l.URL {
		t.Fatalf("want the daemon back at %s: %+v", l.URL, l2)
	}
	if a := query(t, d, cfg, attributed); !holds(a, "a", f) || !a.Kept {
		t.Fatalf("want f answered from the kept view after the flush: %+v", a)
	}
	// Below the threshold, a sweep leaves the daemon running.
	defer oxigraph.SetFlushThreshold(1 << 30)()
	if rep, err = d.Sweep(ctx, nil, nil, time.Hour); err != nil || rep.Flushed != nil {
		t.Fatalf("want no flush below the threshold: %+v, %v", rep.Flushed, err)
	}
}

// The sweep a build ends with looks at the log every time, not once an hour like its eviction: the build that
// pushed it over the threshold restarts the daemon flushed, and its own query is answered after.
func TestOxigraph_ABuildFlushesALargeWriteAheadLog(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	t.Setenv("COCKPIT_INDEX_DIR", dir)
	defer oxigraph.SetFlushThreshold(1 << 10)()
	r := testrepo.New(t)
	cfg := indexed(t, r)
	d, err := oxigraph.Ensure(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { oxigraph.Stop(context.Background(), cfg) })
	before := oxigraph.FlushRuns()
	f := author(t, r, cfg, "one")
	if a := query(t, d, cfg, attributed); !holds(a, "a", f) {
		t.Fatalf("want f read in: %+v", a)
	}
	g := author(t, r, cfg, "two") // a second build within the hour: its eviction is not due, its flush is
	if a := query(t, d, cfg, attributed); !holds(a, "a", f) || !holds(a, "a", g) {
		t.Fatalf("want f and g: %+v", a)
	}
	if n := oxigraph.FlushRuns() - before; n != 2 {
		t.Fatalf("want each build to flush, got %d restarts", n)
	}
}

// Queries in flight while a flush restarts the daemon, in this process and with no lock of their own, are not
// lost: a request the daemon dropped waits for the restart and is sent again.
func TestOxigraph_QueriesDuringAFlushAreAnswered(t *testing.T) {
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
	f := author(t, r, cfg, "one")
	if a := query(t, d, cfg, attributed); !holds(a, "a", f) {
		t.Fatalf("want f read in: %+v", a)
	}
	ks := keys(t, cfg)
	defer oxigraph.SetFlushThreshold(1 << 10)()
	resentBefore := oxigraph.Resent()
	var stop atomic.Bool
	var answered, failed atomic.Int64
	var firstErr atomic.Value
	var wg sync.WaitGroup
	for range 3 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for !stop.Load() {
				a, err := oxigraph.Query(ctx, d, cfg, ks, attributed)
				switch {
				case err != nil:
					failed.Add(1)
					firstErr.CompareAndSwap(nil, err.Error())
				case !holds(a, "a", f):
					failed.Add(1)
					firstErr.CompareAndSwap(nil, "f is missing from an answer")
				default:
					answered.Add(1)
				}
			}
		}()
	}
	time.Sleep(300 * time.Millisecond)
	rep, err := d.Sweep(ctx, nil, nil, time.Hour)
	time.Sleep(300 * time.Millisecond)
	stop.Store(true)
	wg.Wait()
	if err != nil || rep.Flushed == nil {
		t.Fatalf("want a flush: %+v, %v", rep, err)
	}
	if n := failed.Load(); n > 0 {
		t.Fatalf("%d queries failed across the flush (%d answered): %v", n, answered.Load(), firstErr.Load())
	}
	if oxigraph.Resent()-resentBefore == 0 {
		t.Fatalf("want a query dropped by the restart and sent again (%d answered)", answered.Load())
	}
}

func containerID(t *testing.T, name string) string {
	t.Helper()
	out, err := exec.Command("docker", "inspect", "--format", "{{.Id}}", name).Output()
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(out))
}
