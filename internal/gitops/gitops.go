// Package gitops wraps the git plumbing the cockpit performs on the caller's behalf: committing and
// pushing, and building the commit-pinned raw.githubusercontent.com permalinks every foton needs
// so peers can fetch and re-hash its bytes. It shells out to the git binary only — no
// reimplemented git logic.
package gitops

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/kton-protocol/kton-cockpit/internal/flock"
)

// literalPathspecs makes git read every path as the path it is. Without it a path given after
// `--` still has pathspec magic: ':(top).kton/local' or ':/.kton/local/identity.json' name the
// checkout's own identity, which the cockpit never shares (SPEC §5.6, kton-review L1 on #143).
func literalPathspecs() []string { return append(os.Environ(), "GIT_LITERAL_PATHSPECS=1") }

func run(ctx context.Context, dir, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.WaitDelay = waitDelay
	cmd.Env = literalPathspecs()
	out, err := cmd.CombinedOutput()
	if err != nil {
		return string(out), fmt.Errorf("%s %s: %w\n%s", name, strings.Join(args, " "), err, out)
	}
	return string(out), nil
}

// runRedacted behaves like run, but scrubs every given secret from both the command line and the
// command's output before it can appear in a returned error — used for git push, whose auth
// header must never leak into an error message that becomes visible to the caller or a log file.
//
// Takes secrets, plural: an independent cold-session security review found that push() passing
// only the raw token here left the actual leak vector completely unredacted. The credential never
// appears in argv as the raw token — it's embedded in a base64-encoded HTTP header
// ("AUTHORIZATION: basic <base64(x-access-token:<token>)>"), and base64 encoding does not
// preserve substrings, so a redact pass matching only the raw token string never matches anything
// in that argv element. Confirmed live: a failed push with GITHUB_TOKEN set returned the fully
// intact, trivially-decodable base64 blob straight into the MCP tool result. push() now passes
// both the raw token AND the constructed header string here, so either form is scrubbed.
func runRedacted(ctx context.Context, dir, name string, args []string, secrets ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.Env = literalPathspecs()
	cmd.WaitDelay = waitDelay
	out, err := cmd.CombinedOutput()
	if err != nil {
		safeArgs := redactSlice(args, secrets...)
		outStr := string(out)
		for _, s := range secrets {
			if s != "" {
				outStr = strings.ReplaceAll(outStr, s, "[REDACTED]")
			}
		}
		return outStr, fmt.Errorf("%s %s: %w\n%s", name, strings.Join(safeArgs, " "), err, outStr)
	}
	return string(out), nil
}

func redactSlice(args []string, secrets ...string) []string {
	out := make([]string, len(args))
	copy(out, args)
	for _, secret := range secrets {
		if secret == "" {
			continue
		}
		for i, a := range out {
			out[i] = strings.ReplaceAll(a, secret, "[REDACTED]")
		}
	}
	return out
}

// CommitAndPush stages exactly the given repo-relative paths, commits with message, and pushes.
// It is a no-op (not an error) if there is nothing staged to commit — repeated publishes of
// already-committed bytes should not fail.
//
// Git is what CommitAndPush needs to know about a repository: where it is, whether to commit and
// push at all, and whose commits these are. It used to take the whole configuration, which tied git
// to the cockpit's config package; the git backend (backend/github) now hands over just this.
type Git struct {
	Root         string
	Commit, Push bool
	SessionID    string
	// GitHubToken sends GITHUB_TOKEN or GH_TOKEN with the push (see push). Only the GitHub host sets
	// it, for a GitHub remote: any other remote authenticates with git's own setup, and a GitHub token
	// is not sent to it (ADR-027).
	GitHubToken bool
	// Note, when set, is told the one line a write says when it brought the registry files up to date
	// (registryfiles.go); the backend hands it on to whoever prints.
	Note func(string)
}

