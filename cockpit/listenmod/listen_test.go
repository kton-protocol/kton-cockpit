package listenmod

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	nclaim "kton.dev/nekton/claim"
	nregistry "kton.dev/nekton/registry"

	"github.com/gitmick/ktonpkg/scope"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/source"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/cockpit/workflowmod"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/jobs"
)

// fixture is a repository whose listener reads rules from the scope "rules", with a step to say claims about.
type fixture struct {
	r     *testrepo.Repo
	c     *cockpit.Cockpit
	scope string
	step  string // a foton id
	runs  []workflowmod.WorkflowRunRequest
	fail  error // what the fake workflow run answers, when set
	// failAfterStep makes the failed run record its step in the journal first, as WorkflowRun does.
	failAfterStep bool
	// changeResult makes resultFixture's run leave other bytes than it recorded for result.json.
	changeResult *bool
}

func newFixture(t *testing.T, ran ...string) *fixture {
	t.Helper()
	return newFixtureWith(t, func(t *testing.T, c *cockpit.Cockpit) {
		if len(ran) > 0 {
			installTemplates(t, c, defaultRule, ran[0])
		} else {
			installWords(t, c, true)
		}
	})
}

// newFixtureWith is newFixture with the words that install puts in place.
func newFixtureWith(t *testing.T, install func(*testing.T, *cockpit.Cockpit)) *fixture {
	t.Helper()
	r := testrepo.New(t)
	f := &fixture{r: r, c: cockpit.New(cockpit.Start{Dir: r.Root})}
	f.scope = r.SeedScope(t, "rules")
	raw := r.Config(t).Raw
	raw.Claims.AllowedTemplates = append(raw.Claims.AllowedTemplates, "describes")
	raw.Claims.Scopes = map[string]string{"rules": f.scope}
	raw.Listen.Rules = []string{"rules"}
	r.WriteConfig(t, raw)
	r.Use(t)
	install(t, f.c)
	r.Write(t, "data/in.txt", "in\n")
	r.Write(t, "data/out.txt", "out\n")
	pub, err := f.c.Publish(context.Background(), cockpit.PublishRequest{Cmd: "cp data/in.txt data/out.txt",
		Inputs: []string{"data/in.txt"}, Outputs: []string{"data/out.txt"}})
	if err != nil {
		t.Fatal(err)
	}
	f.step = pub.FotonID
	was := runWorkflow
	runWorkflow = func(ctx context.Context, c *cockpit.Cockpit, in workflowmod.WorkflowRunRequest) (*workflowmod.WorkflowRunResult, error) {
		f.runs = append(f.runs, in)
		if f.fail != nil {
			if f.failAfterStep {
				cfg, _ := c.Config(ctx)
				_ = jobs.Append(jobs.Dir(cfg.LocalDir), workflowmod.JobsWriter, jobs.Line{ID: in.RunID, Kind: jobs.KindWorkflow,
					State: jobs.Failed, Error: f.fail.Error(), Steps: []string{f.step}})
			}
			return nil, f.fail
		}
		return &workflowmod.WorkflowRunResult{RunID: in.RunID, Name: in.Name, Dir: in.Dir, Bindings: in.Bindings,
			Steps: []workflowmod.WorkflowRunStep{{ID: "only", FotonID: f.step}}}, nil
	}
	t.Cleanup(func() { runWorkflow = was })
	return f
}

// The two templates the listener reads come from a package, with whatever predicates it gives them.
const (
	rulePred = "https://example.org/listening/rule"
	ranPred  = "https://example.org/listening/ran"
)

// installWords installs and allows a package that brings listen-rule and, with ran, listen-ran.
func installWords(t *testing.T, c *cockpit.Cockpit, ran bool) {
	t.Helper()
	installRuleTemplate(t, c, defaultRule, ran)
}

const defaultRule = `{"name": "listen-rule", "target": "either", "predicate": "` + rulePred + `", "fields": {
  "on": {"type": "string", "required": true}, "on-field": {"type": "string"}, "on-signer": {"type": "string"},
  "on-about-signer": {"type": "string"}, "on-about-field": {"type": "string"}, "not-signer": {"type": "string"},
  "workflow": {"type": "string"}, "hole": {"type": "string"}, "action": {"type": "string"},
  "value": {"type": "string", "required": true}, "state": {"type": "enum", "values": ["on", "off"]},
  "replaces": {"type": "ref"}}}`

const defaultRan = `{"name": "listen-ran", "target": "either", "predicate": "` + ranPred + `", "fields": {
  "rule": {"type": "ref", "required": true}, "claim": {"type": "ref", "required": true},
  "workflow": {"type": "string"}, "action": {"type": "string"}, "joined": {"type": "string"},
  "state": {"type": "enum", "values": ["succeeded", "queued", "failed"], "required": true}}}`

// installRuleTemplate installs and allows a package with this listen-rule and, with ran, listen-ran.
func installRuleTemplate(t *testing.T, c *cockpit.Cockpit, rule string, ran bool) {
	t.Helper()
	r := ""
	if ran {
		r = defaultRan
	}
	installTemplates(t, c, rule, r)
}

