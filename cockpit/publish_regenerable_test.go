package cockpit

import (
	"context"
	"errors"
	"strings"
	"testing"

	"kton.dev/plankton/core"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
)

// A regenerable input is named by hash in the record and left out of the commit and the locators; one that is
// not an input is refused (ADR-030 item 8).
func TestPublish_ARegenerableInputIsRecordedNotCommitted(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	r.Write(t, "data/in.txt", "in\n")
	r.Write(t, "data/range/pack", "regenerable\n")
	r.Write(t, "data/out.txt", "out\n")
	c := New(Start{})
	_, err := c.Publish(context.Background(), PublishRequest{Cmd: "x", Inputs: []string{"data/in.txt"},
		Outputs: []string{"data/out.txt"}, Regenerable: []string{"data/range/pack"}})
	var ref *Refusal
	if !errors.As(err, &ref) || ref.Code != "argument" {
		t.Fatalf("a regenerable path that is no input: want refused argument, got %v", err)
	}
	pub, err := c.Publish(context.Background(), PublishRequest{Cmd: "x", Inputs: []string{"data/in.txt", "data/range/pack"},
		Outputs: []string{"data/out.txt"}, Regenerable: []string{"data/range/pack"}})
	if err != nil {
		t.Fatal(err)
	}
	if tracked := r.Git(t, "ls-files", "--", "data"); strings.Contains(tracked, "data/range/pack") || !strings.Contains(tracked, "data/in.txt") {
		t.Errorf("want data/in.txt committed and data/range/pack not:\n%s", tracked)
	}
	if _, ok := pub.Locators["data/range/pack"]; ok {
		t.Error("a regenerable input got a locator")
	}
	f, err := binaries.New(r.Config(t)).Foton(context.Background(), pub.FotonID)
	if err != nil {
		t.Fatal(err)
	}
	named := false
	for _, in := range f.Inputs {
		named = named || (in.Path == "data/range/pack" && in.Hash == core.HashBytes([]byte("regenerable\n")))
	}
	if !named {
		t.Errorf("the record does not name the regenerable input by hash: %+v", f.Inputs)
	}
}
