package raymod

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/gitmick/ktonpkg"
	"github.com/gitmick/ktonpkg/scope"
	"kton.dev/plankton/core"
	pregistry "kton.dev/plankton/registry"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/keyload"
	"github.com/kton-protocol/kton-cockpit/internal/packages"
)

// rayTemplate is the claim template an extracted ray is recorded under. It is not built in: the operator
// admits it in claims.allowedTemplates from an allowed package like any other (PRINCIPLES.md 4).
const rayTemplate = "derived-from"

// ExtractRequest is what extract needs: the end points, what was chosen from their proposal, and where the
// package goes.
type ExtractRequest struct {
	From string   `json:"from,omitempty" jsonschema:"where the runs are read from: repo (the default) or a name ray.sources lists"`
	Ends []string `json:"ends" jsonschema:"the end points, as given to propose"`
	// Cut leaves executions out of the ray, as propose's cut does: extract must cut what propose cut.
	Cut []string `json:"cut,omitempty" jsonschema:"optional: the executions propose left out (--cut)"`
	// Proposal is the fingerprint propose printed. Numbered picks require it, and a proposal that differs
	// (another cut, another registry state) is refused, so a number never binds another candidate.
	Proposal string `json:"proposal,omitempty" jsonschema:"the proposal fingerprint propose printed; required with picks"`
	// Choice is what a person chose: name, reference (a run of the proposal or one of the end points),
	// holes, parameters. Nothing becomes a hole or a parameter unless it is named here or in Picks.
	Choice ktonpkg.Choice `json:"choice" jsonschema:"what was chosen: name, reference (a run or an end point), holes, params"`
	// Picks choose holes and parameters by the numbers propose printed; they add to Choice.
	Picks []Pick `json:"picks,omitempty" jsonschema:"optional: holes and parameters by the numbers propose printed"`
	// Label is the revision; "1" when empty.
	Label string `json:"label,omitempty" jsonschema:"optional: the revision label (default 1)"`
	// To is where the package is written, repo-relative; empty: .kton/packages/<name>. It must not exist.
	To string `json:"to,omitempty" jsonschema:"optional: repo-relative directory for the package (default .kton/packages/<name>); must not exist"`
}

// ExtractResult reports the package written and the claim that says where it came from.
type ExtractResult struct {
	Dir        string   `json:"dir"`
	Package    string   `json:"package"`
	Revision   string   `json:"revision"`
	Ray        string   `json:"ray"`
	Seal       string   `json:"seal"`
	References []string `json:"references"` // the reference runs packed with it
	Holes      []string `json:"holes,omitempty"`
	Params     []string `json:"params,omitempty"`
	// DerivedFrom are the executions of the reference run the ray came from; ClaimID the signed derived-from
	// claim from the ray to them.
	DerivedFrom []string `json:"derivedFrom"`
	ClaimID     string   `json:"claimId"`
	// Revision of the repository the package and its claim were persisted at.
	Persisted string `json:"persistedRevision,omitempty"`
	Shared    bool   `json:"shared,omitempty"`
	// ShareRejected: the package and claim are durable here, and the push was rejected.
	ShareRejected bool `json:"shareRejected,omitempty"`
	// Pending says the claim is stored but its commit waits for the repository's lock.
	Pending *cockpit.Pending `json:"pending,omitempty"`
}

// Extract writes the chosen potential as a package in the scope format (cockpit ray extract): the ray as
// potentials, the test data from the reference run, and the reference run's executions as reference runs,
// sealed with the repository's key; then the derived-from claim from the ray to those executions, under an
// admitted template. The proposal is computed again here, never taken from the caller (SPEC §12.11).
func Extract(ctx context.Context, c *cockpit.Cockpit, in ExtractRequest) (*ExtractResult, error) {
	cfg, err := c.Config(ctx)
	if err != nil {
		return nil, err
	}
	return extract(ctx, c, cfg, in)
}

