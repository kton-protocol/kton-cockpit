package oxigraph

// shared.go is ADR-025 D2: one projection per key set. A reader (a configuration: its slot) no longer owns its
// scope graphs. It lists shared ones, named urn:kton:sg:<n>, each with a side graph (<n>:side) holding what the
// scope's claims assert about something else, and owns only what is small or its own: the records graph, the union
// of the claims it lists (stored, edited inside the store), the reader graph (labels and the scope graphs'
// metadata), the chain graph and the mark.
//
// A scope graph's identity (D2.1) is computed by the reader from the projection's fingerprint, the scope's seed,
// its heads among the claims that resolve in the reader's registries, and the attestation digests of the scope's
// claims by the reader's trusted keys (attest.go). Equal identities mean equal graphs (the soundness the property
// test holds); a graph that receives a replacement from another scope (Q8), whose scope outgrew the copy
// threshold, or whose scope grew while another reader listed it (patch.go), gets the reader's slot in its identity,
// so no other reader ever matches it.
//
//	urn:kton:shared:   <urn:kton:sg:n> urn:kton:identity "I" ; urn:kton:builtBy "<build>" ; urn:kton:scope <seed> .
//	a reader's mark:   <urn:kton:sg:n> urn:kton:lists <seed> ; urn:kton:identity "I" ; urn:kton:public "P" [; urn:kton:private true] .
//
// A graph is registered in the update that writes it whole, so a registered graph is complete. Graphs other
// readers list are never changed (copy on write); a reader patches a graph in place only while no other mark lists
// it, checked under the graph's identity lock (D2.5). Identity locks are taken after the slot lock, in sorted order,
// and held until the reader's mark lists what it adopted or derived (kton-review R2).
//
// A shared graph is dropped by the reader that releases it: when its mark stops listing a graph no other mark
// lists, the same update unregisters it and the graph is emptied once no query reads it (dropPending); a dropped
// reader (superseded or evicted, evict.go) releases its graphs the same way. What a crash, a store emptied under a
// build, or a view gone without letting its graphs go leaves behind is collected by the sweep (sweepShared, D2.6).

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/kton-protocol/kton-cockpit/internal/flock"

	kv "kton.dev/plankton/vocab"
)

const (
	sharedGraph   = kNS + "shared"
	sgPrefix      = kNS + "sg:"
	unscopedScope = kNS + "unscoped"
	listsP        = kNS + "lists"
	identityP     = kNS + "identity"
	publicP       = kNS + "public"
	privateP      = kNS + "private"
	builtByP      = kNS + "builtBy"
	replacedFromP = kNS + "replacedFrom"
)

// UnscopedScope is what a view's state names the graph of the claims with no scope by (ViewState.Scopes).
const UnscopedScope = unscopedScope

// shareMaxClaims is the copy threshold (ADR-025 D2.3, M3): a scope graph with this many claims or more is not
// copied on write for other readers to adopt. The reader that has to derive it while another lists it copies it
// once into a graph of its own (its identity carries the reader's slot) and patches that in place from then on,
// as every reader patched its own scope graph before D2. Below it, the copy is shared.
var shareMaxClaims = 2000

// keepSharingGrowth makes a scope that grows while another reader lists its graph derive on a public copy, for the
// others to adopt, as before a growing shared scope became the reader's own (patch.go), for a test that measures
// both.
var keepSharingGrowth bool

// grownPrivate counts the scopes a patch made the reader's own because they grew while another reader listed them,
// for a test.
var grownPrivate atomic.Int64

// shareNothing makes every scope graph the reader's own, as above the threshold: a full build per reader, for the
// reference a test holds an assembled view against, and for the scale measurement's baseline.
var shareNothing bool

// Counters of what assemblies did, for a test that a path was taken: scope graphs adopted from another reader,
// derived from the reader's own (in place or on a copy), built with no predecessor, and refused by the signer
// check (D2.4).
var adopted, derivedInPlace, derivedCopies, builtScopes, refusedGraphs atomic.Int64

// adoptedByEdit counts the adoptions whose union edit was the copy's recorded edit (ADR-025 M2), for a test.
var adoptedByEdit atomic.Int64

// afterIdentityLocks runs once a reader holds its identity locks and has decided what to adopt or derive, before
// the update that writes its mark, for a test (kton-review R2).
var afterIdentityLocks func(slot string)

// buildID names the build that projects: a graph another build projected is never adopted (D2.7, builtBy).
var buildID = sync.OnceValue(func() string {
	parts := []string{"cockpit"}
	if info, ok := debug.ReadBuildInfo(); ok {
		parts = append(parts, info.Main.Path, info.Main.Version)
		for _, s := range info.Settings {
			if s.Key == "vcs.revision" || s.Key == "vcs.modified" {
				parts = append(parts, s.Key+"="+s.Value)
			}
		}
		for _, m := range info.Deps {
			if strings.HasPrefix(m.Path, "kton.dev/") {
				v := m.Version
				if m.Replace != nil {
					v = m.Replace.Path + "@" + m.Replace.Version
				}
				parts = append(parts, m.Path+"@"+v)
			}
		}
	}
	return strings.Join(parts, " ")
})

