//go:build docker

package oxigraph_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kton-protocol/kton-cockpit/cockpit/source"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/index/oxigraph"
)

// evWorld is repository A with repository B as a federation source, one index, and a clock the tests move.
type evWorld struct {
	t     *testing.T
	a, b  *testrepo.Repo
	ac    *config.Config
	spec  source.Spec
	d     *oxigraph.Daemon
	at    time.Time
	bregs []string // B's registries in the index
	bid   string   // B's own record, held by no other registry
	t0    time.Time
}

func newEvWorld(t *testing.T, shareA bool) *evWorld {
	t.Helper()
	ctx := context.Background()
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	w := &evWorld{t: t, a: testrepo.New(t), b: testrepo.New(t)}
	w.ac = indexed(t, w.a)
	bc := indexed(t, w.b)
	w.bid = author(t, w.b, bc, "bonly")
	if shareA { // B also holds A's record: the same fotons, so the same record graphs
		author(t, w.a, w.ac, "shared")
		src := filepath.Join(w.a.Root, config.Dir, "plankton")
		if out, err := exec.Command("cp", "-r", src+"/.", filepath.Join(w.b.Root, config.Dir, "plankton")).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	sb, _ := json.Marshal(map[string]string{"name": "b", "kind": "dir", "path": w.b.Root})
	if err := json.Unmarshal(sb, &w.spec); err != nil {
		t.Fatal(err)
	}
	w.withSource(true)
	var err error
	if w.d, err = oxigraph.Ensure(ctx, w.ac); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { oxigraph.Stop(context.Background(), w.ac) })
	w.t0 = time.Now().Truncate(time.Minute)
	w.at = w.t0
	t.Cleanup(oxigraph.SetReadClock(func() time.Time { return w.at }))
	t.Cleanup(oxigraph.SetSweepEvery(0))
	in, err := binaries.Inputs(ctx, w.ac)
	if err != nil || len(in) != 2 {
		t.Fatalf("inputs: %v %v", in, err)
	}
	w.bregs = []string{oxigraph.RegIRI(in[1].PlanktonDir), oxigraph.RegIRI(in[1].NektonDir)}
	return w
}

func (w *evWorld) withSource(on bool) {
	w.ac.Raw.Federation.Sources = nil
	if on {
		w.ac.Raw.Federation.Sources = append(w.ac.Raw.Federation.Sources, w.spec)
	}
}

func (w *evWorld) ask() *oxigraph.Answer { w.t.Helper(); return query(w.t, w.d, w.ac, activities) }

func (w *evWorld) triples(subject string) int64 {
	w.t.Helper()
	n, err := w.d.Count(context.Background(), `SELECT (COUNT(*) AS ?n) WHERE { GRAPH <urn:kton:index> { <`+subject+`> ?p ?o } }`)
	if err != nil {
		w.t.Fatal(err)
	}
	return n
}

func (w *evWorld) graphTriples(g string) int64 {
	w.t.Helper()
	n, err := w.d.Count(context.Background(), `SELECT (COUNT(*) AS ?n) WHERE { GRAPH <`+g+`> { ?s ?p ?o } }`)
	if err != nil {
		w.t.Fatal(err)
	}
	return n
}

func (w *evWorld) update(u string) {
	w.t.Helper()
	if _, err := w.d.Post(context.Background(), "/update", "", url.Values{"update": {u}}); err != nil {
		w.t.Fatalf("update: %v", err)
	}
}

func recordGraph(id string) string { return "https://kton.dev/o/" + strings.TrimPrefix(id, "sha256:") }

func (w *evWorld) bHeld() int64 {
	var n int64
	for _, r := range w.bregs {
		n += w.triples(r)
		n += w.triples(strings.Replace(r, "urn:kton:reg:", "urn:kton:lines:", 1)) // its line list (lines.go)
	}
	return n
}

