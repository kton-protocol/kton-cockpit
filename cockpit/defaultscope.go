package cockpit

// defaultscope.go is ADR-031: with claims.defaultScope "branch", a claim that names no scope goes into the
// scope branch/<b> of the branch written on now, found by name as any scope and seeded on first use with the
// key that signs. One rule in the core; say, say --batch, SayIn and every transport on top of them take it.

import (
	"context"
	"fmt"
	"strings"

	"github.com/kton-protocol/kton-cockpit/cockpit/backend"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/config"
)

// BranchScopePrefix starts the name of a branch's scope: branch/<b> (ADR-031 item 2).
const BranchScopePrefix = "branch/"

// DefaultScope is where a claim that names no scope goes in this repository now.
type DefaultScope struct {
	// Rule is claims.defaultScope; empty when the rule is off, and then a claim that names no scope stands on
	// its own and the other fields are empty.
	Rule string `json:"rule,omitempty"`
	// Branch is the branch written on, as the backend names it, and Name the scope's name (branch/<b>).
	Branch string `json:"branch,omitempty"`
	Name   string `json:"name,omitempty"`
	// ID is the scope's id (its seed's), and Seeded says this call opened it.
	ID     string `json:"id,omitempty"`
	Seeded bool   `json:"seeded,omitempty"`
}

// DefaultScope resolves the scope a claim without one goes to for the key as names (identity.keyring, as
// say --as; empty for the checkout's nekton_key), and seeds it when there is none yet, so a caller can open
// it ahead of its first claim (ADR-031 item 6). With the rule off it answers an empty Rule and does nothing.
//
// Refusals: scope.nobranch (no branch is written on: a detached HEAD, a backend without branches),
// identity.as. When the seed is stored but committing it failed, the result is returned with an error that
// says so: the scope is opened, and the next write finds it.
func (c *Cockpit) DefaultScope(ctx context.Context, as string) (DefaultScope, error) {
	cfg, err := config.Load(ctx, c.dir())
	if err != nil {
		return DefaultScope{}, Refuse("binding", "SPEC §5", "%v", err)
	}
	ds, err := DefaultScopeOf(ctx, cfg)
	if err != nil || ds.Rule == "" {
		return ds, err
	}
	signKey := cfg.NektonKey
	if as != "" {
		k, why := keyAs(cfg, as)
		if why != "" {
			return DefaultScope{}, Refuse("identity.as", "SPEC §8.7", "%s", why)
		}
		signKey = k
	}
	r := binaries.New(cfg)
	if err := UnlockKeys(r, signKey); err != nil {
		return DefaultScope{}, err
	}
	unlock, err := r.LockClaims()
	if err != nil {
		return DefaultScope{}, Refuse("store", "", "%v", err)
	}
	ds.ID, ds.Seeded, err = findOrSeedScope(ctx, r, cfg, ds.Name, signKey)
	unlock()
	if err != nil || !ds.Seeded {
		return ds, err
	}
	// The seed is in the store: it is committed whatever the caller cancels (SPEC §6).
	ctx = AfterStored(ctx)
	if _, err := PersistStrict(ctx, cfg, []string{config.Rel("nekton")}, "scope: seed "+ds.Name); err != nil {
		return ds, fmt.Errorf("the scope %q is opened and in the store (%s), but committing or sharing it failed: %w; the next write commits it", ds.Name, ds.ID, err)
	}
	return ds, nil
}

// DefaultScopeOf is the rule and, when it is on, the branch written on and its scope's name, read from the
// backend now and never cached. It signs and writes nothing, so a caller asks it before anything is signed:
// with the rule on and no branch it refuses scope.nobranch and never falls back to unscoped (ADR-031 item 4).
func DefaultScopeOf(ctx context.Context, cfg *config.Config) (DefaultScope, error) {
	if cfg.Raw.Claims.DefaultScope != config.DefaultScopeBranch {
		return DefaultScope{}, nil
	}
	bn, ok := cfg.Backend.(backend.BranchNamer)
	if !ok {
		mode := cfg.Raw.Repo.Mode
		if mode == "" {
			mode = "git"
		}
		return DefaultScope{}, Refuse("scope.nobranch", "SPEC §8.5",
			"Not on a branch (repo.mode %q has no branches): name a scope with --scope <name>, or turn claims.defaultScope off.", mode)
	}
	b, err := bn.CurrentBranch(ctx, cfg.Repo)
	if b = strings.TrimSpace(b); err != nil || b == "" {
		return DefaultScope{}, Refuse("scope.nobranch", "SPEC §8.5",
			"Not on a branch (detached HEAD): name a scope with --scope <name>, or check out a branch.")
	}
	return DefaultScope{Rule: config.DefaultScopeBranch, Branch: b, Name: BranchScopePrefix + b}, nil
}

// findOrSeedScope is the branch's scope name for a claim signed with signKey: a claims.scopes entry, else the
// seed of that name signKey made in this registry, else a new seed of it signed with signKey, with no parent
// (ADR-031 items 2 and 3). Unlike scopeNamed it never falls back to the checkout key's seed: one writer per
// scope, so a keyring key never chains onto another key's head and no other-writer line is said. The caller
// holds the claims lock and commits the seed with what it writes next.
func findOrSeedScope(ctx context.Context, r *binaries.Runner, cfg *config.Config, name, signKey string) (id string, seeded bool, err error) {
	if id, _, ok := cfg.ScopeID(name); ok {
		return id, false, nil
	}
	own, err := r.OwnScope(ctx, name, signKey)
	if err != nil {
		return "", false, Refuse("scope.unknown", "SPEC §8.5", "%v", err)
	}
	if own != "" {
		return own, false, nil
	}
	id, err = r.SeedScope(ctx, name, signKey, "")
	if err != nil {
		return "", false, Refuse("kernel", "SPEC §8.5", "opening the scope %s: %v", name, err)
	}
	return id, true, nil
}

// SeededLine is the one line the command line prints on stderr when a claim opened its branch's scope
// (ADR-031 item 3).
func SeededLine(branch string) string {
	return fmt.Sprintf("claims on branch %s go to its own scope (started now)", branch)
}
