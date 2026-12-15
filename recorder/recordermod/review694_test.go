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

// kton-review #694: what base-on brought, checkout --remove puts back (the usage line and the extension's
// "Take theirs" both promise it), and the manifest forgets it.
func TestReview694_RemovePutsBackWhatBaseOnBrought(t *testing.T) {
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
	r.Write(t, "data/my in.csv", "in\n")
	r.Write(t, "R/eda.R", "theirs\n")
	r.Write(t, "fig/out.txt", "out\n")
	id := author(t, r, []string{"data/my in.csv", "R/eda.R"}, []string{"fig/out.txt"}, "Rscript R/eda.R",
		"data/my in.csv="+srv.URL+"/in", "R/eda.R="+srv.URL+"/script", "fig/out.txt="+srv.URL+"/out")
	for _, p := range []string{"data/my in.csv", "R/eda.R", "fig/out.txt"} {
		os.Remove(filepath.Join(r.Root, p))
	}
	r.Git(t, "add", "-A")
	r.Git(t, "-c", "user.name=user-b", "-c", "user.email=user-b@example.invalid", "commit", "-q", "-m", "a clean base")
	t.Chdir(r.Root)
	if err := cmdBaseOn(context.Background(), []string{id}); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	c, err := open(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := remove(ctx, c, []string{id}); err != nil {
		t.Fatalf("checkout --remove after base-on: %v", err)
	}
	for _, p := range []string{"data/my in.csv", "R/eda.R"} {
		if _, err := os.Stat(filepath.Join(r.Root, p)); err == nil {
			t.Errorf("%s, brought by base-on, is still here after --remove", p)
		}
	}
	if es, _ := readManifest(r.Root); len(es) != 0 {
		t.Errorf("the manifest still lists %+v after --remove", es)
	}
}
