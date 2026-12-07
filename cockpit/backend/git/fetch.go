package git

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"github.com/kton-protocol/kton-cockpit/cockpit/backend"
	"github.com/kton-protocol/kton-cockpit/internal/gitrepo"
)

// locatorRe is the locator Locate makes: git+<remote URL>@<commit>#<path>.
var locatorRe = regexp.MustCompile(`^git\+(.+)@([0-9a-f]{40}|[0-9a-f]{64})#(.+)$`)

// ParseLocator splits a git+ locator into the remote URL, the commit and the path.
func ParseLocator(uri string) (remote, commit, path string, ok bool) {
	m := locatorRe.FindStringSubmatch(uri)
	if m == nil || strings.HasPrefix(m[1], "-") {
		return "", "", "", false
	}
	p, err := url.PathUnescape(m[3])
	if err != nil {
		return "", "", "", false
	}
	return m[1], m[2], p, true
}

// Handles reports whether uri is a git+ locator, or a locator a registered host fetches.
func (Backend) Handles(uri string) bool {
	if _, _, _, ok := ParseLocator(uri); ok {
		return true
	}
	return hostFetcher(uri) != nil
}

func hostFetcher(uri string) backend.Fetcher {
	for _, h := range registered() {
		if f, ok := h.(backend.Fetcher); ok && f.Handles(uri) {
			return f
		}
	}
	return nil
}

// Fetch reads a git+ locator from a bare clone of its remote, kept in the user cache and fetched into
// only when the commit is missing: it is derived, so deleting it costs only the next clone. A host's
// locator is fetched by the host.
func (Backend) Fetch(ctx context.Context, uri string) ([]byte, error) {
	remote, commit, path, ok := ParseLocator(uri)
	if !ok {
		if f := hostFetcher(uri); f != nil {
			return f.Fetch(ctx, uri)
		}
		return nil, fmt.Errorf("not a git locator: %s", uri)
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return nil, err
	}
	h := sha256.Sum256([]byte(gitrepo.RemoteKey(remote, "")))
	dir := filepath.Join(cache, "kton-cockpit", "fetch", "git", hex.EncodeToString(h[:8])+".git")
	return ShowAt(ctx, dir, remote, commit, path)
}

var bareMu sync.Mutex

// ShowAt gives the bytes of path at commit, from the bare clone of remote at dir: cloned when there
// is none, fetched into when the commit is missing (every branch first, then the commit itself, which
// a server may allow when no branch holds it any more).
func ShowAt(ctx context.Context, dir, remote, commit, path string) ([]byte, error) {
	bareMu.Lock()
	defer bareMu.Unlock()
	git := func(args ...string) ([]byte, error) {
		out, err := exec.CommandContext(ctx, "git", append([]string{"--git-dir", dir}, args...)...).CombinedOutput()
		if err != nil {
			return out, fmt.Errorf("git %s: %s", args[0], strings.TrimSpace(string(out)))
		}
		return out, nil
	}
	if _, err := os.Stat(dir); err != nil {
		if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
			return nil, err
		}
		if out, err := exec.CommandContext(ctx, "git", "clone", "--quiet", "--bare", "--", remote, dir).CombinedOutput(); err != nil {
			os.RemoveAll(dir)
			return nil, fmt.Errorf("git clone %s: %s", remote, strings.TrimSpace(string(out)))
		}
	}
	has := func() bool { _, err := git("cat-file", "-e", commit+"^{commit}"); return err == nil }
	if !has() {
		if _, err := git("fetch", "--quiet", "origin", "+refs/heads/*:refs/heads/*"); err != nil {
			return nil, err
		}
	}
	if !has() {
		if _, err := git("fetch", "--quiet", "origin", commit); err != nil {
			return nil, fmt.Errorf("commit %s is not on %s: %w", commit[:12], remote, err)
		}
	}
	out, err := exec.CommandContext(ctx, "git", "--git-dir", dir, "show", commit+":"+path).Output()
	if err != nil {
		return nil, fmt.Errorf("git show %s:%s: %w", commit[:12], path, err)
	}
	return out, nil
}
