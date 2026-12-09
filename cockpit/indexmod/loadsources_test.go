//go:build docker

package indexmod

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"kton.dev/plankton/core"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/source"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/index/oxigraph"
)

// A federation source's loads come along (ADR-017, section 6; comms cad061ea, MH 07.12.): a repository B
// loads a file, a repository A that reads B as a source answers from it, as one.

const sourceQuery = `SELECT ?g ?o WHERE { GRAPH ?g { <https://example.org/element1> <https://example.org/outcome> ?o } }`

// loadedSource is a reading repository a and a source repository b sharing one index; b has loaded
// rdf/x.ttl. Each cockpit is opened by its own directory.
func loadedSource(t *testing.T) (a, b *testrepo.Repo, hash string) {
	t.Helper()
	a = loadingRepo(t) // sets COCKPIT_INDEX_DIR; b shares the index
	b = testrepo.New(t)
	raw := testrepo.DefaultConfig()
	raw.Query.Image = oxigraphImage
	raw.Index.Kind = "oxigraph"
	raw.Index.Derived.Enabled = true
	b.WriteConfig(t, raw)
	t.Setenv("COCKPIT_REPO_DIR", "") // each cockpit by its own Start.Dir
	b.Write(t, "rdf/x.ttl", turtle)
	if _, err := Load(context.Background(), cockpit.New(cockpit.Start{Dir: b.Root}), LoadRequest{Files: []string{"rdf/x.ttl"}}); err != nil {
		t.Fatalf("b's load: %v", err)
	}
	return a, b, core.HashBytes([]byte(turtle))
}

// readFrom configures a's federation sources.
func readFrom(t *testing.T, a *testrepo.Repo, blocks ...map[string]any) {
	t.Helper()
	raw := a.Config(t).Raw
	raw.Federation.Sources = nil
	for _, blk := range blocks {
		var spec source.Spec
		b, _ := json.Marshal(blk)
		must(t, json.Unmarshal(b, &spec))
		raw.Federation.Sources = append(raw.Federation.Sources, spec)
	}
	a.WriteConfig(t, raw)
}

func askIn(t *testing.T, r *testrepo.Repo, q string) *cockpit.SparqlAnswer {
	t.Helper()
	ans, err := cockpit.New(cockpit.Start{Dir: r.Root}).Ask(context.Background(), cockpit.AskRequest{Query: "sparql", Sparql: q})
	if err != nil {
		t.Fatal(err)
	}
	return ans.Sparql
}

// The reproduction: B loads a file, A reads B (a directory source) and answers from it. B's --drop reaches A;
// a repository on the same machine that does not read B sees nothing of it.
func TestLoad_ADirSourcesLoadsComeAlong(t *testing.T) {
	a, b, hash := loadedSource(t)
	readFrom(t, a, map[string]any{"name": "b", "kind": "dir", "path": b.Root})
	ans := askIn(t, a, sourceQuery)
	want := "https://kton.dev/o/" + strings.TrimPrefix(hash, "sha256:")
	if len(ans.Rows) != 1 || ans.Rows[0]["g"] != want || ans.Rows[0]["o"] != "Covered" {
		t.Fatalf("a reading b: want b's loaded triple in graph %s, got %+v", want, ans.Rows)
	}
	l, err := LoadedGraphs(context.Background(), cockpit.New(cockpit.Start{Dir: a.Root}))
	must(t, err)
	if len(l.Loaded) != 1 || l.Loaded[0].Hash != hash {
		t.Errorf("a's load list: want b's graph, got %+v", l)
	}

	// A query run reads it as the index does, pinned by its hash (ADR-020 section 2).
	run, err := cockpit.New(cockpit.Start{Dir: a.Root}).Ask(context.Background(), cockpit.AskRequest{Query: "sparql", Sparql: sourceQuery, Reproducible: true})
	must(t, err)
	if run.Sparql.Run == nil || len(run.Sparql.Rows) != 1 || run.Sparql.LoadedGraphs != 1 {
		t.Errorf("a query run: want b's triple, read as a loaded graph, got %+v", run.Sparql)
	}

	// Another repository on the machine, which does not read b: nothing.
	c := testrepo.New(t)
	raw := testrepo.DefaultConfig()
	raw.Query.Image = oxigraphImage
	raw.Index.Kind = "oxigraph"
	raw.Index.Derived.Enabled = true
	c.WriteConfig(t, raw)
	if ans := askIn(t, c, sourceQuery); len(ans.Rows) != 0 {
		t.Errorf("a repository that reads no source sees another's loads: %+v", ans.Rows)
	}

	// b drops it: gone from a's answers too.
	must(t, DropLoaded(context.Background(), cockpit.New(cockpit.Start{Dir: b.Root}), hash))
	if ans := askIn(t, a, sourceQuery); len(ans.Rows) != 0 {
		t.Errorf("after b's drop: want nothing from b, got %+v", ans.Rows)
	}
}

