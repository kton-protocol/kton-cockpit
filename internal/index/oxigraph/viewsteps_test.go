//go:build docker

package oxigraph_test

import (
	"context"
	"encoding/json"
	"net/url"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/index/oxigraph"
)

// a repository with n activities and n claims chained in one scope.
func repoWithClaims(t *testing.T, n int) (*testrepo.Repo, *config.Config) {
	t.Helper()
	r := testrepo.New(t)
	cfg := indexed(t, r)
	scope := r.SeedScope(t, "steps")
	prev := scope
	for i := range n {
		author(t, r, cfg, "r"+strconv.Itoa(i))
		prev = r.ChainClaimDirectly(t, "urn:x:s"+strconv.Itoa(i), scope, prev, "step "+strconv.Itoa(i))
	}
	return r, cfg
}

// viewDump is what slot's view holds, as sorted lines that hold across slots and shared graphs' opaque names: every
// triple of every graph of it, and what its kept dataset names.
func viewDump(t *testing.T, d *oxigraph.Daemon, v *oxigraph.PreparedView) []string {
	t.Helper()
	ctx := context.Background()
	canon, err := d.Canonical(ctx, v.Slot)
	if err != nil {
		t.Fatal(err)
	}
	names, err := d.ViewGraphs(ctx, v.Slot)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for name, g := range names {
		qs, err := d.GraphQuads(ctx, g)
		if err != nil {
			t.Fatal(err)
		}
		for _, q := range qs {
			out = append(out, name+" "+canon(oxigraph.QuadKey(q)))
		}
	}
	for _, n := range v.Named {
		out = append(out, canon("named "+n))
	}
	for _, n := range v.Scopes {
		out = append(out, canon("scope "+n))
	}
	for _, g := range v.Graphs {
		b, _ := json.Marshal(g)
		out = append(out, canon("graph "+string(b)))
	}
	sort.Strings(out)
	return out
}

// stagingLeft are the graphs a build stages in or lists its scope graphs in until its mark, left in the store.
func stagingLeft(t *testing.T, d *oxigraph.Daemon) []string {
	t.Helper()
	rows, err := d.IndexRows(context.Background(), `SELECT DISTINCT ?g WHERE { GRAPH ?g { } FILTER(CONTAINS(STR(?g), ":staging:")) }`)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, r := range rows {
		out = append(out, r["g"])
	}
	return out
}

// walWatch records, for each write the daemon is sent, the write-ahead log it added (what that one transaction
// committed): the largest, where it was sent from, and the total.
type walWatch struct {
	mu          sync.Mutex
	store       string
	last        int64
	max, total  int64
	maxFrames   []string
	maxPath     string
	writes      int
	stepUpdates int // the updates firstBuildInSteps sent
}

func watchWAL(store string) (*walWatch, func()) {
	w := &walWatch{store: store, last: oxigraph.WALSize(store)}
	undo := oxigraph.SetRequestHook(func(r oxigraph.Request) {
		if r.Path == "/query" {
			return
		}
		w.mu.Lock()
		defer w.mu.Unlock()
		now := oxigraph.WALSize(w.store)
		if dw := now - w.last; dw > 0 {
			w.total += dw
			if dw > w.max {
				w.max, w.maxFrames, w.maxPath = dw, r.Frames, r.Path
			}
		}
		w.last = now
		w.writes++
		for _, f := range r.Frames {
			if r.Path == "/update" && strings.HasPrefix(f, "(*Daemon).firstBuildInSteps:") {
				w.stepUpdates++
				break
			}
		}
	})
	return w, undo
}

