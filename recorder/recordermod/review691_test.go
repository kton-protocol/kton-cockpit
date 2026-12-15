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

// kton-review #691: two files --take replaced held the same bytes. Their copies share one name (the hash), and
// putting the check-out back must restore both, and leave no half put-back that a second --remove refuses.
func TestReview691_TwoReplacedFilesWithTheSameBytesBothComeBack(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		switch q.URL.Path {
		case "/a":
			w.Write([]byte("theirs a\n"))
		case "/b":
			w.Write([]byte("theirs b\n"))
		case "/out":
			w.Write([]byte("out\n"))
		default:
			http.NotFound(w, q)
		}
	}))
	defer srv.Close()
	ctx := context.Background()
	r.Write(t, "R/a.R", "theirs a\n")
	r.Write(t, "R/b.R", "theirs b\n")
	r.Write(t, "fig/out.txt", "out\n")
	root := author(t, r, []string{"R/a.R", "R/b.R"}, []string{"fig/out.txt"}, "Rscript R/a.R R/b.R",
		"R/a.R="+srv.URL+"/a", "R/b.R="+srv.URL+"/b", "fig/out.txt="+srv.URL+"/out")
	os.Remove(filepath.Join(r.Root, "fig/out.txt"))
	r.Write(t, "R/a.R", "mine\n")
	r.Write(t, "R/b.R", "mine\n")
	r.Git(t, "add", "--", "R/a.R", "R/b.R")
	r.Git(t, "-c", "user.name=user-b", "-c", "user.email=user-b@example.invalid", "commit", "-q", "-m", "mine", "--", "R/a.R", "R/b.R")
	c, err := cockpit.Open(ctx, cockpit.Start{Dir: r.Root})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := checkout(ctx, c, root, &opts{take: []string{"R/a.R", "R/b.R"}}); err != nil {
		t.Fatalf("checkout --take: %v", err)
	}
	if err := remove(ctx, c, []string{root}); err != nil {
		t.Errorf("checkout --remove: %v", err)
		if err2 := remove(ctx, c, []string{root}); err2 != nil {
			t.Errorf("a second checkout --remove: %v", err2)
		}
	}
	for _, p := range []string{"R/a.R", "R/b.R"} {
		if b, err := os.ReadFile(filepath.Join(r.Root, p)); err != nil || string(b) != "mine\n" {
			t.Errorf("%s after --remove = %q, %v; want mine", p, b, err)
		}
	}
}
