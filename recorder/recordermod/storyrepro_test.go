package recordermod

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// reproBackend keeps a step's reruns, as improve keeps its reproduce child steps.
type reproBackend struct {
	fakeBackend
	repros []Reproduction
}

func (b reproBackend) Story(_ context.Context, root, id string) (StepWords, error) {
	if id == b.local {
		return StepWords{Reproductions: b.repros}, nil
	}
	return StepWords{}, nil
}

// The story shows the reruns the backend keeps for a step, with what they gave (T37, improve: a rerun that
// differs is a child step, and the story says so).
func TestTheStoryShowsTheBackendsReproductions(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	t.Chdir(r.Root)
	r.Write(t, "figures/t/stamp.txt", "1\n")
	local := author(t, r, nil, []string{"figures/t/stamp.txt"}, "sh R/stamp.R")
	when := time.Date(2026, 12, 15, 12, 0, 0, 0, time.Local)
	SetResolver(reproBackend{fakeBackend{alias: local, local: local}, []Reproduction{
		{When: when, By: "user-a", Result: "differs", Differs: []string{"figures/t/stamp.txt"}, Record: "ST-1"}}})
	defer SetResolver(nil)

	var s story
	out := capture(t, func() error { return cmdStory(context.Background(), []string{"--json", "figures/t/stamp.txt"}) })
	if err := json.Unmarshal([]byte(out), &s); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if len(s.Steps) == 0 || len(s.Steps[0].Reproductions) != 1 || s.Steps[0].Reproductions[0].Result != "differs" ||
		s.Steps[0].Reproductions[0].Record != "ST-1" {
		t.Fatalf("story steps %+v", s.Steps)
	}
	text := capture(t, func() error { return cmdStory(context.Background(), []string{"figures/t/stamp.txt"}) })
	if !strings.Contains(text, "reproduced 15.12. by user-a · differs (figures/t/stamp.txt)") {
		t.Errorf("story text:\n%s", text)
	}
}
