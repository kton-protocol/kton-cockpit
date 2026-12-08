package oxigraph

// assemble.go builds a reader's assembly whole (ADR-025 D2.3 with no predecessor to patch): every scope with a
// claim node in the reader's view gets its identity; a graph registered under it is adopted (after the signer
// check, D2.4), a graph the reader lists under it already is kept, and only the other scopes are projected here,
// each alone with the claims that replace into it. The reader's own graphs (records, union, chain, reader graph)
// and its mark are then written in one update, as a whole build of a view always was.

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"kton.dev/plankton/core"
	kv "kton.dev/plankton/vocab"

	"github.com/kton-protocol/kton-cockpit/internal/flock"
)

// What a scope's plan does in an assembly.
const (
	planNone    = iota // not decided yet
	planKeep           // listed already under this identity
	planAdopt          // another reader's graph, registered under the identity
	planInPlace        // derived from the reader's own graph, which no other mark lists
	planCopy           // derived from the reader's graph on a copy: another mark lists it
	planBuild          // projected here, with no predecessor
)

// scopePlan is what an assembly does for one scope.
type scopePlan struct {
	scope    string
	old      listing // what the mark lists now; graph "" for none
	identity string
	public   string
	private  bool
	action   int
	graph    string // the graph listed after
	// What a derive or a build writes: the scope graph's edit (a build's content is all insertion), and what its
	// claims assert about something else, for the side graph.
	edit *graphEdit
	side map[string]Quad
}

func (p *scopePlan) listing() listing {
	return listing{graph: p.graph, identity: p.identity, public: p.public, private: p.private}
}

