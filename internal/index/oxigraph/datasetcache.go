package oxigraph

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/flock"
)

// A query's dataset (the graphs a configuration's trusted keys may see) changes only when a
// registry moves or the keys change. It is kept on disk under exactly that, so a query against
// registries that did not move is the query alone: no reading in, no asking the store what it holds.
// The positions are read from the registries' own files, by their Stat (binaries.Stat: the numbering
// and a stat of every object file, ctime included, no record parsed), which is what reading in compares too.

// A query's default graph is one view graph per configuration, not the records' graphs listed one
// by one: the engine joins over a union of a few thousand default graphs graph by graph, which on a
// union of 24 registries made a four-pattern join run for minutes instead of a second. The view is
// the union copied once, when the dataset is computed, and marked with the dataset's key; a kept
// dataset is used only while its view still carries that mark.

// datasetKey names the configuration (slot: its registries and trusted keys, wherever they stand)
// and the dataset of these registries, at their current positions, under keys (key). The key is ""
// when a position cannot be read, and then nothing is kept.
func datasetKey(inputs []binaries.Input, keys []ed25519.PublicKey, view string) (slot, key string) {
	var regs, parts []string
	unread := false
	for _, in := range inputs {
		for _, dir := range []string{in.PlanktonDir, in.NektonDir} {
			regs = append(regs, regIRI(dir))
			st, err := readStat(dir)
			if err != nil {
				unread = true
				continue
			}
			part := st.String()
			if st.Racy {
				// A Racy Stat may stay equal across a write (binaries.Stat), so the key it gives must never
				// match one kept: a key of its own, once. The view is still built or patched and marked with it.
				nonce := make([]byte, 8)
				_, _ = rand.Read(nonce)
				part += "racy:" + hex.EncodeToString(nonce)
			}
			parts = append(parts, regIRI(dir)+"="+part)
		}
	}
	ids := make([]string, 0, len(keys))
	for k := range trustedIDs(keys) {
		ids = append(ids, k)
	}
	sort.Strings(ids)
	slot = digest(append(regs, ids...))
	if unread {
		return slot, ""
	}
	return slot, digest(append(append(parts, ids...), "view="+view))
}

// readStat reads a registry's Stat for a query: binaries.ReadStat, which a test replaces to read one Racy.
var readStat = binaries.ReadStat

func digest(parts []string) string {
	b, _ := json.Marshal(parts)
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:16])
}

func viewIRI(slot string) string   { return kNS + "view:" + slot }
func claimsIRI(slot string) string { return kNS + "view:" + slot + ":claims" }

// labelsIRI is a reader's graph (ADR-025 D2.2): the name and tier its configuration gives each key that signs a
// claim node of the view (D1), and the metadata of the scope graphs it lists. It is listed as one more default
// graph of a claims query and is not part of the union of the claims, so a rename or a changed tier writes its
// labels alone, into a new generation (labels.go).
func labelsIRI(slot string) string { return kNS + "view:" + slot + ":labels" }

// The reader graph has generations (kton-review F2 on #342): a build that moves a scope to another graph writes a
// new one, <labels>:<gen>, and the mark names the current one (urn:kton:reader). A query that prepared before
// keeps the generation its dataset names, whose metadata describes the graphs that dataset lists; the old
// generation is emptied once no query of the reader is in flight (shared.go, dropPending).
const readerP = kNS + "reader"

func newReaderIRI(slot string) string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return labelsIRI(slot) + ":" + hex.EncodeToString(b)
}

// claimsDefault is the default graph of a claims query of slot's view: the records, the union of the
// claims, and the reader graph (reader: its current generation).
func claimsDefault(slot, reader string) []string {
	return []string{viewIRI(slot), claimsIRI(slot), reader}
}

// readerGraph is the generation of slot's reader graph its mark names.
func (d *Daemon) readerGraph(ctx context.Context, slot string) (string, error) {
	rows, err := d.selectCSV(ctx, url.Values{"query": {"SELECT ?g WHERE { GRAPH <" + markIRI(slot) + "> { <" + viewIRI(slot) + "> <" + readerP + "> ?g } }"}})
	if err != nil {
		return "", err
	}
	if len(rows) > 0 && iriOK(rows[0]["g"]) {
		return rows[0]["g"], nil
	}
	return labelsIRI(slot), nil
}

