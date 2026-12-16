//go:build docker

package indexmod

import (
	"context"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/workflowmod"
)

// steps (ADR-037, proposed): marks lists every standing mark of a step with its signer, and STEP keeps one step's;
// edges lists based-on and parent-step as edges; a mark a later claim of its signer replaces is left out, and a
// mark its signer cleared is gone.
func TestStepsPackage_MarksAndLineage(t *testing.T) {
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	ctx := context.Background()
	dir, _ := buildSteps(t)
	n := newNeutralRepo(t, oxigraphImage)
	if inst, err := workflowmod.Install(ctx, n.c, workflowmod.InstallRequest{Path: dir, Allow: true}); err != nil || !inst.Allowed {
		t.Fatalf("install steps --allow: %+v %v", inst, err)
	}
	base := publishOne(t, n.r).FotonID
	n.r.Write(t, "data/in2.csv", "id,value\n2,43\n")
	n.r.Write(t, "data/out2.csv", "id,result\n2,86\n")
	_, second, err := Publish(ctx, nil, cockpit.PublishRequest{Inputs: []string{"data/in2.csv", "data/analyse.py"},
		Outputs: []string{"data/out2.csv"}, Cmd: "python data/analyse.py data/in2.csv > data/out2.csv"})
	if err != nil || second.FotonID == "" {
		t.Fatalf("publish the second step: %v", err)
	}
	step := second.FotonID

	n.say(t, "", "key-step", step, map[string]string{"value": "a first try"})
	n.say(t, "", "key-step", step, map[string]string{"value": "covariates"}) // replaces the first: replace previous
	n.say(t, "", "full-model", step, map[string]string{"value": "run 5"})
	n.say(t, "", "full-model", step, map[string]string{"cleared": "true"}) // ends the full-model mark
	fin := n.say(t, "peer", "final-model", step, map[string]string{"value": "run 7", "why": "best fit"})
	n.say(t, "", "base-model", base, map[string]string{"value": "run 1"})
	on := n.say(t, "", "based-on", step, map[string]string{"based-on": base, "why": "same data"})
	parent := n.say(t, "lead", "parent-step", step, map[string]string{"parent-step": base})

	marks := n.ask(t, "marks", nil, nil)
	want(t, "marks: every standing mark", colOf(marks, "mark"), sortedOf("base-model", "final-model", "key-step"))
	for _, m := range marks {
		switch m["mark"] {
		case "key-step":
			if m["value"] != "covariates" || m["step"] != iriOf(step) {
				t.Errorf("the replaced key-step is left out, the later one stands: %v", m)
			}
		case "final-model":
			if m["c"] != iriOf(fin) || m["why"] != "best fit" || m["tier"] != "peers" || m["signer"] != n.peerAg {
				t.Errorf("the final-model mark with its signer and tier: %v", m)
			}
		}
	}
	one := n.ask(t, "marks", nil, map[string]string{"STEP": iriOf(base)})
	if len(one) != 1 || one[0]["mark"] != "base-model" || one[0]["value"] != "run 1" {
		t.Errorf("marks with STEP: want the base step's one mark: %v", one)
	}

	edges := n.ask(t, "edges", nil, nil)
	want(t, "edges: based-on and parent-step", colOf(edges, "c"), sortedOf(iriOf(on), iriOf(parent)))
	for _, e := range edges {
		if e["step"] != iriOf(step) || e["on"] != iriOf(base) {
			t.Errorf("an edge from the step to the base: %v", e)
		}
		if e["c"] == iriOf(on) && (e["kind"] != "based-on" || e["why"] != "same data") {
			t.Errorf("the based-on edge: %v", e)
		}
		if e["c"] == iriOf(parent) && (e["kind"] != "parent-step" || e["tier"] != "leads") {
			t.Errorf("the parent-step edge: %v", e)
		}
	}
	if none := n.ask(t, "edges", nil, map[string]string{"STEP": iriOf(base)}); len(none) != 0 {
		t.Errorf("edges with STEP the base: no edge goes out of it: %v", none)
	}
}
