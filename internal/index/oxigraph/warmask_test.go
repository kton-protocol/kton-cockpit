//go:build docker

package oxigraph_test

import (
	"context"
	"path/filepath"
	"sync"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/index/oxigraph"
)

// cockpit-runtime, 15.12., ai1: a window's four startup asks came together and each built the same view, writing
// the store's log past 1 GB in minutes. Asks for one view that come together build it once: the others wait for
// that build and read the view it left. And an ask on a repository that did not change since writes nothing a
// build writes: no build, no patch, and at most the minute's read note in the log.
func TestOxigraph_ConcurrentAsksBuildAViewOnceAndAWarmAskWritesNothing(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	t.Setenv("COCKPIT_INDEX_DIR", dir)
	r := testrepo.New(t)
	cfg := indexed(t, r)
	for _, n := range []string{"a", "b", "c"} {
		author(t, r, cfg, n)
	}
	d, err := oxigraph.Ensure(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { oxigraph.Stop(context.Background(), cfg) })
	full, patched := oxigraph.Builds()
	joined := oxigraph.ViewBuildsJoined()
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := oxigraph.Query(ctx, d, cfg, keys(t, cfg), activities); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	f, p := oxigraph.Builds()
	if built := f - full + p - patched; built != 1 {
		t.Fatalf("four asks for one view built it %d times, want once (%d joined)", built, oxigraph.ViewBuildsJoined()-joined)
	}

	store := filepath.Join(dir, "store")
	before := oxigraph.WALSize(store)
	again, err := oxigraph.Ensure(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	query(t, again, cfg, activities)
	if f2, p2 := oxigraph.Builds(); f2 != f || p2 != p {
		t.Fatalf("an ask on an unchanged repository built (full %d, patched %d)", f2-f, p2-p)
	}
	if grew := oxigraph.WALSize(store) - before; grew > 64<<10 {
		t.Fatalf("an ask on an unchanged repository wrote %d bytes of log", grew)
	}
}
