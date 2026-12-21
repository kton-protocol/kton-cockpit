package verify

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/internal/config"
	"kton.dev/plankton/core"
)

// This file carries forward a lesson from the process-wrapper era, where verification read a
// three-way exit code: a BROKEN TRUST CONFIGURATION must never read as "this signer is not
// trusted". A typo'd path in a tier once did exactly that — the key could not be read, the exit was
// non-zero, and the answer came back as a legitimate exclusion with no error surfaced.
//
// Linked, the shape is different but the trap is the same one: skipping a key that will not load
// silently narrows what the repository trusts, and every record that key signed then reports as
// untrusted. So an unusable key is an error, never a skip.

func writeKey(t *testing.T, dir, name string, pub ed25519.PublicKey) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(hex.EncodeToString(pub)), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// cfgWithTier is a configuration whose tier self holds the given key files (copied into
// .kton/keys/self/ under root). A path that does not exist is left out, as a tier folder cannot
// name a file it does not hold.
func cfgWithTier(root string, keys ...string) *config.Config {
	cfg := config.Layout(root, config.Raw{Trust: config.Trust{Tiers: []string{"self"}}})
	os.MkdirAll(cfg.TierDir("self"), 0o755)
	for _, k := range keys {
		if b, err := os.ReadFile(k); err == nil {
			os.WriteFile(filepath.Join(cfg.TierDir("self"), filepath.Base(k)), b, 0o644)
		}
	}
	return cfg
}

func TestTierKeys_IndexesEveryConfiguredKeyByItsKeyid(t *testing.T) {
	dir := t.TempDir()
	pubA, _, _ := ed25519.GenerateKey(rand.Reader)
	pubB, _, _ := ed25519.GenerateKey(rand.Reader)
	a := writeKey(t, dir, "a.pub", pubA)
	b := writeKey(t, dir, "b.pub", pubB)

	keys, byKeyID, err := tierKeys(cfgWithTier(dir, a, b))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(keys) != 2 || len(byKeyID) != 2 {
		t.Fatalf("expected both keys indexed, got %d keys and %d ids", len(keys), len(byKeyID))
	}
	if got := byKeyID[core.KeyIDHex(pubA)].tier; got != "self" {
		t.Errorf("key A resolved to tier %q, want self", got)
	}
}

