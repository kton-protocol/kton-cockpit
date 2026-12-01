// Package testdaemon is for the TestMain of test binaries that start index daemons: their daemons are not
// brought back by the container engine and carry a label, and the ones an earlier killed run left behind
// (a container whose store directory is gone) are removed. It is test support: nothing but tests imports it.
package testdaemon

import (
	"os"
	"os/exec"
	"strings"

	"github.com/kton-protocol/kton-cockpit/internal/index/oxigraph"
)

// Setup marks the daemons this test binary starts as test daemons and removes the orphans of earlier runs.
func Setup() {
	os.Setenv(oxigraph.TestDaemonEnv, "1")
	RemoveOrphans()
}

// RemoveOrphans removes labelled test daemons whose bind-mounted store directory certainly no longer exists.
func RemoveOrphans() {
	out, err := exec.Command("docker", "ps", "-a", "--filter", "label="+oxigraph.TestLabel, "--format", "{{.Names}}").Output()
	if err != nil {
		return
	}
	for _, name := range strings.Fields(string(out)) {
		src, err := exec.Command("docker", "inspect", "--format", "{{range .Mounts}}{{.Source}}{{end}}", name).Output()
		if err != nil {
			continue
		}
		// Only a store that is certainly gone makes a daemon an orphan: a directory this user cannot
		// stat (another user's live test on a shared machine) or a daemon without a mount stays.
		dir := strings.TrimSpace(string(src))
		if dir == "" {
			continue
		}
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			continue
		}
		_ = exec.Command("docker", "rm", "-f", name).Run()
	}
}
