package cli

// keygen.go makes a signing identity: it parses, calls cockpit.Keygen and prints (PRINCIPLES.md,
// principle 3). What it decides and writes is the Go API's.
//
//	cockpit keygen alice        writes ~/.kton-keys/alice.key + alice.pub
//	                                   ~/.kton-keys/alice-claims.key + .pub
//	cockpit keygen --encrypt alice   the same, the private halves in the OpenSSH form encrypted with
//	                            a passphrase (ADR-021): asked twice on the terminal, or taken from
//	                            KTON_KEY_PASSPHRASE where there is no terminal. `ssh-keygen -y` reads them.
//
// The private halves never go into a repository (ADR-016): in a repository, keygen copies the public
// halves into tier self (.kton/keys/self/) and, when this checkout has no identity yet, writes
// .kton/local/identity.json.

import (
	"context"
	"fmt"
	"strings"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"kton.dev/plankton/keys"
)

func runKeygen(ctx context.Context, args []string) error {
	encrypt := false
	if len(args) > 1 && args[0] == "--encrypt" {
		encrypt, args = true, args[1:]
	}
	if len(args) != 1 || args[0] == "" || strings.HasPrefix(args[0], "-") {
		return fmt.Errorf("usage: cockpit keygen [--encrypt] <name>      (e.g. cockpit keygen alice)")
	}
	res, err := cockpit.Keygen(ctx, cockpit.KeygenRequest{Name: args[0], Encrypt: encrypt, Passphrase: keys.NewPassphrase})
	if res != nil {
		printKeygen(res)
	}
	return err
}

func printKeygen(res *cockpit.KeygenResult) {
	for _, k := range res.Keys {
		if k.Kept {
			fmt.Printf("  %s.key exists, keeping it\n", k.Stem)
			continue
		}
		if k.Encrypted {
			fmt.Printf("  %s.key  (PRIVATE, encrypted — signing asks for its passphrase)\n", k.Stem)
		} else {
			fmt.Printf("  %s.key  (PRIVATE — anyone who can read it can sign as you)\n", k.Stem)
		}
		fmt.Printf("  %s.pub\n", k.Stem)
		if k.ModeNotEnforced != 0 {
			fmt.Printf("      readable by others (mode %v) — this filesystem does not enforce modes\n", k.ModeNotEnforced)
		}
	}
	b := res.Repo
	if b == nil {
		return
	}
	pubs := strings.Join(b.PublicKeys, ", ")
	if !b.Bound {
		fmt.Printf("\n  public keys %s (commit them)\n", pubs)
		fmt.Printf("  this checkout still signs as %s; to sign as %s, edit %s\n", b.SignsAs, res.Name, b.IdentityFile)
		return
	}
	fmt.Printf("\n  this checkout signs as %s (%s), trusted in tier self\n", res.Name, b.IdentityFile)
	fmt.Printf("  public keys %s — commit them, a peer verifies with them\n", pubs)
}
