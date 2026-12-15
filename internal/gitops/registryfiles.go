package gitops

// registryfiles.go keeps a repository's registries mergeable under git (P4 finding G1, kton 15.12.):
//
//   - The stores' numbering (.seq), their federation bookkeeping (peers.json) and their lock files are
//     this checkout's own, never meant to be shared. .kton/.gitignore names them, and a copy an older
//     cockpit committed is taken out of the index (git rm --cached; the file stays here). A checkout
//     without .seq opens fine: the first writing open numbers what it holds under a new epoch.
//   - plankton's material file is append-only JSON lines whose order carries no meaning, so git's union
//     merge driver is safe on it: .kton/.gitattributes names it with merge=union.
//
// Every commit of a write brings a repository up to date (CommitAndPush), and so does cockpit sync before
// it merges (KeepRegistryMergeable), so an existing repository needs no command of its own.

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

const (
	// RegistryIgnoreFile and RegistryAttributesFile are repo-relative: .kton/.gitignore and .kton/.gitattributes.
	RegistryIgnoreFile     = ".kton/.gitignore"
	RegistryAttributesFile = ".kton/.gitattributes"
)

// RegistryIgnores are the lines .kton/.gitignore must hold, relative to .kton/.
var RegistryIgnores = []string{
	"/plankton/.seq",
	"/nekton/.seq",
	"/plankton/peers.json",
	"/nekton/peers.json",
	"*.lock",
}

// RegistryUnions are the lines .kton/.gitattributes must hold, relative to .kton/: plankton's material
// file, the one file of the plankton store two branches both append to. plankton is what is merged into
// main (MH 15.12.); records are one file each, named by their hash.
var RegistryUnions = []string{
	"plankton/objects/material.jsonl merge=union",
}

// localOnlyFiles are the repo-relative files RegistryIgnores names by path.
var localOnlyFiles = []string{".kton/plankton/.seq", ".kton/nekton/.seq", ".kton/plankton/peers.json", ".kton/nekton/peers.json"}

// LocalOnly reports a repo-relative path under .kton/ that is this checkout's own: a store's numbering, its
// peers.json, or a lock file.
func LocalOnly(rel string) bool {
	rel = filepath.ToSlash(rel)
	return slices.Contains(localOnlyFiles, rel) || strings.HasPrefix(rel, ".kton/") && strings.HasSuffix(path.Base(rel), ".lock")
}

// registryTidy is what bringing a repository up to date did.
type registryTidy struct {
	wrote     []string // .kton/.gitignore or .kton/.gitattributes, created or extended
	untracked []string // local-only files taken out of the index
	commit    []string // the two files, when git sees them untracked or changed
}

func (t registryTidy) changed() bool { return len(t.wrote) > 0 || len(t.untracked) > 0 }

// note is the one line a person reads when a repository was brought up to date; "" when nothing changed.
func (t registryTidy) note() string {
	if !t.changed() {
		return ""
	}
	var parts []string
	if len(t.untracked) > 0 {
		parts = append(parts, "stopped sharing "+strings.Join(t.untracked, ", ")+" (this checkout's own; the files stay here)")
	}
	if len(t.wrote) > 0 {
		parts = append(parts, "wrote "+strings.Join(t.wrote, " and ")+" (local files ignored, plankton's material file merges as a union)")
	}
	return "registry files brought up to date for merging: " + strings.Join(parts, "; ")
}

// tidyRegistry brings root's registry files up to date: it writes the missing lines of .kton/.gitignore and
// .kton/.gitattributes and takes the local-only files out of the index. It commits nothing; the caller holds
// LockRepo. A repository without .kton/cockpit.config.json is not a cockpit's and is left alone.
func tidyRegistry(ctx context.Context, root string) (registryTidy, error) {
	var t registryTidy
	if _, err := os.Stat(filepath.Join(root, ".kton", "cockpit.config.json")); err != nil {
		return t, nil
	}
	var err error
	if t.wrote, err = EnsureRegistryFiles(root); err != nil {
		return t, err
	}
	// Tracked local-only files: those named, and any lock file under .kton/.
	out, err := run(ctx, root, "git", "ls-files", "-z", "--", ".kton")
	if err != nil {
		return t, err
	}
	for _, f := range strings.Split(out, "\x00") {
		if f != "" && LocalOnly(f) {
			t.untracked = append(t.untracked, f)
		}
	}
	if len(t.untracked) > 0 {
		if _, err := runWaiting(ctx, root, append([]string{"rm", "--cached", "-q", "--"}, t.untracked...)...); err != nil {
			return t, err
		}
	}
	st, err := run(ctx, root, "git", "status", "--porcelain", "-z", "--untracked-files=all", "--", RegistryIgnoreFile, RegistryAttributesFile)
	if err != nil {
		return t, err
	}
	for _, e := range strings.Split(st, "\x00") {
		if len(e) > 3 {
			t.commit = append(t.commit, e[3:])
		}
	}
	return t, nil
}

