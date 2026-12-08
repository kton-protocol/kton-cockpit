package cockpit

import (
	"context"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kton-protocol/kton-cockpit/cockpit/source"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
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

// PullSources records each source's last attempt in the source cache, outside the repository: when, ok or
// why not, where it was and is, and who pulled; a source read in place has none. The repository is left as
// it was (SPEC §9.8).
func TestPullSources_RecordsTheLastAttemptOutsideTheRepo(t *testing.T) {
	r, _ := pullFixture(t)
	c := New(Start{Dir: r.Root})
	status := func() string {
		t.Helper()
		out, err := exec.Command("git", "-C", r.Root, "status", "--porcelain", "--ignored").CombinedOutput()
		if err != nil {
			t.Fatalf("git status: %v\n%s", err, out)
		}
		return string(out)
	}
	before := status()
	got, _ := c.PullSources(PulledBy(context.Background(), PulledByPull), "")
	if len(got) != 1 {
		t.Fatalf("want b pulled: %+v", got)
	}
	pulls, err := c.LastPulls(context.Background())
	noErr(t, err)
	b, cc := pulls["b"], pulls["c"]
	if !b.OK || b.Error != "" || b.Was != "" || b.Now != got[0].Now || b.By != PulledByPull {
		t.Errorf("b: want ok, now %s, by pull, got %+v", got[0].Now, b)
	}
	if at, err := time.Parse(time.RFC3339Nano, b.At); err != nil || at.Location() != time.UTC || time.Since(at) > time.Minute {
		t.Errorf("b: at %q is no recent RFC 3339 UTC time: %v", b.At, err)
	}
	if cc.OK || cc.Error == "" || cc.By != PulledByPull || cc.At == "" {
		t.Errorf("c, whose remote is gone: want not ok with the error, got %+v", cc)
	}
	if _, ok := pulls["d"]; ok || len(pulls) != 2 {
		t.Errorf("a source read in place has no pull: %+v", pulls)
	}
	p, err := binaries.PullsFile(r.Config(t))
	noErr(t, err)
	if rel, err := filepath.Rel(r.Root, p); err == nil && !strings.HasPrefix(rel, "..") {
		t.Errorf("the pulls file %s is inside the repository %s", p, r.Root)
	}
	if after := status(); after != before {
		t.Errorf("the pull changed the repository:\nbefore %q\nafter  %q", before, after)
	}

	// Another caller, one source: only its record changes.
	_, err = c.PullSources(PulledBy(context.Background(), PulledByListen), "b")
	noErr(t, err)
	again := LastPulls(r.Config(t))
	if again["b"].By != PulledByListen || !again["b"].OK || again["b"].Was != got[0].Now || again["c"] != cc {
		t.Errorf("a listener's pull of b: want b by listen, c as it was, got %+v", again)
	}
	// A source no longer configured leaves the record at the next pull (kton-review N1 on #456).
	raw := r.Config(t).Raw
	kept := raw.Federation.Sources[:0]
	for _, s := range raw.Federation.Sources {
		if s.Name != "c" {
			kept = append(kept, s)
		}
	}
	raw.Federation.Sources = kept
	r.WriteConfig(t, raw)
	_, err = New(Start{Dir: r.Root}).PullSources(PulledBy(context.Background(), PulledByPull), "b")
	noErr(t, err)
	if after := LastPulls(r.Config(t)); len(after) != 1 || !after["b"].OK {
		t.Errorf("c removed from the configuration: want only b's record, got %+v", after)
	}
}
