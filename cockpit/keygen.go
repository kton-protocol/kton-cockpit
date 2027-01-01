package cockpit

// keygen.go makes a signing identity, as a Go API. The command line (`cockpit keygen`) parses, calls
// Keygen and prints (PRINCIPLES.md, principle 3).
//
// An identity is two keys, because a foton and a claim are signed by different halves of it: that is
// the kernel's split, not this package's. The private halves live in the machine's key folder and
// never in a repository (ADR-016). When Keygen runs inside a repository it also copies the public
// halves into tier self (.kton/keys/self/) and, when the checkout has no identity yet, binds it.
//
// Keygen needs no repository: with no configuration found it only makes the keys. Called again with the
// same name after `init`, it keeps them and binds the checkout to them.
//
// The key generation itself is this package's, because the kernel's is `package main` in cmd/plankton
// and cannot be imported. Step 4 of the build refactor asks kton for an exported key-generation
// function; this one then calls it and the ed25519 import goes.

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/dirfiles"
	"kton.dev/plankton/core"
	"kton.dev/plankton/keys"
)

// KeygenRequest asks for an identity named Name.
type KeygenRequest struct {
	// Name is the identity's name: a name, not a path, and not starting with a dash.
	Name string
	// Ring is the folder the private keys go in; empty is KeysDir (KTON_KEYS, else ~/.kton-keys).
	Ring string
	// Dir is where to look for a repository to bind to; empty is the working directory.
	Dir string
	// Encrypt writes the private halves in the OpenSSH form, encrypted with a passphrase.
	Encrypt bool
	// Agent makes a key for an agent (a listener, a lane) rather than for this checkout: it never binds a
	// checkout, refuses a name its keyring holds already (keygen.exists), and goes into the keyring that
	// say --as reads (SPEC §8.7). See keygenAgent.
	Agent bool
	// Tier, with Agent, also puts the public halves into that trust tier of the repository at Dir and names
	// the tier in trust.tiers, so say --as can sign with the key there. Not self, which is the checkout's own.
	Tier string
	// Passphrase gives that passphrase for the key file at the path it is passed. It is called at most
	// once, before any key is written, so a refusal leaves nothing made; the result is cleared when
	// Keygen returns. Required with Encrypt. The command line passes keys.NewPassphrase (the
	// environment, else the terminal).
	Passphrase func(keyPath string) ([]byte, error)
}

// KeygenKey is one key file of the identity.
type KeygenKey struct {
	// Stem is the path without extension: Stem+".key" and Stem+".pub".
	Stem string `json:"stem"`
	// Kept is true when the private key existed already and was left as it was.
	Kept bool `json:"kept,omitempty"`
	// Encrypted is true when the private half was written encrypted.
	Encrypted bool `json:"encrypted,omitempty"`
	// KeyID is the key id of the public half, in hex, for a key made now.
	KeyID string `json:"keyId,omitempty"`
	// ModeNotEnforced is the mode the private file ended up with when it is readable by others: the
	// filesystem did not enforce the mode asked for (a Windows drive mounted into WSL).
	ModeNotEnforced os.FileMode `json:"modeNotEnforced,omitempty"`
}

// KeygenResult is what was made and, in a repository, what it was bound to.
type KeygenResult struct {
	Name string `json:"name"`
	Ring string `json:"ring"`
	// Keys are the foton key then the claim key.
	Keys []KeygenKey `json:"keys"`
	// Repo is set when a repository was found; nil when the keys are made unbound. Never set for an agent key.
	Repo *KeygenBinding `json:"repo,omitempty"`
	// Agent is set for an agent key (KeygenRequest.Agent).
	Agent *KeygenAgent `json:"agent,omitempty"`
}

// KeygenAgent says where an agent key is registered.
type KeygenAgent struct {
	// IdentityFile is the repo-relative path of the identity whose keyring holds the key, when Keygen ran in a
	// checkout with an identity; empty otherwise.
	IdentityFile string `json:"identityFile,omitempty"`
	// KeyringSet is true when that identity named no keyring and now names the key's folder.
	KeyringSet bool `json:"keyringSet,omitempty"`
	// Tier and PublicKeys are the trust tier the public halves were put into, and their repo-relative paths.
	Tier       string   `json:"tier,omitempty"`
	PublicKeys []string `json:"publicKeys,omitempty"`
}

