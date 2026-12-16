package cockpit

import (
	"context"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// kton-review #760: a hash-only input that is also an output is still committed (it is an output), and under
// --base a hash-only path is mapped like the inputs it must be one of (SPEC §7.1).
func TestPublish_HashOnlyUnderBaseAndAsAnOutput(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	r.Write(t, "data/state.csv", "id\n1\n")
	r.Write(t, "data/out.txt", "out\n")
	c := New(Start{})
	if _, err := c.Publish(context.Background(), PublishRequest{Cmd: "x", Inputs: []string{"data/state.csv"},
		Outputs: []string{"data/state.csv", "data/out.txt"}, HashOnly: []string{"data/state.csv"}}); err != nil {
		t.Fatal(err)
	}
	if tracked := r.Git(t, "ls-files", "--", "data"); !strings.Contains(tracked, "data/state.csv") {
		t.Errorf("a hash-only input that is also an output was not committed:\n%s", tracked)
	}
	r.Write(t, "sub/private.csv", "id\n2\n")
	r.Write(t, "sub/out.txt", "out2\n")
	if _, err := c.Publish(context.Background(), PublishRequest{Cmd: "y", Base: "sub", Inputs: []string{"private.csv"},
		Outputs: []string{"out.txt"}, HashOnly: []string{"private.csv"}}); err != nil {
		t.Fatalf("a hash-only input under --base: %v", err)
	}
	if tracked := r.Git(t, "ls-files", "--", "sub"); strings.Contains(tracked, "sub/private.csv") || !strings.Contains(tracked, "sub/out.txt") {
		t.Errorf("under --base: want sub/out.txt committed and sub/private.csv not:\n%s", tracked)
	}
}
