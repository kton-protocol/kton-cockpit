// Package closed decides which scopes a repository reads as closed (ADR-023).
//
// A close is a claim chained into the parent of the scope it closes, and a reader decides whether it
// counts. That decision is the reader's alone, from its own configuration and the kernel's reads, so it
// lives here once and the index, the container projection, `scope list`, `say` and `ask` all take it
// from here:
//
//   - the claim must be chained into the scope's own parent (a close in any other scope says nothing);
//   - it must be signed by a key in this repository's `close` trust tier, or by the lead pinned for
//     that scope in claims.leads. A key that merely signed the seed is not enough (kton-review C1);
//   - of a scope's valid closes and reopens, the latest in the parent's chain decides;
//   - and a valid close is void unless the scope, read by the kernel across the registries, has exactly
//     the head the close names, nothing unresolved and nothing unreadable (kton-review C2, C3).
//
// Nothing here parses a registry file or walks a chain on its own account: claims, signatures and
// heads are the kernel's answers (AGENTS.md), and what is added is the judgment of whom to believe.
package closed

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	nregistry "kton.dev/nekton/registry"
	"kton.dev/plankton/core"

	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/index"
	"github.com/kton-protocol/kton-cockpit/internal/verify"
)

// What a scope's close amounts to for a reader.
const (
	// Valid: signed by an authority, and the scope is exactly as it was closed. The scope is left out.
	Valid = "valid"
	// InvalidSigner: a close nobody this repository lets close signed, or one not chained into the
	// scope's parent. Shown, and without effect: the scope stays loaded.
	InvalidSigner = "invalid signer"
	// Void: signed by an authority, but the scope is no longer as it was closed (a record after the
	// close, a branch, something unresolved or unreadable). The scope stays loaded.
	Void = "void"
)

// Scope is a scope some close names, as this repository reads it.
type Scope struct {
	// Seed is the scope's id, sha256:<hex>; Label its seed's name; Parent the scope it was opened under.
	Seed   string `json:"seed"`
	Label  string `json:"label,omitempty"`
	Parent string `json:"parent,omitempty"`
	// Close is the claim that decides: the latest valid close, or, for a scope no valid close names,
	// the latest invalid one.
	Close Event `json:"close"`
	// State is Valid, InvalidSigner or Void; Why says what is wrong when it is not Valid.
	State string `json:"state"`
	Why   string `json:"why,omitempty"`
	// Records is how many claims the kernel admits in the scope, the seed not counted (its chain length
	// over every registry). Meaningful for a Valid scope, where it is all of them.
	Records int `json:"records"`
}

// Event is one close or reopen claim.
type Event struct {
	// ID is the claim; Signer the keyid of the trusted key that signed it ("" when none did) and
	// SignerName that key's file name without .pub.
	ID         string `json:"id"`
	Signer     string `json:"signer,omitempty"`
	SignerName string `json:"signerName,omitempty"`
	// When is the time the claim states; Head the head a close names.
	When string `json:"when,omitempty"`
	Head string `json:"head,omitempty"`
	// Position is the claim's place in its parent's chain (the seed is 0), -1 when it has none.
	Position int `json:"position"`
}

// Set is the scopes a repository's registries hold closes for.
type Set struct {
	// Scopes are every scope a close names that is still closed as far as the latest valid claim goes
	// or that no valid claim reopened, by seed. A scope whose latest valid claim is a reopen is not here.
	Scopes []Scope
}

// Effective are the scopes that are left out: closed validly and still as they were closed.
func (s *Set) Effective() []Scope {
	if s == nil {
		return nil
	}
	var out []Scope
	for _, c := range s.Scopes {
		if c.State == Valid {
			out = append(out, c)
		}
	}
	return out
}

// Seeds are the effective closed scopes' seeds, hex without the sha256: prefix.
func (s *Set) Seeds() map[string]bool {
	out := map[string]bool{}
	for _, c := range s.Effective() {
		out[Hex(c.Seed)] = true
	}
	return out
}

// Digest names the effective closed set, for a view's fingerprint: it changes when a scope is closed,
// reopened, or voided, and when the close that decides is another claim.
func (s *Set) Digest() string {
	eff := s.Effective()
	if len(eff) == 0 {
		return ""
	}
	var parts []string
	for _, c := range eff {
		parts = append(parts, fmt.Sprintf("%s|%s|%s|%d", c.Seed, c.Close.ID, c.Close.Head, c.Records))
	}
	sort.Strings(parts)
	h := sha256.Sum256([]byte(strings.Join(parts, "\n")))
	return hex.EncodeToString(h[:8])
}

