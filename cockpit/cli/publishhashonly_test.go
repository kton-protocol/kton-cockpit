package cli

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"kton.dev/plankton/core"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
)

// --hash-only FILE is an input the record names by hash, neither committed nor located (SPEC §7.1).
func TestShellPublish_HashOnlyIsAnInputNeverCommitted(t *testing.T) {
	r := testrepo.New(t)
	r.Write(t, "data/in.csv", "a\n1\n")
	r.Write(t, "data/private.csv", "a\n2\n")
	r.Write(t, "work/out.csv", "a\n3\n")
	out, _, code := r.CockpitSplit(t, "publish", "--in", "data/in.csv", "--hash-only", "data/private.csv",
		"--out", "work/out.csv", "--json", "--", "iq", "check")
	if code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	var got struct {
		FotonID  string            `json:"fotonId"`
		Locators map[string]string `json:"locators"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("%v:\n%s", err, out)
	}
	if _, ok := got.Locators["data/private.csv"]; ok {
		t.Error("a hash-only input got a locator")
	}
	if _, ok := got.Locators["data/in.csv"]; !ok {
		t.Error("the committed input got no locator")
	}
	if tracked := r.Git(t, "ls-files", "--", "data"); strings.Contains(tracked, "data/private.csv") {
		t.Errorf("the hash-only input was committed:\n%s", tracked)
	}
	f, err := binaries.New(r.Config(t)).Foton(context.Background(), got.FotonID)
	if err != nil {
		t.Fatal(err)
	}
	named := false
	for _, in := range f.Inputs {
		named = named || (in.Path == "data/private.csv" && in.Hash == core.HashBytes([]byte("a\n2\n")))
	}
	if !named {
		t.Errorf("the record does not name the hash-only input by hash: %+v", f.Inputs)
	}
}

// --in FILE --hash-only FILE names one input: the kernel refuses a path listed twice.
func TestShellPublish_InAndHashOnlyOnOneFileNameItOnce(t *testing.T) {
	r := testrepo.New(t)
	r.Write(t, "data/private.csv", "a\n2\n")
	r.Write(t, "work/out.csv", "a\n3\n")
	out, _, code := r.CockpitSplit(t, "publish", "--in", "data/private.csv", "--hash-only", "data/private.csv",
		"--out", "work/out.csv", "--json", "--", "iq", "check")
	if code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	if tracked := r.Git(t, "ls-files", "--", "data"); strings.Contains(tracked, "data/private.csv") {
		t.Errorf("the hash-only input was committed:\n%s", tracked)
	}
}
