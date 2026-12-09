package workflowmod

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/gitmick/ktonpkg"
	"github.com/gitmick/ktonpkg/scope"
	"kton.dev/plankton/core"
	pregistry "kton.dev/plankton/registry"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/jobs"
	"github.com/kton-protocol/kton-cockpit/internal/keyload"
	"github.com/kton-protocol/kton-cockpit/internal/packages"
	"github.com/kton-protocol/kton-cockpit/internal/verify"
)

// Workflows: from runs that already happened to a package, and from an installed package to runs.
//
//	propose  what the runs behind some results offer: steps, files that could be holes, places on a
//	         command line that could be parameters (ktonpkg.Propose, nothing decided)
//	extract  the chosen potential as a package in the scope format, with the runs of the reference
//	         run as its reference runs, sealed
//	list     the installed workflows (SPARQL query "workflows" from the allowed vocabulary)
//	show     one installed workflow: steps, holes, parameters, reference
//	run      perform it: bind, stage, publish step by step; --check runs it with its test data and
//	         says whether this repository reproduces the reference

// ---- propose ---------------------------------------------------------------------------------------

// WorkflowPropose is ask {query: "ray"} under its own name.
// cut leaves executions out of the ray (AskRequest.Cut).
func WorkflowPropose(ctx context.Context, c *cockpit.Cockpit, refs []string, cut ...string) (*cockpit.AskResult, error) {
	return c.Ask(ctx, cockpit.AskRequest{Query: "ray", Refs: refs, Cut: cut})
}

// ---- extract ---------------------------------------------------------------------------------------

// WorkflowExtractRequest is what extract needs: the results, and what was chosen from the proposal.
type WorkflowExtractRequest struct {
	Refs   []string       `json:"refs"`
	Choice ktonpkg.Choice `json:"choice"`
	// Cut leaves executions out of the ray, as propose's cut does: extract must cut what propose cut.
	Cut []string `json:"cut,omitempty"`
	// Proposal is the fingerprint propose printed. Numbered picks require it, and a proposal that differs
	// (another cut, another registry state) is refused, so a number never binds another candidate.
	Proposal string `json:"proposal,omitempty"`
	// Picks choose holes and parameters by the numbers propose printed; they add to Choice.
	Picks []Pick `json:"picks,omitempty"`
	// Label is the revision; "1" when empty.
	Label string `json:"label,omitempty"`
}

// WorkflowExtractResult reports the package written.
type WorkflowExtractResult struct {
	Dir        string   `json:"dir"`
	Package    string   `json:"package"`
	Revision   string   `json:"revision"`
	Ray        string   `json:"ray"`
	Seal       string   `json:"seal"`
	References []string `json:"references"` // the reference runs packed with it
	Holes      []string `json:"holes,omitempty"`
	Params     []string `json:"params,omitempty"`
	Persisted  string   `json:"persistedRevision,omitempty"` // the revision the package was persisted at
}

