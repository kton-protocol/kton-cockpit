package oxigraph

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/kton-protocol/kton-cockpit/cockpit/source"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/config"
)

// loaded.go keeps what `cockpit load` puts into the index (ADR-017): a file's RDF as a named graph
// whose name is the file's own IRI, https://kton.dev/o/<sha256 of its bytes>, and per repository a
// catalogue of the graphs loaded for it, beside one per federation source whose loads come along
// (section 6). Nothing here is signed or recorded outside the store: a rebuild of the index drops it, and
// the load lists load it again.

const (
	fileNS = "https://kton.dev/o/"
	// loadedNS names a loaded graph's catalogue entry fields, in the catalogue graph only.
	loadedNS = kNS + "loaded#"
)

// ErrLoadRefused is a load the index declines: a limit, or content the engine cannot read.
var ErrLoadRefused = errors.New("not loaded")

// ErrClash is a load whose graph name is a record's: a record graph of the store, or a record of the
// repository's union.
var ErrClash = errors.New("the hash names a record")

// LoadedGraph is one entry of a repository's catalogue.
type LoadedGraph struct {
	Graph     string `json:"graph"`     // https://kton.dev/o/<hex>
	Hash      string `json:"hash"`      // sha256:<hex>
	From      string `json:"from"`      // the path or hash it was loaded from
	MediaType string `json:"mediaType"` // the parser it was read with
	Triples   int64  `json:"triples"`
	Loaded    string `json:"loaded"` // when, RFC 3339
	// Paths are the output paths the steps that produced the file record for it; Label is what the
	// load named it (--label). Both describe the graph to a query (ADR-018, section 4a).
	Paths []string `json:"paths,omitempty"`
	Label string   `json:"label,omitempty"`
	// Source is the federation source that loaded it, "" for this repository's own load (ADR-017, section 6).
	Source string `json:"source,omitempty"`
}

// Description is how a loaded graph is found by a query (ADR-018, section 4a).
type Description struct {
	Paths []string
	Label string
}

// Catalogue names one catalogue of loaded graphs: what the repository at Root loaded itself (Source ""), or
// what its federation source Source loaded, loaded here for it (ADR-017, section 6). Each is the repository's
// own: another repository on this machine reading the same source keeps a catalogue of its own for it.
type Catalogue struct {
	Root   string
	Source string
}

func resolvedRoot(root string) string {
	abs, err := filepath.Abs(root)
	if err != nil {
		abs = root
	}
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		abs = real
	}
	return abs
}

// IRI is the catalogue's graph.
func (c Catalogue) IRI() string {
	if c.Source == "" {
		return kNS + "loaded:" + digest([]string{resolvedRoot(c.Root)})
	}
	return kNS + "loaded:" + digest([]string{resolvedRoot(c.Root), "source", c.Source})
}

// DescribedIRI is the graph describing the catalogue's graphs to a query (nk:LoadedGraph, ADR-018 section 4a):
// listed per request, apart from the catalogue's bookkeeping, which no query lists (ADR-017; kton-review on
// #208).
func (c Catalogue) DescribedIRI() string {
	return kNS + "loaded-described:" + strings.TrimPrefix(c.IRI(), kNS+"loaded:")
}

// CatalogueIRI is the graph listing what the repository at root loaded itself.
func CatalogueIRI(root string) string { return Catalogue{Root: root}.IRI() }

// DescribedIRI is the graph describing what the repository at root loaded itself to a query.
func DescribedIRI(root string) string { return Catalogue{Root: root}.DescribedIRI() }

// Catalogues are the catalogues a query of the repository reads: its own, then one per federation source
// whose loads come along (ADR-017, section 6), in the configuration's order.
func Catalogues(cfg *config.Config) []Catalogue {
	out := []Catalogue{{Root: cfg.RepoRoot}}
	for _, s := range cfg.Raw.Federation.Sources {
		if source.LoadsOn(s) {
			out = append(out, Catalogue{Root: cfg.RepoRoot, Source: s.Name})
		}
	}
	return out
}

// GraphOf is the graph a file's RDF is loaded into: its own IRI.
func GraphOf(hexHash string) string { return fileNS + hexHash }

