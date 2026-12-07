package gitrepo

import (
	"context"
	"fmt"
	"net/url"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

// scpLike is git's scp-like remote syntax, [user@]host:path. A single letter before the colon is a
// Windows drive (C:\x, C:/x), not a host.
var scpLike = regexp.MustCompile(`^(?:([^@/:]+)@)?([^@/:]{2,}):(.*)$`)

// splitRemote reads a remote as git takes it: a URL with a scheme, the scp-like form, or a path
// (absolute, or relative to base). For a network remote it returns the scheme, the user, the host and
// the path; for a local one, only the absolute path.
func splitRemote(remote, base string) (scheme, user, host, path string, local bool) {
	remote = strings.TrimSpace(remote)
	if i := strings.Index(remote, "://"); i > 0 {
		u, err := url.Parse(remote)
		if err == nil {
			if u.Scheme == "file" {
				return "file", "", "", absPath(u.Path, base), true
			}
			if u.User != nil {
				user = u.User.Username()
			}
			return strings.ToLower(u.Scheme), user, strings.ToLower(u.Host), u.Path, false
		}
	}
	if m := scpLike.FindStringSubmatch(remote); m != nil && !strings.Contains(m[2], "/") {
		p := m[3]
		if !strings.HasPrefix(p, "/") {
			p = "/" + p
		}
		return "ssh", m[1], strings.ToLower(m[2]), p, false
	}
	return "file", "", "", absPath(remote, base), true
}

func absPath(p, base string) string {
	p = filepath.FromSlash(p)
	if !filepath.IsAbs(p) {
		p = filepath.Join(base, p)
	}
	p = filepath.Clean(p)
	if real, err := filepath.EvalSymlinks(p); err == nil {
		p = real
	}
	return p
}

// SameRemote reports whether two remotes name the same repository (ADR-027, SPEC §5.2). For a
// network remote the host and the path compare: the scheme (ssh, https, http, git), the user, a
// password, a trailing "/" and ".git" are transports to the same repository and are ignored. A local
// remote (file:// or a path) compares as its absolute, symlink-resolved path. Relative paths are read
// against base, the repository root, as git reads them.
func SameRemote(a, b, base string) bool {
	return RemoteKey(a, base) == RemoteKey(b, base)
}

// RemoteKey is what SameRemote compares: one string per repository, whichever way it is reached.
func RemoteKey(remote, base string) string {
	_, _, host, path, local := splitRemote(remote, base)
	if local {
		return "file://" + filepath.ToSlash(path)
	}
	path = strings.TrimSuffix(strings.TrimRight(path, "/"), ".git")
	return "//" + host + path
}

// RemoteURL writes a remote as a URL another machine can be told: scp-like as ssh://, a path as
// file:///abs, and never with a password (http and https lose their user too; ssh keeps it, since
// the user is part of where it goes: git@host).
func RemoteURL(remote, base string) string {
	scheme, user, host, path, local := splitRemote(remote, base)
	if local {
		return "file://" + filepath.ToSlash(path)
	}
	if user != "" && scheme == "ssh" {
		host = user + "@" + host
	}
	return scheme + "://" + host + path
}

// CurrentBranch is the branch checked out in root, or an error on a detached HEAD.
func CurrentBranch(ctx context.Context, root string) (string, error) {
	b, err := output(ctx, root, "symbolic-ref", "--quiet", "--short", "HEAD")
	if err != nil || b == "" {
		return "", fmt.Errorf("HEAD in %s is detached: no branch is checked out", root)
	}
	return b, nil
}

// FetchMerge takes in origin's branch: fetched into refs/remotes/origin/<branch>, then a fast-forward
// when possible, a merge commit when both sides moved — never a rebase, which would rewrite local
// commits. The branch is named, so no upstream setting is relied on. A branch origin does not have yet
// is nothing to take in. On a conflict the merge is aborted, the working tree is as it was, and the
// error says so. identity is passed to git before the subcommand, for the merge commit.
func FetchMerge(ctx context.Context, root, branch string, identity ...string) error {
	fetch := exec.CommandContext(ctx, "git", "fetch", "--quiet", "origin",
		"+refs/heads/"+branch+":refs/remotes/origin/"+branch)
	fetch.Dir = root
	if out, err := fetch.CombinedOutput(); err != nil {
		if strings.Contains(string(out), "couldn't find remote ref") {
			return nil
		}
		return fmt.Errorf("git fetch origin %s: %s", branch, strings.TrimSpace(string(out)))
	}
	merge := exec.CommandContext(ctx, "git", append(identity, "merge", "--no-edit", "--quiet", "refs/remotes/origin/"+branch)...)
	merge.Dir = root
	if out, err := merge.CombinedOutput(); err != nil {
		abort := exec.CommandContext(ctx, "git", "merge", "--abort")
		abort.Dir = root
		_ = abort.Run()
		return fmt.Errorf("git merge origin/%s: %s", branch, strings.TrimSpace(string(out)))
	}
	return nil
}

// PushURLs are the URLs `git push origin` writes to: the pushurl entries when set, else the fetch URL.
func PushURLs(ctx context.Context, root string) ([]string, error) {
	out, err := output(ctx, root, "remote", "get-url", "--push", "--all", "origin")
	if err != nil {
		return nil, err
	}
	return strings.Split(out, "\n"), nil
}

// OriginWritten is origin's URL as the repository's configuration writes it, before any
// url.<base>.insteadOf rewrite: the remote as given (ADR-027). A rewrite is the machine's transport
// (a mirror, ssh for https), not the repository's name.
func OriginWritten(ctx context.Context, root string) (string, error) {
	us, err := OriginURLsWritten(ctx, root)
	if err != nil {
		return "", err
	}
	return us[0], nil
}

// OriginURLsWritten are all of origin's url entries, as the configuration writes them, in order. git
// allows several: a fetch reads the first, and with no pushurl a push goes to every one (kton-review F2 on
// #420), so OriginWritten is the first and PushURLsWritten falls back to all.
func OriginURLsWritten(ctx context.Context, root string) ([]string, error) {
	out, err := output(ctx, root, "config", "--get-all", "remote.origin.url")
	if err != nil || out == "" {
		return nil, fmt.Errorf("no remote 'origin' in %s", root)
	}
	return strings.Split(out, "\n"), nil
}

// PushURLsWritten are the URLs a push to origin goes to, as the configuration writes them: the
// pushurl entries when set, else every url entry (a push goes to each).
func PushURLsWritten(ctx context.Context, root string) ([]string, error) {
	if out, err := output(ctx, root, "config", "--get-all", "remote.origin.pushurl"); err == nil && out != "" {
		return strings.Split(out, "\n"), nil
	}
	return OriginURLsWritten(ctx, root)
}
