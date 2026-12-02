package cockpit

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/testrepo"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"kton.dev/plankton/core"
)

// A condition is written as the foton's protocol.conditions, as `plankton author --condition` writes it
// (kton SPEC §6.2): in canonical order, covered, so the conditional record is another foton with another
// action key than the same call without it.
func TestPublish_AConditionIsCoveredInTheFoton(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	ctx := context.Background()
	r.Write(t, "data/in.csv", "id\n1\n")
	r.Write(t, "data/out.csv", "id\n2\n")
	publish := func(cs []core.Condition) *PublishResult {
		t.Helper()
		out, err := New(Start{}).Publish(ctx, PublishRequest{Inputs: []string{"data/in.csv"}, Outputs: []string{"data/out.csv"},
			Cmd: "iq check", Conditions: cs})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	conditional := publish([]core.Condition{{Kind: "network"}, {Kind: "host", Ref: "vm-1"}})
	want := []core.Condition{{Kind: "host", Ref: "vm-1"}, {Kind: "network"}}
	if !reflect.DeepEqual(conditional.Conditions, want) {
		t.Errorf("the answer names the conditions in canonical order: %+v", conditional.Conditions)
	}
	run := binaries.New(r.Config(t))
	f, err := run.Foton(ctx, conditional.FotonID)
	if err != nil {
		t.Fatal(err)
	}
	if !f.Conditional() || !reflect.DeepEqual(f.Protocol.Conditions, want) {
		t.Errorf("the signed record carries protocol.conditions in canonical order: %+v", f.Protocol.Conditions)
	}

	plain := publish(nil)
	if plain.FotonID == conditional.FotonID {
		t.Error("a conditional record is another foton than its unconditional twin")
	}
	if len(plain.Conditions) != 0 {
		t.Errorf("an unconditional answer names no conditions: %+v", plain.Conditions)
	}
	g, err := binaries.New(r.Config(t)).Foton(ctx, plain.FotonID) // a runner reads the registry it opened first
	if err != nil {
		t.Fatal(err)
	}
	if g.Conditional() {
		t.Error("the record without conditions is unconditional")
	}
	ck, err := f.ActionKey()
	if err != nil {
		t.Fatal(err)
	}
	pk, err := g.ActionKey()
	if err != nil {
		t.Fatal(err)
	}
	if ck == pk {
		t.Error("a conditional record shares no action key with its unconditional twin")
	}

	// The action key the cockpit computes before signing is the one the record has.
	in := binaries.AuthorInput{Inputs: []string{"data/in.csv"}, Outputs: []string{"data/out.csv"}, Cmd: "iq check",
		Conditions: []core.Condition{{Kind: "network"}, {Kind: "host", Ref: "vm-1"}}}
	if k, err := run.ActionKey(in); err != nil || k != ck {
		t.Errorf("ActionKey of the conditional call: %s, %v; the record's is %s", k, err, ck)
	}
	in.Conditions = nil
	if k, err := run.ActionKey(in); err != nil || k != pk {
		t.Errorf("ActionKey of the unconditional call: %s, %v; the record's is %s", k, err, pk)
	}
}

// The kernel refuses an empty conditions list, since `[]` would give an unconditional computation a second
// action key. An empty list from a caller (`"conditions": []`) is therefore no conditions: the same record.
func TestPublish_AnEmptyConditionListIsNoCondition(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	ctx := context.Background()
	r.Write(t, "data/in.csv", "id\n1\n")
	r.Write(t, "data/out.csv", "id\n2\n")
	var empty PublishRequest
	if err := json.Unmarshal([]byte(`{"inputs":["data/in.csv"],"outputs":["data/out.csv"],"cmd":"iq check","conditions":[]}`), &empty); err != nil {
		t.Fatal(err)
	}
	if empty.Conditions == nil {
		t.Fatal("the test needs a non-nil empty list")
	}
	got, err := New(Start{}).Publish(ctx, empty)
	if err != nil {
		t.Fatalf("an empty conditions list is refused: %v", err)
	}
	plain, err := New(Start{}).Publish(ctx, PublishRequest{Inputs: []string{"data/in.csv"}, Outputs: []string{"data/out.csv"}, Cmd: "iq check"})
	if err != nil {
		t.Fatal(err)
	}
	if got.FotonID != plain.FotonID {
		t.Errorf("an empty conditions list made another record: %s, unconditional %s", got.FotonID, plain.FotonID)
	}
	if f, err := binaries.New(r.Config(t)).Foton(ctx, got.FotonID); err != nil || f.Conditional() {
		t.Errorf("an empty conditions list recorded a conditional foton: %+v, %v", f, err)
	}
	if k, err := binaries.New(r.Config(t)).ActionKey(binaries.AuthorInput{Inputs: []string{"data/in.csv"}, Cmd: "iq check",
		Conditions: []core.Condition{}}); err != nil {
		t.Error(err)
	} else if k2, _ := binaries.New(r.Config(t)).ActionKey(binaries.AuthorInput{Inputs: []string{"data/in.csv"}, Cmd: "iq check"}); k != k2 {
		t.Error("an empty conditions list gave a second action key")
	}
}

// The rules for conditions are the kernel's (kton SPEC §6.2), and its refusal is what the caller sees: a
// duplicate, or a condition without a kind, is refused before anything is signed. A ray takes none.
func TestPublish_TheKernelRefusesADuplicateCondition(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	ctx := context.Background()
	r.Write(t, "data/in.csv", "id\n1\n")
	r.Write(t, "data/out.csv", "id\n2\n")
	var ref *Refusal
	for _, tc := range []struct {
		cs   []core.Condition
		want string
	}{
		{[]core.Condition{{Kind: "host", Ref: "vm-1"}, {Kind: "host", Ref: "vm-1"}}, "without duplicates"},
		{[]core.Condition{{Kind: "network"}, {Kind: "network"}}, "without duplicates"},
		{[]core.Condition{{Ref: "vm-1"}}, "has no kind"},
	} {
		_, err := New(Start{}).Publish(ctx, PublishRequest{Inputs: []string{"data/in.csv"}, Outputs: []string{"data/out.csv"},
			Cmd: "iq check", Conditions: tc.cs})
		if !errors.As(err, &ref) || ref.Code != "kernel" || !strings.Contains(ref.Reason, tc.want) {
			t.Errorf("conditions %+v: want the kernel's refusal (%q), got %v", tc.cs, tc.want, err)
		}
	}
	_, err := New(Start{}).Publish(ctx, PublishRequest{Kind: "ray", Conditions: []core.Condition{{Kind: "host"}}})
	if !errors.As(err, &ref) || ref.Code != "argument" {
		t.Errorf("a ray with conditions: want refused, got %v", err)
	}
}

// --condition is read as the kernel's author reads it: KIND or KIND=REF, split at the first "=".
func TestParseCondition_ReadsKindOrKindEqualsRef(t *testing.T) {
	for arg, want := range map[string]core.Condition{
		"network":      {Kind: "network"},
		"host=vm-1":    {Kind: "host", Ref: "vm-1"},
		"database=a=b": {Kind: "database", Ref: "a=b"},
		"host=":        {Kind: "host"},
	} {
		if got, err := ParseCondition(arg); err != nil || got != want {
			t.Errorf("%q: %+v, %v; want %+v", arg, got, err, want)
		}
	}
	for _, bad := range []string{"", "=vm-1"} {
		if _, err := ParseCondition(bad); err == nil || !strings.Contains(err.Error(), "KIND or KIND=REF") {
			t.Errorf("%q: want refused, got %v", bad, err)
		}
	}
}

// cockpit_publish takes conditions as a list of {kind, ref}, the same field the Go API has.
func TestMCPWire_PublishTakesConditions(t *testing.T) {
	r := testrepo.New(t)
	r.Use(t)
	r.Write(t, "data/in.csv", "id\n1\n")
	r.Write(t, "data/out.csv", "id\n2\n")
	cs := newTestServerAndClient(t)
	result, err := cs.CallTool(context.Background(), &mcp.CallToolParams{
		Name: "cockpit_publish",
		Arguments: map[string]any{"inputs": []string{"data/in.csv"}, "outputs": []string{"data/out.csv"}, "cmd": "iq check",
			"conditions": []map[string]any{{"kind": "host", "ref": "vm-1"}}},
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
	if want := []core.Condition{{Kind: "host", Ref: "vm-1"}}; !reflect.DeepEqual(out.Conditions, want) {
		t.Errorf("conditions %+v, want %+v", out.Conditions, want)
	}
	if f, err := binaries.New(r.Config(t)).Foton(context.Background(), out.FotonID); err != nil || !f.Conditional() {
		t.Errorf("the record is not conditional: %+v, %v", f, err)
	}
}
