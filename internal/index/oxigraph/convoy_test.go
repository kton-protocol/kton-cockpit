//go:build docker

package oxigraph_test

import (
	"context"
	"crypto/ed25519"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/flock"
	"github.com/kton-protocol/kton-cockpit/internal/index/oxigraph"
)

// positioned are the registries the index holds a position of.
func positioned(t *testing.T, d *oxigraph.Daemon) map[string]bool {
	t.Helper()
	rows, err := d.IndexRows(context.Background(), `SELECT ?r WHERE { GRAPH <urn:kton:index> { ?r <urn:kton:position> ?p } }`)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]bool{}
	for _, r := range rows {
		out[r["r"]] = true
	}
	return out
}

// A build does not queue behind a registry another reader is reading (MH 03.12., d43c83f7 (a)): with the first
// registry's lock held, it reads every other one into the store meanwhile, and comes back to the held one after.
// Waiting for each lock in turn, it reads nothing until the first is let go.
func TestConvoy_ABuildGoesOnPastAHeldRegistry(t *testing.T) {
	f := newFederation(t, 3, 2)
	ctx := context.Background()
	ins, err := binaries.Inputs(ctx, f.ac)
	if err != nil {
		t.Fatal(err)
	}
	var dirs []string
	for _, in := range ins {
		dirs = append(dirs, in.PlanktonDir, in.NektonDir)
	}
	unlock, err := flock.Lock(f.d.RegLock(dirs[0]))
	if err != nil {
		t.Fatal(err)
	}
	skips, _, _ := oxigraph.ConvoyCounts()
	done := make(chan error, 1)
	go func() {
		_, err := f.d.Prepare(ctx, f.ac, keys(t, f.ac))
		done <- err
	}()
	others := map[string]bool{}
	for _, dir := range dirs[1:] {
		others[oxigraph.RegIRI(dir)] = true
	}
	deadline := time.Now().Add(60 * time.Second)
	for {
		have := positioned(t, f.d)
		missing := 0
		for r := range others {
			if !have[r] {
				missing++
			}
		}
		if have[oxigraph.RegIRI(dirs[0])] {
			unlock()
			t.Fatal("the held registry was read while its lock was held")
		}
		if missing == 0 {
			break
		}
		select {
		case err := <-done:
			unlock()
			t.Fatalf("the build ended while the first registry was held: %v", err)
		default:
		}
		if time.Now().After(deadline) {
			unlock()
			<-done
			t.Fatalf("%d of %d other registries still unread after 60 s with the first one held: the build waits behind it", missing, len(others))
		}
		time.Sleep(100 * time.Millisecond)
	}
	unlock()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if !positioned(t, f.d)[oxigraph.RegIRI(dirs[0])] {
		t.Error("the held registry was not read once let go")
	}
	if s, _, _ := oxigraph.ConvoyCounts(); s == skips {
		t.Error("no registry was left for later")
	}
}

// trustB puts B's two keys into A's trust folder.
func (f *federation) trustB() {
	f.t.Helper()
	self := f.ac.TierDir("self")
	for name, key := range map[string]string{"bclaims": f.b.Key(testrepo.SessionID + "-claims"), "bplankton": f.b.Key(testrepo.SessionID)} {
		if err := os.WriteFile(filepath.Join(self, name+".pub"), []byte(hexPub(f.t, key)+"\n"), 0o644); err != nil {
			f.t.Fatal(err)
		}
	}
}

// storeOf is what the store says of a view's trusted records, keys and claims, without the arrival numbers
// (the order things were read in): the answers of three queries, the attestations every registry files, and their
// digests per scope and key (attest.go).
func storeOf(t *testing.T, f *federation) []string {
	t.Helper()
	var out []string
	for _, q := range []string{activities, attributed, claims} {
		for _, r := range query(t, f.d, f.ac, q).Rows {
			out = append(out, fmt.Sprint(q[len(q)-20:], r))
		}
	}
	for _, q := range []string{
		`SELECT ?r ?g WHERE { GRAPH <urn:kton:index> { ?r <urn:kton:attests> ?g } }`,
		`SELECT ?n ?d WHERE { GRAPH <urn:kton:index> { ?n <urn:kton:aDigest> ?d } }`,
	} {
		rows, err := f.d.IndexRows(context.Background(), q)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range rows {
			out = append(out, fmt.Sprint(r))
		}
	}
	slices.Sort(out)
	return out
}

