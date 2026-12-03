package oxigraph

// join.go is ADR-025 D3: when a reader's inputs grow by a registry or a trusted key, its new view (a new
// slot: the slot names the registries and the keys) is its predecessor's view plus a delta, not a full build.
// The predecessor is the view the same repository root reads through now (superseded.go's urn:kton:current).
//
// The new slot is seeded from the predecessor inside the store: each of the predecessor's own graphs (records,
// union, chain, reader graph) is copied under the new slot's name in one update, and its mark with the subjects
// that name them renamed. The shared scope graphs are not copied: the seeded mark lists the same ones (ADR-025 D2,
// D3.1 "with D2, nothing is seeded" but the reader's own graphs, which have no identity to adopt). The seed carries
// the predecessor's mark, so until the patch that follows it the new slot is the predecessor's view under
// another name: its key is the predecessor's, which no query of the new slot asks for. patchView then
// brings it up to the new inputs by ADR-022's delta, which reads a registry the mark does not name from 0
// and every attestation by a key the mark does not trust, and writes the new key last.
//
// The predecessor is held against a drop while it is copied (holdView). It stays for any other root that
// reads through it; for this root it becomes superseded once the query on the new view has noted that view
// as current, and done drops it after the answer (superseded.go): never before the patched view is current.
//
// What still forces a full build (D3.2) is what joinDelta refuses: no predecessor, another template
// fingerprint or viewVersion, a key or a registry that left (a swap, which adds one and removes another in
// the same change, included), a source renamed or reordered, a registry whose generation moved.

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/kton-protocol/kton-cockpit/internal/binaries"
)

// joinSeeds counts the views seeded from a predecessor, for a test that a join took that path.
var joinSeeds atomic.Int64

// beforeSeedCopy runs between reading the predecessor's kept file and copying it, for a test.
var beforeSeedCopy func(pred string)

// afterSeed runs once a slot is seeded and before its patch, for a test (a rebuild landing in between).
var afterSeed func(slot string)

// trustsLine is the trusted key ids a view is built under, sorted, as its mark keeps them.
func trustsLine(ids map[string]bool) string { return strings.Join(slices.Sorted(maps.Keys(ids)), " ") }

// inputsLine is the inputs a view is built from, in the order they are joined, as its mark keeps them:
// each input's name and its two registries. A predecessor's inputs must be these with some left out.
func inputsLine(inputs []binaries.Input) string {
	rows := make([][3]string, 0, len(inputs))
	for _, in := range inputs {
		rows = append(rows, [3]string{in.Name, regIRI(in.PlanktonDir), regIRI(in.NektonDir)})
	}
	b, _ := json.Marshal(rows)
	return string(b)
}

// joinDelta tells whether a view marked m can be brought to in by a patch, and which trusted keys in has
// that m does not (ADR-025 D3.1). It refuses (D3.2) another fingerprint, a key or a registry that left, an
// input renamed or moved in the order, and a registry that lost records or went back.
func joinDelta(m viewMark, in patchIn) (newKeys []string, ok bool) {
	if m.key == "" || m.fingerprint == "" || m.fingerprint != in.built.fingerprint {
		return nil, false
	}
	// A view marked before ADR-025 D3 names neither its keys nor its inputs: it is patched only from its own
	// slot, whose registries and keys are the slot's.
	legacy := m.inputs == ""
	wasRegs := map[string]bool{}
	if !legacy {
		now := map[string]bool{}
		for _, k := range strings.Fields(in.built.trusts) {
			now[k] = true
		}
		had := map[string]bool{}
		for _, k := range strings.Fields(m.trusts) {
			if !now[k] {
				return nil, false // a key left trust
			}
			had[k] = true
		}
		for _, k := range strings.Fields(in.built.trusts) {
			if !had[k] {
				newKeys = append(newKeys, k)
			}
		}
		var was, is [][3]string
		if json.Unmarshal([]byte(m.inputs), &was) != nil || json.Unmarshal([]byte(in.built.inputs), &is) != nil {
			return nil, false
		}
		kept := map[string]bool{}
		for _, r := range was {
			kept[r[2]] = true
			wasRegs[r[1]], wasRegs[r[2]] = true, true
		}
		var still [][3]string
		for _, r := range is {
			if kept[r[2]] {
				still = append(still, r)
			}
		}
		// Every input the view was built from is still there, under the same name and in the same order:
		// otherwise a source left, or the scopes' nk:source lists would need another order.
		if !slices.Equal(was, still) {
			return nil, false
		}
	}
	regs := map[string]bool{}
	for _, r := range in.regs {
		regs[r] = true
		at, hasAt := m.builtAt[r]
		gen, hasGen := m.builtGen[r]
		if !hasAt && !hasGen && !legacy && !wasRegs[r] {
			continue // a registry that joined: read from 0
		}
		if !hasAt || !hasGen || gen != in.built.generation[r] || at > in.built.arrivals[r] {
			return nil, false
		}
	}
	// Redundant for a view that names its inputs (the was/still comparison above refuses a registry that left),
	// kept for one marked before ADR-025 D3, which names only its builtAt (kton-review N2 on #336).
	for r := range m.builtAt {
		if !regs[r] {
			return nil, false // a registry left
		}
	}
	return newKeys, true
}

