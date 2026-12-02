//go:build docker

package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/testrepo"
	"kton.dev/plankton/core"
)

// runRepo is a repository that runs commands in alpine, with one input.
func runRepo(t *testing.T) *testrepo.Repo {
	t.Helper()
	r := testrepo.New(t)
	raw := testrepo.DefaultConfig()
	raw.Execution = config.Execution{Image: alpineImage}
	r.WriteConfig(t, raw)
	r.Write(t, "data/in.txt", "ada\n")
	return r
}

// `run --dir … --condition host=vm-1` records the step as a conditional foton (SPEC §7.1).
func TestRun_AStepRecordsItsConditions(t *testing.T) {
	r := runRepo(t)
	out, code := r.Cockpit(t, "run", "--dir", "work/s", "--in", "data/in.txt", "--condition", "host=vm-1", "--json",
		"--", "sh", "-c", "'cat in.txt > out.txt'")
	if code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	var got struct {
		FotonID string `json:"fotonId"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil || got.FotonID == "" {
		t.Fatalf("%v:\n%s", err, out)
	}
	recordedConditions(t, r, got.FotonID, core.Condition{Kind: "host", Ref: "vm-1"})
}

// `run <slug> --condition host=vm-1` records the run folder's run as a conditional foton (SPEC §7.1).
func TestRun_ARunFolderRecordsItsConditions(t *testing.T) {
	r := runRepo(t)
	if out, code := r.Cockpit(t, "run", "new", "first", "--in", "data/in.txt", "--script", "run.sh"); code != 0 {
		t.Fatalf("run new: exit %d:\n%s", code, out)
	}
	if _, err := os.Stat(filepath.Join(r.Root, "work", "first", "run.sh")); err != nil {
		t.Fatal(err)
	}
	out, code := r.Cockpit(t, "run", "first", "--condition", "host=vm-1")
	if code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	m := regexp.MustCompile(`foton\s+(sha256:[0-9a-f]{64})`).FindStringSubmatch(out)
	if m == nil {
		t.Fatalf("no foton in the answer:\n%s", out)
	}
	recordedConditions(t, r, m[1], core.Condition{Kind: "host", Ref: "vm-1"})
}
