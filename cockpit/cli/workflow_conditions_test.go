package cli

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/gitmick/ktonpkg/scope"
	"kton.dev/plankton/core"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	_ "github.com/kton-protocol/kton-cockpit/cockpit/executor/host"
	"github.com/kton-protocol/kton-cockpit/cockpit/workflowmod"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
)

// A workflow step that declares conditions (ktonpkg Step.Conditions) records exactly those as its
// foton's protocol.conditions, in the kernel's canonical order, on every run; a step that declares
// none records none (SPEC §7.5). Runs on the host executor: no image needed.
func TestWorkflowRun_AStepRecordsItsDeclaredConditions(t *testing.T) {
	r := verticleRepoWith(t, "", hostExecution)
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
	proto := map[string]any{"command": map[string]string{"args": "sh\n<command-file>"}}
	ray, _ := json.Marshal(map[string]any{"name": "vmcheck", "steps": []any{
		map[string]any{
			"id": "probe", "protocol": proto,
			"inputs": []any{
				map[string]string{"slot": "probe.sh", "path": "steps/probe.sh", "variable": "command-file"},
				map[string]string{"slot": "name.txt", "from": "hole:name"},
			},
			"outputs": []string{"probe.txt"},
			// Out of canonical order on purpose: the run sorts, the package need not.
			"conditions": []any{
				map[string]string{"kind": "session", "ref": "qt-e2e-1"},
				map[string]string{"kind": "host", "ref": "vm-1"},
			},
		},
		map[string]any{
			"id": "plain", "protocol": proto,
			"inputs": []any{
				map[string]string{"slot": "plain.sh", "path": "steps/plain.sh", "variable": "command-file"},
			},
			"outputs": []string{"plain.txt"},
		},
	}, "holes": []any{
		map[string]any{"name": "name", "step": "probe", "slot": "name.txt", "type": "file", "required": true, "default": "testdata/name.txt"},
	}})
	write("ray.json", string(ray))
	write("steps/probe.sh", "printf 'probed %s\\n' \"$(cat name.txt)\" > probe.txt\n")
	write("steps/plain.sh", "printf 'plain\\n' > plain.txt\n")
	write("testdata/name.txt", "test")
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pkg := filepath.Join(t.TempDir(), "vmcheck")
	if _, _, err := scope.BuildVerticle(pkg, "vmcheck", "1", src, key, scope.Options{}); err != nil {
		t.Fatal(err)
	}
	c := cockpit.New(cockpit.Start{})
	if _, err := workflowmod.Install(context.Background(), c, workflowmod.InstallRequest{Path: pkg, Allow: true}); err != nil {
		t.Fatal(err)
	}

	res, err := workflowmod.WorkflowRun(context.Background(), c,
		workflowmod.WorkflowRunRequest{Name: "vmcheck", Bindings: map[string]string{"name": "data/ada.txt"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Steps) != 2 || res.Steps[0].ID != "probe" || res.Steps[1].ID != "plain" {
		t.Fatalf("want the steps probe and plain: %+v", res.Steps)
	}
	want := []core.Condition{{Kind: "host", Ref: "vm-1"}, {Kind: "session", Ref: "qt-e2e-1"}}
	recordedConditions(t, r, res.Steps[0].FotonID, want...)
	if !reflect.DeepEqual(res.Steps[0].Conditions, want) {
		t.Errorf("the answer's conditions for probe: %+v, want %+v", res.Steps[0].Conditions, want)
	}
	plain, err := binaries.New(r.Config(t)).Foton(context.Background(), res.Steps[1].FotonID)
	if err != nil {
		t.Fatal(err)
	}
	if plain.Conditional() || len(plain.Protocol.Conditions) > 0 || len(res.Steps[1].Conditions) > 0 {
		t.Errorf("a step without conditions recorded %+v (answer %+v)", plain.Protocol.Conditions, res.Steps[1].Conditions)
	}
}
