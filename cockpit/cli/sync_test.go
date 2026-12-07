package cli

import (
	"encoding/json"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// cockpit sync brings in what another clone shared, through the backend — the command a participant
// runs instead of git pull, in whatever mode.
func TestSync_TakesInWhatAnotherCloneShared(t *testing.T) {
	r := testrepo.New(t)
	gitIn := func(dir string, args ...string) string {
		t.Helper()
		c := exec.Command("git", args...)
		c.Dir = dir
		out, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	// A local bare origin, named as given in repo.remote (ADR-027): the plain git backend binds any
	// remote, so the fixture needs no path that merely looks like github.com (kton-review F1 on #420).
	origin := filepath.Join(t.TempDir(), "origin.git")
	gitIn("", "clone", "--quiet", "--bare", r.Origin, origin)
	gitIn(r.Root, "remote", "set-url", "origin", origin)
	gitIn(r.Root, "remote", "set-url", "--push", "origin", origin)
	cfgPath := config.ConfigPath(r.Root)
	var cfg map[string]any
	if b, err := os.ReadFile(cfgPath); err != nil || json.Unmarshal(b, &cfg) != nil {
		t.Fatalf("reading %s: %v", cfgPath, err)
	}
	cfg["repo"] = map[string]any{"remote": origin}
	b, _ := json.MarshalIndent(cfg, "", "  ")
	if err := os.WriteFile(cfgPath, append(b, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(r.Root, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "--quiet", "-m", "repo.remote", "--", cfgPath)
	gitIn(r.Root, "push", "--quiet", "-u", "origin", "HEAD:main")
	other := filepath.Join(t.TempDir(), "other")
	gitIn("", "clone", "--quiet", origin, other)
	gitIn(other, "-c", "user.name=o", "-c", "user.email=o@x", "commit", "--quiet", "--allow-empty", "-m", "theirs")
	gitIn(other, "push", "--quiet", "origin", "HEAD")
	theirs := gitIn(other, "rev-parse", "HEAD")

	out, code := r.Cockpit(t, "sync")
	if code != 0 || !strings.Contains(out, "now at") {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	if head := gitIn(r.Root, "rev-parse", "HEAD"); head != theirs {
		t.Fatalf("after sync HEAD is %s, want %s", head, theirs)
	}
	// The negative control: nothing new, nothing moves.
	if out, code := r.Cockpit(t, "sync"); code != 0 || !strings.Contains(out, "up to date") {
		t.Fatalf("a second sync (exit %d):\n%s", code, out)
	}
	// The same answer for a program: one JSON list, the repository first (SPEC §6).
	stdout, stderr, code := r.CockpitSplit(t, "sync", "--json")
	var got []map[string]string
	if code != 0 || json.Unmarshal([]byte(stdout), &got) != nil || len(got) == 0 ||
		got[0]["name"] != "repository" || got[0]["now"] != theirs || got[0]["was"] != theirs {
		t.Fatalf("sync --json (exit %d):\n%s\nstderr:\n%s", code, stdout, stderr)
	}
}
