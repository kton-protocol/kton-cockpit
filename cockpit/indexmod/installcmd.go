package indexmod

// installcmd.go is `cockpit index install [--from FILE] [--json]`: the pinned Oxigraph binary placed in the machine's
// cache (oxibin), so the index daemon runs as a process with no container engine (MH 18.12.). It needs no
// repository: the binary is the machine's.

import (
	"context"
	"fmt"
	"io"
	"os"

	"github.com/kton-protocol/kton-cockpit/cockpit/module"
	"github.com/kton-protocol/kton-cockpit/internal/index/oxibin"
	"github.com/kton-protocol/kton-cockpit/internal/termsafe"
)

// InstallOxigraph places the pinned Oxigraph binary of this platform (oxibin.Install): from, when given, else the
// running cockpit's release asset, then upstream's release, each checked against the same compiled-in sha256.
// progress, when not nil, gets a line for each source tried.
func InstallOxigraph(ctx context.Context, from string, progress io.Writer) (oxibin.Result, error) {
	return oxibin.Install(ctx, oxibin.Options{From: from, CockpitVersion: module.CockpitVersion, Progress: progress})
}

func runIndexInstall(ctx context.Context, args []string) error {
	var from string
	var asJSON bool
	usage := fmt.Errorf("usage: cockpit index install [--from FILE] [--json]")
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--json":
			asJSON = true
		case "--from":
			if i+1 >= len(args) || args[i+1] == "" {
				return usage
			}
			i++
			from = args[i]
		default:
			return usage
		}
	}
	res, err := InstallOxigraph(ctx, from, os.Stderr)
	if err != nil {
		return err
	}
	if asJSON {
		return printJSON(res)
	}
	switch {
	case res.Already:
		fmt.Printf("Oxigraph %s for %s/%s is installed: %s\n", res.Version, res.OS, res.Arch, termsafe.Graphic(res.Path))
	default:
		fmt.Printf("installed Oxigraph %s for %s/%s from %s\n  %s\n", res.Version, res.OS, res.Arch, termsafe.Graphic(res.Source), termsafe.Graphic(res.Path))
	}
	fmt.Printf("  sha256 %s (pinned)\n", res.SHA256)
	return nil
}
