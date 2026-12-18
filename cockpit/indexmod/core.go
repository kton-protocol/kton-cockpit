// Package indexmod is the index module (ADR-012, PRINCIPLES.md principle 6): the Oxigraph index and
// everything that needs it, SPARQL over the registries' projection, loaded graphs, reproducible
// query runs. The core never imports it; a binary that wants it imports this package (cockpit/defaults
// does), and its init registers it with the core.
package indexmod

import (
	"context"
	"time"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/module"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/index/oxigraph"
)

var ( // what the core gives a module
	refuse      = cockpit.Refuse
	persist     = cockpit.Persist
	afterStored = cockpit.AfterStored
	storeCode   = cockpit.StoreCode
	unlockKeys  = cockpit.UnlockKeys
)

func init() {
	cockpit.RegisterIndex(ix{})
	module.Register(module.Module{
		Name: "index",
		Commands: []module.Command{
			{Name: "status", Usage: "[--json]   is the daemon running, from which image, with how many registries", Run: indexWord("status"), Answer: asAnswer(indexStatus)},
			{Name: "registries", Usage: "[--json]   which registries it holds, how current, and which repositories read them", Run: indexWord("registries"), Answer: asAnswer(indexRegistries)},
			{Name: "sweep", Usage: "[--older <duration>]   forget the registries no view reads any more", Run: indexWord("sweep")},
			{Name: "flush", Usage: "flush the write-ahead log once the index is idle (nothing asked for a minute, no build); a build starts it itself", Run: indexWord("flush")},
			{Name: "start", Usage: "start it now rather than at the first query", Run: indexWord("start")},
			{Name: "stop", Usage: "stop it; its store stays", Run: indexWord("stop")},
			{Name: "ls", Usage: "[--json]   every index container on the engine's host: its directory, last use, and whether it is a leftover", Run: indexWord("ls")},
			{Name: "prune", Usage: "[--idle <duration>] [--dry-run]   remove the leftover index containers (and, with --idle, daemons unused that long); never a directory", Run: indexWord("prune")},
			{Name: "install", Usage: "[--from FILE] [--json]   place the pinned Oxigraph binary in this machine's cache: FILE, else this cockpit's release asset, else upstream's, each checked against the compiled-in sha256", Run: indexWord("install")},
			{Name: "rebuild", Usage: "empty it; every registry is read again at the next query that reads it", Run: indexWord("rebuild")},
			{Name: "load", Usage: "<file|sha256>... [--as TYPE] [--label NAME] [--json] | --list [--json] | --drop <sha256>   a file's RDF into the index as a graph named by its hash (ADR-017)", Run: runLoad},
			{Name: "reproduce", Usage: "<query run id> [--timeout SECONDS] [--sign-anyway] [--json]   a query run evaluated again over its pinned dataset (ADR-020)", Run: runReproduce},
		},
		OneShot: true,
		Notes:   notes,
		Config:  moduleConfig,
	})
}

// ix is the module as the core's port.
type ix struct{}

// View brings the view up to date (build), or reads it as it stands without starting the daemon, so a
// connection's initialize stays quick (kton-review R1 on #261). A view that could not be read gives the
// slot and no state: the event then says only that something changed.
func (ix) View(ctx context.Context, cfg *config.Config, build bool) (string, cockpit.ViewState, error) {
	if cfg.Raw.Index.Kind != "oxigraph" {
		return "", nil, nil
	}
	var d *oxigraph.Daemon
	var err error
	if build {
		d, err = oxigraph.Ensure(ctx, cfg)
	} else if d = oxigraph.Up(ctx, cfg); d == nil {
		return "", nil, nil
	}
	if err != nil {
		return "", nil, err
	}
	keys, err := binaries.TrustKeys(cfg, "")
	if err != nil {
		return "", nil, err
	}
	var slot string
	if build {
		a, err := oxigraph.Free(ctx, d, cfg, keys, "ASK { }", oxigraph.DatasetClaims, time.Minute)
		if err != nil {
			return "", nil, err
		}
		slot = a.Slot
	} else if slot, err = oxigraph.SlotFor(ctx, cfg, keys); err != nil {
		return "", nil, nil
	}
	st, err := d.ReadViewState(ctx, slot)
	if err != nil || (!build && st.Graphs == nil) {
		return slot, nil, nil
	}
	return slot, view{st}, nil
}

// view is an oxigraph view's state as the core compares it.
type view struct{ oxigraph.ViewState }

func (v view) Key() string { return v.ViewState.Key }

func (v view) Since(prev cockpit.ViewState) cockpit.ViewChanges {
	old := oxigraph.ViewState{}
	if p, ok := prev.(view); ok {
		old = p.ViewState
	}
	return cockpit.ViewChanges(v.Diff(old))
}