// A source removed from the configuration and not read for longer than evictAfter is forgotten at the
// next build: its records leave the store, its triples leave the index. Observations and loaded graphs stay.
func TestEvict_ARegistryNoViewReadsAnyMoreLeavesTheStore(t *testing.T) {
	w := newEvWorld(t, false)
	w.ac.Raw.Index.Derived.Enabled = true
	ctx := context.Background()
	if a := w.ask(); !holds(a, "a", w.bid) {
		t.Fatalf("B's record is read in: %+v", a.Rows)
	}
	w.update(`INSERT DATA { GRAPH <urn:kton:observed:x> { <urn:x:s> <urn:x:p> "seen" } }`)
	w.ask()
	if _, err := w.d.LoadGraph(ctx, w.ac, strings.TrimPrefix("0a0b"+strings.Repeat("c", 60), "sha256:"), []byte("<https://x.org/s> <https://x.org/p> \"1\" .\n"), "application/n-triples", "rdf/x.nt", oxigraph.Description{}); err != nil {
		t.Fatal(err)
	}
	loaded := "https://kton.dev/o/0a0b" + strings.Repeat("c", 60)
	recsBefore := records(t, w.d)
	if w.bHeld() == 0 || w.graphTriples(recordGraph(w.bid)) == 0 {
		t.Fatal("B is in the index")
	}

	w.withSource(false)
	w.at = w.t0.Add(8 * 24 * time.Hour)
	if a := w.ask(); holds(a, "a", w.bid) {
		t.Fatalf("B left the configuration: its record is not in the answer")
	}
	if n := w.bHeld(); n != 0 {
		t.Errorf("B's registries still have %d triples in the index", n)
	}
	if n := w.graphTriples(recordGraph(w.bid)); n != 0 {
		t.Errorf("B's record graph is still in the store (%d triples)", n)
	}
	if got := records(t, w.d); got != recsBefore-1 {
		t.Errorf("record graphs: %d, want %d (B's one gone)", got, recsBefore-1)
	}
	if w.graphTriples("urn:kton:observed:x") != 1 {
		t.Error("an observation was touched")
	}
	if w.graphTriples(loaded) != 1 {
		t.Error("a loaded graph was touched")
	}
	regs, _ := w.d.RegistryList(ctx)
	for _, r := range regs {
		for _, b := range w.bregs {
			if r.ID == b {
				t.Errorf("RegistryList still lists %+v", r)
			}
		}
	}
}

// The line list of an evicted nekton registry (lines.go) leaves with it.
func TestEvict_ARegistrysLineListLeavesWithIt(t *testing.T) {
	w := newEvWorld(t, false)
	w.b.SeedScope(t, "b-only")
	w.ask()
	lines := strings.Replace(w.bregs[1], "urn:kton:reg:", "urn:kton:lines:", 1)
	if w.triples(lines) == 0 {
		t.Fatal("B's nekton registry has no line list")
	}
	w.withSource(false)
	w.at = w.t0.Add(8 * 24 * time.Hour)
	w.ask()
	if n := w.triples(lines); n != 0 {
		t.Errorf("B's evicted nekton registry still lists %d lines", n)
	}
}

// A record graph the evicted registry shares with a registry still read stays, and still answers.
func TestEvict_ASharedRecordStays(t *testing.T) {
	w := newEvWorld(t, true)
	w.ask()
	shared := `SELECT ?g (COUNT(?r) AS ?n) WHERE { GRAPH <urn:kton:index> { ?r <urn:kton:holds> ?g } } GROUP BY ?g HAVING (COUNT(?r) > 1)`
	rows, err := w.d.IndexRows(context.Background(), shared)
	if err != nil || len(rows) == 0 {
		t.Fatalf("a record graph two registries hold: %v %v", rows, err)
	}
	var common []string
	for _, r := range rows {
		common = append(common, r["g"])
	}
	w.withSource(false)
	w.at = w.t0.Add(8 * 24 * time.Hour)
	w.ask()
	if w.bHeld() != 0 {
		t.Fatal("B was not evicted")
	}
	for _, g := range common {
		if w.graphTriples(g) == 0 {
			t.Errorf("shared record graph %s was dropped", g)
		}
	}
	if w.graphTriples(recordGraph(w.bid)) != 0 {
		t.Error("B's own record stays")
	}
	if a := w.ask(); len(a.Rows) == 0 {
		t.Errorf("A's records answer: %+v", a.Rows)
	}
}

