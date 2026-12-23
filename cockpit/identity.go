package cockpit

// identity.go is the identity verb (SPEC §12.8) as a Go API: who this checkout signs as, or a key of
// its keyring, with its name, its trust tier and both keys, each fact checked when asked. The command
// line (`cockpit identity`), MCP (cockpit_identity) and the frontend protocol (serve's identity) parse,
// call Identity and print (PRINCIPLES.md, principle 3).
//
// It reads and decides nothing beyond applying the configuration: a key's public half is read the way
// the kernel reads it (kton.dev/plankton/keys, without a passphrase), its tier is the tier file that
// holds it, and its name is what that file calls it. Nothing is kept between calls: every call reads the key files
// and checks the tiers again (the tier files through their stamp-checked read), so a change shows at
// the next call. It signs nothing and keeps nothing.

import (
	"context"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/keyload"
	"github.com/kton-protocol/kton-cockpit/internal/verify"
	"kton.dev/plankton/core"
)

// IdentityRequest asks who an identity is.
type IdentityRequest struct {
	// As names a key of the keyring of .kton/local/identity.json (<as>-claims.key and <as>.key),
	// as say --as does; empty is the checkout's own identity (session_id, plankton_key, nekton_key).
	As string `json:"as,omitempty" jsonschema:"a key name of the checkout's keyring, as say --as takes it; empty for the checkout's own identity"`
}

// The facts checked, as stable words a program branches on.
const (
	// FactConfigured: identity.json names this checkout's identity (session_id and its two keys).
	FactConfigured = "configured"
	// FactOneTier: both keys are in one trust tier, so what the identity signs counts in one tier.
	FactOneTier = "one-tier"
	// FactKey: the private key file is there and is a signing key; its public half is read from it
	// without a passphrase, an encrypted key too.
	FactKey = "key"
	// FactPublic: the .pub beside the key is that key's public half.
	FactPublic = "public"
	// FactTier: a configured trust tier holds the public half.
	FactTier = "tier"
	// FactName: the tier file that holds it names it after the identity: <name>-claims.pub for the
	// claims key, <name>.pub for the fotons key.
	FactName = "name"
)

// IdentityFacts is the fixed set of fact words, the identity's then a key's. A frontend maps them to its
// own words, so a word is never renamed or reused for another check; a new check is a new word.
func IdentityFacts() []string {
	return []string{FactConfigured, FactOneTier, FactKey, FactPublic, FactTier, FactName}
}

// IdentityFact is one fact about an identity or a key, as checked by this call.
type IdentityFact struct {
	Fact string `json:"fact"`
	OK   bool   `json:"ok"`
	// Why says, when the fact does not hold, what was found and what to do about it.
	Why string `json:"why,omitempty"`
}

// IdentityKey is one key of an identity.
type IdentityKey struct {
	// Role is "claims" (nekton, say) or "fotons" (plankton, publish).
	Role string `json:"role"`
	// Path is the private key's file; PublicPath the .pub beside it.
	Path       string `json:"path"`
	PublicPath string `json:"publicPath"`
	// KeyID is the kernel's key id of the public half read from the key, "" when it could not be read.
	KeyID string `json:"keyId,omitempty"`
	// Encrypted is true when the key needs a passphrase to sign; read from the file alone.
	Encrypted bool `json:"encrypted"`
	// Tier is the trust tier holding the public half, "" when none.
	Tier string `json:"tier"`
	// TrustedAs is the tier file holding it, repo-relative; Name is what that file calls the key (its
	// file name without .pub), the name a reader's view gives the signer.
	TrustedAs string `json:"trustedAs,omitempty"`
	Name      string `json:"name,omitempty"`
	// Verified is true when every fact about this key holds.
	Verified bool           `json:"verified"`
	Facts    []IdentityFact `json:"facts"`
}

