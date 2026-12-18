// Package backend is the cockpit's extension API (ADR-008): what a backend implements so the three
// verbs can work against a kind of repository the cockpit itself does not know.
//
// A backend answers where and how: whether this is the repository its configuration belongs to,
// how written records become durable, and where their bytes can be fetched again. It never answers
// whether to believe a record. Verification against trust tiers stays in the cockpit, and a backend
// adds no verb (SPEC §13).
//
// The reference implementation ships with the cockpit: backend/github (git with a GitHub remote)
// and backend/local (a plain directory, ADR-004). An extension lives in its own module, registers
// itself from an init function, and is linked into a binary of its own. Go links statically, so
// that binary is the composition.
//
// Everything here uses only public types, so a module outside this repository can implement it.
package backend

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"sync"
)

// Repo is a repository's configuration as a backend sees it.
type Repo struct {
	// Mode is repo.mode from cockpit.config.json; empty means "git".
	Mode string
	// Block is the whole `repo` object, so a backend reads the fields it defines itself.
	Block json.RawMessage
	// Dir is where cockpit.config.json was found. Once Bind succeeded, it is the repository.
	Dir string
	// Commit and Share are what the configuration asks for (persist.commit, persist.share): make
	// durable, and share with the place others read. A backend that has no such notion
	// ignores them.
	Commit, Share bool
	// SessionID is the configured session identity, for backends that attribute their own writes.
	SessionID string
}

// Decode reads the repo block into v.
func (r Repo) Decode(v any) error {
	if len(r.Block) == 0 {
		return nil
	}
	return json.Unmarshal(r.Block, v)
}

// Revision is what Persist made durable.
type Revision struct {
	// ID names the revision in the backend's own terms: a commit sha, a check-in id. Empty means
	// nothing was persisted, and then there is nothing to locate either.
	ID string
	// Rejected means the write happened locally but did not reach the shared place: a rejected
	// push, a conflicting check-in. It is not a failure of the record, which is signed and kept,
	// but the caller must be told.
	Rejected bool
	// Reason says why it was rejected, in the backend's words.
	Reason string
	// Per holds a revision per path, for backends that version each file on its own.
	Per map[string]string
	// Notes are lines a person should read once about what the backend did beside the write (git: the
	// registry files brought up to date for merging). The command line prints them on stderr.
	Notes []string
}

// Binder answers "is this the repository the configuration belongs to".
type Binder interface {
	// Root names the repository that contains dir, in this backend's terms (git: the working tree's
	// top level). The configuration is looked for in dir and, one step only, in the root a backend
	// names here — never in an arbitrary parent (SPEC §5.1). A backend that has no notion of a
	// containing repository returns an error.
	Root(ctx context.Context, dir string) (string, error)
	// Private lists the repository-relative paths the backend keeps for itself (git: ".git"). The
	// cockpit never publishes them, never lets a configured directory lie in them, and hides them
	// from an executed command.
	Private() []string
	// Validate checks the repo block alone, before anything touches the outside world.
	Validate(r Repo) error
	// Bind is the anti-wrong-folder guard (SPEC §5). It must compare the configuration against a
	// second source the configuration did not write, and refuse on any mismatch. It is called on
	// every verb, and nothing may be cached across calls.
	Bind(ctx context.Context, r Repo) error
}

// Persister makes written records durable.
type Persister interface {
	// Persist makes the given repository-relative paths durable and names the revision.
	Persist(ctx context.Context, r Repo, paths []string, message string) (Revision, error)
}

// Locator says where a written path's bytes can be fetched again.
type Locator interface {
	// Locate gives the URI from which a path's bytes in a revision can be fetched, if there is one.
	// A locator is carried, not covered: it never changes a record's identity (kton §6.1).
	Locate(r Repo, rev Revision, path string) (uri string, ok bool)
}

// The parts below are optional: a backend implements them where its store has the notion, and a
// caller that finds one missing says so instead of falling back to some other backend's way.

