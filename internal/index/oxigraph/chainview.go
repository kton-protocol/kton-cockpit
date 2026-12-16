package oxigraph

import (
	"context"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"

	nclaim "kton.dev/nekton/claim"
	nregistry "kton.dev/nekton/registry"
	"kton.dev/plankton/core"
	kv "kton.dev/plankton/vocab"

	"github.com/kton-protocol/kton-cockpit/internal/binaries"
)

// ADR-022. What the index records about the chains of the registries it reads, and what a view
// makes of it. The kernel decides whether a claim's chain resolves; the index writes down what each
// registry's kernel said and never settles a chain itself:
//
//   - urn:kton:links holds, for every record a nekton registry returned (read from the envelopes,
//     whatever the projection makes of them), the record's own scope, predecessor and whether it is a seed, read from its
//     envelope. The triples are the same whichever registry writes them: they belong to the claim.
//   - <registry> urn:kton:resolves <claim> when that registry's kernel holds the claim with its chain
//     resolved, and <registry> urn:kton:defers <claim> when it holds it waiting for a seed or a
//     predecessor (the kernel offers such a claim in its feed, but a query never sees it).
//   - <graph> urn:kton:arrived:<registry> n, a number from the registry's own counter urn:kton:arrivals,
//     for every record graph and attribution graph the registry brought for the first time.
//   - <claim> urn:kton:settled:<registry> n, numbered from the same counter, for a claim the registry held
//     waiting and its kernel now holds resolved: no record came, yet a view built before has to take it in.
//   - <registry> urn:kton:generation counts the times a read found something the registry no longer holds.
//
// A view is patched from these (patch.go), not rebuilt.

const (
	linksGraph = kNS + "links"
	xsdInteger = "http://www.w3.org/2001/XMLSchema#integer"
)

func chainIRI(slot string) string { return kNS + "view:" + slot + ":chain" }

// chainRecord is one record's place in its chain as its envelope states it: the hex of the claim, of
// its scope's seed and of its predecessor ("" for none).
type chainRecord struct {
	hex, scope, prev string
	seed             bool
}

// chainRecords reads the chain links of every record recs holds, whatever projectNekton makes of them: the
// chain graph is built from the envelopes and does not depend on the projection.
func chainRecords(recs []nregistry.Record) []chainRecord {
	var out []chainRecord
	norm := func(v string) string {
		if n, ok := core.NormalizeContentHash(v); ok {
			return strings.TrimPrefix(n, "sha256:")
		}
		return ""
	}
	for _, rec := range recs {
		st, payload, err := nclaim.ParseEnvelope(rec.Envelope)
		if err != nil {
			continue
		}
		c := chainRecord{hex: strings.TrimPrefix(nclaim.ClaimID(payload), "sha256:")}
		if st.IsSeed() {
			c.seed, c.scope = true, c.hex
		} else {
			p, err := st.ParsePredicate()
			if err != nil {
				continue
			}
			c.scope, c.prev = norm(p.Scope), norm(p.Prev)
		}
		out = append(out, c)
	}
	return out
}

// linkNQuads writes the chain links as N-Quads in the links graph. Content-addressed: set semantics
// make writing a claim twice, from two registries, one set of triples.
func linkNQuads(cs []chainRecord) string {
	var b strings.Builder
	for _, c := range cs {
		n := "<" + oNS + c.hex + ">"
		if c.scope != "" {
			fmt.Fprintf(&b, "%s <%sscope> <%s%s> <%s> .\n", n, nkNS, oNS, c.scope, linksGraph)
		}
		if c.prev != "" {
			fmt.Fprintf(&b, "%s <%sprev> <%s%s> <%s> .\n", n, nkNS, oNS, c.prev, linksGraph)
		}
		if c.seed {
			fmt.Fprintf(&b, "%s <%sgenesis> \"true\"^^<%sboolean> <%s> .\n", n, nkNS, xsdNS, linksGraph)
		}
	}
	return b.String()
}