// KeygenBinding says what happened in the repository.
type KeygenBinding struct {
	// Bound is true when this checkout signs as Name now. False when it signs as SignsAs already: the
	// public keys are put into tier self and the identity is left alone.
	Bound   bool   `json:"bound"`
	SignsAs string `json:"signsAs,omitempty"`
	// IdentityFile is the repo-relative path of the identity file.
	IdentityFile string `json:"identityFile"`
	// PublicKeys are the repo-relative paths of the public halves put into tier self.
	PublicKeys []string `json:"publicKeys"`
}

// Keygen makes the two keys of an identity, once: a private key that exists is kept, never replaced.
//
// Refusals: keygen.name (empty, a path, or leading dash), keygen.ring (the key folder is inside the
// repository), argument (Encrypt without a Passphrase source). A configuration that is there and does
// not load is returned as that error, not taken for "no repository": the keys would land unbound and
// the reason would go unsaid. On a failure after some keys were made, the result lists them.
func Keygen(ctx context.Context, req KeygenRequest) (*KeygenResult, error) {
	name := req.Name
	if name == "" || strings.HasPrefix(name, "-") {
		// A leading dash is a flag someone tried, not a name: `keygen --help` used to write
		// keys/--help.key.
		return nil, Refuse("keygen.name", "", "a key needs a name, and a name does not start with a dash: %q", name)
	}
	if filepath.Base(name) != name {
		return nil, Refuse("keygen.name", "", "a key name is a name, not a path: %q", name)
	}
	if req.Encrypt && req.Passphrase == nil {
		return nil, Refuse("argument", "", "an encrypted key needs a passphrase source")
	}
	if req.Agent {
		return keygenAgent(ctx, req)
	}
	if req.Tier != "" {
		return nil, Refuse("argument", "", "a tier is for an agent key (Agent, keygen --agent); keygen puts a checkout's own keys in tier self")
	}
	dir := req.Dir
	if dir == "" {
		dir = "."
	}
	cfg, lerr := config.Load(ctx, dir)
	if _, serr := os.Stat(config.ConfigPath(dir)); lerr != nil && serr == nil {
		return nil, lerr
	}
	bound := lerr == nil // a repository was found
	ring := req.Ring
	if ring == "" {
		ring = KeysDir()
	}
	if bound && config.InsideDir(cfg.RepoRoot, ring) {
		return nil, Refuse("keygen.ring", "SPEC §5.2", "the key folder %s is inside the repository %s; private keys never are (ADR-016) — set KTON_KEYS elsewhere", ring, cfg.RepoRoot)
	}
	if err := os.MkdirAll(ring, 0o700); err != nil {
		return nil, err
	}

	res := &KeygenResult{Name: name, Ring: ring}
	if err := makeKeys(ring, name, req, res); err != nil {
		if len(res.Keys) == 0 {
			return nil, err
		}
		return res, err
	}
	if !bound {
		return res, nil // no repository here: the keys are made; a keygen with this name after `init` binds them
	}
	idFile := config.Rel("local/" + config.IdentityFile)
	if cfg.Identity.SessionID != "" && cfg.Identity.SessionID != name {
		pubs, perr := publishPublicKeys(cfg.RepoRoot, name, ring, "self")
		if perr != nil {
			return res, perr
		}
		res.Repo = &KeygenBinding{SignsAs: cfg.Identity.SessionID, IdentityFile: idFile, PublicKeys: pubs}
		return res, nil
	}
	pubs, berr := BindIdentity(cfg.RepoRoot, name, ring)
	if berr != nil {
		return res, berr
	}
	if !slices.Contains(cfg.Raw.Trust.Tiers, "self") {
		if err := config.EditFile(config.ConfigPath(cfg.RepoRoot), config.Set([]string{"trust", "tiers"}, append(slices.Clone(cfg.Raw.Trust.Tiers), "self"))); err != nil {
			return res, err
		}
	}
	res.Repo = &KeygenBinding{Bound: true, SignsAs: name, IdentityFile: idFile, PublicKeys: pubs}
	return res, nil
}

