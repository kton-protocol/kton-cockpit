// Package signedby is the reader policy for which trusted keys signed a DSSE envelope (SPEC §9.1). It sits
// below internal/verify so that internal/binaries, which internal/verify imports, can use the same policy.
//
// A signature's keyid selects the one trusted key it is checked against; it never names the signer. Only
// what verifies is returned:
//
//   - a non-empty keyid naming a trusted key: that key only. A signature that does not verify under it is
//     untrusted, and no other key is tried.
//   - a non-empty keyid naming no trusted key: untrusted, without a check.
//   - an empty keyid (legal in DSSE, kton §8): every trusted key not yet found.
//
// The keyid is a hint (kton §8), and nothing obliges a reader to try every key: a relabelled but genuine
// signature reads as untrusted, never as another key's. The cost of reading a store full of strangers' records
// is then one check per signature that names a trusted key, instead of one per signature and trusted key.
//
// It adds no cryptography: every check is the kernel's core.VerifiedKeys, over one signature at a time.
package signedby

import (
	"crypto/ed25519"

	"kton.dev/plankton/core"
)

// verifiedKeys is core.VerifiedKeys; a test counts the keys it is asked to check through it.
var verifiedKeys = core.VerifiedKeys

// Keys is a set of trusted public keys indexed by keyid (core.KeyIDHex). Index it once per read and use it for
// every envelope: the keyids are hashed once.
type Keys struct {
	keys []ed25519.PublicKey // distinct, in first-seen order
	ids  []string            // keys[i]'s keyid
	byID map[string]int      // keyid -> index in keys
}

// Index indexes keys by keyid. A key listed twice is one key.
func Index(keys []ed25519.PublicKey) Keys {
	k := Keys{byID: make(map[string]int, len(keys))}
	for _, pub := range keys {
		id := core.KeyIDHex(pub)
		if _, dup := k.byID[id]; dup {
			continue
		}
		k.byID[id] = len(k.keys)
		k.keys = append(k.keys, pub)
		k.ids = append(k.ids, id)
	}
	return k
}

// Len is the number of distinct keys.
func (k Keys) Len() int { return len(k.keys) }

// Signers is the keyid of every trusted key a signature of env verifies under, by the policy above, in the
// order of env's signatures and without duplicates; nil when none does.
func (k Keys) Signers(env core.Envelope) []string {
	if len(k.keys) == 0 {
		return nil
	}
	var out []string
	found := map[string]bool{}
	for i := range env.Signatures {
		one := env
		one.Signatures = env.Signatures[i : i+1]
		kid := one.Signatures[0].KeyID
		if kid != "" {
			at, trusted := k.byID[kid]
			if !trusted || found[kid] {
				continue
			}
			if verifiedKeys(one, k.keys[at:at+1])[0] {
				found[kid] = true
				out = append(out, kid)
			}
			continue
		}
		var cand []ed25519.PublicKey
		var candIDs []string
		for j, id := range k.ids {
			if !found[id] {
				cand = append(cand, k.keys[j])
				candIDs = append(candIDs, id)
			}
		}
		if len(cand) == 0 {
			continue
		}
		for j, ok := range verifiedKeys(one, cand) {
			if ok {
				found[candIDs[j]] = true
				out = append(out, candIDs[j])
				break // one signature is one key's
			}
		}
	}
	return out
}

// Signer is the keyid of the first trusted key, in the order the keys were given (trust.tiers), that signed env by
// the policy above, or "" when none did: the policy's form of core.VerifiedSignerKeyID.
func (k Keys) Signer(env core.Envelope) string {
	verified := map[string]bool{}
	for _, id := range k.Signers(env) {
		verified[id] = true
	}
	for _, id := range k.ids { // the first configured key (trust.tiers order) that verifies, as core.VerifiedSignerKeyID
		if verified[id] {
			return id
		}
	}
	return ""
}

// Signers indexes keys and applies the policy to one envelope: Index(keys).Signers(env).
func Signers(env core.Envelope, keys []ed25519.PublicKey) []string { return Index(keys).Signers(env) }

// Signer indexes keys and applies the policy to one envelope: Index(keys).Signer(env).
func Signer(env core.Envelope, keys []ed25519.PublicKey) string { return Index(keys).Signer(env) }
