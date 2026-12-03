package listenmod

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gitmick/ktonpkg/scope"
	"kton.dev/plankton/core"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/module"
	"github.com/kton-protocol/kton-cockpit/cockpit/workflowmod"
)

// ranWithResult is listen-ran with A2's two optional fields: the result claim, and why there is none.
const ranWithResult = `{"name": "listen-ran", "target": "either", "predicate": "` + ranPred + `", "fields": {
  "rule": {"type": "ref", "required": true}, "claim": {"type": "ref", "required": true},
  "workflow": {"type": "string"}, "action": {"type": "string"}, "joined": {"type": "string"},
  "result": {"type": "ref"}, "result-note": {"type": "string"},
  "state": {"type": "enum", "values": ["succeeded", "queued", "failed"], "required": true}}}`

const resultPred = "https://example.org/testing/test-result"

// testResult is the result template a workflow declares: what a requester needs from a test run.
const testResult = `{"name": "test-result", "target": "either", "predicate": "` + resultPred + `", "fields": {
  "answers": {"type": "ref", "required": true}, "outcome": {"type": "enum", "values": ["passed", "failed"], "required": true},
  "summary": {"type": "string"}}}`

// resultFixture is a fixture with listen-ran able to name a result, a package that brings test-result, the
// workflow greet installed declaring a result of that template from its last step's result.json, and a fake
// run that writes body there and records it as the step's output.
func resultFixture(t *testing.T, ran string, decl string) (*fixture, *string) {
	t.Helper()
	f := newFixture(t, ran)
	f.changeResult = new(bool)
	raw := f.r.Config(t).Raw
	raw.Claims.AllowedModules = []string{"fakeact"}
	f.r.WriteConfig(t, raw)
	fakeAction.Lock()
	fakeAction.calls, fakeAction.answer, fakeAction.fail = nil, module.ActionResult{State: module.ActionDone}, nil
	fakeAction.Unlock()
	installPackage(t, f.c, "testing", map[string]string{"templates/test-result.json": testResult})
	installWorkflow(t, f.c, "greet", decl)
	installWorkflow(t, f.c, "other", "")
	body := new(string)
	runWorkflow = func(ctx context.Context, c *cockpit.Cockpit, in workflowmod.WorkflowRunRequest) (*workflowmod.WorkflowRunResult, error) {
		f.runs = append(f.runs, in)
		if f.fail != nil {
			return nil, f.fail
		}
		step := workflowmod.WorkflowRunStep{ID: "greet", FotonID: f.step, Outputs: map[string]string{}}
		if *body != "" {
			p := path.Join(in.Dir, "greet", "result.json")
			step.Outputs[p] = core.HashBytes([]byte(*body))
			if *f.changeResult { // the step recorded body, and the folder holds other bytes by now
				f.r.Write(t, p, `{"outcome": "failed"}`)
			} else {
				f.r.Write(t, p, *body)
			}
		}
		return &workflowmod.WorkflowRunResult{RunID: in.RunID, Name: in.Name, Dir: in.Dir, Bindings: in.Bindings,
			Steps: []workflowmod.WorkflowRunStep{step}}, nil
	}
	return f, body
}

// installPackage builds, installs and allows a verticle package with these source files.
func installPackage(t *testing.T, c *cockpit.Cockpit, name string, files map[string]string) {
	t.Helper()
	src := t.TempDir()
	for p, body := range files {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(src, p)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(src, p), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pkg := filepath.Join(t.TempDir(), name)
	if _, _, err := scope.BuildVerticle(pkg, name, "1", src, key, scope.Options{}); err != nil {
		t.Fatal(err)
	}
	if _, err := workflowmod.Install(context.Background(), c, workflowmod.InstallRequest{Path: pkg, Allow: true}); err != nil {
		t.Fatal(err)
	}
}

// installWorkflow installs a one-step workflow with the hole name; decl, unless "", is its result
// declaration (content/listen-result.json).
func installWorkflow(t *testing.T, c *cockpit.Cockpit, name, decl string) {
	t.Helper()
	ray, _ := json.Marshal(map[string]any{"name": name, "steps": []any{map[string]any{
		"id": "greet", "protocol": map[string]any{"image": alpineDigest, "command": map[string]string{"args": "sh\n<command-file>"}},
		"inputs": []any{
			map[string]string{"slot": "greet.sh", "path": "steps/greet.sh", "variable": "command-file"},
			map[string]string{"slot": "name.txt", "from": "hole:name"},
		},
		"outputs": []string{"result.json"},
	}}, "holes": []any{
		map[string]any{"name": "name", "step": "greet", "slot": "name.txt", "type": "file", "required": true, "default": "testdata/name.txt"},
	}})
	files := map[string]string{"ray.json": string(ray), "steps/greet.sh": "true\n", "testdata/name.txt": "test"}
	if decl != "" {
		files["content/listen-result.json"] = decl
	}
	installPackage(t, c, name, files)
}

const alpineDigest = "oci://alpine@sha256:d9e853e87e55526f6b2917df91a2115c36dd7c696a35be12163d44e6e2a4b6bc"

const greetResult = `{"template": "test-result", "output": "result.json"}`

// about is every trusted claim about ref, by id.
func (f *fixture) about(t *testing.T, ref string) map[string]map[string]any {
	t.Helper()
	res, err := f.c.Ask(context.Background(), cockpit.AskRequest{Query: "about", Ref: ref})
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]map[string]any{}
	for _, cl := range res.Claims {
		o, _ := cl.Object.(map[string]any)
		out[cl.ID] = o
	}
	return out
}

