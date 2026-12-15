package cli

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/module"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/corpustest"
)

// withCorpusModules builds the cockpit as the tests' build is (internal/devbuild/cockpit), with internal/corpustest's two modules linked,
// into the repository's own bin, names both in claims.allowedModules, and returns a function that sets
// what their hooks answer and one that reads which hooks were asked.
func withCorpusModules(t *testing.T, r *testrepo.Repo) (plan func(map[string]corpustest.Plan), asked func() []string) {
	t.Helper()
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	orig := filepath.Join(root, "internal", "devbuild", "cockpit", "main.go")
	b, err := os.ReadFile(orig)
	if err != nil {
		t.Fatal(err)
	}
	const anchor = "\t_ \"github.com/kton-protocol/kton-cockpit/cockpit/tool\"\n"
	if !strings.Contains(string(b), anchor) {
		t.Fatalf("internal/devbuild/cockpit/main.go no longer imports %s", strings.TrimSpace(anchor))
	}
	src := strings.Replace(string(b), anchor, anchor+"\t_ \"github.com/kton-protocol/kton-cockpit/internal/corpustest\"\n", 1)
	dir := t.TempDir()
	main := filepath.Join(dir, "main.go")
	overlay := filepath.Join(dir, "overlay.json")
	if err := os.WriteFile(main, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(overlay, []byte(`{"Replace":{"`+filepath.ToSlash(orig)+`":"`+filepath.ToSlash(main)+`"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	build := exec.Command("go", "build", "-overlay", overlay, "-o", filepath.Join(r.Bin, "cockpit"), "./internal/devbuild/cockpit")
	build.Dir = root
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("building the cockpit with the corpus test modules: %v\n%s", err, out)
	}
	raw := r.Config(t).Raw
	raw.Claims.AllowedModules = []string{corpustest.First, corpustest.Second}
	r.WriteConfig(t, raw)

	plans := filepath.Join(dir, "plans.json")
	t.Setenv(corpustest.Env, plans)
	plan = func(p map[string]corpustest.Plan) {
		t.Helper()
		b, err := json.Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(plans, b, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(plans + ".calls"); err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
	}
	asked = func() []string {
		t.Helper()
		b, err := os.ReadFile(plans + ".calls")
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			t.Fatal(err)
		}
		return strings.Split(strings.TrimSpace(string(b)), "\n")
	}
	return plan, asked
}

func recordedCorpusOf(t *testing.T, id string) []string {
	t.Helper()
	f, err := cockpit.New(cockpit.Start{}).Foton(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return f.Corpus
}

// `cockpit publish` with no --corpus signs what the linked modules claims.allowedModules names propose,
// each entry once: it prints every entry on stderr before it signs, and --json answers them with their
// module, rule and text (corpusFrom). --corpus is signed as given and --no-module-corpus signs none; the
// hooks are not asked in either case, nor for the JSON argument's noModuleCorpus (ADR-032, SPEC §7.1).
func TestShellPublish_SignsAndPrintsWhatAModuleProposes(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	plan, asked := withCorpusModules(t, r)
	basis := "sha256:" + strings.Repeat("ab", 32)
	iri := "https://example.org/basis/cli"
	proposals := map[string]corpustest.Plan{
		corpustest.First:  {Entries: []module.CorpusEntry{{ID: basis, Rule: "based-on", Says: "data/in.csv was based on it"}}},
		corpustest.Second: {Entries: []module.CorpusEntry{{ID: basis, Rule: "again"}, {ID: iri, Rule: "cited", Says: "the paper"}}},
	}
	r.Write(t, "data/in.csv", "a\n1\n")
	publish := func(content string, extra ...string) (stdout, stderr string, code int) {
		t.Helper()
		r.Write(t, "work/out.csv", content)
		args := append([]string{"publish", "--in", "data/in.csv", "--out", "work/out.csv"}, extra...)
		return r.CockpitSplit(t, append(args, "--", "iq", "check")...)
	}

	plan(proposals)
	stdout, stderr, code := publish("a\n2\n", "--json")
	if code != 0 {
		t.Fatalf("publish --json: exit %d\n%s\n%s", code, stdout, stderr)
	}
	var out cockpit.PublishResult
	if err := json.Unmarshal([]byte(stdout), &out); err != nil {
		t.Fatalf("publish --json is not one JSON document: %v\n%s", err, stdout)
	}
	want := []cockpit.CorpusSource{
		{ID: basis, Module: corpustest.First, Rule: "based-on", Says: "data/in.csv was based on it"},
		{ID: iri, Module: corpustest.Second, Rule: "cited", Says: "the paper"},
	}
	if !slices.Equal(out.CorpusFrom, want) {
		t.Errorf("corpusFrom %+v, want %+v", out.CorpusFrom, want)
	}
	for _, line := range []string{"corpus: data/in.csv was based on it · " + basis[:15] + " (corpustest-a)\n", "corpus: the paper · " + iri + " (corpustest-b)\n"} {
		if !strings.Contains(stderr, line) {
			t.Errorf("stderr does not print %q:\n%s", line, stderr)
		}
	}
	if strings.Count(stderr, "corpus: ") != 2 {
		t.Errorf("each entry is printed once:\n%s", stderr)
	}
	if got := recordedCorpusOf(t, out.FotonID); !slices.Equal(got, []string{basis, iri}) {
		t.Errorf("the recorded corpus %v", got)
	}
	if got := asked(); !slices.Equal(got, []string{corpustest.First + " iq check", corpustest.Second + " iq check"}) {
		t.Errorf("asked %v, want both modules once, by name", got)
	}

	// The plain form prints them as well.
	plan(proposals)
	if _, stderr, code := publish("a\n3\n"); code != 0 || !strings.Contains(stderr, "corpus: the paper · "+iri+" (corpustest-b)") {
		t.Errorf("plain publish: exit %d, stderr:\n%s", code, stderr)
	}

	// --corpus wins: not asked, only what was given.
	plan(proposals)
	stdout, stderr, code = publish("a\n4\n", "--corpus", "https://example.org/given", "--json")
	if code != 0 {
		t.Fatalf("publish --corpus: exit %d\n%s\n%s", code, stdout, stderr)
	}
	out = cockpit.PublishResult{}
	if err := json.Unmarshal([]byte(stdout), &out); err != nil {
		t.Fatal(err)
	}
	if got := recordedCorpusOf(t, out.FotonID); !slices.Equal(got, []string{"https://example.org/given"}) || len(out.CorpusFrom) != 0 || len(asked()) != 0 || strings.Contains(stderr, "corpus: ") {
		t.Errorf("--corpus: recorded %v, corpusFrom %+v, asked %v, stderr %s", got, out.CorpusFrom, asked(), stderr)
	}

	// --no-module-corpus: not asked, no corpus.
	plan(proposals)
	stdout, stderr, code = publish("a\n5\n", "--no-module-corpus", "--json")
	if code != 0 {
		t.Fatalf("publish --no-module-corpus: exit %d\n%s\n%s", code, stdout, stderr)
	}
	out = cockpit.PublishResult{}
	if err := json.Unmarshal([]byte(stdout), &out); err != nil {
		t.Fatal(err)
	}
	if got := recordedCorpusOf(t, out.FotonID); len(got) != 0 || len(out.CorpusFrom) != 0 || len(asked()) != 0 || strings.Contains(stderr, "corpus: ") {
		t.Errorf("--no-module-corpus: recorded %v, corpusFrom %+v, asked %v, stderr %s", got, out.CorpusFrom, asked(), stderr)
	}

	// The JSON argument takes noModuleCorpus.
	plan(proposals)
	r.Write(t, "work/out.csv", "a\n6\n")
	stdout, stderr, code = r.CockpitSplit(t, "publish", `{"inputs":["data/in.csv"],"outputs":["work/out.csv"],"cmd":"iq check","noModuleCorpus":true}`)
	if code != 0 {
		t.Fatalf("publish '{…noModuleCorpus…}': exit %d\n%s\n%s", code, stdout, stderr)
	}
	out = cockpit.PublishResult{}
	if err := json.Unmarshal([]byte(stdout), &out); err != nil {
		t.Fatal(err)
	}
	if got := recordedCorpusOf(t, out.FotonID); len(got) != 0 || len(asked()) != 0 {
		t.Errorf("noModuleCorpus in JSON: recorded %v, asked %v", got, asked())
	}
}

// A hook's refusal stops `cockpit publish` (exit 2) with its code and reason, another error is refused
// naming the module, and a malformed entry is refused as a hand-given one is; nothing is committed
// (ADR-032).
func TestShellPublish_AModulesRefusalStopsIt(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	plan, _ := withCorpusModules(t, r)
	r.Write(t, "data/in.csv", "a\n1\n")
	r.Write(t, "work/out.csv", "a\n2\n")
	head := r.HeadSHA(t)
	reason := "two candidates for data/in.csv: sha256:aa… and sha256:bb…; name one with --corpus"
	for _, tc := range []struct {
		name         string
		plans        map[string]corpustest.Plan
		code, reason string
	}{
		{"a refusal", map[string]corpustest.Plan{corpustest.First: {Refuse: &cockpit.Refusal{Code: "basis.ambiguous", Reason: reason}}}, "basis.ambiguous", reason},
		{"an error", map[string]corpustest.Plan{corpustest.Second: {Fail: "the index is unreadable"}}, "module.corpus", "the module corpustest-b could not propose a corpus: the index is unreadable"},
		{"a malformed entry", map[string]corpustest.Plan{corpustest.First: {Entries: []module.CorpusEntry{{ID: "abc"}}}}, "argument", `corpus entry "abc" the module corpustest-a proposed is not a whole id`},
	} {
		plan(tc.plans)
		stdout, stderr, code := r.CockpitSplit(t, "publish", "--in", "data/in.csv", "--out", "work/out.csv", "--json", "--", "iq", "check")
		var ref cockpit.Refusal
		if err := json.Unmarshal([]byte(stdout), &ref); err != nil || code != 2 || ref.Code != tc.code || !strings.Contains(ref.Reason, tc.reason) {
			t.Errorf("%s: want exit 2, %s %q; exit %d\n%s\n%s", tc.name, tc.code, tc.reason, code, stdout, stderr)
		}
		if got := r.HeadSHA(t); got != head {
			t.Errorf("%s: a refused publish committed: HEAD %s, was %s", tc.name, got, head)
		}
	}
}
