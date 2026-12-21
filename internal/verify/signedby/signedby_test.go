package signedby

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"testing"

	"kton.dev/plankton/core"
)

func signed(t *testing.T, priv ed25519.PrivateKey, keyid string) core.Envelope {
	t.Helper()
	payload := []byte(`{"_type":"https://in-toto.io/Statement/v1"}`)
	env := core.Envelope{PayloadType: core.PayloadType, Payload: base64.StdEncoding.EncodeToString(payload)}
	env.Signatures = append(env.Signatures, struct {
		KeyID string `json:"keyid"`
		Sig   string `json:"sig"`
	}{KeyID: keyid, Sig: base64.StdEncoding.EncodeToString(ed25519.Sign(priv, core.PAE(core.PayloadType, payload)))})
	return env
}

// counting routes every check through a counter of the keys it was asked to check, for the length of the test.
func counting(t *testing.T) *int {
	t.Helper()
	n := new(int)
	orig := verifiedKeys
	verifiedKeys = func(e core.Envelope, keys []ed25519.PublicKey) []bool {
		*n += len(keys)
		return orig(e, keys)
	}
	t.Cleanup(func() { verifiedKeys = orig })
	return n
}

// The regression the policy exists for (SPEC §9.1): a signature whose keyid names a key in no tier is not
// checked against every trusted key, and one whose keyid names a trusted key is checked against that key
// alone. Only an empty keyid is tried against them all.
func TestSigners_ARelabelledSignatureIsNotTriedAgainstEveryTrustedKey(t *testing.T) {
	const n = 50
	var keys []ed25519.PublicKey
	var privs []ed25519.PrivateKey
	for i := 0; i < n; i++ {
		pub, priv, _ := ed25519.GenerateKey(rand.Reader)
		keys, privs = append(keys, pub), append(privs, priv)
	}
	idx := Index(keys)
	strangerPub, strangerPriv, _ := ed25519.GenerateKey(rand.Reader)
	checks := counting(t)

	// A stranger's record, under the stranger's keyid: no check at all.
	if got := idx.Signers(signed(t, strangerPriv, core.KeyIDHex(strangerPub))); got != nil || *checks != 0 {
		t.Errorf("a stranger's record: signers %v after %d checks; want none after 0", got, *checks)
	}
	// A trusted key's signature relabelled to an untrusted keyid: untrusted, no check.
	*checks = 0
	if got := idx.Signers(signed(t, privs[7], core.KeyIDHex(strangerPub))); got != nil || *checks != 0 {
		t.Errorf("a relabelled signature: signers %v after %d checks; want none after 0", got, *checks)
	}
	// Relabelled to another trusted key: one check, against the key named, and untrusted.
	*checks = 0
	if got := idx.Signers(signed(t, privs[7], core.KeyIDHex(keys[3]))); got != nil || *checks != 1 {
		t.Errorf("a signature labelled as another trusted key's: signers %v after %d checks; want none after 1", got, *checks)
	}
	// Its own keyid: one check, and that key.
	*checks = 0
	if got := idx.Signers(signed(t, privs[7], core.KeyIDHex(keys[7]))); len(got) != 1 || got[0] != core.KeyIDHex(keys[7]) || *checks != 1 {
		t.Errorf("a signature under its own keyid: signers %v after %d checks; want key 7 after 1", got, *checks)
	}
	// An empty keyid is still tried against every trusted key (the old behaviour, kton §8).
	*checks = 0
	if got := idx.Signers(signed(t, privs[n-1], "")); len(got) != 1 || got[0] != core.KeyIDHex(keys[n-1]) || *checks != n {
		t.Errorf("an empty keyid: signers %v after %d checks; want the last key after %d", got, *checks, n)
	}
}

// A key already found is not checked again, and an empty keyid after it is tried only against the rest.
func TestSigners_EachKeyOnceInSignatureOrder(t *testing.T) {
	pubA, privA, _ := ed25519.GenerateKey(rand.Reader)
	pubB, privB, _ := ed25519.GenerateKey(rand.Reader)
	env := signed(t, privB, core.KeyIDHex(pubB))
	env.Signatures = append(env.Signatures, signed(t, privB, core.KeyIDHex(pubB)).Signatures...)
	env.Signatures = append(env.Signatures, signed(t, privA, "").Signatures...)
	got := Signers(env, []ed25519.PublicKey{pubA, pubB, pubA})
	if len(got) != 2 || got[0] != core.KeyIDHex(pubB) || got[1] != core.KeyIDHex(pubA) {
		t.Errorf("want bob then alice, once each; got %v", got)
	}
	if Signer(env, nil) != "" || Signer(env, []ed25519.PublicKey{pubA}) != core.KeyIDHex(pubA) {
		t.Errorf("Signer: wrong answer for no keys or alice alone")
	}
}

// Signer names the first trusted key in the order configured (trust.tiers) that verifies, not the first signature:
// a record a colleague signed first and this key countersigned resolves to this key, as core.VerifiedSignerKeyID.
func TestSigner_IsTheFirstConfiguredKeyNotTheFirstSignature(t *testing.T) {
	aPub, aPriv, _ := ed25519.GenerateKey(rand.Reader) // listed first (tier self)
	bPub, bPriv, _ := ed25519.GenerateKey(rand.Reader) // listed second (a colleague)
	keys := []ed25519.PublicKey{aPub, bPub}
	env := signed(t, bPriv, core.KeyIDHex(bPub))
	env.Signatures = append(env.Signatures, signed(t, aPriv, core.KeyIDHex(aPub)).Signatures...)
	if old, now := core.VerifiedSignerKeyID(env, keys), Signer(env, keys); old != now || now != core.KeyIDHex(aPub) {
		t.Errorf("want the first configured key (%s): kernel %s, policy %s", core.KeyIDHex(aPub)[:8], old, now)
	}
}
