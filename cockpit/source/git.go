package source

// git is a source read from a git repository — an aggregation repository that mirrors several
// participants, or one participant's own, on one of its branches (ADR-027). It is fetched into the
// repository's source cache, outside the repository, and read from there: an ask does not go to the
// network. A pull brings it up to date (cockpit.PullSources: `cockpit federation pull`, `cockpit sync`, or a
// listener's own pull every so often, SPEC §12.7), so what is read changes only on a pull.
//
//	{"name": "b", "remote": "git@bitbucket.org:org/repo.git", "branch": "persona/b"}   kind git implied
//	{"name": "hub", "kind": "git", "url": "https://github.com/org/aggregate.git"}       the older spelling
//	{"name": "hub", "kind": "git", "url": "…", "path": "federation"}                    a layout under a subdirectory
//
// The layout in the cache: one bare repository per remote (fetch refspec
// +refs/heads/*:refs/remotes/origin/*), shared by every source on that remote, and per source a
// detached worktree of it at origin/<branch> in <cache>/clone. Branches live only as remote-tracking
// refs and every worktree is detached, so no checked-out branch blocks a fetch; several sources on one
// remote are one fetch.
//
// Where the registries are is found, not configured: the layouts in use are a participant's
// .kton/plankton + .kton/nekton (ADR-016; the old registry/ layout is not read), and an aggregator's
// plankton-data + nekton-data (at the root or under federation/). "path" narrows the search to one
// subdirectory.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/kton-protocol/kton-cockpit/internal/gitrepo"
	nregistry "kton.dev/nekton/registry"
	pregistry "kton.dev/plankton/registry"
)

type gitKind struct{}

type gitBlock struct {
	URL    string `json:"url"`
	Remote string `json:"remote"`
	Branch string `json:"branch"`
	Path   string `json:"path"`
}

func (b gitBlock) remote() string {
	if b.Remote != "" {
		return b.Remote
	}
	return b.URL
}

// layouts are the registry pairs a repository may hold, relative to its root (or to path).
var layouts = [][2]string{
	{".kton/plankton", ".kton/nekton"},
	{"plankton-data", "nekton-data"},
	{"federation/plankton-data", "federation/nekton-data"},
	{"federation/.kton/plankton", "federation/.kton/nekton"},
}

var branchName = regexp.MustCompile(`^[A-Za-z0-9._/-]+$`)

func (gitKind) Validate(s Spec) error {
	var b gitBlock
	if err := s.Decode(&b); err != nil {
		return err
	}
	switch {
	case b.URL != "" && b.Remote != "":
		return fmt.Errorf("kind git: \"url\" and \"remote\" both name the repository: name it once")
	case b.remote() == "":
		return fmt.Errorf("kind git needs \"remote\" (the repository to read)")
	case strings.HasPrefix(b.remote(), "-"):
		return fmt.Errorf("kind git: the remote %q starts with '-'", b.remote())
	case strings.Contains(b.Path, ".."):
		return fmt.Errorf("kind git: \"path\" must stay inside the repository")
	case b.Branch != "" && (!branchName.MatchString(b.Branch) || strings.HasPrefix(b.Branch, "-") || strings.Contains(b.Branch, "..")):
		return fmt.Errorf("kind git: %q is not a branch name", b.Branch)
	}
	return nil
}

// Shared is what the sources of one read or one pull share: where the bare repositories live, and
// which of them were fetched already in this round. The caller (the union's inputs, a pull) puts one
// into the context; without it, a source keeps its bare repository in its own cache.
type Shared struct {
	Dir     string
	mu      sync.Mutex
	fetched map[string]bool
	failed  map[string]error // a fetch that failed: every source on that repository says so, none asks again
}

