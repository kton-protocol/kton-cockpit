package source

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// remoteWithBranches is a bare repository whose branches each hold a participant's registry.
func remoteWithBranches(t *testing.T, branches ...string) (bare, work string) {
	t.Helper()
	base := t.TempDir()
	bare, work = filepath.Join(base, "remote.git"), filepath.Join(base, "work")
	g := func(dir string, args ...string) {
		t.Helper()
		if out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t"}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	g(base, "init", "-q", "--bare", "-b", "main", bare)
	g(base, "init", "-q", "-b", "main", work)
	g(work, "remote", "add", "origin", bare)
	os.WriteFile(filepath.Join(work, "README"), nil, 0o644)
	g(work, "add", "-A")
	g(work, "commit", "-qm", "main")
	g(work, "push", "-q", "origin", "main")
	for _, b := range branches {
		g(work, "checkout", "-q", "-b", b, "main")
		os.MkdirAll(filepath.Join(work, ".kton", "plankton"), 0o755)
		os.WriteFile(filepath.Join(work, ".kton", "plankton", b[strings.LastIndex(b, "/")+1:]), []byte(b), 0o644)
		g(work, "add", "-A")
		g(work, "commit", "-qm", b)
		g(work, "push", "-q", "origin", b)
	}
	return bare, work
}

func branchSpec(t *testing.T, name, remote, branch string) Spec {
	t.Helper()
	b, _ := json.Marshal(map[string]string{"name": name, "remote": remote, "branch": branch})
	var s Spec
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatal(err)
	}
	return s
}

// countFetches counts what goes to the remote (fetch) for the rest of the test.
func countFetches(t *testing.T) *int32 {
	var n int32
	was := gitRun
	gitRun = func(ctx context.Context, args ...string) (string, error) {
		for _, a := range args {
			if a == "fetch" || a == "clone" {
				atomic.AddInt32(&n, 1)
				break
			}
		}
		return was(ctx, args...)
	}
	t.Cleanup(func() { gitRun = was })
	return &n
}

// SPEC §9.8 (ADR-027): two sources naming two branches of one remote are read directly, each its own
// branch, from one bare repository fetched once; a pull fetches it once more and moves both.
func TestGit_TwoBranchesOfOneRemoteShareOneFetch(t *testing.T) {
	bare, work := remoteWithBranches(t, "persona/a", "persona/b")
	base := t.TempDir()
	shared := filepath.Join(base, "remotes")
	specs := []Spec{branchSpec(t, "a", bare, "persona/a"), branchSpec(t, "b", bare, "persona/b")}
	if specs[0].Kind != "git" {
		t.Fatalf("a source naming a remote and no kind is kind %q, want git", specs[0].Kind)
	}
	fetches := countFetches(t)

	ctx := WithShared(context.Background(), shared)
	for _, s := range specs {
		regs, err := gitKind{}.Fetch(ctx, s, "", filepath.Join(base, "sources", s.Name))
		if err != nil || len(regs) != 1 {
			t.Fatalf("%s: %v %v", s.Name, regs, err)
		}
		if _, err := os.Stat(filepath.Join(regs[0].PlanktonDir, s.Name)); err != nil {
			t.Fatalf("source %s does not read its own branch: %v", s.Name, err)
		}
	}
	if *fetches != 1 {
		t.Fatalf("two sources on one remote fetched %d times, want once", *fetches)
	}
	if entries, _ := os.ReadDir(shared); len(entries) != 1 {
		t.Fatalf("%d bare repositories for one remote, want one", len(entries))
	}

	// Both branches move upstream; one pull round fetches once and moves both checkouts.
	for _, b := range []string{"persona/a", "persona/b"} {
		for _, args := range [][]string{{"checkout", "-q", b}, {"commit", "-q", "--allow-empty", "-m", "more"}, {"push", "-q", "origin", b}} {
			if out, err := exec.Command("git", append([]string{"-C", work, "-c", "user.name=t", "-c", "user.email=t@t"}, args...)...).CombinedOutput(); err != nil {
				t.Fatalf("%v: %s", args, out)
			}
		}
	}
	ctx = WithShared(context.Background(), shared)
	for _, s := range specs {
		was, now, err := gitKind{}.Pull(ctx, s, "", filepath.Join(base, "sources", s.Name))
		if err != nil || was == now || now == "" {
			t.Fatalf("pull %s: was %s now %s, %v", s.Name, was, now, err)
		}
		out, _ := exec.Command("git", "--git-dir", bare, "rev-parse", "persona/"+s.Name).Output()
		if strings.TrimSpace(string(out)) != now {
			t.Fatalf("source %s is at %s, its branch at %s", s.Name, now, out)
		}
	}
	if *fetches != 2 {
		t.Fatalf("a pull of two sources on one remote fetched %d times in all, want 2 (one per round)", *fetches)
	}
}

