package recordermod

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/source"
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

// kton-review #798: the cross-person case. user-b's story of a file user-a published names user-a as user-b's
// trust configuration calls user-a's key (its file name and tier), read through a federation source of
// user-a's registry; with that key not trusted here, no story names user-a (a keyid alone borrows no name).
func TestTheStoryNamesAnotherPersonsSignerThroughTheTrustConfiguration(t *testing.T) {
	a := testrepo.New(t)
	a.Write(t, "models/run1.lst", "run1 by user-a\n")
	id := author(t, a, nil, []string{"models/run1.lst"}, "nmfe75 models/run1.mod models/run1.lst")
	pub, err := os.ReadFile(filepath.Join(a.Root, ".kton", "keys", "self", testrepo.SessionID+".pub"))
	if err != nil {
		t.Fatal(err)
	}

	for name, trusted := range map[string]bool{"user-a trusted": true, "user-a not trusted": false} {
		t.Run(name, func(t *testing.T) { // each its own COCKPIT_REPO_DIR and folder
			b := testrepo.New(t)
			cfg := b.Config(t)
			var spec source.Spec
			raw, _ := json.Marshal(map[string]string{"name": "colleague", "kind": "dir", "path": a.Root})
			if err := json.Unmarshal(raw, &spec); err != nil {
				t.Fatal(err)
			}
			cfg.Raw.Federation.Sources = append(cfg.Raw.Federation.Sources, spec)
			if trusted {
				testrepo.TrustPub(t, cfg, "colleagues", "user-a", string(pub))
			}
			b.WriteConfig(t, cfg.Raw)
			b.Use(t)
			t.Chdir(b.Root)
			b.Write(t, "models/run1.lst", "run1 by user-a\n")

			want := ""
			if trusted {
				want = "user-a (colleagues)"
			}
			var step *storyStep
			s := storyOf(t, "models/run1.lst")
			for i := range s.Steps {
				if s.Steps[i].ID == id {
					step = &s.Steps[i]
				}
			}
			if step == nil && !trusted {
				return // no key here verifies it: the union does not show the record, so nothing names user-a
			}
			if step == nil {
				t.Fatalf("user-b's story has no step %s: %+v", short(id), s.Steps)
			}
			if step.Signer == "" || step.SignerName != want {
				t.Errorf("signer %q, signerName %q; want the keyid and %q", step.Signer, step.SignerName, want)
			}
			out := capture(t, func() error { return cmdStory(context.Background(), []string{"models/run1.lst"}) })
			if got := strings.Contains(out, "signed by  user-a"); got != trusted {
				t.Errorf("the story's text names user-a: %v, want %v\n%s", got, trusted, out)
			}
		})
	}
}
