// Package listenmod is the listener module (ADR-026, SPEC §12.7): when a trusted claim matches a rule, it runs
// an installed workflow with one hole filled from that claim, and links the run to the rule and the claim with
// one signed claim. A rule is a claim of the template listen-rule in a scope listen.rules names, read with the
// reader's trust. The core never imports this package; cockpit/defaults does. Without listen.rules it is off.
package listenmod

import (
	"context"
	"encoding/json"
	"fmt"
	"path"
	"slices"
	"sort"
	"strings"
	"time"

	nclaim "kton.dev/nekton/claim"
	"kton.dev/plankton/core"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/workflowmod"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/jobs"
	"github.com/kton-protocol/kton-cockpit/internal/verify"
)

// The module's two templates (words/templates): a rule, and the link from a run to the rule and claim
// that started it.
const (
	RuleTemplate  = "listen-rule"
	RanTemplate   = "listen-ran"
	RulePredicate = "https://kton.dev/v/listen-rule"
	RanPredicate  = "https://kton.dev/v/listen-ran"
)

// The clause every refusal of this module names.
const clause = "SPEC §12.7"

// Rule is a counted rule: a trusted listen-rule claim in a scope listen.rules names, not replaced and not off.
type Rule struct {
	ID       string   `json:"id"`
	Scope    string   `json:"scope"`
	About    string   `json:"about"`
	Signers  []string `json:"signers"` // the trusted keys that verify it
	On       string   `json:"on"`
	OnField  string   `json:"onField,omitempty"`
	OnSigner string   `json:"onSigner,omitempty"`
	Workflow string   `json:"workflow"`
	Hole     string   `json:"hole"`
	Value    string   `json:"value"`
}

// Ignored is a trusted rule claim in a listen.rules scope that does not count, and why.
type Ignored struct {
	ID  string `json:"id"`
	Why string `json:"why"`
}

// RulesResult is what Rules reads: the rules that count and the ones that do not.
type RulesResult struct {
	Scopes  []string  `json:"scopes"` // the scope ids listen.rules names
	Rules   []Rule    `json:"rules"`
	Ignored []Ignored `json:"ignored"`
}

