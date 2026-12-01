//go:build docker

package oxigraph_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/source"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/index/oxigraph"
	"github.com/kton-protocol/kton-cockpit/internal/testrepo"
)

// ADR-023: a scope closed by a signed claim is left out of the index's view, kept as a stub, and loaded
// again when the close is reopened or voided. The judgment of a close is internal/closed's (tested
// there); these hold what the view does with it.

type closedView struct {
	r             *testrepo.Repo
	cfg           *config.Config
	d             *oxigraph.Daemon
	parent, child string
}

func newClosedView(t *testing.T) *closedView {
	t.Helper()
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	r := testrepo.New(t)
	parent, child := r.ClosableScopes(t)
	raw := r.Config(t).Raw
	raw.Claims.Scopes["open"] = r.SeedScope(t, "open")
	raw.Query.Image = image
	raw.Index.Kind = "oxigraph"
	r.WriteConfig(t, raw)
	r.Use(t)
	cfg := r.Config(t)
	d, err := oxigraph.Ensure(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { oxigraph.Stop(context.Background(), cfg) })
	v := &closedView{r: r, cfg: cfg, d: d, parent: parent, child: child}
	for i := 0; i < 3; i++ {
		v.say(t, "dryrun", fmt.Sprint("d", i))
	}
	for i := 0; i < 2; i++ {
		v.say(t, "open", fmt.Sprint("o", i))
	}
	return v
}

func (v *closedView) say(t *testing.T, scope, step string) {
	t.Helper()
	if _, err := cockpit.New(cockpit.Start{}).Say(context.Background(), cockpit.SayRequest{Subject: "urn:example:x", Template: "working-on", Scope: scope,
		Fields: map[string]string{"step": step, "by-session": testrepo.SessionID}}); err != nil {
		t.Fatalf("say into %s: %v", scope, err)
	}
}

