package recordermod

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// kton-review on #708: the story verb itself, not only checkedOutFirst, lists the checked-out maker first.
func TestStoryVerbListsTheCheckedOutMakerFirst(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	t.Chdir(r.Root)
	r.Write(t, "figures/eda.png", "the same bytes\n")
	first := author(t, r, nil, []string{"figures/eda.png"}, "Rscript script/eda.R")
	second := author(t, r, nil, []string{"figures/eda.png"}, "Rscript script/eda.R --again")
	h, err := fileHash(r.Root + "/figures/eda.png")
	if err != nil {
		t.Fatal(err)
	}
	same := func(a, b string) bool {
		a, b = strings.TrimPrefix(a, "sha256:"), strings.TrimPrefix(b, "sha256:")
		return a != "" && b != "" && (strings.HasPrefix(a, b) || strings.HasPrefix(b, a))
	}
	for _, want := range []string{first, second} {
		if err := writeManifest(r.Root, []entry{{Path: "figures/eda.png", Step: want, Version: want, Hash: h, When: time.Now().UTC().Format(time.RFC3339)}}); err != nil {
			t.Fatal(err)
		}
		var s story
		out := capture(t, func() error { return cmdStory(context.Background(), []string{"--json", "figures/eda.png"}) })
		if err := json.Unmarshal([]byte(out), &s); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		var made []string
		for _, st := range s.Steps {
			if st.Role == "made" {
				made = append(made, st.ID)
			}
		}
		if len(made) != 2 || !same(made[0], want) {
			t.Errorf("checked out %s: story makers in order %v", short(want), made)
		}
	}
}
