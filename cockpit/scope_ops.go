package cockpit

// scope_ops.go is the operator's side of scopes as a Go API: opening one, sealing it into its parent,
// and judging one somebody sent you. The command line (`cockpit scope seed|seal|read`) parses, calls
// these and prints; nothing of what they decide lives there (PRINCIPLES.md, principle 3).
//
// None of it is a verb. A session chains claims into a scope the configuration already names; it
// cannot open one, cannot seal one, and cannot reach a registry other than its own. These three are
// work done at a desk, like `doctor` and `show`, so they are not behind a verbs.* flag. They do
// load the configuration, and with it the anti-wrong-folder guard.
//
// There is deliberately no `share`. A scope IS one append-only file —
// registry/nekton/objects/<scope-id>.nekton.jsonl, with the seed as its first line — so handing one
// over is `cp`. What the cockpit adds is on the RECEIVING side, where a foreign file has to be judged
// against this repository's own trust configuration; that is ScopeRead.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/scope"
)

// ScopeSeedRequest opens a scope.
type ScopeSeedRequest struct {
	// Name is what this repository calls the scope. It may not contain '@': that is reserved for the
	// scopes install opens (<package>@<label>).
	Name string
	// Parent is empty, a name this repository configures, or a scope id (sha256:...).
	Parent string
	// As signs the seed with this key of identity.keyring (<name>-claims.key), as say --as does
	// (SPEC §8.7); empty signs with the checkout's nekton key.
	As string
}

// ScopeSeedResult is the scope that was opened. The configuration is NOT edited: ConfigLine is what
// the operator adds to it, because cockpit.config.json is the one file a session cannot reach and a
// tool that rewrote it would make the ceiling something a process changes rather than something a
// person sets.
type ScopeSeedResult struct {
	Name string `json:"name"`
	ID   string `json:"id"`
	// Parent is the resolved parent scope id; empty when the scope has none (and so cannot be sealed).
	Parent string `json:"parent,omitempty"`
	// ConfigLine is the member to add under .kton/cockpit.config.json so claims may name the scope.
	ConfigLine string `json:"configLine"`
	// Key names the key that signed the seed: its file name without .key, and its keyid
	// (userinterface d7df2da7: a person must see which key signed the seed).
	Key   string `json:"key"`
	KeyID string `json:"keyId"`
}

