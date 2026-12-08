package cockpit

// pull.go brings the federation sources whose kind keeps a local copy (git, ADR-027) up to date with where
// they live: `cockpit federation pull`, the sources' half of `cockpit sync`, and a listener's own pull
// (SPEC §12.7). A source read in place (dir) has nothing to pull and is skipped.

import (
	"context"
	"errors"
	"fmt"

	"github.com/kton-protocol/kton-cockpit/cockpit/source"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/config"
)

// Synced is where one thing brought up to date was and is now: the repository (sync) or a federation
// source, the revision it was at and is at now in its kind's own terms, and a note.
type Synced struct {
	Name string `json:"name"`
	Was  string `json:"was,omitempty"`
	Now  string `json:"now,omitempty"`
	Note string `json:"note,omitempty"`
}

// Moved says the pull changed what is read: the revision is another than before.
func (s Synced) Moved() bool { return s.Was != s.Now }

// PullSources pulls every configured source whose kind can be pulled, or only the one named when name is
// not "". It returns where each source it pulled was and is now, in the configuration's order. A source that
// cannot be pulled (its remote is gone, the network is down) does not keep the others from being pulled:
// the error names every source that failed, and the result holds the ones that did not. A configuration
// with no source to pull returns nothing and takes no lock.
func (c *Cockpit) PullSources(ctx context.Context, name string) ([]Synced, error) {
	cfg, err := c.Config(ctx)
	if err != nil {
		return nil, err
	}
	return PullSources(ctx, cfg, name)
}

// PullSources is Cockpit.PullSources over a configuration already loaded.
func PullSources(ctx context.Context, cfg *config.Config, name string) ([]Synced, error) {
	type pull struct {
		spec source.Spec
		p    source.Puller
	}
	var todo []pull
	for _, s := range cfg.Raw.Federation.Sources {
		if name != "" && s.Name != name {
			continue
		}
		k, _ := source.Lookup(s.Kind)
		if p, ok := k.(source.Puller); ok {
			todo = append(todo, pull{s, p})
		}
	}
	if len(todo) == 0 {
		return nil, nil
	}
	// A pull resets a clone that union reads open in place: it waits for them, and they for it.
	unlock, err := binaries.LockSources(cfg)
	if err != nil {
		return nil, err
	}
	defer unlock()
	ctx = binaries.SourceContext(ctx, cfg)
	out := []Synced{}
	var errs []error
	for _, t := range todo {
		cache, err := binaries.SourceCache(cfg, t.spec.Name)
		if err != nil {
			return out, err
		}
		was, now, err := t.p.Pull(ctx, t.spec, cfg.RepoRoot, cache)
		if err != nil {
			errs = append(errs, fmt.Errorf("source %s: %v", t.spec.Name, err))
			continue
		}
		out = append(out, Synced{Name: t.spec.Name, Was: was, Now: now})
	}
	return out, errors.Join(errs...)
}
