//go:build docker

package oxigraph_test

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kton-protocol/kton-cockpit/internal/flock"
	"github.com/kton-protocol/kton-cockpit/internal/index/oxigraph"
)

// ADR-025 D2.6: the sweep collects what no reader lists and nothing else empties (a crash, a store emptied under a
// build, a view gone without letting its graphs go), never what a mark lists or a query in flight reads.

func (s *sharedWorld) update(u string) {
	s.t.Helper()
	if _, err := s.d.Post(s.ctx, "/update", "", url.Values{"update": {u}}); err != nil {
		s.t.Fatalf("update: %v", err)
	}
}

func (s *sharedWorld) count(q string) int64 {
	s.t.Helper()
	n, err := s.d.Count(s.ctx, q)
	if err != nil {
		s.t.Fatal(err)
	}
	return n
}

// booked is how many triples urn:kton:shared holds about g.
func (s *sharedWorld) booked(g string) int64 {
	return s.count(`SELECT (COUNT(*) AS ?n) WHERE { GRAPH <urn:kton:shared> { <` + g + `> ?p ?o } }`)
}

func (s *sharedWorld) registeredAs(g string) string {
	s.t.Helper()
	rows, err := s.d.IndexRows(s.ctx, `SELECT ?i WHERE { GRAPH <urn:kton:shared> { <`+g+`> <urn:kton:identity> ?i } }`)
	if err != nil {
		s.t.Fatal(err)
	}
	if len(rows) == 0 {
		return ""
	}
	return rows[0]["i"]
}

// crash leaves slot's view as a dropView killed between its mark and the release leaves it: the view's own graphs
// and its mark gone, the shared graphs it listed neither released nor unregistered.
func (s *sharedWorld) crash(slot string) {
	s.t.Helper()
	v := oxigraph.ViewIRI(slot)
	rows, err := s.d.IndexRows(s.ctx, `SELECT DISTINCT ?g WHERE { GRAPH ?g { } FILTER(?g = <`+v+`> || STRSTARTS(STR(?g), "`+v+`:")) }`)
	if err != nil {
		s.t.Fatal(err)
	}
	for _, r := range rows {
		s.update("DROP SILENT GRAPH <" + r["g"] + ">")
	}
	s.update("DROP SILENT GRAPH <urn:kton:view-of:" + slot + ">")
}

func (s *sharedWorld) sweep() *oxigraph.SweepReport {
	s.t.Helper()
	rep, err := s.d.Sweep(s.ctx, nil, nil, 100*365*24*time.Hour)
	if err != nil {
		s.t.Fatal(err)
	}
	if rep.Skipped != "" {
		s.t.Fatalf("the sweep was skipped: %s", rep.Skipped)
	}
	return rep
}

