package raymod

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/gitmick/ktonpkg"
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

// A ray extracted from records the host executor made runs again under it: a host is where a command
// ran, not an image, so the extracted step names no image, and its run records host:<name> again
// (SPEC §12.11, SPEC §10.5). With an entrypoint configured the recorded command line is kept as it ran,
// interpreter first, since there is no image line for the tool to supply it.
func TestHost_ARayFromHostRecordsRunsAgainOnTheHost(t *testing.T) {
	for _, entrypoint := range []string{"", "sh"} {
		t.Run("entrypoint="+entrypoint, func(t *testing.T) {
			r := testrepo.New(t)
			raw := testrepo.DefaultConfig()
			raw.Execution = hostExecution
			raw.Execution.Entrypoint = entrypoint
			raw.Claims.AllowedTemplates = append(raw.Claims.AllowedTemplates, "derived-from")
			r.WriteConfig(t, raw)
			r.Use(t)
			c := cockpit.New(cockpit.Start{})
			ctx := context.Background()
			r.Write(t, "work/r1/up/up.sh", "tr a-z A-Z < name.txt > shout.txt\n")
			r.Write(t, "work/r1/up/name.txt", "ada\n")
			pub, err := c.Publish(ctx, cockpit.PublishRequest{Cmd: "cd work/r1/up && sh up.sh",
				Inputs: []string{"work/r1/up/up.sh", "work/r1/up/name.txt"}, Outputs: []string{"work/r1/up/shout.txt"}})
			if err != nil {
				t.Fatal(err)
			}
			end := pub.OutputHashes["work/r1/up/shout.txt"]
			if ref := recordedEnvRef(t, r, pub.FotonID); ref != "host:ci-box" {
				t.Fatalf("the record's envRef is %q, want host:ci-box", ref)
			}

			rayOn(t, r, nil, "extract")
			ex, err := Extract(ctx, c, ExtractRequest{Ends: []string{end},
				Choice: ktonpkg.Choice{Name: "shout", Reference: end,
					Holes: []ktonpkg.HoleChoice{{Name: "name", Step: "up", Slot: "name.txt"}}}})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := workflowmod.Install(ctx, c, workflowmod.InstallRequest{Path: filepath.Join(r.Root, filepath.FromSlash(ex.Dir)), Allow: true}); err != nil {
				t.Fatal(err)
			}
			r.Write(t, "data/grace.txt", "grace\n")
			res, err := workflowmod.WorkflowRun(ctx, c, workflowmod.WorkflowRunRequest{Name: "shout",
				Bindings: map[string]string{"name": "data/grace.txt"}, Dir: "work/again"})
			if err != nil {
				t.Fatal(err)
			}
			if len(res.Steps) != 1 || res.Steps[0].FotonID == "" {
				t.Fatalf("want one recorded step: %+v", res)
			}
			if res.Steps[0].Cmd != "cd work/again/up && sh up.sh" {
				t.Errorf("the rerun's command line is %q, want it as it ran, with no image line", res.Steps[0].Cmd)
			}
			if ref := recordedEnvRef(t, r, res.Steps[0].FotonID); ref != "host:ci-box" {
				t.Errorf("the rerun's envRef is %q, want host:ci-box", ref)
			}
			if got, err := os.ReadFile(filepath.Join(r.Root, "work", "again", "up", "shout.txt")); err != nil || string(got) != "GRACE\n" {
				t.Errorf("the rerun's output: %q %v", got, err)
			}
		})
	}
}
