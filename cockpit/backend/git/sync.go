package git

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/kton-protocol/kton-cockpit/cockpit/backend"
	"github.com/kton-protocol/kton-cockpit/internal/gitops"
	"github.com/kton-protocol/kton-cockpit/internal/gitrepo"
)

func asPushFailed(err error, pf **gitops.PushFailed) bool { return errors.As(err, pf) }

// Root is the git working tree's top level.
func (Backend) Root(ctx context.Context, dir string) (string, error) { return gitrepo.Root(ctx, dir) }

// Private is git's own directory.
func (Backend) Private() []string { return []string{".git"} }

// Head is the commit HEAD names.
func (Backend) Head(ctx context.Context, r backend.Repo) (backend.Revision, error) {
	sha, err := gitrepo.Head(ctx, r.Dir)
	if err != nil {
		return backend.Revision{}, fmt.Errorf("reading HEAD in %s: %w", r.Dir, err)
	}
	return backend.Revision{ID: sha}, nil
}

// Checkout is what the working tree has checked out: repo.remote as written (origin as written when the
// configuration names a host's shorthand), repo.branch when written (Bind checked it is the one checked
// out) else the checked-out branch, and HEAD's commit. A detached HEAD has no branch.
func (Backend) Checkout(ctx context.Context, r backend.Repo) (backend.Checkout, error) {
	c, err := decode(r)
	if err != nil {
		return backend.Checkout{}, err
	}
	out := backend.Checkout{Remote: c.Remote}
	if out.Remote == "" {
		if out.Remote, err = gitrepo.OriginWritten(ctx, r.Dir); err != nil {
			return backend.Checkout{}, err
		}
	}
	if out.Head, err = gitrepo.Head(ctx, r.Dir); err != nil {
		return backend.Checkout{}, fmt.Errorf("reading HEAD in %s: %w", r.Dir, err)
	}
	cur, err := gitrepo.CurrentBranch(ctx, r.Dir)
	out.Detached = err != nil
	switch {
	case out.Detached: // Bind refuses this where repo.branch is written
	case c.Branch != "":
		out.Branch, out.BranchFrom = c.Branch, "written"
	default:
		out.Branch, out.BranchFrom = cur, "checkout"
	}
	return out, nil
}

var _ backend.BranchNamer = Backend{}

// CurrentBranch is the branch this checkout writes on (ADR-031 item 4): repo.branch when written (Bind
// refuses any other checked out), else the branch HEAD names, an unborn one included. A detached HEAD is
// an error. Read on every call.
func (Backend) CurrentBranch(ctx context.Context, r backend.Repo) (string, error) {
	c, err := decode(r)
	if err != nil {
		return "", err
	}
	if c.Branch != "" {
		return c.Branch, nil
	}
	return gitrepo.CurrentBranch(ctx, r.Dir)
}

