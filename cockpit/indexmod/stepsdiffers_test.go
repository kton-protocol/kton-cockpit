package indexmod

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/workflowmod"
)

// With steps@1 installed and allowed, a reproduction whose bytes differ is signed with the package's differs
// template (pmx/differs, ADR-037 section 4): reproducedBy the reproducing record, differs the outputs as a JSON
// array, no level; one whose bytes match is still a reproduces claim at L0.
func TestStepsPackage_AReproductionThatDiffersIsSignedWithItsDiffers(t *testing.T) {
	ctx := context.Background()
	dir, _ := sealedSteps(t)
	n := newNeutralRepo(t, "")
	if inst, err := workflowmod.Install(ctx, n.c, workflowmod.InstallRequest{Path: dir, Allow: true}); err != nil || !inst.Allowed {
		t.Fatalf("install steps --allow: %+v %v", inst, err)
	}
	pub := publishOne(t, n.r)
	n.r.Write(t, "data/rerun.csv", "id,result\n1,85\n")
	said, err := n.c.Say(ctx, cockpit.SayRequest{Subject: pub.FotonID, Template: "reproduces",
		SubjectOutputHash: pub.OutputHashes["data/out.csv"], ReproducedOutput: "data/rerun.csv", ReproducedFotonID: pub.FotonID})
	if err != nil {
		t.Fatalf("a reproduction that differs: %v", err)
	}
	if said.Level != "" || strings.Join(said.Differs, ",") != "data/out.csv" {
		t.Fatalf("said %+v, want differs [data/out.csv] and no level", said)
	}
	about, err := n.c.Ask(ctx, cockpit.AskRequest{Query: "about", Ref: pub.FotonID})
	need(t, err)
	var claim string
	for _, c := range about.Claims {
		if c.ID == said.ClaimID {
			b, _ := json.Marshal(c)
			claim = string(b)
		}
	}
	if !strings.Contains(claim, stepsPredicates["differs"]) || !strings.Contains(claim, pub.FotonID) || !strings.Contains(claim, `data/out.csv`) {
		t.Errorf("the differs claim: %s", claim)
	}

	n.r.Write(t, "data/rerun.csv", "id,result\n1,84\n")
	same, err := n.c.Say(ctx, cockpit.SayRequest{Subject: pub.FotonID, Template: "reproduces",
		SubjectOutputHash: pub.OutputHashes["data/out.csv"], ReproducedOutput: "data/rerun.csv", ReproducedFotonID: pub.FotonID})
	if err != nil || same.Level != "L0" || len(same.Differs) != 0 {
		t.Fatalf("a reproduction with the same bytes: %+v %v", same, err)
	}
}