// installTemplates installs and allows a package with this listen-rule and, unless "", this listen-ran.
func installTemplates(t *testing.T, c *cockpit.Cockpit, rule, ran string) {
	t.Helper()
	src := t.TempDir()
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(src, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("listen-rule.json", rule)
	if ran != "" {
		write("listen-ran.json", ran)
	}
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pkg := filepath.Join(t.TempDir(), "listening")
	if _, _, err := scope.BuildTemplates(pkg, "listening", "v1", src, t.TempDir(), key, scope.Options{}); err != nil {
		t.Fatal(err)
	}
	if _, err := workflowmod.Install(context.Background(), c, workflowmod.InstallRequest{Path: pkg, Allow: true}); err != nil {
		t.Fatal(err)
	}
}

// rule says a listen-rule into the scope rules, about the workflow it runs.
func (f *fixture) rule(t *testing.T, fields map[string]string) string {
	t.Helper()
	res, err := f.c.Say(context.Background(), cockpit.SayRequest{Subject: "urn:example:workflow:" + fields["workflow"],
		Template: RuleTemplate, Scope: "rules", Fields: fields})
	if err != nil {
		t.Fatalf("say a rule: %v", err)
	}
	return res.ClaimID
}

func (f *fixture) describe(t *testing.T, value string) string {
	t.Helper()
	res, err := f.c.Say(context.Background(), cockpit.SayRequest{Subject: f.step, Template: "describes",
		Fields: map[string]string{"value": value}})
	if err != nil {
		t.Fatalf("say describes: %v", err)
	}
	return res.ClaimID
}

func (f *fixture) now(t *testing.T) string {
	t.Helper()
	cur, err := f.c.EventsCursor(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return cur
}

func (f *fixture) pass(t *testing.T, cursor string) *PassResult {
	t.Helper()
	res, err := New(f.c, cursor).Pass(context.Background(), cursor)
	if err != nil {
		t.Fatalf("pass: %v", err)
	}
	return res
}

func refusal(t *testing.T, err error) string {
	t.Helper()
	var r *cockpit.Refusal
	if !errors.As(err, &r) {
		t.Fatalf("want a refusal, got %v", err)
	}
	return r.Code
}

// Without listen.rules the listener is off: every entry point refuses listen.off and nothing runs. A
// listen.rules entry that names no scope is refused when the configuration loads (ADR-026 section 1).
func TestListen_OffUntilConfigured(t *testing.T) {
	freshAfterPass(t) // no module registered work after a pass: that would keep listen run on (afterpass_test.go)
	f := newFixture(t)
	f.rule(t, map[string]string{"on": "describes", "workflow": "greet", "hole": "name", "value": "id"})
	raw := f.r.Config(t).Raw
	raw.Listen.Rules = nil
	f.r.WriteConfig(t, raw)
	f.describe(t, "x")
	_, err := New(f.c, "").Pass(context.Background(), "")
	if code := refusal(t, err); code != "listen.off" {
		t.Errorf("pass: want listen.off, got %s", code)
	}
	if _, err := Rules(context.Background(), f.c); refusal(t, err) != "listen.off" {
		t.Errorf("rules: want listen.off: %v", err)
	}
	if err := Listen(context.Background(), f.c, ListenRequest{Once: true}, func(*PassResult, error) {}); refusal(t, err) != "listen.off" {
		t.Errorf("listen: want listen.off: %v", err)
	}
	if len(f.runs) != 0 {
		t.Errorf("nothing runs while off: %v", f.runs)
	}
	raw.Listen.Rules = []string{"no-such-scope"}
	f.r.WriteConfig(t, raw)
	if _, err := f.c.Config(context.Background()); err == nil || !strings.Contains(err.Error(), "listen.rules") {
		t.Errorf("a listen.rules entry that is no scope: want refused at load, got %v", err)
	}
}

// A claim a rule matches runs the rule's workflow with the hole filled from the claim's id, its about or
// a field, in a folder named after the claim and the rule, and a signed listen-ran links the run's last
// step to the rule and the claim (ADR-026 sections 2 and 4).
func TestListen_AMatchRunsTheWorkflowWithTheHoleFilled(t *testing.T) {
	f := newFixture(t)
	byID := f.rule(t, map[string]string{"on": "describes", "workflow": "greet", "hole": "name", "value": "id"})
	byAbout := f.rule(t, map[string]string{"on": "describes", "workflow": "greet", "hole": "name", "value": "about"})
	byField := f.rule(t, map[string]string{"on": "https://kton.dev/v/no-such", "workflow": "greet", "hole": "name", "value": "field:value"})
	byField2 := f.rule(t, map[string]string{"on": "describes", "on-field": "value=data/ada.txt", "workflow": "greet", "hole": "name", "value": "field:value"})
	start := f.now(t)
	claim := f.describe(t, "data/ada.txt")

	res := f.pass(t, start)
	if len(res.Ran) != 3 || len(f.runs) != 3 {
		t.Fatalf("want three runs (id, about, field), got %+v", res)
	}
	want := map[string]string{byID: claim, byAbout: f.step, byField2: "data/ada.txt"}
	dirs := map[string]bool{}
	for i, ran := range res.Ran {
		if ran.State != "succeeded" || ran.Claim != claim || want[ran.Rule] == "" || ran.Linked == "" {
			t.Errorf("run %d: %+v", i, ran)
		}
		if got := f.runs[i].Bindings["name"]; got != want[ran.Rule] || len(f.runs[i].Bindings) != 1 {
			t.Errorf("rule %s: want the hole bound to %s, got %v", ran.Rule, want[ran.Rule], f.runs[i].Bindings)
		}
		if ran.Rule == byField {
			t.Errorf("a rule on another predicate ran")
		}
		wantDir := "work/greet/" + strings.TrimPrefix(claim, "sha256:")[:12] + "-" + strings.TrimPrefix(ran.Rule, "sha256:")[:12]
		if f.runs[i].Dir != wantDir || dirs[wantDir] {
			t.Errorf("want the run in its own %s, got %s", wantDir, f.runs[i].Dir)
		}
		dirs[wantDir] = true
		var o origin
		if json.Unmarshal(f.runs[i].Origin, &o) != nil || o.Rule != ran.Rule || o.Claim != claim || o.Kind != "listen" {
			t.Errorf("the run's origin names the rule and the claim: %s", f.runs[i].Origin)
		}
	}
	// The link is a trusted claim about the run's last step, naming the rule and the claim.
	about, err := f.c.Ask(context.Background(), cockpit.AskRequest{Query: "about", Ref: f.step})
	if err != nil {
		t.Fatal(err)
	}
	links := 0
	for _, cl := range about.Claims {
		if o, _ := cl.Object.(map[string]any); cl.Predicate == ranPred && o["claim"] == claim && o["state"] == "succeeded" {
			links++
		}
	}
	if links != 3 {
		t.Errorf("want three listen-ran claims about the step, got %d", links)
	}
}

// Each matching claim runs once: a pass read again from the same cursor, or from the beginning, finds the
// runs in the jobs journal and skips them; two listeners that queued the same run leave only the oldest
// (ADR-026 section 5).
func TestListen_EachMatchRunsOnce(t *testing.T) {
	f := newFixture(t)
	f.rule(t, map[string]string{"on": "describes", "workflow": "greet", "hole": "name", "value": "id"})
	start := f.now(t)
	f.describe(t, "one")
	if res := f.pass(t, start); len(res.Ran) != 1 {
		t.Fatalf("want one run: %+v", res)
	}
	for _, from := range []string{start, ""} {
		res := f.pass(t, from)
		if len(res.Ran) != 0 || len(res.Skipped) != 0 || res.RanBefore != 1 {
			t.Errorf("read again from %q: want it counted as ran before: %+v", from, res)
		}
	}
	if len(f.runs) != 1 {
		t.Errorf("want one run in all: %d", len(f.runs))
	}

	// Another listener queues the same run between this one's look at the journal and its queueing: the
	// older run goes on, and this one ends its own as cancelled.
	var other string
	beforeQueue = func(o json.RawMessage) {
		var err error
		if other, err = workflowmod.QueueRun(context.Background(), f.c, workflowmod.WorkflowRunRequest{Origin: o}); err != nil {
			t.Error(err)
		}
	}
	t.Cleanup(func() { beforeQueue = func(json.RawMessage) {} })
	start = f.now(t)
	f.describe(t, "two")
	res := f.pass(t, start)
	if len(res.Ran) != 0 || len(res.Skipped) != 1 || res.Skipped[0].Why != "run "+other+" runs it" || len(f.runs) != 1 {
		t.Fatalf("want this listener's run left to the older one: %+v", res)
	}
	all, _ := workflowmod.ListRuns(context.Background(), f.c, workflowmod.RunListRequest{})
	cancelled := 0
	for _, r := range all.Runs {
		if r.State == jobs.Cancelled {
			cancelled++
		}
	}
	if cancelled != 1 {
		t.Errorf("want this listener's own run ended as cancelled: %+v", all.Runs)
	}
}

// The oldest run of an origin is the first by the time its first line was written, then by id.
func TestListen_TheFirstRunOfAnOriginIsOrderedAcrossWriters(t *testing.T) {
	dir := t.TempDir()
	o := json.RawMessage(`{"kind":"listen","rule":"r","claim":"c"}`)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(jobs.Append(dir, "b-writer", jobs.Line{ID: "id-2", Kind: jobs.KindWorkflow, Origin: o, State: jobs.Queued}))
	time.Sleep(1100 * time.Millisecond)
	must(jobs.Append(dir, "a-writer", jobs.Line{ID: "id-1", Kind: jobs.KindWorkflow, Origin: o, State: jobs.Queued}))
	if first := firstRun(dir, o); first == nil || first.ID != "id-2" {
		t.Errorf("want the run queued first, whatever its writer or id: %+v", first)
	}
}

// on-field and on-signer narrow what a rule reacts to.
func TestListen_OnFieldAndOnSignerNarrowTheMatch(t *testing.T) {
	f := newFixture(t)
	f.rule(t, map[string]string{"on": "describes", "on-field": "value=wanted", "workflow": "greet", "hole": "name", "value": "id"})
	f.rule(t, map[string]string{"on": "describes", "on-signer": "someone-else", "workflow": "greet", "hole": "name", "value": "id"})
	start := f.now(t)
	f.describe(t, "not wanted")
	if res := f.pass(t, start); len(res.Ran) != 0 {
		t.Fatalf("neither rule matches: %+v", res)
	}
	start = f.now(t)
	f.describe(t, "wanted")
	if res := f.pass(t, start); len(res.Ran) != 1 {
		t.Fatalf("the on-field rule matches, the on-signer one does not: %+v", res)
	}
}

// A rule signed by a key the trust tiers do not hold is never read, so it runs nothing; nor does a rule
// in a scope listen.rules does not name (ADR-026 section 2).
func TestListen_AnUntrustedRuleDoesNothing(t *testing.T) {
	f := newFixture(t)
	head, _, _ := f.r.ScopeHead(t, f.scope)
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	env, stranger, err := nclaim.SignWith(nclaim.Spec{
		Subject:   []nclaim.SubjectSpec{{URI: "urn:example:workflow:greet"}},
		Predicate: rulePred,
		Object:    map[string]any{"on": "describes", "workflow": "greet", "hole": "name", "value": "id"},
		By:        "key:stranger", When: time.Now().UTC().Format(time.RFC3339),
		Scope: f.scope, Prev: head,
	}, priv)
	if err != nil {
		t.Fatal(err)
	}
	reg, err := nregistry.OpenForWrite(f.r.Config(t).NektonDir)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := reg.Add(env); err != nil {
		t.Fatal(err)
	}
	// A trusted rule outside the listen.rules scopes.
	if _, err := f.c.Say(context.Background(), cockpit.SayRequest{Subject: "urn:example:workflow:greet", Template: RuleTemplate,
		Fields: map[string]string{"on": "describes", "workflow": "greet", "hole": "name", "value": "id"}}); err != nil {
		t.Fatal(err)
	}
	rules, err := Rules(context.Background(), f.c)
	if err != nil {
		t.Fatal(err)
	}
	if len(rules.Rules) != 0 || len(rules.Ignored) != 0 {
		t.Fatalf("the untrusted rule %s and the unscoped one are not read: %+v", stranger, rules)
	}
	start := f.now(t)
	f.describe(t, "x")
	if res := f.pass(t, start); len(res.Ran) != 0 || len(f.runs) != 0 {
		t.Errorf("nothing runs: %+v", res)
	}
}

// A rule replaced by a later rule of the same signers about the same workflow stops, a rule with state
// off does nothing, and a rule that does not read is listed with why (ADR-026 section 2).
func TestListen_ReplacedOffAndUnreadableRules(t *testing.T) {
	f := newFixture(t)
	old := f.rule(t, map[string]string{"on": "describes", "workflow": "greet", "hole": "name", "value": "id"})
	f.rule(t, map[string]string{"on": "describes", "workflow": "greet", "hole": "name", "value": "about", "replaces": old})
	off := f.rule(t, map[string]string{"on": "describes", "workflow": "other", "hole": "name", "value": "id", "state": "off"})
	bad := f.rule(t, map[string]string{"on": "describes", "workflow": "other", "hole": "name", "value": "whatever"})
	rules, err := Rules(context.Background(), f.c)
	if err != nil {
		t.Fatal(err)
	}
	why := map[string]string{}
	for _, i := range rules.Ignored {
		why[i.ID] = i.Why
	}
	if len(rules.Rules) != 1 || rules.Rules[0].Value != "about" {
		t.Errorf("want only the replacing rule in force: %+v", rules.Rules)
	}
	if !strings.HasPrefix(why[old], "replaced by") || why[off] != "state off" || !strings.Contains(why[bad], "none of id") {
		t.Errorf("want each ignored with why: %v", why)
	}
	start := f.now(t)
	f.describe(t, "x")
	if res := f.pass(t, start); len(res.Ran) != 1 || f.runs[0].Bindings["name"] != f.step {
		t.Errorf("want one run, by the replacing rule: %+v", res)
	}
}

// A run that fails ends failed in the journal and in the pass, and is not run again (ADR-026 section 6).
func TestListen_AFailedRunIsReportedAndNotRetried(t *testing.T) {
	f := newFixture(t)
	f.rule(t, map[string]string{"on": "describes", "workflow": "greet", "hole": "name", "value": "id"})
	f.fail = errors.New("step greet: refused")
	start := f.now(t)
	f.describe(t, "x")
	res := f.pass(t, start)
	if len(res.Ran) != 1 || res.Ran[0].State != "failed" || !strings.Contains(res.Ran[0].Error, "refused") || res.Ran[0].Linked != "" {
		t.Fatalf("want one failed run, no link (no step recorded): %+v", res)
	}
	st, err := workflowmod.RunStatus(context.Background(), f.c, res.Ran[0].RunID)
	if err != nil || st.State != jobs.Failed {
		t.Errorf("want the journal to say failed: %+v %v", st, err)
	}
	f.fail = nil
	if again := f.pass(t, start); len(again.Ran) != 0 || len(f.runs) != 1 {
		t.Errorf("a failed run is not retried: %+v", again)
	}

	// A run that failed after it recorded a step is linked to the rule and the claim all the same.
	f.fail, f.failAfterStep = errors.New("step two: refused"), true
	start = f.now(t)
	f.describe(t, "y")
	res = f.pass(t, start)
	if len(res.Ran) != 1 || res.Ran[0].State != "failed" || res.Ran[0].Linked == "" {
		t.Fatalf("want the failed run linked through its recorded step: %+v", res)
	}
}

// A registry the feed read again from its start because its numbering changed runs nothing in that pass:
// its matches are reported as skipped (ADR-026 section 3).
func TestListen_ARenumberedRegistryRunsNothing(t *testing.T) {
	f := newFixture(t)
	f.rule(t, map[string]string{"on": "describes", "workflow": "greet", "hole": "name", "value": "id"})
	f.describe(t, "old")
	start := f.now(t)
	seq := filepath.Join(f.r.Config(t).NektonDir, ".seq")
	b, err := os.ReadFile(seq)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	m["epoch"] = "renumbered-by-the-test"
	b, _ = json.Marshal(m)
	if err := os.WriteFile(seq, b, 0o644); err != nil {
		t.Fatal(err)
	}
	res := f.pass(t, start)
	if len(res.Ran) != 0 || len(res.Skipped) != 1 || !strings.Contains(res.Skipped[0].Why, "renumbered") {
		t.Errorf("want the old claim skipped as read again: %+v", res)
	}
	if len(f.runs) != 0 {
		t.Errorf("nothing runs: %v", f.runs)
	}
}

// The listener's own listen-ran claims never run anything: a rule on them would run on the link of its own
// run, once per pass, without end (kton-review F1 on #350). listen rules says why it is not followed.
func TestListen_ItsOwnLinksRunNothing(t *testing.T) {
	f := newFixture(t)
	cur := f.now(t)
	f.rule(t, map[string]string{"on": "describes", "workflow": "greet", "hole": "name", "value": "id"})
	self := f.rule(t, map[string]string{"on": RanTemplate, "workflow": "echo", "hole": "name", "value": "id"})
	f.describe(t, "start")
	for i := 0; i < 4; i++ {
		cur = f.pass(t, cur).Cursor
	}
	if len(f.runs) != 1 || f.runs[0].Name != "greet" {
		t.Fatalf("want the one run of the describes rule, none on its link: %+v", f.runs)
	}
	rules, err := Rules(context.Background(), f.c)
	if err != nil {
		t.Fatal(err)
	}
	for _, i := range rules.Ignored {
		if i.ID == self && strings.Contains(i.Why, RanTemplate) {
			return
		}
	}
	t.Errorf("want the rule on listen-ran listed as not followed, with why: %+v", rules)
}

// A source that joins the federation after the cursor is read from its start: its old claims run nothing,
// and each match is reported skipped (kton-review F3 on #350, SPEC §12.7).
func TestListen_ASourceThatJoinedRunsNothingOfItsPast(t *testing.T) {
	f := newFixture(t)
	f.rule(t, map[string]string{"on": "describes", "workflow": "greet", "hole": "name", "value": "id"})
	theirs := testrepo.New(t)
	raw := theirs.Config(t).Raw
	raw.Claims.AllowedTemplates = append(raw.Claims.AllowedTemplates, "describes")
	theirs.WriteConfig(t, raw)
	// COCKPIT_REPO_DIR names the repository a cockpit works in, whatever its Start says.
	theirSay := func(value string) {
		t.Helper()
		theirs.Use(t)
		defer f.r.Use(t)
		if _, err := cockpit.New(cockpit.Start{}).Say(context.Background(), cockpit.SayRequest{Subject: f.step,
			Template: "describes", Fields: map[string]string{"value": value}}); err != nil {
			t.Fatal(err)
		}
	}
	theirSay("old, from theirs")
	// Their key is trusted here, so their claim would match.
	pubs, _ := filepath.Glob(filepath.Join(theirs.Root, ".kton", "keys", "self", "*.pub"))
	for _, p := range pubs {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(f.r.Root, ".kton", "keys", "self", "theirs-"+filepath.Base(p)), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	start := f.now(t)
	ours := f.r.Config(t).Raw
	b, _ := json.Marshal(map[string]string{"name": "theirs", "kind": "dir", "path": theirs.Root})
	var spec source.Spec
	if err := json.Unmarshal(b, &spec); err != nil {
		t.Fatal(err)
	}
	ours.Federation.Sources = []source.Spec{spec}
	f.r.WriteConfig(t, ours)
	res := f.pass(t, start)
	if len(res.Ran) != 0 || len(f.runs) != 0 || len(res.Skipped) != 1 || !strings.Contains(res.Skipped[0].Why, "theirs") {
		t.Fatalf("want their old claim skipped, nothing run: %+v", res)
	}
	// Once read to its end, the source's new claims run.
	theirSay("new, from theirs")
	if again := f.pass(t, res.Cursor); len(again.Ran) != 1 {
		t.Errorf("want their new claim run: %+v", again)
	}
}

// The module brings no template: without a package that brings listen-rule there are no rules, and Rules,
// a pass and listen rules say why. A package that brings listen-rule but no listen-ran is refused before
// anything runs, since no run could be linked to its rule (MH 03.12., ADR-026 section 2).
func TestListen_TheRuleTemplateComesFromAPackage(t *testing.T) {
	r := testrepo.New(t)
	c := cockpit.New(cockpit.Start{Dir: r.Root})
	seed := r.SeedScope(t, "rules")
	raw := r.Config(t).Raw
	raw.Claims.AllowedTemplates = append(raw.Claims.AllowedTemplates, "describes")
	raw.Claims.Scopes = map[string]string{"rules": seed}
	raw.Listen.Rules = []string{"rules"}
	r.WriteConfig(t, raw)
	r.Use(t)
	if _, err := c.Say(context.Background(), cockpit.SayRequest{Subject: "urn:example:workflow:greet", Template: RuleTemplate,
		Scope: "rules", Fields: map[string]string{"on": "describes", "workflow": "greet", "hole": "name", "value": "id"}}); err == nil {
		t.Fatal("the module offered listen-rule itself")
	}
	rules, err := Rules(context.Background(), c)
	if err != nil || len(rules.Rules) != 0 || !strings.Contains(rules.Note, "no template listen-rule") {
		t.Fatalf("no package: want no rules and a note saying why: %+v %v", rules, err)
	}
	res, err := New(c, "").Pass(context.Background(), "")
	if err != nil || len(res.Ran) != 0 || !strings.Contains(res.Note, "no template listen-rule") {
		t.Fatalf("no package: want a pass that runs nothing and says why: %+v %v", res, err)
	}

	installWords(t, c, false)
	if _, err := c.Say(context.Background(), cockpit.SayRequest{Subject: "urn:example:workflow:greet", Template: RuleTemplate,
		Scope: "rules", Fields: map[string]string{"on": "describes", "workflow": "greet", "hole": "name", "value": "id"}}); err != nil {
		t.Fatal(err)
	}
	if rules, err := Rules(context.Background(), c); err != nil || len(rules.Rules) != 1 || rules.Predicate != rulePred {
		t.Fatalf("the package's listen-rule: want the rule, read under the package's predicate: %+v %v", rules, err)
	}
	if _, err := New(c, "").Pass(context.Background(), ""); err == nil || refusal(t, err) != "listen.template" {
		t.Errorf("no listen-ran: want listen.template before anything runs, got %v", err)
	}
}

// A listener starts at the beginning by default: a claim said before it started runs, and a listener
// started again runs it no second time (the jobs journal). A rule that appears while it listens applies
// from where the listener started too; with --since, a claim before that cursor never runs (MH 03.12.).
func TestListen_StartsAtTheBeginning(t *testing.T) {
	f := newFixture(t)
	first := f.rule(t, map[string]string{"on": "describes", "workflow": "greet", "hole": "name", "value": "id"})
	old := f.describe(t, "said before the listener started")
	var passes []*PassResult
	report := func(res *PassResult, err error) {
		if err != nil {
			t.Fatal(err)
		}
		passes = append(passes, res)
	}
	if err := Listen(context.Background(), f.c, ListenRequest{Once: true}, report); err != nil {
		t.Fatal(err)
	}
	if len(passes) != 1 || len(passes[0].Ran) != 1 || passes[0].Ran[0].Claim != old {
		t.Fatalf("from the beginning: want the old claim run: %+v", passes)
	}
	if err := Listen(context.Background(), f.c, ListenRequest{Once: true}, report); err != nil {
		t.Fatal(err)
	}
	if len(passes[1].Ran) != 0 || passes[1].RanBefore != 1 || len(f.runs) != 1 {
		t.Fatalf("started again: want nothing run, one counted as ran before: %+v", passes[1])
	}

	// A rule said while the listener runs catches up from the listener's start: the old claim runs for it.
	l := New(f.c, "")
	cur := l.mustPass(t, "").Cursor
	second := f.rule(t, map[string]string{"on": "describes", "workflow": "other", "hole": "name", "value": "id"})
	res := l.mustPass(t, cur)
	if len(res.Ran) != 1 || res.Ran[0].Rule != second || res.Ran[0].Claim != old {
		t.Fatalf("a new rule: want it run on the claim from before: %+v", res)
	}
	_ = first

	// From --since, a claim before the cursor runs for no rule, not even one said later.
	since := f.now(t)
	ls := New(f.c, since)
	cur = ls.mustPass(t, since).Cursor
	f.rule(t, map[string]string{"on": "describes", "workflow": "third", "hole": "name", "value": "id"})
	if res := ls.mustPass(t, cur); len(res.Ran) != 0 {
		t.Fatalf("since a cursor: want nothing from before it run: %+v", res)
	}
}

func (l *Listener) mustPass(t *testing.T, cursor string) *PassResult {
	t.Helper()
	res, err := l.Pass(context.Background(), cursor)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// A listener that started at the beginning runs a joined source's past, once: the feed names the source
// reread, but from the beginning every claim runs once whatever its registry, and a restart finds the run in
// the journal (kton-review F1 on #352; a listener started at a cursor skips it, as the test above shows).
func TestListen_FromTheBeginningAJoinedSourcesPastRunsOnce(t *testing.T) {
	f := newFixture(t)
	f.rule(t, map[string]string{"on": "describes", "workflow": "greet", "hole": "name", "value": "id"})
	l := New(f.c, "")
	cur := l.mustPass(t, "").Cursor
	joinTheirs(t, f, "old, from theirs")
	res := l.mustPass(t, cur)
	if len(res.Ran) != 1 || len(res.Skipped) != 0 {
		t.Fatalf("from the beginning: want the joined source's old claim run: %+v", res)
	}
	var again *PassResult
	if err := Listen(context.Background(), f.c, ListenRequest{Once: true}, func(r *PassResult, err error) { again = r }); err != nil {
		t.Fatal(err)
	}
	if len(again.Ran) != 0 || again.RanBefore != 1 {
		t.Errorf("started again: want it counted as ran before: %+v", again)
	}
}

// joinTheirs makes a second repository whose key this one trusts, says one describes there, and adds it
// to this repository's federation as "theirs". It answers that repository and the claim's id.
func joinTheirs(t *testing.T, f *fixture, value string) (*testrepo.Repo, string) {
	t.Helper()
	theirs := testrepo.New(t)
	raw := theirs.Config(t).Raw
	raw.Claims.AllowedTemplates = append(raw.Claims.AllowedTemplates, "describes")
	theirs.WriteConfig(t, raw)
	theirs.Use(t)
	said, err := cockpit.New(cockpit.Start{}).Say(context.Background(), cockpit.SayRequest{Subject: f.step,
		Template: "describes", Fields: map[string]string{"value": value}})
	if err != nil {
		t.Fatal(err)
	}
	f.r.Use(t)
	pubs, _ := filepath.Glob(filepath.Join(theirs.Root, ".kton", "keys", "self", "*.pub"))
	for _, p := range pubs {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(f.r.Root, ".kton", "keys", "self", "theirs-"+filepath.Base(p)), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ours := f.r.Config(t).Raw
	b, _ := json.Marshal(map[string]string{"name": "theirs", "kind": "dir", "path": theirs.Root})
	var spec source.Spec
	if err := json.Unmarshal(b, &spec); err != nil {
		t.Fatal(err)
	}
	ours.Federation.Sources = []source.Spec{spec}
	f.r.WriteConfig(t, ours)
	return theirs, said.ClaimID
}

// A listen-rule a package brings without one of the fields a rule needs gives no rules, and says which.
func TestListen_ARuleTemplateWithoutTheFieldsGivesNoRules(t *testing.T) {
	r := testrepo.New(t)
	c := cockpit.New(cockpit.Start{Dir: r.Root})
	seed := r.SeedScope(t, "rules")
	raw := r.Config(t).Raw
	raw.Claims.Scopes = map[string]string{"rules": seed}
	raw.Listen.Rules = []string{"rules"}
	r.WriteConfig(t, raw)
	r.Use(t)
	installRuleTemplate(t, c, `{"name": "listen-rule", "target": "either", "predicate": "`+rulePred+`", "fields": {
  "on": {"type": "string", "required": true}, "workflow": {"type": "string", "required": true},
  "value": {"type": "string", "required": true}}}`, true)
	if _, err := c.Say(context.Background(), cockpit.SayRequest{Subject: "urn:example:workflow:greet", Template: RuleTemplate,
		Scope: "rules", Fields: map[string]string{"on": "describes", "workflow": "greet", "value": "id"}}); err != nil {
		t.Fatal(err)
	}
	rules, err := Rules(context.Background(), c)
	if err != nil || len(rules.Rules) != 0 || !strings.Contains(rules.Note, "workflow and hole, or action") {
		t.Fatalf("want no rules and a note naming the missing field: %+v %v", rules, err)
	}
}

// Reading again from the start for a new rule runs only that rule: an older rule's skips are not listed
// again (kton-review N1 on #352). A rule said while a scan from the start is under way, after some of the
// claims it matches, still reaches them: only the rules in force when the scan began count as having seen
// every claim (N4).
func TestListen_ACatchUpRunsOnlyTheNewRule(t *testing.T) {
	f := newFixture(t)
	skipping := f.rule(t, map[string]string{"on": "describes", "workflow": "greet", "hole": "name", "value": "field:nosuch"})
	f.describe(t, "a")
	l := New(f.c, "")
	first := l.mustPass(t, "")
	if len(first.Skipped) != 1 {
		t.Fatalf("want the field:nosuch skip: %+v", first)
	}
	f.rule(t, map[string]string{"on": "describes", "workflow": "other", "hole": "name", "value": "id"})
	res := l.mustPass(t, first.Cursor)
	if len(res.Ran) != 1 {
		t.Fatalf("want the new rule run on the old claim: %+v", res)
	}
	for _, sk := range res.Skipped {
		if sk.Rule == skipping {
			t.Errorf("the older rule's skip is listed again: %+v", res.Skipped)
		}
	}

	// A rule said during a scan from the start, after the first run of it.
	g := newFixture(t)
	g.rule(t, map[string]string{"on": "describes", "workflow": "greet", "hole": "name", "value": "id"})
	a := g.describe(t, "a")
	g.describe(t, "b")
	feedLimit = 1
	t.Cleanup(func() { feedLimit = 0; beforeQueue = func(json.RawMessage) {} })
	var late string
	beforeQueue = func(json.RawMessage) {
		if late == "" {
			late = g.rule(t, map[string]string{"on": "describes", "workflow": "late", "hole": "name", "value": "id"})
		}
	}
	res = New(g.c, "").mustPass(t, "")
	ranOnA := false
	for _, r := range res.Ran {
		if r.Rule == late && r.Claim == a {
			ranOnA = true
		}
	}
	if !ranOnA {
		t.Errorf("a rule said during the scan: want it run on the claim before it as well: ran %+v skipped %+v before %d late %s", res.Ran, res.Skipped, res.RanBefore, late)
	}
}

// A claim said while a catch-up for a new rule reads the feed still reaches the older rules: only a scan with
// every rule moves the cursor (kton-review F2 on #352).
func TestListen_AClaimDuringACatchUpReachesTheOldRules(t *testing.T) {
	f := newFixture(t)
	greet := f.rule(t, map[string]string{"on": "describes", "workflow": "greet", "hole": "name", "value": "id"})
	f.describe(t, "a")
	l := New(f.c, "")
	cur := l.mustPass(t, "").Cursor
	f.rule(t, map[string]string{"on": "describes", "workflow": "other", "hole": "name", "value": "id"})
	feedLimit = 1
	t.Cleanup(func() { feedLimit = 0; beforeQueue = func(json.RawMessage) {} })
	var late string
	beforeQueue = func(json.RawMessage) {
		if late == "" {
			late = f.describe(t, "said during the catch-up")
		}
	}
	res := l.mustPass(t, cur)
	beforeQueue = func(json.RawMessage) {}
	next := l.mustPass(t, res.Cursor)
	for _, r := range append(res.Ran, next.Ran...) {
		if r.Rule == greet && r.Claim == late {
			return
		}
	}
	t.Errorf("the claim said during the catch-up never reached the old rule: %+v then %+v", res.Ran, next.Ran)
}

// The listener's own claims name no scope, so they take the default (ADR-031 item 6): with the rule on, its
// listen-ran goes into the branch's scope, after the claim it ran on, while the rules stay in theirs.
func TestListen_TheListenersClaimsTakeTheBranchScope(t *testing.T) {
	f := newFixture(t)
	raw := f.r.Config(t).Raw
	raw.Claims.DefaultScope = "branch"
	f.r.WriteConfig(t, raw)
	f.rule(t, map[string]string{"on": "describes", "workflow": "greet", "hole": "name", "value": "id"})
	start := f.now(t)
	claim := f.describe(t, "data/ada.txt")
	res := f.pass(t, start)
	if len(res.Ran) != 1 || res.Ran[0].Linked == "" {
		t.Fatalf("want one run with its listen-ran: %+v", res)
	}
	cfg := f.r.Config(t)
	id, err := binaries.New(cfg).OwnScope(context.Background(), "branch/main", cfg.NektonKey)
	if err != nil || id == "" {
		t.Fatalf("want branch/main opened: %q %v", id, err)
	}
	if tip, n, _ := f.r.ScopeHead(t, id); tip != res.Ran[0].Linked || n != 2 {
		t.Errorf("want the describes claim %s and then the listen-ran %s in branch/main, got head %s of %d", claim, res.Ran[0].Linked, tip, n)
	}
	if tip, _, _ := f.r.ScopeHead(t, f.scope); tip == res.Ran[0].Linked {
		t.Error("the listen-ran went into the rules' scope")
	}
}

// --since now starts at the feed's end as the first pull leaves it: a claim from before runs for no rule, not even
// one said while the listener runs, and a claim after runs (a second machine's listener, whose journal is new, MH
// 23.12.).
func TestListen_SinceNowRunsNothingOfThePast(t *testing.T) {
	f := newFixture(t)
	f.rule(t, map[string]string{"on": "describes", "workflow": "greet", "hole": "name", "value": "id"})
	f.describe(t, "said before the listener started")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var passes []*PassResult
	var newer string
	report := func(res *PassResult, err error) {
		if err != nil {
			t.Error(err)
			cancel()
			return
		}
		passes = append(passes, res)
		switch len(passes) {
		case 1: // while it runs: a rule said later, and a claim after the start
			f.rule(t, map[string]string{"on": "describes", "workflow": "other", "hole": "name", "value": "id"})
			newer = f.describe(t, "said after the listener started")
		case 2:
			cancel()
		}
	}
	if err := Listen(ctx, f.c, ListenRequest{Since: SinceNow, Interval: time.Millisecond, PullEvery: -1}, report); err != nil {
		t.Fatal(err)
	}
	if len(passes) != 2 {
		t.Fatalf("want two passes: %+v", passes)
	}
	if len(passes[0].Ran) != 0 || passes[0].RanBefore != 0 || passes[0].Cursor == "" {
		t.Fatalf("first pass from now: want nothing run and a cursor at the end: %+v", passes[0])
	}
	if len(passes[1].Ran) != 2 || passes[1].Ran[0].Claim != newer || passes[1].Ran[1].Claim != newer {
		t.Fatalf("second pass: want both rules run on the claim after the start, and only on it: %+v", passes[1])
	}
	if len(f.runs) != 2 {
		t.Fatalf("want two runs in all: %d", len(f.runs))
	}
}
