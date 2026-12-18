package oxigraph

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/index"
	"github.com/kton-protocol/kton-cockpit/internal/trace"
)

// free.go answers a query someone wrote (ask's sparql) rather than one an allowed package brings.
// It reads the dataset Query reads, and returns the protocol's JSON results, which carry the
// variables in their order and the answer of an ASK, where CSV carries neither.

// Results is a SPARQL answer: the variables and rows of a SELECT, or the boolean of an ASK. A value
// is its lexical form: an IRI, a literal's text, a blank node's label.
type Results struct {
	Vars    []string            `json:"vars"`
	Rows    []map[string]string `json:"rows"`
	Boolean *bool               `json:"boolean,omitempty"`
	// Terms are Rows as the protocol gave them: each value with its type, datatype and language.
	Terms []map[string]Term `json:"-"`
}

// Term is one bound value of SPARQL 1.1 Query Results JSON.
type Term struct {
	Type     string `json:"type"`
	Value    string `json:"value"`
	Datatype string `json:"datatype,omitempty"`
	Lang     string `json:"xml:lang,omitempty"`
}

// FreeAnswer is the answer to a free query and how the registries behind it were read.
type FreeAnswer struct {
	Results
	Registries int
	Kept       bool
	Loaded     int // the loaded graphs the query's named graphs were (ADR-017)
	// Graphs are the claim graphs the query's named graphs were (ADR-018); none for the nanopub dataset.
	Graphs []ClaimGraph
	// Slot names the view the query read: one per set of registries, trusted keys and templates.
	Slot string
	// Refused are the shared scope graphs the view did not adopt for a signer it does not trust (ADR-025 D2.4).
	Refused []string
}

// ErrTimeout is a free query cut off at its timeout.
var ErrTimeout = errors.New("the query ran longer than its timeout")

// Datasets a free query reads (ADR-013): the query projection, where a claim is a node, or the
// kernel's projection, where it is a nanopublication.
const (
	DatasetClaims  = "claims"
	DatasetNanopub = "nanopub"
)

// Narrow bounds what a free query of the claims dataset reads (SPEC §9.9, ADR-020 section 1, as a query run's
// graphs): the claim graphs of these scopes, by their seed's lower-case hex, and the files loaded for the
// repository by their hash (sha256:<hex>). The steps and the unscoped claims stay in. A seed the view holds no
// claim graph for is refused unless Configured names it: a configured scope with no claim yet reads nothing of
// it.
type Narrow struct {
	Scopes, Loaded []string
	Configured     map[string]bool
}

// ErrNotInView is a seed to narrow to that is neither configured nor a scope the view holds claims of.
var ErrNotInView = errors.New("the seed of no scope this view holds claims of, nor one this repository configures")

// Free answers a SELECT or an ASK over the union of cfg, under keys, in dataset. timeout bounds the
// evaluation, not the reading of the registries into the store, which only adds and is never left
// half done.
func Free(ctx context.Context, d *Daemon, cfg *config.Config, keys []ed25519.PublicKey, query, dataset string, timeout time.Duration) (*FreeAnswer, error) {
	return FreeIn(ctx, d, cfg, keys, query, dataset, timeout, nil)
}

// narrowed is the default graph, the claim graphs (named), their side graphs and their description of a claims
// query of ds bounded by n: the records and the reader graph (the signers' labels and the claim graphs' metadata)
// as for every claims query; instead of the union of the claims, the unscoped graph and the graphs of n's scopes.
// Their side graphs (what their claims assert about other subjects) are what the union holds beside them
// (ADR-025 D2.2); two of them may hold the same triple, so the caller lists them as one graph (narrowUnion).
func (ds *prepared) narrowed(n *Narrow) (def, named, sides []string, graphs []ClaimGraph, err error) {
	for _, g := range ds.claims {
		if g != claimsIRI(ds.slot) {
			def = append(def, g)
		}
	}
	want := map[string]bool{}
	for _, s := range n.Scopes {
		want[oNS+s] = true
	}
	held := map[string]bool{}
	for _, g := range ds.graphs {
		if !g.Unscoped && !want[g.Seed] {
			continue
		}
		if g.Graph == "" {
			return nil, nil, nil, nil, fmt.Errorf("the view lists a claim graph without its name")
		}
		held[g.Seed] = true
		def = append(def, g.Graph)
		sides = append(sides, sideIRI(g.Graph))
		named = append(named, g.Graph)
		graphs = append(graphs, g)
	}
	for _, s := range n.Scopes {
		if !held[oNS+s] && !n.Configured[s] {
			return nil, nil, nil, nil, fmt.Errorf("%w: sha256:%s", ErrNotInView, s)
		}
	}
	return def, named, sides, graphs, nil
}

// ErrRebuilt is a free query the store was emptied under (`cockpit index rebuild`, epoch.go) between the view it
// read being found and its answer, twice: what it read may have been nothing, or part of the view, and is not an
// answer. The command line and MCP refuse it as the index being busy (index.busy).
var ErrRebuilt = errors.New("the index was rebuilt (cockpit index rebuild) while this query read it, and again when it was asked once more; ask again")

