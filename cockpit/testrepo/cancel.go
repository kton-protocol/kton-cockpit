package testrepo

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// CancelInCommit returns a context that is cancelled while git commits what a write stored: the next
// commit that stages a path under prefix waits in its pre-commit hook (git holds .git/index.lock by
// then), the context is cancelled, and a moment later the commit goes on. A write that persists under
// the caller's cancel has its git killed there, with the lock left behind; one that persists under
// cockpit.AfterStored commits (SPEC §6). Only the first such commit waits.
func (r *Repo) CancelInCommit(t *testing.T, prefix string) context.Context {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	marks := t.TempDir()
	hooks := filepath.Join(marks, "hooks")
	if err := os.MkdirAll(hooks, 0o755); err != nil {
		t.Fatal(err)
	}
	started, release := filepath.Join(marks, "started"), filepath.Join(marks, "go")
	hook := fmt.Sprintf(`#!/bin/sh
git diff --cached --name-only | grep -q '^%s' || exit 0
[ -e '%s' ] && exit 0
: > '%s'
i=0
while [ ! -e '%s' ] && [ $i -lt 600 ]; do sleep 0.05; i=$((i+1)); done
exit 0
`, prefix, started, started, release)
	if err := os.WriteFile(filepath.Join(hooks, "pre-commit"), []byte(hook), 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "-C", r.Root, "config", "core.hooksPath", hooks).CombinedOutput(); err != nil {
		t.Fatalf("git config core.hooksPath: %v: %s", err, out)
	}
	letGo := func() { _ = os.WriteFile(release, nil, 0o644) }
	t.Cleanup(func() {
		letGo()
		cancel()
		_ = exec.Command("git", "-C", r.Root, "config", "--unset", "core.hooksPath").Run()
	})
	go func() {
		for deadline := time.Now().Add(time.Minute); time.Now().Before(deadline) && ctx.Err() == nil; time.Sleep(10 * time.Millisecond) {
			if _, err := os.Stat(started); err == nil {
				cancel()
				// Long enough for a git under the cancelled context to be killed before the hook lets go.
				time.Sleep(300 * time.Millisecond)
				break
			}
		}
		letGo()
	}()
	return ctx
}

// CommittedWhole says a write left nothing behind: no git index lock, a commit since before, and nothing
// under the registries uncommitted.
func (r *Repo) CommittedWhole(t *testing.T, before string) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(r.Root, ".git", "index.lock")); err == nil {
		t.Errorf(".git/index.lock is left behind")
	}
	if r.HeadSHA(t) == before {
		t.Errorf("nothing was committed")
	}
	st, _ := exec.Command("git", "-C", r.Root, "status", "--porcelain", "--", ".kton/nekton", ".kton/plankton").Output()
	if s := strings.TrimSpace(string(st)); s != "" {
		t.Errorf("stored but not committed:\n%s", s)
	}
}