// LoadGraph puts data, read as mediaType, into the graph of hexHash, and lists it in the catalogue
// of the repository at cfg.RepoRoot, refusing a load that would take the repository past maxTriples.
// The graph is replaced whole: the same hash is the same bytes, so loading it again changes nothing.
func (d *Daemon) LoadGraph(ctx context.Context, cfg *config.Config, hexHash string, data []byte, mediaType, from string, desc Description) (*LoadedGraph, error) {
	return d.LoadGraphIn(ctx, cfg, Catalogue{Root: cfg.RepoRoot}, hexHash, data, mediaType, from, desc)
}

// LoadGraphIn is LoadGraph into the catalogue c: the repository's own, or one of its sources'. The limit is
// the repository's, over all its catalogues together (ADR-017, section 6).
func (d *Daemon) LoadGraphIn(ctx context.Context, cfg *config.Config, c Catalogue, hexHash string, data []byte, mediaType, from string, desc Description) (*LoadedGraph, error) {
	if err := d.schema(ctx, true); err != nil {
		return nil, err
	}
	g := GraphOf(hexHash)
	cat := c.IRI()
	shared, err := d.listedAnywhere(ctx, g)
	if err != nil {
		return nil, err
	}
	if !shared {
		// A graph of that name that no catalogue lists is not a load: a record's graph shares the namespace
		// (a foton's is https://kton.dev/o/<its id>). Writing over it would take the record out of every
		// answer (kton-review L1 on #192).
		held, err := d.count(ctx, `SELECT (COUNT(*) AS ?n) WHERE { GRAPH <`+g+`> { ?s ?p ?o } }`)
		if err != nil {
			return nil, err
		}
		if held > 0 {
			return nil, fmt.Errorf("%w: %w: %s names a graph the index holds that is no load (a record's)", ErrLoadRefused, ErrClash, g)
		}
		req, err := d.newRequest(ctx, http.MethodPut, "/store?graph="+url.QueryEscape(g), mediaType, bytes.NewReader(data))
		if err != nil {
			return nil, err
		}
		if _, err := d.do(req); err != nil {
			_, _ = d.request(ctx, "/update", "", "update", "DROP SILENT GRAPH <"+g+">")
			return nil, fmt.Errorf("%w: the engine could not read it as %s: %v", ErrLoadRefused, mediaType, err)
		}
	}
	n, err := d.count(ctx, `SELECT (COUNT(*) AS ?n) WHERE { GRAPH <`+g+`> { ?s ?p ?o } }`)
	if err != nil {
		return nil, err
	}
	if n == 0 {
		if !shared {
			_, _ = d.request(ctx, "/update", "", "update", "DROP SILENT GRAPH <"+g+">")
		}
		return nil, fmt.Errorf("%w: it holds no triples as %s", ErrLoadRefused, mediaType)
	}
	have, err := d.loadedTriples(ctx, Catalogues(cfg), c, g)
	if err != nil {
		return nil, err
	}
	if limit := cfg.Raw.Index.Derived.MaxTriplesOrDefault(); have+n > limit {
		if !shared {
			_, _ = d.request(ctx, "/update", "", "update", "DROP SILENT GRAPH <"+g+">")
		}
		return nil, fmt.Errorf("%w: %d triples, and this repository has %d loaded already: past index.derived.maxTriples (%d)", ErrLoadRefused, n, have, limit)
	}
	when := time.Now().UTC().Format(time.RFC3339)
	// The description a query finds the graph by (ADR-018, section 4a): the catalogue is this
	// repository's default graph in a claims query, never copied into a view.
	described := fmt.Sprintf(`<%[3]s> a <%[1]sLoadedGraph> ; <%[1]sloadedAt> "%[2]s"^^<http://www.w3.org/2001/XMLSchema#dateTime>`, nkNS, when, g)
	for _, p := range desc.Paths {
		described += fmt.Sprintf(` ; <%spath> %s`, nkNS, nqLit(p))
	}
	// Not rdfs:label: the graph's name is the file's own IRI, which the records already label with
	// its path.
	if desc.Label != "" {
		described += fmt.Sprintf(` ; <%sloadedAs> %s`, nkNS, nqLit(desc.Label))
	}
	desc_ := c.DescribedIRI()
	// A source's catalogue says whose and which source's it is, so it is found and dropped when the source
	// is no longer configured, or no longer brings its loads (ADR-017, section 6).
	marker := ""
	if c.Source != "" {
		marker = fmt.Sprintf(` ;
INSERT DATA { GRAPH <%[1]s> { <%[1]s> <%[2]sof> <%[3]s> ; <%[2]ssource> %[4]s } }`, cat, loadedNS, CatalogueIRI(c.Root), nqLit(c.Source))
	}
	update := fmt.Sprintf(`DELETE WHERE { GRAPH <%[1]s> { <%[2]s> ?p ?o } } ;
DELETE WHERE { GRAPH <%[9]s> { <%[2]s> ?p ?o } } ;
INSERT DATA { GRAPH <%[1]s> { <%[2]s> <%[3]sfrom> %[4]s ; <%[3]smediaType> %[5]s ; <%[3]striples> "%[6]d"^^<http://www.w3.org/2001/XMLSchema#integer> ; <%[3]sloaded> "%[7]s"^^<http://www.w3.org/2001/XMLSchema#dateTime> } } ;
INSERT DATA { GRAPH <%[9]s> { %[8]s } }%[10]s`,
		cat, g, loadedNS, nqLit(from), nqLit(mediaType), n, when, described, desc_, marker)
	if _, err := d.request(ctx, "/update", "", "update", update); err != nil {
		return nil, err
	}
	return &LoadedGraph{Graph: g, Hash: "sha256:" + hexHash, From: from, MediaType: mediaType, Triples: n, Loaded: when,
		Paths: desc.Paths, Label: desc.Label, Source: c.Source}, nil
}