// IdentityResult is who the identity is, re-verified.
type IdentityResult struct {
	// Name is the identity asked about: the session_id of the checkout's own identity, or As.
	Name string `json:"name"`
	// Own is true for the checkout's own identity, false for a key of the keyring.
	Own bool `json:"own"`
	// Verified is true when every fact holds, the identity's and both keys'.
	Verified bool `json:"verified"`
	// Tier is the trust tier both keys are in, "" when they are not in one.
	Tier string `json:"tier"`
	// Keys are the claims key, then the fotons key; empty when no identity is configured.
	Keys []IdentityKey `json:"keys"`
	// Facts are the facts about the identity as a whole.
	Facts []IdentityFact `json:"facts"`
}

// Identity answers who this checkout signs as, or a key of its keyring, each fact checked now. It
// refuses when the configuration turns the verb off (verb.disabled), when As is not a key name or no
// keyring is configured (identity.as). A fact that does not hold is an answer, not a refusal: Verified
// is false and the fact says why.
func (c *Cockpit) Identity(ctx context.Context, in IdentityRequest) (*IdentityResult, error) {
	cfg, err := config.Load(ctx, c.dir())
	if err != nil {
		return nil, Refuse("binding", "SPEC §5", "%v", err)
	}
	if !cfg.Raw.Verbs.Identity {
		return nil, Refuse("verb.disabled", "SPEC §6", "identity is disabled by this repo's cockpit.config.json (verbs.identity)")
	}
	return identityOf(cfg, in)
}

func identityOf(cfg *config.Config, in IdentityRequest) (*IdentityResult, error) {
	res := &IdentityResult{Keys: []IdentityKey{}, Facts: []IdentityFact{}}
	var claims, fotons string
	if in.As == "" {
		res.Name, res.Own = cfg.Identity.SessionID, true
		if cfg.Identity.SessionID == "" {
			res.Facts = append(res.Facts, IdentityFact{Fact: FactConfigured,
				Why: "this checkout has no identity of its own in .kton/local/identity.json: it signs as no one but the keys say --as names (`cockpit keygen` makes and binds an identity)"})
			return res, nil
		}
		res.Facts = append(res.Facts, IdentityFact{Fact: FactConfigured, OK: true})
		claims, fotons = cfg.NektonKey, cfg.PlanktonKey
	} else {
		ring := cfg.Identity.Keyring
		switch {
		case !identityName.MatchString(in.As):
			return nil, Refuse("identity.as", "SPEC §12.8", "%q is not a key name (letters, digits, '.', '_', '-')", in.As)
		case ring == "":
			return nil, Refuse("identity.as", "SPEC §12.8", "this checkout's .kton/local/identity.json names no keyring, so it has no identity but its own")
		}
		res.Name = in.As
		ring = expandHome(ring)
		claims, fotons = filepath.Join(ring, in.As+"-claims.key"), filepath.Join(ring, in.As+".key")
	}
	res.Keys = append(res.Keys, CheckKey(cfg, "claims", res.Name, claims), CheckKey(cfg, "fotons", res.Name, fotons))

	ck, fk := res.Keys[0], res.Keys[1]
	one := IdentityFact{Fact: FactOneTier, OK: ck.Tier != "" && ck.Tier == fk.Tier}
	if one.OK {
		res.Tier = ck.Tier
	} else {
		one.Why = fmt.Sprintf("the claims key is in %s, the fotons key in %s: put both public halves into one tier folder (.kton/keys/<tier>/, keygen uses self)", tierWords(ck.Tier), tierWords(fk.Tier))
	}
	res.Facts = append(res.Facts, one)

	res.Verified = ck.Verified && fk.Verified
	for _, f := range res.Facts {
		res.Verified = res.Verified && f.OK
	}
	return res, nil
}

// withoutDirs drops each of dirs from the paths in why, longest first: a key shows as its file name and a
// tier file relative to the repository. A why is read by people (a window's tooltip, ui-design's
// arch-view SPEC §1: no file paths there); the paths themselves are in IdentityKey's Path, PublicPath and
// TrustedAs.
func withoutDirs(why string, dirs ...string) string {
	sort.Slice(dirs, func(i, j int) bool { return len(dirs[i]) > len(dirs[j]) })
	for _, d := range dirs {
		if d == "" || d == "." || d == string(filepath.Separator) {
			continue
		}
		why = strings.ReplaceAll(why, strings.TrimSuffix(d, string(filepath.Separator))+string(filepath.Separator), "")
	}
	return why
}

