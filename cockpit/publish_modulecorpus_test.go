package cockpit

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/module"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// The two modules whose Corpus hooks these tests drive, asked in this order (by name).
const (
	corpusHookA = "corpushook-a"
	corpusHookB = "corpushook-b"
)

// corpusHookPlan is what one hook answers.
type corpusHookPlan struct {
	entries []module.CorpusEntry
	err     error
}

var corpusHooks struct {
	sync.Mutex
	plans map[string]corpusHookPlan
	calls map[string]int
	asked []module.CorpusAsk
}

func init() {
	for _, name := range []string{corpusHookA, corpusHookB} {
		module.Register(module.Module{Name: name, Corpus: func(_ context.Context, ask module.CorpusAsk) ([]module.CorpusEntry, error) {
			corpusHooks.Lock()
			defer corpusHooks.Unlock()
			if corpusHooks.calls == nil {
				corpusHooks.calls = map[string]int{}
			}
			corpusHooks.calls[name]++
			corpusHooks.asked = append(corpusHooks.asked, ask)
			p := corpusHooks.plans[name]
			return slices.Clone(p.entries), p.err
		}})
	}
}

// planCorpusHooks sets what the hooks answer, clears their counts and catches what publish prints.
func planCorpusHooks(t *testing.T, plans map[string]corpusHookPlan) *bytes.Buffer {
	t.Helper()
	corpusHooks.Lock()
	corpusHooks.plans, corpusHooks.calls, corpusHooks.asked = plans, map[string]int{}, nil
	corpusHooks.Unlock()
	var printed bytes.Buffer
	was := corpusOut
	corpusOut = &printed
	t.Cleanup(func() {
		corpusOut = was
		corpusHooks.Lock()
		corpusHooks.plans, corpusHooks.calls, corpusHooks.asked = nil, map[string]int{}, nil
		corpusHooks.Unlock()
	})
	return &printed
}

func corpusHookCalls() (map[string]int, []module.CorpusAsk) {
	corpusHooks.Lock()
	defer corpusHooks.Unlock()
	calls := map[string]int{}
	for k, v := range corpusHooks.calls {
		calls[k] = v
	}
	return calls, slices.Clone(corpusHooks.asked)
}

// corpusHookRepo is a repository with one record to stand on, whose configuration names both hook modules
// in claims.allowedModules.
func corpusHookRepo(t *testing.T) (*testrepo.Repo, PublishResult) {
	t.Helper()
	r := testrepo.New(t)
	r.Use(t)
	basis := publishOne(t, r)
	raw := r.Config(t).Raw
	raw.Claims.AllowedModules = []string{corpusHookA, corpusHookB}
	r.WriteConfig(t, raw)
	r.Write(t, "data/derived.csv", "built on the above\n")
	return r, basis
}

func derivedRequest() PublishRequest {
	return PublishRequest{Inputs: []string{"data/out.csv"}, Outputs: []string{"data/derived.csv"}, Cmd: "derive from data/out.csv"}
}

