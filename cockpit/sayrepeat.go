package cockpit

import (
	"context"
	"crypto/ed25519"
	"fmt"
	"sync/atomic"

	"kton.dev/plankton/core"

	"github.com/kton-protocol/kton-cockpit/internal/binaries"
)

// A repeat (SPEC §8.10) is a claim that says again what its signer said before and has not replaced
// since: the same statement key (kton §7.5, computed by the kernel), signed by the same key, in
// this repository's own registry. The cockpit computes no key and judges no sameness of its own: it asks
// the kernel which claims have the key (Registry.Said, on the registry say writes to), and
// applies its own replacement rule (ADR-013 A5, ownOf) to say whether that claim is still in force. A
// claim retired by a replacement is not repeated by saying its statement again: that is a revert, and it
// is signed anew.

// repeatLookups counts repeat lookups, so a test holds that a say without unlessSaid makes none: the
// first one on a large registry costs the kernel's statement-key index (SPEC §8.10).
var repeatLookups atomic.Int64

// repeats finds the repeats of one say or one batch. It lives for one call, under the claims lock.
type repeats struct {
	ctx  context.Context
	r    *binaries.Runner
	own  *binaries.OwnSaid
	pred map[string]string // template -> the predicate it signs, resolved
	// The claims a batch signed so far, which the store does not hold yet: by statement key and keyid their
	// ids in the order signed, and which claims of a signer, predicate and subject they replace.
	batch         map[string][]string
	batchReplaced map[string]bool
	replaced      map[string]map[string]bool // replacedOf
}

func newRepeats(ctx context.Context, r *binaries.Runner) *repeats {
	return &repeats{ctx: ctx, r: r, own: r.OwnSaid(), pred: map[string]string{}, batch: map[string][]string{}, batchReplaced: map[string]bool{}, replaced: map[string]map[string]bool{}}
}

// of returns the id of the claim in force that u repeats, and "" when u is no repeat. template, subject
// and signKey are the claim's, as say built it.
func (x *repeats) of(u *binaries.Unsigned, template, subject, signKey string) (string, error) {
	repeatLookups.Add(1)
	key, err := u.StatementKey()
	if err != nil {
		return "", err
	}
	pred, err := x.predicate(template)
	if err != nil {
		return "", err
	}
	inBatch := func(id string) bool { return x.batchReplaced[replacedKey(signKey, pred, subject, id)] }
	// Newest first: the claims of the batch with the key, then the store's (the kernel's Said, in position
	// order). The first still in force is the one repeated: an older claim of the same statement stays in
	// force when only a newer one was replaced.
	said := x.batch[key+"\x00"+u.KeyID]
	for i := len(said) - 1; i >= 0; i-- {
		if !inBatch(said[i]) {
			return said[i], nil
		}
	}
	recs, err := x.own.Said(u.Scope(), key)
	if err != nil || len(recs) == 0 {
		return "", err
	}
	me, pub, err := keyOf(signKey)
	if err != nil {
		return "", err
	}
	var replaced map[string]bool // read once per signer, predicate and subject, when a claim of this signer is found
	for i := len(recs) - 1; i >= 0; i-- {
		id, ok := core.NormalizeContentHash(recs[i].ClaimID)
		// This signer's only when the signature verifies under the signing key: the keyid a signature
		// carries is a label (kton-review P1 on #166).
		if !ok || core.VerifiedSignerKeyID(recs[i].Envelope, []ed25519.PublicKey{pub}) != me || inBatch(id) {
			continue
		}
		// In force: no claim of this signer, of the same predicate, about the subject replaces it
		// (ADR-013 A5), as replace: previous reads it.
		if replaced == nil {
			if replaced, err = x.replacedOf(signKey, pred, subject); err != nil {
				return "", err
			}
		}
		if !replaced[id] {
			return id, nil
		}
	}
	return "", nil
}

// signed notes a claim the batch signed: its statement key, and the claim it replaces.
func (x *repeats) signed(u *binaries.Unsigned, id, template, subject, signKey, replaces string) {
	key, err := u.StatementKey()
	if err != nil {
		return
	}
	x.batch[key+"\x00"+u.KeyID] = append(x.batch[key+"\x00"+u.KeyID], id)
	if replaces == "" {
		return
	}
	if n, ok := core.NormalizeContentHash(replaces); ok {
		if pred, err := x.predicate(template); err == nil {
			x.batchReplaced[replacedKey(signKey, pred, subject, n)] = true
		}
	}
}

// replacedOf is ownOf's replaced set, read once per signer, predicate and subject for the call: a batch
// that repeats many claims about one subject reads the union for it once. The batch's own replacements
// are batchReplaced, beside it.
func (x *repeats) replacedOf(signKey, pred, subject string) (map[string]bool, error) {
	k := signKey + "\x00" + pred + "\x00" + subject
	if m, ok := x.replaced[k]; ok {
		return m, nil
	}
	_, m, err := ownOf(x.ctx, x.r, pred, subject, signKey)
	if err != nil {
		return nil, err
	}
	x.replaced[k] = m
	return m, nil
}

func (x *repeats) predicate(template string) (string, error) {
	if p, ok := x.pred[template]; ok {
		return p, nil
	}
	set, err := x.r.Templates()
	if err != nil {
		return "", err
	}
	t, ok := set.Get(template)
	if !ok {
		return "", fmt.Errorf("no template %q", template)
	}
	p := set.Resolve(t.Predicate)
	x.pred[template] = p
	return p, nil
}

func replacedKey(signKey, pred, subject, id string) string {
	return signKey + "\x00" + pred + "\x00" + subject + "\x00" + id
}

// notSaidAgain is the confirmation of a claim unlessSaid did not sign.
func notSaidAgain(id string) string {
	return fmt.Sprintf("not said again: %s, signed by this key in this repository's registry and not replaced, says the same (unlessSaid); nothing was signed or written", id)
}
