package cockpit

// pushcommit.go pushes exactly one named commit (ADR-029, SPEC §12.7): what a checkout that commits without
// pushing (persist.share false, SPEC §12.1) shares, when a rule asks. The core decides nothing about when; the
// module push runs it from a listen rule, and the backend does the push.

import (
	"context"
	"errors"

	"github.com/kton-protocol/kton-cockpit/cockpit/backend"
)

// PushCommitResult is what PushCommit did: Pushed is false when the remote branch already was at Commit.
type PushCommitResult struct {
	Pushed bool   `json:"pushed"`
	Remote string `json:"remote"`
	Branch string `json:"branch"`
	Since  string `json:"since"`
	Commit string `json:"commit"`
}

// The clause PushCommit's refusals name.
const pushClause = "SPEC §12.7"

// PushCommit pushes exactly commit, and its ancestors after since, to the bound remote's branch, only while
// that branch stands at since (ADR-029 item 4). It binds as every call does (SPEC §5), so the remote and every
// push URL are the configured ones, then refuses, in order:
//
//	push.unsupported  the repository's backend has no CommitPusher (local, improve)
//	push.value        since or commit is not a full commit hash (40 or 64 hex, both one length): a ref or a short hash is not what was named
//	push.commit       since or commit is not a commit of this checkout
//	push.range        since is not an ancestor of commit, or commit is not on the branch
//	push.moved        the remote branch's head is not since (read before the push, and the lease during it)
//	push.rejected     the remote refused for its own reasons
//
// A remote branch already at commit is no refusal: nothing is pushed. It signs and says nothing. What a full
// commit hash is (push.value) the backend says: the core names no object format.
func (c *Cockpit) PushCommit(ctx context.Context, since, commit string) (*PushCommitResult, error) {
	cfg, err := c.Config(ctx)
	if err != nil {
		return nil, err
	}
	cp, ok := cfg.Backend.(backend.CommitPusher)
	if !ok {
		return nil, Refuse("push.unsupported", pushClause, "the %s backend of this repository cannot push one commit", cfg.Raw.Repo.ModeOrDefault())
	}
	res, err := cp.PushCommit(ctx, cfg.Repo, since, commit)
	var pr *backend.PushRefusal
	switch {
	case errors.As(err, &pr):
		return nil, Refuse("push."+pr.Code, pushClause, "%s", pr.Reason)
	case err != nil:
		return nil, Refuse("store", "", "push of %s: %v", commit, err)
	}
	return &PushCommitResult{Pushed: res.Pushed, Remote: res.Remote, Branch: res.Branch, Since: res.Since, Commit: res.Commit}, nil
}
