package workflowmod

import (
	"reflect"
	"testing"

	"github.com/gitmick/ktonpkg"
	"kton.dev/plankton/core"
)

// A step's conditions reach its run in the kernel's canonical order, as a copy (the package's
// declaration keeps its order); a step without conditions, or no step, gives none (SPEC §7.5).
func TestStepConditions_TheKernelsOrderAsACopy(t *testing.T) {
	declared := []core.Condition{{Kind: "session", Ref: "qt-e2e-1"}, {Kind: "host", Ref: "vm-1"}, {Kind: "host"}}
	s := &ktonpkg.Step{ID: "probe", Conditions: append([]core.Condition(nil), declared...)}
	got := StepConditions(s)
	if want := []core.Condition{{Kind: "host"}, {Kind: "host", Ref: "vm-1"}, {Kind: "session", Ref: "qt-e2e-1"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("StepConditions: %+v, want %+v", got, want)
	}
	if !reflect.DeepEqual(s.Conditions, declared) {
		t.Errorf("the package's declaration was reordered: %+v", s.Conditions)
	}
	if got := StepConditions(&ktonpkg.Step{ID: "plain"}); got != nil {
		t.Errorf("a step without conditions: %+v, want none", got)
	}
	if got := StepConditions(nil); got != nil {
		t.Errorf("no step: %+v, want none", got)
	}
}