// ScopeSeed opens a scope of Name, once per name and key.
//
// Refusals: scope.name (empty, starts with '-', or contains '@'), identity.as (As names no usable key), scope.unknown (Parent names no configured scope),
// scope.exists (this repository opened the name already; SPEC §8.5). When the seed is in the store but
// committing or sharing it failed, the result is returned with the id AND an error that says so: the
// scope is opened and is not to be seeded again.
func (c *Cockpit) ScopeSeed(ctx context.Context, req ScopeSeedRequest) (*ScopeSeedResult, error) {
	name := req.Name
	if name == "" {
		return nil, Refuse("scope.name", "SPEC §8.5", "a scope needs a name")
	}
	// A name is never a flag: `scope seed --help` once signed a genesis claim for a scope named "--help"
	// (userinterface da39fdd8), and a seed cannot be taken back.
	if strings.HasPrefix(name, "-") {
		return nil, Refuse("scope.name", "SPEC §8.5", "%q: a scope name cannot start with '-' (it reads as a flag)", name)
	}
	// '@' is reserved for the scopes install opens, <package>@<label>, so a records scope can never
	// share a name with an installed package's (userinterface, S6).
	if strings.Contains(name, "@") {
		return nil, Refuse("scope.name", "SPEC §8.5", "%q: '@' is reserved for installed packages' scopes (<package>@<label>); name a records scope without it", name)
	}
	cfg, err := config.Load(ctx, c.dir())
	if err != nil {
		return nil, err
	}
	parentID, err := resolveScopeRef(cfg, req.Parent)
	if err != nil {
		return nil, err
	}

	// One scope per name and key: a second seed would make the name mean two scopes, which say and
	// install then refuse to write under. Checked and seeded under the claims lock, so two seeds at once
	// cannot both pass the check (qm-dev-provenance, 20.11.).
	signKey := cfg.NektonKey
	if req.As != "" {
		k, why := keyAs(cfg, req.As)
		if why != "" {
			return nil, Refuse("identity.as", "SPEC §8.7", "%s", why)
		}
		signKey = k
	}
	r := binaries.New(cfg)
	keyID, err := r.KeyID(ctx, strings.TrimSuffix(signKey, ".key")+".pub")
	if err != nil {
		return nil, err
	}
	if err := UnlockKeys(r, signKey); err != nil {
		return nil, err
	}
	unlock, err := r.LockClaims()
	if err != nil {
		return nil, err
	}
	existing, err := r.OwnScope(ctx, name, signKey)
	if err != nil {
		unlock()
		return nil, err
	}
	if existing != "" {
		unlock()
		return nil, Refuse("scope.exists", "SPEC §8.5",
			"this repository opened scope %q already: %s. Configure that one; a second seed of the name would make it mean two scopes", name, existing)
	}
	id, err := r.SeedScope(ctx, name, signKey, parentID)
	unlock()
	if err != nil {
		return nil, err
	}
	// The seed is in the store: it is committed whatever the caller cancels (SPEC §6).
	ctx = AfterStored(ctx)
	res := &ScopeSeedResult{
		Name: name, ID: id, Parent: parentID,
		ConfigLine: fmt.Sprintf("\"claims\": { \"scopes\": { %q: %q } }", name, id),
		Key:        strings.TrimSuffix(filepath.Base(signKey), ".key"), KeyID: keyID,
	}
	if _, err := PersistStrict(ctx, cfg, []string{config.Rel("nekton")}, "scope: seed "+name); err != nil {
		return res, fmt.Errorf("the scope %q is opened and in the store (%s), but committing or sharing it failed: %w. Do not seed it again: configure this id, and the next write commits it", name, id, err)
	}
	return res, nil
}

// ScopeSealRequest seals a scope into its parent.
type ScopeSealRequest struct {
	// Name is a scope this repository configures under claims.scopes.
	Name string
}

// ScopeSealResult is the seal that was recorded.
type ScopeSealResult struct {
	Name string `json:"name"`
	// Head is the scope head the seal fixes.
	Head string `json:"head"`
	// ChainLength is the number of claims the seal fixes.
	ChainLength int `json:"chainLength"`
	// Parent is the scope the seal was recorded in, and ClaimID the claim that records it there.
	Parent  string `json:"parent"`
	ClaimID string `json:"claimId"`
	// Warnings are what a person should know about the head that was sealed (several heads, a
	// predecessor this registry does not hold). The command line prints them to stderr.
	Warnings []string `json:"warnings,omitempty"`
}

