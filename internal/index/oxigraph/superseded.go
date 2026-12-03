package oxigraph

// superseded.go drops a view as soon as no repository reads through it any more (MH, 02.12., optimisation 7).
// The index is a cache (PRINCIPLES.md, principle 6): a view dropped too early is built again by the next
// query that wants it, from the same records, and answers the same.
//
// A view (a slot) belongs to the repositories whose queries read through it. Every query notes, besides its
// read notes (registries.go), which view its repository reads through now, one node per repository root in
// urn:kton:index:
//
//	<urn:kton:reader:<h>> urn:kton:root "<root>" ; urn:kton:current <urn:kton:view:<slot>> .
//
// It is replaced when the root's view changes: its federation or its trust changed, or a source joined or
// left. A view is superseded when
//   - it carries read notes (a view without one is left to evict.go's unreadSince), and
//   - no root's current view is it, and
//   - every root that noted reading it has gone on to another: its current view is another one, or, for a
//     root that read before current views were noted, it read another view in a later minute than this.
//
// A superseded view goes right after the query that moved its last root on, and `cockpit index sweep` drops
// every superseded view whatever its age. Both drop it through dropView, which takes the view's readers'
// lock exclusively, and only when no query holds it: a query holds its view's lock shared from before it
// asks whether the view is kept until its answer is read (prepare, Free). Under that lock the view is asked
// again whether it is superseded, so a root that came to read through it meanwhile keeps it.
//
// A pinned query run (ADR-020) never reads a view of this index: it builds its dataset fresh in a container
// of its own, from the manifest's pins. Nothing it pins is here.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"

	"github.com/kton-protocol/kton-cockpit/internal/flock"
)

// dropSuperseded is off only in a measurement of what the store held before superseded views went.
var dropSuperseded = true

// supersededDrops counts the views dropped as superseded right after a query, for a test.
var supersededDrops atomic.Int64

func readerIRI(root string) string {
	h := sha256.Sum256([]byte(root))
	return kNS + "reader:" + hex.EncodeToString(h[:12])
}

// readersLock is the lock a query holds shared on the view it reads, and a drop exclusively. A drop removes it
// while holding it (dropView), and so does the sweep for a view that is gone: a query that waited on the removed
// file lets it go and takes the one at the path (flock), so it never holds a lock no drop sees.
func (d *Daemon) readersLock(slot string) string {
	return filepath.Join(d.Dir, "readers", slot+".lock")
}

// holdView holds slot's view against a drop until the returned function is called.
func (d *Daemon) holdView(slot string) (func(), error) {
	if d.Dir == "" {
		return func() {}, nil
	}
	return flock.Shared(d.readersLock(slot))
}

// done ends a query on ds: its view is let go, and the view its repository read through before, when this
// query moved it to another, is dropped if it is superseded. A drop that cannot happen now waits for the
// next query that moves a root, or for the next sweep; it never fails the query.
func (d *Daemon) done(ctx context.Context, ds *prepared) {
	if ds == nil {
		return
	}
	if ds.release != nil {
		ds.release()
		ds.release = nil
	}
	// The graphs this query's build let go are emptied now that it reads nothing, unless another query still does.
	if ds.pending && ctx.Err() == nil {
		d.dropPending(ctx, "")
		ds.pending = false
	}
	if ds.superseded == "" || ctx.Err() != nil || !dropSuperseded {
		return
	}
	if _, ok, err := d.dropView(ctx, ds.superseded, d.isSuperseded); err == nil && ok {
		supersededDrops.Add(1)
	}
	ds.superseded = ""
}