// A key trusted for the first time adds, to a registry the index holds, the attribution of what the key signed,
// not a read from 0 (MH 03.12., d43c83f7 (a)), and the store then holds what reading every registry from 0 under
// the same keys writes.
func TestKeyJoin_ANewKeyAttributesWhatItSignedWithoutARereadFromZero(t *testing.T) {
	f := newFederation(t, 3, 2)
	h := &harness{t: t, ctx: context.Background(), d: f.d, cfg: f.ac, ks: keys(t, f.ac)}
	h.step("built", "full")
	if n := len(query(t, f.d, f.ac, claims).Rows); n != 0 {
		t.Fatalf("setup: B's claims are visible before its key is trusted (%d graphs)", n)
	}
	f.trustB()
	h.ks = keys(t, f.ac)
	_, r0, k0 := oxigraph.ConvoyCounts()
	h.step("B's keys trusted", "")
	_, r1, k1 := oxigraph.ConvoyCounts()
	if r1 != r0 {
		t.Errorf("%d registries read from 0 again for a new key, want none", r1-r0)
	}
	if k1 == k0 {
		t.Error("no registry was brought up to the new key by attribution")
	}
	got := storeOf(t, f)
	if n := len(query(t, f.d, f.ac, claims).Rows); n == 0 {
		t.Fatal("B's claims are not visible once its key is trusted")
	}
	if err := f.d.Clear(context.Background()); err != nil {
		t.Fatal(err)
	}
	want := storeOf(t, f)
	if !slices.Equal(got, want) {
		t.Errorf("after the key joined, the store holds\n%s\nreading every registry from 0 writes\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	// And the view after it patches as before.
	f.move(0, "after")
	h.step("a source moves after", "patch")
}

// TestScale_ConvoyJoin times what MH's decision of 03.12. (d43c83f7 (a)) is for: N readers asking at once, cold
// (the lanes' round 1) and right after a key joins and a registry with it (the join round), with readers waiting
// for each registry's lock in turn and reading a registry from 0 for a new key (as before) and without. It measures,
// it does not judge: run it with KTON_INDEX_SCALE=1 (KTON_INDEX_SCALE_READERS default 20, KTON_INDEX_SCALE_SOURCES
// 40, KTON_INDEX_SCALE_RECORDS 10).
func TestScale_ConvoyJoin(t *testing.T) {
	if os.Getenv("KTON_INDEX_SCALE") == "" {
		t.Skip("a timing run: set KTON_INDEX_SCALE=1")
	}
	readers, n, recs := envInt("KTON_INDEX_SCALE_READERS", 20), envInt("KTON_INDEX_SCALE_SOURCES", 40), envInt("KTON_INDEX_SCALE_RECORDS", 10)
	for _, before := range []bool{true, false} {
		t.Run(map[bool]string{true: "in turn, reread", false: "convoy-free"}[before], func(t *testing.T) {
			defer oxigraph.SetWaitInTurn(before)()
			defer oxigraph.SetRereadOnNewKey(before)()
			f := newFederation(t, n, recs)
			// Each reader its own repository, as each lane is: its own registries make its views its own.
			cfgs := make([]*config.Config, readers)
			for i := range cfgs {
				cfgs[i] = indexed(t, testrepo.New(t))
			}
			round := func(label string, ks []ed25519.PublicKey) {
				t.Helper()
				s0, r0, k0 := oxigraph.ConvoyCounts()
				times := make([]time.Duration, readers)
				var wg sync.WaitGroup
				began := time.Now()
				for i := 0; i < readers; i++ {
					wg.Add(1)
					go func(i int) {
						defer wg.Done()
						start := time.Now()
						c := *cfgs[i]
						c.Raw.Federation.Sources = slices.Clone(f.ac.Raw.Federation.Sources)
						if _, err := f.d.Prepare(context.Background(), &c, ks); err != nil {
							t.Error(err)
						}
						times[i] = time.Since(start)
					}(i)
				}
				wg.Wait()
				wall := time.Since(began)
				slices.Sort(times)
				s1, r1, k1 := oxigraph.ConvoyCounts()
				t.Logf("%-18s %d readers, %d registries: median %v, p95 %v, max %v, wall %v; left for later %d, read from 0 again %d, key joins %d",
					label, readers, 2*(len(f.ac.Raw.Federation.Sources)+1), times[len(times)/2].Round(time.Millisecond), times[len(times)*95/100].Round(time.Millisecond),
					times[len(times)-1].Round(time.Millisecond), wall.Round(time.Millisecond), s1-s0, r1-r0, k1-k0)
			}
			round("cold (round 1)", keys(t, f.ac))
			round("warm", keys(t, f.ac))
			f.trustB()
			f.joiner("joiner")
			round("key joins", keys(t, f.ac))
			round("after the join", keys(t, f.ac))
		})
	}
}
