package cli

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// doctorOut runs doctor with args and returns what it printed and the error it ended with.
func doctorOut(t *testing.T, args ...string) (string, error) {
	t.Helper()
	rd, wr, err := os.Pipe()
	must(t, err)
	orig := os.Stdout
	os.Stdout = wr
	derr := runDoctor(context.Background(), args)
	os.Stdout = orig
	must(t, wr.Close())
	b, err := io.ReadAll(rd)
	must(t, err)
	return string(b), derr
}

// --json is the readiness a frontend's badge shows, as JSON only, and "not ready" is an error of
// its own (exit 3) rather than a zero exit a script has to parse text to see through.
func TestDoctorJSON_SaysReadyAndWhatIsMissing(t *testing.T) {
	r := testrepo.New(t)
	t.Chdir(r.Root)

	out, err := doctorOut(t, "--json")
	if err != nil {
		t.Fatalf("a ready repository: %v\n%s", err, out)
	}
	var rep doctorReport
	if jerr := json.Unmarshal([]byte(out), &rep); jerr != nil {
		t.Fatalf("not JSON alone: %v\n%s", jerr, out)
	}
	if !rep.Ready || rep.Fields.NektonKey.State != stateOK || rep.Fields.RepoRoot == "" {
		t.Fatalf("want ready with its nekton key ok, got %+v", rep)
	}

	must(t, os.Remove(r.Config(t).NektonKey))
	out, err = doctorOut(t, "--json")
	if !errors.Is(err, errNotReady) {
		t.Fatalf("a repository without its claim key: want errNotReady, got %v", err)
	}
	rep = doctorReport{}
	must(t, json.Unmarshal([]byte(out), &rep))
	must := false
	for _, s := range rep.Steps {
		must = must || s.Must
	}
	if rep.Ready || !must || rep.Fields.NektonKey.State != stateMissing {
		t.Fatalf("want not ready, a step marked must and the key missing, got %+v", rep)
	}

	// The text says the same, and ends the same way.
	if _, err := doctorOut(t); !errors.Is(err, errNotReady) {
		t.Errorf("text doctor on a repository that is not ready: want errNotReady, got %v", err)
	}
	if _, err := doctorOut(t, "--yaml"); err == nil || errors.Is(err, errNotReady) {
		t.Errorf("an unknown argument: want an error, got %v", err)
	}
}

// doctor --json's repo is what the checkout has checked out (cockpit.RepoState, ui-shell, MH 08.12.): origin
// as written, the branch and where it was read from, HEAD's commit, a detached HEAD without a branch; in local
// mode only the mode.
func TestDoctorJSON_SaysTheCheckedOutRepo(t *testing.T) {
	r := testrepo.New(t)
	t.Chdir(r.Root)
	repo := func() cockpit.RepoState {
		t.Helper()
		out, _ := doctorOut(t, "--json")
		var rep doctorReport
		if err := json.Unmarshal([]byte(out), &rep); err != nil {
			t.Fatalf("not JSON: %v\n%s", err, out)
		}
		return rep.Repo
	}
	gitOut := func(args ...string) string {
		t.Helper()
		c := exec.Command("git", args...)
		c.Dir = r.Root
		out, err := c.Output()
		must(t, err)
		return strings.TrimSpace(string(out))
	}
	head := gitOut("rev-parse", "HEAD")
	origin := gitOut("config", "--get", "remote.origin.url")
	st := repo()
	if st.Mode != "git" || st.Remote != origin || st.Branch != "main" || st.BranchFrom != "checkout" || st.Head != head || st.Detached || len(st.Head) != 40 {
		t.Errorf("without repo.branch: want main from the checkout at %s, origin %s, got %+v", head, origin, st)
	}

	raw := testrepo.DefaultConfig()
	raw.Repo.Branch = "main"
	r.WriteConfig(t, raw)
	if st := repo(); st.Branch != "main" || st.BranchFrom != "written" || st.Head != head || st.Detached {
		t.Errorf("with repo.branch written: want main, written, got %+v", st)
	}

	r.WriteConfig(t, testrepo.DefaultConfig())
	gitOut("checkout", "--quiet", "--detach", "HEAD")
	if st := repo(); st.Branch != "" || st.BranchFrom != "" || !st.Detached || st.Head != head {
		t.Errorf("a detached HEAD: want no branch, detached, at %s, got %+v", head, st)
	}

	l := testrepo.NewLocal(t)
	t.Chdir(l.Root)
	if st := repo(); st.Mode != "local" || st.Remote != "" || st.Branch != "" || st.Head != "" || st.Detached {
		t.Errorf("local mode: want the mode alone, got %+v", st)
	}
}