// The same through a git source: B's load list is committed and pushed with the load, its file with B's own
// commit, and A reads B's clone.
func TestLoad_AGitSourcesLoadsComeAlong(t *testing.T) {
	a, b, hash := loadedSource(t)
	// b publishes the step that wrote the file: its record and the file are committed and pushed.
	b.Use(t)
	b.Write(t, "data/in.csv", "id\n1\n")
	if res, _, err := Publish(context.Background(), nil, cockpit.PublishRequest{Inputs: []string{"data/in.csv"}, Outputs: []string{"rdf/x.ttl"},
		Cmd: "cp data/in.csv /dev/null"}); err != nil || res.IsError {
		t.Fatalf("b's publish: %v %s", err, errText(res))
	}
	t.Setenv("COCKPIT_REPO_DIR", "")
	for _, f := range []string{".kton/loaded.json", "rdf/x.ttl"} {
		if out, err := exec.Command("git", "--git-dir", b.Origin, "show", "HEAD:"+f).CombinedOutput(); err != nil {
			t.Fatalf("%s is not in b's origin: %v\n%s", f, err, out)
		}
	}
	readFrom(t, a, map[string]any{"name": "b", "kind": "git", "url": b.Origin})
	ans := askIn(t, a, sourceQuery)
	if len(ans.Rows) != 1 || ans.Rows[0]["o"] != "Covered" || ans.Rows[0]["g"] != "https://kton.dev/o/"+strings.TrimPrefix(hash, "sha256:") {
		t.Fatalf("a reading b's clone: want b's loaded triple, got %+v", ans.Rows)
	}
}

// A source whose entry says "loads": false brings its records, never its loads.
func TestLoad_ASourceWithLoadsOffBringsNone(t *testing.T) {
	a, b, _ := loadedSource(t)
	readFrom(t, a, map[string]any{"name": "b", "kind": "dir", "path": b.Root, "loads": false})
	if ans := askIn(t, a, sourceQuery); len(ans.Rows) != 0 || ans.LoadedGraphs != 0 {
		t.Errorf("loads off: want nothing of b's loads, got %+v", ans)
	}
	l, err := LoadedGraphs(context.Background(), cockpit.New(cockpit.Start{Dir: a.Root}))
	must(t, err)
	if len(l.Loaded) != 0 || len(l.Missing) != 0 {
		t.Errorf("loads off: want an empty list, got %+v", l)
	}
}

// A source's file whose bytes no longer hash to what its list names is not loaded here, and is named, with
// the source, in the load list (SPEC §12.6). The index holds the graph for b all along; a does not see it.
func TestLoad_ASourcesChangedFileIsRefusedAndNamed(t *testing.T) {
	a, b, hash := loadedSource(t)
	must(t, os.WriteFile(filepath.Join(b.Root, "rdf", "x.ttl"), []byte(strings.Replace(turtle, "Covered", "Forged", 1)), 0o644))
	readFrom(t, a, map[string]any{"name": "b", "kind": "dir", "path": b.Root})
	ans := askIn(t, a, sourceQuery)
	if len(ans.Rows) != 0 || ans.LoadMissing != 1 {
		t.Errorf("a changed file of b: want no rows and one missing, got %+v", ans)
	}
	l, err := LoadedGraphs(context.Background(), cockpit.New(cockpit.Start{Dir: a.Root}))
	must(t, err)
	if len(l.Missing) != 1 || l.Missing[0].Hash != hash || l.Missing[0].Source != "b" || !strings.Contains(l.Missing[0].Why, "bytes changed") {
		t.Errorf("want b's file named as changed, got %+v", l)
	}
	if len(l.Loaded) != 0 {
		t.Errorf("want nothing loaded for a, got %+v", l.Loaded)
	}
}

