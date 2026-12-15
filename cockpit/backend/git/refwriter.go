package git

// refwriter.go is the git backend's RefWriter (ADR-034): write files onto another branch of the bound origin
// without checking it out, with git plumbing in an index of its own, and push without force.

import (
	"context"
	"errors"
	"fmt"

	"github.com/kton-protocol/kton-cockpit/cockpit/backend"
	"github.com/kton-protocol/kton-cockpit/internal/gitops"
	"github.com/kton-protocol/kton-cockpit/internal/gitrepo"
)

var _ backend.RefWriter = Backend{}

// refGit is what a write to another ref needs of git: the repository, the session that commits, and a host's
// token where its push takes one (as PushCommit's).
func refGit(ctx context.Context, r backend.Repo) (gitops.Git, error) {
	c, err := decode(r)
	if err != nil {
		return gitops.Git{}, err
	}
	g := gitops.Git{Root: r.Dir, SessionID: r.SessionID}
	if ha, ok := hostFor(c).(HostPushAuth); ok {
		g.GitHubToken = ha.PushesWithToken(ctx, r)
	}
	return g, nil
}

// checkRef refuses a ref that is not a plain branch name, as repo.branch is checked.
func checkRef(ref string) error {
	if !ValidBranch(ref) {
		return fmt.Errorf("%q is not a branch name", ref)
	}
	return nil
}

// Base fetches origin's ref and extracts paths of its head into dir. Bind has run before (the core binds on every
// call): origin and its push URLs are the configured remote's.
func (Backend) Base(ctx context.Context, r backend.Repo, ref string, paths []string, dir string) (string, error) {
	if err := checkRef(ref); err != nil {
		return "", err
	}
	g, err := refGit(ctx, r)
	if err != nil {
		return "", err
	}
	head, err := gitops.FetchRef(ctx, g, ref)
	if err != nil || head == "" {
		return "", err
	}
	if err := gitops.ExtractPaths(ctx, r.Dir, head, paths, dir); err != nil {
		return "", err
	}
	return head, nil
}

// Write commits dir's files at paths onto base and pushes the commit to origin's ref without force.
func (Backend) Write(ctx context.Context, r backend.Repo, ref, base, dir string, paths []string, message string) (string, error) {
	if err := checkRef(ref); err != nil {
		return "", err
	}
	g, err := refGit(ctx, r)
	if err != nil {
		return "", err
	}
	commit, err := gitops.CommitOnto(ctx, g, base, dir, paths, message)
	if err != nil || commit == "" {
		return "", err
	}
	if err := gitops.PushRef(ctx, g, commit, ref); err != nil {
		return "", &backend.RefRefusal{Moved: errors.Is(err, gitops.ErrRefMoved), Reason: err.Error()}
	}
	return commit, nil
}

// Unshared lists the commits of HEAD's history no branch of origin holds, after fetching the checkout's branch
// (repo.branch, or the one checked out).
func (Backend) Unshared(ctx context.Context, r backend.Repo) ([]string, error) {
	c, err := decode(r)
	if err != nil {
		return nil, err
	}
	branch := c.Branch
	if branch == "" {
		if branch, err = gitrepo.CurrentBranch(ctx, r.Dir); err != nil {
			return nil, err
		}
	}
	g, err := refGit(ctx, r)
	if err != nil {
		return nil, err
	}
	return gitops.Unshared(ctx, g, branch)
}