// Sync takes in origin's commits on the checked-out branch — a fast-forward, or a merge commit when
// both sides moved, never a rebase: the local commits are pinned in the locators of records already
// signed, and a rebase would leave those pointing at nothing. A conflict aborts the merge and
// refuses. Then, when sharing is on, it pushes the branch; a push origin refuses is reported as
// Rejected, not as an error.
func (b Backend) Sync(ctx context.Context, r backend.Repo) (backend.Revision, error) {
	// The merge commit is the cockpit's, made under the session's identity as its other commits are.
	// It holds the same lock as a commit, so a say during a sync waits instead of meeting index.lock.
	unlock, err := gitops.LockRepo(r.Dir)
	if err != nil {
		return backend.Revision{}, err
	}
	defer unlock()
	// .kton/local/ is this checkout's own (identity, shim streams that may hold licensed outputs, the
	// jobs journal) and is never shared, whatever .gitignore says (ADR-016, kton-review L1). A
	// commit that tracks it is not pushed.
	if local, err := gitrepo.TrackedUnder(ctx, r.Dir, ".kton/local"); err != nil {
		return backend.Revision{}, err
	} else if len(local) > 0 {
		return backend.Revision{}, fmt.Errorf("refusing to sync: .kton/local/ is tracked (%s) — it is this checkout's own and never shared; "+
			"remove it from the index (git rm --cached -r .kton/local) and from history before sharing", strings.Join(local, ", "))
	}
	branch, err := gitrepo.CurrentBranch(ctx, r.Dir)
	if err != nil {
		return backend.Revision{}, fmt.Errorf("refusing to sync: %w", err)
	}
	// Before the merge, the registry files are brought up to date as a write would (gitops,
	// registryfiles.go): the union lines are in place for the merge and no local-only file is tracked.
	var notes []string
	if note, err := gitops.KeepRegistryMergeable(ctx, gitops.Git{Root: r.Dir, Commit: r.Commit, SessionID: r.SessionID}); err != nil {
		return backend.Revision{}, err
	} else if note != "" {
		notes = append(notes, note)
	}
	if err := gitrepo.FetchMerge(ctx, r.Dir, branch, gitops.IdentityArgs(r.SessionID)...); err != nil {
		if len(notes) > 0 {
			err = fmt.Errorf("%w\n(before the merge, this checkout committed: %s)", err, notes[0])
		}
		return backend.Revision{}, err
	}
	head, err := b.Head(ctx, r)
	head.Notes = notes
	if err != nil || !r.Share {
		return head, err
	}
	if err := gitrepo.Push(ctx, r.Dir); err != nil {
		head.Rejected, head.Reason = true, err.Error()
	}
	return head, nil
}

// Ignored is the paths .gitignore (or info/exclude, core.excludesFile) excludes and git does not track.
func (Backend) Ignored(ctx context.Context, r backend.Repo, paths []string) ([]string, error) {
	return gitrepo.Ignored(ctx, r.Dir, paths)
}

// Status is what git holds of the paths, compared with the working tree.
func (Backend) Status(ctx context.Context, r backend.Repo, paths []string) (map[string]backend.State, error) {
	tracked, changed, err := gitrepo.Tracked(ctx, r.Dir, paths)
	if err != nil {
		return nil, err
	}
	out := map[string]backend.State{}
	for _, p := range paths {
		switch {
		case changed[p]:
			out[p] = backend.Changed
		case tracked[p]:
			out[p] = backend.Durable
		default:
			out[p] = backend.Untracked
		}
	}
	return out, nil
}

// Propose binds the working tree containing dir to its origin, as given. A host that recognises the
// origin proposes its own block (GitHub: owner and name). Without an origin there is no remote for the
// guard to check: the proposal is refused, naming the remote to add first (SPEC §5.2). A configuration
// with an empty repo.remote would fail every later call, doctor and keygen included.
func (Backend) Propose(ctx context.Context, dir string) (backend.Proposal, bool) {
	root, err := gitrepo.Root(ctx, dir)
	if err != nil {
		return backend.Proposal{}, false
	}
	origin, _ := gitrepo.OriginWritten(ctx, root) // as given, not as a url.insteadOf rewrites it
	if origin == "" {
		return backend.Proposal{Root: root, Refused: fmt.Sprintf(
			"%s is a git repository with no origin remote, and git mode checks every call against it (SPEC §5.2): "+
				"add it first (`git remote add origin <url>`; the repository need not exist yet), then run `cockpit init` again", root)}, true
	}
	for _, h := range registered() {
		if hp, ok := h.(HostProposer); ok {
			if block, describe, ok := hp.Propose(origin); ok {
				return backend.Proposal{Root: root, Block: block, Describe: describe}, true
			}
		}
	}
	b, _ := json.Marshal(map[string]string{"remote": origin})
	return backend.Proposal{Root: root, Block: b, Describe: fmt.Sprintf("git mode, remote=%q", origin)}, true
}
