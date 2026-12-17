package cockpit

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/kton-protocol/kton-cockpit/cockpit/backend"
	"github.com/kton-protocol/kton-cockpit/cockpit/show"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/container"
	"github.com/kton-protocol/kton-cockpit/internal/recordhook"

	"kton.dev/plankton/core"
)

// PublishRequest is cockpit_publish's argument shape — the "veröffentlichen" verb. The caller supplies
// plain repo-relative paths and the command that was run; the cockpit owns every permalink,
// commit, and signature.
type PublishRequest struct {
	// Kind is what is published: a foton (the default) or, with "ray", a potential extracted from
	// executions that already ran (ADR-006), described in Ray.
	Kind    string      `json:"kind,omitempty" jsonschema:"empty or foton for a result; ray for a potential extracted from executions that already ran"`
	Ray     *RayPublish `json:"ray,omitempty"`
	Inputs  []string    `json:"inputs,omitempty" jsonschema:"repo-relative paths this computation consumed"`
	Outputs []string    `json:"outputs,omitempty" jsonschema:"repo-relative paths this computation produced"`
	// OutputDir names a directory whose contents after the run ARE the outputs, instead of naming
	// them. It is only meaningful when this repo executes the command, because only then does the
	// cockpit know what the run produced rather than what the caller believed it would.
	//
	// The directory MUST be empty or absent beforehand, and publish refuses otherwise. That is what
	// makes the result deterministic, and it is the whole reason this is safe where "take everything
	// that changed" is not: output paths and hashes are COVERED, so a stale file left from an
	// earlier run would enter this record's identity and two identical runs would stop producing
	// the same foton. An empty dedicated directory has no such file in it.
	OutputDir string `json:"outputDir,omitempty" jsonschema:"a directory whose contents after the run are the outputs; requires execution, and must be empty beforehand"`
	// OutputsIn names a directory in which the run's outputs are whatever it created or changed,
	// except the inputs. It is the form for a step that reads and writes in one working directory
	// (cockpit run --dir): only the cockpit, which runs the command, can see what it produced.
	OutputsIn string `json:"outputsIn,omitempty" jsonschema:"a directory whose files the run created or changed (except the inputs) are the outputs; requires execution"`
	Cmd       string `json:"cmd,omitempty" jsonschema:"the exact command that was run to produce the outputs"`
	// Base is a repo-relative directory the work was done in. Inputs, outputs, outputDir and
	// outputsIn are then given relative to it, cmd is the command as run in it, and the record keys
	// its paths relative to it: the same call in two directories, or two repositories, is then the
	// same computation with the same action key. Where base was is not part of the record (the
	// locators still say where the bytes live). A path that leaves base is refused, since a record's
	// paths may not escape upward (kton §6.1); a call that reads above its directory needs a base
	// that holds everything it touches.
	Base string `json:"base,omitempty" jsonschema:"a repo-relative directory the work ran in; paths and cmd are relative to it, and so is the record, so the same call elsewhere has the same action key"`
	// Corpus lists nekton claim or plankton foton refs (sha256:...) that this result's own
	// reasoning drew on as its basis. When set, the cockpit records a small corpus manifest file
	// as an extra foton input, so the reasoning-as-basis is itself a registered foton whose
	// inputs are the touched nektons — never a silent re-attestation ("Lake bleibt Lake"). An entry is
	// a whole id (sha256: and 64 hex digits) or an IRI; anything else is refused (SPEC §7.1).
	Corpus []string `json:"corpus,omitempty" jsonschema:"nekton claim or plankton foton refs (whole ids: sha256: and 64 hex digits) or IRIs this reasoning drew on as its basis, if any"`
	// NoModuleCorpus turns off what linked modules propose as the corpus when Corpus is empty (ADR-032,
	// SPEC §7.1), so the record names exactly the corpus the caller stated: none. A given Corpus is signed
	// as given whatever this says; the modules are not asked then either.
	NoModuleCorpus bool `json:"noModuleCorpus,omitempty" jsonschema:"true: sign no corpus a module proposes; the record's corpus is exactly the corpus given (none when empty)"`
	// EnvRef names the execution environment this work actually ran in — the container image, nix
	// store path, or run-server id. It is per-call because it varies per call: a session can work
	// across many containers, so no configured value could be right for all of them.
	//
	// Like Cmd, it is attested rather than proven. A foton is a signed statement — "I ran this
	// command, in this environment, on these inputs, producing these outputs" — where the hashes
	// make inputs and outputs checkable and the command and environment are what the signer vouches
	// for. plankton says as much of the command: it RECORDS it, and never runs it. Treating the
	// command that way and the environment differently would be an inconsistency, not a safeguard.
	EnvRef string `json:"envRef,omitempty" jsonschema:"the execution environment this ran in, digest-pinned: oci://<image>@sha256:<digest>, a nix store path, or a run-server id"`
	// Environment names the environment class (an env-spectrum id, ADR-010) the work ran under. It is
	// per call for the reason EnvRef is: the class belongs to the tool that ran, and one session or
	// recorder runs several tools. Omitted, the repo's environment.spectrum is used. Like EnvRef it is
	// attested, and it is covered: it is part of the record's identity.
	Environment string `json:"environment,omitempty" jsonschema:"optional: the environment class (env-spectrum id, sha256:<64 hex>) the work ran under; the repo's environment.spectrum when omitted"`
	// Declared says the step was not recorded as it ran but declared afterwards: "hand" (written by a
	// person, as in the recorder's story editor) or "heuristic:<name>" (inferred by the named heuristic).
	// It is signed into the record and part of its identity; absent, its signer did not declare it, which
	// alone does not say it was observed (MH, 21.11.; kton-review K1 on kton #292).
	// A declared step is recorded, never run.
	Declared string `json:"declared,omitempty" jsonschema:"optional: hand, or heuristic:<name>, for a step declared afterwards rather than recorded as it ran"`
	// Conditions mark the result conditional (kton SPEC §6.2): it depended on state the record cannot pin
	// (a host, a database, the network), so it is verifiable by hash but never counts as a reproduction.
	// They are written as the foton's protocol.conditions exactly as `plankton author --condition` writes
	// them; the kernel's rules apply and the cockpit adds none. Covered: part of the record's identity and
	// action key. An empty list is no conditions.
	Conditions []core.Condition `json:"conditions,omitempty" jsonschema:"optional: what this result depended on that the record cannot pin, each {kind, ref?} (e.g. {kind: host, ref: <the VM>}); marks the foton conditional (kton SPEC §6.2)"`
	// Regenerable names inputs, each one of Inputs, that the record names by hash but that are not
	// committed and get no locator: files whose bytes anyone holding the repository writes again exactly,
	// such as the folder of a git range (ADR-030), so committing them would add nothing a reproduction
	// needs. Go only: a caller that stages such files says so (workflowmod).
	Regenerable []string `json:"-"`
	// HashOnly names inputs, each one of Inputs, that the record names by hash but that are not committed and get
	// no locator, as Regenerable's are, without Regenerable's claim: nobody says anyone holding the repository can
	// write the bytes again. A file the caller keeps out of the repository (one git ignores, data that is not to be
	// shared) is named by what it was, and whoever wants to check the record must get the bytes some other way.
	// Nothing about it is written into the record; it is what it would be with the file committed, less the
	// locator (SPEC §7.1). A person may want it as much as a module, so it is on every surface (--hash-only).
	HashOnly []string `json:"hashOnly,omitempty" jsonschema:"optional: inputs (each one of inputs) the record names by hash that are not committed and get no locator, e.g. git-ignored files; the record says nothing of where their bytes are"`
	// Claims are claims about the foton this publish records (SPEC §7.9): a description, a rationale, what the
	// step is based on. Each is what say takes, without a subject: the subject is the new foton. They are
	// checked before anything runs or is written, signed once the foton is, and committed in the foton's commit,
	// their text in its message, so a step is two commits: its files, then its foton with its words.
	Claims []PublishClaim `json:"claims,omitempty" jsonschema:"optional: claims about the foton this publish records, each {template, fields, scope?, as?, ...} as say takes them without a subject; signed after the foton and committed with it, their text in the commit message"`
	// Heading is the words a step's two commits are headed with ("files: <heading>", "kton: <heading>"): its first
	// line, escaped and cut at 72 characters (SPEC §7.4). Omitted, the first claim with text heads them, else the
	// command. The cockpit names no template: a caller that wants the description there says so here.
	Heading string `json:"heading,omitempty" jsonschema:"optional: the words the step's commits are headed with (files: <heading>, kton: <heading>), first line, cut at 72 characters; omitted, the first claim's text, else the command"`
}

