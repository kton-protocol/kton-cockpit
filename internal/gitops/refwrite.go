package gitops

// refwrite.go writes onto another branch of origin than the one checked out, without checking it out (ADR-034):
// fetch the branch, extract paths of its head, commit a tree that adds files onto that head in an index of its
// own, push the commit without force. The push is the lock: a branch that moved meanwhile refuses it, and the
// caller writes again on the new head. A crash leaves only an unreferenced commit.

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// ErrRefMoved is a push of PushRef the remote refused because the branch is no longer at the commit's parent.
var ErrRefMoved = errors.New("the remote branch moved: the push is not a fast-forward")

// FetchRef fetches origin's branch ref into refs/remotes/origin/<ref> and answers its head, or "" when origin has
// no such branch. It is bounded as a push is.
func FetchRef(ctx context.Context, cfg Git, ref string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, pushWait)
	defer cancel()
	tracking := "refs/remotes/origin/" + ref
	out, err := remoteGit(ctx, cfg, "fetch", "--quiet", "--no-tags", "origin", "+refs/heads/"+ref+":"+tracking)
	if err != nil {
		if strings.Contains(out, "couldn't find remote ref") {
			return "", nil
		}
		return "", err
	}
	head, err := run(ctx, cfg.Root, "git", "rev-parse", "--verify", "--quiet", tracking+"^{commit}")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(head), nil
}

// ExtractPaths writes the files of commit under the repository-relative paths into dir, at the same relative
// paths, reading the repository's objects only: neither the working tree nor the index is touched.
func ExtractPaths(ctx context.Context, root, commit string, paths []string, dir string) error {
	idx, done, err := tempIndex()
	if err != nil {
		return err
	}
	defer done()
	env := append(literalPathspecs(), "GIT_INDEX_FILE="+idx)
	if _, err := runEnv(ctx, root, env, "read-tree", commit); err != nil {
		return err
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	files, err := runEnv(ctx, root, env, append([]string{"ls-files", "-z", "--"}, paths...)...)
	if err != nil || files == "" {
		return err
	}
	cmd := gitCmd(ctx, root, env, "checkout-index", "--force", "-z", "--stdin", "--prefix="+filepath.ToSlash(abs)+"/")
	cmd.Stdin = strings.NewReader(files)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("git checkout-index: %w\n%s", err, out)
	}
	return nil
}

