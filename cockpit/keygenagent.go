package cockpit

// keygenagent.go makes an agent's key: a key a listener or a lane signs with through say --as (SPEC §8.7),
// which no checkout signs as itself. `cockpit keygen --agent <name>` is its command line.
//
// Before it, an agent key took a throwaway checkout (keygen always binds one) and a hand edit of
// identity.json's keyring (cockpit-runtime's fresh-container run, 18.12.). The keys are about who signed
// what, nothing else: no token, no guard.

import (
	"context"
	"os"
	"path/filepath"
	"slices"

	"github.com/kton-protocol/kton-cockpit/internal/config"
)

// keygenAgent makes the two keys of an agent named req.Name in the keyring say --as reads: this checkout's
// identity.keyring when it names one, else req.Ring, else KeysDir (KTON_KEYS, else ~/.kton-keys). It needs no
// checkout. In a checkout with an identity that names no keyring, it names the key's folder there; with
// req.Tier it puts the public halves into that tier and names the tier in trust.tiers.
//
// Refusals, each before anything is written: keygen.name (not a key name say --as takes), keygen.tier (self,
// a name that is no tier name, or a tier with no repository), keygen.ring (a folder inside the repository, or
// one that is not this checkout's keyring), keygen.exists (the keyring holds a file of that name already),
// keygen.pubkey (the tier holds a public key file of that name already).
func keygenAgent(ctx context.Context, req KeygenRequest) (*KeygenResult, error) {
	name := req.Name
	if !identityName.MatchString(name) {
		return nil, Refuse("keygen.name", "SPEC §8.7", "%q is not a key name say --as takes (letters, digits, '.', '_', '-')", name)
	}
	if req.Tier == "self" {
		return nil, Refuse("keygen.tier", "SPEC §5.2", "tier self is this checkout's own keys; an agent key goes into a tier of its own, such as agents")
	}
	if req.Tier != "" && !config.IsTierName(req.Tier) {
		return nil, Refuse("keygen.tier", "SPEC §5.2", "%q is not a tier name (letters, digits, '_', '-'); a tier is the folder .kton/keys/<tier>/", req.Tier)
	}
	dir := req.Dir
	if dir == "" {
		dir = "."
	}
	cfg, lerr := config.Load(ctx, dir)
	if _, serr := os.Stat(config.ConfigPath(dir)); lerr != nil && serr == nil {
		return nil, lerr
	}
	inRepo := lerr == nil
	if req.Tier != "" && !inRepo {
		return nil, Refuse("keygen.tier", "SPEC §5.2", "a tier is a folder of a repository, and %s is in none: run keygen --agent --tier in the repository that trusts the agent", dir)
	}

	ring := req.Ring
	if inRepo && cfg.Identity.Keyring != "" {
		have := expandHome(cfg.Identity.Keyring)
		if ring != "" && filepath.Clean(ring) != filepath.Clean(have) {
			return nil, Refuse("keygen.ring", "SPEC §8.7", "this checkout's keyring is %s; a key in %s is one say --as does not find", have, ring)
		}
		ring = have
	}
	if ring == "" {
		ring = KeysDir()
	}
	abs, err := filepath.Abs(ring)
	if err != nil {
		return nil, err
	}
	ring = abs // identity.json names keys by absolute paths
	if inRepo && config.InsideDir(cfg.RepoRoot, ring) {
		return nil, Refuse("keygen.ring", "SPEC §5.2", "the key folder %s is inside the repository %s; private keys never are (ADR-016) — set KTON_KEYS elsewhere", ring, cfg.RepoRoot)
	}
	for _, f := range []string{name + ".key", name + ".pub", name + "-claims.key", name + "-claims.pub"} {
		if _, err := os.Lstat(filepath.Join(ring, f)); err == nil {
			return nil, Refuse("keygen.exists", "SPEC §8.7", "the keyring %s holds %s already: the name %s is taken — pick another, or sign with the key that is there (say --as %s)", ring, f, name, name)
		}
	}
	// A new key is never the one a tier file of that name holds already, so either file there is a conflict:
	// refused here, before a key is made, not by publishPublicKeys after both pairs are in the keyring.
	if req.Tier != "" {
		for _, f := range []string{name + ".pub", name + "-claims.pub"} {
			if _, err := os.Lstat(filepath.Join(cfg.RepoRoot, config.Dir, "keys", req.Tier, f)); err == nil {
				return nil, Refuse("keygen.pubkey", "SPEC §8.7", "%s exists in the tier %s already: the name %s is taken there — pick another", f, req.Tier, name)
			}
		}
	}
	if err := os.MkdirAll(ring, 0o700); err != nil {
		return nil, err
	}

	res := &KeygenResult{Name: name, Ring: ring, Agent: &KeygenAgent{}}
	if err := makeKeys(ring, name, req, res); err != nil {
		if len(res.Keys) == 0 {
			return nil, err
		}
		return res, err
	}
	if !inRepo {
		return res, nil
	}
	res.Agent.IdentityFile = config.Rel("local/" + config.IdentityFile)
	switch {
	case cfg.Identity.Keyring != "":
	case cfg.Identity.SessionID != "":
		if err := config.EditFile(config.IdentityPath(cfg.RepoRoot), config.Set([]string{"keyring"}, ring)); err != nil {
			return res, err
		}
		res.Agent.KeyringSet = true
	default:
		// no identity yet: identity.json names the keyring alone, so say --as and listen run --as find the key
		// without a person's key or a hand edit (a second machine's lanes, MH 23.12.)
		if err := writeIdentity(cfg.RepoRoot, config.Identity{Keyring: ring}); err != nil {
			return res, err
		}
		res.Agent.KeyringSet = true
	}
	if req.Tier == "" {
		return res, nil
	}
	pubs, err := publishPublicKeys(cfg.RepoRoot, name, ring, req.Tier)
	if err != nil {
		return res, err
	}
	res.Agent.Tier, res.Agent.PublicKeys = req.Tier, pubs
	if !slices.Contains(cfg.Raw.Trust.Tiers, req.Tier) {
		if err := config.EditFile(config.ConfigPath(cfg.RepoRoot), config.Set([]string{"trust", "tiers"}, append(slices.Clone(cfg.Raw.Trust.Tiers), req.Tier))); err != nil {
			return res, err
		}
	}
	return res, nil
}