// A registry another checkout read within evictAfter stays.
func TestEvict_ARegistryAnotherRootReadRecentlyStays(t *testing.T) {
	w := newEvWorld(t, false)
	w.ask()
	other := testrepo.New(t)
	oc := indexed(t, other)
	oc.Raw.Federation.Sources = append(oc.Raw.Federation.Sources, w.spec)
	w.at = w.t0.Add(5 * 24 * time.Hour)
	query(t, w.d, oc, activities)
	w.withSource(false)
	w.at = w.t0.Add(8 * 24 * time.Hour) // 8 days since A's read, 3 since the other root's
	w.ask()
	if w.bHeld() == 0 || w.graphTriples(recordGraph(w.bid)) == 0 {
		t.Error("a registry the other root read 3 days ago was evicted")
	}
}

// An evicted registry read again (its source added back) is read in full and the answer is right.
func TestEvict_AnEvictedRegistryIsReadAgainInFull(t *testing.T) {
	w := newEvWorld(t, false)
	w.ask()
	w.ask()
	if a := w.ask(); !a.Kept {
		t.Fatal("setup: a warm query")
	}
	// A third view that lists B stays marked until B goes: another root with B as its source.
	w.withSource(false)
	w.at = w.t0.Add(8 * 24 * time.Hour)
	w.ask()
	if w.bHeld() != 0 {
		t.Fatal("B was not evicted")
	}
	w.withSource(true)
	w.at = w.t0.Add(8*24*time.Hour + time.Minute)
	full, _ := oxigraph.Builds()
	seeds := oxigraph.JoinSeeds()
	a := w.ask()
	if a.Kept || !holds(a, "a", w.bid) {
		t.Errorf("the view that listed B is built again, with B's record: kept=%v rows=%d", a.Kept, len(a.Rows))
	}
	// Built whole, or seeded from the root's current view, which never listed B, and patched with B read from
	// 0 (ADR-025 D3); never patched from its own unmarked graphs or kept.
	if f2, _ := oxigraph.Builds(); f2 == full && oxigraph.JoinSeeds() == seeds {
		t.Error("the view that listed an evicted registry was patched from its own graphs or kept")
	}
	if w.bHeld() == 0 || w.graphTriples(recordGraph(w.bid)) == 0 {
		t.Error("B was not read in again")
	}
}

// Warm queries never sweep.
func TestEvict_AWarmQueryDoesNotSweep(t *testing.T) {
	w := newEvWorld(t, false)
	w.ask()
	w.ask()
	w.ask()
	before, _ := oxigraph.Sweeps()
	for i := 0; i < 3; i++ {
		if a := w.ask(); !a.Kept {
			t.Fatal("setup: not warm")
		}
	}
	if after, _ := oxigraph.Sweeps(); after != before {
		t.Errorf("warm queries asked for a sweep %d time(s)", after-before)
	}
}