func (v *closedView) ask(t *testing.T, dataset, q string) *oxigraph.FreeAnswer {
	t.Helper()
	a, err := oxigraph.Free(context.Background(), v.d, v.cfg, keys(t, v.cfg), q, dataset, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func (v *closedView) count(t *testing.T, dataset, q string) string {
	t.Helper()
	return v.ask(t, dataset, q).Rows[0]["n"]
}

const (
	workingOn   = `SELECT (COUNT(DISTINCT ?c) AS ?n) WHERE { ?c <https://kton.dev/v/predicate> <https://kton.dev/v/working-on> }`
	nanopubWork = `SELECT (COUNT(DISTINCT ?g) AS ?n) WHERE { GRAPH ?g { <urn:example:x> ?p ?o } }`
)

func inScope(seed string) string {
	return `SELECT (COUNT(DISTINCT ?c) AS ?n) WHERE { ?c a <https://kton.dev/v/Claim> ; <https://kton.dev/v/scope> <https://kton.dev/o/` + strings.TrimPrefix(seed, "sha256:") + `> }`
}

func stub(seed string) string {
	return `SELECT ?closed ?n ?by ?at ?head WHERE { ?g a <https://kton.dev/v/ClaimGraph> ; <https://kton.dev/v/scope> <https://kton.dev/o/` + strings.TrimPrefix(seed, "sha256:") + `> ;
  <https://kton.dev/v/closed> ?closed ; <https://kton.dev/v/claims> ?n ; <https://kton.dev/v/closedBy> ?by ; <https://kton.dev/v/closedAt> ?at ; <https://kton.dev/v/closedHead> ?head }`
}

func TestClosedView_ALeftOutScopeIsAStubAndComesBackWithTheReopen(t *testing.T) {
	v := newClosedView(t)
	if n := v.count(t, oxigraph.DatasetClaims, workingOn); n != "5" {
		t.Fatalf("before the close: want 5 claims, got %s", n)
	}
	head, _, _ := v.r.ScopeHead(t, v.child)
	v.r.ScopeClose(t, "dryrun")

	if n := v.count(t, oxigraph.DatasetClaims, workingOn); n != "2" {
		t.Errorf("after the close: the closed scope's claims are out of the view, want 2 got %s", n)
	}
	if n := v.count(t, oxigraph.DatasetClaims, inScope(v.child)); n != "0" {
		t.Errorf("no node of the closed scope (its seed either): got %s", n)
	}
	if n := v.count(t, oxigraph.DatasetNanopub, nanopubWork); n != "2" {
		t.Errorf("the nanopublication dataset leaves the scope out too: want 2 got %s", n)
	}
	if n := v.count(t, oxigraph.DatasetClaims, `SELECT (COUNT(*) AS ?n) WHERE { ?g <https://kton.dev/v/scope> <https://kton.dev/o/`+strings.TrimPrefix(v.child, "sha256:")+`> . GRAPH ?g { ?s ?p ?o } }`); n != "0" {
		t.Errorf("the closed scope has no claim graph: got %s", n)
	}
	// The open scopes are what they were, and counted.
	if n := v.count(t, oxigraph.DatasetClaims, inScope(raw(t, v.cfg, "open"))); n != "3" { // its seed and two claims
		t.Errorf("the open scope: want its 3 nodes, got %s", n)
	}

	// The stub: the scope is there, closed, with who closed it, when, at which head, and how many claims.
	a := v.ask(t, oxigraph.DatasetClaims, stub(v.child))
	if len(a.Rows) != 1 {
		t.Fatalf("want one stub, got %v", a.Rows)
	}
	row := a.Rows[0]
	if row["closed"] != "true" || row["n"] != "3" || row["head"] != "https://kton.dev/o/"+strings.TrimPrefix(head, "sha256:") ||
		!strings.HasPrefix(row["by"], "https://kton.dev/agent/") || row["at"] == "" {
		t.Errorf("the stub says %v", row)
	}
	if len(a.Closed) != 1 || a.Closed[0].Seed != v.child || a.Closed[0].Label != "dryrun" {
		t.Errorf("the answer must say which scopes it left out: %+v", a.Closed)
	}
	for _, g := range a.Graphs {
		if g.Seed == "https://kton.dev/o/"+strings.TrimPrefix(v.child, "sha256:") {
			t.Errorf("a stub is not a claim graph the query read: %+v", g)
		}
	}

	// A reopen brings every claim back and takes the stub away; the latest of close and reopen decides.
	v.r.ScopeReopen(t, "dryrun")
	if n := v.count(t, oxigraph.DatasetClaims, workingOn); n != "5" {
		t.Errorf("after the reopen: want 5 claims, got %s", n)
	}
	if n := len(v.ask(t, oxigraph.DatasetClaims, stub(v.child)).Rows); n != 0 {
		t.Errorf("a reopened scope has no stub, got %d", n)
	}
	if a := v.ask(t, oxigraph.DatasetClaims, workingOn); len(a.Closed) != 0 {
		t.Errorf("nothing is left out now: %+v", a.Closed)
	}
	v.r.ScopeClose(t, "dryrun")
	if n := v.count(t, oxigraph.DatasetClaims, workingOn); n != "2" {
		t.Errorf("closed again: want 2 claims, got %s", n)
	}
}

// What is said in another scope later is patched into the view, and never brings a closed scope's claims
// in with it.
func TestClosedView_APatchNeverTakesAClosedScopeIn(t *testing.T) {
	v := newClosedView(t)
	v.r.ScopeClose(t, "dryrun")
	if n := v.count(t, oxigraph.DatasetClaims, workingOn); n != "2" {
		t.Fatalf("want 2 claims, got %s", n)
	}
	full0, patch0 := oxigraph.Builds()
	v.say(t, "open", "o2")
	if n := v.count(t, oxigraph.DatasetClaims, workingOn); n != "3" {
		t.Errorf("one claim in the open scope: want 3, got %s", n)
	}
	if full, patch := oxigraph.Builds(); patch != patch0+1 || full != full0 {
		t.Errorf("a claim in an open scope patches a view that has closed scopes: %d full %d patch builds (fell back: %q)", full-full0, patch-patch0, oxigraph.LastFallback())
	}
	if n := v.count(t, oxigraph.DatasetClaims, inScope(v.child)); n != "0" {
		t.Errorf("the patch took a closed scope's node in: %s", n)
	}
	if n := len(v.ask(t, oxigraph.DatasetClaims, stub(v.child)).Rows); n != 1 {
		t.Errorf("the stub went with the patch: %d", n)
	}
}

// What a close costs the readers it exists for (ADR-023, SPEED): a rebuild of a view with a valid close
// decides the closed set from the store and opens no union, and a say checks the view's stubs and opens
// none either, beyond what a say opens without any close.
func TestClosedView_ARebuildAndASayOpenNoUnionBecauseOfAClose(t *testing.T) {
	v := newClosedView(t)
	// What a say opens by itself, with nothing closed.
	u0 := binaries.UnionOpens()
	v.say(t, "open", "baseline")
	perSay := binaries.UnionOpens() - u0
	v.count(t, oxigraph.DatasetClaims, workingOn)

	v.r.ScopeClose(t, "dryrun")
	u1 := binaries.UnionOpens()
	if n := v.count(t, oxigraph.DatasetClaims, workingOn); n != "3" {
		t.Fatalf("want the open scope's 3 claims, got %s", n)
	}
	if got := binaries.UnionOpens() - u1; got != 0 {
		t.Errorf("a rebuild of a view with a valid close opened %d union(s); it must read the closed set from the store", got)
	}
	u2 := binaries.UnionOpens()
	v.say(t, "open", "after-the-close")
	if got := binaries.UnionOpens() - u2; got > perSay {
		t.Errorf("a say opened %d union(s) with a close in place, %d without: the closed check must not open one", got, perSay)
	}
	u3 := binaries.UnionOpens()
	if n := v.count(t, oxigraph.DatasetClaims, workingOn); n != "4" {
		t.Fatalf("after the say: want 4 claims, got %s", n)
	}
	if got := binaries.UnionOpens() - u3; got != 0 {
		t.Errorf("the next read after a say opened %d union(s)", got)
	}
	// And the say into the closed scope is still refused, from the view's stub.
	_, err := cockpit.New(cockpit.Start{}).Say(context.Background(), cockpit.SayRequest{Subject: "urn:example:x", Template: "working-on", Scope: "dryrun",
		Fields: map[string]string{"step": "late", "by-session": testrepo.SessionID}})
	var ref *cockpit.Refusal
	if !errors.As(err, &ref) || ref.Code != "scope.closed" {
		t.Errorf("a say into the closed scope: want scope.closed, got %v", err)
	}
}

// A closed scope's records reaching a registry the view reads is no delta a patch may take: the view is
// built whole, which leaves the scope out as before.
func TestClosedView_AClosedScopesRecordsInAnotherRegistryAreNeverPatchedIn(t *testing.T) {
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	r := testrepo.New(t)
	peer := testrepo.New(t)
	parent, child := r.ClosableScopes(t)
	_ = parent
	raw := r.Config(t).Raw
	raw.Query.Image = image
	raw.Index.Kind = "oxigraph"
	b, _ := json.Marshal(map[string]string{"name": "peer", "kind": "dir", "path": peer.Root})
	var spec source.Spec
	if err := json.Unmarshal(b, &spec); err != nil {
		t.Fatal(err)
	}
	raw.Federation.Sources = []source.Spec{spec}
	r.WriteConfig(t, raw)
	r.Use(t)
	cfg := r.Config(t)
	d, err := oxigraph.Ensure(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { oxigraph.Stop(context.Background(), cfg) })
	v := &closedView{r: r, cfg: cfg, d: d, parent: parent, child: child}
	for i := 0; i < 3; i++ {
		v.say(t, "dryrun", fmt.Sprint("d", i))
	}
	r.ScopeClose(t, "dryrun")
	if n := v.count(t, oxigraph.DatasetClaims, workingOn); n != "0" {
		t.Fatalf("closed: want no claims, got %s", n)
	}

	// The peer comes to hold the scope as it was closed: the same records, in a second registry.
	file := strings.TrimPrefix(child, "sha256:") + ".nekton.jsonl"
	scopes := filepath.Join(r.Root, config.Dir, "nekton", "objects", "scope")
	into := filepath.Join(peer.Root, config.Dir, "nekton", "objects", "scope")
	if err := os.MkdirAll(into, 0o755); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(scopes, file))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(into, file), data, 0o644); err != nil {
		t.Fatal(err)
	}
	full0, patch0 := oxigraph.Builds()
	if n := v.count(t, oxigraph.DatasetClaims, workingOn); n != "0" {
		t.Errorf("a second registry holding the closed scope brings nothing in: got %s claims", n)
	}
	if full, patch := oxigraph.Builds(); patch != patch0 || full != full0+1 {
		t.Errorf("records of a closed scope are never a patch: %d full and %d patch builds", full-full0, patch-patch0)
	}
	if n := len(v.ask(t, oxigraph.DatasetClaims, stub(child)).Rows); n != 1 {
		t.Errorf("the stub stays: %d", n)
	}
}

