package recordermod

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// newestHere is the feed position a check-out made now records (entry.FeedAt).
func newestHere(t *testing.T, r *testrepo.Repo) string {
	t.Helper()
	ctx := context.Background()
	c, err := cockpit.Open(ctx, cockpit.Start{Dir: r.Root})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if ids := (&fotonsHere{c: c, read: map[string]*cockpit.Foton{}}).all(ctx); len(ids) > 0 {
		return ids[len(ids)-1]
	}
	return "start"
}

// kton-review P1 #638: after a check-out of run2 (v1), a local rerun v2 is published; the next rerun v3
// replaces v2, not v1.
func TestReview638ASecondRerunAfterACheckOutRestsOnTheFirst(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	cmd := "nmfe75 models/run2.mod models/run2.lst"
	r.Write(t, "models/run2.mod", "$PROBLEM run2\n")
	r.Write(t, "models/run2.lst", "v1\n")
	imported := "sha256:" + repeat("2b", 32)
	h, _ := fileHash(filepath.Join(r.Root, "models/run2.lst"))
	if err := writeManifest(r.Root, []entry{{Path: "models/run2.lst", Step: imported, Version: imported, Hash: h, Call: cmd, FeedAt: newestHere(t, r)}}); err != nil {
		t.Fatal(err)
	}
	r.Write(t, "models/run2.lst", "v2\n")
	v2 := author(t, r, []string{"models/run2.mod"}, []string{"models/run2.lst"}, cmd)
	r.Write(t, "models/run2.lst", "v3\n")
	got := basedOnHere(t, r, cmd, []string{"models/run2.mod"}, []string{"models/run2.lst"})
	if len(got) != 1 || got[0].ID != v2 {
		t.Errorf("v3 based on %v, want v2 %s (the version it replaces), not the checked-out %s", ids(got), short(v2), short(imported))
	}
}

// A manifest line from before FeedAt keeps the check-out's version: nothing says what came after it.
func TestReview638AnOldManifestLineKeepsTheCheckedOutVersion(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	cmd := "nmfe75 models/run2.mod models/run2.lst"
	r.Write(t, "models/run2.mod", "$PROBLEM run2\n")
	r.Write(t, "models/run2.lst", "v1\n")
	imported := "sha256:" + repeat("2b", 32)
	h, _ := fileHash(filepath.Join(r.Root, "models/run2.lst"))
	if err := writeManifest(r.Root, []entry{{Path: "models/run2.lst", Step: imported, Version: imported, Hash: h, Call: cmd}}); err != nil {
		t.Fatal(err)
	}
	r.Write(t, "models/run2.lst", "v2\n")
	author(t, r, []string{"models/run2.mod"}, []string{"models/run2.lst"}, cmd)
	r.Write(t, "models/run2.lst", "v3\n")
	if got := basedOnHere(t, r, cmd, []string{"models/run2.mod"}, []string{"models/run2.lst"}); len(got) != 1 || got[0].ID != imported {
		t.Errorf("an old line: based on %v, want the checked-out %s", ids(got), short(imported))
	}
}

// kton-review P2 #638: two run2 results at two levels above run3's folder; the recorder picks none (as with
// two producers).
func TestReview638TwoRun2LevelsAreAmbiguous(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	r.Write(t, "models/run2.mod", "$PROBLEM run2\n")
	r.Write(t, "models/run2.lst", "run2 top\n")
	top := author(t, r, []string{"models/run2.mod"}, []string{"models/run2.lst"}, "nmfe75 models/run2.mod models/run2.lst")
	r.Write(t, "models/iiv/run2.mod", "$PROBLEM iiv run2\n")
	r.Write(t, "models/iiv/run2.lst", "run2 iiv\n")
	iiv := author(t, r, []string{"models/iiv/run2.mod"}, []string{"models/iiv/run2.lst"}, "nmfe75 models/iiv/run2.mod models/iiv/run2.lst")
	r.Write(t, "models/iiv/run3/run3.mod", "; based_on: run2\n$PROBLEM run3\n")
	ctx := context.Background()
	c, err := cockpit.Open(ctx, cockpit.Start{Dir: r.Root})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	got, err := basedOnFor(ctx, c, r.Root, "nmfe75 models/iiv/run3/run3.mod models/iiv/run3/run3.lst", []string{"models/iiv/run3/run3.mod"}, []string{"models/iiv/run3/run3.lst"})
	var ref *cockpit.Refusal
	if !errors.As(err, &ref) || ref.Code != "recorder.based-on.ambiguous" || !strings.Contains(ref.Reason, "--corpus "+top) || !strings.Contains(ref.Reason, "--corpus "+iiv) {
		t.Errorf("two run2 above run3: based on %v, %v; want a refusal naming models/run2 %s and models/iiv/run2 %s", ids(got), err, short(top), short(iiv))
	}
}

// kton-review P3 #638: a step that reads run2's listing (which echoes run2's control stream) is not based on
// run1.
func TestReview638AListingReadIsNotAControlStream(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	r.Write(t, "models/run1.mod", "$PROBLEM run1\n")
	r.Write(t, "models/run1.lst", "run1\n")
	run1 := author(t, r, []string{"models/run1.mod"}, []string{"models/run1.lst"}, "nmfe75 models/run1.mod models/run1.lst")
	r.Write(t, "models/run2.lst", "; based_on: run1\n$PROBLEM run2\n\n MINIMUM VALUE OF OBJECTIVE FUNCTION: 100\n")
	r.Write(t, "R/plot.R", "plot\n")
	got := basedOnHere(t, r, "Rscript R/plot.R", []string{"R/plot.R", "models/run2.lst"}, []string{"figures/ofv.png"})
	if len(got) != 0 {
		t.Errorf("a step reading run2's listing: based on %v, want nothing (run1 is %s)", ids(got), short(run1))
	}
}

// kton-review #638 re-check: a step of the call published just before the check-out (the newest record then,
// its FeedAt) is not newer than the check-out: a rerun rests on the checked-out version.
func TestReview638AStepRightBeforeTheCheckOutIsNotNewer(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	cmd := "nmfe75 models/run2.mod models/run2.lst"
	r.Write(t, "models/run2.mod", "$PROBLEM run2\n")
	r.Write(t, "models/run2.lst", "mine\n")
	author(t, r, []string{"models/run2.mod"}, []string{"models/run2.lst"}, cmd)
	r.Write(t, "models/run2.lst", "v1\n")
	imported := "sha256:" + repeat("2b", 32)
	h, _ := fileHash(filepath.Join(r.Root, "models/run2.lst"))
	if err := writeManifest(r.Root, []entry{{Path: "models/run2.lst", Step: imported, Version: imported, Hash: h, Call: cmd, FeedAt: newestHere(t, r)}}); err != nil {
		t.Fatal(err)
	}
	r.Write(t, "models/run2.lst", "rerun\n")
	if got := basedOnHere(t, r, cmd, []string{"models/run2.mod"}, []string{"models/run2.lst"}); len(got) != 1 || got[0].ID != imported {
		t.Errorf("the rerun based on %v, want the checked-out %s, not the step at the check-out's feed position", ids(got), short(imported))
	}
}
