package cockpit

// differs.go is the claim say signs when a reproduction does not match (ADR-037 section 4, SPEC §8.2): the
// differs template of steps@1, filled from the comparison say ran, never from fields a caller gives.

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/termsafe"
)

// DiffersTemplate is the template say signs when the outputs of a reproduction do not match, when the
// repository admits it (steps@1, ADR-037): its reproducedBy names the reproducing record and its differs
// the subject's outputs whose bytes differ.
const DiffersTemplate = "differs"

// differsUsable says whether the repository admits a differs template say can fill: allowed, with the
// fields reproducedBy and differs.
func differsUsable(r *binaries.Runner) bool {
	if ok, err := r.TemplateAllowed(DiffersTemplate); err != nil || !ok {
		return false
	}
	set, err := r.Templates()
	if err != nil {
		return false
	}
	t, ok := set.Get(DiffersTemplate)
	if !ok {
		return false
	}
	_, by := t.Fields["reproducedBy"]
	_, differs := t.Fields["differs"]
	return by && differs
}

// differsFields are the fields of a differs claim: the reproducing record, the outputs that differ as a
// JSON array, and the normaliser the comparison was offered when there was one and the template has the
// field.
func differsFields(r *binaries.Runner, reproducedBy, via string, differs []string) map[string]string {
	b, _ := json.Marshal(differs)
	sets := map[string]string{"reproducedBy": reproducedBy, "differs": string(b)}
	if via != "" && templateDeclares(r, DiffersTemplate, "normalizer") {
		sets["normalizer"] = via
	}
	return sets
}

// differingOutputs are the subject's outputs whose bytes the reproduction did not give: the one compared
// (its hash SubjectOutputHash), and every other output whose bytes the reproducing record does not name.
// Read from the two records; when the subject cannot be read, the reproducing output as the call names it.
func differingOutputs(ctx context.Context, r *binaries.Runner, in SayRequest) []string {
	theirs, err := r.FotonByID(ctx, in.Subject)
	if err != nil {
		return []string{in.ReproducedOutput}
	}
	gave := map[string]bool{}
	mine, merr := r.FotonByID(ctx, in.ReproducedFotonID)
	if merr == nil {
		for _, o := range mine.Outputs {
			gave[o.Hash] = true
		}
	}
	var out []string
	for _, o := range theirs.Outputs {
		compared := o.Hash == in.SubjectOutputHash
		if (compared || (merr == nil && !gave[o.Hash])) && !slices.Contains(out, o.Path) {
			out = append(out, o.Path)
		}
	}
	if len(out) == 0 {
		return []string{in.ReproducedOutput}
	}
	return out
}

// differsMessage is the commit message of a differs claim: it names the reproduction and the files, so a
// reader of the log sees what was reproduced and what came out different.
func differsMessage(subject string, differs []string) string {
	files := make([]string, len(differs))
	for i, d := range differs {
		files[i] = termsafe.Graphic(d)
	}
	return "claim: differs on " + termsafe.Graphic(subject) + " (its rerun reproduces other bytes: " + strings.Join(files, ", ") + ")"
}

// differsGrounded says why a comparison that did not match is no difference between the subject and the
// reproducing record ("" when it is one), checked from the records, never from what the caller says
// (kton-review #754): the compared hash must be an output of the subject, the reproducing record must be one a
// key of the trust tiers verified, and it must name the bytes of the reproduced file as one of its outputs.
// Without that, "the outputs do not match" compares unrelated things, and a differs claim against the subject
// would rest on fields the caller gave.
func differsGrounded(ctx context.Context, r *binaries.Runner, in SayRequest) string {
	theirs, err := r.FotonByID(ctx, in.Subject)
	if err != nil {
		return "the subject " + in.Subject + " cannot be read: " + err.Error()
	}
	if !slices.ContainsFunc(theirs.Outputs, func(o binaries.FotonFile) bool { return o.Hash == in.SubjectOutputHash }) {
		return in.SubjectOutputHash + " is no output of " + in.Subject
	}
	mine, err := r.FotonByID(ctx, in.ReproducedFotonID)
	if err != nil {
		return "the reproducing record " + in.ReproducedFotonID + " cannot be read: " + err.Error()
	}
	if mine.SignerKeyID == "" {
		return "the reproducing record " + in.ReproducedFotonID + " is signed by no key in this repository's trust tiers"
	}
	h, err := r.Hash(ctx, in.ReproducedOutput)
	if err != nil {
		return "hashing " + in.ReproducedOutput + ": " + err.Error()
	}
	if !slices.ContainsFunc(mine.Outputs, func(o binaries.FotonFile) bool { return o.Hash == h }) {
		return in.ReproducedFotonID + " does not record " + in.ReproducedOutput + " as an output with its bytes"
	}
	return ""
}