// WorkflowExtract writes the chosen potential as a package in the scope format under
// packages/<name>/: the ray as potentials, the test data from the reference run, and the reference
// run's executions as reference runs — the outputs a user re-runs the workflow against.
func WorkflowExtract(ctx context.Context, c *cockpit.Cockpit, in WorkflowExtractRequest) (*WorkflowExtractResult, error) {
	cfg, err := c.Config(ctx)
	if err != nil {
		return nil, err
	}
	if in.Choice.Name == "" {
		return nil, cockpit.Refuse("argument", "", "a workflow needs a name")
	}
	label := in.Label
	if label == "" {
		label = "1"
	}
	rel := path.Join(packages.Dir, in.Choice.Name)
	abs := filepath.Join(cfg.RepoRoot, filepath.FromSlash(rel))
	if _, err := os.Stat(abs); err == nil {
		return nil, cockpit.Refuse("workflow.exists", "", "%s already exists — a package is written new; a further revision is a separate step", rel)
	}

	r := binaries.New(cfg)
	if err := cockpit.UnlockKeys(r, cfg.NektonKey); err != nil {
		return nil, err
	}
	execs, where, _, err := rayExecutions(ctx, cfg, r, in.Refs, &cockpit.AskFilter{}, in.Cut)
	if err != nil {
		return nil, err
	}
	prop, err := ktonpkg.Propose(execs)
	if err != nil {
		return nil, cockpit.Refuse("ray.propose", "SPEC §9.7", "%v", err)
	}
	// The reference may be named by a run of the proposal, or — what a person knows — by one of
	// the results given: the run that ended in it.
	run := ""
	refHash := in.Choice.Reference
	if !strings.HasPrefix(refHash, "sha256:") {
		if h, _, herr := cockpit.HashLocalFile(ctx, cfg, r, refHash); herr == nil {
			refHash = h
		}
	}
	for _, ru := range prop.Runs {
		if ru.ID == in.Choice.Reference {
			run = ru.ID
		}
		for _, e := range ru.Endpoints {
			if e == refHash {
				run = ru.ID
			}
		}
	}
	if run == "" {
		return nil, cockpit.Refuse("ray.choice", "SPEC §7.6",
			"the reference %q is neither a run of the proposal nor one of the results given", in.Choice.Reference)
	}
	in.Choice.Reference = run
	if err := picksMatchProposal(prop, in.Picks, in.Proposal); err != nil {
		return nil, err
	}
	if err := resolvePicks(prop, in.Picks, &in.Choice); err != nil {
		return nil, cockpit.Refuse("ray.choice", "SPEC §7.6", "%v", err)
	}
	fetch := func(hash string) ([]byte, error) {
		p, ok := where[hash]
		if !ok {
			return nil, fmt.Errorf("no file with this hash among the selected records")
		}
		return cockpit.ReadRecorded(cfg.RepoRoot, p, hash)
	}
	tmp, err := os.MkdirTemp("", "workflow-extract-")
	if err != nil {
		return nil, cockpit.Refuse("io", "", "%v", err)
	}
	defer os.RemoveAll(tmp)
	b, err := ktonpkg.Extract(prop, execs, in.Choice, fetch, filepath.Join(tmp, "bundle"))
	if err != nil {
		return nil, cockpit.Refuse("ray.choice", "SPEC §7.6", "%v", err)
	}

	key, err := keyload.Load(cfg.NektonKey)
	if err != nil {
		return nil, cockpit.Refuse("identity", "", "%v", err)
	}
	pkg, rev, err := scope.FromBundle(b, abs, label, key, scope.Options{OnlyMeasured: true})
	if err != nil {
		_ = os.RemoveAll(abs)
		return nil, cockpit.Refuse("workflow.package", "", "%v", err)
	}

	// The reference run, step by step, as reference runs of the package: its executions ARE the
	// evidence of what the workflow produces on its test data.
	reg, err := pregistry.Open(cfg.PlanktonDir)
	if err != nil {
		return nil, cockpit.Refuse("kernel", "", "%v", err)
	}
	pubHex, err := os.ReadFile(strings.TrimSuffix(cfg.PlanktonKey, ".key") + ".pub")
	var pub ed25519.PublicKey
	if err == nil {
		pub, err = core.ParsePublicKeyHex(strings.TrimSpace(string(pubHex)))
	}
	if err != nil {
		return nil, cockpit.Refuse("identity", "", "%v", err)
	}
	out := &WorkflowExtractResult{Dir: rel, Package: pkg.ID, Revision: rev.ID}
	for _, st := range prop.Steps {
		id, ok := st.Executions[run]
		if !ok {
			continue
		}
		env, ok := reg.Envelope(id)
		if !ok {
			return nil, cockpit.Refuse("kernel", "", "the execution %s of step %s is not in this registry", id, st.ID)
		}
		f, _ := reg.Foton(id)
		bytesOf := map[string][]byte{}
		for _, o := range f.Outputs {
			body, err := cockpit.ReadRecorded(cfg.RepoRoot, o.Path, o.Hash)
			if err != nil {
				return nil, cockpit.Refuse("io", "", "the output %s of step %s: %v", o.Path, st.ID, err)
			}
			bytesOf[o.Path] = body
		}
		if _, err := rev.AddRun(env, pub, scope.RunReference, map[string]any{"step": st.ID}, bytesOf); err != nil {
			_ = os.RemoveAll(abs)
			return nil, cockpit.Refuse("workflow.package", "", "step %s: %v", st.ID, err)
		}
		out.References = append(out.References, id)
	}
	if out.Ray, err = rev.RayID(); err != nil {
		return nil, cockpit.Refuse("workflow.package", "", "%v", err)
	}
	if out.Seal, err = rev.Seal(); err != nil {
		return nil, cockpit.Refuse("workflow.package", "", "%v", err)
	}
	if _, err := rev.WriteView(); err != nil {
		return nil, cockpit.Refuse("workflow.package", "", "%v", err)
	}
	if probs := pkg.Verify(); len(probs) > 0 {
		return nil, cockpit.Refuse("workflow.package", "", "the package fails its own check: %s", probs[0])
	}
	for _, h := range in.Choice.Holes {
		out.Holes = append(out.Holes, h.Name)
	}
	for _, p := range in.Choice.Params {
		out.Params = append(out.Params, p.Name)
	}
	revn, err := cockpit.Persist(ctx, cfg, []string{rel}, "workflow: "+in.Choice.Name)
	if err != nil {
		// Nothing is committed yet (the package's own seal is inside the folder): the folder goes, so
		// the same extract can be tried again (kton-review R1 on #158).
		_ = os.RemoveAll(abs)
		return nil, cockpit.Refuse(cockpit.StoreCode(err), "", "committing the package failed, and it was not kept: %v", err)
	}
	out.Persisted = revn.ID
	return out, nil
}

// ---- list ------------------------------------------------------------------------------------------

// WorkflowListResult is the installed workflows, as the vocabulary's query "workflows" finds them.
type WorkflowListResult struct {
	Query     string              `json:"query"` // where the query came from
	Workflows []map[string]string `json:"workflows"`
	// Index says the answer was read through the index daemon, and how (ADR-012).
	Index string `json:"index,omitempty"`
}