// A planted scope graph no mark lists, a side graph whose scope graph is gone, a scope graph nothing registered (a
// store emptied under its build), a registration of a graph that is not there, and a reader graph generation its
// mark does not name are emptied and forgotten by the sweep. A graph a mark lists stays, and so does one no mark
// lists that a query in flight reads (a reader released it while another listed it, and the other crashed), until
// that query is done.
func TestEvict_ASharedGraphNoReaderListsIsDropped(t *testing.T) {
	s := newSharedWorld(t)
	s1 := s.w.seed("s1", "", 0)
	a1 := s.w.claim("a1", claimArgs{tmpl: "status", subject: "urn:example:s1", scope: s1.id, prev: s1.id, state: "1"})
	s.deliver(s1, a1)
	k, kk := s.keys(0), s.keys(0, 1)
	r1, r2 := s.reader("r1"), s.reader("r2")
	v1 := s.prepare(r1, k)
	v2 := s.prepare(r2, kk) // the second key signs nothing yet: the same identity, the same graph
	g0 := s.listing(v1, s1).Graph
	if s.listing(v2, s1).Graph != g0 {
		t.Fatalf("setup: r2 lists %s, r1 %s", s.listing(v2, s1).Graph, g0)
	}
	// Query A of r2 holds its view, which lists g0.
	a, err := s.d.HoldPrepared(s.ctx, r2, kk)
	if err != nil {
		t.Fatal(err)
	}
	held := true
	defer func() {
		if held {
			a.Done(s.ctx)
		}
	}()
	count := `SELECT (COUNT(*) AS ?n) WHERE { GRAPH ?g { ?s ?p ?o } }`
	ask := func() string {
		t.Helper()
		r, err := a.Ask(s.ctx, count)
		if err != nil {
			t.Fatal(err)
		}
		return r.Rows[0]["n"]
	}
	before := ask()
	// The second key co-signs a1: r2 derives its own graph and lets g0 go, which r1 still lists. Then r1's view
	// goes without letting it go: g0 is listed by nobody, registered, and read by query A.
	s.deliver(s.w.cosign("a1co", a1, 1))
	v2 = s.prepare(r2, kk)
	g2 := s.listing(v2, s1).Graph
	if g2 == g0 {
		t.Fatal("setup: r2 still lists g0")
	}
	s.crash(v1.Slot)
	if s.registeredAs(g0) == "" {
		t.Fatal("setup: g0 is not registered")
	}
	reader2, err := s.d.ReaderGraph(s.ctx, v2.Slot)
	if err != nil {
		t.Fatal(err)
	}
	listedBefore := s.content(g2)

	// The leftovers.
	planted := "urn:kton:sg:feed01"
	side := "urn:kton:sg:feed02"
	orphan := "urn:kton:sg:feed04"
	stale := "urn:kton:sg:feed03"
	gen := "urn:kton:view:" + v2.Slot + ":labels:dead01"
	s.update(`INSERT DATA {
  GRAPH <` + planted + `> { <urn:x:a> <urn:x:p> "planted" }
  GRAPH <` + planted + `:side> { <urn:x:a> <urn:x:p> "planted side" }
  GRAPH <` + side + `:side> { <urn:x:b> <urn:x:p> "side" }
  GRAPH <` + orphan + `> { <urn:x:c> <urn:x:p> "orphan" }
  GRAPH <` + gen + `> { <urn:x:d> <urn:x:p> "generation" }
  GRAPH <urn:kton:shared> {
    <` + planted + `> <urn:kton:identity> "planted" ; <urn:kton:builtBy> "test" .
    <` + stale + `> <urn:kton:identity> "gone" ; <urn:kton:builtBy> "test" .
  }
}`)
	rep := s.sweep()
	for _, g := range []string{planted, planted + ":side", side + ":side", orphan} {
		if n := len(s.content(g)); n != 0 {
			t.Errorf("%s, which no view lists, holds %d triples after the sweep", g, n)
		}
	}
	for _, g := range []string{planted, stale, side, orphan} {
		if n := s.booked(g); n != 0 {
			t.Errorf("urn:kton:shared still holds %d triples about %s", n, g)
		}
	}
	if rep.Shared != 4 {
		t.Errorf("the sweep reports %d shared graphs emptied, want the four planted ones no query reads", rep.Shared)
	}
	// What stays: the graph r2 lists, its reader graph, g0, which query A reads, and the stale generation of r2's
	// reader graph, which a query of r2 (A) may read for all the sweep knows.
	if len(s.content(gen)) == 0 {
		t.Errorf("a generation of r2's reader graph was emptied while a query of r2 is in flight")
	}
	if got := s.content(g2); strings.Join(got, "\n") != strings.Join(listedBefore, "\n") {
		t.Errorf("the graph r2 lists changed: %d triples, %d before the sweep", len(got), len(listedBefore))
	}
	if s.registeredAs(g2) == "" {
		t.Errorf("the graph r2 lists is no longer registered")
	}
	if len(s.content(reader2)) == 0 {
		t.Errorf("r2's reader graph %s was emptied", reader2)
	}
	if len(s.content(g0)) == 0 {
		t.Fatalf("g0 was emptied while query A reads it")
	}
	if got := ask(); got != before {
		t.Errorf("query A reads %s triples, %s when it prepared", got, before)
	}

	// Once the query is done, the next sweep takes g0 too.
	a.Done(s.ctx)
	held = false
	s.sweep()
	for _, g := range []string{g0, gen} {
		if n := len(s.content(g)); n != 0 {
			t.Errorf("%s holds %d triples after the query ended and a sweep ran", g, n)
		}
		if n := s.booked(g); n != 0 {
			t.Errorf("urn:kton:shared still holds %d triples about %s", n, g)
		}
	}
	// Answers are unchanged: both readers' views equal a full build.
	s.same("r2", r2, kk, s.prepare(r2, kk))
	s.same("r1 after its view went", r1, k, s.prepare(r1, k))
}

