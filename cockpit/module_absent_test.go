package cockpit

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/internal/binaries"
)

// A configuration that admits packages in a binary that links no packages module is one code, whatever
// step met it: say wraps the vocabulary's error, and the program that reads codes sees module.absent
// (SPEC §8.1). The error itself is produced by the core, and tested there without a provider
// (TestTemplates_AdmittedPackagesWithNoProviderIsModuleAbsent).
func TestRefuse_AMissingModuleIsModuleAbsent(t *testing.T) {
	absent := &binaries.ModuleAbsentError{Module: "packages"}
	for name, err := range map[string]error{
		"as say refuses it": Refuse("vocabulary", "SPEC §8.1", "%v", absent),
		"wrapped":           Refuse("kernel", "", "reading the templates: %v", fmt.Errorf("set: %w", absent)),
	} {
		var r *Refusal
		if !errors.As(err, &r) || r.Code != "module.absent" || r.Clause != "SPEC §8.1" {
			t.Fatalf("%s: want module.absent, got %#v", name, err)
		}
		if !strings.Contains(r.Reason, "packages module") || !strings.Contains(r.Reason, "cockpit build --with vocab") {
			t.Errorf("%s: the reason names neither the module nor how a binary gets it: %s", name, r.Reason)
		}
	}
	if r := ModuleAbsentRefusal(errors.New("another failure")); r != nil {
		t.Errorf("another error is not module.absent: %v", r)
	}
}