// Rules reads the rules this checkout's listener follows. It refuses listen.off when listen.rules is empty.
func Rules(ctx context.Context, c *cockpit.Cockpit) (*RulesResult, error) {
	cfg, err := c.Config(ctx)
	if err != nil {
		return nil, err
	}
	scopes, err := ruleScopes(cfg)
	if err != nil {
		return nil, err
	}
	res, err := c.Ask(ctx, cockpit.AskRequest{Query: "by", Axis: "predicate", Ref: RulePredicate})
	if err != nil {
		return nil, err
	}
	signersOf, err := verify.SignersOf(cfg)
	if err != nil {
		return nil, err
	}
	type read struct {
		rule     Rule
		state    string
		replaces string
		why      string
	}
	var all []read
	for _, cl := range res.Claims {
		if !slices.Contains(scopes, normID(cl.Scope)) {
			continue
		}
		rd := read{rule: Rule{ID: normID(cl.ID), Scope: normID(cl.Scope), About: cl.Subject, Signers: []string{}}}
		for _, s := range signersOf(cl.Envelope) {
			rd.rule.Signers = append(rd.rule.Signers, s.KeyID)
		}
		fields, _ := cl.Object.(map[string]any)
		str := func(k string) string {
			v, _ := fields[k].(string)
			return strings.TrimSpace(v)
		}
		r := &rd.rule
		r.On, r.OnField, r.OnSigner = str("on"), str("on-field"), str("on-signer")
		r.Workflow, r.Hole, r.Value = str("workflow"), str("hole"), str("value")
		rd.state, rd.replaces = str("state"), normID(str("replaces"))
		switch {
		case len(rd.rule.Signers) == 0:
			continue // not trusted here: never read (Ask returns only trusted claims; this is the same answer)
		case r.On == "" || r.Workflow == "" || r.Hole == "" || r.Value == "":
			rd.why = "a required field (on, workflow, hole, value) is empty"
		case r.On == RanTemplate || r.On == RanPredicate:
			rd.why = "on names the listener's own " + RanTemplate + ", which never runs anything"
		case !knownValue(r.Value):
			rd.why = fmt.Sprintf("value %q is none of id, about, field:NAME", r.Value)
		case r.OnField != "" && !strings.Contains(r.OnField, "="):
			rd.why = fmt.Sprintf("on-field %q is not NAME=VALUE", r.OnField)
		}
		all = append(all, rd)
	}
	// A rule is replaced as any claim is (nk:replacedBy, SPEC §9.11): a counted rule names it in replaces,
	// every signer of the replaced rule signed the replacing one, and the two share what they are about.
	replacedBy := map[string]string{}
	for _, y := range all {
		if y.replaces == "" {
			continue
		}
		for _, x := range all {
			if x.rule.ID == y.replaces && x.rule.About == y.rule.About && subset(x.rule.Signers, y.rule.Signers) {
				replacedBy[x.rule.ID] = y.rule.ID
			}
		}
	}
	out := &RulesResult{Scopes: scopes, Rules: []Rule{}, Ignored: []Ignored{}}
	for _, rd := range all {
		switch {
		case replacedBy[rd.rule.ID] != "":
			out.Ignored = append(out.Ignored, Ignored{rd.rule.ID, "replaced by " + replacedBy[rd.rule.ID]})
		case rd.why != "":
			out.Ignored = append(out.Ignored, Ignored{rd.rule.ID, rd.why})
		case rd.state == "off":
			out.Ignored = append(out.Ignored, Ignored{rd.rule.ID, "state off"})
		default:
			out.Rules = append(out.Rules, rd.rule)
		}
	}
	sort.Slice(out.Rules, func(i, j int) bool { return out.Rules[i].ID < out.Rules[j].ID })
	sort.Slice(out.Ignored, func(i, j int) bool { return out.Ignored[i].ID < out.Ignored[j].ID })
	return out, nil
}

// ruleScopes are the scope ids listen.rules names; none refuses listen.off.
func ruleScopes(cfg *config.Config) ([]string, error) {
	if len(cfg.Raw.Listen.Rules) == 0 {
		return nil, cockpit.Refuse("listen.off", clause, "the listener is off: listen.rules names no scope to read rules from")
	}
	if !slices.Contains(cfg.Raw.Claims.AllowedModules, "listen") {
		return nil, cockpit.Refuse("listen.off", clause, "listen.rules is set, but claims.allowedModules does not name listen: "+
			"the listener could not say the %s that links a run to its rule", RanTemplate)
	}
	var out []string
	for _, s := range cfg.Raw.Listen.Rules {
		if id, ok := cfg.Raw.Claims.Scopes[s]; ok {
			s = id
		}
		out = append(out, normID(s))
	}
	return out, nil
}

func knownValue(v string) bool {
	return v == "id" || v == "about" || (strings.HasPrefix(v, "field:") && len(v) > len("field:"))
}

