package recordermod

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// Putting a check-out back leaves what was here before it: a file it found with the step's bytes stays, and
// a file --take replaced comes back as it was (MH's THEO-101 demo test, 15.12.: --remove deleted the base's
// own scripts and the person's own eda.R).
func TestPuttingACheckOutBackRestoresWhatWasHere(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		switch q.URL.Path {
		case "/script":
			w.Write([]byte("theirs\n"))
		case "/out":
			w.Write([]byte("out\n"))
		default:
			http.NotFound(w, q)
		}
	}))
	defer srv.Close()
	ctx := context.Background()
	r.Write(t, "data/in.csv", "in\n")
	r.Write(t, "R/eda.R", "theirs\n")
	r.Write(t, "fig/out.txt", "out\n")
	root := author(t, r, []string{"data/in.csv", "R/eda.R"}, []string{"fig/out.txt"}, "Rscript R/eda.R",
		"R/eda.R="+srv.URL+"/script", "fig/out.txt="+srv.URL+"/out")
	os.Remove(filepath.Join(r.Root, "fig/out.txt"))
	// Here: data/in.csv as the step read it (the base's own), and the person's own, committed R/eda.R.
	r.Write(t, "R/eda.R", "mine\n")
	r.Git(t, "add", "--", "data/in.csv", "R/eda.R")
	r.Git(t, "-c", "user.name=user-b", "-c", "user.email=user-b@example.invalid", "commit", "-q", "-m", "base and my eda.R", "--", "data/in.csv", "R/eda.R")
	c, err := cockpit.Open(ctx, cockpit.Start{Dir: r.Root})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := checkout(ctx, c, root, &opts{take: []string{"R/eda.R"}}); err != nil {
		t.Fatalf("checkout --take R/eda.R: %v", err)
	}
	if b, _ := os.ReadFile(filepath.Join(r.Root, "R/eda.R")); string(b) != "theirs\n" {
		t.Fatalf("after --take R/eda.R = %q, want theirs", b)
	}
	if err := remove(ctx, c, []string{root}); err != nil {
		t.Fatalf("checkout --remove: %v", err)
	}
	for path, want := range map[string]string{"data/in.csv": "in\n", "R/eda.R": "mine\n"} {
		if b, err := os.ReadFile(filepath.Join(r.Root, path)); err != nil || string(b) != want {
			t.Errorf("%s after --remove = %q, %v; want %q (as it was before the check-out)", path, b, err, want)
		}
	}
	if _, err := os.Stat(filepath.Join(r.Root, "fig/out.txt")); err == nil {
		t.Error("fig/out.txt, which the check-out brought, is still here")
	}
	if left, _ := filepath.Glob(filepath.Join(wasDir(r.Root), "*")); len(left) > 0 {
		t.Errorf("the copy of what was replaced is left after the put-back: %v", left)
	}
}