// Syncer follows a shared place: what the repository's current revision is, and exchanging what
// was made durable there and here since.
type Syncer interface {
	// Head is the current revision. It is cheap, so the index can ask it before every answer.
	Head(ctx context.Context, r Repo) (Revision, error)
	// Sync takes in what others shared, then shares what is durable here only (when r.Share), and
	// returns the new head. It never rewrites a local revision: locators already signed into records
	// pin them. Where both sides changed the same thing it refuses and leaves everything as it was.
	// A share the shared place refuses comes back as Revision.Rejected, as from Persist.
	Sync(ctx context.Context, r Repo) (Revision, error)
}

// Checkout is what a repository has checked out, for a frontend to show (doctor --json's repo): where
// it is shared to as written, the branch, where that branch was read from, and the current revision.
type Checkout struct {
	// Remote is the shared place as the configuration writes it, else as the repository writes it.
	Remote string
	// Branch is the branch written in the configuration, else the one checked out; "" when detached.
	Branch string
	// BranchFrom is "written" when the configuration names the branch, "checkout" when it was read
	// from the checkout, "" when there is none.
	BranchFrom string
	// Head is the current revision in the backend's own terms (a commit sha).
	Head string
	// Detached says no branch is checked out.
	Detached bool
}

// CheckoutReader says what a repository has checked out. A backend without one (local) has nothing
// checked out to say.
type CheckoutReader interface {
	Checkout(ctx context.Context, r Repo) (Checkout, error)
}

// BranchNamer says which branch a repository writes on now (ADR-031 item 4): the branch whose scope a claim
// that names no scope goes into when claims.defaultScope is "branch". It is asked on every write and its answer
// is never cached. A backend without one (local, improve) has no branches, and the caller refuses
// scope.nobranch.
type BranchNamer interface {
	// CurrentBranch is the branch written on: git answers repo.branch when the configuration names it (Bind
	// checked it is the one checked out), else the branch checked out, an unborn one included. No branch (a
	// detached HEAD) is an error; an empty answer counts as none.
	CurrentBranch(ctx context.Context, r Repo) (string, error)
}

// CommitPusher pushes exactly one named commit to the shared place (ADR-029): the commit and its ancestors after
// since, and nothing after it, onto the bound remote's branch, only while that branch stands at since.
// A backend without one (local, improve) has no such notion, and the caller refuses push.unsupported.
type CommitPusher interface {
	// PushCommit checks that since and commit are full commit hashes and commits here, that since is an ancestor of commit and
	// commit is on the branch, and that the remote branch's head is since, then moves the remote branch from
	// since to commit as one step (git: a push with a lease on since). A remote branch already at commit is
	// no refusal: nothing is pushed and Pushed is false. A check that fails is a *PushRefusal.
	PushCommit(ctx context.Context, r Repo, since, commit string) (CommitPush, error)
}

// CommitPush is what PushCommit did: whether it pushed, and to which remote and branch.
type CommitPush struct {
	Pushed bool
	// Remote is the shared place as the configuration writes it (else as the repository writes it).
	Remote string
	Branch string
	Since  string
	Commit string
}

// The codes of a PushRefusal: the caller answers them as push.<code> (ADR-029 item 4).
const (
	PushValue      = "value"    // since or commit is not a full commit hash: a ref or a short hash names something that moves
	PushNotACommit = "commit"   // since or commit is not a commit of this checkout
	PushRange      = "range"    // since is not an ancestor of commit, or commit is not on the branch
	PushMoved      = "moved"    // the remote branch's head is not since
	PushRejected   = "rejected" // the remote refused for its own reasons
)

// PushRefusal is a CommitPusher declining a push, with one of the codes above and why.
type PushRefusal struct {
	Code   string
	Reason string
}

func (e *PushRefusal) Error() string { return e.Reason }