// currentView is the slot root reads through now, as noteCurrent noted it; "" when none is known.
func (d *Daemon) currentView(ctx context.Context, root string) (string, error) {
	if d.Dir == "" || root == "" {
		return "", nil
	}
	rows, err := d.selectCSV(ctx, mapForm(fmt.Sprintf(`SELECT ?v WHERE { GRAPH <%s> { <%s> <%scurrent> ?v } }`, indexGraph, readerIRI(root), kNS)))
	if err != nil {
		return "", err
	}
	for _, row := range rows {
		if s, ok := strings.CutPrefix(row["v"], kNS+"view:"); ok && iriOK(s) {
			return s, nil
		}
	}
	return "", nil
}

// seedFromPredecessor copies the view in.root reads through now into in.slot, when a patch can bring it to
// in (joinDelta). It reports whether it did; the caller holds in.slot's lock, and in.slot has no view.
func (d *Daemon) seedFromPredecessor(ctx context.Context, in patchIn) (bool, error) {
	pred, err := d.currentView(ctx, in.root)
	if err != nil || pred == "" || pred == in.slot {
		return false, err
	}
	release, err := d.holdView(pred)
	if err != nil {
		return false, err
	}
	defer release()
	pm, err := d.readMark(ctx, pred)
	if err != nil {
		return false, err
	}
	if pm.inputs == "" {
		return false, nil
	}
	if _, ok := joinDelta(pm, in); !ok {
		return false, nil
	}
	// The predecessor may be patched by another root between here and the copy below (this holds its readers'
	// lock, not its build lock, which a root moving the other way could hold while waiting for in.slot's). The
	// copy is one update, so it takes the predecessor's graphs and mark as one state, while kept is the file read
	// here: a patch in between leaves the seeded mark's key other than kept.Key, and patchView's
	// `kept.Key != mark.key` check then builds the view whole. That check is what makes this race safe; it
	// must stay (kton-review N1 on #336, TestOxigraph_APredecessorPatchedDuringTheSeedIsBuiltWhole).
	kept, ok := d.readKept(pred)
	if !ok || kept.Key != pm.key {
		return false, nil
	}
	if beforeSeedCopy != nil {
		beforeSeedCopy(pred)
	}
	from, to := viewIRI(pred), viewIRI(in.slot)
	// The graphs of the predecessor and those a seed of the new slot left, in one pass over the store's graph
	// names, not one each.
	graphsOf := func(a, b string) (as, bs []string, err error) {
		rows, err := d.selectCSV(ctx, mapForm(fmt.Sprintf(`SELECT DISTINCT ?g WHERE { GRAPH ?g { } FILTER(STRSTARTS(STR(?g), "%s:") || STRSTARTS(STR(?g), "%s:")) }`, a, b)))
		if err != nil {
			return nil, nil, err
		}
		for _, r := range rows {
			switch g := r["g"]; {
			case !iriOK(g):
			case strings.HasPrefix(g, a+":"):
				as = append(as, g)
			case strings.HasPrefix(g, b+":"):
				bs = append(bs, g)
			}
		}
		slices.Sort(as)
		slices.Sort(bs)
		return as, bs, nil
	}
	// The seed lists the predecessor's shared scope graphs (ADR-025 D2): from the copy on, the predecessor sees
	// them listed elsewhere and patches them only on a copy. Their identity locks are held across the copy, so a
	// patch of the predecessor that found them listed by nobody has written its own mark before the copy reads it
	// (the kept-key check below then builds the new view whole), or finds this one's listing after it.
	listed, err := d.readListings(ctx, pred)
	if err != nil {
		return false, err
	}
	var ids []string
	for _, l := range listed {
		ids = append(ids, l.identity)
	}
	unlockIDs, err := d.lockIdentities(ids)
	if err != nil {
		return false, err
	}
	defer unlockIDs()
	old, leftover, err := graphsOf(from, to)
	if err != nil {
		return false, err
	}
	rename := func(g string) string { return to + strings.TrimPrefix(g, from) }
	// A subject that names a graph of the predecessor names the same graph of the new slot.
	renamed := fmt.Sprintf(`BIND(IF(isIRI(?s) && STRSTARTS(STR(?s), "%[1]s"), IRI(CONCAT("%[2]s", STRAFTER(STR(?s), "%[1]s"))), ?s) AS ?t)`, from, to)
	var u strings.Builder
	for _, g := range leftover {
		u.WriteString("DROP SILENT GRAPH <" + g + "> ;\n")
	}
	u.WriteString("DROP SILENT GRAPH <" + to + "> ;\nDROP SILENT GRAPH <" + markIRI(in.slot) + "> ;\n")
	u.WriteString("ADD SILENT <" + from + "> TO <" + to + "> ;\n")
	readerWas, err := d.readerGraph(ctx, pred)
	if err != nil {
		return false, err
	}
	for _, g := range old {
		// Of the predecessor's reader graph only the generation its mark names (an older one waits to be emptied).
		if strings.Contains(g, ":staging:") || (strings.HasPrefix(g, labelsIRI(pred)+":") && g != readerWas) {
			continue
		}
		u.WriteString("ADD SILENT <" + g + "> TO <" + rename(g) + "> ;\n")
	}
	// The mark is copied only while the store is the one this build read (epoch.go): over a store emptied since,
	// the seeded slot stays without a mark, is no predecessor's copy, and is built whole. The patch writes its
	// own mark under the same epoch (in.built.epoch), so a rebuild between the seed and the patch's mark leaves
	// no slot marked under a dead epoch either way.
	// An object that names a graph of the predecessor (its reader graph's generation) is renamed too.
	renamedO := fmt.Sprintf(`BIND(IF(isIRI(?o) && STRSTARTS(STR(?o), "%[1]s"), IRI(CONCAT("%[2]s", STRAFTER(STR(?o), "%[1]s"))), ?o) AS ?w)`, from, to)
	fmt.Fprintf(&u, "INSERT { GRAPH <%[1]s> { ?t ?p ?w } } WHERE { %[4]sGRAPH <%[2]s> { ?s ?p ?o } %[3]s %[5]s }", markIRI(in.slot), markIRI(pred), renamed, epochPattern(in.built.epoch), renamedO)
	if err := d.update(ctx, []byte(u.String())); err != nil {
		return false, err
	}
	b, _ := json.Marshal(kept)
	tmp := filepath.Join(d.datasetDir(), in.slot+".seed.tmp")
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return false, err
	}
	if err := os.Rename(tmp, filepath.Join(d.datasetDir(), in.slot+".json")); err != nil {
		return false, err
	}
	joinSeeds.Add(1)
	if afterSeed != nil {
		afterSeed(in.slot)
	}
	return true, nil
}

// epochPattern is the graph pattern that holds while the store's epoch is e, "" for no epoch (a test's view).
func epochPattern(e string) string {
	if e == "" {
		return ""
	}
	return fmt.Sprintf("GRAPH <%s> { <%s> <%s> %q } ", indexGraph, indexGraph, epochPred, e)
}
