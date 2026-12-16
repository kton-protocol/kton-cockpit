package oxigraph

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"sync/atomic"

	nregistry "kton.dev/nekton/registry"
	"kton.dev/plankton/core"
)

// lines.go: what a moved nekton registry costs when it has no numbering (a federation source pulled through git:
// git brings objects, never .seq). Such a registry is read from 0 on every move, and its kernel opens and admits
// every claim (OpenUnion), which is its verification and stays. What the cockpit did on top was project every
// record again (nanopub.Record, and nanopub.Attribution's signature checks under every key) and parse every
// envelope for its chain, only for unwritten to throw away all but what the move brought.
//
// The index now keeps, per nekton registry, the lines its reads took in: the kernel's EnvelopeKey of every record
// Records returned (core.EnvelopeKey, a hash of the whole envelope, signatures included), in urn:kton:index as
//
//	<urn:kton:lines:<registry id>> urn:kton:line "<envelope key>" .
//
// and <registry> urn:kton:lined "1" while that list is every line the registry's last read took in. A read from 0
// of a lined registry then projects only the lines the list lacks: a new claim, or a claim's co-signature (a line
// of its own with a new signature set, so a new key). Every other line is one a read took in already; its record
// and its attribution under the keys of that read are in the store with exactly these quads (both are functions of
// the envelope and the key), and a key added since is attributed over those lines alone (keyjoin.go). What it
// writes is what a projection of every line writes: the same records, attribution graphs, chain links, kernel
// lists and attestation digests (TestOxigraph_AMovedSourceProjectsOnlyItsNewLines holds the two against each other).
//
// A line the list has and the registry no longer returns is a departure (a reset checkout, a rewritten file): that
// read projects every line, as before, and forgets what left (forgetDeparted). The list is the index's bookkeeping,
// derived from the registry and deleted with it; nothing is decided from it but which lines to project again.

const (
	lineP = kNS + "line"
	// linedP marks a registry whose line list is complete (see above).
	linedP = kNS + "lined"
)

func linesIRI(reg string) string { return kNS + "lines:" + strings.TrimPrefix(reg, kNS+"reg:") }

// lineKeys are the kernel's keys of recs' envelopes, in order.
func lineKeys(recs []nregistry.Record) []string {
	out := make([]string, len(recs))
	for i, rec := range recs {
		out[i] = core.EnvelopeKey(rec.Envelope)
	}
	return out
}

// lines is the line list of reg as the index holds it.
func (d *Daemon) lines(ctx context.Context, reg string) (map[string]bool, error) {
	rows, err := d.selectCSV(ctx, url.Values{"query": {fmt.Sprintf(`SELECT ?l WHERE { GRAPH <%s> { <%s> <%s> ?l } }`, indexGraph, linesIRI(reg), lineP)}})
	if err != nil {
		return nil, err
	}
	out := make(map[string]bool, len(rows))
	for _, r := range rows {
		out[r["l"]] = true
	}
	return out, nil
}

// lineReads counts the reads from 0 that projected only the lines their registry's list lacked, lineFallbacks those
// of a lined registry that found a listed line gone and projected every line, and projectedLines the lines apply
// projected, for a test.
var lineReads, lineFallbacks, projectedLines atomic.Int64

// projectEveryLine makes apply project every line of a read from 0, as before lines.go, for a test that measures
// both.
var projectEveryLine bool