// SPEC §12.4 (cockpit-runtime 5796f463): the first build of a view writes its records, scope graphs, union of the
// claims and chain in bounded steps, not in the one update that marks it. Its largest write is a fraction of what
// the one-update build commits at once, and the view it leaves is the same, triple for triple.
func TestOxigraph_AFirstBuildWritesTheViewInBoundedSteps(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	t.Setenv("COCKPIT_INDEX_DIR", dir)
	_, cfg := repoWithClaims(t, 8)
	d, err := oxigraph.Ensure(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { oxigraph.Stop(context.Background(), cfg) })
	store := filepath.Join(dir, "store")
	defer oxigraph.SetApplyStep(2, 1<<30)()

	build := func(bounded bool) (*oxigraph.PreparedView, *walWatch) {
		t.Helper()
		if err := d.Clear(ctx); err != nil {
			t.Fatal(err)
		}
		undo := oxigraph.SetBoundedFirstBuild(bounded)
		defer undo()
		w, stop := watchWAL(store)
		defer stop()
		v, err := d.Prepare(ctx, cfg, keys(t, cfg))
		if err != nil {
			t.Fatal(err)
		}
		return v, w
	}
	oneUpdate, wOne := build(false)
	want := viewDump(t, d, oneUpdate)
	if len(oneUpdate.Scopes) == 0 {
		t.Fatalf("want a view with a scope graph: %+v", oneUpdate)
	}

	defer oxigraph.SetApplyStep(2, 400)()
	steps0 := oxigraph.ViewSteps()
	stepped, wSteps := build(true)
	if n := oxigraph.ViewSteps() - steps0; n < 6 {
		t.Errorf("the first build wrote its graphs in %d steps; want at least 6 (8 records and 8 claims, 2 a step)", n)
	}
	sameLines(t, "the view built in steps, against the one built in one update", viewDump(t, d, stepped), want)
	if left := stagingLeft(t, d); len(left) != 0 {
		t.Errorf("staging left after the build: %v", left)
	}
	t.Logf("one update: largest write %d B of %d (%s %v); in steps: largest %d B of %d (%s %v)",
		wOne.max, wOne.total, wOne.maxPath, wOne.maxFrames, wSteps.max, wSteps.total, wSteps.maxPath, wSteps.maxFrames)
	// The records graph a chunk of 2 record graphs at a time: 8 activities and their claims take at least 5 updates
	// with the listing, where one copy of them all takes 2.
	if wSteps.stepUpdates < 5 {
		t.Errorf("the first build sent %d updates of its own; want the records copied in steps of 2", wSteps.stepUpdates)
	}
	if wSteps.max*3 > wOne.max {
		t.Errorf("the largest write of the build in steps is %d bytes of log, the one-update build's %d: want under a third", wSteps.max, wOne.max)
	}
}

// SPEC §12.4 (cockpit-runtime 5796f463): a read or a build that writes more log than its daemon's memory holds
// flushes between its steps, so the daemon's memory follows what one step writes, not what the read wrote. The
// read is whole all the same: the store holds what one read with no flush writes, and no marker is left.
func TestOxigraph_AReadFlushesBetweenItsStepsOnceTheLogIsLarge(t *testing.T) {
	ctx := context.Background()
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	_, cfg, ids := repoOf(t, 6)
	plankton := oxigraph.RegIRI(cfg.PlanktonDir)
	d, err := oxigraph.Ensure(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { oxigraph.Stop(context.Background(), cfg) })
	query(t, d, cfg, attributed)
	oneShot := registryDump(t, d)
	if err := d.Clear(ctx); err != nil {
		t.Fatal(err)
	}

	defer oxigraph.SetApplyStep(2, 1<<30)()
	defer oxigraph.SetStepFlushAt(1)() // any log is too much: a flush after every step
	f0 := oxigraph.StepFlushes()
	var inRead int64 = -1
	defer oxigraph.SetApplyMarkHook(func(reg string) {
		if reg == plankton {
			inRead = oxigraph.StepFlushes() - f0
		}
	})()
	a := query(t, d, cfg, attributed)
	if inRead < 3 {
		t.Errorf("the read of 6 records in steps of 2 flushed %d times before its mark; want after each of its 3 steps", inRead)
	}
	for _, id := range ids {
		if !holds(a, "a", id) {
			t.Errorf("%s is not in the answer", id)
		}
	}
	if m := markers(t, d); len(m) != 0 {
		t.Errorf("markers left after the read was done: %v", m)
	}
	sameLines(t, "the store after a read that flushed between its steps, against one that did not", registryDump(t, d), oneShot)
}

