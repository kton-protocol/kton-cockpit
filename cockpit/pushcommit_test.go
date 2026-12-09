package cockpit

import (
	"context"
	"os/exec"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// gitIn runs git in dir for a test, as the fixture's author.
func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@t"}, args...)...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// localCommit commits one file in r without pushing and returns the commit.
func localCommit(t *testing.T, r *testrepo.Repo, name string) string {
	t.Helper()
	r.Write(t, name, name+"\n")
	gitIn(t, r.Root, "add", "--", name)
	gitIn(t, r.Root, "commit", "--quiet", "-m", name)
	return r.HeadSHA(t)
}

// ADR-029 item 4: PushCommit binds as every call, then pushes exactly C from since through the backend;
// what was committed after C stays here. It answers what it pushed and where.
func TestPushCommit_PushesExactlyTheNamedCommit(t *testing.T) {
	r := testrepo.New(t)
	since := r.OriginSHA(t)
	commit := localCommit(t, r, "data/c.txt")
	later := localCommit(t, r, "data/d.txt")
	res, err := New(Start{Dir: r.Root}).PushCommit(context.Background(), since, strings.ToUpper(commit))
	if err != nil {
		t.Fatal(err)
	}
	if !res.Pushed || res.Branch != "main" || res.Since != since || res.Commit != commit || res.Remote == "" {
		t.Errorf("want pushed, naming the remote, branch, since and commit: %+v", res)
	}
	if got := r.OriginSHA(t); got != commit {
		t.Fatalf("the remote is at %s, want %s", got, commit)
	}
	if r.OriginContains(t, later) {
		t.Error("the later commit reached the remote")
	}
	// Again: the remote is already at C, so nothing is pushed and nothing is refused.
	again, err := New(Start{Dir: r.Root}).PushCommit(context.Background(), since, commit)
	if err != nil || again.Pushed {
		t.Errorf("want done without a push: %+v %v", again, err)
	}
}

// Both sides must be full commit hashes: a short hash or a ref is refused push.value before git is asked.
func TestPushCommit_TakesOnlyFullHashes(t *testing.T) {
	r := testrepo.New(t)
	since := r.OriginSHA(t)
	commit := localCommit(t, r, "data/c.txt")
	for name, pair := range map[string][2]string{
		"short commit": {since, commit[:12]},
		"short since":  {since[:7], commit},
		"a ref":        {since, "main"},
		"HEAD":         {"HEAD~1", commit},
		"empty":        {"", commit},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := New(Start{Dir: r.Root}).PushCommit(context.Background(), pair[0], pair[1])
			if code := refusalOf(t, err).Code; code != "push.value" {
				t.Fatalf("want push.value, got %s: %v", code, err)
			}
		})
	}
	if got := r.OriginSHA(t); got != since {
		t.Errorf("the remote moved to %s", got)
	}
}

// A backend without a CommitPusher (local mode) refuses push.unsupported.
func TestPushCommit_ALocalRepositoryCannotPush(t *testing.T) {
	r := testrepo.NewLocal(t)
	_, err := New(Start{Dir: r.Root}).PushCommit(context.Background(), strings.Repeat("a", 40), strings.Repeat("b", 40))
	if code := refusalOf(t, err).Code; code != "push.unsupported" {
		t.Fatalf("want push.unsupported, got %s: %v", code, err)
	}
}

// The push goes through the binding: a checkout whose origin is not the configured one is refused binding,
// and nothing is pushed (SPEC §5).
func TestPushCommit_BindsFirst(t *testing.T) {
	r := testrepo.New(t)
	since := r.OriginSHA(t)
	commit := localCommit(t, r, "data/c.txt")
	gitIn(t, r.Root, "remote", "set-url", "origin", "git@github.com:someone/else.git")
	_, err := New(Start{Dir: r.Root}).PushCommit(context.Background(), since, commit)
	if code := refusalOf(t, err).Code; code != "binding" {
		t.Fatalf("want binding, got %s: %v", code, err)
	}
	if got := r.OriginSHA(t); got != since {
		t.Errorf("the remote moved to %s", got)
	}
}
