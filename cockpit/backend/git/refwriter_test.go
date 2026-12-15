package git_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/backend"
	"github.com/kton-protocol/kton-cockpit/cockpit/backend/git"
	"github.com/kton-protocol/kton-cockpit/cockpit/backend/local"
)

func writeIn(t *testing.T, dir, rel, content string) {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// ADR-034 item 1: Base fetches another branch and extracts named paths of its head; Write commits files onto it
// without checking it out, adding and replacing, never removing, never a store's local file, and pushes without
// force. The checkout's own branch, index and working tree are untouched.
func TestRefWriter_WritesOntoAnotherBranchWithoutCheckingItOut(t *testing.T) {
	ctx := context.Background()
	c := newCheckout(t, plainPath)
	writeIn(t, c.Dir, ".kton/plankton/objects/a.json", "a\n")
	run(t, c.Dir, "add", ".")
	run(t, c.Dir, "commit", "--quiet", "-m", "a")
	run(t, c.Dir, "push", "--quiet", "origin", "HEAD:main")
	run(t, c.Dir, "checkout", "--quiet", "-b", "user-a")
	r := repo(t, c.Dir, map[string]string{"remote": c.Bare})
	ownHead, ownStatus := run(t, c.Dir, "rev-parse", "HEAD"), run(t, c.Dir, "status", "--porcelain")

	if base, err := (git.Backend{}).Base(ctx, r, "nothing-here", []string{".kton/plankton"}, t.TempDir()); err != nil || base != "" {
		t.Fatalf("a branch the remote lacks: %q %v", base, err)
	}
	dir := t.TempDir()
	base, err := git.Backend{}.Base(ctx, r, "main", []string{".kton/plankton"}, dir)
	if err != nil || base != remoteMain(t, c) {
		t.Fatalf("base %q, %v", base, err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".kton/plankton/objects/a.json")); err != nil {
		t.Fatalf("the path was not extracted: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "README")); err == nil {
		t.Error("a path not named was extracted")
	}
	if commit, err := (git.Backend{}).Write(ctx, r, "main", base, dir, []string{".kton/plankton"}, "nothing"); err != nil || commit != "" {
		t.Fatalf("an unchanged tree: %q %v", commit, err)
	}
	os.Remove(filepath.Join(dir, ".kton/plankton/objects/a.json")) // gone here: still not removed there
	writeIn(t, dir, ".kton/plankton/objects/b.json", "b\n")
	for _, local := range []string{".kton/plankton/.seq", ".kton/plankton/peers.json", ".kton/plankton/.objects.lock", ".kton/plankton/objects/.tmp-b-1"} {
		writeIn(t, dir, local, "local\n")
	}
	writeIn(t, dir, ".kton/blobs/ab/abc", "blob\n")
	writeIn(t, dir, "elsewhere", "not named\n")
	commit, err := git.Backend{}.Write(ctx, r, "main", base, dir, []string{".kton/plankton", ".kton/blobs"}, "records")
	if err != nil || commit == "" || remoteMain(t, c) != commit {
		t.Fatalf("write: %q %v (remote at %s)", commit, err, remoteMain(t, c))
	}
	files := strings.Split(run(t, "", "--git-dir", c.Bare, "ls-tree", "-r", "--name-only", "main"), "\n")
	want := []string{".kton/blobs/ab/abc", ".kton/plankton/objects/a.json", ".kton/plankton/objects/b.json", "README"}
	slices.Sort(files)
	if !slices.Equal(files, want) {
		t.Errorf("main holds %v, want %v", files, want)
	}
	if p := run(t, "", "--git-dir", c.Bare, "rev-parse", "main^"); p != base {
		t.Errorf("the commit's parent is %s, want the base %s", p, base)
	}
	if run(t, c.Dir, "rev-parse", "HEAD") != ownHead || run(t, c.Dir, "status", "--porcelain") != ownStatus ||
		run(t, c.Dir, "branch", "--show-current") != "user-a" {
		t.Error("the checkout's own branch, index or working tree changed")
	}
}

// The push is the lock (D2): a write onto a base the branch has moved from is refused Moved, never forced; a
// remote that refuses for its own reasons is a refusal without Moved.
func TestRefWriter_AMovedBranchIsRefusedMovedAndNeverForced(t *testing.T) {
	ctx := context.Background()
	c := newCheckout(t, plainPath)
	r := repo(t, c.Dir, map[string]string{"remote": c.Bare})
	dir := t.TempDir()
	base, err := git.Backend{}.Base(ctx, r, "main", nil, dir)
	if err != nil {
		t.Fatal(err)
	}
	moved := commitFile(t, c.Dir, "other")
	run(t, c.Dir, "push", "--quiet", "origin", "HEAD:main")
	writeIn(t, dir, ".kton/plankton/x", "x\n")
	_, err = git.Backend{}.Write(ctx, r, "main", base, dir, []string{".kton/plankton"}, "records")
	var rr *backend.RefRefusal
	if !errors.As(err, &rr) || !rr.Moved {
		t.Fatalf("want a RefRefusal with Moved, got %v", err)
	}
	if remoteMain(t, c) != moved {
		t.Fatal("the moved branch was overwritten")
	}

	hook := filepath.Join(c.Bare, "hooks", "pre-receive")
	if err := os.WriteFile(hook, []byte("#!/bin/sh\necho protected >&2\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	base, err = git.Backend{}.Base(ctx, r, "main", nil, dir)
	if err != nil {
		t.Fatal(err)
	}
	_, err = git.Backend{}.Write(ctx, r, "main", base, dir, []string{".kton/plankton"}, "records")
	if !errors.As(err, &rr) || rr.Moved || !strings.Contains(rr.Reason, "protected") {
		t.Fatalf("want a refusal without Moved naming the remote's reason, got %v", err)
	}
}

// Unshared: the commits the remote holds on no branch, after fetching the checkout's branch (ADR-029's gate).
func TestRefWriter_UnsharedIsWhatNoBranchOfTheRemoteHolds(t *testing.T) {
	ctx := context.Background()
	c := newCheckout(t, plainPath)
	r := repo(t, c.Dir, map[string]string{"remote": c.Bare})
	shared := run(t, c.Dir, "rev-parse", "HEAD")
	mine := commitFile(t, c.Dir, "mine")
	got, err := git.Backend{}.Unshared(ctx, r)
	if err != nil || !slices.Equal(got, []string{mine}) {
		t.Fatalf("unshared %v %v, want only %s (not %s)", got, err, mine, shared)
	}
	run(t, c.Dir, "push", "--quiet", "origin", "HEAD:main")
	if got, err := (git.Backend{}).Unshared(ctx, r); err != nil || len(got) != 0 {
		t.Fatalf("after the push: %v %v", got, err)
	}
}

// local has no second ref: it does not implement the port, and persist.records is refused there (SPEC §12.1).
func TestRefWriter_OnlyGitHasIt(t *testing.T) {
	if _, ok := any(local.Backend{}).(backend.RefWriter); ok {
		t.Error("local implements RefWriter")
	}
	if _, ok := any(git.Backend{}).(backend.RefWriter); !ok {
		t.Error("git does not implement RefWriter")
	}
}
