package cockpit

import (
	"context"
	"fmt"
	"sync"

	"github.com/kton-protocol/kton-cockpit/cockpit/backend"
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
	// ScopeGraph is the graph that holds a scope's claims in the view slot names.
	ScopeGraph(slot, seed string) string
}

// ViewState is a view as it stood; Since names what changed from prev (nil: everything).
type ViewState interface {
	Key() string
	Since(prev ViewState) ViewChanges
}

// ViewChanges: the graphs that changed or came, those that went, or All when the views cannot be compared.
type ViewChanges struct {
	Graphs, Removed []string
	All             bool
}

// port is where one module makes itself known to the core, from its init; a second one panics.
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

// moduleDirs name the package and the ADR clause of the modules a binary may leave out.
var moduleDirs = map[string][2]string{"index": {"indexmod", "ADR-012"}, "packages": {"workflowmod", "ADR-015"}}

// ModuleAbsent refuses what needs a module (index, packages) in a binary that does not link it.
func ModuleAbsent(module, what string) error {
	d := moduleDirs[module]
	return &Refusal{Code: "module.absent", Clause: d[1], Reason: fmt.Sprintf("%s needs the %s module, which this binary does not link: import github.com/kton-protocol/kton-cockpit/cockpit/defaults (or cockpit/%s) in the binary that embeds the cockpit", what, module, d[0])}
}

// What the core gives a module: the configuration of the repository c serves, the refusal every module
// uses, the backend's persist, the store's refusal code, and whether a filter narrows anything.
func (c *Cockpit) Config(ctx context.Context) (*config.Config, error) {
	cfg, err := config.Load(ctx, c.dir())
	if err != nil {
		return nil, refuse("binding", "SPEC §5", "%v", err)
	}
	return cfg, nil
}

func Persist(ctx context.Context, cfg *config.Config, paths []string, message string) (backend.Revision, error) {
	return persist(ctx, cfg, paths, message)
}

func StoreCode(err error) string { return storeCode(err) }

func (f *AskFilter) Active() bool { return f.active() }
