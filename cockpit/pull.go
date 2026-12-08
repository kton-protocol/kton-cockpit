package cockpit

// pull.go brings the federation sources whose kind keeps a local copy (git, ADR-027) up to date with where
// they live: `cockpit federation pull`, the sources' half of `cockpit sync`, and a listener's own pull
// (SPEC §12.7). A source read in place (dir) has nothing to pull and is skipped.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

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
	by := pulledBy(ctx)
	ctx = binaries.SourceContext(ctx, cfg)
	out := []Synced{}
	var errs []error
	attempts := map[string]PullAttempt{}
	defer func() { recordPulls(cfg, attempts) }() // still under the lock
	for _, t := range todo {
		cache, err := binaries.SourceCache(cfg, t.spec.Name)
		if err != nil {
			return out, err
		}
		was, now, err := t.p.Pull(ctx, t.spec, cfg.RepoRoot, cache)
		at := time.Now().UTC().Format(time.RFC3339Nano)
		if err != nil {
			attempts[t.spec.Name] = PullAttempt{At: at, Error: err.Error(), By: by}
			errs = append(errs, fmt.Errorf("source %s: %v", t.spec.Name, err))
			continue
		}
		attempts[t.spec.Name] = PullAttempt{At: at, OK: true, Was: was, Now: now, By: by}
		out = append(out, Synced{Name: t.spec.Name, Was: was, Now: now})
	}
	return out, errors.Join(errs...)
}

// PullAttempt is the last attempt to pull one source: when (RFC 3339, UTC), whether it succeeded or why
// not, where the source was and is now, and who pulled (PulledBy). Cache metadata for a frontend showing
// the transport: kept beside the clones, outside the repository; losing it loses only the display, and
// nothing decides on it.
type PullAttempt struct {
	At    string `json:"at"`
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
	Was   string `json:"was,omitempty"`
	Now   string `json:"now,omitempty"`
	By    string `json:"by,omitempty"`
}

// The callers of PullSources name themselves with PulledBy.
const (
	PulledByPull   = "pull"   // cockpit federation pull
	PulledBySync   = "sync"   // cockpit sync
	PulledByListen = "listen" // a listener's own pull (SPEC §12.7)
)

type pulledByKey struct{}

// PulledBy is ctx saying who pulls, for PullSources to record in each PullAttempt.
func PulledBy(ctx context.Context, by string) context.Context {
	return context.WithValue(ctx, pulledByKey{}, by)
}

func pulledBy(ctx context.Context) string {
	by, _ := ctx.Value(pulledByKey{}).(string)
	return by
}

// LastPulls is Cockpit.LastPulls's answer: the last pull attempt per source name.
func (c *Cockpit) LastPulls(ctx context.Context) (map[string]PullAttempt, error) {
	cfg, err := c.Config(ctx)
	if err != nil {
		return nil, err
	}
	return LastPulls(cfg), nil
}

// LastPulls is the last pull attempt per source name, as PullSources recorded it; empty when none was.
// A record that cannot be read is no record.
func LastPulls(cfg *config.Config) map[string]PullAttempt {
	out := map[string]PullAttempt{}
	p, err := binaries.PullsFile(cfg)
	if err != nil {
		return out
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return out
	}
	_ = json.Unmarshal(b, &out)
	if out == nil {
		out = map[string]PullAttempt{}
	}
	return out
}

// recordPulls merges attempts into the pulls file, written whole and renamed into place. It runs under the
// sources' lock PullSources holds, so two pulls do not interleave. A failure to write is not the pull's:
// the record is only for display.
func recordPulls(cfg *config.Config, attempts map[string]PullAttempt) {
	if len(attempts) == 0 {
		return
	}
	p, err := binaries.PullsFile(cfg)
	if err != nil {
		return
	}
	all := LastPulls(cfg)
	configured := map[string]bool{}
	for _, s := range cfg.Raw.Federation.Sources {
		configured[s.Name] = true
	}
	for name := range all {
		if !configured[name] { // a source no longer configured
			delete(all, name)
		}
	}
	for name, a := range attempts {
		all[name] = a
	}
	b, err := json.MarshalIndent(all, "", "  ")
	if err != nil {
		return
	}
	tmp, err := os.CreateTemp(filepath.Dir(p), "pulls-*.json")
	if err != nil {
		return
	}
	_, werr := tmp.Write(append(b, '\n'))
	if cerr := tmp.Close(); werr != nil || cerr != nil || os.Rename(tmp.Name(), p) != nil {
		os.Remove(tmp.Name())
	}
}