// WorkflowList runs the vocabulary's "workflows" query over this repository's records.
func WorkflowList(ctx context.Context, c *cockpit.Cockpit) (*WorkflowListResult, error) {
	cfg, err := c.Config(ctx)
	if err != nil {
		return nil, err
	}
	ix, err := cockpit.LinkedIndex("workflow list")
	if err != nil {
		return nil, err
	}
	res, err := ix.Sparql(ctx, cfg, cockpit.AskRequest{Query: "sparql", Name: "workflows", Dataset: "nanopub", Limit: cockpit.FeedMaxLimit})
	if err != nil {
		return nil, err
	}
	var rows []map[string]string
	for _, row := range res.Sparql.Rows {
		for k, v := range row {
			row[k] = strings.Replace(v, "https://kton.dev/o/", "sha256:", 1) // a content node as the id it is
		}
		rows = append(rows, row)
	}
	return &WorkflowListResult{Query: res.Sparql.From, Workflows: rows, Index: strings.TrimPrefix(res.Sparql.Via, "a container for this query")}, nil
}

// ---- show ------------------------------------------------------------------------------------------

// WorkflowShowResult is one installed workflow, as a person choosing it needs to see it.
type WorkflowShowResult struct {
	Name       string              `json:"name"`
	Label      string              `json:"label"`
	Dir        string              `json:"dir"`
	Package    string              `json:"package"`
	Ray        string              `json:"ray"`
	Seal       string              `json:"seal"`
	Steps      []WorkflowStep      `json:"steps"`
	Holes      []ktonpkg.Hole      `json:"holes"`
	References map[string][]string `json:"references"` // step -> reference output files
	// Result is the result the workflow declares, a listener says it after a run (ADR-026 A2).
	Result *Result `json:"result,omitempty"`
}

// WorkflowStep is a step as shown.
type WorkflowStep struct {
	ID        string   `json:"id"`
	Label     string   `json:"label,omitempty"`
	Rationale string   `json:"rationale,omitempty"`
	Command   string   `json:"command"`
	Inputs    []string `json:"inputs"`
}

// WorkflowShow describes an installed workflow.
func WorkflowShow(ctx context.Context, c *cockpit.Cockpit, name string) (*WorkflowShowResult, error) {
	cfg, err := c.Config(ctx)
	if err != nil {
		return nil, err
	}
	in, b, err := installedWorkflow(cfg, name)
	if err != nil {
		return nil, err
	}
	out := &WorkflowShowResult{Name: in.Package.Name, Label: in.Revision.Label, Dir: in.Dir, Package: in.Package.ID,
		Seal: in.Seal.ID, Holes: b.Ray.Holes, References: map[string][]string{}}
	out.Ray, _ = in.Revision.RayID()
	if out.Result, err = ResultOf(cfg, name); err != nil {
		return nil, err
	}
	order, _ := b.Ray.Order()
	for _, id := range order {
		s := b.Ray.Step(id)
		ws := WorkflowStep{ID: id, Label: s.Label, Rationale: s.Rationale,
			Command: ktonpkg.CommandLine(s, nil)}
		for _, i := range s.Inputs {
			from := i.From
			if i.Pinned() {
				from = "fixed"
			}
			ws.Inputs = append(ws.Inputs, i.Slot+" ← "+from)
		}
		out.Steps = append(out.Steps, ws)
	}
	refs, _ := b.List(ktonpkg.ReferenceDir)
	for _, f := range refs {
		base := path.Base(f)
		for _, id := range order {
			if strings.HasPrefix(base, id+"-") {
				out.References[id] = append(out.References[id], strings.TrimPrefix(base, id+"-"))
			}
		}
	}
	return out, nil
}

// ---- run -------------------------------------------------------------------------------------------

// WorkflowRunRequest performs an installed workflow.
type WorkflowRunRequest struct {
	Name     string            `json:"name"`
	Bindings map[string]string `json:"bindings,omitempty"`
	// Check runs the workflow on its test data and says, per step, whether this repository
	// reproduces the package's reference run (`reproduces`, in the installation's scope).
	Check bool `json:"check,omitempty"`
	// Dir is the working directory, repo-relative; work/<name> by default.
	Dir string `json:"dir,omitempty"`
	// Origin says where the run was started from, for a job monitor: one JSON object of at most 4 KiB,
	// opaque to the cockpit (a frontend's {kind: act, package, composition, part, act, identity}).
	Origin json.RawMessage `json:"origin,omitempty"`
	// RunID is the id a run was queued under (serve's workflow/run); empty makes one.
	RunID string `json:"runId,omitempty"`
}

// WorkflowRunResult reports a run, step by step.
type WorkflowRunResult struct {
	// RunID names the run in the checkout's jobs journal (run/status).
	RunID string `json:"runId"`
	Name  string `json:"name"`
	Dir   string `json:"dir"`
	// InReferenceDir means a check ran where the reference ran — paths are part of a record's
	// identity, so only there is the same work the same record.
	InReferenceDir bool              `json:"inReferenceDir,omitempty"`
	Bindings       map[string]string `json:"bindings"`
	Steps          []WorkflowRunStep `json:"steps"`
}

