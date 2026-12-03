package oxigraph

import (
	"context"
	"fmt"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/kton-protocol/kton-cockpit/internal/flock"
)

// ADR-025 D1. The signers' names and tiers are what a configuration says of its trusted keys, not what
// the records say: they are kept out of the projection and out of the view's fingerprint, in a label graph
// per view (labelsIRI), listed as one more default graph of a claims query. The view's mark names the
// configuration the graph was written from by labelsDigest; when a query's configuration gives other
// names or tiers, the label graph is replaced in one small update, and no claim is projected again.
// Which keys are trusted is not a label: it is in the slot, and a key that joins or leaves is another view.

// relabels counts the label graphs rewritten for a configuration whose names or tiers changed, for a test.
var relabels atomic.Int64

// ensureLabels rewrites slot's label graph when the names and tiers vc gives are not those it was written
// from (have, as the view's mark said when it was found current under key). It takes the slot's lock and
// looks again, so two queries with the same configuration rewrite it once.
func (d *Daemon) ensureLabels(ctx context.Context, slot, key, have string, vc ViewConfig) error {
	want := labelsDigest(vc.Signers)
	if have == want {
		return nil
	}
	if d.Dir != "" {
		if err := os.MkdirAll(d.datasetDir(), 0o755); err != nil {
			return err
		}
		unlock, err := flock.Lock(filepath.Join(d.datasetDir(), slot+".lock"))
		if err != nil {
			return err
		}
		defer unlock()
		now, _, ok := d.viewLabels(ctx, slot, key)
		if !ok || now == want {
			// Replaced by another process meanwhile: under another key the next query builds or patches it.
			return nil
		}
	}
	return d.relabel(ctx, slot, vc)
}

// relabel writes slot's label graph from vc for the keys that sign a claim node of the view now. The
// caller holds the slot's lock.
func (d *Daemon) relabel(ctx context.Context, slot string, vc ViewConfig) error {
	rows, err := d.selectTerms(ctx, fmt.Sprintf(`SELECT DISTINCT ?a WHERE { GRAPH <%s> { ?c a <%sClaim> ; <%ssigner> ?a } }`, claimsIRI(slot), nkNS, nkNS))
	if err != nil {
		return err
	}
	kids := map[string]bool{}
	for _, r := range rows {
		if kid, ok := strings.CutPrefix(r["a"].Value, agentNS); ok {
			kids[kid] = true
		}
	}
	relabels.Add(1)
	return d.writeLabels(ctx, slot, labelsDigest(vc.Signers), labelsFor(slices.Sorted(maps.Keys(kids)), vc.Signers))
}

// writeLabels replaces slot's label triples with labels, and its mark's digest and hash of the reader graph, in
// one update: a query sees the old names or the new ones, never none. The scope graphs' metadata in the same graph
// stays. The caller holds the slot's lock.
func (d *Daemon) writeLabels(ctx context.Context, slot, digest string, labels []Quad) error {
	g, err := d.readerGraph(ctx, slot)
	if err != nil {
		return err
	}
	e := edits{}
	if err := d.labelEdits(ctx, g, e, labels); err != nil {
		return err
	}
	e.settle()
	m, v := "<"+markIRI(slot)+">", "<"+viewIRI(slot)+">"
	rows, err := d.selectCSV(ctx, url.Values{"query": {"SELECT ?h WHERE { GRAPH " + m + " { <" + g + "> <" + kNS + "hash> ?h } }"}})
	if err != nil {
		return err
	}
	oldHash := ""
	if len(rows) > 0 {
		oldHash = rows[0]["h"]
	}
	x := e.of(g)
	var u strings.Builder
	if len(x.del) > 0 {
		u.WriteString("DELETE DATA { GRAPH <" + g + "> {\n" + sortedLines(x.del) + "} } ;\n")
	}
	if len(x.ins) > 0 {
		u.WriteString("INSERT DATA { GRAPH <" + g + "> {\n" + sortedLines(x.ins) + "} } ;\n")
	}
	u.WriteString("DELETE WHERE { GRAPH " + m + " { " + v + " <" + kNS + "labels> ?x } } ;\n")
	u.WriteString("DELETE WHERE { GRAPH " + m + " { <" + g + "> <" + kNS + "hash> ?x } } ;\n")
	u.WriteString("INSERT DATA { GRAPH " + m + " { " + v + " <" + kNS + "labels> " + strconv.Quote(digest) + " .\n<" +
		g + "> <" + kNS + "hash> " + strconv.Quote(nextState(oldHash, x)) + " . } }")
	return d.update(ctx, []byte(u.String()))
}

// labelEdits replaces, in e, the label triples (those of a signer's node) of reader graph g with labels; the graph's
// other triples (the scope graphs' metadata, ADR-025 D2.2) stay.
func (d *Daemon) labelEdits(ctx context.Context, g string, e edits, labels []Quad) error {
	rows, err := d.selectTerms(ctx, fmt.Sprintf(`SELECT ?s ?p ?o WHERE { GRAPH <%s> { ?s ?p ?o FILTER(STRSTARTS(STR(?s), %q)) } }`, g, agentNS))
	if err != nil {
		return err
	}
	for _, r := range rows {
		e.remove(g, Quad{S: r["s"], P: r["p"], O: r["o"]})
	}
	for _, q := range labels {
		e.insert(g, q)
	}
	return nil
}
