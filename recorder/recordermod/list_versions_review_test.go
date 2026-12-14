package recordermod

import (
	"context"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/source"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// kton-review #620: a step with another command that writes the path is no version of it; a rerun here
// published as based on the checked-out step is where the file is from now, not a newer version.
func TestReview620OtherCommandAndRerunHere(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	t.Chdir(r.Root)
	ctx := context.Background()
	cmd := "nmfe75 models/run2.mod models/run2.lst"
	ins, outs := []string{"data/pk.csv", "models/run2.mod"}, []string{"models/run2.lst"}
	r.Write(t, "data/pk.csv", "id,dv\n1,2\n")
	r.Write(t, "models/run2.mod", "$THETA 1\n")
	r.Write(t, "models/run2.lst", "run2\n")
	run2 := author(t, r, ins, outs, cmd)
	h, _ := fileHash(filepath.Join(r.Root, "models/run2.lst"))
	if err := writeManifest(r.Root, []entry{{Path: "models/run2.lst", Step: run2, Version: run2, Hash: h, Call: cmd, By: []string{run2}}}); err != nil {
		t.Fatal(err)
	}
	r.Write(t, "models/run2.lst", "a script's\n")
	script := author(t, r, []string{"data/pk.csv"}, outs, "Rscript R/fake.R")
	r.Write(t, "models/run2.mod", "$OMEGA 0.1\n")
	r.Write(t, "models/run2.lst", "run2 here\n")
	c, err := cockpit.Open(ctx, cockpit.Start{Dir: r.Root})
	if err != nil {
		t.Fatal(err)
	}
	pub, err := c.Publish(ctx, cockpit.PublishRequest{Cmd: cmd, Inputs: ins, Outputs: outs, Corpus: []string{run2}})
	c.Close()
	if err != nil {
		t.Fatal(err)
	}
	var got struct{ Files []listed }
	out := capture(t, func() error { return cmdCheckout(ctx, []string{"--list", "--json"}) })
	if err := json.Unmarshal([]byte(out), &got); err != nil || len(got.Files) != 1 {
		t.Fatalf("%v: %s", err, out)
	}
	l := got.Files[0]
	if slices.Contains(l.OtherVersions, script) || slices.Contains(l.Newer, script) {
		t.Errorf("another command's step listed as a version: %+v", l)
	}
	if l.HereVersion != pub.FotonID || slices.Contains(l.Newer, pub.FotonID) {
		t.Errorf("the rerun here: %+v, want here now from %s and not newer", l, short(pub.FotonID))
	}
}

// The step the checked-out one names as its own based-on is older: not listed as any version (M3).
func TestCheckoutListLeavesOutTheStepsOwnBasedOn(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	t.Chdir(r.Root)
	ctx := context.Background()
	cmd := "nmfe75 models/run2.mod models/run2.lst"
	ins, outs := []string{"data/pk.csv", "models/run2.mod"}, []string{"models/run2.lst"}
	r.Write(t, "data/pk.csv", "id,dv\n1,2\n")
	r.Write(t, "models/run2.mod", "$THETA 1\n")
	r.Write(t, "models/run2.lst", "run2 v1\n")
	v1 := author(t, r, ins, outs, cmd)
	r.Write(t, "models/run2.mod", "$THETA 2\n")
	r.Write(t, "models/run2.lst", "run2 v2\n")
	c, err := cockpit.Open(ctx, cockpit.Start{Dir: r.Root})
	if err != nil {
		t.Fatal(err)
	}
	v2, err := c.Publish(ctx, cockpit.PublishRequest{Cmd: cmd, Inputs: ins, Outputs: outs, Corpus: []string{v1}})
	c.Close()
	if err != nil {
		t.Fatal(err)
	}
	h, _ := fileHash(filepath.Join(r.Root, "models/run2.lst"))
	if err := writeManifest(r.Root, []entry{{Path: "models/run2.lst", Step: v2.FotonID, Version: v2.FotonID, Hash: h, Call: cmd, By: []string{v2.FotonID}}}); err != nil {
		t.Fatal(err)
	}
	var got struct{ Files []listed }
	out := capture(t, func() error { return cmdCheckout(ctx, []string{"--list", "--json"}) })
	if err := json.Unmarshal([]byte(out), &got); err != nil || len(got.Files) != 1 {
		t.Fatalf("%v: %s", err, out)
	}
	if l := got.Files[0]; slices.Contains(l.Newer, v1) || slices.Contains(l.OtherVersions, v1) {
		t.Errorf("the step's own based-on listed as a version: %+v", l)
	}
}

// A federation source the list cannot pull is named in notRead and said once at the end (M5).
func TestCheckoutListSaysASourceItCouldNotPull(t *testing.T) {
	r := testrepo.New(t)
	raw := testrepo.DefaultConfig()
	var spec source.Spec
	b, _ := json.Marshal(map[string]string{"name": "gone", "kind": "git", "remote": filepath.Join(t.TempDir(), "nowhere.git"), "branch": "user-a"})
	if err := json.Unmarshal(b, &spec); err != nil {
		t.Fatal(err)
	}
	raw.Federation.Sources = []source.Spec{spec}
	r.WriteConfig(t, raw)
	r.Use(t)
	t.Chdir(r.Root)
	ctx := context.Background()
	r.Write(t, "data/pk.csv", "id,dv\n1,2\n")
	r.Write(t, "models/run2.lst", "run2\n")
	run2 := author(t, r, []string{"data/pk.csv"}, []string{"models/run2.lst"}, "nmfe75 run2")
	h, _ := fileHash(filepath.Join(r.Root, "models/run2.lst"))
	if err := writeManifest(r.Root, []entry{{Path: "models/run2.lst", Step: run2, Version: run2, Hash: h, Call: "nmfe75 run2", By: []string{run2}}}); err != nil {
		t.Fatal(err)
	}
	var got struct{ NotRead []unreadSource }
	out := capture(t, func() error { return cmdCheckout(ctx, []string{"--list", "--json"}) })
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if len(got.NotRead) != 1 || got.NotRead[0].Name != "gone" {
		t.Errorf("notRead = %+v, want the source gone", got.NotRead)
	}
	unread.Lock()
	unread.by = nil // one process per command; the test reruns in this one
	unread.Unlock()
	text := capture(t, func() error { return cmdCheckout(ctx, []string{"--list"}) })
	if strings.Count(text, "gone") != 1 || !strings.Contains(text, "a newer version may be there") {
		t.Errorf("text does not say the source once:\n%s", text)
	}
}

// The list pulls the federation sources first, so a colleague's version pushed after the last pull is
// listed (M5).
func TestCheckoutListPullsFirstAndSeesALaterPush(t *testing.T) {
	ctx := context.Background()
	cmd := "nmfe75 models/run2.mod models/run2.lst"
	ins, outs := []string{"data/pk.csv", "models/run2.mod"}, []string{"models/run2.lst"}
	userA := testrepo.New(t)
	publishAs := func(corpus ...string) string {
		t.Helper()
		c, err := cockpit.Open(ctx, cockpit.Start{Dir: userA.Root})
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		res, err := c.Publish(ctx, cockpit.PublishRequest{Cmd: cmd, Inputs: ins, Outputs: outs, Corpus: corpus})
		if err != nil {
			t.Fatal(err)
		}
		return res.FotonID
	}
	userA.Write(t, "data/pk.csv", "id,dv\n1,2\n")
	userA.Write(t, "models/run2.mod", "$THETA 1\n")
	userA.Write(t, "models/run2.lst", "run2 v1\n")
	run2 := publishAs()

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
	if _, err := cockpit.New(cockpit.Start{}).TrustAdd(ctx, cockpit.TrustAddRequest{Tier: "peers", Source: "user-a", Yes: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := cockpit.PullSources(ctx, userB.Config(t), ""); err != nil {
		t.Fatal(err)
	}
	userB.Write(t, "models/run2.lst", "run2 v1\n")
	h, _ := fileHash(filepath.Join(userB.Root, "models/run2.lst"))
	if err := writeManifest(userB.Root, []entry{{Path: "models/run2.lst", Step: run2, Version: run2, Hash: h, Call: cmd, By: []string{run2}}}); err != nil {
		t.Fatal(err)
	}

	userA.Write(t, "models/run2.mod", "$THETA 2\n")
	userA.Write(t, "models/run2.lst", "run2 v2\n")
	userA.Use(t) // the cockpit reads COCKPIT_REPO_DIR before Start.Dir
	v2 := publishAs(run2)
	userB.Use(t)

	var got struct{ Files []listed }
	out := capture(t, func() error { return cmdCheckout(ctx, []string{"--list", "--json"}) })
	if err := json.Unmarshal([]byte(out), &got); err != nil || len(got.Files) != 1 {
		t.Fatalf("%v: %s", err, out)
	}
	// Newer once a git source carries the based-on (K3); until then it is another version.
	if l := got.Files[0]; !slices.Contains(l.Newer, v2) && !slices.Contains(l.OtherVersions, v2) {
		t.Errorf("user-a's v2 %s, pushed after user-b's last pull, is not listed: %+v", short(v2), l)
	}
}
