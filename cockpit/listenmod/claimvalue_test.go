package listenmod

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"

	"kton.dev/plankton/core"
	pregistry "kton.dev/plankton/registry"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/cockpit/workflowmod"
)

// installCheckWorkflow installs the workflow check: one step, run where the cockpit is told it ran (no
// image), with the file hole claim; with odd also the folder hole docs and the parameter hole label.
func installCheckWorkflow(t *testing.T, c *cockpit.Cockpit, name string, odd bool) {
	t.Helper()
	step := map[string]any{
		"id": "check", "protocol": map[string]any{"command": map[string]string{"args": "sh\n<command-file>"}},
		"inputs": []any{
			map[string]string{"slot": "check.sh", "path": "steps/check.sh", "variable": "command-file"},
			map[string]string{"slot": "claim.json", "from": "hole:claim"},
		},
		"outputs": []string{"seen.txt"},
	}
	holes := []any{
		map[string]any{"name": "claim", "step": "check", "slot": "claim.json", "type": "file", "required": true, "default": "testdata/claim.json"},
	}
	files := map[string]string{"steps/check.sh": "true\n", "testdata/claim.json": "{}"}
	if odd {
		step["params"] = map[string]string{"label": "hole:label"}
		step["inputs"] = append(step["inputs"].([]any), map[string]string{"slot": "docs/", "from": "hole:docs"})
		holes = append(holes,
			map[string]any{"name": "docs", "step": "check", "slot": "docs/", "type": "dir", "required": true, "default": "testdata/docs/"},
			map[string]any{"name": "label", "step": "check", "param": "label", "type": "string"})
		files["testdata/docs/a.txt"] = "a"
	}
	ray, _ := json.Marshal(map[string]any{"name": name, "steps": []any{step}, "holes": holes})
	files["ray.json"] = string(ray)
	installPackage(t, c, name, files)
}

// storedEnvelope is the envelope member of the line that holds claim in r's claim store, as its bytes stand
// in the file: what the registry holds, read without the kernel.
func storedEnvelope(t *testing.T, r *testrepo.Repo, claim string) []byte {
	t.Helper()
	var found []byte
	root := filepath.Join(r.Root, ".kton", "nekton") // not r.Config: that reads the repository in use
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".nekton.jsonl") {
			return err
		}
		fh, err := os.Open(p)
		if err != nil {
			return err
		}
		defer fh.Close()
		sc := bufio.NewScanner(fh)
		sc.Buffer(make([]byte, 1<<20), 1<<24)
		for sc.Scan() {
			var line struct {
				ClaimID  string          `json:"claimId"`
				Envelope json.RawMessage `json:"envelope"`
			}
			if json.Unmarshal(sc.Bytes(), &line) == nil && normID(line.ClaimID) == normID(claim) {
				if found != nil {
					t.Fatalf("the claim stands on more than one line of %s", root)
				}
				found = append([]byte(nil), line.Envelope...)
			}
		}
		return sc.Err()
	})
	if err != nil || found == nil {
		t.Fatalf("the claim %s in %s: %v", claim, root, err)
	}
	return found
}

// A rule with value claim stages the matched claim's signed envelope, the bytes the registry it came from
// holds (here a federated source the step does not read), as its hole's file: the run's step finds exactly
// those bytes in its slot, and the step's record names them by hash among its inputs (SPEC §12.7, qualification
// 3cc3752d).
func TestListen_AClaimValueStagesTheStoredEnvelope(t *testing.T) {
	f := newFixture(t)
	runWorkflow = workflowmod.WorkflowRun // the real run: staging and the record are what is checked
	installCheckWorkflow(t, f.c, "check", false)
	rule := f.rule(t, map[string]string{"on": "describes", "workflow": "check", "hole": "claim", "value": "claim"})
	theirs, claim := joinTheirs(t, f, "from theirs")
	stored := storedEnvelope(t, theirs, claim)

	// The step does not run here (no execution.image): what it wrote stands in its folder before.
	cfg := f.r.Config(t)
	dir := runDir(cfg, Rule{ID: rule, Workflow: "check"}, said{id: claim})
	f.r.Write(t, path.Join(dir, "check", "seen.txt"), "seen\n")

	res, err := New(f.c, "").Pass(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Ran) != 1 || res.Ran[0].State != "succeeded" || res.Ran[0].Claim != normID(claim) {
		t.Fatalf("want one succeeded run on their claim: %+v", res)
	}
	slot := path.Join(dir, "check", "claim.json")
	got, err := os.ReadFile(filepath.Join(f.r.Root, filepath.FromSlash(slot)))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(stored) {
		t.Errorf("want the hole's file to be the stored envelope, byte for byte:\n got %s\nwant %s", got, stored)
	}
	runs, err := workflowmod.ListRuns(context.Background(), f.c, workflowmod.RunListRequest{})
	if err != nil || len(runs.Runs) != 1 || len(runs.Runs[0].Steps) != 1 {
		t.Fatalf("want one run with one recorded step: %+v %v", runs, err)
	}
	reg, err := pregistry.Open(cfg.PlanktonDir)
	if err != nil {
		t.Fatal(err)
	}
	ft, ok := reg.Foton(runs.Runs[0].Steps[0])
	if !ok {
		t.Fatalf("the run's step %s is not in the registry", runs.Runs[0].Steps[0])
	}
	recorded := false
	for _, in := range ft.Inputs {
		if strings.HasSuffix(in.Path, "check/claim.json") && in.Hash == core.HashBytes(stored) {
			recorded = true
		}
	}
	if !recorded {
		t.Errorf("want the step's record to name the envelope's bytes (%s) among its inputs: %+v", core.HashBytes(stored), ft.Inputs)
	}
}

// value claim stages one file: a rule that would bind it to a parameter, a folder or an action does not
// count, and listen rules says why; on a file hole it counts (SPEC §12.7).
func TestListen_AClaimValueNeedsAFileHole(t *testing.T) {
	f := newFixture(t)
	installCheckWorkflow(t, f.c, "check", true)
	ok := f.rule(t, map[string]string{"on": "describes", "workflow": "check", "hole": "claim", "value": "claim"})
	param := f.rule(t, map[string]string{"on": "describes", "workflow": "check", "hole": "label", "value": "claim"})
	folder := f.rule(t, map[string]string{"on": "describes", "workflow": "check", "hole": "docs", "value": "claim"})
	none := f.rule(t, map[string]string{"on": "describes", "workflow": "check", "hole": "nosuch", "value": "claim"})
	action := f.rule(t, map[string]string{"on": "describes", "action": "fakeact.note", "value": "claim"})
	rules, err := Rules(context.Background(), f.c)
	if err != nil {
		t.Fatal(err)
	}
	if len(rules.Rules) != 1 || rules.Rules[0].ID != ok {
		t.Errorf("want only the rule on the file hole to count: %+v", rules.Rules)
	}
	why := map[string]string{}
	for _, ig := range rules.Ignored {
		why[ig.ID] = ig.Why
	}
	for id, want := range map[string]string{param: "parameter", folder: "folder", none: "no hole", action: "action"} {
		if !strings.Contains(why[id], want) {
			t.Errorf("want rule %s ignored with why naming %q, got %q", id, want, why[id])
		}
	}
}