func markIRI(slot string) string { return kNS + "view-of:" + slot }

func (d *Daemon) datasetDir() string { return filepath.Join(d.Dir, "datasets") }

type keptFile struct {
	Key        string
	Named      []string
	Scopes     []string
	Graphs     []ClaimGraph
	Registries int
}

// keptDataset is slot's dataset as kept under key, when the view still holds it; labels is the digest of
// the names and tiers its label graph was written from (labelsDigest), "" for none.
func (d *Daemon) keptDataset(ctx context.Context, slot, key string) (ds *prepared, labels string, ok bool) {
	if d.Dir == "" || key == "" {
		return nil, "", false
	}
	b, err := os.ReadFile(filepath.Join(d.datasetDir(), slot+".json"))
	if err != nil {
		return nil, "", false
	}
	var k keptFile
	if json.Unmarshal(b, &k) != nil || k.Key != key {
		return nil, "", false
	}
	for _, g := range k.Graphs {
		if g.Graph == "" {
			return nil, "", false // kept before the graphs' names were (a narrowed ask finds its graphs by them)
		}
	}
	var reader, epoch string
	if labels, reader, epoch, ok = d.viewMark(ctx, slot, key); !ok {
		return nil, "", false
	}
	return &prepared{def: []string{viewIRI(slot)}, claims: claimsDefault(slot, reader),
		named: k.Named, scopes: k.Scopes, graphs: k.Graphs, slot: slot, registries: k.Registries, kept: true, epoch: epoch}, labels, true
}

// viewLabels tells whether slot's view holds the dataset key names (another process may have replaced it)
// and reads, in the same request, the digest of the names and tiers its label graph was written from ("" for
// none) and the generation of its reader graph.
func (d *Daemon) viewLabels(ctx context.Context, slot, key string) (labels, reader string, ok bool) {
	labels, reader, _, ok = d.viewMark(ctx, slot, key)
	return labels, reader, ok
}

// viewMark is viewLabels and, in the same request, the store's epoch the view stands in (epoch.go; "" for none).
func (d *Daemon) viewMark(ctx context.Context, slot, key string) (labels, reader, epoch string, ok bool) {
	v := "<" + viewIRI(slot) + ">"
	q := "SELECT ?l ?r ?e WHERE { GRAPH <" + markIRI(slot) + "> { " + v + " <" + kNS + "key> " + strconv.Quote(key) +
		" OPTIONAL { " + v + " <" + kNS + "labels> ?l } OPTIONAL { " + v + " <" + readerP + "> ?r } }" +
		" OPTIONAL { GRAPH <" + indexGraph + "> { <" + indexGraph + "> <" + epochPred + "> ?e } } }"
	body, err := d.post(ctx, "/query", "application/sparql-results+json", url.Values{"query": {q}})
	if err != nil {
		return "", "", "", false
	}
	r, err := ParseResults(body)
	if err != nil || len(r.Rows) == 0 {
		return "", "", "", false
	}
	reader = r.Rows[0]["r"]
	if reader == "" {
		reader = labelsIRI(slot)
	}
	return r.Rows[0]["l"], reader, r.Rows[0]["e"], true
}

// stageChunk is how much of a graph one graph-store request carries: well under the engine's body limit.
var stageChunk = 32 << 20

// stage appends qs to graph g through the graph store, in chunks of about stageChunk bytes cut only
// where the subject changes, so a node's triples (and any blank node among them) stay in one request.
// staged counts the graphs uploaded, for a test that a rebuild uploads only what changed.
var staged atomic.Int64

func (d *Daemon) stage(ctx context.Context, g string, qs []Quad) error {
	return d.stageIn(ctx, g, qs, stageChunk, nil)
}

