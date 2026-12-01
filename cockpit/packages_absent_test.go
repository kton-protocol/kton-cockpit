package cockpit

import (
	"context"
	"errors"
	"testing"
)

// This package does not link the packages module (cockpit/workflowmod imports the cockpit, so a test here
// cannot), which is exactly a binary without it: what needs it refuses module.absent (ADR-015), and
// everything that reads or writes records still answers (PRINCIPLES.md, principle 1).

func absentPackages(err error) bool {
	var r *Refusal
	return errors.As(err, &r) && r.Code == "module.absent" && r.Clause == "ADR-015"
}

func TestPackagesAbsent_RaysRefuseModuleAbsent(t *testing.T) {
	ctx := context.Background()
	r := describesRepo(t)
	pub := publishOne(t, r)
	c := New(Start{})
	if _, err := c.Ask(ctx, AskRequest{Query: "ray", Refs: []string{pub.FotonID}}); !absentPackages(err) {
		t.Errorf("ask {query: ray}: want module.absent, got %v", err)
	}
	if _, err := c.Publish(ctx, PublishRequest{Kind: "ray", Ray: &RayPublish{Refs: []string{"data/out.csv"}, Dir: "packages/x"}}); !absentPackages(err) {
		t.Errorf("publish {kind: ray}: want module.absent, got %v", err)
	}
}

func TestPackagesAbsent_RecordsAreStillReadAndWritten(t *testing.T) {
	ctx := context.Background()
	r := describesRepo(t)
	pub := publishOne(t, r)
	claim := sayValue(t, pub.FotonID, "describes", "a step")
	c := New(Start{})
	for _, in := range []AskRequest{
		{Query: "record", Ref: pub.FotonID},
		{Query: "about", Ref: pub.FotonID},
		{Query: "producer", Ref: "data/out.csv"},
		{Query: "feed"},
	} {
		out, err := c.Ask(ctx, in)
		if err != nil {
			t.Fatalf("ask %s without the packages module: %v", in.Query, err)
		}
		if in.Query == "about" && len(out.Claims) == 0 {
			t.Errorf("about answered nothing, want the claim %s", claim)
		}
	}
}