// WorkflowRunStep is one step of a run.
type WorkflowRunStep struct {
	ID       string            `json:"id"`
	Cmd      string            `json:"cmd"`
	FotonID  string            `json:"fotonId"`
	Outputs  map[string]string `json:"outputs"`
	CoSigned bool              `json:"coSigned,omitempty"`
	// With check: the reference run of this step, whether this run is the same record, and the
	// reproduction level the cockpit computed.
	Reference  string `json:"reference,omitempty"`
	SameRecord bool   `json:"sameRecord,omitempty"`
	Level      string `json:"level,omitempty"`
	ClaimID    string `json:"claimId,omitempty"`
	// Conditions are the step's recorded protocol.conditions (kton SPEC §6.2), as the registry holds
	// them: the package's literal conditions of this step; empty for a step that declares none.
	Conditions []core.Condition `json:"conditions,omitempty"`
}

// StepConditions is what a run of the step records as its foton's protocol.conditions: the package's
// literal conditions of the step (ktonpkg Step.Conditions), copied and put in the kernel's canonical
// order (core.SortConditions). A run takes no conditions of its own, so these are all a step records;
// nil for a step that declares none (an empty list is no conditions).
func StepConditions(s *ktonpkg.Step) []core.Condition {
	if s == nil || len(s.Conditions) == 0 {
		return nil
	}
	out := append([]core.Condition(nil), s.Conditions...)
	core.SortConditions(out)
	return out
}

