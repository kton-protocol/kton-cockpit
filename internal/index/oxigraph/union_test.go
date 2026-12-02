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

// SPEC §12.4: the union of a view's claims is the union of its graphs after every incremental edit, whether
// or not the graphs share a triple. A changed or a removed graph takes out of the union only what no graph of
// the view still holds; of two changed graphs that both gave a triple up, the union loses it.
func TestOxigraph_AnIncrementalUnionIsTheUnionOfItsGraphs(t *testing.T) {
	ctx := context.Background()
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	cfg := indexed(t, testrepo.New(t))
	d, err := oxigraph.Ensure(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { oxigraph.Stop(context.Background(), cfg) })

	slot := "union0test"
	g1, g2 := oxigraph.ScopeGraphIRI(slot, "aa"), oxigraph.ScopeGraphIRI(slot, "bb")
	q := func(n string) oxigraph.Quad { return unionQuad("urn:x:"+n, "urn:p", "urn:o") }
	shared := q("shared")
	steps := []struct {
		name   string
		scopes map[string][]oxigraph.Quad
	}{
		{"two graphs share a triple", map[string][]oxigraph.Quad{g1: {q("a"), shared}, g2: {q("b"), shared}}},
		{"one gives it up, the other keeps it", map[string][]oxigraph.Quad{g1: {q("a2")}, g2: {q("b"), shared}}},
		{"both hold it again", map[string][]oxigraph.Quad{g1: {q("a2"), shared}, g2: {q("b"), shared}}},
		{"the graph that keeps it is removed", map[string][]oxigraph.Quad{g2: {q("b"), shared}}},
		{"the other comes back with it", map[string][]oxigraph.Quad{g1: {q("a"), shared}, g2: {q("b"), shared}}},
		{"both give it up at once", map[string][]oxigraph.Quad{g1: {q("a3")}, g2: {q("b3")}}},
	}
	for i, st := range steps {
		if err := d.MakeViewOf(ctx, slot, fmt.Sprint("k", i), st.scopes); err != nil {
			t.Fatalf("%s: %v", st.name, err)
		}
		want := map[string]bool{}
		for _, qs := range st.scopes {
			for _, x := range qs {
				want[oxigraph.QuadKey(x)] = true
			}
		}
		var w []string
		for k := range want {
			w = append(w, k)
		}
		sort.Strings(w)
		if got := unionSet(t, ctx, d, oxigraph.ClaimsIRI(slot)); strings.Join(got, "\n") != strings.Join(w, "\n") {
			t.Fatalf("%s: the union holds\n  %s\nits graphs\n  %s", st.name, strings.Join(got, "\n  "), strings.Join(w, "\n  "))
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

// TestScale_UnionEdit times an incremental makeView over a view of many scope graphs, half of them changed,
// and the self-check after it. It measures, it does not judge: run it with KTON_INDEX_SCALE=1
// (KTON_INDEX_SCALE_GRAPHS, default 300 graphs; KTON_INDEX_SCALE_NODES, default 100 nodes of 10 triples each).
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
	view := func(gen int) (map[string][]oxigraph.Quad, []string) {
		scopes := map[string][]oxigraph.Quad{}
		var names []string
		for g := 0; g < graphs; g++ {
			name := oxigraph.ScopeGraphIRI(slot, fmt.Sprintf("%04x", g))
			names = append(names, name)
			v := 0
			if g%2 == 0 {
				v = gen // half the graphs change from one view to the next
			}
			for n := 0; n < nodes; n++ {
				s := fmt.Sprintf("https://kton.dev/o/%04x%04x", g, n)
				scopes[name] = append(scopes[name], unionQuad(s, "http://www.w3.org/1999/02/22-rdf-syntax-ns#type", "https://kton.dev/v/Claim"))
				for f := 0; f < 9; f++ {
					scopes[name] = append(scopes[name], unionQuad(s, fmt.Sprintf("urn:f:%d", f), fmt.Sprintf("urn:v:%d:%d", f, v)))
				}
			}
		}
		return scopes, names
	}
	for gen := 0; gen < 3; gen++ {
		scopes, names := view(gen)
		began := time.Now()
		if err := d.MakeViewOf(ctx, slot, fmt.Sprint("k", gen), scopes); err != nil {
			t.Fatal(err)
		}
		built := time.Since(began)
		began = time.Now()
		u, g, err := d.CheckView(ctx, slot, names)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("view %d (%d graphs, %d triples, incremental %v): makeView %v, self-check %v (%d/%d nodes)",
			gen, graphs, graphs*nodes*10, gen > 0, built.Round(time.Millisecond), time.Since(began).Round(time.Millisecond), u, g)
		if u != g || u != graphs*nodes {
			t.Fatalf("the union holds %d nodes, its graphs %d, want %d", u, g, graphs*nodes)
		}
	}
}