// A source taken out of the configuration takes its graphs out of the reader's catalogue; the graph stays in
// the store while the source's own catalogue lists it.
func TestLoad_ARemovedSourcesGraphsLeave(t *testing.T) {
	a, b, hash := loadedSource(t)
	readFrom(t, a, map[string]any{"name": "b", "kind": "dir", "path": b.Root})
	if ans := askIn(t, a, sourceQuery); len(ans.Rows) != 1 {
		t.Fatalf("want b's triple first, got %+v", ans.Rows)
	}
	readFrom(t, a)
	if ans := askIn(t, a, sourceQuery); len(ans.Rows) != 0 {
		t.Errorf("source removed: want nothing of it, got %+v", ans.Rows)
	}
	ctx := context.Background()
	d, err := oxigraph.Ensure(ctx, a.Config(t))
	must(t, err)
	cats, err := d.SourceCatalogues(ctx, a.Root)
	must(t, err)
	l, err := d.LoadedIn(ctx, oxigraph.Catalogue{Root: a.Root, Source: "b"})
	must(t, err)
	if len(cats) != 0 || len(l) != 0 {
		t.Errorf("source removed: want its catalogue gone, got %v and %+v", cats, l)
	}
	own, err := d.Loaded(ctx, b.Root)
	must(t, err)
	if len(own) != 1 || own[0].Hash != hash {
		t.Errorf("b's own load: want it kept, got %+v", own)
	}
	if ans := askIn(t, b, sourceQuery); len(ans.Rows) != 1 {
		t.Errorf("b still answers from its load: %+v", ans.Rows)
	}
}

// A source's file is loaded under the reader's limits, not the source's: past index.derived.maxBytes or
// maxTriples it is not loaded, and counted.
func TestLoad_ASourcesFilesAreUnderTheReadersLimits(t *testing.T) {
	a, b, _ := loadedSource(t)
	readFrom(t, a, map[string]any{"name": "b", "kind": "dir", "path": b.Root})
	raw := a.Config(t).Raw
	small := int64(8)
	raw.Index.Derived.MaxBytes = small
	a.WriteConfig(t, raw)
	if ans := askIn(t, a, sourceQuery); len(ans.Rows) != 0 || ans.LoadMissing != 1 {
		t.Errorf("past a's maxBytes: want it not loaded and counted, got %+v", ans)
	}
	raw.Index.Derived.MaxBytes = 0
	raw.Index.Derived.MaxTriples = 1
	a.WriteConfig(t, raw)
	if ans := askIn(t, a, sourceQuery); len(ans.Rows) != 0 || ans.LoadMissing != 1 {
		t.Errorf("past a's maxTriples: want it not loaded and counted, got %+v", ans)
	}
	raw.Index.Derived.MaxTriples = 0
	a.WriteConfig(t, raw)
	if ans := askIn(t, a, sourceQuery); len(ans.Rows) != 1 {
		t.Errorf("within the limits: want b's triple, got %+v", ans)
	}
}