// When this repo has turned commits off, it returns an empty sha and does nothing. That is not a
// failure: the record is still signed and registered, it simply gets no locators, because the sha
// a permalink would pin does not exist. Returning HEAD instead would be worse than returning
// nothing — a locator pinned to a commit that does not contain the bytes is a URL that resolves to
// the wrong thing or to nothing, which is exactly the failure locators exist to prevent.
func CommitAndPush(ctx context.Context, cfg Git, paths []string, message string) (sha string, err error) {
	if !cfg.Commit {
		return "", nil
	}
	// Several say or publish processes on one working tree take turns here: git allows one writer
	// of the index at a time, and a second one fails on index.lock while the first commits. The
	// lock covers add, commit and push, so each call commits what it wrote exactly once.
	unlock, err := LockRepo(cfg.Root)
	if err != nil {
		return "", err
	}
	defer unlock()
	return commitAndPush(ctx, cfg, paths, message)
}

func commitAndPush(ctx context.Context, cfg Git, paths []string, message string) (sha string, err error) {
	// An older repository is brought up to date with this write: the local-only files leave the index and
	// the ignore and union lines go with the commit (registryfiles.go).
	tidy, err := tidyRegistry(ctx, cfg.Root)
	if err != nil {
		return "", err
	}
	paths = append(slices.Clone(paths), tidy.commit...)
	// The "--" separator is load-bearing, not cosmetic: without it, a path that happens to start
	// with "-" (e.g. "-f") is parsed by git as a FLAG, not a literal path — "git add -f ." force-
	// adds every gitignored file in the repo, keys included, without the string "keys/..." ever
	// appearing in the request. cockpit/publish.go's validatePublishPath also rejects
	// leading-dash paths as defense in depth, but this is the actual, root-cause fix: with "--",
	// everything after it is unconditionally a pathspec, regardless of what it starts with.
	args := append([]string{"add", "--"}, paths...)
	if _, err := runWaiting(ctx, cfg.Root, args...); err != nil {
		return "", err
	}

	// Only this write's paths count, here and in the commit below: a commit without a pathspec takes
	// whatever else is staged, such as a failed write's leftovers (kton-review S1 on #163). The commit
	// names exactly the files staged under these paths: a path that matched nothing (an empty registry)
	// would make git refuse the whole pathspec. --no-renames lists a staged rename as its deletion and
	// its addition, so both are committed (kton-review T1).
	files, err := stagedFiles(ctx, cfg.Root, paths)
	if err != nil {
		return "", err
	}
	// A file taken out of the index is committed as removed, never named to git commit, which would take
	// it from the working tree again.
	files = slices.DeleteFunc(files, func(f string) bool { return slices.Contains(tidy.untracked, f) })
	if note := tidy.note(); note != "" && cfg.Note != nil {
		cfg.Note(note)
	}
	if len(files) == 0 && len(tidy.untracked) == 0 {
		// A repository that does not share never pushes, here or below: a stranded commit is
		// exactly what persist.share false asks for.
		if !cfg.Push {
			return CurrentSHA(ctx, cfg)
		}
		// Nothing NEW staged this call — but HEAD may already be ahead of origin from a PRIOR
		// call whose commit succeeded and whose push then failed (network blip, auth hiccup): a
		// naive early return here, without ever attempting a push, would leave that commit
		// stranded locally forever, since every subsequent publish of the same already-committed
		// bytes takes this exact "nothing staged" branch too.
		//
		// Only push if HEAD is actually ahead of (or has diverged from) the upstream tracking
		// ref — an independent cold-session review pointed out that pushing unconditionally here
		// turns every republish of already-in-sync content into a real network round-trip, where
		// it used to be a pure local no-op; in a flaky/offline sandboxed connector runtime (the
		// kind this project's own push() already accounts for) that can hang or fail on network
		// trouble the call never needed to risk. localAheadOfUpstream errs toward pushing (returns
		// true) whenever it can't cleanly determine "definitely already in sync" — e.g. no
		// upstream tracking ref configured yet — so this never trades away the stranded-commit fix
		// above; it only skips the network call in the unambiguous already-synced case.
		ahead, aerr := localAheadOfUpstream(ctx, cfg)
		if aerr != nil {
			return "", aerr
		}
		if ahead {
			if err := push(ctx, cfg); err != nil {
				sha, serr := CurrentSHA(ctx, cfg)
				return sha, errOrPushFailed(sha, err, serr)
			}
		}
		return CurrentSHA(ctx, cfg)
	}

	// The commit identity is passed via -c, not written to any git config file: it must not
	// depend on the ambient environment already having user.name/user.email set (it often
	// doesn't, e.g. a fresh agent sandbox), and -c sidesteps a real failure mode seen in
	// practice where writing to .git/config directly hit "Device or resource busy" inside that
	// sandbox. Derived from the session identity already in config — not a new config field.
	commit := func() error {
		if len(tidy.untracked) > 0 {
			return commitIndexPaths(ctx, cfg, append(slices.Clone(files), tidy.untracked...), message)
		}
		commitArgs := append(append(commitIdentityArgs(cfg), "commit", "-m", message, "--"), files...)
		_, err := runWaiting(ctx, cfg.Root, commitArgs...)
		return err
	}
	if err := commit(); err != nil {
		// A failed commit leaves nothing of this write staged, so no later write commits it.
		_, _ = run(ctx, cfg.Root, "git", append([]string{"reset", "-q", "--"}, files...)...)
		return "", err
	}
	if cfg.Push {
		if err := push(ctx, cfg); err != nil {
			sha, serr := CurrentSHA(ctx, cfg)
			return sha, errOrPushFailed(sha, err, serr)
		}
	}
	return CurrentSHA(ctx, cfg)
}

