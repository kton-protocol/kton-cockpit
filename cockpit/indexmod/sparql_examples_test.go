//go:build docker

package indexmod

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/kton-protocol/kton-cockpit/cockpit"

	"kton.dev/plankton/core"

	"github.com/kton-protocol/kton-cockpit/cockpit/source"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/index/oxigraph"
)

// sparqlFixture is two signers that ran the same step on the same bytes, ours with a description, a
// rationale and a claim in a scope, theirs with a description signed by a key nobody here trusts.
type sparqlFixture struct {
	ours                 *testrepo.Repo
	in, out              string // file hex
	step, theirStep      string // foton hex
	keyid                string // our claims key
	described, rationale string // claim hex
	newer                string // claim hex: a second description, after described
	scoped               string // claim hex
	study                string // the study scope's seed hex
}

func hexOf(id string) string { return strings.TrimPrefix(id, "sha256:") }

func newSparqlFixture(t *testing.T) *sparqlFixture {
	t.Helper()
	ctx := context.Background()
	f := &sparqlFixture{}

	theirs := describesRepo(t)
	theirs.Write(t, "data/in.csv", "id,value\n1,42\n")
	theirs.Write(t, "data/analyse.py", "print('deterministic')\n")
	theirs.Write(t, "data/out.csv", "id,result\n1,84\n")
	res, pub, err := Publish(ctx, nil, cockpit.PublishRequest{Inputs: []string{"data/in.csv", "data/analyse.py"},
		Outputs: []string{"data/out.csv"}, Cmd: "python data/analyse.py data/in.csv > data/out.csv # again"})
	if err != nil || res.IsError {
		t.Fatalf("their publish: %v %s", err, errText(res))
	}
	f.theirStep = hexOf(pub.FotonID)
	sayValue(t, pub.FotonID, "describes", "said by a key nobody here trusts")

	ours := testrepo.New(t)
	f.ours = ours
	programme := ours.SeedScope(t, "programme-cardio")
	project := ours.SeedScopeUnder(t, "project-af", programme)
	study := ours.SeedScopeUnder(t, "study-af-2026", project)
	f.study = hexOf(study)
	raw := testrepo.DefaultConfig()
	raw.Claims.AllowedTemplates = append(raw.Claims.AllowedTemplates, "describes", "rationale")
	raw.Claims.Scopes = map[string]string{"study": study}
	var spec source.Spec
	b, _ := json.Marshal(map[string]string{"name": "theirs", "kind": "dir", "path": theirs.Root})
	must(t, json.Unmarshal(b, &spec))
	raw.Federation.Sources = []source.Spec{spec}
	key, err := os.ReadFile(filepath.Join(theirs.Root, ".kton", "keys", "self", testrepo.SessionID+".pub"))
	must(t, err)
	ours.Write(t, ".kton/keys/peer/theirs.pub", string(key))
	raw.Trust.Tiers = append(raw.Trust.Tiers, "peer")
	raw.Query.Image = oxigraphImage
	ours.WriteConfig(t, raw)
	ours.Use(t)

	mine := publishOne(t, ours)
	f.step = hexOf(mine.FotonID)
	f.described = hexOf(sayValue(t, mine.FotonID, "describes", "dropped rows without a visit date"))
	f.rationale = hexOf(sayValue(t, mine.FotonID, "rationale", "the protocol counts visits, not patients"))
	// A later signed time: claims are dated to the second, so wait until the clock has passed the second
	// the earlier ones were signed in. A fixed sleep was not enough where the clock steps back (a WSL
	// clock resync): the newer claim then carried the earlier second and lost "the latest".
	signed := time.Now().Unix()
	for time.Now().Unix() <= signed {
		time.Sleep(50 * time.Millisecond)
	}
	f.newer = hexOf(sayValue(t, mine.FotonID, "describes", "dropped rows without a visit date, and duplicates"))
	res, said, err := Say(ctx, nil, cockpit.SayRequest{Subject: mine.FotonID, Template: "working-on", Scope: "study",
		Fields: map[string]string{"step": "analysis", "by-session": testrepo.SessionID}})
	if err != nil || res.IsError {
		t.Fatalf("say in scope: %v %s", err, errText(res))
	}
	f.scoped = hexOf(said.ClaimID)

	for name, content := range map[string]*string{"id,value\n1,42\n": &f.in, "id,result\n1,84\n": &f.out} {
		sum := sha256.Sum256([]byte(name))
		*content = hex.EncodeToString(sum[:])
	}
	pubHex, err := os.ReadFile(filepath.Join(ours.Root, ".kton", "keys", "self", testrepo.SessionID+"-claims.pub"))
	must(t, err)
	pk, err := core.ParsePublicKeyHex(strings.TrimSpace(string(pubHex)))
	must(t, err)
	f.keyid = core.KeyIDHex(pk)
	return f
}