// CommitOnto commits, onto base ("" for a commit without a parent), base's tree with every regular file under
// dir at the repository-relative paths added or replaced. Nothing is removed, and a store's local files (LocalOnly)
// and the kernel's lock and temporary files never enter the tree. It answers "" when the tree is base's own.
func CommitOnto(ctx context.Context, cfg Git, base, dir string, paths []string, message string) (string, error) {
	idx, done, err := tempIndex()
	if err != nil {
		return "", err
	}
	defer done()
	env := append(literalPathspecs(), "GIT_INDEX_FILE="+idx)
	if base != "" {
		if _, err := runEnv(ctx, cfg.Root, env, "read-tree", base); err != nil {
			return "", err
		}
	}
	var files []string
	for _, p := range paths {
		top := filepath.Join(dir, filepath.FromSlash(p))
		if _, err := os.Lstat(top); errors.Is(err, fs.ErrNotExist) {
			continue
		}
		err := filepath.WalkDir(top, func(abs string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			rel, rerr := filepath.Rel(dir, abs)
			if rerr != nil {
				return rerr
			}
			rel = filepath.ToSlash(rel)
			if !d.Type().IsRegular() || LocalOnly(rel) || kernelTransient(rel) {
				return nil
			}
			if strings.ContainsAny(rel, "\n\x00") {
				return fmt.Errorf("refusing to write %q: a newline in a path", rel)
			}
			files = append(files, rel)
			return nil
		})
		if err != nil {
			return "", err
		}
	}
	if len(files) > 0 {
		var abs strings.Builder
		for _, f := range files {
			abs.WriteString(filepath.Join(dir, filepath.FromSlash(f)) + "\n")
		}
		cmd := gitCmd(ctx, cfg.Root, env, "hash-object", "-w", "--no-filters", "--stdin-paths")
		cmd.Stdin = strings.NewReader(abs.String())
		out, err := cmd.Output()
		if err != nil {
			return "", fmt.Errorf("git hash-object: %w", err)
		}
		shas := strings.Fields(string(out))
		if len(shas) != len(files) {
			return "", fmt.Errorf("git hash-object answered %d hashes for %d files", len(shas), len(files))
		}
		var info strings.Builder
		for i, f := range files {
			info.WriteString("100644 " + shas[i] + "\t" + f + "\x00")
		}
		cmd = gitCmd(ctx, cfg.Root, env, "update-index", "--add", "-z", "--index-info")
		cmd.Stdin = strings.NewReader(info.String())
		if out, err := cmd.CombinedOutput(); err != nil {
			return "", fmt.Errorf("git update-index: %w\n%s", err, out)
		}
	}
	tree, err := runEnv(ctx, cfg.Root, env, "write-tree")
	if err != nil {
		return "", err
	}
	tree = strings.TrimSpace(tree)
	args := append(IdentityArgs(cfg.SessionID), "commit-tree", tree, "-m", message)
	if base != "" {
		was, err := run(ctx, cfg.Root, "git", "rev-parse", base+"^{tree}")
		if err != nil {
			return "", err
		}
		if strings.TrimSpace(was) == tree {
			return "", nil
		}
		args = append(args, "-p", base)
	}
	c, err := runEnv(ctx, cfg.Root, literalPathspecs(), args...)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(c), nil
}

// PushRef pushes commit to origin's branch ref without force. A push the remote refuses as not a fast-forward
// (the branch moved) is ErrRefMoved; any other failure is the error git gave. It is bounded as a push is.
func PushRef(ctx context.Context, cfg Git, commit, ref string) error {
	ctx, cancel := context.WithTimeout(ctx, pushWait)
	defer cancel()
	out, err := remoteGit(ctx, cfg, "push", "--porcelain", "origin", commit+":refs/heads/"+ref)
	// A local remote that another push updated between its check and its write says "cannot lock ref … but
	// expected": the branch moved as well.
	if err != nil && (strings.Contains(out, "[rejected]") || strings.Contains(out, "non-fast-forward") ||
		strings.Contains(out, "fetch first") || strings.Contains(out, "cannot lock ref") && strings.Contains(out, "but expected")) {
		return fmt.Errorf("%w: %s", ErrRefMoved, strings.TrimSpace(out))
	}
	return err
}

// Unshared fetches origin's branch (when it has one) and lists the commits of HEAD's history that no
// remote-tracking ref of origin holds: what this checkout committed and has not shared.
func Unshared(ctx context.Context, cfg Git, branch string) ([]string, error) {
	if _, err := FetchRef(ctx, cfg, branch); err != nil {
		return nil, err
	}
	if _, err := run(ctx, cfg.Root, "git", "rev-parse", "--verify", "--quiet", "HEAD"); err != nil {
		return nil, nil // nothing committed yet
	}
	out, err := run(ctx, cfg.Root, "git", "rev-list", "HEAD", "--not", "--remotes=origin")
	if err != nil {
		return nil, err
	}
	return strings.Fields(out), nil
}

// tempIndex is a path for an index of its own, outside the repository, and what removes it.
func tempIndex() (string, func(), error) {
	d, err := os.MkdirTemp("", "cockpit-index-")
	if err != nil {
		return "", nil, err
	}
	return filepath.Join(d, "index"), func() { os.RemoveAll(d) }, nil
}

// gitCmd is a git command in dir with env, bounded by ctx as run's are.
func gitCmd(ctx context.Context, dir string, env []string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	cmd.Env = env
	cmd.WaitDelay = waitDelay
	return cmd
}