// stagedFiles lists the files staged under paths, less the kernel stores' own lock and temporary
// files, which it takes out of the index again. A store creates and removes those (.objects.lock,
// .tmp-…) while another writer adds the registry directory, so git add can stage one that is gone a
// moment later. Committed, it would be a lock file in the shared history; named in a commit after it
// vanished, it fails the commit with nothing to commit — what a say met when another process had
// already committed its claim and a lock file was all that was left staged under its paths.
// A path the caller named itself is never taken out: only what git add found in a directory is.
//
// git runs with literal pathspecs (see literalPathspecs), so they are not excluded with pathspec
// magic in git add; they are dropped from what it staged, under the same lock.
func stagedFiles(ctx context.Context, root string, paths []string) ([]string, error) {
	staged, err := run(ctx, root, "git", append([]string{"diff", "--cached", "--name-only", "--no-renames", "-z", "--"}, paths...)...)
	if err != nil {
		return nil, err
	}
	named := map[string]bool{}
	for _, p := range paths {
		named[filepath.ToSlash(filepath.Clean(p))] = true
	}
	var files, transient []string
	for _, f := range strings.FieldsFunc(staged, func(r rune) bool { return r == 0 }) {
		if kernelTransient(f) && !named[f] {
			transient = append(transient, f)
			continue
		}
		files = append(files, f)
	}
	if len(transient) > 0 {
		if _, err := runWaiting(ctx, root, append([]string{"reset", "-q", "--"}, transient...)...); err != nil {
			return nil, err
		}
	}
	return files, nil
}

// kernelTransient reports a file the plankton and nekton stores keep only while they write: their
// lock files (.objects.lock, .material.lock, .peers.lock, .seq.lock, .obj-<key>.lock), the temporary
// files of an atomic write (.tmp-<name>-<random>) and the numbering's (.seq.tmp).
func kernelTransient(file string) bool {
	b := path.Base(file)
	return strings.HasPrefix(b, ".") && (strings.HasSuffix(b, ".lock") || strings.HasSuffix(b, ".tmp")) ||
		strings.HasPrefix(b, ".tmp-")
}

// PushFailed says that everything local succeeded and only the push did not.
//
// It exists because the two were indistinguishable, and the difference is the whole record. A
// teammate pushing first rejects your push; the commit it would have carried is already made and
// its sha is real, so the permalinks built from it are correct and will resolve the moment somebody
// pushes. Treating that as a failed publish threw away a signed record and, when the cockpit had
// just spent two minutes running the command in a container, the run as well.
//
// Found by a first-time user: twelve of twenty-eight publishes in one afternoon, three people in
// one repository. Each one committed the artifacts, wrote no foton, and said only that git had
// failed.
type PushFailed struct {
	SHA string
	Err error
}

func (e *PushFailed) Error() string {
	return fmt.Sprintf("committed as %s, but the push was rejected: %v", shortSHA(e.SHA), e.Err)
}

func (e *PushFailed) Unwrap() error { return e.Err }

