package recordermod

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/source"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// kton-review #620: a source pulled before, whose remote is gone now, is still readable from its clone; only
// the pull says it failed, and the list names it (a newer version may be there).
func TestReview620APullThatFailsOnACachedSourceIsSaid(t *testing.T) {
	ctx := context.Background()
	userA := testrepo.New(t)
	c, err := cockpit.Open(ctx, cockpit.Start{Dir: userA.Root})
	if err != nil {
		t.Fatal(err)
	}
	userA.Write(t, "models/run2.lst", "run2\n")
	if _, err := c.Publish(ctx, cockpit.PublishRequest{Cmd: "nmfe75 run2", Outputs: []string{"models/run2.lst"}}); err != nil {
		t.Fatal(err)
	}
	c.Close()
	userB := testrepo.New(t)
	raw := testrepo.DefaultConfig()
	var spec source.Spec
	b, _ := json.Marshal(map[string]string{"name": "user-a", "kind": "git", "url": userA.Origin})
	if err := json.Unmarshal(b, &spec); err != nil {
		t.Fatal(err)
	}
	raw.Federation.Sources = []source.Spec{spec}
	userB.WriteConfig(t, raw)
	userB.Use(t)
	t.Chdir(userB.Root)
	if _, err := cockpit.PullSources(ctx, userB.Config(t), ""); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(userA.Origin, userA.Origin+".moved"); err != nil { // the remote is gone; the clone stays
		t.Fatal(err)
	}
	userB.Write(t, "models/run2.lst", "mine\n")
	mine := author(t, userB, nil, []string{"models/run2.lst"}, "nmfe75 run2")
	h, _ := fileHash(filepath.Join(userB.Root, "models/run2.lst"))
	if err := writeManifest(userB.Root, []entry{{Path: "models/run2.lst", Step: mine, Version: mine, Hash: h, Call: "nmfe75 run2", By: []string{mine}}}); err != nil {
		t.Fatal(err)
	}
	var got struct{ NotRead []unreadSource }
	out := capture(t, func() error { return cmdCheckout(ctx, []string{"--list", "--json"}) })
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if len(got.NotRead) != 1 || got.NotRead[0].Name != "user-a" {
		t.Errorf("notRead = %+v, want user-a (its pull failed)", got.NotRead)
	}
}
