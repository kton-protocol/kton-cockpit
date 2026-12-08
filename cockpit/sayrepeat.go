package cockpit

import (
	"context"
	"crypto/ed25519"
	"fmt"

	"kton.dev/plankton/core"

	"github.com/kton-protocol/kton-cockpit/internal/binaries"
)

// A repeat (SPEC §8.10) is a claim that says again what its signer said before and has not replaced
// since: the same statement key (kton §7.5, computed by the kernel), signed by the same key, in
// this repository's own registry. The cockpit computes no key and judges no sameness of its own: it asks
// the kernel which claim of this signer has the key (Registry.SaidBy, on the registry say writes to), and
// applies its own replacement rule (ADR-013 A5, ownOf) to say whether that claim is still in force. A
// claim retired by a replacement is not repeated by saying its statement again: that is a revert, and it
// is signed anew.

// repeats finds the repeats of one say or one batch. It lives for one call, under the claims lock.
type repeats struct {
	ctx  context.Context
	r    *binaries.Runner
	own  *binaries.OwnSaid
	pred map[string]string // template -> the predicate it signs, resolved
	// The claims a batch signed so far, which the store does not hold yet: by statement key and keyid the
	// latest one's id, and which claims of a signer, predicate and subject they replace.
	batch         map[string]string
	batchReplaced map[string]bool
}

func newRepeats(ctx context.Context, r *binaries.Runner) *repeats {
	return &repeats{ctx: ctx, r: r, own: r.OwnSaid(), pred: map[string]string{}, batch: map[string]string{}, batchReplaced: map[string]bool{}}
}

// of returns the id of the claim in force that u repeats, and "" when u is no repeat. template, subject
// and signKey are the claim's, as say built it.
func (x *repeats) of(u *binaries.Unsigned, template, subject, signKey string) (string, error) {
	key, err := u.StatementKey()
	if err != nil {
		return "", err
	}
	pred, err := x.predicate(template)
	if err != nil {
		return "", err
	}
	// The latest claim with the key is the batch's own, when the batch said it already; the kernel's
	// SaidBy answers the same question about the store: the latest one, in force or not.
	if id, ok := x.batch[key+"\x00"+u.KeyID]; ok {
		if x.batchReplaced[replacedKey(signKey, pred, subject, id)] {
			return "", nil
		}
		return id, nil
	}
	rec, ok, err := x.own.By(u.Scope(), key, u.KeyID)
	if err != nil || !ok {
		return "", err
	}
	id, ok := core.NormalizeContentHash(rec.ClaimID)
	if !ok {
		return "", nil
	}
	// SaidBy matches the keyid the signature carries, a label: the claim is this signer's only when the
	// signature verifies under the signing key (kton-review P1 on #166).
	me, pub, err := keyOf(signKey)
	if err != nil {
		return "", err
	}
	if core.VerifiedSignerKeyID(rec.Envelope, []ed25519.PublicKey{pub}) != me {
		return "", nil
	}
	if x.batchReplaced[replacedKey(signKey, pred, subject, id)] {
		return "", nil
	}
	// In force: no claim of this signer, of the same predicate, about the subject replaces it (ADR-013 A5),
	// as replace: previous reads it.
	_, replaced, err := ownOf(x.ctx, x.r, pred, subject, signKey)
	if err != nil {
		return "", err
	}
	if replaced[id] {
		return "", nil
	}
	return id, nil
}

// signed notes a claim the batch signed: its statement key, and the claim it replaces.
func (x *repeats) signed(u *binaries.Unsigned, id, template, subject, signKey, replaces string) {
	key, err := u.StatementKey()
	if err != nil {
		return
	}
	x.batch[key+"\x00"+u.KeyID] = id
	if replaces == "" {
		return
	}
	if n, ok := core.NormalizeContentHash(replaces); ok {
		if pred, err := x.predicate(template); err == nil {
			x.batchReplaced[replacedKey(signKey, pred, subject, n)] = true
		}
	}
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
