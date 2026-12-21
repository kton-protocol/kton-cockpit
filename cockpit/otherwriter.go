package cockpit

import (
	"crypto/ed25519"
	"fmt"
	"os"
	"strings"

	"kton.dev/plankton/core"

	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/verify/signedby"
)

// Another writer's head (SPEC §8.5). A scope two checkouts or two keys sign into chains each one's claims
// onto whichever head the signer's registry sees, and a claim whose predecessor only the other's registry
// holds waits until that registry reaches this one (dry run 2, S8 D30: four batches held). Nothing here
// refuses or polices who may write (MH 02.12.: traceability by keys, no guards): the claim is signed and
// stored as before, and the answer says whose head it chained onto, so a person sees it and can open a
// child scope per writer.

// headSignerOf is the keyid of the key whose signature on the record of prev verifies, and whether that record
// verifies under signKey's public half: other is true when it does not, so prev is another writer's. The
// keyid named is the signing key's own when that key signed, else the first of trusted (binaries.TrustKeys)
// whose signature verifies by the reader policy of SPEC §9.1, else "": never the keyid the record declares, which no signature backs (a head
// another key signed can declare any keyid, this window's own included; kton-review on #696). It reads the
// record the head was answered with (ScopeHead.Records): no further read of a store. A prev that is the
// scope's seed is no other writer's head (it opens the scope, every writer chains onto it first), and a prev
// whose record was not found, or a key whose public half cannot be read, is no other writer's: other false.
func headSignerOf(head *binaries.ScopeHead, scope, prev, signKey string, trusted []ed25519.PublicKey) (keyid string, other bool) {
	if head == nil || prev == "" || prev == scope {
		return "", false
	}
	env, ok := head.Records[prev]
	if !ok || len(env.Signatures) == 0 {
		return "", false
	}
	keyid = signedby.Signer(env, trusted)
	raw, err := os.ReadFile(strings.TrimSuffix(signKey, ".key") + ".pub")
	if err != nil {
		return keyid, false
	}
	pub, err := core.ParsePublicKeyHex(strings.TrimSpace(string(raw)))
	if err != nil {
		return keyid, false
	}
	if same, _ := env.Verify(pub); same {
		return core.KeyIDHex(pub), false
	}
	return keyid, true
}

// declaredSignerOf is the keyids the record of prev declares for its signatures, comma-separated. A keyid is a
// hint no signature backs: it goes into the warning's text only, labelled as declared and not verified, and
// never into headSigner.
func declaredSignerOf(head *binaries.ScopeHead, prev string) string {
	if head == nil {
		return ""
	}
	var ids []string
	for _, s := range head.Records[prev].Signatures {
		if s.KeyID != "" {
			ids = append(ids, s.KeyID)
		}
	}
	return strings.Join(ids, ", ")
}

// otherWriterWarning is the line the answer carries, and the command line prints, when a claim chained onto
// another writer's head. headSigner is the verified signer (headSignerOf); when none verifies, the keyid the
// record declares is named as declared, not verified. waitingOn is set when the own registry holds the claim
// waiting for that head.
func otherWriterWarning(name, prev, headSigner, declared, waitingOn string) string {
	who := "another key"
	switch {
	case headSigner != "":
		who = "keyid " + headSigner
	case declared != "":
		who = "another key (declared keyid " + declared + ", not verified)"
	}
	w := fmt.Sprintf("scope %s: its head %s was signed by %s, not by the key signing now; one writer per scope keeps its chain whole — a child scope per writer is the pattern (SPEC §8.5)",
		name, prev, who)
	if waitingOn != "" {
		w += fmt.Sprintf("; this claim waits for its predecessor %s, the other writer's, which this repository's registry does not hold yet", prev)
	}
	return w
}
