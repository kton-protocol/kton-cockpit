//go:build docker

package oxigraph_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/index/oxigraph"
)

// joinFederation is newFederation's A, trusting B's keys, so that the claims of every source are nodes.
func joinFederation(t *testing.T, n, recs int) *federation {
	t.Helper()
	f := newFederation(t, n, recs)
	self := f.ac.TierDir("self")
	for name, key := range map[string]string{"bclaims": f.b.Key(testrepo.SessionID + "-claims"), "bplankton": f.b.Key(testrepo.SessionID)} {
		if err := os.WriteFile(filepath.Join(self, name+".pub"), []byte(hexPub(t, key)+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return f
}

// joiner gives B a scope of its own with a claim and a foton, copies B into a new directory and adds it to A's
// federation: one registry joins, with records no other source holds.
func (f *federation) joiner(name string) {
	f.t.Helper()
	seed := f.b.SeedScope(f.t, name)
	f.b.ChainClaimDirectly(f.t, "urn:x:"+name, seed, seed, "joined")
	author(f.t, f.b, f.bc, name)
	root := filepath.Join(f.t.TempDir(), name)
	if out, err := exec.Command("cp", "-r", f.b.Root, root).CombinedOutput(); err != nil {
		f.t.Fatalf("%v: %s", err, out)
	}
	f.ac.Raw.Federation.Sources = append(f.ac.Raw.Federation.Sources, dirSource(f.t, name, root))
}

// A registry that joins a view of N registries costs a patch from the root's predecessor view, not a full
// build, and the view it makes is a full build's (ADR-025 D3).
func TestOxigraph_AJoinOfOneRegistryIsAPatch(t *testing.T) {
	f := joinFederation(t, 8, 3)
	h := &harness{t: t, ctx: context.Background(), d: f.d, cfg: f.ac, ks: keys(t, f.ac)}
	h.step("built", "full")
	f.joiner("joined")
	checks, partial := oxigraph.ViewChecks(), oxigraph.PartialViews()
	h.step("one registry joins", "join")
	// The self-check after a build (viewWhole) runs on the seeded and patched view too, and finds it whole.
	if oxigraph.ViewChecks() == checks || oxigraph.PartialViews() != partial {
		t.Errorf("the self-check after the join: %d checks, %d partial views", oxigraph.ViewChecks()-checks, oxigraph.PartialViews()-partial)
	}
	f.move(0, "after")
	h.step("a source moves after the join", "patch")
}

// A rebuild (Clear) landing after a slot is seeded from its predecessor and before the patch writes its mark:
// the seeded mark was copied under the build's epoch and the patch's mark is written under it too, so neither
// lands in the emptied store; the query builds again (epoch.go) and its view is a full build's.
func TestOxigraph_ARebuildBetweenTheSeedAndThePatchBuildsAgain(t *testing.T) {
	f := joinFederation(t, 3, 2)
	h := &harness{t: t, ctx: context.Background(), d: f.d, cfg: f.ac, ks: keys(t, f.ac)}
	h.step("built", "full")
	f.joiner("joined")
	calls := 0
	undo := oxigraph.SetAfterSeed(func(string) {
		if calls++; calls == 1 {
			if err := f.d.Clear(context.Background()); err != nil {
				t.Error(err)
			}
		}
	})
	h.step("one registry joins and the store is emptied after the seed", "")
	undo()
	if calls == 0 {
		t.Fatal("the join was not seeded")
	}
	h.step("nothing since", "patch")
	f.move(0, "after")
	h.step("a source moves after", "patch")
}

// moveClaim gives B a claim in a scope of its own and copies B's nekton registry into source i.
func (f *federation) moveClaim(i int, name string) {
	f.t.Helper()
	seed := f.b.SeedScope(f.t, name)
	f.b.ChainClaimDirectly(f.t, "urn:x:"+name, seed, seed, name)
	src := filepath.Join(f.b.Root, config.Dir, "nekton")
	if out, err := exec.Command("cp", "-r", src+"/.", filepath.Join(f.roots[i], config.Dir, "nekton")).CombinedOutput(); err != nil {
		f.t.Fatalf("%v: %s", err, out)
	}
}

// kton-review N1 on #336: the predecessor patched by another root between the seed's reading of its kept file
// and its copy, with what this build counted already (so no other gate refuses it). The seeded mark then
// carries the predecessor's new key and the kept file the old one, which lacks the new claim's graphs, and
// patchView's kept.Key != mark.key check builds the view whole. Without that check the join is patched from a
// kept file that does not match its graphs, and only #338's self-check catches the view that is not whole.
func TestOxigraph_APredecessorPatchedDuringTheSeedIsBuiltWhole(t *testing.T) {
	f := joinFederation(t, 3, 2)
	ctx := context.Background()
	h := &harness{t: t, ctx: ctx, d: f.d, cfg: f.ac, ks: keys(t, f.ac)}
	h.step("built", "full")
	other := sameRoot(f.ac, f.ac.RepoRoot+"-other") // reads the predecessor's slot too
	if _, err := f.d.Prepare(ctx, other, h.ks); err != nil {
		t.Fatal(err)
	}
	pre := sameRoot(other, other.RepoRoot)
	f.moveClaim(0, "meanwhile") // read in by this query, projected into the predecessor by the other root
	f.joiner("joined")
	calls := 0
	undo := oxigraph.SetBeforeSeedCopy(func(string) {
		if calls++; calls != 1 {
			return
		}
		if _, err := f.d.Prepare(ctx, pre, h.ks); err != nil {
			t.Error(err)
		}
	})
	full, _ := oxigraph.Builds()
	seeds, partial := oxigraph.JoinSeeds(), oxigraph.PartialViews()
	if _, err := f.d.Prepare(ctx, f.ac, h.ks); err != nil {
		t.Fatal(err)
	}
	undo()
	// The kept.Key check refuses the patch before anything is written; without it the patched view is not
	// whole, and only the self-check (viewWhole) catches it.
	if n := oxigraph.PartialViews() - partial; n != 0 {
		t.Errorf("the self-check found %d partial views: the seed was patched over a kept file that is not its graphs' (fell back: %q)", n, oxigraph.LastFallback())
	}
	if calls != 1 || oxigraph.JoinSeeds() != seeds+1 {
		t.Fatalf("the seed did not run as staged: %d hook calls, %d seeds", calls, oxigraph.JoinSeeds()-seeds)
	}
	if f2, _ := oxigraph.Builds(); f2 != full+1 {
		t.Errorf("%d full builds, want the one the kept.Key check forces (fell back: %q)", f2-full, oxigraph.LastFallback())
	}
	h.step("and the next query", "patch")
}

// A key file renamed in the same change that brings new records: the patch that takes the records writes the
// new name in its own update, so the answer to that query names the signer by the new name (kton-review N1 on
// PR #332).
func TestOxigraph_ARenameAndANewClaimInOneQueryGiveTheNewName(t *testing.T) {
	ctx := context.Background()
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	r := testrepo.New(t)
	cfg := indexed(t, r)
	seed := r.SeedScope(t, "labels")
	prev := r.ChainClaimDirectly(t, "urn:example:labels", seed, seed, "one")
	d, err := oxigraph.Ensure(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { oxigraph.Stop(context.Background(), cfg) })
	before, slot := signerRows(t, d, cfg)
	if len(before) != 1 {
		t.Fatalf("setup: %v", before)
	}
	kid := strings.Fields(before[0])[0]

	self := cfg.TierDir("self")
	if err := os.Rename(filepath.Join(self, testrepo.SessionID+"-claims.pub"), filepath.Join(self, "renamed.pub")); err != nil {
		t.Fatal(err)
	}
	r.ChainClaimDirectly(t, "urn:example:labels", seed, prev, "two")
	f0, p0 := oxigraph.Builds()
	l0 := oxigraph.Relabels()
	rows, s := signerRows(t, d, cfg)
	if f1, p1 := oxigraph.Builds(); f1 != f0 || p1 != p0+1 {
		t.Errorf("a rename and a say: %d full and %d patch builds, want one patch (fell back: %q)", f1-f0, p1-p0, oxigraph.LastFallback())
	}
	if n := oxigraph.Relabels() - l0; n != 1 {
		t.Errorf("%d label rewrites, want the patch's one", n)
	}
	if s != slot || len(rows) != 1 || rows[0] != kid+" renamed/self" {
		t.Errorf("the answer to the query that brought the claim: %v (slot %s, was %s), want %s renamed/self", rows, s, slot, kid)
	}
	labels, err := d.GraphQuads(ctx, oxigraph.LabelsIRI(slot))
	if err != nil {
		t.Fatal(err)
	}
	if len(labels) != 2 {
		t.Errorf("the label graph holds %d triples, want the new name and the tier: %v", len(labels), labels)
	}
}

// TestScale_JoinAskTiming times the first ask after one registry joins a federation of many (finding 13 of
// the scale test of 02.12.): a measurement, run with KTON_INDEX_SCALE=1 (KTON_INDEX_SCALE_SOURCES, default
// 50; KTON_INDEX_SCALE_RECORDS, default 20). It uses only what main has, so it times main as well.
func TestScale_JoinAskTiming(t *testing.T) {
	if os.Getenv("KTON_INDEX_SCALE") == "" {
		t.Skip("a timing run: set KTON_INDEX_SCALE=1")
	}
	n := envInt("KTON_INDEX_SCALE_SOURCES", 50)
	recs := envInt("KTON_INDEX_SCALE_RECORDS", 20)
	f := joinFederation(t, n, recs)
	timed := func(label string) time.Duration {
		t.Helper()
		start := time.Now()
		query(t, f.d, f.ac, activities)
		el := time.Since(start)
		t.Logf("%-34s %v", label, el)
		return el
	}
	timed("first ask (full build)")
	timed("warm ask")
	var joins []time.Duration
	for i := 0; i < 3; i++ {
		f.joiner("joiner" + strconv.Itoa(i))
		joins = append(joins, timed("first ask after a join"))
		timed("warm ask")
	}
	full, patched := oxigraph.Builds()
	t.Logf("sources %d (+3 joined), records per source %d: first ask after a join, median %v (builds: %d full, %d patched)", n, 2*recs, median(joins), full, patched)
}
