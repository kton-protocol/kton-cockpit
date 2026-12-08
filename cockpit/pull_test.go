package cockpit

import (
	"context"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/source"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// pullFixture is a repository with three federation sources, in this order: c, a remote that does not exist;
// b, a branch of a local bare remote; d, a directory read in place. It returns the repository and a function that adds a
// commit to b's branch and returns it.
func pullFixture(t *testing.T) (*testrepo.Repo, func() string) {
	t.Helper()
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	git := func(dir string, args ...string) string {
		t.Helper()
		c := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@t"}, args...)...)
		c.Dir = dir
		out, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	shared := filepath.Join(t.TempDir(), "shared.git")
	git("", "init", "--quiet", "--bare", "-b", "main", shared)
	work := t.TempDir()
	git(work, "init", "--quiet", "-b", "persona/b")
	commit := func() string {
		git(work, "commit", "--quiet", "--allow-empty", "-m", "b")
		git(work, "push", "--quiet", shared, "HEAD:refs/heads/persona/b")
		return git(work, "rev-parse", "HEAD")
	}
	commit()
	r := testrepo.New(t)
	raw := r.Config(t).Raw
	for _, s := range []map[string]string{{"name": "c", "remote": filepath.Join(t.TempDir(), "gone.git"), "branch": "persona/c"},
		{"name": "b", "remote": shared, "branch": "persona/b"},
		{"name": "d", "kind": "dir", "path": testrepo.New(t).Root}} {
		var spec source.Spec
		b, _ := json.Marshal(s)
		if err := json.Unmarshal(b, &spec); err != nil {
			t.Fatal(err)
		}
		raw.Federation.Sources = append(raw.Federation.Sources, spec)
	}
	r.WriteConfig(t, raw)
	return r, commit
}

// PullSources pulls every source that can be pulled, and one that fails does not keep the others from it:
// the error names the one that failed, the answer holds the rest, and a source read in place is not pulled
// (SPEC §9.8, SPEC §12.7). A second pull with nothing new moves nothing; a new commit moves b.
func TestPullSources_PullsEveryPullableSourcePastAFailure(t *testing.T) {
	r, commit := pullFixture(t)
	c := New(Start{Dir: r.Root})
	ctx := context.Background()
	got, err := c.PullSources(ctx, "")
	if err == nil || !strings.Contains(err.Error(), "source c") || strings.Contains(err.Error(), "source b") {
		t.Fatalf("want the error to name c alone: %v", err)
	}
	if len(got) != 1 || got[0].Name != "b" || got[0].Now == "" || !got[0].Moved() {
		t.Fatalf("want b pulled to its head: %+v", got)
	}
	again, err := c.PullSources(ctx, "b")
	if err != nil || len(again) != 1 || again[0].Moved() || again[0].Now != got[0].Now {
		t.Fatalf("a second pull of b with nothing new: %+v, %v", again, err)
	}
	head := commit()
	moved, err := c.PullSources(ctx, "b")
	if err != nil || len(moved) != 1 || !moved[0].Moved() || moved[0].Now != head || moved[0].Was != got[0].Now {
		t.Fatalf("want b moved to %s: %+v, %v", head, moved, err)
	}
	if none, err := c.PullSources(ctx, "d"); err != nil || len(none) != 0 {
		t.Fatalf("a source read in place was pulled: %+v, %v", none, err)
	}
}
