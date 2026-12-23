package cockpit

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"sort"
	"strings"

	"github.com/kton-protocol/kton-cockpit/internal/recordhook"

	"kton.dev/plankton/core"

	"github.com/kton-protocol/kton-cockpit/cockpit/show"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/trace"
)

// SayRequest is cockpit_say's argument shape — the "sagen" verb: bind a claim, from an allowed
// template, to a foton or file. The caller names a template and supplies field values; for the
// "reproduces" template specifically, the cockpit — not the caller — determines the resulting
// level/reproducedBy fields by actually running the reproduction precondition, and at L1 the
// normalizer it was compared under (SPEC §8.2).
type SayRequest struct {
	Subject  string            `json:"subject" jsonschema:"the sha256 foton id or hash the claim is about"`
	Template string            `json:"template" jsonschema:"the claim template name (must be in this repo's allowed-templates config)"`
	Fields   map[string]string `json:"fields,omitempty" jsonschema:"template field values, for templates other than reproduces"`

	// reproduces-only fields: the cockpit computes level/reproducedBy (and normalizer at L1) itself from these.
	SubjectOutputHash string `json:"subjectOutputHash,omitempty" jsonschema:"output hash of the producer foton being reproduced (reproduces template only)"`
	ReproducedOutput  string `json:"reproducedOutput,omitempty" jsonschema:"repo-relative path of the caller's own output file that reproduces the subject (reproduces template only)"`
	ReproducedFotonID string `json:"reproducedFotonId,omitempty" jsonschema:"foton id of the caller's own producer foton for reproducedOutput (reproduces template only)"`
	Via               string `json:"via,omitempty" jsonschema:"optional shared normalizer ref, for an L1 (not L0) reproduction; omitted, the normaliser of the reproduced run's environment class, then the repo's reproduction.normalizer"`

	// Scope names one of the scopes this repo configures, chaining the claim into that
	// conversation. Omitted, the claim stands on its own — which is the common case — unless
	// claims.defaultScope is "branch": then it goes into the current branch's scope, branch/<b>
	// (ADR-031). The name must be one of claims.scopes, or a scope this repository seeded under it:
	// the operator fixes the set, exactly as with the template ceiling.
	Scope string `json:"scope,omitempty" jsonschema:"optional: the name of a configured claim scope to chain this claim into; omitted, the claim stands on its own, or goes into the branch's scope when claims.defaultScope is branch"`
	// ExpectHead is the head of Scope the caller last saw. When given, the claim is chained onto
	// exactly that head, and refused if it is no longer one: another process or an agent wrote
	// first, and appending anyway would fork the conversation without anyone deciding to.
	ExpectHead string `json:"expectHead,omitempty" jsonschema:"optional, with scope: the scope head (claim id) you last saw; refused if the head has moved since"`
	// ExpectTemplate and ExpectRevision bind the claim to the template the caller showed a person: the
	// sha256 of the template's bytes (a package template's member hash, as ui list gives it), and the
	// package revision it came from. Either refuses template.changed when the template say would sign
	// with is not that one, so a consent given in a dialog holds (kton-review R1 on #177).
	ExpectTemplate string `json:"expectTemplate,omitempty" jsonschema:"optional: the sha256 of the template's bytes you showed; refused (template.changed) if the template is another"`
	// ExpectPredicate is the predicate as the caller listed it (say --json): a change of the alias file
	// changes what is signed without changing the template's bytes (kton-review R1b on #177).
	ExpectPredicate string `json:"expectPredicate,omitempty" jsonschema:"optional: the predicate (full IRI) say --json listed for the template; refused (template.changed) if it now resolves to another"`
	ExpectRevision  string `json:"expectRevision,omitempty" jsonschema:"optional: the package revision the template came from when you showed it; refused (template.changed) if it comes from another"`
	// As names who the claim is said as: a key in identity.keyring whose public half a trust tier
	// holds. Omitted, the claim is signed with this repository's nekton_key.
	As string `json:"as,omitempty" jsonschema:"optional: sign as this key of identity.keyring (<name>-claims.key), which must be in a trust tier"`
	// UnlessSaid does not sign a repeat (SPEC §8.10): a claim whose statement this signer said before in
	// this repository's registry, by a claim still in force. The answer then names that claim, as
	// claimId and repeatOf, with skipped set, and nothing is written. Without it say does not look:
	// the claim is signed as asked.
	UnlessSaid bool `json:"unlessSaid,omitempty" jsonschema:"optional: do not sign the claim when this key already said the same in this repository's registry and has not replaced it; the answer names that claim (skipped)"`
}

