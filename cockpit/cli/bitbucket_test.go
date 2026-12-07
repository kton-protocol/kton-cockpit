package cli

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/backend"
	"github.com/kton-protocol/kton-cockpit/cockpit/source"
	"github.com/kton-protocol/kton-cockpit/internal/config"
)

// bitbucketRemotes maps Bitbucket-form remotes, in the https and the scp form, onto one local bare
// repository through a test-scoped git configuration (GIT_CONFIG_GLOBAL to a temporary file): git
// reaches the bare repository, while every repository's own configuration names Bitbucket. No network.
func bitbucketRemotes(t *testing.T, bare string, urls ...string) {
	t.Helper()
	cfg := filepath.Join(t.TempDir(), "gitconfig")
	var b strings.Builder
	b.WriteString("[user]\n\tname = t\n\temail = t@t\n[init]\n\tdefaultBranch = main\n")
	b.WriteString("[url \"file://" + filepath.ToSlash(bare) + "\"]\n")
	for _, u := range urls {
		b.WriteString("\tinsteadOf = " + u + "\n")
	}
	if err := os.WriteFile(cfg, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", cfg)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
}

func gitAt(t *testing.T, dir string, args ...string) string {
	t.Helper()
	c := exec.Command("git", args...)
	c.Dir = dir
	out, err := c.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// ADR-027 end to end with a Bitbucket remote: init writes the remote as given, Bind accepts it and
// refuses another Bitbucket repository, Persist pushes the own branch, the locator reads back, and
// a federation source naming the remote (scp form) and another branch is read directly.
func TestBitbucketRemote_InitBindPersistFederate(t *testing.T) {
	ctx := context.Background()
	const https = "https://bitbucket.org/team/repo.git"
	const scp = "git@bitbucket.org:team/repo.git"
	bare := filepath.Join(t.TempDir(), "repo.git")
	gitAt(t, "", "init", "--quiet", "--bare", "-b", "main", bare)
	bitbucketRemotes(t, bare, https, scp)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())

	// Another persona's branch with a registry, pushed through the scp form.
	other := filepath.Join(t.TempDir(), "other")
	gitAt(t, "", "init", "--quiet", "-b", "persona/b", other)
	gitAt(t, other, "remote", "add", "origin", scp)
	must(t, os.MkdirAll(filepath.Join(other, ".kton", "plankton"), 0o755))
	must(t, os.WriteFile(filepath.Join(other, ".kton", "plankton", "b"), []byte("b\n"), 0o644))
	gitAt(t, other, "add", "-A")
	gitAt(t, other, "commit", "--quiet", "-m", "b")
	gitAt(t, other, "push", "--quiet", "origin", "persona/b")

	// This persona's checkout, on its own branch, origin written in the https form.
	work := filepath.Join(t.TempDir(), "work")
	gitAt(t, "", "init", "--quiet", "-b", "persona/a", work)
	gitAt(t, work, "remote", "add", "origin", https)

	// init reads the remote as given.
	t.Chdir(work)
	must(t, runInit(ctx))
	raw, err := os.ReadFile(config.ConfigPath(work))
	must(t, err)
	var c struct {
		Repo map[string]any `json:"repo"`
	}
	must(t, json.Unmarshal(raw, &c))
	if c.Repo["remote"] != https || c.Repo["owner"] != nil {
		t.Fatalf("init wrote %v, want the remote as given: %s", c.Repo, https)
	}

	b, ok := backend.Lookup("git")
	if !ok {
		t.Fatal("no git backend")
	}
	repo := func(remote string) backend.Repo {
		blk, _ := json.Marshal(map[string]string{"remote": remote, "branch": "persona/a"})
		return backend.Repo{Mode: "git", Block: blk, Dir: work, Commit: true, Share: true, SessionID: "a"}
	}
	// Bind accepts the remote in either form, and refuses another Bitbucket repository.
	for _, r := range []string{https, scp} {
		if err := b.Bind(ctx, repo(r)); err != nil {
			t.Fatalf("Bind refused %s: %v", r, err)
		}
	}
	if err := b.Bind(ctx, repo("https://bitbucket.org/team/other.git")); err == nil {
		t.Fatal("Bind accepted another Bitbucket repository")
	}

	// Persist commits and pushes the own branch: the bare repository has the commit on persona/a.
	must(t, os.WriteFile(filepath.Join(work, "claim.txt"), []byte("a\n"), 0o644))
	rev, err := b.Persist(ctx, repo(https), []string{"claim.txt"}, "say")
	if err != nil || rev.Rejected || rev.ID == "" {
		t.Fatalf("Persist: %+v %v", rev, err)
	}
	if got := gitAt(t, "", "--git-dir", bare, "rev-parse", "persona/a"); got != rev.ID {
		t.Fatalf("the remote's persona/a is %s, want %s", got, rev.ID)
	}

	// The locator names Bitbucket, and reads back through the remote.
	uri, ok := b.Locate(repo(https), rev, "claim.txt")
	if !ok || uri != "git+"+https+"@"+rev.ID+"#claim.txt" {
		t.Fatalf("Locate = %q %v", uri, ok)
	}
	f, ok := backend.FetcherFor(uri)
	if !ok {
		t.Fatalf("no fetcher for %s", uri)
	}
	if body, err := f.Fetch(ctx, uri); err != nil || string(body) != "a\n" {
		t.Fatalf("Fetch %s: %q %v", uri, body, err)
	}

	// A federation source naming the remote and the other persona's branch is read directly.
	var spec source.Spec
	must(t, json.Unmarshal([]byte(`{"name":"b","remote":"`+scp+`","branch":"persona/b"}`), &spec))
	must(t, source.Validate([]source.Spec{spec}))
	k, _ := source.Lookup(spec.Kind)
	regs, err := k.Fetch(source.WithShared(ctx, t.TempDir()), spec, work, t.TempDir())
	if err != nil || len(regs) != 1 {
		t.Fatalf("the source on persona/b: %v %v", regs, err)
	}
	if _, err := os.Stat(filepath.Join(regs[0].PlanktonDir, "b")); err != nil {
		t.Fatalf("the source does not read persona/b: %v", err)
	}
}
