package cli

// identity.go is `cockpit identity`: parse, call cockpit.Identity, print (SPEC §12.8).

import (
	"context"
	"fmt"
	"strings"

	"github.com/kton-protocol/kton-cockpit/cockpit"
)

func runIdentity(ctx context.Context, args []string) error {
	var in cockpit.IdentityRequest
	asJSON := false
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "--json":
			asJSON = true
		case a == "--as":
			if i+1 >= len(args) || strings.HasPrefix(args[i+1], "-") {
				return fmt.Errorf("--as needs a key name of the keyring")
			}
			in.As = args[i+1]
			i++
		default:
			return fmt.Errorf("usage: cockpit identity [--as NAME] [--json], not %q", a)
		}
	}
	res, err := cockpit.New(cockpit.Start{}).Identity(ctx, in)
	if err != nil {
		return err
	}
	if asJSON {
		if err := printJSON(res); err != nil {
			return err
		}
	} else {
		printIdentity(res)
	}
	if !res.Verified {
		return errNotReady // exit 3: it ran, and a fact does not hold
	}
	return nil
}

func printIdentity(r *cockpit.IdentityResult) {
	whose := "a key of the keyring"
	if r.Own {
		whose = "this checkout's own, .kton/local/identity.json"
	}
	verdict := "NOT verified"
	if r.Verified {
		verdict = "verified, tier " + graphicOnly(r.Tier)
	}
	name := r.Name
	if name == "" {
		name = "(none)"
	}
	fmt.Printf("identity %s (%s): %s\n", graphicOnly(name), whose, verdict)
	for _, f := range r.Facts {
		if !f.OK {
			fmt.Printf("  ! %s: %s\n", f.Fact, graphicOnly(f.Why))
		}
	}
	for _, k := range r.Keys {
		form := "plain"
		if k.Encrypted {
			form = "encrypted"
		}
		id := k.KeyID
		if id == "" {
			id = "(unread)"
		}
		fmt.Printf("  %-6s key %s  %s  %s\n", k.Role, id, graphicOnly(k.Path), form)
		if k.Tier != "" {
			fmt.Printf("             tier %s as %s (%s)\n", graphicOnly(k.Tier), graphicOnly(k.Name), graphicOnly(k.TrustedAs))
		}
		for _, f := range k.Facts {
			if !f.OK {
				fmt.Printf("    ! %s: %s\n", f.Fact, graphicOnly(f.Why))
			}
		}
	}
}
