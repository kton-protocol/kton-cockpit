package indexmod

import (
	"context"
	"errors"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

func refusalCode(t *testing.T, err error) string {
	t.Helper()
	var r *cockpit.Refusal
	if !errors.As(err, &r) {
		t.Fatalf("want a refusal, got %v", err)
	}
	return r.Code
}

// A free query narrows itself: a ref or a filter beside it would read as narrowing and do nothing,
// so each is refused before anything runs, and so is a query that is not one the cockpit answers.
func TestSparql_RefusesWhatItWouldNotAnswer(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	c := cockpit.New(cockpit.Start{})
	sel := `SELECT * { ?s ?p ?o }`
	for _, tc := range []struct {
		in   cockpit.AskRequest
		code string
	}{
		{cockpit.AskRequest{Query: "sparql"}, "argument"},
		{cockpit.AskRequest{Query: "sparql", Sparql: sel, Ref: "sha256:00"}, "argument"},
		{cockpit.AskRequest{Query: "sparql", Sparql: sel, Filter: &cockpit.AskFilter{TrustTier: "self"}}, "filter.invalid"},
		{cockpit.AskRequest{Query: "sparql", Sparql: sel, Limit: sparqlMaxLimit + 1}, "argument"},
		{cockpit.AskRequest{Query: "sparql", Sparql: sel, TimeoutSeconds: -1}, "argument"},
		// graphs narrows a plain query of the claims dataset; a nanopub query only as a query run.
		{cockpit.AskRequest{Query: "sparql", Sparql: sel, Dataset: "nanopub", Graphs: []string{"x"}}, "argument"},
		{cockpit.AskRequest{Query: "sparql", Sparql: "# dataset: nanopub\n" + sel, Graphs: []string{"x"}}, "argument"},
	} {
		_, err := c.Ask(context.Background(), tc.in)
		if got := refusalCode(t, err); got != tc.code {
			t.Errorf("%+v: refused as %s, want %s", tc.in, got, tc.code)
		}
	}
}
