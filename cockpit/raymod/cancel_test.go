package raymod

import (
	"context"
	"strings"
	"testing"

	"github.com/gitmick/ktonpkg"

	"github.com/kton-protocol/kton-cockpit/cockpit"
)

// A ray publish cancelled while git commits its claim is committed all the same: once the derived-from
// claim is in the store, the commit runs without the caller's cancel (SPEC §6). The package folder's own
// commit before it is not waited in: it stages nothing under the registry.
func TestRay_ACancelAfterTheClaimIsStoredStillCommitsAndAnswers(t *testing.T) {
	r, c, ends := rayRepo(t)
	prop, err := c.Ask(context.Background(), cockpit.AskRequest{Query: "ray", Refs: ends})
	if err != nil {
		t.Fatal(err)
	}
	p := prop.Proposal.(*ktonpkg.Proposal)
	before := r.HeadSHA(t)
	ctx := r.CancelInCommit(t, ".kton/nekton")
	out, err := c.Publish(ctx, cockpit.PublishRequest{Kind: "ray", Ray: &cockpit.RayPublish{
		Refs: ends, Dir: "packages/zaehlen", Choice: rayChoice(p, referenceRun(t, p, ends[0])),
	}})
	if err != nil {
		t.Fatalf("a ray publish cancelled after its claim: want the normal answer, got %v", err)
	}
	if ctx.Err() == nil {
		t.Fatal("the commit never waited in its hook: the test cancelled nothing")
	}
	if out.Ray == nil || !strings.HasPrefix(out.Ray.ClaimID, "sha256:") || out.Pending != nil || out.Revision != r.HeadSHA(t) {
		t.Errorf("want the claim committed as the answer's revision: %+v", out)
	}
	r.CommittedWhole(t, before)
}
