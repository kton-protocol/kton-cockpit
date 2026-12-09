// Package github is the GitHub host of the plain git backend (ADR-027): what a GitHub remote adds to
// git, registered with cockpit/backend/git. It is an extension: a binary without it binds, persists,
// locates and fetches a GitHub repository with git alone.
//
//   - The owner/name shorthand: {"owner": …, "name": …} binds when git's own origin remote names that
//     GitHub owner and repository (SPEC §5.2), in any URL form.
//   - Persist: commit and push as git does, with GITHUB_TOKEN or GH_TOKEN as an auth header when set
//     (internal/gitops) — sent to a GitHub remote only.
//   - Locate: the commit-pinned raw.githubusercontent.com URL; Fetch reads it back.
//   - init: a github.com origin is proposed as owner and name.
//
// It serves a configuration in the shorthand, or one whose repo.remote is on github.com.
package github

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/kton-protocol/kton-cockpit/cockpit/backend"
	"github.com/kton-protocol/kton-cockpit/cockpit/backend/git"
	"github.com/kton-protocol/kton-cockpit/internal/gitops"
	"github.com/kton-protocol/kton-cockpit/internal/gitrepo"
)

// Mode is the repo.mode GitHub repositories are bound in: git's.
const Mode = git.Mode

func init() { git.RegisterHost(Host{}) }

// Config is the GitHub shorthand of the repo block.
type Config struct {
	Owner string `json:"owner"`
	Name  string `json:"name"`
}

// Backend is mode git with this host linked: the git backend, which hands a GitHub repository to
// Host. It is kept as a value of its own for callers that name GitHub explicitly.
type Backend struct{ git.Backend }

// Host is the GitHub host.
type Host struct{}

// ownerRepo is the GitHub repository a configuration names, by shorthand or by remote.
func ownerRepo(c git.Config) (owner, name string, ok bool) {
	if c.Remote == "" {
		return c.Owner, c.Name, c.Owner != "" || c.Name != ""
	}
	return gitrepo.GitHubOwnerRepo(c.Remote)
}

// Serves reports whether c names a GitHub repository.
func (Host) Serves(c git.Config) bool {
	_, _, ok := ownerRepo(c)
	return ok
}

// Validate requires both halves of the shorthand.
func (Host) Validate(c git.Config) error {
	if c.Remote != "" {
		return nil
	}
	var missing []string
	if c.Owner == "" {
		missing = append(missing, "repo.owner")
	}
	if c.Name == "" {
		missing = append(missing, "repo.name")
	}
	if len(missing) > 0 {
		return fmt.Errorf("missing required field(s): %s", strings.Join(missing, ", "))
	}
	return nil
}

// CheckOrigin is the hard-refuse step of the anti-wrong-folder guard for the shorthand: the repo's
// own `origin` remote must name the exact owner/repo the config claims to be. On any mismatch —
// including no remote at all — every cockpit tool call refuses outright.
func (Host) CheckOrigin(want git.Config, url string) error {
	owner, name, ok := gitrepo.GitHubOwnerRepo(url)
	if !ok {
		return fmt.Errorf("remote 'origin' (%s) is not a recognizable github.com owner/repo URL", url)
	}
	if !strings.EqualFold(owner, want.Owner) || !strings.EqualFold(name, want.Name) {
		return fmt.Errorf(
			"repo/remote mismatch: cockpit.config.json says %s/%s, but this repo's origin is %s/%s — refusing to act against the wrong repo",
			want.Owner, want.Name, owner, name,
		)
	}
	return nil
}

// Persist commits and pushes as git does, with the GitHub token when one is set and every URL the
// push goes to is on github.com: a token is never sent anywhere else (ADR-027).
func (Host) Persist(ctx context.Context, r backend.Repo, paths []string, message string) (backend.Revision, error) {
	return git.Persist(ctx, gitops.Git{Root: r.Dir, Commit: r.Commit, Push: r.Share,
		SessionID: r.SessionID, GitHubToken: pushesToGitHub(ctx, r.Dir)}, paths, message)
}

// PushesWithToken is the same rule for a push of one commit (ADR-029): the token goes along only when every
// URL the push goes to is on github.com.
func (Host) PushesWithToken(ctx context.Context, r backend.Repo) bool {
	return pushesToGitHub(ctx, r.Dir)
}

func pushesToGitHub(ctx context.Context, root string) bool {
	urls, err := gitrepo.PushURLs(ctx, root)
	if err != nil || len(urls) == 0 {
		return false
	}
	for _, u := range urls {
		if _, _, ok := gitrepo.GitHubOwnerRepo(u); !ok {
			return false
		}
	}
	return true
}

// Locate pins the path to the commit. No commit, no locator: a URL pinned to no commit, or to
// whatever HEAD happened to be, points at bytes that are not there.
func (Host) Locate(c git.Config, rev backend.Revision, path string) (string, bool) {
	owner, name, ok := ownerRepo(c)
	if rev.ID == "" || !ok {
		return "", false
	}
	return gitops.PermalinkBase(owner, name, rev.ID) + "/" + filepath.ToSlash(path), true
}

// Propose binds a working tree whose origin is on github.com to that owner and name.
func (Host) Propose(origin string) (json.RawMessage, string, bool) {
	owner, name, ok := gitrepo.GitHubOwnerRepo(origin)
	if !ok {
		return nil, "", false
	}
	b, _ := json.Marshal(Config{Owner: owner, Name: name})
	return b, fmt.Sprintf("git mode, owner=%q name=%q", owner, name), true
}
