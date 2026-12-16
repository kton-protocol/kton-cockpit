// Package verify resolves a record's trust tier from its actual verifying signature — never from
// the envelope's declared keyid/by field. This is the mechanical half of the "verified, not
// declared" requirement (SPEC §9.1).
//
// It adds no cryptography of its own. `core.VerifiedSignerKeyID` is the kernel's own answer to
// exactly this question — "which of these keys signed this, if any" — and the tier is then a lookup
// from the keyid it returns.
//
// This used to shell out to `plankton verify` / `nekton verify` once per configured key per record,
// which is O(keys × records) processes for one query and was the single largest cost in the test
// suite. It also meant reading a three-way exit code to learn something the library returns as a
// value. What the exit codes distinguished — wrong key, tampered bytes, structurally unstorable —
// matters to a person at a terminal; here the question is only whether a key this repository
// configured signed this record, and the kernel answers that in one call.
package verify

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"fmt"
	"os"
	"sort"

	"github.com/kton-protocol/kton-cockpit/cockpit/backend"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"kton.dev/plankton/core"
)

// Kind distinguishes which substrate holds the record.
type Kind int

const (
	Foton Kind = iota
	Claim
)

// Untrusted is the tier name returned when a record verifies against no configured key. Callers
// must treat it as "exclude", not "lowest tier".
const Untrusted = ""

// ResolveTier reports the trust tier of the key that ACTUALLY signed idOrFile, and that key's
// configured path. idOrFile is a record id held in this repo's registry, or a path to a DSSE
// envelope on disk — the second case is how a claim is verified when its predecessor is not held
// here, since such a claim is stored but is not retrievable by id.
//
// Returns Untrusted when no configured key verifies it. That is not a forged record: it is one
// signed by somebody outside this repository's trust configuration, and SPEC §9.1 requires callers to
// exclude it rather than surface it unverified.
func ResolveTier(ctx context.Context, r binaries.Reader, cfg *config.Config, idOrFile string, kind Kind) (tier string, verifyingKey string, err error) {
	env, err := envelopeOf(ctx, r, idOrFile, kind)
	if err != nil {
		return Untrusted, "", err
	}

	// Loaded per call rather than cached: the trust configuration is the ceiling, and a cockpit that
	// remembered it would answer from a config that is no longer on disk. Config.Load already runs
	// on every tool call for the same reason.
	keys, byKeyID, err := tierKeys(cfg)
	if err != nil {
		return Untrusted, "", err
	}
	keyid := core.VerifiedSignerKeyID(env, keys)
	if keyid == "" {
		return Untrusted, "", nil
	}
	found := byKeyID[keyid]
	return found.tier, found.path, nil
}

// Signer is a configured key that verifies a record: its keyid, tier and configured path.
type Signer struct{ KeyID, Tier, Path string }

// SignersOf returns a check of envelopes against this repository's trust tiers, with the keys read
// once: every configured key whose signature verifies one, in the order of its signatures, or none.
// For a reader that checks many records in one call. A record two trusted keys signed names both.
//
// A signature is tried first against the key its keyid names, which is the one that verifies it
// unless the keyid was relabelled; only then against the others. The keyid is a hint, never the
// verdict: what is returned is what verified.
func SignersOf(cfg *config.Config) (func(core.Envelope) []Signer, error) {
	keys, byKeyID, err := tierKeys(cfg)
	if err != nil {
		return nil, err
	}
	pubs := map[string]ed25519.PublicKey{}
	for _, k := range keys {
		pubs[core.KeyIDHex(k)] = k
	}
	return func(env core.Envelope) []Signer {
		var out []Signer
		seen := map[string]bool{}
		for i := range env.Signatures {
			one := env
			one.Signatures = env.Signatures[i : i+1]
			if pub, ok := pubs[one.Signatures[0].KeyID]; ok && !seen[one.Signatures[0].KeyID] {
				if ok, err := one.Verify(pub); ok && err == nil {
					kid := one.Signatures[0].KeyID
					seen[kid] = true
					out = append(out, Signer{KeyID: kid, Tier: byKeyID[kid].tier, Path: byKeyID[kid].path})
					continue
				}
			}
			for _, pub := range keys {
				kid := core.KeyIDHex(pub)
				if seen[kid] {
					continue
				}
				if ok, err := one.Verify(pub); ok && err == nil {
					seen[kid] = true
					out = append(out, Signer{KeyID: kid, Tier: byKeyID[kid].tier, Path: byKeyID[kid].path})
					break
				}
			}
		}
		return out
	}, nil
}

type tierKey struct{ tier, path string }

// tierKeys reads every configured pubkey once and indexes it by keyid, which is what the kernel
// returns. A key that will not parse is an ERROR, never a silent skip: a typo'd path in a trust
// tier that quietly dropped one key would narrow what this repo trusts without saying so, and
// "this signer is not trusted" would be reported for a signer that is.
func tierKeys(cfg *config.Config) ([]ed25519.PublicKey, map[string]tierKey, error) {
	var keys []ed25519.PublicKey
	byKeyID := map[string]tierKey{}
	for _, k := range cfg.TrustedKeys() {
		if k.ReadErr != nil {
			return nil, nil, fmt.Errorf("trust tier %q names %s, which cannot be read: %w", k.Tier, k.Path, k.ReadErr)
		}
		if k.ParseErr != nil {
			return nil, nil, fmt.Errorf("trust tier %q names %s, which is not a public key: %w", k.Tier, k.Path, k.ParseErr)
		}
		keys = append(keys, k.Pub)
		byKeyID[k.KeyID] = tierKey{tier: k.Tier, path: k.Path}
	}
	return keys, byKeyID, nil
}