// RefWriter writes onto another branch of the bound remote than the one checked out, without checking it out
// (ADR-034): the plankton branch a branch checkout's records also go to. A backend without one (local, improve)
// has no second ref, and the caller refuses records.unsupported.
type RefWriter interface {
	// Base fetches ref from the bound remote and extracts the named repository-relative paths of its head into
	// dir, which must exist. It answers the head commit, or "" when the remote has no such branch (nothing is
	// extracted then). A remote that cannot be reached is an error.
	Base(ctx context.Context, r Repo, ref string, paths []string, dir string) (string, error)
	// Write commits, onto base ("" for none), base's tree with every file under dir at the named paths added or
	// replaced, never one removed, and never a store's local file (its numbering, peers.json, a lock or a
	// temporary file); then it pushes that commit to ref on the bound remote without force. It answers the
	// commit, or "" when the tree is base's own and nothing was pushed. A push refused because ref is no longer
	// at base is a *RefRefusal with Moved set: the caller takes a new base and writes again. Any other refusal
	// of the remote is a *RefRefusal without it.
	Write(ctx context.Context, r Repo, ref, base, dir string, paths []string, message string) (string, error)
	// Unshared lists the commits of the checkout's history that no branch of the remote holds, after fetching
	// the checkout's own branch (ADR-029's gate, ADR-034): a record whose locators name one of them is not
	// sent while the branch is not shared.
	Unshared(ctx context.Context, r Repo) ([]string, error)
}

// RefRefusal is a RefWriter's push the remote refused: Moved when the ref moved from the base the commit was
// written on, else the remote's own refusal (no rights, a protected branch), in Reason as git gave it.
type RefRefusal struct {
	Moved  bool
	Reason string
}

func (e *RefRefusal) Error() string { return e.Reason }

// State is what a path is to the store.
type State int

const (
	// Untracked: the store does not hold the path.
	Untracked State = iota
	// Durable: the store holds it as it is on disk.
	Durable
	// Changed: the store holds it, and the file on disk differs.
	Changed
)

func (s State) String() string {
	return [...]string{"untracked", "durable", "changed"}[s]
}

// Inspector reports what the store holds of given paths.
type Inspector interface {
	Status(ctx context.Context, r Repo, paths []string) (map[string]State, error)
}

// Ignorer reports which of the given paths the repository's owner keeps out of it (git: ignored and not
// tracked). A path it names is one Persist would refuse or, forced, take against that choice.
type Ignorer interface {
	Ignored(ctx context.Context, r Repo, paths []string) ([]string, error)
}

// Fetcher gives back the bytes behind a locator another backend's Locate made: the reverse of
// Locate, chosen by the locator itself, so it needs no configured repository. The caller checks the
// bytes against the recorded hash; a Fetcher only fetches.
type Fetcher interface {
	// Handles reports whether this backend can fetch uri.
	Handles(uri string) bool
	Fetch(ctx context.Context, uri string) ([]byte, error)
}

// RangeWriter writes the commits since..commit of the repository as a shallow bare repository of plain
// files (ADR-030): one pack and its index holding every commit, tree and blob of the range and each
// boundary commit with its full tree, a shallow file naming the boundary commits, refs/heads/range at
// commit, refs/range/since, one refs/range/boundary/<hash> per boundary commit, HEAD and config. The bytes
// MUST follow from the range alone, so two producers of one step on one range record the same inputs.
type RangeWriter interface {
	// WriteRange checks the range first and refuses it with a *RangeRefused, writing nothing: since or
	// commit not a full hash, not a commit of this repository, since not an ancestor of commit, or since
	// equal to commit. Then it writes into dir, which must not exist or be empty.
	WriteRange(ctx context.Context, r Repo, since, commit, dir string) error
}

// RangeRefused is WriteRange's answer for a range that is not one of this repository's.
type RangeRefused struct{ Reason string }

func (e *RangeRefused) Error() string { return e.Reason }

