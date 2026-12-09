package workflowmod

import (
	"context"
	"fmt"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/internal/cliargs"
)

func runInstall(ctx context.Context, args []string) error {
	a, err := cliargs.Parse(args, "--allow")
	if err != nil || len(a.Pos) != 1 {
		return fmt.Errorf("usage: cockpit install <package-dir> [--allow] [--as <key>] [--json]")
	}
	out, err := Install(ctx, cockpit.New(cockpit.Start{}), InstallRequest{Path: a.Pos[0], Allow: a.Flags["--allow"], As: a.One("--as")})
	if err != nil {
		return err
	}
	if a.Flags["--json"] {
		return cliargs.EmitJSON(out)
	}
	fmt.Print(FormatInstall(out))
	return nil
}
