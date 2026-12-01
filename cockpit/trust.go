package cockpit

// trust.go is the operator's side of trust tiers as a Go API: taking another party's public keys in,
// seeing which tiers hold which keys, and dropping a tier. The command line (`cockpit trust`) parses,
// calls these and prints (PRINCIPLES.md, principle 3).
//
// It decides nothing. Which tier a key belongs in is the operator's call, and TrustAdd without Yes
// only reports what would be trusted — the keyids, and the commit they were read at — so the call is
// made by someone who has seen them. A tier is a folder (ADR-016): trusting a key is copying its
// public half into .kton/keys/<tier>/ and naming the tier in trust.tiers.
//
// None of it is a verb: like `doctor` and `scope seed`, it is work done at a desk, so it is not behind
// a verbs.* flag. It loads the configuration, and with it the anti-wrong-folder guard.

import (
	"context"
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/kton-protocol/kton-cockpit/cockpit/source"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/keyload"
	"kton.dev/plankton/core"
)

// TrustTier is one entry of the trust listing: a tier, its folder, and the keys in it.
type TrustTier struct {
	Name string         `json:"name"`
	Dir  string         `json:"dir"`
	Keys []TrustTierKey `json:"keys"`
}

// TrustTierKey is one key file of a tier: its key id, or why it is not one.
type TrustTierKey struct {
	File    string `json:"file"`
	KeyID   string `json:"keyId,omitempty"`
	Problem string `json:"problem,omitempty"`
}

// TrustList lists the configured tiers, sorted by name, with the key id of each key file.
func (c *Cockpit) TrustList(ctx context.Context) ([]TrustTier, error) {
	cfg, err := config.Load(ctx, c.dir())
	if err != nil {
		return nil, err
	}
	return TrustTiersOf(cfg), nil
}

// TrustTiersOf is TrustList over a configuration already loaded (the serve transport holds one per
// request).
func TrustTiersOf(cfg *config.Config) []TrustTier {
	names := slices.Clone(cfg.Raw.Trust.Tiers)
	sort.Strings(names)
	out := []TrustTier{}
	for _, t := range names {
		tier := TrustTier{Name: t, Dir: config.Rel("keys/" + t), Keys: []TrustTierKey{}}
		for _, p := range cfg.TierKeys(t) {
			k := TrustTierKey{File: filepath.Base(p)}
			if b, err := os.ReadFile(p); err != nil {
				k.Problem = "unreadable"
			} else if pub, err := core.ParsePublicKeyHex(strings.TrimSpace(string(b))); err != nil {
				k.Problem = "not a public key"
			} else {
				k.KeyID = core.KeyIDHex(pub)
			}
			tier.Keys = append(tier.Keys, k)
		}
		out = append(out, tier)
	}
	return out
}

// TrustAddRequest takes a peer's own public keys into a tier.
type TrustAddRequest struct {
	// Tier is the tier to put the keys in. Not "self": that is this repository's own keys.
	Tier string
	// Source is a federation source configured by name (read through its own kind), a checkout on
	// disk (read in place), or else a git URL to clone.
	Source string
	// Yes writes; without it the result only reports what would be trusted.
	Yes bool
}

// What became of one key the peer publishes.
const (
	TrustKeyNew       = "new"       // would be, or was, added to the tier
	TrustKeyPresent   = "present"   // the tier holds it already
	TrustKeyElsewhere = "elsewhere" // another tier holds it; it stays where the operator put it
	TrustKeyOwn       = "own"       // this repository's own key
)

// TrustKey is one public key the peer publishes and what became of it.
type TrustKey struct {
	// Name is the file name in the peer; KeyID is the full key id.
	Name  string `json:"name"`
	KeyID string `json:"keyId"`
	// Status is one of the TrustKey* constants.
	Status string `json:"status"`
	// Tier is the other tier, for TrustKeyElsewhere.
	Tier string `json:"tier,omitempty"`
	// Path is the repo-relative file a TrustKeyNew key goes to.
	Path string `json:"path,omitempty"`
}

// TrustAddResult is what was read and, with Yes, written.
type TrustAddResult struct {
	Tier   string `json:"tier"`
	Source string `json:"source"`
	// ReadAt says where the keys were read: the working tree, or a revision.
	ReadAt string     `json:"readAt"`
	Keys   []TrustKey `json:"keys"`
	// Added is the number of keys written; zero without Yes.
	Added int `json:"added"`
	// Written is true when Yes was given and there was something to add.
	Written bool `json:"written"`
}