// The bounds of the calls to a remote. They run under the sources' lock, which every read waits for, so a
// remote that does not answer must not hold it without end, whoever pulls (a listener and serve bound their
// whole pull more tightly: PullTimeout). A first fetch has none: it can be large, and there is nothing to read yet.
var (
	FetchTimeout   = 60 * time.Second // one fetch into a repository that is there
	SetHeadTimeout = 20 * time.Second // asking for the default branch, a few bytes
)

type sharedKey struct{}

// WithShared returns ctx carrying a fresh round over the bare repositories in dir.
func WithShared(ctx context.Context, dir string) context.Context {
	return context.WithValue(ctx, sharedKey{}, &Shared{Dir: dir, fetched: map[string]bool{}, failed: map[string]error{}})
}

func sharedOf(ctx context.Context, cache string) *Shared {
	if s, ok := ctx.Value(sharedKey{}).(*Shared); ok {
		return s
	}
	return &Shared{Dir: filepath.Join(cache, "remotes"), fetched: map[string]bool{}, failed: map[string]error{}}
}

// gitRun runs git; a variable so a test can count what goes to the network.
var gitRun = func(ctx context.Context, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.WaitDelay = 2 * time.Second // a child git started (ssh) that outlives git's kill must not hold the pipes
	if nonInteractive(ctx) {
		cmd.Env = nonInteractiveEnv(os.Environ())
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return string(out), fmt.Errorf("git %s: timed out", gitVerb(args))
		}
		return string(out), fmt.Errorf("git %s: %s", gitVerb(args), strings.TrimSpace(string(out)))
	}
	return strings.TrimSpace(string(out)), nil
}

// gitVerb is the git command args run, past the options before it ("fetch" of --git-dir <dir> fetch …), so an
// error names what failed.
func gitVerb(args []string) string {
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "--git-dir" || a == "-C" || a == "-c":
			i++
		case strings.HasPrefix(a, "-"):
		default:
			return a
		}
	}
	return args[0]
}

// bare makes, once, the bare repository of remote, and fetches it when this round has not and
// either fetch is asked for or it lacks the branch. It returns the repository's directory.
func (s *Shared) bare(ctx context.Context, remote, base, branch string, fetch bool) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	// Keyed by RemoteKey, so sources naming one repository by different transports (https and ssh)
	// share one bare repository, fetched through whichever origin URL cloned it first (kton-review N1 on
	// #420); the bytes are the same repository's either way.
	h := sha256.Sum256([]byte(gitrepo.RemoteKey(remote, base)))
	dir := filepath.Join(s.Dir, hex.EncodeToString(h[:8])+".git")
	g := func(args ...string) (string, error) {
		return gitRun(ctx, append([]string{"--git-dir", dir}, args...)...)
	}
	if _, err := os.Stat(filepath.Join(dir, "HEAD")); err != nil {
		if readOnly(ctx) {
			return "", ErrNeedsWrite
		}
		os.RemoveAll(dir)
		if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
			return "", err
		}
		if _, err := gitRun(ctx, "init", "--quiet", "--bare", "--", dir); err != nil {
			return "", err
		}
		u := remote
		if strings.HasPrefix(gitrepo.RemoteKey(remote, base), "file://") {
			u = gitrepo.RemoteURL(remote, base) // a relative path is the repository's, not the cache's
		}
		if _, err := g("remote", "add", "origin", "--", u); err != nil {
			os.RemoveAll(dir)
			return "", err
		}
		if _, err := g("config", "remote.origin.fetch", "+refs/heads/*:refs/remotes/origin/*"); err != nil {
			os.RemoveAll(dir)
			return "", err
		}
		fetch = true
	}
	if !fetch {
		_, err := g("rev-parse", "--verify", "--quiet", ref(branch))
		fetch = err != nil
	}
	if fetch && !s.fetched[dir] {
		if readOnly(ctx) {
			return "", ErrNeedsWrite
		}
		if err := s.failed[dir]; err != nil {
			return "", err
		}
		if err := fetchBounded(ctx, dir); err != nil {
			s.failed[dir] = err
			return "", err
		}
		// The remote's default branch, for a source naming none. When it is not told, the last one known stays.
		hctx, cancel := context.WithTimeout(NonInteractive(ctx), SetHeadTimeout)
		_, _ = gitRun(hctx, "--git-dir", dir, "remote", "set-head", "origin", "--auto")
		cancel()
		s.fetched[dir] = true
	}
	return dir, nil
}

