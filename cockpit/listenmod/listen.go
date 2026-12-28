// Package listenmod is the listener module (ADR-026, SPEC §12.7): when a trusted claim matches a rule, it runs
// an installed workflow with one hole filled from that claim, and links the run to the rule and the claim with
// one signed claim. A rule is a claim of the template listen-rule in a scope listen.rules names, read with the
// reader's trust. The core never imports this package; cockpit/defaults does. Without listen.rules it is off.
package listenmod

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	nclaim "kton.dev/nekton/claim"
	"kton.dev/plankton/core"

	"github.com/gitmick/ktonpkg"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/module"
	"github.com/kton-protocol/kton-cockpit/cockpit/source"
	"github.com/kton-protocol/kton-cockpit/cockpit/workflowmod"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/gitrange"
	"github.com/kton-protocol/kton-cockpit/internal/jobs"
	"github.com/kton-protocol/kton-cockpit/internal/verify"
)

// The two templates the listener reads and says, by name: a rule, and the link from a run to the rule and
// claim that started it. The module brings neither: an installed package does (claims.allowedPackages), and
// whatever predicate that package gives them is the one the listener reads (MH 03.12., ADR-026).
const (
	RuleTemplate = "listen-rule"
	RanTemplate  = "listen-ran"
)

// ruleFields are the fields a listen-rule template must declare for its claims to be read as rules; with
// them, either workflow and hole, or action (ADR-026 A1), or all three.
var ruleFields = []string{"on", "value"}

// words is what this repository's templates make of the two names: their predicates, or why there are no
// rules (no template listen-rule offered, or one without the fields a rule needs).
type words struct {
	resolve  func(string) string
	byPred   map[string]string // predicate -> template name
	rulePred string            // "" when there are no rules to read
	ranPred  string            // "" when no listen-ran is offered
	// ranAction says listen-ran can link an action's call: it takes either target and declares action and
	// joined (ADR-026 A1.3).
	ranAction bool
	// ranResult and ranResultNote say listen-ran declares the fields result and result-note, so it can
	// name a workflow's result claim, or say why there is none (ADR-026 A2).
	ranResult, ranResultNote bool
	note                     string
}

func wordsOf(cfg *config.Config) words {
	w := words{resolve: func(s string) string { return s }, byPred: map[string]string{}}
	set, _, err := binaries.New(cfg).TemplatesAndAliases()
	if err != nil {
		w.note = "the templates of this repository could not be read: " + err.Error()
		return w
	}
	w.resolve = set.Resolve
	for _, n := range set.Names() {
		if t, ok := set.Get(n); ok && t.Predicate != "" {
			w.byPred[set.Resolve(t.Predicate)] = n
		}
	}
	if t, ok := set.Get(RanTemplate); ok && t.Predicate != "" {
		w.ranPred = set.Resolve(t.Predicate)
		_, action := t.Fields["action"]
		_, joined := t.Fields["joined"]
		state := t.Fields["state"]
		states := state.Type != "enum"
		if !states {
			states = slices.Contains(state.Values, "succeeded") && slices.Contains(state.Values, "queued") && slices.Contains(state.Values, "failed")
		}
		w.ranAction = action && joined && states && (t.Target == "" || t.Target == "either")
		_, w.ranResult = t.Fields["result"]
		_, w.ranResultNote = t.Fields["result-note"]
	}
	t, ok := set.Get(RuleTemplate)
	switch {
	case !ok || t.Predicate == "":
		w.note = "no template " + RuleTemplate + " is offered here: install and allow (claims.allowedPackages) a package that brings it; until then there are no rules"
	default:
		var missing []string
		for _, f := range ruleFields {
			if _, has := t.Fields[f]; !has {
				missing = append(missing, f)
			}
		}
		_, workflow := t.Fields["workflow"]
		_, hole := t.Fields["hole"]
		_, action := t.Fields["action"]
		if !action && !(workflow && hole) {
			missing = append(missing, "workflow and hole, or action")
		}
		if len(missing) > 0 {
			w.note = fmt.Sprintf("the template %s offered here has no field %s; its claims are not read as rules", RuleTemplate, strings.Join(missing, ", "))
		} else {
			w.rulePred = set.Resolve(t.Predicate)
		}
	}
	return w
}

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
	// OnAboutSigner narrows a rule to answers on what a key said: a claim matches only when a claim it is
	// about verifies, trusted here, by this key (keyid or name), and the claim itself does not.
	OnAboutSigner string `json:"onAboutSigner,omitempty"`
	// OnAboutField (NAME=VALUE) narrows a rule to claims about a claim whose field NAME has that value, as
	// signed by a key trusted here: the posts on the threads of an area.
	OnAboutField string `json:"onAboutField,omitempty"`
	// NotSigner leaves out the claims this key signed (keyid or name).
	NotSigner string `json:"notSigner,omitempty"`
	Workflow  string `json:"workflow,omitempty"`
	Action    string `json:"action,omitempty"` // <module>.<name> (ADR-026 A1)
	Hole      string `json:"hole,omitempty"`
	Value     string `json:"value"`
}

// Ignored is a trusted rule claim in a listen.rules scope that does not count, and why.
type Ignored struct {
	ID  string `json:"id"`
	Why string `json:"why"`
}

// RulesResult is what Rules reads: the rules that count and the ones that do not.
type RulesResult struct {
	Scopes []string `json:"scopes"` // the scope ids listen.rules names
	// Predicate is the predicate the template listen-rule offered here gives a rule; Note says why there are
	// no rules to read when there is none (no package brings the template).
	Predicate string    `json:"predicate,omitempty"`
	Note      string    `json:"note,omitempty"`
	Rules     []Rule    `json:"rules"`
	Ignored   []Ignored `json:"ignored"`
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
	return readRules(ctx, c, cfg, scopes, wordsOf(cfg))
}

