package cockpit

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	_ "github.com/kton-protocol/kton-cockpit/cockpit/executor/host"
	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/config"
)

// hostRepo is a repository whose steps run on the host executor (ADR-028).
func hostRepo(t *testing.T, ex config.Execution, env config.Environment) (*testrepo.Repo, error) {
	t.Helper()
	r := testrepo.New(t)
	raw := testrepo.DefaultConfig()
	raw.Execution, raw.Environment = ex, env
	r.WriteConfig(t, raw)
	r.Use(t)
	_, err := config.Load(context.Background(), r.Root)
	return r, err
}

var hostExecution = config.Execution{Executor: "host", Network: true, Options: json.RawMessage(`{"name":"ci-box"}`)}

// Naming an executor that runs without an image turns execution on by itself; an image or an envRef
// beside it, or options without a name, are refused when the configuration is loaded (SPEC §10.5).
func TestHost_TheExecutorAloneTurnsExecutionOnAndAnImageIsRefused(t *testing.T) {
	if _, err := hostRepo(t, hostExecution, config.Environment{}); err != nil {
		t.Fatal(err)
	}
	if !hostExecution.Enabled() {
		t.Fatal("execution.executor host alone does not turn execution on")
	}
	withImage := hostExecution
	withImage.Image = testImageRef
	noName := hostExecution
	noName.Options = json.RawMessage(`{"env":["SSH_AUTH_SOCK"]}`)
	for name, tc := range map[string]struct {
		ex   config.Execution
		env  config.Environment
		want string
	}{
		"an image":   {withImage, config.Environment{}, "execution.image"},
		"an envRef":  {hostExecution, config.Environment{EnvRef: testImageRef}, "environment.envRef"},
		"no name":    {noName, config.Environment{}, "name"},
		"no options": {config.Execution{Executor: "host", Network: true}, config.Environment{}, "name"},
	} {
		if _, err := hostRepo(t, tc.ex, tc.env); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: want refused naming %s: %v", name, tc.want, err)
		}
	}
}

// A publish on the host runs the command, records host:<configured name> as its envRef, says the run
// was not isolated, and refuses a supplied envRef naming something else (SPEC §7.5, SPEC §10.5).
func TestHost_PublishRecordsTheConfiguredName(t *testing.T) {
	r, err := hostRepo(t, hostExecution, config.Environment{})
	if err != nil {
		t.Fatal(err)
	}
	r.Write(t, "data/in.csv", "id,value\n1,42\n")
	result, out, err := Publish(context.Background(), nil, PublishRequest{
		Inputs: []string{"data/in.csv"}, Outputs: []string{"data/out.csv"}, Cmd: "cp data/in.csv data/out.csv",
	})
	if err != nil || result.IsError {
		t.Fatalf("publish: %v %s", err, errText(result))
	}
	if out.EnvRef != "host:ci-box" || out.ExecutedIn != "host:ci-box" || !out.NetworkAllowed {
		t.Fatalf("envRef %q executedIn %q networkAllowed %v", out.EnvRef, out.ExecutedIn, out.NetworkAllowed)
	}
	if got, _ := os.ReadFile(filepath.Join(r.Root, "data", "out.csv")); string(got) != "id,value\n1,42\n" {
		t.Errorf("the output did not come back: %q", got)
	}

	result, _, err = Publish(context.Background(), nil, PublishRequest{
		Inputs: []string{"data/in.csv"}, Outputs: []string{"data/out2.csv"}, Cmd: "cp data/in.csv data/out2.csv",
		EnvRef: "host:another-box",
	})
	if err != nil || !result.IsError || !strings.Contains(errText(result), "what it ran in") {
		t.Fatalf("a supplied envRef naming another host: want refused: %v %s", err, errText(result))
	}
	result, _, err = Publish(context.Background(), nil, PublishRequest{
		Inputs: []string{"data/in.csv"}, Outputs: []string{"data/out3.csv"}, Cmd: "cp data/in.csv data/out3.csv",
		EnvRef: "host:ci-box",
	})
	if err != nil || result.IsError {
		t.Fatalf("a supplied envRef naming where it ran: %v %s", err, errText(result))
	}
}

// The host cannot keep a command off the network, so a repository that says it must is refused at
// the run, and nothing is recorded (SPEC §10.5).
func TestHost_NetworkOffIsRefused(t *testing.T) {
	ex := hostExecution
	ex.Network = false
	r, err := hostRepo(t, ex, config.Environment{})
	if err != nil {
		t.Fatal(err)
	}
	r.Write(t, "data/in.csv", "x\n")
	result, _, err := Publish(context.Background(), nil, PublishRequest{
		Inputs: []string{"data/in.csv"}, Outputs: []string{"data/out.csv"}, Cmd: "cp data/in.csv data/out.csv",
	})
	if err != nil || !result.IsError || !strings.Contains(errText(result), "network") {
		t.Fatalf("want refused naming the network: %v %s", err, errText(result))
	}
}

// The core declares what the step may see: inputs, and as directories its base, outputDir or
// outputsIn and its outputs' directories (ADR-028 item 3).
func TestStepPaths_AreTheInputsAndTheDirectoriesTheStepWritesIn(t *testing.T) {
	got := stepPaths("work/s", PublishRequest{Inputs: []string{"work/s/in.txt"}, Outputs: []string{"work/s/out/a.txt", "top.txt"}, OutputDir: ""})
	want := []string{"work/s/", "work/s/in.txt", "work/s/out/"}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("got %v, want %v", got, want)
	}
	if got := stepPaths("", PublishRequest{OutputDir: "out", OutputsIn: "res/"}); strings.Join(got, " ") != "out/ res/" {
		t.Errorf("got %v", got)
	}
}
