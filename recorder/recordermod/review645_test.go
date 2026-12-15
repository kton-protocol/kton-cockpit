package recordermod

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// kton-review #645: only defaultScope "branch" is the branch's scope; another value is "no".
func TestReview645_DoctorOnlyBranchCounts(t *testing.T) {
	files := map[string]string{}
	e := fakeMachine(t, "linux", nil, files)
	proj := filepath.Join(e.home, "proj")
	put(t, filepath.Join(proj, ".kton", "cockpit.config.json"), "{}\n")
	e.dir = proj
	files[filepath.Join(proj, ".kton", "cockpit.config.json")] = `{"claims": {"defaultScope": "sha256:` + strings.Repeat("a", 64) + `"}}`
	if c := check(t, doctor(e), "publish", "claims go to your branch's scope"); c.Verdict != "no" {
		t.Errorf("a fixed scope id: %+v, want no", c)
	}
}

// kton-review #645: two claims in one branch scope: the step names the branch once.
func TestReview645_TheStoryNamesABranchOnce(t *testing.T) {
	r := testrepo.New(t)
	raw := r.Config(t).Raw
	raw.Claims.AllowedTemplates = append(raw.Claims.AllowedTemplates, "describes")
	raw.Claims.DefaultScope = "branch"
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
	for _, v := range []string{"first", "second"} {
		if _, err := c.Say(ctx, cockpit.SayRequest{Subject: id, Template: "describes", Fields: map[string]string{"value": v}}); err != nil {
			t.Fatalf("say: %v", err)
		}
	}
	c.Close()
	text := capture(t, func() error { return cmdStory(ctx, []string{"models/run2.lst"}) })
	if n := strings.Count(text, "said in "); n != 1 || strings.Contains(text, ", branch ") {
		t.Fatalf("said in %d times or twice on a line:\n%s", n, text)
	}
}
