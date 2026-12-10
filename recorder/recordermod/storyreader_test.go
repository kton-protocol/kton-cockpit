package recordermod

import (
	"context"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// wordsBackend is a fakeBackend that keeps the step's words on the step, as the improve steps store does.
type wordsBackend struct {
	fakeBackend
	words StepWords
}

func (b wordsBackend) Story(_ context.Context, root, id string) (StepWords, error) {
	if id == b.local {
		return b.words, nil
	}
	return StepWords{}, nil
}

// A record with no claims here gets its description and rationale from the backend's step, marked as the
// step's, the step's based-on apart from the signed corpus, and which foton it was published as.
func TestTheStoryReadsTheWordsTheBackendKeepsOnTheStep(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	r.Write(t, "models/run2.lst", "run2\n")
	ctx := context.Background()
	local := author(t, r, nil, []string{"models/run2.lst"}, "nmfe75 models/run2.mod models/run2.lst")
	publisher := "sha256:" + strings.Repeat("ab", 32)
	run1 := "sha256:" + strings.Repeat("cd", 32)
	c, err := cockpit.Open(ctx, cockpit.Start{Dir: r.Root})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	f, err := c.Foton(ctx, local)
	if err != nil {
		t.Fatal(err)
	}

	SetResolver(fakeBackend{alias: publisher, local: local})
	plain := step(ctx, c, r.Root, f, "made")
	if len(plain.Description)+len(plain.Rationale)+len(plain.BasedOn) != 0 || plain.Published != "" || plain.StepBasedOn != "" || plain.WordsFrom != "" {
		t.Fatalf("a Resolver that reads no stories changed the story: %+v", plain)
	}

	SetResolver(wordsBackend{fakeBackend{alias: publisher, local: local},
		StepWords{Description: "run1 with IIV on V", Rationale: "IIV needed for V", BasedOn: run1, Published: publisher}})
	defer SetResolver(nil)
	st := step(ctx, c, r.Root, f, "made")
	if len(st.Description) != 1 || st.Description[0] != "run1 with IIV on V" ||
		len(st.Rationale) != 1 || st.Rationale[0] != "IIV needed for V" ||
		st.WordsFrom != "step" || st.StepBasedOn != run1 || st.Published != publisher {
		t.Fatalf("story step %+v", st)
	}
	// What the step says stays apart from the record: the signed corpus is empty here.
	if len(st.BasedOn) != 0 {
		t.Fatalf("the step's based-on went into the signed basedOn: %+v", st)
	}
}