// errOrPushFailed reports a rejected push as PushFailed when the commit it belongs to can still be
// named, and as a plain error when it cannot — a sha this could not read is a state worth failing on.
func errOrPushFailed(sha string, pushErr, shaErr error) error {
	if shaErr != nil || sha == "" {
		return pushErr
	}
	return &PushFailed{SHA: sha, Err: pushErr}
}

func shortSHA(s string) string {
	if len(s) > 8 {
		return s[:8]
	}
	return s
}

// commitIdentityArgs returns the `-c user.name=... -c user.email=...` flags for this cockpit's
// own commits, derived from the configured session identity so every participant's commits are
// attributable without requiring git to be pre-configured in the environment.
func commitIdentityArgs(cfg Git) []string { return IdentityArgs(cfg.SessionID) }

// IdentityArgs are those flags for a session: what a backend passes to any git command that makes
// a commit (a merge too), so none depends on git being configured where the cockpit runs.
func IdentityArgs(session string) []string {
	return []string{
		"-c", fmt.Sprintf("user.name=cockpit (%s)", session),
		"-c", fmt.Sprintf("user.email=%s@cockpit.local", session),
	}
}

// push runs git push, explicitly targeting "origin HEAD" rather than a bare `git push`: a bare
// push relies on ambient state this cockpit never controls or verifies — an already-configured
// upstream tracking branch, and whatever the environment's push.default happens to be (`simple`,
// `matching`, `nothing`, ...). A fresh clone with no tracking branch set makes a bare push fail
// outright ("no upstream branch"); a `matching` config could push OTHER local branches the cockpit
// never touched. "origin HEAD" pushes exactly the currently checked-out commit to the
// same-named branch on origin, unconditionally, regardless of local tracking/push.default state —
// and is a documented no-op ("Everything up-to-date") when there's nothing new to send, so it's
// also safe to call speculatively (see the "nothing staged" branch above).
//
// With cfg.GitHubToken (a GitHub remote, ADR-027), and if GITHUB_TOKEN or GH_TOKEN is set in the
// cockpit's own process environment, it authenticates
// with that token via an HTTP auth header passed through -c — never by rewriting the remote URL
// (which would persist the token into .git/config) and never logged unredacted on failure. This
// is opt-in and additive: with neither variable set, push behaves exactly as before, relying on
// whatever git credential setup already exists in the environment (a normal terminal with `gh
// auth login` already configured, for instance). It exists because a sandboxed MCP client runtime
// (an agent host's local-command connector) does not necessarily inherit that ambient credential
// setup, so git push there fails with no way to authenticate unless told to explicitly.
func push(ctx context.Context, cfg Git) error {
	// A push goes to the network: it is bounded on its own, so a write that runs on after its caller
	// cancelled (a stored claim is committed whatever the caller does) cannot hang on a remote that never
	// answers. The commit before it is local and not bounded here.
	ctx, cancel := context.WithTimeout(ctx, pushWait)
	defer cancel()
	_, err := remoteGit(ctx, cfg, "push", "origin", "HEAD")
	return err
}

// remoteGit runs a git command that talks to the remote, with the GitHub token's auth header when cfg
// asks for it and a token is set (see push), and scrubs the token from any error.
func remoteGit(ctx context.Context, cfg Git, args ...string) (string, error) {
	token := ""
	if cfg.GitHubToken {
		token = os.Getenv("GITHUB_TOKEN")
		if token == "" {
			token = os.Getenv("GH_TOKEN")
		}
	}
	if token == "" {
		return runEnv(ctx, cfg.Root, remoteEnv(ctx, cfg.Root), args...)
	}
	header := "AUTHORIZATION: basic " + base64.StdEncoding.EncodeToString([]byte("x-access-token:"+token))
	// Both the raw token and the constructed header are passed to runRedacted: the header (which
	// actually appears in argv) is the real leak vector since it's base64, not the raw token
	// substring — see runRedacted's doc comment. The raw token is included too as defense in
	// depth in case it ever surfaces some other way.
	return runRedacted(ctx, cfg.Root, "git", append([]string{"-c", "http.extraheader=" + header}, args...), token, header)
}

// connectWait is how long ssh tries one address of the remote's host, in seconds. Without it Linux gives up on an
// address that does not answer after about 127 s, later than pushWait, so a push was killed before ssh tried the
// host's next address. It bounds the connecting only, not the transfer.
const connectWait = "10"

