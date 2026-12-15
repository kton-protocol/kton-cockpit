package recordermod

import (
	"context"
	"testing"
	"time"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// Two steps made the same bytes (a version and a rerun based on it): the story lists first the one the check-out
// says this file came from, whichever the registry answers first.
func TestTheStoryListsTheCheckedOutMakerFirst(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	r.Write(t, "figures/eda.png", "the same bytes\n")
	first := author(t, r, nil, []string{"figures/eda.png"}, "Rscript script/eda.R")
	second := author(t, r, nil, []string{"figures/eda.png"}, "Rscript script/eda.R --again")
	ctx := context.Background()
	c, err := cockpit.Open(ctx, cockpit.Start{Dir: r.Root})
	if err != nil {
		t.Fatal(err)
	}
	h, err := fileHash(r.Root + "/figures/eda.png")
	if err != nil {
		t.Fatal(err)
	}
	ids := producers(ctx, c, h)
	c.Close()
	if len(ids) != 2 {
		t.Fatalf("producers %v, want both steps", ids)
	}
	for _, want := range []string{first, second} {
		if err := writeManifest(r.Root, []entry{{Path: "figures/eda.png", Step: want, Version: want, Hash: h, When: time.Now().UTC().Format(time.RFC3339)}}); err != nil {
			t.Fatal(err)
		}
		c, err := cockpit.Open(ctx, cockpit.Start{Dir: r.Root})
		if err != nil {
			t.Fatal(err)
		}
		got := checkedOutFirst(ctx, c, r.Root, "figures/eda.png", h, producers(ctx, c, h))
		c.Close()
		if len(got) != 2 || got[0] != want {
			t.Errorf("checked out %s: makers in order %v", short(want), got)
		}
	}
	// a file not in the manifest keeps the registry's order
	c, err = cockpit.Open(ctx, cockpit.Start{Dir: r.Root})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if got := checkedOutFirst(ctx, c, r.Root, "figures/other.png", h, ids); got[0] != ids[0] {
		t.Errorf("a file not checked out: %v, want the registry's order %v", got, ids)
	}
}
