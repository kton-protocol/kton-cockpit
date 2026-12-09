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
	"github.com/kton-protocol/kton-cockpit/cockpit/backend"
	gitbackend "github.com/kton-protocol/kton-cockpit/cockpit/backend/git"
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
	// The record names every file of the slot by the hash the range's writer gives it: written again from
	// the range alone, the files are the ones the step was given (ADR-030 item 8).
	slot := path.Join("work", "r1", "read", "range")
	again := filepath.Join(t.TempDir(), "range")
	if err := (gitbackend.Backend{}).WriteRange(context.Background(), backend.Repo{Dir: r.Root}, h.Since, h.Commit, again); err != nil {
		t.Fatal(err)
	}
	var files int
	err = filepath.WalkDir(again, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(again, p)
		b, _ := os.ReadFile(p)
		files++
		if got := inputs[path.Join(slot, filepath.ToSlash(rel))]; got != core.HashBytes(b) {
			t.Errorf("the record names %s as %q, the writer gives %s", rel, got, core.HashBytes(b))
		}
		return nil
	})
	if err != nil || files != 7 { // the pack, its index, HEAD, config, packed-refs, refs/heads/range, shallow
		t.Fatalf("the range written again: %d files, %v", files, err)
	}
	var named int
	for p := range inputs {
		if strings.HasPrefix(p, slot+"/") {
			named++
		}
	}
	if named != files {
		t.Errorf("the record names %d files of the slot, the range has %d", named, files)
	}

	// The pack and its index are recorded, not committed, and gone from the work tree; the refs, shallow, HEAD and
	// config are committed, so the record names the range a reader writes the pack again from (kton-review on #531).
	tracked := r.Git(t, "ls-files", "--", "work/r1")
	if strings.Contains(tracked, "/objects/") || strings.Contains(tracked, ".range") {
		t.Errorf("the range's pack was committed:\n%s", tracked)
	}
	for _, want := range []string{"range/packed-refs", "range/refs/heads/range", "range/shallow"} {
		if !strings.Contains(tracked, want) {
			t.Errorf("%s is not committed: the record would not name the range:\n%s", want, tracked)
		}
	}
	if got := r.Git(t, "show", "HEAD:work/r1/read/range/packed-refs"); !strings.Contains(got+"\n", h.Since+" refs/range/since\n") {
		t.Errorf("the committed packed-refs does not name since %s:\n%s", h.Since, got)
	}
	if st := r.Git(t, "status", "--porcelain", "--untracked-files=all", "--", "work/r1"); st != "" {
		t.Errorf("the run's folder is not clean:\n%s", st)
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

// Listen rules reuse a run's folder: a second range run there replaces the first's slot path for path, so the
// committed slot names only the latest range and the work tree stays clean (kton-review F3 on #531).
func TestWorkflowRun_ASecondRangeInTheSameFolderReplacesTheFirst(t *testing.T) {
	r, h := rangedRepo(t)
	second := "range:" + h.Base + ".." + h.Since
	for _, b := range []string{rangeOf(h), second} {
		if out, code := r.Cockpit(t, "workflow", "run", "ranged", "--bind", "range="+b, "--bind", "label=x", "--dir", "work/r1", "--json"); code != 0 {
			t.Fatalf("%s: exit %d:\n%s", b, code, out)
		}
	}
	slot := "work/r1/read/range"
	var tracked []string
	for _, p := range strings.Fields(r.Git(t, "ls-files", "--", slot)) {
		tracked = append(tracked, strings.TrimPrefix(p, slot+"/"))
	}
	if want := []string{"HEAD", "config", "packed-refs", "refs/heads/range", "shallow"}; !slices.Equal(tracked, want) {
		t.Errorf("tracked slot paths: want %v, got %v", want, tracked)
	}
	if st := r.Git(t, "status", "--porcelain", "--untracked-files=all", "--", "work/r1"); st != "" {
		t.Errorf("the run's folder is not clean:\n%s", st)
	}
	packed := r.Git(t, "show", "HEAD:"+slot+"/packed-refs")
	// base..since: since's ancestry is a line, so its one boundary commit is base.
	if want := "# pack-refs with: peeled fully-peeled sorted \n" + h.Base + " refs/range/boundary/" + h.Base + "\n" + h.Base + " refs/range/since"; packed != strings.TrimSpace(want) {
		t.Errorf("the committed packed-refs names more than the second range:\n%s", packed)
	}
	if got := strings.TrimSpace(r.Git(t, "show", "HEAD:"+slot+"/refs/heads/range")); got != h.Since {
		t.Errorf("refs/heads/range is %q, want the second range's end %s", got, h.Since)
	}
	log, err := os.ReadFile(filepath.Join(r.Root, "work", "r1", "read", "log.txt"))
	if err != nil {
		t.Fatal(err)
	}
	two := r.Git(t, "rev-parse", h.Since+"^")
	got := strings.Fields(string(log))
	slices.Sort(got)
	want := []string{two, h.Since}
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("the second step's log: want %v, got %v", want, got)
	}
}

// `workflow run --bind NAME=range:@remote..@head` resolves the form at the run's start: the step is given
// exactly the commits between the branch's remote-tracking head as last fetched and HEAD, and the run's answer
// names the range by full hashes (ADR-030, amended on qualification f4adf43f, SPEC §7.5).
func TestWorkflowRun_TheCheckoutRangeIsTheCommitsSinceTheLastFetch(t *testing.T) {
	r, _ := rangedRepo(t)
	since, head := r.Git(t, "rev-parse", "refs/remotes/origin/main"), r.HeadSHA(t)
	want := strings.Fields(r.Git(t, "rev-list", head, "^"+since))
	slices.Sort(want)
	out, code := r.Cockpit(t, "workflow", "run", "ranged", "--bind", "range=range:@remote..@head", "--bind", "label=x", "--dir", "work/r1", "--json")
	if code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	var res workflowmod.WorkflowRunResult
	if err := json.Unmarshal([]byte(out), &res); err != nil || len(res.Steps) != 1 {
		t.Fatalf("%v:\n%s", err, out)
	}
	if res.Bindings["range"] != "range:"+since+".."+head {
		t.Errorf("the run's bindings name %q, want range:%s..%s", res.Bindings["range"], since, head)
	}
	log, err := os.ReadFile(filepath.Join(r.Root, "work", "r1", "read", "log.txt"))
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Fields(string(log))
	slices.Sort(got)
	if len(want) < 2 || !slices.Equal(got, want) {
		t.Errorf("the step's log: want exactly %s..%s %v, got %v", since, head, want, got)
	}
}