type SayResult struct {
	ClaimID string `json:"claimId"`
	Level   string `json:"level,omitempty"`
	// Differs is set when a reproduces comparison did not match and say signed a differs claim instead
	// (ADR-037 section 4, SPEC §8.2): the subject's outputs whose bytes the reproducing run did not give, as
	// the claim's differs field names them. Level is then empty.
	Differs []string `json:"differs,omitempty"`
	// Via is the normaliser potential a reproduces comparison was offered, and ViaFrom where it came
	// from: "call", "spectrum <id> in <package>", or "reproduction.normalizer". Set for reproduces
	// only, whether or not the match needed it (an L0 never does).
	Via          string `json:"via,omitempty"`
	ViaFrom      string `json:"viaFrom,omitempty"`
	Confirmation string `json:"confirmation"`
	// ResolvedFrom is set when the subject was a file in the repository: the claim is about its bytes
	// (Subject), and this is the path it was given as.
	ResolvedFrom string `json:"resolvedFrom,omitempty"`
	Subject      string `json:"subject,omitempty"`
	// Pending is set when the claim is signed and stored but its commit met the repository's lock
	// (store.busy): it exists, and the next write commits it. A caller must not say it again.
	Pending *Pending `json:"pending,omitempty"`
	// Replaces is the claim this one replaces when say filled it for a template with
	// "replace": "previous": this signer's newest own claim of that template about the subject.
	Replaces string `json:"replaces,omitempty"`
	// WaitingOn is set when this repository's own registry holds the claim deferred, waiting for a predecessor
	// that only a federation source holds (the scope's head or seed came from there): the scope it waits in.
	// The union of the registries resolves the claim; the own registry does by itself once it holds the
	// predecessor.
	WaitingOn string `json:"waitingOn,omitempty"`
	// RekorLogIndex and RekorUUID are set when this repo anchors its records — see PublishResult.
	RekorLogIndex int64  `json:"rekorLogIndex,omitempty"`
	RekorUUID     string `json:"rekorUuid,omitempty"`
	// Chain is where this claim joined its scope, present only when one is configured. It reports
	// what this registry could see at the time and judges none of it: whether the chain is whole is
	// a seal-verification question, answered by `cockpit_ask` with query "scope".
	Chain *ChainPosition `json:"chain,omitempty"`
	// Kept are the files the claim is about, its subject and its file fields, and where their bytes were
	// kept: shared (.kton/blobs, committed with the claim), local (.kton/local/blobs, this checkout only:
	// git ignores the file) or no, with why (B11).
	Kept []KeptFile `json:"kept,omitempty"`
	// RepeatOf and Skipped are set when unlessSaid found the claim a repeat (SPEC §8.10): RepeatOf is the
	// claim in this repository's registry with the same statement key, signed by the same key, still in
	// force, and ClaimID is it. Nothing was signed or written.
	RepeatOf string `json:"repeatOf,omitempty"`
	Skipped  bool   `json:"skipped,omitempty"`
	// Warnings are lines a person should read and that decided nothing: one per ref field whose whole
	// sha256 id names no claim, record or file that this repository's registries, its content store or its
	// federation sources hold (SPEC §8). The claim is signed and stored as asked; the command line prints
	// each line on stderr.
	Warnings []string `json:"warnings,omitempty"`
}

// ChainPosition is where a claim landed in its scope, and what the substrate saw when it did.
type ChainPosition struct {
	Scope string `json:"scope"`
	// Prev is the statement this claim follows.
	Prev string `json:"prev"`
	// Length is how many claims the scope held before this one.
	Length int `json:"length"`
	// Heads is every head the substrate reported. More than one means claims already shared a prev,
	// so no single head seals the whole — worth seeing, and not a reason to withhold a true claim.
	Heads []string `json:"heads,omitempty"`
	// Unresolved counts claims naming this scope whose prev this registry does not hold. kton §7.4
	// expects this: the missing statement may live in another source, and adding a source can only
	// resolve more. It says the view was partial, not that anything is wrong.
	Unresolved int `json:"unresolved,omitempty"`
	// HeadSigner is the keyid of a key whose signature on the record of Prev verifies (the signing key's own,
	// else a trusted key), when Prev is a claim (not the seed) whose record the head was read with; never the
	// keyid the record declares, which no signature backs, and "" when no trusted key verifies it. Warning is set when that record does not verify under the key
	// that signed this claim: Prev is another writer's head (SPEC §8.5). It says so and decides nothing:
	// the claim is signed and stored as any other. A batch sets it on the first claim of each scope only.
	HeadSigner string `json:"headSigner,omitempty"`
	Warning    string `json:"warning,omitempty"`
	// Branch is set when the claim named no scope and claims.defaultScope put it into its branch's scope,
	// branch/<Branch> (ADR-031); Seeded says this write opened that scope, its seed committed with the claim.
	Branch string `json:"branch,omitempty"`
	Seeded bool   `json:"seeded,omitempty"`
}

// preparedSay is a claim checked and ready to sign: everything say decides before it reads where the
// claim goes. Say and SayBatch take the same path to it.
type preparedSay struct {
	in           SayRequest
	resolvedFrom string
	signKey      string
	expect       binaries.Expect
	sets         map[string]string
	via, viaFrom string
	// differs is set when the reproduction did not match and the claim is the differs template's: the
	// subject's outputs whose bytes differ.
	differs []string
	// level is the level the reproduction reached, as the substrate measured it; empty for every claim
	// that is not a reproduces, whatever fields it has (a field named level is the caller's, not this).
	level string
}

