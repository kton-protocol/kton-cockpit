package recordermod

import (
	"context"
	"errors"
	"testing"
)

// countingBackend answers from a server far away: it counts how often each record is asked about.
type countingBackend struct {
	fakeBackend
	asked map[string]int
	err   error
}

func (b countingBackend) Story(_ context.Context, root, id string) (StepWords, error) {
	b.asked[id]++
	return StepWords{Description: "words of " + id}, b.err
}

// The story asks the backend for each step once, also when it does not answer: every question is several requests.
func TestTheStoryAsksTheBackendOnceForEachStep(t *testing.T) {
	for name, err := range map[string]error{"it answers": nil, "it does not answer": errors.New("no connection")} {
		t.Run(name, func(t *testing.T) {
			_, ids := chainRepo(t)
			b := countingBackend{asked: map[string]int{}, err: err}
			SetResolver(b)
			defer SetResolver(nil)
			for i := 1; i <= 2; i++ { // a new command asks again
				clear(b.asked)
				if err := cmdStory(context.Background(), []string{"gof.png"}); err != nil {
					t.Fatal(err)
				}
				for _, step := range []string{"gof", "run1", "qc", "pull", "report"} {
					if b.asked[ids[step]] != 1 {
						t.Errorf("story %d: asked %d times about %s, want once", i, b.asked[ids[step]], step)
					}
				}
			}
			s, _ := chainStory(t, "gof.png")
			for _, st := range s.Steps {
				if got := len(st.Description) == 1 && st.Description[0] == "words of "+st.ID; got != (err == nil) {
					t.Errorf("%s: description %q", short(st.ID), st.Description)
				}
			}
		})
	}
}