// CheckoutRanger resolves the checkout form range:@remote..@head (ADR-030, amended on qualification
// f4adf43f): since is the head of the checkout branch's remote-tracking ref as last fetched, C the checkout's
// HEAD, both as full hashes. It reads only what is here and fetches nothing, so since is what this checkout
// last knew of the remote, and nothing moves it while a rule or a run resolves it. A backend without one
// (local, improve) has no remote-tracking head, and the caller refuses workflow.range.
type CheckoutRanger interface {
	// CheckoutRange answers the two ends, or a *RangeRefused naming what is missing: no branch checked out
	// (and none configured), or no remote-tracking ref of the branch (never fetched, no such branch on the
	// remote). It checks nothing else: whether the two make a range is WriteRange's and PushCommit's to say.
	CheckoutRange(ctx context.Context, r Repo) (CheckoutRange, error)
}

// CheckoutRange is what CheckoutRanger resolved.
type CheckoutRange struct {
	// Tracking is the remote-tracking ref since was read from (git: refs/remotes/origin/<branch>).
	Tracking string
	// Since and Commit are full commit hashes, lower case.
	Since, Commit string
}

// Proposal is the repo block a backend would bind a folder with, for `cockpit init`.
type Proposal struct {
	// Root is where the configuration goes: the repository's root, as Binder.Root names it.
	Root string
	// Block is the repo object, mode included unless it is the default.
	Block json.RawMessage
	// Fallback marks a backend that can bind any folder (local). init takes it only when no other
	// backend recognises the folder.
	Fallback bool
	// Describe says in a few words what was found, for init to print.
	Describe string
	// Refused, when set, says why the backend recognises the folder but cannot bind it yet, and what to do
	// first (git: a working tree without an origin). init writes nothing and returns it.
	Refused string
}

// Proposer suggests how to bind a folder. ok is false when the folder is not one this backend can
// bind (git: not inside a working tree).
type Proposer interface {
	Propose(ctx context.Context, dir string) (p Proposal, ok bool)
}

// Propose asks every registered backend, in mode order, and returns the first proposal that is not a
// fallback, else the first fallback.
func Propose(ctx context.Context, dir string) (Proposal, bool) {
	var fallback *Proposal
	for _, m := range Modes() {
		b, _ := Lookup(m)
		pr, ok := b.(Proposer)
		if !ok {
			continue
		}
		if p, ok := pr.Propose(ctx, dir); ok {
			if !p.Fallback {
				return p, true
			}
			if fallback == nil {
				fallback = &p
			}
		}
	}
	if fallback != nil {
		return *fallback, true
	}
	return Proposal{}, false
}

// Backend is what an extension implements for a repo mode: the three parts together (ADR-011).
// Execution is not part of it; that is cockpit/executor, registered on its own, so a bundle such as
// improve brings both and git brings only this.
type Backend interface {
	Binder
	Persister
	Locator
}

var (
	mu       sync.RWMutex
	registry = map[string]Backend{}
)

// Register makes a backend available under a mode. It is meant to be called from an init function,
// and it panics on a second registration of the same mode: two implementations of one mode in one
// binary would make which one runs an accident of link order.
func Register(mode string, b Backend) {
	mu.Lock()
	defer mu.Unlock()
	if mode == "" {
		panic("backend: Register with an empty mode")
	}
	if _, dup := registry[mode]; dup {
		panic(fmt.Sprintf("backend: mode %q registered twice", mode))
	}
	registry[mode] = b
}

// Lookup returns the backend for a mode; the empty mode is "git".
func Lookup(mode string) (Backend, bool) {
	if mode == "" {
		mode = "git"
	}
	mu.RLock()
	defer mu.RUnlock()
	b, ok := registry[mode]
	return b, ok
}

// FetcherFor is the first registered backend, in mode order, that fetches uri.
func FetcherFor(uri string) (Fetcher, bool) {
	for _, m := range Modes() {
		b, _ := Lookup(m)
		if f, ok := b.(Fetcher); ok && f.Handles(uri) {
			return f, true
		}
	}
	return nil, false
}

// Modes lists the registered modes, sorted.
func Modes() []string {
	mu.RLock()
	defer mu.RUnlock()
	return slices.Sorted(maps.Keys(registry))
}
