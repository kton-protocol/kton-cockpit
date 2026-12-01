//go:build docker

package cockpit

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"kton.dev/plankton/blobstore"

	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/index/oxigraph"
	"github.com/kton-protocol/kton-cockpit/internal/testrepo"
)

// ADR-023 D4: a view that leaves closed scopes out never does it silently. The answer lists them, a
// query that names one is refused, and a query run records what it did not read.

// closedRepo is a repository with the scope "dryrun" closed after three claims, and "open" holding two.
func closedRepo(t *testing.T, kind string) (r *testrepo.Repo, child string) {
	t.Helper()
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	r = testrepo.New(t)
	_, child = r.ClosableScopes(t)
	raw := r.Config(t).Raw
	raw.Claims.Scopes["open"] = r.SeedScope(t, "open")
	raw.Query.Image = oxigraphImage
	raw.Index.Kind = kind
	r.WriteConfig(t, raw)
	r.Use(t)
	if kind == "oxigraph" {
		cfg := r.Config(t)
		if _, err := oxigraph.Ensure(context.Background(), cfg); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { oxigraph.Stop(context.Background(), cfg) })
	}
	for i := 0; i < 3; i++ {
		saidInto(t, "dryrun", fmt.Sprint("d", i))
	}
	for i := 0; i < 2; i++ {
		saidInto(t, "open", fmt.Sprint("o", i))
	}
	r.ScopeClose(t, "dryrun")
	return r, child
}

func saidInto(t *testing.T, scope, step string) {
	t.Helper()
	if _, err := New(Start{}).Say(context.Background(), SayRequest{Subject: "urn:example:x", Template: "working-on", Scope: scope,
		Fields: map[string]string{"step": step, "by-session": testrepo.SessionID}}); err != nil {
		t.Fatalf("say into %s: %v", scope, err)
	}
}

const workingOnCount = `SELECT (COUNT(DISTINCT ?c) AS ?n) WHERE { ?c <https://kton.dev/v/predicate> <https://kton.dev/v/working-on> }`

// Both ways a query is evaluated (the daemon, and a container for the one query) leave the scope out and
// say so in the answer, in --json and in one line of text.
func TestClosed_AnAnswerOverAViewThatLeftScopesOutSaysWhich(t *testing.T) {
	for _, kind := range []string{"oxigraph", ""} {
		t.Run("index "+kind, func(t *testing.T) {
			_, child := closedRepo(t, kind)
			out, err := New(Start{}).Ask(context.Background(), AskRequest{Query: "sparql", Sparql: workingOnCount})
			if err != nil {
				t.Fatal(err)
			}
			if n := out.Sparql.Rows[0]["n"]; n != "2" {
				t.Errorf("the closed scope's claims are not counted: want 2, got %s", n)
			}
			if len(out.Closed) != 1 || out.Closed[0].Seed != child || out.Closed[0].Label != "dryrun" {
				t.Fatalf("the answer must say which scope it left out: %+v", out.Closed)
			}
			// The kernel's nanopublication projection leaves it out as well.
			np, err := New(Start{}).Ask(context.Background(), AskRequest{Query: "sparql", Dataset: oxigraph.DatasetNanopub,
				Sparql: `SELECT (COUNT(DISTINCT ?g) AS ?n) WHERE { GRAPH ?g { <urn:example:x> ?p ?o } }`})
			if err != nil {
				t.Fatal(err)
			}
			if n := np.Sparql.Rows[0]["n"]; n != "2" {
				t.Errorf("nanopub dataset: want the open scope's 2 claims, got %s", n)
			}
			b, _ := json.Marshal(out)
			if !strings.Contains(string(b), `"closed":[{"seed":"`+child+`","label":"dryrun"}]`) {
				t.Errorf("--json carries closed: %s", b)
			}
			if line := ClosedLine(out.Closed); !strings.Contains(line, "dryrun") || !strings.Contains(line, child) {
				t.Errorf("the text line: %q", line)
			}
		})
	}
}

