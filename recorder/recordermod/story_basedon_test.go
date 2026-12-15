package recordermod

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// The based-on claim the story editor says for a new version of a published step shows in the story
// (storytelling 15.12.: it showed both versions without the link, only the corpus and the improve step's word).
func TestTheStoryShowsASaidBasedOn(t *testing.T) {
	r := testrepo.New(t)
	tpl, err := os.ReadFile(filepath.Join("testdata", "based-on.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.Root, ".kton", "templates", "based-on.json"), tpl, 0o644); err != nil {
		t.Fatal(err)
	}
	raw := r.Config(t).Raw
	raw.Claims.AllowedTemplates = append(raw.Claims.AllowedTemplates, "based-on")
	r.WriteConfig(t, raw)
	r.Use(t)
	t.Chdir(r.Root)
	ctx := context.Background()
	r.Write(t, "out/eda.txt", "one\n")
	old := author(t, r, nil, []string{"out/eda.txt"}, "python eda.py")
	r.Write(t, "out/eda.txt", "two\n")
	now := author(t, r, nil, []string{"out/eda.txt"}, "python eda.py")
	c, err := cockpit.Open(ctx, cockpit.Start{Dir: r.Root})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Say(ctx, cockpit.SayRequest{Subject: now, Template: "based-on", Fields: map[string]string{"based-on": old, "why": "new version of python eda.py"}}); err != nil {
		t.Fatalf("say based-on: %v", err)
	}
	c.Close()
	var s story
	out := capture(t, func() error { return cmdStory(ctx, []string{"--json", "out/eda.txt"}) })
	if err := json.Unmarshal([]byte(out), &s); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	var st *storyStep
	for i := range s.Steps {
		if s.Steps[i].ID == now {
			st = &s.Steps[i]
		}
	}
	if st == nil || len(st.SaidBasedOn) != 1 || st.SaidBasedOn[0] != old {
		t.Fatalf("want the new version said based on %s: %+v", old, s.Steps)
	}
	text := capture(t, func() error { return cmdStory(ctx, []string{"out/eda.txt"}) })
	if !strings.Contains(text, "  (said)\n") {
		t.Fatalf("text lacks the said based-on:\n%s", text)
	}
}