// errRebuiltUnder is one such query, which FreeIn asks once more.
var errRebuiltUnder = errors.New("the index was rebuilt while this query read it")

// beforeFreeQuery runs once a free query's view is prepared and held, before the query is sent, for a test.
var beforeFreeQuery func(slot string)

// rebuiltRetries counts the free queries asked once more because the store was emptied under them, for a test.
var rebuiltRetries atomic.Int64

// FreeIn is Free bounded by narrow (nil: the whole view), in the claims dataset only.
//
// A rebuild (Clear) takes no lock a query takes (epoch.go), so it can empty the store while a query of any
// configuration reads its view: the engine would then answer from an empty or half-emptied store, as if that
// were the answer. A query is answered only while the store's epoch is still the one its view was found or built
// in, read after the answer: one the store was emptied under is asked once more, which builds the view again,
// and refused with ErrRebuilt when that one is emptied under too.
func FreeIn(ctx context.Context, d *Daemon, cfg *config.Config, keys []ed25519.PublicKey, query, dataset string, timeout time.Duration, narrow *Narrow) (*FreeAnswer, error) {
	if _, err := index.CheckFreeQuery(query); err != nil {
		return nil, err
	}
	if narrow != nil && dataset == DatasetNanopub {
		return nil, fmt.Errorf("a query of the nanopub dataset cannot be narrowed to graphs")
	}
	ans, err := d.freeOnce(ctx, cfg, keys, query, dataset, timeout, narrow)
	if errors.Is(err, errRebuiltUnder) {
		rebuiltRetries.Add(1)
		ans, err = d.freeOnce(ctx, cfg, keys, query, dataset, timeout, narrow)
	}
	if errors.Is(err, errRebuiltUnder) {
		return nil, ErrRebuilt
	}
	return ans, err
}

// freeOnce is one try of FreeIn: errRebuiltUnder when the store was emptied under it.
func (d *Daemon) freeOnce(ctx context.Context, cfg *config.Config, keys []ed25519.PublicKey, query, dataset string, timeout time.Duration, narrow *Narrow) (*FreeAnswer, error) {
	tr := trace.From(ctx)
	ds, err := d.prepare(ctx, cfg, keys)
	if err != nil {
		return nil, err
	}
	defer func() {
		d.done(ctx, ds)
		tr.Mark("let the view go")
	}()
	form := datasetForm(ds.def, ds.named, query)
	loaded := 0
	var read []ClaimGraph
	if dataset != DatasetNanopub {
		// The graphs loaded for this repository are the named graphs (ADR-017, section 5): a derived fact
		// is reached only through GRAPH ?g, never in the claim view, and only this repository's loads and
		// those of its federation sources whose loads come along (section 6).
		var named []string
		def, scopes, graphs := ds.claims, ds.scopes, ds.graphs
		if narrow != nil {
			var sides []string
			if def, scopes, sides, graphs, err = ds.narrowed(narrow); err != nil {
				return nil, err
			}
			union, drop, err := d.narrowUnion(ctx, sides)
			if err != nil {
				return nil, err
			}
			defer drop()
			def = append(def, union)
		}
		if cfg.Raw.Index.Derived.Enabled {
			if named, err = d.LoadedGraphs(ctx, cfg); err != nil {
				return nil, err
			}
			if narrow != nil {
				// Only the loaded files named: a narrowed query run reads no other either (ADR-020).
				keep := map[string]bool{}
				for _, h := range narrow.Loaded {
					keep[GraphOf(strings.TrimPrefix(h, "sha256:"))] = true
				}
				named = slices.DeleteFunc(named, func(g string) bool { return !keep[g] })
			}
			// The description of the repository's loaded graphs (nk:LoadedGraph, ADR-018 section 4a): listed
			// per request as this repository's default graph, so another repository on the same view never
			// sees it (kton-review B1 on ADR-018); the catalogue's bookkeeping stays unlisted. Its sources'
			// loaded graphs are described too (ADR-017, section 6).
			def = append([]string(nil), def...)
			for _, c := range readCatalogues(ctx, cfg) {
				def = append(def, c.DescribedIRI())
			}
		}
		loaded = len(named)
		// And the view's claim graphs, one per scope (ADR-018): GRAPH ?g reads one scope's claims.
		named = append(append([]string(nil), scopes...), named...)
		form = datasetForm(def, named, query)
		read = graphs
	}
	tr.Mark("the dataset's graphs")
	if beforeFreeQuery != nil {
		beforeFreeQuery(ds.slot)
	}
	body, err := d.query(ctx, form, timeout)
	tr.Mark("query (the engine)")
	if err != nil {
		return nil, err
	}
	// The answer is one only while the store is the one the view was found or built in: a rebuild since may
	// have emptied it under the query, wholly or in part (FreeIn).
	if ds.epoch != "" {
		if err := d.sameEpoch(ctx, ds.epoch); errors.Is(err, errEpochMoved) {
			return nil, errRebuiltUnder
		} else if err != nil {
			return nil, err
		}
		tr.Mark("the store's epoch after the query")
	}
	res, err := ParseResults(body)
	if err != nil {
		return nil, err
	}
	tr.Mark("read the engine's answer")
	ans := &FreeAnswer{Results: *res, Registries: ds.registries, Kept: ds.kept, Loaded: loaded, Slot: ds.slot, Refused: ds.refused}
	ans.Graphs = read
	return ans, nil
}

