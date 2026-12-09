//go:build docker

package oxigraph_test

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/index/oxigraph"

	"kton.dev/nekton/registry"
	"kton.dev/plankton/core"
	pkeys "kton.dev/plankton/keys"
)

// cosign adds keyFile's signature to the first claim of the registry at dir that keyFile has not signed.
func cosign(t *testing.T, dir, keyFile string) {
	t.Helper()
	priv, err := pkeys.Load(keyFile, nil)
	if err != nil {
		t.Fatal(err)
	}
	pub := priv.Public().(ed25519.PublicKey)
	reg, err := registry.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, rec := range reg.Records(0) {
		env := rec.Envelope
		if ok, _ := env.Verify(pub); ok {
			continue
		}
		payload, err := env.PayloadBytes()
		if err != nil {
			t.Fatal(err)
		}
		env.Signatures = append(env.Signatures[:len(env.Signatures):len(env.Signatures)], struct {
			KeyID string `json:"keyid"`
			Sig   string `json:"sig"`
		}{core.KeyIDHex(pub), base64.StdEncoding.EncodeToString(ed25519.Sign(priv, core.PAE(env.PayloadType, payload)))})
		id, isNew, err := reg.Add(env)
		if err != nil {
			t.Fatal(err)
		}
		if isNew || id != rec.ClaimID {
			t.Fatalf("the co-signature made a new record %s (new %v), want %s", id, isNew, rec.ClaimID)
		}
		return
	}
	t.Fatal("no claim to co-sign")
}

