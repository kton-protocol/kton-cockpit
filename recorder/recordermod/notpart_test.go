package recordermod

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/backend"
	"github.com/kton-protocol/kton-cockpit/cockpit/backend/local"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// heldStore stands for improve: it says of each path what it holds, and git has no say.
type heldStore struct{ backend.Backend }

func (heldStore) Bind(context.Context, backend.Repo) error { return nil }

var heldState func(path string) (backend.State, error)

func (heldStore) Status(_ context.Context, _ backend.Repo, paths []string) (map[string]backend.State, error) {
	out := map[string]backend.State{}
	for _, p := range paths {
		s, err := heldState(p)
		if err != nil {
			return nil, err
		}
		out[p] = s
	}
	return out, nil
}

func init() { backend.Register("test-held", heldStore{local.Backend{}}) }

// useHeld makes the folder one of that store.
func useHeld(t *testing.T, r *testrepo.Repo, old, new string, state func(string) (backend.State, error)) {
	t.Helper()
	cfg := filepath.Join(r.Root, ".kton", "cockpit.config.json")
	b, err := os.ReadFile(cfg)
	if err != nil {
		t.Fatal(err)
	}
	s := strings.Replace(string(b), old, new, 1)
	if s == string(b) {
		t.Fatalf("the configuration has no %s:\n%s", old, b)
	}
	r.Write(t, ".kton/cockpit.config.json", s)
	heldState = state
	t.Cleanup(func() { heldState = nil })
}

// around makes a git repository of the folder above r, with a staged file of its own.
func around(t *testing.T, r *testrepo.Repo) {
	t.Helper()
	up := filepath.Dir(r.Root)
	if err := os.WriteFile(filepath.Join(up, "theirs.txt"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"init", "-q"}, {"add", "theirs.txt"}} {
		if out, err := exec.Command("git", append([]string{"-C", up}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
}

// In a folder of another store than git, the store says which other files changed: not a git repository around the
// folder, whose files have nothing to do with it.
func TestOtherChangedFilesAreWhatTheStoreSays(t *testing.T) {
	r := checkInHeldFolder(t)
	useHeld(t, r, `"mode": "local"`, `"mode": "test-held"`, func(p string) (backend.State, error) {
		switch p {
		case "data/held.csv":
			return backend.Durable, nil
		case "data/edited.csv":
			return backend.Changed, nil
		}
		return backend.Untracked, nil
	})
	got, note := notPart(context.Background(), cockpit.New(cockpit.Start{}), r.Root, &checkInAnswer{File: "r.txt",
		New: []newStep{{Inputs: []stepFile{{Path: "in.txt"}}, Outputs: []stepFile{{Path: "r.txt"}}}}})
	if note != "" || strings.Join(got, ",") != "data/edited.csv,other.txt" {
		t.Errorf("not part: %v, %q", got, note)
	}
}

func checkInHeldFolder(t *testing.T) *testrepo.Repo {
	t.Helper()
	r := testrepo.NewLocal(t) // an improve folder is no git repository
	r.Use(t)
	t.Chdir(r.Root)
	around(t, r)
	for _, p := range []string{"in.txt", "r.txt", "other.txt", "data/held.csv", "data/edited.csv", "node_modules/x/i.js", "sub/.venv/lib.py"} {
		r.Write(t, p, p+"\n")
	}
	return r
}

// A folder in local mode inside another git repository: nobody can say, and check-in says that instead of an empty
// list or the other repository's files.
func TestOtherChangedFilesOfAFolderInsideAnotherRepository(t *testing.T) {
	r := testrepo.NewLocal(t)
	r.Use(t)
	t.Chdir(r.Root)
	around(t, r)
	got, note := notPart(context.Background(), cockpit.New(cockpit.Start{}), r.Root, &checkInAnswer{File: "r.txt"})
	if len(got) != 0 || got == nil || !strings.Contains(note, "not known") || !strings.Contains(note, "local") {
		t.Errorf("not part: %v, %q", got, note)
	}
}

// A store that cannot answer does not stop check-in: its answer says that the other files are not known.
func TestCheckInSaysWhenTheOtherChangedFilesAreNotKnown(t *testing.T) {
	r, _ := checkInRepo(t)
	if a := checkInJSON(t, "report.html"); a.NotPartNote != "" {
		t.Errorf("in git: %q", a.NotPartNote)
	}
	useHeld(t, r, `"repo": {`, `"repo": {"mode": "test-held", "root": "`+r.Root+`",`, func(string) (backend.State, error) { return 0, errors.New("no answer from the store") })
	a := checkInJSON(t, "report.html")
	if len(a.New) != 2 || len(a.NotPart) != 0 || !strings.Contains(a.NotPartNote, "no answer from the store") {
		t.Errorf("%d new, not part %v, note %q", len(a.New), a.NotPart, a.NotPartNote)
	}
}