// noteCurrent notes slot as the view root reads through now and returns the one it read through before, ""
// when that was the same or is not known. It writes only when the root's marker names another view, so a
// warm query writes nothing.
func (d *Daemon) noteCurrent(ctx context.Context, slot, root string) (string, error) {
	if d.Dir == "" || root == "" || !iriOK(slot) {
		return "", nil
	}
	h := sha256.Sum256([]byte(root))
	marker := filepath.Join(d.datasetDir(), "readfor", "current-"+hex.EncodeToString(h[:8]))
	was, _ := os.ReadFile(marker)
	if string(was) == slot {
		return "", nil
	}
	r := readerIRI(root)
	rows, err := d.selectCSV(ctx, mapForm(fmt.Sprintf(`SELECT ?v WHERE { GRAPH <%s> { <%s> <%scurrent> ?v } }`, indexGraph, r, kNS)))
	if err != nil {
		return "", err
	}
	prev := string(was) // the store's, when it has one; the marker's when its node went with a dropped view
	for _, row := range rows {
		if s, ok := strings.CutPrefix(row["v"], kNS+"view:"); ok {
			prev = s
		}
	}
	u := fmt.Sprintf(`DELETE WHERE { GRAPH <%[1]s> { <%[2]s> ?p ?o } } ;
INSERT DATA { GRAPH <%[1]s> { <%[2]s> <%[3]sroot> %[4]s . <%[2]s> <%[3]scurrent> <%[5]s> } }`, indexGraph, r, kNS, nqLit(root), viewIRI(slot))
	if err := d.updateSweep(ctx, u); err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(marker), 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(marker, []byte(slot), 0o644); err != nil {
		return "", err
	}
	if prev == slot || !iriOK(prev) {
		return "", nil
	}
	return prev, nil
}

// supersededViews are the slots whose views are superseded (see the top of this file).
func (d *Daemon) supersededViews(ctx context.Context) (map[string]bool, error) {
	rows, err := d.selectCSV(ctx, mapForm(fmt.Sprintf(`SELECT ?root ?v WHERE { GRAPH <%[1]s> { ?r <%[2]scurrent> ?v ; <%[2]sroot> ?root } }`, indexGraph, kNS)))
	if err != nil {
		return nil, err
	}
	current := map[string]string{} // root -> its view
	isCurrent := map[string]bool{}
	for _, r := range rows {
		current[r["root"]] = r["v"]
		isCurrent[r["v"]] = true
	}
	if rows, err = d.selectCSV(ctx, mapForm(fmt.Sprintf(`SELECT ?v ?root ?at WHERE { GRAPH <%[1]s> { ?v <%[2]sreadFor> ?n . ?n <%[2]sroot> ?root ; <%[2]slastRead> ?at FILTER(STRSTARTS(STR(?v), "%[2]sview:")) } }`, indexGraph, kNS))); err != nil {
		return nil, err
	}
	// The minute each root last read each view; the format is fixed-width, so strings order as times.
	read := map[string]map[string]string{} // view -> root -> minute
	latest := map[string]string{}          // root -> the latest minute it read any view
	for _, r := range rows {
		if read[r["v"]] == nil {
			read[r["v"]] = map[string]string{}
		}
		if r["at"] > read[r["v"]][r["root"]] {
			read[r["v"]][r["root"]] = r["at"]
		}
		if r["at"] > latest[r["root"]] {
			latest[r["root"]] = r["at"]
		}
	}
	out := map[string]bool{}
	for v, roots := range read {
		slot, ok := strings.CutPrefix(v, kNS+"view:")
		if !ok || !iriOK(slot) || isCurrent[v] {
			continue
		}
		gone := true
		for root, at := range roots {
			if _, ok := current[root]; ok {
				continue // its current view is another: isCurrent[v] is false
			}
			if latest[root] <= at { // it read nothing later; this may be its view still
				gone = false
				break
			}
		}
		if gone {
			out[slot] = true
		}
	}
	return out, nil
}

// isSuperseded asks whether slot's view is superseded now.
func (d *Daemon) isSuperseded(ctx context.Context, slot string) (bool, error) {
	s, err := d.supersededViews(ctx)
	return s[slot], err
}
