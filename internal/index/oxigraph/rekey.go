package oxigraph

import (
	"context"
	"path/filepath"
	"strconv"
	"sync/atomic"

	"github.com/kton-protocol/kton-cockpit/internal/flock"
)

// A view built while a registry's Stat read Racy is marked with a key of its own (datasetKey), which no later
// query's key matches: a Racy Stat may stay equal across a write in the same ctime tick, so a key it gives is
// never compared. The next query, its Stat settled, then misses the kept view though nothing moved.
//
// What it finds instead is decided by the registries, not by a Stat: every registry whose Stat the index did not
// keep (one read Racy is not kept, apply) is read through its full position, Held included, and a record that
// arrived since the view was built moves the registry's counter past the number the view's mark was built at.
// When no registry brought anything for this query, every counter stands where the mark says, and the view was
// built for the same keys, inputs and templates, the view is what a patch would make it: the query takes it under
// its own key (rekeyView) instead of patching it. A write the Racy Stat could not show is read by then and moves
// a counter, so the view is patched or built as before.

// rekeys counts the views taken under another key without a build, for a test.
var rekeys atomic.Int64

// rekeyView marks slot's view with in.key when it is current for in as it stands (see above); unchanged says
// that no registry brought anything for this query. ok is false when the view needs a patch or a build.
func (d *Daemon) rekeyView(ctx context.Context, in patchIn, unchanged bool) (ds *prepared, ok bool, err error) {
	if !unchanged || d.Dir == "" || in.key == "" {
		return nil, false, nil
	}
	slot := in.slot
	if _, have := d.readKept(slot); !have {
		return nil, false, nil // nothing kept for the slot: no view to take
	}
	unlock, err := flock.Lock(filepath.Join(d.datasetDir(), slot+".lock"))
	if err != nil {
		return nil, false, err
	}
	defer unlock()
	mark, err := d.readMark(ctx, slot)
	if err != nil {
		return nil, false, err
	}
	if mark.key == "" || mark.key == in.key || mark.defHash == "" || mark.inputs == "" ||
		mark.fingerprint != in.built.fingerprint || mark.trusts != in.built.trusts || mark.inputs != in.built.inputs ||
		len(mark.builtAt) != len(in.regs) || len(mark.builtGen) != len(in.regs) {
		return nil, false, nil
	}
	for _, r := range in.regs {
		at, hasAt := mark.builtAt[r]
		gen, hasGen := mark.builtGen[r]
		if !hasAt || !hasGen || at != in.built.arrivals[r] || gen != in.built.generation[r] {
			return nil, false, nil
		}
	}
	k, have := d.readKept(slot)
	if !have || k.Key != mark.key {
		return nil, false, nil
	}
	// The key replaced only where it is still the one read, and only while the store is the one this query read
	// (epoch.go): otherwise nothing changes, and the query patches or builds.
	m, v := "<"+markIRI(slot)+">", "<"+viewIRI(slot)+">"
	where := "GRAPH " + m + " { " + v + " <" + kNS + "key> " + strconv.Quote(mark.key) + " }"
	if in.built.epoch != "" {
		where += " GRAPH <" + indexGraph + "> { <" + indexGraph + "> <" + epochPred + "> " + strconv.Quote(in.built.epoch) + " }"
	}
	u := "DELETE { GRAPH " + m + " { " + v + " <" + kNS + "key> " + strconv.Quote(mark.key) + " } } INSERT { GRAPH " + m + " { " +
		v + " <" + kNS + "key> " + strconv.Quote(in.key) + " } } WHERE { " + where + " }"
	if err := d.update(ctx, []byte(u)); err != nil {
		return nil, false, err
	}
	if _, _, marked := d.viewLabels(ctx, slot, in.key); !marked {
		return nil, false, nil
	}
	d.keepDataset(slot, in.key, &prepared{named: k.Named, scopes: k.Scopes, graphs: k.Graphs, registries: k.Registries})
	ds, labels, ok := d.keptDataset(ctx, slot, in.key)
	if !ok {
		return nil, false, nil
	}
	// A rename or a changed tier is one small update of the label graph, as for a kept view (ADR-025 D1).
	if labels != in.built.labels {
		if err := d.relabel(ctx, slot, in.vc); err != nil {
			return nil, false, err
		}
	}
	rekeys.Add(1)
	return ds, true, nil
}
