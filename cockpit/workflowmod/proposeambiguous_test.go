package workflowmod

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// ambiguousHeaderRepo records two unrelated executions that write the same header bytes and a third that reads
// them: ktonpkg (v0.12.0, Proposal.Ambiguous) picks neither as the header's origin. It returns the render's
// output hash and the foton ids of the two writers.
func ambiguousHeaderRepo(t *testing.T) (*cockpit.Cockpit, string, []string) {
	t.Helper()
	r := testrepo.New(t)
	c := cockpit.New(cockpit.Start{Dir: r.Root})
	ctx := context.Background()
	header := "% common header\n"
	var writers []string
	for _, w := range []string{"alpha", "beta"} {
		dir := "work/" + w
		r.Write(t, dir+"/"+w+".sh", "printf '%% common header\\n' > header.tex # "+w+"\n")
		r.Write(t, dir+"/header.tex", header)
		out, err := c.Publish(ctx, cockpit.PublishRequest{
			Cmd:     "cd " + dir + " && sh " + w + ".sh",
			Inputs:  []string{dir + "/" + w + ".sh"},
			Outputs: []string{dir + "/header.tex"},
		})
		if err != nil {
			t.Fatalf("%s: %v", w, err)
		}
		writers = append(writers, out.FotonID)
	}
	r.Write(t, "work/render/render.sh", "cat header.tex > out.txt\n")
	r.Write(t, "work/render/header.tex", header)
	r.Write(t, "work/render/out.txt", header)
	out, err := c.Publish(ctx, cockpit.PublishRequest{
		Cmd:     "cd work/render && sh render.sh",
		Inputs:  []string{"work/render/render.sh", "work/render/header.tex"},
		Outputs: []string{"work/render/out.txt"},
	})
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	return c, out.OutputHashes["work/render/out.txt"], writers
}

// workflow propose shows an input whose bytes came out of several executions, none in its run (ktonpkg
// Proposal.Ambiguous): --json carries it as the proposal's `ambiguous`, and the text form says, one line per
// input, which input it is and which executions it could have come from, so the proposal is not read as unique.
func TestWorkflowPropose_ShowsAnInputOfAmbiguousOrigin(t *testing.T) {
	c, end, writers := ambiguousHeaderRepo(t)
	ctx := context.Background()

	js, errOut, err := captured(t, func() error { return workflowPropose(ctx, c, []string{end, "--json"}) })
	if err != nil {
		t.Fatalf("propose --json: %v\n%s", err, errOut)
	}
	var got struct {
		Proposal struct {
			Ambiguous []struct {
				Step      string   `json:"step"`
				Slot      string   `json:"slot"`
				Execution string   `json:"execution"`
				Producers []string `json:"producers"`
			} `json:"ambiguous"`
		} `json:"proposal"`
	}
	if err := json.Unmarshal([]byte(js), &got); err != nil {
		t.Fatalf("propose --json is not JSON: %v\n%s", err, js)
	}
	a := got.Proposal.Ambiguous
	if len(a) != 1 || a[0].Slot != "header.tex" || len(a[0].Producers) != 2 ||
		!sameSet(a[0].Producers, writers) {
		t.Fatalf("want one ambiguous input header.tex from %v, got %+v\n%s", writers, a, js)
	}

	text, errOut, err := captured(t, func() error { return workflowPropose(ctx, c, []string{end}) })
	if err != nil {
		t.Fatalf("propose: %v\n%s", err, errOut)
	}
	if !strings.Contains(text, "\nambiguous inputs") || !strings.Contains(text, "is not unique") {
		t.Fatalf("the text form does not say the proposal is not unique:\n%s", text)
	}
	var lines []string
	for _, l := range strings.Split(text, "\n") {
		if strings.Contains(l, "/header.tex in ") && strings.Contains(l, "came out of") {
			lines = append(lines, l)
		}
	}
	if len(lines) != 1 || !strings.Contains(lines[0], a[0].Step+"/header.tex") ||
		!strings.Contains(lines[0], a[0].Execution) || !strings.Contains(lines[0], writers[0]) ||
		!strings.Contains(lines[0], writers[1]) {
		t.Fatalf("want one line naming the input and both candidates %v, got %q in:\n%s", writers, lines, text)
	}

	// Cutting one writer leaves the other as the one origin: the hint the text form gives resolves it.
	cut, _, err := captured(t, func() error { return workflowPropose(ctx, c, []string{end, "--cut", writers[0]}) })
	if err != nil || strings.Contains(cut, "ambiguous inputs") {
		t.Fatalf("after --cut %s the input should have one origin (%v):\n%s", writers[0], err, cut)
	}
}

// An unambiguous proposal prints no ambiguity section and carries no `ambiguous` field.
func TestWorkflowPropose_AnUnambiguousProposalSaysNoAmbiguity(t *testing.T) {
	_, c, ends := rayRepo(t)
	ctx := context.Background()
	text, errOut, err := captured(t, func() error { return workflowPropose(ctx, c, ends) })
	if err != nil {
		t.Fatalf("propose: %v\n%s", err, errOut)
	}
	if strings.Contains(text, "ambiguous") {
		t.Fatalf("an unambiguous proposal names an ambiguity:\n%s", text)
	}
	js, _, err := captured(t, func() error { return workflowPropose(ctx, c, append(ends, "--json")) })
	if err != nil || strings.Contains(js, `"ambiguous"`) {
		t.Fatalf("an unambiguous proposal carries an ambiguous field (%v):\n%s", err, js)
	}
}

func sameSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	seen := map[string]int{}
	for _, x := range a {
		seen[x]++
	}
	for _, x := range b {
		if seen[x] == 0 {
			return false
		}
		seen[x]--
	}
	return true
}