// prepareSay makes the checks say makes before it takes the claims lock: the template ceiling, the
// subject, the identity, the vocabulary, the expectations, the fields, and the reproduction
// precondition for reproduces.
func prepareSay(ctx context.Context, cfg *config.Config, r *binaries.Runner, in SayRequest) (*preparedSay, error) {
	if in.Template == DiffersTemplate {
		return nil, Refuse("argument", "SPEC §8.2", "a differs claim is signed by say from its own comparison, never with fields a caller fills in: "+
			"say reproduces, and when the outputs do not match it signs differs")
	}
	// The Runner's template set: resolved once for the call, the ceiling and the signature read the same set.
	if ok, verr := r.TemplateAllowed(in.Template); verr != nil {
		return nil, Refuse("vocabulary", "SPEC §8.1", "%v", verr)
	} else if !ok {
		if c := r.TemplateCollisionOf(in.Template); c != nil {
			return nil, Refuse("template.collision", "SPEC §8.1", "%s", c.Reason)
		}
		return nil, Refuse("template.not-allowed", "SPEC §8.1", "template %q is not in this repo's allowed claim templates", in.Template)
	}
	if in.Subject == "" {
		return nil, Refuse("argument", "", "say requires subject (the foton id or hash the claim is about)")
	}
	subject, resolvedFrom, why := resolveSubject(cfg, in.Subject)
	if why != "" {
		return nil, Refuse("argument", "SPEC §8", "%s%s", why, fullIDHint(ctx, cfg, in.Subject))
	}
	// A value that starts as an id and is not a whole one is refused in every field, whatever its type: a
	// string field would otherwise sign the short form as text, a decision about nothing ask can find
	// (userinterface, dry run 1 finding 6b3b60e3). And a ref field takes a whole id or an IRI and nothing
	// else: bare hex was signed as a literal, so the index answered with text instead of the claim it was
	// meant to name (coordination 20cdcf99). A CURIE or term the alias file resolves is the kernel's to
	// resolve: the set's Resolve says it does, and Spec signs the IRI it resolves to (kton #354, v0.5.6).
	// The field types are read from the set say signs with; a set that cannot be read is refused where the
	// claim is built.
	var refs map[string]bool
	set, serr := r.Templates()
	if serr == nil {
		if t, ok := set.Get(in.Template); ok {
			refs = map[string]bool{}
			for name, f := range t.Fields {
				refs[name] = f.Type == "ref"
			}
		}
	}
	fields := slices.Sorted(maps.Keys(in.Fields))
	in.Fields = maps.Clone(in.Fields) // a content node in a ref field is rewritten to its id below, not in the caller's map
	for _, k := range fields {
		v := strings.TrimSpace(in.Fields[k])
		if id, ok := contentNodeID(v); ok && refs[k] {
			in.Fields[k] = id
			continue
		}
		if isPartialID(v) {
			return nil, Refuse("argument", "SPEC §8", "field %s = %q is not a whole id (sha256: and 64 hex digits)%s", k, v, fullIDHint(ctx, cfg, v))
		}
		if refs[k] && v != "" && !isRefValue(v) && set.Resolve(v) == v {
			return nil, Refuse("argument", "SPEC §8", "field %s = %q is a ref: it takes a whole id (sha256: and 64 hex digits), an IRI, or a CURIE or term the alias file (.kton/aliases.json) resolves%s%s", k, v, undeclaredPrefix(v), fullIDHint(ctx, cfg, v))
		}
	}
	in.Subject = subject
	p := &preparedSay{in: in, resolvedFrom: resolvedFrom}

	signKey := cfg.NektonKey
	if in.As != "" {
		k, why := keyAs(cfg, in.As)
		if why != "" {
			return nil, Refuse("identity.as", "SPEC §8.7", "%s", why)
		}
		signKey = k
	}
	p.signKey = signKey

	if why := binaries.MisplacedAliases(cfg); why != "" {
		return nil, Refuse("vocabulary", "SPEC §5.6", "%s", why)
	}
	if in.ExpectTemplate != "" {
		h, ok := core.NormalizeContentHash(in.ExpectTemplate)
		if !ok {
			return nil, Refuse("argument", "SPEC §8", "expectTemplate is a content hash (sha256:<hex>), not %q", in.ExpectTemplate)
		}
		p.expect.Template = h
	}
	p.expect.Revision, p.expect.Predicate = in.ExpectRevision, in.ExpectPredicate
	sets := map[string]string{}
	for k, v := range in.Fields {
		sets[k] = v
	}
	if in.Template != "reproduces" {
		fillIdentity(r, cfg, in.Template, in.As, sets)
	}

	if in.Template == "reproduces" {
		via, viaFrom, verr := reproductionVia(ctx, cfg, r, in)
		if verr != nil {
			if r := (*Refusal)(nil); errors.As(verr, &r) {
				return nil, verr // module.absent, as it is
			}
			return nil, Refuse("reproduction.normalizer", "SPEC §8.2", "%v", verr)
		}
		in.Via = via
		level, differs, err := determineReproductionLevel(ctx, cfg, r, in)
		p.via, p.viaFrom = via, viaFrom
		if differs && err != "" {
			// The outputs do not match: the difference is signed, from the comparison say just ran, when the
			// repository admits a differs template (steps@1, ADR-037 section 4); otherwise nothing is.
			if !differsUsable(r) {
				return nil, Refuse("reproduction.not-met", "SPEC §8.2", "%s (no claim is written: this repository admits no differs template — install steps@1 to sign the difference)", err)
			}
			if why := differsGrounded(ctx, r, in); why != "" {
				return nil, Refuse("reproduction.not-met", "SPEC §8.2", "%s (no differs claim is written: %s)", err, why)
			}
			p.differs = differingOutputs(ctx, r, in)
			p.in.Template = DiffersTemplate
			p.in.Via = via
			p.sets = differsFields(r, in.ReproducedFotonID, via, p.differs)
			fillIdentity(r, cfg, DiffersTemplate, in.As, p.sets)
			return p, nil
		}
		if err != "" {
			return nil, Refuse("reproduction.not-met", "SPEC §8.2", "%s", err)
		}
		var hasNormalizer bool
		if serr == nil {
			if t, ok := set.Get(in.Template); ok {
				_, hasNormalizer = t.Fields["normalizer"]
			}
		}
		var why string
		if sets, why = reproductionFields(level, in.ReproducedFotonID, via, hasNormalizer); why != "" {
			return nil, Refuse("reproduces.nonormalizer", "SPEC §8.2", "%s", why)
		}
		p.level = level
	}
	p.in.Via = in.Via
	p.sets = sets
	return p, nil
}

