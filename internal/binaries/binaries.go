// Package binaries is the cockpit's whole surface onto the kton kernels. It reimplements none of
// their logic — canonicalization, hashing, signing, ingest, verification, the query semantics are
// all theirs — it calls them, as linked Go libraries, with the cockpit's resolved config.
//
// The name is older than the arrangement: these used to be subprocess wrappers around
// `bin/plankton` and `bin/nekton`, and it is kept because what the package IS has not changed —
// one place where every kernel call lives, so the rest of the cockpit sees one surface rather than
// a scattering of registry opens.
package binaries

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/kton-protocol/kton-cockpit/cockpit/buildgen"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/keyload"
	"github.com/kton-protocol/kton-cockpit/internal/verify/signedby"
	"github.com/kton-protocol/kton-cockpit/internal/vocab"
	nclaim "kton.dev/nekton/claim"
	nregistry "kton.dev/nekton/registry"
	ntemplate "kton.dev/nekton/template"
	"kton.dev/plankton/core"
	ffoton "kton.dev/plankton/foton"
	pregistry "kton.dev/plankton/registry"
	kv "kton.dev/plankton/vocab"
)

// Runner is the one place the kernels are called from. Both are LINKED — `kton.dev/plankton` and
// `kton.dev/nekton` are ordinary Go dependencies — so nothing here spawns a process or parses
// another program's output. The registries, templates and keys it opens come from the cockpit's
// resolved, verified config, never from ambient PLANKTON_DIR/NEKTON_DIR environment variables:
// which store is written to is a property of the configuration, not of the shell that started it.
type Runner struct {
	cfg *config.Config
	// opener opens the union a read goes to; held is what it opened, for the rest of this Runner.
	// One call that verifies many records opens the union once instead of once per record. A Runner
	// lives for one call, and every write it makes drops what it holds (wrote).
	opener Opener
	held   *heldUnion
	// ownP and ownN are the own registries as material reads opened them: a call that reads the
	// material of many records opens each once. wrote drops them with the union.
	ownP *pregistry.Registry
	ownN *nregistry.Registry
	// ownClaims is the own claim registry opened read-only (OwnClaims): a say reads back what it stored
	// through one open per call, not one per step or per claim of a batch. wrote drops it.
	ownClaims *nregistry.Registry
	// writeReg is the own claim registry opened for writing by a say's repeat lookup (OwnSaid), under the
	// claims lock; AddClaims writes through it. wrote drops it.
	writeReg *nregistry.Registry
	// ExpectTemplate and ExpectRevision bind Annotate to the template a caller saw: the sha256 of its
	// bytes, and the package revision it came from. Checked against the set Annotate signs with, so
	// nothing can change between the check and the signature (SPEC §8).
	ExpectTemplate, ExpectRevision, ExpectPredicate string
	// signing are the private keys this Runner has opened, by path: a key (an encrypted one costs a
	// passphrase and a key derivation) is read once per call, and dropped with the Runner.
	signingMu sync.Mutex
	signing   map[string]ed25519.PrivateKey
	// vocab is the template set as this Runner first resolved it: the repository's templates, the
	// admitted packages' (packages.Allowed, with their checks) and the aliases. A say resolves it once
	// per call, not once per step or per claim of a batch (coordination fc81aa89); a Runner lives for
	// one call, so a change to a template or a package is seen by the next call.
	vocabMu sync.Mutex
	vocab   *resolvedVocab
	// offered is the template provider's answer, asked once per Runner for the same reason.
	offeredMu sync.Mutex
	offered   *offeredVocab
}

type offeredVocab struct {
	p   vocab.Provided
	err error
}

// TemplateResolutions counts the template sets Runners resolved, so a test can hold a say and a batch to
// one per call (coordination fc81aa89).
var TemplateResolutions atomic.Int64

// OwnClaimOpens counts the opens of the own claim registry OwnClaims made, for the same tests.
var OwnClaimOpens atomic.Int64

// UnionOpens counts the unions OpenUnion opened — every read of the own registries and every federation
// source — so a test can hold a caller to one read per call.
var UnionOpens atomic.Int64

// resolvedVocab is one resolution of templatesFull.
type resolvedVocab struct {
	set     ntemplate.Set
	own     map[string]vocab.Aliases
	clashes []string
	origins map[string]TemplateOrigin
	err     error
}

// TemplatesWithOrigins is TemplatesAndAliases with where each template came from, for a listing a
// frontend shows before say (SPEC §8.5).
func (r *Runner) TemplatesWithOrigins() (ntemplate.Set, map[string]TemplateOrigin, error) {
	set, _, _, origins, err := r.templatesFull()
	return set, origins, err
}

// TemplateOrigin is what a template of the set signs and where it came from. Hash is the sha256 of the
// template as say signs with it: its canonical JSON with predicate and context resolved, followed by
// the sha256 of the repository's alias file, so a change of either the template or what its words
// resolve to changes it (kton-review E1 on #178). For a package template, Package and Revision name
// the sealed revision it came from.
type TemplateOrigin struct {
	Hash, Package, Revision string
	// PackageName is the name the package declares, for a listing (architecture view G8).
	PackageName string
	// Problem says why say refuses the template: its predicate or context is no IRI once resolved.
	Problem string
	// Rows: the template says its claims are rows, not versions ("claims": "rows", ktonpkg v0.9.12;
	// ADR-018, section 5).
	Rows bool
}

// MisplacedAliases names an alias file left at the repository root while .kton/aliases.json is absent:
// the cockpit read it there before v0.5.5 and nekton's CLI defaults to it, so ignoring it silently would
// sign its CURIEs as written (kton-review M1 on #178). "" when there is none.
func MisplacedAliases(cfg *config.Config) string {
	root := filepath.Join(cfg.RepoRoot, "aliases.json")
	if _, err := os.Stat(root); err != nil {
		return ""
	}
	if _, err := os.Stat(filepath.Join(cfg.KtonDir, "aliases.json")); err == nil {
		return ""
	}
	return fmt.Sprintf("%s is the repository's alias file in the old place: the cockpit reads .kton/aliases.json (SPEC §5.6) since v0.5.5; move it there", root)
}

// isIRI says whether x is an IRI a predicate or context may be: scheme:// or urn:, tag:, did:, mailto:.
func isIRI(x string) bool {
	if strings.Contains(x, "://") {
		return true
	}
	for _, p := range []string{"urn:", "tag:", "did:", "mailto:"} {
		if strings.HasPrefix(strings.ToLower(x), p) {
			return true
		}
	}
	return false
}

// TemplateChanged is Annotate's refusal when the template is not the one the caller expected.
type TemplateChanged struct{ Reason string }

func (e *TemplateChanged) Error() string { return e.Reason }

// TemplateCollision is the refusal when a template name is brought by two allowed packages: neither is
// offered under the plain name, and the reason names both.
type TemplateCollision struct{ Reason string }

func (e *TemplateCollision) Error() string { return e.Reason }

// TemplateCollisionOf is the collision on a template name, nil when no two sources bring it.
func (r *Runner) TemplateCollisionOf(name string) *TemplateCollision {
	for _, c := range r.TemplateCollisions() {
		if c.Name == name {
			return &TemplateCollision{c.Reason}
		}
	}
	return nil
}

// TemplateCollisions are the template names two allowed sources bring, for say's overview and doctor.
func (r *Runner) TemplateCollisions() []vocab.Collision {
	p, err := r.provided()
	if err != nil {
		return nil
	}
	var out []vocab.Collision
	for _, c := range p.Collisions {
		if c.Kind == "template" {
			out = append(out, c)
		}
	}
	return out
}

func New(cfg *config.Config) *Runner {
	return &Runner{cfg: cfg, opener: Fresh}
}

// NewWith is New with another way to open the union: a derived index (internal/index) passes one
// that keeps it between calls.
func NewWith(cfg *config.Config, o Opener) *Runner {
	return &Runner{cfg: cfg, opener: o}
}

// --- plankton ---

type AuthorInput struct {
	// Base is a repo-relative directory Inputs and Outputs are relative to ("" is the repository
	// root). The files are read under it; the record names them as given.
	Base    string
	Inputs  []string // paths relative to Base, e.g. "data/runs.csv"
	Outputs []string
	Cmd     string
	Located []string // "path=url" pairs for every input+output, from the backend's Locate
	SignKey string   // absolute path to the plankton signing key

	// Environment/EnvRef say which execution environment produced this foton. Environment, the
	// class, is COVERED: it rides in the descriptor into the foton id. EnvRef, the exact image, is
	// covered too when no class is declared, so two runs in different images are different fotons
	// and a reproduction commits to re-executing in the pinned one. With a class declared (and
	// foton/v1) it is CARRIED instead, as this producer's signed kton-env/v1
	// statement beside the record, so runs in images of one class are one record (ADR-010).
	// Empty means unpinned — which is a weaker record, not an invalid one.
	Environment string // qualified env-spectrum id (sha256:...)
	EnvRef      string // exact execution environment, e.g. oci://image@sha256:...

	// Kind and Descriptor record something other than a script: a tool call (ADR-014) is kind
	// "tool/<name>" with the call's own descriptor, and Cmd is then unused. Environment and EnvRef
	// go into it by the same rules. Empty Kind is a script.
	Kind       string
	Descriptor map[string]any
	// Declared, for a script, says it was declared afterwards rather than recorded as it ran (hand, or
	// heuristic:<name>): in the descriptor, so signed and part of the record's identity.
	Declared string
	// Dir, when set, is the absolute directory Inputs and Outputs are read under instead of the
	// repository: a tool call's staging directory.
	Dir string
	// Conditions mark the foton conditional (kton §6.2): protocol.conditions, as `plankton author
	// --condition` writes it. They are handed to the kernel in canonical order (core.SortConditions);
	// its rules (foton/v1 only, a kind on each, no duplicates) are the kernel's, applied when it signs.
	// Empty means unconditional: an empty list is passed as none, since the kernel refuses `[]`.
	Conditions []core.Condition
}

// Author builds the foton descriptor, signs it, and ingests it. Returns the foton id.
//
// The descriptor is what a foton's IDENTITY is computed over, so every default here is load-bearing
// and matches what `plankton author` produces for the same arguments: protocol kind "script", the
// descriptor as {cmd, environment?, envRef?}, and no automatic file:// locator — a logical path is
// the repo-relative one the caller gave. TestAuthor_MatchesTheReferenceCLI holds that equivalence
// against the binary, because "the same id" is not something to take on reading.
// Authored is what Author recorded.
type Authored struct {
	ID string
	// CoSigned means the registry already held this foton and the call added this repo's signature
	// to the stored record instead of a record of its own (its locators are kept, ours are not).
	CoSigned bool
	// Conditions are the protocol.conditions of the record the registry holds under ID, as the kernel
	// stored them; nil for an unconditional foton.
	Conditions []core.Condition
}

