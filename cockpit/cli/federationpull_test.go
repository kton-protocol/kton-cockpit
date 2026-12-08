package cli

import (
	"encoding/json"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/source"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// cockpit federation pull is cockpit.PullSources printed: one line per source it pulled, the sources that
// failed named in the error (exit 1), one source by name, and a name that is no pullable source refused.
func TestFederationPull_PrintsWhatPullSourcesDid(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	git := func(dir string, args ...string) {
		t.Helper()
		c := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@t"}, args...)...)
		c.Dir = dir
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	shared := filepath.Join(t.TempDir(), "shared.git")
	git("", "init", "--quiet", "--bare", "-b", "main", shared)
	work := t.TempDir()
	git(work, "init", "--quiet", "-b", "persona/b")
	git(work, "commit", "--quiet", "--allow-empty", "-m", "b")
	git(work, "push", "--quiet", shared, "HEAD:refs/heads/persona/b")
	r := testrepo.New(t)
	raw := r.Config(t).Raw
	for _, s := range []map[string]string{{"name": "c", "remote": filepath.Join(t.TempDir(), "gone.git"), "branch": "persona/c"},
		{"name": "b", "remote": shared, "branch": "persona/b"}} {
		var spec source.Spec
		b, _ := json.Marshal(s)
		if err := json.Unmarshal(b, &spec); err != nil {
			t.Fatal(err)
		}
		raw.Federation.Sources = append(raw.Federation.Sources, spec)
	}
	r.WriteConfig(t, raw)

	out, code := r.Cockpit(t, "federation", "pull")
	if code == 0 || !strings.Contains(out, "now at") || !strings.Contains(out, "source c") {
		t.Fatalf("want b pulled and c named failed (exit %d):\n%s", code, out)
	}
	if out, code := r.Cockpit(t, "federation", "pull", "b"); code != 0 || !strings.Contains(out, "up to date") {
		t.Fatalf("federation pull b (exit %d):\n%s", code, out)
	}
	if out, code := r.Cockpit(t, "federation", "pull", "nosuch"); code == 0 || !strings.Contains(out, "no source to pull named nosuch") {
		t.Fatalf("federation pull nosuch (exit %d):\n%s", code, out)
	}
}