// Loaded lists the catalogue of the repository at root, by graph: what it loaded itself.
func (d *Daemon) Loaded(ctx context.Context, root string) ([]LoadedGraph, error) {
	return d.LoadedIn(ctx, Catalogue{Root: root})
}

// LoadedIn lists the catalogue c, by graph.
func (d *Daemon) LoadedIn(ctx context.Context, c Catalogue) ([]LoadedGraph, error) {
	if err := d.schema(ctx, true); err != nil {
		return nil, err
	}
	q := fmt.Sprintf(`SELECT ?g ?from ?type ?n ?when WHERE { GRAPH <%s> { ?g <%[2]sfrom> ?from ; <%[2]smediaType> ?type ; <%[2]striples> ?n ; <%[2]sloaded> ?when } } ORDER BY ?g`,
		c.IRI(), loadedNS)
	rows, err := d.selectCSV(ctx, url.Values{"query": {q}}) // the store's own dataset: the catalogue is a named graph
	if err != nil {
		return nil, err
	}
	out := []LoadedGraph{}
	for _, r := range rows {
		n, _ := strconv.ParseInt(r["n"], 10, 64)
		out = append(out, LoadedGraph{Graph: r["g"], Hash: "sha256:" + strings.TrimPrefix(r["g"], fileNS),
			From: r["from"], MediaType: r["type"], Triples: n, Loaded: r["when"], Source: c.Source})
	}
	return out, nil
}

// readCatalogues are cfg's catalogues but those of a source the read under ctx went past (binaries.ReadPast):
// what an unread source holds is left out of the answer, the graphs its load list brought too, as its records
// are (SPEC §9.8).
func readCatalogues(ctx context.Context, cfg *config.Config) []Catalogue {
	return slices.DeleteFunc(Catalogues(cfg), func(c Catalogue) bool { return c.Source != "" && binaries.Unread(ctx, c.Source) })
}

// LoadedGraphs is the graph names a query of the repository sees as its named graphs: those of all its
// catalogues (Catalogues) but an unread source's, each once.
func (d *Daemon) LoadedGraphs(ctx context.Context, cfg *config.Config) ([]string, error) {
	seen := map[string]bool{}
	out := []string{}
	for _, c := range readCatalogues(ctx, cfg) {
		l, err := d.LoadedIn(ctx, c)
		if err != nil {
			return nil, err
		}
		for _, g := range l {
			if !seen[g.Graph] {
				seen[g.Graph] = true
				out = append(out, g.Graph)
			}
		}
	}
	sort.Strings(out)
	return out, nil
}

// SourceCatalogues are the catalogues the index holds for sources of the repository at root, configured
// now or not.
func (d *Daemon) SourceCatalogues(ctx context.Context, root string) ([]Catalogue, error) {
	if err := d.schema(ctx, true); err != nil {
		return nil, err
	}
	q := fmt.Sprintf(`SELECT ?s WHERE { GRAPH ?c { ?c <%[1]sof> <%[2]s> ; <%[1]ssource> ?s } } ORDER BY ?s`, loadedNS, CatalogueIRI(root))
	rows, err := d.selectCSV(ctx, url.Values{"query": {q}})
	if err != nil {
		return nil, err
	}
	var out []Catalogue
	for _, r := range rows {
		out = append(out, Catalogue{Root: root, Source: r["s"]})
	}
	return out, nil
}

