package cockpit

import (
	"context"
	"fmt"
	"sync"

	"github.com/kton-protocol/kton-cockpit/cockpit/buildgen"
	"github.com/kton-protocol/kton-cockpit/internal/config"
)

// Index is the derived index as the core sees it (ADR-012, PRINCIPLES.md principle 6): a cache rebuilt
// from signed records that decides nothing. The module cockpit/indexmod brings it; a binary without the
// module still reads and writes records, and what needs the index refuses module.absent.
type Index interface {
	// Sparql answers ask's query "sparql": free, named or reproducible.
	Sparql(ctx context.Context, cfg *config.Config, in AskRequest) (*AskResult, error)
	// View brings the view up to date (build) or reads it as it stands, and names it; ("", nil, nil)
	// when there is none.
	View(ctx context.Context, cfg *config.Config, build bool) (slot string, st ViewState, err error)
}

// ViewState is a view as it stood; Since names what changed from prev (nil: everything).
type ViewState interface {
	Key() string
	Since(prev ViewState) ViewChanges
	// ScopeGraph is the graph that holds a scope's claims (seed: https://kton.dev/o/<hex>) in this view, as the
	// view lists it ("" for none): a scope graph's name is opaque and shared between views (ADR-025 D2.2).
	ScopeGraph(seed string) string
}

// ViewChanges: the graphs that changed or came, those that went, or All when the views cannot be compared.
type ViewChanges struct {
	Graphs, Removed []string
	All             bool
}

// port is where a module registers itself from init; a second one panics.
type port[T any] struct {
	mu     sync.Mutex
	v      T
	set    bool
	module string
}

func (p *port[T]) register(v T) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.set {
		panic("cockpit: a second " + p.module + " module was registered")
	}
	p.v, p.set = v, true
}

// get is the module this binary links, or the module.absent refusal naming what asked.
func (p *port[T]) get(what string) (T, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.set {
		return p.v, ModuleAbsent(p.module, what)
	}
	return p.v, nil
}

var linkedIdx = port[Index]{module: "index"}

// RegisterIndex is how the index module makes itself known.
func RegisterIndex(ix Index) { linkedIdx.register(ix) }

// LinkedIndex is the index module this binary links, or the module.absent refusal naming what asked.
func LinkedIndex(what string) (Index, error) { return linkedIdx.get(what) }

// moduleClauses name the ADR clause of the modules a binary may leave out.
var moduleClauses = map[string]string{"index": "ADR-012", "packages": "ADR-015", "ray": "ADR-036"}

// ModuleAbsent refuses what needs a module in a binary that does not link it: module.absent, its reason
// "module X is not in this build" with the presets that hold X and `cockpit build --with X` (ADR-033 section 7).
func ModuleAbsent(module, what string) error {
	clause := moduleClauses[module]
	if clause == "" {
		clause = "ADR-033"
	}
	return &Refusal{Code: "module.absent", Clause: clause, Reason: fmt.Sprintf("%s needs the %s module: %s", what, module, buildgen.NotInThisBuild(module))}
}

// Config is the configuration of the repository c serves, for a module. A module also gets Refuse, Persist,
// StoreCode, UnlockKeys, PersistStrict and (*AskFilter).Active.
func (c *Cockpit) Config(ctx context.Context) (*config.Config, error) {
	cfg, err := config.Load(ctx, c.dir())
	if err != nil {
		return nil, Refuse("binding", "SPEC §5", "%v", err)
	}
	return cfg, nil
}
