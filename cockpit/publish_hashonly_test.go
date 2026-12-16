package cockpit

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"kton.dev/plankton/core"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
)

// A hash-only input, here one git ignores, is named by hash in the record and is neither committed nor located;
// the record is what it would be with the file committed, less the locator, so nothing in it says the bytes can be
// written again; the store says it holds nothing of the file. One that is no input is refused (SPEC §7.1).
func TestPublish_AHashOnlyInputIsNamedByHashNeverCommitted(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	r.Write(t, ".gitignore", "data/private.csv\n")
	r.Git(t, "add", ".gitignore")
	r.Git(t, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "-m", "ignore the private data")
	r.Write(t, "data/in.txt", "in\n")
	r.Write(t, "data/private.csv", "id\n1\n")
	r.Write(t, "data/out.txt", "out\n")
	c := New(Start{})
	_, err := c.Publish(context.Background(), PublishRequest{Cmd: "x", Inputs: []string{"data/in.txt"},
		Outputs: []string{"data/out.txt"}, HashOnly: []string{"data/private.csv"}})
	var ref *Refusal
	if !errors.As(err, &ref) || ref.Code != "argument" {
		t.Fatalf("a hash-only path that is no input: want refused argument, got %v", err)
	}
	pub, err := c.Publish(context.Background(), PublishRequest{Cmd: "x", Inputs: []string{"data/in.txt", "data/private.csv"},
		Outputs: []string{"data/out.txt"}, HashOnly: []string{"data/private.csv"}})
	if err != nil {
		t.Fatal(err)
	}
	if tracked := r.Git(t, "ls-files", "--", "data"); strings.Contains(tracked, "data/private.csv") || !strings.Contains(tracked, "data/in.txt") {
		t.Errorf("want data/in.txt committed and data/private.csv not:\n%s", tracked)
	}
	if _, ok := pub.Locators["data/private.csv"]; ok {
		t.Error("a hash-only input got a locator")
	}
	if _, ok := pub.Locators["data/in.txt"]; !ok {
		t.Error("the committed input got no locator")
	}
	f, err := binaries.New(r.Config(t)).Foton(context.Background(), pub.FotonID)
	if err != nil {
		t.Fatal(err)
	}
	var named *core.FileRef
	for i, in := range f.Inputs {
		if in.Path == "data/private.csv" {
			named = &f.Inputs[i]
		}
	}
	if named == nil || named.Hash != core.HashBytes([]byte("id\n1\n")) {
		t.Fatalf("the record does not name the hash-only input by hash: %+v", f.Inputs)
	}
	// The record's entry for the file is a path and a hash, as for a committed input: nothing more.
	committed := f.Inputs[0]
	if committed.Path == "data/private.csv" {
		committed = f.Inputs[1]
	}
	a, _ := json.Marshal(*named)
	b, _ := json.Marshal(committed)
	var ma, mb map[string]any
	_ = json.Unmarshal(a, &ma)
	_ = json.Unmarshal(b, &mb)
	if !reflect.DeepEqual(hashOnlyFieldNames(ma), hashOnlyFieldNames(mb)) {
		t.Errorf("the hash-only input is written otherwise than a committed one: %s vs %s", a, b)
	}
	st, err := c.Status(context.Background(), []string{"data/private.csv", "data/in.txt"})
	if err != nil {
		t.Fatal(err)
	}
	if st[0].State != "untracked" || st[1].State != "durable" {
		t.Errorf("status: want the hash-only input untracked and the committed one durable, got %+v", st)
	}
}

func hashOnlyFieldNames(m map[string]any) []string {
	var ks []string
	for k := range m {
		ks = append(ks, k)
	}
	slices.Sort(ks)
	return ks
}

// A ray has no inputs of its own to name by hash.
func TestPublish_ARayWithHashOnlyIsRefused(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	_, err := New(Start{}).Publish(context.Background(), PublishRequest{Kind: "ray", HashOnly: []string{"data/x"}})
	var ref *Refusal
	if !errors.As(err, &ref) || ref.Code != "argument" {
		t.Fatalf("want refused argument, got %v", err)
	}
}

// cockpit_publish takes hashOnly as the Go call does.
func TestMCPWire_PublishTakesHashOnly(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	r.Write(t, "data/in.csv", "id\n1\n")
	r.Write(t, "data/private.csv", "id\n2\n")
	r.Write(t, "data/out.csv", "id\n3\n")
	cs := newTestServerAndClient(t)
	result, err := cs.CallTool(context.Background(), &mcp.CallToolParams{
		Name: "cockpit_publish",
		Arguments: map[string]any{"inputs": []string{"data/in.csv", "data/private.csv"}, "outputs": []string{"data/out.csv"},
			"cmd": "iq check", "hashOnly": []string{"data/private.csv"}},
	})
	if err != nil {
		t.Fatalf("CallTool returned a protocol-level error: %v", err)
	}
	if result.IsError {
		t.Fatalf("expected success, got tool error: %+v", result.Content)
	}
	b, _ := json.Marshal(result.StructuredContent)
	var out PublishResult
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	if _, ok := out.Locators["data/private.csv"]; ok {
		t.Error("a hash-only input got a locator")
	}
	if tracked := r.Git(t, "ls-files", "--", "data"); strings.Contains(tracked, "data/private.csv") {
		t.Errorf("the hash-only input was committed:\n%s", tracked)
	}
}