func (c *Cockpit) Say(ctx context.Context, in SayRequest) (*SayResult, error) {
	cfg, err := config.Load(ctx, c.dir())
	if err != nil {
		return nil, Refuse("binding", "SPEC §5", "%v", err)
	}
	if !cfg.Raw.Verbs.Say {
		return nil, Refuse("verb.disabled", "SPEC §6", "say is disabled by this repo's cockpit.config.json")
	}
	if err := recordhook.Preflight(cfg); err != nil {
		return nil, ModuleAbsentRefusal(err)
	}
	r := binaries.New(cfg)
	tr := newTrace("say")
	defer tr.End()
	p, prepErr := prepareSay(ctx, cfg, r, in)
	tr.Mark("prepare (template, subject, fields)")
	if prepErr != nil {
		return nil, prepErr
	}
	in, sets, signKey, resolvedFrom := p.in, p.sets, p.signKey, p.resolvedFrom
	// The ref fields as given, before replace: previous fills its own (which is a claim the registry holds).
	refs := refsOf(r, in.Template, sets)
	reproducedVia, reproducedViaFrom := p.via, p.viaFrom
	r.ExpectTemplate, r.ExpectRevision, r.ExpectPredicate = p.expect.Template, p.expect.Revision, p.expect.Predicate
	// A claim that names no scope goes into its branch's scope when the rule is on (ADR-031); no branch is
	// refused here, before any key is opened or anything is signed. An explicit scope always wins.
	var dflt DefaultScope
	if in.Scope == "" {
		if dflt, err = DefaultScopeOf(ctx, cfg); err != nil {
			return nil, err
		}
	}

	// An encrypted key is opened here, before the claims lock: a person asked for a passphrase must not
	// hold every other say of the repository, and a wrong one refuses before anything is read or written.
	if err := UnlockKeys(r, signKey); err != nil {
		return nil, err
	}

	// From reading where the claim goes (its scope's head, the claim it replaces) until it is stored,
	// no other claim is said in this repository, so two at once never take the same head.
	unlockClaims, lerr := r.LockClaims()
	if lerr != nil {
		return nil, Refuse("store", "", "%v", lerr)
	}
	claimsLocked := true
	releaseClaims := func() {
		if claimsLocked {
			claimsLocked = false
			unlockClaims()
		}
	}
	defer releaseClaims()
	tr.Mark("the claims lock")
	// An installation's scope is found by the seed of the key this claim is signed with (install --as
	// seeds it with that key).
	var (
		chain     *binaries.Chain
		head      *binaries.ScopeHead
		viaKernel bool
		cerr      string
	)
	if dflt.Name != "" {
		// Found or seeded with the signing key; the seed is committed with the claim.
		id, seeded, serr := findOrSeedScope(ctx, r, cfg, dflt.Name, signKey)
		if serr != nil {
			return nil, serr
		}
		dflt.ID, dflt.Seeded = id, seeded
		in.Scope = dflt.Name
		chain, head, viaKernel, cerr = chainOnto(ctx, r, id)
		tr.Mark("the branch's scope")
	} else {
		chain, head, viaKernel, cerr = resolveChainOf(ctx, r, cfg, in.Scope, signKey)
	}
	if viaKernel {
		tr.Mark("the scope's head (kernel, scope files)")
	} else {
		tr.Mark("the scope's head (reads the union)")
	}
	if cerr != "" {
		return nil, Refuse("scope.unknown", "", "%s", cerr)
	}
	// A head that moved refuses the claim, but with unlessSaid only once it is known to be no repeat: a
	// retried say that carries the expectHead of its first try is answered as the repeat (SPEC §8.10).
	var moved error
	if in.ExpectHead != "" {
		want, ok := core.NormalizeContentHash(in.ExpectHead)
		switch {
		case chain == nil:
			return nil, Refuse("argument", "SPEC §8.5", "expectHead needs scope: it is a head of the scope the claim joins")
		case !ok:
			return nil, Refuse("argument", "SPEC §8.5", "expectHead is a claim id (sha256:<hex>), not %q", in.ExpectHead)
		case !slices.Contains(head.Heads, want):
			moved = Refuse("scope.moved", "SPEC §8.5", "the head of scope %s is no longer %s but %s: read what was written since, then say again",
				in.Scope, want, strings.Join(head.Heads, ", "))
			if !in.UnlessSaid {
				return nil, moved
			}
		default:
			chain.Prev = want
		}
	}

	// replace: previous fills replaces with this signer's own previous claim (ADR-013 A1/A5, M2),
	// unless the request names one; the answer says which.
	var replacedPrev string
	if in.Template != "reproduces" && p.differs == nil && sets["replaces"] == "" {
		prev, perr := previousOwn(ctx, cfg, r, in.Template, in.Subject, signKey)
		if perr != nil {
			return nil, Refuse("kernel", "", "finding the claim this one replaces: %v", perr)
		}
		if prev != "" {
			sets["replaces"], replacedPrev = prev, prev
		}
	}
	tr.Mark("the previous claim")
	annotateRefusal := func(err error) error {
		var changed *binaries.TemplateChanged
		if errors.As(err, &changed) {
			return Refuse("template.changed", "SPEC §8", "%s", changed.Reason)
		} else if col := (*binaries.TemplateCollision)(nil); errors.As(err, &col) {
			return Refuse("template.collision", "SPEC §8.1", "%s", col.Reason)
		}
		return Refuse("kernel", "", "nekton annotate failed: %v", err)
	}
	signer, err := r.NewClaimSigner()
	if err != nil {
		return nil, annotateRefusal(err)
	}
	u, err := signer.Build(ctx, in.Subject, in.Template, sets, signKey, chain, p.expect)
	if err != nil {
		return nil, annotateRefusal(err)
	}
	// Only when asked (SPEC §8.10): a repeat is found in the registry the claim goes to, under the lock.
	if in.UnlessSaid {
		repeatOf, err := newRepeats(ctx, r).of(u, in.Template, in.Subject, signKey)
		tr.Mark("the repeat (reads the own registry)")
		if err != nil {
			return nil, Refuse("kernel", "SPEC §8.10", "finding whether this key said the claim before: %v", err)
		}
		if repeatOf != "" {
			releaseClaims()
			return &SayResult{ClaimID: repeatOf, RepeatOf: repeatOf, Skipped: true, Confirmation: notSaidAgain(repeatOf),
				Subject: in.Subject, ResolvedFrom: resolvedFrom}, nil
		}
	}
	if moved != nil {
		return nil, moved
	}
	env, claimID, err := u.Sign()
	if err == nil {
		_, err = r.AddClaims([]core.Envelope{env})
	}
	releaseClaims()
	tr.Mark("sign and store")
	if err != nil {
		return nil, annotateRefusal(err)
	}
	stored := []string{claimID} // from here on a refusal says the claim is stored
	// The rest runs to its end whatever the caller cancels: a stored claim is committed (SPEC §6).
	ctx = AfterStored(ctx)

	// A claim carries the same configured evidence a foton does. A cockpit whose certificate rode
	// only on its fotons would say who produced a result and leave who VOUCHED for it unattributed —
	// and a claim is exactly the record where that question is being asked.
	// The anchor, when the repository anchors, follows it. Both are hooks the material and anchor modules
	// register (hooks.go).
	anchored, err := runHooks(ctx, cfg, r, claimID, recordhook.Claim)
	if err != nil {
		f := recordhook.FailureOf("hook", err)
		return nil, refuseStored(stored, nil, f.Code, f.Clause, "%v", err)
	}

	registryPaths := []string{config.Rel("nekton")}
	// The bytes of the files the claim is about are kept with it (B11): the subject's, compared with the
	// hash it was signed as, and the file fields'.
	var keepPaths []string
	keepWant := map[string]string{}
	if resolvedFrom != "" {
		keepPaths = append(keepPaths, resolvedFrom)
		keepWant[resolvedFrom] = in.Subject
	}
	if set, err := r.Templates(); err == nil {
		keepPaths = append(keepPaths, fileFieldPaths(set, in.Template, sets)...)
	}
	if beforeKeep != nil {
		beforeKeep()
	}
	// The own registry is opened once here, after the claim and its evidence are stored, and the read-back
	// below (confirmSay) reads the same open: one open of the store per say, not one per step.
	own, _ := r.OwnClaims()
	kept, keptShared := keepSigned(ctx, cfg, keepPaths, keepWant, signedHashes(own, claimID))
	tr.Mark("keep the files (opens the own registry)")
	// The refs are looked up in the own registries now, through the same open; an id they do not hold is
	// looked up in the federation sources beside the commit and push below (SPEC §8).
	refsFound := lookUpRefs(ctx, cfg, r, refs)
	if len(refs) > 0 {
		tr.Mark("the refs (own registries)")
	}
	// A store or record directory that is there is committed whether or not this say wrote to it: an earlier
	// say whose commit met git's lock left its bytes or record uncommitted, and the next say carries them, as it
	// carries that say's claim (kton-review F1 on #442).
	if keptShared || dirExists(cfg.BlobsDir) {
		registryPaths = append(registryPaths, config.Rel("blobs"))
	}
	// What was kept is recorded beside the claim, so a reader who did not make this say learns its files
	// (SPEC §8): the shared record, with the files git tracks only, is committed with it.
	if recordKept(ctx, cfg, claimID, kept, keepWant) || dirExists(cfg.KeptDir) {
		registryPaths = append(registryPaths, config.Rel("kept"))
	}
	if cfg.Raw.Union.Publish {
		written, uerr := show.WriteUnion(ctx, cfg)
		if uerr != nil {
			return nil, refuseStored(stored, nil, "union", "", "the claim was registered but publishing the union failed: %v", uerr)
		}
		registryPaths = append(registryPaths, written...)
	}
	message := ClaimMessage(r, in.Template, in.Subject, in.Fields)
	if p.differs != nil {
		message = differsMessage(in.Subject, p.differs)
	}
	_, persistWarning, recordsPending, perr := persistStrictWarned(ctx, cfg, registryPaths, message)
	tr.Mark("persist (commit, push)")
	pending, err := PendingIfBusy(perr, "the claim "+claimID)
	if err != nil {
		return nil, refuseStored(stored, nil, StoreCode(err), "", "git commit/push of the claim registry failed: %v", err)
	}
	if pending == nil {
		pending = recordsPending // what the plankton branch still lacks (ADR-034)
	}

	// The claim went into this repository's own registry, so that is where it is confirmed: reading the
	// union fetched and joined every federation source for a check none of them can answer (T12).
	confirmation, waitingOn, err := confirmSay(ctx, r, claimID, in.Subject, tr)
	if err != nil {
		return nil, err
	}
	if refsFound.sources != nil {
		refsFound.wait()
		tr.Mark("the refs (sources, beside the push)")
	}

	out := SayResult{
		ClaimID:      claimID,
		Level:        p.level,
		Confirmation: confirmation,
		WaitingOn:    waitingOn,
		Subject:      in.Subject,
		ResolvedFrom: resolvedFrom,
		Pending:      pending,
		Replaces:     replacedPrev,
		Kept:         kept,
		Warnings:     refsFound.warnings(refs),
		Differs:      p.differs,
	}
	if persistWarning != "" {
		out.Warnings = append(out.Warnings, persistWarning)
	}
	out.Via, out.ViaFrom = reproducedVia, reproducedViaFrom
	if anchored.RekorUUID != "" {
		out.RekorLogIndex, out.RekorUUID = anchored.RekorLogIndex, anchored.RekorUUID
	}
	if chain != nil {
		out.Chain = &ChainPosition{
			Scope: chain.Scope, Prev: chain.Prev,
			Length: head.ChainLength, Heads: head.Heads, Unresolved: head.Unresolved,
		}
		var other bool
		trusted, _ := binaries.TrustKeys(cfg, "") // a tier that cannot be read verifies no signer: headSigner ""
		out.Chain.HeadSigner, other = headSignerOf(head, chain.Scope, chain.Prev, signKey, trusted)
		if other {
			out.Chain.Warning = otherWriterWarning(in.Scope, chain.Prev, out.Chain.HeadSigner, declaredSignerOf(head, chain.Prev), waitingOn)
		}
		out.Chain.Branch, out.Chain.Seeded = dflt.Branch, dflt.Seeded
	}
	return &out, nil
}