// WorkflowRun binds, stages and publishes the workflow's steps in order.
func WorkflowRun(ctx context.Context, c *cockpit.Cockpit, in WorkflowRunRequest) (res *WorkflowRunResult, err error) {
	cfg, err := c.Config(ctx)
	if err != nil {
		return nil, err
	}
	if err := checkOrigin(in.Origin); err != nil {
		return nil, err
	}
	// The signing keys first: a locked one (no passphrase, or a wrong one) refuses the run here, before
	// the package's view, the jobs journal or a staged file records that it began (ADR-021 section 4).
	signing := []string{cfg.PlanktonKey}
	if in.Check {
		signing = append(signing, cfg.NektonKey)
	}
	if err := cockpit.UnlockKeys(binaries.New(cfg), signing...); err != nil {
		return nil, err
	}
	inst, b, err := installedWorkflow(cfg, in.Name)
	if err != nil {
		return nil, err
	}
	if in.Check && len(in.Bindings) > 0 {
		return nil, cockpit.Refuse("argument", "", "check runs the workflow on its own test data; bindings would make it a different run")
	}
	refs := map[string]string{}
	if in.Check {
		if refs, err = referenceRuns(inst.Revision); err != nil {
			return nil, cockpit.Refuse("workflow.package", "", "%v", err)
		}
	}
	work := in.Dir
	if work == "" && in.Check {
		// A check runs where the reference ran: paths are part of a record's identity, so only
		// there is the same work the same record, and this repository's run co-signs the
		// reference instead of standing next to it.
		work = referenceDir(cfg, refs)
	}
	if work == "" {
		work = path.Join("work", inst.Package.Name)
	}
	// Test data binds only a check. A run that is not a check and leaves a required hole open
	// does not start (URS-6): silently running on the package's test data would produce a result
	// that looks like the user's and is not.
	// A hole the package marks optional takes its default (a template, say) when nobody binds it;
	// only required holes must be named, so a run never stands on the test data unasked (URS-6).
	bindings := ktonpkg.Bindings{}
	for k, v := range in.Bindings {
		bindings[k] = v
	}
	if !in.Check {
		for _, h := range b.Ray.Holes {
			if !h.Required && bindings[h.Name] == "" && h.Default != "" {
				bindings[h.Name] = h.Default
			}
		}
	}
	// A folder hole bound to range:<since>..<C> (or range:@remote..@head, resolved here) is bound to the folder its
	// range is written into (ADR-030).
	ranges, err := rangeBindings(ctx, cfg, b, work, bindings)
	if err != nil {
		return nil, err
	}
	plan, err := b.Plan(work, bindings, ktonpkg.PlanOptions{NoDefaults: !in.Check})
	if err != nil {
		if m, ok := err.(*ktonpkg.MissingError); ok {
			return nil, cockpit.Refuse("workflow.unbound", "", "required holes not bound: %s — bind them with --bind NAME=VALUE, "+
				"or run --check to run on the package's test data", strings.Join(m.Holes, ", "))
		}
		return nil, cockpit.Refuse("workflow.plan", "", "%v", err)
	}
	out := &WorkflowRunResult{Name: inst.Package.Name, Dir: work, Bindings: plan.Bindings,
		InReferenceDir: in.Check && in.Dir == "" && work == referenceDir(cfg, refs)}
	// A step that names its image runs there or not at all: the cockpit runs every step in the
	// image its configuration pins, so a different one is refused rather than substituted.
	for _, st := range plan.Steps {
		if st.Image != "" && cfg.Raw.Execution.NeedsNoImage() {
			return nil, cockpit.Refuse("workflow.image", "SPEC §7.5", "step %s runs in %s, and this repository runs steps with execution.executor %q, "+
				"in no image — a step that names its image runs there or not at all", st.ID, st.Image, cfg.Raw.Execution.Executor)
		}
		if st.Image != "" && "oci://"+strings.TrimPrefix(st.Image, "oci://") != cfg.Raw.Execution.Image {
			return nil, cockpit.Refuse("workflow.image", "SPEC §7.5", "step %s runs in %s, and this repository runs steps in %q — "+
				"set execution.image to that image to run it", st.ID, st.Image, cfg.Raw.Execution.Image)
		}
	}
	// The ranges last, since writing them asks git most: refused here, nothing is staged and nothing journaled.
	if err := writeRanges(ctx, cfg, ranges); err != nil {
		return nil, err
	}
	if len(ranges) > 0 {
		out.Bindings = maps.Clone(plan.Bindings)
		for _, r := range ranges {
			out.Bindings[r.hole] = r.given // the range as given (range:@remote..@head as resolved); the step's record names its files
		}
	}
	// A range's folder is the run's own, used only while it runs: gone however the run ends (ADR-030).
	defer removeRanges(cfg, ranges)
	// From here the run runs: it is in the jobs journal, and its end is recorded however it ends.
	out.RunID = in.RunID
	if out.RunID == "" {
		out.RunID = jobs.NewID()
	}
	journal := jobs.Dir(cfg.LocalDir)
	ray := &jobs.Ray{Package: inst.Package.Name, Revision: inst.Revision.Label}
	if err := jobs.Append(journal, JobsWriter, jobs.Line{ID: out.RunID, Kind: jobs.KindWorkflow, Ray: ray, Origin: in.Origin, State: jobs.Running}); err != nil {
		return nil, cockpit.Refuse("io", "", "the jobs journal: %v", err)
	}
	defer func() {
		end := jobs.Line{ID: out.RunID, Kind: jobs.KindWorkflow, State: jobs.Succeeded}
		for _, s := range out.Steps {
			end.Steps = append(end.Steps, s.FotonID)
		}
		switch {
		case err != nil && ctx.Err() != nil:
			end.State, end.Error = jobs.Cancelled, err.Error()
		case err != nil:
			end.State, end.Error = jobs.Failed, err.Error()
		}
		_ = jobs.Append(journal, JobsWriter, end) // the run's own answer stands; a lost line leaves it running
	}()
	for _, st := range plan.Steps {
		// Here and not before the loop: a folder handed over from an earlier step exists only now.
		if err := expandDirSlots(cfg.RepoRoot, b.Ray.Step(st.ID), &st, plan.Bindings); err != nil {
			return nil, cockpit.Refuse("io", "", "step %s: %v", st.ID, err)
		}
		for _, sg := range st.Stage {
			if err := copyRepoFile(cfg.RepoRoot, sg.From, sg.To); err != nil {
				return nil, cockpit.Refuse("io", "", "step %s: %v", st.ID, err)
			}
		}
		// The step's own conditions (a VM it ran on, a session): literal in the package, recorded on
		// every run of it, so the record says it was conditional (kton SPEC §6.2). The files a range
		// staged are recorded by hash and not committed, and leave the work tree after the step: their
		// bytes follow from the range (ADR-030).
		regen, slots := rangeStaged(ranges, st.Stage)
		pub, err := c.Publish(ctx, cockpit.PublishRequest{Cmd: st.Cmd, Inputs: st.Inputs, Outputs: st.Outputs,
			Conditions: StepConditions(b.Ray.Step(st.ID)), Regenerable: regen})
		removeSlots(cfg, slots)
		if err != nil {
			return nil, fmt.Errorf("step %s: %w", st.ID, err)
		}
		rs := WorkflowRunStep{ID: st.ID, Cmd: st.Cmd, FotonID: pub.FotonID, Outputs: pub.OutputHashes, CoSigned: pub.CoSigned,
			Conditions: pub.Conditions}
		if in.Check {
			rs.Reference = refs[st.ID]
			rs.SameRecord = rs.Reference == pub.FotonID
			if rs.Reference != "" {
				lvl, claim, err := checkStep(ctx, c, cfg, inst, rs.Reference, pub)
				if err != nil {
					return nil, fmt.Errorf("step %s: %w", st.ID, err)
				}
				rs.Level, rs.ClaimID = lvl, claim
			}
		}
		out.Steps = append(out.Steps, rs)
	}
	return out, nil
}

