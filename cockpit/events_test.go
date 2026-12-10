package cockpit

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/config"
)

// When the index cannot be brought up to date, the indexMoved the events owe is sent at the next tick
// that can, though that tick brings no new record (kton-review E1 on #213).
func TestEvents_AnIndexMovedOwedIsSentOnceTheIndexIsBack(t *testing.T) {
	r := describesRepo(t)
	ctx := context.Background()
	c := New(Start{})
	since, err := c.EventsCursor(ctx)
	noErr(t, err)
	var got []string
	down := true
	w := &watcher{cfg: r.Config(t), cursor: since, labels: map[string]string{},
		emit: func(m string, _ any) { got = append(got, m) },
		update: func(context.Context) (string, ViewState, error) {
			if down {
				return "", nil, errors.New("the index is restarting")
			}
			return "slot", nil, nil
		}}
	sayValue(t, "urn:example:x", "describes", "one")
	if err := w.tick(ctx); err == nil {
		t.Error("the failed update is reported to Watch")
	}
	if len(got) != 1 || got[0] != EventSaid {
		t.Fatalf("first tick: want said and no indexMoved, got %v", got)
	}
	down = false
	noErr(t, w.tick(ctx))
	if len(got) != 2 || got[1] != EventIndexMoved {
		t.Errorf("next tick, nothing new, the index back: want the owed indexMoved, got %v", got)
	}
	noErr(t, w.tick(ctx))
	if len(got) != 2 {
		t.Errorf("nothing owed any more: %v", got)
	}
}

// A since that is no cursor the events handed out is refused, not watched in silence (kton-review E2).
func TestEvents_ASinceThatIsNoCursorIsRefused(t *testing.T) {
	testrepo.New(t).Use(t)
	err := New(Start{}).CheckEventsCursor(context.Background(), "not-a-cursor")
	var ref *Refusal
	if !errors.As(err, &ref) || ref.Code != "events.cursor" {
		t.Errorf("want events.cursor, got %v", err)
	}
	cur, err := New(Start{}).EventsCursor(context.Background())
	noErr(t, err)
	noErr(t, New(Start{}).CheckEventsCursor(context.Background(), cur))
}

