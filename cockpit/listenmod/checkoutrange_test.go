package listenmod

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/workflowmod"
	"github.com/kton-protocol/kton-cockpit/internal/config"
)

// The value form range:@remote..@head (ADR-030, amended on qualification f4adf43f): resolved when the rule
// matches, since = refs/remotes/origin/<branch> as last fetched, C = HEAD, both full hashes.

// tracking is the checkout's remote-tracking head of main.
func (f *fixture) tracking(t *testing.T) string {
	t.Helper()
	return f.r.Git(t, "rev-parse", "refs/remotes/origin/main")
}

// moveRemote pushes a commit to the bare remote from another clone, so the remote's live head is one this
// checkout never fetched.
func (f *fixture) moveRemote(t *testing.T) string {
	t.Helper()
	other := filepath.Join(t.TempDir(), "other")
	for _, args := range [][]string{{"clone", "--quiet", f.r.Origin, other}, {"-C", other, "commit", "--quiet", "--allow-empty", "-m", "theirs"},
		{"-C", other, "push", "--quiet", "origin", "HEAD:main"}} {
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@t"}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	return f.r.OriginSHA(t)
}

func noShare(t *testing.T, f *fixture) {
	t.Helper()
	raw := f.r.Config(t).Raw
	raw.Persist = config.Persist{Share: func(b bool) *bool { return &b }(false)}
	f.r.WriteConfig(t, raw)
}

// A workflow rule with value range:@remote..@head binds its folder hole to exactly origin/main..HEAD as full
// hashes, the commits since the last push, and the run's committed refs name them: refs/range/since at the
// tracking head, refs/heads/range at HEAD. A remote that moved after the last fetch does not move since
// (mutation check: the remote's live head is not this checkout's, so a resolution through ls-remote would be
// refused, not bound).
func TestListen_ACheckoutRangeBindsTheCommitsSinceTheLastPush(t *testing.T) {
	f := rangeFixture(t)
	noShare(t, f)
	runWorkflow = workflowmod.WorkflowRun
	since := f.tracking(t)
	f.r.MakeRangeHistory(t)
	ok := f.rule(t, map[string]string{"on": "range-asked", "workflow": "commits", "hole": "commits", "value": "range:@remote..@head"})
	other := f.rule(t, map[string]string{"on": "range-asked", "workflow": "commits", "hole": "commits", "value": "range:@origin..@head"})
	rules, err := Rules(context.Background(), f.c)
	if err != nil {
		t.Fatal(err)
	}
	if len(rules.Rules) != 1 || rules.Rules[0].ID != ok {
		t.Errorf("want only range:@remote..@head to count: %+v %+v", rules.Rules, rules.Ignored)
	}
	for _, ig := range rules.Ignored {
		if ig.ID == other && !strings.Contains(ig.Why, "range:@remote..@head") {
			t.Errorf("range:@origin..@head: %q", ig.Why)
		}
	}
	claim := f.asked(t, map[string]string{"since": "x"})
	cfg := f.r.Config(t)
	dir := runDir(cfg, Rule{ID: ok, Workflow: "commits"}, said{id: claim})
	f.r.Write(t, path.Join(dir, "check", "seen.txt"), "seen\n") // the step does not run here (no executor)
	theirs := f.moveRemote(t)
	head := f.r.HeadSHA(t)
	if since == head || theirs == since || len(head) != 40 {
		t.Fatalf("fixture: since %s head %s theirs %s", since, head, theirs)
	}

	res := f.pass(t, "")
	if len(res.Ran) != 1 || res.Ran[0].State != "succeeded" || res.Ran[0].Value != "range:"+since+".."+head {
		t.Fatalf("want one run bound to range:%s..%s: %+v", since, head, res)
	}
	packed, err := os.ReadFile(filepath.Join(f.r.Root, filepath.FromSlash(path.Join(dir, "check", "commits", "packed-refs"))))
	if err != nil || !strings.Contains(string(packed), since+" refs/range/since\n") {
		t.Errorf("want refs/range/since at %s:\n%s %v", since, packed, err)
	}
	rangeRef, err := os.ReadFile(filepath.Join(f.r.Root, filepath.FromSlash(path.Join(dir, "check", "commits", "refs", "heads", "range"))))
	if err != nil || strings.TrimSpace(string(rangeRef)) != head {
		t.Errorf("want refs/heads/range at %s: %q %v", head, rangeRef, err)
	}
	if got := f.tracking(t); got != since {
		t.Errorf("the resolution fetched: the tracking ref is %s", got)
	}
}

// A push.commit rule with value range:@remote..@head pushes exactly HEAD as it was when the rule matched, with
// the lease at the remote-tracking head; the push moves the tracking ref, so the next resolution starts there.
func TestListen_ACheckoutRangePushesHEADFromTheTrackingHead(t *testing.T) {
	f := pushFixture(t)
	since := f.tracking(t)
	f.commit(t, "data/c.txt")
	f.rule(t, map[string]string{"on": "looked", "action": "push.commit", "value": "range:@remote..@head"})
	start := f.now(t)
	f.looked(t, "x", "y")
	head := f.r.HeadSHA(t)
	if since != f.r.OriginSHA(t) || since == head {
		t.Fatalf("fixture: since %s origin %s head %s", since, f.r.OriginSHA(t), head)
	}
	res := f.pass(t, start)
	if len(res.Ran) != 1 || res.Ran[0].State != "succeeded" || res.Ran[0].Value != since+".."+head {
		t.Fatalf("want the push of %s..%s succeeded: %+v", since, head, res)
	}
	var detail cockpit.PushCommitResult
	b, _ := json.Marshal(res.Ran[0].Detail)
	if err := json.Unmarshal(b, &detail); err != nil || !detail.Pushed || detail.Since != since || detail.Commit != head {
		t.Errorf("want the detail to say what was pushed: %s %v", b, err)
	}
	if got := f.r.OriginSHA(t); got != head {
		t.Fatalf("the remote is at %s, want %s", got, head)
	}
	if got := f.tracking(t); got != head {
		t.Errorf("the push left the tracking ref at %s, want %s", got, head)
	}
}

// The remote moved after the last fetch: since is still the tracking head, and the push is refused push.moved,
// the remote untouched (mutation check: since read with ls-remote would be their commit, which is no commit of
// this checkout, and the call would fail as push.commit, not as moved).
func TestListen_ACheckoutRangePushOnAMovedRemoteIsRefused(t *testing.T) {
	f := pushFixture(t)
	f.commit(t, "data/c.txt")
	f.rule(t, map[string]string{"on": "looked", "action": "push.commit", "value": "range:@remote..@head"})
	start := f.now(t)
	f.looked(t, "x", "y")
	theirs := f.moveRemote(t)
	res := f.pass(t, start)
	if len(res.Ran) != 1 || res.Ran[0].State != "failed" || !strings.Contains(res.Ran[0].Error, "it moved") {
		t.Fatalf("want the call failed as moved: %+v", res)
	}
	if got := f.r.OriginSHA(t); got != theirs {
		t.Errorf("the remote is at %s, want theirs %s untouched", got, theirs)
	}
}

// No remote-tracking ref, and HEAD where the tracking ref stands (nothing since the last push, an empty
// range), end the call failed, naming why; nothing is pushed and nothing fetched.
func TestListen_ACheckoutRangeThatDoesNotResolveEndsFailed(t *testing.T) {
	for name, c := range map[string]struct {
		prep func(t *testing.T, f *fixture)
		why  string
	}{
		"no tracking ref": {func(t *testing.T, f *fixture) { f.r.Git(t, "update-ref", "-d", "refs/remotes/origin/main") }, "no remote-tracking ref refs/remotes/origin/main"},
		"empty":           {func(t *testing.T, f *fixture) { f.r.Git(t, "update-ref", "refs/remotes/origin/main", "HEAD") }, "is empty"},
	} {
		t.Run(name, func(t *testing.T) {
			f := pushFixture(t)
			f.commit(t, "data/c.txt")
			f.rule(t, map[string]string{"on": "looked", "action": "push.commit", "value": "range:@remote..@head"})
			start := f.now(t)
			f.looked(t, "x", "y")
			origin := f.r.OriginSHA(t)
			c.prep(t, f)
			res := f.pass(t, start)
			if len(res.Ran) != 1 || res.Ran[0].State != "failed" || !strings.Contains(res.Ran[0].Error, c.why) || res.Ran[0].Linked == "" {
				t.Fatalf("want the call failed and linked, naming %q: %+v", c.why, res)
			}
			if got := f.r.OriginSHA(t); got != origin {
				t.Errorf("the remote moved to %s", got)
			}
		})
	}
}