// spec is the foton Author signs for in: the files hashed, the descriptor built.
func (r *Runner) spec(in AuthorInput) (ffoton.Spec, []ffoton.FileSpec, []ffoton.FileSpec, map[string][]string, error) {
	located := map[string][]string{}
	for _, l := range in.Located {
		path, uri, ok := strings.Cut(l, "=")
		if !ok {
			return ffoton.Spec{}, nil, nil, nil, fmt.Errorf("located %q is not path=uri", l)
		}
		located[path] = append(located[path], uri)
	}

	hashFiles := func(paths []string) ([]ffoton.FileSpec, error) {
		fs := make([]ffoton.FileSpec, 0, len(paths))
		for _, p := range paths {
			dir := filepath.Join(r.cfg.RepoRoot, in.Base)
			if in.Dir != "" {
				dir = in.Dir
			}
			b, rerr := os.ReadFile(filepath.Join(dir, p))
			if rerr != nil {
				return nil, rerr
			}
			fs = append(fs, recordFile(p, core.HashBytes(b), located[p]))
		}
		return fs, nil
	}
	inputs, err := hashFiles(in.Inputs)
	if err != nil {
		return ffoton.Spec{}, nil, nil, nil, err
	}
	outputs, err := hashFiles(in.Outputs)
	if err != nil {
		return ffoton.Spec{}, nil, nil, nil, err
	}

	// The guards `plankton author` applies, since this path builds the descriptor itself (ADR-010).
	if in.EnvRef != "" && strings.TrimSpace(in.EnvRef) == "" {
		return ffoton.Spec{}, nil, nil, nil, fmt.Errorf("envRef is blank")
	}
	if err := config.ValidateSpectrum(in.Environment); err != nil {
		return ffoton.Spec{}, nil, nil, nil, err
	}
	kind, desc := "script", map[string]any{"cmd": in.Cmd}
	if in.Kind != "" {
		kind, desc = in.Kind, map[string]any{}
		for k, v := range in.Descriptor {
			desc[k] = v
		}
	}
	if in.Environment != "" {
		desc["environment"] = in.Environment
	}
	if in.Declared != "" {
		desc["declared"] = in.Declared
	}
	if in.EnvRef != "" && !envCarried(in) {
		desc["envRef"] = in.EnvRef
	}
	var conditions []core.Condition
	if len(in.Conditions) > 0 {
		conditions = append([]core.Condition(nil), in.Conditions...)
		core.SortConditions(conditions)
	}
	spec := ffoton.Spec{
		Predicate: "foton", Inputs: inputs, Outputs: outputs,
		Protocol: &ffoton.ProtocolSpec{Kind: kind, Descriptor: desc, Conditions: conditions},
	}
	withStatement(&spec)

	return spec, inputs, outputs, located, nil
}

// ActionKey is the reuse key of the foton Author would record for in (kton §6.3), computed before
// anything is signed: a tool shim looks a call up by it (ADR-014).
func (r *Runner) ActionKey(in AuthorInput) (string, error) {
	spec, _, _, _, err := r.spec(in)
	if err != nil {
		return "", err
	}
	ref, err := core.ComputeProtocolRef(spec.Protocol.Descriptor)
	if err != nil {
		return "", err
	}
	// Conditions are part of the action key (kton §6.2): a conditional call never shares one with the
	// unconditional one.
	f := core.Foton{Protocol: core.Protocol{Kind: spec.Protocol.Kind, Ref: ref,
		Descriptor: spec.Protocol.Descriptor, Conditions: spec.Protocol.Conditions}}
	for _, i := range spec.Inputs {
		f.Inputs = append(f.Inputs, core.FileRef{Path: i.Path, Hash: i.Hash})
	}
	return f.ActionKey()
}

func (r *Runner) Author(ctx context.Context, in AuthorInput) (Authored, error) {
	defer r.wrote()
	coSigned := false
	spec, inputs, outputs, located, err := r.spec(in)
	if err != nil {
		return Authored{}, err
	}

	priv, err := r.SigningKey(in.SignKey)
	if err != nil {
		return Authored{}, err
	}
	env, id, err := ffoton.SignWith(spec, priv)
	if err != nil {
		return Authored{}, fmt.Errorf("signing the foton: %w", err)
	}
	reg, err := pregistry.Open(r.cfg.PlanktonDir)
	if err != nil {
		return Authored{}, fmt.Errorf("opening the plankton registry: %w", err)
	}
	pub := []ed25519.PublicKey{priv.Public().(ed25519.PublicKey)}
	// The registry may already hold this foton — the same work, recorded by somebody else (an
	// installed package's reference run) or by this repo at an earlier commit. Its identity is the
	// same, but its carried locators are not: they pin THAT repo's commit. The kernel co-signs the
	// STORED payload (Registry.CoSign): the stored record's locators are kept; ours are not recorded.
	if _, ok := reg.Envelope(id); ok {
		_, added, err := reg.CoSign(id, priv)
		if err != nil {
			return Authored{}, err
		}
		coSigned = added
	} else if _, _, err := reg.Add(env); err != nil {
		return Authored{}, fmt.Errorf("the foton was signed but the registry refused it: %w", err)
	}
	// Never report a publish whose signature is not on the record. The check is on what the store
	// now holds, not on what Add answered — "already there" is a success to Add.
	if stored, ok := reg.Envelope(id); !ok || core.VerifiedSignerKeyID(stored, pub) == "" {
		return Authored{}, fmt.Errorf("the registry holds %s but not with this repo's signature on it", id)
	}
	if err := attachLocators(reg, id, inputs, outputs, located, priv); err != nil {
		return Authored{}, err
	}
	if envCarried(in) {
		if err := attachEnv(reg, id, in.EnvRef, priv); err != nil {
			return Authored{}, err
		}
	}
	out := Authored{ID: id, CoSigned: coSigned}
	if f, ok := reg.Foton(id); ok {
		out.Conditions = f.Protocol.Conditions
	}
	return out, nil
}

// KeyID returns the keyid a signature carries for this public key, as the substrate derives it —
// `core.KeyIDHex`, not a local reimplementation of it. An identifier the kernel also derives is the
// kernel's to derive, or the two drift and every trust decision drifts with them.
func (r *Runner) KeyID(ctx context.Context, pubkeyPath string) (string, error) {
	b, err := os.ReadFile(pubkeyPath)
	if err != nil {
		return "", err
	}
	pub, err := core.ParsePublicKeyHex(strings.TrimSpace(string(b)))
	if err != nil {
		return "", fmt.Errorf("%s is not a public key: %w", pubkeyPath, err)
	}
	return core.KeyIDHex(pub), nil
}

// Records returns every record this repo's plankton and nekton registries hold, in that order.
//
// It replaces reading them over `kton serve`'s /sync, which #83 removed with the observation that
// the cockpit was launching a server on a local port to talk to itself — HTTP as a worse CLI. #85
// answered the same kton §12 query over stdout; linking made even that a function call, so this is
// two registry opens where it used to be two servers, two free ports and a readiness poll.
//
// It still does not read the store. Which is the point: kton-web's own reader measures what parsing
// it wrongly costs — against a 2032-record corpus, a whole-file JSON.parse alone found 68 records
// and skipped 44 files "without a word", and the viewer drew a convincing lineage-only picture from
// it. Nothing errored.
func (r *Runner) Records(ctx context.Context) ([]Record, error) {
	u, err := r.read(ctx)
	if err != nil {
		return nil, err
	}
	preg, nreg := u.Plankton, u.Nekton

	var all []Record
	for _, rec := range preg.Records(0) {
		env, merr := json.Marshal(rec.Envelope)
		if merr != nil {
			return nil, merr
		}
		all = append(all, Record{Seq: rec.Seq, FotonID: rec.FotonID, Envelope: env})
	}
	for _, rec := range nreg.Records(0) {
		env, merr := json.Marshal(rec.Envelope)
		if merr != nil {
			return nil, merr
		}
		all = append(all, Record{Seq: rec.Seq, ClaimID: rec.ClaimID, Envelope: env})
	}
	// A degraded read is INCOMPLETE and must never pass for a whole one. The CLI printed this on
	// stderr and the wrappers forwarded it; the registry reports it as a number, so it is checked
	// rather than forwarded as text somebody might not read.
	if n := preg.Degraded(); n > 0 {
		return nil, fmt.Errorf("the plankton registry skipped %d record(s) on load — this read is "+
			"INCOMPLETE, and a partial answer must not be returned as a whole one", n)
	}
	return all, nil
}

// EnvelopeFor returns one record's signed envelope, by id.
//
// It reads the union this Runner holds (read). A Runner outlives a write — publish authors and
// then reads, say annotates and then reads — so every write drops what it holds, and a record
// written a moment ago is never missing from the next read.
func (r *Runner) EnvelopeFor(ctx context.Context, recordID string) (json.RawMessage, error) {
	u, err := r.read(ctx)
	if err != nil {
		return nil, err
	}
	if env, ok := u.Plankton.Envelope(recordID); ok {
		return json.Marshal(env)
	}
	if rec, ok := u.Nekton.Claim(recordID); ok {
		return json.Marshal(rec.Envelope)
	}
	return nil, fmt.Errorf("no record %s in this repo's registries", recordID)
}

// Hash returns the content hash of a file as `plankton hash` prints it.
func (r *Runner) Hash(ctx context.Context, file string) (string, error) {
	b, err := os.ReadFile(filepath.Join(r.cfg.RepoRoot, file))
	if err != nil {
		return "", err
	}
	return core.HashBytes(b), nil
}

// Producer, Uses, Lineage, Reproductions are read-only graph queries by hash, answered from the
// registry's own index rather than from parsed text — a record's id comes from the record. They
// share plankton's degraded-read path, which can find fewer records than the store holds; that is
// reported rather than dropped, because an incomplete read presented as a complete answer is worse
// than an error.
func (r *Runner) Producer(ctx context.Context, hash string) (*LineageResult, error) {
	return r.lineage(ctx, "producer", hash)
}

func (r *Runner) Uses(ctx context.Context, hash string) (*LineageResult, error) {
	return r.lineage(ctx, "uses", hash)
}

func (r *Runner) Lineage(ctx context.Context, hash string) (*LineageResult, error) {
	return r.lineage(ctx, "lineage", hash)
}

func (r *Runner) lineage(ctx context.Context, relation, hash string) (*LineageResult, error) {
	u, err := r.read(ctx)
	if err != nil {
		return nil, err
	}
	reg := u.Plankton
	if n, ok := core.NormalizeContentHash(hash); ok {
		hash = n
	}

	var ids []string
	switch relation {
	case "producer":
		ids = reg.Producer(hash)
	case "uses":
		ids = reg.Uses(hash)
	case "lineage":
		ids = reg.Lineage(hash)
	default:
		return nil, fmt.Errorf("unknown lineage relation %q", relation)
	}

	// In the registry's own order, which the CLI's --json form can no longer convey: it answers
	// records as bare envelopes with the ids beside them in a `summary` OBJECT, and a JSON object
	// has no order. For `producer` that costs nothing — the answer is a set — but `lineage` is a
	// walk toward the roots, and the sequence is the answer.
	res := &LineageResult{Relation: relation, Query: hash}
	for _, id := range ids {
		f, ok := reg.Foton(id)
		if !ok {
			continue
		}
		res.Records = append(res.Records, FotonRecord{
			ID: id, Kind: f.Protocol.Kind, Inputs: len(f.Inputs), Outputs: len(f.Outputs),
		})
	}
	if n := reg.Degraded(); n > 0 {
		return nil, fmt.Errorf("the plankton registry skipped %d record(s) on load — this lineage read "+
			"is INCOMPLETE, and a partial provenance answer must not be returned as a whole one", n)
	}
	return res, nil
}