// A source's blob is judged where it leads, as a path is: a link in its content store to a file elsewhere on
// this machine is not read, though its bytes hash to what the list names (kton-review F1 on #413). The own
// content store is read the same way.
func TestLoad_ABlobLinkLeavingTheRepositoryIsNotRead(t *testing.T) {
	a, b, _ := loadedSource(t)
	const elsewhere = "<https://example.org/elsewhere> <https://example.org/outcome> \"from outside the source\" .\n"
	outside := filepath.Join(t.TempDir(), "outside.nt")
	must(t, os.WriteFile(outside, []byte(elsewhere), 0o644))
	h := core.HashBytes([]byte(elsewhere))
	hex := strings.TrimPrefix(h, "sha256:")
	link := func(r *testrepo.Repo) {
		dir := filepath.Join(r.Root, ".kton", "blobs", hex[:2])
		must(t, os.MkdirAll(dir, 0o755))
		must(t, os.Symlink(outside, filepath.Join(dir, hex)))
	}
	link(b)
	list := `{"loaded": [{"hash": "` + h + `", "from": "` + h + `", "mediaType": "application/n-triples"}]}`
	must(t, os.WriteFile(filepath.Join(b.Root, ".kton", "loaded.json"), []byte(list), 0o644))
	readFrom(t, a, map[string]any{"name": "b", "kind": "dir", "path": b.Root})
	q := `SELECT ?o WHERE { GRAPH ?g { <https://example.org/elsewhere> <https://example.org/outcome> ?o } }`
	if ans := askIn(t, a, q); len(ans.Rows) != 0 || ans.LoadMissing != 1 {
		t.Errorf("a source's blob linked outside it: want it not read and counted, got %+v", ans)
	}

	// The own content store: a load of the hash is refused.
	link(a)
	_, err := Load(context.Background(), cockpit.New(cockpit.Start{Dir: a.Root}), LoadRequest{Files: []string{h}, As: "application/n-triples"})
	if codeOf(err) != "path.denied" {
		t.Errorf("an own blob linked outside the repository: want path.denied, got %v", err)
	}
}

// Over the index, as over the union, a source that cannot be read is gone past (SPEC §9.8, SPEC §9.9): b is read
// once, its record and its loaded graph in a's answers; then b's directory is gone, and a's answers leave
// out both — the record and the loaded graph, not answered from the store's last read of them — and name b in
// unreadSources; b back, both are in the answers again and nothing is named.
func TestLoad_ASourceGoneIsLeftOutOfTheIndexsAnswerAndNamedUntilItIsBack(t *testing.T) {
	ctx := context.Background()
	a, b, _ := loadedSource(t)
	bc := b.Config(t)
	ac := a.Config(t)
	for _, k := range []string{testrepo.SessionID, testrepo.SessionID + "-claims"} {
		pub, err := os.ReadFile(filepath.Join(b.Root, ".kton", "keys", "self", k+".pub"))
		must(t, err)
		testrepo.TrustPub(t, ac, "peer", k, string(pub))
	}
	a.WriteConfig(t, ac.Raw)
	readFrom(t, a, map[string]any{"name": "b", "kind": "dir", "path": b.Root})
	b.Write(t, "data/in.csv", "id,value\n1,42\n")
	b.Write(t, "data/out.csv", "id,result\n1,84\n")
	pub, err := cockpit.New(cockpit.Start{Dir: bc.RepoRoot}).Publish(ctx, cockpit.PublishRequest{
		Inputs: []string{"data/in.csv"}, Outputs: []string{"data/out.csv"}, Cmd: "double data/in.csv > data/out.csv"})
	must(t, err)
	recordQuery := `ASK { <https://kton.dev/o/` + strings.TrimPrefix(pub.FotonID, "sha256:") + `> ?p ?o }`

	ask := func(q string) *cockpit.AskResult {
		t.Helper()
		res, err := cockpit.New(cockpit.Start{Dir: a.Root}).Ask(ctx, cockpit.AskRequest{Query: "sparql", Sparql: q})
		if err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		if !strings.HasPrefix(res.Sparql.Via, "index oxigraph") {
			t.Fatalf("not answered by the index: %s", res.Sparql.Via)
		}
		return res
	}
	whole := func(when string) {
		t.Helper()
		rec, load := ask(recordQuery), ask(sourceQuery)
		if rec.Sparql.Boolean == nil || !*rec.Sparql.Boolean || len(load.Sparql.Rows) != 1 {
			t.Fatalf("%s: want b's record and b's loaded triple, got %v and %v", when, rec.Sparql.Boolean, load.Sparql.Rows)
		}
		if len(rec.UnreadSources)+len(load.UnreadSources) != 0 {
			t.Fatalf("%s: nothing is unread, got %+v %+v", when, rec.UnreadSources, load.UnreadSources)
		}
	}
	whole("b read")

	// Gone two ways: the whole directory, and its registries only, its load list and files still there (so
	// only the answer, not the load list, can leave its loaded graph out).
	for _, gone := range []struct {
		what  string
		paths []string
	}{
		{"the directory", []string{b.Root}},
		{"its registries", []string{bc.PlanktonDir, bc.NektonDir}},
	} {
		for _, p := range gone.paths {
			must(t, os.Rename(p, p+".away"))
		}
		back := func() {
			for _, p := range gone.paths {
				_ = os.Rename(p+".away", p)
			}
		}
		t.Cleanup(back)
		for _, q := range []string{recordQuery, sourceQuery} {
			res := ask(q)
			if (res.Sparql.Boolean != nil && *res.Sparql.Boolean) || len(res.Sparql.Rows) != 0 {
				t.Errorf("%s of b gone: want nothing of b in the answer to %s, got %v %v", gone.what, q, res.Sparql.Boolean, res.Sparql.Rows)
			}
			if u := res.UnreadSources; len(u) != 1 || u[0].Name != "b" || u[0].Code != "source.unreadable" || !strings.Contains(u[0].Reason, "no registry") {
				t.Errorf("%s of b gone: want unreadSources naming b, got %+v", gone.what, u)
			}
		}
		back()
		whole("b back after " + gone.what + " was gone")
	}
}

