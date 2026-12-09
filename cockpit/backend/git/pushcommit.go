package git

// pushcommit.go is the git backend's CommitPusher (ADR-029): push exactly one named commit to the bound origin's
// branch, from where the remote stands, with git alone.

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"

	"github.com/kton-protocol/kton-cockpit/cockpit/backend"
	"github.com/kton-protocol/kton-cockpit/internal/gitops"
	"github.com/kton-protocol/kton-cockpit/internal/gitrange"
	"github.com/kton-protocol/kton-cockpit/internal/gitrepo"
)

// HostPushAuth says whether a push of this repository sends a host's token (GitHub: GITHUB_TOKEN or GH_TOKEN,
// and only when every URL the push goes to is on github.com, ADR-027 item 4). PushCommit asks it, so a push
// of one commit authenticates as Persist's push does.
type HostPushAuth interface {
	PushesWithToken(ctx context.Context, r backend.Repo) bool
}

var _ backend.CommitPusher = Backend{}

// PushCommit pushes exactly commit to origin's branch (repo.branch, or the branch checked out), only while the
// remote branch is at since: `git push --force-with-lease=refs/heads/<branch>:<since> origin
// <commit>:refs/heads/<branch>`, after checking, in order, that both are full commit hashes and commits here, that since is an ancestor
// of commit and commit is on the branch, and that the remote branch's head is since. A remote branch already at
// commit is answered without a push. Bind has run before (the core binds on every call): origin and every push
// URL are the configured remote's.
func (Backend) PushCommit(ctx context.Context, r backend.Repo, since, commit string) (backend.CommitPush, error) {
	c, err := decode(r)
	if err != nil {
		return backend.CommitPush{}, err
	}
	// Both full hashes of one length, lower-cased: what is pushed must be what was named (gitrange, as a rule's
	// range:FROM..TO joins them).
	since, commit, err = gitrange.Hashes(gitrange.Join(since, commit))
	if err != nil {
		return backend.CommitPush{}, &backend.PushRefusal{Code: backend.PushValue, Reason: err.Error()}
	}
	out := backend.CommitPush{Remote: c.Remote, Since: since, Commit: commit}
	if out.Remote == "" {
		if out.Remote, err = gitrepo.OriginWritten(ctx, r.Dir); err != nil {
			return out, err
		}
	}
	out.Branch = c.Branch
	if out.Branch == "" {
		if out.Branch, err = gitrepo.CurrentBranch(ctx, r.Dir); err != nil {
			return out, &backend.PushRefusal{Code: backend.PushRange, Reason: fmt.Sprintf(
				"no branch to push to: repo.branch names none and %v", err)}
		}
	}
	for _, h := range []string{since, commit} {
		if !isCommit(ctx, r.Dir, h) {
			return out, &backend.PushRefusal{Code: backend.PushNotACommit, Reason: fmt.Sprintf("%s is not a commit of this checkout", h)}
		}
	}
	switch anc, err := isAncestor(ctx, r.Dir, since, commit); {
	case err != nil:
		return out, err
	case !anc:
		return out, &backend.PushRefusal{Code: backend.PushRange, Reason: fmt.Sprintf(
			"%s is not an ancestor of %s: the push would not be a fast-forward", since, commit)}
	}
	switch on, err := isAncestor(ctx, r.Dir, commit, "refs/heads/"+out.Branch); {
	case err != nil:
		return out, err
	case !on:
		return out, &backend.PushRefusal{Code: backend.PushRange, Reason: fmt.Sprintf(
			"%s is not on the branch %s (not an ancestor of its head)", commit, out.Branch)}
	}
	g := gitops.Git{Root: r.Dir, SessionID: r.SessionID}
	if ha, ok := hostFor(c).(HostPushAuth); ok {
		g.GitHubToken = ha.PushesWithToken(ctx, r)
	}
	heads, err := gitops.RemoteBranchHeads(ctx, g, out.Branch)
	if err == nil && len(heads) == 0 {
		err = errors.New("origin has no URL to push to")
	}
	if err != nil {
		return out, &backend.PushRefusal{Code: backend.PushRejected, Reason: "the remote branch could not be read: " + err.Error()}
	}
	atCommit, atSince := true, true
	for _, h := range heads {
		atCommit = atCommit && h == commit
		atSince = atSince && h == since
	}
	switch {
	case atCommit:
		return out, nil // already there: a second listener on the same claim, or a repeat
	case !atSince:
		return out, &backend.PushRefusal{Code: backend.PushMoved, Reason: fmt.Sprintf(
			"the remote branch %s is at %s, not at %s: it moved, and the push would overwrite or carry along what was not named",
			out.Branch, strings.Join(nonEmpty(heads), ", "), since)}
	}
	if err := gitops.PushCommit(ctx, g, out.Branch, since, commit); err != nil {
		if errors.Is(err, gitops.ErrLeaseStale) {
			return out, &backend.PushRefusal{Code: backend.PushMoved, Reason: fmt.Sprintf(
				"the remote branch %s moved from %s during the push: %v", out.Branch, since, err)}
		}
		return out, &backend.PushRefusal{Code: backend.PushRejected, Reason: "the remote refused the push: " + err.Error()}
	}
	out.Pushed = true
	return out, nil
}

func nonEmpty(heads []string) []string {
	out := make([]string, 0, len(heads))
	for _, h := range heads {
		if h == "" {
			h = "(no such branch)"
		}
		out = append(out, h)
	}
	return out
}

// isCommit says whether h names a commit this checkout holds, as itself.
func isCommit(ctx context.Context, dir, h string) bool {
	cmd := exec.CommandContext(ctx, "git", "rev-parse", "--verify", "--quiet", "--end-of-options", h+"^{commit}")
	cmd.Dir = dir
	out, err := cmd.Output()
	return err == nil && strings.TrimSpace(string(out)) == h
}

// isAncestor says whether a is an ancestor of b (or b itself); an error is git failing otherwise.
func isAncestor(ctx context.Context, dir, a, b string) (bool, error) {
	cmd := exec.CommandContext(ctx, "git", "merge-base", "--is-ancestor", a, b)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	var ee *exec.ExitError
	switch {
	case err == nil:
		return true, nil
	case errors.As(err, &ee) && ee.ExitCode() == 1:
		return false, nil
	}
	return false, fmt.Errorf("git merge-base --is-ancestor %s %s: %v: %s", a, b, err, strings.TrimSpace(string(out)))
}