// PublishClaim is one claim about the foton a publish records (SPEC §7.9): a say request whose subject is the
// new foton. The fields mean what SayRequest's of the same name mean.
type PublishClaim struct {
	Template        string            `json:"template" jsonschema:"the claim template name (must be in this repo's allowed-templates config); not reproduces"`
	Fields          map[string]string `json:"fields,omitempty" jsonschema:"template field values"`
	Scope           string            `json:"scope,omitempty" jsonschema:"optional: the name of a configured claim scope to chain this claim into; omitted, as say: unscoped, or the branch's scope when claims.defaultScope is branch"`
	As              string            `json:"as,omitempty" jsonschema:"optional: sign as this key of identity.keyring (<name>-claims.key), which must be in a trust tier"`
	ExpectTemplate  string            `json:"expectTemplate,omitempty" jsonschema:"optional: the sha256 of the template's bytes you showed; refused (template.changed) if the template is another"`
	ExpectPredicate string            `json:"expectPredicate,omitempty" jsonschema:"optional: the predicate (full IRI) say --json listed for the template; refused (template.changed) if it now resolves to another"`
	ExpectRevision  string            `json:"expectRevision,omitempty" jsonschema:"optional: the package revision the template came from when you showed it; refused (template.changed) if it comes from another"`
	UnlessSaid      bool              `json:"unlessSaid,omitempty" jsonschema:"optional: do not sign the claim when this key already said the same about the foton (a foton that already was a record here)"`
}

// newFoton stands for the foton a publish records while its claims are checked, before it exists.
const newFoton = "sha256:0000000000000000000000000000000000000000000000000000000000000000"

// sayRequest is the claim as say takes it, about subject.
func (pc PublishClaim) sayRequest(subject string) SayRequest {
	return SayRequest{Subject: subject, Template: pc.Template, Fields: pc.Fields, Scope: pc.Scope, As: pc.As,
		ExpectTemplate: pc.ExpectTemplate, ExpectPredicate: pc.ExpectPredicate, ExpectRevision: pc.ExpectRevision,
		UnlessSaid: pc.UnlessSaid}
}

// ParseCondition reads one condition as `plankton author --condition` does: KIND or KIND=REF, split
// at the first "=", and a kind is required.
func ParseCondition(arg string) (core.Condition, error) {
	kind, ref, _ := strings.Cut(arg, "=")
	if kind == "" {
		return core.Condition{}, fmt.Errorf("--condition wants KIND or KIND=REF (e.g. database=prod-db), got %q", arg)
	}
	return core.Condition{Kind: kind, Ref: ref}, nil
}

// declaredForm is what Declared may say.
var declaredForm = regexp.MustCompile(`^(hand|heuristic:[A-Za-z0-9][A-Za-z0-9._-]*)$`)

type PublishResult struct {
	FotonID string `json:"fotonId,omitempty"`
	// Ray reports a published ray; set only for kind "ray".
	Ray *RayResult `json:"ray,omitempty"`
	// omitempty matters here, not just for tidiness: without it, jsonschema-go marks this field
	// required, and a nil map (the zero value returned on any error path) marshals to JSON null —
	// which then fails the SDK's own output-schema validation with a confusing "type: null, want
	// object" error that masks whatever the real error was.
	OutputHashes map[string]string `json:"outputHashes,omitempty"`
	// Revision is the backend's name for what the call persisted (git: the commit sha), empty when
	// nothing was. Locators are where each file's bytes can be fetched, pinned to that revision.
	Revision string            `json:"revision"`
	Locators map[string]string `json:"locators,omitempty"`
	// Environment reports which execution environment this foton pinned, if any.
	Environment string `json:"environment,omitempty"`
	EnvRef      string `json:"envRef,omitempty"`
	// Conditions are the recorded foton's protocol.conditions, as the registry holds them; empty for an
	// unconditional foton.
	Conditions []core.Condition `json:"conditions,omitempty"`
	// ExecutedIn names the image the cockpit ran the command in, when this repo is configured to
	// run rather than record. Empty means the command was run elsewhere and only recorded here —
	// in which case envRef, if set, is the operator's assertion rather than an observation.
	ExecutedIn string `json:"executedIn,omitempty"`
	// NetworkAllowed reports that the run was NOT network-isolated. Surfaced deliberately: such a
	// run depended on something the foton does not pin, so its environment claim is weaker, and
	// whoever reads the result should see that rather than have to know the repo's config.
	NetworkAllowed bool `json:"networkAllowed,omitempty"`
	// Stdout is what the command printed, when the cockpit ran it.
	Stdout string `json:"stdout,omitempty"`
	// StdoutTruncated: the command printed more than the executor's limit (64 KiB) and Stdout holds
	// only the first part. Not part of the record; the record never held stdout.
	StdoutTruncated bool `json:"stdoutTruncated,omitempty"`
	// UnionPublished reports that this repo's aggregate was regenerated and committed alongside the
	// record, so the graph is reachable online without running `cockpit show`.
	UnionPublished bool `json:"unionPublished,omitempty"`
	// CoSigned means this work was already a record here — somebody else's run of the same thing,
	// for instance the reference run of an installed package — and this publish added its signature
	// to that record rather than writing one of its own. The stored record's locators are kept; the
	// permalinks above are where this repo's copies live, but the record does not carry them
	// (SPEC §7.7: a signature stands over the bytes it signed, and the kernel merges no others).
	CoSigned bool `json:"coSigned,omitempty"`
	// UndeclaredChanges lists files the run changed that this publish did not name as an input or an
	// output — reported only when the cockpit ran the command, since otherwise it has no way to know.
	//
	// Not an error: a temp file or a cache is legitimate, and a foton is not meant to describe every
	// byte a machine touched. But an OUTPUT produced and not declared is invisible without this —
	// the foton understates the work, nothing fails, and the omission surfaces much later as a chain
	// that does not join. It is also why the outputs are not simply taken from what changed: they
	// are COVERED, so incidental files would enter the foton's identity and two identical runs would
	// stop producing the same record.
	UndeclaredChanges []string `json:"undeclaredChanges,omitempty"`
	// RekorLogIndex and RekorUUID are where an independent witness recorded that this exact record
	// existed by that time. Present only when this repo anchors: a signature says who signed, not
	// when, and not that the signer did not later prefer a different record.
	RekorLogIndex int64  `json:"rekorLogIndex,omitempty"`
	RekorUUID     string `json:"rekorUuid,omitempty"`
	// ShareRejected means the record is durable here and not yet anywhere else: the push was
	// refused, often because somebody shared between this run starting and finishing (ShareReason
	// says what the store answered). Nothing is lost: `cockpit sync`, then publish again
	// or share by hand. Reported as its own field rather than as shared:false, because "this repo
	// does not share" and "this share was refused" call for different things from whoever reads it.
	ShareRejected bool `json:"shareRejected,omitempty"`
	// ShareReason is why sharing was refused, as the store said it.
	ShareReason string `json:"shareReason,omitempty"`
	// Persisted and Shared say what actually happened in the store, because both are configurable
	// (persist.commit, persist.share) and each changes what the locators are worth. Not persisted
	// means there are none: the revision one would pin does not exist. Persisted but not shared
	// means they are correct and will resolve once someone shares — but do not yet.
	Persisted bool `json:"persisted"`
	Shared    bool `json:"shared"`
	// Pending is set when the record is signed and stored but its registry commit met the
	// repository's lock (store.busy): Persisted is then false, and the next write commits it. A
	// caller must not publish it again.
	Pending *Pending `json:"pending,omitempty"`
	// Base echoes the directory the paths above are relative to, when the call gave one.
	Base string `json:"base,omitempty"`
	// CorpusFrom are the corpus entries a module proposed and this record signed (ADR-032), in the order
	// recorded: each with the module that proposed it, its rule and what it says. The record itself holds
	// only the ids. Empty when the caller gave the corpus or turned the proposals off.
	CorpusFrom []CorpusSource `json:"corpusFrom,omitempty"`
	// Claims answer the request's claims about the foton, in the order asked, each as say answers it
	// (SPEC §7.9). They are in the foton's commit (Revision).
	Claims []SayResult `json:"claims,omitempty"`
}

