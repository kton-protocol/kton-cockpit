package fetchmod

// cmd.go is `cockpit fetch`: it parses, calls Fetch and prints; --json prints the answer whole.

import (
	"context"
	"fmt"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/internal/cliargs"
	"github.com/kton-protocol/kton-cockpit/internal/termsafe"
)

const fetchUsage = "<sha256:...> --trust-keys <dir> [--allow-local] [--json]   resolve content via location claims " +
	"(an installed template's url field) signed by a key you named, dereference, verify sha256, and pin"

func runFetch(ctx context.Context, args []string) error {
	a, err := cliargs.Parse(args, "--allow-local")
	if err != nil || len(a.Pos) != 1 {
		return fmt.Errorf("usage: cockpit fetch %s\n"+
			"  a location claim is a SUGGESTION from whoever signed it. Dereferencing one is a\n"+
			"  request from this host - and for file://, a read of this disk - which the hash check\n"+
			"  afterwards cannot undo. So it happens only for signers you named.", fetchUsage)
	}
	out, err := Fetch(ctx, cockpit.New(cockpit.Start{}), Request{Hash: a.Pos[0], TrustKeys: a.One("--trust-keys"), AllowLocal: a.Flags["--allow-local"]})
	if a.Flags["--json"] {
		if err != nil {
			return err
		}
		return cliargs.EmitJSON(out)
	}
	if out != nil {
		printResult(out)
	}
	return err
}

// printResult says what Fetch found and did, as `kton fetch` said it.
func printResult(out *Result) {
	if len(out.Locations) == 0 {
		return
	}
	if out.TrustKeys == 0 {
		fmt.Printf("%s: %d location claim(s), NONE verified - nothing dereferenced\n", out.Hash, len(out.Locations))
		for i, l := range out.Locations {
			fmt.Printf("  [%d] %s  (self-asserted by=%q, signature UNVERIFIED)\n", i+1, termsafe.Graphic(l.URI), termsafe.Graphic(l.By))
		}
		return
	}
	fmt.Printf("%s: %d location claim(s), %d signed by a trusted key\n", out.Hash, len(out.Locations), out.Verified)
	n := 0
	for _, l := range out.Locations {
		if l.Signer == "" || l.Outcome == "" {
			continue // unverified, or not tried: a location before it was pinned
		}
		n++
		// The keyid printed is the VERIFYING key's, never the envelope's declared one (kton §8).
		fmt.Printf("  [%d] %s  (verified signer key:%s) ... ", n, termsafe.Graphic(l.URI), l.Signer)
		if l.Outcome == "ok" {
			fmt.Printf("OK - %d bytes, verified & pinned\n", out.Bytes)
		} else {
			fmt.Println(termsafe.Graphic(l.Outcome))
		}
	}
}