// Reproductions returns plankton's ↻N report for outputHash, verified against this repo's
// configured trust tiers via --trust-keys — never plankton's bare, self-declared signer count.
// Without --trust-keys the count is forgeable (a relabeled keyid inflates ↻N and mis-attributes a
// reproduction to a party who never signed); the cockpit already holds exactly the keys that
// should count; it must pass them.
//
// tier scopes which keys are passed. It is not cosmetic: plankton computes the count itself over
// the keys it is given, so asking for one tier while handing it every tier's keys returns a number
// that silently spans all of them — an answer labelled as filtered that is not.
//
// Zero distinct producers is an answer, not a failure. The CLI signalled it with a non-zero exit
// and the answer printed anyway, which had to be told apart from a real refusal by whether stdout
// was empty; the library returns the count, so the distinction is structural and there is nothing
// left to misread.
func (r *Runner) Reproductions(ctx context.Context, outputHash, tier string) (*ReproductionsResult, error) {
	u, err := r.read(ctx)
	if err != nil {
		return nil, err
	}
	keys, err := TrustKeys(r.cfg, tier)
	if err != nil {
		return nil, err
	}
	// An empty key set would make the kernel fall back to the keyid each envelope claims about
	// ITSELF, which its author wrote — the forgeable count this path exists to refuse. It reports
	// that as Verified=false, but a wrong number under a field named for verification is read as a
	// number, so it is refused here rather than relabelled.
	if len(keys) == 0 {
		return nil, fmt.Errorf(
			"↻N would be self-declared: this repo's trust tiers name no key%s that could verify "+
				"anything, so the count would be over keyids the records assert about themselves, "+
				"which their authors wrote. Configure trust.tiers", tierNote(tier))
	}

	reg := u.Plankton
	if n, ok := core.NormalizeContentHash(outputHash); ok {
		outputHash = n
	}
	got := reg.Reproductions(outputHash, keys)
	if !got.Verified {
		return nil, fmt.Errorf("the substrate answered a self-declared count for %s, not a verified "+
			"one; refusing to report it as ↻N", outputHash)
	}

	res := &ReproductionsResult{
		Output: got.Output, DistinctSigners: got.DistinctSigners,
		ProducerFotons: got.ProducerFotons, ExcludedUntrusted: got.ExcludedUntrusted,
		Trust: "verified",
	}
	// A step declared afterwards (hand, heuristic:<name>) ran nowhere: it is no reproduction, so the
	// count is taken again without it.
	signers := map[string]bool{}
	for _, p := range got.Producers {
		if f, ok := reg.Foton(p.FotonID); ok && f.Protocol.Descriptor["declared"] != nil {
			res.ExcludedDeclared++
			continue
		}
		res.Producers = append(res.Producers, ReproductionProducer{ID: p.FotonID, KeyID: p.KeyID, Verified: p.Verified})
		if p.Verified {
			signers[p.KeyID] = true
		}
	}
	if res.ExcludedDeclared > 0 {
		res.DistinctSigners, res.ProducerFotons = len(signers), len(res.Producers)
	}
	return res, nil
}

func tierNote(tier string) string {
	if tier == "" {
		return ""
	}
	return " in tier " + strconv.Quote(tier)
}

// TrustKeys loads every configured public key, optionally narrowed to one tier.
//
// A key that will not read or parse is an ERROR, never a skip: skipping one silently narrows what
// the repository trusts, and every record it signed then reads as untrusted — a broken
// configuration wearing the appearance of a working one (SPEC §9.1).
func TrustKeys(cfg *config.Config, tier string) ([]ed25519.PublicKey, error) {
	var keys []ed25519.PublicKey
	for _, k := range cfg.TrustedKeys() {
		if tier != "" && k.Tier != tier {
			continue
		}
		if k.ReadErr != nil {
			return nil, fmt.Errorf("trust tier %q names %s, which cannot be read: %w", k.Tier, k.Path, k.ReadErr)
		}
		if k.ParseErr != nil {
			return nil, fmt.Errorf("trust tier %q names %s, which is not a public key: %w", k.Tier, k.Path, k.ParseErr)
		}
		keys = append(keys, append(ed25519.PublicKey(nil), k.Pub...)) // the cache's slice is shared
	}
	return keys, nil
}

// ReproducesResult is plankton's verdict on two sets of output bytes.
type ReproducesResult struct {
	// Level is "L0" (identical bytes) or "L1" (equal after the shared normalizer), and empty when
	// they do not reproduce at all. It is READ, never inferred from whether --via was passed:
	// plankton checks ref == cand BEFORE consulting a normalizer, so a byte-identical pair is L0
	// even when one was offered — and inferring "L1 whenever via != \"\"" mislabels a genuine L0 in
	// any repo that configures a default normalizer, which an L0 policy then rejects.
	Level   string `json:"level"`
	Matched bool   `json:"matched"`
	Via     string `json:"via"`
}

// Reproduces asks whether two output hashes reproduce, and at what level.
//
// The verdict and a refusal come back separately, which closes a gap this wrapper once documented
// as unclosable: `reproduces` exits 1 both for a genuine non-match and for a usage error, so a
// broken invocation would have been reported to the caller as "these outputs differ".
func (r *Runner) Reproduces(ctx context.Context, refHash, candHash, via string) (*ReproducesResult, error) {
	u, err := r.read(ctx)
	if err != nil {
		return nil, err
	}
	reg := u.Plankton
	got, err := reg.Reproduces(refHash, candHash, via)
	if err != nil {
		// A refusal, not a verdict. The two used to arrive as one non-zero exit, and "they do not
		// match" reads the same as "those are not content hashes" when both are exit 1.
		return nil, fmt.Errorf("plankton could not compare %s with %s: %w", refHash, candHash, err)
	}
	return &ReproducesResult{Matched: got.Matches, Level: got.Level, Via: got.Via}, nil
}

// --- nekton ---

// Annotate builds a claim from a template, signs it, ingests it, and returns its id. Callers
// follow up with About to confirm registration, mirroring the manual workflow's explicit confirm
// step — the id coming back says the claim was signed, not that the store kept it.
//
// The template is the ceiling: a claim's fields are whatever the template declares, so what a
// session can say is decided by files an operator put in `templates/`, not by this function.
func (r *Runner) Annotate(ctx context.Context, subject, tmplName string, sets map[string]string, signKey string, chain *Chain) (string, error) {
	defer r.wrote()
	s, err := r.NewClaimSigner()
	if err != nil {
		return "", err
	}
	env, id, err := s.Sign(ctx, subject, tmplName, sets, signKey, chain,
		Expect{Template: r.ExpectTemplate, Revision: r.ExpectRevision, Predicate: r.ExpectPredicate})
	if err != nil {
		return "", err
	}
	if _, err := r.AddClaims([]core.Envelope{env}); err != nil {
		return "", err
	}
	return id, nil
}

// Expect binds a claim to the template a caller saw (SPEC §8.5): its hash, the revision it came from,
// the predicate it signs. Empty fields expect nothing.
type Expect struct{ Template, Revision, Predicate string }

// ClaimSigner signs claims from this repository's template set, read once: a batch of claims reads
// the templates, the packages and each signing key one time, not once per claim.
type ClaimSigner struct {
	r       *Runner
	set     ntemplate.Set
	own     map[string]vocab.Aliases
	clashes []string
	origins map[string]TemplateOrigin
	keys    map[string]signingKey
}

type signingKey struct {
	keyid string
	priv  ed25519.PrivateKey
}

// NewClaimSigner reads the template set as Annotate does.
func (r *Runner) NewClaimSigner() (*ClaimSigner, error) {
	set, own, clashes, origins, err := r.templatesFull()
	if err != nil {
		return nil, err
	}
	return &ClaimSigner{r: r, set: set, own: own, clashes: clashes, origins: origins, keys: map[string]signingKey{}}, nil
}

func (s *ClaimSigner) key(ctx context.Context, signKey string) (string, ed25519.PrivateKey, error) {
	if k, ok := s.keys[signKey]; ok {
		return k.keyid, k.priv, nil
	}
	keyid, err := s.r.KeyID(ctx, pubHalfOf(signKey))
	if err != nil {
		return "", nil, fmt.Errorf("reading the keyid to sign under: %w", err)
	}
	priv, err := s.r.SigningKey(signKey)
	if err != nil {
		return "", nil, err
	}
	s.keys[signKey] = signingKey{keyid, priv}
	return keyid, priv, nil
}

// ReplacesPrevious reports whether a template asks say to fill replaces with the signer's previous
// claim of it about the subject (replace: previous, ADR-013 A1).
func (s *ClaimSigner) ReplacesPrevious(tmplName string) bool {
	t, ok := s.set.Get(tmplName)
	return ok && t.Replace == "previous"
}

// Sign builds a claim from a template and signs it, without storing it: the checks Annotate makes,
// in the same order, with the same refusals.
func (s *ClaimSigner) Sign(ctx context.Context, subject, tmplName string, sets map[string]string, signKey string, chain *Chain, x Expect) (core.Envelope, string, error) {
	u, err := s.Build(ctx, subject, tmplName, sets, signKey, chain, x)
	if err != nil {
		return core.Envelope{}, "", err
	}
	return u.Sign()
}

// Unsigned is a claim Build made and checked, not yet signed: what it will say, and the key that
// will sign it.
type Unsigned struct {
	spec  nclaim.Spec
	priv  ed25519.PrivateKey
	KeyID string // the keyid the claim will be signed under, as its DSSE signature carries it
}

// StatementKey is the claim's statement key (kton §7.5, nekton claim.StatementKey): the hash of
// what it says without when it was said, where its scope's chain stood, who says they said it and
// what it replaces. The kernel computes it over the payload Sign would sign.
func (u *Unsigned) StatementKey() (string, error) {
	payload, err := nclaim.StatementPayload(u.spec)
	if err != nil {
		return "", err
	}
	return nclaim.StatementKey(payload)
}

// Scope is the scope the claim joins ("" when it stands on its own).
func (u *Unsigned) Scope() string { return u.spec.Scope }

// Sign signs the claim and returns its envelope and id.
func (u *Unsigned) Sign() (core.Envelope, string, error) {
	env, id, err := nclaim.SignWith(u.spec, u.priv)
	if err != nil {
		return core.Envelope{}, "", fmt.Errorf("signing the claim: %w", err)
	}
	return env, id, nil
}

