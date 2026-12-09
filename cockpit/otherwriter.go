package cockpit

import (
	"fmt"
	"os"
	"strings"

	"kton.dev/plankton/core"

	"github.com/kton-protocol/kton-cockpit/internal/binaries"
)

// Another writer's head (SPEC §8.5). A scope two checkouts or two keys sign into chains each one's claims
// onto whichever head the signer's registry sees, and a claim whose predecessor only the other's registry
// holds waits until that registry reaches this one (dry run 2, S8 D30: four batches held). Nothing here
// refuses or polices who may write (MH 02.12.: traceability by keys, no guards): the claim is signed and
// stored as before, and the answer says whose head it chained onto, so a person sees it and can open a
// child scope per writer.

// headSignerOf is the keyid the record of prev names as its signer, and whether that record verifies under
// signKey's public half: other is true when it does not, so prev is another writer's. It reads the record
// the head was answered with (ScopeHead.Records): no further read of a store. A prev that is the scope's
// seed is no other writer's head (it opens the scope, every writer chains onto it first), and a prev whose
// record was not found, or a key whose public half cannot be read, names nothing: keyid "" and other false.
func headSignerOf(head *binaries.ScopeHead, scope, prev, signKey string) (keyid string, other bool) {
	if head == nil || prev == "" || prev == scope {
		return "", false
	}
	env, ok := head.Records[prev]
	if !ok || len(env.Signatures) == 0 {
		return "", false
	}
	var ids []string
	for _, s := range env.Signatures {
		if s.KeyID != "" {
			ids = append(ids, s.KeyID)
		}
	}
	keyid = strings.Join(ids, ", ")
	raw, err := os.ReadFile(strings.TrimSuffix(signKey, ".key") + ".pub")
	if err != nil {
		return keyid, false
	}
	pub, err := core.ParsePublicKeyHex(strings.TrimSpace(string(raw)))
	if err != nil {
		return keyid, false
	}
	same, _ := env.Verify(pub)
	return keyid, !same
}

// otherWriterWarning is the line the answer carries, and the command line prints, when a claim chained onto
// another writer's head. waitingOn is set when the own registry holds the claim waiting for that head.
func otherWriterWarning(name, prev, headSigner, waitingOn string) string {
	who := "another key"
	if headSigner != "" {
		who = "keyid " + headSigner
	}
	w := fmt.Sprintf("scope %s: its head %s was signed by %s, not by the key signing now; one writer per scope keeps its chain whole — a child scope per writer is the pattern (SPEC §8.5)",
		name, prev, who)
	if waitingOn != "" {
		w += fmt.Sprintf("; this claim waits for its predecessor %s, the other writer's, which this repository's registry does not hold yet", prev)
	}
	return w
}