func extract(ctx context.Context, c *cockpit.Cockpit, cfg *config.Config, in ExtractRequest) (*ExtractResult, error) {
	if err := verb(cfg, "extract"); err != nil {
		return nil, err
	}
	if in.Choice.Name == "" {
		return nil, cockpit.Refuse("argument", "", "a ray needs a name")
	}
	if !cockpit.AllowsTemplate(cfg, rayTemplate) {
		return nil, cockpit.Refuse("template.not-allowed", "SPEC §8.1",
			"an extracted ray is recorded as a %q claim, and this repo does not allow that template", rayTemplate)
	}
	label := in.Label
	if label == "" {
		label = "1"
	}
	rel := in.To
	if rel == "" {
		rel = path.Join(packages.Dir, in.Choice.Name)
	} else if err := cockpit.ValidatePublishPath(cfg, rel); err != nil {
		return nil, cockpit.Refuse("path.denied", "SPEC §7.3", "%v", err)
	}
	abs := filepath.Join(cfg.RepoRoot, filepath.FromSlash(rel))
	if _, err := os.Stat(abs); err == nil {
		return nil, cockpit.Refuse("ray.exists", "SPEC §12.11", "%s already exists — an extracted package is written new, never over an old one", rel)
	}
	// The claim names no scope, so it takes the default (ADR-031 item 6): no branch is refused here, before
	// the package is written or anything is signed.
	if _, err := cockpit.DefaultScopeOf(ctx, cfg); err != nil {
		return nil, err
	}
	r := binaries.New(cfg)
	if err := cockpit.UnlockKeys(r, cfg.NektonKey); err != nil {
		return nil, err
	}
	sel, err := selectExecutions(ctx, c, cfg, r, ProposeRequest{From: in.From, Ends: in.Ends, Cut: in.Cut}, &cockpit.AskFilter{})
	if err != nil {
		return nil, err
	}
	prop, err := ktonpkg.Propose(sel.execs)
	if err != nil {
		return nil, cockpit.Refuse("ray.propose", "SPEC §12.11", "%v", err)
	}
	// The reference may be named by a run of the proposal, or — what a person knows — by one of the end
	// points given: the run that ended in it.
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
		for _, x := range ru.Executions {
			if x == refHash {
				run = ru.ID
			}
		}
	}
	if run == "" {
		return nil, cockpit.Refuse("ray.choice", "SPEC §12.11",
			"the reference %q is neither a run of the proposal nor one of the end points given", in.Choice.Reference)
	}
	in.Choice.Reference = run
	if err := picksMatchProposal(prop, in.Picks, in.Proposal); err != nil {
		return nil, err
	}
	if err := resolvePicks(prop, in.Picks, &in.Choice); err != nil {
		return nil, cockpit.Refuse("ray.choice", "SPEC §12.11", "%v", err)
	}
	fetch := func(hash string) ([]byte, error) { return sel.src.Fetch(ctx, hash) }
	tmp, err := os.MkdirTemp("", "ray-extract-")
	if err != nil {
		return nil, cockpit.Refuse("io", "", "%v", err)
	}
	defer os.RemoveAll(tmp)
	b, err := ktonpkg.Extract(prop, sel.execs, in.Choice, fetch, filepath.Join(tmp, "bundle"))
	if err != nil {
		return nil, cockpit.Refuse("ray.choice", "SPEC §12.11", "%v", err)
	}
	key, err := keyload.Load(cfg.NektonKey)
	if err != nil {
		return nil, cockpit.Refuse("identity", "", "%v", err)
	}
	pkg, rev, err := scope.FromBundle(b, abs, label, key, scope.Options{OnlyMeasured: true})
	if err != nil {
		_ = os.RemoveAll(abs)
		return nil, cockpit.Refuse("ray.package", "", "%v", err)
	}
	out := &ExtractResult{Dir: rel, Package: pkg.ID, Revision: rev.ID}
	fail := func(code, format string, args ...any) (*ExtractResult, error) {
		_ = os.RemoveAll(abs)
		return nil, cockpit.Refuse(code, "", format, args...)
	}
	// The reference run, step by step, as reference runs of the package: its executions ARE the evidence of
	// what the workflow produces on its test data.
	reg, err := pregistry.Open(cfg.PlanktonDir)
	if err != nil {
		return fail("kernel", "%v", err)
	}
	pubHex, err := os.ReadFile(strings.TrimSuffix(cfg.PlanktonKey, ".key") + ".pub")
	var pub ed25519.PublicKey
	if err == nil {
		pub, err = core.ParsePublicKeyHex(strings.TrimSpace(string(pubHex)))
	}
	if err != nil {
		return fail("identity", "%v", err)
	}
	for _, st := range prop.Steps {
		id, ok := st.Executions[run]
		if !ok {
			continue
		}
		env, ok := reg.Envelope(id)
		if !ok {
			return fail("kernel", "the execution %s of step %s is not in this registry", id, st.ID)
		}
		f, _ := reg.Foton(id)
		bytesOf := map[string][]byte{}
		for _, o := range f.Outputs {
			body, err := sel.src.Fetch(ctx, o.Hash)
			if err != nil {
				return fail("io", "the output %s of step %s: %v", o.Path, st.ID, err)
			}
			bytesOf[o.Path] = body
		}
		if _, err := rev.AddRun(env, pub, scope.RunReference, map[string]any{"step": st.ID}, bytesOf); err != nil {
			return fail("ray.package", "step %s: %v", st.ID, err)
		}
		out.References = append(out.References, id)
	}
	if out.Ray, err = rev.RayID(); err != nil {
		return fail("ray.package", "%v", err)
	}
	if out.Seal, err = rev.Seal(); err != nil {
		return fail("ray.package", "%v", err)
	}
	if _, err := rev.WriteView(); err != nil {
		return fail("ray.package", "%v", err)
	}
	if probs := pkg.Verify(); len(probs) > 0 {
		return fail("ray.package", "the package fails its own check: %s", probs[0])
	}
	for _, h := range in.Choice.Holes {
		out.Holes = append(out.Holes, h.Name)
	}
	for _, p := range in.Choice.Params {
		out.Params = append(out.Params, p.Name)
	}
	out.DerivedFrom = ktonpkg.DerivedFrom(prop, in.Choice.Reference)

	revn, err := cockpit.Persist(ctx, cfg, []string{rel}, "ray: "+in.Choice.Name)
	if err != nil {
		// Nothing is committed or signed yet (the package's own seal is inside the folder): the folder goes,
		// so the same extract can be tried again rather than meeting ray.exists (kton-review R1 on #158).
		_ = os.RemoveAll(abs)
		return nil, cockpit.Refuse(cockpit.StoreCode(err), "", "committing the package failed, and it was not kept: %v", err)
	}
	shareRejected := revn.Rejected

	// Through SayIn, under the claims lock: the claim goes where a claim that names no scope goes.
	unlockClaims, err := r.LockClaims()
	if err != nil {
		return nil, cockpit.Refuse("store", "", "the package is written but recording where it came from failed: %v", err)
	}
	fields := map[string]string{
		"bundle":    out.Seal,
		"sources":   strings.Join(out.DerivedFrom, " "),
		"reference": in.Choice.Reference,
		"dir":       rel,
	}
	claimID, err := cockpit.SayIn(ctx, cfg, r, cfg.NektonKey, out.Ray, rayTemplate, fields, "")
	unlockClaims()
	if err != nil {
		return nil, cockpit.Refuse("kernel", "", "the package is written but recording where it came from failed: %v", err)
	}
	out.ClaimID = claimID
	// The claim is in the store: it is committed whatever the caller cancels (SPEC §6).
	ctx = cockpit.AfterStored(ctx)
	finalRev, perr := cockpit.Persist(ctx, cfg, []string{config.Rel("nekton")}, cockpit.ClaimMessage(r, rayTemplate, out.Ray, fields))
	pending, err := cockpit.PendingIfBusy(perr, "the claim "+claimID)
	if err != nil {
		return nil, cockpit.Refuse(cockpit.StoreCode(err), "", "committing the claim failed: %v", err)
	}
	out.Pending = pending
	out.Persisted = finalRev.ID
	if out.Persisted == "" {
		out.Persisted = revn.ID
	}
	out.ShareRejected = shareRejected || finalRev.Rejected
	out.Shared = cfg.Raw.ShareEnabled() && !out.ShareRejected && pending == nil
	return out, nil
}

// choiceOf is the choice of a ray publish as ktonpkg reads it: decoded strictly, whether it came as a
// ktonpkg.Choice or as JSON.
func choiceOf(v any) (ktonpkg.Choice, error) {
	var ch ktonpkg.Choice
	b, err := json.Marshal(v)
	if err != nil {
		return ch, err
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&ch); err != nil {
		return ch, fmt.Errorf("ray.choice: %w", err)
	}
	return ch, nil
}
