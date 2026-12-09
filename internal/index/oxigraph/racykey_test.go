//go:build docker

package oxigraph_test

import (
	"context"
	"sync"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/index/oxigraph"
)

// racyThenFrozen reads every Stat Racy, as one read within RacyWindow of a write is (binaries.Stat), and
// keeps what it read; frozen then reads each registry's Stat as that first read gave it, no longer Racy: a
// write in the same ctime tick as the first read leaves a Stat equal to it.
type racyThenFrozen struct {
	mu   sync.Mutex
	seen map[string]binaries.Stat
}

func (f *racyThenFrozen) racy(dir string) (binaries.Stat, error) {
	s, err := binaries.ReadStat(dir)
	if err != nil {
		return s, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.seen == nil {
		f.seen = map[string]binaries.Stat{}
	}
	if _, ok := f.seen[dir]; !ok {
		f.seen[dir] = s
	}
	s.Racy = true
	return s, nil
}

func (f *racyThenFrozen) frozen(dir string) (binaries.Stat, error) {
	f.mu.Lock()
	s, ok := f.seen[dir]
	f.mu.Unlock()
	if !ok {
		return binaries.ReadStat(dir)
	}
	return s, nil
}

// A query whose registries' Stat reads Racy builds the view under a key no later query matches (datasetKey).
// The next query, the Stat settled and nothing written since, finds every registry current by its full position
// and its counters where the view was built, and takes that view under the settled key: no build, no patch. The
// one after it reads the kept view. (It was a patch, about one run in twelve of
// TestOxigraph_ARenamedKeyFileIsOneLabelUpdate, whenever its first query read a Stat Racy.)
func TestOxigraph_AViewBuiltUnderARacyStatIsKeptOnceTheStatSettles(t *testing.T) {
	ctx := context.Background()
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	r := testrepo.New(t)
	cfg := indexed(t, r)
	seed := r.SeedScope(t, "racy")
	r.ChainClaimDirectly(t, "urn:example:racy", seed, seed, "one")
	d, err := oxigraph.Ensure(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { oxigraph.Stop(context.Background(), cfg) })

	var f racyThenFrozen
	undo := oxigraph.SetReadStat(f.racy)
	before, slot := signerRows(t, d, cfg)
	undo()
	if len(before) != 1 {
		t.Fatalf("setup: the claim's signer: %v", before)
	}

	f0, p0 := oxigraph.Builds()
	k0 := oxigraph.Rekeys()
	rows, s := signerRows(t, d, cfg)
	if f1, p1 := oxigraph.Builds(); f1 != f0 || p1 != p0 {
		t.Errorf("the Stat settled, nothing written: %d full and %d patch builds, want none (fell back: %q)", f1-f0, p1-p0, oxigraph.LastFallback())
	}
	if n := oxigraph.Rekeys() - k0; n != 1 {
		t.Errorf("the Stat settled: %d views taken under the settled key, want one", n)
	}
	if s != slot || len(rows) != 1 || rows[0] != before[0] {
		t.Errorf("the Stat settled: %v from view %s, want %v from %s", rows, s, before, slot)
	}

	a := query(t, d, cfg, signerNames)
	if !a.Kept {
		t.Errorf("asked again: want the kept view, got %+v", a)
	}
	if f2, p2 := oxigraph.Builds(); f2 != f0 || p2 != p0 || oxigraph.Rekeys() != k0+1 {
		t.Errorf("asked again: a build or another re-key (%d full, %d patch, %d re-keys)", f2-f0, p2-p0, oxigraph.Rekeys()-k0-1)
	}
}

// What the Racy Stat protects against (binaries.Stat): a write in the same ctime tick as a read leaves the Stat
// equal to the one read. Here the first query reads every Stat Racy, a record is written after it, and the next
// query reads the very Stat the first one did, now not Racy. The view built under the Racy Stat is not taken for
// the registries as they are now: the next query reads the record.
func TestOxigraph_AWriteInTheTickOfARacyStatIsStillRead(t *testing.T) {
	ctx := context.Background()
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	r := testrepo.New(t)
	cfg := indexed(t, r)
	d, err := oxigraph.Ensure(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { oxigraph.Stop(context.Background(), cfg) })
	const attributed = `SELECT ?a WHERE { ?a <http://www.w3.org/ns/prov#wasAttributedTo> ?k }`

	f1 := author(t, r, cfg, "one")
	var f racyThenFrozen
	undo := oxigraph.SetReadStat(f.racy)
	if a := query(t, d, cfg, attributed); !holds(a, "a", f1) {
		t.Fatalf("first query: want f1: %+v", a)
	}
	undo()

	f2 := author(t, r, cfg, "two")
	undo = oxigraph.SetReadStat(f.frozen)
	defer undo()
	k0 := oxigraph.Rekeys()
	if a := query(t, d, cfg, attributed); !holds(a, "a", f2) || a.Kept {
		t.Fatalf("a write the Stat did not show: want f2, read in: %+v", a)
	}
	if oxigraph.Rekeys() != k0 {
		t.Error("a write the Stat did not show: the view built before it was taken as current")
	}
}