// kernelSaid is what a registry's kernel says about its records, to be written next to them: the
// claims it holds with their chain resolved, and those it holds waiting.
type kernelSaid struct {
	resolves, defers []string // claim hexes, sorted
}

// write adds to u the updates that record what the kernel said: each claim it holds with its chain
// resolved is resolved and no longer deferred, each held waiting the reverse. A full read has already
// cleared both lists, so it only inserts.
//
// The insertions land only while the store's epoch is epoch (epoch.go): what a kernel said in a store emptied
// since is not written into the new one, where the registry is read again in full.
func (k kernelSaid) write(u *strings.Builder, reg string, full bool, epoch string) {
	var ins strings.Builder
	for _, h := range k.resolves {
		fmt.Fprintf(&ins, "<%s> <%sresolves> <%s%s> .\n", reg, kNS, oNS, h)
		if !full {
			fmt.Fprintf(u, "DELETE DATA { GRAPH <%s> { <%s> <%sdefers> <%s%s> } } ;\n", indexGraph, reg, kNS, oNS, h)
		}
	}
	for _, h := range k.defers {
		fmt.Fprintf(&ins, "<%s> <%sdefers> <%s%s> .\n", reg, kNS, oNS, h)
		if !full {
			fmt.Fprintf(u, "DELETE DATA { GRAPH <%s> { <%s> <%sresolves> <%s%s> } } ;\n", indexGraph, reg, kNS, oNS, h)
		}
	}
	if ins.Len() > 0 {
		u.WriteString(whileEpoch(epoch, indexGraph, ins.String()) + " ;\n")
	}
}

// askKernel asks r about each id: held (Claim) or held waiting (DeferredClaim). A claim the kernel
// holds neither way is left out, it is not in the registry.
func askKernel(r *nregistry.Registry, ids []string) kernelSaid {
	var k kernelSaid
	for _, h := range ids {
		if _, ok := r.Claim("sha256:" + h); ok {
			k.resolves = append(k.resolves, h)
		} else if _, _, ok := r.DeferredClaim("sha256:" + h); ok {
			k.defers = append(k.defers, h)
		}
	}
	return k
}

// unseen are the graphs of gs that reg has no p triple for yet in the index, or has one for that a read of reg
// numbered past past (its arrival counter as the index holds it): a read that died before its mark listed them,
// and what that read brought is new until a read of reg writes its mark (applystep.go).
func (d *Daemon) unseen(ctx context.Context, reg, p string, gs []string, past int) (map[string]bool, error) {
	out := map[string]bool{}
	for _, g := range gs {
		out[g] = true
	}
	const chunk = 4000
	for i := 0; i < len(gs); i += chunk {
		var vals strings.Builder
		for _, g := range gs[i:min(i+chunk, len(gs))] {
			vals.WriteString(" <" + g + ">")
		}
		rows, err := d.selectCSV(ctx, url.Values{"query": {fmt.Sprintf(
			`SELECT ?g WHERE { GRAPH <%s> { VALUES ?g {%s } <%s> <%s%s> ?g FILTER NOT EXISTS { ?g <%sarrived:%s> ?n FILTER(?n > %d) } } }`,
			indexGraph, vals.String(), reg, kNS, p, kNS, strings.TrimPrefix(reg, kNS+"reg:"), past)}})
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			delete(out, r["g"])
		}
	}
	return out, nil
}

// previouslyDeferred are the claims reg's kernel held waiting when it was last read. The kernel does
// not feed a claim again when it settles (its feed entry keeps the original number), so an
// incremental read asks about these by id.
func (d *Daemon) previouslyDeferred(ctx context.Context, reg string) ([]string, error) {
	rows, err := d.selectCSV(ctx, url.Values{"query": {fmt.Sprintf(
		`SELECT ?c WHERE { GRAPH <%s> { <%s> <%sdefers> ?c } }`, indexGraph, reg, kNS)}})
	if err != nil {
		return nil, err
	}
	var out []string
	for _, r := range rows {
		out = append(out, strings.TrimPrefix(r["c"], oNS))
	}
	return out, nil
}

