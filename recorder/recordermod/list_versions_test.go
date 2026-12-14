package recordermod

import (
	"context"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// newerBackend names a newer version of one record that may not be readable here.
type newerBackend struct {
	fakeBackend
	of, newer string
}

func (b newerBackend) Newer(_ context.Context, root, id string) ([]string, error) {
	if id == b.of {
		return []string{b.newer}, nil
	}
	return nil, nil
}

// checkout --list follows a checked-out file: the step that made the bytes here now (a rerun here, T10), the
// versions resting on the checked-out one (newer: their based-on names it, or the backend says so), and
// other versions of its step whose order is unknown (same command, same path written).
func TestCheckoutListShowsHereNewerAndOtherVersions(t *testing.T) {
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
	h, err := fileHash(filepath.Join(r.Root, "models/run2.lst"))
	if err != nil {
		t.Fatal(err)
	}
	if err := writeManifest(r.Root, []entry{{Path: "models/run2.lst", Step: run2, Version: run2, Hash: h, Call: cmd, By: []string{run2}}}); err != nil {
		t.Fatal(err)
	}
	// another version, order unknown: same command, same data read, run2.lst written
	r.Write(t, "models/run2.mod", "$THETA 2\n")
	r.Write(t, "models/run2.lst", "run2 other\n")
	other := author(t, r, ins, outs, cmd)
	// a newer one: its based-on names run2
	r.Write(t, "models/run2.lst", "run2 newer\n")
	c, err := cockpit.Open(ctx, cockpit.Start{Dir: r.Root})
	if err != nil {
		t.Fatal(err)
	}
	pub, err := c.Publish(ctx, cockpit.PublishRequest{Cmd: cmd, Inputs: ins, Outputs: outs, Corpus: []string{run2}})
	c.Close()
	if err != nil || pub.FotonID == "" {
		t.Fatalf("publish with based-on: %v %+v", err, pub)
	}
	newer := pub.FotonID
	r.Write(t, "models/run2.mod", "$THETA 1\n")
	r.Write(t, "models/run2.lst", "run2\n")

	gone := "sha256:" + strings.Repeat("9a", 32)
	SetResolver(newerBackend{of: run2, newer: gone})
	defer SetResolver(nil)
	read := func() listed {
		t.Helper()
		var got struct{ Files []listed }
		out := capture(t, func() error { return cmdCheckout(ctx, []string{"--list", "--json"}) })
		if err := json.Unmarshal([]byte(out), &got); err != nil || len(got.Files) != 1 {
			t.Fatalf("%v: %s", err, out)
		}
		return got.Files[0]
	}
	l := read()
	if l.Here != "same" || l.HereVersion != "" {
		t.Fatalf("here: %+v", l)
	}
	if !slices.Contains(l.Newer, newer) || !slices.Contains(l.Newer, gone) || slices.Contains(l.Newer, other) {
		t.Fatalf("newer %v, want %s (based on run2) and %s (the backend's)", l.Newer, short(newer), short(gone))
	}
	if !slices.Equal(l.NewerFromStep, []string{gone}) {
		t.Errorf("newerFromStep %v, want only the backend's %s", l.NewerFromStep, short(gone))
	}
	if !slices.Equal(l.OtherVersions, []string{other}) {
		t.Fatalf("other versions %v, want %s", l.OtherVersions, short(other))
	}
	text := capture(t, func() error { return cmdCheckout(ctx, []string{"--list"}) })
	if strings.Contains(text, "other versions") {
		t.Fatalf("other versions are counted only when none is newer:\n%s", text)
	}
	for _, w := range []string{"same     models/run2.lst  " + short(run2) + " · newer: ", short(newer) + " (", short(gone) + " (from the step)"} {
		if !strings.Contains(text, w) {
			t.Fatalf("text lacks %q:\n%s", w, text)
		}
	}

	// a rerun here: the file moves to its version, which is then neither newer nor another version
	r.Write(t, "models/run2.mod", "$OMEGA 0.1\n")
	r.Write(t, "models/run2.lst", "run2 here\n")
	here := author(t, r, ins, outs, cmd)
	l = read()
	if l.Here != "changed" || l.HereVersion != here || slices.Contains(l.OtherVersions, here) {
		t.Fatalf("after a rerun here: %+v, want here now from %s", l, short(here))
	}
	if !strings.Contains(capture(t, func() error { return cmdCheckout(ctx, []string{"--list"}) }), "· here now from "+short(here)) {
		t.Fatal("the text does not say where the file is from now")
	}
}