// domain names the index directory d's locks are kept in: two cockpits that reach one store through different
// directories (the machine's, and the bookkeeping kept for an index.url) take no lock of each other's, so neither
// adopts the other's graphs.
func (d *Daemon) domain() string {
	if d.Dir == "" {
		return ""
	}
	dir := d.Dir
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		dir = real
	}
	h := sha256.Sum256([]byte(filepath.Clean(dir)))
	return hex.EncodeToString(h[:12])
}

func newSharedIRI() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return sgPrefix + hex.EncodeToString(b)
}

func sideIRI(g string) string { return g + ":side" }

// A graph derived on a copy keeps the edit that made it from its source (urn:kton:derivedFrom in the shared
// bookkeeping): what it deleted (delIRI), inserted (insIRI) and added to the side graph (sideInsIRI). A reader that
// adopts it while listing that source edits its union by the edit, not by the two graphs whole.
func delIRI(g string) string     { return g + ":del" }
func insIRI(g string) string     { return g + ":ins" }
func sideInsIRI(g string) string { return g + ":sins" }

const derivedFromP = kNS + "derivedFrom"

// scopeIRI is the IRI a mark and the shared bookkeeping name a scope by: its seed's node, or urn:kton:unscoped.
func scopeIRI(s string) string {
	if s == Unscoped {
		return unscopedScope
	}
	return oNS + s
}

func scopeFromIRI(x string) string {
	if x == unscopedScope {
		return Unscoped
	}
	return strings.TrimPrefix(x, oNS)
}

