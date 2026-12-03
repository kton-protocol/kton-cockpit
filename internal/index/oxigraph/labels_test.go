//go:build docker

package oxigraph_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/index/oxigraph"
)

// signerNames are the name and tier of every signer of a claim node, as a claims query reads them.
const signerNames = `PREFIX nk: <https://kton.dev/v/> PREFIX rdfs: <http://www.w3.org/2000/01/rdf-schema#>
SELECT DISTINCT ?a ?n ?t WHERE { ?c a nk:Claim ; nk:signer ?a . OPTIONAL { ?a rdfs:label ?n } OPTIONAL { ?a nk:tier ?t } }`

func signerRows(t *testing.T, d *oxigraph.Daemon, cfg *config.Config) (rows []string, slot string) {
	t.Helper()
	a, err := oxigraph.Free(context.Background(), d, cfg, keys(t, cfg), signerNames, oxigraph.DatasetClaims, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range a.Rows {
		rows = append(rows, r["a"]+" "+r["n"]+"/"+r["t"])
	}
	sort.Strings(rows)
	return rows, a.Slot
}

// A renamed key file, and a key moved to another tier, change what a claims query answers for the
// signer's name and tier, and cost one small update of the view's label graph: no full build and no
// patch (ADR-025 D1). A claim said afterwards is a patch, and its signer keeps the new name.
func TestOxigraph_ARenamedKeyFileIsOneLabelUpdate(t *testing.T) {
	ctx := context.Background()
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	r := testrepo.New(t)
	cfg := indexed(t, r)
	seed := r.SeedScope(t, "labels")
	prev := r.ChainClaimDirectly(t, "urn:example:labels", seed, seed, "one")
	d, err := oxigraph.Ensure(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { oxigraph.Stop(context.Background(), cfg) })

	before, slot := signerRows(t, d, cfg)
	if len(before) != 1 || !strings.HasSuffix(before[0], " "+testrepo.SessionID+"-claims/self") {
		t.Fatalf("setup: the claim signer's name and tier: %v", before)
	}
	kid := strings.Fields(before[0])[0]

	step := func(what string, change func(), want string) {
		t.Helper()
		change()
		f0, p0 := oxigraph.Builds()
		l0 := oxigraph.Relabels()
		rows, s := signerRows(t, d, cfg)
		f1, p1 := oxigraph.Builds()
		if f1 != f0 || p1 != p0 {
			t.Errorf("%s: %d full and %d patch builds, want none (fell back: %q)", what, f1-f0, p1-p0, oxigraph.LastFallback())
		}
		if n := oxigraph.Relabels() - l0; n != 1 {
			t.Errorf("%s: %d label updates, want one", what, n)
		}
		if s != slot {
			t.Errorf("%s: the query read another view (%s, not %s)", what, s, slot)
		}
		if len(rows) != 1 || rows[0] != kid+" "+want {
			t.Errorf("%s: the next answer says %v, want %s %s", what, rows, kid, want)
		}
		// Asked again with nothing changed, the label graph stays as it is.
		l1 := oxigraph.Relabels()
		signerRows(t, d, cfg)
		if oxigraph.Relabels() != l1 {
			t.Errorf("%s: the label graph was written again for an unchanged configuration", what)
		}
	}

	self := cfg.TierDir("self")
	renamed := filepath.Join(self, "renamed.pub")
	step("a renamed key file", func() {
		if err := os.Rename(filepath.Join(self, testrepo.SessionID+"-claims.pub"), renamed); err != nil {
			t.Fatal(err)
		}
	}, "renamed/self")

	step("a key moved to another tier", func() {
		peers := cfg.TierDir("peers")
		if err := os.MkdirAll(peers, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(renamed, filepath.Join(peers, "renamed.pub")); err != nil {
			t.Fatal(err)
		}
		cfg.Raw.Trust.Tiers = append(cfg.Raw.Trust.Tiers, "peers")
	}, "renamed/peers")

	// A claim after the rename is a patch, and the label graph holds the new name once.
	r.ChainClaimDirectly(t, "urn:example:labels", seed, prev, "two")
	f0, p0 := oxigraph.Builds()
	rows, _ := signerRows(t, d, cfg)
	if f1, p1 := oxigraph.Builds(); f1 != f0 || p1 != p0+1 {
		t.Errorf("a say after the rename: %d full and %d patch builds, want one patch (fell back: %q)", f1-f0, p1-p0, oxigraph.LastFallback())
	}
	if len(rows) != 1 || rows[0] != kid+" renamed/peers" {
		t.Errorf("after a say: %v", rows)
	}
	labels, err := labelTriples(ctx, d, slot)
	if err != nil {
		t.Fatal(err)
	}
	if len(labels) != 2 {
		t.Errorf("the label graph holds %d triples, want a name and a tier: %v", len(labels), labels)
	}
	// The union of the claims holds no label: the names are only in the label graph.
	union, err := d.GraphQuads(ctx, oxigraph.ClaimsIRI(slot))
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range union {
		if strings.HasPrefix(q.S.Value, "https://kton.dev/agent/") {
			t.Errorf("the union of the claims labels a signer: %+v", q)
		}
	}
}

// The label graph names only the keys that sign a claim node of the view: a trusted key that signed
// nothing, and the plankton key that signs records and no claim, have no label (ADR-025 Q4 (a)).
func TestOxigraph_LabelsOnlyForSignersInTheView(t *testing.T) {
	ctx := context.Background()
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	r := testrepo.New(t)
	cfg := indexed(t, r)
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	testrepo.TrustPub(t, cfg, "peers", "silent", hex.EncodeToString(pub))
	seed := r.SeedScope(t, "labels")
	r.ChainClaimDirectly(t, "urn:example:labels", seed, seed, "one")
	author(t, r, cfg, "a")
	d, err := oxigraph.Ensure(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { oxigraph.Stop(context.Background(), cfg) })

	rows, slot := signerRows(t, d, cfg)
	if len(rows) != 1 || !strings.HasSuffix(rows[0], " "+testrepo.SessionID+"-claims/self") {
		t.Fatalf("the signers of the claim nodes: %v", rows)
	}
	labels, err := labelTriples(ctx, d, slot)
	if err != nil {
		t.Fatal(err)
	}
	var named []string
	for _, q := range labels {
		if q.P.Value == "http://www.w3.org/2000/01/rdf-schema#label" {
			named = append(named, q.O.Value)
		}
	}
	if len(labels) != 2 || len(named) != 1 || named[0] != testrepo.SessionID+"-claims" {
		t.Errorf("the label graph: want the claim signer's name and tier only, got %v", labels)
	}
	all, err := oxigraph.Free(ctx, d, cfg, keys(t, cfg), `PREFIX rdfs: <http://www.w3.org/2000/01/rdf-schema#>
SELECT ?a ?n WHERE { ?a rdfs:label ?n FILTER(STRSTARTS(STR(?a), "https://kton.dev/agent/")) }`, oxigraph.DatasetClaims, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if len(all.Rows) != 1 {
		t.Errorf("a claims query sees labels of keys that sign no claim node: %v", all.Rows)
	}
}

// labelTriples are the label triples of slot's reader graph: those of a signer's node. The graph also holds the
// metadata of the scope graphs the view lists (ADR-025 D2.2).
func labelTriples(ctx context.Context, d *oxigraph.Daemon, slot string) ([]oxigraph.Quad, error) {
	g, err := d.ReaderGraph(ctx, slot)
	if err != nil {
		return nil, err
	}
	qs, err := d.GraphQuads(ctx, g)
	var out []oxigraph.Quad
	for _, q := range qs {
		if strings.HasPrefix(q.S.Value, "https://kton.dev/agent/") {
			out = append(out, q)
		}
	}
	return out, err
}
