//go:build docker

package oxigraph_test

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/index/oxigraph"
)

// refreshSource is a federation source read through a git-like copy: its objects, never its numbering (.seq is
// not shared through git), so every refresh brings records the read copy has no number for.
type refreshSource struct {
	name   string
	r      *testrepo.Repo
	read   string
	scopes []string
	heads  []string
	n      int
}

func (s *refreshSource) say(t *testing.T, k int) {
	t.Helper()
	for i := 0; i < k; i++ {
		j := s.n % len(s.scopes)
		s.n++
		s.heads[j] = s.r.ChainClaimDirectly(t, "urn:x:"+s.name+":"+strconv.Itoa(s.n), s.scopes[j], s.heads[j], "s"+strconv.Itoa(s.n))
	}
}

// pull brings the source's records into its read copy as a git pull would: the objects only.
func (s *refreshSource) pull(t *testing.T) {
	t.Helper()
	for _, reg := range []string{"nekton", "plankton"} {
		src := filepath.Join(s.r.Root, config.Dir, reg, "objects")
		dst := filepath.Join(s.read, config.Dir, reg, "objects")
		if _, err := os.Stat(src); os.IsNotExist(err) {
			continue
		}
		if err := os.MkdirAll(dst, 0o755); err != nil {
			t.Fatal(err)
		}
		if out, err := exec.Command("cp", "-r", src+"/.", dst).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
}

func newRefreshSource(t *testing.T, name string, scopes, claims int, base string) *refreshSource {
	t.Helper()
	r := testrepo.New(t)
	s := &refreshSource{name: name, r: r, read: filepath.Join(base, name)}
	for i := 0; i < scopes; i++ {
		sc := r.SeedScope(t, name+"-scope"+strconv.Itoa(i))
		s.scopes = append(s.scopes, sc)
		s.heads = append(s.heads, sc)
	}
	s.say(t, claims)
	if out, err := exec.Command("cp", "-r", r.Root, s.read).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	for _, reg := range []string{"nekton", "plankton"} {
		_ = os.Remove(filepath.Join(s.read, config.Dir, reg, ".seq"))
	}
	return s
}

// TestScale_RefreshWrites measures what one refresh of the index writes: after the own registry gains one claim,
// and after a federation source read through a git-like copy (objects, no numbering) is pulled with a few new
// claims. It logs the bytes sent to the daemon per caller (a registry read by line) and the growth of the store's
// write-ahead log. It measures, it does not judge: run it with KTON_INDEX_SCALE=1 (KTON_INDEX_SCALE_CLAIMS, default
// 400 claims per registry, KTON_INDEX_SCALE_SOURCES, default 2).
func TestScale_RefreshWrites(t *testing.T) {
	if os.Getenv("KTON_INDEX_SCALE") == "" {
		t.Skip("a timing run: set KTON_INDEX_SCALE=1")
	}
	nc, ns := envInt("KTON_INDEX_SCALE_CLAIMS", 400), envInt("KTON_INDEX_SCALE_SOURCES", 2)
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	defer oxigraph.SetFlushThreshold(1 << 40)()
	base := t.TempDir()
	began := time.Now()
	own := newRefreshSource(t, "own", 3, nc, base)
	cfg := indexed(t, own.r)
	var srcs []*refreshSource
	for i := 0; i < ns; i++ {
		s := newRefreshSource(t, "src"+strconv.Itoa(i), 3, nc, base)
		srcs = append(srcs, s)
		self := cfg.TierDir("self")
		for kn, key := range map[string]string{"claims": s.r.Key(testrepo.SessionID + "-claims"), "plankton": s.r.Key(testrepo.SessionID)} {
			if err := os.WriteFile(filepath.Join(self, s.name+kn+".pub"), []byte(hexPub(t, key)+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		cfg.Raw.Federation.Sources = append(cfg.Raw.Federation.Sources, dirSource(t, s.name, s.read))
	}
	t.Logf("fixture: %d claims in each of %d registries, made in %v", nc, ns+1, time.Since(began).Round(time.Second))
	d, err := oxigraph.Ensure(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { oxigraph.Stop(context.Background(), cfg) })
	store := filepath.Join(d.Dir, "store")

	var mu sync.Mutex
	type agg struct {
		n    int
		size int64
	}
	by := map[string]*agg{}
	undo := oxigraph.SetRequestHook(func(r oxigraph.Request) {
		if r.Path == "/query" {
			return
		}
		where := "?"
		for _, f := range r.Frames {
			name := f[:strings.Index(f, ":")]
			switch name {
			case "(*Daemon).apply":
				where = f
			case "(*Daemon).patchView", "(*Daemon).buildWhole", "(*Daemon).forgetDeparted", "(*Daemon).noteRead", "(*Daemon).noteCurrent", "(*Daemon).sweepAfterBuild", "(*Daemon).noteStat":
				where = name
			default:
				continue
			}
			break
		}
		if where == "?" && len(r.Frames) > 0 {
			where = r.Frames[0]
		}
		mu.Lock()
		defer mu.Unlock()
		a := by[where]
		if a == nil {
			a = &agg{}
			by[where] = a
		}
		a.n++
		a.size += r.Size
	})
	defer undo()
	step := func(label string) {
		t.Helper()
		mu.Lock()
		by = map[string]*agg{}
		mu.Unlock()
		w0 := oxigraph.WALSize(store)
		f0, p0 := oxigraph.Builds()
		start := time.Now()
		if _, err := d.Prepare(context.Background(), cfg, keys(t, cfg)); err != nil {
			t.Fatal(err)
		}
		took := time.Since(start)
		f1, p1 := oxigraph.Builds()
		w1 := oxigraph.WALSize(store)
		mu.Lock()
		defer mu.Unlock()
		var keysSorted []string
		var total int64
		for k, a := range by {
			keysSorted = append(keysSorted, k)
			total += a.size
		}
		sort.Slice(keysSorted, func(i, j int) bool { return by[keysSorted[i]].size > by[keysSorted[j]].size })
		var b strings.Builder
		fmt.Fprintf(&b, "%-36s %v; full builds %d, patches %d; WAL +%d B; written %d B\n", label, took.Round(time.Millisecond), f1-f0, p1-p0, w1-w0, total)
		for _, k := range keysSorted {
			fmt.Fprintf(&b, "    %5d req  %10d B  %s\n", by[k].n, by[k].size, k)
		}
		t.Log(b.String())
	}
	step("first build")
	step("nothing changed")
	own.say(t, 1)
	step("(a) own registry: one claim")
	srcs[0].say(t, 3)
	srcs[0].pull(t)
	step("(b) source pulled: three claims")
	srcs[0].say(t, 3)
	srcs[0].pull(t)
	step("(b) again: three claims")
	step("nothing changed")
}
