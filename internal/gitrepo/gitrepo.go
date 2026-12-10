// Package gitrepo asks git the few questions the cockpit needs about a working tree: where its root
// is, what its origin says, and whether two paths are the same directory. It is shared by the
// configuration search (SPEC §5.1), the git and local backends, and the operator commands, which
// each used to carry their own copy.
package gitrepo

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Root is the root of the git repository containing dir.
func Root(ctx context.Context, dir string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", "rev-parse", "--show-toplevel")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

// OriginURL reads a repository's origin remote, or errors if it has none.
func OriginURL(ctx context.Context, repoRoot string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", "remote", "get-url", "origin")
	cmd.Dir = repoRoot
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

// GitHubOwnerRepo reads owner and name from a remote on github.com itself: the host must be exactly
// github.com (no port, no other host that merely contains it, no path that merely mentions it) and the
// path exactly <owner>/<name>, whichever transport writes it (https, ssh, scp-like; ".git" and a
// trailing "/" ignored, as RemoteKey reads them). A mirror elsewhere is not GitHub (kton-review F1 on
// #420: the token and raw permalinks go only to github.com).
func GitHubOwnerRepo(url string) (owner, name string, ok bool) {
	key := RemoteKey(url, "")
	rest, isNet := strings.CutPrefix(key, "//")
	if !isNet {
		return "", "", false
	}
	host, path, found := strings.Cut(rest, "/")
	if !found || !strings.EqualFold(host, "github.com") {
		return "", "", false
	}
	parts := strings.Split(path, "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", "", false
	}
	return parts[0], parts[1], true
}

// SamePath reports whether two paths name the same directory, following symlinks.
func SamePath(a, b string) bool {
	if a == b {
		return true
	}
	ra, err1 := filepath.EvalSymlinks(a)
	rb, err2 := filepath.EvalSymlinks(b)
	return err1 == nil && err2 == nil && ra == rb
}

// Head is the commit HEAD names.
func Head(ctx context.Context, root string) (string, error) {
	return output(ctx, root, "rev-parse", "HEAD")
}

// PullMerge takes in origin's commits: a fast-forward when possible, a merge commit when both sides
// moved — never a rebase, which would rewrite local commits. On a conflict the merge is aborted, the
// working tree is as it was, and the error says so. identity is passed to git before the
// subcommand (-c user.name=… -c user.email=…), for the merge commit.
func PullMerge(ctx context.Context, root string, identity ...string) error {
	cmd := exec.CommandContext(ctx, "git", append(identity, "pull", "--no-rebase", "--no-edit", "--quiet")...)
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		abort := exec.CommandContext(ctx, "git", "merge", "--abort")
		abort.Dir = root
		_ = abort.Run()
		return fmt.Errorf("git pull --no-rebase: %s", strings.TrimSpace(string(out)))
	}
	return nil
}

// Push sends HEAD to origin's branch of the same name.
func Push(ctx context.Context, root string) error {
	cmd := exec.CommandContext(ctx, "git", "push", "--quiet", "origin", "HEAD")
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("git push: %s", strings.TrimSpace(string(out)))
	}
	return nil
}

// Tracked lists which of paths git holds, and which of those differ from the working tree.
func Tracked(ctx context.Context, root string, paths []string) (tracked, changed map[string]bool, err error) {
	tracked, changed = map[string]bool{}, map[string]bool{}
	ls, err := output(ctx, root, append([]string{"ls-files", "-z", "--"}, paths...)...)
	if err != nil {
		return nil, nil, err
	}
	for _, p := range strings.Split(ls, "\x00") {
		if p != "" {
			tracked[p] = true
		}
	}
	// A repository with no commit yet has nothing to differ from: every tracked path is staged only.
	if _, err := output(ctx, root, "rev-parse", "--verify", "--quiet", "HEAD"); err != nil {
		return tracked, changed, nil
	}
	diff, err := output(ctx, root, append([]string{"diff", "--name-only", "-z", "HEAD", "--"}, paths...)...)
	if err != nil {
		return nil, nil, err
	}
	for _, p := range strings.Split(diff, "\x00") {
		if p != "" {
			changed[p] = true
		}
	}
	return tracked, changed, nil
}

// TrackedUnder lists the files HEAD's index tracks under dir (repo-relative, slash-separated).
func TrackedUnder(ctx context.Context, root, dir string) ([]string, error) {
	out, err := output(ctx, root, "ls-files", "--", dir)
	if err != nil || out == "" {
		return nil, err
	}
	return strings.Split(out, "\n"), nil
}

// Ignored lists the paths among paths that the repository's ignore rules exclude and git does not track
// (git check-ignore: a tracked path is never reported, ignore rules do not apply to it).
func Ignored(ctx context.Context, root string, paths []string) ([]string, error) {
	if len(paths) == 0 {
		return nil, nil
	}
	cmd := exec.CommandContext(ctx, "git", "check-ignore", "-z", "--stdin")
	cmd.Dir = root
	cmd.Stdin = strings.NewReader(strings.Join(paths, "\x00") + "\x00")
	// Without GIT_LITERAL_PATHSPECS, which check-ignore refuses: it takes paths, not pathspecs, read
	// NUL-separated from stdin.
	out, err := cmd.Output()
	var ee *exec.ExitError
	if errors.As(err, &ee) && ee.ExitCode() == 1 {
		return nil, nil // none of them is ignored
	}
	if err != nil {
		return nil, err
	}
	var ignored []string
	for _, f := range strings.Split(string(out), "\x00") {
		if f != "" {
			ignored = append(ignored, f)
		}
	}
	return ignored, nil
}

func output(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_LITERAL_PATHSPECS=1") // a path is the path, never pathspec magic
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}
