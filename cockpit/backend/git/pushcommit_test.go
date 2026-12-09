package git_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/backend"
	"github.com/kton-protocol/kton-cockpit/cockpit/backend/git"
	"github.com/kton-protocol/kton-cockpit/internal/gitops"
)

// commitFile commits one file in dir and returns the commit.
func commitFile(t *testing.T, dir, name string) string {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(name+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run(t, dir, "add", name)
	run(t, dir, "commit", "--quiet", "-m", name)
	return run(t, dir, "rev-parse", "HEAD")
}

func remoteMain(t *testing.T, c checkout) string {
	t.Helper()
	return run(t, "", "--git-dir", c.Bare, "rev-parse", "main")
}

func pushRefusal(t *testing.T, err error) string {
	t.Helper()
	var pr *backend.PushRefusal
	if !errors.As(err, &pr) {
		t.Fatalf("want a PushRefusal, got %v", err)
	}
	return pr.Code
}

// ADR-029 item 4: with the remote at since, exactly C goes, and a commit made after it stays here.
func TestPushCommit_PushesExactlyTheCommitFromSince(t *testing.T) {
	c := newCheckout(t, plainPath)
	since := remoteMain(t, c)
	commitFile(t, c.Dir, "b")
	commit := commitFile(t, c.Dir, "c")
	later := commitFile(t, c.Dir, "d")
	r := repo(t, c.Dir, map[string]string{"remote": c.Bare})
	res, err := git.Backend{}.PushCommit(context.Background(), r, since, commit)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Pushed || res.Branch != "main" || res.Remote != c.Bare || res.Since != since || res.Commit != commit {
		t.Errorf("want pushed to main of the bound remote: %+v", res)
	}
	if got := remoteMain(t, c); got != commit {
		t.Fatalf("the remote's main is %s, want exactly %s", got, commit)
	}
	if exists := run(t, "", "--git-dir", c.Bare, "rev-list", "--all"); strings.Contains(exists, later) {
		t.Error("the later commit reached the remote")
	}
}

// A remote branch someone moved before the call is not overwritten: push.moved, nothing pushed.
func TestPushCommit_ARemoteThatMovedIsRefused(t *testing.T) {
	c := newCheckout(t, plainPath)
	since := remoteMain(t, c)
	other := filepath.Join(t.TempDir(), "other")
	run(t, "", "clone", "--quiet", c.Bare, other)
	theirs := commitFile(t, other, "theirs")
	run(t, other, "push", "--quiet", "origin", "HEAD")
	commit := commitFile(t, c.Dir, "c")
	_, err := git.Backend{}.PushCommit(context.Background(), repo(t, c.Dir, map[string]string{"remote": c.Bare}), since, commit)
	if code := pushRefusal(t, err); code != backend.PushMoved {
		t.Fatalf("want moved, got %s: %v", code, err)
	}
	if got := remoteMain(t, c); got != theirs {
		t.Errorf("the remote's main is %s, want theirs %s untouched", got, theirs)
	}
}

// The lease, not only the read before it, stops a push: a head pushed between the read and the push that C
// would fast-forward is still refused push.moved, and the remote stays where it was moved to.
func TestPushCommit_TheLeaseStopsAPushOntoAHeadPushedMeanwhile(t *testing.T) {
	c := newCheckout(t, plainPath)
	since := remoteMain(t, c)
	between := commitFile(t, c.Dir, "b")
	commit := commitFile(t, c.Dir, "c")
	t.Cleanup(gitops.SetBeforeLeasedPushForTest(func() {
		run(t, c.Dir, "push", "--quiet", "origin", between+":refs/heads/main")
	}))
	_, err := git.Backend{}.PushCommit(context.Background(), repo(t, c.Dir, map[string]string{"remote": c.Bare}), since, commit)
	if code := pushRefusal(t, err); code != backend.PushMoved {
		t.Fatalf("want moved, got %s: %v", code, err)
	}
	if got := remoteMain(t, c); got != between {
		t.Errorf("the remote's main is %s, want %s, where it was moved to", got, between)
	}
}

// since must be an ancestor of C, and C on the branch: push.range otherwise, nothing pushed.
func TestPushCommit_ARangeThatIsNotAFastForwardOnTheBranchIsRefused(t *testing.T) {
	c := newCheckout(t, plainPath)
	base := remoteMain(t, c)
	commit := commitFile(t, c.Dir, "c")
	run(t, c.Dir, "checkout", "--quiet", "-b", "side", base)
	side := commitFile(t, c.Dir, "side")
	run(t, c.Dir, "checkout", "--quiet", "main")
	r := repo(t, c.Dir, map[string]string{"remote": c.Bare})
	for name, pair := range map[string][2]string{
		"since not an ancestor": {side, commit},
		"commit not on main":    {base, side},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := git.Backend{}.PushCommit(context.Background(), r, pair[0], pair[1])
			if code := pushRefusal(t, err); code != backend.PushRange {
				t.Fatalf("want range, got %s: %v", code, err)
			}
			if got := remoteMain(t, c); got != base {
				t.Errorf("the remote moved to %s", got)
			}
		})
	}
}

