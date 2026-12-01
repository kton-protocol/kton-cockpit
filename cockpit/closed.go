package cockpit

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/kton-protocol/kton-cockpit/internal/closed"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/index"
	"github.com/kton-protocol/kton-cockpit/internal/index/oxigraph"
)

// closed.go is where the verbs meet ADR-023's closed scopes: what a view leaves out is never left out
// silently (D4), so a query that names a closed scope is refused, an answer over a view that left scopes
// out says which, and a claim is never said into one. Whether a scope is closed is internal/closed's
// judgment; none of it is decided here.

// loadingClosed says how a closed scope is loaded. Loading is a later step of ADR-023 (index.withClosed
// and --with-closed), so until it ships the way back is to reopen the scope.
const loadingClosed = "A closed scope is not loaded (ADR-023). Loading one for a query, with --with-closed or index.withClosed, is coming and is not in this release; `cockpit scope reopen` loads it for everyone"

// refuseClosed is the refusal for naming closed scopes.
func refuseClosed(what string, scopes ...closed.Scope) error {
	var names []string
	for _, c := range scopes {
		n := c.Seed
		if c.Label != "" {
			n = fmt.Sprintf("%s (%s)", c.Label, c.Seed)
		}
		names = append(names, n)
	}
	return refuse("scope.closed", "ADR-023 D4", "%s names a closed scope: %s. %s", what, strings.Join(names, ", "), loadingClosed)
}

// refuseNamedClosed refuses a read that names a closed scope by its seed id, by a name this repository
// configures or by its label: a scope filter, an `ask scope`, or a ref that is the scope itself. What it
// would answer from a view that leaves the scope out would read as "that scope says nothing".
func refuseNamedClosed(ctx context.Context, cfg *config.Config, r index.Reader, in AskRequest) error {
	if !closed.Possible(cfg) {
		return nil
	}
	var refs []string
	refs = append(refs, in.Ref)
	refs = append(refs, in.Refs...)
	if in.Filter != nil {
		refs = append(refs, in.Filter.Scope)
	}
	named := false
	for _, ref := range refs {
		named = named || strings.TrimSpace(ref) != ""
	}
	if !named {
		return nil
	}
	set, err := closed.Compute(ctx, cfg, r)
	if err != nil {
		return refuse("kernel", "ADR-023", "deciding which scopes are closed: %v", err)
	}
	var hit []closed.Scope
	seen := map[string]bool{}
	for _, ref := range refs {
		if c := set.Find(cfg, ref); c != nil && !seen[c.Seed] {
			seen[c.Seed] = true
			hit = append(hit, *c)
		}
	}
	if len(hit) > 0 {
		return refuseClosed("this query", hit...)
	}
	return nil
}

// refuseSayIntoClosed refuses a claim into a closed scope, before anything is signed: a record chained
// into a closed scope after its close voids the close, which would load the scope again for every reader
// because of one claim.
//
// It is a convenience against doing that by accident, so it costs nothing: it asks the index, when one is
// running (never starting it), whether the scope has a stub in this repository's view, and does nothing when
// no index answers. It never opens the registries' union. A say into a closed scope that gets through (no
// index, or a stub somebody deleted) voids the close in the open, and says's head still comes from the
// kernel alone.
func refuseSayIntoClosed(ctx context.Context, cfg *config.Config, scopeID string) error {
	if scopeID == "" || !closed.Possible(cfg) {
		return nil
	}
	d := oxigraph.Up(ctx, cfg)
	if d == nil {
		return nil
	}
	keys, err := trustedKeys(cfg)
	if err != nil {
		return nil
	}
	if isClosed, err := oxigraph.ClosedInView(ctx, d, cfg, keys, scopeID); err != nil || !isClosed {
		return nil
	}
	return refuse("scope.closed", "ADR-023 D4", "scope %s is closed: a claim chained into it now would void its close. Reopen it first with `cockpit scope reopen`", scopeID)
}

// leftOutKey carries the scopes a read already decided to leave out, so the container projection and the
// answer's own `closed` list come from one judgment.
type leftOutKey struct{}

type leftOut struct{ scopes []oxigraph.ClosedScope }

// closedFor are the scopes a read of cfg's registries leaves out: the effective closed ones, decided once
// per call chain and kept on the context.
func closedFor(ctx context.Context, cfg *config.Config) ([]oxigraph.ClosedScope, error) {
	if l, ok := ctx.Value(leftOutKey{}).(*leftOut); ok {
		return l.scopes, nil
	}
	if !closed.Possible(cfg) {
		return nil, nil
	}
	set, err := closed.Compute(ctx, cfg, index.Open(cfg))
	if err != nil {
		return nil, refuse("kernel", "ADR-023", "deciding which scopes are closed: %v", err)
	}
	return oxigraph.LeftOut(set), nil
}

// withLeftOut is ctx with the scopes decided on it.
func withLeftOut(ctx context.Context, scopes []oxigraph.ClosedScope) context.Context {
	return context.WithValue(ctx, leftOutKey{}, &leftOut{scopes})
}

// graphVariable matches GRAPH followed by a variable: the form that reads every scope's claim graph.
var graphVariable = regexp.MustCompile(`(?i)\bGRAPH\s+[?$][A-Za-z_][A-Za-z0-9_]*`)

// readsEveryScopeGraph says whether q reads claim graphs through a variable (GRAPH ?g), which reaches
// every scope graph there is. Comments and strings are not queries, so they are blanked first.
func readsEveryScopeGraph(q string) bool {
	var b strings.Builder
	for i := 0; i < len(q); {
		switch c := q[i]; {
		case c == '#':
			for i < len(q) && q[i] != '\n' && q[i] != '\r' {
				i++
			}
		case c == '"' || c == '\'':
			i = skipString(q, i)
			b.WriteString(` "" `)
		case c == '<':
			if m := iriRef.FindString(q[i:]); m != "" {
				i += len(m)
				b.WriteString(" <> ")
			} else {
				b.WriteByte(c)
				i++
			}
		default:
			b.WriteByte(c)
			i++
		}
	}
	return graphVariable.MatchString(b.String())
}

// closedRefs names the scopes an answer was computed without, or nil for none.
func closedRefs(scopes []oxigraph.ClosedScope) []oxigraph.ClosedRef {
	if len(scopes) == 0 {
		return nil
	}
	return oxigraph.Refs(scopes)
}

// ClosedLine is the one line of text an answer over a view that left scopes out carries.
func ClosedLine(refs []oxigraph.ClosedRef) string {
	if len(refs) == 0 {
		return ""
	}
	var names []string
	for _, r := range refs {
		n := r.Seed
		if r.Label != "" {
			n = r.Label + " (" + r.Seed + ")"
		}
		names = append(names, n)
	}
	return fmt.Sprintf("left out: %d closed scope(s), not loaded: %s", len(refs), strings.Join(names, ", "))
}

// closedScopesOf are the scopes of cs as the refusal names them.
func closedScopesOf(cs []oxigraph.ClosedScope) []closed.Scope {
	out := make([]closed.Scope, len(cs))
	for i, c := range cs {
		out[i] = closed.Scope{Seed: c.Seed, Label: c.Label}
	}
	return out
}
