//go:build docker

package listenmod

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gitmick/ktonpkg/scope"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/workflowmod"
	"github.com/kton-protocol/kton-cockpit/internal/config"
)

const alpineImage = "oci://alpine@sha256:d9e853e87e55526f6b2917df91a2115c36dd7c696a35be12163d44e6e2a4b6bc"

// A claim that matches a rule runs the installed workflow for real: its field fills the workflow's hole,
// the step runs in the pinned image and is recorded, and listen-ran links that step to the rule and the
// claim (SPEC §12.7).
func TestListen_AClaimRunsARealWorkflow(t *testing.T) {
	f := newFixture(t)
	runWorkflow = workflowmod.WorkflowRun // the real run, not the fixture's fake
	raw := f.r.Config(t).Raw
	raw.Execution = config.Execution{Image: alpineImage}
	f.r.WriteConfig(t, raw)

	src := t.TempDir()
	write := func(p, s string) {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(src, p)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(src, p), []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ray, _ := json.Marshal(map[string]any{"name": "greet", "steps": []any{map[string]any{
		"id": "greet", "protocol": map[string]any{"image": alpineImage, "command": map[string]string{"args": "sh\n<command-file>"}},
		"inputs": []any{
			map[string]string{"slot": "greet.sh", "path": "steps/greet.sh", "variable": "command-file"},
			map[string]string{"slot": "name.txt", "from": "hole:name"},
		},
		"outputs": []string{"greeting.txt"},
	}}, "holes": []any{
		map[string]any{"name": "name", "step": "greet", "slot": "name.txt", "type": "file", "required": true, "default": "testdata/name.txt"},
	}})
	write("ray.json", string(ray))
	write("steps/greet.sh", "printf 'hello %s\\n' \"$(cat name.txt)\" > greeting.txt\n")
	write("testdata/name.txt", "test")
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pkg := filepath.Join(t.TempDir(), "greet")
	if _, _, err := scope.BuildVerticle(pkg, "greet", "1", src, key, scope.Options{}); err != nil {
		t.Fatal(err)
	}
	if _, err := workflowmod.Install(context.Background(), f.c, workflowmod.InstallRequest{Path: pkg, Allow: true}); err != nil {
		t.Fatal(err)
	}
	f.r.Write(t, "data/ada.txt", "Ada")

	f.rule(t, map[string]string{"on": "describes", "workflow": "greet", "hole": "name", "value": "field:value"})
	start := f.now(t)
	claim := f.describe(t, "data/ada.txt")
	res := f.pass(t, start)
	if len(res.Ran) != 1 || res.Ran[0].State != "succeeded" || res.Ran[0].Linked == "" {
		t.Fatalf("want one linked, succeeded run: %+v", res)
	}
	b, err := os.ReadFile(filepath.Join(f.r.Root, filepath.FromSlash(res.Ran[0].Dir), "greet", "greeting.txt"))
	if err != nil || strings.TrimSpace(string(b)) != "hello Ada" {
		t.Errorf("want the claim's field in the hole: %q %v", b, err)
	}
	if !strings.Contains(res.Ran[0].Dir, strings.TrimPrefix(claim, "sha256:")[:12]) {
		t.Errorf("want the run named after the claim: %s", res.Ran[0].Dir)
	}
	runs, err := workflowmod.ListRuns(context.Background(), f.c, workflowmod.RunListRequest{})
	if err != nil || len(runs.Runs) != 1 || len(runs.Runs[0].Steps) != 1 {
		t.Fatalf("want one run with one recorded step: %+v %v", runs, err)
	}
	about, err := f.c.Ask(context.Background(), cockpit.AskRequest{Query: "about", Ref: runs.Runs[0].Steps[0]})
	if err != nil {
		t.Fatal(err)
	}
	linked := false
	for _, cl := range about.Claims {
		if o, _ := cl.Object.(map[string]any); cl.ID == res.Ran[0].Linked && o["claim"] == claim {
			linked = true
		}
	}
	if !linked {
		t.Errorf("want listen-ran about the run's step, naming the claim: %+v", about.Claims)
	}
}
