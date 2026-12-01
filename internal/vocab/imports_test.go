package vocab_test

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// TestTheCoreReachesNoKtonPackages guards PRINCIPLES.md principles 1 and 4 for the packages that read and
// write plankton and nekton: none of them reaches ktonpkg or internal/packages. Package templates arrive
// through vocab.TemplateProvider, which the packages module registers and a binary links (cockpit/defaults).
// A broken environment fails the test rather than passing it: only a machine without a go command skips
// it, and not under CI.
func TestTheCoreReachesNoKtonPackages(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("go is not on PATH under CI: the import guard cannot run")
		}
		t.Skip("go is not on PATH")
	}
	const mod = "github.com/kton-protocol/kton-cockpit/"
	for _, pkg := range []string{"internal/binaries", "internal/index/oxigraph", "internal/config"} {
		for _, d := range deps(t, mod+pkg) {
			if strings.HasPrefix(d, "github.com/gitmick/ktonpkg") || d == mod+"internal/packages" || d == mod+"cockpit/packagesmod" {
				t.Errorf("%s depends on %s; package vocabulary comes from the packages module, which only a binary links", pkg, d)
			}
		}
	}
}

// TestVocabIsALeaf keeps the seam importable by the core, the index and every module without a cycle:
// the standard library and nothing else.
func TestVocabIsALeaf(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("go is not on PATH under CI: the import guard cannot run")
		}
		t.Skip("go is not on PATH")
	}
	for _, d := range deps(t, "github.com/kton-protocol/kton-cockpit/internal/vocab") {
		if d != "github.com/kton-protocol/kton-cockpit/internal/vocab" && strings.Contains(strings.SplitN(d, "/", 2)[0], ".") {
			t.Errorf("internal/vocab depends on %s; it may import the standard library only", d)
		}
	}
}

func deps(t *testing.T, pkg string) []string {
	t.Helper()
	out, err := exec.Command("go", "list", "-deps", "-f", "{{.ImportPath}}", pkg).CombinedOutput()
	if err != nil {
		t.Fatalf("go list %s: %v\n%s", pkg, err, out)
	}
	d := strings.Fields(string(out))
	if len(d) == 0 {
		t.Fatalf("go list %s returned no packages", pkg)
	}
	return d
}
