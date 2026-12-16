package workflowmod

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/gitmick/ktonpkg"
	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/executor"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/config"
)

// A potential from executions that already ran (ADR-006).
//
// `ask {query: "ray"}` proposes and `publish {kind: "ray"}` writes what was chosen. Neither holds any
// rule of its own: grouping into runs and steps, the candidates, and the package all come from
// ktonpkg.Propose and ktonpkg.Extract, the same functions improvego calls on the other backend. What
// lives here is the selection, which is this cockpit's usual one: only records that verify against
// the configured trust tiers, by the same path `ask lineage` takes. There is also the adapter from
// a recorded foton to a backend-neutral execution.

// rayTemplate is the claim template a published ray is recorded under. It is not built in: the
// operator admits it in claims.allowedTemplates like any other, so the ceiling stays the
// configuration (SPEC §8.1).
const rayTemplate = "derived-from"

// rayExecutions selects the executions behind the endpoints and turns them into backend-neutral
// executions. It uses `ask lineage`'s own path, so a record that does not verify, or that the
// filter excludes, never reaches the proposal.
func rayExecutions(ctx context.Context, cfg *config.Config, r binaries.Reader, refs []string,
	filter *cockpit.AskFilter, cut []string) ([]ktonpkg.Execution, map[string]string, []string, error) {
	if len(refs) == 0 {
		return nil, nil, nil, cockpit.Refuse("argument", "", "a ray needs at least one endpoint (refs)")
	}
	seen := map[string]bool{}
	var ids []string
	endpoints := map[string]bool{}
	for _, ref := range refs {
		hash := ref
		if !strings.HasPrefix(ref, "sha256:") {
			h, _, err := cockpit.HashLocalFile(ctx, cfg, r, ref)
			if err != nil {
				return nil, nil, nil, cockpit.Refuse("argument", "", "%v", err)
			}
			if h == "" {
				return nil, nil, nil, cockpit.Refuse("argument", "", "%s is neither a hash nor a file in this repo", ref)
			}
			hash = h
		}
		endpoints[hash] = true
		out, err := cockpit.AskLineage(ctx, cfg, r, cockpit.AskRequest{Query: "lineage", Ref: hash}, filter)
		if err != nil {
			return nil, nil, nil, err
		}
		if len(out.Included) == 0 {
			return nil, nil, nil, cockpit.Refuse("ray.empty", "SPEC §9.7",
				"nothing verified leads to %s — a ray is extracted only from records that verify against a configured trust tier", ref)
		}
		for _, id := range out.Included {
			if !seen[id] {
				seen[id] = true
				ids = append(ids, id)
			}
		}
	}
	sort.Strings(ids)

	recs := map[string]*binaries.FotonDetail{}
	for _, id := range ids {
		rec, err := r.FotonByID(ctx, id)
		if err != nil {
			return nil, nil, nil, cockpit.Refuse("kernel", "", "%v", err)
		}
		recs[id] = rec
	}
	if len(cut) > 0 {
		var err error
		if ids, err = cutLineage(ids, recs, endpoints, cut); err != nil {
			return nil, nil, nil, cockpit.Refuse("argument", "SPEC §9.7", "%v", err)
		}
	}

	where := map[string]string{} // hash → repo-relative path, to fetch the bytes from
	var execs []ktonpkg.Execution
	for _, id := range ids {
		rec := recs[id]
		e, err := executionOf(cockpit.RecordOf(rec), cfg.Raw.Execution.Entrypoint)
		if err != nil {
			return nil, nil, nil, cockpit.Refuse("ray.adapter", "SPEC §9.7", "%v", err)
		}
		for _, f := range append(append([]binaries.FotonFile{}, rec.Inputs...), rec.Outputs...) {
			where[f.Hash] = f.Path
		}
		execs = append(execs, e)
	}
	return execs, where, ids, nil
}