// stageIn is stage in requests of about chunk bytes; after, when not nil, runs after each request.
func (d *Daemon) stageIn(ctx context.Context, g string, qs []Quad, chunk int, after func()) error {
	staged.Add(1)
	var b bytes.Buffer
	send := func() error {
		if b.Len() == 0 {
			return nil
		}
		req, err := d.newRequest(ctx, http.MethodPost, "/store?graph="+url.QueryEscape(g), "application/n-triples", bytes.NewReader(b.Bytes()))
		if err != nil {
			return err
		}
		_, err = d.do(req)
		b.Reset()
		if err == nil && after != nil {
			after()
		}
		return err
	}
	for i, q := range qs {
		// Each graph-store request gets fresh blank nodes, so a blank node's link could be lost at a
		// chunk cut. The view holds none today; one that appears fails here, loudly (kton-review B1).
		if q.S.Type == "bnode" || q.O.Type == "bnode" {
			return fmt.Errorf("a blank node in the view (%s): the view is written in chunks, and a blank node cannot cross them", ntTerm(q.S))
		}
		if b.Len() >= chunk && i > 0 && q.S != qs[i-1].S {
			if err := send(); err != nil {
				return err
			}
		}
		b.WriteString(ntTerm(q.S) + " " + ntTerm(q.P) + " " + ntTerm(q.O) + " .\n")
	}
	return send()
}

// update sends one SPARQL update as the request body, which a large one needs: a form would
// encode every byte of it again.
func (d *Daemon) update(ctx context.Context, body []byte) error {
	req, err := d.newRequest(ctx, http.MethodPost, "/update", "application/sparql-update", bytes.NewReader(body))
	if err != nil {
		return err
	}
	_, err = d.do(req)
	return err
}

func (d *Daemon) keepDataset(slot, key string, p *prepared) {
	if d.Dir == "" || key == "" {
		return
	}
	b, _ := json.Marshal(keptFile{key, p.named, p.scopes, p.graphs, p.registries})
	if os.MkdirAll(d.datasetDir(), 0o755) != nil {
		return
	}
	tmp := filepath.Join(d.datasetDir(), slot+"."+strconv.Itoa(os.Getpid())+".tmp")
	if os.WriteFile(tmp, b, 0o644) == nil {
		os.Rename(tmp, filepath.Join(d.datasetDir(), slot+".json"))
	}
}

// forgetDatasets drops every kept dataset: the store they describe was emptied.
func (d *Daemon) forgetDatasets() {
	if d.Dir != "" {
		os.RemoveAll(d.datasetDir())
	}
}

// claimGraphs are the scope graphs slot's mark lists now (ADR-025 D2).
func (d *Daemon) claimGraphs(ctx context.Context, slot string) ([]string, error) {
	ls, err := d.readListings(ctx, slot)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, l := range ls {
		out = append(out, l.graph)
	}
	slices.Sort(out)
	return out, nil
}

// sweepStaging drops slot's staging graphs: what a build staged and never put in place.
func (d *Daemon) sweepStaging(ctx context.Context, slot string) error {
	q := `SELECT DISTINCT ?g WHERE { GRAPH ?g { } FILTER(STRSTARTS(STR(?g), "` + kNS + "view:" + slot + `:") && CONTAINS(STR(?g), ":staging:")) }`
	body, err := d.post(ctx, "/query", "application/sparql-results+json", url.Values{"query": {q}})
	if err != nil {
		return err
	}
	r, err := ParseResults(body)
	if err != nil {
		return err
	}
	// In chunks (evict.go, dropChunked): a build killed before its last update can leave staging as large as the
	// view, and one DROP of it is a transaction the daemon holds whole in memory (cockpit-runtime 5796f463).
	for _, row := range r.Rows {
		if err := d.dropChunked(ctx, row["g"]); err != nil {
			return err
		}
	}
	return nil
}

// ErrPartialView is a view whose union of the claims does not hold what its claim graphs hold, even when
// built whole: the index would answer partially, and a query fails instead (PRINCIPLES.md, principle 6).
var ErrPartialView = errors.New("the index's view is not whole")

// viewChecks counts the self-checks run, for a test that a warm query runs none.
var viewChecks atomic.Int64

