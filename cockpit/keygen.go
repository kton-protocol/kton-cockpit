package cockpit

// keygen.go makes a signing identity, as a Go API. The command line (`cockpit keygen`) parses, calls
// Keygen and prints (PRINCIPLES.md, principle 3).
//
// An identity is two keys, because a foton and a claim are signed by different halves of it: that is
// the kernel's split, not this package's. The private halves live in the machine's key folder and
// never in a repository (ADR-016). When Keygen runs inside a repository it also copies the public
// halves into tier self (.kton/keys/self/) and, when the checkout has no identity yet, binds it.
//
// Keygen needs no repository: with no configuration found, the keys are made and `init` binds them
// later.
//
// The key generation itself is this package's, because the kernel's is `package main` in cmd/plankton
// and cannot be imported. Step 4 of the build refactor asks kton for an exported key-generation
// function; this one then calls it and the ed25519 import goes.

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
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
	// Repo is set when a repository was found; nil when the keys are made unbound.
	Repo *KeygenBinding `json:"repo,omitempty"`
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
		return nil, refuse("keygen.name", "", "a key needs a name, and a name does not start with a dash: %q", name)
	}
	if filepath.Base(name) != name {
		return nil, refuse("keygen.name", "", "a key name is a name, not a path: %q", name)
	}
	if req.Encrypt && req.Passphrase == nil {
		return nil, refuse("argument", "", "an encrypted key needs a passphrase source")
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
		return nil, refuse("keygen.ring", "SPEC §5.2", "the key folder %s is inside the repository %s; private keys never are (ADR-016) — set KTON_KEYS elsewhere", ring, cfg.RepoRoot)
	}
	if err := os.MkdirAll(ring, 0o700); err != nil {
		return nil, err
	}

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
				return nil, perr
			}
			defer clear(pass)
		}
	}

	res := &KeygenResult{Name: name, Ring: ring}
	for _, suffix := range suffixes {
		stem := filepath.Join(ring, name+suffix)
		if _, serr := os.Stat(stem + ".key"); serr == nil {
			res.Keys = append(res.Keys, KeygenKey{Stem: stem, Kept: true})
			continue
		}
		pub, priv, gerr := ed25519.GenerateKey(rand.Reader)
		if gerr != nil {
			return res, gerr
		}
		// The private half is written as the 32-byte SEED in hex, which is the form the kernel
		// reads. Writing the 64-byte expanded key would look equivalent and would not load. Encrypted
		// it is the kernel's OpenSSH form: the same seed, the same keyid.
		body := []byte(hex.EncodeToString(priv.Seed()) + "\n")
		if req.Encrypt {
			if body, gerr = keys.MarshalEncrypted(priv, pass); gerr != nil {
				return res, gerr
			}
		}
		// The kernel's writer: it refuses to overwrite an identity, sets the mode, takes back a
		// half-written file, and says when the filesystem did not enforce the mode.
		w, werr := core.WriteKeyFile(stem+".key", body, 0o600, false)
		if werr != nil {
			return res, werr
		}
		if werr := os.WriteFile(stem+".pub", []byte(hex.EncodeToString(pub)+"\n"), 0o644); werr != nil {
			return res, werr
		}
		res.Keys = append(res.Keys, KeygenKey{Stem: stem, Encrypted: req.Encrypt, ModeNotEnforced: w.ModeUnenforced})
	}
	if !bound {
		return res, nil // no repository here: the keys are made, and `init` binds them later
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
			return nil, refuse("keygen.pubkey", "", "%s exists with a different key — not overwritten", rel)
		}
		if err := os.WriteFile(to, b, 0o644); err != nil {
			return nil, err
		}
		out = append(out, rel)
	}
	return out, nil
}
