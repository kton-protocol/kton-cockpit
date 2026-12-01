package config_test

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// TestTheCoreDoesNotImportReferenceModules guards PRINCIPLES.md principle 1 for the core packages: none
// of them carries the reference backends or the executor. A binary gets them by importing
// cockpit/defaults. A broken environment fails the test rather than passing it (kton-review on #283):
// only a machine without a go command skips it, and not under CI.
func TestTheCoreDoesNotImportReferenceModules(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("go is not on PATH under CI: the import guard cannot run")
		}
		t.Skip("go is not on PATH")
	}
	const mod = "github.com/kton-protocol/kton-cockpit/"
	for _, pkg := range []string{"internal/config", "cockpit", "cockpit/cli"} {
		out, err := exec.Command("go", "list", "-deps", "-f", "{{.ImportPath}}", mod+pkg).CombinedOutput()
		if err != nil {
			t.Fatalf("go list %s: %v\n%s", pkg, err, out)
		}
		deps := strings.Fields(string(out))
		if len(deps) == 0 {
			t.Fatalf("go list %s returned no packages", pkg)
		}
		for _, d := range deps {
			for _, bad := range []string{"cockpit/backend/github", "cockpit/backend/local", "cockpit/executor/container", "cockpit/defaults"} {
				if d == mod+bad {
					t.Errorf("%s depends on %s; only binaries import the reference modules", pkg, bad)
				}
			}
		}
	}
}