// confirmSay checks that a claim a say just signed registered, and says how. The manual workflow confirms a
// claim by querying it back rather than trusting the write; the cockpit does the same, so a claim that
// signed but never registered is not reported as success.
//
// The own registry answers first. A claim chained onto a predecessor that only a federation source holds (a
// teammate's claim as the scope's head, a seed from a source) is held there deferred and stays out of about,
// so only then is the union of the own registry and the sources read, in place: it resolves the claim, and
// the answer says what it waits for.
func confirmSay(ctx context.Context, r *binaries.Runner, claimID, subject string, tr *trace.T) (confirmation, waitingOn string, err error) {
	claims, err := r.OwnAbout(subject)
	tr.Mark("confirm (reads the own registry)")
	if err != nil {
		return "", "", refuseStored([]string{claimID}, nil, "kernel", "", "claim was recorded but confirmation query (nekton about) failed: %v", err)
	}
	for _, c := range claims {
		if c.ID == claimID {
			return fmt.Sprintf("registered: nekton reports %s among the %d claim(s) this repository holds about %s", claimID, len(claims), subject), "", nil
		}
	}
	waiting, deferred, err := r.OwnDeferred(claimID)
	if err != nil {
		return "", "", refuseStored([]string{claimID}, nil, "kernel", "", "claim was recorded but this repository's registry cannot be read: %v", err)
	}
	if !deferred {
		return "", "", Refuse("claim.not-registered", "",
			"claim %s was signed but is not among the %d claim(s) this repository's registry holds about %s, and the registry does not hold it deferred either — it did not register",
			claimID, len(claims), subject)
	}
	held, uerr := r.UnionResolves(ctx, claimID)
	resolved := held[claimID]
	tr.Mark("confirm (reads the federation)")
	if uerr != nil || !resolved {
		why := "no registry of the federation holds it"
		if uerr != nil {
			why = fmt.Sprintf("the federation could not be read: %v", uerr)
		}
		// The own registry holds the claim: it IS stored, and resolves once the federation is back. That
		// is not "did not register" (G1-rev): the confirmation is what is missing.
		return "", "", refuseStored([]string{claimID}, []string{claimID}, "claim.unconfirmed", "SPEC §8.5",
			"claim %s was signed and is stored in this repository's registry, but it waits for its predecessor in scope %s and %s — it is not confirmed; it resolves once the federation is readable again",
			claimID, waiting, why)
	}
	return fmt.Sprintf("registered: %s is held in this repository's registry waiting for its predecessor in scope %s, which the federation holds, and the union of the registries resolves it", claimID, waiting), waiting, nil
}

