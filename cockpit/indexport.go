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

// ViewChanges is the graphs that changed or came, the graphs that went, or All when the two views
// cannot be compared graph by graph.
type ViewChanges struct {
	Graphs, Removed []string
	All             bool
}

var (
	indexMu   sync.Mutex
	linkedIdx Index
)

// RegisterIndex is how the index module makes itself known, from its init; a second one panics.
func RegisterIndex(ix Index) {
	indexMu.Lock()
	defer indexMu.Unlock()
	if linkedIdx != nil {
		panic("cockpit: a second index module was registered")
	}
	linkedIdx = ix
}

// linkedIndex is the index module this binary links, or the module.absent refusal naming what asked.
func linkedIndex(what string) (Index, error) {
	indexMu.Lock()
	defer indexMu.Unlock()
	if linkedIdx == nil {
		return nil, ModuleAbsent(what)
	}
	return linkedIdx, nil
}

// ModuleAbsent refuses what needs the index module in a binary that does not link it.
func ModuleAbsent(what string) error {
	return &Refusal{Code: "module.absent", Clause: "ADR-012", Reason: fmt.Sprintf("%s needs the index module, which this binary does not link: import github.com/kton-protocol/kton-cockpit/cockpit/defaults (or cockpit/indexmod) in the binary that embeds the cockpit", what)}
}

// What the core gives a module: the configuration of the repository c serves (refused as a binding
// when unreadable), the refusal every module uses, the backend's persist, the store's refusal code and
// whether a filter narrows anything.
func (c *Cockpit) Config(ctx context.Context) (*config.Config, error) {
	cfg, err := config.Load(ctx, c.dir())
	if err != nil {
		return nil, refuse("binding", "SPEC §5", "%v", err)
	}
	return cfg, nil
}

func Refuse(code, clause, format string, args ...any) error {
	return refuse(code, clause, format, args...)
}

func Persist(ctx context.Context, cfg *config.Config, paths []string, message string) (backend.Revision, error) {
	return persist(ctx, cfg, paths, message)
}

func StoreCode(err error) string { return storeCode(err) }

func (f *AskFilter) Active() bool { return f.active() }
