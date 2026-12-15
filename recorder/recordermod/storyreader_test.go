package recordermod

import (
	"context"
	"encoding/json"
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

// mapBackend publishes each record of its map as the foton the map names.
type mapBackend struct {
	fakeBackend
	published map[string]string
}

func (b mapBackend) Story(_ context.Context, root, id string) (StepWords, error) {
	return StepWords{Published: b.published[id]}, nil
}

// Every record a story names (the step, the versions its inputs used and have here, its based-on) is mapped
// to the foton it was published as, so a person reads the ids the publisher and others use (T7, T18).
func TestTheStoryNamesThePublishersIDOfEveryRecordItMentions(t *testing.T) {
	ctx := context.Background()
	steps := []storyStep{{ID: "sha256:run2", StepBasedOn: "sha256:run1", SaidBasedOn: []string{"sha256:run0"},
		Inputs: []storyInput{{Path: "data/derived/pk_obs.csv", Used: "sha256:eda1", Here: "sha256:eda2"}}}}
	SetResolver(fakeBackend{})
	if got := publishedAs(ctx, t.TempDir(), steps); got != nil {
		t.Fatalf("a Resolver that reads no stories mapped %v", got)
	}
	SetResolver(mapBackend{published: map[string]string{
		"sha256:run2": "sha256:pub-run2", "sha256:run1": "sha256:pub-run1", "sha256:eda1": "sha256:pub-eda1",
		"sha256:run0": "sha256:pub-run0",
		"sha256:eda2": "sha256:eda2", // published as itself: nothing to say
	}})
	defer SetResolver(nil)
	got := publishedAs(ctx, t.TempDir(), steps)
	want := map[string]string{"sha256:run2": "sha256:pub-run2", "sha256:run1": "sha256:pub-run1", "sha256:eda1": "sha256:pub-eda1", "sha256:run0": "sha256:pub-run0"}
	if len(got) != len(want) {
		t.Fatalf("publishedAs = %v, want %v", got, want)
	}
	for k, v := range want {
		if got[k] != v {
			t.Fatalf("publishedAs = %v, want %v", got, want)
		}
	}
}

// storyBackend keeps the step's words on the local record and knows the foton every record was published as.
type storyBackend struct {
	fakeBackend
	words     StepWords
	published map[string]string
}

func (b storyBackend) Story(_ context.Context, root, id string) (StepWords, error) {
	w := StepWords{Published: b.published[id]}
	if id == b.local {
		w = b.words
	}
	return w, nil
}

// recorder story, end to end with a backend that rebuilt the records here: --json carries publishedAs for
// the step and its based-on, and the text marks the publisher's id as the step's word, not signed here.
func TestTheStoryCommandShowsThePublishersIDsAsTheSteps(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	t.Chdir(r.Root)
	r.Write(t, "models/run2.lst", "run2\n")
	ctx := context.Background()
	local := author(t, r, nil, []string{"models/run2.lst"}, "nmfe75 models/run2.mod models/run2.lst")
	publisher := "sha256:" + strings.Repeat("ab", 32)
	run1 := "sha256:" + strings.Repeat("cd", 32)
	run1Published := "sha256:" + strings.Repeat("ef", 32)
	SetResolver(storyBackend{fakeBackend: fakeBackend{alias: publisher, local: local},
		words:     StepWords{BasedOn: run1, Published: publisher},
		published: map[string]string{run1: run1Published}})
	defer SetResolver(nil)

	var s story
	out := capture(t, func() error { return cmdStory(ctx, []string{"--json", "models/run2.lst"}) })
	if err := json.Unmarshal([]byte(out), &s); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if s.PublishedAs[local] != publisher || s.PublishedAs[run1] != run1Published || len(s.PublishedAs) != 2 {
		t.Fatalf("publishedAs = %v, want %s and %s", s.PublishedAs, short(publisher), short(run1Published))
	}

	text := capture(t, func() error { return cmdStory(ctx, []string{"models/run2.lst"}) })
	want := "based on   " + short(run1) + " (published as " + short(run1Published) + ", from the step)  (from the step)"
	if !strings.Contains(text, want) {
		t.Fatalf("the text does not mark the publisher's id as the step's:\nwant %q in\n%s", want, text)
	}
}