// reproductionVia picks the normaliser a reproduces comparison is offered, in this order: the one
// the call names; the one that comes with the environment class of the run being reproduced, found
// in an installed package's spectrum (MH 11.11.: the normaliser comes with the environment, not
// with the project); the repo's reproduction.normalizer. The second value says which it was.
func reproductionVia(ctx context.Context, cfg *config.Config, r *binaries.Runner, in SayRequest) (string, string, error) {
	if in.Via != "" {
		return in.Via, "call", nil
	}
	if class := subjectEnvironment(ctx, r, in); class != "" {
		pot, from, err := environmentNormalizer(ctx, cfg, class)
		if err != nil {
			return "", "", err
		}
		if pot != "" {
			return pot, "spectrum " + class + " in " + from, nil
		}
	}
	if n := cfg.Raw.Reproduction.Normalizer; n != "" {
		return n, "reproduction.normalizer", nil
	}
	return "", "", nil
}

// reproductionFields are the fields of a reproduces claim at level, reproduced by reproducedBy and compared
// through via. An L1 claim carries the normaliser it was compared under (kton SPEC §9, kton #362): a
// conforming reader rejects one that does not, so say refuses rather than sign it, when no normaliser is
// known or when the repository's reproduces template has no normalizer field (hasNormalizer false). An L0
// or L2 claim names none, even when one was offered: an L0 match never consulted it. The second value is
// why it was refused, "" when it was not.
func reproductionFields(level, reproducedBy, via string, hasNormalizer bool) (map[string]string, string) {
	sets := map[string]string{"level": level, "reproducedBy": reproducedBy}
	if level != "L1" {
		return sets, ""
	}
	if via == "" {
		return nil, "the reproduction reached L1, but no normaliser is known it was compared under, and an L1 " +
			"reproduces claim must name its normalizer (kton SPEC §9) — name one (via), or set reproduction.normalizer"
	}
	if !hasNormalizer {
		return nil, "the reproduction reached L1 through " + via + ", but this repository's reproduces template " +
			"has no normalizer field, and an L1 reproduces claim must name it (kton SPEC §9) — add " +
			"\"normalizer\": {\"type\": \"ref\", \"required\": false} to the fields of .kton/templates/reproduces.json " +
			"(cockpit init writes it so)"
	}
	sets["normalizer"] = via
	return sets, ""
}

