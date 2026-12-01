//go:build docker

package oxigraph_test

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/internal/index/oxigraph"
)

// The daemons these tests start are labelled and never restarted by the engine; a killed run leaves them
// stopped, and the next run removes those whose store directory is gone.
func TestMain(m *testing.M) {
	os.Setenv(oxigraph.TestDaemonEnv, "1")
	removeOrphanedTestDaemons()
	os.Exit(m.Run())
}

func removeOrphanedTestDaemons() {
	out, err := exec.Command("docker", "ps", "-a", "--filter", "label="+oxigraph.TestLabel, "--format", "{{.Names}}").Output()
	if err != nil {
		return
	}
	for _, name := range strings.Fields(string(out)) {
		src, err := exec.Command("docker", "inspect", "--format", "{{range .Mounts}}{{.Source}}{{end}}", name).Output()
		if err != nil {
			continue
		}
		if dir := strings.TrimSpace(string(src)); dir != "" {
			if _, err := os.Stat(dir); err == nil {
				continue
			}
		}
		_ = exec.Command("docker", "rm", "-f", name).Run()
	}
}