// TrustAdd reads a peer's own keys (its tier self, .kton/keys/self/ — the keys it trusts in other
// tiers are not its own and are never taken under its name) and, with Yes, copies the new ones into
// the tier and names the tier in trust.tiers.
//
// Refusals: trust.self (tier self), argument (no tier or source). A source that cannot be read, or
// publishes no keys, is a plain error.
func (c *Cockpit) TrustAdd(ctx context.Context, req TrustAddRequest) (*TrustAddResult, error) {
	tier, src := req.Tier, req.Source
	if tier == "" || src == "" {
		return nil, refuse("argument", "", "trust add needs a tier and a source")
	}
	if tier == "self" {
		return nil, refuse("trust.self", "SPEC §5.2", "tier self is this repository's own keys (keygen puts them there); name the peer's tier for what it is")
	}
	// The keys are written before the configuration names the tier, so the configuration's rule for a
	// tier name applies first: a name with a separator or a dot-dot would write outside .kton/keys.
	if !config.IsTierName(tier) {
		return nil, refuse("trust.name", "SPEC §5.2", "%q is not a tier name (letters, digits, '_', '-'); a tier is the folder .kton/keys/<tier>/", tier)
	}
	cfg, err := config.Load(ctx, c.dir())
	if err != nil {
		return nil, err
	}
	peer, where, err := peerKeys(ctx, cfg, src)
	if err != nil {
		return nil, err
	}
	own := map[string]bool{}
	for _, k := range []string{cfg.PlanktonKey, cfg.NektonKey} {
		if pub, err := keyload.PublicKey(k); err == nil {
			own[hex.EncodeToString(pub)] = true
		}
	}
	// A key already in another tier stays where the operator put it: one key in two tiers would
	// make which tier a record counts in depend on lookup order.
	inTier := map[string]string{}
	have := map[string]bool{} // the keys this tier's folder holds already
	for _, t := range cfg.Raw.Trust.Tiers {
		for _, p := range cfg.TierKeys(t) {
			if b, err := os.ReadFile(p); err == nil {
				if t == tier {
					have[strings.TrimSpace(string(b))] = true
				} else {
					inTier[strings.TrimSpace(string(b))] = t
				}
			}
		}
	}

	dst := cfg.TierDir(tier)
	type write struct{ to, hex string }
	var writes []write
	res := &TrustAddResult{Tier: tier, Source: src, ReadAt: where, Keys: []TrustKey{}}
	for _, k := range peer {
		tk := TrustKey{Name: k.name, KeyID: k.keyID}
		if own[k.hex] {
			tk.Status = TrustKeyOwn
		} else if t, ok := inTier[k.hex]; ok {
			tk.Status, tk.Tier = TrustKeyElsewhere, t
		} else if have[k.hex] {
			tk.Status = TrustKeyPresent
		} else {
			// Two parties both calling theirs session-1.pub must not land on one file: a name taken
			// by another key gets the keyid's start appended.
			file := k.name
			to := filepath.Join(dst, file)
			if b, err := os.ReadFile(to); err == nil && strings.TrimSpace(string(b)) != k.hex {
				file = strings.TrimSuffix(file, ".pub") + "-" + shortKeyID(k.keyID)[:8] + ".pub"
				to = filepath.Join(dst, file)
			}
			writes = append(writes, write{to, k.hex})
			have[k.hex] = true
			tk.Status, tk.Path = TrustKeyNew, config.Rel("keys/"+tier+"/"+file)
		}
		res.Keys = append(res.Keys, tk)
	}
	if len(writes) == 0 || !req.Yes {
		return res, nil
	}
	for _, w := range writes {
		if err := os.MkdirAll(filepath.Dir(w.to), 0o755); err != nil {
			return res, err
		}
		if err := os.WriteFile(w.to, []byte(w.hex+"\n"), 0o644); err != nil {
			return res, err
		}
		res.Added++
	}
	res.Written = true
	if !slices.Contains(cfg.Raw.Trust.Tiers, tier) {
		tiers := append(slices.Clone(cfg.Raw.Trust.Tiers), tier)
		if err := config.EditFile(config.ConfigPath(cfg.RepoRoot), config.Set([]string{"trust", "tiers"}, tiers)); err != nil {
			return res, err
		}
	}
	return res, nil
}