// docExamples are the sparql blocks of docs/sparql.md under the examples heading, by the heading
// above each.
func docExamples(t *testing.T) map[string]string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "docs", "sparql.md"))
	must(t, err)
	doc := string(b)
	doc = doc[strings.Index(doc, "## Examples"):]
	out := map[string]string{}
	for _, m := range regexp.MustCompile("(?s)### ([^\n]+)\n.*?```sparql\n(.*?)```").FindAllStringSubmatch(doc, -1) {
		out[m[1]] = m[2]
	}
	return out
}

func sparqlAsk(t *testing.T, q string) *cockpit.SparqlAnswer {
	t.Helper()
	return sparqlAskIn(t, q, "")
}

func sparqlAskIn(t *testing.T, q, dataset string) *cockpit.SparqlAnswer {
	t.Helper()
	res, out, err := Ask(context.Background(), nil, cockpit.AskRequest{Query: "sparql", Sparql: q, Dataset: dataset})
	if err != nil || res.IsError {
		t.Fatalf("%s\n%v %s", q, err, errText(res))
	}
	return out.Sparql
}

// With format sparql-results+json the answer is also in SPARQL 1.1 Query Results JSON, where an IRI
// is a uri, a time a literal with its datatype, and an ASK a boolean with no bindings.
func standardResults(t *testing.T) {
	const q = `PREFIX dct: <http://purl.org/dc/terms/>
PREFIX nk: <https://kton.dev/v/>
SELECT ?step ?when ?text WHERE {
  ?c nk:about ?step ; nk:predicate dct:description ; dct:created ?when ;
     <https://kton.dev/v/lab/value> ?text .
}
ORDER BY DESC(?when)
LIMIT 1`
	res, out, err := Ask(context.Background(), nil, cockpit.AskRequest{Query: "sparql", Sparql: q, Format: cockpit.SparqlFormatStandard})
	if err != nil || res.IsError {
		t.Fatalf("%v %s", err, errText(res))
	}
	r := out.Sparql.Results
	if r == nil || r.Results == nil || len(r.Results.Bindings) != 1 || strings.Join(r.Head.Vars, " ") != "step when text" {
		t.Fatalf("want one binding under step, when, text: %+v", r)
	}
	b := r.Results.Bindings[0]
	if b["step"].Type != "uri" || b["when"].Type != "literal" ||
		b["when"].Datatype != "http://www.w3.org/2001/XMLSchema#dateTime" ||
		b["text"].Type != "literal" || b["text"].Value != "dropped rows without a visit date, and duplicates" {
		t.Errorf("want a uri, a dateTime literal and a text literal: %+v", b)
	}
	doc, _ := json.Marshal(r)
	if !strings.Contains(string(doc), `"head":{"vars":["step","when","text"]},"results":{"bindings":[`) {
		t.Errorf("not the standard document: %s", doc)
	}

	_, out, err = Ask(context.Background(), nil, cockpit.AskRequest{Query: "sparql", Sparql: "ASK { ?s ?p ?o }", Format: cockpit.SparqlFormatStandard})
	if err != nil || out.Sparql.Results == nil || out.Sparql.Results.Boolean == nil || out.Sparql.Results.Results != nil {
		t.Errorf("an ASK: want a boolean and no bindings: %+v %v", out, err)
	}
	if res, _, _ := Ask(context.Background(), nil, cockpit.AskRequest{Query: "sparql", Sparql: q, Format: "csv"}); res == nil || !res.IsError {
		t.Error("format csv: want a refusal")
	}
}