// ADR-025 D2.6: a graph another reader lists stays when one of its readers' views is dropped and the sweep runs;
// the dropped view's readers' lock goes with it (kton-review's nit on #329), and the sweep removes the readers' locks
// of views that went before that, except one a query holds.
func TestEvict_ASharedGraphAnotherReaderListsStays(t *testing.T) {
	s := newSharedWorld(t)
	s1 := s.w.seed("s1", "", 0)
	a1 := s.w.claim("a1", claimArgs{tmpl: "status", subject: "urn:example:s1", scope: s1.id, prev: s1.id, state: "1"})
	s.deliver(s1, a1)
	k := s.keys(0)
	k2 := withKey(t, k)
	r1, r2 := s.reader("r1"), s.reader("r2")
	v1 := s.prepare(r1, k)
	v2 := s.prepare(r2, k2)
	g0 := s.listing(v1, s1).Graph
	if s.listing(v2, s1).Graph != g0 {
		t.Fatal("setup: the readers list different graphs")
	}
	before := s.content(g0)
	lock1 := s.d.ReadersLock(v1.Slot)
	if _, err := os.Stat(lock1); err != nil {
		t.Fatalf("setup: r1's readers' lock: %v", err)
	}
	ok, err := s.d.DropView(s.ctx, v1.Slot)
	if err != nil || !ok {
		t.Fatalf("dropping r1's view: %v %v", ok, err)
	}
	if _, err := os.Stat(lock1); err == nil {
		t.Errorf("r1's readers' lock is still there after its view was dropped")
	}
	// Readers' locks of views that went before a drop removed them: one nobody holds goes, one a query holds stays.
	old := filepath.Join(filepath.Dir(lock1), "0123old.lock")
	busy := filepath.Join(filepath.Dir(lock1), "0123busy.lock")
	for _, p := range []string{old, busy} {
		if err := os.WriteFile(p, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	unlock, err := flock.Shared(busy)
	if err != nil {
		t.Fatal(err)
	}
	removed := oxigraph.ReadersLocksRemoved()
	s.sweep()
	unlock()
	if _, err := os.Stat(old); err == nil {
		t.Errorf("the readers' lock of a gone view is still there after the sweep")
	}
	if _, err := os.Stat(busy); err != nil {
		t.Errorf("the readers' lock a query holds was removed: %v", err)
	}
	if oxigraph.ReadersLocksRemoved() == removed {
		t.Errorf("the sweep counted no readers' lock removed")
	}
	if _, err := os.Stat(s.d.ReadersLock(v2.Slot)); err != nil {
		t.Errorf("r2's readers' lock went, its view is there: %v", err)
	}
	if got := s.content(g0); strings.Join(got, "\n") != strings.Join(before, "\n") {
		t.Errorf("the graph r2 lists changed when r1's view went: %d triples, %d before", len(got), len(before))
	}
	s.same("r2", r2, k2, s.prepare(r2, k2))
	s.same("r1 built again", r1, k, s.prepare(r1, k))
}

// kton-review R3: a registered graph no mark lists can still be adopted, by a reader whose identity for it came
// back. A sweep that runs while the adopter holds the graph's identity lock and has not yet written its mark waits
// for that lock, looks again, finds the graph listed and keeps it: the adopter's view is whole, the graph still
// registered. And a sweep that runs while a reader derives in place leaves the derived graph and the view whole.
func TestEvict_ASweepRacingAnAdoptionKeepsTheGraph(t *testing.T) {
	s := newSharedWorld(t)
	s1 := s.w.seed("s1", "", 0)
	a1 := s.w.claim("a1", claimArgs{tmpl: "status", subject: "urn:example:s1", scope: s1.id, prev: s1.id, state: "1"})
	s.deliver(s1, a1)
	k := s.keys(0)
	k2 := withKey(t, k)
	r1, r2 := s.reader("r1"), s.reader("r2")
	v1 := s.prepare(r1, k)
	g0 := s.listing(v1, s1).Graph
	id := s.registeredAs(g0)
	before := s.content(g0)
	s.crash(v1.Slot) // g0: registered, listed by nobody
	slot2, err := oxigraph.SlotFor(s.ctx, r2, k2)
	if err != nil {
		t.Fatal(err)
	}

	var once sync.Once
	var wg sync.WaitGroup
	var sweepErr error
	var swept, marked time.Time
	waited := false
	defer oxigraph.SetSweepHook(func(g string) {
		if g == g0 {
			waited = time.Now().After(marked) && !marked.IsZero()
		}
	})()
	undo := oxigraph.SetAfterIdentityLocks(func(slot string) {
		if slot != slot2 {
			return
		}
		once.Do(func() {
			// r2 holds g0's identity lock and has decided to adopt it; its mark does not list it yet.
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, sweepErr = s.d.SweepShared(context.Background(), nil)
				swept = time.Now()
			}()
			time.Sleep(2 * time.Second)
			marked = time.Now()
		})
	})
	c0 := s.counts()
	v2 := s.prepare(r2, k2)
	undo()
	wg.Wait()
	if sweepErr != nil {
		t.Fatal(sweepErr)
	}
	if c1 := s.counts(); c1[0] != c0[0]+1 || s.listing(v2, s1).Graph != g0 {
		t.Fatalf("setup: r2 adopted %d graphs and lists %s, want g0 adopted", c1[0]-c0[0], s.listing(v2, s1).Graph)
	}
	if !swept.After(marked) || !waited {
		t.Errorf("the sweep did not wait for the adopter's identity lock")
	}
	if got := s.content(g0); strings.Join(got, "\n") != strings.Join(before, "\n") {
		t.Fatalf("the graph r2 adopted was emptied by the sweep: %d triples, %d before", len(got), len(before))
	}
	if got := s.registeredAs(g0); got != id {
		t.Errorf("the graph r2 adopted is registered as %q, want %q: the sweep unregistered a listed graph", got, id)
	}
	if s.booked(g0) != 3 {
		t.Errorf("urn:kton:shared holds %d triples about the adopted graph, want its registration alone", s.booked(g0))
	}
	s.same("r2 after the race", r2, k2, v2)

	// A sweep racing a derive in place (r2 alone lists g0): the derived graph and the view stay whole.
	a2 := s.w.claim("a2", claimArgs{tmpl: "status", subject: "urn:example:s1", scope: s1.id, prev: a1.id, state: "2"})
	s.deliver(a2)
	var once2 sync.Once
	undo = oxigraph.SetAfterIdentityLocks(func(slot string) {
		if slot != slot2 {
			return
		}
		once2.Do(func() {
			done := make(chan struct{})
			go func() {
				defer close(done)
				_, sweepErr = s.d.SweepShared(context.Background(), nil)
			}()
			select {
			case <-done:
			case <-time.After(10 * time.Second):
			}
		})
	})
	c1 := s.counts()
	v2 = s.prepare(r2, k2)
	undo()
	if sweepErr != nil {
		t.Fatal(sweepErr)
	}
	if c2 := s.counts(); c2[1] != c1[1]+1 {
		t.Fatalf("setup: r2 derived %d in place, want one", c2[1]-c1[1])
	}
	if s.listing(v2, s1).Graph != g0 || len(s.content(g0)) == 0 {
		t.Fatalf("after a sweep raced the derive, r2 lists %s holding %d triples", s.listing(v2, s1).Graph, len(s.content(g0)))
	}
	s.same("r2 after a sweep raced its derive", r2, k2, v2)
	s.sweep()
	s.same("r2 after a sweep", r2, k2, s.prepare(r2, k2))
}

// A sweep whose store was emptied (a new epoch) after it read what to collect marks nothing: what it would collect
// may be what a build of the new store just wrote under the same name.
func TestEvict_ASweepUnderAnotherEpochLeavesTheGraphs(t *testing.T) {
	s := newSharedWorld(t)
	s1 := s.w.seed("s1", "", 0)
	s.deliver(s1)
	s.prepare(s.reader("r1"), s.keys(0)) // the store has its epoch
	planted := "urn:kton:sg:feed05"
	s.update(`INSERT DATA { GRAPH <` + planted + `> { <urn:x:a> <urn:x:p> "planted" }
  GRAPH <urn:kton:shared> { <` + planted + `> <urn:kton:identity> "planted" } }`)
	defer oxigraph.SetSweepHook(func(g string) {
		if g == planted {
			s.update(`DELETE WHERE { GRAPH <urn:kton:index> { <urn:kton:index> <urn:kton:epoch> ?e } } ;
INSERT DATA { GRAPH <urn:kton:index> { <urn:kton:index> <urn:kton:epoch> "moved" } }`)
		}
	})()
	if _, err := s.d.SweepShared(s.ctx, nil); err != nil {
		t.Fatal(err)
	}
	if len(s.content(planted)) == 0 || s.registeredAs(planted) != "planted" {
		t.Errorf("the sweep collected a graph after the store's epoch moved")
	}
}