// fetchBounded fetches the bare repository dir, within FetchTimeout when it was fetched before. A git with a
// limit never prompts: ended at a prompt, it leaves its helper reading the terminal, and the next line typed
// in the shell goes to the remote as the password (kton-review on #1030). So a fetch that failed for another
// reason than the limit runs once more when a person is at a terminal, who may only be missing the prompt;
// then git asks, for as long as they take.
func fetchBounded(ctx context.Context, dir string) error {
	fetch := func(ctx context.Context) error {
		_, err := gitRun(ctx, "--git-dir", dir, "fetch", "--quiet", "--prune", "origin")
		return err
	}
	if have, _ := gitRun(ctx, "--git-dir", dir, "for-each-ref", "--count=1", "refs/remotes/origin"); have == "" {
		return fetch(ctx)
	}
	fctx, cancel := context.WithTimeout(NonInteractive(ctx), FetchTimeout)
	defer cancel()
	err := fetch(fctx)
	switch {
	case err == nil || ctx.Err() != nil:
		return err
	case fctx.Err() != nil:
		return fmt.Errorf("%w after %s; run by hand it has no limit: git --git-dir %s fetch origin", err, FetchTimeout, dir)
	case nonInteractive(ctx) || !atTerminal():
		return err
	}
	return fetch(ctx)
}

// atTerminal: this process has a terminal git could ask a person at. A window's cockpit has none. A variable
// so a test can say so.
var atTerminal = func() bool {
	name := "/dev/tty"
	if runtime.GOOS == "windows" {
		name = "CONIN$"
	}
	f, err := os.OpenFile(name, os.O_RDWR, 0)
	if err != nil {
		return false
	}
	f.Close()
	return true
}

func ref(branch string) string {
	if branch == "" {
		return "refs/remotes/origin/HEAD"
	}
	return "refs/remotes/origin/" + branch
}