func recordedCorpus(t *testing.T, id string) []string {
	t.Helper()
	f, err := New(Start{}).Foton(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return f.Corpus
}

// Without a corpus given, publish asks the Corpus hooks of the modules claims.allowedModules names, by name,
// and signs what they propose: each entry once (the first module's wins), printed before signing as
// `corpus: <id> (<module>: <says>)` and answered with its module, rule and text; the record holds the ids
// alone. A module the configuration does not name is not asked (ADR-032, SPEC §7.1).
func TestPublish_AModuleProposesTheCorpusWhenNoneIsGiven(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	basis := publishOne(t, r)
	iri1, iri2 := "https://example.org/basis/1", "https://example.org/basis/2"
	printed := planCorpusHooks(t, map[string]corpusHookPlan{
		corpusHookA: {entries: []module.CorpusEntry{
			{ID: basis.FotonID, Rule: "based-on", Says: "data/out.csv was based on it"},
			{ID: iri1, Rule: "based-on", Says: "the paper"},
		}},
		corpusHookB: {entries: []module.CorpusEntry{
			{ID: basis.FotonID, Rule: "other", Says: "the same record again"},
			{ID: iri2, Rule: "cited"},
		}},
	})
	r.Write(t, "data/derived.csv", "built on the above\n")
	ctx := context.Background()

	// Not named in claims.allowedModules: not asked, nothing proposed.
	plain, err := New(Start{}).Publish(ctx, derivedRequest())
	if err != nil {
		t.Fatal(err)
	}
	if calls, _ := corpusHookCalls(); len(calls) != 0 || len(plain.CorpusFrom) != 0 || printed.Len() != 0 {
		t.Fatalf("modules claims.allowedModules does not name were asked: %v %+v %q", calls, plain.CorpusFrom, printed)
	}
	if got := recordedCorpus(t, plain.FotonID); len(got) != 0 {
		t.Fatalf("a corpus nobody proposed was recorded: %v", got)
	}

	raw := r.Config(t).Raw
	raw.Claims.AllowedModules = []string{corpusHookB, corpusHookA}
	r.WriteConfig(t, raw)
	r.Write(t, "data/derived.csv", "built on the above, again\n")
	out, err := New(Start{}).Publish(ctx, derivedRequest())
	if err != nil {
		t.Fatal(err)
	}
	want := []CorpusSource{
		{ID: basis.FotonID, Module: corpusHookA, Rule: "based-on", Says: "data/out.csv was based on it"},
		{ID: iri1, Module: corpusHookA, Rule: "based-on", Says: "the paper"},
		{ID: iri2, Module: corpusHookB, Rule: "cited"},
	}
	if !slices.Equal(out.CorpusFrom, want) {
		t.Errorf("corpusFrom %+v, want %+v", out.CorpusFrom, want)
	}
	if got := recordedCorpus(t, out.FotonID); !slices.Equal(got, []string{basis.FotonID, iri1, iri2}) {
		t.Errorf("the recorded corpus: %v", got)
	}
	wantPrinted := "corpus: data/out.csv was based on it · " + basis.FotonID[:15] + " (corpushook-a)\n" +
		"corpus: the paper · " + iri1 + " (corpushook-a)\n" +
		"corpus: " + iri2 + " (corpushook-b)\n"
	if printed.String() != wantPrinted {
		t.Errorf("printed %q, want %q", printed.String(), wantPrinted)
	}
	calls, asked := corpusHookCalls()
	if calls[corpusHookA] != 1 || calls[corpusHookB] != 1 {
		t.Errorf("each module is asked once: %v", calls)
	}
	wantAsk := module.CorpusAsk{Root: r.Config(t).RepoRoot, Cmd: "derive from data/out.csv", Inputs: []string{"data/out.csv"}, Outputs: []string{"data/derived.csv"}}
	for _, a := range asked {
		if a.Root != wantAsk.Root || a.Cmd != wantAsk.Cmd || !slices.Equal(a.Inputs, wantAsk.Inputs) || !slices.Equal(a.Outputs, wantAsk.Outputs) {
			t.Errorf("asked %+v, want %+v", a, wantAsk)
		}
	}

	// Through the MCP handler the answer carries them too.
	r.Write(t, "data/derived.csv", "built on the above, a third time\n")
	res, mout, err := Publish(ctx, nil, derivedRequest())
	if err != nil || res.IsError {
		t.Fatalf("cockpit_publish: %v %s", err, errText(res))
	}
	if !slices.Equal(mout.CorpusFrom, want) {
		t.Errorf("cockpit_publish corpusFrom %+v, want %+v", mout.CorpusFrom, want)
	}
}

// A corpus given by the caller is signed as given: the hooks are not asked and nothing is added or removed;
// noModuleCorpus changes nothing about it (ADR-032).
func TestPublish_AGivenCorpusWinsOverTheModules(t *testing.T) {
	r, basis := corpusHookRepo(t)
	printed := planCorpusHooks(t, map[string]corpusHookPlan{
		corpusHookA: {entries: []module.CorpusEntry{{ID: "https://example.org/proposed", Says: "proposed"}}},
	})
	ctx := context.Background()
	for _, off := range []bool{false, true} {
		r.Write(t, "data/derived.csv", "given "+map[bool]string{false: "a", true: "b"}[off]+"\n")
		in := derivedRequest()
		in.Corpus, in.NoModuleCorpus = []string{basis.FotonID}, off
		out, err := New(Start{}).Publish(ctx, in)
		if err != nil {
			t.Fatal(err)
		}
		if calls, _ := corpusHookCalls(); len(calls) != 0 {
			t.Errorf("noModuleCorpus=%v: a hook was asked though a corpus was given: %v", off, calls)
		}
		if got := recordedCorpus(t, out.FotonID); !slices.Equal(got, []string{basis.FotonID}) {
			t.Errorf("noModuleCorpus=%v: the recorded corpus %v, want the one given", off, got)
		}
		if len(out.CorpusFrom) != 0 || printed.Len() != 0 {
			t.Errorf("noModuleCorpus=%v: a given corpus is answered as a module's: %+v %q", off, out.CorpusFrom, printed)
		}
	}
}

// noModuleCorpus signs exactly the corpus given, none without one: the hooks are not asked, in Go and over
// the MCP wire (ADR-032).
func TestPublish_NoModuleCorpusSignsNoCorpus(t *testing.T) {
	r, _ := corpusHookRepo(t)
	planCorpusHooks(t, map[string]corpusHookPlan{
		corpusHookA: {entries: []module.CorpusEntry{{ID: "https://example.org/proposed"}}},
	})
	in := derivedRequest()
	in.NoModuleCorpus = true
	out, err := New(Start{}).Publish(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	if got := recordedCorpus(t, out.FotonID); len(got) != 0 || len(out.CorpusFrom) != 0 {
		t.Errorf("noModuleCorpus: recorded %v, answered %+v", got, out.CorpusFrom)
	}

	r.Write(t, "data/derived.csv", "over the wire\n")
	cs := newTestServerAndClient(t)
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "cockpit_publish", Arguments: map[string]any{
		"inputs": []string{"data/out.csv"}, "outputs": []string{"data/derived.csv"}, "cmd": "derive from data/out.csv", "noModuleCorpus": true,
	}})
	if err != nil || res.IsError {
		t.Fatalf("cockpit_publish noModuleCorpus: %v %s", err, errText(res))
	}
	b, _ := json.Marshal(res.StructuredContent)
	var wire PublishResult
	if err := json.Unmarshal(b, &wire); err != nil {
		t.Fatal(err)
	}
	if got := recordedCorpus(t, wire.FotonID); len(got) != 0 || len(wire.CorpusFrom) != 0 {
		t.Errorf("cockpit_publish noModuleCorpus: recorded %v, answered %+v", got, wire.CorpusFrom)
	}
	if calls, _ := corpusHookCalls(); len(calls) != 0 {
		t.Errorf("noModuleCorpus: a hook was asked: %v", calls)
	}
}