// Build makes a claim from a template with the checks Sign makes, in the same order and with the same
// refusals, and stops short of the signature.
func (s *ClaimSigner) Build(ctx context.Context, subject, tmplName string, sets map[string]string, signKey string, chain *Chain, x Expect) (*Unsigned, error) {
	t, ok := s.set.Get(tmplName)
	if !ok {
		// A package template left out because an earlier source declares its predicate is named as
		// such, not as missing (kton-review's nit on #175).
		for _, c := range s.clashes {
			if strings.HasPrefix(c, "the template "+tmplName+" of the package ") {
				return nil, fmt.Errorf("the template %q is not offered: %s", tmplName, strings.TrimPrefix(c, "the template "+tmplName+" "))
			}
		}
		if c := s.r.TemplateCollisionOf(tmplName); c != nil {
			return nil, c
		}
		return nil, fmt.Errorf("no template %q in %s or in an allowed package", tmplName, s.r.cfg.TemplatesDir)
	}
	if p := s.origins[t.Name].Problem; p != "" {
		return nil, fmt.Errorf("%s", p)
	}
	if pred := s.set.Resolve(t.Predicate); x.Predicate != "" && pred != x.Predicate {
		return nil, &TemplateChanged{fmt.Sprintf("the template %q signs the predicate %s, not the %s expected: read it again, then say again", t.Name, pred, x.Predicate)}
	}
	if origin := s.origins[t.Name]; x.Template != "" && !strings.EqualFold(origin.Hash, x.Template) {
		return nil, &TemplateChanged{fmt.Sprintf("the template %q is %s, not the %s expected: read it again, then say again", t.Name, origin.Hash, x.Template)}
	} else if x.Revision != "" && origin.Revision != x.Revision {
		from := "the repository's own template directory"
		if origin.Revision != "" {
			from = "revision " + origin.Revision
		}
		return nil, &TemplateChanged{fmt.Sprintf("the template %q comes from %s, not revision %s as expected: read it again, then say again", t.Name, from, x.Revision)}
	}

	// A `file` field carries BYTES, not a path: the package never touches a filesystem, so that it
	// links from a browser as readily as from here. Which fields those are comes from the template,
	// and reading them is this cockpit's job — with the same rule publish applies, since a claim's
	// evidence is committed and shared exactly as a published output is.
	values, files := map[string]string{}, map[string][]byte{}
	for k, v := range sets {
		if f, isField := t.Fields[k]; isField && f.Type == "file" {
			b, rerr := s.r.readRepoFile(v)
			if rerr != nil {
				return nil, fmt.Errorf("field %q of template %q: %w", k, tmplName, rerr)
			}
			files[k] = b
			continue
		}
		// An iri value written as a CURIE or term of the template's own package means what that
		// package says; the kernel's set knows only the repository's aliases (SPEC §9.11).
		if f, isField := t.Fields[k]; isField && f.Type == "iri" {
			if r := s.own[t.Name].Resolve(v); r != v && strings.Contains(r, "://") {
				v = r
			}
		}
		values[k] = v
	}

	spec, err := s.set.Spec(tmplName, subject, values, files)
	if err != nil {
		return nil, err
	}
	// Spec fills neither `by` nor `when`, and should not: the first is the caller's identity and
	// the second is the caller's clock, so a template package that supplied either would be
	// answering a question it cannot see. Both are covered by the claim id.
	//
	// So `set.Spec(...)` and `nclaim.SignWith(...)` do not compose on their own, and the seam fails
	// closed — SignWith refuses with "claim spec needs `by` and `when`" rather than signing a claim
	// that says nobody asserted it at no particular time. Filling them is this function's job, and
	// it is the only place that can do it.
	keyid, priv, err := s.key(ctx, signKey)
	if err != nil {
		return nil, err
	}
	spec.By = "key:" + keyid
	spec.When = time.Now().UTC().Format(time.RFC3339)
	// Both or neither: the substrate refuses a scoped claim that carries no prev, so setting one
	// without the other would produce a signed claim the store then declines.
	if chain != nil {
		spec.Scope, spec.Prev = chain.Scope, chain.Prev
	}

	// The keyid the signature will carry is the private key's own, as Seal writes it.
	return &Unsigned{spec: spec, priv: priv, KeyID: core.KeyIDHex(priv.Public().(ed25519.PublicKey))}, nil
}

// AddClaims stores signed claims in this repository's nekton store, in order, as one batch of the
// kernel's (Registry.AddAll, kton #281: each scope file and the position map read once per chunk, the
// same bytes on disk as one Add per claim). It opens the store with the kernel's write registry, and
// through a whole open for the rest when the kernel asks for one (ErrNeedsFullOpen). It returns how
// many claims the store holds from this call. A claim the substrate refuses is reported in an
// *AddRefused and the others go on; a failure to write the store stops it there.
func (r *Runner) AddClaims(envs []core.Envelope) (int, error) {
	defer r.wrote()
	// The write registry a say's repeat lookup opened (OwnSaid), under the same claims lock, has the
	// claims' scopes loaded already: adding through it reads each scope file once per say, not twice.
	reg := r.writeReg
	if reg == nil {
		var err error
		if reg, err = nregistry.OpenForWrite(r.cfg.NektonDir); err != nil {
			return 0, fmt.Errorf("opening the nekton registry: %w", err)
		}
	}
	results, err := reg.AddAll(envs)
	if errors.Is(err, nregistry.ErrNeedsFullOpen) {
		full, oerr := nregistry.Open(r.cfg.NektonDir)
		if oerr != nil {
			return stored(results), &AddFailed{Err: fmt.Errorf("opening the nekton registry: %w", oerr), Stored: storedIdx(results)}
		}
		var rest []nregistry.AddResult
		rest, err = full.AddAll(envs[len(results):])
		results = append(results, rest...)
	}
	if err != nil {
		return stored(results), &AddFailed{Err: fmt.Errorf("writing the nekton store after %d of %d claims: %w", len(results), len(envs), err), Stored: storedIdx(results)}
	}
	var refused []AddRefusal
	for i, res := range results {
		if res.Err != nil {
			refused = append(refused, AddRefusal{Index: i, Err: res.Err})
		}
	}
	if len(refused) > 0 {
		return stored(results), &AddRefused{Stored: stored(results), Refused: refused}
	}
	return len(envs), nil
}

func stored(results []nregistry.AddResult) int {
	n := 0
	for _, res := range results {
		if res.Err == nil {
			n++
		}
	}
	return n
}

func storedIdx(results []nregistry.AddResult) []int {
	var out []int
	for i, res := range results {
		if res.Err == nil {
			out = append(out, i)
		}
	}
	return out
}

// AddFailed is a failure to write the store partway: the claims at Stored (positions from 0) are in it.
type AddFailed struct {
	Err    error
	Stored []int
}

func (e *AddFailed) Error() string { return e.Err.Error() }
func (e *AddFailed) Unwrap() error { return e.Err }

// AddRefusal is one claim the substrate refused, by its position in the batch (from 0).
type AddRefusal struct {
	Index int
	Err   error
}

// AddRefused says which claims of a batch the substrate refused; the others are stored.
type AddRefused struct {
	Stored  int
	Refused []AddRefusal
}

func (e *AddRefused) Error() string {
	first := e.Refused[0]
	return fmt.Sprintf("the registry refused %d claim(s), the first at position %d: %v", len(e.Refused), first.Index+1, first.Err)
}

// Templates is this repo's template set: its template directory, the allowed packages' templates, and
// the alias file at the repository root.
func (r *Runner) Templates() (ntemplate.Set, error) {
	set, _, err := r.TemplatesAndAliases()
	return set, err
}

// TemplatesAndAliases is Templates, and the package aliases each package template's fields resolve
// through, by template name (SPEC §9.11). The repository's alias file is the set's; a package's own
// aliases resolve only that package's templates: its predicate and context before they reach the set,
// its fields in the view and its iri values at say. No package alias enters the set (kton-review A1).
func (r *Runner) TemplatesAndAliases() (ntemplate.Set, map[string]vocab.Aliases, error) {
	set, own, _, _, err := r.templatesFull()
	return set, own, err
}

// RowTemplates are the names of the templates whose claims are rows, not versions (ADR-018, section 5).
func (r *Runner) RowTemplates() (map[string]bool, error) {
	_, _, _, origins, err := r.templatesFull()
	out := map[string]bool{}
	for name, o := range origins {
		if o.Rows {
			out[name] = true
		}
	}
	return out, err
}

// TemplateAllowed is the claim-template ceiling (SPEC §8.1) over the set say signs with, by origin: a
// name the set gives an admitted package's template is allowed, the package admitted it; a name the
// set gives the repository's own template is allowed only when claims.allowedTemplates names it. So a
// package bringing a template of a repository template's name, which the set offers as
// <package>/<name>, neither opens the ceiling for the repository's template nor locks out its own
// (kton-review C1 on #181). A name the set does not hold falls back to the configured names and the
// packages' bare names, so the refusal that follows says why it is missing.
func (r *Runner) TemplateAllowed(name string) (bool, error) {
	set, _, _, origins, err := r.templatesFull()
	if err != nil {
		// The set cannot be read, so nothing tells a package's template from the repository's: only a
		// name the operator configured passes, and the step that reads the set says why it fails;
		// anything else is refused with that reason (kton-review N4 on #181).
		if r.cfg.AllowsTemplate(name) {
			return true, nil
		}
		return false, err
	}
	if _, ok := set.Get(name); ok {
		if origins[name].Package != "" {
			return true, nil
		}
		return r.cfg.AllowsTemplate(name), nil
	}
	if r.cfg.AllowsTemplate(name) {
		return true, nil
	}
	provided, verr := r.provided()
	if verr != nil {
		return false, verr
	}
	for _, t := range provided.Templates {
		if t.Name == name {
			return true, nil
		}
	}
	return false, nil
}

// lookupProvider is vocab.Lookup; a test replaces it to link no provider, or a fake one.
var lookupProvider = vocab.Lookup

// providerModule is the name of the module that brings package templates (vocab.TemplateProvider).
const providerModule = "packages"

// ModuleAbsentError is the configuration admitting what only a module the binary does not link can bring
// (claims.allowedPackages or claims.allowedModules, with no template provider registered). The cockpit
// reports it as the refusal module.absent.
type ModuleAbsentError struct{ Module string }

func (e *ModuleAbsentError) Error() string {
	// The templates provider is the catalog's unit vocab (cockpit/packagesmod).
	return fmt.Sprintf("claims.allowedPackages or claims.allowedModules is set, but this binary does not link the %s module, "+
		"which brings their templates: %s", e.Module, buildgen.NotInThisBuild("vocab"))
}

// provided asks the registered template provider for the templates the configuration admits beyond the
// repository's own. Nothing admitted, nothing asked: the core reads the repository's directory alone. A
// configuration that admits something no linked module can bring is a ModuleAbsentError, not a silent
// shortfall.
func (r *Runner) provided() (vocab.Provided, error) {
	r.offeredMu.Lock()
	defer r.offeredMu.Unlock()
	if r.offered == nil {
		p, err := r.provide()
		r.offered = &offeredVocab{p, err}
	}
	return r.offered.p, r.offered.err
}

