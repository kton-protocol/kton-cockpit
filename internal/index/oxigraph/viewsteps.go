package oxigraph

// viewsteps.go writes the first build of a view in bounded steps (cockpit-runtime 5796f463, ai1 08.12.). A whole
// build put the view in place in one update: the records copied into the view's records graph, the scope graphs
// moved from staging, and each added to the union of the claims. The store holds a transaction in memory until it
// commits, so that update needed several times the view's size at once: for a registry of 63,769 records more than
// a 1g or a 2g daemon has. It was killed there each time, and nothing of the build stayed (a build leaves no mark
// until it is whole), so every query after built the view again from the start and was killed at the same point,
// with the same 1.47 GB of write-ahead log, whatever had been read into the store before.
//
// A view with no mark is read by no query: a query reads a view only through its mark (keptDataset) or as the build
// that wrote it, and a build of a slot holds its lock. So the first build of a view, or one after a build killed
// before its mark, writes its large graphs directly in steps of at most applyStepRecords record graphs or
// applyStepBytes of quads each, flushing between them when the log grows too large for the daemon (flush.go,
// flushBetweenSteps):
//
//   - the records graph, copied from the record graphs a chunk at a time;
//   - each scope graph it projects, with its side graph, under the name it gets (urn:kton:sg:…), and the same quads
//     into the union of the claims, which the old update added from the scope graphs;
//   - the chain graph.
//
// The update that marks the view then holds only what is small: the reader graph, registrations, an adopted
// graph's addition to the union, and the mark. A scope graph written before the mark lists it must not be swept
// as one nobody lists (shared.go, sweepShared): it is listed first, in a staging graph of the slot
// (urn:kton:view:<slot>:staging:…:lists), before any of it is written, and that listing goes in the update that
// marks the view. A build killed in between leaves the listing, which the next build of the slot drops with its
// other staging (sweepStaging), after which the sweep collects the graphs; it leaves the records, union and chain
// graphs partly written, which the next first build empties, in steps, before it writes them again.
//
// A build over a view that has a mark (a predecessor no patch could follow) still writes in one update, since a
// query may read the view while it is built; such a build of a very large view is not bounded yet.

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync/atomic"
)

// boundedFirstBuild writes a first build in steps; a test turns it off for the one-update build to compare with.
var boundedFirstBuild = true

// viewSteps counts the updates and graph-store requests first builds wrote their graphs in, for a test.
var viewSteps atomic.Int64

// unmarked reports whether slot's view has no mark at all: no query reads any of its graphs.
func (d *Daemon) unmarked(ctx context.Context, slot string) (bool, error) {
	n, err := d.count(ctx, fmt.Sprintf(`SELECT (COUNT(*) AS ?n) WHERE { { SELECT * WHERE { GRAPH <%s> { ?s ?p ?o } } LIMIT 1 } }`, markIRI(slot)))
	return n == 0, err
}

// nonEmpty reports whether graph g holds a triple.
func (d *Daemon) nonEmpty(ctx context.Context, g string) (bool, error) {
	n, err := d.count(ctx, fmt.Sprintf(`SELECT (COUNT(*) AS ?n) WHERE { { SELECT * WHERE { GRAPH <%s> { ?s ?p ?o } } LIMIT 1 } }`, g))
	return n > 0, err
}

// firstBuildInSteps writes the large graphs of slot's first build in bounded steps (see above): the records graph
// from def, each scope graph the build projects (built, side) and the union of the claims from them, and the chain
// graph. lists is the staging graph that lists the scope graphs until the mark does ("" when there are none), for
// the caller to drop in the update that marks the view; written are the graphs written, for the caller to empty
// when the build fails before its mark.
func (d *Daemon) firstBuildInSteps(ctx context.Context, slot string, def []string, plans map[string]*scopePlan, built, side map[string][]Quad, chain []Quad, staging func() string) (lists string, written []string, err error) {
	v, c, ch := viewIRI(slot), claimsIRI(slot), chainIRI(slot)
	scopes := slices.Sorted(maps.Keys(plans))
	// The listing first, before any of the scope graphs it names is there.
	var lb strings.Builder
	for _, s := range scopes {
		if p := plans[s]; p.action == planBuild {
			fmt.Fprintf(&lb, "<%s> <%s> <%s> .\n", p.graph, listsP, scopeIRI(s))
		}
	}
	if lb.Len() > 0 {
		lists = staging() + ":lists"
		if _, err := d.request(ctx, "/update", "", "update", "INSERT DATA { GRAPH <"+lists+"> { "+lb.String()+" } }"); err != nil {
			return "", nil, err
		}
	}
	// What a build killed before its mark wrote.
	for _, g := range []string{v, c, ch} {
		written = append(written, g)
		full, err := d.nonEmpty(ctx, g)
		if err != nil {
			return lists, written, err
		}
		if full {
			if err := d.dropChunked(ctx, g); err != nil {
				return lists, written, err
			}
		}
	}
	for lo := 0; lo < len(def); lo += applyStepRecords {
		part := def[lo:min(lo+applyStepRecords, len(def))]
		if _, err := d.request(ctx, "/update", "", "update", "INSERT { GRAPH <"+v+"> { ?s ?p ?o } } WHERE { VALUES ?g {"+iriValues(part)+" } GRAPH ?g { ?s ?p ?o } }"); err != nil {
			return lists, written, fmt.Errorf("writing the view's records: %w", err)
		}
		viewSteps.Add(1)
		d.flushBetweenSteps(ctx)
	}
	for _, s := range scopes {
		p := plans[s]
		if p.action != planBuild {
			continue
		}
		written = append(written, p.graph, sideIRI(p.graph))
		for _, w := range []struct {
			g  string
			qs []Quad
		}{{p.graph, built[s]}, {c, built[s]}, {sideIRI(p.graph), side[s]}, {c, side[s]}} {
			if err := d.stageSteps(ctx, w.g, w.qs); err != nil {
				return lists, written, fmt.Errorf("writing %s: %w", w.g, err)
			}
		}
	}
	if err := d.stageSteps(ctx, ch, chain); err != nil {
		return lists, written, fmt.Errorf("writing %s: %w", ch, err)
	}
	return lists, written, nil
}

// stageSteps appends qs to graph g in requests of about applyStepBytes, flushing between them when the log grows
// too large for the daemon.
func (d *Daemon) stageSteps(ctx context.Context, g string, qs []Quad) error {
	return d.stageIn(ctx, g, qs, int(applyStepBytes), func() {
		viewSteps.Add(1)
		d.flushBetweenSteps(ctx)
	})
}
