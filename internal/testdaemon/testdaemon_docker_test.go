//go:build docker

package testdaemon_test

import (
	"os/exec"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/internal/index/oxigraph"
	"github.com/kton-protocol/kton-cockpit/internal/testdaemon"
)

const image = "ghcr.io/oxigraph/oxigraph@sha256:7532c1f9aa5f28c0dc6a4243198f7f6144017fab7429bf6c164a89fec9411767"

func exists(name string) bool {
	return exec.Command("docker", "inspect", name).Run() == nil
}

// A daemon mounts its store and its token (#308). RemoveOrphans read the mounts' sources run together, named
// a path that never exists, and removed a live daemon of another test binary running in parallel.
func TestRemoveOrphans_KeepsADaemonWithTwoLiveMounts(t *testing.T) {
	live, gone := t.TempDir(), t.TempDir()
	keep, drop := "kton-testdaemon-keep-"+t.Name(), "kton-testdaemon-drop-"+t.Name()
	create := func(name, a, b string) {
		out, err := exec.Command("docker", "create", "--name", name, "--label", oxigraph.TestLabel,
			"--volume", a+":/a", "--volume", b+":/b:ro", image).CombinedOutput()
		if err != nil {
			t.Fatalf("%v\n%s", err, strings.TrimSpace(string(out)))
		}
		t.Cleanup(func() { _ = exec.Command("docker", "rm", "-f", name).Run() })
	}
	create(keep, live, live)
	create(drop, gone, gone)
	// "gone" is only gone once removed: both mounts must be missing for a daemon to be an orphan.
	if err := exec.Command("rmdir", gone).Run(); err != nil {
		t.Fatal(err)
	}
	testdaemon.RemoveOrphans()
	if !exists(keep) {
		t.Error("a daemon whose store and token directories exist was removed as an orphan")
	}
	if exists(drop) {
		t.Error("a daemon whose mounts are gone was kept")
	}
}