func readRules(ctx context.Context, c *cockpit.Cockpit, cfg *config.Config, scopes []string, w words) (*RulesResult, error) {
	if w.rulePred == "" {
		return &RulesResult{Scopes: scopes, Note: w.note, Rules: []Rule{}, Ignored: []Ignored{}}, nil
	}
	res, err := c.Ask(ctx, cockpit.AskRequest{Query: "by", Axis: "predicate", Ref: w.rulePred})
	rulesAsked()
	if err != nil {
		return nil, err
	}
	// A pass runs on every rule or on none: a rule a source holds that this read went past (SPEC §9.8) would
	// leave that source's claims unrun while the feed, read whole, moved the cursor past them.
	if len(res.UnreadSources) > 0 {
		var lines []string
		for _, u := range res.UnreadSources {
			lines = append(lines, cockpit.UnreadLine(u))
		}
		return nil, cockpit.Refuse(binaries.SourceUnreadable, clause, "the rules were not read whole:\n%s", strings.Join(lines, "\n"))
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
	results := map[string]*workflowmod.Result{} // per workflow: the result it declares, nil for none
	resultOf := func(name string) *workflowmod.Result {
		if r, ok := results[name]; ok {
			return r
		}
		r, _ := workflowmod.ResultOf(cfg, name) // a workflow not installed, or unreadable, fails its run
		results[name] = r
		return r
	}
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
		r.On, r.OnField, r.OnSigner, r.OnAboutSigner = str("on"), str("on-field"), str("on-signer"), str("on-about-signer")
		r.OnAboutField, r.NotSigner = str("on-about-field"), str("not-signer")
		r.Workflow, r.Hole, r.Value, r.Action = str("workflow"), str("hole"), str("value"), str("action")
		rd.state, rd.replaces = str("state"), normID(str("replaces"))
		switch {
		case len(rd.rule.Signers) == 0:
			continue // not trusted here: never read (Ask returns only trusted claims; this is the same answer)
		case r.On == "" || r.Value == "":
			rd.why = "a required field (on, value) is empty"
		case (r.Workflow == "") == (r.Action == ""):
			rd.why = "a rule names exactly one of workflow and action"
		case r.Workflow != "" && r.Hole == "":
			rd.why = "a rule that runs a workflow names its hole"
		case r.On == RanTemplate || (w.ranPred != "" && (r.On == w.ranPred || w.resolve(r.On) == w.ranPred)):
			rd.why = "on names the listener's own " + RanTemplate + ", which never runs anything"
		case !knownValue(r.Value):
			rd.why = fmt.Sprintf("value %q is none of id, about, claim, field:NAME, range:FROM..TO, range:@remote..@head", r.Value)
		case r.OnField != "" && !strings.Contains(r.OnField, "="):
			rd.why = fmt.Sprintf("on-field %q is not NAME=VALUE", r.OnField)
		case r.OnAboutField != "" && !strings.Contains(r.OnAboutField, "="):
			rd.why = fmt.Sprintf("on-about-field %q is not NAME=VALUE", r.OnAboutField)
		}
		if rd.why == "" && r.Value == "claim" {
			rd.why = claimHoleProblem(cfg, *r)
		}
		if _, _, isRange := gitrange.Fields(r.Value); rd.why == "" && isRange && r.Workflow != "" {
			rd.why = rangeHoleProblem(cfg, *r)
		}
		if rd.why == "" && r.Action != "" {
			rd.why = actionProblem(cfg, w, r.Action)
		}
		// A rule on the result its own workflow declares would run it again on every result, without end
		// (ADR-026 A2).
		if res := resultOf(r.Workflow); rd.why == "" && r.Workflow != "" && res != nil && sameTemplate(w, r.On, res.Template) {
			rd.why = fmt.Sprintf("on names %s, the result the workflow %s declares: its every run would run it again", res.Template, r.Workflow)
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
	out := &RulesResult{Scopes: scopes, Predicate: w.rulePred, Rules: []Rule{}, Ignored: []Ignored{}}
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
	var out []string
	for _, s := range cfg.Raw.Listen.Rules {
		if id, ok := cfg.Raw.Claims.Scopes[s]; ok {
			s = id
		}
		out = append(out, normID(s))
	}
	return out, nil
}

// actionProblem says why a rule naming this action cannot count, or "": the action must be a linked module's,
// the module named in claims.allowedModules, and listen-ran able to link a call (ADR-026 A1.2, A1.3).
func actionProblem(cfg *config.Config, w words, name string) string {
	_, m, ok := module.LookupAction(name)
	switch {
	case !ok:
		return fmt.Sprintf("no linked module brings the action %q (<module>.<name>)", name)
	case !slices.Contains(cfg.Raw.Claims.AllowedModules, m.Name):
		return fmt.Sprintf("the action %s is the module %s's, which claims.allowedModules does not name", name, m.Name)
	case w.ranPred != "" && !w.ranAction:
		return "the template " + RanTemplate + " offered here cannot link an action's call: it must take either target, declare action and joined, and offer the states succeeded, queued and failed"
	}
	return ""
}

// sameTemplate says whether on, a template name or a predicate, names the template tmpl.
func sameTemplate(w words, on, tmpl string) bool {
	if on == tmpl {
		return true
	}
	// Every predicate the template goes by: with aliases there may be several (kton-review nit on #368).
	for pred, name := range w.byPred {
		if name == tmpl && (on == pred || w.resolve(on) == pred) {
			return true
		}
	}
	return false
}

func knownValue(v string) bool {
	if _, _, ok := gitrange.Fields(v); ok {
		return true
	}
	return v == "id" || v == "about" || v == "claim" || (strings.HasPrefix(v, "field:") && len(v) > len("field:"))
}

// resolveCheckout is the value range:@remote..@head as the checkout stands now: <since>..<C>, both full hashes
// (workflowmod.ResolveRange), or the refusal that ends the call or the run failed.
func resolveCheckout(ctx context.Context, cfg *config.Config) (string, error) {
	since, commit, err := workflowmod.ResolveRange(ctx, cfg)
	if err != nil {
		return gitrange.Join(gitrange.Remote, gitrange.Head), err
	}
	return gitrange.Join(since, commit), nil
}

// rangeHoleProblem says why a workflow rule with value range:FROM..TO cannot bind its hole to the range, or
// "": a range is a folder of files, so only a folder hole takes it (ADR-030 item 6). A workflow not installed
// here is no problem of the rule's, as for value claim.
func rangeHoleProblem(cfg *config.Config, r Rule) string {
	h, err := workflowmod.HoleOf(cfg, r.Workflow, r.Hole)
	var ref *cockpit.Refusal
	switch {
	case errors.As(err, &ref) && ref.Code == "workflow.unknown":
		return ""
	case err != nil:
		return "value range: " + err.Error()
	case h.Slot == "":
		return fmt.Sprintf("value range binds a folder, and the hole %s of %s is a parameter", r.Hole, r.Workflow)
	case !ktonpkg.IsDirSlot(h.Slot):
		return fmt.Sprintf("value range binds a folder, and the hole %s of %s is a file", r.Hole, r.Workflow)
	}
	return ""
}

// claimHoleProblem says why a rule with value claim cannot stage the claim as its hole's file, or "": the
// claim is one file, so only a workflow's file hole takes it, not a parameter, a folder or an action. A
// workflow not installed here is no problem of the rule's: its run fails as any rule's would.
func claimHoleProblem(cfg *config.Config, r Rule) string {
	if r.Action != "" {
		return "value claim stages the claim as a workflow hole's file, and an action takes no file"
	}
	h, err := workflowmod.HoleOf(cfg, r.Workflow, r.Hole)
	var ref *cockpit.Refusal
	switch {
	case errors.As(err, &ref) && ref.Code == "workflow.unknown":
		return ""
	case err != nil:
		return "value claim: " + err.Error()
	case h.Slot == "":
		return fmt.Sprintf("value claim stages a file, and the hole %s of %s is a parameter", r.Hole, r.Workflow)
	case ktonpkg.IsDirSlot(h.Slot):
		return fmt.Sprintf("value claim stages one file, and the hole %s of %s is a folder", r.Hole, r.Workflow)
	}
	return ""
}

// claimFile is where a run of value claim finds the claim's envelope, repo-relative: in the run's own
// folder, beside its steps' folders, so the hole stages it into its slot as any bound file.
func claimFile(runDir string) string { return path.Join(runDir, ".claim.json") }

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
	Workflow string `json:"workflow,omitempty"`
	Action   string `json:"action,omitempty"`
	Hole     string `json:"hole,omitempty"`
	Value    string `json:"value"`
	RunID    string `json:"runId"`
	Dir      string `json:"dir,omitempty"`
	State    string `json:"state"` // succeeded or failed; for an action also queued
	// Joined and Detail are an action's answer: what the call was folded into, and what it says of itself.
	Joined string `json:"joined,omitempty"`
	Detail any    `json:"detail,omitempty"`
	Error  string `json:"error,omitempty"`
	// Linked is the listen-ran claim that links the run's last step to the rule and the claim; empty when
	// the run recorded no step.
	Linked    string `json:"linked,omitempty"`
	LinkError string `json:"linkError,omitempty"`
	// Result is the claim the listener said from the workflow's declared result after a run that
	// succeeded, and ResultError why it said none when the workflow declares one (ADR-026 A2).
	Result      string `json:"result,omitempty"`
	ResultError string `json:"resultError,omitempty"`
}

// Skipped is a match a pass did not run, and why.
type Skipped struct {
	Rule  string `json:"rule,omitempty"`
	Claim string `json:"claim"`
	Why   string `json:"why"`
}

// PassResult is one pass: where the next starts, what it ran and what it skipped.
type PassResult struct {
	Cursor string `json:"cursor"`
	// Rules counts the rules the pass followed; 0 also when listen.rules names no scope and the listener only
	// does the work modules registered with AfterPass (SPEC §12.7).
	Rules   int       `json:"rules"`
	Ran     []Ran     `json:"ran"`
	Skipped []Skipped `json:"skipped"`
	// RanBefore counts the matches whose run the jobs journal already holds: a listener that starts from the
	// beginning again, or reads again from its start for a new rule, finds them and runs nothing.
	RanBefore int `json:"ranBefore"`
	// Note says why no rule can run here (no package brings listen-rule), as Rules does.
	Note string `json:"note,omitempty"`
	// Pulled are the federation sources the listener's own pull before this pass moved (SPEC §12.7): only
	// the ones now at another revision. PullError says which sources could not be pulled; the pass read
	// what was there.
	Pulled    []cockpit.Synced `json:"pulled,omitempty"`
	PullError string           `json:"pullError,omitempty"`
	// UnreadSources are the federation sources the pass's feed went past because they could not be read
	// (SPEC §9.8): their claims are not in this pass, and the cursor keeps their place, so they come in the pass that
	// can read them.
	UnreadSources []binaries.UnreadSource `json:"unreadSources,omitempty"`
	// AfterPass are the calls of work modules registered with AfterPass that this pass made after it, each with
	// the error it returned or the panic it raised (SPEC §12.7); none when no registration was due.
	AfterPass []AfterPassRun `json:"afterPass,omitempty"`
}

// Listener holds the rules between passes and where it started; the rules are read again in a pass that
// brings a rule claim.
type Listener struct {
	c     *cockpit.Cockpit
	from  string          // where the listener started: "" is the feed's beginning
	rules *RulesResult    // nil until read
	known map[string]bool // the rules a pass has read from the listener's start with
	// As is the keyring key the listener signs its listen-ran and result claims with (say --as, SPEC §8.7);
	// "" signs with the checkout's nekton key. A checkout whose identity is a person must not have the
	// listener's records say the person acted (cockpit-runtime e5cf1f64).
	As string
}

// New is a listener over the repository c works in that starts at from: a cursor an earlier pass printed,
// or "" for the beginning (the default, MH 03.12.). Every rule it follows applies to every matching claim
// after from, also a rule that appears later: a pass that finds a rule it did not know reads from from again.
func New(c *cockpit.Cockpit, from string) *Listener {
	return &Listener{c: c, from: from, known: map[string]bool{}}
}

// feedLimit is the most records a page of the feed holds (0: the feed's default); a test makes pages small.
var feedLimit = 0

// runWorkflow runs a workflow; a test replaces it.
var runWorkflow = workflowmod.WorkflowRun

// rulesAsked is called right after the ask that reads the rules; a test changes a source there.
var rulesAsked = func() {}

// beforeQueue is called between the journal's first look and queueing; a test puts another listener there.
var beforeQueue = func(json.RawMessage) {}

// Pass reads the trusted records after cursor to their end, and runs each counted rule's workflow for each
// claim it matches, once (ADR-026 sections 3 to 5). When the rules it ends with include one no earlier
// scan read from the listener's start, it reads from the start again: the journal makes everything that
// ran before run nothing (RanBefore).
func (l *Listener) Pass(ctx context.Context, cursor string) (*PassResult, error) {
	cfg, err := l.c.Config(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := ruleScopes(cfg); err != nil {
		return nil, err
	}
	w := wordsOf(cfg)
	scopes, _ := ruleScopes(cfg)
	out := &PassResult{Ran: []Ran{}, Skipped: []Skipped{}}
	var only map[string]bool // nil: every rule; on a scan again from the start, the rules it has not read with
	for from := cursor; ; from = l.from {
		if l.rules == nil {
			if l.rules, err = readRules(ctx, l.c, cfg, scopes, w); err != nil {
				return nil, err
			}
		}
		// Only the rules in force when a scan from the start began have seen every claim since the start: a
		// rule read in the middle of it saw only the claims after.
		before := map[string]bool{}
		for _, r := range l.rules.Rules {
			before[r.ID] = true
		}
		end, err := l.scan(ctx, cfg, w, from, only, out)
		if err != nil {
			return nil, err
		}
		// Only a scan with every rule moves the cursor: a catch-up with the new rules alone reads on to the
		// feed's end, and a claim that arrived meanwhile must still reach the older rules next pass (kton-review
		// F2 on #352; the journal makes the new rules' runs on it count as ran before).
		if only == nil {
			out.Cursor = end
		}
		if from == l.from {
			for id := range before {
				l.known[id] = true
			}
		}
		only = nil
		for _, r := range l.rules.Rules {
			if !l.known[r.ID] {
				if only == nil {
					only = map[string]bool{}
				}
				only[r.ID] = true
			}
		}
		if only == nil {
			out.Note = l.rules.Note
			out.Rules = len(l.rules.Rules)
			return out, nil
		}
	}
}

// scan reads the feed from cursor to its end and runs what the rules match; it returns the cursor at the end.
func (l *Listener) scan(ctx context.Context, cfg *config.Config, w words, cursor string, only map[string]bool, out *PassResult) (string, error) {
	about := &aboutRecords{ctx: ctx, cfg: cfg, seen: map[string]aboutRecord{}}
	for {
		res, err := l.c.Ask(ctx, cockpit.AskRequest{Query: "feed", Cursor: cursor, Limit: feedLimit})
		if err != nil {
			return "", err
		}
		for _, u := range res.UnreadSources {
			if !slices.ContainsFunc(out.UnreadSources, func(o binaries.UnreadSource) bool { return o.Name == u.Name }) {
				out.UnreadSources = append(out.UnreadSources, u)
			}
		}
		page := res.Feed
		var claims []said
		newRule := false
		for _, r := range page.Records {
			if r.Kind != "claim" {
				continue
			}
			s, ok := parse(r, w.byPred)
			if !ok {
				continue
			}
			if w.rulePred != "" && s.predicate == w.rulePred {
				newRule = true
			}
			if w.ranPred != "" && s.predicate == w.ranPred {
				continue // the listener's own links: a rule on them would feed itself (SPEC §12.7)
			}
			claims = append(claims, s)
		}
		if newRule {
			scopes, err := ruleScopes(cfg)
			if err != nil {
				return "", err
			}
			if l.rules, err = readRules(ctx, l.c, cfg, scopes, w); err != nil {
				return "", err
			}
		}
		if len(l.rules.Rules) > 0 && w.ranPred == "" {
			return "", cockpit.Refuse("listen.template", clause, "rules count, but no template %s is offered here to link a run to its rule: "+
				"the package that brings %s must bring %s too", RanTemplate, RuleTemplate, RanTemplate)
		}
		for _, s := range claims {
			// fired holds the action calls this claim has had in this pass, ran or ran before: a second rule that
			// would make the same call (the same action, hole and value) is skipped, so two rules of one lane that
			// both match one claim wake it once (v0.5.45-rc2, FAULT 14e). Workflows are not joined.
			fired := map[string]string{}
			// a call one of the rules made for this claim in an earlier pass counts first, whatever order the
			// rules come in (they come in id order): a rule added later never makes it again
			for _, rule := range l.rules.Rules {
				if rule.Action == "" || (only != nil && !only[rule.ID]) || !matches(rule, s, w.resolve, about.read) {
					continue
				}
				if value, ok := valueOf(rule.Value, s, runDir(cfg, rule, s)); ok {
					o, _ := json.Marshal(origin{Kind: "listen", Rule: rule.ID, Claim: s.id})
					if firstRun(jobs.Dir(cfg.LocalDir), o) != nil {
						fired[rule.Action+"\x00"+rule.Hole+"\x00"+value] = rule.ID
					}
				}
			}
			for _, rule := range l.rules.Rules {
				if (only != nil && !only[rule.ID]) || !matches(rule, s, w.resolve, about.read) {
					continue
				}
				// A listener that started at the beginning runs every claim once, whatever registry it came
				// from: the journal holds what ran. One that started at a cursor runs nothing of a registry read
				// from its start, since that would reach before the cursor (kton-review F1 on #352).
				if l.from != "" && slices.Contains(page.Reread, s.registry) {
					out.Skipped = append(out.Skipped, Skipped{rule.ID, s.id, "the registry " + s.registry +
						" was read from its start (renumbered, or a source the cursor did not know); nothing of it runs in this pass"})
					continue
				}
				value, ok := valueOf(rule.Value, s, runDir(cfg, rule, s))
				if !ok {
					out.Skipped = append(out.Skipped, Skipped{rule.ID, s.id, "the claim has no " + rule.Value})
					continue
				}
				call := ""
				if rule.Action != "" {
					call = rule.Action + "\x00" + rule.Hole + "\x00" + value
					if by, ok := fired[call]; ok && by != rule.ID {
						out.Skipped = append(out.Skipped, Skipped{rule.ID, s.id, "the rule " + by +
							" makes the same call (" + rule.Action + ", " + rule.Hole + ") for this claim"})
						continue
					}
				}
				ran, skip, before := l.fire(ctx, cfg, w, rule, s, value)
				switch {
				case before:
					out.RanBefore++
				case skip != "":
					out.Skipped = append(out.Skipped, Skipped{rule.ID, s.id, skip})
				default:
					out.Ran = append(out.Ran, *ran)
				}
				if call != "" && (before || skip == "") {
					fired[call] = rule.ID
				}
			}
		}
		cursor = page.Cursor
		if !page.More {
			return cursor, nil
		}
	}
}

// said is a claim of the feed as a rule reads it.
type said struct {
	id, registry, predicate, template string
	about                             []string
	fields                            map[string]any
	signers                           []cockpit.FeedSigner
	// envelope is the claim's signed envelope as the registry it came from holds it (value claim).
	envelope json.RawMessage
}

func parse(r cockpit.FeedRecord, byPred map[string]string) (said, bool) {
	s := said{id: normID(r.ID), registry: r.Registry, signers: r.Signers, envelope: r.Envelope}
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

// aboutRecord is what a rule reads of a record a claim is about: the trusted keys that verify it, and its fields
// as signed. A record that is not held here, or that no trusted key verifies, has neither.
type aboutRecord struct {
	signers []cockpit.FeedSigner
	fields  map[string]any
}

// aboutRecords reads a record by id, for on-about-signer and on-about-field: from the union of registries the
// reads see, verified against this repository's trust tiers as the feed's signers are. It opens the reader on
// its first use and keeps each answer for the scan.
type aboutRecords struct {
	ctx    context.Context
	cfg    *config.Config
	r      binaries.Reader
	of     func(core.Envelope) []verify.Signer
	failed bool
	seen   map[string]aboutRecord
}

func (a *aboutRecords) read(id string) aboutRecord {
	if got, ok := a.seen[id]; ok {
		return got
	}
	var out aboutRecord
	if a.r == nil && !a.failed {
		of, err := verify.SignersOf(a.cfg)
		a.failed = err != nil
		a.r, a.of = binaries.OpenReader(a.cfg), of
	}
	if !a.failed {
		if raw, err := a.r.EnvelopeFor(a.ctx, recordID(id)); err == nil {
			var env core.Envelope
			if json.Unmarshal(raw, &env) == nil {
				for _, v := range a.of(env) {
					out.signers = append(out.signers, cockpit.FeedSigner{KeyID: v.KeyID, Tier: v.Tier, Name: strings.TrimSuffix(filepath.Base(v.Path), ".pub")})
				}
				if len(out.signers) > 0 {
					if s, ok := parse(cockpit.FeedRecord{ID: id, Envelope: raw}, nil); ok {
						out.fields = s.fields
					}
				}
			}
		}
	}
	a.seen[id] = out
	return out
}

// contentNode is the IRI the RDF projection gives a record, https://kton.dev/o/<hex>: the thread column of the
// threads and lane queries prints a thread so, and a claim said about that IRI is about the record (SPEC §9.11).
const contentNode = "https://kton.dev/o/"

// recordID is the id of the record a subject names: sha256:<hex> for its node in the projection, the subject as it
// is otherwise.
func recordID(subject string) string {
	if h, ok := strings.CutPrefix(subject, contentNode); ok && len(h) == 64 && strings.Trim(strings.ToLower(h), "0123456789abcdef") == "" {
		return "sha256:" + strings.ToLower(h)
	}
	return subject
}

// matches says whether a rule's on, on-field, on-signer, not-signer, on-about-signer and on-about-field select a
// claim; aboutOf reads a record it is about, only for a rule with one of the last two.
func matches(r Rule, s said, resolve func(string) string, aboutOf func(string) aboutRecord) bool {
	if r.On != s.template && r.On != s.predicate && resolve(r.On) != s.predicate {
		return false
	}
	if r.OnField != "" && !hasField(s.fields, r.OnField) {
		return false
	}
	if r.OnSigner != "" && !slices.ContainsFunc(s.signers, signedBy(r.OnSigner)) {
		return false
	}
	if r.NotSigner != "" && slices.ContainsFunc(s.signers, signedBy(r.NotSigner)) {
		return false
	}
	// An answer on what the key said, by someone else: its own claims on its own threads never match.
	if r.OnAboutSigner != "" && slices.ContainsFunc(s.signers, signedBy(r.OnAboutSigner)) {
		return false
	}
	if r.OnAboutSigner == "" && r.OnAboutField == "" {
		return true
	}
	// Both, where a rule names both, hold of one and the same claim it is about.
	return slices.ContainsFunc(s.about, func(id string) bool {
		a := aboutOf(id)
		return (r.OnAboutSigner == "" || slices.ContainsFunc(a.signers, signedBy(r.OnAboutSigner))) &&
			(r.OnAboutField == "" || hasField(a.fields, r.OnAboutField))
	})
}

// hasField says whether a claim's field has the value a rule names as NAME=VALUE, as signed.
func hasField(fields map[string]any, nameValue string) bool {
	name, want, _ := strings.Cut(nameValue, "=")
	got, ok := fieldString(fields, strings.TrimSpace(name))
	return ok && got == strings.TrimSpace(want)
}

// signedBy says whether a signer is the key a rule names, by keyid or by the name its public key file gives it.
func signedBy(key string) func(cockpit.FeedSigner) bool {
	return func(f cockpit.FeedSigner) bool { return f.KeyID == key || f.Name == key }
}

// valueOf is what a rule's value binds its hole to; for claim, the file the run stages the claim's envelope
// in (fire writes it).
func valueOf(v string, s said, runDir string) (string, bool) {
	switch {
	case v == "id":
		return s.id, true
	case v == "claim":
		return claimFile(runDir), len(s.envelope) > 0
	case v == "about":
		if len(s.about) == 0 {
			return "", false
		}
		return s.about[0], true
	case gitrange.IsCheckout(v):
		// range:@remote..@head names no field: fire resolves it from the checkout when the rule matches.
		return gitrange.Join(gitrange.Remote, gitrange.Head), true
	case strings.HasPrefix(v, gitrange.Prefix):
		// range:FROM..TO: the two fields as signed, joined (ADR-029 item 3); a claim lacking either has no value.
		from, to, _ := gitrange.Fields(v)
		a, okA := fieldString(s.fields, from)
		b, okB := fieldString(s.fields, to)
		return gitrange.Join(a, b), okA && okB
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
func (l *Listener) fire(ctx context.Context, cfg *config.Config, w words, r Rule, s said, value string) (ran *Ran, skip string, before bool) {
	o, _ := json.Marshal(origin{Kind: "listen", Rule: r.ID, Claim: s.id})
	journal := jobs.Dir(cfg.LocalDir)
	if first := firstRun(journal, o); first != nil {
		return nil, "", true
	}
	beforeQueue(o)
	if r.Action != "" {
		// value range:@remote..@head: the two ends as they are now, when the rule matches, as full hashes.
		var refused error
		if gitrange.IsCheckout(r.Value) {
			value, refused = resolveCheckout(ctx, cfg)
		}
		return l.call(ctx, cfg, r, s, value, o, refused)
	}
	// value range:FROM..TO binds the hole to the range those fields name, which the run writes as a folder
	// (ADR-030 item 6); a rule whose hole is no folder does not run. range:@remote..@head binds it to the range
	// the checkout's two ends name now, when the rule matches, as full hashes; one that does not resolve ends
	// the run failed, saying why, before anything is staged.
	var refused error
	if _, _, isRange := gitrange.Fields(r.Value); isRange {
		if why := rangeHoleProblem(cfg, r); why != "" {
			return nil, why, false
		}
		if gitrange.IsCheckout(r.Value) {
			value, refused = resolveCheckout(ctx, cfg)
		}
		value = gitrange.Prefix + value
	}
	req := workflowmod.WorkflowRunRequest{Name: r.Workflow, Bindings: map[string]string{r.Hole: value},
		Dir: runDir(cfg, r, s), Origin: o}
	// value claim: the envelope's bytes as the registry it came from holds them, in the run's folder, so the
	// hole stages them into its slot and the step's record names them by hash as any input (SPEC §12.7). The
	// step may not read that registry (a federated source); the file is all it needs to check the claim.
	if r.Value == "claim" {
		if why := claimHoleProblem(cfg, r); why != "" {
			return nil, why, false
		}
		dst := filepath.Join(cfg.RepoRoot, filepath.FromSlash(value))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return nil, "not staged: " + err.Error(), false
		}
		if err := os.WriteFile(dst, s.envelope, 0o644); err != nil {
			return nil, "not staged: " + err.Error(), false
		}
	}
	id, err := workflowmod.QueueRun(ctx, l.c, req)
	if err != nil {
		return nil, "not queued: " + err.Error(), false
	}
	// Two listeners that both queued it: the oldest run of this origin goes on (ADR-026 section 5).
	if first := firstRun(journal, o); first != nil && first.ID != id {
		_ = workflowmod.EndRun(context.Background(), l.c, id, jobs.Cancelled, "run "+first.ID+" runs it")
		return nil, "run " + first.ID + " runs it", false
	}
	req.RunID = id
	ran = &Ran{Rule: r.ID, Claim: s.id, Workflow: r.Workflow, Hole: r.Hole, Value: value, RunID: id, Dir: req.Dir, State: "succeeded"}
	var res *workflowmod.WorkflowRunResult
	err = refused
	if err == nil {
		res, err = runWorkflow(ctx, l.c, req)
	}
	if err != nil {
		ran.State, ran.Error = "failed", err.Error()
		state := jobs.Failed
		if ctx.Err() != nil {
			state = jobs.Cancelled
		}
		_ = workflowmod.EndRun(context.Background(), l.c, id, state, err.Error())
	}
	// A run that succeeded says the result its workflow declares, about the claim (ADR-026 A2).
	if ran.State == "succeeded" {
		ran.Result, ran.ResultError = l.sayResult(ctx, cfg, r.Workflow, s.id, res)
	}
	// The signed link from the run's last step to the rule and the claim (ADR-026 section 4).
	if last := l.lastStep(context.Background(), res, id); last != "" {
		fields := map[string]string{"rule": r.ID, "claim": s.id, "workflow": r.Workflow, "state": ran.State}
		if ran.Result != "" && w.ranResult {
			fields["result"] = ran.Result
		}
		if ran.ResultError != "" && w.ranResultNote {
			fields["result-note"] = ran.ResultError
		}
		said, serr := l.c.Say(ctx, cockpit.SayRequest{Subject: last, Template: RanTemplate, Fields: fields, As: l.As})
		if serr != nil {
			ran.LinkError = serr.Error()
		} else {
			ran.Linked = said.ClaimID
		}
	}
	return ran, "", false
}

// sayResult says the result a workflow declares after a run of it that succeeded: one claim of the
// declared template, about the claim that started the run, with the fields of the last step's declared
// output, through Say like any claim (ADR-026 A2). It answers the claim's id, or why there is none; a
// workflow that declares no result answers neither.
func (l *Listener) sayResult(ctx context.Context, cfg *config.Config, workflow, claim string, res *workflowmod.WorkflowRunResult) (string, string) {
	decl, err := workflowmod.ResultOf(cfg, workflow)
	switch {
	case err != nil:
		return "", "no result: " + err.Error()
	case decl == nil:
		return "", ""
	case res == nil || len(res.Steps) == 0:
		return "", "no result: the run recorded no step"
	}
	file, hash, err := decl.ResultFile(res.Steps[len(res.Steps)-1])
	if err != nil {
		return "", "no result: " + err.Error()
	}
	body, err := os.ReadFile(filepath.Join(cfg.RepoRoot, filepath.FromSlash(file)))
	if err != nil {
		return "", "no result: " + err.Error()
	}
	// The fields are the bytes the step recorded, not what the folder holds by now.
	if got := core.HashBytes(body); got != hash {
		return "", fmt.Sprintf("no result: %s is no longer the output its step recorded (%s, recorded %s)", file, got, hash)
	}
	var obj map[string]any
	if err := json.Unmarshal(body, &obj); err != nil || obj == nil {
		return "", fmt.Sprintf("no result: %s is not one JSON object of field values", file)
	}
	fields := map[string]string{}
	for k := range obj {
		if v, ok := fieldString(obj, k); ok {
			fields[k] = v
		}
	}
	said, err := l.c.Say(ctx, cockpit.SayRequest{Subject: claim, Template: decl.Template, Fields: fields, As: l.As})
	if err != nil {
		return "", "no result: say " + decl.Template + ": " + err.Error()
	}
	return said.ClaimID, ""
}

// call runs a rule's action for a claim (ADR-026 A1.3): one journal line of kind action with the rule's
// origin, the action's answer, and one listen-ran about the claim.
func (l *Listener) call(ctx context.Context, cfg *config.Config, r Rule, s said, value string, o json.RawMessage, refused error) (*Ran, string, bool) {
	journal := jobs.Dir(cfg.LocalDir)
	id := jobs.NewID()
	if err := jobs.Append(journal, workflowmod.JobsWriter, jobs.Line{ID: id, Kind: jobs.KindAction, Origin: o, State: jobs.Running}); err != nil {
		return nil, "not queued: " + err.Error(), false
	}
	if first := firstRun(journal, o); first != nil && first.ID != id {
		_ = jobs.Append(journal, workflowmod.JobsWriter, jobs.Line{ID: id, Kind: jobs.KindAction, State: jobs.Cancelled, Error: "run " + first.ID + " runs it"})
		return nil, "run " + first.ID + " runs it", false
	}
	ran := &Ran{Rule: r.ID, Claim: s.id, Action: r.Action, Hole: r.Hole, Value: value, RunID: id, State: "succeeded"}
	act, _, ok := module.LookupAction(r.Action)
	var res module.ActionResult
	err := refused // a value that did not resolve (range:@remote..@head): the call ends failed, saying why
	switch {
	case err != nil:
	case !ok:
		err = fmt.Errorf("no linked module brings the action %q", r.Action)
	default:
		res, err = act.Run(ctx, l.c.Dir(), module.ActionInput{Rule: r.ID, Claim: s.id, Hole: r.Hole, Value: value, Template: s.template, Fields: maps.Clone(s.fields)})
	}
	end := jobs.Line{ID: id, Kind: jobs.KindAction, State: jobs.Succeeded}
	switch {
	case err != nil:
		ran.State, ran.Error = "failed", err.Error()
		end.State, end.Error = jobs.Failed, err.Error()
	case res.State == module.ActionQueued:
		ran.State = "queued"
	case res.State != module.ActionDone:
		ran.State, ran.Error = "failed", fmt.Sprintf("the action answered %q, neither done nor queued", res.State)
		end.State, end.Error = jobs.Failed, ran.Error
	}
	ran.Joined, ran.Detail = res.Joined, res.Detail
	if b, merr := json.Marshal(res); merr == nil && err == nil {
		end.Result = b
	}
	_ = jobs.Append(journal, workflowmod.JobsWriter, end)
	// The link is about the claim: an action records no step (A1.3).
	fields := map[string]string{"rule": r.ID, "claim": s.id, "action": r.Action, "state": ran.State}
	if res.Joined != "" {
		fields["joined"] = res.Joined
	}
	said, serr := l.c.Say(ctx, cockpit.SayRequest{Subject: s.id, Template: RanTemplate, Fields: fields, As: l.As})
	if serr != nil {
		ran.LinkError = serr.Error()
	} else {
		ran.Linked = said.ClaimID
	}
	return ran, "", false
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

// DefaultPullEvery is how often a listener pulls its pullable sources when ListenRequest.PullEvery is 0.
const DefaultPullEvery = 30 * time.Second

// afterOnlyNote is the note of a pass without listen.rules that only drives the work registered with AfterPass.
const afterOnlyNote = "listen.rules names no scope: no rules are read; the passes only do the work modules registered after a pass"

// pullSources is the listener's pull; a test counts it.
var pullSources = func(ctx context.Context, c *cockpit.Cockpit) ([]cockpit.Synced, error) {
	return c.PullSources(cockpit.PulledBy(ctx, cockpit.PulledByListen), "")
}

// ListenRequest is where a listener starts and how often it looks.
type ListenRequest struct {
	// Since is a cursor an earlier pass printed; "" starts at the feed's beginning (MH 03.12.): every claim
	// there is matched, and the jobs journal makes a claim that ran before run nothing. SinceNow starts at the
	// feed's end as the first pull leaves it: a listener on a machine whose journal is new (a second machine's
	// lanes, MH 23.12.) matches only what comes after, also for a rule that appears later.
	Since    string
	Interval time.Duration // 0: 2 s
	// PullEvery is how often the listener pulls the federation sources that can be pulled (git, ADR-027)
	// before a pass: always before its first pass, then before a pass once PullEvery has gone by since the
	// last pull. 0 is the default, 30 s; a negative value never pulls. A source read in place (dir) needs
	// no pull (SPEC §12.7).
	PullEvery time.Duration
	Once      bool // one pass (after one pull), then return
	// As signs the listener's own claims (listen-ran, a workflow's result) with this key of
	// identity.keyring, as say --as does; refused before the first pass when it cannot sign as it.
	As string
}

// SinceNow is the Since that starts a listener at the feed's end, after its first pull (`listen run --since now`).
const SinceNow = "now"

// feedEnd is the cursor at the feed's end: the feed read from its beginning, page by page, matching nothing.
func feedEnd(ctx context.Context, c *cockpit.Cockpit) (string, error) {
	cursor := ""
	for {
		res, err := c.Ask(ctx, cockpit.AskRequest{Query: "feed", Cursor: cursor, Limit: feedLimit})
		if err != nil {
			return "", err
		}
		cursor = res.Feed.Cursor
		if !res.Feed.More {
			return cursor, nil
		}
	}
}

// pullClock is the time the listener's pull schedule reads; a test gives it a clock that moves per pass, so the
// schedule is checked without depending on how fast a runner makes passes (cockpit-runtime bea04f42).
var pullClock = time.Now

// PullTimeout bounds one pull of the listener, well below the default PullEvery: a remote that stalls (a
// hanging connection) fails that pull, and the pass reads what is there, instead of stopping every pass while
// the sources' lock is held (kton-review F1 on #447). The listener's git never prompts (source.NonInteractive).
var PullTimeout = 20 * time.Second

// Listen makes passes until ctx ends (or one, with Once), handing each to report: its result, or the error
// that made it fail, after which the next pass starts from the same cursor. After each pass it calls the work
// registered with AfterPass that is due. It refuses listen.off without listen.rules unless such work is
// registered; then its passes only do that work.
func Listen(ctx context.Context, c *cockpit.Cockpit, in ListenRequest, report func(*PassResult, error)) error {
	cfg, err := c.Config(ctx)
	if err != nil {
		return err
	}
	after := afterPasses.start()
	_, off := ruleScopes(cfg)
	if off != nil && len(after) == 0 {
		return off
	}
	// Without listen.rules but with work registered after a pass, the listener only drives that work: each pass
	// reads nothing, pulls nothing and runs nothing (rules 0), and the configuration is not looked at again.
	afterOnly := off != nil
	if in.As != "" {
		if err := cockpit.UnlockIdentity(cfg, in.As); err != nil {
			return err
		}
	}
	cursor := in.Since
	now := cursor == SinceNow // resolved after the first pull, so what that pull brings is history too
	if now {
		cursor = ""
	}
	if cursor != "" {
		if err := c.CheckEventsCursor(ctx, cursor); err != nil {
			return err
		}
	}
	interval := in.Interval
	if interval <= 0 {
		interval = 2 * time.Second
	}
	pullEvery := in.PullEvery
	if pullEvery == 0 {
		pullEvery = DefaultPullEvery
	}
	l := New(c, cursor)
	l.As = in.As
	var lastPull time.Time
	for {
		var pulled []cockpit.Synced
		var pullErr error
		if !afterOnly && pullEvery > 0 && (lastPull.IsZero() || pullClock().Sub(lastPull) >= pullEvery) {
			// Before the pass, not inside it: the pull holds the sources' cache alone, the pass's reads share it.
			pctx, cancel := context.WithTimeout(source.NonInteractive(ctx), PullTimeout)
			pulled, pullErr = pullSources(pctx, c)
			if pullErr != nil && errors.Is(pctx.Err(), context.DeadlineExceeded) {
				pullErr = fmt.Errorf("the pull timed out after %s: %w", PullTimeout, pullErr)
			}
			cancel()
			lastPull = pullClock()
		}
		var res *PassResult
		err = nil
		if now && !afterOnly && pullErr != nil {
			// the feed's end before a pull that worked would put what that pull brings after the start: wait for one
			// (kton-review F1 on #985)
			err, lastPull = errors.New("--since now starts after a pull that works: the next pass pulls again"), time.Time{}
		} else if now && !afterOnly {
			// the start is the feed's end: a rule read later reads from here again, not from the beginning
			if end, ferr := feedEnd(ctx, c); ferr != nil {
				err = fmt.Errorf("could not read the feed's end, where --since now starts: %w", ferr)
			} else {
				cursor, l.from, now = end, end, false
			}
		}
		switch {
		case err != nil: // the feed's end could not be read: this pass fails, the next tries again
		case afterOnly:
			res, err = &PassResult{Cursor: cursor, Ran: []Ran{}, Skipped: []Skipped{}, Note: afterOnlyNote}, nil
		default:
			res, err = l.Pass(ctx, cursor)
		}
		if err == nil {
			cursor = res.Cursor
			for _, s := range pulled {
				if s.Moved() {
					res.Pulled = append(res.Pulled, s)
				}
			}
			if pullErr != nil {
				res.PullError = pullErr.Error()
			}
		} else if pullErr != nil {
			err = fmt.Errorf("%w (the pull before the pass failed too: %v)", err, pullErr)
		}
		// After the pass, also one that failed: the work registered does not depend on the feed.
		if runs := runAfterPass(ctx, after); err == nil {
			res.AfterPass = runs
		} else if s := afterPassError(runs); s != "" {
			err = fmt.Errorf("%w (after the pass: %s)", err, s)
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
