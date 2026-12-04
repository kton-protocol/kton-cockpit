//go:build docker

package cli

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/index/oxigraph"
)

// With the index, events/indexMoved names the view and comes once the index holds the claim: a query
// sent right after it finds the claim without building anything (SPEC §12.5).
func TestServe_IndexMovedComesOnceTheIndexHoldsTheClaim(t *testing.T) {
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	r := testrepo.New(t)
	raw := testrepo.DefaultConfig()
	raw.Claims.AllowedTemplates = append(raw.Claims.AllowedTemplates, "describes")
	raw.Query.Image = oxigraphImage
	raw.Index.Kind = "oxigraph"
	r.WriteConfig(t, raw)
	r.Use(t)
	t.Cleanup(func() { oxigraph.Stop(context.Background(), r.Config(t)) })
	c := startServe(t)
	c.ok("initialize", map[string]any{"root": r.Root, "events": map[string]any{"intervalMs": 500}})
	var res struct {
		ClaimID string `json:"claimId"`
	}
	must(t, json.Unmarshal(c.ok("say", map[string]any{"subject": "urn:example:x", "template": "describes",
		"fields": map[string]string{"value": "indexed"}}), &res))
	got := c.waitEvent("events/indexMoved")
	var moved struct {
		Slot    string    `json:"slot"`
		Key     string    `json:"key"`
		Graphs  *[]string `json:"graphs"`
		Removed *[]string `json:"removed"`
		All     bool      `json:"all"`
	}
	must(t, json.Unmarshal(got[len(got)-1].Params, &moved))
	if moved.Slot == "" || moved.Key == "" || moved.Graphs == nil {
		t.Errorf("indexMoved names the view, its key and its graphs: %s", got[len(got)-1].Params)
	}
	if !moved.All {
		t.Errorf("no view when the connection started: the first indexMoved says all: %s", got[len(got)-1].Params)
	}
	first := moved
	var a struct {
		Sparql struct {
			Rows []map[string]string `json:"rows"`
			Via  string              `json:"via"`
		} `json:"sparql"`
	}
	must(t, json.Unmarshal(c.ok("ask", map[string]any{"query": "sparql",
		"sparql": `SELECT ?c WHERE { ?c <https://kton.dev/v/lab/value> "indexed" }`}), &a))
	if len(a.Sparql.Rows) != 1 || !strings.Contains(a.Sparql.Via, "(current)") {
		t.Errorf("right after indexMoved, the index holds the claim and builds nothing: %+v", a.Sparql)
	}
	// A second claim, no scope: the event names the graphs it rewrote, the unscoped claims' among them,
	// and no scope's graph (SPEC §12.5).
	c.ok("say", map[string]any{"subject": "urn:example:y", "template": "describes",
		"fields": map[string]string{"value": "indexed again"}})
	got = c.waitEvent("events/indexMoved")
	moved.Graphs, moved.Removed, moved.All = nil, nil, false
	must(t, json.Unmarshal(got[len(got)-1].Params, &moved))
	p := string(got[len(got)-1].Params)
	if moved.All || moved.Graphs == nil || moved.Removed == nil || moved.Key == first.Key || moved.Slot != first.Slot {
		t.Fatalf("second indexMoved: want this view's new key and its graphs, not all: %s", p)
	}
	// A scope graph's name is opaque (ADR-025 D2.2): the view's state says which graph it lists for which scope.
	d := oxigraph.Up(context.Background(), r.Config(t))
	if d == nil {
		t.Fatal("the index daemon is not up")
	}
	st, err := d.ReadViewState(context.Background(), moved.Slot)
	must(t, err)
	unscopedG, unscoped := st.Scopes[oxigraph.UnscopedScope], false
	for _, g := range *moved.Graphs {
		unscoped = unscoped || g == unscopedG
		for seed, sg := range st.Scopes {
			if g == sg && seed != oxigraph.UnscopedScope {
				t.Errorf("a claim with no scope rewrote a scope's graph %s: %s", g, p)
			}
		}
	}
	if unscopedG == "" || !unscoped {
		t.Errorf("the unscoped claims' graph %q changed and is named: %s", unscopedG, p)
	}

	// A new connection without a cursor of its own, on the view that exists now: its first indexMoved
	// names what changed after it started, not all (kton-review F1 on #259).
	c2 := startServe(t)
	c2.ok("initialize", map[string]any{"root": r.Root, "events": map[string]any{"intervalMs": 500}})
	c2.ok("say", map[string]any{"subject": "urn:example:z", "template": "describes",
		"fields": map[string]string{"value": "indexed a third time"}})
	got = c2.waitEvent("events/indexMoved")
	moved.Graphs, moved.Removed, moved.All = nil, nil, false
	must(t, json.Unmarshal(got[len(got)-1].Params, &moved))
	if p := string(got[len(got)-1].Params); moved.All || moved.Graphs == nil || len(*moved.Graphs) == 0 {
		t.Errorf("a new connection on an existing view: want the graphs that changed, not all: %s", p)
	}
	_ = res
}