// A record that arrives after the close voids it: the scope is in the view again, claims and all.
func TestClosedView_AVoidCloseLoadsTheScopeAgain(t *testing.T) {
	v := newClosedView(t)
	v.r.ScopeClose(t, "dryrun")
	if n := v.count(t, oxigraph.DatasetClaims, workingOn); n != "2" {
		t.Fatalf("closed: want 2 claims, got %s", n)
	}
	head, _, _ := v.r.ScopeHead(t, v.child)
	v.r.ChainClaimDirectly(t, "urn:example:x", v.child, head, "late")
	if n := v.count(t, oxigraph.DatasetClaims, workingOn); n != "6" {
		t.Errorf("a record after the close voids it: want all 6 claims, got %s", n)
	}
	if n := len(v.ask(t, oxigraph.DatasetClaims, stub(v.child)).Rows); n != 0 {
		t.Errorf("a void close leaves no stub, got %d", n)
	}
}

// A close by a key that is neither in the close tier nor the lead changes nothing in the view.
func TestClosedView_ACloseByAnotherKeyHasNoEffect(t *testing.T) {
	v := newClosedView(t)
	other := v.r.NewKey(t, "other")
	v.r.TrustKey(t, "self", "other")
	head, _, _ := v.r.ScopeHead(t, v.child)
	parentHead, _, _ := v.r.ScopeHead(t, v.parent)
	if _, err := binaries.New(v.cfg).CloseScope(context.Background(), v.child, head, v.parent, parentHead, other); err != nil {
		t.Fatal(err)
	}
	if n := v.count(t, oxigraph.DatasetClaims, workingOn); n != "5" {
		t.Errorf("a close nobody may make leaves the scope in: want 5 claims, got %s", n)
	}
	if n := len(v.ask(t, oxigraph.DatasetClaims, stub(v.child)).Rows); n != 0 {
		t.Errorf("and no stub, got %d", n)
	}
}

