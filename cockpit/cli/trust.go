package cli

// trust.go is the operator's side of trust tiers: it parses, calls the Go API (cockpit.TrustAdd,
// TrustList, TrustRemove) and prints (PRINCIPLES.md, principle 3).
//
//	cockpit trust add <tier> <source> [--yes]   source: a peer's checkout, or a git URL
//	cockpit trust list
//	cockpit trust remove <tier>
//
// It decides nothing. `add` without --yes only shows what would be trusted — the keyids, and the
// commit they were read at — so the call is made by someone who has seen them.

import (
	"context"
	"fmt"
	"strings"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/internal/config"
)

// Tier and TierKey are `trust list --json`'s entries, which serve's trust/list answers with too.
type (
	Tier    = cockpit.TrustTier
	TierKey = cockpit.TrustTierKey
)

func runTrust(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: cockpit trust add <tier> <source> [--yes] | list | remove <tier>")
	}
	switch args[0] {
	case "add":
		return trustAdd(ctx, args[1:])
	case "list":
		return trustList(ctx, hasFlag(args[1:], "--json"))
	case "remove":
		return trustRemove(ctx, args[1:])
	}
	return fmt.Errorf("usage: cockpit trust add <tier> <source> [--yes] | list | remove <tier>")
}

func trustAdd(ctx context.Context, args []string) error {
	yes := false
	var pos []string
	for _, a := range args {
		if a == "--yes" {
			yes = true
			continue
		}
		pos = append(pos, a)
	}
	if len(pos) != 2 || strings.HasPrefix(pos[0], "-") {
		return fmt.Errorf("usage: cockpit trust add <tier> <source> [--yes]\n" +
			"  <source> is a peer's checkout, or a git URL (https://github.com/<owner>/<repo>)")
	}
	res, err := cockpit.New(cockpit.Start{}).TrustAdd(ctx, cockpit.TrustAddRequest{Tier: pos[0], Source: pos[1], Yes: yes})
	if res != nil {
		printTrustAdd(res)
	}
	return err
}

func printTrustAdd(res *cockpit.TrustAddResult) {
	fmt.Printf("%s, read at %s:\n", graphicOnly(res.Source), graphicOnly(res.ReadAt))
	added := 0
	for _, k := range res.Keys {
		switch k.Status {
		case cockpit.TrustKeyOwn:
			fmt.Printf("  %-28s %s  this repository's own key — skipped\n", graphicOnly(k.Name), shortID(k.KeyID))
		case cockpit.TrustKeyElsewhere:
			fmt.Printf("  %-28s %s  already trusted in tier %s — skipped\n", graphicOnly(k.Name), shortID(k.KeyID), k.Tier)
		case cockpit.TrustKeyPresent:
			fmt.Printf("  %-28s keyid %s  (already in tier %s)\n", graphicOnly(k.Name), shortID(k.KeyID), res.Tier)
		case cockpit.TrustKeyNew:
			added++
			fmt.Printf("  %-28s keyid %s  → %s  (new)\n", graphicOnly(k.Name), shortID(k.KeyID), graphicOnly(k.Path))
		}
	}
	if added == 0 {
		fmt.Println("nothing to add")
		return
	}
	if !res.Written {
		fmt.Printf("\nrecords these keys signed will count in tier %s. If that is right:\n  cockpit trust add %s %s --yes\n", res.Tier, res.Tier, res.Source)
		return
	}
	fmt.Printf("\ntier %s: %d key(s) added. Commit %s/ and %s.\n", res.Tier, res.Added, config.Rel("keys/"+res.Tier), config.Rel(config.ConfigFile))
}

func trustList(ctx context.Context, asJSON bool) error {
	tiers, err := cockpit.New(cockpit.Start{}).TrustList(ctx)
	if err != nil {
		return err
	}
	if asJSON {
		return printJSON(tiers)
	}
	for _, t := range tiers {
		fmt.Printf("%s  (%s/)\n", graphicOnly(t.Name), graphicOnly(t.Dir))
		if len(t.Keys) == 0 {
			fmt.Println("  (no keys — nothing counts in this tier)")
		}
		for _, k := range t.Keys {
			if k.Problem != "" {
				fmt.Printf("  %-40s %s\n", graphicOnly(k.File), graphicOnly(strings.ToUpper(k.Problem)))
				continue
			}
			fmt.Printf("  %-40s keyid %s\n", graphicOnly(k.File), shortID(k.KeyID))
		}
	}
	return nil
}

func trustRemove(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("usage: cockpit trust remove <tier>")
	}
	res, err := cockpit.New(cockpit.Start{}).TrustRemove(ctx, args[0])
	if err != nil {
		return err
	}
	fmt.Printf("tier %s removed; records only its keys signed no longer count here. %s/ stays in place.\n", res.Tier, res.Dir)
	return nil
}

func shortID(id string) string {
	if len(id) > 16 {
		return id[:16]
	}
	return id
}
