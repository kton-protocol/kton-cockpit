package cockpit

import (
	"context"
	"strings"
	"testing"

	"kton.dev/plankton/core"

	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/testrepo"
)

const nonmemImage = "oci://example.org/nonmem@sha256:4444444444444444444444444444444444444444444444444444444444444444"

// The environment class is named per call, as envRef is: a recorder publishes for several tools,
// and the class belongs to the tool that ran. Omitted, the repo's class is used (SPEC §7.5).
func TestPublish_TheCallerNamesTheEnvironmentClass(t *testing.T) {
	const class = "sha256:5555555555555555555555555555555555555555555555555555555555555555"
	r := testrepo.New(t)
	r.Use(t)
	r.Write(t, "data/in.csv", "id,value\n1,42\n")
	r.Write(t, "data/out.csv", "id,result\n1,84\n")
	req := PublishRequest{Inputs: []string{"data/in.csv"}, Outputs: []string{"data/out.csv"}, Cmd: "run data/in.csv", EnvRef: nonmemImage}

	res, plain, err := Publish(context.Background(), nil, req)
	if err != nil || res.IsError {
		t.Fatalf("publish without a class: %v %s", err, errText(res))
	}
	req.Environment = class
	res, named, err := Publish(context.Background(), nil, req)
	if err != nil || res.IsError {
		t.Fatalf("publish with a class: %v %s", err, errText(res))
	}
	if named.Environment != class || named.FotonID == plain.FotonID {
		t.Fatalf("the class did not reach the record: %+v vs %+v", named, plain)
	}
	f := fotonOf(t, named.FotonID)
	if got := descriptorEnvironment(f); got != class {
		t.Fatalf("descriptor.environment = %q, want %q", got, class)
	}

	req.Environment = "sha256:nothex"
	if res, _, _ := Publish(context.Background(), nil, req); !res.IsError || !strings.Contains(errText(res), "environment") {
		t.Fatalf("a class that names nothing must be refused: %s", errText(res))
	}
}

func fotonOf(t *testing.T, id string) *core.Foton {
	t.Helper()
	cfg, err := config.Load(context.Background(), ".")
	if err != nil {
		t.Fatal(err)
	}
	f, err := binaries.New(cfg).Foton(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return f
}