// expandDirSlots turns each folder slot of a planned step into its files: every file in the folder
// is an input under the slot (slot/file, slot/sub/file), so a run records each one. Stage follows
// the order of the step's inputs. Only regular files are taken; a link in the folder is refused.
func expandDirSlots(root string, s *ktonpkg.Step, st *ktonpkg.PlanStep, bindings ktonpkg.Bindings) error {
	var stage []ktonpkg.Stage
	var inputs []string
	for i, sg := range st.Stage {
		if !ktonpkg.IsDirSlot(s.Inputs[i].Slot) {
			stage, inputs = append(stage, sg), append(inputs, sg.To)
			continue
		}
		// A folder slot holds what this run bound and nothing else: a run directory is reused, and
		// files of the last run's folder would pass for this one's.
		if err := os.RemoveAll(filepath.Join(root, filepath.FromSlash(sg.To))); err != nil {
			return err
		}
		// An optional folder left open: no files. Asked of the bindings, not of From: Plan takes an
		// empty binding for the hole's empty default and points From at the package itself.
		if h, ok := strings.CutPrefix(s.Inputs[i].From, ktonpkg.FromHole); ok && bindings[h] == "" {
			continue
		}
		dir := filepath.Join(root, filepath.FromSlash(sg.From))
		err := filepath.WalkDir(dir, func(p string, e fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if e.IsDir() {
				return nil
			}
			rel, err := filepath.Rel(dir, p)
			if err != nil {
				return err
			}
			if !e.Type().IsRegular() {
				return fmt.Errorf("%s in the folder bound to %s is not a regular file", rel, s.Inputs[i].Slot)
			}
			rel = filepath.ToSlash(rel)
			stage = append(stage, ktonpkg.Stage{From: path.Join(sg.From, rel), To: path.Join(sg.To, rel)})
			inputs = append(inputs, path.Join(sg.To, rel))
			return nil
		})
		if err != nil {
			return err
		}
	}
	sort.Strings(inputs)
	st.Stage, st.Inputs = stage, inputs
	return nil
}

// checkStep says `reproduces` about the reference run of a step: the cockpit computes the level
// itself by comparing outputs (SPEC §8.2), and the claim goes into the installation's scope.
func checkStep(ctx context.Context, c *cockpit.Cockpit, cfg *config.Config, inst *packages.Installed, ref string, pub *cockpit.PublishResult) (string, string, error) {
	reg, err := pregistry.Open(cfg.PlanktonDir)
	if err != nil {
		return "", "", err
	}
	f, ok := reg.Foton(ref)
	if !ok {
		return "", "", fmt.Errorf("the reference run %s is not in this registry — was the package installed?", ref)
	}
	for _, o := range f.Outputs {
		for p := range pub.OutputHashes {
			if path.Base(p) != path.Base(o.Path) {
				continue
			}
			res, err := c.Say(ctx, cockpit.SayRequest{Subject: ref, Template: "reproduces", SubjectOutputHash: o.Hash,
				ReproducedOutput: p, ReproducedFotonID: pub.FotonID,
				Scope: inst.Package.Name + "@" + inst.Revision.Label})
			if err != nil {
				return "", "", err
			}
			return res.Level, res.ClaimID, nil
		}
	}
	return "", "", fmt.Errorf("no output of this step matches the reference run's outputs")
}

// referenceDir is the working directory the reference run used: the parent of its step
// directories, read from an output path of a reference run (<dir>/<step>/<file>).
func referenceDir(cfg *config.Config, refs map[string]string) string {
	reg, err := pregistry.Open(cfg.PlanktonDir)
	if err != nil {
		return ""
	}
	for _, id := range refs {
		if f, ok := reg.Foton(id); ok && len(f.Outputs) > 0 {
			return path.Dir(path.Dir(f.Outputs[0].Path))
		}
	}
	return ""
}

// referenceRuns maps step -> reference run of a revision.
func referenceRuns(rev *scope.Revision) (map[string]string, error) {
	claims, err := rev.Claims()
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, c := range claims {
		if c.Predicate != scope.PartOf {
			continue
		}
		v, _ := c.Object["value"].(map[string]any)
		if v["role"] == scope.RoleRun && v["kind"] == scope.RunReference {
			if step, ok := v["step"].(string); ok {
				out[step] = c.Subject
			}
		}
	}
	return out, nil
}

// installedWorkflow finds an installed package and opens its readable view as a workflow bundle,
// with paths relative to the repository so a plan's staging reads from inside it.
func installedWorkflow(cfg *config.Config, name string) (*packages.Installed, *ktonpkg.Bundle, error) {
	if name == "" {
		return nil, nil, cockpit.Refuse("argument", "", "which workflow? `cockpit workflow list` shows the installed ones")
	}
	in, err := packages.Find(cfg.RepoRoot, name)
	if err != nil {
		return nil, nil, cockpit.Refuse("workflow.unknown", "", "%v", err)
	}
	// A verticle may carry a ray too (ktonpkg v0.3.0): its steps are the verticle's work, run the
	// same way. Whether it has one is checked below.
	if prof, _ := in.Revision.Profile(); prof != scope.ProfileWorkflow && prof != scope.ProfileVerticle {
		return nil, nil, cockpit.Refuse("workflow.unknown", "", "%s is a %s package, not a workflow", name, prof)
	}
	view := path.Join(in.Dir, scope.FilesDir, in.Revision.Label)
	if _, err := os.Stat(filepath.Join(cfg.RepoRoot, filepath.FromSlash(view), "kton")); err != nil {
		if _, err := in.Revision.WriteView(); err != nil {
			return nil, nil, cockpit.Refuse("workflow.package", "", "%v", err)
		}
	}
	b, err := ktonpkg.Open(filepath.Join(cfg.RepoRoot, filepath.FromSlash(view)))
	if err != nil {
		return nil, nil, cockpit.Refuse("workflow.package", "", "%v", err)
	}
	b.Dir = view
	if b.Ray == nil {
		return nil, nil, cockpit.Refuse("workflow.package", "", "%s carries no ray", name)
	}
	return in, b, nil
}