func column(a *cockpit.SparqlAnswer, v string) map[string]bool {
	out := map[string]bool{}
	for _, r := range a.Rows {
		out[r[v]] = true
	}
	return out
}

// Every example of docs/sparql.md answers what it says it answers, in the daemon and in a container
// for the query alone alike, so the examples an assistant is taught from are correct against the
// projection.
func TestSparql_TheExamplesAnswerOverAFixture(t *testing.T) {
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	f := newSparqlFixture(t)
	examples := docExamples(t)
	o := func(h string) string { return "https://kton.dev/o/" + h }
	agent := "https://kton.dev/agent/" + f.keyid

	type check func(t *testing.T, a *cockpit.SparqlAnswer)
	cases := []struct {
		heading string
		fill    map[string]string
		check   check
	}{
		{"Every step that used a file, and who signed it", map[string]string{"FILE": f.in}, func(t *testing.T, a *cockpit.SparqlAnswer) {
			steps, signers := column(a, "step"), column(a, "signer")
			if len(a.Rows) != 2 || !steps[o(f.step)] || !steps[o(f.theirStep)] || len(signers) != 2 || signers[""] {
				t.Errorf("want both steps, each signed by its own trusted key: %v", a.Rows)
			}
		}},
		{"The descriptions and rationales of a step", map[string]string{"STEP": f.step}, func(t *testing.T, a *cockpit.SparqlAnswer) {
			got := map[string]int{}
			for _, r := range a.Rows {
				got[r["kind"]+": "+r["text"]]++
				if r["signer"] != agent || r["when"] == "" {
					t.Errorf("want our signer and a time: %v", r)
				}
			}
			if a.Dataset != "claims" || len(a.Rows) != 3 || got["description: dropped rows without a visit date"] != 1 ||
				got["description: dropped rows without a visit date, and duplicates"] != 1 ||
				got["rationale: the protocol counts visits, not patients"] != 1 {
				t.Errorf("want both descriptions and the rationale, from the claim nodes: %v", a.Rows)
			}
		}},
		{"The latest description of a step", map[string]string{"STEP": f.step}, func(t *testing.T, a *cockpit.SparqlAnswer) {
			if len(a.Rows) != 1 || a.Rows[0]["text"] != "dropped rows without a visit date, and duplicates" || a.Rows[0]["by"] == "" {
				t.Errorf("want the newer description alone, with its signer's name: %v", a.Rows)
			}
		}},
		{"What one signer said in a time window", map[string]string{"KEYID": f.keyid}, func(t *testing.T, a *cockpit.SparqlAnswer) {
			claims := column(a, "claim")
			if !claims[o(f.described)] || !claims[o(f.rationale)] || !claims[o(f.scoped)] {
				t.Errorf("want our claims: %v", a.Rows)
			}
		}},
		{"The claims in a scope, by its name", nil, func(t *testing.T, a *cockpit.SparqlAnswer) {
			if len(a.Rows) != 1 || a.Rows[0]["claim"] != o(f.scoped) || a.Rows[0]["subject"] != o(f.step) ||
				a.Rows[0]["predicate"] != "https://kton.dev/v/working-on" || a.Rows[0]["position"] != "1" {
				t.Errorf("want the one claim chained in the study, first after its seed: %v", a.Rows)
			}
		}},
		{"The claims of one scope, read from its graph", map[string]string{"SCOPE": f.study}, func(t *testing.T, a *cockpit.SparqlAnswer) {
			if len(a.Rows) != 1 || a.Rows[0]["claim"] != o(f.scoped) || a.Rows[0]["subject"] != o(f.step) ||
				a.Rows[0]["predicate"] != "https://kton.dev/v/working-on" {
				t.Errorf("want the one claim of the study, from its graph: %v", a.Rows)
			}
		}},
		{"The latest claim per subject in a scope", nil, func(t *testing.T, a *cockpit.SparqlAnswer) {
			if len(a.Rows) != 1 || a.Rows[0]["claim"] != o(f.scoped) || a.Rows[0]["subject"] != o(f.step) ||
				a.Rows[0]["pred"] != "https://kton.dev/v/working-on" {
				t.Errorf("want the one claim of the study as its step's latest: %v", a.Rows)
			}
		}},
		{"The descriptions of a step, in the nanopublication graphs", map[string]string{"STEP": f.step}, func(t *testing.T, a *cockpit.SparqlAnswer) {
			texts := column(a, "text")
			if a.Dataset != "nanopub" || len(a.Rows) != 2 || !texts["dropped rows without a visit date"] ||
				!texts["dropped rows without a visit date, and duplicates"] {
				t.Errorf("want both descriptions from the nanopublication graphs: %+v", a)
			}
		}},
		{"Files that two independent signers produced", nil, func(t *testing.T, a *cockpit.SparqlAnswer) {
			if len(a.Rows) != 1 || a.Rows[0]["file"] != o(f.out) || a.Rows[0]["path"] != "data/out.csv" {
				t.Errorf("want out.csv: %v", a.Rows)
			}
		}},
		{"Steps that ran a script, by its path", nil, func(t *testing.T, a *cockpit.SparqlAnswer) {
			steps := column(a, "step")
			if len(steps) != 2 || !steps[o(f.step)] || !steps[o(f.theirStep)] {
				t.Errorf("want both steps: %v", a.Rows)
			}
		}},
		{"Everything a file was derived from", map[string]string{"FILE": f.out}, func(t *testing.T, a *cockpit.SparqlAnswer) {
			paths := column(a, "path")
			if len(column(a, "source")) != 2 || !paths["data/in.csv"] || !paths["data/analyse.py"] {
				t.Errorf("want in.csv and analyse.py: %v", a.Rows)
			}
		}},
		{"Did a key you trust produce this file?", map[string]string{"FILE": f.out}, func(t *testing.T, a *cockpit.SparqlAnswer) {
			if a.Form != "ASK" || a.Boolean == nil || !*a.Boolean {
				t.Errorf("want true: %+v", a)
			}
		}},
	}
	if len(cases) != len(examples) {
		t.Fatalf("docs/sparql.md has %d examples, the test checks %d", len(examples), len(cases))
	}

	inContainer := map[string]string{}
	// The third path is another checkout of the same records (a copy: its registries at other paths), read by the
	// same daemon after the first: it adopts the first's scope graphs (ADR-025 D2, no path in an identity) and
	// answers alike.
	copyRoot := filepath.Join(t.TempDir(), "copy")
	for _, path := range []string{"container", "index", "index, another checkout"} {
		if path == "index" {
			raw := f.ours.Config(t).Raw
			raw.Index.Kind = "oxigraph"
			f.ours.WriteConfig(t, raw)
			cfg := f.ours.Config(t)
			t.Cleanup(func() { oxigraph.Stop(context.Background(), cfg) })
		}
		if path == "index, another checkout" {
			if out, err := exec.Command("cp", "-a", f.ours.Root, copyRoot).CombinedOutput(); err != nil {
				t.Fatalf("copying the checkout: %v %s", err, out)
			}
			t.Setenv("COCKPIT_REPO_DIR", copyRoot)
		}
		for _, c := range cases {
			q, ok := examples[c.heading]
			if !ok {
				t.Fatalf("docs/sparql.md has no example %q", c.heading)
			}
			for k, v := range c.fill {
				q = strings.ReplaceAll(q, k, v)
			}
			t.Run(path+"/"+c.heading, func(t *testing.T) {
				a := sparqlAsk(t, q)
				if strings.HasPrefix(path, "index") && !strings.HasPrefix(a.Via, "index oxigraph") {
					t.Errorf("not answered by the index: %s", a.Via)
				}
				c.check(t, a)
				rows := fmt.Sprint(sorted(a.Rows), a.Boolean != nil && *a.Boolean)
				if path == "container" {
					inContainer[c.heading] = rows
				} else if rows != inContainer[c.heading] {
					t.Errorf("the index answered otherwise than a container:\nindex     %s\ncontainer %s", rows, inContainer[c.heading])
				}
			})
		}
		t.Run(path+"/the standard results keep each value's type", func(t *testing.T) { standardResults(t) })
	}

	// The two checkouts' views are two (their registries are at other paths) and list the same scope graphs.
	ctx := context.Background()
	views := map[string]oxigraph.ViewState{}
	for _, root := range []string{f.ours.Root, copyRoot} {
		t.Setenv("COCKPIT_REPO_DIR", root) // it replaces the directory config.Load is given
		cfg, err := config.Load(ctx, root)
		must(t, err)
		ks, err := binaries.TrustKeys(cfg, "")
		must(t, err)
		d := oxigraph.Up(ctx, cfg)
		if d == nil {
			t.Fatal("the index daemon is not up")
		}
		slot, err := oxigraph.SlotFor(ctx, cfg, ks)
		must(t, err)
		st, err := d.ReadViewState(ctx, slot)
		must(t, err)
		views[root] = st
	}
	a, b := views[f.ours.Root], views[copyRoot]
	if a.Slot == b.Slot || len(a.Scopes) == 0 {
		t.Fatalf("the checkouts' views: %s and %s, %d scope graphs", a.Slot, b.Slot, len(a.Scopes))
	}
	for seed, g := range a.Scopes {
		if b.Scopes[seed] != g {
			t.Errorf("scope %s: the checkout lists %s, its copy %s; the same records under the same keys share a graph", seed, g, b.Scopes[seed])
		}
	}

	// A claim nobody here trusts is in neither dataset, whatever a query asks for.
	for dataset, q := range map[string]string{
		"claims":  `SELECT ?text { ?c <https://kton.dev/v/predicate> <http://purl.org/dc/terms/description> ; <https://kton.dev/v/lab/value> ?text }`,
		"nanopub": `SELECT ?text { GRAPH ?g { ?s <http://purl.org/dc/terms/description> ?o . ?o <https://kton.dev/v/lab/value> ?text } }`,
	} {
		a := sparqlAskIn(t, q, dataset)
		if texts := column(a, "text"); texts["said by a key nobody here trusts"] || len(texts) != 2 {
			t.Errorf("%s: want our two descriptions only: %v", dataset, a.Rows)
		}
	}
}