func tierWords(t string) string {
	if t == "" {
		return "no tier"
	}
	return "tier " + t
}

// CheckKey checks the private key at path, of role ("claims" or "fotons") of the identity name, against
// this configuration: that it is a signing key, that the .pub beside it is its public half, that a
// trust tier holds it and that the tier file names it after name. It never asks for a passphrase. say
// --as (keyAs), doctor and the identity verb read a key through it.
func CheckKey(cfg *config.Config, role, name, path string) IdentityKey {
	pubPath := strings.TrimSuffix(path, ".key") + ".pub"
	k := IdentityKey{Role: role, Path: path, PublicPath: pubPath, Facts: []IdentityFact{}}
	fact := func(f string, ok bool, why string) {
		if ok {
			why = ""
		}
		why = withoutDirs(why, filepath.Dir(path), cfg.RepoRoot)
		k.Facts = append(k.Facts, IdentityFact{Fact: f, OK: ok, Why: why})
	}
	pub, err := keyload.PublicKey(path)
	if err != nil {
		fact(FactKey, false, fmt.Sprintf("%v: make the identity with `cockpit keygen %s`, or point .kton/local/identity.json (or the keyring) at its key", err, name))
		const unread = "not checked: the key could not be read; fix the key first"
		fact(FactPublic, false, unread)
		fact(FactTier, false, unread)
		fact(FactName, false, unread)
		return k
	}
	fact(FactKey, true, "")
	k.KeyID = core.KeyIDHex(pub)
	k.Encrypted = keyload.IsEncrypted(path)

	if b, err := os.ReadFile(pubPath); err != nil {
		fact(FactPublic, false, fmt.Sprintf("the public half of %s is not beside it: %v; write its public half %s into %s", filepath.Base(path), err, hex.EncodeToString(pub), pubPath))
	} else {
		fact(FactPublic, strings.EqualFold(strings.TrimSpace(string(b)), hex.EncodeToString(pub)),
			fmt.Sprintf("%s is not the public half of %s: replace its content with the key's public half %s", filepath.Base(pubPath), filepath.Base(path), hex.EncodeToString(pub)))
	}

	want := name
	if role == "claims" {
		want = name + "-claims"
	}
	tk, ok, err := verify.TrustedKeyOf(cfg, pub)
	switch {
	case err != nil:
		fact(FactTier, false, err.Error()+": fix or remove that file in the tier folder")
		fact(FactName, false, "not checked: the trust tiers could not be read; fix them first")
	case !ok:
		fact(FactTier, false, fmt.Sprintf("%s (key %s) is in no trust tier of this repository: what it signs is left out of every answer here; copy %s into a tier folder named in trust.tiers (.kton/keys/self/ for this checkout's own keys) and commit it",
			filepath.Base(path), k.KeyID, filepath.Base(pubPath)))
		fact(FactName, false, "not checked: no trust tier holds the key; put it in a tier first")
	default:
		k.Tier, k.TrustedAs = tk.Tier, relTo(cfg.RepoRoot, tk.Path)
		k.Name = strings.TrimSuffix(filepath.Base(tk.Path), ".pub")
		fact(FactTier, true, "")
		fact(FactName, k.Name == want, fmt.Sprintf("the trust tier %s calls this key %q, not %q: if the key is %s's, rename %s to %s.pub", tk.Tier, k.Name, want, name, k.TrustedAs, want))
	}
	k.Verified = true
	for _, f := range k.Facts {
		k.Verified = k.Verified && f.OK
	}
	return k
}

// Fact is the fact named f about this key, and whether it was checked.
func (k IdentityKey) Fact(f string) (IdentityFact, bool) {
	for _, x := range k.Facts {
		if x.Fact == f {
			return x, true
		}
	}
	return IdentityFact{}, false
}

func relTo(root, p string) string {
	if r, err := filepath.Rel(root, p); err == nil && !strings.HasPrefix(r, "..") {
		return filepath.ToSlash(r)
	}
	return p
}