// A hook that refuses stops the publish before anything is written, with its code and reason; one that
// fails otherwise is refused as module.corpus naming the module; an entry a module proposes is checked as a
// hand-given one (argument, naming the entry and the module), and so is its text (one line). Nothing is
// committed or written in any case (ADR-032).
func TestPublish_AModulesRefusalOrErrorStopsThePublish(t *testing.T) {
	r, _ := corpusHookRepo(t)
	ctx := context.Background()
	head := r.HeadSHA(t)
	tree := r.Git(t, "status", "--porcelain", "--untracked-files=all")
	ambiguous := &Refusal{Code: "basis.ambiguous", Reason: "two candidates for data/out.csv: sha256:aa… and sha256:bb…; name one with --corpus"}
	cases := []struct {
		name         string
		plans        map[string]corpusHookPlan
		code, reason string
		notAsked     string
	}{
		{"a refusal", map[string]corpusHookPlan{corpusHookA: {err: ambiguous}}, ambiguous.Code, ambiguous.Reason, corpusHookB},
		{"a refusal wrapped", map[string]corpusHookPlan{corpusHookA: {err: errors.Join(errors.New("asking"), ambiguous)}}, ambiguous.Code, ambiguous.Reason, corpusHookB},
		{"an error", map[string]corpusHookPlan{corpusHookB: {err: errors.New("the index is unreadable")}}, "module.corpus", "the module corpushook-b could not propose a corpus: the index is unreadable", ""},
		{"a malformed entry", map[string]corpusHookPlan{corpusHookA: {entries: []module.CorpusEntry{{ID: "sha256:1234"}}}}, "argument", `corpus entry "sha256:1234" the module corpushook-a proposed is not a whole id`, corpusHookB},
		{"an empty entry", map[string]corpusHookPlan{corpusHookB: {entries: []module.CorpusEntry{{ID: "https://example.org/ok"}, {ID: ""}}}}, "argument", `corpus entry "" the module corpushook-b proposed`, ""},
		{"a text of two lines", map[string]corpusHookPlan{corpusHookA: {entries: []module.CorpusEntry{{ID: "https://example.org/ok", Says: "one\ntwo"}}}}, "module.corpus", "not one line", corpusHookB},
	}
	for _, tc := range cases {
		printed := planCorpusHooks(t, tc.plans)
		_, err := New(Start{}).Publish(ctx, derivedRequest())
		var ref *Refusal
		if !errors.As(err, &ref) || ref.Code != tc.code || !strings.Contains(ref.Reason, tc.reason) {
			t.Errorf("%s: want %s %q, got %v", tc.name, tc.code, tc.reason, err)
		}
		if calls, _ := corpusHookCalls(); tc.notAsked != "" && calls[tc.notAsked] != 0 {
			t.Errorf("%s: %s was asked after the publish was stopped", tc.name, tc.notAsked)
		}
		if printed.Len() != 0 {
			t.Errorf("%s: a stopped publish printed entries: %q", tc.name, printed)
		}
		if got := r.HeadSHA(t); got != head {
			t.Errorf("%s: a refused publish committed: HEAD %s, was %s", tc.name, got, head)
		}
		if _, err := os.Stat(filepath.Join(r.Root, "corpus")); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s: a refused publish wrote a corpus manifest: %v", tc.name, err)
		}
		if st := r.Git(t, "status", "--porcelain", "--untracked-files=all"); st != tree {
			t.Errorf("%s: a refused publish changed the working tree:\n%s\nwas:\n%s", tc.name, st, tree)
		}
	}
	// Through the MCP handler the refusal is the same.
	planCorpusHooks(t, map[string]corpusHookPlan{corpusHookA: {err: ambiguous}})
	res, _, err := Publish(ctx, nil, derivedRequest())
	if err != nil || !res.IsError || !strings.Contains(errText(res), ambiguous.Reason) {
		t.Errorf("cockpit_publish with a refusing hook: %v %s", err, errText(res))
	}
}
