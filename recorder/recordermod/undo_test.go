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

// A taken file an earlier step replaced comes back when a later step fails, from the copy the check-out
// kept aside, not from git (kton-review on improve #3: an improve folder has no git to restore from).
func TestAFailedCheckOutPutsBackTheFileItReplaced(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		switch q.URL.Path {
		case "/theirs":
			w.Write([]byte("theirs\n"))
		case "/in":
			w.Write([]byte("not the bytes\n"))
		default:
			http.NotFound(w, q)
		}
	}))
	defer srv.Close()
	ctx := context.Background()
	// The check-out's own step (fetched first) brings data/out.csv; the step it rests on (fetched after)
	// gives other bytes than it recorded for data/in.csv, and fails.
	r.Write(t, "data/in.csv", "in\n")
	author(t, r, nil, []string{"data/in.csv"}, "make in", "data/in.csv="+srv.URL+"/in")
	r.Write(t, "data/out.csv", "theirs\n")
	root := author(t, r, []string{"data/in.csv"}, []string{"data/out.csv"}, "make out",
		"data/in.csv="+srv.URL+"/in", "data/out.csv="+srv.URL+"/theirs")
	os.Remove(filepath.Join(r.Root, "data/in.csv"))
	// Here, data/out.csv is the person's own, published (committed) version.
	r.Write(t, "data/out.csv", "mine\n")
	r.Git(t, "add", "--", "data/out.csv")
	r.Git(t, "-c", "user.name=user-a", "-c", "user.email=user-a@example.invalid", "commit", "-q", "-m", "my out.csv", "--", "data/out.csv")
	c, err := cockpit.Open(ctx, cockpit.Start{Dir: r.Root})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	err = checkout(ctx, c, root, &opts{take: []string{"data/out.csv"}})
	t.Logf("checkout: %v", err)
	if err == nil {
		t.Fatal("want fetch.unverified: data/in.csv's locator gives other bytes")
	}
	got, rerr := os.ReadFile(filepath.Join(r.Root, "data/out.csv"))
	if rerr != nil || string(got) != "mine\n" {
		t.Fatalf("data/out.csv after the undo = %q, %v; want the person's own %q", got, rerr, "mine\n")
	}
	if left, _ := filepath.Glob(filepath.Join(r.Root, ".kton", "local", "checkout-undo.*")); len(left) > 0 {
		t.Errorf("the copies kept for the undo are left: %v", left)
	}
}