// A registry with no read note (read before the notes were kept) is marked unread, kept, and evicted once
// the mark is older than evictAfter and nothing read it meanwhile.
func TestEvict_ARegistryWithoutANoteIsMarkedFirst(t *testing.T) {
	forget := func(w *evWorld) {
		for _, r := range w.bregs {
			w.update(fmt.Sprintf(`DELETE { GRAPH <urn:kton:index> { ?n ?p ?o } } WHERE { GRAPH <urn:kton:index> { <%s> <urn:kton:readFor> ?n . ?n ?p ?o } } ; DELETE WHERE { GRAPH <urn:kton:index> { <%s> <urn:kton:readFor> ?n } }`, r, r))
		}
	}
	t.Run("evicted a week after the mark", func(t *testing.T) {
		w := newEvWorld(t, false)
		w.ask()
		forget(w)
		w.withSource(false)
		w.at = w.t0.Add(10 * 24 * time.Hour) // far later than any note would say, and none exists
		w.ask()
		if w.bHeld() == 0 || w.graphTriples(recordGraph(w.bid)) == 0 {
			t.Fatal("a registry with no note was evicted on first sight")
		}
		if n, _ := w.d.IndexRows(context.Background(), `SELECT ?t WHERE { GRAPH <urn:kton:index> { <`+w.bregs[0]+`> <urn:kton:unreadSince> ?t } }`); len(n) != 1 {
			t.Fatalf("no unreadSince written: %v", n)
		}
		w.at = w.t0.Add(10*24*time.Hour + 6*24*time.Hour)
		if _, err := w.d.Sweep(context.Background(), ownDirs(t, w), nil, 7*24*time.Hour); err != nil {
			t.Fatal(err)
		}
		if w.bHeld() == 0 {
			t.Fatal("evicted after 6 days of the mark")
		}
		w.at = w.t0.Add(10*24*time.Hour + 8*24*time.Hour)
		if _, err := w.d.Sweep(context.Background(), ownDirs(t, w), nil, 7*24*time.Hour); err != nil {
			t.Fatal(err)
		}
		if w.bHeld() != 0 || w.graphTriples(recordGraph(w.bid)) != 0 {
			t.Error("not evicted a week after the mark")
		}
	})
	t.Run("read in between stays", func(t *testing.T) {
		w := newEvWorld(t, false)
		w.ask()
		forget(w)
		w.withSource(false)
		w.at = w.t0.Add(10 * 24 * time.Hour)
		w.ask() // mark
		w.withSource(true)
		w.at = w.t0.Add(12 * 24 * time.Hour)
		w.ask() // read again: a note appears
		w.withSource(false)
		w.at = w.t0.Add(18 * 24 * time.Hour) // 8 days after the mark, 6 after the read
		if _, err := w.d.Sweep(context.Background(), ownDirs(t, w), nil, 7*24*time.Hour); err != nil {
			t.Fatal(err)
		}
		if w.bHeld() == 0 || w.graphTriples(recordGraph(w.bid)) == 0 {
			t.Error("a registry read since its mark was evicted")
		}
	})
}

func ownDirs(t *testing.T, w *evWorld) []string {
	t.Helper()
	in, err := binaries.Inputs(context.Background(), w.ac)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, i := range in {
		out = append(out, i.PlanktonDir, i.NektonDir)
	}
	return out
}

var _ = os.Getpid

func (w *evWorld) slot() string {
	w.t.Helper()
	p, err := w.d.Prepare(context.Background(), w.ac, keys(w.t, w.ac))
	if err != nil {
		w.t.Fatal(err)
	}
	return p.Slot
}

func (w *evWorld) allTriples() int64 {
	w.t.Helper()
	n, err := w.d.Count(context.Background(), `SELECT (COUNT(*) AS ?n) WHERE { GRAPH ?g { ?s ?p ?o } }`)
	if err != nil {
		w.t.Fatal(err)
	}
	return n
}

// viewPresent says whether the slot's view, claims graph or mark still hold anything.
func (w *evWorld) viewPresent(slot string) bool {
	return w.graphTriples(oxigraph.ViewIRI(slot)) > 0 || w.graphTriples(oxigraph.ViewIRI(slot)+":claims") > 0 ||
		w.graphTriples("urn:kton:view-of:"+slot) > 0
}

func (w *evWorld) sweepAt(at time.Time) {
	w.t.Helper()
	w.at = at
	if _, err := w.d.Sweep(context.Background(), ownDirs(w.t, w), nil, 7*24*time.Hour); err != nil {
		w.t.Fatal(err)
	}
}