// The latest claim per subject is the latest of each template: a later claim of another template
// about the same subject (a comment after a decision) does not hide it, and of two claims of one
// template the later one answers (kton-review D1, T27 on #195).
func TestSparql_TheLatestPerSubjectIsPerTemplate(t *testing.T) {
	t.Setenv("COCKPIT_INDEX_DIR", t.TempDir())
	ctx := context.Background()
	r := testrepo.New(t)
	study := r.SeedScope(t, "study-af-2026")
	raw := testrepo.DefaultConfig()
	raw.Claims.AllowedTemplates = append(raw.Claims.AllowedTemplates, "describes")
	raw.Claims.Scopes = map[string]string{"study": study}
	raw.Query.Image = oxigraphImage
	r.WriteConfig(t, raw)
	r.Use(t)
	step := publishOne(t, r).FotonID
	say := func(template string, fields map[string]string) string {
		t.Helper()
		res, out, err := Say(ctx, nil, cockpit.SayRequest{Subject: step, Template: template, Scope: "study", Fields: fields})
		if err != nil || res.IsError {
			t.Fatalf("say %s: %v %s", template, err, errText(res))
		}
		return "https://kton.dev/o/" + hexOf(out.ClaimID)
	}
	say("working-on", map[string]string{"step": "first", "by-session": testrepo.SessionID})
	second := say("working-on", map[string]string{"step": "second", "by-session": testrepo.SessionID})
	described := say("describes", map[string]string{"value": "a comment after it"})

	a := sparqlAsk(t, docExamples(t)["The latest claim per subject in a scope"])
	claims := column(a, "claim")
	if len(a.Rows) != 2 || !claims[second] || !claims[described] {
		t.Errorf("want the later working-on and the describes, each its template's latest: %v", a.Rows)
	}
}
