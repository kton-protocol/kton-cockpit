//go:build docker

package oxigraph_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/index/oxigraph"
)

func unionQuad(s, p, o string) oxigraph.Quad {
	return oxigraph.Quad{S: oxigraph.Term{Type: "uri", Value: s}, P: oxigraph.Term{Type: "uri", Value: p}, O: oxigraph.Term{Type: "uri", Value: o}}
}

func unionSet(t *testing.T, ctx context.Context, d *oxigraph.Daemon, g string) []string {
	t.Helper()
	qs, err := d.GraphQuads(ctx, g)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, q := range qs {
		out = append(out, oxigraph.QuadKey(q))
	}
	sort.Strings(out)
	return out
}

// unionWorld is a reader's listed graphs as a test moves them: each key a scope, held in a physical graph.
type unionWorld struct {
	t       *testing.T
	ctx     context.Context
	d       *oxigraph.Daemon
	slot    string
	n       int
	phys    map[string]string
	content map[string][]oxigraph.Quad
	// lastEdit is how long the last step's union edit took, the graphs' writes not counted.
	lastEdit time.Duration
	// byEdit moves a changed graph to a fresh one that keeps the edit from its predecessor, and edits the union by
	// that edit (an adoption of a graph another reader derived on a copy, ADR-025 M2).
	byEdit bool
}

func (w *unionWorld) write(g string, qs []oxigraph.Quad) {
	w.t.Helper()
	if _, err := w.d.Post(w.ctx, "/update", "", map[string][]string{"update": {"DROP SILENT GRAPH <" + g + ">"}}); err != nil {
		w.t.Fatal(err)
	}
	if err := w.d.Stage(w.ctx, g, qs); err != nil {
		w.t.Fatal(err)
	}
}

// step moves the listed graphs to next: a key in inPlace is edited in its graph (the edit given as triples), any
// other changed key moves to a fresh graph (as an adoption: the old graph read out, the new read in, in the store).
func (w *unionWorld) step(next map[string][]oxigraph.Quad, inPlace map[string]bool) {
	w.t.Helper()
	set := func(qs []oxigraph.Quad) map[string]oxigraph.Quad {
		m := map[string]oxigraph.Quad{}
		for _, q := range qs {
			m[oxigraph.QuadKey(q)] = q
		}
		return m
	}
	var del, add []oxigraph.Quad
	var moved [][2]string
	var byEdit []string
	for k, g := range w.phys {
		if _, still := next[k]; !still {
			moved = append(moved, [2]string{g, ""})
			delete(w.phys, k)
		}
	}
	for k, qs := range next {
		g, had := w.phys[k]
		switch {
		case had && inPlace[k]:
			was, now := set(w.content[k]), set(qs)
			for key, q := range was {
				if _, ok := now[key]; !ok {
					del = append(del, q)
				}
			}
			for key, q := range now {
				if _, ok := was[key]; !ok {
					add = append(add, q)
				}
			}
			w.write(g, qs)
		case had && w.byEdit:
			was, now := set(w.content[k]), set(qs)
			var gave, took []oxigraph.Quad
			for key, q := range was {
				if _, ok := now[key]; !ok {
					gave = append(gave, q)
				}
			}
			for key, q := range now {
				if _, ok := was[key]; !ok {
					took = append(took, q)
				}
			}
			w.n++
			g = fmt.Sprintf("urn:kton:sg:uniontest%d", w.n)
			w.write(g, qs)
			w.write(oxigraph.DelIRI(g), gave)
			w.write(oxigraph.InsIRI(g), took)
			w.phys[k] = g
			byEdit = append(byEdit, g)
		default:
			was := "urn:kton:none"
			if had {
				was = g
			}
			w.n++
			g = fmt.Sprintf("urn:kton:sg:uniontest%d", w.n)
			w.write(g, qs)
			w.phys[k] = g
			moved = append(moved, [2]string{was, g})
		}
		w.content[k] = qs
	}
	var listed []string
	for _, g := range w.phys {
		listed = append(listed, g, oxigraph.SideIRI(g))
	}
	began := time.Now()
	if err := w.d.EditUnion(w.ctx, w.slot, del, add, moved, byEdit, listed); err != nil {
		w.t.Fatal(err)
	}
	w.lastEdit = time.Since(began)
}

