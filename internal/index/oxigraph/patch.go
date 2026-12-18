package oxigraph

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"kton.dev/nekton/nanopub"
	nregistry "kton.dev/nekton/registry"
	"kton.dev/plankton/core"
	kv "kton.dev/plankton/vocab"

	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/flock"
)

// ADR-022 D1. A view is patched by what arrived since it was built: the graphs each registry brought
// past the number the view was built at, the claims those records touch, and nothing else. The kernel
// still decides which chains resolve (chainview.go); ClaimView's own projection (projectClaimsSpans) is
// run on the delta and its neighbours, and a property test holds the patched view equal, as sets of
// triples, to a full build of the same registries.
//
// A view is patched only when the inputs it is read at now grew from those it was built from: the same view
// configuration (its fingerprint), registries that only grew (the generation of each is what it was), and,
// since ADR-025 D3, registries and trusted keys that joined (join.go: a new slot is seeded from the root's
// current view first). Anything else, and any error on the way, is a full build.
//
// ADR-025 D2.3: the patch computes, for each scope the delta touches, the identity of its graph; a scope whose
// identity moved adopts a graph another reader derived under it, or is derived here from the reader's own graph
// (in place while no other reader lists it, else on a copy), or is built when the reader had none. The projection
// runs only when some scope is derived or built. The union of the claims is edited inside the store by what the
// listed graphs gave up and took, in the update that writes the reader's mark.

// Counters of how views were made, for a test that a step took the path it should.
var (
	fullBuilds, patchBuilds, quadGraphsRead atomic.Int64
	lastFallback                            atomic.Value // string: why the last patch gave way to a full build
)

// arrivedChunk is how many moved registries one request of a patch reads the arrivals of.
var arrivedChunk = 200

// builtInfo is what a view is marked with besides its key: the arrival number and generation of each of
// its registries at the time it was built, and the fingerprint of the configuration it was built under.
type builtInfo struct {
	regs                 []string
	arrivals, generation map[string]int
	fingerprint          string
	labels               string // labelsDigest of the names and tiers the label graph is written from (ADR-025 D1)
	epoch                string // the store's epoch the build read the registries under (epoch.go); "" for none
	trusts, inputs       string // trustsLine and inputsLine: what a successor's patch grows from (ADR-025 D3)
}

// counters reads, for each registry, how many records it has brought (the arrival counter) and how many
// times a read found it had lost some (its generation).
func (d *Daemon) counters(ctx context.Context, regs []string) (arrivals, gens map[string]int, err error) {
	vals := make([]string, len(regs))
	for i, r := range regs {
		vals[i] = "<" + r + ">"
	}
	rows, err := d.selectCSV(ctx, url.Values{"query": {fmt.Sprintf(`SELECT ?r ?p ?n WHERE { GRAPH <%s> {
  VALUES ?r { %s } ?r ?p ?n FILTER(?p IN (<%sarrivals>, <%sgeneration>)) } }`, indexGraph, strings.Join(vals, " "), kNS, kNS)}})
	if err != nil {
		return nil, nil, err
	}
	arrivals, gens = map[string]int{}, map[string]int{}
	for _, r := range rows {
		n, _ := strconv.Atoi(r["n"])
		if r["p"] == kNS+"arrivals" {
			arrivals[r["r"]] = n
		} else {
			gens[r["r"]] = n
		}
	}
	return arrivals, gens, nil
}

// viewMark is what slot's mark graph says of its view.
type viewMark struct {
	key, defHash, fingerprint, labels string
	trusts, inputs                    string // "" for inputs: a view marked before ADR-025 D3
	builtAt, builtGen                 map[string]int
	// Read from the same graph in the same request, for the patch that holds the slot's lock, so that nothing
	// else writes the mark between: the scope graphs it lists, its reader graph, and the state hash of each graph.
	listed map[string]listing
	reader string
	hash   map[string]string
}

func (d *Daemon) readMark(ctx context.Context, slot string) (viewMark, error) {
	rows, err := d.selectTerms(ctx, "SELECT ?s ?p ?o WHERE { GRAPH <"+markIRI(slot)+"> { ?s ?p ?o } }")
	if err != nil {
		return viewMark{}, err
	}
	m := viewMark{builtAt: map[string]int{}, builtGen: map[string]int{}, hash: map[string]string{}, reader: labelsIRI(slot)}
	byGraph := map[string]*listing{}
	scopeOf := map[string]string{}
	lst := func(g string) *listing {
		if byGraph[g] == nil {
			byGraph[g] = &listing{graph: g}
		}
		return byGraph[g]
	}
	for _, r := range rows {
		s, p, o := r["s"].Value, r["p"].Value, r["o"].Value
		switch {
		case p == listsP:
			lst(s)
			scopeOf[s] = scopeFromIRI(o)
		case p == identityP:
			lst(s).identity = o
		case p == publicP:
			lst(s).public = o
		case p == privateP:
			lst(s).private = o == "true"
		case s == viewIRI(slot) && p == readerP:
			if iriOK(o) {
				m.reader = o
			}
		case p == kNS+"hash":
			m.hash[s] = o
		case s == viewIRI(slot) && p == kNS+"key":
			m.key = o
		case s == viewIRI(slot) && p == kNS+"defHash":
			m.defHash = o
		case s == viewIRI(slot) && p == kNS+"fingerprint":
			m.fingerprint = o
		case s == viewIRI(slot) && p == kNS+"labels":
			m.labels = o
		case s == viewIRI(slot) && p == kNS+"trusts":
			m.trusts = o
		case s == viewIRI(slot) && p == kNS+"inputs":
			m.inputs = o
		case p == kNS+"builtAt":
			m.builtAt[s], _ = strconv.Atoi(o)
		case p == kNS+"builtGen":
			m.builtGen[s], _ = strconv.Atoi(o)
		}
	}
	m.listed = map[string]listing{}
	for g, sc := range scopeOf {
		m.listed[sc] = *byGraph[g]
	}
	return m, nil
}

// markTriples are the lines a mark carries for a view built at b (beside its key and hashes).
func (b builtInfo) markTriples(slot string) string {
	var s strings.Builder
	fmt.Fprintf(&s, "<%s> <%sfingerprint> %s .\n<%s> <%slabels> %s .\n", viewIRI(slot), kNS, strconv.Quote(b.fingerprint), viewIRI(slot), kNS, strconv.Quote(b.labels))
	fmt.Fprintf(&s, "<%s> <%strusts> %s .\n<%s> <%sinputs> %s .\n", viewIRI(slot), kNS, nqLit(b.trusts), viewIRI(slot), kNS, nqLit(b.inputs))
	for _, r := range b.regs {
		fmt.Fprintf(&s, "<%s> <%sbuiltAt> \"%d\"^^<%s> .\n<%s> <%sbuiltGen> \"%d\"^^<%s> .\n",
			r, kNS, b.arrivals[r], xsdInteger, r, kNS, b.generation[r], xsdInteger)
	}
	return s.String()
}

func (d *Daemon) selectTerms(ctx context.Context, q string) ([]map[string]Term, error) {
	body, err := d.post(ctx, "/query", "application/sparql-results+json", url.Values{"query": {q}})
	if err != nil {
		return nil, err
	}
	res, err := ParseResults(body)
	if err != nil {
		return nil, err
	}
	return res.Terms, nil
}

// together runs fs at once and returns the first error: reads of the store that do not depend on each other, so
// a patch waits for the slowest of them instead of their sum.
func together(fs ...func() error) error {
	errs := make([]error, len(fs))
	var wg sync.WaitGroup
	for i, f := range fs {
		wg.Add(1)
		go func() { defer wg.Done(); errs[i] = f() }()
	}
	wg.Wait()
	return errors.Join(errs...)
}

// inChunks calls f with xs in pieces a query can carry.
func inChunks(xs []string, f func([]string) error) error {
	const chunk = 2000
	for i := 0; i < len(xs); i += chunk {
		if err := f(xs[i:min(i+chunk, len(xs))]); err != nil {
			return err
		}
	}
	return nil
}

func iriList(prefix string, xs []string) string {
	var b strings.Builder
	for _, x := range xs {
		b.WriteString(" <" + prefix + x + ">")
	}
	return b.String()
}

func setList(s map[string]bool) []string { return slices.Sorted(maps.Keys(s)) }

// chainRow is a claim's place in its chain as the chain graph (or the links graph) says.
type chainRow struct {
	scope, prev string
	genesis     bool
	pos         int // -1 unless the chain graph holds it
	any         bool
}

