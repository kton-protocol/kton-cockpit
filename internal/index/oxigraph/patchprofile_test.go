//go:build docker

package oxigraph_test

import (
	"context"
	"crypto/ed25519"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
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

// TestScale_PatchProfile times "patch the view" the way the lanes meet it (lanes-scale, PLAN findings 21-31): L
// lanes, each its own repository, key and scope, each reading every other lane through a read copy refreshed once
// a round. A round: every lane chains K claims into its scope, the read copies are refreshed, and every lane asks
// at once. After R normal rounds J lanes join with keys of their own, every lane trusts and reads them, and one
// more round is asked. It logs each round's ask times, and, for the requests sent while a view was patched, where
// they were sent from, how many, how big, and how long they took. It measures, it does not judge: run it with
// KTON_INDEX_SCALE=1 (KTON_INDEX_SCALE_LANES default 30, _K 2, _ROUNDS 3, _JOIN 3).
func TestScale_PatchProfile(t *testing.T) {
	if os.Getenv("KTON_INDEX_SCALE") == "" {
		t.Skip("a timing run: set KTON_INDEX_SCALE=1")
	}
	nl, k, rounds, nj := envInt("KTON_INDEX_SCALE_LANES", 30), envInt("KTON_INDEX_SCALE_K", 2), envInt("KTON_INDEX_SCALE_ROUNDS", 3), envInt("KTON_INDEX_SCALE_JOIN", 3)
	pl := newProfileLanes(t, nl)
	var d *oxigraph.Daemon
	var err error
	if d, err = oxigraph.Ensure(context.Background(), pl.lanes[0].cfg); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { oxigraph.Stop(context.Background(), pl.lanes[0].cfg) })

	var mu sync.Mutex
	type agg struct {
		n          int
		size       int64
		took       time.Duration
		maxTook    time.Duration
		maxSize    int64
		updateKind string
	}
	byFrame := map[string]*agg{}
	var inPatch, allReqs int
	undo := oxigraph.SetRequestHook(func(r oxigraph.Request) {
		patch := false
		where := ""
		for i, f := range r.Frames {
			if strings.HasPrefix(f, "(*Daemon).patchView:") || strings.HasPrefix(f, "(*Daemon).seedFromPredecessor:") {
				patch = true
				// The frame below patchView names the helper; patchView's own line names the call site.
				where = strings.Join(r.Frames[:i+1], " < ")
				break
			}
		}
		mu.Lock()
		defer mu.Unlock()
		allReqs++
		if !patch {
			return
		}
		inPatch++
		a := byFrame[r.Path+" "+where]
		if a == nil {
			a = &agg{}
			byFrame[r.Path+" "+where] = a
		}
		a.n++
		a.size += r.Size
		a.took += r.Took
		a.maxTook = max(a.maxTook, r.Took)
		a.maxSize = max(a.maxSize, r.Size)
	})
	defer undo()
	report := func(label string) {
		mu.Lock()
		defer mu.Unlock()
		type row struct {
			k string
			a *agg
		}
		var rows []row
		var total time.Duration
		for k, a := range byFrame {
			rows = append(rows, row{k, a})
			total += a.took
		}
		sort.Slice(rows, func(i, j int) bool { return rows[i].a.took > rows[j].a.took })
		var b strings.Builder
		fmt.Fprintf(&b, "%s: %d requests in patches (of %d), %v summed over readers\n", label, inPatch, allReqs, total.Round(time.Millisecond))
		for _, r := range rows {
			fmt.Fprintf(&b, "  %5d  %9v  max %8v  %8d B (max %7d)  %s\n", r.a.n, r.a.took.Round(time.Millisecond), r.a.maxTook.Round(time.Millisecond), r.a.size, r.a.maxSize, r.k)
		}
		t.Log(b.String())
		byFrame, inPatch, allReqs = map[string]*agg{}, 0, 0
	}

	round := func(label string) {
		t.Helper()
		for _, l := range pl.lanes {
			for i := 0; i < k; i++ {
				l.say(t)
			}
		}
		pl.refresh(t)
		times := make([]time.Duration, len(pl.lanes))
		var wg sync.WaitGroup
		f0, p0 := oxigraph.Builds()
		began := time.Now()
		for i, l := range pl.lanes {
			wg.Add(1)
			run := func(f func()) { go f() }
			if os.Getenv("KTON_INDEX_SCALE_SERIAL") != "" {
				run = func(f func()) { f() }
			}
			run(func() {
				func(i int, l *profileLane) {
					defer wg.Done()
					start := time.Now()
					if _, err := d.Prepare(context.Background(), l.cfg, l.keys(t)); err != nil {
						t.Error(err)
					}
					times[i] = time.Since(start)
				}(i, l)
			})
		}
		wg.Wait()
		wall := time.Since(began)
		f1, p1 := oxigraph.Builds()
		slices.Sort(times)
		t.Logf("%-10s %d lanes: median %v, p95 %v, max %v, wall %v; full builds %d, patches %d", label, len(pl.lanes),
			times[len(times)/2].Round(time.Millisecond), times[len(times)*95/100].Round(time.Millisecond), times[len(times)-1].Round(time.Millisecond),
			wall.Round(time.Millisecond), f1-f0, p1-p0)
		report(label)
	}
	round("round 1")
	for r := 2; r <= rounds; r++ {
		round("round " + strconv.Itoa(r))
	}
	if nj > 0 {
		pl.join(t, nj)
		round("join")
		round("after join")
	}
}

