package cockpit

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"

	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/config"
)

// identityName is a key's name in the keyring: no path, nothing hidden.
var identityName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// keyAs is the claim key say signs with when a request names who it acts as (SPEC §8.7):
// <name>-claims.key in identity.keyring, whose public half beside it must match it and be in a
// trust tier. The operator fixes the set by what the tiers trust; the request picks one. It returns
// a refusal's reason, or the key's path.
func keyAs(cfg *config.Config, name string) (string, string) {
	ring := cfg.Identity.Keyring
	switch {
	case ring == "":
		return "", "this checkout's .kton/local/identity.json names no keyring, so say signs as its own nekton_key only"
	case !identityName.MatchString(name):
		return "", fmt.Sprintf("%q is not a key name (letters, digits, '.', '_', '-')", name)
	case cfg.Raw.Anchor.Enabled:
		return "", "say --as with anchor.enabled is not supported yet: the anchor entry would name this repository's key, not the signer's"
	}
	key := filepath.Join(expandHome(ring), name+"-claims.key")
	if _, err := os.Stat(key); err != nil {
		return "", fmt.Sprintf("no key %s-claims.key in the keyring of .kton/local/identity.json: %v", name, err)
	}
	// The public half is read without a passphrase: naming a key, checking it and finding its trust
	// tier never unlock it (ADR-021 section 1). Signing with it does, at the signature. The checks are
	// the identity verb's (CheckKey); say needs the key, its public half and a tier, not the name.
	k := CheckKey(cfg, "claims", name, key)
	for _, f := range []string{FactKey, FactPublic, FactTier} {
		if x, _ := k.Fact(f); !x.OK {
			if f == FactKey {
				return "", fmt.Sprintf("%s is not a signing key: %s", key, x.Why)
			}
			return "", x.Why
		}
	}
	return key, ""
}

// KeyAs is the claims key a request that names who it acts as signs with: the checkout's nekton_key
// when name is empty, else that key of identity.keyring under the rules of say --as (SPEC §8.7) — the
// same checks and the same refusal (identity.as). Naming a key never unlocks it.
func KeyAs(cfg *config.Config, name string) (string, error) {
	if name == "" {
		if cfg.NektonKey == "" {
			return "", Refuse("identity.as", "SPEC §8.7", "%s", noOwnKey)
		}
		return cfg.NektonKey, nil
	}
	key, why := keyAs(cfg, name)
	if why != "" {
		return "", Refuse("identity.as", "SPEC §8.7", "%s", why)
	}
	return key, nil
}

// noOwnKey is why a checkout whose identity names only a keyring (keygen --agent in a checkout with no identity,
// SPEC §8.7) signs nothing without --as: it has no key of its own. Refused before anything is written; signed with
// the empty path it failed as "open .pub" after an install had copied the package (kton-review, v0.5.46).
const noOwnKey = "this checkout has no key of its own (its identity names only a keyring): name the key to sign as with --as <name>"

// UnlockIdentity opens the key a long-running signer will sign as, before any work it would record: a
// refusal (identity.as) when this checkout cannot sign as name, identity.locked when the key is encrypted
// and this process takes no passphrase for it (ADR-021 section 4: keys are opened before a step runs). A listener
// that only checked the public half ran workflows whose listen-ran its key then could not sign
// (kton-review F1 on #384).
func UnlockIdentity(cfg *config.Config, name string) error {
	key, why := keyAs(cfg, name)
	if why != "" {
		return Refuse("identity.as", "SPEC §8.7", "%s", why)
	}
	return UnlockKeys(binaries.New(cfg), key)
}

// CheckIdentity says whether this checkout can sign as name, the way say would: a refusal
// (identity.as) when it cannot. A frontend connection checks the identity it signs as when it opens
// (SPEC §12.5), not first at its first say.
func CheckIdentity(cfg *config.Config, name string) error {
	if _, why := keyAs(cfg, name); why != "" {
		return Refuse("identity.as", "SPEC §8.7", "%s", why)
	}
	return nil
}
