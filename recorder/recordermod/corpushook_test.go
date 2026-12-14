package recordermod

import (
	"context"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// K3 through the core: with the recorder in claims.allowedModules, a plain publish of run2 (; based_on: run1)
// signs run1 into its corpus and answers where it came from; a corpus given by hand wins.
func TestPlainPublishSignsTheBasedOnTheRecorderFinds(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	raw := r.Config(t).Raw
	raw.Claims.AllowedModules = []string{"recorder"}
	r.WriteConfig(t, raw)
	ctx := context.Background()
	c := cockpit.New(cockpit.Start{})
	r.Write(t, "models/run1.mod", "$PROBLEM run1\n")
	r.Write(t, "models/run1.lst", "ofv 1\n")
	one, err := c.Publish(ctx, cockpit.PublishRequest{Inputs: []string{"models/run1.mod"}, Outputs: []string{"models/run1.lst"}, Cmd: "nmfe75 models/run1.mod models/run1.lst"})
	if err != nil {
		t.Fatal(err)
	}
	if len(one.CorpusFrom) != 0 {
		t.Fatalf("run1 rests on nothing: %+v", one.CorpusFrom)
	}
	r.Write(t, "models/run2.mod", "; based_on: run1\n$PROBLEM run2\n")
	r.Write(t, "models/run2.lst", "ofv 2\n")
	two, err := c.Publish(ctx, cockpit.PublishRequest{Inputs: []string{"models/run2.mod"}, Outputs: []string{"models/run2.lst"}, Cmd: "nmfe75 models/run2.mod models/run2.lst"})
	if err != nil {
		t.Fatal(err)
	}
	if len(two.CorpusFrom) != 1 || two.CorpusFrom[0].ID != one.FotonID || two.CorpusFrom[0].Rule != "based_on" {
		t.Fatalf("run2's corpus from the recorder: %+v, want run1 %s by based_on", two.CorpusFrom, short(one.FotonID))
	}
	f, err := c.Foton(ctx, two.FotonID)
	if err != nil || len(f.Corpus) != 1 || f.Corpus[0] != one.FotonID {
		t.Fatalf("run2's record: corpus %v (%v), want run1", f.Corpus, err)
	}
	// a hand-given corpus wins: the recorder is not asked
	r.Write(t, "models/run2.lst", "ofv 2.5\n")
	hand, err := c.Publish(ctx, cockpit.PublishRequest{Inputs: []string{"models/run2.mod"}, Outputs: []string{"models/run2.lst"}, Cmd: "nmfe75 models/run2.mod models/run2.lst", Corpus: []string{two.FotonID}})
	if err != nil {
		t.Fatal(err)
	}
	if len(hand.CorpusFrom) != 0 {
		t.Errorf("a corpus given by hand: the recorder still proposed %+v", hand.CorpusFrom)
	}
}
