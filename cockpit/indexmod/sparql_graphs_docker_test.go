//go:build docker

package indexmod

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit"

	"kton.dev/plankton/core"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/index/oxigraph"
)

// A plain sparql ask narrowed by graphs reads, through the index, the steps, the unscoped claims and the claims
// of the scopes it names, and no other scope's; the answer names exactly the claim graphs it read, by the names
// the view's state lists them under, and what it was narrowed to. A name that is no scope is refused, and so is a
// seed the view holds nothing of that is not configured; a configured scope with no claim yet reads nothing of
// it (SPEC §9.9).
func TestSparql_GraphsNarrowAPlainAskThroughTheIndex(t *testing.T) {
	ctx := context.Background()
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	r := testrepo.New(t)
	a := r.SeedScope(t, "study-a")
	b := r.SeedScope(t, "study-b")
	// A scope this repository configures before it holds any of its claims (its seed is pulled later).
	later := "sha256:" + strings.Repeat("1", 64)
	raw := testrepo.DefaultConfig()
	raw.Claims.AllowedTemplates = append(raw.Claims.AllowedTemplates, "describes")
	raw.Claims.Scopes = map[string]string{"study-a": a, "study-b": b, "study-later": later}
	raw.Query.Image = oxigraphImage
	raw.Index.Kind = "oxigraph"
	raw.Index.Derived.Enabled = true
	r.WriteConfig(t, raw)
	r.Use(t)
	t.Cleanup(func() { oxigraph.Stop(context.Background(), r.Config(t)) })
	c := cockpit.New(cockpit.Start{})
	for _, x := range []struct{ scope, v string }{{"study-a", "in-a"}, {"study-b", "in-b"}, {"", "unscoped"}} {
		if _, err := c.Say(ctx, cockpit.SayRequest{Subject: "urn:example:x", Template: "describes", Scope: x.scope, Fields: map[string]string{"value": x.v}}); err != nil {
			t.Fatal(err)
		}
	}
	r.Write(t, "rdf/coverage.ttl", turtle)
	file := core.HashBytes([]byte(turtle))
	if _, err := Load(ctx, c, LoadRequest{Files: []string{"rdf/coverage.ttl"}}); err != nil {
		t.Fatal(err)
	}
	values := func(ans *cockpit.AskResult) string {
		var got []string
		for _, row := range ans.Sparql.Rows {
			got = append(got, row["v"])
		}
		slices.Sort(got)
		return strings.Join(got, ",")
	}
	q := `SELECT ?v WHERE { ?c <https://kton.dev/v/lab/value> ?v }`
	whole, err := c.Ask(ctx, cockpit.AskRequest{Query: "sparql", Sparql: q})
	if err != nil {
		t.Fatal(err)
	}
	if values(whole) != "in-a,in-b,unscoped" || whole.Sparql.Graphs != nil {
		t.Fatalf("unnarrowed: every claim, and no narrowing named: %s %v", values(whole), whole.Sparql.Graphs)
	}
	slot, err := IndexSlot(ctx, r.Config(t))
	if err != nil {
		t.Fatal(err)
	}
	st, err := oxigraph.Up(ctx, r.Config(t)).ReadViewState(ctx, slot)
	if err != nil {
		t.Fatal(err)
	}
	ga, gu := st.ScopeGraph("https://kton.dev/o/"+strings.TrimPrefix(a, "sha256:")), st.ScopeGraph(oxigraph.UnscopedScope)
	if ga == "" || gu == "" {
		t.Fatalf("the view lists study-a's graph and the unscoped one: %+v", st.Scopes)
	}
	for _, g := range []string{"study-a", a} {
		ans, err := c.Ask(ctx, cockpit.AskRequest{Query: "sparql", Sparql: q, Graphs: []string{g}})
		if err != nil {
			t.Fatalf("graphs %s: %v", g, err)
		}
		if !strings.HasPrefix(ans.Sparql.Via, "index oxigraph") {
			t.Errorf("graphs %s: read through the index: %s", g, ans.Sparql.Via)
		}
		if values(ans) != "in-a,unscoped" {
			t.Errorf("graphs %s: study-a's claim and the unscoped one, not study-b's: %s", g, values(ans))
		}
		var read []string
		for _, cg := range ans.Sparql.ClaimGraphs {
			read = append(read, cg.Graph)
		}
		slices.Sort(read)
		want := []string{ga, gu}
		slices.Sort(want)
		if !slices.Equal(read, want) || strings.Join(ans.Sparql.Graphs, ",") != a {
			t.Errorf("graphs %s: the answer names the claim graphs it read, %v, and the scope it was narrowed to: %v %v", g, want, read, ans.Sparql.Graphs)
		}
		if ans.Sparql.LoadedGraphs != 0 {
			t.Errorf("graphs %s: a loaded file not named is not read: %d", g, ans.Sparql.LoadedGraphs)
		}
	}
	// What study-a's claims are read with: their scope's metadata in the reader graph, by the pattern of ADR-018
	// section 3, and the graph by GRAPH.
	byLabel := `PREFIX nk: <https://kton.dev/v/> PREFIX rdfs: <http://www.w3.org/2000/01/rdf-schema#>
SELECT ?v WHERE { ?g a nk:ClaimGraph ; rdfs:label "study-a" . GRAPH ?g { ?c <https://kton.dev/v/lab/value> ?v } }`
	if ans, err := c.Ask(ctx, cockpit.AskRequest{Query: "sparql", Sparql: byLabel, Graphs: []string{"study-a"}}); err != nil || values(ans) != "in-a" {
		t.Errorf("a narrowed query finds its scope's graph by its metadata: %v %v", ans, err)
	}
	// What study-a's claims assert about something else (its seed's name for the scope: the side graph) is read
	// with them, as in the whole view.
	named := `PREFIX rdfs: <http://www.w3.org/2000/01/rdf-schema#> SELECT ?s WHERE { ?s rdfs:label "study-a" }`
	subjects := func(ans *cockpit.AskResult) string {
		var got []string
		for _, row := range ans.Sparql.Rows {
			got = append(got, row["s"])
		}
		slices.Sort(got)
		return strings.Join(got, " ")
	}
	all, err := c.Ask(ctx, cockpit.AskRequest{Query: "sparql", Sparql: named})
	if err != nil {
		t.Fatal(err)
	}
	if ans, err := c.Ask(ctx, cockpit.AskRequest{Query: "sparql", Sparql: named, Graphs: []string{"study-a"}}); err != nil || subjects(ans) != subjects(all) || len(all.Sparql.Rows) < 3 {
		t.Errorf("what study-a's claims say of something else is read with them: %s, want %s (%v)", subjects(ans), subjects(all), err)
	}
	inB := `SELECT ?v WHERE { GRAPH ?g { ?c <https://kton.dev/v/lab/value> ?v } }`
	if ans, err := c.Ask(ctx, cockpit.AskRequest{Query: "sparql", Sparql: inB, Graphs: []string{"study-a"}}); err != nil || values(ans) != "in-a,unscoped" {
		t.Errorf("GRAPH ?g reads only the claim graphs narrowed to: %v %v", ans, err)
	}
	// A loaded file, named, is read; with it study-a's claims, not study-b's.
	loaded := `SELECT ?v WHERE { { GRAPH ?g { ?e <https://example.org/outcome> ?v } } UNION { ?c <https://kton.dev/v/lab/value> ?v } }`
	if ans, err := c.Ask(ctx, cockpit.AskRequest{Query: "sparql", Sparql: loaded, Graphs: []string{"study-a", file}}); err != nil ||
		values(ans) != "Covered,Gap,in-a,unscoped" || ans.Sparql.LoadedGraphs != 1 {
		t.Errorf("a loaded file named is read: %v %v", ans, err)
	}
	// A configured scope with no claim reads nothing of it, and is no refusal: its first claim comes later.
	if ans, err := c.Ask(ctx, cockpit.AskRequest{Query: "sparql", Sparql: q, Graphs: []string{"study-later"}}); err != nil || values(ans) != "unscoped" {
		t.Errorf("a configured scope with no claim: the unscoped claim alone: %v %v", ans, err)
	}
	for _, bad := range [][]string{{"no-such-scope"}, {"sha256:" + strings.Repeat("0", 64)}, {"urn:kton:view:x"}} {
		if _, err := c.Ask(ctx, cockpit.AskRequest{Query: "sparql", Sparql: q, Graphs: bad}); codeOf(err) != "argument" {
			t.Errorf("graphs %v: want refused (argument), got %v", bad, err)
		}
	}
	if _, err := c.Ask(ctx, cockpit.AskRequest{Query: "sparql", Sparql: q, Dataset: oxigraph.DatasetNanopub, Graphs: []string{"study-a"}}); codeOf(err) != "argument" {
		t.Errorf("graphs on a plain nanopub query: want refused, got %v", err)
	}
}

