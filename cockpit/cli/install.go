package cli

import (
	"context"
	"fmt"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/internal/cliargs"
)

// runInstall is `cockpit install <package-dir> [--allow] [--json]`.
func runInstall(ctx context.Context, args []string) error {
	a, err := cliargs.Parse(args, "--allow")
	if err != nil || len(a.Pos) != 1 {
		return fmt.Errorf("usage: cockpit install <package-dir> [--allow] [--json]")
	}
	out, err := cockpit.New(cockpit.Start{}).Install(ctx, cockpit.InstallRequest{Path: a.Pos[0], Allow: a.Flags["--allow"]})
	exitIfRefused(err)
	if err != nil {
		return err
	}
	if a.Flags["--json"] {
		return cliargs.EmitJSON(out)
	}
	fmt.Print(cockpit.FormatInstall(out))
	return nil
}