// A query that names the closed scope's claim graph is refused, not answered from what is left.
func TestClosedView_AQueryNamingAClosedGraphIsRefused(t *testing.T) {
	v := newClosedView(t)
	slot, err := oxigraph.SlotFor(context.Background(), v.cfg, keys(t, v.cfg))
	if err != nil {
		t.Fatal(err)
	}
	q := `SELECT (COUNT(*) AS ?n) WHERE { GRAPH <` + oxigraph.ScopeGraph(slot, "https://kton.dev/o/"+strings.TrimPrefix(v.child, "sha256:")) + `> { ?s ?p ?o } }`
	if n := v.count(t, oxigraph.DatasetClaims, q); n == "0" {
		t.Fatalf("an open scope's graph answers: %s", n)
	}
	v.r.ScopeClose(t, "dryrun")
	_, err = oxigraph.Free(context.Background(), v.d, v.cfg, keys(t, v.cfg), q, oxigraph.DatasetClaims, time.Minute)
	var ce *oxigraph.ClosedError
	if !errors.As(err, &ce) || len(ce.Scopes) != 1 || ce.Scopes[0].Seed != v.child {
		t.Fatalf("want the closed scope named in a ClosedError, got %v", err)
	}
}

// raw is the seed the configuration names.
func raw(t *testing.T, cfg *config.Config, name string) string {
	t.Helper()
	id, _, ok := cfg.ScopeID(name)
	if !ok {
		t.Fatalf("no scope %s", name)
	}
	return id
}
