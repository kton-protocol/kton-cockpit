package oxigraph

import (
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"

	"kton.dev/plankton/core"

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
		now, ok := d.viewLabels(ctx, slot, key)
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

// writeLabels replaces slot's label graph with labels, and its mark's digest and hash of it, in one update:
// a query sees the old names or the new ones, never none. The caller holds the slot's lock.
func (d *Daemon) writeLabels(ctx context.Context, slot, digest string, labels []Quad) error {
	g, m, v := "<"+labelsIRI(slot)+">", "<"+markIRI(slot)+">", "<"+viewIRI(slot)+">"
	var u strings.Builder
	u.WriteString("DROP SILENT GRAPH " + g + " ;\n")
	if len(labels) > 0 {
		u.WriteString("INSERT DATA { GRAPH " + g + " {\n")
		for _, q := range labels {
			u.WriteString(ntTerm(q.S) + " " + ntTerm(q.P) + " " + ntTerm(q.O) + " .\n")
		}
		u.WriteString("} } ;\n")
	}
	u.WriteString("DELETE WHERE { GRAPH " + m + " { " + v + " <" + kNS + "labels> ?x } } ;\n")
	u.WriteString("DELETE WHERE { GRAPH " + m + " { " + g + " <" + kNS + "hash> ?x } } ;\n")
	u.WriteString("INSERT DATA { GRAPH " + m + " { " + v + " <" + kNS + "labels> " + strconv.Quote(digest) + " .\n" +
		g + " <" + kNS + "hash> " + strconv.Quote(core.HashBytes(NTriples(labels))) + " . } }")
	return d.update(ctx, []byte(u.String()))
}
