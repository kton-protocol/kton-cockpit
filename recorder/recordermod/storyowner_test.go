package recordermod

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// publishedBackend also says offline which foton each record was published as, as the improve module does.
type publishedBackend struct{ storyBackend }

func (b publishedBackend) PublishedIDs(context.Context, string) (map[string]string, error) {
	return b.published, nil
}

// offlineBackend cannot reach its server: it knows the published ids, and nothing a step says.
type offlineBackend struct{ publishedBackend }

func (offlineBackend) Story(context.Context, string, string) (StepWords, error) {
	return StepWords{}, errors.New("no connection")
}

// A record the backend rebuilt here carries this checkout's own signature, whoever made the step: the story names the
// step's owner from the backend, and never takes the reader's key for the person who did the work.
func TestTheStorySaysWhoseStepItIs(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	t.Chdir(r.Root)
	r.Write(t, "gof.txt", "gof\n")
	ctx := context.Background()
	id := author(t, r, nil, []string{"gof.txt"}, "Rscript gof.R")
	publisher := "sha256:" + strings.Repeat("ab", 32)
	known := map[string]string{id: publisher}
	const rebuiltHere = "(this folder's record of the step, rebuilt here)"
	for name, c := range map[string]struct {
		backend Resolver
		want    *storyOwner // ID "key": the signer's
		text    []string
		not     string
		by      string // whose a check-out says it is
	}{
		"git":                        {nil, &storyOwner{ID: "key", Name: "session-1", Mine: true, From: "key"}, []string{"signed by  session-1 (self)\n"}, "step of", "session-1 (self)"},
		"somebody else's":            {publishedBackend{storyBackend{fakeBackend{alias: publisher, local: id}, StepWords{Published: publisher, Owner: &StepOwner{ID: "u1", Name: "user-a"}}, known}}, &storyOwner{ID: "u1", Name: "user-a", From: "backend"}, []string{"step of    user-a  (from the step)", "signed by  session-1 (self)  " + rebuiltHere}, "", "user-a"},
		"one's own":                  {publishedBackend{storyBackend{fakeBackend{alias: publisher, local: id}, StepWords{Published: publisher, Owner: &StepOwner{Name: "user-b", Mine: true}}, known}}, &storyOwner{Name: "user-b", Mine: true, From: "backend"}, []string{"step of    user-b  (from the step)"}, "", "user-b"},
		"an id and no name":          {publishedBackend{storyBackend{fakeBackend{alias: publisher, local: id}, StepWords{Published: publisher, Owner: &StepOwner{ID: "u1"}}, known}}, &storyOwner{ID: "u1", From: "backend"}, []string{"step of    u1  (from the step)"}, "", "u1"},
		"a module that cannot say":   {publishedBackend{storyBackend{fakeBackend{alias: publisher, local: id}, StepWords{Published: publisher}, known}}, nil, []string{"signed by  session-1 (self)  " + rebuiltHere}, "step of", ""},
		"an empty owner":             {publishedBackend{storyBackend{fakeBackend{alias: publisher, local: id}, StepWords{Published: publisher, Owner: &StepOwner{}}, known}}, nil, []string{rebuiltHere}, "step of", ""},
		"known by the step only":     {storyBackend{fakeBackend{alias: publisher, local: id}, StepWords{Published: publisher}, nil}, nil, []string{"signed by  session-1 (self)  " + rebuiltHere}, "step of", "session-1 (self)"},
		"improve does not answer":    {offlineBackend{publishedBackend{storyBackend{fakeBackend{alias: publisher, local: id}, StepWords{}, known}}}, nil, []string{rebuiltHere}, "step of", ""},
		"a step published from here": {storyBackend{fakeBackend{alias: publisher, local: id}, StepWords{Published: id}, nil}, &storyOwner{ID: "key", Name: "session-1", Mine: true, From: "key"}, []string{"signed by  session-1 (self)\n"}, "rebuilt here", "session-1 (self)"},
	} {
		t.Run(name, func(t *testing.T) {
			SetResolver(c.backend)
			defer SetResolver(nil)
			defer setPublished(nil)
			var s story
			if err := json.Unmarshal([]byte(capture(t, func() error { return cmdStory(ctx, []string{"--json", "gof.txt"}) })), &s); err != nil || len(s.Steps) != 1 {
				t.Fatalf("%v: %+v", err, s)
			}
			want := c.want
			if want != nil && want.ID == "key" {
				w := *want
				w.ID = s.Steps[0].Signer
				want = &w
			}
			if got := s.Steps[0].Owner; (got == nil) != (want == nil) || got != nil && *got != *want {
				t.Errorf("owner %+v, want %+v", got, want)
			}
			if s.Steps[0].SignerName != "session-1 (self)" {
				t.Errorf("signerName %q changed", s.Steps[0].SignerName)
			}
			text := capture(t, func() error { return cmdStory(ctx, []string{"gof.txt"}) })
			for _, w := range c.text {
				if !strings.Contains(text, w) {
					t.Errorf("the text lacks %q:\n%s", w, text)
				}
			}
			if c.not != "" && strings.Contains(text, c.not) {
				t.Errorf("the text has %q:\n%s", c.not, text)
			}
			cp, err := cockpit.Open(ctx, cockpit.Start{Dir: r.Root})
			if err != nil {
				t.Fatal(err)
			}
			defer cp.Close()
			loadPublished(ctx, cp)
			f, err := cp.Foton(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			if by := (&whose{c: cp, names: map[string]string{}}).of(ctx, f); by != c.by {
				t.Errorf("a check-out says it is %q, want %q", by, c.by)
			}
		})
	}
}