// environmentNormalizer asks the packages module for the normaliser of an environment class. Without the
// module, an installed package could carry it, so a repository that has installed any refuses
// module.absent rather than silently change the reproduction level; one that has not falls back.
func environmentNormalizer(ctx context.Context, cfg *config.Config, class string) (string, string, error) {
	pk, err := linkedPkgs.get("say with an environment class")
	if err != nil {
		if _, serr := os.Stat(cfg.PackagesDir); serr == nil {
			return "", "", err
		}
		return "", "", nil
	}
	return pk.Normalizer(ctx, cfg, class)
}

// determineReproductionLevel runs the reproduction precondition itself (never trusting a
// self-declared level from the caller) and returns either the achieved level ("L0"/"L1") or, as
// its third return value, a non-empty error message. differs says the comparison ran and the outputs
// do not match (the substrate's verdict), as against a call that could not be compared or a level the
// repository's policy does not take.
func determineReproductionLevel(ctx context.Context, cfg *config.Config, r *binaries.Runner, in SayRequest) (level string, differs bool, errMsg string) {
	if in.SubjectOutputHash == "" || in.ReproducedOutput == "" || in.ReproducedFotonID == "" {
		return "", false, "reproduces requires subjectOutputHash, reproducedOutput, and reproducedFotonId"
	}

	candHash, err := r.Hash(ctx, in.ReproducedOutput)
	if err != nil {
		return "", false, "plankton hash of reproducedOutput failed: " + err.Error()
	}

	via := in.Via // chosen by reproductionVia

	verdict, err := r.Reproduces(ctx, in.SubjectOutputHash, candHash, via)
	if err != nil {
		return "", false, "plankton reproduces failed: " + err.Error()
	}
	if !verdict.Matched {
		return "", true, fmt.Sprintf(
			"reproduction precondition failed — the outputs do not match: %s does not reproduce %s",
			candHash, in.SubjectOutputHash)
	}
	// The level is plankton's own answer, read from a named field. It is never inferred from whether
	// --via was passed: byte-identical outputs are L0 even when a normalizer was offered, since
	// plankton checks ref == cand before consulting one — so inferring "L1 whenever via != \"\""
	// mislabels a genuine L0 in any repo with a default normalizer, and an L0 policy then rejects a
	// reproduction that was correct.
	achieved := verdict.Level
	if achieved == "" {
		return "", false, "plankton reported a match without a level, which is not an answer this can record"
	}

	if cfg.Raw.Reproduction.RequiredLevel == "L0" && achieved != "L0" {
		return "", false, fmt.Sprintf("this repo's policy requires L0; this reproduction only reached %s", achieved)
	}
	return achieved, false, ""
}

// SayIn writes a claim from an allowed template into a scope of this repository, through the same path
// say takes for its chain, signed with signKey (KeyAs; empty for the checkout's nekton_key). A scope
// this repository opened for an installation is the one signKey seeded. An empty scopeName takes the
// default as say does (ADR-031): unscoped, or the branch's scope, seeded here on first use and committed
// with what the caller commits next. The caller holds the claims lock (binaries.Runner.LockClaims).
// It writes no reproduces claim: its level and normalizer are what Say measures, never what a caller
// fills in (SPEC §8.2), so reproduces is refused as an argument.
func SayIn(ctx context.Context, cfg *config.Config, r *binaries.Runner, signKey, subject, template string,
	fields map[string]string, scopeName string) (string, error) {
	if template == "reproduces" || template == DiffersTemplate {
		return "", Refuse("argument", "SPEC §8.2", "SayIn writes no %s claim: Say runs the reproduction and records what it measured", template)
	}
	if signKey == "" {
		signKey = cfg.NektonKey
	}
	var (
		chain *binaries.Chain
		cerr  string
	)
	if scopeName == "" {
		dflt, err := DefaultScopeOf(ctx, cfg)
		if err != nil {
			return "", err
		}
		if dflt.Name != "" {
			id, _, err := findOrSeedScope(ctx, r, cfg, dflt.Name, signKey)
			if err != nil {
				return "", err
			}
			chain, _, _, cerr = chainOnto(ctx, r, id)
		}
	} else {
		chain, _, _, cerr = resolveChainOf(ctx, r, cfg, scopeName, signKey)
	}
	if cerr != "" {
		return "", Refuse("scope.unknown", "", "%s", cerr)
	}
	id, err := r.Annotate(ctx, subject, template, fields, signKey, chain)
	if err != nil {
		return "", Refuse("kernel", "", "nekton annotate failed: %v", err)
	}
	return id, nil
}

