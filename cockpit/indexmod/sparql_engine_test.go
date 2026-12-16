package indexmod

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/internal/index/oxigraph"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// A query is checked before an engine is looked for, and without one nothing is answered.
func TestSparql_ChecksTheQueryAndNeedsAnEngine(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	c := cockpit.New(cockpit.Start{})
	_, err := c.Ask(context.Background(), cockpit.AskRequest{Query: "sparql", Sparql: `ASK { ?s ?p ?o }`})
	if got := refusalCode(t, err); got != "query.not-configured" {
		t.Fatalf("no engine: refused as %s, want query.not-configured", got)
	}
	raw := r.Config(t).Raw
	raw.Query.Image = "oci://ghcr.io/oxigraph/oxigraph@sha256:" + "00000000000000000000000000000000000000000000000000000000000000aa"
	r.WriteConfig(t, raw)
	for _, q := range []string{
		`CONSTRUCT { ?s ?p ?o } WHERE { ?s ?p ?o }`,
		`SELECT * FROM <https://kton.dev/o/00> { ?s ?p ?o }`,
		`SELECT * { SERVICE <http://127.0.0.1:7878/query> { ?s ?p ?o } }`,
	} {
		_, err := c.Ask(context.Background(), cockpit.AskRequest{Query: "sparql", Sparql: q})
		if got := refusalCode(t, err); got != "query.refused" {
			t.Errorf("%s: refused as %s, want query.refused", q, got)
		}
	}
}

// A free query the index did not run because it was busy restarting or flushing is refused as index.busy, not as a
// query that ran too long (query.timeout stays the engine's overrun): a frontend can say "index restarting".
func TestSparql_AnIndexBusyIsNotAQueryTimeout(t *testing.T) {
	for _, c := range []struct {
		err  error
		code string
	}{
		{fmt.Errorf("%w: waited 30s", oxigraph.ErrBusy), "index.busy"},
		{fmt.Errorf("%w (30s)", oxigraph.ErrTimeout), "query.timeout"},
		{errors.New("something else"), "query.failed"},
	} {
		if got := refusalCode(t, freeRefusal(c.err)); got != c.code {
			t.Errorf("%v: code %s, want %s", c.err, got, c.code)
		}
	}
}
