package cli

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/gitmick/ktonpkg/scope"
	"kton.dev/plankton/core"
	pregistry "kton.dev/plankton/registry"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/cockpit/workflowmod"
)

// rangedRepo installs the workflow ranged: one step that reads the folder hole range with git and writes the
// range's commits to log.txt, beside a file hole note and a parameter hole label. Its steps run on the host,
// and ADR-030's history is committed on top.
func rangedRepo(t *testing.T) (*testrepo.Repo, testrepo.RangeHistory) {
	t.Helper()
	r := testrepo.New(t)
	raw := testrepo.DefaultConfig()
	raw.Execution = hostExecution
	r.WriteConfig(t, raw)
	r.Use(t)
	src := t.TempDir()
	write := func(p, s string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(filepath.Join(src, p)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(src, p), []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ray, _ := json.Marshal(map[string]any{"name": "ranged", "steps": []any{map[string]any{
		"id": "read", "protocol": map[string]any{"command": map[string]string{"args": "sh\n<command-file>"}},
		"params": map[string]string{"label": "hole:label"},
		"inputs": []any{
			map[string]string{"slot": "read.sh", "path": "steps/read.sh", "variable": "command-file"},
			map[string]string{"slot": "range/", "from": "hole:range"},
			map[string]string{"slot": "note.txt", "from": "hole:note"},
		},
		"outputs": []string{"log.txt"},
	}}, "holes": []any{
		map[string]any{"name": "range", "step": "read", "slot": "range/", "type": "dir", "required": true, "default": "testdata/range/"},
		map[string]any{"name": "note", "step": "read", "slot": "note.txt", "type": "file", "required": false, "default": "testdata/note.txt"},
		map[string]any{"name": "label", "step": "read", "param": "label", "type": "string"},
	}})
	write("ray.json", string(ray))
	// The range is exactly the commits reachable from range and from no boundary commit (ADR-030 item 2).
	write("steps/read.sh", "git --git-dir=range log --format=%H range --not --glob='refs/range/boundary/*' > log.txt\n"+
		"git --git-dir=range fsck --full >/dev/null 2>&1 || echo fsck-failed >> log.txt\n")
	write("testdata/range/README", "no range\n")
	write("testdata/note.txt", "note\n")
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pkg := filepath.Join(t.TempDir(), "ranged")
	if _, _, err := scope.BuildVerticle(pkg, "ranged", "1", src, key, scope.Options{}); err != nil {
		t.Fatal(err)
	}
	if _, err := workflowmod.Install(context.Background(), cockpit.New(cockpit.Start{}), workflowmod.InstallRequest{Path: pkg, Allow: true}); err != nil {
		t.Fatal(err)
	}
	return r, r.MakeRangeHistory(t)
}

// rangeOf is the binding of a range.
func rangeOf(h testrepo.RangeHistory) string { return "range:" + h.Since + ".." + h.Commit }

// A folder hole bound to range:<since>..<C> through `workflow run --bind` is given the range as a shallow bare
// repository: the step, on the host, reads it with git alone and finds exactly the range, and its record names
// every file of the slot by hash (ADR-030, SPEC §7.5, SPEC §10.5).
func TestWorkflowRun_ARangeBindsAFolderHoleAndTheStepReadsIt(t *testing.T) {
	r, h := rangedRepo(t)
	out, code := r.Cockpit(t, "workflow", "run", "ranged", "--bind", "range="+rangeOf(h), "--bind", "label=x", "--dir", "work/r1", "--json")
	if code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	var res workflowmod.WorkflowRunResult
	if err := json.Unmarshal([]byte(out), &res); err != nil || len(res.Steps) != 1 {
		t.Fatalf("%v:\n%s", err, out)
	}
	if res.Bindings["range"] != rangeOf(h) {
		t.Errorf("the run's bindings name %q, want the range as given", res.Bindings["range"])
	}
	log, err := os.ReadFile(filepath.Join(r.Root, "work", "r1", "read", "log.txt"))
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Fields(string(log))
	slices.Sort(got)
	if !slices.Equal(got, h.Range) {
		t.Errorf("the step's log: want exactly the range %v, got %v", h.Range, got)
	}

	cfg := r.Config(t)
	reg, err := pregistry.Open(cfg.PlanktonDir)
	if err != nil {
		t.Fatal(err)
	}
	f, ok := reg.Foton(res.Steps[0].FotonID)
	if !ok {
		t.Fatalf("the step %s is not in the registry", res.Steps[0].FotonID)
	}
	inputs := map[string]string{}
	for _, in := range f.Inputs {
		inputs[in.Path] = in.Hash
	}
	slot := path.Join("work", "r1", "read", "range")
	var files int
	err = filepath.WalkDir(filepath.Join(r.Root, filepath.FromSlash(slot)), func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(r.Root, p)
		b, _ := os.ReadFile(p)
		files++
		if inputs[filepath.ToSlash(rel)] != core.HashBytes(b) {
			t.Errorf("the record does not name %s by its hash", rel)
		}
		return nil
	})
	if err != nil || files < 8 {
		t.Fatalf("the slot: %d files, %v", files, err)
	}
	for _, p := range []string{"shallow", "HEAD", "config", "refs/heads/range", "refs/range/since", "refs/range/boundary/" + h.Since, "refs/range/boundary/" + h.Base} {
		if _, ok := inputs[path.Join(slot, p)]; !ok {
			t.Errorf("the record names no input %s", p)
		}
	}
}

// A range binds a folder hole only, of two full hashes naming a range of this checkout; anything else is
// refused workflow.range before anything is staged or journaled (ADR-030 items 1 and 3).
func TestWorkflowRun_ARangeIsRefusedBeforeAnythingIsStaged(t *testing.T) {
	r, h := rangedRepo(t)
	missing := strings.Repeat("ab", 20)
	for name, b := range map[string]map[string]string{
		"a file hole":      {"range": "testdata/range", "note": rangeOf(h)},
		"a parameter hole": {"range": "testdata/range", "label": rangeOf(h)},
		"a short hash":     {"range": "range:" + h.Since[:12] + ".." + h.Commit},
		"a ref":            {"range": "range:" + h.Since + "..main"},
		"no ..":            {"range": "range:" + h.Since},
		"a missing commit": {"range": "range:" + h.Since + ".." + missing},
		"not an ancestor":  {"range": "range:" + h.Commit + ".." + h.Since},
		"an empty range":   {"range": "range:" + h.Commit + ".." + h.Commit},
	} {
		if b["label"] == "" {
			b["label"] = "x"
		}
		dir := "work/" + strings.ReplaceAll(name, " ", "-")
		_, err := workflowmod.WorkflowRun(context.Background(), cockpit.New(cockpit.Start{}),
			workflowmod.WorkflowRunRequest{Name: "ranged", Bindings: b, Dir: dir})
		var ref *cockpit.Refusal
		if !errors.As(err, &ref) || ref.Code != "workflow.range" {
			t.Errorf("%s: want refused workflow.range, got %v", name, err)
			continue
		}
		if _, err := os.Stat(filepath.Join(r.Root, filepath.FromSlash(dir))); !os.IsNotExist(err) {
			t.Errorf("%s: a refused run left %s", name, dir)
		}
	}
	runs, err := workflowmod.ListRuns(context.Background(), cockpit.New(cockpit.Start{}), workflowmod.RunListRequest{})
	if err != nil || len(runs.Runs) != 0 {
		t.Errorf("refused runs reached the jobs journal: %+v %v", runs, err)
	}
}

// A declared MCP tool binds its folder input to a range like --bind does, and a file input bound to one is
// refused: the form is read by workflowmod, so every transport takes it alike (ADR-030 item 1).
func TestMCP_ADeclaredToolTakesARangeForAFolderOnly(t *testing.T) {
	r := verticleRepoWith(t, "", hostExecution)
	h := r.MakeRangeHistory(t)
	cs := connect(t, mcpOptions{runs: true})
	if _, why := callTool(t, cs, "greet", map[string]any{"who": rangeOf(h)}); !strings.Contains(why, "a range binds a folder hole only") {
		t.Errorf("a file input bound to a range: want refused, got %q", why)
	}
	out, why := callTool(t, cs, "greet", map[string]any{"who": "data/ada.txt", "folder": rangeOf(h)})
	if why != "" {
		t.Fatalf("a folder input bound to a range: %s", why)
	}
	b, _ := json.Marshal(out)
	if !strings.Contains(string(b), rangeOf(h)) {
		t.Errorf("want the run to name the range it was given: %s", b)
	}
}
