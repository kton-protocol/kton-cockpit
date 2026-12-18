package indexmod

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"kton.dev/plankton/core"

	"github.com/kton-protocol/kton-cockpit/cockpit"

	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/index"
	"github.com/kton-protocol/kton-cockpit/internal/index/oxibin"
	"github.com/kton-protocol/kton-cockpit/internal/index/oxigraph"
	"github.com/kton-protocol/kton-cockpit/internal/trace"
)

// runSparql evaluates a free query where a vocabulary query is evaluated (query.go): on the index
// daemon when index.kind is oxigraph, otherwise in a container for this query alone. Both read the
// same dataset, so the rows do not depend on where it ran.
//
// graphs narrow it as a query run's (ADR-020 section 1): scopes by name or seed, loaded files by hash; the
// steps and the unscoped claims stay in. The answer names what it was narrowed to (SPEC §9.9).
func runSparql(ctx context.Context, cfg *config.Config, q, dataset string, graphs []string, timeout time.Duration) (*answer, error) {
	// index.url is a daemon for index.kind oxigraph only; under another kind it is no engine (SPEC §9.9). Under
	// index.kind oxigraph with neither, the daemon runs as a process from the pinned binary (`cockpit index install`).
	if cfg.Raw.Query.Image == "" && cfg.Raw.Index.Kind != "oxigraph" {
		if cfg.Raw.Index.URL != "" {
			return nil, refuse("query.not-configured", "SPEC §9.9", "no SPARQL engine configured: index.url is used only with "+
				"index.kind \"oxigraph\" (it is %q), and there is no query.image", cfg.Raw.Index.KindOrDefault())
		}
		return nil, refuse("query.not-configured", "SPEC §9.9", "no SPARQL engine configured: index.kind \"oxigraph\" (the daemon, "+
			"from the pinned binary after `cockpit index install`, or from query.image), or query.image in cockpit.config.json")
	}
	form, err := index.CheckFreeQuery(q)
	if err != nil {
		return nil, refuse("query.refused", "SPEC §9.9", "%v", err)
	}
	var narrow *oxigraph.Narrow
	var narrowedTo []string
	if len(graphs) > 0 {
		var list []loadEntry
		if cfg.Raw.Index.Derived.Enabled {
			l, err := loadedEntries(ctx, cfg)
			if err != nil {
				return nil, refuse("io", "", "%v", err)
			}
			list = entriesOf(l)
		}
		scopes, loads, err := narrowTo(cfg, graphs, list)
		if err != nil {
			return nil, err
		}
		narrow = &oxigraph.Narrow{Configured: map[string]bool{}}
		for s := range scopes {
			narrow.Scopes = append(narrow.Scopes, strings.TrimPrefix(s, "sha256:"))
			narrowedTo = append(narrowedTo, s)
		}
		for h := range loads {
			narrow.Loaded = append(narrow.Loaded, h)
			narrowedTo = append(narrowedTo, h)
		}
		for _, id := range cfg.Raw.Claims.Scopes {
			if h, ok := core.NormalizeContentHash(id); ok {
				narrow.Configured[strings.TrimPrefix(h, "sha256:")] = true
			}
		}
		sort.Strings(narrow.Scopes)
		sort.Strings(narrow.Loaded)
		sort.Strings(narrowedTo)
	}
	keys, err := binaries.TrustKeys(cfg, "")
	if err != nil {
		return nil, refuse("trust", "", "%v", err)
	}
	tr := trace.From(ctx)
	tr.Mark("check the query, the trusted keys")
	via := "a container for this query"
	if cfg.Raw.Index.Kind == "oxigraph" {
		d, err := oxigraph.Ensure(ctx, cfg)
		tr.Mark("open the index (daemon)")
		if err == nil {
			missing := 0
			if cfg.Raw.Index.Derived.Enabled {
				if missing, err = reloadMissing(ctx, cfg, d); err != nil {
					return nil, refuse("index", "SPEC §12.6", "loading again what this checkout loaded: %v", err)
				}
				tr.Mark("load again what this checkout loaded")
			}
			a, err := oxigraph.FreeIn(ctx, d, cfg, keys, q, dataset, timeout, narrow)
			if err != nil {
				return nil, freeRefusal(err)
			}
			kept := "read into it for this query"
			if a.Kept {
				kept = "current"
			}
			ans := answerOf(form, &a.Results, fmt.Sprintf("index oxigraph, %d registries (%s)", a.Registries, kept))
			ans.LoadedGraphs, ans.LoadMissing = a.Loaded, missing
			ans.setGraphs(a.Graphs)
			ans.Graphs = narrowedTo
			if len(a.Refused) > 0 {
				ans.index = &binaries.Answered{Kind: "oxigraph", Kept: a.Kept, Refused: a.Refused}
			}
			return ans, nil
		}
		if cfg.Raw.Query.Image == "" {
			if !oxibin.Present() && cfg.Raw.Index.URL == "" {
				// The process daemon has no binary to run: not configured on this machine yet (SPEC §12.4).
				return nil, refuse("query.not-configured", "SPEC §12.4", "%v", err)
			}
			return nil, refuse("query.failed", "", "%v", err)
		}
		via += "; not the index: " + err.Error()
	}
	if narrow != nil {
		// In a container, narrowed as a query run is (ADR-020 section 1): over the union of the claims of the scopes
		// named and the unscoped ones, with the loaded files named; not recorded.
		_, _, pinned, err := pinDataset(ctx, cfg, dataset, nil, graphs)
		var ref *cockpit.Refusal
		if errors.As(err, &ref) {
			return nil, err
		}
		if err != nil {
			return nil, refuse("io", "SPEC §9.9", "reading what the query reads: %v", err)
		}
		res, cgs, err := evaluateOver(ctx, cfg, q, keys, pinned, cfg.Raw.Query.Image, dataset, timeout)
		tr.Mark("query (a container, narrowed)")
		if err != nil {
			return nil, err
		}
		ans := answerOf(form, res, via)
		ans.setGraphs(cgs)
		ans.Graphs, ans.LoadedGraphs = narrowedTo, len(pinned.loaded)
		return ans, nil
	}
	body, cgs, err := inContainer(ctx, cfg, keys, nil, nil, []byte(q), "json", dataset, timeout)
	tr.Mark("query (a container)")
	if err != nil {
		// Both ways failed: say why the index was not used too, or only the second failure is seen
		// (userinterface, 21.11.: a container error hid that the index could not be started).
		var ref *cockpit.Refusal
		if strings.Contains(via, "not the index") && errors.As(err, &ref) {
			ref.Reason += " (" + strings.TrimPrefix(via, "a container for this query; ") + ")"
		}
		return nil, err
	}
	res, err := oxigraph.ParseResults([]byte(body))
	if err != nil {
		return nil, refuse("query.failed", "", "%v", err)
	}
	ans := answerOf(form, res, via)
	ans.setGraphs(cgs)
	return ans, nil
}

func answerOf(form string, r *oxigraph.Results, via string) *answer {
	return &answer{SparqlAnswer: cockpit.SparqlAnswer{Form: form, Vars: r.Vars, Rows: r.Rows, Boolean: r.Boolean, Via: via}, terms: r.Terms}
}

// freeRefusal is the refusal of a free query the index did not answer: query.timeout when the engine took longer
// than the timeout, index.busy when the index was restarting or flushing, or every query slot of its daemon was
// held, that long before the query could be sent, or when `cockpit index rebuild` emptied the store under the query
// (SPEC §9.9, SPEC §12.4), argument for a seed to narrow to that the view does not hold.
func freeRefusal(err error) error {
	code := "query.failed"
	switch {
	case errors.Is(err, oxigraph.ErrTimeout):
		code = "query.timeout"
	case errors.Is(err, oxigraph.ErrBusy), errors.Is(err, oxigraph.ErrRebuilt):
		code = "index.busy"
	case errors.Is(err, oxigraph.ErrNotInView):
		code = "argument"
	}
	return refuse(code, "SPEC §9.9", "%v", err)
}
