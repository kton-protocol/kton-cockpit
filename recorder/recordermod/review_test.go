package recordermod

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// kton-review on #564 (F1): a step of the plan that cannot be fetched refuses the check-out after an earlier
// step's files were written; they must not stay, with no manifest line and no commit.
func TestReview_ARefusedStepLeavesTheEarlierStepsFiles(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	r.Write(t, "data/in.csv", "in\n")
	r.Write(t, "data/out.csv", "out\n")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if q.URL.Path == "/out" {
			w.Write([]byte("out\n"))
			return
		}
		http.NotFound(w, q)
	}))
	defer srv.Close()
	ctx := context.Background()
	author(t, r, nil, []string{"data/in.csv"}, "make in")
	root := author(t, r, []string{"data/in.csv"}, []string{"data/out.csv"}, "make out", "data/out.csv="+srv.URL+"/out")
	os.Remove(filepath.Join(r.Root, "data/in.csv"))
	os.Remove(filepath.Join(r.Root, "data/out.csv"))
	c, err := cockpit.Open(ctx, cockpit.Start{Dir: r.Root})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	err = checkout(ctx, c, root, &opts{})
	t.Logf("checkout: %v", err)
	if err == nil {
		t.Fatal("want a refusal: data/in.csv has no locator")
	}
	if !strings.Contains(err.Error(), "nothing was written") || strings.Contains(err.Error(), "undone") {
		t.Errorf("a file with no locator is refused before anything is written, not undone after: %v", err)
	}
	if _, serr := os.Stat(filepath.Join(r.Root, "data/out.csv")); serr == nil {
		es, _ := readManifest(r.Root)
		t.Errorf("a refused check-out left data/out.csv written (manifest lines: %d)", len(es))
	}
}

// A check-out that stops at a file further back, one kept out with --hash-only, names the command that brings what the
// step itself read; where that one would stop too, it is not named.
func TestACheckOutThatStopsFurtherBackNamesRestore(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) { w.Write([]byte("a\n")) }))
	defer srv.Close()
	r.Write(t, "priv.txt", "private\n")
	r.Write(t, "a.txt", "a\n")
	r.Write(t, "b.txt", "b\n")
	first := author(t, r, []string{"priv.txt"}, []string{"a.txt"}, "make a", "a.txt="+srv.URL+"/a")
	second := author(t, r, []string{"a.txt"}, []string{"b.txt"}, "make b", "a.txt="+srv.URL+"/a", "b.txt="+srv.URL+"/b")
	for _, p := range []string{"priv.txt", "a.txt", "b.txt"} {
		if err := os.Remove(filepath.Join(r.Root, p)); err != nil {
			t.Fatal(err)
		}
	}
	err := cmdCheckout(context.Background(), []string{second, "--inputs-only"})
	if err == nil || !strings.Contains(err.Error(), "priv.txt of "+short(first)) || !strings.HasSuffix(err.Error(), "to bring only what this one read: cockpit recorder restore "+second) {
		t.Errorf("the second step: %v", err)
	}
	if err := cmdCheckout(context.Background(), []string{first}); err == nil || strings.Contains(err.Error(), "recorder restore") {
		t.Errorf("the step that read the file: %v", err)
	}
	if err := cmdRestore(context.Background(), []string{second}); err != nil {
		t.Errorf("the command it names: %v", err)
	}
	if h, err := fileHash(filepath.Join(r.Root, "a.txt")); err != nil || h == "" {
		t.Errorf("restore did not bring a.txt: %v", err)
	}
}

