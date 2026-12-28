package listenmod

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/module"
	"github.com/kton-protocol/kton-cockpit/cockpit/workflowmod"
	"github.com/kton-protocol/kton-cockpit/internal/jobs"
)

// fakeAction is the module "fakeact"'s action "poke": it records each call and answers what the test sets.
var fakeAction struct {
	sync.Mutex
	calls  []module.ActionInput
	answer module.ActionResult
	fail   error
}

func init() {
	module.Register(module.Module{Name: "fakeact", Actions: map[string]module.RuleAction{
		"poke": {Usage: "test", Run: func(_ context.Context, _ string, in module.ActionInput) (module.ActionResult, error) {
			fakeAction.Lock()
			defer fakeAction.Unlock()
			fakeAction.calls = append(fakeAction.calls, in)
			if fakeAction.fail != nil {
				return module.ActionResult{}, fakeAction.fail
			}
			return fakeAction.answer, nil
		}},
	}})
}

func actionFixture(t *testing.T, ran ...string) *fixture {
	t.Helper()
	f := newFixture(t, ran...)
	raw := f.r.Config(t).Raw
	raw.Claims.AllowedModules = []string{"fakeact"}
	f.r.WriteConfig(t, raw)
	fakeAction.Lock()
	fakeAction.calls, fakeAction.answer, fakeAction.fail = nil, module.ActionResult{State: module.ActionDone}, nil
	fakeAction.Unlock()
	return f
}

// A rule may name a module's action instead of a workflow: it is called once per claim with the value, its
// journal line has the rule's origin, and its listen-ran is about the claim, naming the action and what the
// call joined (ADR-026 A1.1 to A1.3).
func TestListen_ARuleRunsAModulesAction(t *testing.T) {
	f := actionFixture(t)
	fakeAction.answer = module.ActionResult{State: module.ActionQueued, Joined: "delivery-1"}
	rule := f.rule(t, map[string]string{"on": "describes", "action": "fakeact.poke", "value": "field:value"})
	start := f.now(t)
	claim := f.describe(t, "wake lane-a")
	res := f.pass(t, start)
	if len(res.Ran) != 1 || len(f.runs) != 0 {
		t.Fatalf("want one action call and no workflow run: %+v", res)
	}
	ran := res.Ran[0]
	if ran.Action != "fakeact.poke" || ran.State != "queued" || ran.Joined != "delivery-1" || ran.Linked == "" {
		t.Errorf("want the call queued, joined and linked: %+v", ran)
	}
	if len(fakeAction.calls) != 1 {
		t.Fatalf("want one call: %+v", fakeAction.calls)
	}
	in := fakeAction.calls[0]
	if in.Rule != rule || in.Claim != claim || in.Value != "wake lane-a" || in.Hole != "" {
		t.Errorf("want the action called with the rule, the claim and the value: %+v", in)
	}
	// The matched claim travels decoded: its template and its fields, so an action needs no second read.
	if v, _ := fieldString(in.Fields, "value"); in.Template != "describes" || v != "wake lane-a" {
		t.Errorf("want the claim's template and fields handed over: template %q fields %+v", in.Template, in.Fields)
	}
	st, err := workflowmod.RunStatus(context.Background(), f.c, ran.RunID)
	if err != nil || st.Kind != jobs.KindAction || st.State != jobs.Succeeded {
		t.Errorf("want the journal to hold a succeeded action: %+v %v", st, err)
	}
	about, err := f.c.Ask(context.Background(), cockpit.AskRequest{Query: "about", Ref: claim})
	if err != nil {
		t.Fatal(err)
	}
	linked := false
	for _, cl := range about.Claims {
		if o, _ := cl.Object.(map[string]any); cl.ID == ran.Linked && o["action"] == "fakeact.poke" && o["joined"] == "delivery-1" && o["state"] == "queued" {
			linked = true
		}
	}
	if !linked {
		t.Errorf("want listen-ran about the claim, naming the action, the state and what it joined: %+v", about.Claims)
	}
	// Once per rule and claim, as for a workflow.
	if again := f.pass(t, start); len(again.Ran) != 0 || again.RanBefore != 1 || len(fakeAction.calls) != 1 {
		t.Errorf("read again: want it counted as ran before: %+v", again)
	}
}

