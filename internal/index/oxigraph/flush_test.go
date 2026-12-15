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
// df51959f: the flush after a cold build doubled it), and so is a query whose view is kept; the build of the next
// ask, which finds that log when it opens the index, flushes before it writes, every time, not once an hour like
// the sweep's eviction.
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
	// The next asks open the index again (Ensure, as every ask does) and find the log the first one left.
	if d, err = oxigraph.Ensure(ctx, cfg); err != nil {
		t.Fatal(err)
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

// A build judges the log its ask found when it opened the index (walBefore), not the log there when it starts: what
// the ask wrote before its build, such as the graphs a derived index loads again (1.8 GB for dryrun1-coverage), is
// its own, and it does not wait for that to be flushed (kton-review's nit on #365). The next ask, which finds it,
// flushes it before its build.
func TestOxigraph_ABuildDoesNotFlushWhatItsOwnAskLoadedBeforeIt(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	t.Setenv("COCKPIT_INDEX_DIR", dir)
	r := testrepo.New(t)
	cfg := indexed(t, r)
	cfg.Raw.Index.Derived.Enabled = true
	d, err := oxigraph.Ensure(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { oxigraph.Stop(context.Background(), cfg) })
	store := filepath.Join(dir, "store")
	opened := oxigraph.WALSize(store)
	defer oxigraph.SetFlushThreshold(opened + 1)()
	before := oxigraph.FlushRuns()
	// The ask loads a graph before its build, and so takes the log past the threshold itself.
	var nt strings.Builder
	for i := 0; i < 2000; i++ {
		fmt.Fprintf(&nt, "<https://x.org/s%d> <https://x.org/p> \"%d\" .\n", i, i)
	}
	if _, err := d.LoadGraph(ctx, cfg, strings.Repeat("ab", 32), []byte(nt.String()), "application/n-triples", "rdf/x.nt", oxigraph.Description{}); err != nil {
		t.Fatal(err)
	}
	if wal := oxigraph.WALSize(store); wal <= opened+1 {
		t.Fatalf("want the load to take the log past the threshold (%d bytes), got %d bytes", opened+1, wal)
	}
	f := author(t, r, cfg, "one")
	if a := query(t, d, cfg, attributed); !holds(a, "a", f) {
		t.Fatalf("want f read in: %+v", a)
	}
	if n := oxigraph.FlushRuns() - before; n != 0 {
		t.Fatalf("want the build answered without flushing what its own ask loaded, got %d restarts", n)
	}
	// The next ask finds that log when it opens the index, and its build flushes it before it writes.
	if d, err = oxigraph.Ensure(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	g := author(t, r, cfg, "two")
	if a := query(t, d, cfg, attributed); !holds(a, "a", f) || !holds(a, "a", g) {
		t.Fatalf("want f and g: %+v", a)
	}
	if n := oxigraph.FlushRuns() - before; n != 1 {
		t.Fatalf("want the next ask's build to flush before it writes, got %d restarts", n)
	}
}

// Above the 2g default the log a build judges against the daemon's memory limit (flushAbove) is still the one its ask
// found at Ensure: a 4g daemon whose log was over flushThreshold but under flushAbove when the ask opened the index
// does not flush when the ask's own load takes it past flushAbove before the build (kton-review on #374: #365's M2,
// flushIfLarge judging the log there now, is caught only here; at 2g flushBeforeBuild returns early).
func TestOxigraph_ABuildAt4gDoesNotFlushWhatItsOwnAskLoadedBeforeIt(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	t.Setenv("COCKPIT_INDEX_DIR", dir)
	r := testrepo.New(t)
	cfg := indexed(t, r)
	cfg.Raw.Index.Derived.Enabled = true
	cfg.Raw.Index.Memory = "4g"
	d, err := oxigraph.Ensure(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { oxigraph.Stop(context.Background(), cfg) })
	store := filepath.Join(dir, "store")
	defer oxigraph.SetFlushThreshold(1 << 40)()
	before := oxigraph.FlushRuns()
	f := author(t, r, cfg, "one")
	if a := query(t, d, cfg, attributed); !holds(a, "a", f) {
		t.Fatalf("want f read in: %+v", a)
	}
	// The next ask opens the index on that log: over the threshold, but at 4g (flushAbove: twice the threshold)
	// not over the log a 4g daemon flushes above.
	opened := oxigraph.WALSize(store)
	threshold := opened * 3 / 4
	oxigraph.SetFlushThreshold(threshold)
	if d, err = oxigraph.Ensure(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	// The ask loads a graph before its build, and so takes the log past twice the threshold itself.
	var nt strings.Builder
	for i := 0; i < 2000; i++ {
		fmt.Fprintf(&nt, "<https://x.org/s%d> <https://x.org/p> \"%d\" .\n", i, i)
	}
	for i := 0; oxigraph.WALSize(store) <= 2*threshold; i++ {
		if i == 20 {
			t.Fatalf("want the loads to take the log past %d bytes, got %d", 2*threshold, oxigraph.WALSize(store))
		}
		hash := fmt.Sprintf("%064x", i+1)
		if _, err := d.LoadGraph(ctx, cfg, hash, []byte(nt.String()), "application/n-triples", "rdf/x.nt", oxigraph.Description{}); err != nil {
			t.Fatal(err)
		}
	}
	g := author(t, r, cfg, "two")
	if a := query(t, d, cfg, attributed); !holds(a, "a", f) || !holds(a, "a", g) {
		t.Fatalf("want f and g: %+v", a)
	}
	if n := oxigraph.FlushRuns() - before; n != 0 {
		t.Fatalf("want the 4g build answered without flushing what its own ask loaded, got %d restarts", n)
	}
	// The next ask finds that log, past what a 4g daemon flushes above, and its build flushes it before it writes.
	if d, err = oxigraph.Ensure(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	h := author(t, r, cfg, "three")
	if a := query(t, d, cfg, attributed); !holds(a, "a", h) {
		t.Fatalf("want h: %+v", a)
	}
	if n := oxigraph.FlushRuns() - before; n != 1 {
		t.Fatalf("want the next ask's 4g build to flush before it writes, got %d restarts", n)
	}
}

// Queries in flight while a sweep flushes the daemon are all answered, and none is dropped: the flush restarts the
// daemon only once no request is in flight, holding busy.lock so the next ones wait for it, or is put off
// (cockpit-runtime, 15.12.: a restart under four asks cut their answers off and dropped their writes).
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
	defer oxigraph.SetFlushWait(2 * time.Second)()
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
	if err != nil {
		t.Fatal(err)
	}
	if n := failed.Load(); n > 0 {
		t.Fatalf("%d queries failed across the sweep (%d answered): %v", n, answered.Load(), firstErr.Load())
	}
	if n := oxigraph.Resent() - resentBefore; n > 0 {
		t.Fatalf("%d queries were dropped by a restart and sent again (%d answered, flushed %v)", n, answered.Load(), rep.Flushed != nil)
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

// A build whose write was dropped after it had written what a registry holds (the holds and their arrival numbers,
// before the quads) is done again, and the records it brought are in the answer: the read done again numbers the
// records again, since the read that numbered them first never wrote the registry's counter past them. Seen in CI
// as TestOxigraph_BuildsDuringAFlushAreAnswered: a flush's restart dropped the quads' write of a build, and the
// build done again patched the view with nothing, so the query answered without the record just authored.
func TestOxigraph_ARecordWhoseQuadsWereDroppedIsAnsweredWhenTheBuildIsDoneAgain(t *testing.T) {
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
	if a := query(t, d, cfg, attributed); !holds(a, "a", f) {
		t.Fatalf("want f read in: %+v", a)
	}
	// Two records, so that what the dropped read numbered does not line up with what the read done again numbers.
	g, h := author(t, r, cfg, "two"), author(t, r, cfg, "three")
	// The holds of g and h are written; the write of their quads, next, is dropped as a flush's restart drops it.
	var armed atomic.Bool
	dropped := func() int64 { return 0 }
	undoDrop := func() {}
	defer func() { undoDrop() }()
	defer oxigraph.SetApplyHook(func(string) {
		if armed.CompareAndSwap(false, true) {
			dropped, undoDrop = oxigraph.DropWrites(1)
		}
	})()
	losses := oxigraph.LossesFound()
	full, _ := oxigraph.Builds()
	if a := query(t, d, cfg, attributed); !holds(a, "a", f) || !holds(a, "a", g) || !holds(a, "a", h) {
		t.Fatalf("want f, g and h answered after the build was done again (%d dropped): %+v", dropped(), a)
	}
	if dropped() != 1 {
		t.Fatalf("want the quads' write dropped, got %d dropped", dropped())
	}
	// Their records themselves, not only their attribution.
	const recorded = `SELECT ?a WHERE { ?a <https://kton.dev/v/protocolKind> ?k }`
	if a := query(t, d, cfg, recorded); !holds(a, "a", g) || !holds(a, "a", h) {
		t.Fatalf("want the records of g and h in the view: %+v", a)
	}
	// The view is patched with the records and their attribution as with any that arrived, not found partial and
	// built whole; nor is a record the dropped read listed taken for one the registry lost (read again from 0).
	if n, _ := oxigraph.Builds(); n != full {
		t.Fatalf("want the view patched, got %d whole builds", n-full)
	}
	if n := oxigraph.LossesFound() - losses; n != 0 {
		t.Fatalf("want no loss found in the registry, got %d", n)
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