// provide asks the provider; provided keeps its answer for the Runner's call.
func (r *Runner) provide() (vocab.Provided, error) {
	sel := vocab.Selection{RepoRoot: r.cfg.RepoRoot, Packages: r.cfg.Raw.Claims.AllowedPackages, Modules: r.cfg.Raw.Claims.AllowedModules}
	if !sel.Configured() {
		return vocab.Provided{}, nil
	}
	p, ok := lookupProvider(providerModule)
	if !ok {
		return vocab.Provided{}, &ModuleAbsentError{Module: providerModule}
	}
	return p.Templates(context.Background(), sel)
}

// rowsOf says a template's JSON declares its claims are rows, not versions ("claims": "rows", ADR-018
// section 5). Anything else, an unreadable body included, is not rows: the kernel reports a body it
// cannot read.
func rowsOf(body []byte) bool {
	// The exact key, read from a map as ktonpkg reads it: a struct field would also take "Claims" or
	// "CLAIMS" (Go matches struct keys case-insensitively), and a template every ktonpkg host reads as
	// versions would be rows here (kton-review C1 on #284).
	var m map[string]json.RawMessage
	if json.Unmarshal(body, &m) != nil {
		return false
	}
	var c string
	return json.Unmarshal(m["claims"], &c) == nil && c == "rows"
}

// TemplateClashes are the package templates left out because an earlier source declares their
// predicate (SPEC §9.11): for doctor.
func (r *Runner) TemplateClashes() []string {
	_, _, clashes, _, _ := r.templatesFull()
	return clashes
}

// RefusedTemplates are the templates the set refused at load, by name, with the kernel's reason: say
// cannot use them, so doctor and say's overview name them instead of leaving them out in silence
// (kton-review N3 on #260). Nil when the set cannot be read at all (doctor names that elsewhere).
func (r *Runner) RefusedTemplates() map[string]string {
	set, _, _, _, err := r.templatesFull()
	if err != nil {
		return nil
	}
	return set.Refused()
}

func (r *Runner) templatesFull() (ntemplate.Set, map[string]vocab.Aliases, []string, map[string]TemplateOrigin, error) {
	r.vocabMu.Lock()
	defer r.vocabMu.Unlock()
	if r.vocab == nil {
		TemplateResolutions.Add(1)
		v := &resolvedVocab{}
		v.set, v.own, v.clashes, v.origins, v.err = r.resolveTemplates()
		r.vocab = v
	}
	v := r.vocab
	return v.set, v.own, v.clashes, v.origins, v.err
}

// resolveTemplates reads the template set: the repository's template directory, the admitted packages'
// templates and the alias files. templatesFull keeps its answer for the rest of the Runner's call.
func (r *Runner) resolveTemplates() (ntemplate.Set, map[string]vocab.Aliases, []string, map[string]TemplateOrigin, error) {
	if why := MisplacedAliases(r.cfg); why != "" {
		return ntemplate.Set{}, nil, nil, nil, fmt.Errorf("%s", why)
	}
	aliasPath := filepath.Join(r.cfg.KtonDir, "aliases.json") // .kton/aliases.json (SPEC §5.6)
	var aliases []byte
	if b, err := os.ReadFile(aliasPath); err == nil {
		aliases = b
	} else if !os.IsNotExist(err) {
		return ntemplate.Set{}, nil, nil, nil, fmt.Errorf("alias file %s: %w", aliasPath, err)
	}
	// Two sources, one set: the repository's own template directory, and the templates the allowed
	// installed packages bring (claims.allowedPackages). A name declared by both is refused by the
	// kernel's set constructor rather than resolved by which was read first.
	raw := map[string][]byte{}
	if ents, err := os.ReadDir(r.cfg.TemplatesDir); err == nil {
		for _, e := range ents {
			n := e.Name()
			if e.IsDir() || !strings.HasSuffix(n, ".json") || n == filepath.Base(aliasPath) {
				continue
			}
			b, err := os.ReadFile(filepath.Join(r.cfg.TemplatesDir, n))
			if err != nil {
				return ntemplate.Set{}, nil, nil, nil, err
			}
			raw[strings.TrimSuffix(n, ".json")] = b
		}
	} else if !os.IsNotExist(err) {
		return ntemplate.Set{}, nil, nil, nil, fmt.Errorf("template directory %s: %w", r.cfg.TemplatesDir, err)
	}
	provided, err := r.provided()
	if err != nil {
		return ntemplate.Set{}, nil, nil, nil, err
	}
	// A package template whose name the repository's own template directory also declares is offered
	// under its qualified name, <package>/<name>, so the two do not take the whole set down.
	//
	// One predicate, one template: the view finds a claim's template, and so the aliases its fields
	// resolve through, by predicate, so a second source declaring a predicate would change how the
	// first's claims read (kton-review P1 on #175). The repository's own templates come first, then
	// the provider's templates in the order it gives them (the packages module: the packages in the order
	// they were admitted, claims.allowedPackages, each one's templates by
	// name; a package template whose predicate an earlier one declares is not offered, and doctor
	// names it.
	origins := map[string]TemplateOrigin{}
	repoOnly, _ := ntemplate.New(raw, aliases)
	claimed := map[string]string{}
	for _, n := range repoOnly.Names() {
		if t, ok := repoOnly.Get(n); ok && t.Predicate != "" {
			if p := repoOnly.Resolve(t.Predicate); claimed[p] == "" {
				claimed[p] = "the repository's template " + n
			}
		}
	}
	var clashes []string
	own := map[string]vocab.Aliases{}
	for _, pt := range provided.Templates {
		name, b, src, al := pt.Name, pt.Body, pt.Origin, pt.Aliases
		origin := TemplateOrigin{Package: src.Package, PackageName: src.Name, Revision: src.Revision}
		var decl struct {
			Predicate string `json:"predicate"`
		}
		if json.Unmarshal(b, &decl) == nil && decl.Predicate != "" {
			p := repoOnly.Resolve(decl.Predicate)
			if by := claimed[p]; by != "" {
				clashes = append(clashes, fmt.Sprintf("the template %s of the package %s declares the predicate %s, which %s declares already: not offered", name, src.Name, p, by))
				continue
			}
			claimed[p] = "the template " + name + " of the package " + src.Name
		}
		if _, local := raw[name]; local && !strings.Contains(name, "/") {
			name = src.Name + "/" + name
			b = vocab.Renamed(b, name)
		}
		raw["package:"+name] = b
		origins[name] = origin
		if !al.Empty() {
			own[name] = al
		}
	}
	set, err := ntemplate.New(raw, aliases)
	if err != nil {
		return ntemplate.Set{}, nil, clashes, nil, err
	}
	aliasHash := hashOf(aliases)
	for _, name := range set.Names() {
		t, _ := set.Get(name)
		t.Predicate = set.Resolve(t.Predicate)
		if t.Context != "" {
			t.Context = set.Resolve(t.Context)
		}
		canon, _ := json.Marshal(t)
		o := origins[name]
		for _, x := range []struct{ what, v string }{{"predicate", t.Predicate}, {"context", t.Context}} {
			if x.v != "" && !isIRI(x.v) && o.Problem == "" {
				o.Problem = fmt.Sprintf("the template %s's %s %s is no IRI: its prefix is declared by no alias file", name, x.what, x.v)
				clashes = append(clashes, o.Problem)
			}
		}
		o.Hash = hashOf(append(append(canon, '\n'), aliasHash...))
		body := raw[name]
		if b, ok := raw["package:"+name]; ok {
			body = b
		}
		o.Rows = rowsOf(body)
		origins[name] = o
	}
	// Reported rather than absorbed: a file in the template directory that is not a template is
	// usually a typo'd one, and silence there means a claim shape the operator believes is
	// configured simply is not.
	if skipped := set.Skipped(); len(skipped) > 0 {
		return set, own, clashes, origins, fmt.Errorf("%s holds %d file(s) that are not templates: %s",
			r.cfg.TemplatesDir, len(skipped), strings.Join(skipped, ", "))
	}
	return set, own, clashes, origins, nil
}

// readRepoFile reads a repo-relative path, refusing anything that leaves the repository or names a
// signing key — the same floor publish holds, for the same reason: this content is committed and
// travels with the record.
func (r *Runner) readRepoFile(rel string) ([]byte, error) {
	if rel == "" {
		return nil, fmt.Errorf("no path given")
	}
	if filepath.IsAbs(rel) || !filepath.IsLocal(rel) {
		return nil, fmt.Errorf("%q must be a repo-relative path inside the repository", rel)
	}
	if strings.HasSuffix(rel, ".key") {
		return nil, fmt.Errorf("%q matches *.key — a private signing key is never attached to a record", rel)
	}
	return os.ReadFile(filepath.Join(r.cfg.RepoRoot, rel))
}

// SigningKey is the private key at path, opened through keyload (ADR-021): the plain hex seed
// keygen writes, or the OpenSSH form with a passphrase. A key that needs a passphrase and has none is
// a *keyload.LockedError. It is opened once per Runner.
func (r *Runner) SigningKey(path string) (ed25519.PrivateKey, error) {
	r.signingMu.Lock()
	defer r.signingMu.Unlock()
	if k, ok := r.signing[path]; ok {
		return k, nil
	}
	k, err := keyload.Load(path)
	if err != nil {
		return nil, err
	}
	if r.signing == nil {
		r.signing = map[string]ed25519.PrivateKey{}
	}
	r.signing[path] = k
	return k, nil
}

// About lists claims about a subject (hash or URI) — used both to serve `ask` and to confirm a
// `say` registered. It returns the claims themselves, so the object — what was actually said — is
// reachable; nekton's prose form carried only the id, predicate and declared signer (upstream #39),
// and a claim you cannot read the content of is a claim you cannot serve.
func (r *Runner) About(ctx context.Context, subject string) ([]ClaimAxis, error) {
	u, err := r.read(ctx)
	if err != nil {
		return nil, err
	}
	reg := u.Nekton
	return claimsFrom(reg.About(subject))
}

// OwnAbout is About over this repository's own claim registry alone, as it is on disk: what a say just
// wrote is there, and confirming it does not need every federation source fetched and joined (16 of 20 s
// of a say in a 4-source registry, userinterface's T12 trace).
func (r *Runner) OwnAbout(subject string) ([]ClaimAxis, error) {
	reg, err := r.OwnClaims()
	if err != nil {
		return nil, err
	}
	return ClaimsAbout(reg, subject)
}

// OwnClaims is this repository's own claim registry as it is on disk, opened read-only (OpenNektonSource)
// the first time a call asks for it and held for the rest of the call: a say's keeping and its read-back,
// and every claim of a batch, read one open. A write through this Runner drops it (wrote), so a read after
// a write opens the store again. A failure to open is not held: the next read tries again.
func (r *Runner) OwnClaims() (*nregistry.Registry, error) {
	if r.ownClaims != nil {
		return r.ownClaims, nil
	}
	OwnClaimOpens.Add(1)
	reg, err := OpenNektonSource(r.cfg.NektonDir)
	if err != nil {
		return nil, err
	}
	r.ownClaims = reg
	return reg, nil
}