// executionOf reads a recorded foton as an execution. What it concludes are facts of the record,
// not guesses:
//
//   - A command `cd <dir> && …` ran in <dir>; otherwise it ran at the repository root.
//   - A slot is a path relative to where the command ran.
//   - The command file is the first word of the command line that is exactly an input slot, because
//     a program is named before its arguments.
//   - The step name is the last element of the working directory. It is a name, not a meaning.
//   - With an entrypoint configured (execution.entrypoint), the command line takes a package's form:
//     the image from the foton's envRef as the first line, and the entrypoint dropped, because the
//     tool supplies it. A command line that does not start with that entrypoint is refused rather
//     than turned into something else.
//   - A record whose envRef is host:<name> ran on a machine, not in an image (ADR-028): there is no
//     image for a first line, so its command line is kept as it ran, interpreter first, and the step
//     names no image. It runs again under an executor that needs none.
//
// A limit: the command line is split at spaces, so quoting is not understood.
func executionOf(rec *cockpit.Record, entrypoint string) (ktonpkg.Execution, error) {
	dir, rest := "", rec.Cmd
	if strings.HasPrefix(rest, "cd ") {
		if d, after, ok := strings.Cut(strings.TrimPrefix(rest, "cd "), " && "); ok {
			dir, rest = d, after
		}
	}
	slot := func(p string) string {
		if dir != "" && strings.HasPrefix(p, dir+"/") {
			return strings.TrimPrefix(p, dir+"/")
		}
		return p
	}
	e := ktonpkg.Execution{ID: rec.ID, Command: strings.Fields(rest), Environment: rec.EnvRef}
	if dir != "" {
		e.Name = path.Base(dir)
	}
	inSlots := map[string]bool{}
	for _, f := range rec.Inputs {
		e.Inputs = append(e.Inputs, ktonpkg.ExecFile{Slot: slot(f.Path), Hash: f.Hash})
		inSlots[slot(f.Path)] = true
	}
	for _, f := range rec.Outputs {
		e.Outputs = append(e.Outputs, ktonpkg.ExecFile{Slot: slot(f.Path), Hash: f.Hash})
	}
	for _, tok := range e.Command {
		if inSlots[tok] {
			e.CommandFile = tok
			break
		}
	}
	if entrypoint != "" && !strings.HasPrefix(rec.EnvRef, executor.HostPrefix) {
		if len(e.Command) == 0 || e.Command[0] != entrypoint {
			return e, fmt.Errorf("%s: the command line %q does not start with the tool's entrypoint %s", rec.ID, rest, entrypoint)
		}
		if rec.EnvRef == "" {
			return e, fmt.Errorf("%s: no envRef, so there is no image for the package's first line", rec.ID)
		}
		img := strings.TrimPrefix(strings.TrimPrefix(rec.EnvRef, "oci://"), "docker.io/")
		e.Command = append([]string{img}, e.Command[1:]...)
	}
	return e, nil
}

// Ray proposes a ray from the executions behind the endpoints. It decides nothing.
func (pkgs) Ray(ctx context.Context, cfg *config.Config, r binaries.Reader, in cockpit.AskRequest, filter *cockpit.AskFilter) (*cockpit.AskResult, error) {
	refs := in.Refs
	if len(refs) == 0 && in.Ref != "" {
		refs = []string{in.Ref}
	}
	execs, where, ids, err := rayExecutions(ctx, cfg, r, refs, filter, in.Cut)
	if err != nil {
		return nil, err
	}
	p, err := ktonpkg.Propose(execs)
	if err != nil {
		return nil, cockpit.Refuse("ray.propose", "SPEC §9.7", "%v", err)
	}
	endpoints := map[string]string{}
	for _, ru := range p.Runs {
		for _, e := range ru.Endpoints {
			endpoints[e] = where[e]
		}
	}
	out := &cockpit.AskResult{Query: in.Query, Ref: strings.Join(refs, ", "), FilterApplied: filter.Describe(),
		Included: ids, Proposal: p, ProposalFingerprint: proposalFingerprint(p), Endpoints: endpoints,
		Raw: fmt.Sprintf("%d run(s), %d step(s), %d file candidate(s), %d parameter candidate(s), %d conflict(s), %d ambiguous input(s); proposal %s",
			len(p.Runs), len(p.Steps), len(p.Files), len(p.Params), len(p.Conflicts), len(p.Ambiguous), proposalFingerprint(p))}
	if len(execs) > 0 {
		out.Executions = execs
	}
	return out, nil
}