// remoteEnv is the environment of a git that talks to the remote: ssh with connectWait, unless somebody chose an ssh
// command, in the environment or as git's core.sshCommand (git prefers GIT_SSH_COMMAND and would drop that one).
func remoteEnv(ctx context.Context, root string) []string {
	env := literalPathspecs()
	if os.Getenv("GIT_SSH_COMMAND") != "" || os.Getenv("GIT_SSH") != "" {
		return env
	}
	if own, err := run(ctx, root, "git", "config", "--get", "core.sshCommand"); err == nil && strings.TrimSpace(own) != "" {
		return env
	}
	return append(env, "GIT_SSH_COMMAND=ssh -o ConnectTimeout="+connectWait)
}

// RemoteBranchHeads reads the branch's head at every URL a push to origin goes to (ADR-029): one entry per
// URL, "" where the branch does not exist. It reads, it writes nothing; it is bounded as a push is.
func RemoteBranchHeads(ctx context.Context, cfg Git, branch string) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, pushWait)
	defer cancel()
	urls, err := run(ctx, cfg.Root, "git", "remote", "get-url", "--push", "--all", "origin")
	if err != nil {
		return nil, err
	}
	var heads []string
	for _, u := range strings.Split(strings.TrimSpace(urls), "\n") {
		out, err := remoteGit(ctx, cfg, "ls-remote", "--", u, "refs/heads/"+branch)
		if err != nil {
			return nil, err
		}
		head := ""
		for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
			if sha, ref, ok := strings.Cut(line, "\t"); ok && ref == "refs/heads/"+branch {
				head = sha
			}
		}
		heads = append(heads, head)
	}
	return heads, nil
}

// ErrLeaseStale is a push of PushCommit that the lease stopped: the remote branch was not at since.
var ErrLeaseStale = errors.New("the remote branch is no longer at the commit the push was leased on")

// beforeLeasedPush runs between a caller's read of the remote and PushCommit's push; a test moves the remote
// there, to show that the lease, not only the read, stops a push onto a head someone else pushed.
var beforeLeasedPush = func() {}

// SetBeforeLeasedPushForTest sets what runs right before PushCommit's push and returns what puts it back.
func SetBeforeLeasedPushForTest(f func()) func() {
	was := beforeLeasedPush
	beforeLeasedPush = f
	return func() { beforeLeasedPush = was }
}

// PushCommit pushes exactly commit to origin's branch, leased on since (ADR-029): git moves the remote branch
// only while it is at since, so a head someone else pushed meanwhile is never overwritten. A push the lease
// stops is ErrLeaseStale; any other refusal of the remote is the error git gave. The caller has checked that
// the push is a fast-forward (since is an ancestor of commit).
func PushCommit(ctx context.Context, cfg Git, branch, since, commit string) error {
	ctx, cancel := context.WithTimeout(ctx, pushWait)
	defer cancel()
	beforeLeasedPush()
	ref := "refs/heads/" + branch
	out, err := remoteGit(ctx, cfg, "push", "--porcelain", "--force-with-lease="+ref+":"+since, "origin", commit+":"+ref)
	if err != nil && strings.Contains(out, "stale info") {
		return fmt.Errorf("%w: %s", ErrLeaseStale, strings.TrimSpace(out))
	}
	return err
}

// CurrentSHA returns the repo's current HEAD commit sha.
func CurrentSHA(ctx context.Context, cfg Git) (string, error) {
	out, err := run(ctx, cfg.Root, "git", "rev-parse", "HEAD")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out), nil
}

// localAheadOfUpstream reports whether HEAD differs from the upstream tracking ref (ahead,
// behind, or diverged) — a purely local comparison against the last-known remote-tracking ref
// (`@{u}`), no network call. Returns true — "assume a push is needed" — whenever that comparison
// can't be made cleanly, e.g. no upstream tracking ref is configured yet (a fresh clone before
// its first push): this is only ever used to decide whether to SKIP a push, so erring toward true
// on ambiguity never reintroduces the stranded-commit bug CommitAndPush's "nothing staged" branch
// exists to fix — it only skips the network round-trip in the unambiguous already-synced case.
func localAheadOfUpstream(ctx context.Context, cfg Git) (bool, error) {
	head, err := CurrentSHA(ctx, cfg)
	if err != nil {
		return false, err
	}
	upstream, err := run(ctx, cfg.Root, "git", "rev-parse", "@{u}")
	if err != nil {
		return true, nil
	}
	return head != strings.TrimSpace(upstream), nil
}

