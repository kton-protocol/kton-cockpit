package cli

// keygen.go makes a signing identity: it parses, calls cockpit.Keygen and prints (PRINCIPLES.md,
// principle 3). What it decides and writes is the Go API's.
//
//	cockpit keygen alice        writes ~/.kton-keys/alice.key + alice.pub
//	                                   ~/.kton-keys/alice-claims.key + .pub
//	cockpit keygen --agent lanes-listener [--tier agents]
//	                            an agent's key for say --as (SPEC §8.7): into the keyring say --as reads,
//	                            never bound, a taken name refused; see cockpit.KeygenRequest.Agent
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
	"path/filepath"
	"strings"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"kton.dev/plankton/keys"
)

const keygenUsage = "usage: cockpit keygen [--encrypt] <name>      (e.g. cockpit keygen alice)\n" +
	"       cockpit keygen --agent <name> [--tier <tier>] [--encrypt]   (e.g. cockpit keygen --agent lanes-listener --tier agents)"

func runKeygen(ctx context.Context, args []string) error {
	req := cockpit.KeygenRequest{Passphrase: keys.NewPassphrase}
	var names []string
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "--encrypt":
			req.Encrypt = true
		case a == "--agent" && i+1 < len(args) && !strings.HasPrefix(args[i+1], "-"):
			req.Agent, i = true, i+1
			names = append(names, args[i])
		case a == "--tier" && i+1 < len(args) && !strings.HasPrefix(args[i+1], "-"):
			req.Tier, i = args[i+1], i+1
		case a == "" || strings.HasPrefix(a, "-"):
			return fmt.Errorf("%s", keygenUsage)
		default:
			names = append(names, a)
		}
	}
	if len(names) != 1 || (req.Tier != "" && !req.Agent) {
		return fmt.Errorf("%s", keygenUsage)
	}
	req.Name = names[0]
	res, err := cockpit.Keygen(ctx, req)
	if res != nil {
		printKeygen(res)
	}
	if err == nil && res.Agent == nil && res.Repo == nil {
		fmt.Printf("\n  no checkout signs with it yet: in a repository that `cockpit init` has set up, run `cockpit keygen %s` again\n", res.Name)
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
	if res.Agent != nil {
		printAgent(res)
		return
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

// printAgent says an agent key's ids, where it is registered and what is left for say --as to sign with it.
func printAgent(res *cockpit.KeygenResult) {
	a := res.Agent
	fmt.Printf("\n  agent %s, in the keyring %s:\n", res.Name, res.Ring)
	for i, k := range res.Keys {
		what := "foton key"
		if i == 1 {
			what = "claim key"
		}
		fmt.Printf("    %s  keyid %s\n", what, k.KeyID)
	}
	switch {
	case a.KeyringSet:
		fmt.Printf("  %s names this keyring now (identity.keyring)\n", a.IdentityFile)
	case a.IdentityFile != "":
		fmt.Printf("  the keyring of %s (identity.keyring)\n", a.IdentityFile)
	default:
		fmt.Printf("  no checkout identity here: in the repository it signs in, %s's \"keyring\" must name %s\n",
			config.Rel("local/"+config.IdentityFile), res.Ring)
	}
	if a.Tier != "" {
		fmt.Printf("  trusted in tier %s: %s — commit them and %s\n", a.Tier, strings.Join(a.PublicKeys, ", "), config.Rel(config.ConfigFile))
		fmt.Printf("  sign as it: cockpit say … --as %s\n", res.Name)
		return
	}
	fmt.Printf("  not trusted anywhere yet: in the repository it signs in, run cockpit keygen --agent with --tier, or put\n"+
		"  %s.pub and %s-claims.pub into %s and name the tier in trust.tiers\n",
		filepath.Join(res.Ring, res.Name), filepath.Join(res.Ring, res.Name), config.Rel("keys/<tier>/"))
}
