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

// optionalModules are the modules the core must come to depend on none of (MH 01.12.; measured by
// kton-coordination/tools/cockpit-arch.sh, target in its architecture review of 01.12.).
var optionalModules = []string{
	"github.com/gitmick/ktonpkg",
	"github.com/kton-protocol/kton-cockpit/internal/index",
	"github.com/kton-protocol/kton-cockpit/internal/jobs",
	"github.com/kton-protocol/kton-cockpit/internal/toolcall",
	"github.com/kton-protocol/kton-cockpit/internal/anchor",
	"github.com/kton-protocol/kton-cockpit/internal/material",
	"github.com/kton-protocol/kton-cockpit/internal/packages",
}

// stillInTheCore lists the optional modules ./cockpit still depends on. It only shrinks: a refactor step
// that frees the core of a module deletes its line here, and no change may add one.
var stillInTheCore = map[string]bool{
	"github.com/gitmick/ktonpkg":                              true,
	"github.com/kton-protocol/kton-cockpit/internal/index":    true,
	"github.com/kton-protocol/kton-cockpit/internal/jobs":     true,
	"github.com/kton-protocol/kton-cockpit/internal/toolcall": true,
	"github.com/kton-protocol/kton-cockpit/internal/anchor":   true,
	"github.com/kton-protocol/kton-cockpit/internal/material": true,
	"github.com/kton-protocol/kton-cockpit/internal/packages": true,
}

// TestTheCoreGainsNoOptionalModule is the ratchet towards a core without optional modules: ./cockpit may
// depend on no optional module outside stillInTheCore, and a module the core no longer needs must leave
// that list in the same change, so it cannot come back unnoticed.
func TestTheCoreGainsNoOptionalModule(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("go is not on PATH under CI: the core dependency ratchet cannot run")
		}
		t.Skip("go is not on PATH")
	}
	out, err := exec.Command("go", "list", "-deps", "-f", "{{.ImportPath}}", "github.com/kton-protocol/kton-cockpit/cockpit").CombinedOutput()
	if err != nil {
		t.Fatalf("go list ./cockpit: %v\n%s", err, out)
	}
	deps := strings.Fields(string(out))
	if len(deps) == 0 {
		t.Fatal("go list ./cockpit returned no packages")
	}
	in := map[string]bool{}
	for _, d := range deps {
		for _, m := range optionalModules {
			if d == m || strings.HasPrefix(d, m+"/") {
				in[m] = true
			}
		}
	}
	for _, m := range optionalModules {
		switch {
		case in[m] && !stillInTheCore[m]:
			t.Errorf("./cockpit now depends on the optional module %s; the core must not gain one (register it from a module instead)", m)
		case !in[m] && stillInTheCore[m]:
			t.Errorf("./cockpit no longer depends on %s: delete it from stillInTheCore so it cannot come back", m)
		}
	}
}