// A view whose configuration changed (a source removed) and that no root read for longer than evictAfter is
// dropped whole, with its mark and notes, while the current view stays and answers.
func TestEvict_AViewNoRootReadsAnyMoreIsDropped(t *testing.T) {
	w := newEvWorld(t, false)
	own := author(t, w.a, w.ac, "aone")
	old := w.slot()
	w.ask()
	if !w.viewPresent(old) {
		t.Fatal("setup: the old view is in the store")
	}
	before := w.allTriples()
	w.withSource(false)
	w.at = w.t0.Add(8 * 24 * time.Hour)
	a := w.ask()
	cur := w.slot()
	if cur == old {
		t.Fatal("setup: removing a source must change the slot")
	}
	if w.viewPresent(old) {
		t.Errorf("the old view is still in the store")
	}
	if n, _ := w.d.Count(context.Background(), `SELECT (COUNT(*) AS ?n) WHERE { GRAPH <urn:kton:index> { <`+oxigraph.ViewIRI(old)+`> ?p ?o } }`); n != 0 {
		t.Errorf("the old view's notes remain (%d)", n)
	}
	if !w.viewPresent(cur) || !holds(a, "a", own) {
		t.Errorf("the current view must stay and answer: %+v", a.Rows)
	}
	if again := w.ask(); !again.Kept || !holds(again, "a", own) {
		t.Errorf("the current view is kept and answers the same: kept=%v", again.Kept)
	}
	if after := w.allTriples(); after >= before {
		t.Errorf("triples %d -> %d: the old view's did not go", before, after)
	}
	// An explicit sweep of everything older than 0s still leaves the view of the configuration it runs in.
	if got, err := oxigraph.SlotFor(context.Background(), w.ac, keys(t, w.ac)); err != nil || got != cur {
		t.Fatalf("SlotFor = %q, %v; want %q", got, err, cur)
	}
	if _, err := w.d.Sweep(context.Background(), ownDirs(t, w), []string{cur}, 0); err != nil {
		t.Fatal(err)
	}
	if !w.viewPresent(cur) {
		t.Error("`index sweep --older 0s` dropped the view of the configuration it ran in")
	}
}

// A view another root read within evictAfter stays, and one with no note is marked first.
func TestEvict_AViewReadRecentlyStaysAndOneWithoutANoteIsMarked(t *testing.T) {
	w := newEvWorld(t, false)
	old := w.slot()
	w.ask()
	v := oxigraph.ViewIRI(old)
	w.update(fmt.Sprintf(`INSERT DATA { GRAPH <urn:kton:index> { <%[1]s> <urn:kton:readFor> <urn:kton:read:other> . <urn:kton:read:other> <urn:kton:root> "/other/checkout" ; <urn:kton:lastRead> "%[2]s" } }`,
		v, w.t0.Add(5*24*time.Hour).UTC().Format("2006-01-02T15:04Z")))
	w.withSource(false)
	w.sweepAt(w.t0.Add(8 * 24 * time.Hour))
	if !w.viewPresent(old) {
		t.Fatal("a view another root read 3 days ago was dropped")
	}

	// Without any note (a view from before notes were kept): marked, kept, dropped a week later.
	w.update(fmt.Sprintf(`DELETE { GRAPH <urn:kton:index> { ?n ?p ?o } } WHERE { GRAPH <urn:kton:index> { <%[1]s> <urn:kton:readFor> ?n . ?n ?p ?o } } ; DELETE WHERE { GRAPH <urn:kton:index> { <%[1]s> <urn:kton:readFor> ?n } }`, v))
	w.sweepAt(w.t0.Add(20 * 24 * time.Hour))
	if !w.viewPresent(old) {
		t.Fatal("a view with no note was dropped on first sight")
	}
	if rows, _ := w.d.IndexRows(context.Background(), `SELECT ?t WHERE { GRAPH <urn:kton:index> { <`+v+`> <urn:kton:unreadSince> ?t } }`); len(rows) != 1 {
		t.Fatalf("no unreadSince on the view: %v", rows)
	}
	w.sweepAt(w.t0.Add(26 * 24 * time.Hour))
	if !w.viewPresent(old) {
		t.Fatal("dropped after 6 days of the mark")
	}
	w.sweepAt(w.t0.Add(28 * 24 * time.Hour))
	if w.viewPresent(old) {
		t.Error("not dropped a week after the mark")
	}
}

