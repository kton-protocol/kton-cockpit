// Package recordhook is the seam between the core and the modules that act on a written record (material, anchor).
// The core calls the linked hooks and imports neither; asking for one that is not linked is module.absent.
package recordhook

import (
	"context"
	"errors"
	"fmt"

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
	return nil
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
