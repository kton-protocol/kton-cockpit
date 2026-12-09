package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/config"
)

// ask sparql over the union (no index): a query is evaluated in a container made for it. answeringEngine is a
// container engine that does the query's part by looking at the dataset the cockpit projected for it: it answers
// one row, ?found "yes" when that dataset holds needle, else "no". So a test sees what the union the query read
// held, with no engine installed.
func answeringEngine(t *testing.T, needle string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "engine")
	script := `#!/bin/sh
dir=""; prev=""; sub=""
for a in "$@"; do
  [ "$prev" = "--volume" ] && dir="${a%:/q}"
  case "$a" in load|query) [ -z "$sub" ] && sub="$a" ;; esac
  prev="$a"
done
[ "$sub" = query ] || exit 0
v=no
cat "$dir"/*.nt "$dir"/*.nq 2>/dev/null | grep -q '` + needle + `' && v=yes
printf '{"head":{"vars":["found"]},"results":{"bindings":[{"found":{"type":"literal","value":"%s"}}]}}' "$v"
`
	if err := os.WriteFile(p, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

const (
	answeredImage = "oci://example.invalid/sparql@sha256:" + "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	foundQuery    = "SELECT ?found WHERE { ?s ?p ?found }"
)

// sparqlPastAGoneSource is user-b reading user-a's branch and a directory source whose path is gone, its
// queries answered by answeringEngine looking for user-a's run2; it returns user-b and run2.
func sparqlPastAGoneSource(t *testing.T) (*testrepo.Repo, string) {
	t.Helper()
	a, steps, _, _ := userABranch(t)
	b := userB(t, a, "user-a")
	addSources(t, b, map[string]string{"name": "gone", "kind": "dir", "path": filepath.Join(t.TempDir(), "gone")})
	raw := b.Config(t).Raw
	raw.Query.Image = answeredImage
	raw.Execution.Engine = answeringEngine(t, strings.TrimPrefix(steps["run2"], "sha256:"))
	b.WriteConfig(t, raw)
	return b, steps["run2"]
}

var goneUnread = map[string]string{"gone": "no registry"}

// found is the one row's ?found of a sparql answer: "yes" when the union the query read held user-a's run2.
func foundOf(a *cockpit.SparqlAnswer) string {
	if a == nil || len(a.Rows) != 1 {
		return ""
	}
	return a.Rows[0]["found"]
}

// ask sparql answers past a federation source that cannot be read, as every other ask does (SPEC §9.8, SPEC §9.9):
// over the union (no index), the rest is read (user-a's run2 is in what the query read), exit 0, and the source
// is named once in unreadSources and once on stderr, in the JSON form and the shell form alike.
func TestSparql_ASourceThatCannotBeReadIsNamedAndTheRestAnswers(t *testing.T) {
	b, _ := sparqlPastAGoneSource(t)

	req, _ := json.Marshal(map[string]any{"query": "sparql", "sparql": foundQuery})
	out, errOut, code := b.CockpitSplit(t, "ask", string(req))
	if code != 0 {
		t.Fatalf("ask sparql exited %d with one source gone:\n%s%s", code, out, errOut)
	}
	var res cockpit.AskResult
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if foundOf(res.Sparql) != "yes" {
		t.Fatalf("the query did not read user-a's records past the gone source: %s", out)
	}
	wantUnread(t, res.UnreadSources, errOut, goneUnread)

	b.Write(t, "q.rq", foundQuery+"\n")
	for _, form := range [][]string{{"ask", "sparql", "q.rq"}, {"ask", "sparql", "q.rq", "--json"}, {"ask", "sparql", "q.rq", "--results-json"}} {
		out, errOut, code := b.CockpitSplit(t, form...)
		if code != 0 || !strings.Contains(out, "yes") {
			t.Fatalf("%s exited %d without the answer:\n%s%s", strings.Join(form, " "), code, out, errOut)
		}
		if n := strings.Count(errOut, "source gone can't be read: "); n != 1 {
			t.Errorf("%s says the gone source on stderr %d times, want once:\n%s", strings.Join(form, " "), n, errOut)
		}
	}
}

// Over serve and MCP the answer carries the same unreadSources: serve's ask, cockpit_ask, and a package's
// query tool, whose answer is the query's with unreadSources beside it.
func TestSparql_ServeAndMCPNameASourceThatCannotBeRead(t *testing.T) {
	b, _ := sparqlPastAGoneSource(t)
	b.Use(t)

	c := startServe(t)
	c.ok("initialize", map[string]any{"root": b.Root})
	var res cockpit.AskResult
	if err := json.Unmarshal(c.ok("ask", map[string]any{"query": "sparql", "sparql": foundQuery}), &res); err != nil {
		t.Fatal(err)
	}
	if foundOf(res.Sparql) != "yes" {
		t.Fatalf("serve: the query did not read past the gone source: %+v", res.Sparql)
	}
	wantUnreadIn(t, "serve", res.UnreadSources)

	cs := connect(t, mcpOptions{})
	out, why := callTool(t, cs, "cockpit_ask", map[string]any{"query": "sparql", "sparql": foundQuery})
	if why != "" {
		t.Fatalf("cockpit_ask: %s", why)
	}
	wantUnreadIn(t, "cockpit_ask", unreadOfTool(t, out))
}

// A package's query tool (mcp --vocabulary) answers past it too, and says so beside the rows.
func TestSparql_AQueryToolNamesASourceThatCannotBeRead(t *testing.T) {
	vocabRepo(t)
	r := &testrepo.Repo{Root: os.Getenv("COCKPIT_REPO_DIR")}
	addSources(t, r, map[string]string{"name": "gone", "kind": "dir", "path": filepath.Join(t.TempDir(), "gone")})
	raw := r.Config(t).Raw
	raw.Query.Image = answeredImage
	raw.Execution.Engine = answeringEngine(t, "no such thing")
	r.WriteConfig(t, raw)

	cs := connect(t, mcpOptions{vocabulary: true, as: "lane-a", scope: "lane-a", bind: map[string]string{"LANE": "kton-cockpit"}})
	out, why := callTool(t, cs, "ask_all", map[string]any{})
	if why != "" {
		t.Fatalf("ask_all with one source gone: %s", why)
	}
	if rows, _ := out["rows"].([]any); len(rows) != 1 {
		t.Fatalf("ask_all: want the query's answer beside unreadSources, got %v", out)
	}
	wantUnreadIn(t, "ask_all", unreadOfTool(t, out))
}

// A query run (reproducible) is not answered past it: its record is kept, and a record is not made from a
// union a source is missing from (as #565 keeps no placement found past one). It fails, naming the source.
func TestSparql_AQueryRunOverASourceThatCannotBeReadStillFails(t *testing.T) {
	b, _ := sparqlPastAGoneSource(t)
	req, _ := json.Marshal(map[string]any{"query": "sparql", "sparql": foundQuery, "reproducible": true})
	out, errOut, code := b.CockpitSplit(t, "ask", string(req))
	if code == 0 || strings.Contains(out, `"unreadSources"`) {
		t.Fatalf("a query run past a gone source answered (exit %d):\n%s%s", code, out, errOut)
	}
	if !strings.Contains(out+errOut, "gone") {
		t.Errorf("the failure does not name the source:\n%s%s", out, errOut)
	}
}

// What ask sparql reads past is a source it cannot read, never one it read and found wrong, nor the own
// registry (SPEC §9.8): a source holding a line its store cannot parse fails the answer naming it, and so does
// the own registry holding one, though the gone source is still gone past.
func TestSparql_ASourceReadAndWrongAndTheOwnRegistryStillFail(t *testing.T) {
	b, _ := sparqlPastAGoneSource(t)
	torn := testrepo.New(t)
	tornStore(t, torn.Config(t))
	addSources(t, b, map[string]string{"name": "torn", "kind": "dir", "path": torn.Root})
	req, _ := json.Marshal(map[string]any{"query": "sparql", "sparql": foundQuery})
	out, errOut, code := b.CockpitSplit(t, "ask", string(req))
	if code == 0 || strings.Contains(out, `"rows"`) || !strings.Contains(out+errOut, "source torn") {
		t.Fatalf("a source read and wrong: want the answer refused naming it, got exit %d:\n%s%s", code, out, errOut)
	}

	b2, _ := sparqlPastAGoneSource(t)
	tornStore(t, b2.Config(t))
	out, errOut, code = b2.CockpitSplit(t, "ask", string(req))
	if code == 0 || strings.Contains(out, `"rows"`) || !strings.Contains(out+errOut, binaries.Own) {
		t.Fatalf("an own registry that cannot be read: want the answer refused naming it, got exit %d:\n%s%s", code, out, errOut)
	}
}

// tornStore says a claim in cfg's repository and appends half of its store's line, as a torn write leaves.
func tornStore(t *testing.T, cfg *config.Config) {
	t.Helper()
	if _, err := binaries.New(cfg).Annotate(context.Background(), "urn:example:x", "working-on",
		map[string]string{"step": "a", "by-session": testrepo.SessionID}, cfg.NektonKey, nil); err != nil {
		t.Fatal(err)
	}
	var store string
	filepath.WalkDir(cfg.NektonDir, func(p string, d os.DirEntry, err error) error {
		if err == nil && strings.HasSuffix(p, ".nekton.jsonl") {
			if b, _ := os.ReadFile(p); len(b) > 0 {
				store = p
			}
		}
		return nil
	})
	b, err := os.ReadFile(store)
	if err != nil {
		t.Fatal(err)
	}
	first := strings.SplitN(strings.TrimSpace(string(b)), "\n", 2)[0]
	f, err := os.OpenFile(store, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString(first[:len(first)/2] + "\n")
	f.Close()
}

func unreadOfTool(t *testing.T, out map[string]any) []binaries.UnreadSource {
	t.Helper()
	b, _ := json.Marshal(out["unreadSources"])
	var u []binaries.UnreadSource
	if err := json.Unmarshal(b, &u); err != nil {
		t.Fatalf("unreadSources: %v in %v", err, out)
	}
	return u
}

// wantUnreadIn checks an answer that has no stderr of its own names exactly the gone source.
func wantUnreadIn(t *testing.T, where string, got []binaries.UnreadSource) {
	t.Helper()
	if len(got) != 1 || got[0].Name != "gone" || got[0].Code != binaries.SourceUnreadable || !strings.Contains(got[0].Reason, goneUnread["gone"]) {
		t.Errorf("%s: want unreadSources naming the gone source, got %+v", where, got)
	}
}