// OwnDeferred says whether this repository's own registry holds the claim deferred: stored, but waiting for a
// predecessor it does not hold, so it stays out of About. waitingOn is the scope it waits in.
func (r *Runner) OwnDeferred(claimID string) (waitingOn string, deferred bool, err error) {
	reg, err := r.OwnClaims()
	if err != nil {
		return "", false, err
	}
	_, waitingOn, deferred = reg.DeferredClaim(claimID)
	return waitingOn, deferred, nil
}

// UnionResolveReads counts calls of UnionResolves, so a test can hold that an ordinary say never reads the
// federation, not only that it does not say so (kton-review m3 on #267).
var UnionResolveReads atomic.Int64

// UnionResolves says which of the claims are resolved in the kernel's union of the own claim registry and every
// federation source's, opened in place and read-only, once for all of them, without the plankton side and
// the checks a read's union makes: a say needs this answer only for claims waiting for a predecessor a
// source holds.
func (r *Runner) UnionResolves(ctx context.Context, claimIDs ...string) (map[string]bool, error) {
	UnionResolveReads.Add(1)
	inputs, err := Inputs(ctx, r.cfg)
	if err != nil {
		return nil, err
	}
	unlock, err := readSources(r.cfg)
	if err != nil {
		return nil, err
	}
	defer unlock()
	var dirs []string
	for _, in := range inputs {
		if Exists(in.NektonDir) {
			dirs = append(dirs, in.NektonDir)
		}
	}
	held := map[string]bool{}
	if len(dirs) == 0 {
		return held, nil
	}
	reg, err := nregistry.OpenUnion(dirs...)
	if err != nil {
		return nil, err
	}
	for _, id := range claimIDs {
		_, held[id] = reg.Claim(id)
	}
	return held, nil
}

// ClaimsAbout is About over one opened claim registry.
func ClaimsAbout(reg *nregistry.Registry, subject string) ([]ClaimAxis, error) {
	return claimsFrom(reg.About(subject))
}

// ByAxis is which index `nekton by` searches. It is a required argument of that command, not an
// optional refinement: there is no "search everything" form.
type ByAxis string

const (
	BySigner    ByAxis = "signer"
	ByPredicate ByAxis = "predicate"
	ByObject    ByAxis = "object"
)

// ValidByAxis reports whether s names one of nekton's three `by` indexes.
func ValidByAxis(s string) bool {
	switch ByAxis(s) {
	case BySigner, ByPredicate, ByObject:
		return true
	}
	return false
}

// By lists claims indexed under one of the three axes. The axis argument is not optional: prior
// to this the cockpit called `nekton by <value>` with the axis omitted, which every version of
// nekton back to 0.1 rejects outright with its usage line — so `ask` with query "by" could never
// have returned an answer, despite being advertised in the tool's own schema.
func (r *Runner) By(ctx context.Context, axis ByAxis, value string) ([]ClaimAxis, error) {
	u, err := r.read(ctx)
	if err != nil {
		return nil, err
	}
	reg := u.Nekton
	switch axis {
	case BySigner:
		return claimsFrom(reg.BySigner(value))
	case ByPredicate:
		return claimsFrom(reg.ByPredicate(value))
	case ByObject:
		return claimsFrom(reg.ByObject(value))
	default:
		return nil, fmt.Errorf("unknown axis %q (signer, predicate, object)", axis)
	}
}

// claimsFrom decodes registry records into the axis shape the answer is built from.
//
// It marshals and re-parses rather than reaching into the statement directly, because
// parseClaimsJSON is where the payload's shape is understood — including the cases that matter:
// a payload that will not decode is REPORTED as an unreadable claim rather than dropped, and the
// signature keyids are kept as declared so nothing downstream mistakes them for verified ones.
// Two decoders would disagree exactly there.
func claimsFrom(recs []nregistry.Record) ([]ClaimAxis, error) {
	blob, err := json.Marshal(recs)
	if err != nil {
		return nil, err
	}
	return parseClaimsJSON(string(blob))
}

// --- verification material (kton §8.1) ---

// StoredMaterial is one piece of evidence as the kernel hands it back.
//
// The kernel carries a `verified` field on stored material that is ALWAYS false, and deliberately
// so: it stores material without evaluating it. That field is not mapped here, because carrying it
// would invite a caller to read a kernel-side verdict where none exists. Whether any of this checks
// out is decided by internal/material, on this side.
type StoredMaterial struct {
	Subject   string `json:"subject"`
	Scheme    string `json:"scheme"`
	MediaType string `json:"mediaType"`
	Material  string `json:"material"` // base64 of the scheme's own artifact, exactly as stored
	// Roots are the roots of the stores this material was read in (each the directory that holds the store's
	// .kton/): what a relative locator in it resolves against (backend.ResolveInTree). The same statement in two
	// stores names two places. Empty where a store has no root a file can be read under.
	Roots []string `json:"-"`
}

// AttachFoton records evidence about a foton; AttachClaim does the same for a nekton claim.
//
// mediaType is always passed, never left to the kernel's default table — see config.Attachment.
func (r *Runner) AttachFoton(ctx context.Context, fotonID, scheme, mediaType, file string) error {
	return r.attach(ctx, "plankton", fotonID, scheme, mediaType, file)
}

func (r *Runner) AttachClaim(ctx context.Context, claimID, scheme, mediaType, file string) error {
	return r.attach(ctx, "nekton", claimID, scheme, mediaType, file)
}

func (r *Runner) attach(ctx context.Context, bin, id, scheme, mediaType, file string) error {
	defer r.wrote()
	b, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	blob := base64.StdEncoding.EncodeToString(b)
	if bin == "plankton" {
		reg, oerr := pregistry.Open(r.cfg.PlanktonDir)
		if oerr != nil {
			return oerr
		}
		return reg.AttachMaterial(pregistry.VerificationMaterial{
			Subject: id, Scheme: scheme, MediaType: mediaType, Material: blob,
		})
	}
	reg, oerr := nregistry.Open(r.cfg.NektonDir)
	if oerr != nil {
		return oerr
	}
	return reg.AttachMaterial(nregistry.VerificationMaterial{
		Subject: id, Scheme: scheme, MediaType: mediaType, Material: blob,
	})
}

// MaterialForFoton reads back everything attached to a foton; MaterialForClaim does the same for a
// claim. An empty result is a normal answer, not an error: most records carry no material.
//
// A foton's material is read in every registry of the union, as the foton is: a federated record's
// locators (kton-locator/v1) are attached where its producer wrote it, not in the own registry.
func (r *Runner) MaterialForFoton(ctx context.Context, fotonID string) ([]StoredMaterial, error) {
	if len(r.cfg.Raw.Federation.Sources) == 0 {
		return r.material(ctx, "plankton", fotonID)
	}
	ms, err := r.unionMaterialRooted(ctx, fotonID)
	if err != nil {
		return nil, err
	}
	var out []StoredMaterial
	at := map[string]int{}
	for _, m := range ms {
		k := m.Scheme + "\x00" + m.Material
		i, seen := at[k]
		if !seen {
			i = len(out)
			at[k] = i
			out = append(out, StoredMaterial{Subject: m.Subject, Scheme: m.Scheme, MediaType: m.MediaType, Material: m.Material})
		}
		if m.root != "" && !slices.Contains(out[i].Roots, m.root) {
			out[i].Roots = append(out[i].Roots, m.root)
		}
	}
	return out, nil
}

func (r *Runner) MaterialForClaim(ctx context.Context, claimID string) ([]StoredMaterial, error) {
	return r.material(ctx, "nekton", claimID)
}

// unionMaterial is the plankton material about id in every registry of the union: own and every
// source. The union itself holds records only, so a source producer's statement is read where it is.
// A registry with no plankton store holds no material (the own one before its first publish); one that
// is there and cannot be opened, or a union whose inputs cannot be read, is an error, never an empty
// answer: an empty answer reads as "this record carries no locators". Under ReadPast, Inputs leaves an
// unreadable source out and names it, so only what is left fails here.
func (r *Runner) unionMaterial(ctx context.Context, id string) ([]pregistry.VerificationMaterial, error) {
	ms, err := r.unionMaterialRooted(ctx, id)
	if err != nil {
		return nil, err
	}
	out := make([]pregistry.VerificationMaterial, len(ms))
	for i, m := range ms {
		out[i] = m.VerificationMaterial
	}
	return out, nil
}

// rootedMaterial is a piece of material and the root of the store it was read in ("" when it has none).
type rootedMaterial struct {
	pregistry.VerificationMaterial
	root string
}

func (r *Runner) unionMaterialRooted(ctx context.Context, id string) ([]rootedMaterial, error) {
	inputs, err := Inputs(ctx, r.cfg)
	if err != nil {
		return nil, err
	}
	var out []rootedMaterial
	for _, in := range inputs {
		if !HasStore(in.PlanktonDir) {
			continue
		}
		reg, err := heldPlanktonSource(in.PlanktonDir)
		if err != nil {
			return nil, fmt.Errorf("reading the material about %s in %s: %w", id, in.Name, err)
		}
		root := StoreRoot(in.PlanktonDir)
		if in.Name == Own {
			root = r.cfg.RepoRoot
		}
		for _, m := range reg.Material(id) {
			out = append(out, rootedMaterial{m, root})
		}
	}
	return out, nil
}

// StoreRoot is the root of the store whose plankton registry is at planktonDir: the directory that holds its
// .kton/, where a cockpit repository's files are (ADR-016). A registry in any other layout has no such root, and
// "" says so: a relative locator read there resolves against nothing.
func StoreRoot(planktonDir string) string {
	d := filepath.Clean(planktonDir)
	if filepath.Base(d) != "plankton" || filepath.Base(filepath.Dir(d)) != config.Dir {
		return ""
	}
	return filepath.Dir(filepath.Dir(d))
}

func (r *Runner) material(ctx context.Context, bin, id string) ([]StoredMaterial, error) {
	var out []StoredMaterial
	// A read creates no store: an own registry that is not there yet holds no material (the kernels'
	// Open would make it).
	dir := r.cfg.NektonDir
	if bin == "plankton" {
		dir = r.cfg.PlanktonDir
	}
	if !HasStore(dir) {
		return nil, nil
	}
	if bin == "plankton" {
		if r.ownP == nil {
			reg, err := pregistry.Open(r.cfg.PlanktonDir)
			if err != nil {
				return nil, err
			}
			r.ownP = reg
		}
		for _, m := range r.ownP.Material(id) {
			out = append(out, StoredMaterial{Subject: m.Subject, Scheme: m.Scheme, MediaType: m.MediaType, Material: m.Material,
				Roots: []string{r.cfg.RepoRoot}})
		}
		return out, nil
	}
	if r.ownN == nil {
		reg, err := nregistry.Open(r.cfg.NektonDir)
		if err != nil {
			return nil, err
		}
		r.ownN = reg
	}
	for _, m := range r.ownN.Material(id) {
		out = append(out, StoredMaterial{Subject: m.Subject, Scheme: m.Scheme, MediaType: m.MediaType, Material: m.Material})
	}
	return out, nil
}