// The case the old exit-code tests existed for, in its new form.
func TestTierKeys_AnUnusableKeyIsAnErrorNotASilentNarrowing(t *testing.T) {
	dir := t.TempDir()
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	good := writeKey(t, dir, "good.pub", pub)

	t.Run("a file that is not a key", func(t *testing.T) {
		bad := filepath.Join(dir, "notakey.pub")
		if err := os.WriteFile(bad, []byte("-----BEGIN SOMETHING-----\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		_, _, err := tierKeys(cfgWithTier(dir, good, bad))
		if err == nil {
			t.Fatal("a trust tier naming a file that is not a public key was accepted")
		}
		if !strings.Contains(err.Error(), "not a public key") {
			t.Errorf("the error does not say what is wrong with it: %v", err)
		}
	})
}

// And the verdict itself: a record signed by a key outside the configuration is UNTRUSTED with no
// error — not forged, just outside this repo's trust. The two must stay distinguishable.
func TestVerifiedSignerKeyID_AStrangerIsUntrustedNotAnError(t *testing.T) {
	dir := t.TempDir()
	pubMine, privMine, _ := ed25519.GenerateKey(rand.Reader)
	pubTheirs, privTheirs, _ := ed25519.GenerateKey(rand.Reader)
	writeKey(t, dir, "mine.pub", pubMine)

	keys, byKeyID, err := tierKeys(cfgWithTier(dir, filepath.Join(dir, "mine.pub")))
	if err != nil {
		t.Fatal(err)
	}

	mine := signed(t, privMine, pubMine)
	if keyid := core.VerifiedSignerKeyID(mine, keys); byKeyID[keyid].tier != "self" {
		t.Fatalf("a record signed by a configured key did not resolve to its tier (keyid %q)", keyid)
	}
	theirs := signed(t, privTheirs, pubTheirs)
	if keyid := core.VerifiedSignerKeyID(theirs, keys); keyid != "" {
		t.Fatalf("a record signed by a key in no tier resolved to keyid %q", keyid)
	}
}

// signed builds a minimal DSSE envelope the kernel will verify, so the test exercises the kernel's
// own verification rather than a stand-in for it.
func signed(t *testing.T, priv ed25519.PrivateKey, pub ed25519.PublicKey) core.Envelope {
	t.Helper()
	payload := []byte(`{"_type":"https://in-toto.io/Statement/v1"}`)
	env := core.Envelope{PayloadType: core.PayloadType}
	env.Payload = base64.StdEncoding.EncodeToString(payload)
	sig := ed25519.Sign(priv, core.PAE(core.PayloadType, payload))
	// Written as an anonymous struct literal because that is how core.Envelope declares the field —
	// there is no named signature type to refer to, so a caller constructing an envelope has to
	// repeat its shape.
	env.Signatures = append(env.Signatures, struct {
		KeyID string `json:"keyid"`
		Sig   string `json:"sig"`
	}{KeyID: core.KeyIDHex(pub), Sig: base64.StdEncoding.EncodeToString(sig)})
	return env
}

// A record two trusted keys signed names both, in signature order; a stranger's signature beside them
// names nobody; and a signature whose keyid was relabelled to another trusted key is credited to
// nobody (SPEC §9.1): it is checked against the key its keyid names, and no other.
func TestSignersOf_EveryTrustedKeyThatVerifiesARecord(t *testing.T) {
	dir := t.TempDir()
	pubA, privA, _ := ed25519.GenerateKey(rand.Reader)
	pubB, privB, _ := ed25519.GenerateKey(rand.Reader)
	pubX, privX, _ := ed25519.GenerateKey(rand.Reader)
	a := writeKey(t, dir, "alice.pub", pubA)
	b := writeKey(t, dir, "bob.pub", pubB)
	signersOf, err := SignersOf(cfgWithTier(dir, a, b))
	if err != nil {
		t.Fatal(err)
	}
	names := func(env core.Envelope) string {
		var out []string
		for _, s := range signersOf(env) {
			out = append(out, filepath.Base(s.Path)+"/"+s.Tier)
		}
		return strings.Join(out, ",")
	}

	env := signed(t, privB, pubB)
	env.Signatures = append(env.Signatures, signed(t, privX, pubX).Signatures...)
	env.Signatures = append(env.Signatures, signed(t, privA, pubA).Signatures...)
	if got := names(env); got != "bob.pub/self,alice.pub/self" {
		t.Errorf("co-signed by bob, a stranger and alice: got %q", got)
	}

	relabelled := signed(t, privA, pubA)
	relabelled.Signatures[0].KeyID = core.KeyIDHex(pubB)
	if got := names(relabelled); got != "" {
		t.Errorf("alice's signature labelled as bob's: got %q, want untrusted", got)
	}

	if got := signersOf(signed(t, privX, pubX)); len(got) != 0 {
		t.Errorf("a stranger's record: want no signer, got %+v", got)
	}
}

// The reader policy of SPEC §9.1, case by case, through what callers use: SignersOf and ResolveTier.
func TestSignersOf_AKeyidRelabelledToAnUntrustedIDReadsAsUntrusted(t *testing.T) {
	dir := t.TempDir()
	pubA, privA, _ := ed25519.GenerateKey(rand.Reader)
	pubX, _, _ := ed25519.GenerateKey(rand.Reader)
	cfg := cfgWithTier(dir, writeKey(t, dir, "alice.pub", pubA))
	signersOf, err := SignersOf(cfg)
	if err != nil {
		t.Fatal(err)
	}
	env := signed(t, privA, pubA)
	env.Signatures[0].KeyID = core.KeyIDHex(pubX) // a genuine signature by a trusted key, labelled as a stranger's
	if got := signersOf(env); len(got) != 0 {
		t.Errorf("a trusted key's signature labelled with an untrusted keyid: want untrusted, got %+v", got)
	}
	if tier, _, err := ResolveTier(context.Background(), nil, cfg, writeEnvelope(t, dir, env), Foton); err != nil || tier != Untrusted {
		t.Errorf("ResolveTier: got tier %q, err %v; want untrusted", tier, err)
	}
}

func TestSignersOf_AnEmptyKeyidIsTriedAgainstEveryTrustedKey(t *testing.T) {
	dir := t.TempDir()
	pubA, _, _ := ed25519.GenerateKey(rand.Reader)
	pubB, privB, _ := ed25519.GenerateKey(rand.Reader)
	cfg := cfgWithTier(dir, writeKey(t, dir, "alice.pub", pubA), writeKey(t, dir, "bob.pub", pubB))
	signersOf, err := SignersOf(cfg)
	if err != nil {
		t.Fatal(err)
	}
	env := signed(t, privB, pubB)
	env.Signatures[0].KeyID = ""
	got := signersOf(env)
	if len(got) != 1 || got[0].KeyID != core.KeyIDHex(pubB) || filepath.Base(got[0].Path) != "bob.pub" {
		t.Errorf("bob's signature with an empty keyid: want bob, got %+v", got)
	}
	if tier, path, err := ResolveTier(context.Background(), nil, cfg, writeEnvelope(t, dir, env), Foton); err != nil || tier != "self" || filepath.Base(path) != "bob.pub" {
		t.Errorf("ResolveTier: got tier %q path %q err %v; want self, bob.pub", tier, path, err)
	}
}

func TestSignersOf_AKeyidNamingOneTrustedKeySignedByAnotherReadsAsUntrusted(t *testing.T) {
	dir := t.TempDir()
	pubA, _, _ := ed25519.GenerateKey(rand.Reader)
	pubB, privB, _ := ed25519.GenerateKey(rand.Reader)
	cfg := cfgWithTier(dir, writeKey(t, dir, "alice.pub", pubA), writeKey(t, dir, "bob.pub", pubB))
	signersOf, err := SignersOf(cfg)
	if err != nil {
		t.Fatal(err)
	}
	env := signed(t, privB, pubB)
	env.Signatures[0].KeyID = core.KeyIDHex(pubA)
	if got := signersOf(env); len(got) != 0 {
		t.Errorf("bob's signature labelled as alice's: want untrusted, got %+v", got)
	}
	if tier, _, err := ResolveTier(context.Background(), nil, cfg, writeEnvelope(t, dir, env), Foton); err != nil || tier != Untrusted {
		t.Errorf("ResolveTier: got tier %q, err %v; want untrusted", tier, err)
	}
}

func TestSignersOf_TwoTrustedKeysWithTheirOwnKeyidsAreBothNamed(t *testing.T) {
	dir := t.TempDir()
	pubA, privA, _ := ed25519.GenerateKey(rand.Reader)
	pubB, privB, _ := ed25519.GenerateKey(rand.Reader)
	signersOf, err := SignersOf(cfgWithTier(dir, writeKey(t, dir, "alice.pub", pubA), writeKey(t, dir, "bob.pub", pubB)))
	if err != nil {
		t.Fatal(err)
	}
	env := signed(t, privA, pubA)
	env.Signatures = append(env.Signatures, signed(t, privB, pubB).Signatures...)
	got := signersOf(env)
	if len(got) != 2 || got[0].KeyID != core.KeyIDHex(pubA) || got[1].KeyID != core.KeyIDHex(pubB) {
		t.Errorf("co-signed by alice and bob: want both in signature order, got %+v", got)
	}
}

// writeEnvelope writes env where ResolveTier reads an envelope that is not held by id.
func writeEnvelope(t *testing.T, dir string, env core.Envelope) string {
	t.Helper()
	b, err := json.Marshal(env)
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "envelope.json")
	if err := os.WriteFile(p, b, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}
