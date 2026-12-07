//go:build docker

package oxigraph_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/gitmick/ktonpkg/scope"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	_ "github.com/kton-protocol/kton-cockpit/cockpit/indexmod"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/cockpit/workflowmod"
	"github.com/kton-protocol/kton-cockpit/internal/index/oxigraph"
	"github.com/kton-protocol/kton-cockpit/internal/packages"
)

// The packages whose queries are run: the one this repository ships with queries of its own, the workbench's
// architecture views (extension/packages/workbench-architecture, which an operator installs to serve them to
// agents), and a fixture of this test's. The shipped queries read claim nodes only, none of what a side graph
// holds; the fixture's read the scopes the seeds name, which is held there, so a side triple counted twice shows.
var layoutPackages = []struct{ name, queries string }{
	{"workbench-architecture", "../../../extension/packages/workbench-architecture/queries"},
	{"scope-names", "testdata/scope-names/queries"},
}

func TestSparql_EveryPackageQueryGivesTheSameRowsInEveryLayout(t *testing.T) {
	ctx := context.Background()
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	var srcs []string
	for _, p := range layoutPackages {
		src, err := filepath.Abs(p.queries)
		if err != nil {
			t.Fatal(err)
		}
		srcs = append(srcs, src)
	}
	r := testrepo.New(t)
	s1 := r.SeedScope(t, "same")
	s2 := r.SeedScopeUnder(t, "same", s1)
	raw := testrepo.DefaultConfig()
	raw.Claims.AllowedTemplates = append(raw.Claims.AllowedTemplates, "describes")
	raw.Claims.Scopes = map[string]string{"same-1": s1, "same-2": s2}
	raw.Query.Image = image
	raw.Index.Kind = "oxigraph"
	r.WriteConfig(t, raw)
	r.Use(t)
	t.Cleanup(func() { oxigraph.Stop(context.Background(), r.Config(t)) })
	c := cockpit.New(cockpit.Start{})
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	for i, p := range layoutPackages {
		dir := filepath.Join(t.TempDir(), p.name)
		if _, _, err := scope.BuildTemplates(dir, p.name, "r5", "", srcs[i], key, scope.Options{}); err != nil {
			t.Fatal(err)
		}
		if _, err := workflowmod.Install(ctx, c, workflowmod.InstallRequest{Path: dir, Allow: true}); err != nil {
			t.Fatal(err)
		}
	}
	for _, x := range []struct{ scope, v string }{{"same-1", "one"}, {"same-2", "two"}, {"", "unscoped"}} {
		if _, err := c.Say(ctx, cockpit.SayRequest{Subject: "urn:example:x", Template: "describes", Scope: x.scope, Fields: map[string]string{"value": x.v}}); err != nil {
			t.Fatal(err)
		}
	}
	cfg := r.Config(t)
	// The allowed packages' named queries, as ask --name finds them.
	voc, err := packages.Allowed(cfg.RepoRoot, cfg.Raw.Claims.AllowedPackages, cfg.Raw.Claims.AllowedModules)
	if err != nil {
		t.Fatal(err)
	}
	names := slices.Sorted(func(yield func(string) bool) {
		for n := range voc.Queries {
			if !yield(n) {
				return
			}
		}
	})
	if len(names) != 9 || len(voc.Refused) > 0 {
		t.Fatalf("the shipped package's seven queries and the fixture's two are allowed: %v, refused %v", names, voc.Refused)
	}

	// Rows as a multiset: each row its terms in the query's variable order, with their type, datatype and language.
	multiset := func(vars []string, terms []map[string]oxigraph.Term) []string {
		var out []string
		for _, row := range terms {
			var cells []string
			for _, v := range vars {
				tm, ok := row[v]
				if !ok {
					cells = append(cells, "-")
					continue
				}
				cells = append(cells, oxigraph.NTerm(tm))
			}
			out = append(out, strings.Join(cells, " "))
		}
		slices.Sort(out)
		return out
	}
	ask := func(name string, graphs []string) []string {
		t.Helper()
		ans, err := c.Ask(ctx, cockpit.AskRequest{Query: "sparql", Name: name, Graphs: graphs, Limit: 10000, Format: cockpit.SparqlFormatStandard})
		if err != nil {
			t.Fatalf("%s %v: %v", name, graphs, err)
		}
		if !strings.HasPrefix(ans.Sparql.Via, "index oxigraph") || ans.Sparql.Truncated {
			t.Fatalf("%s %v: read through the index, whole: %s truncated=%v", name, graphs, ans.Sparql.Via, ans.Sparql.Truncated)
		}
		body, err := json.Marshal(ans.Sparql.Results)
		if err != nil {
			t.Fatal(err)
		}
		res, err := oxigraph.ParseResults(body)
		if err != nil {
			t.Fatal(err)
		}
		return multiset(res.Vars, res.Terms)
	}

	// (1) The whole view, and every scope it holds claims of (the registration scope among them).
	whole := map[string][]string{}
	for _, n := range names {
		whole[n] = ask(n, nil)
		if len(whole[n]) == 0 {
			t.Errorf("%s answers rows in the fixture, or it shows nothing: none", n)
		}
	}
	all, err := c.Ask(ctx, cockpit.AskRequest{Query: "sparql", Sparql: `ASK { ?s ?p ?o }`})
	if err != nil {
		t.Fatal(err)
	}
	var every []string
	for _, cg := range all.Sparql.ClaimGraphs {
		if !cg.Unscoped {
			every = append(every, "sha256:"+strings.TrimPrefix(cg.Seed, "https://kton.dev/o/"))
		}
	}
	if len(every) < 3 {
		t.Fatalf("the view holds the two scopes and the registration scope: %+v", all.Sparql.ClaimGraphs)
	}

	// (2) The claim graphs and their side graphs as the default graph, in place of the union. A side graph holds
	// what its scope's claims assert about something else, and two hold the fixture's shared triple: the default
	// graph is their merge, so they are written into one graph that holds each triple once (an RDF graph is a set).
	d, err := oxigraph.Ensure(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	h, err := d.HoldPrepared(ctx, cfg, keys(t, cfg))
	if err != nil {
		t.Fatal(err)
	}
	defer h.Done(ctx)
	def, graphs := h.Beside()
	if len(graphs) != len(every)+1 {
		t.Fatalf("the held view lists the scope graphs the whole answer read, and the unscoped one: %+v against %v", graphs, every)
	}
	const sides = "urn:test:r5:sides"
	var shared int
	for _, g := range graphs {
		def = append(def, g.Graph)
		qs, err := d.GraphQuads(ctx, oxigraph.SideIRI(g.Graph))
		if err != nil {
			t.Fatal(err)
		}
		shared += len(qs)
		if err := d.Stage(ctx, sides, qs); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		_, _ = d.Post(context.Background(), "/update", "", url.Values{"update": {"DROP SILENT GRAPH <" + sides + ">"}})
	})
	merged, err := d.Count(ctx, `SELECT (COUNT(*) AS ?n) WHERE { GRAPH <`+sides+`> { ?s ?p ?o } }`)
	if err != nil {
		t.Fatal(err)
	}
	if merged >= int64(shared) {
		t.Fatalf("the fixture's side graphs share a triple: %d triples in them, %d merged", shared, merged)
	}
	def = append(def, sides)
	byGraphs := map[string][]string{}
	for _, n := range names {
		res, err := h.AskIn(ctx, def, string(voc.Queries[n]))
		if err != nil {
			t.Fatalf("%s over the scope graphs: %v", n, err)
		}
		byGraphs[n] = multiset(res.Vars, res.Terms)
	}

	// (3) Narrowed to every scope (AskRequest.Graphs).
	for _, n := range names {
		narrowed := ask(n, every)
		for _, x := range []struct {
			layout string
			rows   []string
		}{{"the claim graphs and their side graphs", byGraphs[n]}, {"narrowed to every scope", narrowed}} {
			if !slices.Equal(whole[n], x.rows) {
				t.Errorf("%s: %s give other rows than the whole view (as multisets):\n%s", n, x.layout, multisetDiff(whole[n], x.rows))
			}
		}
	}
}

// multisetDiff says which rows one multiset holds more often than the other.
func multisetDiff(want, got []string) string {
	count := map[string]int{}
	for _, r := range want {
		count[r]++
	}
	for _, r := range got {
		count[r]--
	}
	var out []string
	for r, n := range count {
		switch {
		case n > 0:
			out = append(out, fmt.Sprintf("  whole view %d more: %s", n, r))
		case n < 0:
			out = append(out, fmt.Sprintf("  this layout %d more: %s", -n, r))
		}
	}
	slices.Sort(out)
	return fmt.Sprintf("%d rows against %d\n%s", len(want), len(got), strings.Join(out, "\n"))
}
