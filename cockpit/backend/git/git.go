// Package git is the cockpit's plain git backend (ADR-027), mode "git" and the default: a git working
// tree with any remote — a bare repository, Bitbucket, GitHub alike.
//
//   - Bind: the configuration sits at the repository root, git's own origin names the remote the
//     configuration claims, and the checked-out branch is the one it names, if it names one (SPEC §5.2).
//   - Persist: commit, then push the checkout's own branch to origin when sharing (internal/gitops),
//     with git's own credential setup.
//   - Locate: git+<remote URL>@<commit>#<path>, the SPDX VCS form; Fetch reads it back.
//
// A host adds what one kind of remote has beyond git: the GitHub host (cockpit/backend/github) brings
// raw.githubusercontent.com permalinks, the owner/name shorthand and token auth. Hosts register here
// (RegisterHost) and are asked in order whether they serve a repository; with none, git alone serves it.
//
// Importing the package registers it as mode "git".
package git

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"github.com/kton-protocol/kton-cockpit/cockpit/backend"
	"github.com/kton-protocol/kton-cockpit/internal/gitops"
	"github.com/kton-protocol/kton-cockpit/internal/gitrepo"
)

// Mode is the repo.mode this backend serves.
const Mode = "git"

func init() { backend.Register(Mode, Backend{}) }

// Config is the repo block in git mode.
type Config struct {
	// Remote is origin as the configuration names it: any form git takes (https, ssh, scp-like,
	// file://, a path; a relative path is read against the repository root).
	Remote string `json:"remote,omitempty"`
	// Branch, when set, is the branch this checkout writes; Bind refuses any other.
	Branch string `json:"branch,omitempty"`
	// Owner and Name are a host's shorthand (GitHub's owner/repository), served by that host.
	Owner string `json:"owner,omitempty"`
	Name  string `json:"name,omitempty"`
}

// Host is what one kind of remote adds to plain git. Serves says whether it serves a repository
// configured with c; the optional interfaces below say what it changes. A host is an extension: a
// binary without it serves the same repository with git alone, except a host's shorthand.
type Host interface {
	Serves(c Config) bool
}

// HostValidator checks the fields a host defines (its shorthand).
type HostValidator interface {
	Validate(c Config) error
}

// HostBinder compares origin with a host's shorthand. A configuration naming a remote is always
// compared by git (gitrepo.SameRemote).
type HostBinder interface {
	CheckOrigin(c Config, origin string) error
}

// HostPersister persists in a host's way (GitHub: a token header on the push).
type HostPersister interface {
	Persist(ctx context.Context, r backend.Repo, paths []string, message string) (backend.Revision, error)
}

// HostLocator gives a host's locator (GitHub: a raw.githubusercontent.com permalink).
type HostLocator interface {
	Locate(c Config, rev backend.Revision, path string) (string, bool)
}

// HostProposer proposes a host's repo block for an origin it recognises, for `cockpit init`.
type HostProposer interface {
	Propose(origin string) (block json.RawMessage, describe string, ok bool)
}

var (
	hostsMu sync.RWMutex
	hosts   []Host
)

// RegisterHost adds a host, asked after those registered before it. It is meant to be called from an
// init function.
func RegisterHost(h Host) {
	hostsMu.Lock()
	defer hostsMu.Unlock()
	hosts = append(hosts, h)
}

func registered() []Host {
	hostsMu.RLock()
	defer hostsMu.RUnlock()
	return append([]Host(nil), hosts...)
}

func hostFor(c Config) Host {
	for _, h := range registered() {
		if h.Serves(c) {
			return h
		}
	}
	return nil
}

// Backend implements backend.Backend for git with any remote.
type Backend struct{}

func decode(r backend.Repo) (Config, error) {
	var c Config
	err := r.Decode(&c)
	return c, err
}

// branchName is what a configured branch may be: a plain ref name, nothing git would read as an
// option or as a revision expression.
var branchName = regexp.MustCompile(`^[A-Za-z0-9._/-]+$`)

// ValidBranch reports whether name is a plain branch name: nothing git would read as an option or as a revision
// expression.
func ValidBranch(name string) bool {
	return name != "" && branchName.MatchString(name) && !strings.HasPrefix(name, "-") &&
		!strings.Contains(name, "..") && !strings.HasSuffix(name, "/") && !strings.HasSuffix(name, ".lock")
}

func (Backend) Validate(r backend.Repo) error {
	c, err := decode(r)
	if err != nil {
		return err
	}
	shorthand := c.Owner != "" || c.Name != ""
	switch {
	case c.Remote != "" && shorthand:
		return fmt.Errorf("repo.remote and repo.owner/repo.name both name the repository: name it once")
	case c.Remote == "" && !shorthand:
		return fmt.Errorf("missing required field(s): repo.remote")
	case strings.HasPrefix(c.Remote, "-"):
		return fmt.Errorf("repo.remote %q starts with '-'", c.Remote)
	}
	if c.Branch != "" && !ValidBranch(c.Branch) {
		return fmt.Errorf("repo.branch %q is not a branch name", c.Branch)
	}
	h := hostFor(c)
	if shorthand && h == nil {
		return fmt.Errorf("repo.owner/repo.name are a host's shorthand (GitHub), and this build has no host for it: name repo.remote instead")
	}
	if v, ok := h.(HostValidator); ok {
		return v.Validate(c)
	}
	return nil
}

