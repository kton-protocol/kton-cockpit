package recordermod

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/backend"
	"github.com/kton-protocol/kton-cockpit/cockpit/backend/git"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// hashOnlyRepo is a recorded folder with a step that read two files git does not ignore, count.sh and data/x.csv, and
// wrote n.txt, and a step that made r.txt from it.
func hashOnlyRepo(t *testing.T) *testrepo.Repo {
	t.Helper()
	r := testrepo.New(t)
	r.Use(t)
	t.Chdir(r.Root)
	r.Write(t, "count.sh", "wc -l data/x.csv > n.txt\n")
	r.Write(t, "data/x.csv", "a,b\n")
	r.Write(t, "n.txt", "1 data/x.csv\n")
	r.Write(t, "r.txt", "report\n")
	l := &traceLog{root: r.Root}
	l.add(7, 1, "exec", "q", r.Root, "sh count.sh")
	l.read(7, 1, "count.sh", "wc -l data/x.csv > n.txt\n")
	l.read(7, 1, "data/x.csv", "a,b\n")
	l.write(7, 1, "n.txt", "1 data/x.csv\n")
	l.add(9, 1, "exec", "q", r.Root, "report n.txt")
	l.read(9, 1, "n.txt", "1 data/x.csv\n")
	l.write(9, 1, "r.txt", "report\n")
	l.save(t)
	return r
}

// A file the person names with --hash-only is in the record by its hash and never committed, also when it is named
// from a subfolder; the other files are committed as always, and check-in says what it did not store.
func TestCheckInKeepsOutWhatThePersonNames(t *testing.T) {
	r := hashOnlyRepo(t)
	t.Chdir(filepath.Join(r.Root, "data"))
	out := capture(t, func() error {
		return cmdCheckIn(context.Background(), []string{"../r.txt", "--hash-only", "x.csv"})
	})
	if !strings.Contains(out, "known by hash only, not stored: data/x.csv\n") {
		t.Errorf("said:\n%s", out)
	}
	files := strings.Join(r.TrackedFiles(t), "\n")
	if strings.Contains(files, "x.csv") || !strings.Contains(files, "count.sh") || !strings.Contains(files, "n.txt") {
		t.Errorf("tracked after check-in:\n%s", files)
	}
	c, err := open(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ids := producers(context.Background(), c, "sha256:"+hexSum("1 data/x.csv\n"))
	if len(ids) != 1 {
		t.Fatalf("the step is not published once: %v", ids)
	}
	f, err := fotonOf(context.Background(), c, ids[0])
	if err != nil {
		t.Fatal(err)
	}
	named := false
	for _, file := range f.Files {
		named = named || file.Path == "data/x.csv" && sameHash(file.Hash, hexSum("a,b\n"))
	}
	if !named {
		t.Errorf("the record does not name data/x.csv by its hash: %+v", f.Files)
	}
}

// --json shows the file as not committed, in the step and among the files from outside, and only that one.
func TestCheckInJSONSaysWhatIsKeptOut(t *testing.T) {
	hashOnlyRepo(t)
	out := capture(t, func() error {
		return cmdCheckIn(context.Background(), []string{"r.txt", "--json", "--hash-only", "data/x.csv"})
	})
	if n := strings.Count(out, `"notCommitted": true`); n != 2 {
		t.Errorf("%d files are marked, want data/x.csv in its step and in the origins:\n%s", n, out)
	}
}

// What cannot be kept out is refused with nothing written: a file no step read, one a step made, one outside the
// checkout, one the repository holds already.
func TestCheckInRefusesToKeepOutWhatItWouldStore(t *testing.T) {
	r := hashOnlyRepo(t)
	r.Write(t, "other.csv", "c\n")
	r.Git(t, "add", "count.sh")
	r.Git(t, "-c", "user.name=user-a", "-c", "user.email=user-a@example.invalid", "commit", "-q", "-m", "count")
	head := r.Git(t, "rev-parse", "HEAD")
	outside := filepath.Join(t.TempDir(), "x.csv")
	if err := os.WriteFile(outside, []byte("a,b\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for file, want := range map[string]string{
		"other.csv": "no new step of r.txt read it",
		"n.txt":     "sh count.sh made it",
		"count.sh":  "the repository holds this file already",
		outside:     "is not in this checkout",
	} {
		err := cmdCheckIn(context.Background(), []string{"r.txt", "--hash-only", "data/x.csv", "--hash-only", file})
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("--hash-only %s: %v, want %q", file, err, want)
		}
	}
	if now := r.Git(t, "rev-parse", "HEAD"); now != head {
		t.Error("a refused check-in made a commit")
	}
}

// stepsStore stands for a store that builds its steps from the records (improve): it has no ignore list.
type stepsStore struct{ backend.Backend }

func init() { backend.Register("test-steps", stepsStore{git.Backend{}}) }

// A store that takes in every file a step read cannot keep one out, so --hash-only is refused there before anything is
// written, also with --json; the same check-in without the flag goes on.
func TestCheckInRefusesHashOnlyWhereTheStoreTakesEveryInput(t *testing.T) {
	r := hashOnlyRepo(t)
	cfg := filepath.Join(r.Root, ".kton", "cockpit.config.json")
	b, err := os.ReadFile(cfg)
	if err != nil {
		t.Fatal(err)
	}
	steps := strings.Replace(string(b), `"repo": {`, `"repo": {"mode": "test-steps",`, 1)
	if steps == string(b) {
		t.Fatalf("the configuration has no repo block to change:\n%s", b)
	}
	r.Write(t, ".kton/cockpit.config.json", steps)
	head := r.Git(t, "rev-parse", "HEAD")
	for _, args := range [][]string{{"r.txt", "--hash-only", "data/x.csv"}, {"r.txt", "--hash-only", "data/x.csv", "--json"}} {
		err := cmdCheckIn(context.Background(), args)
		if err == nil || !strings.Contains(err.Error(), "nothing was written: this folder's store (test-steps) cannot leave out a file") {
			t.Errorf("%v: %v", args, err)
		}
	}
	if now := r.Git(t, "rev-parse", "HEAD"); now != head {
		t.Error("a refused check-in made a commit")
	}
	if a := checkInJSON(t, "r.txt"); len(a.New) != 2 {
		t.Errorf("without the flag: %+v", a.New)
	}
}

// The stores a cockpit brings that keep only the files they are given are known as such.
func TestLeavesOutKnowsTheGitStores(t *testing.T) {
	for mode, want := range map[string]bool{"git": true, "test-steps": false} {
		b, ok := backend.Lookup(mode)
		if !ok {
			t.Fatalf("no backend for mode %s", mode)
		}
		if leavesOut(b) != want {
			t.Errorf("leavesOut(%s) = %v", mode, !want)
		}
	}
}