func (c *Cockpit) Publish(ctx context.Context, in PublishRequest) (*PublishResult, error) {
	cfg, err := config.Load(ctx, c.dir())
	if err != nil {
		return nil, Refuse("binding", "SPEC §5", "%v", err)
	}
	if !cfg.Raw.Verbs.Publish {
		return nil, Refuse("verb.disabled", "SPEC §6", "publish is disabled by this repo's cockpit.config.json")
	}
	if err := recordhook.Preflight(cfg); err != nil {
		return nil, ModuleAbsentRefusal(err)
	}
	if err := checkCorpusRefs(ctx, cfg, in.Corpus); err != nil {
		return nil, err
	}
	switch in.Kind {
	case "", "foton":
	case "ray":
		if len(in.Claims) > 0 {
			return nil, Refuse("argument", "SPEC §7.9", "claims go with a foton; say them about the ray once it is published")
		}
		if in.Heading != "" {
			return nil, Refuse("argument", "SPEC §7.4", "a heading heads a step's commits; a ray has none of its own")
		}
		if len(in.Conditions) > 0 {
			return nil, Refuse("argument", "SPEC §7", "conditions mark a foton (kton SPEC §6.2), not a ray")
		}
		if len(in.HashOnly) > 0 {
			return nil, Refuse("argument", "SPEC §7.1", "hashOnly names inputs of a foton; a ray has none")
		}
		rays, err := linkedRays.get("publish ray")
		if err != nil {
			return nil, err
		}
		fmt.Fprintln(os.Stderr, `cockpit: publish {kind: "ray"} is an alias of cockpit ray extract for one release (ADR-036)`)
		return rays.Extract(ctx, cfg, in)
	default:
		return nil, Refuse("argument", "", "unknown kind %q (must be foton or ray)", in.Kind)
	}
	switch {
	case in.OutputDir != "" && len(in.Outputs) > 0:
		return nil, Refuse("argument", "", "publish takes either outputs or outputDir, not both")
	case in.Declared != "" && !declaredForm.MatchString(in.Declared):
		return nil, Refuse("argument", "SPEC §7", "declared is hand or heuristic:<name>, not %q", in.Declared)
	case in.Declared != "" && (in.OutputDir != "" || in.OutputsIn != ""):
		return nil, Refuse("argument", "SPEC §7", "a declared step names its outputs: outputDir and outputsIn need a run, and a declared step is not run")
	case in.OutputDir != "" && !cfg.Raw.Execution.Enabled():
		return nil, Refuse("execution.not-configured", "SPEC §10",
			"outputDir needs this repo to run the command (execution.image is not configured) — "+
				"without that the cockpit never sees the run and cannot know what it produced")
	case in.OutputDir == "" && in.OutputsIn == "" && len(in.Outputs) == 0:
		return nil, Refuse("argument", "", "publish requires at least one output path, or outputDir, or outputsIn")
	}
	if in.Cmd == "" {
		return nil, Refuse("argument", "", "publish requires cmd (the command that produced the outputs)")
	}
	// From here on every path is repo-relative, as persisting, locating and the path checks need;
	// only the record (and the answer) see them relative to base again.
	base, err := resolveBase(cfg, &in)
	if err != nil {
		return nil, Refuse("base", "SPEC §7.8", "%v", err)
	}

	envRef, envErr := resolveEnvRef(cfg, in.EnvRef)
	if in.Declared != "" {
		// A declared step did not run: no environment the cockpit or the configuration would vouch for
		// it ran in. Only what the caller asserts is recorded (kton-review D1 on #220).
		envRef, envErr = in.EnvRef, ""
		if in.EnvRef != "" {
			if err := config.ValidateEnvRef(in.EnvRef); err != nil {
				envErr = err.Error()
			}
		}
	}
	if envErr != "" {
		return nil, Refuse("env-ref", "SPEC §7.5", "%s", envErr)
	}
	class, classErr := resolveEnvironment(cfg, in.Environment)
	if classErr != "" {
		return nil, Refuse("environment", "SPEC §7.5", "%s", classErr)
	}

	r := binaries.New(cfg)
	// The foton key is opened before the command runs: a passphrase asked after a long run, or refused
	// after it, would cost the run (ADR-021 section 4).
	if err := UnlockKeys(r, cfg.PlanktonKey); err != nil {
		return nil, err
	}
	// The claims about the foton are checked as a batch's are, before anything runs or is written, and their
	// keys opened: a claim that would be refused refuses the publish with nothing run, written or committed.
	claims, claimsReady, err := preparePublishClaims(ctx, cfg, r, in.Claims)
	if err != nil {
		return nil, err
	}
	// The step's words, read from the request: both of its commits are headed by them (SPEC §7.4).
	words := make([]saidText, len(claims))
	for i, p := range claims {
		words[i] = saidText{Template: p.in.Template, Text: claimText(r, p.in.Template, p.in.Fields)}
	}
	allPaths := append(append([]string{}, in.Inputs...), in.Outputs...)
	for _, p := range in.Regenerable {
		if !slices.Contains(in.Inputs, p) {
			return nil, Refuse("argument", "SPEC §7.5", "regenerable %s is not one of the inputs", p)
		}
	}
	for _, p := range in.HashOnly {
		if !slices.Contains(in.Inputs, p) {
			return nil, Refuse("argument", "SPEC §7.1", "hash-only %s is not one of the inputs", p)
		}
	}

	// a session only gets three narrow verbs; the cockpit owns key hygiene — but without this check,
	// publish is a general "commit and push any path in this repo" primitive, since git itself
	// doesn't care whether a staged path is a signing key. Validate every input/output path BEFORE
	// touching git or plankton at all, and report every denied path at once (not just the first),
	// so a retry can fix everything in one pass.
	//
	// It runs before the container too, and that ordering is the point once this repo executes: a
	// run is the first thing that touches anything, so a path denied here is denied before a
	// command has had the chance to act on it.
	var denied []string
	for _, p := range allPaths {
		if verr := ValidatePublishPath(cfg, p); verr != nil {
			denied = append(denied, verr.Error())
		}
	}
	if len(denied) > 0 {
		return nil, Refuse("path.denied", "SPEC §7.3", "publish refused %d path(s):\n%s", len(denied), strings.Join(denied, "\n"))
	}

	// What the modules propose as the corpus, when the caller named none (ADR-032): asked before anything
	// runs or is written, so a refusal costs neither a run nor a commit. From here on it is the corpus.
	var corpusFrom []CorpusSource
	if len(in.Corpus) == 0 && !in.NoModuleCorpus {
		if corpusFrom, err = moduleCorpus(ctx, cfg, in); err != nil {
			return nil, err
		}
		for _, e := range corpusFrom {
			in.Corpus = append(in.Corpus, e.ID)
		}
	}

	// When this repo runs rather than records, the command executes BEFORE anything is committed:
	// the outputs do not exist until it has. A failed run is a failed publish — a foton describing
	// whatever a failed run left behind would assert work that never completed.
	var ran *container.Result
	var undeclared []string
	if in.OutputsIn != "" && (in.OutputDir != "" || len(in.Outputs) > 0) {
		return nil, Refuse("argument", "", "publish takes outputs, outputDir or outputsIn — one of them")
	}
	if in.OutputsIn != "" && !cfg.Raw.Execution.Enabled() {
		return nil, Refuse("execution.not-configured", "SPEC §10",
			"outputsIn needs the cockpit to run the command (execution.image): only the party that runs it sees what it wrote")
	}
	if in.OutputDir != "" {
		existing, derr := filesUnder(cfg.RepoRoot, in.OutputDir)
		if derr != nil {
			return nil, Refuse("io", "", "outputDir %s: %v", in.OutputDir, derr)
		}
		if len(existing) > 0 {
			return nil, Refuse("output-dir.not-empty", "SPEC §10",
				"outputDir %s is not empty (%d file(s), e.g. %s) — empty it first.\n"+
					"A file left there by an earlier run would become an output of THIS record, and "+
					"output paths and hashes are part of a foton's identity, so the same work would "+
					"stop producing the same record.", in.OutputDir, len(existing), existing[0])
		}
	}

	if cfg.Raw.Execution.Enabled() && in.Declared == "" {
		// Snapshotted around the run so the declaration can be held against what actually happened.
		// This is the only point where that is possible: when the cockpit does not run the command,
		// it has no idea what the command touched.
		before, serr := container.TakeSnapshot(cfg.RepoRoot)
		if serr != nil {
			return nil, Refuse("io", "", "could not read the working tree before the run: %v", serr)
		}

		ran, err = container.Run(ctx, cfg, inBase(base, in.Cmd), stepPaths(base, in))
		if err != nil {
			return nil, Refuse("execution.failed", "SPEC §10", "%v", err)
		}
		// An executor without an image says what it ran in only once it has run (ADR-028).
		if cfg.Raw.Execution.NeedsNoImage() {
			if envRef, envErr = ranIn(ran.Image, in.EnvRef); envErr != "" {
				return nil, Refuse("env-ref", "SPEC §7.5", "%s", envErr)
			}
		}
		// The tree after the run, with what the executor reports the command deleted counted as gone.
		afterRun := func() (container.Snapshot, error) {
			s, err := container.TakeSnapshot(cfg.RepoRoot)
			return s.Without(ran.Removed), err
		}
		if in.OutputDir != "" {
			produced, derr := filesUnder(cfg.RepoRoot, in.OutputDir)
			if derr != nil {
				return nil, Refuse("io", "", "reading outputDir %s after the run: %v", in.OutputDir, derr)
			}
			if len(produced) == 0 {
				return nil, Refuse("execution.no-output", "SPEC §10",
					"the command succeeded in %s but wrote nothing to %s — a record of a run that "+
						"produced no output asserts work with no result",
					ran.Image, in.OutputDir)
			}
			in.Outputs = produced
		}
		if in.OutputsIn != "" {
			after, serr := afterRun()
			if serr != nil {
				return nil, Refuse("io", "", "could not read the working tree after the run: %v", serr)
			}
			prefix := strings.TrimSuffix(filepath.ToSlash(in.OutputsIn), "/") + "/"
			for _, p := range before.ChangedSince(after, in.Inputs) {
				if strings.HasPrefix(p, prefix) && !strings.HasSuffix(p, " (removed)") {
					in.Outputs = append(in.Outputs, p)
				}
			}
			if len(in.Outputs) == 0 {
				return nil, Refuse("execution.no-output", "SPEC §10",
					"the command succeeded in %s but created or changed nothing in %s besides its inputs",
					ran.Image, in.OutputsIn)
			}
		}
		for _, o := range in.Outputs {
			if _, statErr := os.Stat(filepath.Join(cfg.RepoRoot, o)); statErr != nil {
				return nil, Refuse("execution.no-output", "SPEC §10",
					"the command succeeded in %s but produced no %s — publish declares outputs that must exist afterwards",
					ran.Image, o)
			}
		}

		after, serr := afterRun()
		if serr != nil {
			return nil, Refuse("io", "", "could not read the working tree after the run: %v", serr)
		}
		undeclared = before.ChangedSince(after, append(append([]string{}, in.Inputs...), in.Outputs...))
	}

	// Outputs found by running (outputDir, outputsIn) were not known when allPaths was built above,
	// so they were neither committed nor located: a run's result was recorded by hash only, and a
	// peer could get its bytes by nothing but re-running it. They join allPaths here, after the same
	// path check every named path passed.
	if in.OutputDir != "" || in.OutputsIn != "" {
		for _, o := range in.Outputs {
			if verr := ValidatePublishPath(cfg, o); verr != nil {
				return nil, Refuse("path.denied", "SPEC §7.3", "the run wrote %v", verr)
			}
			allPaths = append(allPaths, o)
		}
	}

	// A corpus entry is a record this result STANDS ON, so this repo's bar for standing on someone
	// else's work applies here and nowhere else. Checked before anything is written: a publish that
	// failed this after committing would leave the basis recorded and the conclusion refused.
	if len(in.Corpus) > 0 && cfg.Raw.Reproduction.MinReproductions > 0 {
		if msg := checkCorpusCorroboration(ctx, cfg, r, in.Corpus); msg != "" {
			return nil, Refuse("corpus.uncorroborated", "SPEC §8.4", "%s", msg)
		}
	}

	var corpusPath string
	if len(in.Corpus) > 0 {
		corpusPath = filepath.Join(base, "corpus", fmt.Sprintf("%s-%d.json", cfg.Identity.SessionID, time.Now().UnixNano()))
		abs := filepath.Join(cfg.RepoRoot, corpusPath)
		if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
			return nil, Refuse("io", "", "could not create corpus manifest dir: %v", err)
		}
		b, _ := json.MarshalIndent(map[string]any{"corpus": in.Corpus}, "", "  ")
		if err := os.WriteFile(abs, b, 0o644); err != nil {
			return nil, Refuse("io", "", "could not write corpus manifest: %v", err)
		}
		allPaths = append(allPaths, corpusPath)
	}

	// A rejected push is NOT a failed publish. The commit is made, its sha is real, and the
	// permalinks built from it will resolve the moment somebody pushes — so the record is still
	// worth writing, and throwing it away also throws away the container run that produced it.
	// A regenerable or hash-only input passed the path check above with every other path; it is recorded by
	// hash and left out of the commit, and so gets no locator (ADR-030, SPEC §7.1).
	allPaths = slices.DeleteFunc(allPaths, func(p string) bool {
		return (slices.Contains(in.Regenerable, p) || slices.Contains(in.HashOnly, p)) && !slices.Contains(in.Outputs, p)
	})
	rev, err := Persist(ctx, cfg, allPaths, stepMessage("files", in.Heading, in.Cmd, words))
	if err != nil {
		return nil, Refuse(StoreCode(err), "", "git commit of inputs+outputs failed: %v", err)
	}
	shareRejected, shareReason := rev.Rejected, rev.Reason

	located := locators(cfg, rev, allPaths)
	fotonInputs := in.Inputs
	if corpusPath != "" {
		fotonInputs = append(append([]string{}, in.Inputs...), corpusPath)
	}

	authored, err := r.Author(ctx, binaries.AuthorInput{
		Base:    base,
		Inputs:  underBase(base, fotonInputs),
		Outputs: underBase(base, in.Outputs),
		Cmd:     in.Cmd,
		Located: locatedUnderBase(base, located),
		SignKey: cfg.PlanktonKey,
		// Both are COVERED and both are attested, as the command is: see resolveEnvRef and
		// resolveEnvironment for when the caller names them and when the cockpit does.
		Environment: class,
		EnvRef:      envRef,
		Declared:    in.Declared,
		Conditions:  in.Conditions,
	})
	if err != nil {
		return nil, Refuse("kernel", "", "plankton author failed: %v", err)
	}
	fotonID := authored.ID
	// The foton is in the registry: the rest runs to its end whatever the caller cancels, so a stored
	// record is committed and git is never killed mid-commit (SPEC §6).
	ctx = AfterStored(ctx)

	outputHashes := map[string]string{}
	for _, o := range in.Outputs {
		h, err := r.Hash(ctx, o)
		if err != nil {
			return nil, Refuse("kernel", "", "plankton hash %s failed: %v", o, err)
		}
		outputHashes[underBase(base, []string{o})[0]] = h
	}

	// Configured evidence is attached before anything is committed, for the same reason the anchor
	// is: material binds to the record's content address and is stored beside it, so a record and
	// the evidence about it belong in one commit. A later commit could be missing from a partial
	// share, and the record would then arrive stripped of what was meant to travel with it.
	//
	// The anchor is recorded before the registry commit, so the proof travels with the record it witnesses
	// rather than in a later commit that could be missing from a partial share. Both are hooks the
	// material and anchor modules register (hooks.go).
	anchored, err := runHooks(ctx, cfg, r, fotonID, recordhook.Foton)
	if err != nil {
		f := recordhook.FailureOf("hook", err)
		return nil, Refuse(f.Code, f.Clause, "%v", err)
	}

	// The claims about the foton are signed now that it has an id, and committed with it: the step is two
	// commits, its files and then its foton with its words, their text in the message (SPEC §7.9, SPEC §12.1).
	// The batch writes the union and calls commit once its claims are stored; a batch refused before that,
	// or whose every claim was a repeat, leaves the foton to the commit below.
	var (
		finalRev       backend.Revision
		pending        *Pending // the commit met the repository's lock (store.busy)
		recordsPending *Pending // what the plankton branch still lacks (ADR-034)
		committed      bool
		said           *SayBatchResult
		claimsErr      error
	)
	if len(claims) > 0 {
		for _, p := range claims {
			p.in.Subject = fotonID
		}
		said, claimsErr = sayBatch(ctx, cfg, r, claims, claimsReady, false,
			func(ctx context.Context, paths []string, _ []saidText) (*Pending, string, error) {
				committed = true
				rev, warning, records, perr := persistWarned(ctx, cfg, append([]string{config.Rel("plankton")}, paths...), stepMessage("kton", in.Heading, in.Cmd, words))
				finalRev, recordsPending = rev, records
				var err error
				pending, err = PendingIfBusy(perr, "the record "+fotonID+" and its claims")
				if pending == nil && err == nil {
					return recordsPending, warning, nil // the batch answers it as a say does (ADR-034)
				}
				return pending, warning, err
			})
		if committed && claimsErr != nil {
			return nil, withFoton(claimsErr, fotonID, finalRev.ID)
		}
	}
	if !committed {
		// The union is regenerated AFTER the foton is in the registry and committed in the same commit
		// as it, so a published aggregate is never one record behind the registry it summarises.
		registryPaths := []string{config.Rel("plankton")}
		if claimsErr != nil {
			// Claims the batch stored before it was refused go with the foton, as the next write would take them.
			registryPaths = append(registryPaths, config.Rel("nekton"))
			for _, dir := range []struct{ abs, rel string }{{cfg.BlobsDir, config.Rel("blobs")}, {cfg.KeptDir, config.Rel("kept")}} {
				if dirExists(dir.abs) {
					registryPaths = append(registryPaths, dir.rel)
				}
			}
		}
		if cfg.Raw.Union.Publish {
			written, uerr := show.WriteUnion(ctx, cfg)
			if uerr != nil {
				return nil, Refuse("union", "", "the foton was registered but publishing the union failed: %v", uerr)
			}
			registryPaths = append(registryPaths, written...)
		}

		// Publish does two SEPARATE commits — inputs+outputs first, then the signed registry entry,
		// since the foton can't be authored until its --located permalinks (anchored to the FIRST
		// commit) already exist. This second commit's sha is what the call returns: the first was
		// always one commit stale by the time Publish came back, and `git ls-remote origin HEAD`
		// disagreed with it. The foton's OWN embedded --located permalinks stay anchored to the first
		// commit — unavoidable, since authoring happens between the two — but the bytes are identical
		// in both, so they resolve either way.
		var perr error
		finalRev, recordsPending, perr = PersistRecords(ctx, cfg, registryPaths, stepMessage("kton", in.Heading, in.Cmd, words))
		if pending, err = PendingIfBusy(perr, "the record "+fotonID); err != nil {
			return nil, Refuse(StoreCode(err), "", "git commit/push of the registry failed: %v", err)
		}
		if claimsErr != nil {
			return nil, withFoton(claimsErr, fotonID, finalRev.ID)
		}
	}
	if finalRev.Rejected {
		shareRejected, shareReason = true, finalRev.Reason
	}
	finalSHA := finalRev.ID

	// finalSHA is empty when this repo does not commit: there is then no commit for a permalink to
	// pin, and returning HEAD instead would be worse than returning nothing — a locator pinned to a
	// commit that does not contain the bytes resolves to the wrong thing or to nothing.
	permalinks := map[string]string{}
	for _, p := range allPaths {
		if uri, ok := cfg.Backend.Locate(cfg.Repo, finalRev, p); ok {
			permalinks[underBase(base, []string{p})[0]] = uri
		}
	}

	out := PublishResult{
		FotonID:        fotonID,
		OutputHashes:   outputHashes,
		Revision:       finalSHA,
		Locators:       permalinks,
		Environment:    class,
		EnvRef:         envRef,
		Conditions:     authored.Conditions,
		Persisted:      cfg.Raw.CommitEnabled() && pending == nil,
		Shared:         cfg.Raw.ShareEnabled() && !shareRejected && pending == nil,
		ShareRejected:  shareRejected,
		ShareReason:    shareReason,
		Pending:        pending,
		UnionPublished: cfg.Raw.Union.Publish,
		CoSigned:       authored.CoSigned,
		Base:           base,
		CorpusFrom:     corpusFrom,
	}
	if said != nil {
		out.Claims = said.Claims
	}
	if pending == nil {
		// The record is on this branch; what the plankton branch still lacks (ADR-034) is pending there, and
		// changes neither persisted nor shared, which are about this branch.
		out.Pending = recordsPending
	}
	out.UndeclaredChanges = undeclared
	if anchored.RekorUUID != "" {
		out.RekorLogIndex, out.RekorUUID = anchored.RekorLogIndex, anchored.RekorUUID
	}
	if ran != nil {
		out.ExecutedIn = ran.Image
		out.NetworkAllowed = cfg.Raw.Execution.Network
		out.Stdout, out.StdoutTruncated = ran.Stdout, ran.StdoutTruncated
	}
	return &out, nil
}