// identityOf is I(S, reader) of ADR-025 D2.1: the index directory whose locks the readers take (domain: graphs are
// shared only within one, D2.7), the build, the projection's fingerprint (viewVersion, templates, aliases; not the
// signers' names), the scope, its heads (sorted claim hexes; none for the unscoped claims) and its attestation rows
// ("keyid=digest", sorted, deduplicated). slot, when not "", makes it the reader's own.
func identityOf(domain, fingerprint, scope string, heads, att []string, slot string) string {
	parts := []string{"sg/1", domain, buildID(), fingerprint, scope, "heads"}
	parts = append(parts, slices.Sorted(slices.Values(heads))...)
	parts = append(parts, "att")
	parts = append(parts, att...)
	if slot != "" {
		parts = append(parts, "slot", slot)
	}
	b, _ := json.Marshal(parts)
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// listing is what a reader's mark says of one scope it lists.
type listing struct {
	graph, identity, public string
	private                 bool
}

// readListings are the scope graphs slot's mark lists, by scope.
func (d *Daemon) readListings(ctx context.Context, slot string) (map[string]listing, error) {
	rows, err := d.selectCSV(ctx, url.Values{"query": {fmt.Sprintf(`SELECT ?g ?p ?o WHERE { GRAPH <%s> { ?g ?p ?o FILTER(?p IN (<%s>, <%s>, <%s>, <%s>)) } }`,
		markIRI(slot), listsP, identityP, publicP, privateP)}})
	if err != nil {
		return nil, err
	}
	byGraph := map[string]*listing{}
	scopeOf := map[string]string{}
	for _, r := range rows {
		l := byGraph[r["g"]]
		if l == nil {
			l = &listing{graph: r["g"]}
			byGraph[r["g"]] = l
		}
		switch r["p"] {
		case listsP:
			scopeOf[r["g"]] = scopeFromIRI(r["o"])
		case identityP:
			l.identity = r["o"]
		case publicP:
			l.public = r["o"]
		case privateP:
			l.private = r["o"] == "true"
		}
	}
	out := map[string]listing{}
	for g, s := range scopeOf {
		out[s] = *byGraph[g]
	}
	return out, nil
}

// listingTriples are the mark's lines for graph g listed for scope s.
func listingTriples(g, s string, l listing) string {
	var b strings.Builder
	fmt.Fprintf(&b, "<%s> <%s> <%s> .\n<%s> <%s> %s .\n<%s> <%s> %s .\n", g, listsP, scopeIRI(s), g, identityP, nqLit(l.identity), g, publicP, nqLit(l.public))
	if l.private {
		fmt.Fprintf(&b, "<%s> <%s> \"true\" .\n", g, privateP)
	}
	return b.String()
}

// registration is the shared bookkeeping's lines for graph g of scope s under identity id.
func registration(g, s, id string) string {
	return fmt.Sprintf("<%s> <%s> %s .\n<%s> <%s> %s .\n<%s> <%sscope> <%s> .\n", g, identityP, nqLit(id), g, builtByP, nqLit(buildID()), g, kNS, scopeIRI(s))
}

// stripe is the lock an identity is held under: one file per sha256 prefix byte, so the lock files stay 256
// whatever the number of identities a machine has seen. Holding a stripe holds every identity in it.
func stripe(id string) string {
	h := sha256.Sum256([]byte(id))
	return hex.EncodeToString(h[:1])
}

// lockIdentities takes the locks of ids in sorted order (D2.5); the caller holds its slot's lock already.
func (d *Daemon) lockIdentities(ids []string) (func(), error) {
	if d.Dir == "" {
		return func() {}, nil
	}
	set := map[string]bool{}
	for _, id := range ids {
		if id != "" {
			set[stripe(id)] = true
		}
	}
	if err := os.MkdirAll(d.datasetDir(), 0o755); err != nil {
		return nil, err
	}
	var unlocks []func()
	release := func() {
		for i := len(unlocks) - 1; i >= 0; i-- {
			unlocks[i]()
		}
	}
	for _, s := range slices.Sorted(maps.Keys(set)) {
		u, err := flock.Lock(filepath.Join(d.datasetDir(), "sg-"+s+".lock"))
		if err != nil {
			release()
			return nil, err
		}
		unlocks = append(unlocks, u)
	}
	return release, nil
}

func iriValues(xs []string) string {
	var b strings.Builder
	for _, x := range xs {
		b.WriteString(" <" + x + ">")
	}
	return b.String()
}

// registered are the graphs registered under each of ids.
func (d *Daemon) registered(ctx context.Context, ids []string) (map[string][]string, error) {
	out := map[string][]string{}
	err := inChunks(slices.Compact(slices.Sorted(slices.Values(ids))), func(part []string) error {
		lits := make([]string, len(part))
		for i, id := range part {
			lits[i] = nqLit(id)
		}
		rows, err := d.selectCSV(ctx, url.Values{"query": {fmt.Sprintf(`SELECT ?g ?i WHERE { GRAPH <%s> { VALUES ?i { %s } ?g <%s> ?i } }`,
			sharedGraph, strings.Join(lits, " "), identityP)}})
		if err != nil {
			return err
		}
		for _, r := range rows {
			if strings.HasPrefix(r["g"], sgPrefix) && iriOK(r["g"]) {
				out[r["i"]] = append(out[r["i"]], r["g"])
			}
		}
		return nil
	})
	for _, gs := range out {
		slices.Sort(gs)
	}
	return out, err
}

// derivedFrom is, for each of graphs derived on a copy, the graph it was derived from.
func (d *Daemon) derivedFrom(ctx context.Context, graphs []string) (map[string]string, error) {
	out := map[string]string{}
	err := inChunks(graphs, func(part []string) error {
		rows, err := d.selectCSV(ctx, url.Values{"query": {fmt.Sprintf(`SELECT ?g ?f WHERE { GRAPH <%s> { VALUES ?g {%s } ?g <%s> ?f } }`, sharedGraph, iriValues(part), derivedFromP)}})
		if err != nil {
			return err
		}
		for _, r := range rows {
			out[r["g"]] = r["f"]
		}
		return nil
	})
	return out, err
}

// signersIn are the keys that sign a claim node in each of graphs.
func (d *Daemon) signersIn(ctx context.Context, graphs []string) (map[string][]string, error) {
	out := map[string][]string{}
	err := inChunks(graphs, func(part []string) error {
		rows, err := d.selectCSV(ctx, url.Values{"query": {fmt.Sprintf(`SELECT DISTINCT ?g ?a WHERE { VALUES ?g {%s } GRAPH ?g { ?c <%ssigner> ?a } }`, iriValues(part), nkNS)}})
		if err != nil {
			return err
		}
		for _, r := range rows {
			out[r["g"]] = append(out[r["g"]], strings.TrimPrefix(r["a"], agentNS))
		}
		return nil
	})
	return out, err
}

// untrustedSigner is the first of kids trusted does not hold, "" for none.
func untrustedSigner(kids []string, trusted map[string]bool) string {
	for _, k := range kids {
		if !trusted[k] {
			return k
		}
	}
	return ""
}

// listedElsewhere are those of graphs some mark other than slot's lists.
func (d *Daemon) listedElsewhere(ctx context.Context, slot string, graphs []string) (map[string]bool, error) {
	out := map[string]bool{}
	err := inChunks(graphs, func(part []string) error {
		rows, err := d.selectCSV(ctx, url.Values{"query": {fmt.Sprintf(`SELECT DISTINCT ?g WHERE { VALUES ?g {%s } GRAPH ?m { ?g <%s> ?s } FILTER(?m != <%s>) }`,
			iriValues(part), listsP, markIRI(slot))}})
		if err != nil {
			return err
		}
		for _, r := range rows {
			out[r["g"]] = true
		}
		return nil
	})
	return out, err
}

// storedMeta is what a stored scope graph says of itself, for its metadata: how many claims it holds (its seed is
// not one), and its seed's name and parent.
type storedMeta struct {
	claims        int
	label, parent *Term
}

// describeStored reads storedMeta of graphs (graph -> its scope).
func (d *Daemon) describeStored(ctx context.Context, graphs map[string]string) (map[string]storedMeta, error) {
	out := map[string]storedMeta{}
	gs := slices.Sorted(maps.Keys(graphs))
	err := inChunks(gs, func(part []string) error {
		rows, err := d.selectCSV(ctx, url.Values{"query": {fmt.Sprintf(`SELECT ?g (COUNT(DISTINCT ?c) AS ?n) WHERE { VALUES ?g {%s } GRAPH ?g { ?c a <%sClaim> } } GROUP BY ?g`, iriValues(part), nkNS)}})
		if err != nil {
			return err
		}
		for _, r := range rows {
			m := out[r["g"]]
			m.claims, _ = strconv.Atoi(r["n"])
			out[r["g"]] = m
		}
		var vs strings.Builder
		for _, g := range part {
			if s := graphs[g]; s != Unscoped {
				vs.WriteString(" (<" + g + "> <" + oNS + s + ">)")
			}
		}
		if vs.Len() == 0 {
			return nil
		}
		terms, err := d.selectTerms(ctx, fmt.Sprintf(`SELECT ?g ?p ?o WHERE { VALUES (?g ?s) {%s } GRAPH ?g { ?s ?p ?o FILTER(?p IN (<%sgenesis>, <%s>, <%sparent>)) } }`,
			vs.String(), nkNS, rdfsLbl, nkNS))
		if err != nil {
			return err
		}
		for _, r := range terms {
			g := r["g"].Value
			m := out[g]
			o := r["o"]
			switch r["p"].Value {
			case kv.Genesis:
				m.claims-- // the scope's seed is in its graph, but is not one of its claims
			case rdfsLbl:
				m.label = &o
			case kv.Parent:
				m.parent = &o
			}
			out[g] = m
		}
		return nil
	})
	return out, err
}

// metaQuads is a scope graph's metadata in the reader graph (ADR-018 section 3), in the order a build writes it.
func metaQuads(g, scope string, claims int, label, parent *Term, sources []string) []Quad {
	out := []Quad{triple(g, rdfType, iri(nkNS+"ClaimGraph"))}
	if scope == Unscoped {
		out = append(out, triple(g, nkNS+"unscoped", typed("true", xsdNS+"boolean")))
	} else {
		out = append(out, triple(g, kv.Scope, iri(oNS+scope)))
	}
	out = append(out, triple(g, nkNS+"claims", typed(strconv.Itoa(claims), xsdNS+"integer")))
	if label != nil {
		out = append(out, triple(g, rdfsLbl, *label))
	}
	if parent != nil {
		out = append(out, triple(g, kv.Parent, *parent))
	}
	for _, s := range sources {
		out = append(out, triple(g, nkNS+"source", lit(s)))
	}
	return out
}

// replacePair says claim x is named in replaces by a claim node of scope from, in the reader's view.
type replacePair struct{ x, from string }

// replacesOf reads, from the assertion graphs of claims hexes (every claim in the store when all), the claims each
// names in its replaces field: (replacing hex, replaced hex lower case).
func (d *Daemon) replacesOf(ctx context.Context, hexes []string, all bool) ([][2]string, error) {
	var out [][2]string
	read := func(values string) error {
		rows, err := d.selectCSV(ctx, url.Values{"query": {fmt.Sprintf(`SELECT ?g ?s ?o WHERE { %sGRAPH ?g { ?s <%sreplaces> ?o } FILTER(STRSTARTS(STR(?g), %q) && STRENDS(STR(?g), %q)) }`,
			values, nkNS, npNS, npAssert)}})
		if err != nil {
			return err
		}
		for _, r := range rows {
			h := claimHex(r["g"])
			if r["s"] != npNS+h+".#o" {
				continue
			}
			if x := strings.ToLower(claimHex(r["o"])); x != "" {
				out = append(out, [2]string{h, x})
			}
		}
		return nil
	}
	if all {
		return out, read("")
	}
	var gs []string
	for _, h := range hexes {
		gs = append(gs, npNS+h+"."+npAssert)
	}
	err := inChunks(gs, func(part []string) error { return read("VALUES ?g {" + iriValues(part) + " } ") })
	return out, err
}

// pairTriples are the chain graph's lines for pairs: the reader's own record of which claims a node of which
// scope replaces, so that a later arrival in the replaced claim's scope finds it (kton-review R1).
func pairTriples(pairs []replacePair) []Quad {
	var out []Quad
	for _, p := range pairs {
		out = append(out, triple(oNS+p.x, replacedFromP, iri(scopeIRI(p.from))))
	}
	return out
}

// crossScopes are the scopes some pair replaces into from another scope (ADR-025 Q8), each with the scopes it is
// replaced into from: their graphs are the reader's own. scopeOf and resolved say where a replaced claim stands in
// the reader's view; one that does not resolve is no node, and receives nothing until it is (its arrival touches
// its scope, and the pair is read again then).
func crossScopes(pairs []replacePair, scopeOf func(string) string, resolved func(string) bool) map[string][]string {
	set := map[string]map[string]bool{}
	for _, p := range pairs {
		if resolved(p.x) {
			if s := scopeOf(p.x); s != p.from {
				if set[s] == nil {
					set[s] = map[string]bool{}
				}
				set[s][p.from] = true
			}
		}
	}
	out := map[string][]string{}
	for s, fs := range set {
		out[s] = slices.Sorted(maps.Keys(fs))
	}
	return out
}

// crossIdentity is the identity of the graph of a scope replaced into from the scopes from (sorted): its own
// identity id, and each such scope's heads and attestation rows. A replaced claim's nk:replacedBy follows the
// replacer's signers (claimview.go: every trusted signer of the replaced claim signed the replacement too), and
// whether the replacer is a node at all, which its scope's heads and rows name and the replaced scope's own do
// not: a co-signature of a replacer by the replaced claim's signer changes the graph and must move its identity
// (COCKPIT_PROP_SEED=211594).
func crossIdentity(id string, from []string, heads, att map[string][]string) string {
	parts := []string{"sg-cross/1", id}
	for _, f := range from {
		parts = append(parts, "from", f, "heads")
		if f != Unscoped {
			parts = append(parts, slices.Sorted(slices.Values(heads[f]))...)
		}
		parts = append(parts, "att")
		parts = append(parts, att[f]...)
	}
	b, _ := json.Marshal(parts)
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// A released graph is not emptied by the update that releases it: a query of a reader that listed it may have
// prepared its view before and not yet asked (kton-review F1 on #342), and its dataset names the graph. Every
// reader that stops listing a graph says so (urn:kton:releasedBy <its view> in urn:kton:shared); its last reader
// unregisters it (nobody adopts it from then on, and no mark lists it) and marks it urn:kton:dropPending. It is
// emptied by dropPending once no query of any reader that released it is in flight: each such reader's readers'
// lock (superseded.go), which a query holds shared from before it prepares until its answer is read, can be taken
// exclusively. dropPending runs after a query that released a graph has let its own view go, when a dropped view
// lets its graphs go, and at every sweep, so what stays pending is what a query was reading when it was released,
// until the next release or sweep after that query ends.

const (
	releasedByP  = kNS + "releasedBy"
	dropPendingP = kNS + "dropPending"
)

// releasedBy is the shared bookkeeping's line saying slot's view no longer lists g.
func releasedBy(g, slot string) string {
	return fmt.Sprintf("<%s> <%s> <%s> .\n", g, releasedByP, viewIRI(slot))
}

// unregisterPending is the update that takes g out of the registry (no reader adopts it any more) and marks it
// to be emptied, keeping who released it.
func unregisterPending(g string) string {
	return fmt.Sprintf("DELETE { GRAPH <%[1]s> { <%[2]s> ?p ?o } } WHERE { GRAPH <%[1]s> { <%[2]s> ?p ?o FILTER(?p != <%[3]s>) } } ;\nINSERT DATA { GRAPH <%[1]s> { <%[2]s> <%[4]s> \"true\" } } ;\n",
		sharedGraph, g, releasedByP, dropPendingP)
}

// inFlight tells whether a query of a reader that released g (other than skip, whose lock the caller holds) may
// still be reading it: one whose readers' lock cannot be taken now. Taken locks are let go at once: a query that
// starts after cannot reach g, which its reader no longer lists.
func (d *Daemon) inFlight(ctx context.Context, g, skip string) (bool, error) {
	if d.Dir == "" {
		return false, nil
	}
	rows, err := d.selectCSV(ctx, url.Values{"query": {fmt.Sprintf(`SELECT ?v WHERE { GRAPH <%s> { <%s> <%s> ?v } }`, sharedGraph, g, releasedByP)}})
	if err != nil {
		return true, err
	}
	for _, r := range rows {
		slot, ok := strings.CutPrefix(r["v"], kNS+"view:")
		if !ok || !iriOK(slot) || slot == skip {
			continue
		}
		// A lock file is removed only by its exclusive holder (dropView), and a holder keeps only the file at its
		// path (flock): one that is not there nobody holds, and taking it would only make it again.
		if _, err := os.Stat(d.readersLock(slot)); errors.Is(err, fs.ErrNotExist) {
			continue
		}
		unlock, held, err := flock.TryLock(d.readersLock(slot))
		if err != nil || held {
			return true, err
		}
		unlock()
	}
	return false, nil
}

// dropPending empties the graphs pending a drop that no query is reading any more, with their side graphs and the
// edit they were derived by (dropChunked), and forgets them; n is how many. skip is a view whose readers' lock the
// caller holds exclusively. It never fails a query: what it cannot empty now stays for the next try.
func (d *Daemon) dropPending(ctx context.Context, skip string) (n int) {
	rows, err := d.selectCSV(ctx, url.Values{"query": {fmt.Sprintf(`SELECT ?g WHERE { GRAPH <%s> { ?g <%s> ?x } }`, sharedGraph, dropPendingP)}})
	if err != nil {
		return 0
	}
	for _, r := range rows {
		g := r["g"]
		_, reader := readerSlot(g) // an old reader graph generation
		if !(strings.HasPrefix(g, sgPrefix) || reader) || !iriOK(g) {
			continue
		}
		if busy, err := d.inFlight(ctx, g, skip); err != nil || busy {
			continue
		}
		if again, err := d.listedElsewhere(ctx, "", []string{g}); err != nil || again[g] {
			continue
		}
		if reader {
			if cur, err := d.readerCurrent(ctx, g); err != nil || cur {
				continue
			}
		}
		_ = d.dropChunked(ctx, g)
		_ = d.dropChunked(ctx, sideIRI(g))
		for _, x := range []string{delIRI(g), insIRI(g), sideInsIRI(g)} {
			_ = d.updateSweep(ctx, "DROP SILENT GRAPH <"+x+">")
		}
		_ = d.updateSweep(ctx, fmt.Sprintf("DELETE WHERE { GRAPH <%s> { <%s> ?p ?o } }", sharedGraph, g))
		sharedDrops.Add(1)
		n++
	}
	return n
}

// readerSlot is the slot whose reader graph g is (urn:kton:view:<slot>:labels, or a generation of it).
func readerSlot(g string) (string, bool) {
	rest, ok := strings.CutPrefix(g, kNS+"view:")
	if !ok {
		return "", false
	}
	slot, gen, ok := strings.Cut(rest, ":labels")
	if !ok || slot == "" || strings.Contains(slot, ":") || (gen != "" && (!strings.HasPrefix(gen, ":") || strings.Contains(gen[1:], ":") || gen == ":")) {
		return "", false
	}
	return slot, true
}

// readerCurrent says whether reader graph g is the generation its view's mark names: the one urn:kton:reader names,
// or the first one (labelsIRI) of a mark that names none.
func (d *Daemon) readerCurrent(ctx context.Context, g string) (bool, error) {
	slot, _ := readerSlot(g)
	rows, err := d.selectCSV(ctx, url.Values{"query": {fmt.Sprintf(`SELECT ?p ?o WHERE { GRAPH <%s> { <%s> ?p ?o } }`, markIRI(slot), viewIRI(slot))}})
	if err != nil {
		return true, err
	}
	names := false
	for _, r := range rows {
		if r["p"] == readerP {
			if r["o"] == g {
				return true, nil
			}
			names = true
		}
	}
	return g == labelsIRI(slot) && len(rows) > 0 && !names, nil
}

// sweepShared is ADR-025 D2.6: it collects what no reader lists and nothing will empty otherwise, which only a crash,
// a store emptied under a build (epoch.go: the graph is written, its registration and mark are not), or a view gone
// without letting its graphs go (a crash in dropView between its mark and the release) leaves:
//   - a scope graph (urn:kton:sg:<n>) that is there or registered in urn:kton:shared, and that no mark lists, with
//     its side graph and the edit it was derived by; so a side graph or an edit whose scope graph went, and a
//     registration of a graph that is not there, go too;
//   - a reader graph generation (urn:kton:view:<slot>:labels[:<gen>]) its view's mark does not name.
//
// It does not empty them itself: it marks them pending, as their last reader would have, and dropPending empties
// them, so that a graph a query in flight reads stays (a reader that released it is named by urn:kton:releasedBy, a
// generation by its own view) until no such query is in flight. Graphs pending already are dropPending's.
//
// What is there is read before what is listed: a graph is written in the update that lists it, so one written after
// this read is no candidate. A registered graph can still be adopted after that read, by a reader whose identity for
// it came back (kton-review R3). An adopter holds the graph's identity lock from before it reads the registry until
// its mark lists the graph (D2.5), so the sweep marks a registered graph only under the same lock, after looking again
// that no mark lists it. Every mark is also conditional inside the store: on no mark listing the graph (or naming the
// generation) and on the store's epoch, so a store emptied meanwhile is left alone. protect are the views of the build
// that sweeps; their generations are never touched. n is how many graphs were emptied.
func (d *Daemon) sweepShared(ctx context.Context, protect []string) (n int, err error) {
	epoch, err := d.epoch(ctx)
	if err != nil {
		return 0, err
	}
	present, err := d.selectCSV(ctx, url.Values{"query": {fmt.Sprintf(`SELECT DISTINCT ?g WHERE { GRAPH ?g { } FILTER(STRSTARTS(STR(?g), %q) || (STRSTARTS(STR(?g), "%sview:") && CONTAINS(STR(?g), ":labels"))) }`, sgPrefix, kNS)}})
	if err != nil {
		return 0, err
	}
	booked, err := d.selectCSV(ctx, url.Values{"query": {fmt.Sprintf(`SELECT ?g ?p ?o WHERE { GRAPH <%s> { ?g ?p ?o } }`, sharedGraph)}})
	if err != nil {
		return 0, err
	}
	listedRows, err := d.selectCSV(ctx, url.Values{"query": {fmt.Sprintf(`SELECT DISTINCT ?g WHERE { GRAPH ?m { ?g <%s> ?s } }`, listsP)}})
	if err != nil {
		return 0, err
	}
	listed := map[string]bool{}
	for _, r := range listedRows {
		listed[r["g"]] = true
	}
	pending, identity := map[string]bool{}, map[string]string{}
	graphs, gens := map[string]bool{}, map[string]bool{}
	for _, r := range booked {
		g := r["g"]
		switch r["p"] {
		case dropPendingP:
			pending[g] = true
		case identityP:
			identity[g] = r["o"]
		}
		if b := sgBase(g); b != "" {
			graphs[b] = true
		}
	}
	for _, r := range present {
		g := r["g"]
		if b := sgBase(g); b != "" {
			graphs[b] = true
		} else if slot, ok := readerSlot(g); ok && iriOK(g) && !slices.Contains(protect, slot) {
			gens[g] = true
		}
	}
	readerRows, err := d.selectCSV(ctx, url.Values{"query": {fmt.Sprintf(`SELECT ?r WHERE { GRAPH ?m { ?v <%s> ?r } }`, readerP)}})
	if err != nil {
		return 0, err
	}
	for _, r := range readerRows {
		delete(gens, r["r"])
	}
	ep := epochPattern(epoch)
	for _, g := range slices.Sorted(maps.Keys(graphs)) {
		if listed[g] || pending[g] || !iriOK(g) {
			continue
		}
		ok, err := d.markUnlisted(ctx, g, identity[g], ep)
		if err != nil {
			return n, err
		}
		if ok {
			n++
		}
	}
	for _, g := range slices.Sorted(maps.Keys(gens)) {
		if pending[g] {
			continue
		}
		slot, _ := readerSlot(g)
		m, v := "<"+markIRI(slot)+">", "<"+viewIRI(slot)+">"
		// Stale: the mark names another generation, or (the first generation) any, or there is no mark.
		stale := fmt.Sprintf("FILTER NOT EXISTS { GRAPH %s { %s <%s> <%s> } } ", m, v, readerP, g)
		if g == labelsIRI(slot) {
			stale += fmt.Sprintf("FILTER(EXISTS { GRAPH %[1]s { %[2]s <%[3]s> ?x } } || NOT EXISTS { GRAPH %[1]s { %[2]s ?p ?o } }) ", m, v, readerP)
		}
		u := fmt.Sprintf(`INSERT { GRAPH <%s> { <%s> <%s> %s . <%s> <%s> "true" } } WHERE { %s%s}`, sharedGraph, g, releasedByP, v, g, dropPendingP, ep, stale)
		if err := d.updateSweep(ctx, u); err != nil {
			return n, err
		}
		n++
	}
	if n == 0 {
		return 0, nil
	}
	return d.dropPending(ctx, ""), nil
}

// sgBase is the scope graph g is or belongs to (its side graph, its edit), "" when g is none.
func sgBase(g string) string {
	rest, ok := strings.CutPrefix(g, sgPrefix)
	if !ok {
		return ""
	}
	if i := strings.IndexByte(rest, ':'); i >= 0 {
		rest = rest[:i]
	}
	if rest == "" {
		return ""
	}
	return sgPrefix + rest
}

// sweepHook runs when the sweep holds a registered graph's identity lock, before it looks again, for a test.
var sweepHook func(g string)

// markUnlisted marks scope graph g pending a drop when no mark lists it, as its last reader would have (D2.6); id is
// the identity it was registered under when the sweep read it, "" for none. A registered graph is marked only under
// its identity lock (kton-review R3), and only while it is still registered under id: a reader that adopts it holds
// that lock until its mark lists it, so the update below, which looks again inside the store, finds it listed.
func (d *Daemon) markUnlisted(ctx context.Context, g, id, epoch string) (bool, error) {
	if id != "" {
		unlock, err := d.lockIdentities([]string{id})
		if err != nil {
			return false, err
		}
		defer unlock()
		if sweepHook != nil {
			sweepHook(g)
		}
		now, err := d.selectCSV(ctx, url.Values{"query": {fmt.Sprintf(`SELECT ?i WHERE { GRAPH <%s> { <%s> <%s> ?i } }`, sharedGraph, g, identityP)}})
		if err != nil {
			return false, err
		}
		for _, r := range now {
			if r["i"] != id {
				// Registered again under another identity meanwhile: the next sweep looks at it. Defensive: the
				// update below re-checks inside the store that no mark lists g, which already covers an adoption
				// racing the sweep (kton-review N2 on #343).
				return false, nil
			}
		}
	}
	unlisted := fmt.Sprintf("FILTER NOT EXISTS { GRAPH ?m { <%s> <%s> ?s } }", g, listsP)
	u := fmt.Sprintf(`DELETE { GRAPH <%[1]s> { <%[2]s> ?p ?o } } WHERE { %[5]sGRAPH <%[1]s> { <%[2]s> ?p ?o FILTER(?p != <%[3]s>) } %[4]s } ;
INSERT { GRAPH <%[1]s> { <%[2]s> <%[6]s> "true" } } WHERE { %[5]s%[4]s }`, sharedGraph, g, releasedByP, unlisted, epoch, dropPendingP)
	if err := d.updateSweep(ctx, u); err != nil {
		return false, err
	}
	return true, nil
}

// sharedDrops counts the shared graphs emptied once their last reader let them go, for a test.
var sharedDrops atomic.Int64

// releaseListed lets go of the shared graphs a dropped reader listed (listings, read before its mark went): each
// that no other mark lists is unregistered and emptied once no query reads it. The caller holds slot's readers'
// lock exclusively.
func (d *Daemon) releaseListed(ctx context.Context, slot string, listed map[string]listing) error {
	if len(listed) == 0 {
		return nil
	}
	var ids, gs []string
	for _, l := range listed {
		ids = append(ids, l.identity)
		gs = append(gs, l.graph)
	}
	unlock, err := d.lockIdentities(ids)
	if err != nil {
		return err
	}
	defer unlock()
	elsewhere, err := d.listedElsewhere(ctx, slot, gs)
	if err != nil {
		return err
	}
	var u, rel strings.Builder
	for _, g := range slices.Sorted(slices.Values(gs)) {
		rel.WriteString(releasedBy(g, slot))
		if !elsewhere[g] {
			u.WriteString(unregisterPending(g))
		}
	}
	u.WriteString("INSERT DATA { GRAPH <" + sharedGraph + "> { " + rel.String() + " } }")
	if err := d.update(ctx, []byte(u.String())); err != nil {
		return err
	}
	d.dropPending(ctx, slot)
	return nil
}

// headsIn are the heads of each scope (hex) among the claims a chain lists: those no other claim of the scope names
// as its predecessor. links maps every resolved claim to its (scope, prev).
func headsIn(links map[string]chainLink) map[string][]string {
	members := map[string][]string{}
	prev := map[string]bool{}
	for h, l := range links {
		if l[0] == "" {
			continue
		}
		members[l[0]] = append(members[l[0]], h)
		if l[1] != "" {
			prev[l[1]] = true
		}
	}
	out := map[string][]string{}
	for s, hs := range members {
		for _, h := range hs {
			if !prev[h] {
				out[s] = append(out[s], h)
			}
		}
		slices.Sort(out[s])
	}
	return out
}

// unionEdit writes into u the edit of slot's union for moving from what the listed graphs held to what they hold
// after: del (triples some graph gave up) leaves the union unless a graph listed after holds it, add comes in after
// every deletion. moved are graphs the reader stops listing (an adopted graph's predecessor, [0]; the caller passes
// kNS+"none" when the reader listed none for that scope) for the graph it lists instead ([1], "" for none, written as
// kNS+"none" in the update), both read inside the store: what the successor holds as
// well never leaves, the rest leaves unless another graph listed after holds it, and of the successor only what the
// predecessor did not hold is added (the union holds the predecessor whole until this edit).
// listed is every graph the reader lists after, side graphs included.
//
// byEdit are adopted graphs whose recorded edit leads from the graph the reader listed to them: the union takes
// that edit, read inside the store, as an in-place derive's.
func unionEdit(u *strings.Builder, slot string, del, add map[string]Quad, moved [][2]string, byEdit, listed []string) {
	c := "<" + claimsIRI(slot) + ">"
	held := "FILTER NOT EXISTS { GRAPH ?h { ?s ?p ?o } FILTER(?h IN (" + strings.Join(func() []string {
		out := make([]string, len(listed))
		for i, g := range listed {
			out[i] = "<" + g + ">"
		}
		if len(out) == 0 {
			out = []string{"<" + kNS + "none>"}
		}
		return out
	}(), ", ") + ")) }"
	if len(del) > 0 {
		u.WriteString("DELETE { GRAPH " + c + " { ?s ?p ?o } } WHERE { VALUES (?s ?p ?o) {\n")
		for _, k := range slices.Sorted(maps.Keys(del)) {
			u.WriteString("(" + k + ")\n")
		}
		u.WriteString("} " + held + " } ;\n")
	}
	// One statement for every graph of a kind, not one per graph: a patch over the scopes of a round lists most of
	// them, and the statements of an update cost the store each (PLAN finding 33). The graphs are bound from
	// VALUES, so the store reads each by its name.
	if len(byEdit) > 0 {
		var dels []string
		for _, g := range byEdit {
			dels = append(dels, delIRI(g))
		}
		u.WriteString("DELETE { GRAPH " + c + " { ?s ?p ?o } } WHERE { VALUES ?e {" + iriValues(dels) + " } GRAPH ?e { ?s ?p ?o } " + held + " } ;\n")
	}
	none := kNS + "none"
	pairs := func() string {
		var b strings.Builder
		for _, m := range moved {
			succ := m[1]
			if succ == "" {
				succ = none
			}
			b.WriteString(" (<" + m[0] + "> <" + succ + ">)")
		}
		return b.String()
	}()
	if len(moved) > 0 {
		// What the predecessor holds and its successor does not leaves, unless another graph listed after holds it.
		u.WriteString("DELETE { GRAPH " + c + " { ?s ?p ?o } } WHERE { VALUES (?was ?now) {" + pairs + " } GRAPH ?was { ?s ?p ?o } FILTER NOT EXISTS { GRAPH ?now { ?s ?p ?o } } " + held + " } ;\n")
	}
	if len(add) > 0 {
		u.WriteString("INSERT DATA { GRAPH " + c + " {\n" + sortedLines(add) + "} } ;\n")
	}
	if len(moved) > 0 {
		// The union holds each predecessor whole (it is listed until this update) and kept what the successor shares
		// with it: only what the successor holds and its predecessor did not is written, not the whole graph again.
		u.WriteString("INSERT { GRAPH " + c + " { ?s ?p ?o } } WHERE { VALUES (?was ?now) {" + pairs + " } GRAPH ?now { ?s ?p ?o } FILTER NOT EXISTS { GRAPH ?was { ?s ?p ?o } } } ;\n")
	}
	if len(byEdit) > 0 {
		var ins []string
		for _, g := range byEdit {
			ins = append(ins, insIRI(g), sideInsIRI(g))
		}
		u.WriteString("INSERT { GRAPH " + c + " { ?s ?p ?o } } WHERE { VALUES ?e {" + iriValues(ins) + " } GRAPH ?e { ?s ?p ?o } } ;\n")
	}
}
