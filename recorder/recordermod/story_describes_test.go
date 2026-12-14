package recordermod

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// A description and a rationale signed with cockpit init's templates show in the story, in --json and in
// the text (kton-cockpit on 14.12.: the describes predicate is dc:description, so none ever showed).
func TestTheStoryShowsTheSignedDescriptionAndRationale(t *testing.T) {
	r := testrepo.New(t)
	raw := r.Config(t).Raw
	raw.Claims.AllowedTemplates = append(raw.Claims.AllowedTemplates, "describes", "rationale")
	r.WriteConfig(t, raw)
	r.Use(t)
	t.Chdir(r.Root)
	r.Write(t, "models/run2.lst", "run2\n")
	ctx := context.Background()
	id := author(t, r, nil, []string{"models/run2.lst"}, "nmfe75 models/run2.mod models/run2.lst")
	c, err := cockpit.Open(ctx, cockpit.Start{Dir: r.Root})
	if err != nil {
		t.Fatal(err)
	}
	for tpl, v := range map[string]string{"describes": "run1 with IIV on V", "rationale": "IIV needed for V"} {
		if _, err := c.Say(ctx, cockpit.SayRequest{Subject: id, Template: tpl, Fields: map[string]string{"value": v}}); err != nil {
			t.Fatalf("say %s: %v", tpl, err)
		}
	}
	c.Close()
	var s story
	out := capture(t, func() error { return cmdStory(ctx, []string{"--json", "models/run2.lst"}) })
	if err := json.Unmarshal([]byte(out), &s); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if len(s.Steps) != 1 {
		t.Fatalf("steps %+v", s.Steps)
	}
	st := s.Steps[0]
	if len(st.Description) != 1 || st.Description[0] != "run1 with IIV on V" || len(st.Rationale) != 1 || st.Rationale[0] != "IIV needed for V" || st.WordsFrom != "" {
		t.Fatalf("story step %+v", st)
	}
	text := capture(t, func() error { return cmdStory(ctx, []string{"models/run2.lst"}) })
	for _, w := range []string{"describes  run1 with IIV on V\n", "rationale  IIV needed for V\n"} {
		if !strings.Contains(text, w) {
			t.Fatalf("text lacks %q:\n%s", w, text)
		}
	}
}