func noErr(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// indexMoved names the view's graphs that changed since the connection's last one, by the hashes the
// view's mark graph keeps; the first, without a view to compare, says all; without a state the event
// carries no graphs at all, which keeps its old meaning (SPEC §12.5).
func TestEvents_IndexMovedNamesTheGraphsThatChanged(t *testing.T) {
	r := describesRepo(t)
	ctx := context.Background()
	c := New(Start{})
	since, err := c.EventsCursor(ctx)
	noErr(t, err)
	var moved []IndexMovedEvent
	var state ViewState
	linkedIdx.v, linkedIdx.set = fakeIndex{}, true
	t.Cleanup(func() { linkedIdx.v, linkedIdx.set = nil, false })
	w := &watcher{cfg: r.Config(t), cursor: since, labels: map[string]string{},
		emit: func(m string, p any) {
			if m == EventIndexMoved {
				moved = append(moved, p.(IndexMovedEvent))
			}
		},
		update: func(context.Context) (string, ViewState, error) { return "slot", state, nil }}
	state = fakeView{"k1", map[string]string{"v": "1", "rest": "1", "gone": "1"}}
	sayValue(t, "urn:example:x", "describes", "one")
	noErr(t, w.tick(ctx))
	state = fakeView{"k2", map[string]string{"v": "1", "rest": "2", "unscoped": "1"}}
	sayValue(t, "urn:example:x", "describes", "two")
	noErr(t, w.tick(ctx))
	state = nil
	sayValue(t, "urn:example:x", "describes", "three")
	noErr(t, w.tick(ctx))
	if len(moved) != 3 {
		t.Fatalf("want three indexMoved, got %+v", moved)
	}
	if m := moved[0]; !m.All || m.Key != "k1" || m.Graphs == nil {
		t.Errorf("first, nothing to compare with: want all and the key, got %+v", m)
	}
	if m := moved[1]; m.All || m.Key != "k2" || m.Graphs == nil || m.Removed == nil ||
		strings.Join(*m.Graphs, ",") != "rest,unscoped" || strings.Join(*m.Removed, ",") != "gone" {
		t.Errorf("second: want graphs rest,unscoped and removed gone, got %+v", m)
	}
	b, _ := json.Marshal(moved[2])
	if strings.Contains(string(b), `"graphs"`) || strings.Contains(string(b), `"all"`) || strings.Contains(string(b), `"key"`) {
		t.Errorf("no state: the event names no graphs, as before: %s", b)
	}
}

// fakeView is a view as the core compares it: by the hash of each graph.
type fakeView struct {
	key    string
	graphs map[string]string
}

func (v fakeView) Key() string { return v.key }

func (v fakeView) ScopeGraph(seed string) string { return v.key + "/" + seed }

func (v fakeView) Since(prev ViewState) ViewChanges {
	old, ok := prev.(fakeView)
	if !ok {
		return ViewChanges{Graphs: []string{}, Removed: []string{}, All: true}
	}
	c := ViewChanges{Graphs: []string{}, Removed: []string{}}
	for g, h := range v.graphs {
		if old.graphs[g] != h {
			c.Graphs = append(c.Graphs, g)
		}
	}
	for g := range old.graphs {
		if _, still := v.graphs[g]; !still {
			c.Removed = append(c.Removed, g)
		}
	}
	sort.Strings(c.Graphs)
	sort.Strings(c.Removed)
	return c
}

// fakeIndex is the index port with nothing behind it but the scope graph's name.
type fakeIndex struct{}

func (fakeIndex) Sparql(context.Context, *config.Config, AskRequest) (*AskResult, error) {
	return nil, errors.New("no sparql")
}
func (fakeIndex) View(context.Context, *config.Config, bool) (string, ViewState, error) {
	return "", nil, nil
}

// A failed pull recorded after the watch started is one sourcePullFailed, sent once; a failure recorded
// before it started and a pull that succeeded send nothing (SPEC §12.5).
func TestEvents_AFailedPullIsSentOnce(t *testing.T) {
	r, _ := pullFixture(t)
	c := New(Start{Dir: r.Root})
	ctx := PulledBy(context.Background(), PulledByListen)
	_, _ = c.PullSources(ctx, "") // c fails before the watch starts
	cfg := r.Config(t)
	type sent struct {
		method string
		ev     SourcePullFailedEvent
	}
	var got []sent
	w := &watcher{cfg: cfg, pulls: LastPulls(cfg), emit: func(m string, p any) {
		ev, _ := p.(SourcePullFailedEvent)
		got = append(got, sent{m, ev})
	}}
	w.poll()
	if len(got) != 0 {
		t.Fatalf("a failure before the start was sent: %+v", got)
	}
	_, _ = c.PullSources(ctx, "")
	w.poll()
	w.poll()
	last := LastPulls(cfg)["c"]
	if len(got) != 1 || got[0].method != EventSourcePullFailed || got[0].ev.Source != "c" || got[0].ev.Error != last.Error || got[0].ev.At != last.At {
		t.Fatalf("want one sourcePullFailed for c at %s, got %+v", last.At, got)
	}
}

// Only a source's last pull attempt is recorded: a pull that moved the source, replaced by one that found
// nothing new before the watcher looked, still gives the source's next sourcePulled its from and to (SPEC §12.5).
func TestEvents_AMoveALaterPullReplacedIsStillSaid(t *testing.T) {
	r, commit := pullFixture(t)
	c := New(Start{Dir: r.Root})
	ctx := PulledBy(context.Background(), PulledByServe)
	_, _ = c.PullSources(ctx, "b")
	cfg := r.Config(t)
	w := &watcher{cfg: cfg, pulls: LastPulls(cfg), emit: func(string, any) {}}
	w.poll()
	from := LastPulls(cfg)["b"].Now
	to := commit()
	_, _ = c.PullSources(ctx, "b") // moves b; not looked at
	_, _ = c.PullSources(ctx, "b") // nothing new: replaces the attempt that moved it
	if last := LastPulls(cfg)["b"]; !last.OK || last.Was != to || last.Now != to {
		t.Fatalf("want the last attempt to have found nothing new at %s: %+v", to, last)
	}
	w.poll()
	if m := w.moved["b"]; m.from != from || m.to != to {
		t.Fatalf("want b's move from %s to %s kept for its sourcePulled, got %+v", from, to, m)
	}
	delete(w.moved, "b") // as its sourcePulled does
	_, _ = c.PullSources(ctx, "b")
	w.poll()
	if m, ok := w.moved["b"]; ok {
		t.Fatalf("a pull that found nothing after the sourcePulled moved b: %+v", m)
	}
}

// The pulls a connection starts from are fixed by StartEvents, not by Watch: a failure recorded before the
// start is not sent, one recorded between the start and the watch is (kton-review N2 on #456). b is pulled
// once, so it is readable at the start; then its remote goes away.
func TestEvents_TheStartFixesWhichFailedPullsAreNew(t *testing.T) {
	r, _ := pullFixture(t)
	raw := r.Config(t).Raw
	var remote string
	kept := raw.Federation.Sources[:0]
	for _, s := range raw.Federation.Sources {
		if s.Name == "b" {
			var g struct{ Remote string }
			noErr(t, s.Decode(&g))
			remote = g.Remote
		}
		if s.Name != "c" { // never readable: a start refuses it
			kept = append(kept, s)
		}
	}
	raw.Federation.Sources = kept
	r.WriteConfig(t, raw)
	// b's branch gets an empty registry, so a start can read it.
	work := t.TempDir()
	for _, args := range [][]string{{"clone", "--quiet", "-b", "persona/b", remote, work}} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	for _, d := range []string{".kton/plankton", ".kton/nekton"} {
		noErr(t, os.MkdirAll(filepath.Join(work, d), 0o755))
		noErr(t, os.WriteFile(filepath.Join(work, d, ".keep"), nil, 0o644))
	}
	for _, args := range [][]string{{"add", "-A"}, {"-c", "user.name=t", "-c", "user.email=t@t", "commit", "--quiet", "-m", "registry"}, {"push", "--quiet", "origin", "HEAD:refs/heads/persona/b"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = work
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	c := New(Start{Dir: r.Root})
	ctx := PulledBy(context.Background(), PulledByListen)
	_, err := c.PullSources(ctx, "b")
	noErr(t, err)
	if err := os.Rename(remote, remote+".gone"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.PullSources(ctx, "b"); err == nil { // fails before the start
		t.Fatal("want b's pull to fail once its remote is gone")
	}
	watch := func(start EventsStart) (got []SourcePullFailedEvent) {
		t.Helper()
		var mu sync.Mutex
		wctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
		defer cancel()
		_ = c.Watch(wctx, start, 20*time.Millisecond, func(m string, p any) {
			if ev, ok := p.(SourcePullFailedEvent); ok && m == EventSourcePullFailed {
				mu.Lock()
				got = append(got, ev)
				mu.Unlock()
			}
		})
		mu.Lock()
		defer mu.Unlock()
		return got
	}
	start, err := c.StartEvents(context.Background(), "")
	noErr(t, err)
	if got := watch(start); len(got) != 0 {
		t.Fatalf("a failure recorded before the start was sent: %+v", got)
	}

	start, err = c.StartEvents(context.Background(), "")
	noErr(t, err)
	_, _ = c.PullSources(ctx, "b") // fails again after the start, before the watch
	last := LastPulls(r.Config(t))["b"]
	if got := watch(start); len(got) != 1 || got[0].Source != "b" || got[0].At != last.At {
		t.Fatalf("want one sourcePullFailed, for b's attempt after the start (%s), got %+v", last.At, got)
	}
}