// checkView holds what slot's view promises against what it holds, once per build or patch: every claim
// node of its claim graphs (scopes) is a node of its union of the claims, which a query reads, and the
// union has no other. Two counts of the claims' rdf:type, one in the union and one over the claim graphs by
// name: each a seek into the graph's own index, whatever else the store holds (about 20 ms for 10,000 claims
// in 100 graphs; one query counting both took five times as long). A node the union lost, a node in two
// graphs, and a node left in the union with no graph all show as a difference.
func (d *Daemon) checkView(ctx context.Context, slot string, scopes []string) (union, graphs int, err error) {
	viewChecks.Add(1)
	typed := "{ ?s a <" + nkNS + "Claim> }"
	n, err := d.count(ctx, "SELECT (COUNT(*) AS ?n) WHERE { GRAPH <"+claimsIRI(slot)+"> "+typed+" }")
	if err != nil || len(scopes) == 0 {
		return int(n), 0, err
	}
	var q strings.Builder
	q.WriteString("SELECT (COUNT(*) AS ?n) WHERE { VALUES ?g {")
	for _, g := range scopes {
		q.WriteString(" <" + g + ">")
	}
	q.WriteString(" } GRAPH ?g " + typed + " }")
	m, err := d.count(ctx, q.String())
	return int(n), int(m), err
}

// partialViews counts the views the self-check found not whole, for a test.
var partialViews atomic.Int64

// viewWhole is checkView's verdict on the view slot's build just marked with key: nil for a whole view; for
// another, the view is unmarked, so the next build replaces it whole, and the error wraps ErrPartialView. It
// counts under the slot's lock, which every build and patch takes, so no other build changes the view between
// the two counts; a view another build has marked since (another key) is that build's to check.
func (d *Daemon) viewWhole(ctx context.Context, slot, key string, scopes []string) error {
	if d.Dir != "" {
		unlock, err := flock.Lock(filepath.Join(d.datasetDir(), slot+".lock"))
		if err != nil {
			return err
		}
		defer unlock()
		if _, _, ok := d.viewLabels(ctx, slot, key); !ok {
			return nil
		}
	}
	union, graphs, err := d.checkView(ctx, slot, scopes)
	if err != nil {
		return fmt.Errorf("checking the index's view: %w", err)
	}
	unrecorded, err := d.unrecordedRecords(ctx, slot)
	if err != nil {
		return fmt.Errorf("checking the index's view: %w", err)
	}
	if union == graphs && unrecorded == 0 {
		return nil
	}
	partialViews.Add(1)
	if err := d.unmark(ctx, slot); err != nil {
		return err
	}
	if unrecorded > 0 {
		return fmt.Errorf("%w: its records graph attributes %d records whose own triples it lacks", ErrPartialView, unrecorded)
	}
	return fmt.Errorf("%w: its union of the claims holds %d claim nodes, its claim graphs %d", ErrPartialView, union, graphs)
}

// unrecordedRecords counts the plankton records slot's records graph attributes (prov:wasAttributedTo, from an
// attribution graph the view took) without holding the record's own triples (its prov:Activity node, which every
// record's own graph has): a record graph the view lost, or never took, beside its attribution. A query over the
// records would answer without it while a query over attribution answers with it (kton-review on #466). The
// count over claims above cannot see it, as the records graph holds no claim. One query over the attribution
// triples of the view's own graph, each a seek for its record's type; a records graph that has no attribution costs
// nothing. It holds the records graph against itself only: a record whose attribution is missing too, or one nobody
// trusted, is not seen here (as for the claims, what the store lacks is the epoch's).
func (d *Daemon) unrecordedRecords(ctx context.Context, slot string) (int, error) {
	n, err := d.count(ctx, "SELECT (COUNT(DISTINCT ?r) AS ?n) WHERE { GRAPH <"+viewIRI(slot)+"> { ?r <"+provNS+"wasAttributedTo> ?k "+
		"FILTER NOT EXISTS { ?r a <"+provNS+"Activity> } } }")
	return int(n), err
}

const provNS = "http://www.w3.org/ns/prov#"

// unmark takes slot's view's key and record-list hash out of its mark: the view is then neither kept nor
// patched, and the next build writes it whole. The rest of the mark stays, so a sweep still finds it.
func (d *Daemon) unmark(ctx context.Context, slot string) error {
	if d.Dir != "" {
		_ = os.Remove(filepath.Join(d.datasetDir(), slot+".json"))
	}
	m, v := markIRI(slot), viewIRI(slot)
	return d.update(ctx, []byte("DELETE WHERE { GRAPH <"+m+"> { <"+v+"> <"+kNS+"key> ?k } } ;\nDELETE WHERE { GRAPH <"+m+"> { <"+v+"> <"+kNS+"defHash> ?h } }"))
}
