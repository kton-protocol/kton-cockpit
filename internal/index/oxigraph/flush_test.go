//go:build docker

package oxigraph_test

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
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

// The build that pushed the log over the threshold is answered without waiting for a flush (cockpit-runtime
// df51959f: the flush after a cold build doubled it); the next build flushes before it writes, every time, not once
// an hour like the sweep's eviction, and a query whose view is kept never waits for one.
func TestOxigraph_ABuildFlushesALargeWriteAheadLogBeforeItWrites(t *testing.T) {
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
	defer oxigraph.SetFlushThreshold(oxigraph.WALSize(store) + 1)()
	before := oxigraph.FlushRuns()
	f := author(t, r, cfg, "one")
	if a := query(t, d, cfg, attributed); !holds(a, "a", f) {
		t.Fatalf("want f read in: %+v", a)
	}
	if n := oxigraph.FlushRuns() - before; n != 0 {
		t.Fatalf("want the first build answered without a flush, got %d restarts", n)
	}
	oxigraph.SetFlushThreshold(1 << 10)
	if wal := oxigraph.WALSize(store); wal <= 1<<10 {
		t.Fatalf("want the build to leave a log above the threshold, got %d bytes", wal)
	}
	if a := query(t, d, cfg, attributed); !holds(a, "a", f) || !a.Kept {
		t.Fatalf("want f answered from the kept view: %+v", a)
	}
	if n := oxigraph.FlushRuns() - before; n != 0 {
		t.Fatalf("want a kept view answered without a flush, got %d restarts", n)
	}
	g := author(t, r, cfg, "two") // a second build within the hour: its eviction is not due, its flush is
	if a := query(t, d, cfg, attributed); !holds(a, "a", f) || !holds(a, "a", g) {
		t.Fatalf("want f and g: %+v", a)
	}
	if n := oxigraph.FlushRuns() - before; n != 1 {
		t.Fatalf("want the second build to flush before it writes, got %d restarts", n)
	}
	if wal := oxigraph.WALSize(store); wal <= 0 {
		t.Fatalf("want the second build's own writes in a log after the flush, got %d bytes", wal)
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
	resentBefore, flushesBefore := oxigraph.Resent(), oxigraph.FlushRuns()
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
	// The sweep flushes, or a query whose build came first flushed before it wrote (flushBeforeBuild) and the sweep
	// found the log small: either way the queries ran across a restart.
	if err != nil || (rep.Flushed == nil && oxigraph.FlushRuns() == flushesBefore) {
		t.Fatalf("want a flush: %+v, %v", rep, err)
	}
	if n := failed.Load(); n > 0 {
		t.Fatalf("%d queries failed across the flush (%d answered): %v", n, answered.Load(), firstErr.Load())
	}
	if oxigraph.Resent()-resentBefore == 0 {
		t.Fatalf("want a query dropped by the restart and sent again (%d answered)", answered.Load())
	}
}

// Builds in flight while a flush restarts the daemon are answered too: a write the restart dropped is not sent
// again, and the build it was part of is done again from the start.
func TestOxigraph_BuildsDuringAFlushAreAnswered(t *testing.T) {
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
	defer oxigraph.SetFlushThreshold(1 << 40)() // only the sweep below flushes
	var stop atomic.Bool
	var builds, failed atomic.Int64
	var firstErr atomic.Value
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; !stop.Load(); i++ {
			name := fmt.Sprintf("b%d", i)
			r.Write(t, "data/"+name+".in", name+"\n")
			r.Write(t, "data/"+name+".out", name+" done\n")
			a, err := binaries.New(cfg).Author(ctx, binaries.AuthorInput{Inputs: []string{"data/" + name + ".in"},
				Outputs: []string{"data/" + name + ".out"}, Cmd: "do " + name, SignKey: cfg.PlanktonKey})
			if err != nil {
				failed.Add(1)
				firstErr.CompareAndSwap(nil, err.Error())
				return
			}
			ans, err := oxigraph.Query(ctx, d, cfg, ks, attributed)
			switch {
			case err != nil:
				failed.Add(1)
				firstErr.CompareAndSwap(nil, err.Error())
			case !holds(ans, "a", a.ID):
				failed.Add(1)
				firstErr.CompareAndSwap(nil, "a new record is missing from the answer")
			default:
				builds.Add(1)
			}
		}
	}()
	time.Sleep(time.Second)
	oxigraph.SetFlushThreshold(1 << 10)
	rep, err := d.Sweep(ctx, nil, nil, time.Hour)
	oxigraph.SetFlushThreshold(1 << 40)
	time.Sleep(2 * time.Second)
	stop.Store(true)
	<-done
	if err != nil || rep.Flushed == nil {
		t.Fatalf("want a flush: %+v, %v", rep, err)
	}
	if n := failed.Load(); n > 0 {
		t.Fatalf("%d builds failed across the flush (%d answered): %v", n, builds.Load(), firstErr.Load())
	}
}

// A build whose write was dropped is done again from the start, and its query is answered.
func TestOxigraph_ABuildWhoseWriteWasDroppedIsDoneAgain(t *testing.T) {
	ctx := context.Background()
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	r := testrepo.New(t)
	cfg := indexed(t, r)
	d, err := oxigraph.Ensure(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { oxigraph.Stop(context.Background(), cfg) })
	f := author(t, r, cfg, "one")
	dropped, undo := oxigraph.DropWrites(1)
	defer undo()
	if a := query(t, d, cfg, attributed); !holds(a, "a", f) {
		t.Fatalf("want f answered after the build was done again: %+v", a)
	}
	if dropped() != 1 {
		t.Fatalf("want one write dropped, got %d", dropped())
	}
	undo()
	g := author(t, r, cfg, "two")
	if a := query(t, d, cfg, attributed); !holds(a, "a", f) || !holds(a, "a", g) {
		t.Fatalf("want f and g after: %+v", a)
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
