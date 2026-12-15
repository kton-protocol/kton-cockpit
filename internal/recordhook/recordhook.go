// Package recordhook is the seam between the core and the modules that act on a written record (material, anchor)
// and on a persisted write (mainline, ADR-034).
// The core calls the linked hooks and imports neither; asking for one that is not linked is module.absent.
package recordhook

import (
	"context"
	"errors"
	"fmt"

	"github.com/kton-protocol/kton-cockpit/cockpit/backend"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/config"
)

type Kind int

const (
	Foton Kind = iota
	Claim
)

type Result struct {
	RekorLogIndex int64
	RekorUUID     string
}

// Hook acts on a written record before the commit; it does nothing when the configuration does not ask for it.
type Hook func(ctx context.Context, cfg *config.Config, r *binaries.Runner, id string, kind Kind) (*Result, error)

// Failure is the refusal a hook reports, with its code and clause.
type Failure struct {
	Code, Clause string
	Err          error
}

func (f *Failure) Error() string { return f.Err.Error() }

// FailureOf is err as a Failure: a hook's own, or one named after the hook for a plain error, so a hook
// registered later that returns any error still refuses rather than crashing after the record was stored.
func FailureOf(name string, err error) *Failure {
	var f *Failure
	if errors.As(err, &f) {
		return f
	}
	return &Failure{Code: name, Err: err}
}

// The modules, in the order their hooks run.
const (
	Material = "material"
	Anchor   = "anchor"
)

var hooks = map[string]Hook{}

// Mainline is the module that sends a write's records to the plankton branch once the write is persisted on its
// own branch (ADR-034).
const Mainline = "mainline"

// Sent is what the records push after a persist did (ADR-034): the plankton branch, the commit pushed there
// ("" when nothing was), how many records went, and how many the branch still lacks (Pending, of which Held wait
// for their commits to be shared, ADR-029) with why (Reason, git's answer where git gave one).
type Sent struct {
	Branch  string `json:"branch"`
	Commit  string `json:"commit,omitempty"`
	Sent    int    `json:"sent"`
	Pending int    `json:"pending"`
	Held    int    `json:"held,omitempty"`
	Reason  string `json:"reason,omitempty"`
	// Skipped are blobs a record names that were not sent because their bytes are not what their name says.
	Skipped []string `json:"skipped,omitempty"`
}

// Lacks says the plankton branch still lacks records of this checkout.
func (s *Sent) Lacks() bool { return s != nil && (s.Pending > 0 || s.Reason != "") }

// Persisted acts once a write is persisted on its own branch (ADR-034). It never fails the write: what it could
// not do it answers in Sent. It does nothing when the configuration does not ask for it.
type Persisted func(ctx context.Context, cfg *config.Config) (*Sent, error)

var persisted Persisted

// RegisterPersisted links the after-persist hook (mainline's) and returns the one it replaced (a test puts it back).
func RegisterPersisted(h Persisted) (prev Persisted) { prev, persisted = persisted, h; return }

// AfterPersist runs the linked after-persist hook where persist.records is configured; nil, nil where it is not.
// A configuration asking for it in a binary without the module is module.absent, in a backend without a
// second ref records.unsupported (Preflight's refusals, for a write that did not run Preflight).
func AfterPersist(ctx context.Context, cfg *config.Config) (*Sent, error) {
	if cfg.Raw.Persist.Records == nil {
		return nil, nil
	}
	if err := preflightRecords(cfg); err != nil {
		return nil, err
	}
	return persisted(ctx, cfg)
}

// preflightRecords refuses persist.records in a binary without the mainline module (module.absent) and in a
// backend without a RefWriter (records.unsupported: local, improve).
func preflightRecords(cfg *config.Config) error {
	if cfg.Raw.Persist.Records == nil {
		return nil
	}
	if persisted == nil {
		return absent(Mainline, "persist.records is configured")
	}
	if _, ok := cfg.Backend.(backend.RefWriter); !ok {
		return &Failure{"records.unsupported", "SPEC §12.1", fmt.Errorf("persist.records is configured, but repo.mode %s has no "+
			"second ref to write the records to: only a git repository has a plankton branch", cfg.Raw.Repo.ModeOrDefault())}
	}
	return nil
}

// Register links a hook under its module's name and returns the one it replaced (a test puts it back).
func Register(name string, h Hook) (prev Hook) { prev, hooks[name] = hooks[name], h; return }

func absent(module, asks string) error {
	return &Failure{"module.absent", "SPEC §11", fmt.Errorf("%s, but this binary does not link the %s module: import "+
		"github.com/kton-protocol/kton-cockpit/cockpit/defaults (or cockpit/%smod) in the binary that embeds the cockpit", asks, module, module)}
}

// Preflight refuses, before anything is written, a configuration that asks for evidence or an anchor whose
// module is not linked (module.absent).
func Preflight(cfg *config.Config) error {
	if len(cfg.Raw.Material.Attach) > 0 && hooks[Material] == nil {
		return absent(Material, "material.attach is configured")
	}
	if cfg.Raw.Anchor.Enabled && hooks[Anchor] == nil {
		return absent(Anchor, "anchor.enabled is set")
	}
	return preflightRecords(cfg)
}

// Describe evaluates the evidence attached to a record; the material module replaces this default, which is
// module.absent where evidence or roots are configured.
var Describe = func(_ context.Context, cfg *config.Config, _ binaries.Reader, _ string, _ Kind, _ string) ([]Report, error) {
	if len(cfg.Raw.Material.Attach) > 0 || len(cfg.Raw.Material.X509Roots) > 0 {
		return nil, absent(Material, "material is configured")
	}
	return nil, nil
}

// Run calls the linked hooks on one written record. A refusal is a *Failure.
func Run(ctx context.Context, cfg *config.Config, r *binaries.Runner, id string, kind Kind) (res Result, err error) {
	if err = Preflight(cfg); err != nil {
		return
	}
	for _, name := range []string{Material, Anchor} {
		if h := hooks[name]; h == nil {
			continue
		} else if out, err := h(ctx, cfg, r, id, kind); err != nil {
			return res, FailureOf(name, err)
		} else if out != nil {
			res = *out
		}
	}
	return
}
