package cockpit

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/keyload"
	"kton.dev/plankton/core"
)

// identityRepo is the fixture with the identity verb turned on, and raw for further changes.
func identityRepo(t *testing.T) (*testrepo.Repo, config.Raw) {
	t.Helper()
	r := testrepo.New(t)
	raw := testrepo.DefaultConfig()
	raw.Verbs.Identity = true
	r.WriteConfig(t, raw)
	r.Use(t)
	return r, raw
}

// ringIdentity writes both keys of name into ring (<name>.key/.pub and <name>-claims.key/.pub) and
// returns the public halves, fotons then claims, in hex.
func ringIdentity(t *testing.T, ring, name string) (string, string) {
	t.Helper()
	var pubs [2]string
	for i, stem := range []string{name, name + "-claims"} {
		pub, priv, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		pubs[i] = hex.EncodeToString(pub)
		if err := os.WriteFile(filepath.Join(ring, stem+".key"), []byte(hex.EncodeToString(priv.Seed())+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(ring, stem+".pub"), []byte(pubs[i]+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return pubs[0], pubs[1]
}

func identity(t *testing.T, as string) *IdentityResult {
	t.Helper()
	res, err := New(Start{}).Identity(context.Background(), IdentityRequest{As: as})
	if err != nil {
		t.Fatalf("identity %q: %v", as, err)
	}
	return res
}

// failed is the fact f of key k (or of the identity, k < 0) when it does not hold, with why.
func failed(t *testing.T, res *IdentityResult, k int, f string) string {
	t.Helper()
	facts := res.Facts
	if k >= 0 {
		facts = res.Keys[k].Facts
	}
	for _, x := range facts {
		if x.Fact == f {
			if x.OK {
				t.Errorf("fact %s of key %d holds, want it not to: %+v", f, k, res)
				return ""
			}
			if x.Why == "" {
				t.Errorf("fact %s of key %d does not hold and says no why", f, k)
			}
			return x.Why
		}
	}
	t.Errorf("no fact %s of key %d: %+v", f, k, facts)
	return ""
}

func keyIDOfFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	pub, err := core.ParsePublicKeyHex(strings.TrimSpace(string(b)))
	if err != nil {
		t.Fatal(err)
	}
	return core.KeyIDHex(pub)
}

// The identity verb is off until the configuration turns it on (ADR-009); on, the checkout's own
// identity is verified: its name, tier self and both keys, each named after the session in the tier
// files keygen writes (SPEC §12.8).
func TestIdentity_IsOffUntilConfiguredAndVerifiesTheCheckoutsOwn(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	_, err := New(Start{}).Identity(context.Background(), IdentityRequest{})
	var ref *Refusal
	if !errors.As(err, &ref) || ref.Code != "verb.disabled" {
		t.Fatalf("verbs.identity unset: want verb.disabled, got %v", err)
	}

	raw := testrepo.DefaultConfig()
	raw.Verbs.Identity = true
	r.WriteConfig(t, raw)
	res := identity(t, "")
	if !res.Verified || !res.Own || res.Name != testrepo.SessionID || res.Tier != "self" || len(res.Keys) != 2 {
		t.Fatalf("the checkout's own identity: %+v", res)
	}
	want := []struct{ role, stem string }{{"claims", testrepo.SessionID + "-claims"}, {"fotons", testrepo.SessionID}}
	for i, w := range want {
		k := res.Keys[i]
		id := keyIDOfFile(t, filepath.Join(r.Root, ".kton", "keys", "self", w.stem+".pub"))
		if k.Role != w.role || k.KeyID != id || k.Tier != "self" || k.Name != w.stem || k.Encrypted ||
			k.Path != r.Key(w.stem) || k.TrustedAs != ".kton/keys/self/"+w.stem+".pub" || !k.Verified || len(k.Facts) != 4 {
			t.Errorf("key %d: want %s %s (%s), got %+v", i, w.role, w.stem, id, k)
		}
	}
}

// A key no tier holds is not verified, and says so: what it signs is left out of every answer here.
func TestIdentity_AKeyInNoTierIsNotVerified(t *testing.T) {
	r, _ := identityRepo(t)
	if err := os.Remove(filepath.Join(r.Root, ".kton", "keys", "self", testrepo.SessionID+".pub")); err != nil {
		t.Fatal(err)
	}
	res := identity(t, "")
	if res.Verified || res.Tier != "" || !res.Keys[0].Verified || res.Keys[1].Verified || res.Keys[1].Tier != "" {
		t.Fatalf("the fotons key in no tier: %+v", res)
	}
	if why := failed(t, res, 1, FactTier); !strings.Contains(why, "no trust tier") || !strings.Contains(why, "copy "+testrepo.SessionID+".pub into a tier folder") {
		t.Errorf("tier: %q", why)
	}
	if why := failed(t, res, -1, FactOneTier); !strings.Contains(why, "fotons key in no tier") || !strings.Contains(why, "put both public halves into one tier") {
		t.Errorf("one-tier: %q", why)
	}
}

// A .pub beside the key that is not its public half is not verified; the key id is the key's own.
func TestIdentity_AMismatchedPublicHalfIsNotVerified(t *testing.T) {
	r, _ := identityRepo(t)
	before := identity(t, "").Keys[0].KeyID
	other, _, _ := ed25519.GenerateKey(rand.Reader)
	if err := os.WriteFile(filepath.Join(r.Keys, testrepo.SessionID+"-claims.pub"), []byte(hex.EncodeToString(other)+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	res := identity(t, "")
	if res.Verified || res.Keys[0].Verified || !res.Keys[1].Verified || res.Keys[0].KeyID != before || res.Keys[0].Tier != "self" {
		t.Fatalf("a mismatched public half: %+v", res)
	}
	if why := failed(t, res, 0, FactPublic); !strings.Contains(why, "not the public half") || !strings.Contains(why, "replace its content with the key's public half") {
		t.Errorf("public: %q", why)
	}

	// The fotons key's half, the claims key's put back: both keys still in tier self, and the identity
	// is still not verified, since it is both keys that must hold.
	if err := os.WriteFile(filepath.Join(r.Keys, testrepo.SessionID+"-claims.pub"), []byte(hex.EncodeToString(mustPublic(t, r.Key(testrepo.SessionID+"-claims")))+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.Keys, testrepo.SessionID+".pub"), []byte(hex.EncodeToString(other)+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	res = identity(t, "")
	if res.Verified || !res.Keys[0].Verified || res.Keys[1].Verified || res.Tier != "self" {
		t.Fatalf("a mismatched fotons half: %+v", res)
	}
	failed(t, res, 1, FactPublic)
}

func mustPublic(t *testing.T, key string) ed25519.PublicKey {
	t.Helper()
	pub, err := keyload.PublicKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return pub
}

// An encrypted key is read for its public facts without a passphrase: verified, and said encrypted,
// under the same key id as its plain form.
func TestIdentity_AnEncryptedKeyNeedsNoPassphrase(t *testing.T) {
	r, _ := identityRepo(t)
	before := identity(t, "").Keys[0].KeyID
	passphraseIs(t, "")
	encryptInPlace(t, r.Key(testrepo.SessionID+"-claims"), testPass)
	res := identity(t, "")
	if !res.Verified || !res.Keys[0].Encrypted || res.Keys[1].Encrypted || res.Keys[0].KeyID != before {
		t.Fatalf("an encrypted claims key: %+v", res)
	}
}

// --as names a key of the keyring: both its keys, its tier and its name, as the tiers hold them. A key
// in no tier, a keyring identity with no fotons key, a tier file named for another and a name that is
// not one are each answered, and a name that is not a key name or a checkout without a keyring refused.
func TestIdentity_AsNamesAKeyOfTheKeyring(t *testing.T) {
	r, raw := identityRepo(t)
	ring := t.TempDir()
	fotons, claims := ringIdentity(t, ring, "lane-a")
	ringIdentity(t, ring, "stranger")
	keyringKey(t, ring, "claims-only")
	r.Write(t, ".kton/keys/lanes/lane-a.pub", fotons+"\n")
	r.Write(t, ".kton/keys/lanes/lane-a-claims.pub", claims+"\n")
	raw.Trust.Tiers = append(raw.Trust.Tiers, "lanes")
	r.SetKeyring(t, ring)
	r.WriteConfig(t, raw)

	res := identity(t, "lane-a")
	if !res.Verified || res.Own || res.Name != "lane-a" || res.Tier != "lanes" ||
		res.Keys[0].Path != filepath.Join(ring, "lane-a-claims.key") || res.Keys[1].Path != filepath.Join(ring, "lane-a.key") ||
		res.Keys[0].Name != "lane-a-claims" || res.Keys[1].Name != "lane-a" {
		t.Fatalf("--as lane-a: %+v", res)
	}
	if own := identity(t, ""); !own.Verified || own.Name != testrepo.SessionID || own.Tier != "self" {
		t.Errorf("the checkout's own beside a keyring: %+v", own)
	}

	st := identity(t, "stranger")
	if st.Verified || st.Keys[0].Tier != "" || st.Keys[1].Tier != "" {
		t.Errorf("--as stranger, in no tier: %+v", st)
	}
	failed(t, st, 0, FactTier)
	failed(t, st, 1, FactTier)

	co := identity(t, "claims-only")
	if co.Verified || co.Keys[1].KeyID != "" {
		t.Errorf("--as claims-only, no fotons key: %+v", co)
	}
	if why := failed(t, co, 1, FactKey); !strings.Contains(why, "claims-only.key") || !strings.Contains(why, "cockpit keygen claims-only") {
		t.Errorf("key: %q", why)
	}

	// The tier holds lane-a's claims key under another's name: the key counts, the name is not lane-a's.
	os.Rename(filepath.Join(r.Root, ".kton", "keys", "lanes", "lane-a-claims.pub"), filepath.Join(r.Root, ".kton", "keys", "lanes", "lane-b-claims.pub"))
	rn := identity(t, "lane-a")
	if rn.Verified || rn.Keys[0].Tier != "lanes" || rn.Keys[0].Name != "lane-b-claims" || rn.Tier != "lanes" {
		t.Errorf("a tier file named for another: %+v", rn)
	}
	if why := failed(t, rn, 0, FactName); !strings.Contains(why, `"lane-b-claims"`) || !strings.Contains(why, "rename .kton/keys/lanes/lane-b-claims.pub to lane-a-claims.pub") {
		t.Errorf("name: %q", why)
	}

	var ref *Refusal
	if _, err := New(Start{}).Identity(context.Background(), IdentityRequest{As: "../x"}); !errors.As(err, &ref) || ref.Code != "identity.as" {
		t.Errorf("--as ../x: want identity.as, got %v", err)
	}
	r.SetKeyring(t, "")
	if _, err := New(Start{}).Identity(context.Background(), IdentityRequest{As: "lane-a"}); !errors.As(err, &ref) || ref.Code != "identity.as" ||
		!strings.Contains(ref.Reason, "no keyring") {
		t.Errorf("no keyring: want identity.as, got %v", err)
	}
}

// A checkout with no identity.json answers that it signs as no one: not verified, no keys.
func TestIdentity_ACheckoutWithoutAnIdentityIsNotVerified(t *testing.T) {
	r, _ := identityRepo(t)
	if err := os.Remove(config.IdentityPath(r.Root)); err != nil {
		t.Fatal(err)
	}
	res := identity(t, "")
	if res.Verified || res.Name != "" || len(res.Keys) != 0 {
		t.Fatalf("no identity: %+v", res)
	}
	if why := failed(t, res, -1, FactConfigured); !strings.Contains(why, "identity.json") || !strings.Contains(why, "cockpit keygen") {
		t.Errorf("configured: %q", why)
	}
}

// The fact words are a fixed set a frontend maps to its own words (ui-design on #410): this list is
// SPEC §12.8's, and an answer carries exactly these, the identity's and each key's, in this order. A
// renamed or dropped word fails here.
func TestIdentity_TheFactWordsAreAFixedSet(t *testing.T) {
	want := []string{"configured", "one-tier", "key", "public", "tier", "name"}
	if got := IdentityFacts(); strings.Join(got, " ") != strings.Join(want, " ") {
		t.Fatalf("IdentityFacts() = %v, want %v", got, want)
	}
	r, _ := identityRepo(t)
	words := func(fs []IdentityFact) string {
		var w []string
		for _, f := range fs {
			w = append(w, f.Fact)
		}
		return strings.Join(w, " ")
	}
	check := func(what string, res *IdentityResult) {
		t.Helper()
		if got := words(res.Facts); got != "configured one-tier" {
			t.Errorf("%s: identity facts %q", what, got)
		}
		for _, k := range res.Keys {
			if got := words(k.Facts); got != "key public tier name" {
				t.Errorf("%s: %s key facts %q", what, k.Role, got)
			}
			for _, f := range k.Facts {
				if !f.OK && !strings.Contains(f.Why, ": ") && !strings.Contains(f.Why, "; ") {
					t.Errorf("%s: %s's why says nothing to do: %q", what, f.Fact, f.Why)
				}
			}
		}
	}
	check("verified", identity(t, ""))
	os.Remove(filepath.Join(r.Root, ".kton", "keys", "self", testrepo.SessionID+".pub"))
	os.Remove(r.Key(testrepo.SessionID + "-claims"))
	check("a key gone, a key in no tier", identity(t, ""))
}

// A why names files, never where they are: a key by its file name, a tier file relative to the
// repository. The window shows whys in a tooltip, and ui-design's arch-view SPEC §1 allows no file paths
// there; the paths are in Path, PublicPath and TrustedAs (kton-review on ui-shell's #414).
func TestIdentity_AWhyNamesFilesWithoutTheirDirectories(t *testing.T) {
	noDirs := func(what string, res *IdentityResult, r *testrepo.Repo, want string) {
		t.Helper()
		found := false
		for _, k := range res.Keys {
			for _, f := range k.Facts {
				if strings.Contains(f.Why, r.Keys) || strings.Contains(f.Why, r.Root) {
					t.Errorf("%s: fact %s of %s says a directory: %q", what, f.Fact, k.Role, f.Why)
				}
				if strings.Contains(f.Why, want) {
					found = true
				}
			}
		}
		if !found {
			t.Errorf("%s: no why names %s: %+v", what, want, res.Keys)
		}
	}

	// The public half is not beside the key: the read error and the place to write it.
	r, _ := identityRepo(t)
	if err := os.Remove(filepath.Join(r.Keys, testrepo.SessionID+"-claims.pub")); err != nil {
		t.Fatal(err)
	}
	noDirs("no public half", identity(t, ""), r, testrepo.SessionID+"-claims.pub")

	// The key itself is gone: the read error.
	r, _ = identityRepo(t)
	if err := os.Remove(filepath.Join(r.Keys, testrepo.SessionID+"-claims.key")); err != nil {
		t.Fatal(err)
	}
	noDirs("no key", identity(t, ""), r, testrepo.SessionID+"-claims.key")

	// A tier file that is not a key: the tier read error, relative to the repository.
	r, _ = identityRepo(t)
	bad := filepath.Join(r.Root, ".kton", "keys", "self", "not-a-key.pub")
	if err := os.WriteFile(bad, []byte("not hex\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	noDirs("a bad tier file", identity(t, ""), r, "not-a-key.pub")
}