// A source ADDED makes a new slot whose registries include the old one's: the old view, unread for longer than
// evictAfter, is dropped all the same, and the current one stays and answers.
func TestEvict_AViewOfASmallerConfigurationIsDroppedWhenASourceIsAdded(t *testing.T) {
	w := newEvWorld(t, false)
	own := author(t, w.a, w.ac, "aone")
	w.withSource(false)
	old := w.slot()
	w.ask()
	w.withSource(true)
	w.at = w.t0.Add(8 * 24 * time.Hour)
	a := w.ask()
	cur := w.slot()
	if cur == old {
		t.Fatal("setup: adding a source must change the slot")
	}
	if w.viewPresent(old) {
		t.Error("the old, smaller view is still in the store")
	}
	if !w.viewPresent(cur) || !holds(a, "a", own) || !holds(a, "a", w.bid) {
		t.Errorf("the current view stays and answers: %+v", a.Rows)
	}
}

// F1: what an eviction drops is decided inside the update that drops it. A registry that comes to hold one of
// the evicted registry's records after the selection and before the update keeps it.
func TestEvict_ARecordAnotherRegistryComesToHoldMeanwhileSurvives(t *testing.T) {
	w := newEvWorld(t, false)
	w.ask()
	g := recordGraph(w.bid)
	if w.graphTriples(g) == 0 {
		t.Fatal("setup: B's record is in the store")
	}
	defer oxigraph.SetEvictHook(func(string) {
		w.update(fmt.Sprintf(`INSERT DATA { GRAPH <urn:kton:index> { <urn:kton:reg:0000000000000000000000ff> <urn:kton:holds> <%s> } }`, g))
	})()
	w.withSource(false)
	w.at = w.t0.Add(8 * 24 * time.Hour)
	w.ask()
	if w.bHeld() != 0 {
		t.Fatal("B was not evicted")
	}
	if w.graphTriples(g) == 0 {
		t.Error("a record another registry came to hold during the eviction was dropped")
	}
}

// F1, the other half: a registry read writes what it holds before the quads of it, so an eviction that runs
// between the two either finds the hold (and keeps the graph) or runs before it (and the quads then come back).
// The order is what is held here: at the point between the two writes the holds are in the store and the quads
// of the record are not yet.
func TestEvict_ARegistryReadWritesItsHoldsBeforeTheQuads(t *testing.T) {
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	r := testrepo.New(t)
	cfg := indexed(t, r)
	d, err := oxigraph.Ensure(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { oxigraph.Stop(context.Background(), cfg) })
	id := author(t, r, cfg, "one")
	g := recordGraph(id)
	var held, quads int64 = -1, -1
	defer oxigraph.SetApplyHook(func(string) {
		if held > 0 { // the first registry with the record
			return
		}
		h, _ := d.Count(context.Background(), `SELECT (COUNT(*) AS ?n) WHERE { GRAPH <urn:kton:index> { ?r <urn:kton:holds> <`+g+`> } }`)
		q, _ := d.Count(context.Background(), `SELECT (COUNT(*) AS ?n) WHERE { GRAPH <`+g+`> { ?s ?p ?o } }`)
		held, quads = h, q
	})()
	query(t, d, cfg, activities)
	if held != 1 || quads != 0 {
		t.Errorf("between the two writes: %d hold(s) and %d quad(s) of the record; want the hold written first (1, 0)", held, quads)
	}
	if n, _ := d.Count(context.Background(), `SELECT (COUNT(*) AS ?n) WHERE { GRAPH <`+g+`> { ?s ?p ?o } }`); n == 0 {
		t.Error("the quads were never written")
	}
}