// chainInfo is what a view knows of the chains of its registries: which claims resolved in them and
// where each stands.
type chainInfo struct {
	resolved   map[string]bool
	links      map[string]chainLink // of the resolved claims
	genesis    map[string]bool      // the seeds among them
	positions  map[string]int
	unresolved map[string]int // by scope hex: the claims held waiting that no registry settled
}

// chainOf reads which claims are resolved in regs: those some registry's kernel resolved, and, of the
// claims every registry holds waiting, those the union of the slot's nekton directories settles
// (a seed in one registry, its claims in another). The union is the kernel's own settling, opened only
// when such claims exist.
func (d *Daemon) chainOf(ctx context.Context, regs, nektonDirs []string) (*chainInfo, error) {
	vals := make([]string, len(regs))
	for i, r := range regs {
		vals[i] = "<" + r + ">"
	}
	rows, err := d.selectCSV(ctx, url.Values{"query": {fmt.Sprintf(`SELECT DISTINCT ?c ?p WHERE { GRAPH <%s> {
  VALUES ?r { %s } ?r ?p ?c FILTER(?p IN (<%sresolves>, <%sdefers>)) } }`, indexGraph, strings.Join(vals, " "), kNS, kNS)}})
	if err != nil {
		return nil, err
	}
	ci := &chainInfo{resolved: map[string]bool{}, genesis: map[string]bool{}, unresolved: map[string]int{}}
	waiting := map[string]bool{}
	for _, r := range rows {
		h := strings.TrimPrefix(r["c"], oNS)
		if r["p"] == kNS+"resolves" {
			ci.resolved[h] = true
		} else {
			waiting[h] = true
		}
	}
	var held []string
	for h := range waiting {
		if !ci.resolved[h] {
			held = append(held, h)
		}
	}
	sort.Strings(held)
	if len(held) > 0 {
		var dirs []string
		for _, dir := range nektonDirs {
			if binaries.Exists(dir) {
				dirs = append(dirs, dir)
			}
		}
		if len(dirs) > 0 {
			u, err := nregistry.OpenUnion(dirs...)
			if err != nil {
				return nil, fmt.Errorf("settling the claims every registry holds waiting: %w", err)
			}
			rest := held[:0]
			for _, h := range held {
				if _, ok := u.Claim("sha256:" + h); ok {
					ci.resolved[h] = true
				} else {
					rest = append(rest, h)
				}
			}
			held = rest
		}
	}

	all := make([]string, 0, len(ci.resolved)+len(held))
	for h := range ci.resolved {
		all = append(all, h)
	}
	all = append(all, held...)
	sort.Strings(all)
	links := map[string]chainLink{}
	const chunk = 4000
	for i := 0; i < len(all); i += chunk {
		var vs strings.Builder
		for _, h := range all[i:min(i+chunk, len(all))] {
			vs.WriteString(" <" + oNS + h + ">")
		}
		rows, err := d.selectCSV(ctx, url.Values{"query": {fmt.Sprintf(
			`SELECT ?s ?p ?o WHERE { GRAPH <%s> { VALUES ?s {%s } ?s ?p ?o } }`, linksGraph, vs.String())}})
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			h := strings.TrimPrefix(r["s"], oNS)
			l := links[h]
			switch r["p"] {
			case kv.Scope:
				l[0] = strings.TrimPrefix(r["o"], oNS)
			case kv.Prev:
				l[1] = strings.TrimPrefix(r["o"], oNS)
			case kv.Genesis:
				ci.genesis[h] = true
			}
			links[h] = l
		}
	}
	ci.links = map[string]chainLink{}
	for h := range ci.resolved {
		ci.links[h] = links[h]
	}
	for _, h := range held {
		if s := links[h][0]; s != "" {
			ci.unresolved[s]++
		}
	}
	ci.positions = positionsOf(ci.links, func(h string) bool { return ci.resolved[h] })
	return ci, nil
}

