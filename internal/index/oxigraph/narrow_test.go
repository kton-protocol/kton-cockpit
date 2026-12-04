//go:build docker

package oxigraph_test

import (
	"context"
	"testing"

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
