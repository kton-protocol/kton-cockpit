package testrepo

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/source"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
)

// The persona case (ADR-027, SPEC §9.8): each participant's registry is on its own branch of one
// shared remote, and a reader federates the others' branches directly, by remote and branch — no
// checkout of them, no copy, no script. Both records are read, from one bare repository.
func TestFederation_BranchesOfOneRemoteAreReadDirectly(t *testing.T) {
	ctx := context.Background()
	shared := filepath.Join(t.TempDir(), "lanes.git")
	if out, err := exec.Command("git", "init", "--quiet", "--bare", "-b", "main", shared).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	ids := map[string]string{}
	for _, branch := range []string{"persona/b", "persona/c"} {
		p := New(t)
		p.Write(t, "data/in.csv", "id\n"+branch+"\n")
		p.Write(t, "data/out.csv", "id\n"+branch+"!\n")
		pc := p.Config(t)
		a, err := binaries.New(pc).Author(ctx, binaries.AuthorInput{Inputs: []string{"data/in.csv"},
			Outputs: []string{"data/out.csv"}, Cmd: "shout", SignKey: pc.PlanktonKey})
		if err != nil {
			t.Fatal(err)
		}
		ids[branch] = a.ID
		for _, args := range [][]string{{"add", "-A", ".kton/plankton", ".kton/nekton"}, {"commit", "--quiet", "-m", branch},
			{"push", "--quiet", shared, "HEAD:refs/heads/" + branch}} {
			c := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@t"}, args...)...)
			c.Dir = p.Root
			if out, err := c.CombinedOutput(); err != nil {
				t.Fatalf("git %v: %v\n%s", args, err, out)
			}
		}
	}

	ours := New(t)
	oc := ours.Config(t)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	var specs []source.Spec
	for _, s := range []map[string]string{{"name": "b", "remote": shared, "branch": "persona/b"}, {"name": "c", "remote": shared, "branch": "persona/c"}} {
		var spec source.Spec
		raw, _ := json.Marshal(s)
		if err := json.Unmarshal(raw, &spec); err != nil {
			t.Fatal(err)
		}
		specs = append(specs, spec)
	}
	if err := source.Validate(specs); err != nil {
		t.Fatal(err)
	}
	oc.Raw.Federation.Sources = specs
	run := binaries.New(oc)
	for branch, id := range ids {
		if _, err := run.FotonByID(ctx, id); err != nil {
			t.Fatalf("the record on %s is not read: %v", branch, err)
		}
	}
	cache, _ := os.UserCacheDir()
	matches, _ := filepath.Glob(filepath.Join(cache, "kton-cockpit", "*", "remotes", "*.git"))
	if len(matches) != 1 {
		t.Fatalf("%d bare repositories for one remote, want one: %v", len(matches), matches)
	}
}
