package recordermod

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

// countingBackend answers from a server far away: it counts how often each record is asked about.
type countingBackend struct {
	fakeBackend
	mu    *sync.Mutex
	asked map[string]int
	err   error
	wait  func() // what an answer waits for
}

func (b countingBackend) Story(_ context.Context, root, id string) (StepWords, error) {
	b.mu.Lock()
	b.asked[id]++
	b.mu.Unlock()
	if b.wait != nil {
		b.wait()
	}
	return StepWords{Description: "words of " + id}, b.err
}

// The story asks the backend for each step once, also when it does not answer: every question is several requests.
func TestTheStoryAsksTheBackendOnceForEachStep(t *testing.T) {
	for name, err := range map[string]error{"it answers": nil, "it does not answer": errors.New("no connection")} {
		t.Run(name, func(t *testing.T) {
			_, ids := chainRepo(t)
			b := countingBackend{mu: &sync.Mutex{}, asked: map[string]int{}, err: err}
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

// The steps of a chain are asked about at the same time, never more than askedAtOnce: here no answer comes before that many
// are asked for.
func TestTheStoryAsksAboutSeveralStepsAtOnce(t *testing.T) {
	chainRepo(t)
	var mu sync.Mutex
	open, most := 0, 0
	full := make(chan struct{})
	b := countingBackend{mu: &sync.Mutex{}, asked: map[string]int{}, wait: func() {
		mu.Lock()
		open++
		if open > most {
			if most = open; most == askedAtOnce {
				close(full)
			}
		}
		mu.Unlock()
		select {
		case <-full:
			time.Sleep(20 * time.Millisecond) // one more would be asked about now
		case <-time.After(5 * time.Second):
		}
		mu.Lock()
		open--
		mu.Unlock()
	}}
	SetResolver(b)
	defer SetResolver(nil)
	if err := cmdStory(context.Background(), []string{"gof.png"}); err != nil {
		t.Fatal(err)
	}
	if most != askedAtOnce {
		t.Errorf("%d steps asked about at once, want %d", most, askedAtOnce)
	}
}
