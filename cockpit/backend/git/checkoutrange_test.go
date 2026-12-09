package git_test

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/backend"
	"github.com/kton-protocol/kton-cockpit/cockpit/backend/git"
)

// range:@remote..@head resolves to the branch's remote-tracking head as last fetched and HEAD, both full hashes,
// read here only: a remote that moved since the last fetch does not move since (ADR-030, amended on
// qualification f4adf43f). Mutation check: reading the remote's live head (ls-remote) instead gives theirs.
func TestCheckoutRange_IsTheTrackingHeadAsFetchedAndHEAD(t *testing.T) {
	c := newCheckout(t, plainPath)
	since := remoteMain(t, c)
	commitFile(t, c.Dir, "b")
	head := commitFile(t, c.Dir, "c")
	other := filepath.Join(t.TempDir(), "other")
	run(t, "", "clone", "--quiet", c.Bare, other)
	theirs := commitFile(t, other, "theirs")
	run(t, other, "push", "--quiet", "origin", "HEAD")

	res, err := git.Backend{}.CheckoutRange(context.Background(), repo(t, c.Dir, map[string]string{"remote": c.Bare}))
	if err != nil {
		t.Fatal(err)
	}
	if res.Since != since || res.Commit != head || res.Tracking != "refs/remotes/origin/main" {
		t.Fatalf("want %s..%s from refs/remotes/origin/main, got %+v (the remote's live head is %s)", since, head, res, theirs)
	}
	if len(res.Since) != 40 || len(res.Commit) != 40 {
		t.Errorf("want full hashes: %+v", res)
	}
	if got := run(t, c.Dir, "rev-parse", "refs/remotes/origin/main"); got != since {
		t.Errorf("the resolution fetched: the tracking ref is %s", got)
	}
	// After a fetch, since is where the fetch left it.
	run(t, c.Dir, "fetch", "--quiet", "origin")
	if res, err = (git.Backend{}).CheckoutRange(context.Background(), repo(t, c.Dir, map[string]string{"remote": c.Bare})); err != nil || res.Since != theirs {
		t.Errorf("after a fetch want since %s: %+v %v", theirs, res, err)
	}
}

// No remote-tracking ref (never fetched, no upstream), or no branch checked out, is refused, naming what is
// missing; nothing is fetched to make one.
func TestCheckoutRange_RefusedWithoutATrackingRefOrABranch(t *testing.T) {
	c := newCheckout(t, plainPath)
	r := repo(t, c.Dir, map[string]string{"remote": c.Bare})
	run(t, c.Dir, "update-ref", "-d", "refs/remotes/origin/main")
	_, err := git.Backend{}.CheckoutRange(context.Background(), r)
	var rr *backend.RangeRefused
	if !errors.As(err, &rr) || !strings.Contains(rr.Reason, "refs/remotes/origin/main") {
		t.Fatalf("want refused naming the tracking ref, got %v", err)
	}
	if out := run(t, c.Dir, "for-each-ref", "refs/remotes/"); out != "" {
		t.Errorf("the resolution fetched: %s", out)
	}
	run(t, c.Dir, "fetch", "--quiet", "origin")
	run(t, c.Dir, "checkout", "--quiet", "--detach")
	if _, err := (git.Backend{}).CheckoutRange(context.Background(), r); !errors.As(err, &rr) || !strings.Contains(rr.Reason, "branch") {
		t.Fatalf("want a detached HEAD refused, got %v", err)
	}
}
