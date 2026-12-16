package listenmod

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kton-protocol/kton-cockpit/cockpit"
)

// freshAfterPass gives the test a registry no listener has started, and puts the package's back after it.
func freshAfterPass(t *testing.T) {
	t.Helper()
	was := afterPasses
	afterPasses = &afterPassRegistry{}
	t.Cleanup(func() { afterPasses = was })
}

// passClock makes the after-pass clock move by step for every pass report hands over, and returns the hook
// report calls.
func passClock(t *testing.T, step time.Duration) func() {
	t.Helper()
	var mu sync.Mutex
	now := time.Unix(0, 0)
	was := afterPassClock
	afterPassClock = func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	t.Cleanup(func() { afterPassClock = was })
	return func() { mu.Lock(); now = now.Add(step); mu.Unlock() }
}

// listenPasses runs Listen for n passes (no pull, 1 ms apart) and returns what each pass reported.
func listenPasses(t *testing.T, f *fixture, n int, tick func()) []*PassResult {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var passes []*PassResult
	err := Listen(ctx, f.c, ListenRequest{Interval: time.Millisecond, PullEvery: -1}, func(res *PassResult, err error) {
		if err != nil {
			t.Errorf("a pass failed: %v", err)
		}
		passes = append(passes, res)
		if tick != nil {
			tick()
		}
		if len(passes) == n {
			cancel()
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(passes) != n {
		t.Fatalf("want %d passes, got %d", n, len(passes))
	}
	return passes
}

func names(runs []AfterPassRun) []string {
	var out []string
	for _, r := range runs {
		out = append(out, r.Name)
	}
	return out
}

// Work registered with AfterPass runs after a pass, the first time after the first, then at most once per its
// every, in the order registered; the pass's line lists each call.
func TestListen_AfterPassRunsAfterAPassAtMostOncePerEvery(t *testing.T) {
	freshAfterPass(t)
	f := newFixture(t)
	f.rule(t, map[string]string{"on": "describes", "workflow": "greet", "hole": "name", "value": "id"})
	var mu sync.Mutex
	calls := map[string]int{}
	count := func(name string) func(context.Context) error {
		return func(context.Context) error { mu.Lock(); calls[name]++; mu.Unlock(); return nil }
	}
	AfterPass("often", 60*time.Millisecond, count("often"))
	AfterPass("seldom", time.Hour, count("seldom"))
	// 9 passes on a clock that moves 25 ms per pass: "often" is due at 0, 75 and 150 ms.
	passes := listenPasses(t, f, 9, passClock(t, 25*time.Millisecond))
	if got := strings.Join(names(passes[0].AfterPass), ","); got != "often,seldom" {
		t.Errorf("the first pass's line lists %q, want often,seldom", got)
	}
	if passes[0].Rules != 1 || passes[0].Note != "" {
		t.Errorf("with listen.rules the pass follows its rule: rules %d, note %q", passes[0].Rules, passes[0].Note)
	}
	if calls["often"] != 3 || calls["seldom"] != 1 {
		t.Errorf("9 passes 25 ms apart: often (60 ms) ran %d times, want 3; seldom (1 h) %d, want 1", calls["often"], calls["seldom"])
	}
	listed := 0
	for _, p := range passes {
		for _, r := range p.AfterPass {
			if r.Error != "" {
				t.Errorf("%s reported %q", r.Name, r.Error)
			}
			listed++
		}
	}
	if listed != 4 {
		t.Errorf("the pass lines list %d calls, want 4", listed)
	}
}

// An error or a panic of after-pass work is reported in that pass's line, as name and error, and on stderr; the
// listener goes on, and so does the work registered after it.
func TestListen_AfterPassErrorsAndPanicsAreReportedAndTheListenerGoesOn(t *testing.T) {
	freshAfterPass(t)
	f := newFixture(t)
	ok := 0
	// every is a second, so a call's bound (min(every, AfterPassCap)) leaves room on a loaded machine; the clock moves
	// two seconds a pass, so each is due in every pass.
	AfterPass("fails", time.Second, func(context.Context) error { return errors.New("the sweep found no host") })
	AfterPass("panics", time.Second, func(context.Context) error { panic("boom") })
	AfterPass("works", time.Second, func(context.Context) error { ok++; return nil })
	passes := listenPasses(t, f, 3, passClock(t, 2*time.Second))
	if ok != 3 {
		t.Errorf("the work after the failing ones ran %d times in 3 passes, want 3", ok)
	}
	for i, p := range passes {
		got := map[string]string{}
		for _, r := range p.AfterPass {
			got[r.Name] = r.Error
		}
		if got["fails"] != "the sweep found no host" || !strings.Contains(got["panics"], "panicked: boom") || got["works"] != "" || len(got) != 3 {
			t.Errorf("pass %d lists %v", i, got)
		}
	}
	lines := strings.Join(pullLines(passes[0]), "\n")
	if !strings.Contains(lines, "listen: after the pass, fails failed: the sweep found no host") ||
		!strings.Contains(lines, "listen: after the pass, panics failed: panicked: boom") || strings.Contains(lines, "works") {
		t.Errorf("listen run's stderr lines:\n%s", lines)
	}
}

// A call is bounded by min(every, AfterPassCap): work that honours its context ends with a timeout in the line;
// work that ignores it is left running, reported, and not called again until it has returned.
func TestListen_AfterPassIsBoundedAndNeverRunsTwiceAtOnce(t *testing.T) {
	freshAfterPass(t)
	f := newFixture(t)
	wasCap, wasGrace := AfterPassCap, afterPassGrace
	AfterPassCap, afterPassGrace = 50*time.Millisecond, 10*time.Millisecond
	t.Cleanup(func() { AfterPassCap, afterPassGrace = wasCap, wasGrace })
	AfterPass("waits", time.Millisecond, func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() })
	release := make(chan struct{})
	var mu sync.Mutex
	stuck, inside, most := 0, 0, 0
	AfterPass("stuck", time.Hour, func(context.Context) error {
		mu.Lock()
		stuck++
		if inside++; inside > most {
			most = inside
		}
		mu.Unlock()
		<-release
		mu.Lock()
		inside--
		mu.Unlock()
		return nil
	})
	// "stuck" is due in every pass (its every is an hour, the clock moves two per pass) but is still running.
	passes := listenPasses(t, f, 3, passClock(t, 2*time.Hour))
	close(release)
	if got := passes[0].AfterPass; len(got) != 2 || !strings.Contains(got[0].Error, "timed out after 1ms") ||
		!strings.Contains(got[1].Error, "did not return within 50ms") {
		t.Errorf("the first pass lists %+v", got)
	}
	mu.Lock()
	defer mu.Unlock()
	if stuck != 1 || most != 1 {
		t.Errorf("work that has not returned was called %d times (%d at once), want once", stuck, most)
	}
	for _, p := range passes[1:] {
		if slices := names(p.AfterPass); len(slices) != 1 || slices[0] != "waits" {
			t.Errorf("a later pass lists %v, want only waits", slices)
		}
	}
}

// The listener's context reaches the work: ending it ends the call and the listener, and nothing is called
// once it has ended.
func TestListen_AfterPassStopsWithTheListenersContext(t *testing.T) {
	freshAfterPass(t)
	f := newFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	started := make(chan struct{})
	var saw error
	AfterPass("waits", time.Hour, func(c context.Context) error {
		close(started)
		<-c.Done()
		saw = c.Err()
		return nil
	})
	later := 0
	AfterPass("later", time.Millisecond, func(context.Context) error { later++; return nil })
	go func() { <-started; cancel() }()
	done := make(chan error, 1)
	reports := 0
	go func() {
		done <- Listen(ctx, f.c, ListenRequest{Interval: time.Millisecond, PullEvery: -1}, func(*PassResult, error) { reports++ })
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the listener did not stop with its context")
	}
	if !errors.Is(saw, context.Canceled) {
		t.Errorf("the work saw %v, want the listener's context canceled", saw)
	}
	if later != 0 || reports != 0 {
		t.Errorf("after the context ended: %d calls, %d passes reported; want none", later, reports)
	}
}

// AfterPass is called from init: an empty or duplicate name, a non-positive every, no function, or a
// registration after a listener started is a programming error and panics.
func TestAfterPass_RefusesWhatIsAProgrammingError(t *testing.T) {
	freshAfterPass(t)
	nop := func(context.Context) error { return nil }
	panics := func(why string, f func()) {
		t.Helper()
		defer func() {
			if recover() == nil {
				t.Errorf("%s: no panic", why)
			}
		}()
		f()
	}
	AfterPass("sweep", time.Second, nop)
	panics("a duplicate name", func() { AfterPass("sweep", time.Minute, nop) })
	panics("an empty name", func() { AfterPass("", time.Second, nop) })
	panics("every 0", func() { AfterPass("zero", 0, nop) })
	panics("no function", func() { AfterPass("nil", time.Second, nil) })
	AfterPass("another", time.Second, nop)
	afterPasses.start()
	panics("after a listener started", func() { AfterPass("late", time.Second, nop) })
	if got := strings.Join(names(func() []AfterPassRun {
		var r []AfterPassRun
		for _, e := range afterPasses.entries {
			r = append(r, AfterPassRun{Name: e.name})
		}
		return r
	}()), ","); got != "sweep,another" {
		t.Errorf("registered %q, want sweep,another", got)
	}
}

// Without listen.rules a listener with work registered after a pass starts anyway and only drives that work: its
// passes read no rule, pull nothing, run nothing on a matching claim, keep the cursor and say rules 0. Without
// such work it stays off (TestListen_OffUntilConfigured).
func TestListen_WithoutRulesAfterPassWorkStillRuns(t *testing.T) {
	freshAfterPass(t)
	f := newFixture(t)
	f.rule(t, map[string]string{"on": "describes", "workflow": "greet", "hole": "name", "value": "id"})
	raw := f.r.Config(t).Raw
	raw.Listen.Rules = nil
	f.r.WriteConfig(t, raw)
	f.describe(t, "x")
	pulls := 0
	was := pullSources
	pullSources = func(ctx context.Context, c *cockpit.Cockpit) ([]cockpit.Synced, error) { pulls++; return was(ctx, c) }
	t.Cleanup(func() { pullSources = was })
	if err := Listen(context.Background(), f.c, ListenRequest{Once: true}, func(*PassResult, error) {}); refusal(t, err) != "listen.off" {
		t.Fatalf("no rules and no work after a pass: want listen.off, got %v", err)
	}
	freshAfterPass(t)
	calls := 0
	AfterPass("sweep", time.Second, func(context.Context) error { calls++; return nil })
	passes := listenPasses(t, f, 3, passClock(t, 2*time.Second))
	if calls != 3 {
		t.Errorf("3 passes without rules called the work %d times, want 3", calls)
	}
	for i, p := range passes {
		if p.Rules != 0 || p.Note != afterOnlyNote || len(p.Ran) != 0 || len(p.Skipped) != 0 || p.Cursor != "" ||
			len(p.AfterPass) != 1 || p.AfterPass[0].Name != "sweep" {
			t.Errorf("pass %d without rules: %+v", i, p)
		}
	}
	if pulls != 0 || len(f.runs) != 0 {
		t.Errorf("without rules: %d pulls, %d runs; want none", pulls, len(f.runs))
	}
	if err := Listen(context.Background(), f.c, ListenRequest{Once: true, PullEvery: time.Hour}, func(*PassResult, error) {}); err != nil {
		t.Errorf("--once without rules but with work: %v", err)
	}
	if pulls != 0 {
		t.Errorf("--once without rules pulled %d times", pulls)
	}
}

// Work registered with AfterPassResult says what it did: its result shows in the pass's line (afterPass's result)
// and on stderr, terminal-safe; an empty result is left out, a long one is cut at AfterPassResultRunes, a result
// returned with an error is kept beside it, and work registered with AfterPass works as before.
func TestListen_AfterPassResultShowsInThePassLine(t *testing.T) {
	freshAfterPass(t)
	f := newFixture(t)
	old := 0
	AfterPass("old", time.Second, func(context.Context) error { old++; return nil })
	AfterPassResult("sweep", time.Second, func(context.Context) (string, error) { return "released 2, left held 1\n", nil })
	AfterPassResult("quiet", time.Second, func(context.Context) (string, error) { return "  ", nil })
	AfterPassResult("long", time.Second, func(context.Context) (string, error) { return strings.Repeat("x", 500), nil })
	AfterPassResult("half", time.Second, func(context.Context) (string, error) {
		return "released 1", errors.New("the host is gone")
	})
	AfterPassResult("odd", time.Second, func(context.Context) (string, error) { return "a\x1b[2Jb", nil })
	passes := listenPasses(t, f, 2, passClock(t, 2*time.Second))
	if old != 2 {
		t.Errorf("the AfterPass form ran %d times in 2 passes, want 2", old)
	}
	got := map[string]AfterPassRun{}
	for _, r := range passes[0].AfterPass {
		got[r.Name] = r
	}
	if r := got["old"]; r.Result != "" || r.Error != "" {
		t.Errorf("the AfterPass form reports %+v", r)
	}
	if r := got["sweep"]; r.Result != "released 2, left held 1" || r.Error != "" {
		t.Errorf("sweep reports %+v", r)
	}
	if r := got["half"]; r.Result != "released 1" || r.Error != "the host is gone" {
		t.Errorf("a result returned with an error: %+v", r)
	}
	long := []rune(got["long"].Result)
	if len(long) != AfterPassResultRunes || long[len(long)-1] != '…' || string(long[:3]) != "xxx" {
		t.Errorf("a 500-character result is %d characters: %q", len(long), string(long))
	}
	line, err := json.Marshal(passes[0])
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(line), `{"name":"sweep","result":"released 2, left held 1"}`) ||
		!strings.Contains(string(line), `{"name":"quiet"}`) || !strings.Contains(string(line), `{"name":"old"}`) {
		t.Errorf("the pass line: %s", line)
	}
	lines := strings.Join(pullLines(passes[0]), "\n")
	for _, want := range []string{
		"listen: after the pass, sweep: released 2, left held 1",
		"listen: after the pass, half failed: the host is gone (result: released 1)",
		"listen: after the pass, odd: a\\x1b[2Jb",
	} {
		if !strings.Contains(lines, want) {
			t.Errorf("stderr lacks %q:\n%s", want, lines)
		}
	}
	if strings.Contains(lines, "quiet") || strings.Contains(lines, "old") || strings.Contains(lines, "\x1b") {
		t.Errorf("stderr shows work without a result, or a raw control:\n%s", lines)
	}
}
