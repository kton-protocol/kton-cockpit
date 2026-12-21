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
			for _, bad := range []string{"cockpit/backend/git", "cockpit/backend/github", "cockpit/backend/local", "cockpit/executor/container", "cockpit/executor/host", "cockpit/defaults", "cockpit/indexmod", "cockpit/workflowmod", "cockpit/raymod", "cockpit/listenmod", "cockpit/packagesmod", "cockpit/pushmod", "cockpit/sessionmod", "internal/index", "internal/index/oxigraph"} {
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
	"github.com/kton-protocol/kton-cockpit/cockpit/toolcall",
	"github.com/kton-protocol/kton-cockpit/internal/anchor",
	"github.com/kton-protocol/kton-cockpit/internal/material",
	"github.com/kton-protocol/kton-cockpit/internal/packages",
}

// stillInTheCore lists the optional modules ./cockpit still depends on. It only shrinks: a refactor step
// that frees the core of a module deletes its line here, and no change may add one.
var stillInTheCore = map[string]bool{}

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
	// What else in this repository the core reaches must be on coreMayReach: a module the core is already
	// free of (the reference backends and executor, cockpit/defaults, cockpit/packagesmod, the recorder) or
	// a new one no list names yet fails here (kton-review R1 on #294).
	const repo = "github.com/kton-protocol/kton-cockpit/"
	for _, d := range deps {
		if !strings.HasPrefix(d, repo) {
			continue
		}
		p := strings.TrimPrefix(d, repo)
		optional := false
		for _, m := range optionalModules {
			if d == m || strings.HasPrefix(d, m+"/") {
				optional = true
			}
		}
		if !optional && !coreMayReach[p] {
			t.Errorf("./cockpit reaches %s, which is not on coreMayReach: the core may not depend on another module", p)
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

// coreMayReach is every package of this repository, other than the optional modules above, that ./cockpit
// may depend on: the core and its ports. Adding one is a decision a review sees.
var coreMayReach = map[string]bool{
	"cockpit":             true,
	"cockpit/backend":     true,
	"cockpit/buildgen":    true, // the embedded catalog: which module owns a section, and the presets that hold it (ADR-033 section 1.2); imports no unit and nothing of the core
	"cockpit/executor":    true,
	"cockpit/module":      true,
	"cockpit/source":      true,
	"internal/binaries":   true,
	"internal/config":     true,
	"internal/container":  true,
	"internal/dirfiles":   true,
	"internal/filestamp":  true,
	"internal/flock":      true,
	"internal/gitops":     true,
	"internal/gitrepo":    true, // the core's git source kind compares remotes with it (ADR-027); stdlib only
	"internal/keyload":    true,
	"internal/nofollow":   true,
	"internal/recordhook": true,
	"internal/repofile":   true,
	"internal/scope":      true,
	"cockpit/show":        true,
	"internal/termsafe":   true,
	"internal/trace":      true,
	"internal/verify":     true,
	"internal/vocab":      true,

	// The reader policy of SPEC §9.1, below internal/verify so internal/binaries can use it; imports only the kernel.
	"internal/verify/signedby": true,
}
