package oxigraph

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"sort"
)

// The store's epoch: a random value in urn:kton:index that every emptying of the store (`cockpit index
// rebuild`, a schema wipe) replaces in the same update that empties it. A query reads it before it reads any
// registry in, and what says "this is current" (a registry's position, a view's mark) is written only while
// the epoch is still the one it read: an update conditional on it, which the engine applies whole. A rebuild
// that lands in the middle of a read or a build (cockpit-runtime on ai1, 02.12.: an index rebuild while lanes
// asked left registries current with nothing held, and views a fifth full) then leaves no position and no
// mark behind; the registry is read again in full and the view built again whole. A rebuild takes no lock any
// query takes, so it never waits for one and no query waits for it. A query's answer stands only while the epoch
// its view was found or built in still stands after it (free.go, FreeIn): a query a rebuild emptied the store under
// is asked again, or refused, never answered from what the rebuild left.

const epochPred = kNS + "epoch"

// errEpochMoved is a build the store was emptied under: it is done again from the start.
var errEpochMoved = errors.New("the index was emptied while this query read it")

// newEpoch is the update that gives an emptied store its epoch, to send in the same request as the emptying.
func newEpoch() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return fmt.Sprintf("INSERT DATA { GRAPH <%s> { <%s> <%s> %q } }", indexGraph, indexGraph, epochPred, hex.EncodeToString(b))
}

// epoch reads the store's epoch. A store written before there was one gets one, unless another process
// gave it one meanwhile; were two given at once, both stand until the next emptying, and either is current.
func (d *Daemon) epoch(ctx context.Context) (string, error) {
	read := func() ([]string, error) {
		rows, err := d.selectCSV(ctx, url.Values{"query": {fmt.Sprintf(`SELECT ?e WHERE { GRAPH <%s> { <%s> <%s> ?e } }`, indexGraph, indexGraph, epochPred)}})
		if err != nil {
			return nil, err
		}
		var out []string
		for _, r := range rows {
			out = append(out, r["e"])
		}
		sort.Strings(out)
		return out, nil
	}
	es, err := read()
	if err != nil || len(es) > 0 {
		if len(es) == 0 {
			return "", err
		}
		return es[0], nil
	}
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	if _, err := d.request(ctx, "/update", "", "update", fmt.Sprintf(`INSERT { GRAPH <%[1]s> { <%[1]s> <%[2]s> %[3]q } } WHERE { FILTER NOT EXISTS { GRAPH <%[1]s> { <%[1]s> <%[2]s> ?e } } }`,
		indexGraph, epochPred, hex.EncodeToString(b))); err != nil {
		return "", err
	}
	if es, err = read(); err != nil || len(es) == 0 {
		return "", fmt.Errorf("reading the index's epoch: %w", err)
	}
	return es[0], nil
}

// whileEpoch writes the triples (N-Triples, in graph g) only while the store's epoch is e: an INSERT DATA
// when e is "" (no epoch to keep: a test's view), else an INSERT conditional on it.
func whileEpoch(e, g, triples string) string {
	if e == "" {
		return "INSERT DATA { GRAPH <" + g + "> { " + triples + " } }"
	}
	return fmt.Sprintf("INSERT { GRAPH <%s> { %s } } WHERE { GRAPH <%s> { <%s> <%s> %q } }", g, triples, indexGraph, indexGraph, epochPred, e)
}

// sameEpoch is nil while the store's epoch is still e, and errEpochMoved once it was emptied since.
func (d *Daemon) sameEpoch(ctx context.Context, e string) error {
	rows, err := d.selectCSV(ctx, url.Values{"query": {fmt.Sprintf(`SELECT ?e WHERE { GRAPH <%s> { <%s> <%s> %q } BIND(1 AS ?e) }`, indexGraph, indexGraph, epochPred, e)}})
	if err != nil {
		return err
	}
	if len(rows) == 0 {
		return errEpochMoved
	}
	return nil
}