// Without the index, a plain query narrowed to a source's loaded file reads it from the source's tree. Once the
// source cannot be read (its registries are gone) its tree still holds its load list and the file, and the answer
// leaves the file out as it does the source's records, naming the source (SPEC §9.9): not answered from the tree
// while the source is named unread.
func TestSparql_ANarrowedQueryLeavesAnUnreadSourcesLoadsOut(t *testing.T) {
	a, b, hash := loadedSource(t)
	bc := b.Config(t)
	b.Write(t, "data/in.csv", "id\n1\n")
	if _, err := cockpit.New(cockpit.Start{Dir: b.Root}).Publish(context.Background(), cockpit.PublishRequest{
		Inputs: []string{"data/in.csv"}, Outputs: []string{"rdf/x.ttl"}, Cmd: "cp data/in.csv /dev/null"}); err != nil {
		t.Fatalf("b's publish: %v", err)
	}
	readFrom(t, a, map[string]any{"name": "b", "kind": "dir", "path": b.Root})
	raw := a.Config(t).Raw
	raw.Index.Kind = "" // a container for each query: the union, narrowed
	a.WriteConfig(t, raw)
	ask := func() *cockpit.AskResult {
		t.Helper()
		res, err := cockpit.New(cockpit.Start{Dir: a.Root}).Ask(context.Background(),
			cockpit.AskRequest{Query: "sparql", Sparql: sourceQuery, Graphs: []string{hash}})
		if err != nil {
			t.Fatal(err)
		}
		if strings.HasPrefix(res.Sparql.Via, "index") {
			t.Fatalf("answered by the index: %s", res.Sparql.Via)
		}
		return res
	}
	if res := ask(); len(res.Sparql.Rows) != 1 || len(res.UnreadSources) != 0 {
		t.Fatalf("b read: want b's loaded triple and nothing unread, got %+v %+v", res.Sparql.Rows, res.UnreadSources)
	}

	for _, p := range []string{bc.PlanktonDir, bc.NektonDir} {
		must(t, os.Rename(p, p+".away"))
		t.Cleanup(func() { _ = os.Rename(p+".away", p) })
	}
	res := ask()
	if len(res.Sparql.Rows) != 0 {
		t.Errorf("b unread: want nothing of b's tree in the answer, got %+v", res.Sparql.Rows)
	}
	if u := res.UnreadSources; len(u) != 1 || u[0].Name != "b" || u[0].Code != "source.unreadable" {
		t.Errorf("b unread: want unreadSources naming b, got %+v", u)
	}
}