// makeKeys makes the foton key and the claim key of name in ring, keeping a private key that exists, and
// appends them to res.Keys.
func makeKeys(ring, name string, req KeygenRequest, res *KeygenResult) error {
	suffixes := []string{"", "-claims"}
	// The passphrase is asked once, before any key is written, so a mismatch or a missing terminal
	// refuses with nothing made. It protects both keys of the identity.
	var pass []byte
	if req.Encrypt {
		missing := false
		for _, suffix := range suffixes {
			if _, serr := os.Stat(filepath.Join(ring, name+suffix) + ".key"); serr != nil {
				missing = true
			}
		}
		if missing {
			var perr error
			if pass, perr = req.Passphrase(filepath.Join(ring, name+".key")); perr != nil {
				return perr
			}
			defer clear(pass)
		}
	}

	for _, suffix := range suffixes {
		stem := filepath.Join(ring, name+suffix)
		if _, serr := os.Stat(stem + ".key"); serr == nil {
			res.Keys = append(res.Keys, KeygenKey{Stem: stem, Kept: true})
			continue
		}
		// The kernel's keypair writer (keys.Generate): the 32-byte seed in hex, or the encrypted OpenSSH
		// form of the same seed; it refuses to overwrite an identity, sets the mode, takes back a
		// half-written pair, and says when the filesystem did not enforce the mode.
		pub, w, gerr := keys.Generate(stem, keys.GenerateOptions{Encrypt: req.Encrypt, Passphrase: pass})
		if gerr != nil {
			return gerr
		}
		res.Keys = append(res.Keys, KeygenKey{Stem: stem, Encrypted: req.Encrypt, ModeNotEnforced: w.ModeUnenforced, KeyID: core.KeyIDHex(pub)})
	}
	return nil
}

// KeysDir is where this machine's private keys live: $KTON_KEYS, or ~/.kton-keys (ADR-016 section 2).
func KeysDir() string {
	if d := os.Getenv("KTON_KEYS"); d != "" {
		return d
	}
	return config.ExpandHome("~/.kton-keys")
}

// Identities are the names in dir with both halves present: <name>.key and <name>-claims.key.
func Identities(dir string) []string {
	matches, _ := dirfiles.Named(dir, "", "-claims.key")
	var out []string
	for _, m := range matches {
		name := strings.TrimSuffix(filepath.Base(m), "-claims.key")
		if _, err := os.Stat(filepath.Join(dir, name+".key")); err == nil {
			out = append(out, name)
		}
	}
	return out
}

// BindIdentity makes the checkout at root sign as name, with the keys in ring: it writes
// .kton/local/identity.json and copies both public halves into tier self (.kton/keys/self/), and
// returns their repo-relative paths. A public key already there with other bytes is refused — it
// would be someone else's key under this name.
func BindIdentity(root, name, ring string) ([]string, error) {
	pubs, err := publishPublicKeys(root, name, ring, "self")
	if err != nil {
		return nil, err
	}
	id := config.Identity{SessionID: name, PlanktonKey: filepath.Join(ring, name+".key"),
		NektonKey: filepath.Join(ring, name+"-claims.key")}
	// a keyring keygen --agent named before the checkout had an identity stays named
	if b, err := os.ReadFile(config.IdentityPath(root)); err == nil {
		var had config.Identity
		if json.Unmarshal(b, &had) == nil {
			id.Keyring = had.Keyring
		}
	}
	return pubs, writeIdentity(root, id)
}

func writeIdentity(root string, id config.Identity) error {
	p := config.IdentityPath(root)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(id, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(p, append(b, '\n'), 0o644)
}

// publishPublicKeys copies both public halves of an identity into a tier's folder and returns their
// repo-relative paths: a foton is verified against the first, a claim against the second.
func publishPublicKeys(root, name, ring, tier string) ([]string, error) {
	dst := filepath.Join(root, config.Dir, "keys", tier)
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return nil, err
	}
	var out []string
	for _, f := range []string{name + ".pub", name + "-claims.pub"} {
		b, err := os.ReadFile(filepath.Join(ring, f))
		if err != nil {
			return nil, err
		}
		to := filepath.Join(dst, f)
		rel := config.Rel("keys/" + tier + "/" + f)
		if have, err := os.ReadFile(to); err == nil && string(have) != string(b) {
			return nil, Refuse("keygen.pubkey", "", "%s exists with a different key — not overwritten", rel)
		}
		if err := os.WriteFile(to, b, 0o644); err != nil {
			return nil, err
		}
		out = append(out, rel)
	}
	return out, nil
}
