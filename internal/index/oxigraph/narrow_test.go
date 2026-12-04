//go:build docker

package oxigraph_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/index/oxigraph"
)

// A narrowed query's side graphs are listed as one graph that holds each triple once, whatever several of them
// share; that graph is the query's alone, gone once it is done, and one a killed query left is swept (kton-review
// F1 on #386).
func TestNarrowUnion_HoldsASharedTripleOnceAndGoes(t *testing.T) {
	ctx := context.Background()
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	r := testrepo.New(t)
	cfg := indexed(t, r)
	d, err := oxigraph.Ensure(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { oxigraph.Stop(context.Background(), cfg) })
	uri := func(v string) oxigraph.Term { return oxigraph.Term{Type: "uri", Value: v} }
	shared := oxigraph.Quad{S: uri("urn:x"), P: uri("urn:p"), O: uri("urn:shared")}
	if err := d.Stage(ctx, "urn:test:side:1", []oxigraph.Quad{shared, {S: uri("urn:x"), P: uri("urn:p"), O: uri("urn:one")}}); err != nil {
		t.Fatal(err)
	}
	if err := d.Stage(ctx, "urn:test:side:2", []oxigraph.Quad{shared, {S: uri("urn:x"), P: uri("urn:p"), O: uri("urn:two")}}); err != nil {
		t.Fatal(err)
	}
	g, drop, err := d.NarrowUnion(ctx, []string{"urn:test:side:1", "urn:test:side:2"})
	if err != nil {
		t.Fatal(err)
	}
	if n, err := d.Count(ctx, `SELECT (COUNT(*) AS ?n) WHERE { GRAPH <`+g+`> { ?s ?p ?o } }`); err != nil || n != 3 {
		t.Errorf("the union holds the shared triple once: want 3 triples, got %d (%v)", n, err)
	}
	drop()
	if n, err := d.Count(ctx, `SELECT (COUNT(*) AS ?n) WHERE { GRAPH <`+g+`> { ?s ?p ?o } }`); err != nil || n != 0 {
		t.Errorf("the union goes with its query: %d triples left (%v)", n, err)
	}
	if one, _, _ := d.NarrowUnion(ctx, []string{"urn:test:side:1"}); one != "urn:test:side:1" {
		t.Errorf("one side graph is listed as it is: %s", one)
	}
	// What a killed query left: swept once it is older than any query runs.
	left := oxigraph.NarrowPrefix + "1:dead"
	if err := d.Stage(ctx, left, []oxigraph.Quad{shared}); err != nil {
		t.Fatal(err)
	}
	d.SweepNarrowed(ctx, 2)
	if n, err := d.Count(ctx, `SELECT (COUNT(*) AS ?n) WHERE { GRAPH <`+left+`> { ?s ?p ?o } }`); err != nil || n != 0 {
		t.Errorf("a narrowed union a killed query left is swept: %d triples left (%v)", n, err)
	}
}

// A narrowed query leaves nothing behind: the union of its side graphs goes once it is answered (kton-review T1
// on #386).
func TestFreeIn_ANarrowedQueryLeavesNoUnionBehind(t *testing.T) {
	ctx := context.Background()
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	r := testrepo.New(t)
	s1 := r.SeedScope(t, "same")
	s2 := r.SeedScopeUnder(t, "same", s1)
	cfg := indexed(t, r)
	d, err := oxigraph.Ensure(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { oxigraph.Stop(context.Background(), cfg) })
	n := &oxigraph.Narrow{Scopes: []string{strings.TrimPrefix(s1, "sha256:"), strings.TrimPrefix(s2, "sha256:")}}
	q := `SELECT ?s WHERE { ?s <http://www.w3.org/2000/01/rdf-schema#label> "same" }`
	whole, err := oxigraph.Free(ctx, d, cfg, keys(t, cfg), q, oxigraph.DatasetClaims, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	a, err := oxigraph.FreeIn(ctx, d, cfg, keys(t, cfg), q, oxigraph.DatasetClaims, time.Minute, n)
	if err != nil {
		t.Fatal(err)
	}
	if len(a.Graphs) != 2 || len(a.Rows) != len(whole.Rows) {
		t.Fatalf("narrowed to both scopes: their two graphs, and the whole view's %d rows: %d rows, %+v", len(whole.Rows), len(a.Rows), a.Graphs)
	}
	left, err := d.Count(ctx, `SELECT (COUNT(*) AS ?n) WHERE { GRAPH ?g { ?s ?p ?o } FILTER(STRSTARTS(STR(?g), "`+oxigraph.NarrowPrefix+`")) }`)
	if err != nil || left != 0 {
		t.Errorf("no narrowed union left in the store after the query: %d triples (%v)", left, err)
	}
}
