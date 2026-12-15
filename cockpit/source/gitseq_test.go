package source

import (
	"context"
	"crypto/ed25519"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"kton.dev/plankton/core"
	"kton.dev/plankton/foton"
	pregistry "kton.dev/plankton/registry"
)

// A source whose writer does not commit its numbering (.seq, kton 15.12.) is numbered in the cache: the
// first read numbers what it holds, and a pull that brings a new record numbers that one too, in the same
// epoch, without moving any position handed out before. A follower from a cursor (ask feed, the listener)
// relies on exactly that.
func TestGit_ASourceWithoutItsNumberingIsNumberedInTheCache(t *testing.T) {
	ctx := context.Background()
	base := t.TempDir()
	bare, work := filepath.Join(base, "remote.git"), filepath.Join(base, "work")
	g := func(dir string, args ...string) {
		t.Helper()
		if out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t"}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	g(base, "init", "-q", "--bare", "-b", "main", bare)
	g(base, "init", "-q", "-b", "main", work)
	g(work, "remote", "add", "origin", bare)
	if err := os.MkdirAll(filepath.Join(work, ".kton", "plankton"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, ".kton", ".gitignore"), []byte("/plankton/.seq\n*.lock\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	publish := func(n string) string {
		t.Helper()
		env, id, err := foton.SignWith(foton.Spec{
			Inputs:   []foton.FileSpec{{Path: "in", Hash: core.HashBytes([]byte("in " + n))}},
			Outputs:  []foton.FileSpec{{Path: "out", Hash: core.HashBytes([]byte("out " + n))}},
			Protocol: &foton.ProtocolSpec{Kind: "test", Descriptor: map[string]any{"n": n}},
		}, priv)
		if err != nil {
			t.Fatal(err)
		}
		reg, err := pregistry.Open(filepath.Join(work, ".kton", "plankton"))
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := reg.Add(env); err != nil {
			t.Fatal(err)
		}
		g(work, "add", "-A")
		g(work, "commit", "-qm", n)
		g(work, "push", "-q", "origin", "main")
		return id
	}
	first := publish("first")
	if out, _ := exec.Command("git", "-C", work, "ls-files", ".kton/plankton/.seq").Output(); len(out) != 0 {
		t.Fatalf("the writer committed its numbering: %s", out)
	}

	spec, cache := branchSpec(t, "a", bare, "main"), t.TempDir()
	if _, err := (gitKind{}).Fetch(ctx, spec, "", cache); err != nil {
		t.Fatal(err)
	}
	seq := filepath.Join(cache, "clone", ".kton", "plankton", ".seq")
	if _, err := os.Stat(seq); err != nil {
		t.Fatalf("the first read did not number the source: %v", err)
	}
	before := core.ReadSeqMap(seq)
	if len(before.Seq) != 1 {
		t.Fatalf("want the one record numbered: %+v", before)
	}

	second := publish("second")
	if _, _, err := (gitKind{}).Pull(ctx, spec, "", cache); err != nil {
		t.Fatal(err)
	}
	after := core.ReadSeqMap(seq)
	if after.Epoch != before.Epoch {
		t.Errorf("the pull renumbered the source: epoch %s, was %s", after.Epoch, before.Epoch)
	}
	if len(after.Seq) != 2 {
		t.Errorf("the pulled record is not numbered: %+v (first %s, second %s)", after, first, second)
	}
	for k, pos := range before.Seq {
		if after.Seq[k] != pos {
			t.Errorf("a position handed out moved: %s %d -> %d", k, pos, after.Seq[k])
		}
	}

	// A read whose context ends while it looks at the clone (a listener's pass cut off by its deadline) fails,
	// and leaves the clone and its numbering as they were: it used to take the failed look for a clone that is
	// not this source and remove it, so the next read numbered the source under a new epoch and the listener
	// skipped all of it as renumbered (TestListen_PullsGitSourcesOnItsOwn, flaky under load).
	cut, cancel := context.WithCancel(ctx)
	defer cancel()
	was := gitRun
	t.Cleanup(func() { gitRun = was })
	gitRun = func(c context.Context, args ...string) (string, error) {
		if slices.Contains(args, "--git-common-dir") {
			cancel()
		}
		return was(c, args...)
	}
	if _, err := (gitKind{}).Fetch(cut, spec, "", cache); err == nil {
		t.Fatal("want a read whose context ended to fail")
	}
	gitRun = was
	if _, err := os.Stat(seq); err != nil {
		t.Fatalf("a read whose context ended removed the clone: %v", err)
	}
	if _, err := (gitKind{}).Fetch(ctx, spec, "", cache); err != nil {
		t.Fatal(err)
	}
	if again := core.ReadSeqMap(seq); again.Epoch != before.Epoch || len(again.Seq) != 2 {
		t.Errorf("the read after one cut off renumbered the source: epoch %s, was %s; %+v", again.Epoch, before.Epoch, again)
	}
}
