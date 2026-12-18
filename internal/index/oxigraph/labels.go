package oxigraph

import (
	"context"
	"errors"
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
// the records say: they are kept out of the projection and out of the view's fingerprint, in the view's reader
// graph (labelsIRI, a generation of it), listed as one more default graph of a claims query. The view's mark names
// the configuration the graph was written from by labelsDigest; when a query's configuration gives other names or
// tiers, the labels are written into a new generation of the reader graph, and no claim is projected again.
// Which keys are trusted is not a label: it is in the slot, and a key that joins or leaves is another view.
//
// Two configurations can read one view with different names or tiers: two processes on one repository root, one
// of them with an edited cockpit.config.json or a renamed key file. A generation is never relabelled in place:
// a query reads the generation its dataset named when it prepared, whose labels are those of its own
// configuration, whatever another configuration writes meanwhile. The generation a relabel replaces is let go as
// a build's is (shared.go, dropPending): emptied once no query of the view is in flight, or by the sweep.

// relabels counts the label graphs rewritten for a configuration whose names or tiers changed, for a test.
var relabels atomic.Int64

// errViewMoved is a kept view that another process replaced (another key) between finding it and labelling it:
// the query prepares again.
var errViewMoved = errors.New("the view was replaced while this query labelled it")

// ensureLabels makes ds (slot's view, kept under key, its reader graph written from the names and tiers have)
// read a reader graph written from the names and tiers vc gives. It takes the slot's lock and looks again, so two
// queries with the same configuration write one generation; ds then reads the generation the mark names now.
func (d *Daemon) ensureLabels(ctx context.Context, ds *prepared, key, have string, vc ViewConfig) error {
	want := labelsDigest(vc.Signers)
	if have == want {
		return nil
	}
	slot := ds.slot
	if d.Dir != "" {
		if err := os.MkdirAll(d.datasetDir(), 0o755); err != nil {
			return err
		}
		unlock, err := flock.Lock(filepath.Join(d.datasetDir(), slot+".lock"))
		if err != nil {
			return err
		}
		defer unlock()
		now, reader, ok := d.viewLabels(ctx, slot, key)
		if !ok {
			// Replaced by another process meanwhile: under another key the query builds or patches it.
			return errViewMoved
		}
		if now == want {
			ds.claims = claimsDefault(slot, reader)
			return nil
		}
	}
	return d.relabel(ctx, ds, vc)
}

// relabel writes a new generation of ds's reader graph with the labels vc gives the keys that sign a claim node of
// the view now, and makes ds read it. The caller holds the slot's lock.
func (d *Daemon) relabel(ctx context.Context, ds *prepared, vc ViewConfig) error {
	slot := ds.slot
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
	reader, err := d.writeLabels(ctx, slot, labelsDigest(vc.Signers), labelsFor(slices.Sorted(maps.Keys(kids)), vc.Signers))
	if err != nil {
		return err
	}
	ds.claims = claimsDefault(slot, reader)
	ds.pending = true // the generation it replaced, once no query reads it
	return nil
}

// writeLabels writes slot's reader graph again as a new generation: what the current one holds, its label triples
// replaced with labels (the scope graphs' metadata stays), in one update with the mark's digest, the generation's
// hash and the mark's pointer to it. The generation it replaces is not changed: a query that prepared before
// reads it as it was, and it is let go (releasedBy, dropPending) to be emptied once no query of the view reads it.
// reader is the new generation. The caller holds the slot's lock.
func (d *Daemon) writeLabels(ctx context.Context, slot, digest string, labels []Quad) (reader string, err error) {
	g, err := d.readerGraph(ctx, slot)
	if err != nil {
		return "", err
	}
	e := edits{}
	if err := d.labelEdits(ctx, g, e, labels); err != nil {
		return "", err
	}
	e.settle()
	m, v := "<"+markIRI(slot)+">", "<"+viewIRI(slot)+">"
	rows, err := d.selectCSV(ctx, url.Values{"query": {"SELECT ?h WHERE { GRAPH " + m + " { <" + g + "> <" + kNS + "hash> ?h } }"}})
	if err != nil {
		return "", err
	}
	oldHash := ""
	if len(rows) > 0 {
		oldHash = rows[0]["h"]
	}
	x := e.of(g)
	now := newReaderIRI(slot)
	var u strings.Builder
	u.WriteString("ADD SILENT <" + g + "> TO <" + now + "> ;\n")
	if len(x.del) > 0 {
		u.WriteString("DELETE DATA { GRAPH <" + now + "> {\n" + sortedLines(x.del) + "} } ;\n")
	}
	if len(x.ins) > 0 {
		u.WriteString("INSERT DATA { GRAPH <" + now + "> {\n" + sortedLines(x.ins) + "} } ;\n")
	}
	u.WriteString("DELETE WHERE { GRAPH " + m + " { " + v + " <" + kNS + "labels> ?x } } ;\n")
	u.WriteString("DELETE WHERE { GRAPH " + m + " { <" + g + "> <" + kNS + "hash> ?x } } ;\n")
	u.WriteString("DELETE WHERE { GRAPH " + m + " { " + v + " <" + readerP + "> ?x } } ;\n")
	u.WriteString("INSERT DATA { GRAPH " + m + " { " + v + " <" + kNS + "labels> " + strconv.Quote(digest) + " .\n<" +
		now + "> <" + kNS + "hash> " + strconv.Quote(nextState(oldHash, x)) + " .\n" + v + " <" + readerP + "> <" + now + "> . } } ;\n")
	u.WriteString("INSERT DATA { GRAPH <" + sharedGraph + "> { " + releasedBy(g, slot) + "<" + g + "> <" + dropPendingP + "> \"true\" . } }")
	if err := d.update(ctx, []byte(u.String())); err != nil {
		return "", err
	}
	return now, nil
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