// rowsIn reads the chain rows of the claims hexes from graph g: the chain graph (resolved claims, with
// positions) or the links graph (every record's own links, no positions).
func (d *Daemon) rowsIn(ctx context.Context, g string, hexes []string) (map[string]chainRow, error) {
	out := map[string]chainRow{}
	err := inChunks(hexes, func(part []string) error {
		rows, err := d.selectTerms(ctx, fmt.Sprintf(`SELECT ?s ?p ?o WHERE { GRAPH <%s> { VALUES ?s {%s } ?s ?p ?o } }`, g, iriList(oNS, part)))
		if err != nil {
			return err
		}
		for _, r := range rows {
			h := strings.TrimPrefix(r["s"].Value, oNS)
			row, ok := out[h]
			if !ok {
				row.pos = -1
			}
			// Only the claim's own links count: the chain graph also says, of a scope's seed, how many
			// claims wait for it (urn:kton:unresolved), which makes the seed no more resolved.
			switch r["p"].Value {
			case kv.Scope:
				row.scope, row.any = strings.TrimPrefix(r["o"].Value, oNS), true
			case kv.Prev:
				row.prev, row.any = strings.TrimPrefix(r["o"].Value, oNS), true
			case kv.Genesis:
				row.genesis, row.any = true, true
			case kv.Position:
				row.pos, _ = strconv.Atoi(r["o"].Value)
				row.any = true
			}
			out[h] = row
		}
		return nil
	})
	return out, err
}

// kernelResolved are those of hexes some of regs' kernels holds with their chain resolved.
func (d *Daemon) kernelResolved(ctx context.Context, regs, hexes []string) (map[string]bool, error) {
	out := map[string]bool{}
	rv := make([]string, len(regs))
	for i, r := range regs {
		rv[i] = "<" + r + ">"
	}
	err := inChunks(hexes, func(part []string) error {
		rows, err := d.selectCSV(ctx, url.Values{"query": {fmt.Sprintf(`SELECT DISTINCT ?c WHERE { GRAPH <%s> {
  VALUES ?r { %s } VALUES ?c {%s } ?r <%sresolves> ?c } }`, indexGraph, strings.Join(rv, " "), iriList(oNS, part), kNS)}})
		if err != nil {
			return err
		}
		for _, r := range rows {
			out[strings.TrimPrefix(r["c"], oNS)] = true
		}
		return nil
	})
	return out, err
}

// waiting are the claims some registry holds waiting that the view's chain graph does not hold yet.
func (d *Daemon) waiting(ctx context.Context, slot string, regs []string) ([]string, error) {
	rv := make([]string, len(regs))
	for i, r := range regs {
		rv[i] = "<" + r + ">"
	}
	rows, err := d.selectCSV(ctx, url.Values{"query": {fmt.Sprintf(`SELECT DISTINCT ?c WHERE { GRAPH <%s> {
  VALUES ?r { %s } ?r <%sdefers> ?c FILTER NOT EXISTS { GRAPH <%s> { ?c <%sscope> ?x } } } }`, indexGraph, strings.Join(rv, " "), kNS, chainIRI(slot), nkNS)}})
	if err != nil {
		return nil, err
	}
	var out []string
	for _, r := range rows {
		out = append(out, strings.TrimPrefix(r["c"], oNS))
	}
	sort.Strings(out)
	return out, nil
}

// recGraphs are the graphs of one record a view's dataset takes: its own graphs and the attribution
// under keys the view trusts, where the registry that attests it also holds the record.
type recGraphs struct {
	layer string
	graph string
	attr  []string
}

// recordsOf reads recGraphs of the record graphs recs, as dataset does for all of them.
func (d *Daemon) recordsOf(ctx context.Context, regs []string, trusted map[string]bool, recs []string) (map[string]*recGraphs, error) {
	rv := make([]string, len(regs))
	for i, r := range regs {
		rv[i] = "<" + r + ">"
	}
	out := map[string]*recGraphs{}
	holds := map[[2]string]bool{}
	err := inChunks(recs, func(part []string) error {
		var vs strings.Builder
		for _, g := range part {
			vs.WriteString(" <" + g + ">")
		}
		var held, attested []map[string]string
		if err := together(func() (err error) {
			held, err = d.selectCSV(ctx, url.Values{"query": {fmt.Sprintf(`SELECT DISTINCT ?reg ?rec ?layer WHERE { GRAPH <%s> {
  VALUES ?reg { %s } VALUES ?rec {%s } ?reg <%sholds> ?rec . ?rec <%slayer> ?layer } }`, indexGraph, strings.Join(rv, " "), vs.String(), kNS, kNS)}})
			return
		}, func() (err error) {
			attested, err = d.selectCSV(ctx, url.Values{"query": {fmt.Sprintf(`SELECT DISTINCT ?reg ?rec ?ag ?kid WHERE { GRAPH <%s> {
  VALUES ?reg { %s } VALUES ?rec {%s } ?reg <%sattests> ?ag . ?ag <%sof> ?rec ; <%skeyid> ?kid } }`, indexGraph, strings.Join(rv, " "), vs.String(), kNS, kNS, kNS)}})
			return
		}); err != nil {
			return err
		}
		for _, r := range held {
			if out[r["rec"]] == nil {
				out[r["rec"]] = &recGraphs{layer: r["layer"], graph: r["rec"]}
			}
			holds[[2]string{r["reg"], r["rec"]}] = true
		}
		seen := map[string]bool{}
		for _, r := range attested {
			if x := out[r["rec"]]; x != nil && trusted[r["kid"]] && holds[[2]string{r["reg"], r["rec"]}] && !seen[r["ag"]] {
				seen[r["ag"]] = true
				x.attr = append(x.attr, r["ag"])
			}
		}
		return nil
	})
	for _, x := range out {
		sort.Strings(x.attr)
	}
	return out, err
}

// named are the nanopublication graphs and attribution graphs a claim with a trusted signature adds to
// the nanopublication dataset.
func (x *recGraphs) named() []string {
	return append(projected{layer: x.layer, graph: x.graph}.graphs(), x.attr...)
}

// presentIn tells which of qs graph g already holds.
func (d *Daemon) presentIn(ctx context.Context, g string, qs []Quad) (map[string]bool, error) {
	out := map[string]bool{}
	const chunk = 400
	for i := 0; i < len(qs); i += chunk {
		var vs strings.Builder
		for _, q := range qs[i:min(i+chunk, len(qs))] {
			vs.WriteString(" (" + ntTerm(q.S) + " " + ntTerm(q.P) + " " + ntTerm(q.O) + ")")
		}
		rows, err := d.selectTerms(ctx, fmt.Sprintf(`SELECT ?s ?p ?o WHERE { VALUES (?s ?p ?o) {%s } GRAPH <%s> { ?s ?p ?o } }`, vs.String(), g))
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			out[quadKey(Quad{S: r["s"], P: r["p"], O: r["o"]})] = true
		}
	}
	return out, nil
}

// quadKey identifies a triple: the same for a term read back from the store and one the projection wrote.
func quadKey(q Quad) string {
	n := func(t Term) string {
		if t.Datatype == xsdNS+"string" {
			t.Datatype = ""
		}
		return ntTerm(t)
	}
	return n(q.S) + " " + n(q.P) + " " + n(q.O)
}

// edits are the triples one patch deletes from and inserts into each graph, as sets.
type edits map[string]*graphEdit

type graphEdit struct{ del, ins map[string]Quad }

func (e edits) of(g string) *graphEdit {
	if e[g] == nil {
		e[g] = &graphEdit{del: map[string]Quad{}, ins: map[string]Quad{}}
	}
	return e[g]
}
func (e edits) insert(g string, q Quad) { q.G = ""; e.of(g).ins[quadKey(q)] = q }
func (e edits) remove(g string, q Quad) { q.G = ""; e.of(g).del[quadKey(q)] = q }

// settle drops what is both deleted and inserted: a triple that stays where it is moves nothing.
func (e edits) settle() {
	for g, x := range e {
		for k := range x.del {
			if _, both := x.ins[k]; both {
				delete(x.del, k)
				delete(x.ins, k)
			}
		}
		if len(x.del) == 0 && len(x.ins) == 0 {
			delete(e, g)
		}
	}
}

func sortedLines(m map[string]Quad) string {
	ks := slices.Sorted(maps.Keys(m))
	return strings.Join(ks, " .\n") + func() string {
		if len(ks) > 0 {
			return " .\n"
		}
		return ""
	}()
}

// nextState is a graph's state after an edit: the hash of the state before and of what was deleted and
// inserted (canonical, sorted), so it changes when the graph does and not otherwise (ADR-022 Q2).
func nextState(old string, x *graphEdit) string {
	return core.HashBytes([]byte(old + "\n-\n" + sortedLines(x.del) + "+\n" + sortedLines(x.ins)))
}

// readKept reads the dataset a view was kept under, whatever key the file names.
func (d *Daemon) readKept(slot string) (keptFile, bool) {
	var k keptFile
	if d.Dir == "" {
		return k, false
	}
	b, err := os.ReadFile(filepath.Join(d.datasetDir(), slot+".json"))
	if err != nil {
		return k, false
	}
	if json.Unmarshal(b, &k) != nil {
		return k, false
	}
	return k, true
}