// quads is the chain graph of a view: for every resolved claim, trusted or not, its scope, its
// predecessor, whether it is a seed and its position, and per scope the number of claims held waiting
// (ADR-022 D2). It is the index's own bookkeeping and in no query's dataset.
func (ci *chainInfo) quads() []Quad {
	var out []Quad
	hexes := slices.Sorted(maps.Keys(ci.links))
	for _, h := range hexes {
		n, l := oNS+h, ci.links[h]
		if l[0] != "" {
			out = append(out, triple(n, kv.Scope, iri(oNS+l[0])))
		}
		if l[1] != "" {
			out = append(out, triple(n, kv.Prev, iri(oNS+l[1])))
		}
		if ci.genesis[h] {
			out = append(out, triple(n, kv.Genesis, typed("true", xsdNS+"boolean")))
		}
		if p, ok := ci.positions[h]; ok && p >= 0 {
			out = append(out, triple(n, kv.Position, typed(strconv.Itoa(p), xsdInteger)))
		}
	}
	scopes := slices.Sorted(maps.Keys(ci.unresolved))
	for _, s := range scopes {
		out = append(out, triple(oNS+s, kNS+"unresolved", typed(strconv.Itoa(ci.unresolved[s]), xsdInteger)))
	}
	return out
}

// The view's chain graph is no longer what a say reads its head from: the kernel's scope files are
// (security round 11, A1/A2), because this graph lives in a daemon any local user can write to.

// saidAnew is what a full read of reg has to write of what its kernel said: what the index holds already is left
// out, and what it holds and the kernel no longer says is deleted, into u. A full read used to delete both lists and
// write them again whole, every claim of the registry twice, on every read from 0.
// have is what said (kernelSaidBefore) of reg; saidAnew takes what it no longer says out of it.
func (d *Daemon) saidAnew(reg string, said kernelSaid, have map[string]bool, u *strings.Builder) kernelSaid {
	var out kernelSaid
	keep := func(p string, hs []string) []string {
		var add []string
		for _, h := range hs {
			if have[kNS+p+" "+h] {
				delete(have, kNS+p+" "+h)
			} else {
				add = append(add, h)
			}
		}
		return add
	}
	out.resolves = keep("resolves", said.resolves)
	out.defers = keep("defers", said.defers)
	if len(have) > 0 {
		fmt.Fprintf(u, "DELETE DATA { GRAPH <%s> {\n", indexGraph)
		for _, k := range slices.Sorted(maps.Keys(have)) {
			p, h, _ := strings.Cut(k, " ")
			fmt.Fprintf(u, "<%s> <%s> <%s%s> .\n", reg, p, oNS, h)
		}
		u.WriteString("} } ;\n")
	}
	return out
}

// kernelSaidBefore is what the index holds of what reg's kernel said, as "<predicate IRI> <claim hex>": the claims it
// held resolved and those it held waiting at the last read.
func (d *Daemon) kernelSaidBefore(ctx context.Context, reg string) (map[string]bool, error) {
	rows, err := d.selectCSV(ctx, url.Values{"query": {fmt.Sprintf(
		`SELECT ?p ?c WHERE { GRAPH <%s> { <%s> ?p ?c FILTER(?p IN (<%sresolves>, <%sdefers>)) } }`, indexGraph, reg, kNS, kNS)}})
	if err != nil {
		return nil, err
	}
	have := map[string]bool{}
	for _, r := range rows {
		have[r["p"]+" "+strings.TrimPrefix(r["c"], oNS)] = true
	}
	return have, nil
}