// TierOfKey is the trust tier a public key is configured in, or "" when it is in none.
func TierOfKey(cfg *config.Config, pub ed25519.PublicKey) (string, error) {
	k, _, err := TrustedKeyOf(cfg, pub)
	return k.Tier, err
}

// TrustedKeyOf is the tier file that holds a public key: its tier and path, and false when no
// configured tier holds it. A tier file that cannot be read or is not a key is an error, as for
// TierOfKey. A key is in at most one tier (the configuration refuses one in two when it loads).
func TrustedKeyOf(cfg *config.Config, pub ed25519.PublicKey) (config.TrustedKey, bool, error) {
	if _, _, err := tierKeys(cfg); err != nil {
		return config.TrustedKey{}, false, err
	}
	id := core.KeyIDHex(pub)
	for _, k := range cfg.TrustedKeys() {
		if k.KeyID == id {
			return k, true, nil
		}
	}
	return config.TrustedKey{}, false, nil
}

// envelopeOf returns the signed bytes to check, from the registry by id or from a file.
func envelopeOf(ctx context.Context, r binaries.Reader, idOrFile string, kind Kind) (core.Envelope, error) {
	if _, ok := core.NormalizeContentHash(idOrFile); !ok {
		b, err := os.ReadFile(idOrFile)
		if err != nil {
			return core.Envelope{}, fmt.Errorf("%q is neither a content hash nor a readable envelope: %w", idOrFile, err)
		}
		var env core.Envelope
		if jerr := json.Unmarshal(b, &env); jerr != nil {
			return core.Envelope{}, fmt.Errorf("%s is not a DSSE envelope: %w", idOrFile, jerr)
		}
		return env, nil
	}
	raw, err := r.EnvelopeFor(ctx, idOrFile)
	if err != nil {
		return core.Envelope{}, err
	}
	var env core.Envelope
	if jerr := json.Unmarshal(raw, &env); jerr != nil {
		return core.Envelope{}, fmt.Errorf("the stored envelope for %s is not readable: %w", idOrFile, jerr)
	}
	return env, nil
}

// Locator is where a file of a foton can be fetched, said by a key this repo trusts.
type Locator struct {
	Path   string   `json:"path"`
	Hash   string   `json:"hash"`
	URI    []string `json:"uri"`
	Signer string   `json:"signer"` // keyid
	Tier   string   `json:"tier"`
	// Roots are the roots of the stores the statement was read in: what a relative uri resolves against (Fetchable).
	Roots []string `json:"-"`
}

// Fetchable are the statement's locators as a fetch takes them: an absolute one as it is; a relative one
// (backend.IsInTree) as the file: URL it names under each root it was read in, or, with none it resolves under,
// as it is, which no fetch reads. The statement itself is unchanged: its uris are what its key signed.
func (l Locator) Fetchable() []string {
	var out []string
	for _, u := range l.URI {
		if !backend.IsInTree(u) {
			out = append(out, u)
			continue
		}
		n := len(out)
		for _, root := range l.Roots {
			if p, ok := backend.ResolveInTree(root, u); ok {
				out = append(out, backend.FileURL(p))
			}
		}
		if len(out) == n {
			out = append(out, u)
		}
	}
	return out
}

// Locators reads the kton-locator/v1 material on a foton (kton §6.6.1 and kton §8.1) and returns what a key
// in this repo's trust tiers signed about this record's own files. Each producer of a foton/v1
// record says where ITS copies live; the record itself carries no locator. A statement by a key no
// tier names, or about bytes the record does not contain, is not returned — it is not this repo's
// to pass on as a location.
func Locators(ctx context.Context, r binaries.Reader, cfg *config.Config, fotonID string) ([]Locator, error) {
	stored, err := r.MaterialForFoton(ctx, fotonID)
	if err != nil {
		return nil, err
	}
	// The union, as everywhere ask reads: a federated record's locators are asked about too.
	f, err := r.Foton(ctx, fotonID)
	if err != nil {
		return nil, err
	}
	keys, byKeyID, err := tierKeys(cfg)
	if err != nil {
		return nil, err
	}
	var out []Locator
	for _, s := range stored {
		ls, err := readLocators(s.Scheme, s.Material, *f, keys)
		if err != nil {
			continue
		}
		for _, l := range ls {
			out = append(out, Locator{Path: l.Path, Hash: l.Hash, URI: l.URI, Signer: l.Signer, Tier: byKeyID[l.Signer].tier,
				Roots: s.Roots})
		}
	}
	return out, nil
}

// Tiers reports every trust tier with a key that signed the record — all of them, not the first.
// A record two producers did (the same work, co-signed) carries both signatures, and saying only
// one of them would hide that it was reproduced. Sorted, without duplicates.
func Tiers(ctx context.Context, r binaries.Reader, cfg *config.Config, id string, kind Kind) ([]string, error) {
	env, err := envelopeOf(ctx, r, id, kind)
	if err != nil {
		return nil, err
	}
	keys, byKeyID, err := tierKeys(cfg)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var out []string
	for _, k := range keys {
		if kid := core.VerifiedSignerKeyID(env, []ed25519.PublicKey{k}); kid != "" {
			if t := byKeyID[kid].tier; !seen[t] {
				seen[t] = true
				out = append(out, t)
			}
		}
	}
	sort.Strings(out)
	return out, nil
}