// A workflow that declares a result: after a run that succeeded, the listener says one claim of the
// declared template about the claim that started the run, with the fields of the last step's declared
// output, and listen-ran names it (ADR-026 A2). workflow show shows the declaration.
func TestListen_ASucceededRunSaysItsResult(t *testing.T) {
	f, body := resultFixture(t, ranWithResult, greetResult)
	show, err := workflowmod.WorkflowShow(context.Background(), f.c, "greet")
	if err != nil || show.Result == nil || show.Result.Template != "test-result" || show.Result.Output != "result.json" {
		t.Fatalf("workflow show: want the declared result: %+v %v", show, err)
	}
	f.rule(t, map[string]string{"on": "describes", "workflow": "greet", "hole": "name", "value": "id"})
	start := f.now(t)
	claim := f.describe(t, "please test")
	*body = `{"answers": "` + claim + `", "outcome": "passed", "summary": "3 of 3"}`
	res := f.pass(t, start)
	if len(res.Ran) != 1 || res.Ran[0].State != "succeeded" || res.Ran[0].Result == "" || res.Ran[0].ResultError != "" {
		t.Fatalf("want one run that said its result: %+v", res)
	}
	ran := res.Ran[0]
	got := f.about(t, claim)[ran.Result]
	if got == nil || got["outcome"] != "passed" || got["summary"] != "3 of 3" || got["answers"] != claim {
		t.Errorf("want the result about the claim, with the output's fields: %+v", f.about(t, claim))
	}
	if link := f.about(t, f.step)[ran.Linked]; link == nil || link["result"] != ran.Result {
		t.Errorf("want listen-ran to name the result: %+v", link)
	}
	// Once: read again, the run counts as ran before and no second result is said.
	if again := f.pass(t, start); len(again.Ran) != 0 || again.RanBefore == 0 {
		t.Errorf("read again: %+v", again)
	}
}

// A run that failed says no result, and listen-ran names none.
func TestListen_AFailedRunSaysNoResult(t *testing.T) {
	f, body := resultFixture(t, ranWithResult, greetResult)
	f.rule(t, map[string]string{"on": "describes", "workflow": "greet", "hole": "name", "value": "id"})
	start := f.now(t)
	claim := f.describe(t, "please test")
	*body = `{"answers": "` + claim + `", "outcome": "passed"}`
	f.fail = errors.New("step greet: refused")
	res := f.pass(t, start)
	if len(res.Ran) != 1 || res.Ran[0].State != "failed" || res.Ran[0].Result != "" || res.Ran[0].ResultError != "" {
		t.Fatalf("want a failed run with no result and nothing to say about one: %+v", res)
	}
	for id, o := range f.about(t, claim) {
		if _, isResult := o["outcome"]; isResult {
			t.Errorf("a failed run said a result: %s %+v", id, o)
		}
	}
}