// A connection's initialize reads the view only if the index daemon is already up; it never starts one
// (kton-review R1 on #261): no daemon means no view, and the first indexMoved says all anyway.
func TestServe_InitializeStartsNoIndexDaemon(t *testing.T) {
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	r := testrepo.New(t)
	raw := testrepo.DefaultConfig()
	raw.Query.Image = oxigraphImage
	raw.Index.Kind = "oxigraph"
	r.WriteConfig(t, raw)
	r.Use(t)
	t.Cleanup(func() { oxigraph.Stop(context.Background(), r.Config(t)) })
	c := startServe(t)
	c.ok("initialize", map[string]any{"root": r.Root, "events": map[string]any{"intervalMs": 500}})
	if d, l, _ := oxigraph.Running(context.Background()); d != nil || l != nil {
		t.Errorf("initialize started the index daemon: %+v", l)
	}
}

// With the index module linked and a daemon up, serve's index/status and index/registries are what the
// command line's --json prints, field for field (the module's Command.Answer is the one source).
func TestServe_IndexMethodsAreTheCommandLinesJSONWithADaemonUp(t *testing.T) {
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	r := testrepo.New(t)
	raw := testrepo.DefaultConfig()
	raw.Query.Image = oxigraphImage
	raw.Index.Kind = "oxigraph"
	r.WriteConfig(t, raw)
	r.Use(t)
	t.Cleanup(func() { oxigraph.Stop(context.Background(), r.Config(t)) })
	r.Cockpit(t, "index", "start")
	c := startServeBinary(t, r)
	c.ok("initialize", map[string]any{"root": r.Root})
	cli := func(args ...string) []byte {
		t.Helper()
		stdout, _, _ := r.CockpitSplit(t, args...)
		return []byte(stdout)
	}
	status := c.ok("index/status", nil)
	if !strings.Contains(string(status), `"answering": true`) && !strings.Contains(string(status), `"answering":true`) {
		t.Fatalf("the daemon should be up: %s", status)
	}
	sameJSON(t, "index/status", status, cli("index", "status", "--json"))
	sameJSON(t, "index/registries", c.ok("index/registries", nil), cli("index", "registries", "--json"))
}