// ScopeSeal records the scope's current head in its parent.
//
// Repeatable on purpose. Each seal fixes a point the chain can no longer be rewound behind: the
// parent now carries that head, so dropping the tail afterwards yields a chain whose head no longer
// matches what was recorded. Sealing twice is not a mistake, it is the ratchet — seal after the
// rules are written, seal again after the work is done.
//
// Refusals: scope.unknown (neither a configured name nor one this checkout seeded), scope.noparent (the seed names no parent),
// scope.parentmissing (the parent is not in this registry).
func (c *Cockpit) ScopeSeal(ctx context.Context, req ScopeSealRequest) (*ScopeSealResult, error) {
	cfg, err := config.Load(ctx, c.dir())
	if err != nil {
		return nil, err
	}
	name := req.Name
	r := binaries.New(cfg)
	// A child this checkout seeded (`scope seed <name> --parent …`) is sealed by its name, as say writes into
	// it, with or without a claims.scopes entry (SPEC §8.5).
	child, why := scopeNamed(ctx, r, cfg, name, cfg.NektonKey)
	if why != "" {
		return nil, Refuse("scope.unknown", "SPEC §8.5", "%s", why)
	}
	if err := UnlockKeys(r, cfg.NektonKey); err != nil {
		return nil, err
	}
	// From reading the two heads until the seal is stored, as say (kton-review M1 on #183).
	unlockClaims, err := r.LockClaims()
	if err != nil {
		return nil, err
	}
	claimsLocked := true
	releaseClaims := func() {
		if claimsLocked {
			claimsLocked = false
			unlockClaims()
		}
	}
	defer releaseClaims()
	seed, err := r.Seed(ctx, child)
	if err != nil {
		return nil, err
	}
	if seed.Parent == "" {
		return nil, Refuse("scope.noparent", "SPEC §8.5", "scope %q (%s) names no parent, so there is nowhere to record its head.\n"+
			"  A seed covers its parent, so this cannot be added afterwards — the scope would have to be\n"+
			"  opened again with --parent, and its existing claims belong to the old one", name, child)
	}
	childHead, err := r.Head(ctx, child)
	if err != nil {
		return nil, err
	}
	parentHead, err := r.Head(ctx, seed.Parent)
	if errors.Is(err, binaries.ErrNoSuchScope) {
		return nil, Refuse("scope.parentmissing", "SPEC §8.5", "scope %q names parent %s, which this registry does not hold", name, seed.Parent)
	}
	if err != nil {
		return nil, err // reading the parent failed: an error, not a refusal (kton-review on #290)
	}
	res := &ScopeSealResult{Name: name, Parent: seed.Parent}
	if len(childHead.Heads) > 1 {
		res.Warnings = append(res.Warnings, fmt.Sprintf("%q has %d heads, so this seal fixes ONE branch and says nothing\n"+
			"  about the others. `cockpit_ask` query \"scope\" reports them.", name, len(childHead.Heads)))
	}
	if childHead.Unresolved > 0 {
		res.Warnings = append(res.Warnings, fmt.Sprintf("%d claim(s) in %q have a predecessor this registry does not hold,\n"+
			"  so the head being sealed is the current KNOWN one and may not be the chain's last.", childHead.Unresolved, name))
	}

	claimID, err := r.SealScope(ctx, child, childHead.Heads[0], seed.Parent, parentHead.Heads[0], cfg.NektonKey)
	if err != nil {
		return nil, err
	}
	// The seal is in the store: it is committed whatever the caller cancels (SPEC §6).
	ctx = AfterStored(ctx)
	releaseClaims()
	res.Head, res.ChainLength, res.ClaimID = childHead.Heads[0], childHead.ChainLength, claimID
	_, persistWarning, recordsPending, err := persistStrictWarned(ctx, cfg, []string{config.Rel("nekton")}, "scope: seal "+name)
	if persistWarning != "" {
		res.Warnings = append(res.Warnings, persistWarning)
	}
	if recordsPending != nil {
		res.Warnings = append(res.Warnings, recordsPending.Code+": "+recordsPending.Reason)
	}
	if err != nil {
		return res, fmt.Errorf("the seal was recorded but committing it failed: %w", err)
	}
	return res, nil
}

// ScopeReadRequest names a scope somebody sent. Give File or Data, not both.
type ScopeReadRequest struct {
	// File is the path of the received scope file (one JSON record per line).
	File string
	// Data is the received file's content.
	Data []byte
}

// ScopeReadResult is the judgement of a received scope against this repository's trust.
type ScopeReadResult struct {
	ScopeID string       `json:"scopeId"`
	Verdict *SealVerdict `json:"verdict"`
	Line    string       `json:"line"`
}