// A result the run does not leave, or one say refuses, is no claim: the run is recorded as it is and
// listen-ran says why (result-note), with no retry (ADR-026 A2).
func TestListen_AMissingResultIsSaidInListenRan(t *testing.T) {
	f, body := resultFixture(t, ranWithResult, greetResult)
	changed := f.changeResult
	f.rule(t, map[string]string{"on": "describes", "workflow": "greet", "hole": "name", "value": "id"})
	for _, tc := range []struct{ name, body, why string }{
		{"no output", "", "recorded no output result.json"},
		{"not an object", `["passed"]`, "not one JSON object"},
		{"refused by say", `{"answers": "sha256:00", "outcome": "maybe"}`, "say test-result"},
		{"changed since recorded", "changed", "no longer the output its step recorded"},
	} {
		start := f.now(t)
		f.describe(t, tc.name)
		*body = tc.body
		*changed = tc.name == "changed since recorded"
		if *changed {
			*body = `{"answers": "sha256:00", "outcome": "passed"}`
		}
		res := f.pass(t, start)
		if len(res.Ran) != 1 || res.Ran[0].State != "succeeded" || res.Ran[0].Result != "" || !strings.Contains(res.Ran[0].ResultError, tc.why) {
			t.Fatalf("%s: want a succeeded run without a result, saying why (%s): %+v", tc.name, tc.why, res)
		}
		var note any
		for _, o := range f.about(t, f.step) {
			if o["rule"] != nil && o["claim"] == res.Ran[0].Claim {
				note = o["result-note"]
			}
		}
		if s, _ := note.(string); !strings.Contains(s, tc.why) {
			t.Errorf("%s: want listen-ran to say why: %v", tc.name, note)
		}
		if again := f.pass(t, start); len(again.Ran) != 0 {
			t.Errorf("%s: no retry: %+v", tc.name, again)
		}
	}

	// A listen-ran without the two fields still links the run; the pass's line says why.
	g, gbody := resultFixture(t, defaultRan, greetResult)
	g.rule(t, map[string]string{"on": "describes", "workflow": "greet", "hole": "name", "value": "id"})
	start := g.now(t)
	g.describe(t, "x")
	*gbody = ""
	if res := g.pass(t, start); len(res.Ran) != 1 || res.Ran[0].Linked == "" || res.Ran[0].ResultError == "" {
		t.Errorf("want the run linked and the pass saying why there is no result: %+v", res)
	}
}

// A rule whose on is the result its own workflow declares would run it again on every result it says: it
// does not count, and listen rules says why, by template name and by predicate (ADR-026 A2).
func TestListen_ARuleOnItsOwnWorkflowsResultDoesNotCount(t *testing.T) {
	f, _ := resultFixture(t, ranWithResult, greetResult)
	byName := f.rule(t, map[string]string{"on": "test-result", "workflow": "greet", "hole": "name", "value": "id"})
	byPred := f.rule(t, map[string]string{"on": resultPred, "workflow": "greet", "hole": "name", "value": "id"})
	other := f.rule(t, map[string]string{"on": "test-result", "workflow": "other", "hole": "name", "value": "id"})
	rules, err := Rules(context.Background(), f.c)
	if err != nil {
		t.Fatal(err)
	}
	why := map[string]string{}
	for _, i := range rules.Ignored {
		why[i.ID] = i.Why
	}
	for _, id := range []string{byName, byPred} {
		if !strings.Contains(why[id], "the result the workflow greet declares") {
			t.Errorf("rule %s: want it not followed, with why: %+v", id, rules)
		}
	}
	if len(rules.Rules) != 1 || rules.Rules[0].ID != other {
		t.Errorf("want the rule on the result running another workflow to count: %+v", rules)
	}
}

// A rule may fire on a result: another workflow, or an action such as a wake, runs on the result claim
// in a later pass (ADR-026 A2).
func TestListen_ARuleOnAResultRuns(t *testing.T) {
	f, body := resultFixture(t, ranWithResult, greetResult)
	f.rule(t, map[string]string{"on": "describes", "workflow": "greet", "hole": "name", "value": "id"})
	onWorkflow := f.rule(t, map[string]string{"on": "test-result", "workflow": "other", "hole": "name", "value": "field:answers"})
	onAction := f.rule(t, map[string]string{"on": "test-result", "on-field": "outcome=passed", "action": "fakeact.poke", "value": "id"})
	cur := f.now(t)
	claim := f.describe(t, "please test")
	*body = `{"answers": "` + claim + `", "outcome": "passed"}`
	first := f.pass(t, cur)
	if len(first.Ran) != 1 || first.Ran[0].Result == "" {
		t.Fatalf("want the test run with its result: %+v", first)
	}
	result := first.Ran[0].Result
	*body = ""
	cur = first.Cursor
	var ran []Ran
	for i := 0; i < 2; i++ {
		p := f.pass(t, cur)
		ran, cur = append(ran, p.Ran...), p.Cursor
	}
	fired := map[string]bool{}
	for _, r := range ran {
		if r.Claim == result {
			fired[r.Rule] = true
		}
	}
	if !fired[onWorkflow] || !fired[onAction] || len(ran) != 2 {
		t.Fatalf("want both rules on the result to run once on it: %+v", ran)
	}
	if f.runs[len(f.runs)-1].Name != "other" || f.runs[len(f.runs)-1].Bindings["name"] != claim {
		t.Errorf("want other run with the result's answers: %+v", f.runs[len(f.runs)-1])
	}
	if len(fakeAction.calls) != 1 || fakeAction.calls[0].Claim != result {
		t.Errorf("want the action called once on the result: %+v", fakeAction.calls)
	}
}