// query sends a free query's form with its timeout. The timeout counts the query with the engine, not a wait for
// another's flush or restart (budget.go): ErrTimeout when the query used it up, ErrBusy when the index was busy
// that long before the query could be sent.
func (d *Daemon) query(ctx context.Context, form url.Values, timeout time.Duration) ([]byte, error) {
	qctx, b := withBudget(ctx, timeout)
	defer b.end()
	body, err := d.post(qctx, "/query", "application/sparql-results+json", form)
	if b.spentOut() {
		return nil, fmt.Errorf("%w (%s)", ErrTimeout, timeout)
	}
	if errors.Is(err, ErrBusy) {
		return nil, fmt.Errorf("%w: waited %s", ErrBusy, timeout)
	}
	return body, err
}

// ParseResults reads SPARQL 1.1 query results in JSON.
func ParseResults(body []byte) (*Results, error) {
	var raw struct {
		Head struct {
			Vars []string `json:"vars"`
		} `json:"head"`
		Results *struct {
			Bindings []map[string]Term `json:"bindings"`
		} `json:"results"`
		Boolean *bool `json:"boolean"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("reading the engine's answer: %w", err)
	}
	res := &Results{Vars: raw.Head.Vars, Rows: []map[string]string{}, Boolean: raw.Boolean}
	if res.Vars == nil {
		res.Vars = []string{}
	}
	if raw.Results != nil {
		for _, b := range raw.Results.Bindings {
			row := map[string]string{}
			for k, v := range b {
				row[k] = v.Value
			}
			res.Rows = append(res.Rows, row)
			res.Terms = append(res.Terms, b)
		}
	}
	return res, nil
}

// narrowPrefix names the graphs narrowUnion writes: urn:kton:narrow:<unix seconds>:<random>.
const narrowPrefix = kNS + "narrow:"

// narrowSweptAt is when this process last swept the narrowed unions a query left (a killed process leaves one).
var narrowSweptAt atomic.Int64

// narrowUnion is one graph that holds what sides hold, for a narrowed query's default graph: the store yields a
// triple once per default graph that holds it, so two side graphs that share a triple, listed each, would count
// it twice where the view's union counts it once (kton-review F1 on #386). One side graph is listed as it is;
// more are copied, in one update, into a graph of this query alone, which drop removes. A side graph is small
// (what claims assert about something other than themselves), so the copy is too.
func (d *Daemon) narrowUnion(ctx context.Context, sides []string) (string, func(), error) {
	if len(sides) == 1 {
		return sides[0], func() {}, nil
	}
	if len(sides) == 0 {
		return kNS + "none", func() {}, nil
	}
	now := time.Now().Unix()
	if last := narrowSweptAt.Load(); now-last > 600 && narrowSweptAt.CompareAndSwap(last, now) {
		d.sweepNarrowed(ctx, now-3600)
	}
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	g := narrowPrefix + strconv.FormatInt(now, 10) + ":" + hex.EncodeToString(b)
	drop := func() {
		dctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		_, _ = d.request(dctx, "/update", "", "update", "DROP SILENT GRAPH <"+g+">")
	}
	if err := d.update(ctx, []byte("INSERT { GRAPH <"+g+"> { ?s ?p ?o } } WHERE { VALUES ?g {"+iriValues(sides)+" } GRAPH ?g { ?s ?p ?o } }")); err != nil {
		drop()
		return "", nil, err
	}
	return g, drop, nil
}

// sweepNarrowed drops the narrowed unions written before before (unix seconds): what a query killed before its
// drop left. No query runs that long (its timeout is at most two minutes).
func (d *Daemon) sweepNarrowed(ctx context.Context, before int64) {
	rows, err := d.selectCSV(ctx, url.Values{"query": {`SELECT DISTINCT ?g WHERE { GRAPH ?g { } FILTER(STRSTARTS(STR(?g), "` + narrowPrefix + `")) }`}})
	if err != nil {
		return
	}
	for _, r := range rows {
		at, _, _ := strings.Cut(strings.TrimPrefix(r["g"], narrowPrefix), ":")
		if t, err := strconv.ParseInt(at, 10, 64); err == nil && t < before && iriOK(r["g"]) {
			_, _ = d.request(ctx, "/update", "", "update", "DROP SILENT GRAPH <"+r["g"]+">")
		}
	}
}
