package cockpit

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"kton.dev/plankton/core"
)

// signedHead is a head record prev signed by signer, declaring declared as its keyid, and the path of a
// signing key whose public half is own (the window's).
func signedHead(t *testing.T, own ed25519.PublicKey, signer ed25519.PrivateKey, declared string) (head *binaries.ScopeHead, prev, signKey string) {
	t.Helper()
	dir := t.TempDir()
	signKey = filepath.Join(dir, "own.key")
	if err := os.WriteFile(filepath.Join(dir, "own.pub"), []byte(hex.EncodeToString(own)), 0o644); err != nil {
		t.Fatal(err)
	}
	payload := []byte(`{"_type":"https://in-toto.io/Statement/v1"}`)
	env := core.Envelope{PayloadType: "application/vnd.in-toto+json", Payload: base64.StdEncoding.EncodeToString(payload)}
	env.Signatures = append(env.Signatures, struct {
		KeyID string `json:"keyid"`
		Sig   string `json:"sig"`
	}{KeyID: declared, Sig: base64.StdEncoding.EncodeToString(ed25519.Sign(signer, core.PAE(env.PayloadType, payload)))})
	prev = "sha256:" + hex.EncodeToString(make([]byte, 32))
	return &binaries.ScopeHead{Records: map[string]core.Envelope{prev: env}}, prev, signKey
}

// kton-review on #696: the head's signer is the key whose signature verifies, not the keyid the record
// declares. A head signed by another key that declares this window's own keyid is another writer's head, and
// the answer must not name the window's own key as its signer.
func TestReview696_HeadSignerIsNotTheDeclaredKeyID(t *testing.T) {
	ownPub, _, _ := ed25519.GenerateKey(rand.Reader)
	_, otherPriv, _ := ed25519.GenerateKey(rand.Reader)
	head, prev, signKey := signedHead(t, ownPub, otherPriv, core.KeyIDHex(ownPub))
	keyid, other := headSignerOf(head, "sha256:seed", prev, signKey, nil)
	if !other {
		t.Fatal("a head the own key did not sign is another writer's")
	}
	if keyid == core.KeyIDHex(ownPub) {
		t.Errorf("the answer names the window's own key %s as the head's signer: the keyid the record declares, which no signature backs", keyid)
	}
	if keyid != "" {
		t.Errorf("no trusted key verifies the head: want headSigner \"\", got %q", keyid)
	}
	w := otherWriterWarning("review", prev, keyid, declaredSignerOf(head, prev), "")
	if want := "another key (declared keyid " + core.KeyIDHex(ownPub) + ", not verified)"; !strings.Contains(w, want) {
		t.Errorf("the warning names the declared keyid only as declared, not verified: want %q in %q", want, w)
	}
}

// A head a trusted colleague's key signed is named by that key when the record declares its keyid or none; one
// that declares another trusted key's keyid names nobody (SPEC §9.1: the keyid picks the one key it is checked
// against) and is still another writer's. A head the window's own key signed is named by the own key and is no
// other writer's.
func TestSay_AHeadATrustedColleagueSignedNamesThatKey(t *testing.T) {
	ownPub, ownPriv, _ := ed25519.GenerateKey(rand.Reader)
	colleaguePub, colleaguePriv, _ := ed25519.GenerateKey(rand.Reader)
	strangerPub, _, _ := ed25519.GenerateKey(rand.Reader)
	trusted := []ed25519.PublicKey{strangerPub, colleaguePub}

	for declared, want := range map[string]string{
		core.KeyIDHex(colleaguePub): core.KeyIDHex(colleaguePub),
		"":                          core.KeyIDHex(colleaguePub),
		core.KeyIDHex(strangerPub):  "",
	} {
		head, prev, signKey := signedHead(t, ownPub, colleaguePriv, declared)
		keyid, other := headSignerOf(head, "sha256:seed", prev, signKey, trusted)
		if !other || keyid != want {
			t.Errorf("declared %q: want keyid %q and other, got %q other=%v", declared, want, keyid, other)
		}
	}

	head, prev, signKey := signedHead(t, ownPub, ownPriv, core.KeyIDHex(colleaguePub))
	if keyid, other := headSignerOf(head, "sha256:seed", prev, signKey, trusted); other || keyid != core.KeyIDHex(ownPub) {
		t.Errorf("the own key's head declaring the colleague's keyid: want the own keyid %s and not other, got %q other=%v", core.KeyIDHex(ownPub), keyid, other)
	}
}
