package cockpit

// repostate.go says what this checkout has checked out, for a frontend that shows the transport (doctor
// --json's repo, ui-shell, MH 08.12.): the remote, the branch, the commit. The backend reads it; a backend
// with nothing checked out (local mode) leaves all but the mode empty.

import (
	"context"

	"github.com/kton-protocol/kton-cockpit/cockpit/backend"
	"github.com/kton-protocol/kton-cockpit/internal/config"
)

// RepoState is the checkout's own transport state.
type RepoState struct {
	// Mode is repo.mode (git, local, or an extension's).
	Mode string `json:"mode"`
	// Remote is repo.remote as the configuration writes it; with a host's shorthand, origin as the
	// repository writes it (before any url.insteadOf rewrite).
	Remote string `json:"remote,omitempty"`
	// Branch is repo.branch when written, else the branch checked out; "" on a detached HEAD.
	Branch string `json:"branch"`
	// BranchFrom is "written" (repo.branch) or "checkout"; "" when there is no branch.
	BranchFrom string `json:"branchFrom,omitempty"`
	// Head is the current commit (40 hex in git mode).
	Head string `json:"head,omitempty"`
	// Detached says no branch is checked out.
	Detached bool `json:"detached"`
	// Problem says why the state could not be read; the rest is then what could.
	Problem string `json:"problem,omitempty"`
}

// RepoState reads the checkout's state.
func (c *Cockpit) RepoState(ctx context.Context) (RepoState, error) {
	cfg, err := c.Config(ctx)
	if err != nil {
		return RepoState{}, err
	}
	return RepoStateOf(ctx, cfg), nil
}

// RepoStateOf is Cockpit.RepoState over a configuration already loaded.
func RepoStateOf(ctx context.Context, cfg *config.Config) RepoState {
	st := RepoState{Mode: cfg.Raw.Repo.ModeOrDefault()}
	cr, ok := cfg.Backend.(backend.CheckoutReader)
	if !ok {
		return st
	}
	co, err := cr.Checkout(ctx, cfg.Repo)
	if err != nil {
		st.Problem = err.Error()
		return st
	}
	st.Remote, st.Branch, st.BranchFrom, st.Head, st.Detached = co.Remote, co.Branch, co.BranchFrom, co.Head, co.Detached
	return st
}