// A query that names the closed scope's claim graph is refused scope.closed, on either path.
func TestClosed_AQueryNamingAClosedScopesGraphIsRefused(t *testing.T) {
	for _, kind := range []string{"oxigraph", ""} {
		t.Run("index "+kind, func(t *testing.T) {
			_, child := closedRepo(t, kind)
			slot := "query"
			if kind == "oxigraph" {
				cfg := loadCfg(t)
				var err error
				if slot, err = oxigraph.SlotFor(context.Background(), cfg, mustKeys(t)); err != nil {
					t.Fatal(err)
				}
			}
			q := `SELECT (COUNT(*) AS ?n) WHERE { GRAPH <` + oxigraph.ScopeGraph(slot, "https://kton.dev/o/"+strings.TrimPrefix(child, "sha256:")) + `> { ?s ?p ?o } }`
			_, err := New(Start{}).Ask(context.Background(), AskRequest{Query: "sparql", Sparql: q})
			var ref *Refusal
			if !errors.As(err, &ref) || ref.Code != "scope.closed" || !strings.Contains(ref.Reason, child) || !strings.Contains(ref.Reason, "--with-closed") {
				t.Fatalf("want scope.closed naming the scope and how to load it, got %v", err)
			}
		})
	}
}

// A query run leaves closed scopes out of what it pins and records them in its manifest; one that reads
// GRAPH ?g over every scope graph is refused unless it says it goes without them.
func TestClosed_AQueryRunRecordsWhatItDidNotRead(t *testing.T) {
	_, child := closedRepo(t, "")
	ctx := context.Background()
	plain := `SELECT ?c WHERE { ?c <https://kton.dev/v/predicate> <https://kton.dev/v/working-on> }`
	overGraphs := `SELECT ?c WHERE { ?g <https://kton.dev/v/scope> ?s . GRAPH ?g { ?c <https://kton.dev/v/predicate> <https://kton.dev/v/working-on> } }`

	_, err := New(Start{}).Ask(ctx, AskRequest{Query: "sparql", Sparql: overGraphs, Reproducible: true})
	var ref *Refusal
	if !errors.As(err, &ref) || ref.Code != "scope.closed" || !strings.Contains(ref.Reason, child) {
		t.Fatalf("a run over GRAPH ?g with a closed scope left out must be refused, got %v", err)
	}
	if _, err := New(Start{}).Ask(ctx, AskRequest{Query: "sparql", Sparql: overGraphs, WithoutClosed: true}); err == nil {
		t.Fatal("withoutClosed is for a query run")
	}

	for name, in := range map[string]AskRequest{
		"a query that reads no GRAPH ?g": {Query: "sparql", Sparql: plain, Reproducible: true},
		"GRAPH ?g, acknowledged":         {Query: "sparql", Sparql: overGraphs, Reproducible: true, WithoutClosed: true},
	} {
		out, err := New(Start{}).Ask(ctx, in)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if len(out.Sparql.Rows) != 2 {
			t.Errorf("%s: the run reads the two claims of the open scope, got %d rows", name, len(out.Sparql.Rows))
		}
		if len(out.Closed) != 1 || out.Closed[0].Seed != child {
			t.Errorf("%s: the answer lists what the run left out: %+v", name, out.Closed)
		}
		store, err := blobstore.Open(loadCfg(t).BlobsDir)
		if err != nil {
			t.Fatal(err)
		}
		mb, err := store.Get(out.Sparql.Run.Manifest)
		if err != nil {
			t.Fatal(err)
		}
		var m QueryManifest
		if err := json.Unmarshal(mb, &m); err != nil {
			t.Fatal(err)
		}
		if m.Version != 4 || len(m.Closed) != 1 || m.Closed[0].Seed != child || m.Closed[0].Label != "dryrun" || m.Closed[0].Close == "" || m.Closed[0].Head == "" {
			t.Errorf("%s: the manifest names the scope the run did not read and the close that left it out: %+v", name, m)
		}
		// Reproduced from the records, the run reads what it read: the closed scope's records are in no id it pins.
		res, err := New(Start{}).Reproduce(ctx, ReproduceRequest{Run: out.Sparql.Run.FotonID})
		if err != nil || !res.Reproducible {
			t.Errorf("%s: a run that left a scope out reproduces: %v %+v", name, err, res)
		}
	}
}

func loadCfg(t *testing.T) *config.Config {
	t.Helper()
	cfg, err := config.Load(context.Background(), os.Getenv("COCKPIT_REPO_DIR"))
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func mustKeys(t *testing.T) []ed25519.PublicKey {
	t.Helper()
	keys, err := trustedKeys(loadCfg(t))
	if err != nil {
		t.Fatal(err)
	}
	return keys
}