// resolveChain places this claim after the last statement of the configured scope that this
// registry holds, or returns nil when no scope is configured — the default, which leaves every
// claim standing on its own.
//
// It judges nothing about the chain's completeness, and that is the specification's rule rather
// than a preference. kton §7.4 makes ingest MONOTONE: a well-formed signed scoped statement is
// accepted "even if its `prev` is not yet resolvable (it may live in another source)", and the
// closed-world guarantee — that the chain reaches the seed without a gap — is a SEAL-VERIFICATION
// judgment over the resolved union of sources, evaluated when the seal is relied upon. kton §11 then
// says it outright: a reader MUST NOT generalize that closed-world rule to the open substrate.
//
// An earlier version of this function did exactly that, refusing to write when the scope was
// branched or held a claim whose prev was missing. Both refusals were wrong twice over: they
// generalized the sealed-world rule to ingest, and — because a scope id is public and anyone whose
// records reach this registry can name it — they handed anyone this repo mirrors from a veto over
// its own work. One claim from a key in no configured tier was enough to freeze writing.
//
// Where completeness IS judged is the read path: `cockpit_ask` with query "scope".
func resolveChain(ctx context.Context, r *binaries.Runner, cfg *config.Config, name string) (*binaries.Chain, *binaries.ScopeHead, bool, string) {
	return resolveChainOf(ctx, r, cfg, name, cfg.NektonKey)
}

// resolveChainOf is resolveChain with the key whose seed names an installation's scope first, the
// checkout's own key after it.
func resolveChainOf(ctx context.Context, r *binaries.Runner, cfg *config.Config, name, ownKey string) (*binaries.Chain, *binaries.ScopeHead, bool, string) {
	if name == "" {
		return nil, nil, false, ""
	}
	// An installation's scope is found by the seed of the key the claim is signed with (install --as
	// seeds it with that key), else by the checkout's own seed, as before --as.
	keys := []string{ownKey}
	if ownKey != cfg.NektonKey {
		keys = append(keys, cfg.NektonKey)
	}
	scope, why := scopeNamed(ctx, r, cfg, name, keys...)
	if why != "" {
		return nil, nil, false, why
	}
	return chainOnto(ctx, r, scope)
}

// chainOnto places a claim after the head of the scope with id scope, as resolveChain describes.
func chainOnto(ctx context.Context, r *binaries.Runner, scope string) (*binaries.Chain, *binaries.ScopeHead, bool, string) {
	head, viaKernel, err := scopeHead(ctx, r, scope)
	if err != nil {
		return nil, nil, false, fmt.Sprintf(
			"claims.scope names %s, but this repo's nekton registry cannot report its head: %v\n"+
				"A scope must be seeded and ingested here before claims can chain under it "+
				"(`nekton seed <name> --sign <key> --add`).", scope, err)
	}
	// With several heads the substrate's ordering is not a decision, so the pick is made
	// deterministic: the same work run twice lands on the same prev rather than on whichever head
	// came back first. Which head the scope's order should really follow is a seal-verification
	// question, and it is answered where seals are — on the read path, not here.
	heads := append([]string(nil), head.Heads...)
	sort.Strings(heads)
	return &binaries.Chain{Scope: scope, Prev: heads[0]}, head, viaKernel, ""
}

// scopeNamed is the scope a claim, a seal or a seed's parent names: a name in claims.scopes, else a scope
// this repository seeded under that name with one of keys, first key first. A scope opened by the operator
// (`scope seed`, `install`) needs no configuration entry; any other name is refused, listing the configured
// ones (SPEC §8.5). A scope id is not a name: the refusal says how to name one, whichever registry holds
// its seed. why is empty when the scope was found.
func scopeNamed(ctx context.Context, r *binaries.Runner, cfg *config.Config, name string, keys ...string) (id, why string) {
	id, configured, ok := cfg.ScopeID(name)
	if ok {
		return id, ""
	}
	for _, k := range keys {
		own, err := r.OwnScope(ctx, name, k)
		if err != nil {
			return "", err.Error()
		}
		if own != "" {
			return own, ""
		}
	}
	if _, isID := core.NormalizeContentHash(name); isID {
		// A scope seeded elsewhere (a federation source's) is named here first: a claim names its scope
		// by name, never by id, so a typo cannot quietly write somewhere else.
		return "", fmt.Sprintf("%s is a scope id, and a claim names its scope by name (SPEC §8.5). To write into it, "+
			"give it a name in claims.scopes (`cockpit config claims.scopes.<name> %s`, which keeps the scopes configured; "+
			"its seed may be held by a "+
			"federation source), or open a scope of your own under it: `cockpit scope seed <name> --parent %s`. "+
			"Configured here: %s", name, name, name, listOrNone(configured))
	}
	if len(configured) == 0 {
		return "", fmt.Sprintf(
			"this repo configures no claim scopes, so %q cannot be one of them. A scope is opened by an "+
				"operator (`nekton seed <name> --sign <key> --add --print-id`) and listed in claims.scopes; "+
				"a claim written without a scope stands on its own.", name)
	}
	// Named rather than matched as empty, for the reason SPEC §9.2 refuses an unknown filter value: a
	// typo that quietly wrote somewhere else, or nowhere, reads like a decision.
	return "", fmt.Sprintf("no claim scope named %q in this repo's config; it has: %s",
		name, strings.Join(configured, ", "))
}

func listOrNone(names []string) string {
	if len(names) == 0 {
		return "none"
	}
	return strings.Join(names, ", ")
}

// scopeHead reads the scope's head from the kernel: registry.ScopeHeads over the scope's file in the own
// registry and in every federation source. Where the kernel's answer is not the whole scope (an error, no
// seed held, an unreadable line) it reads the union, which is the same answer the slow way. The index is
// never consulted: it is a derived view that any local user may write to, and what a say signs onto must
// not depend on it (security round 11, A1/A2; ADR-022 D3 superseded).
func scopeHead(ctx context.Context, r *binaries.Runner, scope string) (*binaries.ScopeHead, bool, error) {
	if head, ok := r.KernelHead(ctx, scope); ok {
		return head, true, nil
	}
	head, err := r.Head(ctx, scope)
	return head, false, err
}