// SPEC §12.4 (cockpit-runtime 5796f463): the daemon killed in the middle of a first build stays down; the next
// query starts it (flushing at start) and builds the view whole, the same as a build nobody killed, and leaves no
// staging behind. Before, every build began again with nothing kept and was killed at the same point.
func TestOxigraph_ADaemonKilledInAFirstBuildIsStartedAgainAndTheBuildCompletes(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	t.Setenv("COCKPIT_INDEX_DIR", dir)
	_, cfg := repoWithClaims(t, 6)
	d, err := oxigraph.Ensure(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { oxigraph.Stop(context.Background(), cfg) })
	v, err := d.Prepare(ctx, cfg, keys(t, cfg))
	if err != nil {
		t.Fatal(err)
	}
	want := viewDump(t, d, v)
	if err := d.Clear(ctx); err != nil {
		t.Fatal(err)
	}

	_, l, _ := oxigraph.Running(ctx)
	if l == nil {
		t.Fatal("want a lock")
	}
	defer oxigraph.SetApplyStep(2, 300)()
	killAt := oxigraph.ViewSteps() + 4
	killed := false
	undo := oxigraph.SetRequestHook(func(oxigraph.Request) {
		if !killed && oxigraph.ViewSteps() >= killAt {
			killed = true
			if out, err := exec.Command("docker", "kill", l.Container).CombinedOutput(); err != nil {
				t.Errorf("docker kill: %v\n%s", err, out)
			}
		}
	})
	if _, err := d.Prepare(ctx, cfg, keys(t, cfg)); err == nil {
		t.Fatal("want the build to fail with its daemon killed")
	}
	undo()
	if !killed {
		t.Fatal("the daemon was not killed in the build")
	}
	time.Sleep(time.Second)
	defer oxigraph.SetWALThreshold(1)() // the start flushes the log the killed build left, as on ai1
	opt := oxigraph.OptimizeRuns()
	d2, err := oxigraph.Ensure(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if oxigraph.OptimizeRuns() == opt {
		t.Error("the start after the kill did not flush")
	}
	// What a build killed before its mark left in the view's graphs, and that this build does not write: a record
	// the registry no longer holds, say. The view must not keep it.
	for _, g := range []string{oxigraph.ViewIRI(v.Slot), oxigraph.ChainIRI(v.Slot)} {
		if _, err := d2.Post(ctx, "/update", "", url.Values{"update": {"INSERT DATA { GRAPH <" + g + "> { <urn:x:stray> <urn:x:p> \"left by a killed build\" } }"}}); err != nil {
			t.Fatal(err)
		}
	}
	v2, err := d2.Prepare(ctx, cfg, keys(t, cfg))
	if err != nil {
		t.Fatalf("the build after the kill: %v", err)
	}
	sameLines(t, "the view built after a kill, against one built with none", viewDump(t, d2, v2), want)
	if left := stagingLeft(t, d2); len(left) != 0 {
		t.Errorf("staging left after the build: %v", left)
	}
}

// SPEC §12.4 (cockpit-runtime 5796f463): what a killed build staged is dropped in chunks, not in one DROP, which the
// daemon would hold whole in memory: a build killed before its last update can leave staging as large as the view.
func TestOxigraph_StagingABuildLeftIsDroppedInChunks(t *testing.T) {
	ctx := context.Background()
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	cfg := indexed(t, testrepo.New(t))
	d, err := oxigraph.Ensure(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { oxigraph.Stop(context.Background(), cfg) })
	const slot = "0123456789abcdef"
	g := oxigraph.ViewIRI(slot) + ":staging:00:1"
	var qs []oxigraph.Quad
	for i := range 45000 { // more than two chunks of 20,000
		qs = append(qs, oxigraph.Quad{S: oxigraph.Term{Type: "uri", Value: "urn:x:s" + strconv.Itoa(i)},
			P: oxigraph.Term{Type: "uri", Value: "urn:x:p"}, O: oxigraph.Term{Type: "literal", Value: strconv.Itoa(i)}})
	}
	if err := d.Stage(ctx, g, qs); err != nil {
		t.Fatal(err)
	}
	updates := 0
	undo := oxigraph.SetRequestHook(func(r oxigraph.Request) {
		if r.Path == "/update" {
			updates++
		}
	})
	err = d.SweepStaging(ctx, slot)
	undo()
	if err != nil {
		t.Fatal(err)
	}
	if left := stagingLeft(t, d); len(left) != 0 {
		t.Fatalf("staging left: %v", left)
	}
	if updates < 3 {
		t.Errorf("45,000 triples of staging dropped in %d updates; want chunks of at most 20,000", updates)
	}
}