// Find is the effective closed scope ref names: its seed id (with or without sha256:), the name this
// repository configures for it, or its label. nil when ref names none.
func (s *Set) Find(cfg *config.Config, ref string) *Scope {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return nil
	}
	want := ""
	if h, ok := core.NormalizeContentHash(ref); ok {
		want = Hex(h)
	} else if id, _, ok := cfg.ScopeID(ref); ok {
		want = Hex(id)
	}
	eff := s.Effective()
	for i := range eff {
		if Hex(eff[i].Seed) == want || (want == "" && eff[i].Label == ref) {
			return &eff[i]
		}
	}
	return nil
}

// Hex is a content id without its sha256: prefix, lower case.
func Hex(id string) string {
	return strings.ToLower(strings.TrimPrefix(strings.TrimSpace(id), "sha256:"))
}

// Possible says whether this configuration lets any key close a scope at all: a `close` tier that holds
// a key, or a lead pinned for some scope. When it does not, no close can be valid and nothing needs
// reading to know it, which is what keeps a repository that never closes a scope from paying anything.
func Possible(cfg *config.Config) bool {
	if len(cfg.Raw.Claims.Leads) > 0 {
		return true
	}
	for _, t := range cfg.Raw.Trust.Tiers {
		if t == config.CloseTier && len(cfg.TierKeys(t)) > 0 {
			return true
		}
	}
	return false
}

// Compute reads every close and reopen the registries behind r hold and decides which scopes are
// closed. It opens the registries through r (so a held index is reused) and each closed scope's own file
// through the kernel (registry.ScopeHeads), never the others.
func Compute(ctx context.Context, cfg *config.Config, r index.Reader) (*Set, error) {
	if !Possible(cfg) {
		// No key can close; claims that say so are shown by `scope list`, which reads anyway, but they
		// can never be valid here, so nothing is left out and nothing needs reading.
		return &Set{}, nil
	}
	return Read(ctx, cfg, r)
}

// Read is Compute without the shortcut: it reads the closes there are and judges each, including those
// no key this configuration lets close can have signed, which come back InvalidSigner.
//
// It reads the union through r, which an operator command can afford. What an index builds a view from
// goes through Judge with candidates it gathered from its own store instead, so that a rebuild never
// opens the union.
func Read(ctx context.Context, cfg *config.Config, r index.Reader) (*Set, error) {
	var cands []Candidate
	chains := map[string]map[string]string{} // a parent's claims, id -> prev
	signers, err := verify.SignersOf(cfg)
	if err != nil {
		return nil, err
	}
	for _, p := range []struct {
		predicate string
		closes    bool
	}{{binaries.ClosePredicate, true}, {binaries.ReopenPredicate, false}} {
		claims, err := r.By(ctx, binaries.ByPredicate, p.predicate)
		if err != nil {
			return nil, fmt.Errorf("reading the claims that %s: %w", map[bool]string{true: "close scopes", false: "reopen scopes"}[p.closes], err)
		}
		for _, c := range claims {
			cand := Candidate{ID: c.ID, Subject: c.Subject, Scope: c.Scope, Closes: p.closes, Head: headOf(c.Object), When: c.When}
			for _, s := range signers(c.Envelope) {
				cand.Signers = append(cand.Signers, Signer{KeyID: s.KeyID, Tier: s.Tier, Name: nameOf(s.Path)})
			}
			chain, ok := chains[Hex(c.Scope)]
			if !ok && Hex(c.Scope) != "" {
				recs, err := r.ScopeChain(ctx, "sha256:"+Hex(c.Scope))
				if err != nil {
					return nil, fmt.Errorf("reading the chain of %s, where a close is: %w", c.Scope, err)
				}
				chain = map[string]string{}
				for _, rec := range recs {
					chain[rec.ID] = rec.Prev
				}
				chains[Hex(c.Scope)] = chain
			}
			cand.Rank = positionIn(chain, c.ID)
			cands = append(cands, cand)
		}
	}
	run := binaries.New(cfg)
	return Judge(cfg, cands, func(seed string) (SeedInfo, bool) {
		sd, err := r.Seed(ctx, "sha256:"+seed)
		if err != nil {
			return SeedInfo{}, false
		}
		return SeedInfo{Label: sd.Name, Parent: sd.Parent}, true
	}, func(seed string) (nregistry.ScopeHead, error) { return run.ScopeState(ctx, "sha256:"+seed) })
}

