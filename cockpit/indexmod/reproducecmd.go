package indexmod

import (
	"context"
	"fmt"
	"slices"
	"strconv"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/internal/termsafe"
)

// runReproduce is `cockpit reproduce` (ADR-020, section 4): a query run evaluated again over its pinned
// dataset, built from the registries; a match signs the run's own record, so its ↻N counts it.
func runReproduce(ctx context.Context, args []string) error {
	asJSON := slices.Contains(args, "--json")
	var in ReproduceRequest
	for i := 0; i < len(args); i++ {
		switch a := args[i]; a {
		case "--json":
		case "--sign-anyway":
			in.SignAnyway = true
		case "--timeout":
			if i+1 >= len(args) {
				return fmt.Errorf("--timeout needs a number of seconds")
			}
			i++
			n, err := strconv.Atoi(args[i])
			if err != nil {
				return fmt.Errorf("--timeout: %v", err)
			}
			in.TimeoutSeconds = n
		default:
			if in.Run != "" {
				return fmt.Errorf("reproduce takes one query run, not %s and %s", in.Run, a)
			}
			in.Run = a
		}
	}
	if in.Run == "" {
		return fmt.Errorf("usage: cockpit reproduce <query run id> [--timeout SECONDS] [--sign-anyway] [--json]")
	}
	out, err := Reproduce(ctx, cockpit.New(cockpit.Start{}), in)
	if err != nil {
		return err
	}
	if asJSON {
		return printJSON(out)
	}
	fmt.Printf("reproduced %s: %d rows, result %s\n", termsafe.Graphic(out.Run), out.Rows, termsafe.Graphic(out.Result))
	if out.Signed {
		fmt.Printf("  signed as %s\n", termsafe.Graphic(out.FotonID))
	} else {
		fmt.Printf("  not signed: %s\n", termsafe.Graphic(out.NotSigned))
	}
	for _, n := range out.Notes {
		fmt.Printf("  note: %s\n", termsafe.Graphic(n))
	}
	return nil
}