// A since the remote stands at but that is not an ancestor of C is push.range: the lease alone would let the push
// replace the remote's commit with one that does not contain it.
func TestPushCommit_ARemoteAtSinceIsNotReplacedByACommitThatLacksIt(t *testing.T) {
	c := newCheckout(t, plainPath)
	base := remoteMain(t, c)
	run(t, c.Dir, "checkout", "--quiet", "-b", "side", base)
	side := commitFile(t, c.Dir, "side")
	run(t, c.Dir, "push", "--quiet", "origin", side+":refs/heads/main")
	run(t, c.Dir, "checkout", "--quiet", "main")
	commit := commitFile(t, c.Dir, "c")
	_, err := git.Backend{}.PushCommit(context.Background(), repo(t, c.Dir, map[string]string{"remote": c.Bare}), side, commit)
	if code := pushRefusal(t, err); code != backend.PushRange {
		t.Fatalf("want range, got %s: %v", code, err)
	}
	if got := remoteMain(t, c); got != side {
		t.Errorf("the remote's main is %s, want %s kept", got, side)
	}
}

// A hash this checkout does not hold is push.commit.
func TestPushCommit_AnUnknownCommitIsRefused(t *testing.T) {
	c := newCheckout(t, plainPath)
	since := remoteMain(t, c)
	_, err := git.Backend{}.PushCommit(context.Background(), repo(t, c.Dir, map[string]string{"remote": c.Bare}),
		since, "0123456789abcdef0123456789abcdef01234567")
	if code := pushRefusal(t, err); code != backend.PushNotACommit {
		t.Fatalf("want commit, got %s: %v", code, err)
	}
}

// A remote branch already at C is no refusal: nothing is pushed, Pushed is false.
func TestPushCommit_ARemoteAlreadyAtTheCommitPushesNothing(t *testing.T) {
	c := newCheckout(t, plainPath)
	since := remoteMain(t, c)
	commit := commitFile(t, c.Dir, "c")
	run(t, c.Dir, "push", "--quiet", "origin", "HEAD")
	res, err := git.Backend{}.PushCommit(context.Background(), repo(t, c.Dir, map[string]string{"remote": c.Bare}), since, commit)
	if err != nil || res.Pushed {
		t.Fatalf("want done without a push: %+v %v", res, err)
	}
	if got := remoteMain(t, c); got != commit {
		t.Errorf("the remote's main is %s", got)
	}
}

// With two push URLs, the push goes only when the branch is at since at every one: one that moved is
// push.moved, and neither is written (ADR-029 item 4; kton-review on #532).
func TestPushCommit_OnePushURLThatMovedRefusesThePush(t *testing.T) {
	c := newCheckout(t, plainPath)
	since := remoteMain(t, c)
	second := filepath.Join(t.TempDir(), "second.git")
	run(t, "", "clone", "--quiet", "--bare", c.Bare, second)
	other := filepath.Join(t.TempDir(), "other")
	run(t, "", "clone", "--quiet", second, other)
	commitFile(t, other, "theirs")
	run(t, other, "push", "--quiet", "origin", "HEAD:main")
	moved := run(t, "", "--git-dir", second, "rev-parse", "main")
	run(t, c.Dir, "remote", "set-url", "--add", "--push", "origin", c.Bare)
	run(t, c.Dir, "remote", "set-url", "--add", "--push", "origin", second)
	commit := commitFile(t, c.Dir, "c")
	r := repo(t, c.Dir, map[string]string{"remote": c.Bare})
	_, err := git.Backend{}.PushCommit(context.Background(), r, since, commit)
	if code := pushRefusal(t, err); code != backend.PushMoved {
		t.Fatalf("want push.moved, got %s: %v", code, err)
	}
	if got := remoteMain(t, c); got != since {
		t.Errorf("the first URL's main moved to %s", got)
	}
	if got := run(t, "", "--git-dir", second, "rev-parse", "main"); got != moved {
		t.Errorf("the second URL's main is %s, want %s", got, moved)
	}
}
