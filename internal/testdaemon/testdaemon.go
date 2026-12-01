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
		src, err := exec.Command("docker", "inspect", "--format", `{{range .Mounts}}{{.Source}}{{"\n"}}{{end}}`, name).Output()
		if err != nil {
			continue
		}
		// Only a daemon all of whose mounts are certainly gone is an orphan: a directory this user cannot
		// stat (another user's live test on a shared machine) or a daemon without a mount stays. The
		// mounts are read one per line: run together, the store's and the token's paths named a path that
		// never exists, and a live daemon of another test binary running in parallel was removed under its
		// readers (EOF, connection reset).
		var sources []string
		for _, l := range strings.Split(string(src), "\n") {
			if l = strings.TrimSpace(l); l != "" {
				sources = append(sources, l)
			}
		}
		if len(sources) == 0 {
			continue
		}
		gone := true
		for _, dir := range sources {
			if _, err := os.Stat(dir); !os.IsNotExist(err) {
				gone = false
			}
		}
		if !gone {
			continue
		}
		_ = exec.Command("docker", "rm", "-f", name).Run()
	}
}