// HoleOf is the hole name of the installed workflow, for a configuration already read: a file hole has a
// slot (a folder when it ends in /), a parameter hole a param. A workflow not installed is refused
// workflow.unknown.
func HoleOf(cfg *config.Config, workflow, name string) (*ktonpkg.Hole, error) {
	_, b, err := installedWorkflow(cfg, workflow)
	if err != nil {
		return nil, err
	}
	h := b.Ray.Hole(name)
	if h == nil {
		return nil, cockpit.Refuse("workflow.plan", "", "the workflow %s has no hole %q", workflow, name)
	}
	return h, nil
}

func copyRepoFile(root, from, to string) error {
	src, err := os.Open(filepath.Join(root, filepath.FromSlash(from)))
	if err != nil {
		return err
	}
	defer src.Close()
	dst := filepath.Join(root, filepath.FromSlash(to))
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	w, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(w, src); err != nil {
		w.Close()
		return err
	}
	return w.Close()
}

// ---- trace -----------------------------------------------------------------------------------------

// TraceStep is one step behind a result, as a person reads it.
type TraceStep struct {
	Step    string   `json:"step"`
	Cmd     string   `json:"cmd"`
	FotonID string   `json:"fotonId"`
	Tiers   []string `json:"tiers"` // every trust tier whose key signed it — two for a co-signed record
	Inputs  []string `json:"inputs"`
	Outputs []string `json:"outputs"`
	// Reference names the installed workflow whose reference run this record is, if any.
	Reference string `json:"reference,omitempty"`
}

// WorkflowTraceResult is the lineage of a result, from the data to the result.
type WorkflowTraceResult struct {
	Ref   string      `json:"ref"`
	Steps []TraceStep `json:"steps"`
}

// WorkflowTrace walks back from a result through the records that verify against this repository's
// trust tiers (ask lineage's own path) and lists them in the order they ran, with step names, paths
// and — where a record is the reference run of an installed workflow — which one.
func WorkflowTrace(ctx context.Context, c *cockpit.Cockpit, ref string) (*WorkflowTraceResult, error) {
	cfg, err := c.Config(ctx)
	if err != nil {
		return nil, err
	}
	r := binaries.New(cfg)
	hash := ref
	if !strings.HasPrefix(ref, "sha256:") {
		h, _, herr := cockpit.HashLocalFile(ctx, cfg, r, ref)
		if herr != nil || h == "" {
			return nil, cockpit.Refuse("argument", "", "%s is neither a hash nor a file in this repo", ref)
		}
		hash = h
	}
	lin, err := cockpit.AskLineage(ctx, cfg, r, cockpit.AskRequest{Query: "lineage", Ref: hash}, &cockpit.AskFilter{})
	if err != nil {
		return nil, err
	}
	tier := map[string]string{}
	for _, rv := range lin.Records {
		tier[rv.ID] = rv.Tier
	}
	refOf := map[string]string{}
	if all, err := packages.List(cfg.RepoRoot); err == nil {
		for _, in := range all {
			if runs, err := referenceRuns(in.Revision); err == nil {
				for step, id := range runs {
					refOf[id] = fmt.Sprintf("%s@%s, step %s", in.Package.Name, in.Revision.Label, step)
				}
			}
		}
	}
	var steps []TraceStep
	var inHashes, outHashes [][]string
	for _, id := range lin.Included {
		rec, err := r.FotonByID(ctx, id)
		if err != nil {
			return nil, cockpit.Refuse("kernel", "", "%v", err)
		}
		ts := TraceStep{Cmd: rec.Cmd, FotonID: id, Tiers: []string{tier[id]}, Reference: refOf[id]}
		if all, err := verify.Tiers(ctx, r, cfg, id, verify.Foton); err == nil && len(all) > 0 {
			ts.Tiers = all
		}
		dir, rest := "", rec.Cmd
		if d, after, ok := strings.Cut(strings.TrimPrefix(rec.Cmd, "cd "), " && "); ok && strings.HasPrefix(rec.Cmd, "cd ") {
			dir, rest = d, after
		}
		ts.Step, ts.Cmd = path.Base(dir), rest
		var ih, oh []string
		for _, f := range rec.Inputs {
			ts.Inputs = append(ts.Inputs, f.Path)
			ih = append(ih, f.Hash)
		}
		for _, f := range rec.Outputs {
			ts.Outputs = append(ts.Outputs, f.Path)
			oh = append(oh, f.Hash)
		}
		steps = append(steps, ts)
		inHashes, outHashes = append(inHashes, ih), append(outHashes, oh)
	}
	return &WorkflowTraceResult{Ref: ref, Steps: inRunOrder(steps, inHashes, outHashes)}, nil
}

