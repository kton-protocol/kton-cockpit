package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	_ "github.com/kton-protocol/kton-cockpit/cockpit/executor/host"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/cockpit/workflowmod"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/config"
)

var hostExecution = config.Execution{Executor: "host", Network: true, Options: json.RawMessage(`{"name":"ci-box"}`)}

// recordedEnvRef is the envRef a record carries.
func recordedEnvRef(t *testing.T, r *testrepo.Repo, id string) string {
	t.Helper()
	f, err := binaries.New(r.Config(t)).Foton(context.Background(), id)
	if err != nil {
		t.Fatalf("the record %s: %v", id, err)
	}
	ref, _ := f.Protocol.Descriptor["envRef"].(string)
	return ref
}

// End to end through the released binary: `cockpit run --dir` in a repository whose execution.executor
// is host runs the step on the machine and signs a record whose envRef is host:<configured name>, and
// `cockpit pin` refuses a host reference (SPEC §10.5).
func TestHost_ARunIsARecordOfWhereItRan(t *testing.T) {
	r := testrepo.New(t)
	raw := testrepo.DefaultConfig()
	raw.Execution = hostExecution
	r.WriteConfig(t, raw)
	r.Write(t, "data/in.txt", "ada\n")

	out, code := r.Cockpit(t, "run", "--dir", "work/s", "--in", "data/in.txt", "--json", "--", "sh", "-c", "'cat in.txt > out.txt'")
	if code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	var got struct {
		FotonID string `json:"fotonId"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil || got.FotonID == "" {
		t.Fatalf("%v:\n%s", err, out)
	}
	if ref := recordedEnvRef(t, r, got.FotonID); ref != "host:ci-box" {
		t.Errorf("the record's envRef is %q, want host:ci-box", ref)
	}
	if b, err := os.ReadFile(filepath.Join(r.Root, "work", "s", "out.txt")); err != nil || string(b) != "ada\n" {
		t.Errorf("the output did not come back: %q %v", b, err)
	}

	if out, code = r.Cockpit(t, "pin", "host:ci-box"); code == 0 || !strings.Contains(out, "names a machine") {
		t.Errorf("pin host:ci-box: want refused, exit %d:\n%s", code, out)
	}
}

// A packaged step runs on the host when it names no image, and is refused when it names one: a step
// runs in its image or not at all (SPEC §7.5, SPEC §10.5).
func TestHost_AWorkflowStepRunsOnTheHostAndOneInAnImageIsRefused(t *testing.T) {
	r := verticleRepoWith(t, "", hostExecution)
	res, err := workflowmod.WorkflowRun(context.Background(), cockpit.New(cockpit.Start{}),
		workflowmod.WorkflowRunRequest{Name: "greet", Bindings: map[string]string{"name": "data/ada.txt"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Steps) != 1 || res.Steps[0].FotonID == "" {
		t.Fatalf("want one recorded step: %+v", res)
	}
	if ref := recordedEnvRef(t, r, res.Steps[0].FotonID); ref != "host:ci-box" {
		t.Errorf("the step's envRef is %q, want host:ci-box", ref)
	}

	verticleRepoWith(t, "oci://example.org/other@sha256:"+strings.Repeat("a", 64), hostExecution)
	_, err = workflowmod.WorkflowRun(context.Background(), cockpit.New(cockpit.Start{}),
		workflowmod.WorkflowRunRequest{Name: "greet", Bindings: map[string]string{"name": "data/ada.txt"}})
	if err == nil || !strings.Contains(err.Error(), "runs there or not at all") {
		t.Fatalf("a step in an image under host: want refused: %v", err)
	}
}

// `run new --from` on a record that ran on a host says where it ran and offers no pin; one that ran in
// another image offers the pin that runs there (ADR-028 item 8).
func TestWhereItRan_AHostIsNotOfferedAsAPin(t *testing.T) {
	img := "oci://example.org/x@sha256:" + strings.Repeat("a", 64)
	if got := whereItRan("host:ci-box", img); !strings.Contains(got, "it ran on   host:ci-box") || strings.Contains(got, "cockpit pin") {
		t.Errorf("a host: %q", got)
	}
	if got := whereItRan(img, ""); !strings.Contains(got, "cockpit pin example.org/x@sha256:") {
		t.Errorf("an image: %q", got)
	}
	if got := whereItRan(img, img); got != "" {
		t.Errorf("where this repository runs: %q", got)
	}
}
