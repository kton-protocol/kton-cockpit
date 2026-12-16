package recordermod

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// base-on (MH 15.12., F4): what the step read comes, what it wrote does not, in one commit; the rerun of the
// step here is based on it, and checkout --remove puts it back.
func TestBaseOnBringsTheInputsAndTheRerunIsBasedOnTheStep(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		switch q.URL.Path {
		case "/in":
			w.Write([]byte("in\n"))
		case "/script":
			w.Write([]byte("theirs\n"))
		case "/out":
			w.Write([]byte("out\n"))
		default:
			http.NotFound(w, q)
		}
	}))
	defer srv.Close()
	r.Write(t, "data/in.csv", "in\n")
	r.Write(t, "R/eda.R", "theirs\n")
	r.Write(t, "fig/out.txt", "out\n")
	cmd := "Rscript R/eda.R"
	id := author(t, r, []string{"data/in.csv", "R/eda.R"}, []string{"fig/out.txt"}, cmd,
		"data/in.csv="+srv.URL+"/in", "R/eda.R="+srv.URL+"/script", "fig/out.txt="+srv.URL+"/out")
	for _, p := range []string{"data/in.csv", "R/eda.R", "fig/out.txt"} {
		os.Remove(filepath.Join(r.Root, p))
	}
	r.Git(t, "add", "-A")
	r.Git(t, "-c", "user.name=user-b", "-c", "user.email=user-b@example.invalid", "commit", "-q", "-m", "a clean base")
	t.Chdir(r.Root)
	out := capture(t, func() error { return cmdBaseOn(context.Background(), []string{id}) })
	for p, want := range map[string]string{"data/in.csv": "in\n", "R/eda.R": "theirs\n"} {
		if b, err := os.ReadFile(filepath.Join(r.Root, p)); err != nil || string(b) != want {
			t.Errorf("%s after base-on = %q, %v; want %q", p, b, err, want)
		}
	}
	if _, err := os.Stat(filepath.Join(r.Root, "fig/out.txt")); err == nil {
		t.Errorf("fig/out.txt, what the step wrote, came with base-on: %s", out)
	}
	if msg := r.Git(t, "log", "-1", "--format=%s"); msg != "base-on: the inputs of foton "+id+" ("+cmd+"), to change and rerun" {
		t.Errorf("commit %q", msg)
	}
	r.Write(t, "R/eda.R", "theirs\n# mine\n")
	got := basedOnHere(t, r, cmd, []string{"data/in.csv", "R/eda.R"}, []string{"fig/out.txt"})
	if len(got) != 1 || got[0].ID != id {
		t.Errorf("the rerun is based on %+v, want %s", got, short(id))
	}
	// the base mark a backend reads (BaseOf): the unchanged input names the step, the edited one does not
	if f, ok := BaseOf(r.Root, []string{"data/in.csv", "R/eda.R"}); !ok || f != id {
		t.Errorf("BaseOf(the rerun's inputs) = %q %v, want %s", f, ok, short(id))
	}
	if f, ok := BaseOf(r.Root, []string{"R/eda.R"}); ok {
		t.Errorf("BaseOf(the edited script) = %q, want none", f)
	}
}

// base-on takes one step and no check-out flags.
func TestBaseOnRefusesWhatIsNotOneStep(t *testing.T) {
	for _, args := range [][]string{{}, {"sha256:aa", "sha256:bb"}, {"--list"}, {"--remove", "sha256:aa"}} {
		if err := cmdBaseOn(context.Background(), args); err == nil {
			t.Errorf("base-on %v: no error", args)
		}
	}
}