// A view that declares its scopes asks with graphs, and reads only those: an indexMoved for a claim in another
// scope names none of the claim graphs its answer read, nor the record graph, nor its scope; one in its own scope
// names its graph (SPEC §9.9, SPEC §12.5). serve's ask takes graphs as the Go API does.
func TestServe_AnAskNarrowedByGraphsIsNotMovedByAnotherScope(t *testing.T) {
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	r := testrepo.New(t)
	a := r.SeedScope(t, "qm-a")
	b := r.SeedScope(t, "qm-b")
	raw := testrepo.DefaultConfig()
	raw.Claims.AllowedTemplates = append(raw.Claims.AllowedTemplates, "describes")
	raw.Claims.Scopes = map[string]string{"qm-a": a, "qm-b": b}
	raw.Query.Image = oxigraphImage
	raw.Index.Kind = "oxigraph"
	r.WriteConfig(t, raw)
	r.Use(t)
	t.Cleanup(func() { oxigraph.Stop(context.Background(), r.Config(t)) })
	c := startServe(t)
	c.ok("initialize", map[string]any{"root": r.Root, "events": map[string]any{"intervalMs": 500}})
	type moved struct {
		Slot    string    `json:"slot"`
		Graphs  *[]string `json:"graphs"`
		Removed *[]string `json:"removed"`
		All     bool      `json:"all"`
		Scopes  []struct {
			Seed string `json:"seed"`
		} `json:"scopes"`
	}
	// say claims and wait for the indexMoved after the last of them was said.
	say := func(scope, v string) moved {
		t.Helper()
		var res struct {
			ClaimID string `json:"claimId"`
		}
		params := map[string]any{"subject": "urn:example:x", "template": "describes", "fields": map[string]string{"value": v}}
		if scope != "" {
			params["scope"] = scope
		}
		must(t, json.Unmarshal(c.ok("say", params), &res))
		seen := false
		for {
			for _, e := range c.waitEvent("events/indexMoved") {
				seen = seen || e.Method == "events/said" && strings.Contains(string(e.Params), res.ClaimID)
				if seen && e.Method == "events/indexMoved" {
					var m moved
					must(t, json.Unmarshal(e.Params, &m))
					return m
				}
			}
		}
	}
	say("qm-a", "in-a")
	say("qm-b", "in-b")
	say("", "unscoped")
	var ans struct {
		Sparql struct {
			Rows        []map[string]string `json:"rows"`
			Via         string              `json:"via"`
			Graphs      []string            `json:"graphs"`
			ClaimGraphs []struct {
				Graph    string `json:"graph"`
				Seed     string `json:"seed"`
				Unscoped bool   `json:"unscoped"`
			} `json:"claimGraphs"`
		} `json:"sparql"`
	}
	must(t, json.Unmarshal(c.ok("ask", map[string]any{"query": "sparql", "graphs": []string{"qm-a"},
		"sparql": `SELECT ?v WHERE { ?c <https://kton.dev/v/lab/value> ?v } ORDER BY ?v`}), &ans))
	var got []string
	for _, row := range ans.Sparql.Rows {
		got = append(got, row["v"])
	}
	if strings.Join(got, ",") != "in-a,unscoped" || strings.Join(ans.Sparql.Graphs, ",") != a || len(ans.Sparql.ClaimGraphs) != 2 {
		t.Fatalf("serve's ask narrowed to qm-a: its claim and the unscoped one, and the two graphs it read: %v %+v", got, ans.Sparql)
	}
	read := map[string]bool{}
	for _, cg := range ans.Sparql.ClaimGraphs {
		if cg.Graph == "" {
			t.Fatalf("a claim graph read through the index is named: %+v", ans.Sparql.ClaimGraphs)
		}
		read[cg.Graph] = true
	}
	// A claim in qm-b: the event names qm-b, and nothing the narrowed view read.
	m := say("qm-b", "in-b again")
	if m.All || m.Graphs == nil || m.Removed == nil || len(*m.Graphs) == 0 {
		t.Fatalf("a claim in qm-b: want the graphs that changed: %+v", m)
	}
	record := "urn:kton:view:" + m.Slot
	for _, g := range append(append([]string(nil), *m.Graphs...), *m.Removed...) {
		if read[g] || g == record {
			t.Errorf("a claim in qm-b names %s, which the view narrowed to qm-a read: %+v", g, m)
		}
	}
	for _, s := range m.Scopes {
		if s.Seed == "https://kton.dev/o/"+strings.TrimPrefix(a, "sha256:") {
			t.Errorf("a claim in qm-b names qm-a: %+v", m)
		}
	}
	if len(m.Scopes) != 1 || m.Scopes[0].Seed != "https://kton.dev/o/"+strings.TrimPrefix(b, "sha256:") {
		t.Errorf("a claim in qm-b names qm-b alone: %+v", m)
	}
	// A claim in qm-a: the event names a graph the view read (changed in place, or gone for another).
	m = say("qm-a", "in-a again")
	hit := false
	for _, g := range append(append([]string(nil), *m.Graphs...), *m.Removed...) {
		hit = hit || read[g]
	}
	if !hit && !m.All {
		t.Errorf("a claim in qm-a names a graph the narrowed view read (%v): %+v", read, m)
	}
	// An unknown scope is refused, as the command line refuses it.
	if code := c.call("ask", map[string]any{"query": "sparql", "graphs": []string{"qm-c"},
		"sparql": `SELECT ?v WHERE { ?c <https://kton.dev/v/lab/value> ?v }`}).refusalCode(); code != "argument" {
		t.Errorf("graphs naming no scope: want refused (argument), got %q", code)
	}
}
