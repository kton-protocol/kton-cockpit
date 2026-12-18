//go:build docker

package oxigraph_test

import (
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/index/oxigraph"
)

// SPEC §12.4: `cockpit index rebuild` of one configuration lands while a query of another one is in flight (its view
// prepared and held, its query not yet answered). The rebuild empties the whole store, the other's view included: the
// query in flight answers with every row of its view, or is refused; never with no row, or some, as if that were the
// answer (audit 18.12., weak point 1).
func TestShared_AQueryInFlightWhileAnotherConfigurationRebuildsGetsItsRowsOrARefusal(t *testing.T) {
	ctx := context.Background()
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	r := testrepo.New(t)
	cfg := indexed(t, r)
	seed := r.SeedScope(t, "s")
	prev := seed
	for i := 0; i < 5; i++ {
		prev = r.ChainClaimDirectly(t, fmt.Sprintf("urn:example:%d", i), seed, prev, fmt.Sprint("step", i))
	}
	d, err := oxigraph.Ensure(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { oxigraph.Stop(context.Background(), cfg) })
	// Another configuration, another repository, on the same daemon: the one that rebuilds.
	other := indexed(t, testrepo.New(t))
	od, err := oxigraph.Ensure(ctx, other)
	if err != nil {
		t.Fatal(err)
	}
	ks := keys(t, cfg)
	ask := func() (*oxigraph.FreeAnswer, error) {
		return oxigraph.Free(ctx, d, cfg, ks, `SELECT ?c WHERE { ?c a <https://kton.dev/v/Claim> }`, oxigraph.DatasetClaims, time.Minute)
	}
	warm, err := ask()
	if err != nil {
		t.Fatal(err)
	}
	want := len(warm.Rows)
	if want == 0 {
		t.Fatal("setup: the view holds no claim node")
	}
	for _, c := range []struct {
		name string
		// every rebuilds before each try of the query, not only the first.
		every bool
	}{{"once", false}, {"before every try", true}} {
		t.Run(c.name, func(t *testing.T) {
			if _, err := ask(); err != nil { // the view kept again, as a warm query finds it
				t.Fatal(err)
			}
			rebuilds := 0
			undo := oxigraph.SetBeforeFreeQuery(func(string) {
				if c.every || rebuilds == 0 {
					rebuilds++
					if err := od.Clear(ctx); err != nil {
						t.Error(err)
					}
				}
			})
			a, err := ask()
			undo()
			if rebuilds == 0 {
				t.Fatal("the rebuild did not land")
			}
			switch {
			case err == nil && len(a.Rows) != want:
				t.Fatalf("the query in flight answered %d rows with no refusal, %d before the rebuild", len(a.Rows), want)
			case err != nil && !errors.Is(err, oxigraph.ErrRebuilt):
				t.Fatalf("the query in flight failed, but not as rebuilt under it: %v", err)
			case c.every && err == nil:
				t.Fatalf("emptied under at every try, the query answered (%d rows)", len(a.Rows))
			case !c.every && err != nil:
				t.Fatalf("emptied under once, the query was refused rather than asked again: %v", err)
			}
			after, err := ask()
			if err != nil {
				t.Fatal(err)
			}
			if len(after.Rows) != want {
				t.Fatalf("the next query answers %d rows, want %d", len(after.Rows), want)
			}
		})
	}
}