// resolveEnvRef decides which execution environment this publish records.
//
// The caller names it, because only the caller knows: a session can work across many containers, so
// no configured value could be right for all of them. It is a claim, like the inputs, the outputs
// and the command already are — the caller names those too, and the cockpit only hashes the files it is
// pointed at. An omitted input would be a more consequential false statement than a wrong envRef,
// and nothing prevents that either. What makes any of it trustworthy is the signature, not a check
// the cockpit could not perform anyway.
//
// The one case the cockpit does not take a claim about is the one where it knows: when it ran the
// container itself, what it ran in is not open to argument.
//
// The second return value is a non-empty error message.
func resolveEnvRef(cfg *config.Config, supplied string) (envRef string, errMsg string) {
	if supplied != "" {
		if err := config.ValidateEnvRef(supplied); err != nil {
			return "", err.Error()
		}
	}
	if cfg.Raw.Execution.NeedsNoImage() {
		// Known once the command has run: Publish takes it from the executor (ranIn).
		return "", ""
	}
	if cfg.Raw.Execution.Enabled() {
		if supplied != "" && supplied != cfg.Raw.Execution.Image {
			return "", fmt.Sprintf(
				"envRef %s was supplied, but this repo runs the command itself in %s — the cockpit records "+
					"what it ran in, and will not record something else", supplied, cfg.Raw.Execution.Image)
		}
		return cfg.Raw.Execution.Image, ""
	}
	// Otherwise the call wins and the config is only a default, for repos whose environment nobody
	// names per call.
	if supplied != "" {
		return supplied, ""
	}
	return cfg.Raw.Environment.EnvRef, ""
}