// patchIn is what prepare knows once the registries are read.
type patchIn struct {
	slot, key string
	root      string   // the repository root that reads it: its current view is the predecessor (ADR-025 D3)
	regs      []string // every registry of the slot
	inputs    []binaries.Input
	keys      []ed25519.PublicKey
	vc        ViewConfig
	built     builtInfo // the registries' counters as they are now
}

func (in patchIn) nektonRegs() []string {
	var out []string
	for _, i := range in.inputs {
		out = append(out, regIRI(i.NektonDir))
	}
	return out
}

// deltaRow is a graph one of the view's registries brought since the view was built.
type deltaRow struct{ layer, rec, kid string }

// patchView brings slot's view up to the registries' state by the delta alone. ok is false when the view
// has to be built whole; an error is the same, the caller never leaves a half patched view: everything
// the patch writes is one update.
func (d *Daemon) patchView(ctx context.Context, in patchIn) (ds *prepared, ok bool, err error) {
	slot := in.slot
	trusted := trustedIDs(in.keys)
	if d.Dir != "" {
		if err := os.MkdirAll(d.datasetDir(), 0o755); err != nil {
			return nil, false, err
		}
		unlock, err := flock.Lock(filepath.Join(d.datasetDir(), slot+".lock"))
		if err != nil {
			return nil, false, err
		}
		defer unlock()
	}
	mark, err := d.readMark(ctx, slot)
	if err != nil {
		return nil, false, err
	}
	if mark.key == in.key { // another process patched it while this one waited for the lock
		if ds, labels, ok := d.keptDataset(ctx, slot, in.key); ok {
			if labels != in.built.labels {
				if err := d.relabel(ctx, ds, in.vc); err != nil {
					return nil, false, err
				}
			}
			return ds, true, nil
		}
		return nil, false, nil
	}
	seeded := false
	if mark.key == "" {
		// A slot with no view: when the root's current view can grow into it, it is seeded from that view
		// and patched (ADR-025 D3); otherwise it is built whole.
		if seeded, err = d.seedFromPredecessor(ctx, in); err != nil || !seeded {
			return nil, false, err
		}
		if mark, err = d.readMark(ctx, slot); err != nil {
			return nil, false, err
		}
	}
	newKeys, ok := joinDelta(mark, in)
	if !ok {
		return nil, false, nil
	}
	kept, haveKept := d.readKept(slot)
	if !haveKept || kept.Key != mark.key || mark.defHash == "" {
		return nil, false, nil
	}

	// What arrived: the graphs each registry numbered past the number the view was built at. One request for
	// every registry that moved, not one per registry: a round in which most of a reader's sources moved asked
	// two per source, which made most of the patch's time (lanes-scale, PLAN finding 32).
	delta := map[string]deltaRow{}
	settled := map[string]bool{} // claims a registry's kernel took out of waiting since
	type arrivedSpan struct {
		id       string
		from, to int
	}
	var ranges []arrivedSpan
	for _, r := range in.regs {
		from, to := mark.builtAt[r], in.built.arrivals[r]
		if to <= from {
			continue
		}
		ranges = append(ranges, arrivedSpan{strings.TrimPrefix(r, kNS+"reg:"), from, to})
	}
	// Each registry's range is one branch of a union under its own predicate, so the store reads it by that
	// predicate as the request per registry did.
	union := func(part []arrivedSpan, pred, subj string) string {
		bs := make([]string, len(part))
		for i, x := range part {
			bs[i] = fmt.Sprintf(`{ %s <%s%s:%s> ?n FILTER(?n > %d && ?n <= %d) }`, subj, kNS, pred, x.id, x.from, x.to)
		}
		return strings.Join(bs, " UNION ")
	}
	for i := 0; i < len(ranges); i += arrivedChunk {
		part := ranges[i:min(i+arrivedChunk, len(ranges))]
		rows, err := d.selectTerms(ctx, fmt.Sprintf(`SELECT ?g ?layer ?rec ?kid WHERE { GRAPH <%s> { %s
  OPTIONAL { ?g <%slayer> ?layer } OPTIONAL { ?g <%sof> ?rec . ?g <%skeyid> ?kid } } }`, indexGraph, union(part, "arrived", "?g"), kNS, kNS, kNS))
		if err != nil {
			return nil, false, err
		}
		for _, row := range rows {
			delta[row["g"].Value] = deltaRow{row["layer"].Value, row["rec"].Value, row["kid"].Value}
		}
		rows, err = d.selectTerms(ctx, fmt.Sprintf(`SELECT DISTINCT ?c WHERE { GRAPH <%s> { %s } }`, indexGraph, union(part, "settled", "?c")))
		if err != nil {
			return nil, false, err
		}
		for _, row := range rows {
			settled[strings.TrimPrefix(row["c"].Value, oNS)] = true
		}
	}
	// A key the view did not trust brings every attestation by it that one of the view's registries holds
	// with its record, however long ago that arrived (ADR-025 D3.1).
	keyNew := map[string]bool{}
	if len(newKeys) > 0 {
		rv := make([]string, len(in.regs))
		for i, r := range in.regs {
			rv[i] = "<" + r + ">"
		}
		kv := make([]string, len(newKeys))
		for i, k := range newKeys {
			kv[i] = nqLit(k)
		}
		rows, err := d.selectTerms(ctx, fmt.Sprintf(`SELECT DISTINCT ?g ?rec ?kid WHERE { GRAPH <%s> { VALUES ?reg { %s } VALUES ?kid { %s }
  ?reg <%sattests> ?g . ?g <%skeyid> ?kid ; <%sof> ?rec . ?reg <%sholds> ?rec } }`, indexGraph, strings.Join(rv, " "), strings.Join(kv, " "), kNS, kNS, kNS, kNS))
		if err != nil {
			return nil, false, err
		}
		for _, row := range rows {
			delta[row["g"].Value] = deltaRow{"", row["rec"].Value, row["kid"].Value}
			keyNew[row["g"].Value] = true
		}
	}
	// New to the view: a graph a registry brought that no registry of the view had brought when it was
	// built (a record reaching a second registry, or one it already held, is nothing new).
	isNew := map[string]bool{}
	regOf := map[string]string{}
	for _, r := range in.regs {
		regOf[strings.TrimPrefix(r, kNS+"reg:")] = r
	}
	// The claims some registry holds waiting are read beside it: they do not depend on the delta.
	nektonRegs := in.nektonRegs()
	var wait []string
	if err := together(func() (err error) { wait, err = d.waiting(ctx, slot, nektonRegs); return }, func() error {
		return inChunks(slices.Sorted(maps.Keys(delta)), func(part []string) error {
			var vs strings.Builder
			for _, g := range part {
				vs.WriteString(" <" + g + ">")
				isNew[g] = true
			}
			rows, err := d.selectTerms(ctx, fmt.Sprintf(`SELECT ?g ?p ?n WHERE { GRAPH <%s> { VALUES ?g {%s } ?g ?p ?n FILTER(STRSTARTS(STR(?p), "%sarrived:")) } }`, indexGraph, vs.String(), kNS))
			if err != nil {
				return err
			}
			for _, row := range rows {
				reg, mine := regOf[strings.TrimPrefix(row["p"].Value, kNS+"arrived:")]
				if n, _ := strconv.Atoi(row["n"].Value); mine && n <= mark.builtAt[reg] {
					isNew[row["g"].Value] = false
				}
			}
			return nil
		})
	}); err != nil {
		return nil, false, err
	}

	var defAdd []string // graphs the view's record graph takes
	nektonNew, nektonAny := map[string]bool{}, map[string]bool{}
	attrNew := map[string]bool{} // claims gaining a trusted attribution
	for _, g := range slices.Sorted(maps.Keys(delta)) {
		row := delta[g]
		if row.rec == "" { // a record graph
			if strings.HasPrefix(g, npNS) {
				h := claimHex(g)
				nektonAny[h] = true
				if isNew[g] {
					nektonNew[h] = true
				}
			} else if isNew[g] && row.layer == "plankton" {
				defAdd = append(defAdd, g)
			}
			continue
		}
		if !trusted[row.kid] || !(isNew[g] || keyNew[g]) {
			continue
		}
		if strings.HasPrefix(row.rec, npNS) {
			attrNew[claimHex(row.rec)] = true
		} else {
			defAdd = append(defAdd, g)
		}
	}

	// Which chains resolved. The kernel of each registry said so when it was read; of the claims every
	// registry holds waiting, the kernel's union of the slot's registries settles those whose seed or
	// predecessor arrived in the delta (decision 2 of the ADR's build: not on every patch).
	hexes0 := map[string]bool{}
	for _, set := range []map[string]bool{nektonNew, nektonAny, attrNew, settled} {
		for h := range set {
			hexes0[h] = true
		}
	}
	for _, h := range wait {
		hexes0[h] = true
	}
	h0 := setList(hexes0)
	var chain, links map[string]chainRow
	var kRes map[string]bool
	if err := together(
		func() (err error) { chain, err = d.rowsIn(ctx, chainIRI(slot), h0); return },
		func() (err error) { links, err = d.rowsIn(ctx, linksGraph, h0); return },
		func() (err error) { kRes, err = d.kernelResolved(ctx, nektonRegs, h0); return },
	); err != nil {
		return nil, false, err
	}
	// Arrived, for the union's question: in the delta, or held waiting until now and settled by a kernel.
	arrived := map[string]bool{}
	for h := range nektonAny {
		arrived[h] = true
	}
	for h := range settled {
		arrived[h] = true
	}
	var deferOnly []string
	for _, h := range wait {
		if kRes[h] {
			arrived[h] = true
		} else {
			deferOnly = append(deferOnly, h)
		}
	}
	unionRes := map[string]bool{}
	if len(deferOnly) > 0 {
		ask := false
		for _, h := range deferOnly {
			if arrived[h] || arrived[links[h].scope] || (links[h].prev != "" && arrived[links[h].prev]) {
				ask = true
				break
			}
		}
		if ask {
			var dirs []string
			for _, in := range in.inputs {
				if binaries.Exists(in.NektonDir) {
					dirs = append(dirs, in.NektonDir)
				}
			}
			if len(dirs) > 0 {
				u, err := nregistry.OpenUnion(dirs...)
				if err != nil {
					return nil, false, fmt.Errorf("settling the claims every registry holds waiting: %w", err)
				}
				for _, h := range deferOnly {
					if _, ok := u.Claim("sha256:" + h); ok {
						unionRes[h] = true
					}
				}
			}
		}
	}
	inChain := func(h string) bool { return chain[h].any }
	resolved := func(h string) bool { return inChain(h) || kRes[h] || unionRes[h] }
	admitted := map[string]bool{} // scoped claims whose chain resolved now and was not in the chain graph
	for _, h := range h0 {
		if !inChain(h) && resolved(h) && links[h].scope != "" {
			admitted[h] = true
		}
	}
	// A prev of an admitted claim that is in the chain graph already, for positions.
	need := map[string]bool{}
	for h := range admitted {
		if p := links[h].prev; p != "" && !admitted[p] && !chain[p].any {
			need[p] = true
		}
	}
	if len(need) > 0 {
		more, err := d.rowsIn(ctx, chainIRI(slot), setList(need))
		if err != nil {
			return nil, false, err
		}
		for h, r := range more {
			chain[h] = r
		}
	}
	posOf := map[string]int{}
	var pos func(h string, depth int) int
	pos = func(h string, depth int) int {
		if p, ok := posOf[h]; ok {
			return p
		}
		if r, ok := chain[h]; ok && r.any && !admitted[h] {
			return r.pos
		}
		l := links[h]
		switch {
		case !admitted[h] || depth > len(admitted)+1:
			return -1
		case l.genesis || l.scope == h:
			posOf[h] = 0
			return 0
		case l.prev == "":
			return -1
		}
		p := pos(l.prev, depth+1)
		if p >= 0 {
			p++
		}
		posOf[h] = p
		return p
	}
	for h := range admitted {
		pos(h, 0)
	}

	// The nanopublication dataset grows by the claims a trusted key signed that arrived or were co-signed,
	// whether or not their chain resolves: their record graphs are data like any imported graph.
	t0 := map[string]bool{}
	for h := range nektonNew {
		t0[h] = true
	}
	for h := range attrNew {
		t0[h] = true
	}
	for h := range admitted {
		t0[h] = true
	}
	recGraphOf := func(h string) string { return nanopub.RecordBase("sha256:" + h) }
	recIDs := func(set map[string]bool) []string {
		var out []string
		for _, h := range setList(set) {
			out = append(out, recGraphOf(h))
		}
		return out
	}
	recs, err := d.recordsOf(ctx, in.regs, trusted, recIDs(t0))
	if err != nil {
		return nil, false, err
	}
	var namedAdd []string
	tn := map[string]bool{} // touched claims that have a node: resolved, with a trusted signature
	for _, h := range setList(t0) {
		x := recs[recGraphOf(h)]
		if x == nil || len(x.attr) == 0 {
			continue
		}
		namedAdd = append(namedAdd, x.named()...)
		if resolved(h) {
			tn[h] = true
		}
	}

	// ADR-025 D2: the scopes the delta touches (D2.3 step 2). A scope is touched when a claim of it arrived, was
	// admitted or settled, or gained an attestation by a trusted key (its identity's rows moved), and when a node
	// of the delta names one of its claims in replaces from another scope (kton-review R1).
	old := mark.listed
	touchHex := map[string]bool{}
	for _, set := range []map[string]bool{nektonAny, settled, admitted} {
		for h := range set {
			touchHex[h] = true
		}
	}
	for _, row := range delta {
		if strings.HasPrefix(row.rec, npNS) && trusted[row.kid] {
			touchHex[claimHex(row.rec)] = true
		}
	}
	rx, err := d.replacesOf(ctx, setList(tn), false)
	if err != nil {
		return nil, false, err
	}
	var newPairs []replacePair
	storedRows, err := d.selectCSV(ctx, url.Values{"query": {fmt.Sprintf(`SELECT ?x ?t WHERE { GRAPH <%s> { ?x <%s> ?t } }`, chainIRI(slot), replacedFromP)}})
	if err != nil {
		return nil, false, err
	}
	var pairs []replacePair
	xs := map[string]bool{}
	for _, r := range storedRows {
		p := replacePair{x: strings.TrimPrefix(r["x"], oNS), from: scopeFromIRI(r["t"])}
		pairs = append(pairs, p)
		xs[p.x] = true
	}
	missing := map[string]bool{}
	for h := range touchHex {
		missing[h] = true
	}
	for _, p := range rx {
		missing[p[0]], missing[p[1]], xs[p[1]] = true, true, true
	}
	for h := range xs {
		missing[h] = true
	}
	for h := range missing {
		if _, ok := links[h]; ok {
			delete(missing, h)
		}
	}
	if len(missing) > 0 {
		more, err := d.rowsIn(ctx, linksGraph, setList(missing))
		if err != nil {
			return nil, false, err
		}
		for h, r := range more {
			links[h] = r
		}
	}
	// A claim's scope as its envelope states it (the links graph); a claim with none is unscoped.
	scopeOf := func(h string) string {
		if s := links[h].scope; s != "" {
			return s
		}
		return Unscoped
	}
	for _, p := range rx {
		np := replacePair{x: p[1], from: scopeOf(p[0])}
		newPairs = append(newPairs, np)
		pairs = append(pairs, np)
	}
	// Whether a replaced claim resolves in the view: admitted now, in the chain graph, or held resolved by a kernel.
	inChainX, kx := map[string]chainRow{}, map[string]bool{}
	if len(xs) > 0 {
		if inChainX, err = d.rowsIn(ctx, chainIRI(slot), setList(xs)); err != nil {
			return nil, false, err
		}
		if kx, err = d.kernelResolved(ctx, nektonRegs, setList(xs)); err != nil {
			return nil, false, err
		}
	}
	resolvedX := func(h string) bool { return admitted[h] || inChainX[h].any || kx[h] || resolved(h) }
	cross := crossScopes(pairs, scopeOf, resolvedX)
	touched := map[string]bool{}
	for h := range touchHex {
		touched[scopeOf(h)] = true
	}
	for _, p := range newPairs {
		if resolvedX(p.x) && scopeOf(p.x) != p.from {
			touched[scopeOf(p.x)] = true
		}
	}
	seedsIn := map[string]bool{}
	for h := range nektonAny {
		if links[h].genesis {
			seedsIn[h] = true
		}
	}

	// The identities of the touched scopes (D2.1): heads from the chain graph and what this patch admits, the
	// attestation rows of the reader's registries under its trusted keys.
	// A scope replaced into from other scopes names theirs too (crossIdentity).
	idScopes := map[string]bool{}
	for s := range touched {
		idScopes[s] = true
		for _, f := range cross[s] {
			idScopes[f] = true
		}
	}
	headSet := map[string]map[string]bool{}
	var scoped []string
	for s := range idScopes {
		if s != Unscoped {
			scoped = append(scoped, oNS+s)
			headSet[s] = map[string]bool{}
		}
	}
	if err := inChunks(slices.Sorted(slices.Values(scoped)), func(part []string) error {
		rows, err := d.selectCSV(ctx, url.Values{"query": {fmt.Sprintf(`SELECT ?s ?c WHERE { GRAPH <%[1]s> { VALUES ?s {%[2]s } ?c <%[3]sscope> ?s FILTER NOT EXISTS { ?d <%[3]sprev> ?c } } }`,
			chainIRI(slot), iriList("", part), nkNS)}})
		if err != nil {
			return err
		}
		for _, r := range rows {
			if hs := headSet[strings.TrimPrefix(r["s"], oNS)]; hs != nil {
				hs[strings.TrimPrefix(r["c"], oNS)] = true
			}
		}
		return nil
	}); err != nil {
		return nil, false, err
	}
	for a := range admitted {
		if hs := headSet[links[a].scope]; hs != nil {
			hs[a] = true
		}
	}
	for a := range admitted {
		if hs := headSet[links[a].scope]; hs != nil && links[a].prev != "" {
			delete(hs, links[a].prev)
		}
	}
	touchedList := slices.Sorted(maps.Keys(touched))
	att, err := d.attestRows(ctx, nektonRegs, slices.Sorted(maps.Keys(idScopes)), trusted)
	if err != nil {
		return nil, false, err
	}
	// The reader graph's metadata of the graphs the touched scopes list now: carried over by a derive, and the
	// claim count the copy threshold reads.
	labelsG := mark.reader
	oldMeta := map[string][]Quad{}
	var oldGraphs []string
	for s := range touched {
		if g := old[s].graph; g != "" {
			oldGraphs = append(oldGraphs, g)
		}
	}
	for s := range seedsIn {
		if g := old[s].graph; g != "" {
			oldGraphs = append(oldGraphs, g)
		}
	}
	if err := inChunks(slices.Compact(slices.Sorted(slices.Values(oldGraphs))), func(part []string) error {
		rows, err := d.selectTerms(ctx, fmt.Sprintf(`SELECT ?g ?p ?o WHERE { GRAPH <%s> { VALUES ?g {%s } ?g ?p ?o } }`, labelsG, iriValues(part)))
		if err != nil {
			return err
		}
		for _, r := range rows {
			oldMeta[r["g"].Value] = append(oldMeta[r["g"].Value], Quad{S: r["g"], P: r["p"], O: r["o"]})
		}
		return nil
	}); err != nil {
		return nil, false, err
	}
	claimsIn := func(g string) int {
		for _, q := range oldMeta[g] {
			if q.P.Value == nkNS+"claims" {
				n, _ := strconv.Atoi(q.O.Value)
				return n
			}
		}
		return 0
	}
	plans := map[string]*scopePlan{}
	headsOf := map[string][]string{} // the heads each plan's identity names
	var ids []string
	for _, s := range touchedList {
		o := old[s]
		if len(att[s]) == 0 && o.graph == "" {
			continue // no trusted key verifies a claim of it here: no node, no graph
		}
		var hs []string
		if s != Unscoped {
			hs = slices.Sorted(maps.Keys(headSet[s]))
		}
		pub := identityOf(d.domain(), in.built.fingerprint, s, hs, att[s], "")
		p := &scopePlan{scope: s, old: o, public: pub, identity: pub}
		headsOf[s] = hs
		large := o.graph != "" && claimsIn(o.graph) >= shareMaxClaims
		if p.private = cross[s] != nil || o.private || large || shareNothing || len(att[s]) == 0; p.private {
			p.identity = identityOf(d.domain(), in.built.fingerprint, s, hs, att[s], slot)
			if from := cross[s]; from != nil {
				heads := map[string][]string{}
				for _, f := range from {
					heads[f] = slices.Collect(maps.Keys(headSet[f]))
				}
				p.identity = crossIdentity(p.identity, from, heads, att)
			}
		}
		if o.graph != "" && p.identity == o.identity {
			continue // its graph stays as it is
		}
		plans[s] = p
		ids = append(ids, p.identity, o.identity)
	}

	// D2.3 step 3 under the identity locks (D2.5), held until the mark lists what is adopted or derived.
	unlockIDs, err := d.lockIdentities(ids)
	if err != nil {
		return nil, false, err
	}
	defer unlockIDs()
	var want, oldListed []string
	for _, p := range plans {
		if !p.private {
			want = append(want, p.identity)
		}
		if p.old.graph != "" {
			oldListed = append(oldListed, p.old.graph)
		}
	}
	reg, err := d.registered(ctx, want)
	if err != nil {
		return nil, false, err
	}
	var cands []string
	for _, gs := range reg {
		cands = append(cands, gs...)
	}
	signersOf, err := d.signersIn(ctx, slices.Sorted(slices.Values(cands)))
	if err != nil {
		return nil, false, err
	}
	elsewhere, err := d.listedElsewhere(ctx, slot, oldListed)
	if err != nil {
		return nil, false, err
	}
	var refused []string
	derive := false
	for _, s := range slices.Sorted(maps.Keys(plans)) {
		p := plans[s]
		for _, g := range reg[p.identity] {
			if untrustedSigner(signersOf[g], trusted) != "" {
				refused = append(refused, g)
				continue
			}
			p.action, p.graph = planAdopt, g
			break
		}
		if p.graph != "" {
			continue
		}
		derive = true
		// A graph is patched in place only while no other mark lists it and no query of a reader that listed it
		// before is still reading it (kton-review F1 on #342).
		busy := false
		if p.old.graph != "" && !elsewhere[p.old.graph] {
			if busy, err = d.inFlight(ctx, p.old.graph, slot); err != nil {
				return nil, false, err
			}
		}
		if p.old.graph != "" && elsewhere[p.old.graph] && !p.private && !keepSharingGrowth {
			// A scope that grows while another reader lists its graph becomes this reader's own: copied once here and
			// patched in place from then on, as a large one is. Shared, every arrival copied the whole graph for the
			// others to adopt and dropped the old one (twice the graph in the write-ahead log per claim, ~9 MB for a
			// scope of 1000 claims); the other reader, left the only one to list the old graph, patches that in place.
			p.private = true
			p.identity = identityOf(d.domain(), in.built.fingerprint, s, headsOf[s], att[s], slot)
			grownPrivate.Add(1)
		}
		switch {
		case p.old.graph == "":
			p.action, p.graph = planBuild, newSharedIRI()
		case elsewhere[p.old.graph] || busy:
			p.action, p.graph = planCopy, newSharedIRI()
		default:
			p.action, p.graph = planInPlace, p.old.graph
		}
		p.edit = &graphEdit{del: map[string]Quad{}, ins: map[string]Quad{}}
		p.side = map[string]Quad{}
	}
	refusedGraphs.Add(int64(len(refused)))

	e := edits{}
	var view []Quad
	spans := map[string]claimSpan{}
	born := map[string]string{} // claims that get a node now, by the scope they are in
	if derive {
		// The neighbours (ADR-022 D1.2): the claims a touched claim replaces, whose nk:replacedBy it may
		// change, and every claim that replaces a claim whose node is taken, which its nk:replacedBy needs.
		graphsOf := func(set map[string]*recGraphs, hs map[string]bool) []string {
			var gs []string
			for h := range hs {
				if x := set[recGraphOf(h)]; x != nil && len(x.attr) > 0 {
					gs = append(gs, x.named()...)
				}
			}
			sort.Strings(gs)
			return gs
		}
		tq, err := d.quadsOf(ctx, graphsOf(recs, tn))
		if err != nil {
			return nil, false, err
		}
		out := map[string]bool{} // the claims whose nodes the patch takes
		for h := range tn {
			out[h] = true
		}
		for _, x := range replacesIn(tq) {
			out[x] = true
		}
		in2 := map[string]bool{}
		for h := range out {
			in2[h] = true
		}
		if len(out) > 0 {
			var xs []string
			for _, h := range setList(out) {
				xs = append(xs, oNS+h)
			}
			if err := inChunks(xs, func(part []string) error {
				var vs strings.Builder
				for _, x := range part {
					vs.WriteString(" <" + x + ">")
				}
				rows, err := d.selectCSV(ctx, url.Values{"query": {fmt.Sprintf(`SELECT DISTINCT ?r WHERE { GRAPH <%s> { VALUES ?x {%s } ?r <%sreplaces> ?x } }`, claimsIRI(slot), vs.String(), nkNS)}})
				if err != nil {
					return err
				}
				for _, r := range rows {
					in2[strings.TrimPrefix(r["r"], oNS)] = true
				}
				return nil
			}); err != nil {
				return nil, false, err
			}
		}
		// Whoever the input names, with its record read now when it was not read above.
		var extra []string
		for h := range in2 {
			if recs[recGraphOf(h)] == nil {
				extra = append(extra, recGraphOf(h))
			}
		}
		if len(extra) > 0 {
			more, err := d.recordsOf(ctx, in.regs, trusted, extra)
			if err != nil {
				return nil, false, err
			}
			for g, x := range more {
				recs[g] = x
			}
		}
		ci := map[string]bool{} // the input claims that are resolved and have a trusted signature
		for h := range in2 {
			if x := recs[recGraphOf(h)]; x != nil && len(x.attr) > 0 {
				ci[h] = true
			}
		}
		// A claim's own record may be resolved only through the chain graph (an old one).
		need := map[string]bool{}
		for h := range ci {
			if _, ok := chain[h]; !ok {
				need[h] = true
			}
		}
		if len(need) > 0 {
			more, err := d.rowsIn(ctx, chainIRI(slot), setList(need))
			if err != nil {
				return nil, false, err
			}
			for h, r := range more {
				chain[h] = r
			}
			kr, err := d.kernelResolved(ctx, nektonRegs, setList(need))
			if err != nil {
				return nil, false, err
			}
			for h := range kr {
				kRes[h] = true
			}
		}
		for h := range ci {
			if !resolved(h) {
				delete(ci, h)
				delete(out, h)
			}
		}
		quads, err := d.quadsOf(ctx, graphsOf(recs, ci))
		if err != nil {
			return nil, false, err
		}
		pl := map[string]chainLink{}
		pp := map[string]int{}
		for h := range ci {
			if admitted[h] {
				pl[h] = chainLink{links[h].scope, links[h].prev}
				pp[h] = posOf[h]
			} else if r := chain[h]; r.any {
				pl[h] = chainLink{r.scope, r.prev}
				pp[h] = r.pos
			}
		}
		view, spans = projectClaimsSpans(quads, pl, pp, func(h string) bool { return ci[h] }, in.vc)

		// What each claim whose node is taken was before the patch.
		had := map[string]bool{}
		if len(out) > 0 {
			var xs []string
			for _, h := range setList(out) {
				xs = append(xs, oNS+h)
			}
			if err := inChunks(xs, func(part []string) error {
				var vs strings.Builder
				for _, x := range part {
					vs.WriteString(" <" + x + ">")
				}
				rows, err := d.selectCSV(ctx, url.Values{"query": {fmt.Sprintf(`SELECT DISTINCT ?c WHERE { GRAPH <%s> { VALUES ?c {%s } ?c a <%sClaim> } }`, claimsIRI(slot), vs.String(), nkNS)}})
				if err != nil {
					return err
				}
				for _, r := range rows {
					had[strings.TrimPrefix(r["c"], oNS)] = true
				}
				return nil
			}); err != nil {
				return nil, false, err
			}
		}

		// Each derived scope's edit, read against the graph the reader lists for it now. A node of a scope whose
		// identity did not move cannot change (the identity is sound): one that does fails the patch, which the
		// full build then does.
		oldNodes := map[string][]string{}
		sharedIdx := map[int]bool{}
		for _, sp := range spans {
			for _, i := range sp.shared {
				sharedIdx[i] = true
			}
		}
		stray := map[string]*scopePlan{}
		target := func(g string) *scopePlan {
			if p := plans[g]; p != nil {
				return p
			}
			if stray[g] == nil {
				stray[g] = &scopePlan{scope: g, old: old[g], edit: &graphEdit{del: map[string]Quad{}, ins: map[string]Quad{}}, side: map[string]Quad{}}
			}
			return stray[g]
		}
		for _, h := range setList(out) {
			sp, ok := spans[h]
			if !ok {
				continue
			}
			g := ""
			for i := sp.start; i < sp.end; i++ {
				if !sharedIdx[i] {
					g = view[i].G
					break
				}
			}
			p := target(g)
			isBorn := !had[h]
			if isBorn {
				born[h] = g
			} else {
				oldNodes[g] = append(oldNodes[g], oNS+h)
			}
			if p.edit == nil {
				continue // adopted: another reader derived it
			}
			for i := sp.start; i < sp.end; i++ {
				q := view[i]
				q.G = ""
				switch {
				case sharedIdx[i]:
					if isBorn {
						p.side[quadKey(q)] = q
					}
				case q.S.Value == oNS+h, isBorn:
					p.edit.ins[quadKey(q)] = q
				}
			}
		}
		for _, s := range slices.Sorted(maps.Keys(oldNodes)) {
			p := target(s)
			if p.edit == nil || p.old.graph == "" {
				continue
			}
			if err := inChunks(oldNodes[s], func(part []string) error {
				rows, err := d.selectTerms(ctx, fmt.Sprintf(`SELECT ?s ?p ?o WHERE { GRAPH <%s> { VALUES ?s {%s } ?s ?p ?o } }`, p.old.graph, iriValues(part)))
				if err != nil {
					return err
				}
				for _, r := range rows {
					q := Quad{S: r["s"], P: r["p"], O: r["o"]}
					p.edit.del[quadKey(q)] = q
				}
				return nil
			}); err != nil {
				return nil, false, err
			}
		}
		for _, p := range append(slices.Collect(maps.Values(plans)), slices.Collect(maps.Values(stray))...) {
			if p.edit != nil {
				for k := range p.edit.del {
					if _, both := p.edit.ins[k]; both {
						delete(p.edit.del, k)
						delete(p.edit.ins, k)
					}
				}
			}
		}
		// A node of a scope whose identity did not move must come out of its projection as it is (the identity
		// is sound); one that does not fails the patch, and the view is built whole.
		for _, sc := range slices.Sorted(maps.Keys(stray)) {
			if x := stray[sc].edit; len(x.del)+len(x.ins)+len(stray[sc].side) > 0 {
				return nil, false, fmt.Errorf("the patch changes scope %s, whose identity did not move", sc)
			}
		}
	}
	for _, s := range slices.Sorted(maps.Keys(plans)) {
		if p := plans[s]; p.action == planBuild && len(p.edit.ins) == 0 {
			delete(plans, s) // no node after all: nothing to list
		}
	}
	for _, p := range plans {
		switch p.action {
		case planAdopt:
			adopted.Add(1)
		case planInPlace:
			derivedInPlace.Add(1)
		case planCopy:
			derivedCopies.Add(1)
		case planBuild:
			builtScopes.Add(1)
		}
	}

	// A key that signs its first claim node of the view gets its name and tier in the label graph (ADR-025
	// D1), as the configuration gives them now; an adopted graph's signers too. A label graph written from other
	// names or tiers (a rename, a key that joined) is written again, as a new generation (labels.go), in the patch's
	// own update, so the answer to the query that brought the new records already carries the new names (kton-review
	// N1 on #332). Under the patch
	// gate a claim node never loses a signer (no key leaves, no registry loses records), so the keys that sign a
	// node afterwards are those that signed one before and those the patch writes.
	relabelAll := mark.labels != in.built.labels
	newKids := map[string]bool{}
	for _, q := range view {
		if q.P.Value == nkNS+"signer" && q.G != "" {
			if kid, ok := strings.CutPrefix(q.O.Value, agentNS); ok {
				newKids[kid] = true
			}
		}
	}
	for _, p := range plans {
		if p.action == planAdopt {
			for _, k := range signersOf[p.graph] {
				newKids[k] = true
			}
		}
	}
	if relabelAll {
		rows, err := d.selectTerms(ctx, fmt.Sprintf(`SELECT DISTINCT ?a WHERE { GRAPH <%s> { ?c a <%sClaim> ; <%ssigner> ?a } }`, claimsIRI(slot), nkNS, nkNS))
		if err != nil {
			return nil, false, err
		}
		for _, r := range rows {
			if kid, ok := strings.CutPrefix(r["a"].Value, agentNS); ok {
				newKids[kid] = true
			}
		}
		if err := d.labelEdits(ctx, labelsG, e, labelsFor(setList(newKids), in.vc.Signers)); err != nil {
			return nil, false, err
		}
	} else if labels := labelsFor(setList(newKids), in.vc.Signers); len(labels) > 0 {
		have, err := d.presentIn(ctx, labelsG, labels)
		if err != nil {
			return nil, false, err
		}
		for _, q := range labels {
			if !have[quadKey(q)] {
				e.insert(labelsG, q)
			}
		}
	}

	// The chain graph: each admitted claim's place, the claims still waiting, by scope, and what the delta's nodes
	// replace (kton-review R1).
	chainG := chainIRI(slot)
	for _, h := range setList(admitted) {
		l, n := links[h], oNS+h
		e.insert(chainG, triple(n, kv.Scope, iri(oNS+l.scope)))
		if l.prev != "" {
			e.insert(chainG, triple(n, kv.Prev, iri(oNS+l.prev)))
		}
		if l.genesis {
			e.insert(chainG, triple(n, kv.Genesis, typed("true", xsdNS+"boolean")))
		}
		if p := posOf[h]; p >= 0 {
			e.insert(chainG, triple(n, kv.Position, typed(strconv.Itoa(p), xsdInteger)))
		}
	}
	for _, q := range pairTriples(newPairs) {
		e.insert(chainG, q)
	}
	remaining := map[string]int{}
	for _, h := range deferOnly {
		if !unionRes[h] && links[h].scope != "" {
			remaining[links[h].scope]++
		}
	}
	oldCounts, err := d.selectTerms(ctx, fmt.Sprintf(`SELECT ?s ?o WHERE { GRAPH <%s> { ?s <%sunresolved> ?o } }`, chainG, kNS))
	if err != nil {
		return nil, false, err
	}
	for _, r := range oldCounts {
		e.remove(chainG, Quad{S: r["s"], P: iri(kNS + "unresolved"), O: r["o"]})
	}
	for s, n := range remaining {
		e.insert(chainG, triple(oNS+s, kNS+"unresolved", typed(strconv.Itoa(n), xsdInteger)))
	}

	// Scope metadata (in the reader graph): of every graph a touched scope lists now, and the sources of every
	// scope whose seed a registry brought (a second registry's copy of a seed adds its name).
	bornCount := map[string]int{}
	newLabel, newParent := map[string]Term{}, map[string]Term{}
	for h, g := range born {
		if g != h { // a scope's seed is in its graph and is not one of its claims
			bornCount[g]++
		}
		sp := spans[h]
		for i := sp.start; i < sp.end; i++ {
			q := view[i]
			if q.S.Value != oNS+h || g != h {
				continue
			}
			switch q.P.Value {
			case rdfsLbl:
				newLabel[g] = q.O
			case kv.Parent:
				newParent[g] = q.O
			}
		}
	}
	adoptedGraphs := map[string]string{}
	for _, p := range plans {
		if p.action == planAdopt {
			adoptedGraphs[p.graph] = p.scope
		}
	}
	stored, err := d.describeStored(ctx, adoptedGraphs)
	if err != nil {
		return nil, false, err
	}
	metaScopes := map[string]bool{}
	for s := range plans {
		metaScopes[s] = true
	}
	for s := range seedsIn {
		if old[s].graph != "" {
			metaScopes[s] = true
		}
	}
	var seedsOf []string
	for s := range metaScopes {
		if s != Unscoped {
			seedsOf = append(seedsOf, s)
		}
	}
	sourcesNow, err := d.sourcesOf(ctx, in, slices.Sorted(slices.Values(seedsOf)))
	if err != nil {
		return nil, false, err
	}
	described := map[string]ClaimGraph{}
	for _, s := range slices.Sorted(maps.Keys(metaScopes)) {
		p, g := plans[s], old[s].graph
		var m storedMeta
		if p != nil && p.action == planAdopt {
			m = stored[p.graph]
		} else {
			for _, q := range oldMeta[g] {
				t := q.O
				switch q.P.Value {
				case nkNS + "claims":
					m.claims, _ = strconv.Atoi(q.O.Value)
				case rdfsLbl:
					m.label = &t
				case kv.Parent:
					m.parent = &t
				}
			}
			m.claims += bornCount[s]
			if t, ok := newLabel[s]; ok {
				m.label = &t
			}
			if t, ok := newParent[s]; ok {
				m.parent = &t
			}
		}
		if p != nil {
			g = p.graph
		}
		// Always, in the order of the inputs, as a full build names them.
		want := metaQuads(g, s, m.claims, m.label, m.parent, sourcesNow[s])
		for _, q := range oldMeta[old[s].graph] {
			e.remove(labelsG, q)
		}
		for _, q := range want {
			e.insert(labelsG, q)
		}
		described[g] = describeGraphs(want)[0]
	}
	e.settle()

	// One update: the plankton records into the view's record graph, each scope graph's derive and its
	// registration, the union of the claims edited by what the graphs it lists gave up and took, the chain and
	// reader graphs, and the mark with the graphs it lists and the states they have now.
	v, m := "<"+viewIRI(slot)+">", "<"+markIRI(slot)+">"
	var u strings.Builder
	defHash := mark.defHash
	if len(defAdd) > 0 {
		sort.Strings(defAdd)
		u.WriteString("INSERT { GRAPH " + v + " { ?s ?p ?o } } WHERE { VALUES ?g {")
		for _, g := range defAdd {
			u.WriteString(" <" + g + ">")
		}
		u.WriteString(" } GRAPH ?g { ?s ?p ?o } } ;\n")
		defHash = core.HashBytes([]byte(mark.defHash + "\n" + strings.Join(defAdd, "\n")))
	}
	listedAfter := map[string]bool{}
	for s, l := range old {
		if plans[s] == nil {
			listedAfter[l.graph] = true
		}
	}
	var regs strings.Builder
	unionDel, unionIns := map[string]Quad{}, map[string]Quad{}
	var movedGraphs [][2]string
	var byEdit, gone []string
	var adoptedList []string
	for _, p := range plans {
		if p.action == planAdopt {
			adoptedList = append(adoptedList, p.graph)
		}
	}
	from, err := d.derivedFrom(ctx, adoptedList)
	if err != nil {
		return nil, false, err
	}
	for _, s := range slices.Sorted(maps.Keys(plans)) {
		p := plans[s]
		listedAfter[p.graph] = true
		g := "<" + p.graph + ">"
		switch p.action {
		case planAdopt:
			switch {
			case p.old.graph != "" && from[p.graph] == p.old.graph:
				byEdit = append(byEdit, p.graph) // derived on a copy of the graph this reader lists
				adoptedByEdit.Add(1)
			case p.old.graph != "":
				movedGraphs = append(movedGraphs, [2]string{p.old.graph, p.graph}, [2]string{sideIRI(p.old.graph), sideIRI(p.graph)})
			default:
				movedGraphs = append(movedGraphs, [2]string{kNS + "none", p.graph}, [2]string{kNS + "none", sideIRI(p.graph)})
			}
		case planCopy:
			u.WriteString("ADD SILENT <" + p.old.graph + "> TO " + g + " ;\nADD SILENT <" + sideIRI(p.old.graph) + "> TO <" + sideIRI(p.graph) + "> ;\n")
			// The edit is kept beside the copy, for the readers that list its source and adopt it.
			for x, set := range map[string]map[string]Quad{delIRI(p.graph): p.edit.del, insIRI(p.graph): p.edit.ins, sideInsIRI(p.graph): p.side} {
				if len(set) > 0 {
					u.WriteString("INSERT DATA { GRAPH <" + x + "> {\n" + sortedLines(set) + "} } ;\n")
				}
			}
			regs.WriteString("<" + p.graph + "> <" + derivedFromP + "> <" + p.old.graph + "> .\n")
		case planInPlace:
			// Its content moves on: an edit recorded from a source no longer leads to it.
			u.WriteString("DELETE WHERE { GRAPH <" + sharedGraph + "> { " + g + " ?p ?o } } ;\n")
			for _, x := range []string{delIRI(p.graph), insIRI(p.graph), sideInsIRI(p.graph)} {
				u.WriteString("DROP SILENT GRAPH <" + x + "> ;\n")
			}
		}
		if p.edit != nil {
			if len(p.edit.del) > 0 {
				u.WriteString("DELETE DATA { GRAPH " + g + " {\n" + sortedLines(p.edit.del) + "} } ;\n")
			}
			if len(p.edit.ins) > 0 {
				u.WriteString("INSERT DATA { GRAPH " + g + " {\n" + sortedLines(p.edit.ins) + "} } ;\n")
			}
			if len(p.side) > 0 {
				u.WriteString("INSERT DATA { GRAPH <" + sideIRI(p.graph) + "> {\n" + sortedLines(p.side) + "} } ;\n")
			}
			maps.Copy(unionDel, p.edit.del)
			maps.Copy(unionIns, p.edit.ins)
			maps.Copy(unionIns, p.side)
			regs.WriteString(registration(p.graph, s, p.identity))
		}
		if p.old.graph != "" && p.old.graph != p.graph {
			// Released. A query of this reader that prepared before may still read it; when no other mark lists it,
			// it is unregistered here and emptied once no such query is in flight (dropPending).
			regs.WriteString(releasedBy(p.old.graph, slot))
			if !elsewhere[p.old.graph] {
				gone = append(gone, p.old.graph)
				u.WriteString(unregisterPending(p.old.graph))
			}
		}
	}
	if regs.Len() > 0 {
		// Registered only while the store is the one this patch read (epoch.go): a derive written into a store
		// emptied meanwhile is partial, and nobody may adopt it.
		u.WriteString(whileEpoch(in.built.epoch, sharedGraph, regs.String()) + " ;\n")
	}
	var listed []string
	for g := range listedAfter {
		listed = append(listed, g, sideIRI(g))
	}
	slices.Sort(listed)
	unionEdit(&u, slot, unionDel, unionIns, movedGraphs, byEdit, listed)
	oldHash := maps.Clone(mark.hash)
	// A scope that moves to another graph moves the reader graph to a new generation (kton-review F2 on #342): a query
	// that prepared before keeps the one its dataset names, whose metadata describes the graphs it lists. The old
	// generation is emptied once no query of this reader reads it (dropPending).
	var unmarked []string // (subject predicate) pairs whose lines leave the mark
	unmark := func(s, p string) { unmarked = append(unmarked, " ("+s+" <"+p+">)") }
	readerNow := labelsG
	// Labels written from other names or tiers go into a new generation too: the one a query of another
	// configuration prepared on keeps the labels it was written with (labels.go).
	if relabelAll {
		readerNow = newReaderIRI(slot)
	}
	for _, p := range plans {
		if p.old.graph != "" && p.graph != p.old.graph && readerNow == labelsG {
			readerNow = newReaderIRI(slot)
		}
	}
	if readerNow != labelsG {
		u.WriteString("ADD SILENT <" + labelsG + "> TO <" + readerNow + "> ;\n")
		if x := e[labelsG]; x != nil {
			e[readerNow] = x
			delete(e, labelsG)
		} else {
			e.of(readerNow)
		}
		oldHash[readerNow] = oldHash[labelsG]
		gone = append(gone, labelsG)
		u.WriteString("INSERT DATA { GRAPH <" + sharedGraph + "> { " + releasedBy(labelsG, slot) + "<" + labelsG + "> <" + dropPendingP + "> \"true\" . } } ;\n")
		unmark("<"+labelsG+">", kNS+"hash")
		unmark(v, readerP)
	}
	newHash := map[string]string{}
	for _, g := range slices.Sorted(maps.Keys(e)) {
		x := e[g]
		if len(x.del) > 0 {
			u.WriteString("DELETE DATA { GRAPH <" + g + "> {\n" + sortedLines(x.del) + "} } ;\n")
		}
		if len(x.ins) > 0 {
			u.WriteString("INSERT DATA { GRAPH <" + g + "> {\n" + sortedLines(x.ins) + "} } ;\n")
		}
		newHash[g] = nextState(oldHash[g], x)
	}
	if relabelAll {
		unmark(v, kNS+"labels")
	}
	// A view seeded from its predecessor names the predecessor's keys and inputs until here (ADR-025 D3).
	reinputs := mark.trusts != in.built.trusts || mark.inputs != in.built.inputs
	if reinputs {
		unmark(v, kNS+"trusts")
		unmark(v, kNS+"inputs")
	}
	unmark(v, kNS+"key")
	unmark(v, kNS+"defHash")
	// Only the registries that brought something get a new builtAt: the others' stands (their generation is
	// what the gate above required, so builtGen stands too), and a patch over a few moved registries of a
	// large union does not rewrite a line per registry.
	// A registry that joined gets both, as from 0 (ADR-025 D3).
	var moved, joined []string
	for _, r := range in.regs {
		if at, has := mark.builtAt[r]; !has || at != in.built.arrivals[r] {
			moved = append(moved, r)
		}
		if _, has := mark.builtGen[r]; !has {
			joined = append(joined, r)
		}
	}
	for _, r := range moved {
		unmark("<"+r+">", kNS+"builtAt")
	}
	for _, g := range slices.Sorted(maps.Keys(newHash)) {
		unmark("<"+g+">", kNS+"hash")
	}
	var unlisted []string
	for _, s := range slices.Sorted(maps.Keys(plans)) {
		if g := plans[s].old.graph; g != "" {
			unlisted = append(unlisted, g)
		}
	}
	// What the mark says no longer, in two statements rather than one per line (PLAN finding 33): nothing in this
	// update reads the mark before the lines that replace them.
	if len(unmarked) > 0 {
		u.WriteString("DELETE { GRAPH " + m + " { ?s ?p ?x } } WHERE { VALUES (?s ?p) {" + strings.Join(unmarked, "") + " } GRAPH " + m + " { ?s ?p ?x } } ;\n")
	}
	if len(unlisted) > 0 {
		u.WriteString("DELETE { GRAPH " + m + " { ?s ?p ?x } } WHERE { VALUES ?s {" + iriValues(unlisted) + " } GRAPH " + m + " { ?s ?p ?x } } ;\n")
	}
	// The mark only while the store is the one this patch read (epoch.go): over a store emptied meanwhile the
	// view stays without its key, and the next build replaces it whole.
	var marked strings.Builder
	marked.WriteString(v + " <" + kNS + "key> " + strconv.Quote(in.key) + " ; <" + kNS + "defHash> " + strconv.Quote(defHash) + " .\n")
	for _, r := range moved {
		fmt.Fprintf(&marked, "<%s> <%sbuiltAt> \"%d\"^^<%s> .\n", r, kNS, in.built.arrivals[r], xsdInteger)
	}
	for _, r := range joined {
		fmt.Fprintf(&marked, "<%s> <%sbuiltGen> \"%d\"^^<%s> .\n", r, kNS, in.built.generation[r], xsdInteger)
	}
	if relabelAll {
		marked.WriteString(v + " <" + kNS + "labels> " + strconv.Quote(in.built.labels) + " .\n")
	}
	if reinputs {
		marked.WriteString(v + " <" + kNS + "trusts> " + nqLit(in.built.trusts) + " .\n" + v + " <" + kNS + "inputs> " + nqLit(in.built.inputs) + " .\n")
	}
	for _, g := range slices.Sorted(maps.Keys(newHash)) {
		marked.WriteString("<" + g + "> <" + kNS + "hash> " + strconv.Quote(newHash[g]) + " .\n")
	}
	for _, s := range slices.Sorted(maps.Keys(plans)) {
		marked.WriteString(listingTriples(plans[s].graph, s, plans[s].listing()))
	}
	if readerNow != labelsG {
		marked.WriteString(v + " <" + readerP + "> <" + readerNow + "> .\n")
	}
	u.WriteString(whileEpoch(in.built.epoch, markIRI(slot), marked.String()))
	if afterIdentityLocks != nil {
		afterIdentityLocks(slot)
	}
	if err := d.update(ctx, []byte(u.String())); err != nil {
		return nil, false, err
	}
	if relabelAll {
		relabels.Add(1)
	}

	// The dataset as kept: the nanopublication graphs and scope graphs it names, and what describes them.
	named := map[string]bool{}
	for _, g := range kept.Named {
		named[g] = true
	}
	for _, g := range namedAdd {
		named[g] = true
	}
	scopes := map[string]bool{}
	for _, g := range kept.Scopes {
		scopes[g] = true
	}
	for _, p := range plans {
		if p.old.graph != "" {
			delete(scopes, p.old.graph)
		}
	}
	for _, p := range plans {
		scopes[p.graph] = true
	}
	graphs := map[string]ClaimGraph{}
	var order []string
	for _, cg := range kept.Graphs {
		k := scopeKey(slot, cg)
		graphs[k] = cg
		order = append(order, k)
	}
	for _, cg := range described {
		k := scopeKey(slot, cg)
		if _, had := graphs[k]; !had {
			order = append(order, k)
		}
		graphs[k] = cg
	}
	sort.Strings(order)
	var list []ClaimGraph
	for i, k := range order {
		if i > 0 && order[i-1] == k {
			continue
		}
		list = append(list, graphs[k])
	}
	ds = &prepared{def: []string{viewIRI(slot)}, claims: claimsDefault(slot, readerNow),
		named: slices.Sorted(maps.Keys(named)), scopes: slices.Sorted(maps.Keys(scopes)), graphs: list, slot: slot, registries: len(in.regs), kept: seeded,
		refused: refused, pending: len(gone) > 0}
	return ds, true, nil
}

