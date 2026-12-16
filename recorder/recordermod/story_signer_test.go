package recordermod

import (
	"context"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// The story names who signed each step as this repository's trust configuration calls the key that verified it,
// not only the keyid: a colleague reading the story after a checkout sees the publisher's name (T17, recorded-flow
// A.13/B.13: "it names every checked-in record and user-a").
func TestTheStoryNamesTheSignerOfEachStep(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	t.Chdir(r.Root)
	r.Write(t, "models/run1.lst", "run1\n")
	id := author(t, r, nil, []string{"models/run1.lst"}, "nmfe75 models/run1.mod models/run1.lst")

	want := testrepo.SessionID + " (self)"
	s := storyOf(t, "models/run1.lst")
	found := false
	for _, st := range s.Steps {
		if st.ID != id {
			continue
		}
		found = true
		if st.Signer == "" || st.SignerName != want {
			t.Errorf("step %s: signer %q, signerName %q; want the keyid and %q", short(id), st.Signer, st.SignerName, want)
		}
	}
	if !found {
		t.Fatalf("the story has no step %s: %+v", short(id), s.Steps)
	}
	out := capture(t, func() error { return cmdStory(context.Background(), []string{"models/run1.lst"}) })
	if !strings.Contains(out, "signed by  "+want) {
		t.Errorf("the story's text names no signer:\n%s", out)
	}
}
