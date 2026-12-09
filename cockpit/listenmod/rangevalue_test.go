package listenmod

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gitmick/ktonpkg/scope"
	pregistry "kton.dev/plankton/registry"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/workflowmod"
)

// rangeFixture is newFixture with a template range-asked (fields since and commit) beside the listener's two,
// and the workflow commits: one step with the folder hole commits and the file hole note.
func rangeFixture(t *testing.T) *fixture {
	t.Helper()
	f := newFixtureWith(t, func(t *testing.T, c *cockpit.Cockpit) {
		src := t.TempDir()
		for name, body := range map[string]string{"listen-rule.json": defaultRule, "listen-ran.json": defaultRan,
			"range-asked.json": `{"name": "range-asked", "target": "either", "predicate": "https://example.org/listening/range-asked", "fields": {
  "since": {"type": "string", "required": true}, "commit": {"type": "string"}}}`} {
			if err := os.WriteFile(filepath.Join(src, name), []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		_, key, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		pkg := filepath.Join(t.TempDir(), "listening")
		if _, _, err := scope.BuildTemplates(pkg, "listening", "v1", src, t.TempDir(), key, scope.Options{}); err != nil {
			t.Fatal(err)
		}
		if _, err := workflowmod.Install(context.Background(), c, workflowmod.InstallRequest{Path: pkg, Allow: true}); err != nil {
			t.Fatal(err)
		}
	})
	ray, _ := json.Marshal(map[string]any{"name": "commits", "steps": []any{map[string]any{
		"id": "check", "protocol": map[string]any{"command": map[string]string{"args": "sh\n<command-file>"}},
		"inputs": []any{
			map[string]string{"slot": "check.sh", "path": "steps/check.sh", "variable": "command-file"},
			map[string]string{"slot": "commits/", "from": "hole:commits"},
			map[string]string{"slot": "note.txt", "from": "hole:note"},
		},
		"outputs": []string{"seen.txt"},
	}}, "holes": []any{
		map[string]any{"name": "commits", "step": "check", "slot": "commits/", "type": "dir", "required": true, "default": "testdata/commits/"},
		map[string]any{"name": "note", "step": "check", "slot": "note.txt", "type": "file", "default": "testdata/note.txt"},
	}})
	installPackage(t, f.c, "commits", map[string]string{"ray.json": string(ray), "steps/check.sh": "true\n",
		"testdata/commits/a.txt": "a", "testdata/note.txt": "n"})
	return f
}

func (f *fixture) asked(t *testing.T, fields map[string]string) string {
	t.Helper()
	res, err := f.c.Say(context.Background(), cockpit.SayRequest{Subject: f.step, Template: "range-asked", Fields: fields})
	if err != nil {
		t.Fatalf("say range-asked: %v", err)
	}
	return res.ClaimID
}

// A workflow rule with value range:FROM..TO binds its folder hole to the range the claim's two fields name: the
// run writes the range into the run's folder, the hole stages it, and the step's record names its files. A
// claim lacking either field runs nothing; a rule whose hole is no folder, or whose value does not parse,
// does not count (ADR-029 item 3, ADR-030 item 6, SPEC §12.7).
func TestListen_ARangeValueBindsAFolderHole(t *testing.T) {
	f := rangeFixture(t)
	runWorkflow = workflowmod.WorkflowRun
	h := f.r.MakeRangeHistory(t)
	ok := f.rule(t, map[string]string{"on": "range-asked", "workflow": "commits", "hole": "commits", "value": "range:since..commit"})
	file := f.rule(t, map[string]string{"on": "range-asked", "workflow": "commits", "hole": "note", "value": "range:since..commit"})
	bad := map[string]string{}
	for _, v := range []string{"range:..commit", "range:since..", "range:a..b..c"} {
		bad[f.rule(t, map[string]string{"on": "range-asked", "workflow": "commits", "hole": "commits", "value": v})] = v
	}
	rules, err := Rules(context.Background(), f.c)
	if err != nil {
		t.Fatal(err)
	}
	if len(rules.Rules) != 1 || rules.Rules[0].ID != ok {
		t.Errorf("want only the rule on the folder hole to count: %+v", rules.Rules)
	}
	why := map[string]string{}
	for _, ig := range rules.Ignored {
		why[ig.ID] = ig.Why
	}
	if !strings.Contains(why[file], "is a file") {
		t.Errorf("the rule on a file hole: %q", why[file])
	}
	for id, v := range bad {
		if !strings.Contains(why[id], "none of") {
			t.Errorf("the rule with value %s: %q", v, why[id])
		}
	}

	claim := f.asked(t, map[string]string{"since": h.Since, "commit": h.Commit})
	lacking := f.asked(t, map[string]string{"since": h.Since})
	cfg := f.r.Config(t)
	dir := runDir(cfg, Rule{ID: ok, Workflow: "commits"}, said{id: claim})
	f.r.Write(t, path.Join(dir, "check", "seen.txt"), "seen\n") // the step does not run here (no executor)

	res := f.pass(t, "")
	if len(res.Ran) != 1 || res.Ran[0].State != "succeeded" || res.Ran[0].Value != "range:"+h.Since+".."+h.Commit {
		t.Fatalf("want one succeeded run bound to the range: %+v", res)
	}
	skipped := false
	for _, s := range res.Skipped {
		skipped = skipped || (s.Claim == normID(lacking) && strings.Contains(s.Why, "range:since..commit"))
	}
	if !skipped {
		t.Errorf("want the claim lacking commit skipped: %+v", res.Skipped)
	}
	runs, err := workflowmod.ListRuns(context.Background(), f.c, workflowmod.RunListRequest{})
	if err != nil || len(runs.Runs) != 1 || len(runs.Runs[0].Steps) != 1 {
		t.Fatalf("want one run with one step: %+v %v", runs, err)
	}
	reg, err := pregistry.Open(cfg.PlanktonDir)
	if err != nil {
		t.Fatal(err)
	}
	ft, found := reg.Foton(runs.Runs[0].Steps[0])
	if !found {
		t.Fatal("the step's record")
	}
	named := map[string]bool{}
	for _, in := range ft.Inputs {
		named[in.Path] = true
	}
	for _, p := range []string{"shallow", "HEAD", "refs/heads/range", "refs/range/boundary/" + h.Base} {
		if !named[path.Join(dir, "check", "commits", p)] {
			t.Errorf("the step's record names no %s of the range: %v", p, named)
		}
	}
	if tracked := f.r.Git(t, "ls-files", "--", dir); strings.Contains(tracked, "/check/commits/objects/") || !strings.Contains(tracked, "/check/commits/refs/range/since") {
		t.Errorf("want the range's refs committed and not its pack:\n%s", tracked)
	}
	if st := f.r.Git(t, "status", "--porcelain", "--untracked-files=all", "--", dir); st != "" {
		t.Errorf("the run's folder is not clean:\n%s", st)
	}
}
