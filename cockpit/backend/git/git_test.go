package git_test

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/backend"
	"github.com/kton-protocol/kton-cockpit/cockpit/backend/backendtest"
	"github.com/kton-protocol/kton-cockpit/cockpit/backend/git"
)

// No GitHub host is linked into this test binary: everything here is git alone, against a bare
// repository on disk. Nothing goes to the network.

func run(t *testing.T, dir string, args ...string) string {
	t.Helper()
	c := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@t", "-c", "init.defaultBranch=main"}, args...)...)
	c.Dir = dir
	out, err := c.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// checkout is a bare remote and a clone of it whose origin is written as remote(bare).
type checkout struct{ Bare, Dir string }

func newCheckout(t *testing.T, remote func(bare string) string) checkout {
	t.Helper()
	base := t.TempDir()
	c := checkout{Bare: filepath.Join(base, "origin.git"), Dir: filepath.Join(base, "work")}
	run(t, base, "init", "--quiet", "--bare", "-b", "main", c.Bare)
	run(t, base, "init", "--quiet", "-b", "main", c.Dir)
	run(t, c.Dir, "remote", "add", "origin", remote(c.Bare))
	os.WriteFile(filepath.Join(c.Dir, "README"), []byte("x\n"), 0o644)
	run(t, c.Dir, "add", "README")
	run(t, c.Dir, "commit", "--quiet", "-m", "first")
	run(t, c.Dir, "push", "--quiet", "origin", "HEAD")
	return c
}

func plainPath(bare string) string { return bare }
func fileURL(bare string) string   { return "file://" + filepath.ToSlash(bare) }

func repo(t *testing.T, dir string, block map[string]string) backend.Repo {
	t.Helper()
	b, _ := json.Marshal(block)
	return backend.Repo{Mode: git.Mode, Block: b, Dir: dir, Commit: true, Share: true, SessionID: "t"}
}

type fixture struct {
	remote func(string) string
	dirs   map[string]checkout
}

func (f *fixture) Bound(t *testing.T) backend.Repo {
	c := newCheckout(t, f.remote)
	f.dirs[c.Dir] = c
	return repo(t, c.Dir, map[string]string{"remote": f.remote(c.Bare)})
}

func (f *fixture) Elsewhere(t *testing.T) backend.Repo {
	r := f.Bound(t)
	other := newCheckout(t, f.remote)
	r.Block, _ = json.Marshal(map[string]string{"remote": f.remote(other.Bare)})
	return r
}

func (f *fixture) Write(t *testing.T, r backend.Repo, path, content string) {
	p := filepath.Join(r.Dir, path)
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// Fetch reads the locator back through the backend's own Fetcher, as a reader on another checkout
// would: a git+ locator to the bare remote.
func (f *fixture) Fetch(t *testing.T, r backend.Repo, uri string) ([]byte, bool) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	b := git.Backend{}
	if !b.Handles(uri) {
		t.Fatalf("the backend does not handle its own locator %s", uri)
	}
	body, err := b.Fetch(context.Background(), uri)
	if err != nil {
		t.Fatalf("Fetch %s: %v", uri, err)
	}
	return body, true
}

// The conformance suite against a bare repository named by path, and by file:// URL.
func TestConformance(t *testing.T) {
	t.Run("path", func(t *testing.T) {
		backendtest.Run(t, git.Backend{}, &fixture{remote: plainPath, dirs: map[string]checkout{}})
	})
	t.Run("file-url", func(t *testing.T) {
		backendtest.Run(t, git.Backend{}, &fixture{remote: fileURL, dirs: map[string]checkout{}})
	})
}

// SPEC §5.2: the guard refuses a configuration naming another remote, and names both forms.
func TestBind_RefusesAnotherRemote(t *testing.T) {
	c := newCheckout(t, plainPath)
	other := newCheckout(t, plainPath)
	err := git.Backend{}.Bind(context.Background(), repo(t, c.Dir, map[string]string{"remote": other.Bare}))
	if err == nil || !strings.Contains(err.Error(), "repo/remote mismatch") {
		t.Fatalf("Bind accepted a configuration naming another remote: %v", err)
	}
	// The fetch URL alone disagreeing (the push URL agrees) is refused too.
	run(t, c.Dir, "remote", "set-url", "origin", other.Bare)
	run(t, c.Dir, "remote", "set-url", "--push", "origin", c.Bare)
	err = git.Backend{}.Bind(context.Background(), repo(t, c.Dir, map[string]string{"remote": c.Bare}))
	if err == nil || !strings.Contains(err.Error(), "origin is") {
		t.Fatalf("Bind accepted an origin naming another repository: %v", err)
	}
}

// The same repository reached another way binds: a relative path, a file:// URL, a trailing slash.
func TestBind_AcceptsTheSameRemoteWrittenAnotherWay(t *testing.T) {
	c := newCheckout(t, plainPath)
	rel, _ := filepath.Rel(c.Dir, c.Bare)
	for _, r := range []string{rel, fileURL(c.Bare), c.Bare + "/"} {
		if err := (git.Backend{}).Bind(context.Background(), repo(t, c.Dir, map[string]string{"remote": r})); err != nil {
			t.Errorf("remote %q: %v", r, err)
		}
	}
}

// Persist and Sync write to origin's push URL: one that names another repository is refused, though
// the fetch URL agrees (kton-review R3 on #418).
func TestBind_RefusesAPushURLElsewhere(t *testing.T) {
	c := newCheckout(t, plainPath)
	other := newCheckout(t, plainPath)
	run(t, c.Dir, "remote", "set-url", "--push", "origin", other.Bare)
	err := git.Backend{}.Bind(context.Background(), repo(t, c.Dir, map[string]string{"remote": c.Bare}))
	if err == nil || !strings.Contains(err.Error(), "push URL") {
		t.Fatalf("Bind accepted a push URL naming another repository: %v", err)
	}
}

// git allows several remote.origin.url entries: a fetch reads the first, and with no pushurl a push
// goes to every one. So origin is the first entry, and every entry must name the configured remote:
// naming either the first or the last alone is refused (kton-review F2 on #420).
func TestBind_RefusesAnOriginWithSeveralURLs(t *testing.T) {
	c := newCheckout(t, plainPath)
	other := newCheckout(t, plainPath)
	run(t, c.Dir, "config", "--add", "remote.origin.url", other.Bare)
	for _, named := range []string{other.Bare, c.Bare} {
		err := git.Backend{}.Bind(context.Background(), repo(t, c.Dir, map[string]string{"remote": named}))
		if err == nil {
			t.Errorf("Bind accepted remote %s although origin fetches from %s and pushes to both", named, c.Bare)
		}
	}
}

// Origin is the first url entry, the one a fetch reads: with url [A, B] and pushurl B, a configuration naming B
// is refused although every push URL is B (kton-review N3 on #420; only the first-entry choice refuses it).
func TestBind_OriginIsTheFirstURLEntry(t *testing.T) {
	c := newCheckout(t, plainPath)
	other := newCheckout(t, plainPath)
	run(t, c.Dir, "config", "--add", "remote.origin.url", other.Bare)
	run(t, c.Dir, "remote", "set-url", "--push", "origin", other.Bare)
	if err := (git.Backend{}).Bind(context.Background(), repo(t, c.Dir, map[string]string{"remote": other.Bare})); err == nil {
		t.Fatalf("Bind accepted %s although origin fetches from %s", other.Bare, c.Bare)
	}
}

// With repo.branch set, another branch checked out, or none (a detached HEAD), is refused.
func TestBind_RefusesAnotherBranch(t *testing.T) {
	c := newCheckout(t, plainPath)
	r := repo(t, c.Dir, map[string]string{"remote": c.Bare, "branch": "persona/a"})
	if err := (git.Backend{}).Bind(context.Background(), r); err == nil || !strings.Contains(err.Error(), "branch mismatch") {
		t.Fatalf("Bind accepted main for a configuration naming persona/a: %v", err)
	}
	run(t, c.Dir, "checkout", "--quiet", "-b", "persona/a")
	if err := (git.Backend{}).Bind(context.Background(), r); err != nil {
		t.Fatalf("Bind refused the configured branch: %v", err)
	}
	run(t, c.Dir, "checkout", "--quiet", "--detach")
	if err := (git.Backend{}).Bind(context.Background(), r); err == nil {
		t.Fatal("Bind accepted a detached HEAD for a configuration naming a branch")
	}
}

// Persist commits and pushes the checkout's own branch, and only it.
func TestPersist_PushesTheOwnBranch(t *testing.T) {
	ctx := context.Background()
	c := newCheckout(t, plainPath)
	mainBefore := run(t, "", "--git-dir", c.Bare, "rev-parse", "main")
	run(t, c.Dir, "checkout", "--quiet", "-b", "persona/a")
	r := repo(t, c.Dir, map[string]string{"remote": c.Bare, "branch": "persona/a"})
	os.WriteFile(filepath.Join(c.Dir, "claim.txt"), []byte("a\n"), 0o644)
	rev, err := git.Backend{}.Persist(ctx, r, []string{"claim.txt"}, "say")
	if err != nil || rev.Rejected || rev.ID == "" {
		t.Fatalf("Persist: %+v %v", rev, err)
	}
	if got := run(t, "", "--git-dir", c.Bare, "rev-parse", "persona/a"); got != rev.ID {
		t.Fatalf("the remote's persona/a is %s, want the persisted %s", got, rev.ID)
	}
	if got := run(t, "", "--git-dir", c.Bare, "rev-parse", "main"); got != mainBefore {
		t.Fatal("Persist moved another branch on the remote")
	}
}

// A detached HEAD has no own branch: Persist and Sync refuse it, with or without repo.branch.
func TestPersist_RefusesADetachedHead(t *testing.T) {
	ctx := context.Background()
	c := newCheckout(t, plainPath)
	run(t, c.Dir, "checkout", "--quiet", "--detach")
	r := repo(t, c.Dir, map[string]string{"remote": c.Bare})
	os.WriteFile(filepath.Join(c.Dir, "claim.txt"), []byte("a\n"), 0o644)
	if _, err := (git.Backend{}).Persist(ctx, r, []string{"claim.txt"}, "say"); err == nil {
		t.Fatal("Persist committed on a detached HEAD")
	}
	if _, err := (git.Backend{}).Sync(ctx, r); err == nil {
		t.Fatal("Sync ran on a detached HEAD")
	}
}

// A branch origin does not have yet is nothing to take in: Sync shares it.
func TestSync_ABranchOriginLacksIsShared(t *testing.T) {
	c := newCheckout(t, plainPath)
	run(t, c.Dir, "checkout", "--quiet", "-b", "persona/new")
	head, err := git.Backend{}.Sync(context.Background(), repo(t, c.Dir, map[string]string{"remote": c.Bare}))
	if err != nil || head.Rejected {
		t.Fatalf("Sync of a new branch: %+v %v", head, err)
	}
	if got := run(t, "", "--git-dir", c.Bare, "rev-parse", "persona/new"); got != head.ID {
		t.Fatalf("the new branch was not shared: %s", got)
	}
}

// Sync takes in what another checkout pushed to the same branch and shares what is here.
func TestSync_MergesTheOwnBranchFromOrigin(t *testing.T) {
	ctx := context.Background()
	c := newCheckout(t, plainPath)
	run(t, c.Dir, "checkout", "--quiet", "-b", "persona/a")
	run(t, c.Dir, "push", "--quiet", "origin", "HEAD")
	other := filepath.Join(t.TempDir(), "other")
	run(t, "", "clone", "--quiet", "-b", "persona/a", c.Bare, other)
	os.WriteFile(filepath.Join(other, "theirs.txt"), []byte("t\n"), 0o644)
	run(t, other, "add", "theirs.txt")
	run(t, other, "commit", "--quiet", "-m", "theirs")
	run(t, other, "push", "--quiet", "origin", "HEAD")
	theirs := run(t, other, "rev-parse", "HEAD")
	os.WriteFile(filepath.Join(c.Dir, "mine.txt"), []byte("m\n"), 0o644)
	run(t, c.Dir, "add", "mine.txt")
	run(t, c.Dir, "commit", "--quiet", "-m", "mine")
	mine := run(t, c.Dir, "rev-parse", "HEAD")
	head, err := git.Backend{}.Sync(ctx, repo(t, c.Dir, map[string]string{"remote": c.Bare}))
	if err != nil || head.Rejected {
		t.Fatalf("Sync: %+v %v", head, err)
	}
	run(t, c.Dir, "merge-base", "--is-ancestor", theirs, "HEAD")
	run(t, c.Dir, "merge-base", "--is-ancestor", mine, "HEAD")
	if got := run(t, "", "--git-dir", c.Bare, "rev-parse", "persona/a"); got != head.ID {
		t.Fatalf("Sync did not share: the remote is at %s, here %s", got, head.ID)
	}
}

// shorthandHost stands in for a host with a shorthand (GitHub's owner/name), so Validate's own rules
// are seen apart from the refusal of a shorthand no host serves.
type shorthandHost struct{}

func (shorthandHost) Serves(c git.Config) bool { return c.Owner == "test-host" }

func init() { git.RegisterHost(shorthandHost{}) }

func TestValidate(t *testing.T) {
	b := git.Backend{}
	for name, tc := range map[string]struct {
		block map[string]string
		ok    bool
	}{
		"remote":                       {map[string]string{"remote": "git@bitbucket.org:org/repo.git"}, true},
		"remote and branch":            {map[string]string{"remote": "/srv/x.git", "branch": "persona/a"}, true},
		"nothing":                      {map[string]string{}, false},
		"remote and shorthand":         {map[string]string{"remote": "/srv/x.git", "owner": "test-host", "name": "n"}, false},
		"a served shorthand":           {map[string]string{"owner": "test-host", "name": "n"}, true},
		"shorthand without a host":     {map[string]string{"owner": "o", "name": "n"}, false},
		"an option for a remote":       {map[string]string{"remote": "--upload-pack=x"}, false},
		"an option for a branch":       {map[string]string{"remote": "/x", "branch": "-f"}, false},
		"a revision range as a branch": {map[string]string{"remote": "/x", "branch": "a..b"}, false},
	} {
		err := b.Validate(repo(t, "", tc.block))
		if (err == nil) != tc.ok {
			t.Errorf("%s: Validate = %v, want ok=%v", name, err, tc.ok)
		}
	}
}

// A locator names remote, commit and path; an ssh remote's own '@' and a '#' or space in the path
// read back as written (kton-review R4 on #418).
func TestLocator_ReadsBackWhatItNames(t *testing.T) {
	const sha = "0123456789abcdef0123456789abcdef01234567"
	for _, tc := range []struct{ remote, path string }{
		{"ssh://git@bitbucket.org/org/repo.git", ".kton/nekton/claims.jsonl"},
		{"file:///srv/x.git", "a dir/with #hash and %.txt"},
	} {
		uri := git.Locator(tc.remote, sha, tc.path)
		remote, commit, path, ok := git.ParseLocator(uri)
		if !ok || remote != tc.remote || commit != sha || path != tc.path {
			t.Errorf("%s: read back %q %q %q %v", uri, remote, commit, path, ok)
		}
	}
	if _, _, _, ok := git.ParseLocator("git+--upload-pack=x@" + sha + "#p"); ok {
		t.Error("a locator whose remote is an option was accepted")
	}
}

// The locator of a plain remote names it as a URL other machines are told: scp-like as ssh://, a
// path as file://, never a password.
func TestLocate_WritesTheRemoteAsAURL(t *testing.T) {
	const sha = "0123456789abcdef0123456789abcdef01234567"
	rev := backend.Revision{ID: sha}
	for remote, want := range map[string]string{
		"git@bitbucket.org:org/repo.git":          "git+ssh://git@bitbucket.org/org/repo.git@" + sha + "#f.txt",
		"https://me:secret@example.org/org/r.git": "git+https://example.org/org/r.git@" + sha + "#f.txt",
		"/srv/x.git": "git+file:///srv/x.git@" + sha + "#f.txt",
	} {
		got, ok := git.Backend{}.Locate(repo(t, "/", map[string]string{"remote": remote}), rev, "f.txt")
		if !ok || got != want {
			t.Errorf("%s: Locate = %q, want %q", remote, got, want)
		}
	}
}

// A path committed in a revision is also named relative to the working tree's root, with or without a remote, so
// a copy of the tree names it wherever it is; with no commit there is none, as for Locate.
func TestLocateInTree_RelativeToTheTreeOnceACommitHoldsIt(t *testing.T) {
	const sha = "0123456789abcdef0123456789abcdef01234567"
	var b backend.Backend = git.Backend{}
	tl, ok := b.(backend.TreeLocator)
	if !ok {
		t.Fatal("the git backend gives no locator relative to its tree")
	}
	for _, remote := range []string{"/srv/x.git", ""} {
		r := repo(t, "/", map[string]string{"remote": remote})
		if got, ok := tl.LocateInTree(r, backend.Revision{ID: sha}, "out/a b#1.csv"); !ok || got != "./out/a%20b%231.csv" {
			t.Errorf("remote %q: LocateInTree = %q %v", remote, got, ok)
		}
		if got, ok := tl.LocateInTree(r, backend.Revision{}, "out/a.csv"); ok {
			t.Errorf("remote %q: a locator with no commit: %q", remote, got)
		}
	}
}

// init proposes the origin as given.
func TestPropose_TheOriginAsGiven(t *testing.T) {
	c := newCheckout(t, plainPath)
	p, ok := git.Backend{}.Propose(context.Background(), c.Dir)
	var block map[string]string
	json.Unmarshal(p.Block, &block)
	if !ok || block["remote"] != c.Bare {
		t.Fatalf("Propose = %s, %v; want remote %s", p.Block, ok, c.Bare)
	}
}

// CurrentBranch is repo.branch when written, else the branch checked out, an unborn one included; a
// detached HEAD is an error, and it is read on every call (ADR-031 item 4).
func TestCurrentBranch_TheWrittenBranchElseTheCheckedOutOne(t *testing.T) {
	ctx := context.Background()
	c := newCheckout(t, plainPath)
	var b backend.BranchNamer = git.Backend{}
	if got, err := b.CurrentBranch(ctx, repo(t, c.Dir, map[string]string{"remote": c.Bare})); err != nil || got != "main" {
		t.Errorf("checked out main: got %q %v", got, err)
	}
	if got, err := b.CurrentBranch(ctx, repo(t, c.Dir, map[string]string{"remote": c.Bare, "branch": "release"})); err != nil || got != "release" {
		t.Errorf("repo.branch written: want it, got %q %v", got, err)
	}
	run(t, c.Dir, "checkout", "--quiet", "--orphan", "fresh")
	if got, err := b.CurrentBranch(ctx, repo(t, c.Dir, map[string]string{"remote": c.Bare})); err != nil || got != "fresh" {
		t.Errorf("an unborn branch counts: got %q %v", got, err)
	}
	run(t, c.Dir, "checkout", "--quiet", "--detach", "main")
	if got, err := b.CurrentBranch(ctx, repo(t, c.Dir, map[string]string{"remote": c.Bare})); err == nil {
		t.Errorf("a detached HEAD: want an error, got %q", got)
	}
}