// A narrowed answer is the whole view's restricted to its graphs, row for row: a triple two narrowed scopes both
// assert about something else (two seeds give their scopes the same name) comes back once, as in the whole view,
// and so is counted once; narrowed to every scope, any query answers as the whole view does (kton-review F1 on
// #386: each side graph listed as a default graph of its own yielded such a triple once per graph).
func TestSparql_ANarrowedAnswerCountsATripleTwoScopesShareOnce(t *testing.T) {
	ctx := context.Background()
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	r := testrepo.New(t)
	s1 := r.SeedScope(t, "same")
	s2 := r.SeedScopeUnder(t, "same", s1)
	other := r.SeedScope(t, "other")
	raw := testrepo.DefaultConfig()
	raw.Claims.AllowedTemplates = append(raw.Claims.AllowedTemplates, "describes")
	raw.Claims.Scopes = map[string]string{"same-1": s1, "same-2": s2, "other": other}
	raw.Query.Image = oxigraphImage
	raw.Index.Kind = "oxigraph"
	r.WriteConfig(t, raw)
	r.Use(t)
	t.Cleanup(func() { oxigraph.Stop(context.Background(), r.Config(t)) })
	c := cockpit.New(cockpit.Start{})
	for _, x := range []struct{ scope, v string }{{"same-1", "one"}, {"same-2", "two"}, {"other", "three"}, {"", "unscoped"}} {
		if _, err := c.Say(ctx, cockpit.SayRequest{Subject: "urn:example:x", Template: "describes", Scope: x.scope, Fields: map[string]string{"value": x.v}}); err != nil {
			t.Fatal(err)
		}
	}
	rows := func(q string, graphs []string) string {
		t.Helper()
		ans, err := c.Ask(ctx, cockpit.AskRequest{Query: "sparql", Sparql: q, Graphs: graphs, Limit: 10000})
		if err != nil {
			t.Fatalf("%v: %v", graphs, err)
		}
		if !strings.HasPrefix(ans.Sparql.Via, "index oxigraph") {
			t.Fatalf("read through the index: %s", ans.Sparql.Via)
		}
		var out []string
		for _, row := range ans.Sparql.Rows {
			var cells []string
			for _, v := range ans.Sparql.Vars {
				cells = append(cells, row[v])
			}
			out = append(out, strings.Join(cells, " "))
		}
		slices.Sort(out)
		return strings.Join(out, "\n")
	}
	named := `PREFIX rdfs: <http://www.w3.org/2000/01/rdf-schema#> SELECT ?s WHERE { ?s rdfs:label "same" }`
	counted := `PREFIX rdfs: <http://www.w3.org/2000/01/rdf-schema#> SELECT (COUNT(*) AS ?n) WHERE { ?s rdfs:label "same" }`
	both := []string{"same-1", "same-2"}
	if w, n := rows(named, nil), rows(named, both); w != n || w == "" {
		t.Errorf("the rows narrowed to both scopes named same are the whole view's:\nwhole:\n%s\nnarrowed:\n%s", w, n)
	}
	if w, n := rows(counted, nil), rows(counted, both); w != n {
		t.Errorf("and so is the count: whole %s, narrowed %s", w, n)
	}
	// Every scope the view holds claims of, the test repository's own registration scope among them.
	all := `SELECT ?s ?p ?o WHERE { ?s ?p ?o }`
	whole, err := c.Ask(ctx, cockpit.AskRequest{Query: "sparql", Sparql: all, Limit: 10000})
	if err != nil {
		t.Fatal(err)
	}
	var every []string
	for _, cg := range whole.Sparql.ClaimGraphs {
		if !cg.Unscoped {
			every = append(every, "sha256:"+strings.TrimPrefix(cg.Seed, "https://kton.dev/o/"))
		}
	}
	if len(every) < 4 {
		t.Fatalf("the view holds the three scopes and the registration scope: %+v", whole.Sparql.ClaimGraphs)
	}
	if w, n := rows(all, nil), rows(all, every); w != n {
		t.Errorf("narrowed to every scope, the default graph is the whole view's: %d rows against %d", strings.Count(n, "\n")+1, strings.Count(w, "\n")+1)
	}
}