// Signer is a key that verified a close or reopen, with the tier this repository holds it in and the name
// of its key file.
type Signer struct{ KeyID, Tier, Name string }

// Candidate is a claim that closes or reopens a scope, as a reader gathered it: the union through the
// kernel's reads, or the index's store, where the kernel's verdicts on each record are written down.
type Candidate struct {
	// ID is the claim, Subject the seed it is about, Scope the scope it is chained into, Head the head a
	// close names and When the time it states.
	ID, Subject, Scope, Head, When string
	// Closes is true for a close, false for a reopen.
	Closes bool
	// Signers are the keys of this repository's tiers that verified it.
	Signers []Signer
	// Rank orders a scope's claims by their place in the parent's chain: a later claim ranks higher. -1:
	// the chain does not lead to the claim.
	Rank int
}

// SeedInfo is what a seed says of its scope.
type SeedInfo struct{ Label, Parent string }

// Judge decides which scopes the candidates close. seed says what a scope's seed names (false: no registry
// holds it); state is the kernel's reading of one scope's own files (registry.ScopeHeads), called only for a
// scope some valid close still names, so a repository with no closes reads no scope at all.
func Judge(cfg *config.Config, cands []Candidate, seed func(hex string) (SeedInfo, bool), state func(hex string) (nregistry.ScopeHead, error)) (*Set, error) {
	byScope := map[string][]Candidate{}
	for _, c := range cands {
		byScope[Hex(c.Subject)] = append(byScope[Hex(c.Subject)], c)
	}
	var out []Scope
	for _, hx := range sortedKeys(byScope) {
		sd, ok := seed(hx)
		if !ok {
			continue // names no scope this repository holds the seed of: nothing to close
		}
		lead := leadKeyID(cfg, "sha256:"+hx)
		type judged struct {
			Candidate
			event Event
			why   string
		}
		var valid, invalid []judged
		for _, c := range byScope[hx] {
			j := judged{Candidate: c, event: Event{ID: c.ID, When: c.When, Head: c.Head, Position: c.Rank}}
			var chosen *Signer
			for i := range c.Signers {
				if c.Signers[i].Tier == config.CloseTier || (lead != "" && c.Signers[i].KeyID == lead) {
					chosen = &c.Signers[i]
					break
				}
			}
			switch {
			case chosen == nil:
				if len(c.Signers) > 0 {
					j.event.Signer, j.event.SignerName = c.Signers[0].KeyID, c.Signers[0].Name
				}
				j.why = "signed by no key of the close tier and not by this scope's pinned lead"
				invalid = append(invalid, j)
			case Hex(c.Scope) != Hex(sd.Parent):
				j.event.Signer, j.event.SignerName = chosen.KeyID, chosen.Name
				j.why = "not chained into the scope's parent"
				invalid = append(invalid, j)
			default:
				j.event.Signer, j.event.SignerName = chosen.KeyID, chosen.Name
				valid = append(valid, j)
			}
		}
		if len(valid) > 0 {
			sort.SliceStable(valid, func(i, j int) bool { return valid[i].Rank < valid[j].Rank })
			latest := valid[len(valid)-1]
			if !latest.Closes {
				continue // reopened: an open scope like any other
			}
			sc := Scope{Seed: "sha256:" + hx, Label: sd.Label, Parent: sd.Parent, Close: latest.event, State: Valid}
			st, err := state(hx)
			switch {
			case err != nil:
				return nil, fmt.Errorf("reading scope %s to check its close: %w", sc.Seed, err)
			case !st.Known:
				sc.State, sc.Why = Void, "no registry holds the scope's seed"
			case st.Unreadable > 0:
				sc.State, sc.Why = Void, fmt.Sprintf("%d line(s) of the scope's files do not parse", st.Unreadable)
			case st.Unresolved > 0:
				sc.State, sc.Why = Void, fmt.Sprintf("%d claim(s) of the scope do not resolve", st.Unresolved)
			case len(st.Heads) != 1:
				sc.State, sc.Why = Void, fmt.Sprintf("the scope has %d heads, a close names one", len(st.Heads))
			case Hex(st.Heads[0]) != Hex(sc.Close.Head):
				sc.State, sc.Why = Void, fmt.Sprintf("the scope's head is %s, not the %s the close names", st.Heads[0], sc.Close.Head)
			}
			sc.Records = st.ChainLen
			out = append(out, sc)
			continue
		}
		// No valid claim names it: shown as the latest close that was refused, so the operator sees it.
		for i := len(invalid) - 1; i >= 0; i-- {
			if invalid[i].Closes {
				c := invalid[i]
				sc := Scope{Seed: "sha256:" + hx, Label: sd.Label, Parent: sd.Parent, Close: c.event, State: InvalidSigner, Why: c.why}
				if st, err := state(hx); err == nil {
					sc.Records = st.ChainLen
				}
				out = append(out, sc)
				break
			}
		}
	}
	return &Set{Scopes: out}, nil
}