// TrustRemoveResult is the tier that was dropped from the configuration.
type TrustRemoveResult struct {
	Tier string `json:"tier"`
	// Dir is the tier's folder, repo-relative. It stays in place.
	Dir string `json:"dir"`
}

// TrustRemove drops a tier from trust.tiers. Its folder stays in place; records only its keys signed
// no longer count here.
//
// Refusals: trust.unknown (no such tier), trust.self (tier self holds this repository's own keys;
// without it its own records do not verify here).
func (c *Cockpit) TrustRemove(ctx context.Context, tier string) (*TrustRemoveResult, error) {
	cfg, err := config.Load(ctx, c.dir())
	if err != nil {
		return nil, err
	}
	if !slices.Contains(cfg.Raw.Trust.Tiers, tier) {
		return nil, refuse("trust.unknown", "", "no tier %q", tier)
	}
	if tier == "self" {
		return nil, refuse("trust.self", "SPEC §5.2", "tier self holds this repository's own keys; without it its own records do not verify here")
	}
	tiers := slices.DeleteFunc(slices.Clone(cfg.Raw.Trust.Tiers), func(t string) bool { return t == tier })
	if err := config.EditFile(config.ConfigPath(cfg.RepoRoot), config.Set([]string{"trust", "tiers"}, tiers)); err != nil {
		return nil, err
	}
	return &TrustRemoveResult{Tier: tier, Dir: config.Rel("keys/" + tier)}, nil
}

func shortKeyID(id string) string {
	if len(id) > 16 {
		return id[:16]
	}
	return id
}

type peerKey struct {
	name  string // file name in the source
	hex   string
	keyID string
}

// peerKeys reads a peer's own public keys — its tier self, .kton/keys/self/ — through the federation
// source kind that reads that kind of place, and says where they were read. src is a configured
// federation source by name (read through its own kind, whatever kind that is), a checkout on disk
// (read in place), or else a git repository to clone. A peer's other tiers are the keys it trusts,
// not its own, and are never taken under its name.
func peerKeys(ctx context.Context, cfg *config.Config, src string) ([]peerKey, string, error) {
	selfDir := filepath.Join(config.Dir, "keys", "self")
	var spec source.Spec
	base := "."
	for _, s := range cfg.Raw.Federation.Sources {
		if s.Name == src {
			spec, base = s, cfg.RepoRoot
		}
	}
	if spec.Kind == "" {
		block := map[string]string{"name": "peer", "kind": "git", "url": src}
		if fi, err := os.Stat(filepath.Join(src, selfDir)); err == nil && fi.IsDir() {
			abs, _ := filepath.Abs(src)
			block = map[string]string{"name": "peer", "kind": "dir", "path": abs}
		}
		b, _ := json.Marshal(block)
		if err := json.Unmarshal(b, &spec); err != nil {
			return nil, "", err
		}
	}
	k, ok := source.Lookup(spec.Kind)
	co, can := k.(source.Checkouter)
	if !ok || !can {
		return nil, "", fmt.Errorf("this build cannot read a %s source as files", spec.Kind)
	}
	cache, err := os.MkdirTemp("", "cockpit-trust-")
	if err != nil {
		return nil, "", err
	}
	defer os.RemoveAll(cache)
	root, rev, err := co.Checkout(ctx, spec, base, cache)
	if err != nil {
		return nil, "", fmt.Errorf("%s is neither a checkout with %s/ nor a repository this build can read: %v", src, filepath.ToSlash(selfDir), err)
	}
	where := "the working tree"
	if rev != "" {
		where = "revision " + rev
	}
	dir := filepath.Join(root, selfDir)
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil, "", fmt.Errorf("%s publishes no %s/ (read at %s)", src, filepath.ToSlash(selfDir), where)
	}
	var out []peerKey
	for _, e := range ents {
		if e.IsDir() || filepath.Ext(e.Name()) != ".pub" {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			return nil, "", err
		}
		h := strings.TrimSpace(string(b))
		pub, err := core.ParsePublicKeyHex(h)
		if err != nil || len(pub) != ed25519.PublicKeySize {
			return nil, "", fmt.Errorf("%s/%s is not a public key", filepath.ToSlash(selfDir), e.Name())
		}
		out = append(out, peerKey{e.Name(), h, core.KeyIDHex(pub)})
	}
	if len(out) == 0 {
		return nil, "", fmt.Errorf("%s has no public keys of its own in %s/", src, filepath.ToSlash(selfDir))
	}
	return out, where + " — its own keys (tier self)", nil
}
