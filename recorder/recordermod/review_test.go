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
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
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
	cfg := r.Config(t)
	// the producer of data/in.csv, with no locator for it
	if _, err := binaries.New(cfg).Author(ctx, binaries.AuthorInput{Outputs: []string{"data/in.csv"}, Cmd: "make in", SignKey: cfg.PlanktonKey}); err != nil {
		t.Fatal(err)
	}
	root, err := binaries.New(cfg).Author(ctx, binaries.AuthorInput{Inputs: []string{"data/in.csv"}, Outputs: []string{"data/out.csv"},
		Cmd: "make out", SignKey: cfg.PlanktonKey, Located: []string{"data/out.csv=" + srv.URL + "/out"}})
	if err != nil {
		t.Fatal(err)
	}
	os.Remove(filepath.Join(r.Root, "data/in.csv"))
	os.Remove(filepath.Join(r.Root, "data/out.csv"))
	c, err := cockpit.Open(ctx, cockpit.Start{Dir: r.Root})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	err = checkout(ctx, c, root.ID, &opts{})
	t.Logf("checkout: %v", err)
	if err == nil {
		t.Fatal("want a refusal: data/in.csv has no locator")
	}
	if _, serr := os.Stat(filepath.Join(r.Root, "data/out.csv")); serr == nil {
		es, _ := readManifest(r.Root)
		t.Errorf("a refused check-out left data/out.csv written (manifest lines: %d)", len(es))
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