// --- scopes (kton §7.4) ---

// Chain places a claim in a scope's hash chain: the scope it belongs to, and the claim it follows.
// Both are required together — the substrate refuses a scoped claim with no prev.
type Chain struct {
	Scope string
	Prev  string
}

// ScopeHead is what `nekton head` reports about a scope's chain. Every field is load-bearing and
// none of them is prose: the kernel deliberately puts its two caveats in the data rather than in a
// line a reader may skip.
type ScopeHead struct {
	Scope string   `json:"scope"`
	Heads []string `json:"heads"`
	// ChainLength counts the claims chained under the seed. Zero is normal: the seed is its own tip.
	ChainLength int `json:"chainLength"`
	// Branched means claims share a prev, so each head commits only to its own branch. The kernel
	// reports the structure and prescribes no remedy — deciding what a seal over a branched scope
	// covers is a consumer's call (kton §7.4), which makes it this cockpit's.
	Branched bool `json:"branched"`
	// Unresolved counts claims that name this scope but whose prev is not held here. A withheld
	// MIDDLE claim leaves its successors unreachable, so the reported tip is PROVISIONAL rather
	// than final — the real head may be behind a claim this store has not seen.
	Unresolved int `json:"unresolved"`
	// Records are the signed envelopes of the heads, by claim id, as the kernel (ScopeHeads) or the union
	// answered them: who signed the claim a say chains onto is in them (SPEC §8.5, another writer's head).
	// A head whose record was not found is absent. Not on the wire.
	Records map[string]core.Envelope `json:"-"`
}

// Head reads the current tip of a scope's chain.
//
// The tip comes from the substrate on every call and is never remembered here. A cockpit that
// cached it would be keeping mutable state about the chain (kton §13 forbids that), and would
// chain onto a stale tip the moment a mirror brought in a peer's claim.
// ErrNoSuchScope is a scope no registry of the union holds a seed for: a fact about the records, as
// opposed to a failure to read them.
var ErrNoSuchScope = errors.New("no such scope")

func (r *Runner) Head(ctx context.Context, scopeID string) (*ScopeHead, error) {
	reg, err := r.scopes(ctx)
	if err != nil {
		return nil, err
	}
	heads, chainLen, ok := reg.Heads(scopeID)
	if !ok {
		return nil, fmt.Errorf("%w %s (no seed for it in this repository or its federation sources)", ErrNoSuchScope, scopeID)
	}
	if len(heads) == 0 {
		return nil, fmt.Errorf("the registry reported scope %s with no head at all; refusing to guess one", scopeID)
	}
	// The union is open already: each head's record is a lookup in it, no further read.
	recs := map[string]core.Envelope{}
	for _, h := range heads {
		if rec, ok := reg.Claim(h); ok {
			recs[h] = rec.Envelope
		}
	}
	return &ScopeHead{
		Scope: scopeID, Heads: heads, ChainLength: chainLen,
		Branched: len(heads) > 1, Unresolved: reg.Unresolved(scopeID), Records: recs,
	}, nil
}

// recordsOf is the heads' envelopes the kernel answered ScopeHeads with, by claim id (the union's records).
func recordsOf(recs map[string]nregistry.Record) map[string]core.Envelope {
	out := make(map[string]core.Envelope, len(recs))
	for id, rec := range recs {
		out[id] = rec.Envelope
	}
	return out
}

// KernelHead reads a scope's head from the kernel's own scope files (registry.ScopeHeads): the scope's
// one file in the own claim registry and in every federation source that exists, which is what the union
// answers for the scope without opening the rest of the stores. It is what a say chains onto and what
// signs: the index is a derived view any local user can write to, so it never decides a head (security
// round 11, A1/A2).
//
// ok is false when the answer is not to be relied on: the kernel reported an error, no store holds the
// scope's seed, a line of the scope's files did not parse (not the whole scope), or there is no head.
// The caller then reads the union with Head.
func (r *Runner) KernelHead(ctx context.Context, scopeID string) (head *ScopeHead, ok bool) {
	inputs, err := Inputs(ctx, r.cfg)
	if err != nil {
		return nil, false
	}
	var dirs []string
	for _, in := range inputs {
		if Exists(in.NektonDir) {
			dirs = append(dirs, in.NektonDir)
		}
	}
	if len(dirs) == 0 {
		return nil, false
	}
	h, err := nregistry.ScopeHeads(scopeID, dirs...)
	if err != nil || !h.Known || h.Unreadable > 0 || len(h.Heads) == 0 {
		return nil, false
	}
	return &ScopeHead{
		Scope: scopeID, Heads: h.Heads, ChainLength: h.ChainLen,
		Branched: len(h.Heads) > 1, Unresolved: h.Unresolved,
		Records: recordsOf(h.Records),
	}, true
}

// ScopeChain returns every claim this registry holds that names scopeID, in the order the registry
// received them.
//
// Reading order from the registry rather than by walking prev is deliberate: a scope's claims live
// in one append-only file, so arrival order is a fact the store already has, while the prev links
// are the separate, independently checkable statement about what each writer believed preceded
// them. Keeping the two apart is what makes a disagreement between them visible at all.
func (r *Runner) ScopeChain(ctx context.Context, scopeID string) ([]ScopeClaim, error) {
	reg, err := r.scopes(ctx)
	if err != nil {
		return nil, err
	}
	recs := reg.Records(0)
	all, err := claimsFrom(recs)
	if err != nil {
		return nil, err
	}
	envelopes := map[string]json.RawMessage{}
	for _, rec := range recs {
		b, merr := json.Marshal(rec.Envelope)
		if merr != nil {
			return nil, merr
		}
		envelopes[rec.ClaimID] = b
	}
	chain := make([]ScopeClaim, 0, len(all))
	for _, c := range all {
		if c.Scope == scopeID {
			chain = append(chain, ScopeClaim{ClaimAxis: c, Envelope: envelopes[c.ID]})
		}
	}
	return chain, nil
}

// ScopeClaim is one claim in a scope, carried WITH its signed envelope.
//
// The envelope travels because a claim whose predecessor this registry cannot resolve is held but
// is not retrievable by id: `records` returns it and `verify <id>` answers "no claim in the
// registry". Verifying such a claim therefore has to go through its bytes. Reading that distinction
// out of the kernel's error text would be parsing prose, and treating any verify failure as
// "unresolvable" would swallow the operational errors SPEC §9.1 insists stay loud.
type ScopeClaim struct {
	ClaimAxis
	Envelope json.RawMessage
}

// Seed reports the scope's genesis statement — who opened it, when, under what name, and the
// `responsible` identities kton §7.4 lets a seed name. Membership is FIXED BY THE SEED, so this is
// where "who was supposed to write here" is written down; the kernel stores it and interprets none
// of it, and the reference implementation emits no `responsible` at all.
func (r *Runner) Seed(ctx context.Context, scopeID string) (*ScopeSeed, error) {
	reg, err := r.scopes(ctx)
	if err != nil {
		return nil, err
	}
	rec, ok := reg.Claim(scopeID)
	if !ok {
		return nil, fmt.Errorf("no such scope %s (no seed for it in this repository or its federation sources)", scopeID)
	}
	st, _, perr := nclaim.ParseEnvelope(rec.Envelope)
	if perr != nil {
		return nil, fmt.Errorf("the seed of scope %s is not readable: %w", scopeID, perr)
	}
	var body struct {
		Scope       string                `json:"scope"`
		Genesis     bool                  `json:"genesis"`
		By          string                `json:"by"`
		When        string                `json:"when"`
		Parent      struct{ Hash string } `json:"parent"`
		Responsible []string              `json:"responsible"`
	}
	if jerr := json.Unmarshal(st.Predicate, &body); jerr != nil {
		return nil, fmt.Errorf("the seed of scope %s is not readable: %w", scopeID, jerr)
	}
	if !body.Genesis {
		return nil, fmt.Errorf("%s is not a scope seed: its statement does not carry genesis", scopeID)
	}
	env, merr := json.Marshal(rec.Envelope)
	if merr != nil {
		return nil, merr
	}
	return &ScopeSeed{
		ID: scopeID, Name: body.Scope, By: body.By, When: body.When,
		Parent: body.Parent.Hash, Responsible: body.Responsible, Envelope: env,
	}, nil
}

// scopes is the nekton side of the union: a scope is read over every source this repository
// federates, like any other record, so a seed or a claim a source brought in is found — and so the
// tip a claim chains onto is the head over everything held, not over the own registry alone. Trust
// does not widen with it: whoever reads a seed or a claim from here verifies it against the tiers.
func (r *Runner) scopes(ctx context.Context) (*nregistry.Registry, error) {
	u, err := r.read(ctx)
	if err != nil {
		return nil, fmt.Errorf("opening the nekton registries: %w", err)
	}
	return u.Nekton, nil
}

// ScopeSeed is a scope's genesis statement: the one place its membership is defined.
type ScopeSeed struct {
	ID          string   `json:"id"`
	Name        string   `json:"name,omitempty"`
	By          string   `json:"by,omitempty"`
	When        string   `json:"when,omitempty"`
	Parent      string   `json:"parent,omitempty"`
	Responsible []string `json:"responsible,omitempty"`
	// Envelope is the seed's signed bytes, so a reader can verify who seeded it against its own
	// tiers; a seed from a federation source is otherwise anybody's word.
	Envelope json.RawMessage `json:"-"`
}

// SealPredicate is the term a seal claim uses: the child scope is the subject, the head it was
// sealed at is the object. It is kton's own term since kton v0.5.5 (vocab.SealedAt, with closedAt and
// reopenedAt as the scope conventions in kton's spec/vocabulary.md), so this cockpit no longer mints it; the
// value is unchanged, so seals already signed keep meaning the same.
const SealPredicate = kv.SealedAt

// SealScope records a child scope's current head as a claim chained into its parent.
//
// Written through `nekton claim` rather than through a template, deliberately: a template is
// reachable from the claim ceiling a session writes against, and a seal that a session could forge
// would be worth nothing. This path takes no template and is only reachable from an operator
// subcommand.
//
// Sealing is repeatable and is meant to be repeated. Each seal fixes a point the chain can no
// longer be rewound behind, because the parent now carries that head: dropping the tail afterwards
// produces a chain whose head no longer matches what the parent recorded. That is what closes the
// gap SPEC §9.6 otherwise has to state as a limit — tail truncation is undetectable IN-BAND, and a seal
// is the out-of-band record that detects it.
func (r *Runner) SealScope(ctx context.Context, childScope, childHead, parentScope, parentHead, signKey string) (string, error) {
	defer r.wrote()
	keyid, err := r.KeyID(ctx, pubHalfOf(signKey))
	if err != nil {
		return "", fmt.Errorf("reading the keyid to seal under: %w", err)
	}
	// Built as a spec rather than through a template, deliberately: a template is what the claim
	// ceiling is expressed in, and a seal a session could forge would be worth nothing.
	spec := nclaim.Spec{
		Subject:   []nclaim.SubjectSpec{{Hash: childScope}},
		Predicate: SealPredicate,
		Object:    map[string]any{"hash": childHead},
		By:        "key:" + keyid,
		When:      time.Now().UTC().Format(time.RFC3339),
		Scope:     parentScope,
		Prev:      parentHead,
	}
	priv, err := r.SigningKey(signKey)
	if err != nil {
		return "", err
	}
	env, id, err := nclaim.SignWith(spec, priv)
	if err != nil {
		return "", fmt.Errorf("signing the seal: %w", err)
	}
	reg, err := nregistry.Open(r.cfg.NektonDir)
	if err != nil {
		return "", fmt.Errorf("opening the nekton registry: %w", err)
	}
	if _, _, err := reg.Add(env); err != nil {
		return "", fmt.Errorf("the seal was signed but the registry refused it: %w", err)
	}
	return id, nil
}

