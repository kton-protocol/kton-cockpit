//go:build docker

package oxigraph_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/index/oxigraph"
	"github.com/kton-protocol/kton-cockpit/internal/testrepo"
)

// ask answers the activities query for cfg under ks, as a free query does, with the slot it read.
func askUnder(t *testing.T, d *oxigraph.Daemon, cfg *config.Config, ks []ed25519.PublicKey) *oxigraph.FreeAnswer {
	t.Helper()
	a, err := oxigraph.Free(context.Background(), d, cfg, ks, activities, oxigraph.DatasetNanopub, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// rowsOf is an answer's ?a values, sorted, to compare answers.
func rowsOf(a *oxigraph.FreeAnswer) []string {
	var out []string
	for _, r := range a.Rows {
		out = append(out, r["a"])
	}
	slices.Sort(out)
	return out
}

// withKey is ks with one more trusted key, which signed nothing: another trust set, another slot, the same answers.
func withKey(t *testing.T, ks []ed25519.PublicKey) []ed25519.PublicKey {
	t.Helper()
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return append(slices.Clone(ks), pub)
}

func graphCount(t *testing.T, d *oxigraph.Daemon) int64 {
	t.Helper()
	n, err := d.Count(context.Background(), `SELECT (COUNT(DISTINCT ?g) AS ?n) WHERE { GRAPH ?g { ?s ?p ?o } }`)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// sameRoot is a second repository root that reads the same registries under the same keys, so the same slot.
func sameRoot(cfg *config.Config, root string) *config.Config {
	c := *cfg
	c.RepoRoot = root
	c.Raw.Federation.Sources = slices.Clone(cfg.Raw.Federation.Sources)
	return &c
}

// A root that reads under trust set A and then under trust set B leaves slot A's view behind: it goes right
// after the query under B, with its graphs and quads, and B answers what A answered.
func TestSuperseded_AViewItsRootMovedOffIsDroppedRightAway(t *testing.T) {
	w := newEvWorld(t, false)
	author(t, w.a, w.ac, "aone")
	ka := keys(t, w.ac)
	a := askUnder(t, w.d, w.ac, ka)
	if !w.viewPresent(a.Slot) {
		t.Fatal("setup: slot A's view is in the store")
	}
	quads, graphs := w.allTriples(), graphCount(t, w.d)
	drops := oxigraph.SupersededDrops()

	kb := withKey(t, ka)
	b := askUnder(t, w.d, w.ac, kb)
	if b.Slot == a.Slot {
		t.Fatal("setup: another trust set must make another slot")
	}
	if w.viewPresent(a.Slot) {
		t.Error("slot A's view is still in the store after its only root moved to slot B")
	}
	if n := oxigraph.SupersededDrops() - drops; n != 1 {
		t.Errorf("%d superseded drops, want 1", n)
	}
	if rows, _ := w.d.IndexRows(context.Background(), `SELECT ?p WHERE { GRAPH <urn:kton:index> { <`+oxigraph.ViewIRI(a.Slot)+`> ?p ?o } }`); len(rows) != 0 {
		t.Errorf("slot A's notes remain: %v", rows)
	}
	if !w.viewPresent(b.Slot) || !slices.Equal(rowsOf(a), rowsOf(b)) {
		t.Errorf("slot B answers what slot A answered: %v vs %v", rowsOf(b), rowsOf(a))
	}
	// One view went, one came: what the store holds stays what one view needs, not two.
	q2, g2 := w.allTriples(), graphCount(t, w.d)
	t.Logf("quads %d -> %d, graphs %d -> %d", quads, q2, graphs, g2)
	if q2 > quads+quads/10 || g2 > graphs {
		t.Errorf("quads %d -> %d, graphs %d -> %d: slot A's did not go", quads, q2, graphs, g2)
	}
	// A warm query under B keeps it.
	if again := askUnder(t, w.d, w.ac, kb); !again.Kept || again.Slot != b.Slot {
		t.Error("the current view is not kept")
	}

	// A federation change moves the root as well: B goes when the source is removed.
	w.withSource(false)
	c := askUnder(t, w.d, w.ac, ka)
	if c.Slot == b.Slot || w.viewPresent(b.Slot) {
		t.Errorf("removing a source left slot B's view (%s -> %s)", b.Slot, c.Slot)
	}
}

// Two roots read through one slot; one moves to another. The slot stays for the other, which still reads it
// warm and answers the same; when the other moves as well, it goes.
func TestSuperseded_AViewAnotherRootStillReadsStays(t *testing.T) {
	w := newEvWorld(t, false)
	w.withSource(false)
	author(t, w.a, w.ac, "aone")
	ka := keys(t, w.ac)
	second := sameRoot(w.ac, w.ac.RepoRoot+"-second")
	a := askUnder(t, w.d, w.ac, ka)
	s := askUnder(t, w.d, second, ka)
	if s.Slot != a.Slot {
		t.Fatalf("setup: the two roots must share a slot (%s, %s)", a.Slot, s.Slot)
	}
	kb := withKey(t, ka)
	b := askUnder(t, w.d, w.ac, kb)
	if !w.viewPresent(a.Slot) {
		t.Fatal("the slot the second root reads through was dropped when the first moved off it")
	}
	again := askUnder(t, w.d, second, ka)
	if !again.Kept || !slices.Equal(rowsOf(again), rowsOf(a)) {
		t.Errorf("the second root's view: kept=%v rows=%v, want kept and %v", again.Kept, rowsOf(again), rowsOf(a))
	}
	if !slices.Equal(rowsOf(b), rowsOf(a)) {
		t.Errorf("slot B answers %v, slot A %v", rowsOf(b), rowsOf(a))
	}
	askUnder(t, w.d, second, kb)
	if w.viewPresent(a.Slot) {
		t.Error("slot A stayed after both its roots moved off it")
	}
}

// A query that still reads a slot (here held as a query holds it) when its root moves off it keeps it: the drop
// waits. `index sweep` drops it later, whatever its age, and keeps the current one.
func TestSuperseded_AViewAQueryStillReadsStaysUntilTheSweep(t *testing.T) {
	w := newEvWorld(t, false)
	ka := keys(t, w.ac)
	a := askUnder(t, w.d, w.ac, ka)
	release, err := w.d.HoldView(a.Slot)
	if err != nil {
		t.Fatal(err)
	}
	b := askUnder(t, w.d, w.ac, withKey(t, ka))
	if !w.viewPresent(a.Slot) {
		t.Fatal("a view a query still reads was dropped")
	}
	release()
	// The same minute as the reads: no age at all.
	rep, err := w.d.Sweep(context.Background(), ownDirs(t, w), nil, 7*24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if w.viewPresent(a.Slot) {
		t.Error("`index sweep` left a superseded view because it was read a minute ago")
	}
	if len(rep.Views) != 1 || rep.Views[0].Slot != a.Slot || !rep.Views[0].Superseded {
		t.Errorf("sweep report: %+v", rep.Views)
	}
	if !w.viewPresent(b.Slot) {
		t.Error("the sweep dropped the current view")
	}
}

// A view read before current views were noted (its root has no current node) is superseded only once that root
// read another view in a later minute; one read by a root with no later read stays.
func TestSuperseded_AViewOfARootWithoutACurrentNoteNeedsALaterRead(t *testing.T) {
	w := newEvWorld(t, false)
	ka := keys(t, w.ac)
	a := askUnder(t, w.d, w.ac, ka)
	v := oxigraph.ViewIRI(a.Slot)
	w.update(fmt.Sprintf(`INSERT DATA { GRAPH <urn:kton:index> { <%[1]s> <urn:kton:readFor> <urn:kton:read:other> . <urn:kton:read:other> <urn:kton:root> "/other/checkout" ; <urn:kton:lastRead> "%[2]s" } }`,
		v, w.t0.UTC().Format("2006-01-02T15:04Z")))
	askUnder(t, w.d, w.ac, withKey(t, ka))
	if !w.viewPresent(a.Slot) {
		t.Fatal("a view another root may still read through was dropped")
	}
	w.update(fmt.Sprintf(`INSERT DATA { GRAPH <urn:kton:index> { <urn:kton:view:elsewhere> <urn:kton:readFor> <urn:kton:read:other2> . <urn:kton:read:other2> <urn:kton:root> "/other/checkout" ; <urn:kton:lastRead> "%s" } }`,
		w.t0.Add(time.Minute).UTC().Format("2006-01-02T15:04Z")))
	if _, err := w.d.Sweep(context.Background(), ownDirs(t, w), nil, 7*24*time.Hour); err != nil {
		t.Fatal(err)
	}
	if w.viewPresent(a.Slot) {
		t.Error("the other root read elsewhere later; the view is superseded and the sweep keeps it")
	}
}

// One root keeps asking under trust set A while the same root (another configuration of it, another process
// in practice) switches back and forth to trust set B, and a second root reads A throughout: no query fails and
// every answer is the same.
func TestSuperseded_ConcurrentReadersOfTheOldSlotAnswerTheSame(t *testing.T) {
	w := newEvWorld(t, false)
	author(t, w.a, w.ac, "aone")
	ka := keys(t, w.ac)
	kb := withKey(t, ka)
	want := rowsOf(askUnder(t, w.d, w.ac, ka))
	second := sameRoot(w.ac, w.ac.RepoRoot+"-second")
	askUnder(t, w.d, second, ka)
	ctx := context.Background()
	var wg sync.WaitGroup
	errs := make(chan error, 64)
	run := func(cfg *config.Config, ks []ed25519.PublicKey, n int) {
		defer wg.Done()
		for i := 0; i < n; i++ {
			a, err := oxigraph.Free(ctx, w.d, cfg, ks, activities, oxigraph.DatasetNanopub, time.Minute)
			if err != nil {
				errs <- err
				return
			}
			if got := rowsOf(a); !slices.Equal(got, want) {
				errs <- fmt.Errorf("%s under %d keys answered %v, want %v", cfg.RepoRoot, len(ks), got, want)
				return
			}
		}
	}
	wg.Add(4)
	go run(w.ac, ka, 6)
	go run(w.ac, kb, 6)
	go run(second, ka, 6)
	go run(w.ac, ka, 6)
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
}

// Twenty roots, each reading under one trust set and then switching to another, once: the quads and graphs the
// store holds and the daemon's memory when the superseded views stay (as before) against when they go right away.
// KTON_MEASURE=1 runs it; it logs the numbers.
func TestSuperseded_Measure(t *testing.T) {
	if os.Getenv("KTON_MEASURE") == "" {
		t.Skip("KTON_MEASURE=1 measures")
	}
	w := newEvWorld(t, false)
	var cfgs []*config.Config
	for i := 0; i < 20; i++ {
		r := testrepo.New(t)
		c := indexed(t, r)
		for j := 0; j < 10; j++ {
			author(t, r, c, fmt.Sprintf("r%dn%d", i, j))
		}
		c.Raw.Federation.Sources = append(c.Raw.Federation.Sources, w.spec)
		cfgs = append(cfgs, c)
	}
	mem := func() string {
		s, err := exec.Command("docker", "stats", "--no-stream", "--format", "{{.MemUsage}}", oxigraph.ContainerName(w.d.Dir)).Output()
		if err != nil {
			return "?"
		}
		out := strings.TrimSpace(string(s))
		if du, err := exec.Command("du", "-sk", filepath.Join(w.d.Dir, "store")).Output(); err == nil {
			out += ", store " + strings.Fields(string(du))[0] + " KiB, WAL " + strconv.FormatInt(oxigraph.WALSize(filepath.Join(w.d.Dir, "store"))>>10, 10) + " KiB"
		}
		return out
	}
	report := func(what string) {
		t.Logf("%-58s %8d quads %6d graphs  daemon %s", what, w.allTriples(), graphCount(t, w.d), mem())
	}
	switchAll := func(ks [][]ed25519.PublicKey) [][]ed25519.PublicKey {
		var next [][]ed25519.PublicKey
		for i, c := range cfgs {
			k := withKey(t, ks[i])
			askUnder(t, w.d, c, k)
			next = append(next, k)
		}
		return next
	}
	var ks [][]ed25519.PublicKey
	for _, c := range cfgs {
		k := keys(t, c)
		ks = append(ks, k)
		askUnder(t, w.d, c, k)
	}
	report("20 roots, one view each")
	defer oxigraph.SetSweepEvery(time.Hour)() // only the sweep below sweeps
	undo := oxigraph.SetDropSuperseded(false)
	ks = switchAll(ks)
	report("each switched once, superseded views kept (before)")
	undo()
	drops := oxigraph.SupersededDrops()
	if _, err := w.d.Sweep(context.Background(), ownDirs(t, w), nil, 7*24*time.Hour); err != nil {
		t.Fatal(err)
	}
	report("after `index sweep` (drops the superseded views)")
	ks = switchAll(ks)
	report(fmt.Sprintf("each switched again, superseded dropped at once (%d)", oxigraph.SupersededDrops()-drops))
	// More rounds, with and without the drop, for the trend (KTON_MEASURE_ROUNDS).
	rounds, _ := strconv.Atoi(os.Getenv("KTON_MEASURE_ROUNDS"))
	for _, on := range []bool{true, false} {
		undo := oxigraph.SetDropSuperseded(on)
		for r := 0; r < rounds; r++ {
			ks = switchAll(ks)
			report(fmt.Sprintf("round %d, drop %v", r+1, on))
		}
		undo()
	}
}