// A source naming a branch the remote does not have is said, not read as empty.
func TestGit_ABranchTheRemoteLacksIsSaid(t *testing.T) {
	bare, _ := remoteWithBranches(t, "persona/a")
	_, err := gitKind{}.Fetch(context.Background(), branchSpec(t, "x", bare, "persona/x"), "", t.TempDir())
	if err == nil || !strings.Contains(err.Error(), "no branch persona/x") {
		t.Fatalf("a missing branch was not said: %v", err)
	}
}

func TestGit_ValidateTheBranchShape(t *testing.T) {
	for _, b := range map[string]map[string]string{
		"url and remote": {"name": "x", "kind": "git", "url": "/a", "remote": "/a"},
		"option remote":  {"name": "x", "remote": "--upload-pack=x"},
		"option branch":  {"name": "x", "remote": "/a", "branch": "-f"},
	} {
		raw, _ := json.Marshal(b)
		var s Spec
		json.Unmarshal(raw, &s)
		if err := (gitKind{}).Validate(s); err == nil {
			t.Errorf("%v was accepted", b)
		}
	}
}

// A listener's git never prompts: GIT_TERMINAL_PROMPT=0, and ssh in batch mode unless an ssh command is
// already set (kton-review F1 on #447). Without the mark, git runs with the environment as it is.
func TestNonInteractive_TurnsPromptsOff(t *testing.T) {
	t.Setenv("GIT_SSH_COMMAND", "")
	t.Setenv("GIT_SSH", "")
	empty := filepath.Join(t.TempDir(), "empty")
	if err := os.WriteFile(empty, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", empty) // this machine's own core.sshCommand must not decide the test
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Chdir(t.TempDir())
	env := strings.Join(nonInteractiveEnv(nil), "\n")
	if !strings.Contains(env, "GIT_TERMINAL_PROMPT=0") || !strings.Contains(env, "GIT_SSH_COMMAND=ssh -o BatchMode=yes -o ConnectTimeout=8") {
		t.Fatalf("want prompts off and ssh in batch mode: %q", env)
	}
	t.Setenv("GIT_SSH_COMMAND", "my-ssh")
	if env := strings.Join(nonInteractiveEnv(nil), "\n"); strings.Contains(env, "BatchMode") {
		t.Errorf("an ssh command already set is replaced: %q", env)
	}
	// A core.sshCommand in git's configuration (a deploy key) is kept too: git would prefer ours over it.
	t.Setenv("GIT_SSH_COMMAND", "")
	cfg := filepath.Join(t.TempDir(), "gitconfig")
	if err := os.WriteFile(cfg, []byte("[core]\n\tsshCommand = ssh -i deploy_key\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", cfg)
	if env := strings.Join(nonInteractiveEnv(nil), "\n"); strings.Contains(env, "GIT_SSH_COMMAND") || !strings.Contains(env, "GIT_TERMINAL_PROMPT=0") {
		t.Errorf("a configured core.sshCommand is overridden, or prompts are on: %q", env)
	}
	if nonInteractive(context.Background()) || !nonInteractive(NonInteractive(context.Background())) {
		t.Error("the mark is not read back")
	}
}

// SPEC §9.8: a remote that does not answer ends the pull of its sources after FetchTimeout, once for all sources on
// that repository, and one that answers the fetch but not the question for its default branch holds the pull no longer
// than SetHeadTimeout. A pull holds the lock every read waits for (found in use: one such call blocked a folder's reads
// for more than two minutes).
func TestGit_ARemoteThatDoesNotAnswerIsBounded(t *testing.T) {
	bare, _ := remoteWithBranches(t, "persona/a", "persona/b")
	base := t.TempDir()
	shared := filepath.Join(base, "remotes")
	specs := []Spec{branchSpec(t, "a", bare, "persona/a"), branchSpec(t, "b", bare, "persona/b")}
	cache := func(s Spec) string { return filepath.Join(base, "sources", s.Name) }
	ctx := WithShared(context.Background(), shared)
	for _, s := range specs { // the copies are there
		if _, err := (gitKind{}).Fetch(ctx, s, "", cache(s)); err != nil {
			t.Fatal(err)
		}
	}
	defer func(f, h time.Duration) { FetchTimeout, SetHeadTimeout = f, h }(FetchTimeout, SetHeadTimeout)

	t.Run("the default branch", func(t *testing.T) {
		SetHeadTimeout = 300 * time.Millisecond
		was := gitRun
		defer func() { gitRun = was }()
		asked := 0
		gitRun = func(ctx context.Context, args ...string) (string, error) {
			if len(args) > 3 && args[3] == "set-head" {
				asked++
				select {
				case <-ctx.Done():
				case <-time.After(20 * time.Second):
					t.Error("the question for the default branch has no bound")
				}
				return "", ctx.Err()
			}
			return was(ctx, args...)
		}
		ctx := WithShared(context.Background(), shared)
		for _, s := range specs {
			if _, _, err := (gitKind{}).Pull(ctx, s, "", cache(s)); err != nil {
				t.Errorf("%s: the fetch worked, so the pull does: %v", s.Name, err)
			}
		}
		if asked != 1 {
			t.Errorf("asked for the default branch %d times, want once", asked)
		}
	})

	t.Run("the fetch", func(t *testing.T) {
		cfg := filepath.Join(t.TempDir(), "gitconfig")
		if err := os.WriteFile(cfg, []byte("[url \"ssh://stalled.invalid/x.git\"]\n\tinsteadOf = "+bare+"\n\tinsteadOf = file://"+bare+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Setenv("GIT_CONFIG_GLOBAL", cfg)
		t.Setenv("GIT_SSH_COMMAND", "sh -c 'exec sleep 30' --")
		FetchTimeout = 500 * time.Millisecond
		fetches := countFetches(t)
		start := time.Now()
		ctx := WithShared(context.Background(), shared)
		for _, s := range specs {
			if _, _, err := (gitKind{}).Pull(ctx, s, "", cache(s)); err == nil || !strings.Contains(err.Error(), "timed out") {
				t.Errorf("%s: want the pull to time out, got %v", s.Name, err)
			}
		}
		if d := time.Since(start); d > 15*time.Second {
			t.Errorf("the pull took %s", d)
		}
		if *fetches != 1 {
			t.Errorf("two sources on one remote that does not answer: %d fetches, want one", *fetches)
		}
		if _, err := (gitKind{}).Fetch(WithShared(context.Background(), shared), specs[0], "", cache(specs[0])); err != nil {
			t.Errorf("the copy is still read as it was: %v", err)
		}
	})
}

// A git that a limit can end never prompts (ended at a prompt, its helper goes on reading the terminal and the next
// line typed goes to the remote as the password). A person at a terminal is asked by a second fetch without a limit;
// nobody else gets one, and neither does a remote that did not answer. The first fetch has no limit.
func TestGit_ABoundedGitNeverPrompts(t *testing.T) {
	bare, _ := remoteWithBranches(t, "persona/a")
	base := t.TempDir()
	shared := filepath.Join(base, "remotes")
	spec, cache := branchSpec(t, "a", bare, "persona/a"), filepath.Join(base, "sources", "a")
	was, wasTerm, wasFetch := gitRun, atTerminal, FetchTimeout
	defer func() { gitRun, atTerminal, FetchTimeout = was, wasTerm, wasFetch }()

	var calls []string
	answer := func(ctx context.Context) error { return nil }
	gitRun = func(ctx context.Context, args ...string) (string, error) {
		verb := gitVerb(args)
		if verb != "fetch" && verb != "remote" || args[len(args)-1] != "origin" && args[len(args)-1] != "--auto" {
			return was(ctx, args...)
		}
		_, bounded := ctx.Deadline()
		calls = append(calls, fmt.Sprintf("%s bounded=%t prompts=%t", verb, bounded, !nonInteractive(ctx)))
		if verb == "fetch" {
			if err := answer(ctx); err != nil {
				return "", err
			}
		}
		return was(ctx, args...)
	}
	pull := func(ctx context.Context) (string, error) {
		calls = nil
		_, _, err := gitKind{}.Pull(WithShared(ctx, shared), spec, "", cache)
		return strings.Join(calls, "; "), err
	}
	wantsPassword := func(ctx context.Context) error {
		if nonInteractive(ctx) {
			return errors.New("git fetch: terminal prompts disabled")
		}
		return nil
	}
	const (
		quiet, asks = "fetch bounded=true prompts=false", "fetch bounded=false prompts=true"
		head        = "remote bounded=true prompts=false"
	)
	for _, c := range []struct {
		name     string
		terminal bool
		ctx      context.Context
		answer   func(context.Context) error
		want     string
		err      string
	}{
		{"the first fetch", true, context.Background(), answer, asks + "; " + head, ""},
		{"a later one", true, context.Background(), answer, quiet + "; " + head, ""},
		{"a password, a person", true, context.Background(), wantsPassword, quiet + "; " + asks + "; " + head, ""},
		{"a password, a window", false, context.Background(), wantsPassword, quiet, "prompts disabled"},
		{"a password, a listener", true, NonInteractive(context.Background()), wantsPassword, quiet, "prompts disabled"},
		{"no answer, a person", true, context.Background(), func(ctx context.Context) error {
			<-ctx.Done()
			return errors.New("git fetch: timed out")
		}, quiet, "timed out after 200ms; run by hand it has no limit: git --git-dir " + shared},
	} {
		t.Run(c.name, func(t *testing.T) {
			atTerminal, answer = func() bool { return c.terminal }, c.answer
			if c.err != "" && strings.HasPrefix(c.err, "timed out") {
				FetchTimeout = 200 * time.Millisecond
			}
			got, err := pull(c.ctx)
			if got != c.want {
				t.Errorf("git ran\n  %s\nwant\n  %s", got, c.want)
			}
			if (err == nil) != (c.err == "") || err != nil && !strings.Contains(err.Error(), c.err) {
				t.Errorf("error %v, want %q", err, c.err)
			}
		})
	}
}