// SeedScope opens a scope and returns its id. An operator action, never a verb: a scope exists
// before the session that writes into it.
func (r *Runner) SeedScope(ctx context.Context, name, signKey, parentScope string) (string, error) {
	defer r.wrote()
	keyid, err := r.KeyID(ctx, pubHalfOf(signKey))
	if err != nil {
		return "", fmt.Errorf("reading the keyid to seed under: %w", err)
	}
	body := map[string]any{
		"scope":   name,
		"genesis": true,
		"by":      "key:" + keyid,
		"when":    time.Now().UTC().Format(time.RFC3339),
	}
	if parentScope != "" {
		// A Ref — {hash} — not the subject shape {"digest":{"sha256":…}}. The two look
		// interchangeable and are not: a parent emitted in the wrong one resolves to nothing, in a
		// claim id that is permanent.
		h, ok := core.NormalizeContentHash(parentScope)
		if !ok {
			return "", fmt.Errorf("parent %q is not a scope id (sha256:<64 hex>)", parentScope)
		}
		body["parent"] = map[string]any{"hash": h}
	}
	// PredicateBody rather than the convenience fields: a seed has no predicate at all — it carries
	// scope/genesis/by/when/parent, which is a different statement shape (kton §7.4).
	spec := nclaim.Spec{
		Subject:       []nclaim.SubjectSpec{{URI: "urn:nekton:scope:" + name}},
		PredicateType: nclaim.ScopePredicateType,
		PredicateBody: body,
	}
	priv, err := r.SigningKey(signKey)
	if err != nil {
		return "", err
	}
	env, id, err := nclaim.SignWith(spec, priv)
	if err != nil {
		return "", fmt.Errorf("signing the seed: %w", err)
	}
	reg, err := nregistry.Open(r.cfg.NektonDir)
	if err != nil {
		return "", fmt.Errorf("opening the nekton registry: %w", err)
	}
	if _, _, err := reg.Add(env); err != nil {
		return "", fmt.Errorf("the seed was signed but the registry refused it: %w", err)
	}
	return id, nil
}

// pubHalfOf turns keys/x.key into keys/x.pub — keygen writes both side by side.
func pubHalfOf(privateKeyPath string) string {
	return strings.TrimSuffix(privateKeyPath, ".key") + ".pub"
}

// FotonFile is one file a record names, with the locator it carries.
type FotonFile struct {
	Path string   `json:"path,omitempty"`
	Hash string   `json:"hash,omitempty"`
	URI  []string `json:"uri,omitempty"`
}

// FotonRecord is what one foton says about itself.
//
// Two first-time users, working independently, reported the same thing as their single biggest
// obstacle: a foton id is only ever an answer and never a question. Every lineage query takes a
// FILE hash, so given the id a publish just handed back, there was no way to ask what that run did
// — while `plankton show` printed it in full, one layer down. Nothing was missing; it was unexposed.
type FotonDetail struct {
	ID          string `json:"id"`
	Cmd         string `json:"cmd,omitempty"`
	Kind        string `json:"kind,omitempty"`
	Environment string `json:"environment,omitempty"`
	EnvRef      string `json:"envRef,omitempty"`
	// RanIn is each trusted producer's own account of where it ran this record, when the record
	// carries the concrete environment rather than covering it (ADR-010). EnvRef is then the
	// account of SignerKeyID, and empty when that signer gave none.
	RanIn       []RanIn     `json:"ranIn,omitempty"`
	SignerKeyID string      `json:"signerKeyId,omitempty"`
	Inputs      []FotonFile `json:"inputs"`
	Outputs     []FotonFile `json:"outputs"`
}

// RanIn is one producer's signed account of the concrete environment it ran a record in.
type RanIn struct {
	EnvRef string `json:"envRef"`
	Signer string `json:"signer"` // keyid of the key that signed both the record and this account
}

// Foton is the kernel's own foton for an id, read from the union like every other read.
func (r *Runner) Foton(ctx context.Context, id string) (*core.Foton, error) {
	u, err := r.read(ctx)
	if err != nil {
		return nil, err
	}
	reg := u.Plankton
	f, ok := reg.Foton(id)
	if !ok {
		return nil, fmt.Errorf("no foton %s in this registry", id)
	}
	return f, nil
}

// FotonByID reads one record out of this repo's registry, by the id a publish returned.
func (r *Runner) FotonByID(ctx context.Context, id string) (*FotonDetail, error) {
	u, err := r.read(ctx)
	if err != nil {
		return nil, err
	}
	reg := u.Plankton
	f, ok := reg.Foton(id)
	if !ok {
		return nil, fmt.Errorf("no foton %s in this repo's registry", id)
	}
	rec := &FotonDetail{ID: id, Kind: f.Protocol.Kind}
	if d, dok := f.Protocol.Descriptor["cmd"].(string); dok {
		rec.Cmd = d
	}
	if d, dok := f.Protocol.Descriptor["environment"].(string); dok {
		rec.Environment = d
	}
	if d, dok := f.Protocol.Descriptor["envRef"].(string); dok {
		rec.EnvRef = d
	}
	if env, eok := reg.Envelope(id); eok {
		// The key that actually VERIFIED, never the one the record declares about itself — so the
		// candidates are this repo's configured keys, and a record signed by nobody it trusts
		// reports no signer rather than reporting the signer it claims to have.
		if keys, kerr := TrustKeys(r.cfg, ""); kerr == nil {
			rec.SignerKeyID = signedby.Signer(env, keys)
			if rec.EnvRef == "" && rec.Environment != "" {
				ms, merr := r.unionMaterial(ctx, id)
				if merr != nil {
					return nil, merr
				}
				rec.RanIn = carriedEnv(env, ms, keys)
				// EnvRef stands next to SignerKeyID wherever it is shown, so it is that signer's own
				// account or nothing: another producer's image is in RanIn, under its own signer.
				for _, ri := range rec.RanIn {
					if ri.Signer == rec.SignerKeyID {
						rec.EnvRef = ri.EnvRef
					}
				}
			}
		}
	}
	for _, in := range f.Inputs {
		rec.Inputs = append(rec.Inputs, FotonFile{Path: in.Path, Hash: in.Hash, URI: in.URI})
	}
	for _, o := range f.Outputs {
		rec.Outputs = append(rec.Outputs, FotonFile{Path: o.Path, Hash: o.Hash, URI: o.URI})
	}
	return rec, nil
}

// HashFile is Hash for a path that is already absolute, or relative to the process rather than to
// the repo. Same hash, same kernel function — what differs is only how the caller got there.
func (r *Runner) HashFile(ctx context.Context, absPath string) (string, error) {
	b, err := os.ReadFile(absPath)
	if err != nil {
		return "", err
	}
	return core.HashBytes(b), nil
}

// OwnScope finds a scope this repository opened itself, by name: a seed with that name, signed by
// the key at signKey (verified, not declared). It is how the scope `cockpit install` opens for an
// installation is found again without the operator copying its id into the configuration. "" when
// there is none; an error when there are several, because a name that means two scopes is not a
// name to write under.
func (r *Runner) OwnScope(ctx context.Context, name, signKey string) (string, error) {
	defer r.wrote()
	pubRaw, err := os.ReadFile(pubHalfOf(signKey))
	if err != nil {
		return "", err
	}
	pub, err := core.ParsePublicKeyHex(strings.TrimSpace(string(pubRaw)))
	if err != nil {
		return "", err
	}
	if !HasStore(r.cfg.NektonDir) {
		return "", nil // nothing said here yet; a lookup creates no store
	}
	reg, err := nregistry.Open(r.cfg.NektonDir)
	if err != nil {
		return "", err
	}
	var found []string
	for _, rec := range reg.Records(0) {
		st, _, err := nclaim.ParseEnvelope(rec.Envelope)
		if err != nil || st.PredicateType != nclaim.ScopePredicateType {
			continue
		}
		var body struct {
			Scope   string `json:"scope"`
			Genesis bool   `json:"genesis"`
		}
		if json.Unmarshal(st.Predicate, &body) != nil || !body.Genesis || body.Scope != name {
			continue
		}
		if core.VerifiedSignerKeyID(rec.Envelope, []ed25519.PublicKey{pub}) == "" {
			continue
		}
		found = append(found, rec.ClaimID)
	}
	switch len(found) {
	case 0:
		return "", nil
	case 1:
		return found[0], nil
	}
	return "", fmt.Errorf("this repository opened %d scopes named %q: %s", len(found), name, strings.Join(found, ", "))
}

// Reused is a recorded run a tool shim can answer a call from: its id and its outputs.
type Reused struct {
	ID      string
	Outputs []ffoton.FileSpec
}

// OwnHits are the records of this repository's plankton registry under actionKey that the key at
// signKey signed and that are not conditional, in the registry's order (ADR-014, section 8: until a
// record carries the paths its run looked for and missed, a shim reuses only what it recorded
// itself). The signature is verified, never read from the envelope's keyid.
func (r *Runner) OwnHits(actionKey, signKey string) ([]Reused, error) {
	priv, err := r.SigningKey(signKey)
	if err != nil {
		return nil, err
	}
	pub := []ed25519.PublicKey{priv.Public().(ed25519.PublicKey)}
	if !HasStore(r.cfg.PlanktonDir) {
		return nil, nil // nothing recorded here yet; a lookup creates no store
	}
	reg, err := pregistry.Open(r.cfg.PlanktonDir)
	if err != nil {
		return nil, fmt.Errorf("opening the plankton registry: %w", err)
	}
	var out []Reused
	for _, h := range reg.ReuseHits(actionKey) {
		env, ok := reg.Envelope(h.FotonID)
		if !ok || core.VerifiedSignerKeyID(env, pub) == "" || len(h.Conditions) > 0 {
			continue
		}
		f, ok := reg.Foton(h.FotonID)
		if !ok {
			continue
		}
		rec := Reused{ID: h.FotonID}
		for _, o := range f.Outputs {
			rec.Outputs = append(rec.Outputs, ffoton.FileSpec{Path: o.Path, Hash: o.Hash})
		}
		out = append(out, rec)
	}
	return out, nil
}

// hashOf is the sha256 content hash of b, as ktonpkg names a member.
func hashOf(b []byte) string {
	h := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(h[:])
}