// ranIn is the envRef of a run by an executor without an image: what the executor reports it ran
// in (executor.Result.Image, host:<hostname> for the host executor). A supplied envRef naming
// something else is refused, as it is where the cockpit runs in an image (SPEC §7.5).
//
// The second return value is a non-empty error message.
func ranIn(ran, supplied string) (string, string) {
	if ran == "" {
		return "", "the executor ran the command and did not say where — a record that names no environment the cockpit observed would be a guess"
	}
	if supplied != "" && supplied != ran {
		return "", fmt.Sprintf(
			"envRef %s was supplied, but this repo ran the command itself on %s — the cockpit records "+
				"what it ran in, and will not record something else", supplied, ran)
	}
	return ran, ""
}

// resolveEnvironment decides which environment class this publish records.
//
// The class belongs to the tool that ran (a NONMEM run is of the NONMEM spectrum, and the
// normaliser its reproductions are judged through comes with that spectrum), so a recorder that
// publishes for several tools names it per call. It is attested on the terms resolveEnvRef gives.
// When the cockpit runs the command itself in a repo that configures a class, that class is what
// it ran under, and another is refused.
//
// The second return value is a non-empty error message.
func resolveEnvironment(cfg *config.Config, supplied string) (string, string) {
	if supplied == "" {
		return cfg.Raw.Environment.Spectrum, ""
	}
	if err := config.ValidateSpectrum(supplied); err != nil {
		return "", strings.Replace(err.Error(), "environment.spectrum", "environment", 1)
	}
	if conf := cfg.Raw.Environment.Spectrum; cfg.Raw.Execution.Enabled() && conf != "" && supplied != conf {
		return "", fmt.Sprintf("environment %s was supplied, but this repo runs the command itself under "+
			"the class %s — the cockpit records what it ran under, and will not record something else", supplied, conf)
	}
	return supplied, ""
}