// buildWhole writes slot's assembly whole. def and named are the dataset of in's registries under its keys, ci
// their chains, sources the inputs that hold each seed.
func (d *Daemon) buildWhole(ctx context.Context, in patchIn, def, named []string, ci *chainInfo, sources map[string][]string, building *buildMarker) (_ *prepared, err error) {
	slot, key := in.slot, in.key
	if d.Dir != "" {
		if err := os.MkdirAll(d.datasetDir(), 0o755); err != nil {
			return nil, err
		}
		unlock, err := flock.Lock(filepath.Join(d.datasetDir(), slot+".lock"))
		if err != nil {
			return nil, err
		}
		defer unlock()
		if ds, labels, ok := d.keptDataset(ctx, slot, key); ok {
			// Another builder made it meanwhile, perhaps under other names (ADR-025 D1).
			if labels != in.built.labels {
				if err := d.relabel(ctx, slot, in.vc); err != nil {
					return nil, err
				}
			}
			return ds, nil
		}
		// What a build killed before its last update staged is swept first, only under the slot lock.
		if err := d.sweepStaging(ctx, slot); err != nil {
			return nil, err
		}
	}
	trusted := trustedIDs(in.keys)
	old, err := d.readListings(ctx, slot)
	if err != nil {
		return nil, err
	}

	// The claim nodes of the view: claims a trusted key signed (their attribution is in named) whose chain resolved.
	graphsOf := map[string][]string{}
	for _, g := range named {
		h := ""
		if rest, ok := strings.CutPrefix(g, attrNS); ok {
			if i := strings.Index(rest, "/"); i > 0 {
				h = rest[:i]
			}
		} else {
			h = claimHex(g)
		}
		if h != "" {
			graphsOf[h] = append(graphsOf[h], g)
		}
	}
	scopeOf := func(h string) string {
		if l, ok := ci.links[h]; ok && l[0] != "" {
			return l[0]
		}
		return Unscoped
	}
	nodes := map[string]bool{}
	byScope := map[string][]string{}
	for h, gs := range graphsOf {
		signed := false
		for _, g := range gs {
			signed = signed || strings.HasPrefix(g, attrNS)
		}
		if signed && ci.resolved[h] {
			nodes[h] = true
			byScope[scopeOf(h)] = append(byScope[scopeOf(h)], h)
		}
	}
	// What the nodes replace: the chain graph keeps it (the reader's own record, kton-review R1), and a scope one
	// of them replaces into from another scope is the reader's own (Q8).
	all, err := d.replacesOf(ctx, nil, true)
	if err != nil {
		return nil, err
	}
	var pairs []replacePair
	replacers := map[string][]string{} // replaced hex -> the nodes replacing it
	for _, rx := range all {
		if nodes[rx[0]] {
			pairs = append(pairs, replacePair{x: rx[1], from: scopeOf(rx[0])})
			replacers[rx[1]] = append(replacers[rx[1]], rx[0])
		}
	}
	cross := crossScopes(pairs, scopeOf, func(h string) bool { return ci.resolved[h] })
	heads := headsIn(ci.links)
	scopes := slices.Sorted(maps.Keys(byScope))
	att, err := d.attestRows(ctx, in.nektonRegs(), nil, trusted)
	if err != nil {
		return nil, err
	}
	plans := map[string]*scopePlan{}
	var ids []string
	for _, s := range scopes {
		var hs []string
		if s != Unscoped {
			hs = heads[s]
		}
		pub := identityOf(d.domain(), in.built.fingerprint, s, hs, att[s], "")
		p := &scopePlan{scope: s, old: old[s], public: pub, identity: pub}
		// A scope with no attestation row was read before the rows were written: its graph is the reader's own.
		if p.private = cross[s] != nil || shareNothing || len(att[s]) == 0; p.private {
			p.identity = identityOf(d.domain(), in.built.fingerprint, s, hs, att[s], slot)
			if from := cross[s]; from != nil {
				p.identity = crossIdentity(p.identity, from, heads, att)
			}
		}
		plans[s] = p
		ids = append(ids, p.identity)
	}
	for _, l := range old {
		ids = append(ids, l.identity)
	}
	unlockIDs, err := d.lockIdentities(ids)
	if err != nil {
		return nil, err
	}
	defer unlockIDs()

	// Keep, adopt (D2.4: never a graph with a signer the reader does not trust), or build.
	var want []string
	for _, s := range scopes {
		p := plans[s]
		if p.old.graph != "" && p.old.identity == p.identity {
			p.action, p.graph = planKeep, p.old.graph
		} else if !p.private {
			want = append(want, p.identity)
		}
	}
	reg, err := d.registered(ctx, want)
	if err != nil {
		return nil, err
	}
	var cands, keptGraphs []string
	for _, gs := range reg {
		cands = append(cands, gs...)
	}
	for _, p := range plans {
		if p.action == planKeep {
			keptGraphs = append(keptGraphs, p.graph)
		}
	}
	signers, err := d.signersIn(ctx, append(slices.Sorted(slices.Values(cands)), keptGraphs...))
	if err != nil {
		return nil, err
	}
	var refused []string
	build := map[string]bool{}
	for _, s := range scopes {
		p := plans[s]
		if p.action == planKeep {
			continue
		}
		p.action = planBuild
		for _, g := range reg[p.identity] {
			if untrustedSigner(signers[g], trusted) != "" {
				refused = append(refused, g)
				continue
			}
			p.action, p.graph = planAdopt, g
			break
		}
		if p.action == planBuild {
			p.graph = newSharedIRI()
			build[s] = true
		}
	}
	refusedGraphs.Add(int64(len(refused)))

	// Project the scopes to build, each with the claims that replace into it.
	built := map[string][]Quad{}
	side := map[string][]Quad{}
	kids := map[string]bool{}
	if len(build) > 0 {
		building.phase("projecting the claims")
		var read []string
		seen := map[string]bool{}
		take := func(h string) {
			if !seen[h] {
				seen[h] = true
				read = append(read, graphsOf[h]...)
			}
		}
		for s := range build {
			for _, h := range byScope[s] {
				take(h)
				for _, r := range replacers[h] {
					take(r)
				}
			}
		}
		slices.Sort(read)
		quads, err := d.quadsOf(ctx, read)
		if err != nil {
			return nil, fmt.Errorf("building the query projection of the claims: %w", err)
		}
		view, spans := projectClaimsSpans(quads, ci.links, ci.positions, func(h string) bool { return ci.resolved[h] }, in.vc)
		for _, h := range slices.Sorted(maps.Keys(spans)) {
			sp := spans[h]
			shared := map[int]bool{}
			for _, i := range sp.shared {
				shared[i] = true
			}
			g := ""
			for i := sp.start; i < sp.end; i++ {
				if !shared[i] {
					g = view[i].G
					break
				}
			}
			if !build[g] {
				continue
			}
			for i := sp.start; i < sp.end; i++ {
				q := view[i]
				q.G = ""
				if shared[i] {
					side[g] = append(side[g], q)
				} else {
					built[g] = append(built[g], q)
					if q.P.Value == nkNS+"signer" {
						kids[strings.TrimPrefix(q.O.Value, agentNS)] = true
					}
				}
			}
		}
		builtScopes.Add(int64(len(build)))
	}
	for _, s := range scopes {
		if p := plans[s]; p.action == planBuild && len(built[s]) == 0 {
			delete(plans, s) // no node after all: no graph
		}
	}
	for _, p := range plans {
		if p.action == planAdopt {
			adopted.Add(1)
		}
		if p.action != planBuild {
			for _, k := range signers[p.graph] {
				kids[k] = true
			}
		}
	}

	// The reader graph: the signers' labels and each listed graph's metadata.
	stored := map[string]string{}
	for _, p := range plans {
		if p.action != planBuild {
			stored[p.graph] = p.scope
		}
	}
	described, err := d.describeStored(ctx, stored)
	if err != nil {
		return nil, err
	}
	var meta []Quad
	for _, s := range slices.Sorted(maps.Keys(plans)) {
		p := plans[s]
		var m storedMeta
		if p.action == planBuild {
			m = metaOfContent(s, built[s])
		} else {
			m = described[p.graph]
		}
		meta = append(meta, metaQuads(p.graph, s, m.claims, m.label, m.parent, sources[s])...)
	}
	reader := append(labelsFor(slices.Sorted(maps.Keys(kids)), in.vc.Signers), meta...)
	chain := append(ci.quads(), pairTriples(pairs)...)

	// Stage what goes up, then one update puts it in place.
	building.phase("writing the view")
	nonce := make([]byte, 8)
	_, _ = rand.Read(nonce)
	n := 0
	staging := func() string {
		n++
		return viewIRI(slot) + ":staging:" + hex.EncodeToString(nonce) + ":" + strconv.Itoa(n)
	}
	var staged []string
	// A first build's graphs written in steps (below), emptied again when it fails before its mark.
	var stepped []string
	defer func() {
		if err != nil {
			for _, g := range staged {
				_, _ = d.request(context.Background(), "/update", "", "update", "DROP SILENT GRAPH <"+g+">")
			}
			for _, g := range stepped {
				_ = d.dropChunked(context.Background(), g)
			}
		}
	}()
	put := func(qs []Quad) (string, error) {
		g := staging()
		staged = append(staged, g)
		return g, d.stage(ctx, g, qs)
	}
	var u bytes.Buffer
	v, c, m := "<"+viewIRI(slot)+">", "<"+claimsIRI(slot)+">", "<"+markIRI(slot)+">"
	// A first build (no mark: no query reads any graph of this view) writes its large graphs in bounded steps
	// before the update that puts the rest in place (firstBuildInSteps); any other build replaces them in that one
	// update, which a query reading the view meanwhile sees whole or not at all.
	first := false
	if boundedFirstBuild {
		if first, err = d.unmarked(ctx, slot); err != nil {
			return nil, err
		}
	}
	if first {
		lists, written, ferr := d.firstBuildInSteps(ctx, slot, def, plans, built, side, chain, staging)
		stepped = written
		if lists != "" {
			staged = append(staged, lists)
			u.WriteString("DROP SILENT GRAPH <" + lists + "> ;\n")
		}
		if ferr != nil {
			return nil, ferr
		}
	} else {
		// The reader's own graphs are replaced whole: the records and the union here, the chain and reader graphs by
		// the moves below.
		u.WriteString("DROP SILENT GRAPH " + v + " ;\nDROP SILENT GRAPH " + c + " ;\n")
		if len(def) > 0 {
			u.WriteString("INSERT { GRAPH " + v + " { ?s ?p ?o } } WHERE { VALUES ?g {" + iriValues(def) + " } GRAPH ?g { ?s ?p ?o } } ;\n")
		}
	}
	var reg3 strings.Builder
	for _, s := range slices.Sorted(maps.Keys(plans)) {
		p := plans[s]
		if p.action != planBuild {
			continue
		}
		reg3.WriteString(registration(p.graph, s, p.identity))
		if first {
			continue // written already
		}
		g, err := put(built[s])
		if err != nil {
			return nil, fmt.Errorf("staging %s: %w", p.graph, err)
		}
		u.WriteString("MOVE SILENT <" + g + "> TO <" + p.graph + "> ;\n")
		if len(side[s]) > 0 {
			g, err := put(side[s])
			if err != nil {
				return nil, fmt.Errorf("staging %s: %w", sideIRI(p.graph), err)
			}
			u.WriteString("MOVE SILENT <" + g + "> TO <" + sideIRI(p.graph) + "> ;\n")
		}
	}
	if reg3.Len() > 0 {
		// Registered only while the store is the one this build read (epoch.go): a graph written into a store
		// emptied meanwhile is no one's, and nobody adopts it.
		u.WriteString(whileEpoch(in.built.epoch, sharedGraph, reg3.String()) + " ;\n")
	}
	// The reader graph is a new generation (kton-review F2 on #342): a query that prepared before keeps the one its
	// dataset names; that one is emptied once no query of this reader reads it (dropPending).
	readerWas, err := d.readerGraph(ctx, slot)
	if err != nil {
		return nil, err
	}
	readerNow := newReaderIRI(slot)
	for g, qs := range map[string][]Quad{chainIRI(slot): chain, readerNow: reader} {
		if first && g == chainIRI(slot) {
			continue // written already
		}
		sg, err := put(qs)
		if err != nil {
			return nil, fmt.Errorf("staging %s: %w", g, err)
		}
		u.WriteString("MOVE SILENT <" + sg + "> TO <" + g + "> ;\n")
	}
	var listed []string
	for _, s := range slices.Sorted(maps.Keys(plans)) {
		p := plans[s]
		listed = append(listed, p.graph)
		if first && p.action == planBuild {
			continue // in the union already
		}
		u.WriteString("ADD SILENT <" + p.graph + "> TO " + c + " ;\nADD SILENT <" + sideIRI(p.graph) + "> TO " + c + " ;\n")
	}
	// What the reader listed before and no longer does: unregistered here when no other mark lists it, and emptied
	// once no query reads it (dropPending).
	var released []string
	for s, l := range old {
		if p := plans[s]; p == nil || p.graph != l.graph {
			released = append(released, l.graph)
		}
	}
	slices.Sort(released)
	released = slices.Compact(released)
	elsewhere, err := d.listedElsewhere(ctx, slot, released)
	if err != nil {
		return nil, err
	}
	var gone []string
	var rel strings.Builder
	for _, g := range released {
		if slices.Contains(listed, g) {
			continue
		}
		rel.WriteString(releasedBy(g, slot))
		if !elsewhere[g] {
			gone = append(gone, g)
			u.WriteString(unregisterPending(g))
		}
	}
	rel.WriteString(releasedBy(readerWas, slot) + "<" + readerWas + "> <" + dropPendingP + "> \"true\" .\n")
	gone = append(gone, readerWas)
	u.WriteString("INSERT DATA { GRAPH <" + sharedGraph + "> { " + rel.String() + " } } ;\n")
	defHash := core.HashBytes([]byte(strings.Join(def, "\n")))
	var mark strings.Builder
	mark.WriteString(v + " <" + kNS + "key> " + strconv.Quote(key) + " ; <" + kNS + "defHash> " + strconv.Quote(defHash) + " .\n")
	mark.WriteString(in.built.markTriples(slot))
	mark.WriteString("<" + chainIRI(slot) + "> <" + kNS + "hash> " + strconv.Quote(core.HashBytes(NTriples(chain))) + " .\n")
	mark.WriteString("<" + readerNow + "> <" + kNS + "hash> " + strconv.Quote(core.HashBytes(NTriples(reader))) + " .\n")
	mark.WriteString(v + " <" + readerP + "> <" + readerNow + "> .\n")
	for _, s := range slices.Sorted(maps.Keys(plans)) {
		mark.WriteString(listingTriples(plans[s].graph, s, plans[s].listing()))
	}
	// The mark only while the store is the one this build read (epoch.go).
	u.WriteString("DROP SILENT GRAPH " + m + " ;\n" + whileEpoch(in.built.epoch, markIRI(slot), mark.String()))
	if afterIdentityLocks != nil {
		afterIdentityLocks(slot)
	}
	// Once the update is sent, what the steps wrote stays even when it fails: a write the daemon dropped may have
	// been applied (flush.go), and then they are the marked view. Not applied, the next first build empties them.
	stepped = nil
	if err = d.update(ctx, u.Bytes()); err != nil {
		return nil, err
	}
	return &prepared{def: []string{viewIRI(slot)}, claims: claimsDefault(slot, readerNow), named: named, scopes: slices.Sorted(slices.Values(listed)),
		graphs: describeGraphs(meta), slot: slot, registries: len(in.regs), refused: refused, pending: len(gone) > 0}, nil
}

// metaOfContent is storedMeta of a scope graph's content.
func metaOfContent(scope string, qs []Quad) storedMeta {
	var m storedMeta
	for _, q := range qs {
		switch {
		case q.P.Value == rdfType && q.O.Value == nkNS+"Claim":
			m.claims++
		case scope == Unscoped || q.S.Value != oNS+scope:
		case q.P.Value == kv.Genesis:
			m.claims--
		case q.P.Value == rdfsLbl:
			t := q.O
			m.label = &t
		case q.P.Value == kv.Parent:
			t := q.O
			m.parent = &t
		}
	}
	return m
}