// An action that answers an error ends failed, in the journal and its listen-ran, and is not called again.
func TestListen_AFailedActionIsNotRetried(t *testing.T) {
	f := actionFixture(t)
	fakeAction.fail = errors.New("no such session")
	f.rule(t, map[string]string{"on": "describes", "action": "fakeact.poke", "value": "id"})
	start := f.now(t)
	f.describe(t, "x")
	res := f.pass(t, start)
	if len(res.Ran) != 1 || res.Ran[0].State != "failed" || !strings.Contains(res.Ran[0].Error, "no such session") || res.Ran[0].Linked == "" {
		t.Fatalf("want a failed, linked call: %+v", res)
	}
	if st, _ := workflowmod.RunStatus(context.Background(), f.c, res.Ran[0].RunID); st == nil || st.State != jobs.Failed {
		t.Errorf("want the journal to say failed: %+v", st)
	}
	fakeAction.fail = nil
	if again := f.pass(t, start); len(again.Ran) != 0 || len(fakeAction.calls) != 1 {
		t.Errorf("a failed call is not retried: %+v", again)
	}
}

// A rule counts only when it names exactly one of workflow and action, and an action counts only when a
// linked module brings it and claims.allowedModules names that module (ADR-026 A1.2).
func TestListen_AnActionRuleNeedsTheModuleAllowed(t *testing.T) {
	f := actionFixture(t)
	both := f.rule(t, map[string]string{"on": "describes", "workflow": "greet", "hole": "name", "action": "fakeact.poke", "value": "id"})
	unknown := f.rule(t, map[string]string{"on": "describes", "action": "nomod.poke", "value": "id"})
	raw := f.r.Config(t).Raw
	raw.Claims.AllowedModules = nil
	f.r.WriteConfig(t, raw)
	notAllowed := f.rule(t, map[string]string{"on": "describes", "action": "fakeact.poke", "value": "id"})
	rules, err := Rules(context.Background(), f.c)
	if err != nil {
		t.Fatal(err)
	}
	why := map[string]string{}
	for _, i := range rules.Ignored {
		why[i.ID] = i.Why
	}
	if len(rules.Rules) != 0 || !strings.Contains(why[both], "exactly one") || !strings.Contains(why[unknown], "no linked module") ||
		!strings.Contains(why[notAllowed], "allowedModules") {
		t.Fatalf("want all three not followed, each with why: %+v", rules)
	}
	start := f.now(t)
	f.describe(t, "x")
	if res := f.pass(t, start); len(res.Ran) != 0 || len(fakeAction.calls) != 0 {
		t.Errorf("nothing is called: %+v", res)
	}
}

// The registry refuses an action without Run or with a name that is not plain.
func TestModule_AnActionNeedsAPlainNameAndRun(t *testing.T) {
	for name, a := range map[string]module.RuleAction{"a.b": {Run: func(context.Context, string, module.ActionInput) (module.ActionResult, error) {
		return module.ActionResult{}, nil
	}}, "norun": {}} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("action %q: want refused", name)
				}
			}()
			module.Register(module.Module{Name: "badact-" + strings.ReplaceAll(name, ".", "-"), Actions: map[string]module.RuleAction{name: a}})
		}()
	}
}

// A rule naming an action counts only when listen-ran can link every answer: either target, the fields
// action and joined, and a state that offers succeeded, queued and failed (kton-review F1 on #353; a queued
// call would otherwise end unlinked).
func TestListen_AnActionNeedsAListenRanThatCanLinkIt(t *testing.T) {
	for name, ran := range map[string]string{
		"no queued state": strings.Replace(defaultRan, `"values": ["succeeded", "queued", "failed"]`, `"values": ["succeeded", "failed"]`, 1),
		"no action field": strings.Replace(defaultRan, `"action": {"type": "string"}, `, "", 1),
		"no joined field": strings.Replace(defaultRan, `"joined": {"type": "string"},`, "", 1),
		"foton only":      strings.Replace(defaultRan, `"target": "either"`, `"target": "foton"`, 1),
	} {
		t.Run(name, func(t *testing.T) {
			if ran == defaultRan {
				t.Fatal("the variant changed nothing")
			}
			f := actionFixture(t, ran)
			id := f.rule(t, map[string]string{"on": "describes", "action": "fakeact.poke", "value": "id"})
			rules, err := Rules(context.Background(), f.c)
			if err != nil {
				t.Fatal(err)
			}
			if len(rules.Rules) != 0 || len(rules.Ignored) != 1 || rules.Ignored[0].ID != id || !strings.Contains(rules.Ignored[0].Why, "cannot link") {
				t.Errorf("want the action rule not followed, saying listen-ran cannot link it: %+v", rules)
			}
		})
	}
}