// checkCorpusRefs refuses a corpus entry that names nothing a reader could follow (SPEC §7.1): each is a
// record, claim or file named by its whole id (sha256: and 64 hex digits) or something named by IRI, as
// a ref field of say takes (SPEC §8). An empty entry, bare hex, a short id or other text would be written
// into the corpus manifest as it is and recorded as the basis of the result: a basis that links to
// nothing. A short id, or bare hex, that one record or claim of this repository's registry begins with
// is answered with that whole id, as say answers it; it is never completed in its place. Unlike a ref
// field of say, a CURIE is not taken: say hands its value to the kernel, which resolves it through the
// alias file and signs the IRI, while the corpus manifest is written by the cockpit as given and no
// kernel resolves it.
func checkCorpusRefs(ctx context.Context, cfg *config.Config, corpus []string) error {
	for i, v := range corpus {
		if err := checkCorpusRef(ctx, cfg, fmt.Sprintf("corpus entry %d = %q", i+1, v), v); err != nil {
			return err
		}
	}
	return nil
}

// checkCorpusRef is checkCorpusRefs for one entry, named in a refusal as what says.
func checkCorpusRef(ctx context.Context, cfg *config.Config, what, v string) error {
	if isRefValue(v) {
		// The entry is recorded as given, so a whole id must already be in the form a reader follows:
		// the kernel's normal form (lower-case sha256: and hex, nothing around it), never one it would
		// fold into that form (kton-review F1 on #619).
		if canon, ok := core.NormalizeContentHash(v); ok && canon != v {
			return Refuse("argument", "SPEC §7.1", "%s is not written as a whole id is recorded: write %s", what, canon)
		}
		return nil
	}
	return Refuse("argument", "SPEC §7.1", "%s is not a whole id (sha256: and 64 hex digits) or an IRI%s", what, fullIDHint(ctx, cfg, v))
}

