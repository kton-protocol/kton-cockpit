//go:build docker

package oxigraph_test

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"testing"
	"time"

	"github.com/kton-protocol/kton-cockpit/cockpit/source"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/index/oxigraph"
	"github.com/kton-protocol/kton-cockpit/internal/testrepo"
)

// TestScale_NoChangeAskTiming times the asks the scale test of 02.12. found slow, on a federation of
// many small registries: a warm ask (nothing moved) and an ask after one source moved. It measures, it
// does not judge: run it with KTON_INDEX_SCALE=1 (KTON_INDEX_SCALE_SOURCES, default 50 sources, so 102
// registries; KTON_INDEX_SCALE_RECORDS, default 20 fotons and claims per source) and read the log.
func TestScale_NoChangeAskTiming(t *testing.T) {
	if os.Getenv("KTON_INDEX_SCALE") == "" {
		t.Skip("a timing run: set KTON_INDEX_SCALE=1")
	}
	n := envInt("KTON_INDEX_SCALE_SOURCES", 50)
	recs := envInt("KTON_INDEX_SCALE_RECORDS", 20)
	f := newFederation(t, n, recs)
	d, ac := f.d, f.ac

	timed := func(label string) time.Duration {
		t.Helper()
		start := time.Now()
		query(t, d, ac, activities)
		el := time.Since(start)
		t.Logf("%-28s %v", label, el)
		return el
	}
	timed("first ask (full build)")
	var warm []time.Duration
	for i := 0; i < 5; i++ {
		warm = append(warm, timed("warm ask"))
	}
	var moved []time.Duration
	for i := 0; i < 3; i++ {
		f.move(i, "more"+strconv.Itoa(i))
		moved = append(moved, timed("one source moved"))
	}
	t.Logf("registries %d, records per source %d: warm median %v, one-moved median %v", 2*(n+1), 2*recs, median(warm), median(moved))
}

func median(ds []time.Duration) time.Duration {
	s := append([]time.Duration{}, ds...)
	sort.Slice(s, func(i, j int) bool { return s[i] < s[j] })
	return s[len(s)/2]
}

func envInt(name string, def int) int {
	if v, err := strconv.Atoi(os.Getenv(name)); err == nil && v > 0 {
		return v
	}
	return def
}

// federation is repository A with n federation sources, each a copy of repository B with recs fotons and
// recs claims in one scope, and one index.
type federation struct {
	t     *testing.T
	b     *testrepo.Repo
	bc    *config.Config
	ac    *config.Config
	roots []string
	d     *oxigraph.Daemon
}

func newFederation(t *testing.T, n, recs int) *federation {
	t.Helper()
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	f := &federation{t: t, b: testrepo.New(t)}
	f.bc = indexed(t, f.b)
	scope := f.b.SeedScope(t, "scale")
	prev := scope
	for i := 0; i < recs; i++ {
		author(t, f.b, f.bc, "r"+strconv.Itoa(i))
		prev = f.b.ChainClaimDirectly(t, "urn:x:s"+strconv.Itoa(i), scope, prev, "step "+strconv.Itoa(i))
	}
	base := t.TempDir()
	f.ac = indexed(t, testrepo.New(t))
	for i := 0; i < n; i++ {
		root := filepath.Join(base, "src"+strconv.Itoa(i))
		if out, err := exec.Command("cp", "-r", f.b.Root, root).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		f.roots = append(f.roots, root)
		var spec source.Spec
		sb, _ := json.Marshal(map[string]string{"name": "s" + strconv.Itoa(i), "kind": "dir", "path": root})
		if err := json.Unmarshal(sb, &spec); err != nil {
			t.Fatal(err)
		}
		f.ac.Raw.Federation.Sources = append(f.ac.Raw.Federation.Sources, spec)
	}
	var err error
	if f.d, err = oxigraph.Ensure(context.Background(), f.ac); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { oxigraph.Stop(context.Background(), f.ac) })
	return f
}

// move authors a new foton in B and copies B's plankton registry into source i: that one registry moves.
// It returns the new foton's id.
func (f *federation) move(i int, name string) string {
	f.t.Helper()
	id := author(f.t, f.b, f.bc, name)
	src := filepath.Join(f.b.Root, config.Dir, "plankton")
	if out, err := exec.Command("cp", "-r", src+"/.", filepath.Join(f.roots[i], config.Dir, "plankton")).CombinedOutput(); err != nil {
		f.t.Fatalf("%v: %s", err, out)
	}
	return id
}
