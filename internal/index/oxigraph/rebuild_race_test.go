//go:build docker

package oxigraph_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/index/oxigraph"
)

// SPEC §12.4: `cockpit index rebuild` (Clear) landing while another query reads a registry in loses nothing.
// The read had written what the registry holds when the store was emptied, and wrote its records and its
// position after: before the store epoch, the registry was then current with nothing held, and every view
// lacked its claims until the next rebuild (cockpit-runtime on ai1, 02.12., an index rebuild while lanes
// asked). Now the read's position lands only in the store it began in, the query that straddled the rebuild
// builds again, and it, the next query and one after a new claim answer every claim.
func TestOxigraph_ARebuildDuringAReadLosesNothing(t *testing.T) {
	// The rebuild lands in the read of the plankton registry, of the nekton one, or once the view is written.
	for _, at := range []int{1, 2, 0} {
		name := fmt.Sprint("read", at)
		if at == 0 {
			name = "view written"
		}
		t.Run(name, func(t *testing.T) {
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
			ks := keys(t, cfg)
			nodes := func() int {
				t.Helper()
				a, err := oxigraph.Free(ctx, d, cfg, ks, `SELECT (COUNT(DISTINCT ?c) AS ?n) WHERE { ?c a <https://kton.dev/v/Claim> }`, oxigraph.DatasetClaims, time.Minute)
				if err != nil {
					t.Fatal(err)
				}
				var n int
				fmt.Sscan(a.Rows[0]["n"], &n)
				return n
			}
			before := nodes()
			if err := d.Clear(ctx); err != nil {
				t.Fatal(err)
			}
			calls := 0
			clear := func() {
				if err := d.Clear(ctx); err != nil {
					t.Error(err)
				}
			}
			var undo func()
			if at == 0 {
				undo = oxigraph.SetAfterViewWritten(func(string) {
					if calls++; calls == 1 {
						clear()
					}
				})
			} else {
				undo = oxigraph.SetApplyHook(func(reg string) {
					if calls++; calls == at {
						clear()
					}
				})
			}
			during := nodes()
			undo()
			if calls < max(at, 1) {
				t.Fatalf("the rebuild did not land (%d calls)", calls)
			}
			next := nodes()
			r.ChainClaimDirectly(t, "urn:example:later", seed, prev, "later")
			later := nodes()
			if during != before || next != before || later != before+1 {
				t.Fatalf("claim nodes: %d before, %d for the query the rebuild landed in, %d after, %d after a new claim (want %d, %d, %d, %d)",
					before, during, next, later, before, before, before, before+1)
			}
		})
	}
}
