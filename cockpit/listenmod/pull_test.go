package listenmod

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/source"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// personas is the dryrun1-personas case (fb17f040): checkouts on branches of one shared remote, each
// federating the others by {name, remote, branch} (ADR-027). Here the listener's checkout is A (the fixture),
// pushed to persona/a, and B is a second checkout on persona/b whose key A trusts. A reads B as a git source.
type personas struct {
	f      *fixture
	b      *testrepo.Repo
	shared string
}

func newPersonas(t *testing.T) *personas {
	t.Helper()
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	f := newFixture(t)
	p := &personas{f: f, shared: filepath.Join(t.TempDir(), "personas.git")}
	gitIn(t, "", "init", "--quiet", "--bare", "-b", "main", p.shared)
	p.push(t, f.r, "persona/a")

	p.b = testrepo.New(t)
	raw := p.b.Config(t).Raw
	raw.Claims.AllowedTemplates = append(raw.Claims.AllowedTemplates, "describes")
	// B federates A as A federates B: each persona reads the other's branch.
	raw.Federation.Sources = []source.Spec{gitSpec(t, "a", p.shared, "persona/a")}
	p.b.WriteConfig(t, raw)
	// B's registry holds something before it is shared: an empty registry is no directory git keeps.
	p.f.r.Use(t)
	p.bSays(t, "B's first")
	pubs, _ := filepath.Glob(filepath.Join(p.b.Root, ".kton", "keys", "self", "*.pub"))
	for _, pub := range pubs {
		b, err := os.ReadFile(pub)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(f.r.Root, ".kton", "keys", "self", "b-"+filepath.Base(pub)), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ours := f.r.Config(t).Raw
	ours.Federation.Sources = []source.Spec{gitSpec(t, "b", p.shared, "persona/b")}
	f.r.WriteConfig(t, ours)
	f.r.Use(t)
	return p
}

func gitSpec(t *testing.T, name, remote, branch string) source.Spec {
	t.Helper()
	b, _ := json.Marshal(map[string]string{"name": name, "remote": remote, "branch": branch})
	var spec source.Spec
	if err := json.Unmarshal(b, &spec); err != nil {
		t.Fatal(err)
	}
	return spec
}

func gitIn(t *testing.T, dir string, args ...string) {
	t.Helper()
	c := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@t"}, args...)...)
	c.Dir = dir
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// push commits r's registries and pushes them to branch of the shared remote, as a persona shares what it said.
func (p *personas) push(t *testing.T, r *testrepo.Repo, branch string) {
	t.Helper()
	gitIn(t, r.Root, "add", "-A", ".kton")
	gitIn(t, r.Root, "commit", "--quiet", "--allow-empty", "-m", "share")
	gitIn(t, r.Root, "push", "--quiet", "--force", p.shared, "HEAD:refs/heads/"+branch)
}

// bSays says a describes about A's step in B and pushes it to persona/b. Nobody pulls in A.
func (p *personas) bSays(t *testing.T, value string) string {
	t.Helper()
	p.b.Use(t)
	defer p.f.r.Use(t)
	res, err := cockpit.New(cockpit.Start{}).Say(context.Background(), cockpit.SayRequest{Subject: p.f.step,
		Template: "describes", Fields: map[string]string{"value": value}})
	if err != nil {
		t.Fatal(err)
	}
	p.push(t, p.b, "persona/b")
	return res.ClaimID
}

// listenFor runs Listen until three passes after one that ran something, or until the time is up, and returns
// the passes it reported.
func (p *personas) listenFor(t *testing.T, in ListenRequest, d time.Duration) []*PassResult {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	var passes []*PassResult
	ranAt := -1
	err := Listen(ctx, p.f.c, in, func(res *PassResult, err error) {
		if err != nil {
			t.Errorf("a pass failed: %v", err)
			return
		}
		passes = append(passes, res)
		if len(res.Ran) > 0 && ranAt < 0 {
			ranAt = len(passes)
		}
		if ranAt >= 0 && len(passes) >= ranAt+3 {
			cancel()
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	return passes
}

func ranClaim(passes []*PassResult, claim string) bool {
	for _, p := range passes {
		for _, r := range p.Ran {
			if normID(r.Claim) == normID(claim) {
				return true
			}
		}
	}
	return false
}

// A claim another persona pushed to its branch reaches a waiting listener: the listener pulls its git sources
// on its own (SPEC §12.7), so the rule fires without anyone running `cockpit federation pull` (dryrun1-personas
// fb17f040). With pulling off, the same listener never sees it, until a pull brings it.
func TestListen_PullsGitSourcesOnItsOwn(t *testing.T) {
	p := newPersonas(t)
	p.f.rule(t, map[string]string{"on": "describes", "workflow": "greet", "hole": "name", "value": "id"})
	start := p.f.now(t) // reads B once: the source's cache is made here, at B's head before the claim
	claim := p.bSays(t, "from B, after the listener started")

	off := p.listenFor(t, ListenRequest{Since: start, Interval: 20 * time.Millisecond, PullEvery: -1}, 600*time.Millisecond)
	if ranClaim(off, claim) || len(p.f.runs) != 0 {
		t.Fatalf("with pulling off the listener ran B's claim: it cannot have seen it: %+v", off)
	}
	for _, pass := range off {
		if len(pass.Pulled) != 0 || pass.PullError != "" {
			t.Fatalf("with pulling off a pass reports a pull: %+v", pass)
		}
	}

	on := p.listenFor(t, ListenRequest{Since: start, Interval: 20 * time.Millisecond, PullEvery: 20 * time.Millisecond}, 20*time.Second)
	if !ranClaim(on, claim) {
		t.Fatalf("the listener never ran B's claim: %+v", on)
	}
	if len(on[0].Pulled) != 1 || on[0].Pulled[0].Name != "b" || on[0].Pulled[0].Was == on[0].Pulled[0].Now {
		t.Errorf("want the first pass to report that b moved: %+v", on[0].Pulled)
	}
	for _, pass := range on {
		for _, s := range pass.Pulled {
			if !s.Moved() {
				t.Errorf("a pass lists a source its pull did not move: %+v", s)
			}
		}
	}
}

// The listener pulls before its first pass and then at most once every PullEvery, however many passes run in
// between; with only sources read in place (dir) there is nothing to pull and it reports none.
func TestListen_PullsAtMostOncePerPullEvery(t *testing.T) {
	f := newFixture(t)
	f.rule(t, map[string]string{"on": "describes", "workflow": "greet", "hole": "name", "value": "id"})
	var mu sync.Mutex
	pulls := 0
	was := pullSources
	pullSources = func(ctx context.Context, c *cockpit.Cockpit) ([]cockpit.Synced, error) {
		mu.Lock()
		pulls++
		mu.Unlock()
		return was(ctx, c)
	}
	t.Cleanup(func() { pullSources = was })
	// Every case runs 9 passes on a clock that moves 25 ms per pass, so the schedule is checked by passes, not by
	// how many passes a runner manages in some real time (a slow one made a real-time case flaky, #452, #458).
	fake := time.Unix(0, 0)
	wasClock := pullClock
	pullClock = func() time.Time { mu.Lock(); defer mu.Unlock(); return fake }
	t.Cleanup(func() { pullClock = wasClock })
	listen := func(in ListenRequest) int {
		t.Helper()
		mu.Lock()
		pulls = 0
		mu.Unlock()
		passes := 0
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		in.Interval = time.Millisecond
		if err := Listen(ctx, f.c, in, func(res *PassResult, err error) {
			mu.Lock()
			fake = fake.Add(25 * time.Millisecond)
			mu.Unlock()
			if passes++; passes == 9 {
				cancel()
			}
		}); err != nil {
			t.Fatal(err)
		}
		if passes != 9 {
			t.Fatalf("want 9 passes, got %d", passes)
		}
		mu.Lock()
		defer mu.Unlock()
		return pulls
	}
	if n := listen(ListenRequest{PullEvery: time.Hour}); n != 1 {
		t.Errorf("9 passes within PullEvery made %d pulls, want one", n)
	}
	if n := listen(ListenRequest{}); n != 1 {
		t.Errorf("the default PullEvery (%s): 9 passes made %d pulls, want one", DefaultPullEvery, n)
	}
	if n := listen(ListenRequest{PullEvery: -1}); n != 0 {
		t.Errorf("a negative PullEvery: %d pulls, want none", n)
	}
	if n := listen(ListenRequest{PullEvery: 60 * time.Millisecond}); n != 3 {
		t.Errorf("PullEvery 60 ms on a clock moving 25 ms per pass: %d pulls over 9 passes, want 3", n)
	}
}

// A pull that fails (the remote is gone) does not stop the listener: the pass says why and reads what the
// source's copy holds, so a claim already pulled still runs.
func TestListen_AFailedPullIsReportedAndThePassRuns(t *testing.T) {
	p := newPersonas(t)
	p.f.rule(t, map[string]string{"on": "describes", "workflow": "greet", "hole": "name", "value": "id"})
	claim := p.bSays(t, "pulled before the remote went away")
	if _, err := p.f.c.PullSources(context.Background(), ""); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(p.shared); err != nil {
		t.Fatal(err)
	}
	var got []*PassResult
	err := Listen(context.Background(), p.f.c, ListenRequest{Once: true}, func(res *PassResult, err error) {
		if err != nil {
			t.Fatalf("the pass failed with the pull: %v", err)
		}
		got = append(got, res)
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || !strings.Contains(got[0].PullError, "source b") || len(got[0].Pulled) != 0 {
		t.Fatalf("want one pass that says the pull of b failed: %+v", got)
	}
	if !ranClaim(got, claim) {
		t.Errorf("the pass did not run the claim the source's copy holds: %+v", got[0])
	}
	if lines := pullLines(got[0]); len(lines) != 1 || !strings.Contains(lines[0], "the pull failed") {
		t.Errorf("listen run does not say the pull failed: %q", lines)
	}
	// The attempt is recorded as the listener's (SPEC §9.8).
	if last, err := p.f.c.LastPulls(context.Background()); err != nil || last["b"].OK || last["b"].Error == "" || last["b"].By != cockpit.PulledByListen {
		t.Errorf("the listener's failed pull of b: want it recorded by listen, got %+v, %v", last, err)
	}
}

// listen run takes --pull-every as a positive duration or off; without it the Go default (0: 30 s) holds.
func TestListenRun_TakesPullEvery(t *testing.T) {
	for args, want := range map[string]time.Duration{"": 0, "--pull-every 5s": 5 * time.Second, "--pull-every off": -1} {
		in, err := parseListenRun(strings.Fields(args))
		if err != nil || in.PullEvery != want {
			t.Errorf("%q: PullEvery %v, %v; want %v", args, in.PullEvery, err, want)
		}
	}
	for _, bad := range []string{"0", "0s", "-5s", "soon"} {
		if _, err := parseListenRun([]string{"--pull-every", bad}); err == nil {
			t.Errorf("--pull-every %s: want refused", bad)
		}
	}
	res := &PassResult{Pulled: []cockpit.Synced{{Name: "b", Was: "", Now: "0123456789abcdef"}}}
	if lines := pullLines(res); len(lines) != 1 || !strings.Contains(lines[0], "pulled b, now at 0123456789ab (was none)") {
		t.Errorf("pullLines: %q", lines)
	}
}

// A remote that stalls (it accepts and never answers, or wants a password nobody types) fails the listener's
// pull after PullTimeout, and passes go on; before the bound, a stalled pull stopped every pass while it held
// the sources' lock (kton-review F1 on #447). The listener's git never prompts.
func TestListen_AStalledRemoteFailsThePullNotThePasses(t *testing.T) {
	p := newPersonas(t)
	if _, err := p.f.c.PullSources(context.Background(), ""); err != nil { // the source's copy is there
		t.Fatal(err)
	}
	cfg := filepath.Join(t.TempDir(), "gitconfig")
	stalled := "ssh://stalled.invalid/x.git"
	body := "[url \"" + stalled + "\"]\n\tinsteadOf = " + p.shared + "\n\tinsteadOf = file://" + p.shared + "\n"
	if err := os.WriteFile(cfg, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", cfg)
	t.Setenv("GIT_SSH_COMMAND", "sh -c 'sleep 60' --")
	defer func(d time.Duration) { PullTimeout = d }(PullTimeout)
	PullTimeout = 500 * time.Millisecond

	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	var passes int
	var pullErr string
	_ = Listen(ctx, p.f.c, ListenRequest{Interval: 100 * time.Millisecond, PullEvery: time.Second}, func(res *PassResult, err error) {
		if err == nil {
			passes++
			if res.PullError != "" {
				pullErr = res.PullError
			}
		}
	})
	if passes < 5 {
		t.Fatalf("want passes to go on while the remote stalls, got %d", passes)
	}
	if !strings.Contains(pullErr, "timed out") {
		t.Errorf("want the stalled pull reported as timed out, got %q", pullErr)
	}
}

// --since now after a first pull that failed waits for one that works: the feed's cursor keeps each source's place,
// so an end taken before would let the claims a later pull brings in, said before the listener started, run
// (kton-review F1 on #985).
func TestListen_SinceNowWithAFailedFirstPullRunsNothingOfThePast(t *testing.T) {
	p := newPersonas(t)
	p.f.rule(t, map[string]string{"on": "describes", "workflow": "greet", "hole": "name", "value": "id"})
	if _, err := p.f.c.PullSources(context.Background(), ""); err != nil { // the source's copy, as federation add leaves it
		t.Fatal(err)
	}
	before := p.bSays(t, "said before the listener started, not pulled yet")
	was := pullSources
	calls := 0
	pullSources = func(ctx context.Context, c *cockpit.Cockpit) ([]cockpit.Synced, error) {
		calls++
		if calls == 1 {
			return nil, errors.New("source b: the network is down")
		}
		return was(ctx, c)
	}
	t.Cleanup(func() { pullSources = was })
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	var passes []*PassResult
	_ = Listen(ctx, p.f.c, ListenRequest{Since: SinceNow, Interval: 20 * time.Millisecond, PullEvery: 20 * time.Millisecond},
		func(res *PassResult, err error) {
			if res != nil {
				passes = append(passes, res)
			}
			if calls >= 4 {
				cancel()
			}
		})
	if ranClaim(passes, before) {
		t.Errorf("a claim said before the listener started ran after the failed first pull: %s", before)
	}
}