// Of two listeners that both queued a call, only the oldest goes on; the other ends its own as cancelled
// (ADR-026 A1.3, as for a workflow).
func TestListen_TwoListenersCallAnActionOnce(t *testing.T) {
	f := actionFixture(t)
	f.rule(t, map[string]string{"on": "describes", "action": "fakeact.poke", "value": "id"})
	t.Cleanup(func() { beforeQueue = func(json.RawMessage) {} })
	var other string
	beforeQueue = func(o json.RawMessage) {
		cfg, _ := f.c.Config(context.Background())
		other = jobs.NewID()
		if err := jobs.Append(jobs.Dir(cfg.LocalDir), "other-listener", jobs.Line{ID: other, Kind: jobs.KindAction, Origin: o, State: jobs.Running}); err != nil {
			t.Error(err)
		}
	}
	start := f.now(t)
	f.describe(t, "x")
	res := f.pass(t, start)
	if len(res.Ran) != 0 || len(fakeAction.calls) != 0 || len(res.Skipped) != 1 || res.Skipped[0].Why != "run "+other+" runs it" {
		t.Fatalf("want the call left to the other listener: %+v", res)
	}
}

// An answer that is neither done nor queued ends the call failed.
func TestListen_AnActionsUnknownAnswerFails(t *testing.T) {
	f := actionFixture(t)
	fakeAction.answer = module.ActionResult{State: "maybe"}
	f.rule(t, map[string]string{"on": "describes", "action": "fakeact.poke", "value": "id"})
	start := f.now(t)
	f.describe(t, "x")
	res := f.pass(t, start)
	if len(res.Ran) != 1 || res.Ran[0].State != "failed" || !strings.Contains(res.Ran[0].Error, "neither done nor queued") {
		t.Fatalf("want the call failed: %+v", res)
	}
}

// A rule that runs a workflow names its hole; without one it does not count.
func TestListen_AWorkflowRuleNeedsAHole(t *testing.T) {
	f := actionFixture(t)
	id := f.rule(t, map[string]string{"on": "describes", "workflow": "greet", "value": "id"})
	rules, err := Rules(context.Background(), f.c)
	if err != nil {
		t.Fatal(err)
	}
	if len(rules.Rules) != 0 || len(rules.Ignored) != 1 || rules.Ignored[0].ID != id || !strings.Contains(rules.Ignored[0].Why, "names its hole") {
		t.Errorf("want the rule not followed, naming the missing hole: %+v", rules)
	}
}

// kton-cockpit's own listen@1 (packages/listen@1) brings what the listener needs for both kinds of rule: a
// workflow rule and an action rule count, are read under its predicates, and each match is linked by its
// listen-ran (SPEC §12.7, ADR-026 A1), which can name a result (A2).
func TestListen_TheShippedListenPackageServesBothKinds(t *testing.T) {
	const pred = "https://kton.dev/v/listen/"
	pkg, err := filepath.Abs(filepath.Join("..", "..", "packages", "listen@1"))
	if err != nil {
		t.Fatal(err)
	}
	f := newFixtureWith(t, func(t *testing.T, c *cockpit.Cockpit) {
		if _, err := workflowmod.Install(context.Background(), c, workflowmod.InstallRequest{Path: pkg, Allow: true}); err != nil {
			t.Fatal(err)
		}
	})
	raw := f.r.Config(t).Raw
	raw.Claims.AllowedModules = []string{"fakeact"}
	f.r.WriteConfig(t, raw)
	fakeAction.Lock()
	fakeAction.calls, fakeAction.answer, fakeAction.fail = nil, module.ActionResult{State: module.ActionQueued, Joined: "j"}, nil
	fakeAction.Unlock()

	f.rule(t, map[string]string{"on": "describes", "workflow": "greet", "hole": "name", "value": "id"})
	f.rule(t, map[string]string{"on": "describes", "action": "fakeact.poke", "value": "id"})
	// Its revision 3 lets a rule name on-about-signer, its revision 4 on-about-field and not-signer; this one
	// matches nothing here.
	answers := f.rule(t, map[string]string{"on": "describes", "on-about-signer": "someone-claims",
		"on-about-field": "area=nowhere", "not-signer": "nobody-claims", "action": "fakeact.poke", "value": "id"})
	rules, err := Rules(context.Background(), f.c)
	if err != nil || len(rules.Rules) != 3 || len(rules.Ignored) != 0 || rules.Predicate != pred+RuleTemplate {
		t.Fatalf("want the three rules followed, under listen@1's predicate: %+v %v", rules, err)
	}
	for _, r := range rules.Rules {
		if r.ID == answers && (r.OnAboutSigner != "someone-claims" || r.OnAboutField != "area=nowhere" || r.NotSigner != "nobody-claims") {
			t.Errorf("want listen@1's listen-rule to carry on-about-signer, on-about-field and not-signer: %+v", r)
		}
	}
	// Its revision 2 lets listen-ran name a workflow's result, or say why there is none (ADR-026 A2).
	if w := wordsOf(f.r.Config(t)); !w.ranResult || !w.ranResultNote {
		t.Errorf("want listen@1's listen-ran to declare result and result-note: %+v", w)
	}
	start := f.now(t)
	claim := f.describe(t, "x")
	res := f.pass(t, start)
	if len(res.Ran) != 2 {
		t.Fatalf("want the workflow run and the action call: %+v", res)
	}
	links := map[string]bool{}
	for _, r := range res.Ran {
		if r.Linked == "" || r.LinkError != "" {
			t.Errorf("want each linked: %+v", r)
		}
		links[r.Linked] = true
	}
	for _, ref := range []string{f.step, claim} {
		about, err := f.c.Ask(context.Background(), cockpit.AskRequest{Query: "about", Ref: ref})
		if err != nil {
			t.Fatal(err)
		}
		for _, cl := range about.Claims {
			if links[cl.ID] && cl.Predicate == pred+RanTemplate {
				delete(links, cl.ID)
			}
		}
	}
	if len(links) != 0 {
		t.Errorf("want every link a listen-ran under listen@1's predicate: %v not found", links)
	}
}