// checkCorpusCorroboration requires every record the caller names as a basis to have been produced
// independently at least minReproductions times, counted by verified signature.
//
// It asks about the record's OUTPUT bytes rather than the record itself, because that is what
// reproduction means here: another party ran the work and arrived at the same bytes. Two signatures
// on one foton is exactly that (kton §6.3) — identical work is the same record, and the count is of
// distinct verified signers.
//
// The second return value is a non-empty error message.
func checkCorpusCorroboration(ctx context.Context, cfg *config.Config, r *binaries.Runner, corpus []string) string {
	want := cfg.Raw.Reproduction.MinReproductions
	for _, ref := range corpus {
		res, err := r.Reproductions(ctx, ref, "")
		if err != nil {
			return fmt.Sprintf(
				"this repo requires %d independent reproduction(s) before a record may be the basis of its "+
					"own work, and the count for %s could not be established: %v", want, ref, err)
		}
		if res.DistinctSigners < want {
			excluded := ""
			if res.ExcludedUntrusted > 0 {
				// The difference between "nobody reproduced this" and "somebody did, but nobody this
				// repo trusts" is the one a reader needs to act on.
				excluded = fmt.Sprintf(" (%d further producer(s) were signed by no key this repo trusts)",
					res.ExcludedUntrusted)
			}
			return fmt.Sprintf(
				"%s has %d verified independent reproduction(s)%s, and this repo requires %d before a "+
					"record may be the basis of its own work",
				ref, res.DistinctSigners, excluded, want)
		}
	}
	return ""
}

// ValidatePublishPath rejects a repo-relative path publish must never commit/push: an absolute or
// ..-escaping path, anything that could be parsed as a git command-line flag rather than a literal
// path, anything inside this repo's configured keys_dir, anything the backend keeps for itself (.git), this repo's own
// cockpit.config.json, or anything with a .key extension regardless of location (a floor of
// protection independent of keys_dir being configured correctly at all — see the "smaller" review
// item that config validation doesn't require keys_dir to be set). Comparisons are
// case-insensitive: this project develops on WSL/NTFS, a case-insensitive filesystem, where e.g.
// "KEYS/x" and "keys/x" name the same file regardless of what a case-sensitive string compare
// would conclude.
//
// Known, deliberately out of scope: this is a PATH check only, never a content check. Copying a
// key's bytes into an innocuously-named file (`cp keys/session-1.key data/results.csv`) and
// publishing that sails through untouched — closing that requires inspecting file content, a
// fundamentally different mechanism than a denylist. This fix closes the path-based hole Michael
// described; content-based exfiltration is a separate, unaddressed risk.
func ValidatePublishPath(cfg *config.Config, p string) error {
	if p == "" {
		return fmt.Errorf("empty path is not a valid publish path")
	}
	if filepath.IsAbs(p) {
		return fmt.Errorf("%q is an absolute path — publish only accepts repo-relative paths", p)
	}
	// gitops.CommitAndPush passes paths to `git add` with a "--" separator specifically so a path
	// starting with "-" can never be parsed as a flag (see that fix for the full rationale) — this
	// is the second, defense-in-depth layer: reject it here too, on both the raw string actually
	// passed to git and its cleaned form, so this check keeps working even if some future refactor
	// ever dropped the "--" or fed a cleaned path to git instead of the raw one.
	if strings.HasPrefix(p, "-") {
		return fmt.Errorf("%q looks like a command-line flag (starts with -), not a path — refusing", p)
	}
	// Pathspec magic (':(top).kton/local', ':/…') would name a path other than the one checked below.
	// git runs with literal pathspecs as well; this refuses it before git is reached.
	if strings.HasPrefix(p, ":") {
		return fmt.Errorf("%q starts with ':', which git reads as pathspec magic — refusing", p)
	}

	clean := filepath.ToSlash(filepath.Clean(p))
	if strings.HasPrefix(clean, "-") {
		return fmt.Errorf("%q looks like a command-line flag once cleaned (starts with -) — refusing", p)
	}
	if clean == ".." || strings.HasPrefix(clean, "../") {
		return fmt.Errorf("%q escapes the repository root (contains ..) — refusing", p)
	}
	// Defense in depth: confirm the cleaned path still resolves inside the repo root, in case some
	// traversal shape slips past the plain ".." prefix check above.
	rel, err := filepath.Rel(cfg.RepoRoot, filepath.Join(cfg.RepoRoot, clean))
	if err != nil {
		return fmt.Errorf("%q could not be resolved against the repository root: %v", p, err)
	}
	rel = filepath.ToSlash(rel)
	if rel == ".." || strings.HasPrefix(rel, "../") {
		return fmt.Errorf("%q resolves outside the repository root — refusing", p)
	}

	// Everything kton is under .kton/ (ADR-016): the configuration, the registries, the public keys
	// and this checkout's local state. Publish writes none of it; the cockpit does, by its own paths.
	// Compared case-insensitively, since on a case-insensitive filesystem .KTON is the same folder.
	if first, _, _ := strings.Cut(clean, "/"); strings.EqualFold(first, config.Dir) {
		return fmt.Errorf("%q is inside %s/, which holds this repository's configuration, registries and keys — publish never touches it", p, config.Dir)
	}
	for _, private := range cfg.Raw.Private() {
		if pathIsUnderOrEqual(clean, private) {
			return fmt.Errorf("%q is inside %s, which the %s backend keeps for itself — publish never touches it", p, private, cfg.Raw.Repo.ModeOrDefault())
		}
	}
	// TrimRight strips trailing dots/spaces before checking the extension: filepath.Ext("x.key.")
	// is ".", not ".key", so a trailing dot or space would otherwise let a key slip past this
	// check under a name like "session-1.key." or "session-1.key " — exactly the kind of
	// NTFS/Windows-adjacent artifact this project's WSL/NTFS dev environment can actually produce.
	if strings.EqualFold(filepath.Ext(strings.TrimRight(clean, ". ")), ".key") {
		return fmt.Errorf("%q matches *.key — publish never commits signing key material, regardless of location", p)
	}

	return nil
}

// pathIsUnderOrEqual reports whether path is dir itself or somewhere inside it, comparing
// case-insensitively. Both arguments must already be slash-separated and in the same form (both
// repo-relative, or both absolute) — callers are responsible for that; this makes no attempt to
// resolve or normalize further. dir may be empty (an unset config path never matches anything,
// rather than matching everything).
func pathIsUnderOrEqual(path, dir string) bool {
	if dir == "" {
		return false
	}
	pathLower := strings.ToLower(path)
	dirLower := strings.ToLower(filepath.ToSlash(filepath.Clean(dir)))
	return pathLower == dirLower || strings.HasPrefix(pathLower, dirLower+"/")
}