type profileLane struct {
	name        string
	r           *testrepo.Repo
	cfg         *config.Config
	scope, head string
	read        string // the read copy every other lane reads it through
	n           int
}

func (l *profileLane) say(t *testing.T) {
	t.Helper()
	l.n++
	l.head = l.r.ChainClaimDirectly(t, "urn:x:"+l.name+":"+strconv.Itoa(l.n), l.scope, l.head, "s"+strconv.Itoa(l.n))
}

func (l *profileLane) keys(t *testing.T) []ed25519.PublicKey { return keys(t, l.cfg) }

type profileLanes struct {
	base  string
	lanes []*profileLane
}

func newProfileLanes(t *testing.T, n int) *profileLanes {
	t.Helper()
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	pl := &profileLanes{base: t.TempDir()}
	pl.add(t, n, "l")
	return pl
}

// add makes n lanes and wires them with every lane there is: each trusts and reads every other.
func (pl *profileLanes) add(t *testing.T, n int, prefix string) {
	t.Helper()
	var fresh []*profileLane
	for i := 0; i < n; i++ {
		name := prefix + strconv.Itoa(len(pl.lanes)+i)
		r := testrepo.New(t)
		l := &profileLane{name: name, r: r, cfg: indexed(t, r), read: filepath.Join(pl.base, name)}
		l.scope = r.SeedScope(t, "lane-"+name)
		l.head = l.scope
		if out, err := exec.Command("cp", "-r", r.Root, l.read).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		fresh = append(fresh, l)
	}
	all := append(slices.Clone(pl.lanes), fresh...)
	for _, l := range all {
		for _, o := range all {
			if o == l || (!slices.Contains(fresh, l) && !slices.Contains(fresh, o)) {
				continue
			}
			self := l.cfg.TierDir("self")
			for kn, key := range map[string]string{"claims": o.r.Key(testrepo.SessionID + "-claims"), "plankton": o.r.Key(testrepo.SessionID)} {
				if err := os.WriteFile(filepath.Join(self, o.name+kn+".pub"), []byte(hexPub(t, key)+"\n"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			l.cfg.Raw.Federation.Sources = append(l.cfg.Raw.Federation.Sources, dirSource(t, o.name, o.read))
		}
	}
	pl.lanes = all
}

func (pl *profileLanes) join(t *testing.T, n int) {
	t.Helper()
	pl.add(t, n, "j")
	for _, l := range pl.lanes[len(pl.lanes)-n:] {
		l.say(t)
	}
}

// refresh copies each lane's registries into its read copy, as the lanes' read checkouts move once a round.
func (pl *profileLanes) refresh(t *testing.T) {
	t.Helper()
	for _, l := range pl.lanes {
		for _, reg := range []string{"nekton", "plankton"} {
			src := filepath.Join(l.r.Root, config.Dir, reg)
			if out, err := exec.Command("cp", "-r", src+"/.", filepath.Join(l.read, config.Dir, reg)).CombinedOutput(); err != nil {
				t.Fatalf("%v: %s", err, out)
			}
		}
	}
}
