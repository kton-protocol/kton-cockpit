package buildgen

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// kton-review #680: --from a modified checkout stamps its commit with +dirty, a clean one without.
func TestRevision_AModifiedCheckoutIsDirty(t *testing.T) {
	dir := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "-q")
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git("add", ".")
	git("commit", "-q", "-m", "x")
	head := git("rev-parse", "HEAD")
	if got := revision(context.Background(), dir); got != head {
		t.Errorf("clean checkout: revision %q, want %q", got, head)
	}
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module y\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := revision(context.Background(), dir); got != head+"+dirty" {
		t.Errorf("modified checkout: revision %q, want %q", got, head+"+dirty")
	}
}