// filesUnder lists the repo-relative paths of every file below dir, sorted, or an empty slice if
// dir does not exist. Sorted because output order is COVERED: the same run must produce the same
// foton, and a directory walk is not obliged to return the same order twice.
func filesUnder(repoRoot, dir string) ([]string, error) {
	root := filepath.Join(repoRoot, filepath.FromSlash(dir))
	info, err := os.Stat(root)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%s is a file, not a directory", dir)
	}
	var out []string
	werr := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, rerr := filepath.Rel(repoRoot, p)
		if rerr != nil {
			return rerr
		}
		out = append(out, filepath.ToSlash(rel))
		return nil
	})
	if werr != nil {
		return nil, werr
	}
	sort.Strings(out)
	return out, nil
}

// resolveBase checks in.Base and rewrites the request's paths from base-relative to repo-relative.
// It returns the cleaned base, "" without one.
func resolveBase(cfg *config.Config, in *PublishRequest) (string, error) {
	if in.Base == "" {
		return "", nil
	}
	b := filepath.ToSlash(filepath.Clean(in.Base))
	switch {
	case filepath.IsAbs(in.Base) || strings.HasPrefix(in.Base, "/"):
		return "", fmt.Errorf("base %q must be repo-relative", in.Base)
	case b == "..", strings.HasPrefix(b, "../"):
		return "", fmt.Errorf("base %q leaves the repository", in.Base)
	case b == ".":
		return "", nil
	}
	if fi, err := os.Stat(filepath.Join(cfg.RepoRoot, b)); err != nil || !fi.IsDir() {
		return "", fmt.Errorf("base %q is not a directory in this repository", in.Base)
	}
	if err := ValidatePublishPath(cfg, b); err != nil {
		return "", err
	}
	join := func(p string) (string, error) {
		c := filepath.ToSlash(filepath.Clean(p))
		if filepath.IsAbs(p) || c == ".." || strings.HasPrefix(c, "../") {
			return "", fmt.Errorf("%q leaves base %s: a record's paths stay inside it (kton §6.1). "+
				"A call that reads above its directory needs a base that holds everything it touches", p, b)
		}
		return b + "/" + c, nil
	}
	var bad []string
	mapAll := func(ps []string) []string {
		out := make([]string, 0, len(ps))
		for _, p := range ps {
			j, err := join(p)
			if err != nil {
				bad = append(bad, err.Error())
				continue
			}
			out = append(out, j)
		}
		return out
	}
	in.Inputs, in.Outputs = mapAll(in.Inputs), mapAll(in.Outputs)
	in.Regenerable, in.HashOnly = mapAll(in.Regenerable), mapAll(in.HashOnly)
	for _, d := range []*string{&in.OutputDir, &in.OutputsIn} {
		if *d != "" {
			if j := mapAll([]string{*d}); len(j) == 1 {
				*d = j[0]
			}
		}
	}
	// The command is part of the record too: a word in it that climbs above base names a file the
	// paths do not, and two repositories with different such files would share one action key.
	if climbsAbove.MatchString(in.Cmd) {
		bad = append(bad, fmt.Sprintf("cmd %q reaches above base %s (..): what it reads there is not "+
			"in the record, so the same key would stand for different work. Choose a base that holds it", in.Cmd, b))
	}
	if len(bad) > 0 {
		return "", fmt.Errorf("%s", strings.Join(bad, "\n"))
	}
	return b, nil
}

// climbsAbove finds ".." as a path step anywhere in a command line: as a word, at the start of a
// path, or after "=", ":", "," or a quote (--data=../x, PATH=..:x, '../x').
var climbsAbove = regexp.MustCompile(`(^|[\s'"=:,;|&<>()])\.\.(/|$|[\s'"=:,;|&<>()])`)

// inBase is cmd as run in base: the executor runs a command with the repository as its working
// directory, so it is told to change there first. The record keeps cmd as given.
// stepPaths is what a step declares, for an executor that places only that (executor.Step.Paths):
// its inputs, and as directories its base, its outputDir or outputsIn and the directory of every
// output (ADR-028 item 3). Every path is repository-relative already (resolveBase).
func stepPaths(base string, in PublishRequest) []string {
	var ps []string
	dir := func(d string) {
		if d = filepath.ToSlash(filepath.Clean(d)); d != "." && d != "" {
			ps = append(ps, d+"/")
		}
	}
	dir(base)
	dir(in.OutputDir)
	dir(in.OutputsIn)
	ps = append(ps, in.Inputs...)
	for _, o := range in.Outputs {
		dir(filepath.Dir(o))
	}
	slices.Sort(ps)
	return slices.Compact(ps)
}

func inBase(base, cmd string) string {
	if base == "" {
		return cmd
	}
	return "cd '" + strings.ReplaceAll(base, "'", `'\''`) + "' && " + cmd
}

// underBase is ps relative to base again; every path here was joined under it by resolveBase.
func underBase(base string, ps []string) []string {
	if base == "" {
		return ps
	}
	out := make([]string, len(ps))
	for i, p := range ps {
		out[i] = strings.TrimPrefix(filepath.ToSlash(p), base+"/")
	}
	return out
}

// locatedUnderBase rekeys "path=uri" pairs from repo-relative paths to base-relative ones; the uri,
// where the bytes live in the repository, stays as it is.
func locatedUnderBase(base string, located []string) []string {
	if base == "" {
		return located
	}
	out := make([]string, len(located))
	for i, l := range located {
		p, uri, _ := strings.Cut(l, "=")
		out[i] = underBase(base, []string{p})[0] + "=" + uri
	}
	return out
}

// RayPublish is the ray half of a publish request. The packages module writes the package (ADR-006).
type RayPublish struct {
	// Refs are the endpoints: the results of the runs to extract from, as hashes or files. One run
	// yields a potential whose holes can only be files. Only several runs show which place on a
	// command line varied, and so which parameters there are to choose from.
	Refs []string `json:"refs" jsonschema:"the endpoints of the runs to extract from: output hashes or repo-relative files"`
	// Choice is what a person chose from the proposal, a ktonpkg.Choice the packages module decodes. Nothing becomes a hole or a parameter
	// unless it is named here.
	Choice any `json:"choice" jsonschema:"what was chosen from the proposal of ask {query: ray}: name, reference run, holes, params, requires (the packages module decodes it strictly)"`
	// Dir is where the package is written, repo-relative. It must not exist yet.
	Dir string `json:"dir" jsonschema:"repo-relative directory for the package; must not exist yet"`
}

// RayResult reports a published ray.
type RayResult struct {
	Dir   string `json:"dir"`
	RayID string `json:"rayId"`
	// BundleID is the package's seal: since ADR-036 a ray is written in the scope format, not as a Bundle.
	BundleID    string   `json:"bundleId"`
	DerivedFrom []string `json:"derivedFrom"`
	// ClaimID is the signed prov:wasDerivedFrom claim from the ray to the executions it came from.
	ClaimID string `json:"claimId"`
}
