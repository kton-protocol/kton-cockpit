//go:build docker

package oxigraph_test

import (
	"context"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/index/oxigraph"
)

// moveClaims chains a claim into B's scope and copies B's nekton registry into sources is: those registries
// move, each with a claim the others brought too.
func (f *federation) moveClaims(scope, prev, name string, is ...int) string {
	f.t.Helper()
	id := f.b.ChainClaimDirectly(f.t, "urn:x:"+name, scope, prev, name)
	src := filepath.Join(f.b.Root, config.Dir, "nekton")
	for _, i := range is {
		if out, err := exec.Command("cp", "-r", src+"/.", filepath.Join(f.roots[i], config.Dir, "nekton")).CombinedOutput(); err != nil {
			f.t.Fatalf("%v: %s", err, out)
		}
	}
	return id
}

// SPEC §12.4: a patch reads what every moved registry brought in one request, not one per registry (PLAN finding
// 32). Held against a full build, a patch over many registries that moved at once, read one registry per request
// and many per request, takes every record each brought: a range the batched read drops fails the comparison.
func TestOxigraph_APatchReadsWhatEveryMovedRegistryBrought(t *testing.T) {
	for _, chunk := range []int{1, 2, 200} {
		t.Run("registries per request "+strconv.Itoa(chunk), func(t *testing.T) {
			defer oxigraph.SetArrivedChunk(chunk)()
			f := joinFederation(t, 5, 2)
			h := &harness{t: t, ctx: context.Background(), d: f.d, cfg: f.ac, ks: keys(t, f.ac)}
			h.step("built", "full")
			// Fotons into three plankton registries, a claim into four nekton registries, in one patch.
			var fotons []string
			for i := 0; i < 3; i++ {
				fotons = append(fotons, f.move(i, "foton"+strconv.Itoa(i)))
			}
			seed := f.b.SeedScope(t, "batched")
			c1 := f.moveClaims(seed, seed, "c1", 0, 1, 3, 4)
			h.step("seven registries moved", "patch")
			a := query(t, f.d, f.ac, activities)
			for _, id := range fotons {
				if !holds(a, "a", id) {
					t.Errorf("the patched view does not hold %s", id)
				}
			}
			// The next claim reaches two of them only, and a foton a fourth registry.
			f.moveClaims(seed, c1, "c2", 1, 2)
			f.move(3, "foton3")
			h.step("three registries moved", "patch")
		})
	}
}