func normID(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

func subset(a, b []string) bool {
	for _, x := range a {
		if !slices.Contains(b, x) {
			return false
		}
	}
	return true
}

// ---- passes --------------------------------------------------------------------------------------

// Ran is a run a pass started, and how it ended.
type Ran struct {
	Rule     string `json:"rule"`
	Claim    string `json:"claim"`
	Workflow string `json:"workflow"`
	Hole     string `json:"hole"`
	Value    string `json:"value"`
	RunID    string `json:"runId"`
	Dir      string `json:"dir"`
	State    string `json:"state"` // succeeded or failed
	Error    string `json:"error,omitempty"`
	// Linked is the listen-ran claim that links the run's last step to the rule and the claim; empty when
	// the run recorded no step.
	Linked    string `json:"linked,omitempty"`
	LinkError string `json:"linkError,omitempty"`
}

// Skipped is a match a pass did not run, and why.
type Skipped struct {
	Rule  string `json:"rule,omitempty"`
	Claim string `json:"claim"`
	Why   string `json:"why"`
}

// PassResult is one pass: where the next starts, what it ran and what it skipped.
type PassResult struct {
	Cursor  string    `json:"cursor"`
	Ran     []Ran     `json:"ran"`
	Skipped []Skipped `json:"skipped"`
}

// Listener holds the rules between passes; they are read again in a pass that brings a rule claim.
type Listener struct {
	c     *cockpit.Cockpit
	rules *RulesResult
}

// New is a listener over the repository c works in.
func New(c *cockpit.Cockpit) *Listener { return &Listener{c: c} }

// runWorkflow runs a workflow; a test replaces it.
var runWorkflow = workflowmod.WorkflowRun

// beforeQueue is called between the journal's first look and queueing; a test puts another listener there.
var beforeQueue = func(json.RawMessage) {}

// Pass reads the trusted records after cursor ("" is the feed's beginning) to their end, and runs each
// counted rule's workflow for each claim it matches, once (ADR-026 sections 3 to 5).
func (l *Listener) Pass(ctx context.Context, cursor string) (*PassResult, error) {
	cfg, err := l.c.Config(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := ruleScopes(cfg); err != nil {
		return nil, err
	}
	byPred := map[string]string{}
	set, _, err := binaries.New(cfg).TemplatesAndAliases()
	if err == nil {
		for _, n := range set.Names() {
			if t, ok := set.Get(n); ok && t.Predicate != "" {
				byPred[set.Resolve(t.Predicate)] = n
			}
		}
	}
	out := &PassResult{Cursor: cursor, Ran: []Ran{}, Skipped: []Skipped{}}
	for {
		res, err := l.c.Ask(ctx, cockpit.AskRequest{Query: "feed", Cursor: out.Cursor})
		if err != nil {
			return nil, err
		}
		page := res.Feed
		var claims []said
		newRule := l.rules == nil
		for _, r := range page.Records {
			if r.Kind != "claim" {
				continue
			}
			s, ok := parse(r, byPred)
			if !ok {
				continue
			}
			if s.predicate == RulePredicate {
				newRule = true
			}
			if s.predicate == RanPredicate {
				continue // the listener's own links: a rule on them would feed itself (SPEC §12.7)
			}
			claims = append(claims, s)
		}
		if newRule {
			if l.rules, err = Rules(ctx, l.c); err != nil {
				return nil, err
			}
		}
		for _, s := range claims {
			for _, rule := range l.rules.Rules {
				if !matches(rule, s, set.Resolve) {
					continue
				}
				if slices.Contains(page.Reread, s.registry) {
					out.Skipped = append(out.Skipped, Skipped{rule.ID, s.id, "the registry " + s.registry +
						" was read from its start (renumbered, or a source the cursor did not know); nothing of it runs in this pass"})
					continue
				}
				value, ok := valueOf(rule.Value, s)
				if !ok {
					out.Skipped = append(out.Skipped, Skipped{rule.ID, s.id, "the claim has no " + rule.Value})
					continue
				}
				ran, skip := l.fire(ctx, cfg, rule, s, value)
				if skip != "" {
					out.Skipped = append(out.Skipped, Skipped{rule.ID, s.id, skip})
					continue
				}
				out.Ran = append(out.Ran, *ran)
			}
		}
		out.Cursor = page.Cursor
		if !page.More {
			return out, nil
		}
	}
}

// said is a claim of the feed as a rule reads it.
type said struct {
	id, registry, predicate, template string
	about                             []string
	fields                            map[string]any
	signers                           []cockpit.FeedSigner
}

func parse(r cockpit.FeedRecord, byPred map[string]string) (said, bool) {
	s := said{id: normID(r.ID), registry: r.Registry, signers: r.Signers}
	var env core.Envelope
	if json.Unmarshal(r.Envelope, &env) != nil {
		return s, false
	}
	st, _, err := nclaim.ParseEnvelope(env)
	if err != nil {
		return s, false
	}
	for _, sub := range st.Subject {
		if h := sub.Digest["sha256"]; h != "" {
			s.about = append(s.about, "sha256:"+h)
		} else if sub.URI != "" {
			s.about = append(s.about, sub.URI)
		}
	}
	var p struct {
		Predicate nclaim.TermRef `json:"predicate"`
		Object    map[string]any `json:"object"`
	}
	if json.Unmarshal(st.Predicate, &p) != nil {
		return s, false
	}
	s.predicate = p.Predicate.URI
	if s.predicate == "" {
		s.predicate = p.Predicate.Hash
	}
	s.template, s.fields = byPred[s.predicate], p.Object
	return s, true
}

// matches says whether a rule's on, on-field and on-signer select a claim.
func matches(r Rule, s said, resolve func(string) string) bool {
	if r.On != s.template && r.On != s.predicate && resolve(r.On) != s.predicate {
		return false
	}
	if r.OnField != "" {
		name, want, _ := strings.Cut(r.OnField, "=")
		if got, ok := fieldString(s.fields, strings.TrimSpace(name)); !ok || got != strings.TrimSpace(want) {
			return false
		}
	}
	if r.OnSigner != "" {
		return slices.ContainsFunc(s.signers, func(f cockpit.FeedSigner) bool {
			return f.KeyID == r.OnSigner || f.Name == r.OnSigner
		})
	}
	return true
}

func valueOf(v string, s said) (string, bool) {
	switch {
	case v == "id":
		return s.id, true
	case v == "about":
		if len(s.about) == 0 {
			return "", false
		}
		return s.about[0], true
	default:
		return fieldString(s.fields, strings.TrimPrefix(v, "field:"))
	}
}

// fieldString is a field's value as signed: a string as it is, anything else as its JSON.
func fieldString(fields map[string]any, name string) (string, bool) {
	v, ok := fields[name]
	if !ok || v == nil {
		return "", false
	}
	if s, isString := v.(string); isString {
		return s, true
	}
	b, _ := json.Marshal(v)
	return string(b), true
}

// origin is what a run's journal line carries: the rule and the claim that started it.
type origin struct {
	Kind  string `json:"kind"`
	Rule  string `json:"rule"`
	Claim string `json:"claim"`
}

// fire runs a rule's workflow for a claim, once: it returns the run, or why it did not run.
func (l *Listener) fire(ctx context.Context, cfg *config.Config, r Rule, s said, value string) (*Ran, string) {
	o, _ := json.Marshal(origin{Kind: "listen", Rule: r.ID, Claim: s.id})
	journal := jobs.Dir(cfg.LocalDir)
	if first := firstRun(journal, o); first != nil {
		return nil, "ran before as run " + first.ID + " (" + first.State + ")"
	}
	beforeQueue(o)
	req := workflowmod.WorkflowRunRequest{Name: r.Workflow, Bindings: map[string]string{r.Hole: value},
		Dir: runDir(cfg, r, s), Origin: o}
	id, err := workflowmod.QueueRun(ctx, l.c, req)
	if err != nil {
		return nil, "not queued: " + err.Error()
	}
	// Two listeners that both queued it: the oldest run of this origin goes on (ADR-026 section 5).
	if first := firstRun(journal, o); first != nil && first.ID != id {
		_ = workflowmod.EndRun(context.Background(), l.c, id, jobs.Cancelled, "run "+first.ID+" runs it")
		return nil, "run " + first.ID + " runs it"
	}
	req.RunID = id
	ran := &Ran{Rule: r.ID, Claim: s.id, Workflow: r.Workflow, Hole: r.Hole, Value: value, RunID: id, Dir: req.Dir, State: "succeeded"}
	res, err := runWorkflow(ctx, l.c, req)
	if err != nil {
		ran.State, ran.Error = "failed", err.Error()
		state := jobs.Failed
		if ctx.Err() != nil {
			state = jobs.Cancelled
		}
		_ = workflowmod.EndRun(context.Background(), l.c, id, state, err.Error())
	}
	// The signed link from the run's last step to the rule and the claim (ADR-026 section 4).
	if last := l.lastStep(context.Background(), res, id); last != "" {
		said, serr := l.c.Say(ctx, cockpit.SayRequest{Subject: last, Template: RanTemplate, Fields: map[string]string{
			"rule": r.ID, "claim": s.id, "workflow": r.Workflow, "state": ran.State}})
		if serr != nil {
			ran.LinkError = serr.Error()
		} else {
			ran.Linked = said.ClaimID
		}
	}
	return ran, ""
}

// lastStep is the foton of the run's last recorded step, or "": from its answer, or, for a run that failed
// after a step, from its journal line (WorkflowRun answers no result then).
func (l *Listener) lastStep(ctx context.Context, res *workflowmod.WorkflowRunResult, id string) string {
	if res != nil && len(res.Steps) > 0 {
		return res.Steps[len(res.Steps)-1].FotonID
	}
	if r, err := workflowmod.RunStatus(ctx, l.c, id); err == nil && len(r.Steps) > 0 {
		return r.Steps[len(r.Steps)-1]
	}
	return ""
}

// firstRun is the oldest run of the journal with this origin: by the time its first line was written, then
// by id, since the journal is one file per writer (ADR-026 section 5).
func firstRun(dir string, o json.RawMessage) *jobs.Run {
	all, err := jobs.Runs(dir)
	if err != nil {
		return nil
	}
	var first *jobs.Run
	for i := range all {
		r := &all[i]
		if !jobs.Matches(r.Origin, o) {
			continue
		}
		if first == nil || r.Start < first.Start || (r.Start == first.Start && r.ID < first.ID) {
			first = r
		}
	}
	return first
}

// runDir is <runs.dir>/<workflow>/<claim12>-<rule12>, repo-relative.
func runDir(cfg *config.Config, r Rule, s said) string {
	runs := cfg.Raw.Runs.Dir
	if runs == "" {
		runs = config.DefaultRunsDir
	}
	short := func(id string) string {
		h := strings.TrimPrefix(id, "sha256:")
		if len(h) > 12 {
			h = h[:12]
		}
		return h
	}
	return path.Join(runs, r.Workflow, short(s.id)+"-"+short(r.ID))
}

// ---- following -----------------------------------------------------------------------------------

// ListenRequest is where a listener starts and how often it looks.
type ListenRequest struct {
	// Since is a cursor an earlier pass printed; "" starts now.
	Since    string
	Interval time.Duration // 0: 2 s
	Once     bool          // one pass, then return
}

// Listen makes passes until ctx ends (or one, with Once), handing each to report: its result, or the error
// that made it fail, after which the next pass starts from the same cursor.
func Listen(ctx context.Context, c *cockpit.Cockpit, in ListenRequest, report func(*PassResult, error)) error {
	cfg, err := c.Config(ctx)
	if err != nil {
		return err
	}
	if _, err := ruleScopes(cfg); err != nil {
		return err
	}
	cursor := in.Since
	if cursor == "" {
		if cursor, err = c.EventsCursor(ctx); err != nil {
			return err
		}
	} else if err := c.CheckEventsCursor(ctx, cursor); err != nil {
		return err
	}
	interval := in.Interval
	if interval <= 0 {
		interval = 2 * time.Second
	}
	l := New(c)
	for {
		res, err := l.Pass(ctx, cursor)
		if err == nil {
			cursor = res.Cursor
		}
		if ctx.Err() != nil {
			return nil
		}
		report(res, err)
		if in.Once {
			return err
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(interval):
		}
	}
}
