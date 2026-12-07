package github

import (
	"context"
	"os/exec"
	"testing"
)

// The token goes with a push only when every URL the push goes to is on github.com: a pushurl to
// another place (here a local bare repository) gets none (ADR-027).
func TestPushesToGitHub_OnlyWhenEveryPushURLIs(t *testing.T) {
	dir := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		c := exec.Command("git", args...)
		c.Dir = dir
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	git("init", "--quiet")
	git("remote", "add", "origin", "git@github.com:o/r.git")
	if !pushesToGitHub(context.Background(), dir) {
		t.Fatal("a GitHub origin was not recognised")
	}
	git("remote", "set-url", "--push", "origin", "/srv/elsewhere.git")
	if pushesToGitHub(context.Background(), dir) {
		t.Fatal("the token would go to a push URL that is not GitHub's")
	}
}