// What a refresh writes is what it brought (cockpit-runtime, ai1 v0.5.28: the log refilled to 0.5 GB within
// minutes of a few posts and pulls). A federation source read through git has no numbering (.seq is never
// shared), so every pull reads it from 0; that read wrote every record of the source again. Now it writes the
// records the registry does not list yet, and what it no longer holds still goes. Held against a full build of
// the same registries in a store of its own, after every step: the store's records and the registries'
// bookkeeping, the view's graphs, and the answers of queries over both datasets.
func TestOxigraph_AnIncrementalRefreshAnswersAsAFullRebuild(t *testing.T) {
	ctx := context.Background()
	idx := t.TempDir()
	t.Setenv("COCKPIT_INDEX_DIR", idx)
	base := t.TempDir()
	own := newRefreshSource(t, "own", 2, 4, base)
	cfg := indexed(t, own.r)
	b := newRefreshSource(t, "b", 2, 6, base)
	c := newRefreshSource(t, "c", 1, 4, base)
	author(t, b.r, indexed(t, b.r), "b-foton")
	b.pull(t)
	snapshotC := filepath.Join(base, "c-before")
	if out, err := exec.Command("cp", "-r", c.read, snapshotC).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	for _, s := range []*refreshSource{b, c} {
		self := cfg.TierDir("self")
		for kn, key := range map[string]string{"claims": s.r.Key(testrepo.SessionID + "-claims"), "plankton": s.r.Key(testrepo.SessionID)} {
			if err := os.WriteFile(filepath.Join(self, s.name+kn+".pub"), []byte(hexPub(t, key)+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		cfg.Raw.Federation.Sources = append(cfg.Raw.Federation.Sources, dirSource(t, s.name, s.read))
	}
	d, err := oxigraph.Ensure(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { oxigraph.Stop(context.Background(), cfg) })
	bNek := oxigraph.RegIRI(filepath.Join(b.read, config.Dir, "nekton"))
	var written map[string]int
	undo := oxigraph.SetApplyWritten(func(reg string, records int) { written[reg] += records })
	defer undo()

	step := func(label string) {
		t.Helper()
		written = map[string]int{}
		ks := keys(t, cfg)
		got, err := d.Prepare(ctx, cfg, ks)
		if err != nil {
			t.Fatalf("%s: %v", label, err)
		}
		mine := snapshotOf(t, d, cfg, ks, got.Slot)
		// The reference: the same registries read whole into an empty store of its own.
		t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
		ref, err := oxigraph.Ensure(ctx, cfg)
		if err != nil {
			t.Fatal(err)
		}
		was := written
		written = map[string]int{}
		full, err := ref.Prepare(ctx, cfg, ks)
		if err != nil {
			t.Fatalf("%s: the full build: %v", label, err)
		}
		theirs := snapshotOf(t, ref, cfg, ks, full.Slot)
		oxigraph.Stop(ctx, cfg)
		written = was
		t.Setenv("COCKPIT_INDEX_DIR", idx)
		for _, part := range []string{"store", "view", "answers"} {
			sameSet(t, label+": "+part+", incremental against a full rebuild", mine[part], theirs[part])
		}
	}
	step("first build")

	own.say(t, 1)
	step("the own registry: one claim")

	b.say(t, 3)
	b.pull(t)
	step("source b pulled: three claims")
	if n := written[bNek]; n != 3 {
		t.Errorf("source b's pull of three claims wrote %d records, want 3 (the registry was read from 0)", n)
	}

	c.say(t, 2)
	b.say(t, 1)
	c.pull(t)
	b.pull(t)
	step("both pulled")

	// A record the source lists already gets a co-signature by another trusted key: its attribution to that key is new
	// (kton-review on #560), while the record itself is listed and not written again.
	cosign(t, filepath.Join(b.r.Root, config.Dir, "nekton"), b.r.Key(testrepo.SessionID))
	b.pull(t)
	step("a listed record co-signed by another trusted key")
	if n := written[bNek]; n != 0 {
		t.Errorf("a co-signature wrote %d records, want 0 (the record is listed)", n)
	}

	// A source going back (a reset of its checkout) loses records: they go, from the store and the view.
	if err := os.RemoveAll(c.read); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("cp", "-r", snapshotC, c.read).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	step("source c went back")

	c.say(t, 1)
	c.pull(t)
	step("source c pulled again")
}

// snapshotOf is what a store holds for cfg's view under ks, in names that hold across stores: the records of the
// registries and their bookkeeping (without what counts arrivals, which numbers in the order things came), the
// view's graphs, and query answers over both datasets.
func snapshotOf(t *testing.T, d *oxigraph.Daemon, cfg *config.Config, ks []ed25519.PublicKey, slot string) map[string][]string {
	t.Helper()
	ctx := context.Background()
	out := map[string][]string{}
	var store []string
	for _, l := range registryDump(t, d) {
		if strings.Contains(l, "<urn:kton:arrived:") || strings.Contains(l, "urn:kton:arrived:") || strings.Contains(l, "urn:kton:arrivals") ||
			strings.Contains(l, "urn:kton:generation") || strings.Contains(l, "urn:kton:settled:") {
			continue
		}
		store = append(store, l)
	}
	rows, err := d.IndexRows(ctx, `SELECT ?s ?p ?o WHERE { GRAPH <urn:kton:index> { ?n <urn:kton:aReg> ?r ; ?p ?o BIND(?r AS ?s) } }`)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		store = append(store, "A "+r["s"]+" "+r["p"]+" "+r["o"])
	}
	// The chain links of the claims a registry holds (those of a claim none holds any more stay until a sweep, as
	// before: no view reads them).
	rows, err = d.IndexRows(ctx, `SELECT DISTINCT ?s ?p ?o WHERE { GRAPH <urn:kton:links> { ?s ?p ?o }
  GRAPH <urn:kton:index> { ?r <urn:kton:holds> ?g FILTER(STRSTARTS(STR(?g), STR(?s))) } }`)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		store = append(store, "L "+r["s"]+" "+r["p"]+" "+r["o"])
	}
	sort.Strings(store)
	out["store"] = store

	canon, err := d.Canonical(ctx, slot)
	if err != nil {
		t.Fatal(err)
	}
	names, err := d.ViewGraphs(ctx, slot)
	if err != nil {
		t.Fatal(err)
	}
	var view []string
	for name, g := range names {
		qs, err := d.GraphQuads(ctx, g)
		if err != nil {
			t.Fatal(err)
		}
		for _, q := range qs {
			view = append(view, name+" "+canon(oxigraph.QuadKey(q)))
		}
	}
	sort.Strings(view)
	out["view"] = view

	var answers []string
	for _, q := range []struct{ dataset, query string }{
		{oxigraph.DatasetNanopub, `SELECT ?s ?p ?o WHERE { ?s ?p ?o }`},
		{oxigraph.DatasetNanopub, `SELECT ?g ?s ?p ?o WHERE { GRAPH ?g { ?s ?p ?o } }`},
		{oxigraph.DatasetClaims, `SELECT ?s ?p ?o WHERE { ?s ?p ?o }`},
		{oxigraph.DatasetClaims, `SELECT ?g ?s ?p ?o WHERE { GRAPH ?g { ?s ?p ?o } }`},
	} {
		a, err := oxigraph.Free(ctx, d, cfg, ks, q.query, q.dataset, time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range a.Rows {
			var cols []string
			for _, k := range []string{"g", "s", "p", "o"} {
				v := r[k]
				if strings.HasPrefix(v, "_:") {
					v = "_:b"
				}
				cols = append(cols, canon(v))
			}
			answers = append(answers, q.dataset+" "+strings.Join(cols, " "))
		}
	}
	sort.Strings(answers)
	out["answers"] = answers
	return out
}

// sameSet fails with every line one of got and want has and the other has not.
func sameSet(t *testing.T, what string, got, want []string) {
	t.Helper()
	have := map[string]int{}
	for _, l := range got {
		have[l]++
	}
	for _, l := range want {
		have[l]--
	}
	var diff []string
	for l, n := range have {
		switch {
		case n > 0:
			diff = append(diff, "+ "+l)
		case n < 0:
			diff = append(diff, "- "+l)
		}
	}
	if len(diff) > 0 {
		sort.Strings(diff)
		t.Fatalf("%s: %d lines differ (+ only incremental, - only the full rebuild):\n  %s", what, len(diff), strings.Join(diff, "\n  "))
	}
}