// tree brings the source's worktree to origin/<branch> of its bare repository (when move, or when it
// is not a worktree of that repository yet) and returns the commit it is at.
func tree(ctx context.Context, bareDir, branch, clone string, move bool) (string, error) {
	want, err := gitRun(ctx, "--git-dir", bareDir, "rev-parse", "--verify", "--quiet", ref(branch)+"^{commit}")
	if err != nil {
		if branch == "" {
			return "", fmt.Errorf("the remote has no default branch; name one with \"branch\"")
		}
		return "", fmt.Errorf("the remote has no branch %s", branch)
	}
	common, cerr := gitRun(ctx, "-C", clone, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if cerr != nil || !gitrepo.SamePath(common, bareDir) {
		if err := ctx.Err(); err != nil {
			// A read whose context ended (a listener's pass cut off by its deadline) learnt nothing about the
			// clone. Removing it would lose the cache's numbering (.seq): the next read numbers the source
			// under a new epoch, and a follower from a cursor (ask feed, the listener) reads all of it again as
			// renumbered, and the listener runs none of it.
			return "", fmt.Errorf("git rev-parse: %w", err)
		}
		if readOnly(ctx) {
			return "", ErrNeedsWrite
		}
		// No worktree here, or a clone of the older layout or of another remote: it is not this source.
		os.RemoveAll(clone)
		_, _ = gitRun(ctx, "--git-dir", bareDir, "worktree", "prune")
		if _, err := gitRun(ctx, "--git-dir", bareDir, "worktree", "add", "--quiet", "--force", "--detach", clone, want); err != nil {
			return "", err
		}
		return want, nil
	}
	if move {
		if _, err := gitRun(ctx, "-C", clone, "checkout", "--quiet", "--force", "--detach", want); err != nil {
			return "", err
		}
	}
	return gitRun(ctx, "-C", clone, "rev-parse", "HEAD")
}

// open makes the source readable at <cache>/clone: fetched when move (a pull), else as last read.
func open(ctx context.Context, s Spec, base, cache string, move bool) (gitBlock, error) {
	var b gitBlock
	if err := s.Decode(&b); err != nil {
		return b, err
	}
	bareDir, err := sharedOf(ctx, cache).bare(ctx, b.remote(), base, b.Branch, move)
	if err != nil {
		return b, err
	}
	clone := filepath.Join(cache, "clone")
	before, _ := Head(ctx, cache)
	now, err := tree(ctx, bareDir, b.Branch, clone, move)
	if err != nil {
		return b, err
	}
	return b, number(ctx, filepath.Join(clone, filepath.FromSlash(b.Path)), before != now)
}

// number gives the checkout's stores their numbering (.seq) where the commit moved or a store has none: a
// store's numbering is its writer's local state and is not committed (kton 15.12.), so a reader that follows
// a source from a cursor (ask feed, the listener) needs one of its own that keeps every position it handed
// out. The kernel's writing open numbers what a store holds and appends what is new. The checkout is this
// cache's own, detached and never shared; .seq is all it writes there. A store not there is left alone.
func number(ctx context.Context, root string, moved bool) error {
	for _, l := range layouts {
		for i, d := range []string{filepath.Join(root, l[0]), filepath.Join(root, l[1])} {
			if _, err := os.Stat(filepath.Join(d, "objects")); err != nil {
				continue
			}
			if _, err := os.Stat(filepath.Join(d, ".seq")); err == nil && !moved {
				continue
			}
			if readOnly(ctx) {
				return ErrNeedsWrite
			}
			var err error
			if i == 0 {
				_, err = pregistry.Open(d)
			} else {
				_, err = nregistry.Open(d)
			}
			if err != nil {
				return fmt.Errorf("numbering %s: %w", d, err)
			}
		}
	}
	return nil
}

type readOnlyKey struct{}

// readOnly: the fetch under ctx is FetchRead's, which writes nothing and answers ErrNeedsWrite where it would.
func readOnly(ctx context.Context) bool {
	v, _ := ctx.Value(readOnlyKey{}).(bool)
	return v
}

// FetchRead is Fetch over a cache that holds the source already: the bare repository with the branch, the
// worktree of it, the stores numbered. It runs only git's reads (rev-parse) and answers ErrNeedsWrite where Fetch
// would init, fetch, add the worktree or number a store, so the same Fetch is then made under the exclusive lock.
// What a read sees is what Fetch would show: Fetch does not move a clone either (a pull does).
func (k gitKind) FetchRead(ctx context.Context, s Spec, base, cache string) ([]Registry, error) {
	return k.Fetch(context.WithValue(ctx, readOnlyKey{}, true), s, base, cache)
}

func (gitKind) Fetch(ctx context.Context, s Spec, base, cache string) ([]Registry, error) {
	b, err := open(ctx, s, base, cache, false)
	if err != nil {
		return nil, err
	}
	root := filepath.Join(cache, "clone", filepath.FromSlash(b.Path))
	var out []Registry
	for _, l := range layouts {
		p, n := filepath.Join(root, l[0]), filepath.Join(root, l[1])
		_, pe := os.Stat(p)
		_, ne := os.Stat(n)
		if pe == nil || ne == nil {
			out = append(out, Registry{PlanktonDir: p, NektonDir: n})
		}
	}
	if len(out) == 0 {
		where := b.remote()
		if b.Branch != "" {
			where += " (branch " + b.Branch + ")"
		}
		return nil, fmt.Errorf("%s holds no registry (looked for %s)", where, layoutNames())
	}
	return out, nil
}

// Head is the commit a source's checkout is at, "" when it has none yet.
func Head(ctx context.Context, cache string) (string, error) {
	out, err := exec.CommandContext(ctx, "git", "-C", filepath.Join(cache, "clone"), "rev-parse", "HEAD").Output()
	if err != nil {
		return "", nil
	}
	return strings.TrimSpace(string(out)), nil
}

func layoutNames() string {
	var n []string
	for _, l := range layouts {
		n = append(n, l[0]+" + "+l[1])
	}
	return strings.Join(n, ", ")
}

// Checkout is the source's checkout, made or refreshed, at its branch's current head.
func (k gitKind) Checkout(ctx context.Context, s Spec, base, cache string) (string, string, error) {
	var b gitBlock
	if err := s.Decode(&b); err != nil {
		return "", "", err
	}
	_, now, err := k.Pull(ctx, s, base, cache)
	if err != nil {
		return "", "", err
	}
	return filepath.Join(cache, "clone", filepath.FromSlash(b.Path)), now, nil
}

// Tree is the source's checkout as it is, not refreshed: "" while there is none yet.
func (gitKind) Tree(s Spec, _, cache string) (string, error) {
	var b gitBlock
	if err := s.Decode(&b); err != nil {
		return "", err
	}
	clone := filepath.Join(cache, "clone")
	if _, err := os.Stat(filepath.Join(clone, ".git")); err != nil {
		return "", nil
	}
	return filepath.Join(clone, filepath.FromSlash(b.Path)), nil
}

// Pull fetches the source's remote (once per round, however many sources share it) and moves the
// source's checkout to its branch's head.
func (gitKind) Pull(ctx context.Context, s Spec, base, cache string) (was, now string, err error) {
	was, _ = Head(ctx, cache)
	if _, err := open(ctx, s, base, cache, true); err != nil {
		return "", "", err
	}
	now, err = Head(ctx, cache)
	return was, now, err
}

func init() { Register("git", gitKind{}) }

type nonInteractiveKey struct{}

// NonInteractive marks ctx so the git a source runs under it never asks anyone: no password prompt
// (GIT_TERMINAL_PROMPT=0), and ssh in batch mode, so a remote that wants a password or a host key answer
// fails at once instead of waiting on a terminal nobody watches (a listener in tmux; kton-review F1 on #447).
// A person's own federation pull is left interactive.
func NonInteractive(ctx context.Context) context.Context {
	return context.WithValue(ctx, nonInteractiveKey{}, true)
}

func nonInteractive(ctx context.Context) bool {
	v, _ := ctx.Value(nonInteractiveKey{}).(bool)
	return v
}

// nonInteractiveEnv is env with git's prompts off, and ssh in batch mode when nobody chose an ssh command: one
// already set, in the environment or as git's core.sshCommand (a deploy key: ssh -i …), is kept as it is, since
// git prefers GIT_SSH_COMMAND over core.sshCommand and would drop it (kton-review F2 on #447). The 20 s bound
// still ends a stall of such a command. An address of the host that does not answer is left after 8 s, so the next
// one is tried within that bound.
func nonInteractiveEnv(env []string) []string {
	out := append([]string{}, env...)
	out = append(out, "GIT_TERMINAL_PROMPT=0")
	if os.Getenv("GIT_SSH_COMMAND") == "" && os.Getenv("GIT_SSH") == "" && !sshCommandConfigured() {
		out = append(out, "GIT_SSH_COMMAND=ssh -o BatchMode=yes -o ConnectTimeout=8")
	}
	return out
}

// sshCommandConfigured: git's own configuration (global or system, or the repository the process runs in)
// names an ssh command.
func sshCommandConfigured() bool {
	out, err := exec.Command("git", "config", "--get", "core.sshCommand").Output()
	return err == nil && strings.TrimSpace(string(out)) != ""
}