// PermalinkBase builds the commit-pinned raw.githubusercontent.com base URL for a repository at
// the given sha.
func PermalinkBase(owner, name, sha string) string {
	return fmt.Sprintf("https://raw.githubusercontent.com/%s/%s/%s", owner, name, sha)
}

// repoLocks serialises the callers in this process; LockRepo's file lock, those of other processes.
var (
	repoLocksMu sync.Mutex
	repoLocks   = map[string]*sync.Mutex{}
)

// LockRepo takes the lock for writing root's git index: every cockpit write to the store holds it
// (commits here, the merge of cockpit sync). The lock file is .kton/local/git.lock, this checkout's
// own and never shared, so processes with different temp directories take the same one (kton-review
// X1 on #183).
func LockRepo(root string) (func(), error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		abs = real
	}
	repoLocksMu.Lock()
	mu, ok := repoLocks[abs]
	if !ok {
		mu = &sync.Mutex{}
		repoLocks[abs] = mu
	}
	repoLocksMu.Unlock()
	mu.Lock()
	unlock, err := flock.Lock(flock.InCheckout(abs, "git"))
	if err != nil {
		mu.Unlock()
		return nil, fmt.Errorf("locking %s for a commit: %w", root, err)
	}
	return func() { unlock(); mu.Unlock() }, nil
}

// runWaiting runs a git command that writes the index, waiting out a lock held by a git outside
// the cockpit (a person's git, an editor) for up to lockWait instead of failing on it. It also tries
// again when a file vanished under git add: the kernel stores create and remove their own lock and
// temporary files (.objects.lock, .tmp-…) while another writer adds the registry directory.
func runWaiting(ctx context.Context, dir string, args ...string) (string, error) {
	deadline := time.Now().Add(lockWait)
	for wait := 50 * time.Millisecond; ; wait = min(2*wait, time.Second) {
		out, err := run(ctx, dir, "git", args...)
		if err != nil && heldLock(out) && time.Now().After(deadline) {
			return out, fmt.Errorf("%w (waited %s): %v", ErrBusy, lockWait, err)
		}
		if err == nil || !(heldLock(out) || vanished(out)) || time.Now().After(deadline) {
			return out, err
		}
		select {
		case <-ctx.Done():
			return out, err
		case <-time.After(wait):
		}
	}
}

// pushWait bounds one git push. Four times lockWait: a push carries a commit's objects (a claim's kept
// files among them) where a lock wait only waits, and it is the index client's bound (2 minutes) too. A push
// cut off at it is a push that failed: the commit stays, and the next write pushes it. A variable so a test
// can shorten it.
var pushWait = 4 * lockWait

// waitDelay is how long a git killed by its context may keep its output open: a child it started (ssh
// for a push) that outlives the kill must not hold the call, as cockpit/source's git calls do.
const waitDelay = 2 * time.Second

// lockWait is how long a write waits for another git to let go of the repository's lock. A
// variable so a test can shorten it.
var lockWait = 30 * time.Second

// ErrBusy is a write that gave up because another git still held the repository's lock after
// lockWait: the repository is busy, not broken, and the same write can be tried again (refusal code
// store.busy, SPEC §12.1).
var ErrBusy = errors.New("the repository is busy: another git holds its index lock")

// heldLock reports git saying another process holds one of its lock files.
func heldLock(out string) bool {
	return strings.Contains(out, ".lock': File exists") || strings.Contains(out, "Unable to create") && strings.Contains(out, ".lock")
}

// vanished reports git saying a file it was adding disappeared between listing and reading it.
func vanished(out string) bool {
	return strings.Contains(out, "No such file or directory") &&
		(strings.Contains(out, "unable to stat") || strings.Contains(out, "unable to index") || strings.Contains(out, "open("))
}

// SetLockWaitForTest shortens the lock wait for a test and returns what puts it back.
func SetLockWaitForTest(d time.Duration) func() {
	was := lockWait
	lockWait = d
	return func() { lockWait = was }
}
