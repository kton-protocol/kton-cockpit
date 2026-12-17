package anchormod

// cmd.go is `cockpit anchor <record id>`: it parses, calls Anchor and prints; --json prints the answer whole.

import (
	"context"
	"fmt"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/internal/cliargs"
	"github.com/kton-protocol/kton-cockpit/internal/termsafe"
)

const anchorUsage = "<record id> [--json]   witness a record this repository holds in the Rekor log and store the proof beside it (PUBLISHES the record, permanently)"

func runAnchor(ctx context.Context, args []string) error {
	a, err := cliargs.Parse(args)
	if err != nil || len(a.Pos) != 1 {
		return fmt.Errorf("usage: cockpit anchor %s", anchorUsage)
	}
	out, err := Anchor(ctx, cockpit.New(cockpit.Start{}), Request{ID: cliargs.ID(a.Pos[0])})
	if err != nil {
		return err
	}
	if a.Flags["--json"] {
		return cliargs.EmitJSON(out)
	}
	fmt.Printf("anchored in Rekor: logIndex=%d  uuid=%s\n", out.LogIndex, termsafe.Graphic(out.UUID))
	fmt.Println("  inclusion proof + SET verified, and the entry binds to this record and its signer")
	fmt.Printf("stored: rekor-entry on %s %s\n", out.Kind, termsafe.Graphic(out.ID))
	if out.DeferredScope != "" {
		fmt.Printf("  note: this claim is DEFERRED here - its prev/seed for scope %s has not\n", termsafe.Graphic(out.DeferredScope))
		fmt.Printf("        arrived, so it is in no index yet. The proof is bound to the claim's\n")
		fmt.Printf("        own bytes and stays valid when the chain completes.\n")
	}
	return nil
}