// scopeKey orders a view's claim graphs as a full build lists them: the unscoped graph first, then the
// scope graphs by their seed's hex.
func scopeKey(slot string, g ClaimGraph) string {
	if g.Unscoped {
		return Unscoped
	}
	return strings.TrimPrefix(g.Seed, oNS)
}

// replacesIn reads, from the quads of claims' nanopublication graphs, the claims each names in its
// replaces field (lower case hex), as ClaimView does.
func replacesIn(qs []Quad) []string {
	var out []string
	for _, q := range qs {
		if !isClaimGraph(q.G, npAssert) || q.P.Value != kv.Replaces {
			continue
		}
		if q.S.Value != npNS+claimHex(q.G)+".#o" {
			continue
		}
		if x := strings.ToLower(claimHex(q.O.Value)); x != "" {
			out = append(out, x)
		}
	}
	return out
}

// sourcesOf names, per seed of seeds, in the order the inputs are joined, the inputs whose nekton registry holds
// it, as binaries.ClaimSources does from the registries' records: one request for every seed and input.
func (d *Daemon) sourcesOf(ctx context.Context, in patchIn, seeds []string) (map[string][]string, error) {
	out := map[string][]string{}
	if len(seeds) == 0 {
		return out, nil
	}
	var regs, bases []string
	for _, input := range in.inputs {
		regs = append(regs, regIRI(input.NektonDir))
	}
	baseOf := map[string]string{}
	for _, s := range seeds {
		b := nanopub.RecordBase("sha256:" + s)
		bases = append(bases, b)
		baseOf[b] = s
	}
	held := map[[2]string]bool{}
	if err := inChunks(bases, func(part []string) error {
		rows, err := d.selectCSV(ctx, url.Values{"query": {fmt.Sprintf(`SELECT ?r ?b WHERE { GRAPH <%s> { VALUES ?r {%s } VALUES ?b {%s } ?r <%sholds> ?b } }`,
			indexGraph, iriValues(regs), iriValues(part), kNS)}})
		if err != nil {
			return err
		}
		for _, r := range rows {
			held[[2]string{r["r"], baseOf[r["b"]]}] = true
		}
		return nil
	}); err != nil {
		return nil, err
	}
	for _, s := range seeds {
		var names []string
		for _, input := range in.inputs {
			if !held[[2]string{regIRI(input.NektonDir), s}] {
				continue
			}
			name := input.Name
			if name == binaries.Own {
				name = "own"
			}
			if len(names) == 0 || names[len(names)-1] != name {
				names = append(names, name)
			}
		}
		out[s] = names
	}
	return out, nil
}