// ADR-025 D1, SPEC §12.4: two configurations that read one view (the same registries and trusted keys) and name or
// tier its signers differently read their own names and tiers, whichever of them labelled the view last: a query in
// flight keeps the labels its configuration gave when it prepared. The generations the relabels replaced are let
// go: the sweep leaves one a query still holds and empties it once no query does (audit 18.12., weak point 2).
func TestShared_TwoConfigurationsOfOneViewReadTheirOwnNamesAndTiers(t *testing.T) {
	ctx := context.Background()
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	r := testrepo.New(t)
	cfg := indexed(t, r)
	seed := r.SeedScope(t, "labels")
	r.ChainClaimDirectly(t, "urn:example:labels", seed, seed, "one")
	d, err := oxigraph.Ensure(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { oxigraph.Stop(context.Background(), cfg) })

	// b: the same repository root, registries and keys; every key in tier "peers", the claim key's file renamed.
	b := *cfg
	b.KeysDir = t.TempDir()
	b.Raw.Trust.Tiers = []string{"peers"}
	if err := os.MkdirAll(b.TierDir("peers"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, k := range cfg.TrustedKeys() {
		name := filepath.Base(k.Path)
		if name == testrepo.SessionID+"-claims.pub" {
			name = "renamed.pub"
		}
		raw, err := os.ReadFile(k.Path)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(b.TierDir("peers"), name), raw, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ka, kb := keys(t, cfg), keys(t, &b)

	rowsA, slot := signerRows(t, d, cfg)
	if len(rowsA) != 1 || !strings.HasSuffix(rowsA[0], " "+testrepo.SessionID+"-claims/self") {
		t.Fatalf("setup: the claim signer's name and tier under a: %v", rowsA)
	}
	kid := strings.Fields(rowsA[0])[0]
	wantA, wantB := kid+" "+testrepo.SessionID+"-claims/self", kid+" renamed/peers"
	signer := func(h *oxigraph.HeldView) string {
		t.Helper()
		res, err := h.Ask(ctx, signerNames)
		if err != nil {
			t.Fatal(err)
		}
		var rows []string
		for _, x := range res.Rows {
			rows = append(rows, x["a"]+" "+x["n"]+"/"+x["t"])
		}
		return strings.Join(rows, ", ")
	}

	// Interleaved: a prepares, b prepares (and labels the view its way), then each asks.
	ha, err := d.HoldPrepared(ctx, cfg, ka)
	if err != nil {
		t.Fatal(err)
	}
	hb, err := d.HoldPrepared(ctx, &b, kb)
	if err != nil {
		t.Fatal(err)
	}
	if s := hb.Slot(); s != slot {
		t.Fatalf("setup: b reads view %s, a %s; want one view", s, slot)
	}
	if got := signer(ha); got != wantA {
		t.Errorf("a, prepared before b labelled the view: %q, want %q", got, wantA)
	}
	if got := signer(hb); got != wantB {
		t.Errorf("b: %q, want %q", got, wantB)
	}
	// A third ask of a, while b's is still in flight: a's labels again, and b's query keeps b's.
	ha2, err := d.HoldPrepared(ctx, cfg, ka)
	if err != nil {
		t.Fatal(err)
	}
	if got := signer(ha2); got != wantA {
		t.Errorf("a again: %q, want %q", got, wantA)
	}
	if got := signer(hb); got != wantB {
		t.Errorf("b, in flight while a labelled the view again: %q, want %q", got, wantB)
	}
	// The sweep leaves every generation a query in flight reads.
	if _, err := d.Sweep(ctx, nil, nil, 7*24*time.Hour); err != nil {
		t.Fatal(err)
	}
	if got := signer(ha); got != wantA {
		t.Errorf("a, in flight across a sweep: %q, want %q", got, wantA)
	}
	if got := signer(hb); got != wantB {
		t.Errorf("b, in flight across a sweep: %q, want %q", got, wantB)
	}
	ha.Done(ctx)
	hb.Done(ctx)
	ha2.Done(ctx)
	// Once no query reads them, the generations the relabels replaced are emptied: only the one the mark names stays.
	if _, err := d.Sweep(ctx, nil, nil, 7*24*time.Hour); err != nil {
		t.Fatal(err)
	}
	gens, err := d.ReaderGenerations(ctx, slot)
	if err != nil {
		t.Fatal(err)
	}
	cur, err := d.ReaderGraph(ctx, slot)
	if err != nil {
		t.Fatal(err)
	}
	if len(gens) != 1 || gens[0] != cur {
		t.Errorf("reader graph generations left: %v, want only the current one %s", gens, cur)
	}

	// Concurrently: each configuration's answers carry its own names and tiers.
	errs := make(chan error, 2*8)
	for range 8 {
		for _, c := range []struct {
			cfg  *config.Config
			keys []ed25519.PublicKey
			want string
		}{{cfg, ka, wantA}, {&b, kb, wantB}} {
			go func() {
				a, err := oxigraph.Free(ctx, d, c.cfg, c.keys, signerNames, oxigraph.DatasetClaims, time.Minute)
				if err == nil && (len(a.Rows) != 1 || a.Rows[0]["a"]+" "+a.Rows[0]["n"]+"/"+a.Rows[0]["t"] != c.want) {
					err = fmt.Errorf("answered %v, want %s", a.Rows, c.want)
				}
				errs <- err
			}()
		}
	}
	for range 2 * 8 {
		if err := <-errs; err != nil {
			t.Error(err)
		}
	}
}