func (Backend) Bind(ctx context.Context, r backend.Repo) error {
	c, err := decode(r)
	if err != nil {
		return err
	}
	root, err := gitrepo.Root(ctx, r.Dir)
	if err != nil {
		return fmt.Errorf(
			"not inside a git repository (%s), and repo.mode is not %q: %w", r.Dir, "local", err)
	}
	if !gitrepo.SamePath(root, r.Dir) {
		return fmt.Errorf(
			"cockpit.config.json is at %s but the git repository root is %s — the config must sit at the "+
				"repository root, so that what it binds is unambiguous", r.Dir, root)
	}
	if c.Remote == "" {
		origin, err := gitrepo.OriginURL(ctx, root)
		if err != nil {
			return fmt.Errorf("could not read git remote 'origin' in %s: %w", root, err)
		}
		hb, ok := hostFor(c).(HostBinder)
		if !ok {
			return fmt.Errorf("repo.remote is not set, and no host in this build checks origin against repo.owner/repo.name")
		}
		if err := hb.CheckOrigin(c, origin); err != nil {
			return err
		}
	} else {
		// Origin as the repository writes it, before a url.insteadOf rewrite: the remote as given. A
		// rewrite is this machine's transport (a mirror, ssh for https), not another repository.
		origin, err := gitrepo.OriginWritten(ctx, root)
		if err != nil {
			return fmt.Errorf("could not read git remote 'origin' in %s: %w", root, err)
		}
		if !gitrepo.SameRemote(c.Remote, origin, root) {
			return mismatch(c.Remote, "origin", origin, root)
		}
		// Persist and Sync write to the push URLs, which differ from the fetch URL when pushurl is set:
		// the guard covers what is written to (ADR-027, kton-review R3).
		pushes, err := gitrepo.PushURLsWritten(ctx, root)
		if err != nil {
			return fmt.Errorf("could not read the push URLs of 'origin' in %s: %w", root, err)
		}
		for _, p := range pushes {
			if !gitrepo.SameRemote(c.Remote, p, root) {
				return mismatch(c.Remote, "origin's push URL", p, root)
			}
		}
	}
	if c.Branch != "" {
		cur, err := gitrepo.CurrentBranch(ctx, root)
		if err != nil {
			return &backend.BranchMismatch{Written: c.Branch, Detached: err}
		}
		if cur != c.Branch {
			return &backend.BranchMismatch{Written: c.Branch, Checkout: cur}
		}
	}
	return nil
}

func mismatch(remote, what, got, root string) error {
	return fmt.Errorf(
		"repo/remote mismatch: cockpit.config.json names the remote %s (compared as %s), but this repo's %s is %s (compared as %s) — "+
			"refusing to act against the wrong repo; if both are the same repository reached two ways, write repo.remote as %s",
		remote, gitrepo.RemoteKey(remote, root), what, got, gitrepo.RemoteKey(got, root), got)
}

func (Backend) Persist(ctx context.Context, r backend.Repo, paths []string, message string) (backend.Revision, error) {
	c, err := decode(r)
	if err != nil {
		return backend.Revision{}, err
	}
	// A commit on a detached HEAD belongs to no branch, and a push of it has nowhere to go.
	if r.Commit {
		if _, err := gitrepo.CurrentBranch(ctx, r.Dir); err != nil {
			return backend.Revision{}, fmt.Errorf("refusing to persist: %w", err)
		}
	}
	if hp, ok := hostFor(c).(HostPersister); ok {
		return hp.Persist(ctx, r, paths, message)
	}
	return Persist(ctx, gitops.Git{Root: r.Dir, Commit: r.Commit, Push: r.Share, SessionID: r.SessionID}, paths, message)
}

// Persist commits and pushes with g: what the backend does, for a host to call with its own settings.
func Persist(ctx context.Context, g gitops.Git, paths []string, message string) (backend.Revision, error) {
	var notes []string
	g.Note = func(s string) { notes = append(notes, s) }
	sha, err := gitops.CommitAndPush(ctx, g, paths, message)
	if err != nil {
		// A rejected push is not a failed write: the commit is made, its sha is real, and the
		// locators built from it resolve the moment somebody pushes.
		var pf *gitops.PushFailed
		if asPushFailed(err, &pf) {
			return backend.Revision{ID: pf.SHA, Rejected: true, Reason: pf.Err.Error(), Notes: notes}, nil
		}
		return backend.Revision{}, err
	}
	return backend.Revision{ID: sha, Notes: notes}, nil
}

// Locate pins the path to the commit: git+<remote URL>@<commit>#<path>. No commit, no locator: a
// locator pinned to no commit, or to whatever HEAD happened to be, points at bytes that are not there.
func (Backend) Locate(r backend.Repo, rev backend.Revision, path string) (string, bool) {
	if rev.ID == "" {
		return "", false
	}
	c, err := decode(r)
	if err != nil {
		return "", false
	}
	if hl, ok := hostFor(c).(HostLocator); ok {
		return hl.Locate(c, rev, path)
	}
	if c.Remote == "" {
		return "", false
	}
	return Locator(gitrepo.RemoteURL(c.Remote, r.Dir), rev.ID, path), true
}

// LocateInTree names the path relative to the working tree's root (backend.InTree) once a commit holds it: the tree
// a clone, an archive or a folder published from them holds, wherever it is put. It needs no remote: a copy of the
// tree is found where it is, not where it came from. No commit, no locator, as for Locate.
func (Backend) LocateInTree(_ backend.Repo, rev backend.Revision, path string) (string, bool) {
	if rev.ID == "" {
		return "", false
	}
	return backend.InTree(path), true
}

// Locator is the locator of path at commit in the repository at remoteURL. The path is
// percent-encoded (SPDX), so a '#', '%' or space in it reads back as itself.
func Locator(remoteURL, commit, path string) string {
	return "git+" + remoteURL + "@" + commit + "#" + (&url.URL{Path: filepath.ToSlash(path)}).EscapedPath()
}
