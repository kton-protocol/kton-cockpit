package oxigraph

import (
	"context"
	"crypto/ed25519"
	"net/url"
	"sort"

	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/config"
)

// ViewState is what a view holds, as its mark graph says: the dataset key it was built under and the
// hash of each of its graphs (the record graph by its list, the reader graph, and each scope graph it lists, by
// the graph's identity, ADR-025 D2). A build or patch writes the mark graph in the same update that puts the
// graphs in place, so one read of it is one view, whoever built it.
type ViewState struct {
	Slot string
	Key  string
	// Graphs maps each graph of the view to its hash; nil for a view built before the hashes were kept,
	// or none, whose graphs cannot be compared.
	Graphs map[string]string
	// Scopes maps a scope's seed (https://kton.dev/o/<hex>), or UnscopedScope, to the graph the view lists for its
	// claims.
	Scopes map[string]string
}

// ScopeGraph is the graph that holds seed's claims in the view, as its mark lists it; "" for none. A scope graph's
// name is opaque (ADR-025 D2.2): it is read, never derived.
func (s ViewState) ScopeGraph(seed string) string { return s.Scopes[seed] }

// ReadViewState reads slot's view state. A slot with no view gives a state without graphs.
func (d *Daemon) ReadViewState(ctx context.Context, slot string) (ViewState, error) {
	q := "SELECT ?s ?p ?o WHERE { GRAPH <" + markIRI(slot) + "> { ?s ?p ?o } }"
	body, err := d.post(ctx, "/query", "application/sparql-results+json", url.Values{"query": {q}})
	if err != nil {
		return ViewState{}, err
	}
	r, err := ParseResults(body)
	if err != nil {
		return ViewState{}, err
	}
	s := ViewState{Slot: slot, Scopes: map[string]string{}}
	graphs := map[string]string{}
	hashed := false
	for _, row := range r.Rows {
		switch {
		case row["s"] == viewIRI(slot) && row["p"] == kNS+"key":
			s.Key = row["o"]
		case row["s"] == viewIRI(slot) && row["p"] == kNS+"defHash":
			graphs[viewIRI(slot)] = row["o"]
			hashed = true
		case row["p"] == kNS+"hash" && row["s"] != chainIRI(slot):
			// The chain graph is the index's own bookkeeping, in no query's dataset: a frontend has
			// nothing to re-ask when it moves (ADR-022).
			graphs[row["s"]] = row["o"]
		case row["p"] == identityP:
			// A scope graph's identity changes whenever its content does (ADR-025 D2.1).
			graphs[row["s"]] = row["o"]
		case row["p"] == listsP:
			s.Scopes[row["o"]] = row["s"]
		}
	}
	if hashed {
		s.Graphs = graphs
	}
	return s, nil
}

// ViewChanges is what changed from one view state to the next: the graphs whose content changed or
// that came, the graphs that went, or All when the two cannot be compared graph by graph (another
// view, or one without hashes on either side).
type ViewChanges struct {
	Graphs, Removed []string
	All             bool
}

// Diff names what changed from old to s.
func (s ViewState) Diff(old ViewState) ViewChanges {
	if old.Slot != s.Slot || old.Graphs == nil || s.Graphs == nil {
		return ViewChanges{Graphs: []string{}, Removed: []string{}, All: true}
	}
	c := ViewChanges{Graphs: []string{}, Removed: []string{}}
	for g, h := range s.Graphs {
		if old.Graphs[g] != h {
			c.Graphs = append(c.Graphs, g)
		}
	}
	for g := range old.Graphs {
		if _, still := s.Graphs[g]; !still {
			c.Removed = append(c.Removed, g)
		}
	}
	sort.Strings(c.Graphs)
	sort.Strings(c.Removed)
	return c
}

// SlotFor names the view cfg's queries under keys read, without reading anything into the index.
func SlotFor(ctx context.Context, cfg *config.Config, keys []ed25519.PublicKey) (string, error) {
	inputs, err := binaries.Inputs(ctx, cfg)
	if err != nil {
		return "", err
	}
	vc, err := ViewConfigFor(cfg)
	if err != nil {
		return "", err
	}
	slot, _ := datasetKey(inputs, keys, vc.Fingerprint())
	return slot, nil
}
