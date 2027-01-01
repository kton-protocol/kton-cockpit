package recordermod

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// Two people in one git project: each one's key is in the tier self, as keygen puts it there. Only the step signed with
// this checkout's own key is mine.
func TestAColleaguesStepInGitIsNotMine(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	t.Chdir(r.Root)
	r.Write(t, "gof.txt", "gof\n")
	author(t, r, nil, []string{"gof.txt"}, "Rscript gof.R")
	for bin, name := range map[string]string{"plankton": "user-b", "nekton": "user-b-claims"} {
		c := exec.Command(filepath.Join(r.Bin, bin), "keygen", name)
		c.Dir = r.Keys
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		b, err := os.ReadFile(filepath.Join(r.Keys, name+".pub"))
		if err != nil {
			t.Fatal(err)
		}
		r.Write(t, filepath.Join(".kton", "keys", "self", name+".pub"), string(b))
	}
	id, err := json.Marshal(map[string]string{"session_id": "user-b", "plankton_key": r.Key("user-b"), "nekton_key": r.Key("user-b-claims")})
	if err != nil {
		t.Fatal(err)
	}
	r.Write(t, filepath.Join(".kton", "local", "identity.json"), string(id))
	r.Write(t, "fit.txt", "fit\n")
	author(t, r, nil, []string{"fit.txt"}, "Rscript fit.R")
	for file, want := range map[string]storyOwner{"gof.txt": {Name: testrepo.SessionID, From: "key"}, "fit.txt": {Name: "user-b", Mine: true, From: "key"}} {
		var s story
		if err := json.Unmarshal([]byte(capture(t, func() error { return cmdStory(context.Background(), []string{"--json", file}) })), &s); err != nil || len(s.Steps) != 1 || s.Steps[0].Owner == nil {
			t.Fatalf("%v: %+v", err, s)
		}
		got := *s.Steps[0].Owner
		want.ID = s.Steps[0].Signer
		if got != want {
			t.Errorf("%s: owner %+v, want %+v", file, got, want)
		}
	}
}