// SPEC §12.4: the union of a reader's claims is the union of the graphs it lists after every edit (ADR-025 D2.2),
// whether or not the graphs share a triple and whether a graph moves to another (an adoption) or is edited in place.
// A graph that gives a triple up, or that the reader stops listing, takes out of the union only what no graph it
// lists after the edit holds; of two graphs that both gave a triple up, the union loses it.
func TestOxigraph_AnIncrementalUnionIsTheUnionOfItsGraphs(t *testing.T) {
	ctx := context.Background()
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	cfg := indexed(t, testrepo.New(t))
	d, err := oxigraph.Ensure(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { oxigraph.Stop(context.Background(), cfg) })

	q := func(n string) oxigraph.Quad { return unionQuad("urn:x:"+n, "urn:p", "urn:o") }
	shared := q("shared")
	steps := []struct {
		name   string
		scopes map[string][]oxigraph.Quad
	}{
		{"two graphs share a triple", map[string][]oxigraph.Quad{"a": {q("a"), shared}, "b": {q("b"), shared}}},
		{"one gives it up, the other keeps it", map[string][]oxigraph.Quad{"a": {q("a2")}, "b": {q("b"), shared}}},
		{"both hold it again", map[string][]oxigraph.Quad{"a": {q("a2"), shared}, "b": {q("b"), shared}}},
		{"the graph that keeps it is removed", map[string][]oxigraph.Quad{"b": {q("b"), shared}}},
		{"the other comes back with it", map[string][]oxigraph.Quad{"a": {q("a"), shared}, "b": {q("b"), shared}}},
		{"both give it up at once", map[string][]oxigraph.Quad{"a": {q("a3")}, "b": {q("b3")}}},
		// A moved graph's successor writes only what its predecessor did not hold (PLAN finding 33): a triple that
		// passes from one graph to the other in one edit stays, both ways, and one both successors take arrives.
		{"a triple passes from one graph to the other", map[string][]oxigraph.Quad{"a": {q("a3"), q("b3")}, "b": {q("b4")}}},
		{"and back, with one both take", map[string][]oxigraph.Quad{"a": {q("a4"), q("new")}, "b": {q("b4"), q("b3"), q("new")}}},
		{"a third graph comes in with what the others hold", map[string][]oxigraph.Quad{"a": {q("a4"), q("new")}, "b": {q("b4")}, "c": {q("b3"), q("new"), q("c")}}},
	}
	// Modes: every changed graph moves to a fresh one read whole; both edited in place; one in place; every changed
	// graph adopted by its recorded edit (the repeated triple is in an edit's deletions while the other graph
	// keeps it); and one by edit, the other in place.
	modes := []struct {
		inPlace map[string]bool
		byEdit  bool
	}{{map[string]bool{}, false}, {map[string]bool{"a": true, "b": true}, false}, {map[string]bool{"a": true}, false},
		{map[string]bool{}, true}, {map[string]bool{"b": true}, true}}
	for mi, md := range modes {
		mode := md.inPlace
		w := &unionWorld{t: t, ctx: ctx, d: d, slot: fmt.Sprintf("union%dtest", mi), phys: map[string]string{}, content: map[string][]oxigraph.Quad{}, byEdit: md.byEdit}
		for _, st := range steps {
			w.step(st.scopes, mode)
			want := map[string]bool{}
			for _, qs := range st.scopes {
				for _, x := range qs {
					want[oxigraph.QuadKey(x)] = true
				}
			}
			var wl []string
			for k := range want {
				wl = append(wl, k)
			}
			sort.Strings(wl)
			if got := unionSet(t, ctx, d, oxigraph.ClaimsIRI(w.slot)); strings.Join(got, "\n") != strings.Join(wl, "\n") {
				t.Fatalf("in place %v, by edit %v: %s: the union holds\n  %s\nits graphs\n  %s", mode, md.byEdit, st.name, strings.Join(got, "\n  "), strings.Join(wl, "\n  "))
			}
		}
	}
}

