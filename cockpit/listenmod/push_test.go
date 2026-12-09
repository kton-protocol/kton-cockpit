package listenmod

import (
	"context"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/module"
	_ "github.com/kton-protocol/kton-cockpit/cockpit/pushmod"
	"github.com/kton-protocol/kton-cockpit/internal/config"
)

// lookedTemplate is a repository template with the two fields a push rule reads.
const lookedTemplate = `{"name": "looked", "target": "either", "predicate": "https://example.org/looked",
  "fields": {"since": {"type": "string", "required": true}, "commit": {"type": "string", "required": true}}}`

// pushFixture is a listener fixture whose checkout commits without pushing (persist.share false), with the
// module push allowed and the template looked.
func pushFixture(t *testing.T) *fixture {
	t.Helper()
	f := newFixture(t)
	f.r.Write(t, filepath.Join(config.Dir, "templates", "looked.json"), lookedTemplate)
	raw := f.r.Config(t).Raw
	raw.Claims.AllowedTemplates = append(raw.Claims.AllowedTemplates, "looked")
	raw.Claims.AllowedModules = []string{"push"}
	raw.Persist = config.Persist{Share: func(b bool) *bool { return &b }(false)}
	f.r.WriteConfig(t, raw)
	return f
}

func (f *fixture) commit(t *testing.T, name string) string {
	t.Helper()
	f.r.Write(t, name, name+"\n")
	for _, args := range [][]string{{"add", "--", name}, {"-c", "user.name=t", "-c", "user.email=t@t", "commit", "--quiet", "-m", name}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = f.r.Root
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	return f.r.HeadSHA(t)
}

func (f *fixture) looked(t *testing.T, since, commit string) string {
	t.Helper()
	res, err := f.c.Say(context.Background(), cockpit.SayRequest{Subject: f.step, Template: "looked",
		Fields: map[string]string{"since": since, "commit": commit}})
	if err != nil {
		t.Fatalf("say looked: %v", err)
	}
	return res.ClaimID
}

// A rule with action push.commit and value range:since..commit pushes exactly the commit the claim names, from
// where the remote stands: the listen-ran says succeeded, the pass's line carries what was pushed, the remote
// is at C, and what was committed after C (a later commit, the claims themselves) stays here (ADR-029).
func TestListen_APushRulePushesExactlyTheNamedCommit(t *testing.T) {
	f := pushFixture(t)
	since := f.r.OriginSHA(t)
	c := f.commit(t, "data/c.txt")
	later := f.commit(t, "data/d.txt")
	f.rule(t, map[string]string{"on": "looked", "action": "push.commit", "value": "range:since..commit"})
	start := f.now(t)
	claim := f.looked(t, since, c)
	if f.r.OriginSHA(t) != since {
		t.Fatal("the checkout shared before any rule ran: persist.share false is not in force")
	}
	res := f.pass(t, start)
	if len(res.Ran) != 1 {
		t.Fatalf("want one call: %+v", res)
	}
	ran := res.Ran[0]
	if ran.State != "succeeded" || ran.Error != "" || ran.Value != since+".."+c || ran.Linked == "" {
		t.Fatalf("want the push succeeded and linked: %+v", ran)
	}
	var detail cockpit.PushCommitResult
	b, _ := json.Marshal(ran.Detail)
	if err := json.Unmarshal(b, &detail); err != nil || !detail.Pushed || detail.Commit != c || detail.Since != since || detail.Branch != "main" {
		t.Errorf("want the detail to say what was pushed: %s %v", b, err)
	}
	if got := f.r.OriginSHA(t); got != c {
		t.Fatalf("the remote is at %s, want %s", got, c)
	}
	if f.r.OriginContains(t, later) {
		t.Error("a later commit reached the remote")
	}
	about := f.about(t, claim)
	if o := about[ran.Linked]; o == nil || o["action"] != "push.commit" || o["state"] != "succeeded" {
		t.Errorf("want listen-ran about the claim, succeeded: %+v", about)
	}
}

// A refused push (here: since is no commit of this checkout) ends the call failed, saying why, and nothing is pushed.
func TestListen_ARefusedPushEndsFailed(t *testing.T) {
	f := pushFixture(t)
	since := f.r.OriginSHA(t)
	c := f.commit(t, "data/c.txt")
	f.rule(t, map[string]string{"on": "looked", "action": "push.commit", "value": "range:since..commit"})
	start := f.now(t)
	f.looked(t, "0123456789abcdef0123456789abcdef01234567", c)
	res := f.pass(t, start)
	if len(res.Ran) != 1 || res.Ran[0].State != "failed" || !strings.Contains(res.Ran[0].Error, "is not a commit") {
		t.Fatalf("want the call failed, naming why: %+v", res)
	}
	if got := f.r.OriginSHA(t); got != since {
		t.Errorf("the remote moved to %s", got)
	}
}

// push.commit is an action only where claims.allowedModules names push; without it listen rules says why and
// nothing is pushed (ADR-029 item 2, ADR-026 A1.2).
func TestListen_APushRuleNeedsTheModuleAllowed(t *testing.T) {
	f := pushFixture(t)
	good := f.rule(t, map[string]string{"on": "looked", "action": "push.commit", "value": "range:since..commit"})
	rules, err := Rules(context.Background(), f.c)
	if err != nil || len(rules.Rules) != 1 || rules.Rules[0].ID != good {
		t.Fatalf("want the rule followed with the module allowed: %+v %v", rules, err)
	}
	raw := f.r.Config(t).Raw
	raw.Claims.AllowedModules = nil
	f.r.WriteConfig(t, raw)
	rules, err = Rules(context.Background(), f.c)
	if err != nil {
		t.Fatal(err)
	}
	var why string
	for _, i := range rules.Ignored {
		if i.ID == good {
			why = i.Why
		}
	}
	if len(rules.Rules) != 0 || !strings.Contains(why, "allowedModules") {
		t.Fatalf("want the push rule not followed without the module allowed: %+v", rules)
	}
	since := f.r.OriginSHA(t)
	start := f.now(t)
	f.looked(t, since, f.commit(t, "data/c.txt"))
	if res := f.pass(t, start); len(res.Ran) != 0 || f.r.OriginSHA(t) != since {
		t.Errorf("nothing runs and nothing is pushed: %+v", res)
	}
	if _, m, ok := module.LookupAction("push.commit"); !ok || m.Name != "push" {
		t.Error("the module push is linked and brings push.commit")
	}
}

// A claim lacking either field of a range runs nothing and is reported skipped, as for field:NAME.
func TestListen_AClaimWithoutARangesFieldIsSkipped(t *testing.T) {
	f := pushFixture(t)
	since := f.r.OriginSHA(t)
	f.rule(t, map[string]string{"on": "looked", "action": "push.commit", "value": "range:since..reviewed"})
	start := f.now(t)
	claim := f.looked(t, since, f.commit(t, "data/c.txt"))
	res := f.pass(t, start)
	if len(res.Ran) != 0 || len(res.Skipped) != 1 || res.Skipped[0].Claim != claim || !strings.Contains(res.Skipped[0].Why, "range:since..reviewed") {
		t.Fatalf("want the claim skipped, naming the value: %+v", res)
	}
	if got := f.r.OriginSHA(t); got != since {
		t.Errorf("the remote moved to %s", got)
	}
}