// choiceOf is the choice of a ray publish as ktonpkg reads it: decoded strictly, whether it came as a ktonpkg.Choice or as JSON.
func choiceOf(v any) (ktonpkg.Choice, error) {
	var ch ktonpkg.Choice
	b, err := json.Marshal(v)
	if err != nil {
		return ch, err
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	return ch, dec.Decode(&ch)
}

// PublishRay writes the chosen potential as a package into the repository and records where it
// came from. The proposal is computed again here rather than taken from the caller: a proposal
// passed in could name candidates that do not exist, and a person may choose only what the
// executions actually offer.
func (pkgs) PublishRay(ctx context.Context, cfg *config.Config, in cockpit.PublishRequest) (*cockpit.PublishResult, error) {
	rp := in.Ray
	if rp == nil {
		return nil, cockpit.Refuse("argument", "", `publish {kind: "ray"} needs ray: {refs, choice, dir}`)
	}
	if !cockpit.AllowsTemplate(cfg, rayTemplate) {
		return nil, cockpit.Refuse("template.not-allowed", "SPEC §8.1",
			"a published ray is recorded as a %q claim, and this repo does not allow that template", rayTemplate)
	}
	if err := cockpit.ValidatePublishPath(cfg, rp.Dir); err != nil {
		return nil, cockpit.Refuse("path.denied", "SPEC §7.3", "%v", err)
	}
	abs := filepath.Join(cfg.RepoRoot, filepath.FromSlash(rp.Dir))
	if _, err := os.Stat(abs); err == nil {
		return nil, cockpit.Refuse("ray.exists", "SPEC §7.6", "%s already exists — an extracted package is written new, never over an old one", rp.Dir)
	}

	// The ray's claim names no scope, so it takes the default (ADR-031 item 6): no branch is refused here,
	// before the package is written or anything is signed.
	if _, err := cockpit.DefaultScopeOf(ctx, cfg); err != nil {
		return nil, err
	}
	r := binaries.New(cfg)
	if err := cockpit.UnlockKeys(r, cfg.NektonKey); err != nil {
		return nil, err
	}
	choice, err := choiceOf(rp.Choice)
	if err != nil {
		return nil, cockpit.Refuse("argument", "", "ray.choice: %v", err)
	}
	execs, where, _, err := rayExecutions(ctx, cfg, r, rp.Refs, &cockpit.AskFilter{}, nil)
	if err != nil {
		return nil, err
	}
	p, err := ktonpkg.Propose(execs)
	if err != nil {
		return nil, cockpit.Refuse("ray.propose", "SPEC §9.7", "%v", err)
	}
	fetch := func(hash string) ([]byte, error) {
		rel, ok := where[hash]
		if !ok {
			return nil, fmt.Errorf("no file with this hash among the selected records")
		}
		return os.ReadFile(filepath.Join(cfg.RepoRoot, filepath.FromSlash(rel)))
	}
	b, err := ktonpkg.Extract(p, execs, choice, fetch, abs)
	if err != nil {
		_ = os.RemoveAll(abs)
		return nil, cockpit.Refuse("ray.choice", "SPEC §7.6", "%v", err)
	}
	rayID, err := b.Ray.ID()
	if err != nil {
		return nil, cockpit.Refuse("ray.extract", "", "%v", err)
	}
	bundleID, err := b.ID()
	if err != nil {
		return nil, cockpit.Refuse("ray.extract", "", "%v", err)
	}
	derived := ktonpkg.DerivedFrom(p, choice.Reference)

	rev, err := cockpit.Persist(ctx, cfg, []string{rp.Dir}, "ray: "+choice.Name)
	if err != nil {
		// Nothing is committed or signed yet: the package folder goes, so the same extract can be
		// tried again rather than meeting ray.exists (kton-review R1 on #158).
		_ = os.RemoveAll(abs)
		return nil, cockpit.Refuse(cockpit.StoreCode(err), "", "committing the package failed, and it was not kept: %v", err)
	}
	shareRejected, sha := rev.Rejected, rev.ID

	// Through SayIn, under the claims lock: the claim goes where a claim that names no scope goes (unscoped,
	// or its branch's scope, which SayIn finds or seeds and this commit carries).
	unlockClaims, err := r.LockClaims()
	if err != nil {
		return nil, cockpit.Refuse("store", "", "the package is written but recording where it came from failed: %v", err)
	}
	rayFields := map[string]string{
		"bundle":    bundleID,
		"sources":   strings.Join(derived, " "),
		"reference": choice.Reference,
		"dir":       rp.Dir,
	}
	claimID, err := cockpit.SayIn(ctx, cfg, r, cfg.NektonKey, rayID, rayTemplate, rayFields, "")
	unlockClaims()
	if err != nil {
		return nil, cockpit.Refuse("kernel", "", "the package is written but recording where it came from failed: %v", err)
	}
	// The claim is in the store: it is committed whatever the caller cancels (SPEC §6).
	ctx = cockpit.AfterStored(ctx)
	finalRev, perr := cockpit.Persist(ctx, cfg, []string{config.Rel("nekton")}, cockpit.ClaimMessage(r, rayTemplate, rayID, rayFields))
	pending, err := cockpit.PendingIfBusy(perr, "the claim "+claimID)
	if err != nil {
		return nil, cockpit.Refuse(cockpit.StoreCode(err), "", "committing the claim failed: %v", err)
	}
	shareRejected = shareRejected || finalRev.Rejected
	finalSHA := finalRev.ID
	if finalSHA == "" {
		finalSHA = sha
	}
	return &cockpit.PublishResult{
		Revision:      finalSHA,
		Persisted:     cfg.Raw.CommitEnabled() && pending == nil,
		Shared:        cfg.Raw.ShareEnabled() && !shareRejected && pending == nil,
		ShareRejected: shareRejected,
		Pending:       pending,
		Ray: &cockpit.RayResult{Dir: rp.Dir, RayID: rayID, BundleID: bundleID, DerivedFrom: derived,
			ClaimID: claimID},
	}, nil
}

// cutLineage leaves the cut executions out of ids, and every execution that reaches the endpoints only
// through them: what remains is what the endpoints' bytes lead back to without passing a cut one. A cut
// names a foton id or a unique prefix of one among ids; one that names none, or several, is refused.
func cutLineage(ids []string, recs map[string]*binaries.FotonDetail, endpoints map[string]bool, cut []string) ([]string, error) {
	gone := map[string]bool{}
	for _, c := range cut {
		c = strings.TrimSpace(c)
		var hit []string
		for _, id := range ids {
			if id == c || strings.HasPrefix(id, c) || strings.HasPrefix(strings.TrimPrefix(id, "sha256:"), c) {
				hit = append(hit, id)
			}
		}
		switch len(hit) {
		case 0:
			return nil, fmt.Errorf("cut %s names no execution of this ray", c)
		case 1:
			gone[hit[0]] = true
		default:
			return nil, fmt.Errorf("cut %s names %d executions of this ray: give more of the id", c, len(hit))
		}
	}
	// Walk back from the endpoints by bytes: an execution stays when one of its outputs is an endpoint
	// or an input of an execution that stays, and it is not cut.
	wanted := map[string]bool{}
	for h := range endpoints {
		wanted[h] = true
	}
	keep := map[string]bool{}
	for changed := true; changed; {
		changed = false
		for _, id := range ids {
			if keep[id] || gone[id] {
				continue
			}
			for _, o := range recs[id].Outputs {
				if wanted[o.Hash] {
					keep[id], changed = true, true
					for _, in := range recs[id].Inputs {
						wanted[in.Hash] = true
					}
					break
				}
			}
		}
	}
	var out []string
	for _, id := range ids {
		if keep[id] {
			out = append(out, id)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("the cut leaves nothing that leads to the endpoints")
	}
	return out, nil
}