// ScopeRead judges a scope somebody sent, against THIS repository's trust configuration, without
// letting any of it into this repository's own registry.
//
// A scope is one file and that file is a registry's whole storage for it, so the received file is
// read where it lies — copied into a directory of its own, read, thrown away. Nothing is ingested:
// a reader of someone else's review is not thereby making statements in their own store.
//
// Refusals: argument (neither or both of File and Data), scope.empty (no readable records),
// scope.notscope (records, but none is a scope seed).
func (c *Cockpit) ScopeRead(ctx context.Context, req ScopeReadRequest) (*ScopeReadResult, error) {
	if (req.File == "") == (req.Data == nil) {
		return nil, Refuse("argument", "", "scope read takes a file or its data, not neither and not both")
	}
	cfg, err := config.Load(ctx, c.dir())
	if err != nil {
		return nil, err
	}
	received, label := req.Data, "the data"
	if req.File != "" {
		label = req.File
		if received, err = os.ReadFile(req.File); err != nil {
			return nil, err
		}
	}
	// The scope's identity comes from the file's CONTENTS, not from its name. A received file is a
	// thing somebody emailed you; it may well arrive as review.jsonl, and a registry keyed by
	// whatever the sender's filesystem happened to call it would be a registry keyed by a guess.
	// The seed is a record in the file and its claim id IS the scope id, so the file says who it is.
	ids := claimIDsIn(received)
	if len(ids) == 0 {
		return nil, Refuse("scope.empty", "SPEC §9.6", "%s holds no readable records; a scope file is one JSON record per line", label)
	}

	dir, err := os.MkdirTemp("", "cockpit-received-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	objects := filepath.Join(dir, "objects", "scope")
	if err := os.MkdirAll(objects, 0o755); err != nil {
		return nil, err
	}
	// The format marker travels from this repo's own registry: it says which layout wrote the file,
	// and a reader that guessed would be the stale-binary failure in a new place.
	if b, rerr := os.ReadFile(filepath.Join(cfg.NektonDir, "objects", ".format")); rerr == nil {
		_ = os.WriteFile(filepath.Join(dir, "objects", ".format"), b, 0o600)
	}

	// A registry files a scope under its id, so the id has to be known before the file is placed.
	// Each record in the file is a candidate; the seed is the one that reports genesis. In practice
	// it is the first line, so this loop runs once — it exists so a file that arrived out of order
	// is read rather than refused.
	foreign := *cfg
	foreign.NektonDir = dir
	run := binaries.New(&foreign)
	var scopeID string
	for _, candidate := range ids {
		path := filepath.Join(objects, strings.TrimPrefix(candidate, "sha256:")+".nekton.jsonl")
		if werr := os.WriteFile(path, received, 0o600); werr != nil {
			return nil, werr
		}
		if _, serr := run.Seed(ctx, candidate); serr == nil {
			scopeID = candidate
			break
		}
		if rerr := os.Remove(path); rerr != nil {
			return nil, rerr
		}
	}
	if scopeID == "" {
		return nil, Refuse("scope.notscope", "SPEC §9.6", "%s holds %d record(s) but none of them is a scope seed, so this is not a scope file",
			label, len(ids))
	}

	// The same verdict a session gets from `ask`, computed against a registry that is only this
	// file — and against THIS repository's trust tiers, which is the whole reason the cockpit is
	// involved rather than `cat`.
	verdict, _, err := scope.Describe(ctx, &foreign, run, scopeID)
	if err != nil {
		return nil, err
	}
	return &ScopeReadResult{ScopeID: scopeID, Verdict: verdict, Line: verdict.Line()}, nil
}

// resolveScopeRef turns a parent argument into a scope id: either a name this repo configures, or
// an id given outright. Empty stays empty.
func resolveScopeRef(cfg *config.Config, ref string) (string, error) {
	if ref == "" {
		return "", nil
	}
	if strings.HasPrefix(ref, "sha256:") {
		return ref, nil
	}
	id, configured, ok := cfg.ScopeID(ref)
	if !ok {
		return "", Refuse("scope.unknown", "SPEC §8.5", "no claim scope named %q in this repo's config; it has: %s",
			ref, strings.Join(configured, ", "))
	}
	return id, nil
}

// claimIDsIn reads the record ids out of a scope file, in the order they appear.
//
// Tolerant of a line it cannot parse rather than refusing the file: a scope file is append-only and
// a torn last write is a real thing, and losing the whole review because one line is short would
// be a worse answer than reading the rest and letting the seal verdict report the gap.
func claimIDsIn(file []byte) []string {
	var ids []string
	for _, line := range strings.Split(string(file), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var rec struct {
			ClaimID string `json:"claimId"`
		}
		if err := json.Unmarshal([]byte(line), &rec); err != nil || rec.ClaimID == "" {
			continue
		}
		ids = append(ids, rec.ClaimID)
	}
	return ids
}