// EnsureRegistryFiles writes the lines of RegistryIgnores and RegistryUnions that .kton/.gitignore and
// .kton/.gitattributes lack, creating a file that is not there. It returns the repo-relative files it
// wrote and runs no git: init calls it too, for a .gitignore an earlier init wrote.
func EnsureRegistryFiles(root string) ([]string, error) {
	var wrote []string
	for _, f := range []struct {
		rel, header string
		lines       []string
	}{
		{RegistryIgnoreFile, "# The stores' numbering, federation bookkeeping and locks are this checkout's own (kton 15.12.).", RegistryIgnores},
		{RegistryAttributesFile, "# plankton's material file is append-only lines in no order: a merge keeps both sides' (kton 15.12.).", RegistryUnions},
	} {
		w, err := ensureLines(filepath.Join(root, filepath.FromSlash(f.rel)), f.header, f.lines)
		if err != nil {
			return wrote, err
		}
		if w {
			wrote = append(wrote, f.rel)
		}
	}
	return wrote, nil
}

// ensureLines appends to file the lines it lacks (compared trimmed), creating it with header first when it
// is not there. It reports whether it wrote.
func ensureLines(file, header string, lines []string) (bool, error) {
	b, err := os.ReadFile(file)
	if err != nil && !os.IsNotExist(err) {
		return false, err
	}
	have := map[string]bool{}
	for _, l := range strings.Split(string(b), "\n") {
		have[strings.TrimSpace(l)] = true
	}
	var add []string
	for _, l := range lines {
		if !have[l] {
			add = append(add, l)
		}
	}
	if len(add) == 0 {
		return false, nil
	}
	s := string(b)
	if s != "" && !strings.HasSuffix(s, "\n") {
		s += "\n"
	}
	s += header + "\n" + strings.Join(add, "\n") + "\n"
	return true, os.WriteFile(file, []byte(s), 0o644)
}

// KeepRegistryMergeable brings root's registry files up to date (see tidyRegistry) and commits that alone,
// for cockpit sync to run before it merges: the merge then takes the union attribute and finds no
// local-only file tracked. It returns the line to say, "" when there was nothing to do. The caller holds
// LockRepo; with commits off it does nothing.
func KeepRegistryMergeable(ctx context.Context, cfg Git) (string, error) {
	if !cfg.Commit {
		return "", nil
	}
	t, err := tidyRegistry(ctx, cfg.Root)
	if err != nil || (!t.changed() && len(t.commit) == 0) {
		return "", err
	}
	if len(t.commit) > 0 {
		if _, err := runWaiting(ctx, cfg.Root, append([]string{"add", "--"}, t.commit...)...); err != nil {
			return "", err
		}
	}
	if err := commitIndexPaths(ctx, cfg, append(slices.Clone(t.commit), t.untracked...), "cockpit: keep the registry's local files unshared, merge plankton's material file as a union"); err != nil {
		return "", err
	}
	return t.note(), nil
}

// commitIndexPaths commits what the index holds for paths and nothing else that is staged: a commit with
// a pathspec (git commit -- <paths>) takes the working tree's file, which would put an untracked
// local-only file back, so the commit is built in an index of its own: HEAD's tree, then each path as
// the real index has it (staged, or removed).
func commitIndexPaths(ctx context.Context, cfg Git, paths []string, message string) error {
	gitDir, err := run(ctx, cfg.Root, "git", "rev-parse", "--absolute-git-dir")
	if err != nil {
		return err
	}
	tmp := filepath.Join(strings.TrimSpace(gitDir), "cockpit-commit.index")
	defer os.Remove(tmp)
	env := append(literalPathspecs(), "GIT_INDEX_FILE="+tmp)
	hasHead := true
	if _, err := run(ctx, cfg.Root, "git", "rev-parse", "--verify", "--quiet", "HEAD"); err != nil {
		hasHead = false
	}
	if hasHead {
		if _, err := runEnv(ctx, cfg.Root, env, "read-tree", "HEAD"); err != nil {
			return err
		}
	}
	for _, p := range paths {
		// The real index's entry for p, if any: "<mode> <sha> <stage>\t<path>".
		ls, err := run(ctx, cfg.Root, "git", "ls-files", "-s", "-z", "--", p)
		if err != nil {
			return err
		}
		if e := strings.TrimSuffix(ls, "\x00"); e != "" {
			meta, _, _ := strings.Cut(e, "\t")
			f := strings.Fields(meta)
			if _, err := runEnv(ctx, cfg.Root, env, "update-index", "--add", "--cacheinfo", f[0]+","+f[1]+","+p); err != nil {
				return err
			}
		} else if _, err := runEnv(ctx, cfg.Root, env, "rm", "--cached", "-q", "--ignore-unmatch", "--", p); err != nil {
			return err
		}
	}
	_, err = runEnv(ctx, cfg.Root, env, append(commitIdentityArgs(cfg), "commit", "--quiet", "-m", message)...)
	return err
}

// runEnv runs git in dir with env, as run does.
func runEnv(ctx context.Context, dir string, env []string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	cmd.WaitDelay = waitDelay
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	if err != nil {
		return string(out), fmt.Errorf("git %s: %w\n%s", strings.Join(args, " "), err, out)
	}
	return string(out), nil
}
