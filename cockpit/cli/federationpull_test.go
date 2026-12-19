package cli

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/source"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/config"
)

// cockpit federation pull is cockpit.PullSources printed: one line per source it pulled, the sources that
// failed named in the error (exit 1), one source by name, and a name that is no pullable source refused.
func TestFederationPull_PrintsWhatPullSourcesDid(t *testing.T) {
	r, _ := pullRepo(t)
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
	// sync pulls the sources too, and says so in their last pull. Its origin is the fixture's local bare
	// repository, named as given (no network).
	raw := r.Config(t).Raw
	if out, err := exec.Command("git", "-C", r.Root, "remote", "set-url", "origin", r.Origin).CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	raw.Repo = config.RepoRef{Remote: r.Origin}
	r.WriteConfig(t, raw)
	if out, code := r.Cockpit(t, "sync"); !strings.Contains(out, "source c") {
		t.Fatalf("sync: want c named failed (exit %d):\n%s", code, out)
	}
	var list []SourceStatus
	must(t, json.Unmarshal([]byte(cliOut(t, r, "federation", "list", "--json")), &list))
	if len(list) != 2 || list[1].Pull == nil || !list[1].Pull.OK || list[1].Pull.By != cockpit.PulledBySync {
		t.Errorf("after sync: want b's last pull by sync, got %+v", list)
	}
}

// pullRepo is a repository with two git sources: c, whose remote does not exist, and b, a branch of a local
// bare remote, which it returns. The source cache is the test's own.
func pullRepo(t *testing.T) (*testrepo.Repo, string) {
	t.Helper()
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
	// An empty registry, so the source can be read as well as pulled.
	for _, d := range []string{"plankton", "nekton"} {
		must(t, os.MkdirAll(filepath.Join(work, ".kton", d), 0o755))
		must(t, os.WriteFile(filepath.Join(work, ".kton", d, ".keep"), nil, 0o644))
	}
	git(work, "add", "-A")
	git(work, "commit", "--quiet", "-m", "b")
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
	return r, shared
}

// A pull's last attempt per source is in federation/list and `federation list --json` as pull, by the one
// Go API (cockpit.LastPulls), saying who pulled; a connection with events gets events/sourcePullFailed for
// a source whose pull failed, whichever process pulled it (SPEC §9.8, SPEC §12.5).
func TestServe_AFailedPullIsAnEventAndTheListingCarriesThePull(t *testing.T) {
	r, shared := pullRepo(t)
	if _, code := r.Cockpit(t, "federation", "pull"); code == 0 {
		t.Fatal("want the pull of c to fail")
	}
	var list []SourceStatus
	must(t, json.Unmarshal([]byte(cliOut(t, r, "federation", "list", "--json")), &list))
	if len(list) != 2 || list[0].Pull == nil || list[0].Pull.OK || list[0].Pull.Error == "" || list[0].Pull.By != cockpit.PulledByPull ||
		list[1].Pull == nil || !list[1].Pull.OK || list[1].Pull.Now == "" || list[1].Pull.By != cockpit.PulledByPull {
		t.Fatalf("federation list --json: want c failed and b pulled, by pull: %+v", list)
	}

	// A serve connection needs every source readable: c goes, b's remote goes after the connection started.
	raw := r.Config(t).Raw
	raw.Federation.Sources = raw.Federation.Sources[1:]
	r.WriteConfig(t, raw)
	r.Use(t)
	c := startServe(t)
	c.ok("initialize", map[string]any{"root": r.Root, "events": map[string]any{"intervalMs": 500}})
	var served []SourceStatus
	must(t, json.Unmarshal(c.ok("federation/list", nil), &served))
	if len(served) != 1 || served[0].Pull == nil || *served[0].Pull != *list[1].Pull {
		t.Fatalf("federation/list: want b's pull as federation list --json says it, got %+v", served)
	}
	must(t, os.RemoveAll(shared))
	if _, code := r.Cockpit(t, "federation", "pull"); code == 0 {
		t.Fatal("want the pull of b to fail once its remote is gone")
	}
	got := c.waitEvent("events/sourcePullFailed")
	var ev cockpit.SourcePullFailedEvent
	must(t, json.Unmarshal(got[len(got)-1].Params, &ev))
	if ev.Source != "b" || ev.Error == "" || ev.At == "" {
		t.Errorf("events/sourcePullFailed: want b with its error and time, got %s", got[len(got)-1].Params)
	}
	must(t, json.Unmarshal(c.ok("federation/list", nil), &served))
	if p := served[0].Pull; p == nil || p.OK || p.Error != ev.Error || p.At != ev.At || p.By != cockpit.PulledByPull {
		t.Errorf("federation/list: want the failed pull the event named, got %+v", p)
	}
}

// cliOut is what the cockpit binary printed to stdout.
func cliOut(t *testing.T, r *testrepo.Repo, args ...string) string {
	t.Helper()
	out, _, _ := r.CockpitSplit(t, args...)
	return out
}

// With only dir sources, federation pull names each as read in place and still refuses, with the refusal
// saying why there is nothing to pull; with no source at all the text is as before (SPEC §9.8).
func TestFederationPull_NamesADirSourceAsReadInPlace(t *testing.T) {
	r := testrepo.New(t)
	if out, code := r.Cockpit(t, "federation", "pull"); code == 0 || !strings.Contains(out, "no source to pull") || strings.Contains(out, "read in place") {
		t.Fatalf("no sources (exit %d):\n%s", code, out)
	}
	theirs := testrepo.NewLocal(t)
	if out, code := r.Cockpit(t, "federation", "add", "rcoon", theirs.Root); code != 0 {
		t.Fatalf("federation add (exit %d):\n%s", code, out)
	}
	for _, args := range [][]string{{"federation", "pull"}, {"federation", "pull", "rcoon"}} {
		stdout, stderr, code := r.CockpitSplit(t, args...)
		if code == 0 || !strings.Contains(stdout, "rcoon (dir): read in place, nothing to pull") ||
			!strings.Contains(stderr, "no source to pull") || !strings.Contains(stderr, "read in place") {
			t.Errorf("%v (exit %d):\nstdout:\n%s\nstderr:\n%s", args, code, stdout, stderr)
		}
	}
	// A name that is no source does not name the dir source as read in place.
	if stdout, stderr, code := r.CockpitSplit(t, "federation", "pull", "nosuch"); code == 0 ||
		strings.Contains(stdout, "rcoon") || strings.Contains(stderr, "read in place") {
		t.Errorf("pull nosuch (exit %d):\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
	}

	// The JSON form is unchanged: the refusal source.none, nothing printed about the dir source.
	stdout, _, code := r.CockpitSplit(t, "federation", "pull", "--json")
	if code == 0 || !strings.Contains(stdout, cockpit.CodeSourceNone) || strings.Contains(stdout, "read in place") {
		t.Errorf("federation pull --json (exit %d):\n%s", code, stdout)
	}
}

// federation add of a dir source does not point at federation pull, which has nothing to do for it; it
// says the folder is read in place.
func TestFederationAdd_ADirSourceIsNotToldToPull(t *testing.T) {
	r := testrepo.New(t)
	out, code := r.Cockpit(t, "federation", "add", "rcoon", testrepo.NewLocal(t).Root)
	if code != 0 || strings.Contains(out, "federation pull") || !strings.Contains(out, "read in place") {
		t.Fatalf("exit %d:\n%s", code, out)
	}
}
