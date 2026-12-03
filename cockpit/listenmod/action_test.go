package listenmod

import (
	"context"
	"errors"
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

func actionFixture(t *testing.T) *fixture {
	t.Helper()
	f := newFixture(t)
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
	if len(fakeAction.calls) != 1 || fakeAction.calls[0] != (module.ActionInput{Rule: rule, Claim: claim, Value: "wake lane-a"}) {
		t.Errorf("want the action called with the rule, the claim and the value: %+v", fakeAction.calls)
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
