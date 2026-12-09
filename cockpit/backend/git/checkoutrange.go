package git

// checkoutrange.go is the git backend's CheckoutRanger (ADR-030, amended on qualification f4adf43f): the two ends
// of range:@remote..@head, read from this checkout alone.

import (
	"context"
	"fmt"
	"strings"

	"github.com/kton-protocol/kton-cockpit/cockpit/backend"
	"github.com/kton-protocol/kton-cockpit/internal/gitrepo"
)

var _ backend.CheckoutRanger = Backend{}

// CheckoutRange answers since = refs/remotes/origin/<branch> and C = HEAD, both as full hashes. The branch is
// repo.branch, else the one checked out (ADR-027 item 2), the remote the bound origin, as for PushCommit, so
// since is the head a push.commit's lease is taken at when nothing moved. It reads the remote-tracking ref as
// the last fetch (cockpit sync, a push) left it and never fetches or asks the remote: a fetch would move since
// while a rule resolves it, and the range would no longer start where this checkout last knew the remote to
// be; a remote that moved since is push.commit's push.moved to find, not the resolution's to follow.
func (Backend) CheckoutRange(ctx context.Context, r backend.Repo) (backend.CheckoutRange, error) {
	c, err := decode(r)
	if err != nil {
		return backend.CheckoutRange{}, err
	}
	branch := c.Branch
	if branch == "" {
		if branch, err = gitrepo.CurrentBranch(ctx, r.Dir); err != nil {
			return backend.CheckoutRange{}, &backend.RangeRefused{Reason: fmt.Sprintf(
				"range:@remote..@head needs a branch: repo.branch names none and %v", err)}
		}
	}
	out := backend.CheckoutRange{Tracking: "refs/remotes/origin/" + branch}
	if out.Since, err = commitOf(ctx, r.Dir, out.Tracking); err != nil {
		return backend.CheckoutRange{}, &backend.RangeRefused{Reason: fmt.Sprintf(
			"range:@remote..@head: there is no remote-tracking ref %s (origin's %s was never fetched here, or origin has no such branch); "+
				"the form fetches nothing, so cockpit sync (or a fetch) must have taken it in first", out.Tracking, branch)}
	}
	if out.Commit, err = commitOf(ctx, r.Dir, "HEAD"); err != nil {
		return backend.CheckoutRange{}, &backend.RangeRefused{Reason: "range:@remote..@head: HEAD names no commit: " + err.Error()}
	}
	return out, nil
}

// commitOf is the full hash of the commit ref names, read here only.
func commitOf(ctx context.Context, dir, ref string) (string, error) {
	b, err := gitOut(ctx, dir, nil, "rev-parse", "--verify", "--quiet", "--end-of-options", ref+"^{commit}")
	if err != nil {
		return "", err
	}
	return strings.ToLower(strings.TrimSpace(string(b))), nil
}