// DropCatalogue takes every graph out of the catalogue c, each out of the store when no other catalogue
// lists it, and the catalogue with them.
func (d *Daemon) DropCatalogue(ctx context.Context, c Catalogue) error {
	l, err := d.LoadedIn(ctx, c)
	if err != nil {
		return err
	}
	for _, g := range l {
		if _, err := d.DropLoadedIn(ctx, c, strings.TrimPrefix(g.Graph, fileNS)); err != nil {
			return err
		}
	}
	_, err = d.request(ctx, "/update", "", "update", "DROP SILENT GRAPH <"+c.IRI()+"> ; DROP SILENT GRAPH <"+c.DescribedIRI()+">")
	return err
}

// DropLoaded takes the graph of hexHash out of the repository's catalogue, and out of the store when
// no other repository's catalogue lists it. It says whether the repository had it.
func (d *Daemon) DropLoaded(ctx context.Context, root, hexHash string) (bool, error) {
	return d.DropLoadedIn(ctx, Catalogue{Root: root}, hexHash)
}

// DropLoadedIn is DropLoaded from the catalogue c.
func (d *Daemon) DropLoadedIn(ctx context.Context, c Catalogue, hexHash string) (bool, error) {
	if err := d.schema(ctx, true); err != nil {
		return false, err
	}
	g, cat := GraphOf(hexHash), c.IRI()
	had, err := d.count(ctx, `SELECT (COUNT(*) AS ?n) WHERE { GRAPH <`+cat+`> { <`+g+`> ?p ?o } }`)
	if err != nil || had == 0 {
		return false, err
	}
	if _, err := d.request(ctx, "/update", "", "update", `DELETE WHERE { GRAPH <`+cat+`> { <`+g+`> ?p ?o } } ;
DELETE WHERE { GRAPH <`+c.DescribedIRI()+`> { <`+g+`> ?p ?o } }`); err != nil {
		return true, err
	}
	still, err := d.listedAnywhere(ctx, g)
	if err != nil {
		return true, err
	}
	if !still {
		_, err = d.request(ctx, "/update", "", "update", "DROP SILENT GRAPH <"+g+">")
	}
	return true, err
}

// listedAnywhere says whether any repository's catalogue lists graph g: the graph is then in the store
// and in use, and its bytes are the same whoever loaded them.
func (d *Daemon) listedAnywhere(ctx context.Context, g string) (bool, error) {
	n, err := d.count(ctx, fmt.Sprintf(`SELECT (COUNT(*) AS ?n) WHERE { GRAPH ?c { <%s> <%sfrom> ?f } FILTER(STRSTARTS(STR(?c), "%sloaded:")) }`, g, loadedNS, kNS))
	return n > 0, err
}

// loadedTriples is how many triples the repository's catalogues list together, each graph once, without
// graph g. c is counted also when it is not among cats (a source no longer configured).
func (d *Daemon) loadedTriples(ctx context.Context, cats []Catalogue, c Catalogue, g string) (int64, error) {
	values := "<" + c.IRI() + ">"
	for _, x := range cats {
		if x != c {
			values += " <" + x.IRI() + ">"
		}
	}
	return d.count(ctx, fmt.Sprintf(`SELECT (SUM(?n) AS ?total) WHERE { { SELECT DISTINCT ?g ?n WHERE { VALUES ?c { %s } GRAPH ?c { ?g <%striples> ?n } FILTER(?g != <%s>) } } }`, values, loadedNS, g))
}

// count runs a query whose one row has one number, and reads it (0 for an empty answer).
func (d *Daemon) count(ctx context.Context, q string) (int64, error) {
	body, err := d.request(ctx, "/query", "text/csv", "query", q)
	if err != nil {
		return 0, err
	}
	lines := strings.Split(strings.TrimSpace(string(body)), "\n")
	if len(lines) < 2 {
		return 0, nil
	}
	n, _ := strconv.ParseInt(strings.TrimSpace(lines[1]), 10, 64)
	return n, nil
}