// inRunOrder orders steps so that each comes after the steps whose outputs it reads — by hash, since
// a step reads a copy of an upstream output under its own path; ties by step name, so the order is
// the same every time.
func inRunOrder(steps []TraceStep, ins, outs [][]string) []TraceStep {
	idx := make([]int, len(steps))
	for i := range idx {
		idx[i] = i
	}
	sort.SliceStable(idx, func(a, b int) bool { return steps[idx[a]].Step < steps[idx[b]].Step })
	producedBy := map[string]int{}
	for i, hs := range outs {
		for _, h := range hs {
			producedBy[h] = i
		}
	}
	done := map[int]bool{}
	var out []TraceStep
	for len(out) < len(steps) {
		progressed := false
		for _, i := range idx {
			if done[i] {
				continue
			}
			ready := true
			for _, h := range ins[i] {
				if p, ok := producedBy[h]; ok && p != i && !done[p] {
					ready = false
				}
			}
			if ready {
				done[i], progressed = true, true
				out = append(out, steps[i])
			}
		}
		if !progressed { // a lineage has no cycle; should one appear, keep the rest in name order
			for _, i := range idx {
				if !done[i] {
					done[i] = true
					out = append(out, steps[i])
				}
			}
		}
	}
	return out
}

// ---- numbered candidates ---------------------------------------------------------------------------

// Candidate is one numbered choice a proposal offers: a file that could become a hole, or a place
// on a command line that could become a parameter. propose prints the numbers, extract takes them
// (--hole NAME=N, --param NAME=N); both number from this one function over the same proposal,
// which is recomputed from the same results and so comes out the same.
type Candidate struct {
	N        int               `json:"n"`
	Kind     string            `json:"kind"` // "file" or "param"
	Step     string            `json:"step"`
	Slot     string            `json:"slot,omitempty"`
	Position int               `json:"position,omitempty"`
	Values   map[string]string `json:"values"` // run -> hash or value
}

// Candidates numbers what a proposal offers: files first (the command files excluded — code is not a
// hole), then parameters, each in the proposal's order.
func Candidates(p *ktonpkg.Proposal) []Candidate {
	var out []Candidate
	for _, f := range p.Files {
		if f.CommandFile {
			continue
		}
		out = append(out, Candidate{N: len(out) + 1, Kind: "file", Step: f.Step, Slot: f.Slot, Values: f.Hashes})
	}
	for _, pc := range p.Params {
		out = append(out, Candidate{N: len(out) + 1, Kind: "param", Step: pc.Step, Position: pc.Position, Values: pc.Values})
	}
	return out
}

// Pick names a numbered candidate: --hole NAME=N or --param NAME=N.
type Pick struct {
	Name   string `json:"name"`
	Kind   string `json:"kind"` // "hole" or "param"
	Number int    `json:"number"`
}

// resolvePicks turns numbered picks into the choice's holes and parameters.
func resolvePicks(p *ktonpkg.Proposal, picks []Pick, ch *ktonpkg.Choice) error {
	cands := Candidates(p)
	for _, pk := range picks {
		if pk.Number < 1 || pk.Number > len(cands) {
			return fmt.Errorf("%s=%d: the proposal has candidates 1 to %d", pk.Name, pk.Number, len(cands))
		}
		c := cands[pk.Number-1]
		switch {
		case pk.Kind == "hole" && c.Kind == "file":
			ch.Holes = append(ch.Holes, ktonpkg.HoleChoice{Name: pk.Name, Step: c.Step, Slot: c.Slot})
		case pk.Kind == "param" && c.Kind == "param":
			ch.Params = append(ch.Params, ktonpkg.ParamChoice{Name: pk.Name, Step: c.Step, Position: c.Position})
		case pk.Kind == "hole":
			return fmt.Errorf("--hole %s=%d: candidate %d is a place on a command line — use --param", pk.Name, pk.Number, pk.Number)
		default:
			return fmt.Errorf("--param %s=%d: candidate %d is a file — use --hole", pk.Name, pk.Number, pk.Number)
		}
	}
	return nil
}

// proposalFingerprint names a proposal's numbered candidate list: the numbers of extract's picks refer to
// it, so the same list gives the same fingerprint and any change in it another one.
func proposalFingerprint(p *ktonpkg.Proposal) string {
	b, _ := json.Marshal(Candidates(p))
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:8])
}

// picksMatchProposal holds numbered picks to the proposal they were read from: without its fingerprint
// they are refused (proposal.unpinned), and against another proposal too (proposal.changed), since the
// same number would name another candidate there (kton-review C1 on #289).
func picksMatchProposal(prop *ktonpkg.Proposal, picks []Pick, given string) error {
	if len(picks) == 0 {
		return nil
	}
	// Neither refusal names the fingerprint extract computed: after a forgotten --cut it is the wrong
	// proposal's, and pasting it would bind the wrong candidate again (kton-review on #289).
	switch {
	case given == "":
		return cockpit.Refuse("proposal.unpinned", "SPEC §9.7",
			"numbered picks need the proposal they were read from: give the --proposal fingerprint propose printed for that list (propose again, with the same --cut, if you do not have it)")
	case given != proposalFingerprint(prop):
		return cockpit.Refuse("proposal.changed", "SPEC §9.7",
			"the candidates and their numbers are not the ones of proposal %s (another --cut, or the records moved): propose again, with the --cut you mean, and pick from that list", given)
	}
	return nil
}