// Two rules that would make the same action call for one claim (the same action, hole and value) make it once: a
// lane whose to-rule and answer rule both match a post wakes once (FAULT 14e). The second is skipped and names the
// first, also when the first ran in an earlier pass.
func TestListen_TwoRulesMakeOneCallForAClaim(t *testing.T) {
	f := actionFixture(t)
	first := f.rule(t, map[string]string{"on": "describes", "action": "fakeact.poke", "hole": "lane-b", "value": "id"})
	second := f.rule(t, map[string]string{"on": "describes", "action": "fakeact.poke", "hole": "lane-b", "value": "id"})
	other := f.rule(t, map[string]string{"on": "describes", "action": "fakeact.poke", "hole": "lane-a", "value": "id"})
	start := f.now(t)
	f.describe(t, "wake lane-b")
	res := f.pass(t, start)
	if len(res.Ran) != 2 || len(fakeAction.calls) != 2 {
		t.Fatalf("want one call for lane-b and one for lane-a: %+v", res)
	}
	byRule := map[string]bool{}
	for _, r := range res.Ran {
		byRule[r.Rule] = true
	}
	if !byRule[other] || byRule[first] == byRule[second] {
		t.Fatalf("want lane-a's rule and exactly one of lane-b's two: %+v", res.Ran)
	}
	if len(res.Skipped) != 1 || !strings.Contains(res.Skipped[0].Why, "makes the same call") {
		t.Fatalf("want the other lane-b rule skipped as the same call: %+v", res.Skipped)
	}
	// read again: the call that ran is ran before, and the other rule stays skipped, not called
	if again := f.pass(t, start); len(again.Ran) != 0 || len(fakeAction.calls) != 2 {
		t.Fatalf("read again: no new call: %+v (calls %d)", again, len(fakeAction.calls))
	}
}

// A rule added after another made a call for a claim is skipped as the same call when the claim is read again,
// whatever order the rules come in (rules come in id order; 12 rounds so either order shows). kton-review F1 on #973.
func TestListen_ALaterRuleWithTheSameCallIsSkippedOnReRead(t *testing.T) {
	for i := 0; i < 12; i++ {
		f := actionFixture(t)
		f.rule(t, map[string]string{"on": "describes", "action": "fakeact.poke", "hole": "lane-b", "value": "id"})
		start := f.now(t)
		f.describe(t, "wake lane-b")
		if res := f.pass(t, start); len(res.Ran) != 1 || len(fakeAction.calls) != 1 {
			t.Fatalf("first: %+v", res)
		}
		// the same call from a rule whose id differs (on-signer "" reads as none)
		f.rule(t, map[string]string{"on": "describes", "action": "fakeact.poke", "hole": "lane-b", "value": "id", "on-signer": ""})
		if again := f.pass(t, start); len(again.Ran) != 0 || len(fakeAction.calls) != 1 {
			t.Fatalf("round %d: a later rule made the same call again: %+v (calls %d)", i, again, len(fakeAction.calls))
		}
	}
}