// kton-review on #564 (F2): two check-outs that rest on the same step bring the same file; putting one back
// must not take the file the other still rests on.
func TestReview_RemovingOneCheckoutKeepsAFileTheOtherBrought(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	r.Write(t, "data/derived/pk_obs.csv", "obs\n")
	r.Write(t, "models/run2.lst", "run2\n")
	r.Write(t, "models/run3.lst", "run3\n")
	h := func(p string) string { s, _ := fileHash(filepath.Join(r.Root, p)); return s }
	// run2 checked out first: its output and the EDA file it rests on; then run3, resting on the same EDA file.
	es := []entry{
		{Path: "models/run2.lst", Version: "sha256:run2", Hash: h("models/run2.lst"), Call: "sha256:run2"},
		{Path: "data/derived/pk_obs.csv", Version: "sha256:eda", Hash: h("data/derived/pk_obs.csv"), Call: "sha256:run2"},
	}
	es = append(es,
		entry{Path: "models/run3.lst", Version: "sha256:run3", Hash: h("models/run3.lst"), Call: "sha256:run3"},
		entry{Path: "data/derived/pk_obs.csv", Version: "sha256:eda", Hash: h("data/derived/pk_obs.csv"), Call: "sha256:run3"})
	if err := writeManifest(r.Root, es); err != nil {
		t.Fatal(err)
	}
	c, err := cockpit.Open(context.Background(), cockpit.Start{Dir: r.Root})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := remove(context.Background(), c, []string{"sha256:run3"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(r.Root, "data/derived/pk_obs.csv")); err != nil {
		t.Errorf("putting back run3 removed data/derived/pk_obs.csv, which run2's check-out rests on: %v", err)
	}
}

// kton-review on #564: a step whose locator gives other bytes fails only when fetched. Every step's files are
// fetched in one act (Cockpit.FetchFotons), so nothing of an earlier step is written: there is nothing to undo.
func TestReview_AStepThatFailsWhenFetchedWritesNothing(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	r.Write(t, "data/in.csv", "in\n")
	r.Write(t, "data/out.csv", "out\n")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		switch q.URL.Path {
		case "/out":
			w.Write([]byte("out\n"))
		case "/in":
			w.Write([]byte("not the bytes\n"))
		default:
			http.NotFound(w, q)
		}
	}))
	defer srv.Close()
	ctx := context.Background()
	author(t, r, nil, []string{"data/in.csv"}, "make in", "data/in.csv="+srv.URL+"/in")
	root := author(t, r, []string{"data/in.csv"}, []string{"data/out.csv"}, "make out",
		"data/in.csv="+srv.URL+"/in", "data/out.csv="+srv.URL+"/out")
	os.Remove(filepath.Join(r.Root, "data/in.csv"))
	os.Remove(filepath.Join(r.Root, "data/out.csv"))
	c, err := cockpit.Open(ctx, cockpit.Start{Dir: r.Root})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	err = checkout(ctx, c, root, &opts{})
	t.Logf("checkout: %v", err)
	if err == nil {
		t.Fatal("want fetch.unverified: data/in.csv's locator gives other bytes")
	}
	for _, p := range []string{"data/in.csv", "data/out.csv"} {
		if _, serr := os.Stat(filepath.Join(r.Root, p)); serr == nil {
			t.Errorf("a failed check-out left %s written", p)
		}
	}
	// kton-review #629: the cause stays a refusal (its code, exit 2), and its reason says nothing was written
	var ref *cockpit.Refusal
	if !errors.As(err, &ref) || ref.Code != "fetch.unverified" || !strings.Contains(ref.Reason, "nothing was written") || strings.Contains(ref.Reason, "undone") {
		t.Errorf("want fetch.unverified saying nothing was written: %#v", ref)
	}
}

// author signs a foton over files of r with the fixture's own plankton binary and key, and adds it to r's
// registry (the recorder imports no kton-cockpit internal package): its id.
func author(t *testing.T, r *testrepo.Repo, ins, outs []string, cmd string, located ...string) string {
	t.Helper()
	cfg := r.Config(t)
	args := []string{"author", "--cmd", cmd, "--sign", cfg.PlanktonKey, "--add", "--registry", cfg.PlanktonDir, "--print-id"}
	for _, p := range ins {
		args = append(args, "--in", p)
	}
	for _, p := range outs {
		args = append(args, "--out", p)
	}
	for _, l := range located {
		args = append(args, "--located", l)
	}
	c := exec.Command(filepath.Join(r.Bin, "plankton"), args...)
	c.Dir = r.Root
	out, err := c.Output()
	if err != nil {
		t.Fatalf("plankton author: %v", err)
	}
	return strings.TrimSpace(string(out))
}