// SPEC §12.4: a view whose union lost claims its graphs hold is found by the check after the build that
// patches it, built again whole, and answers all of them; a view that is still not whole after that fails the
// query instead of answering partially. A warm query does not check.
func TestOxigraph_APartialViewIsRebuiltOrRefused(t *testing.T) {
	ctx := context.Background()
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	r := testrepo.New(t)
	cfg := indexed(t, r)
	d, err := oxigraph.Ensure(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { oxigraph.Stop(context.Background(), cfg) })
	ks := keys(t, cfg)
	seed := r.SeedScope(t, "s")
	prev := seed
	for i := 0; i < 3; i++ {
		prev = r.ChainClaimDirectly(t, fmt.Sprintf("urn:example:%d", i), seed, prev, fmt.Sprint("step", i))
	}
	nodes := func() int {
		t.Helper()
		a, err := oxigraph.Free(ctx, d, cfg, ks, `SELECT (COUNT(DISTINCT ?c) AS ?n) WHERE { ?c a <https://kton.dev/v/Claim> }`, oxigraph.DatasetClaims, time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		var n int
		fmt.Sscan(a.Rows[0]["n"], &n)
		return n
	}
	n0 := nodes() // the fixture holds claims of its own besides these
	v, err := d.Prepare(ctx, cfg, ks)
	if err != nil {
		t.Fatal(err)
	}
	// The union loses the node of one claim, as the report's view had lost its bodies (cockpit-runtime, 02.12.).
	plant := func(slot string) {
		u := `DELETE { GRAPH <` + oxigraph.ClaimsIRI(slot) + `> { ?c ?p ?o } } WHERE { { SELECT ?c WHERE { GRAPH <` + oxigraph.ClaimsIRI(slot) +
			`> { ?c a <https://kton.dev/v/Claim> ; <https://kton.dev/v/position> 1 } } LIMIT 1 } GRAPH <` + oxigraph.ClaimsIRI(slot) + `> { ?c ?p ?o } }`
		if _, err := d.Post(ctx, "/update", "", map[string][]string{"update": {u}}); err != nil {
			t.Fatal(err)
		}
	}
	plant(v.Slot)
	checks := oxigraph.ViewChecks()
	if n := nodes(); n != n0-1 {
		t.Fatalf("the planted loss: %d nodes, want %d (a warm query reads the view as it is)", n, n0-1)
	}
	if oxigraph.ViewChecks() != checks {
		t.Fatalf("a warm query ran the self-check")
	}

	// A new claim moves the registry: the patch is checked, found not whole, and the view built again whole.
	partial := oxigraph.PartialViews()
	prev = r.ChainClaimDirectly(t, "urn:example:more", seed, prev, "more")
	if n := nodes(); n != n0+1 {
		t.Fatalf("after the check: %d nodes, want %d", n, n0+1)
	}
	if oxigraph.PartialViews() != partial+1 {
		t.Fatalf("the check found %d partial views, want 1", oxigraph.PartialViews()-partial)
	}
	if u, g, err := d.CheckView(ctx, v.Slot, v.Scopes); err != nil || u != n0+1 || u != g {
		t.Fatalf("the rebuilt view: %d claim nodes in the union, %d in its graphs (%v)", u, g, err)
	}

	// A view that every build leaves partial is refused.
	defer oxigraph.SetAfterViewWritten(plant)()
	r.ChainClaimDirectly(t, "urn:example:again", seed, prev, "again")
	_, err = d.Prepare(ctx, cfg, ks)
	if !errors.Is(err, oxigraph.ErrPartialView) {
		t.Fatalf("a view still partial after a whole build: %v, want ErrPartialView", err)
	}
}

// SPEC §12.4: a view whose records graph lost a plankton record's own triples while it keeps the record's
// attribution is found by the check after the build that patches it, built again whole, and answers the record
// over its own triples as over its attribution; one that every build leaves so fails the query (kton-review on
// #466: the count over claims alone found such a view whole).
func TestOxigraph_AViewMissingARecordBesideItsAttributionIsRebuiltOrRefused(t *testing.T) {
	ctx := context.Background()
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	r := testrepo.New(t)
	cfg := indexed(t, r)
	d, err := oxigraph.Ensure(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { oxigraph.Stop(context.Background(), cfg) })
	ks := keys(t, cfg)
	const recorded = `SELECT ?a WHERE { ?a <https://kton.dev/v/protocolKind> ?k }`
	f := author(t, r, cfg, "one")
	if a := query(t, d, cfg, recorded); !holds(a, "a", f) {
		t.Fatalf("setup: f is not in the view: %+v", a)
	}
	v, err := d.Prepare(ctx, cfg, ks)
	if err != nil {
		t.Fatal(err)
	}
	// The records graph loses f's own triples, its record graph's; its attribution stays.
	rec := "https://kton.dev/o/" + strings.TrimPrefix(f, "sha256:")
	plant := func(slot string) {
		u := `DELETE { GRAPH <` + oxigraph.ViewIRI(slot) + `> { ?s ?p ?o } } WHERE { GRAPH <` + rec + `> { ?s ?p ?o } }`
		if _, err := d.Post(ctx, "/update", "", map[string][]string{"update": {u}}); err != nil {
			t.Fatal(err)
		}
	}
	plant(v.Slot)
	if a := query(t, d, cfg, recorded); holds(a, "a", f) {
		t.Fatalf("the planted loss: f's own triples are still in the view")
	}
	if a := query(t, d, cfg, attributed); !holds(a, "a", f) {
		t.Fatalf("the planted loss: f's attribution left the view too")
	}

	// A new record moves the registry: the patch is checked, found not whole, and the view built again whole.
	partial := oxigraph.PartialViews()
	full, _ := oxigraph.Builds()
	g := author(t, r, cfg, "two")
	if a := query(t, d, cfg, recorded); !holds(a, "a", f) || !holds(a, "a", g) {
		t.Fatalf("after the check: want f and g over their own triples: %+v", a)
	}
	if n := oxigraph.PartialViews() - partial; n != 1 {
		t.Fatalf("the check found %d partial views, want 1", n)
	}
	if n, _ := oxigraph.Builds(); n != full+1 {
		t.Fatalf("%d whole builds, want the one the check forces", n-full)
	}

	// A view that every build leaves without f's own triples is refused.
	defer oxigraph.SetAfterViewWritten(plant)()
	author(t, r, cfg, "three")
	_, err = d.Prepare(ctx, cfg, ks)
	if !errors.Is(err, oxigraph.ErrPartialView) || !strings.Contains(err.Error(), "own triples") {
		t.Fatalf("a view still missing a record after a whole build: %v, want ErrPartialView naming the records", err)
	}
}

// TestScale_UnionEdit times what an assembly does in the store when a scope graph moves (ADR-025 M2, M3): copying a
// scope graph of n claims (copy on write), and editing a reader's union for an adoption of half its graphs (the old
// graphs read out, the new read in), with the self-check after it. It measures, it does not judge: run it with
// KTON_INDEX_SCALE=1 (KTON_INDEX_SCALE_GRAPHS, default 300 graphs; KTON_INDEX_SCALE_NODES, default 100 nodes of 10
// triples each).
func TestScale_UnionEdit(t *testing.T) {
	if os.Getenv("KTON_INDEX_SCALE") == "" {
		t.Skip("a timing run: set KTON_INDEX_SCALE=1")
	}
	graphs, nodes := envInt("KTON_INDEX_SCALE_GRAPHS", 300), envInt("KTON_INDEX_SCALE_NODES", 100)
	ctx := context.Background()
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	cfg := indexed(t, testrepo.New(t))
	d, err := oxigraph.Ensure(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { oxigraph.Stop(context.Background(), cfg) })
	slot := "union0scale"
	content := func(g, v int) []oxigraph.Quad {
		var qs []oxigraph.Quad
		for n := 0; n < nodes; n++ {
			s := fmt.Sprintf("https://kton.dev/o/%04x%04x", g, n)
			qs = append(qs, unionQuad(s, "http://www.w3.org/1999/02/22-rdf-syntax-ns#type", "https://kton.dev/v/Claim"))
			for f := 0; f < 9; f++ {
				qs = append(qs, unionQuad(s, fmt.Sprintf("urn:f:%d", f), fmt.Sprintf("urn:v:%d:%d", f, v)))
			}
		}
		return qs
	}
	w := &unionWorld{t: t, ctx: ctx, d: d, slot: slot, phys: map[string]string{}, content: map[string][]oxigraph.Quad{}}
	for gen := 0; gen < 3; gen++ {
		next := map[string][]oxigraph.Quad{}
		for g := 0; g < graphs; g++ {
			v := 0
			if g%2 == 0 {
				v = gen // half the graphs change from one view to the next
			}
			next[fmt.Sprint(g)] = content(g, v)
		}
		w.step(next, nil)
		edited := w.lastEdit
		var names []string
		for _, g := range w.phys {
			names = append(names, g)
		}
		began := time.Now()
		u, g, err := d.CheckView(ctx, slot, names)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("assembly %d (%d graphs, %d triples, %d moved): union edited %v, self-check %v (%d/%d nodes)",
			gen, graphs, graphs*nodes*10, map[bool]int{true: graphs, false: graphs / 2}[gen == 0], edited.Round(time.Millisecond), time.Since(began).Round(time.Millisecond), u, g)
		if u != g || u != graphs*nodes {
			t.Fatalf("the union holds %d nodes, its graphs %d, want %d", u, g, graphs*nodes)
		}
	}
	// Copy on write: one scope graph of n claims copied inside the store, as a derive on a copy does.
	for _, n := range []int{100, 1000, 5000, 20000} {
		src := fmt.Sprintf("urn:kton:sg:copysrc%d", n)
		var qs []oxigraph.Quad
		for i := 0; i < n; i++ {
			s := fmt.Sprintf("https://kton.dev/o/c%08x", i)
			qs = append(qs, unionQuad(s, "http://www.w3.org/1999/02/22-rdf-syntax-ns#type", "https://kton.dev/v/Claim"))
			for f := 0; f < 9; f++ {
				qs = append(qs, unionQuad(s, fmt.Sprintf("urn:f:%d", f), fmt.Sprintf("urn:v:%d", i)))
			}
		}
		w.write(src, qs)
		began := time.Now()
		if _, err := d.Post(ctx, "/update", "", map[string][]string{"update": {"ADD SILENT <" + src + "> TO <" + src + ":copy>"}}); err != nil {
			t.Fatal(err)
		}
		t.Logf("copy of a scope graph of %d claims (%d triples): %v", n, n*10, time.Since(began).Round(time.Millisecond))
	}
}
