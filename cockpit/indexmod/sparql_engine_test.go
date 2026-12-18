package indexmod

import (
	"context"
	"errors"
	"fmt"
	"strings"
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

// A free query the index did not run because it was busy restarting or flushing, or one `cockpit index rebuild`
// emptied the store under (SPEC §12.4), is refused as index.busy, not as a query that ran too long (query.timeout stays the engine's overrun): a frontend can say "index restarting".
func TestSparql_AnIndexBusyIsNotAQueryTimeout(t *testing.T) {
	for _, c := range []struct {
		err  error
		code string
	}{
		{fmt.Errorf("%w: waited 30s", oxigraph.ErrBusy), "index.busy"},
		{oxigraph.ErrRebuilt, "index.busy"},
		{fmt.Errorf("%w (30s)", oxigraph.ErrTimeout), "query.timeout"},
		{errors.New("something else"), "query.failed"},
	} {
		if got := refusalCode(t, freeRefusal(c.err)); got != c.code {
			t.Errorf("%v: code %s, want %s", c.err, got, c.code)
		}
	}
}

// index.url names a daemon for index.kind oxigraph only. Without that kind and without query.image there is no engine
// to run a free query on: it is refused query.not-configured, naming index.kind, not sent to a container with no image.
func TestSparql_AnIndexURLWithoutTheOxigraphKindIsNoEngine(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	raw := r.Config(t).Raw
	raw.Index.URL = "http://127.0.0.1:1"
	r.WriteConfig(t, raw)
	_, err := cockpit.New(cockpit.Start{}).Ask(context.Background(), cockpit.AskRequest{Query: "sparql", Sparql: `ASK { ?s ?p ?o }`})
	if got := refusalCode(t, err); got != "query.not-configured" {
		t.Fatalf("index.url without index.kind oxigraph: refused as %s (%v), want query.not-configured", got, err)
	}
	if !strings.Contains(err.Error(), "index.kind") {
		t.Errorf("the refusal does not name index.kind: %v", err)
	}
}
