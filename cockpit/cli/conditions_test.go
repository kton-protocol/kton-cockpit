package cli

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/internal/testrepo"
	"kton.dev/plankton/core"
)

// `publish --condition KIND[=REF]`, repeated, marks the record conditional as `plankton author
// --condition` does; a condition without a kind is refused with the kernel CLI's words.
func TestShellPublish_TakesRepeatedConditions(t *testing.T) {
	r := testrepo.New(t)
	r.Write(t, "data/in.csv", "a\n1\n")
	r.Write(t, "work/out.csv", "a\n2\n")
	out, _, code := r.CockpitSplit(t, "publish", "--in", "data/in.csv", "--out", "work/out.csv",
		"--condition", "network", "--condition", "host=vm-1", "--json", "--", "iq", "check")
	if code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	var got struct {
		Conditions []core.Condition `json:"conditions"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("%v:\n%s", err, out)
	}
	if want := []core.Condition{{Kind: "host", Ref: "vm-1"}, {Kind: "network"}}; !reflect.DeepEqual(got.Conditions, want) {
		t.Errorf("conditions %+v, want %+v", got.Conditions, want)
	}

	out, code = r.Cockpit(t, "publish", "--in", "data/in.csv", "--out", "work/out.csv", "--condition", "=x", "--", "iq", "check")
	if code == 0 || !strings.Contains(out, "--condition wants KIND or KIND=REF") {
		t.Errorf("--condition =x: want refused (exit %d):\n%s", code, out)
	}
}

// `run` takes --condition in both forms that publish, a step (--dir) and a run folder, and refuses a
// condition without a kind before anything runs.
func TestRun_TakesConditionsAndRefusesOneWithoutAKind(t *testing.T) {
	got, err := conditionFlags([]string{"--condition", "host=vm-1", "--condition", "network"})
	if want := []core.Condition{{Kind: "host", Ref: "vm-1"}, {Kind: "network"}}; err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("run <slug> --condition: %+v, %v", got, err)
	}
	for _, bad := range [][]string{{"--condition", "=x"}, {"--condition"}, {"--json"}} {
		if _, err := conditionFlags(bad); err == nil {
			t.Errorf("%v: want refused", bad)
		}
	}
	r := testrepo.New(t)
	for _, args := range [][]string{
		{"run", "--dir", "work/s", "--condition", "=x", "--", "true"},
		{"run", "some-run", "--condition", "=x"},
	} {
		out, code := r.Cockpit(t, args...)
		if code == 0 || !strings.Contains(out, "--condition wants KIND or KIND=REF") {
			t.Errorf("%v: want refused (exit %d):\n%s", args, code, out)
		}
	}
}