// positionIn is a claim's place in a chain given as id -> prev: the seed is 0 and is not a key of it, so
// a claim whose prev is not in the chain stands one past the seed. -1 when the chain does not lead back.
func positionIn(chain map[string]string, id string) int {
	n := 0
	for cur := id; ; n++ {
		prev, ok := chain[cur]
		if !ok {
			return -1
		}
		if prev == "" {
			return n + 1
		}
		if _, held := chain[prev]; !held {
			return n + 1
		}
		cur = prev
		if n > len(chain) {
			return -1
		}
	}
}

// headOf is the hash a close's object carries.
func headOf(obj any) string {
	if m, ok := obj.(map[string]any); ok {
		if h, ok := m["hash"].(string); ok {
			return h
		}
	}
	return ""
}

func nameOf(path string) string { return strings.TrimSuffix(filepath.Base(path), ".pub") }

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// leadKeyID is the keyid of the lead pinned for the scope, by its seed or by a name this repository
// configures for it; "" when none is pinned or the pin cannot be read (then nobody leads it).
func leadKeyID(cfg *config.Config, seed string) string {
	var pins []string
	for k, v := range cfg.Raw.Claims.Leads {
		if id, _, ok := cfg.ScopeID(k); ok && Hex(id) == Hex(seed) {
			pins = append(pins, v)
		} else if h, ok := core.NormalizeContentHash(k); ok && Hex(h) == Hex(seed) {
			pins = append(pins, v)
		}
	}
	sort.Strings(pins)
	for _, v := range pins {
		if id := keyIDOf(cfg, v); id != "" {
			return id
		}
	}
	return ""
}

// keyIDOf is the keyid a pin names: the keyid of the public key in the file it names, or the pin itself
// when it is no file (a keyid written out).
func keyIDOf(cfg *config.Config, v string) string {
	v = strings.TrimSpace(v)
	path := config.ExpandHome(v)
	if !filepath.IsAbs(path) {
		path = filepath.Join(cfg.RepoRoot, path)
	}
	if b, err := os.ReadFile(path); err == nil {
		if pub, err := core.ParsePublicKeyHex(strings.TrimSpace(string(b))); err == nil {
			return core.KeyIDHex(pub)
		}
		return ""
	}
	return strings.ToLower(v)
}

// Authorized says whether the key with this keyid may close or reopen the scope here: it is in the
// close tier, or it is the lead pinned for the scope. `scope close` asks before it signs, so a close
// that could never count is not written; the reader judges every close again.
func Authorized(cfg *config.Config, seed, keyID string) bool {
	if lead := leadKeyID(cfg, seed); lead != "" && lead == keyID {
		return true
	}
	for _, t := range cfg.Raw.Trust.Tiers {
		if t != config.CloseTier {
			continue
		}
		for _, p := range cfg.TierKeys(t) {
			if keyIDOf(cfg, p) == keyID {
				return true
			}
		}
	}
	return false
}

// ConfigDigest names what in a configuration decides who may close a scope beyond the tiers' own keys:
// each pinned lead, resolved to the keyid it names. A view's fingerprint carries it, so changing a pin
// builds the view again rather than serving one built under the old pins.
func ConfigDigest(cfg *config.Config) string {
	if len(cfg.Raw.Claims.Leads) == 0 {
		return ""
	}
	var parts []string
	for k, v := range cfg.Raw.Claims.Leads {
		seed := k
		if id, _, ok := cfg.ScopeID(k); ok {
			seed = id
		}
		parts = append(parts, Hex(seed)+"="+keyIDOf(cfg, v))
	}
	sort.Strings(parts)
	h := sha256.Sum256([]byte(strings.Join(parts, "\n")))
	return hex.EncodeToString(h[:8])
}
