package gitops

import (
	"context"
	"encoding/base64"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRunRedacted_ScrubsSecretFromErrorOnFailure(t *testing.T) {
	dir := t.TempDir()
	const secret = "supersecrettoken12345"

	// A fake "git" that echoes its args (including the secret) to stderr, then fails — standing
	// in for a real git push failure that would otherwise echo the auth header verbatim.
	fakeGit := filepath.Join(dir, "git")
	script := "#!/bin/sh\necho \"failed with arg: $2\" >&2\nexit 1\n"
	if err := os.WriteFile(fakeGit, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	_, err := runRedacted(context.Background(), dir, fakeGit, []string{"push", secret}, secret)
	if err == nil {
		t.Fatal("expected an error from the failing fake git")
	}
	if strings.Contains(err.Error(), secret) {
		t.Fatalf("secret leaked into error message: %v", err)
	}
	if !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("expected a [REDACTED] placeholder in place of the secret, got: %v", err)
	}
}

func TestRunRedacted_NoSecretMeansNoRedaction(t *testing.T) {
	dir := t.TempDir()
	fakeGit := filepath.Join(dir, "git")
	script := "#!/bin/sh\necho \"plain failure\" >&2\nexit 1\n"
	if err := os.WriteFile(fakeGit, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	_, err := runRedacted(context.Background(), dir, fakeGit, []string{"push"}, "")
	if err == nil {
		t.Fatal("expected an error")
	}
	if !strings.Contains(err.Error(), "plain failure") {
		t.Fatalf("expected the real output preserved when there's no secret to redact, got: %v", err)
	}
}

// TestCommitAndPush_AddInvocationUsesDashDashSeparator is a regression test for the critical
// bypass an independent cold-session review found: without a "--" separator, a path starting with
// "-" (e.g. "-f") is parsed by git as a FLAG rather than a literal path — outputs: ["-f", "."]
// became `git add -f .`, force-adding every gitignored file in the repo (real signing keys
// included) without the string "keys/..." ever appearing in the published paths. This drives the
// real CommitAndPush against a fake `git` on PATH that just logs its "add" invocation's exact
// argv, so the assertion is against what git actually receives, not a re-implementation of the
// argument-building logic.
func TestCommitAndPush_AddInvocationUsesDashDashSeparator(t *testing.T) {
	repoDir := t.TempDir()
	binDir := t.TempDir()
	logFile := filepath.Join(binDir, "add-args.log")

	// Handles exactly the subcommands CommitAndPush issues on the "nothing staged" path (the
	// simplest path through the function, and the only one this test needs): add, diff
	// --cached --quiet (exit 0 = nothing staged, matching this test's empty/no-op paths list),
	// and rev-parse HEAD (CurrentSHA). Logs only the "add" invocation's argv.
	script := `#!/bin/sh
if [ "$1" = "add" ]; then
  echo "$@" >> "` + logFile + `"
  exit 0
fi
if [ "$1" = "diff" ]; then
  exit 0
fi
if [ "$1" = "rev-parse" ]; then
  echo "deadbeefdeadbeefdeadbeefdeadbeefdeadbeef"
  exit 0
fi
exit 0
`
	fakeGit := filepath.Join(binDir, "git")
	if err := os.WriteFile(fakeGit, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	cfg := Git{Root: repoDir, Commit: true, Push: true, SessionID: "session-1"}

	if _, err := CommitAndPush(context.Background(), cfg, []string{"-f", "."}, "test"); err != nil {
		t.Fatalf("CommitAndPush: %v", err)
	}

	logged, err := os.ReadFile(logFile)
	if err != nil {
		t.Fatalf("fake git's add invocation was never logged: %v", err)
	}
	args := strings.Fields(string(logged))
	// args[0] is "add" itself (from `echo "$@"`); args[1] must be the "--" separator, BEFORE any
	// of the caller-supplied paths — that's what makes "-f" a literal path, not a flag.
	if len(args) < 2 || args[1] != "--" {
		t.Fatalf(`expected "git add -- ..." (separator immediately after add), got argv: %v`, args)
	}
}

// TestCommitAndPush_StillPushesWhenNothingNewIsStaged is a regression test for a real bug an
// independent review found: the "nothing staged" branch returned the current HEAD sha without
// ever attempting a push. HEAD can already be ahead of origin from a PRIOR call whose commit
// succeeded but whose push then failed (network blip, auth hiccup) — every subsequent publish of
// the same already-committed bytes takes this exact branch, so without a push here that commit
// would be stranded on the local clone forever. Confirms `git push` is actually invoked even when
// `git diff --cached --quiet` reports nothing staged, in the (realistic) case this test models:
// HEAD and the upstream tracking ref (@{u}) disagree — a stranded local commit — via the fake
// git's rev-parse returning a different value for "HEAD" than for "@{u}".
func TestCommitAndPush_StillPushesWhenNothingNewIsStaged(t *testing.T) {
	repoDir := t.TempDir()
	binDir := t.TempDir()
	pushLog := filepath.Join(binDir, "push.log")

	script := `#!/bin/sh
if [ "$1" = "add" ]; then
  exit 0
fi
if [ "$1" = "diff" ]; then
  exit 0
fi
if [ "$1" = "push" ]; then
  echo "$@" >> "` + pushLog + `"
  exit 0
fi
if [ "$1" = "rev-parse" ]; then
  if [ "$2" = "HEAD" ]; then
    echo "deadbeefdeadbeefdeadbeefdeadbeefdeadbeef"
  else
    echo "0000000000000000000000000000000000000000"
  fi
  exit 0
fi
exit 0
`
	fakeGit := filepath.Join(binDir, "git")
	if err := os.WriteFile(fakeGit, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	cfg := Git{Root: repoDir, Commit: true, Push: true, SessionID: "session-1"}

	if _, err := CommitAndPush(context.Background(), cfg, []string{"already-committed.csv"}, "test"); err != nil {
		t.Fatalf("CommitAndPush: %v", err)
	}

	logged, err := os.ReadFile(pushLog)
	if err != nil {
		t.Fatalf("git push was never invoked on the \"nothing new staged\" path: %v", err)
	}
	args := strings.Fields(string(logged))
	// args[0] is "push" itself; the rest must explicitly target origin/HEAD — see
	// TestPush_TargetsOriginHeadExplicitly for why a bare "push" isn't good enough.
	if len(args) < 3 || args[1] != "origin" || args[2] != "HEAD" {
		t.Fatalf(`expected "git push origin HEAD", got argv: %v`, args)
	}
}

// TestCommitAndPush_SkipsPushWhenAlreadyInSyncWithUpstream is the companion test to
// TestCommitAndPush_StillPushesWhenNothingNewIsStaged: an independent cold-session review pointed
// out that pushing unconditionally on every "nothing new staged" call turns every republish of
// already-in-sync content into a real network round-trip (previously a pure local no-op) — a real
// concern in a flaky/offline sandboxed connector runtime. Confirms `git push` is NOT invoked when
// HEAD already matches the upstream tracking ref.
func TestCommitAndPush_SkipsPushWhenAlreadyInSyncWithUpstream(t *testing.T) {
	repoDir := t.TempDir()
	binDir := t.TempDir()
	pushLog := filepath.Join(binDir, "push.log")

	script := `#!/bin/sh
if [ "$1" = "add" ]; then
  exit 0
fi
if [ "$1" = "diff" ]; then
  exit 0
fi
if [ "$1" = "push" ]; then
  echo "$@" >> "` + pushLog + `"
  exit 0
fi
if [ "$1" = "rev-parse" ]; then
  echo "deadbeefdeadbeefdeadbeefdeadbeefdeadbeef"
  exit 0
fi
exit 0
`
	fakeGit := filepath.Join(binDir, "git")
	if err := os.WriteFile(fakeGit, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	cfg := Git{Root: repoDir, Commit: true, Push: true, SessionID: "session-1"}

	if _, err := CommitAndPush(context.Background(), cfg, []string{"already-committed.csv"}, "test"); err != nil {
		t.Fatalf("CommitAndPush: %v", err)
	}

	if _, err := os.Stat(pushLog); err == nil {
		t.Fatal("expected git push to be skipped when HEAD already matches the upstream tracking ref")
	}
}

// TestPush_TargetsOriginHeadExplicitly is a regression test for a real bug an independent review
// found: a bare `git push` relies on ambient state the cockpit never controls or verifies — an
// already-configured upstream tracking branch, and whatever push.default happens to be in this
// environment. A fresh clone with no tracking branch set makes a bare push fail outright; a
// `matching` push.default could push OTHER local branches the cockpit never touched. "origin
// HEAD" pushes exactly the currently checked-out commit to the same-named branch on origin,
// unconditionally, regardless of local tracking/push.default state.
func TestPush_TargetsOriginHeadExplicitly(t *testing.T) {
	repoDir := t.TempDir()
	binDir := t.TempDir()
	pushLog := filepath.Join(binDir, "push.log")

	script := `#!/bin/sh
if [ "$1" = "push" ]; then
  echo "$@" >> "` + pushLog + `"
  exit 0
fi
exit 0
`
	fakeGit := filepath.Join(binDir, "git")
	if err := os.WriteFile(fakeGit, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	cfg := Git{Root: repoDir}
	if err := push(context.Background(), cfg); err != nil {
		t.Fatalf("push: %v", err)
	}

	logged, err := os.ReadFile(pushLog)
	if err != nil {
		t.Fatalf("git push was never invoked: %v", err)
	}
	args := strings.Fields(string(logged))
	if len(args) < 3 || args[1] != "origin" || args[2] != "HEAD" {
		t.Fatalf(`expected "git push origin HEAD", got argv: %v`, args)
	}
}

// TestPush_RedactsBothRawTokenAndBase64EncodedHeaderOnFailure is a regression test for a critical
// bug an independent cold-session security review found: push()'s GITHUB_TOKEN/GH_TOKEN auth
// header is embedded in argv as "AUTHORIZATION: basic <base64(x-access-token:<token>)>" — base64
// encoding does not preserve substrings, so a redact pass matching only the RAW token string never
// matches anything in that argv element. Any push failure with token auth configured returned the
// fully intact, trivially-decodable token straight into the returned error (and from there,
// unredacted, into the MCP tool result shown to a session — precisely the sandboxed,
// less-trusted runtime this token mechanism exists for). This drives the real push() against a
// fake git that fails, and confirms the token is unrecoverable from the returned error by BOTH
// checks the original bug would have passed: the raw substring, AND the base64 blob actually
// embedded in argv.
func TestPush_RedactsBothRawTokenAndBase64EncodedHeaderOnFailure(t *testing.T) {
	repoDir := t.TempDir()
	binDir := t.TempDir()
	const token = "ghp_SUPER_SECRET_VALUE_1234567890"

	// "push" isn't $1 here: with token auth, the real argv is "-c http.extraheader=... push origin
	// HEAD" — "push" is the 3rd positional. Match it anywhere in argv instead of assuming a
	// position.
	script := `#!/bin/sh
case " $@ " in
  *" push "*)
    echo "push failed: simulated" >&2
    exit 1
    ;;
esac
exit 0
`
	fakeGit := filepath.Join(binDir, "git")
	if err := os.WriteFile(fakeGit, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("GITHUB_TOKEN", token)

	cfg := Git{Root: repoDir, GitHubToken: true}
	err := push(context.Background(), cfg)
	if err == nil {
		t.Fatal("expected push to fail (fake git exits 1 on push)")
	}

	errText := err.Error()
	if strings.Contains(errText, token) {
		t.Fatalf("raw token leaked into push error: %v", err)
	}
	// The actual leak vector the review found: the base64-encoded header, constructed the same
	// way push() builds it, must not survive into the error either.
	encodedHeader := base64.StdEncoding.EncodeToString([]byte("x-access-token:" + token))
	if strings.Contains(errText, encodedHeader) {
		t.Fatalf("base64-encoded auth header leaked into push error (the actual production leak vector): %v", err)
	}
	if !strings.Contains(errText, "[REDACTED]") {
		t.Fatalf("expected a [REDACTED] placeholder in the error, got: %v", err)
	}
}

func TestRedactSlice(t *testing.T) {
	in := []string{"-c", "http.extraheader=AUTHORIZATION: basic abc123secret", "push"}
	out := redactSlice(in, "abc123secret")
	joined := strings.Join(out, " ")
	if strings.Contains(joined, "abc123secret") {
		t.Fatalf("secret survived redaction: %q", joined)
	}
	if !strings.Contains(joined, "[REDACTED]") {
		t.Fatalf("expected [REDACTED] placeholder, got: %q", joined)
	}
}

// A repository that does not share never pushes, also not the commit an earlier call left ahead of
// its upstream (persist.share false; coordination's lanes/ saw a push to a remote that does not exist).
func TestCommitAndPush_NeverPushesWhenNotSharing(t *testing.T) {
	repoDir := t.TempDir()
	binDir := t.TempDir()
	pushLog := filepath.Join(binDir, "push.log")
	script := `#!/bin/sh
if [ "$1" = "push" ]; then
  echo "$@" >> "` + pushLog + `"
fi
if [ "$1" = "rev-parse" ]; then
  if [ "$2" = "HEAD" ]; then echo "deadbeefdeadbeefdeadbeefdeadbeefdeadbeef"; else echo "0000000000000000000000000000000000000000"; fi
fi
exit 0
`
	if err := os.WriteFile(filepath.Join(binDir, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	cfg := Git{Root: repoDir, Commit: true, Push: false, SessionID: "session-1"}
	if _, err := CommitAndPush(context.Background(), cfg, []string{"already-committed.csv"}, "test"); err != nil {
		t.Fatalf("CommitAndPush: %v", err)
	}
	if _, err := os.Stat(pushLog); err == nil {
		t.Fatal("git push was invoked although Push is false")
	}
}

// A lock held by a git outside the cockpit (a person's, an editor's) is waited out, not reported as
// a failed commit: the first commit meets index.lock, the next try commits.
func TestCommitAndPush_WaitsOutALockAnotherGitHolds(t *testing.T) {
	repoDir := t.TempDir()
	binDir := t.TempDir()
	tried := filepath.Join(binDir, "tried")
	script := `#!/bin/sh
for a in "$@"; do
  if [ "$a" = "commit" ]; then
    if [ ! -f "` + tried + `" ]; then
      touch "` + tried + `"
      echo "fatal: Unable to create '/x/.git/index.lock': File exists." >&2
      exit 128
    fi
    exit 0
  fi
done
if [ "$1" = "diff" ]; then
  for a in "$@"; do if [ "$a" = "--name-only" ]; then shift $(($#-1)); printf '%s\0' "$1"; exit 0; fi; done
  exit 1
fi
if [ "$1" = "rev-parse" ]; then echo "deadbeefdeadbeefdeadbeefdeadbeefdeadbeef"; fi
exit 0
`
	if err := os.WriteFile(filepath.Join(binDir, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	sha, err := CommitAndPush(context.Background(), Git{Root: repoDir, Commit: true, SessionID: "session-1"}, []string{"a.csv"}, "test")
	if err != nil || sha == "" {
		t.Fatalf("want the commit made on the second try: %q %v", sha, err)
	}
}

// A store's own lock or temporary file that vanishes while git add reads the registry directory
// (another writer removed it) is tried again, not reported as a failed commit.
func TestCommitAndPush_TriesAgainWhenAFileVanishesUnderAdd(t *testing.T) {
	repoDir := t.TempDir()
	binDir := t.TempDir()
	tried := filepath.Join(binDir, "tried")
	script := `#!/bin/sh
if [ "$1" = "add" ]; then
  if [ ! -f "` + tried + `" ]; then
    touch "` + tried + `"
    echo "fatal: unable to stat 'registry/nekton/.objects.lock': No such file or directory" >&2
    exit 128
  fi
  exit 0
fi
if [ "$1" = "diff" ]; then
  for a in "$@"; do if [ "$a" = "--name-only" ]; then shift $(($#-1)); printf '%s\0' "$1"; exit 0; fi; done
  exit 1
fi
if [ "$1" = "rev-parse" ]; then echo "deadbeefdeadbeefdeadbeefdeadbeefdeadbeef"; fi
exit 0
`
	if err := os.WriteFile(filepath.Join(binDir, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	if sha, err := CommitAndPush(context.Background(), Git{Root: repoDir, Commit: true, SessionID: "session-1"}, []string{".kton/nekton"}, "test"); err != nil || sha == "" {
		t.Fatalf("want the add tried again and the commit made: %q %v", sha, err)
	}
}

// git reads a path after `--` as pathspec magic unless told otherwise: ':(top).kton/local' would
// stage the checkout's identity. Every git call here runs with literal pathspecs, so such a path
// names a file of that name, which does not exist, and nothing is committed — with no .gitignore
// to help (kton-review L1 on #143). The cockpit refuses the path before this as well.
func TestCommitAndPush_PathspecMagicIsReadLiterally(t *testing.T) {
	dir := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		c := exec.Command("git", args...)
		c.Dir = dir
		out, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	git("init", "--quiet")
	git("-c", "user.name=t", "-c", "user.email=t@x", "commit", "--quiet", "--allow-empty", "-m", "init")
	os.MkdirAll(filepath.Join(dir, ".kton", "local"), 0o755)
	os.WriteFile(filepath.Join(dir, ".kton", "local", "identity.json"), []byte("{}"), 0o644)
	os.WriteFile(filepath.Join(dir, "out.txt"), []byte("x"), 0o644)

	cfg := Git{Root: dir, Commit: true, Push: false, SessionID: "session-1"}
	for _, p := range []string{":(top).kton/local", ":/.kton/local/identity.json", ":(glob).kton/loca[l]"} {
		CommitAndPush(context.Background(), cfg, []string{p}, "leak")
		if tracked := git("ls-files", "--", ".kton"); tracked != "" {
			t.Fatalf("%s staged %s", p, tracked)
		}
	}
	// The negative control: an ordinary path is committed.
	if _, err := CommitAndPush(context.Background(), cfg, []string{"out.txt"}, "fine"); err != nil {
		t.Fatalf("out.txt: %v", err)
	}
	if git("ls-files", "--", "out.txt") == "" {
		t.Fatal("out.txt was not committed")
	}
}

// A lock another git still holds when the wait runs out is ErrBusy: the repository is busy, not
// broken, so a caller can tell the two apart and try again (store.busy, SPEC §12.1).
func TestCommitAndPush_ALockHeldPastTheWaitIsBusy(t *testing.T) {
	defer SetLockWaitForTest(200 * time.Millisecond)()
	binDir := t.TempDir()
	script := `#!/bin/sh
for a in "$@"; do
  if [ "$a" = "commit" ]; then echo "fatal: Unable to create '/x/.git/index.lock': File exists." >&2; exit 128; fi
done
if [ "$1" = "diff" ]; then
  for a in "$@"; do if [ "$a" = "--name-only" ]; then shift $(($#-1)); printf '%s\0' "$1"; exit 0; fi; done
  exit 1
fi
exit 0
`
	if err := os.WriteFile(filepath.Join(binDir, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	_, err := CommitAndPush(context.Background(), Git{Root: t.TempDir(), Commit: true, SessionID: "session-1"}, []string{"a.csv"}, "test")
	if !errors.Is(err, ErrBusy) {
		t.Fatalf("want ErrBusy, got %v", err)
	}
}

// A write commits only its own staged files: a file staged by someone else stays staged and out of
// the commit, and a rename staged under the write's paths is committed whole, its deletion included
// (kton-review S1, T1, T2 on #163).
func TestCommitAndPush_CommitsOnlyTheWritesOwnStagedFiles(t *testing.T) {
	dir := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		c := exec.Command("git", args...)
		c.Dir = dir
		out, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "--quiet")
	os.MkdirAll(filepath.Join(dir, "reg"), 0o755)
	os.WriteFile(filepath.Join(dir, "reg", "a.txt"), []byte("a"), 0o644)
	os.WriteFile(filepath.Join(dir, "other.txt"), []byte("o"), 0o644)
	git("add", "--", "reg/a.txt")
	git("-c", "user.name=t", "-c", "user.email=t@x", "commit", "--quiet", "-m", "init")

	git("add", "--", "other.txt") // staged by someone else
	git("mv", "reg/a.txt", "reg/b.txt")
	cfg := Git{Root: dir, Commit: true, Push: false, SessionID: "session-1"}
	if _, err := CommitAndPush(context.Background(), cfg, []string{"reg"}, "the write"); err != nil {
		t.Fatal(err)
	}
	if got := git("show", "--name-status", "--format=", "HEAD"); strings.Contains(got, "other.txt") {
		t.Errorf("the write's commit carries another's staged file:\n%s", got)
	}
	if tree := git("ls-tree", "-r", "--name-only", "HEAD"); strings.Contains(tree, "reg/a.txt") || !strings.Contains(tree, "reg/b.txt") {
		t.Errorf("the rename was not committed whole; HEAD holds:\n%s", tree)
	}
	if staged := git("diff", "--cached", "--name-only"); staged != "other.txt" {
		t.Errorf("want only other.txt still staged, got:\n%s", staged)
	}
}

// A push to a remote that is not GitHub's never carries GITHUB_TOKEN or GH_TOKEN: only the GitHub host
// turns the token on (ADR-027).
func TestPush_SendsNoTokenUnlessTheGitHubHostAsks(t *testing.T) {
	repoDir := t.TempDir()
	binDir := t.TempDir()
	pushLog := filepath.Join(binDir, "push.log")
	script := `#!/bin/sh
echo "$@" >> "` + pushLog + `"
exit 0
`
	fakeGit := filepath.Join(binDir, "git")
	if err := os.WriteFile(fakeGit, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("GITHUB_TOKEN", "ghp_NOT_FOR_BITBUCKET")
	if err := push(context.Background(), Git{Root: repoDir}); err != nil {
		t.Fatalf("push: %v", err)
	}
	logged, err := os.ReadFile(pushLog)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(logged), "extraheader") || strings.Contains(string(logged), "AUTHORIZATION") {
		t.Fatalf("a push without GitHubToken sent the token header: %s", logged)
	}
}

// The kernel stores' lock and temporary files are never committed. A write whose claim another
// process already committed finds only a store's .objects.lock (or .tmp-…) under its registry
// directory: it commits nothing and does not fail, where it used to name the lock file in a commit
// that failed with nothing to commit once the file was gone (CI on #535). A write with real changes
// commits them without the lock file. A file of such a name the caller names itself is committed.
func TestCommitAndPush_NeverCommitsTheKernelsLockAndTemporaryFiles(t *testing.T) {
	dir := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		c := exec.Command("git", args...)
		c.Dir = dir
		out, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	write := func(rel, body string) {
		t.Helper()
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	git("init", "--quiet")
	write("reg/scope/claim.jsonl", "claim\n")
	git("add", "--", "reg")
	git("-c", "user.name=t", "-c", "user.email=t@x", "commit", "--quiet", "-m", "the claim, committed by another process")
	cfg := Git{Root: dir, Commit: true, Push: false, SessionID: "session-1"}
	transient := []string{"reg/.objects.lock", "reg/.material.lock", "reg/.obj-sha256_ab.lock", "reg/.seq.tmp", "reg/scope/.tmp-claim.jsonl-123"}

	head := git("rev-parse", "HEAD")
	// A store's lock file is there when git add reads the directory and gone when git commit runs:
	// nothing to commit, and no failure. A git in front of the real one removes it before a commit.
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	binDir := t.TempDir()
	lock := filepath.Join(dir, "reg", ".objects.lock")
	script := "#!/bin/sh\nfor a in \"$@\"; do [ \"$a\" = commit ] && rm -f '" + lock + "'; done\nexec '" + real + "' \"$@\"\n"
	if err := os.WriteFile(filepath.Join(binDir, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	path := os.Getenv("PATH")
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+path)
	write("reg/.objects.lock", "")
	if _, err := CommitAndPush(context.Background(), cfg, []string{"reg"}, "nothing of mine"); err != nil {
		t.Fatalf("a lock file that vanished before the commit failed the write: %v", err)
	}
	if got := git("rev-parse", "HEAD"); got != head {
		t.Errorf("a commit was made: %s", git("show", "--name-status", "--format=", "HEAD"))
	}
	os.Setenv("PATH", path)

	// Only the store's files are new under the directory: nothing is committed and nothing fails.
	for _, f := range transient {
		write(f, "")
	}
	if _, err := CommitAndPush(context.Background(), cfg, []string{"reg"}, "nothing of mine"); err != nil {
		t.Fatalf("a write with only the kernel's own files under its path failed: %v", err)
	}
	if got := git("rev-parse", "HEAD"); got != head {
		t.Errorf("a commit was made: %s", git("show", "--name-status", "--format=", "HEAD"))
	}
	if staged := git("diff", "--cached", "--name-only"); staged != "" {
		t.Errorf("left staged:\n%s", staged)
	}

	// Real changes beside them: the commit holds the changes and none of the store's files.
	write("reg/scope/claim.jsonl", "claim\nanother\n")
	write("reg/scope/new.jsonl", "new\n")
	if _, err := CommitAndPush(context.Background(), cfg, []string{"reg"}, "mine"); err != nil {
		t.Fatal(err)
	}
	if got := git("show", "--name-only", "--format=", "HEAD"); got != "reg/scope/claim.jsonl\nreg/scope/new.jsonl" {
		t.Errorf("want the two changed files committed and nothing else, got:\n%s", got)
	}
	if tracked := git("ls-files", "--", "reg"); strings.Contains(tracked, "lock") || strings.Contains(tracked, "tmp") {
		t.Errorf("a kernel file is tracked:\n%s", tracked)
	}

	// Named by the caller, a file of such a name is the caller's own and is committed.
	write("app/.cache.lock", "mine")
	if _, err := CommitAndPush(context.Background(), cfg, []string{"app/.cache.lock"}, "named"); err != nil {
		t.Fatal(err)
	}
	if got := git("show", "--name-only", "--format=", "HEAD"); got != "app/.cache.lock" {
		t.Errorf("want the named file committed, got:\n%s", got)
	}
}

func TestKernelTransient(t *testing.T) {
	for f, want := range map[string]bool{
		".kton/nekton/.objects.lock":               true,
		".kton/plankton/.peers.lock":               true,
		".kton/plankton/.obj-sha256_ab.lock":       true,
		".kton/nekton/.seq.tmp":                    true,
		".kton/nekton/objects/x/.tmp-a.jsonl-1234": true,
		".kton/nekton/.seq":                        false,
		".kton/nekton/objects/x/a.nekton.jsonl":    false,
		"renv.lock":                                false,
		"data/out.tmp":                             false,
		".kton/plankton/objects/sha256/abc.json":   false,
	} {
		if got := kernelTransient(f); got != want {
			t.Errorf("kernelTransient(%q) = %v, want %v", f, got, want)
		}
	}
}

// A git that talks to the remote gives each address of the host 10 s to answer, so a push reaches the next address
// before pushWait ends it. An ssh command somebody chose, in the environment or in the repository's configuration, stays.
func TestRemoteGit_SSHLeavesAnAddressThatDoesNotAnswer(t *testing.T) {
	bin, root := t.TempDir(), t.TempDir()
	said := filepath.Join(bin, "said")
	// an ssh that writes down how it was called
	for _, name := range []string{"ssh", "own-ssh"} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\necho \"${0##*/} $*\" >> '"+said+"'\nexit 1\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	empty := filepath.Join(bin, "gitconfig")
	if err := os.WriteFile(empty, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("GIT_CONFIG_GLOBAL", empty)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	unset := func(name string) {
		t.Setenv(name, "") // put back after the test; git takes an empty one for a command
		_ = os.Unsetenv(name)
	}
	unset("GIT_SSH")
	unset("GIT_SSH_COMMAND")
	git := func(args ...string) {
		t.Helper()
		if out, err := run(context.Background(), root, "git", args...); err != nil {
			t.Fatal(out, err)
		}
	}
	git("init", "-q", "-b", "main")
	git("-c", "user.name=t", "-c", "user.email=t@example.org", "commit", "-q", "--allow-empty", "-m", "one")
	git("remote", "add", "origin", "ssh://git@host.invalid/repo.git")
	called := func() string {
		t.Helper()
		_ = os.Remove(said)
		if err := push(context.Background(), Git{Root: root, Commit: true, Push: true}); err == nil {
			t.Fatal("the push reached a host that does not exist")
		}
		b, err := os.ReadFile(said)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	if got := called(); !strings.HasPrefix(got, "ssh ") || !strings.Contains(got, "ConnectTimeout=10") {
		t.Errorf("ssh was called as %q, want a ConnectTimeout of 10", got)
	}
	t.Setenv("GIT_SSH_COMMAND", "own-ssh -i key")
	if got := called(); !strings.HasPrefix(got, "own-ssh -i key") || strings.Contains(got, "ConnectTimeout") {
		t.Errorf("the ssh command of the environment is not kept: %q", got)
	}
	unset("GIT_SSH_COMMAND")
	git("config", "core.sshCommand", "own-ssh -i deploy")
	if got := called(); !strings.HasPrefix(got, "own-ssh -i deploy") || strings.Contains(got, "ConnectTimeout") {
		t.Errorf("the repository's own ssh command is not kept: %q", got)
	}
}
