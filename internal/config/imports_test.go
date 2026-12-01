package config_test

import (
	"os/exec"
	"strings"
	"testing"
)

// TestConfigDoesNotImportReferenceModules guards PRINCIPLES.md principle 1: internal/config, and so
// the whole core, does not carry the reference backends or the executor. A binary gets them by
// importing cockpit/defaults.
func TestConfigDoesNotImportReferenceModules(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go is not on PATH")
	}
	out, err := exec.Command("go", "list", "-deps", "-f", "{{.ImportPath}}",
		"github.com/kton-protocol/kton-cockpit/internal/config").CombinedOutput()
	if err != nil {
		t.Skipf("go list failed: %v\n%s", err, out)
	}
	deps := strings.Fields(string(out))
	if len(deps) == 0 {
		t.Fatal("go list returned no packages")
	}
	for _, d := range deps {
		for _, bad := range []string{
			"github.com/kton-protocol/kton-cockpit/cockpit/backend/github",
			"github.com/kton-protocol/kton-cockpit/cockpit/backend/local",
			"github.com/kton-protocol/kton-cockpit/cockpit/executor/container",
			"github.com/kton-protocol/kton-cockpit/cockpit/defaults",
		} {
			if d == bad {
				t.Errorf("internal/config depends on %s; only binaries import the reference modules", bad)
			}
		}
	}
}
