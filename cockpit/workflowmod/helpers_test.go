package workflowmod

import (
	"context"
	"errors"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/internal/testrepo"
)

func refusalOf(t *testing.T, err error) *cockpit.Refusal {
	t.Helper()
	var r *cockpit.Refusal
	if !errors.As(err, &r) {
		t.Fatalf("expected a *Refusal, got %T: %v", err, err)
	}
	return r
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// publishOne runs a real publish of one input and one output and returns its result.
func publishOne(t *testing.T, r *testrepo.Repo) *cockpit.PublishResult {
	t.Helper()
	r.Write(t, "data/in.csv", "id,value\n1,42\n")
	r.Write(t, "data/analyse.py", "print('deterministic')\n")
	r.Write(t, "data/out.csv", "id,result\n1,84\n")
	out, err := cockpit.New(cockpit.Start{}).Publish(context.Background(), cockpit.PublishRequest{
		Inputs:  []string{"data/in.csv", "data/analyse.py"},
		Outputs: []string{"data/out.csv"},
		Cmd:     "python data/analyse.py data/in.csv > data/out.csv",
	})
	if err != nil {
		t.Fatalf("publish failed: %v", err)
	}
	return out
}

const unknownHash = "sha256:0000000000000000000000000000000000000000000000000000000000000000"
