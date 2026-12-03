package cli

// scope.go is the operator's side of scopes on the command line: opening one, sealing it into its
// parent, and checking one somebody sent you. It parses, calls cockpit.ScopeSeed / ScopeSeal /
// ScopeRead and prints; what they decide lives in the Go API (PRINCIPLES.md, principle 3).
//
// None of it is a verb. A session chains claims into a scope the configuration already names; it
// cannot open one, cannot seal one, and cannot reach a registry other than its own. These three
// are work done at a desk, like `doctor` and `show`.
//
// There is deliberately no `share`. A scope IS one append-only file —
// registry/nekton/objects/<scope-id>.nekton.jsonl, with the seed as its first line — so handing one
// over is `cp`, and a subcommand whose whole content is resolving a name to a path would be
// ceremony. What the cockpit adds is on the RECEIVING side, where a foreign file has to be judged
// against this repository's own trust configuration; that is `scope read`.

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/kton-protocol/kton-cockpit/cockpit"
)

func runScope(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: cockpit scope <seed|seal|read> ...")
	}
	switch args[0] {
	case "seed":
		return scopeSeed(ctx, args[1:])
	case "seal":
		return scopeSeal(ctx, args[1:])
	case "read":
		return scopeRead(ctx, args[1:])
	default:
		return fmt.Errorf("unknown scope command %q (seed, seal, read)", args[0])
	}
}

// scopeSeed opens a scope and prints the line to paste into the configuration. It does NOT edit the
// config: `cockpit.config.json` is the one file a session cannot reach, and a tool that rewrote it
// would make the ceiling something a process changes rather than something a person sets.
func scopeSeed(ctx context.Context, args []string) error {
	var req cockpit.ScopeSeedRequest
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--parent":
			i++
			if i >= len(args) {
				return fmt.Errorf("--parent expects the name of a scope this repo configures, or a scope id")
			}
			req.Parent = args[i]
		case "--as":
			i++
			if i >= len(args) {
				return fmt.Errorf("--as expects a key name of identity.keyring (<name>-claims.key)")
			}
			req.As = args[i]
		default:
			if strings.HasPrefix(args[i], "-") {
				return fmt.Errorf("unknown flag %q; usage: cockpit scope seed <name> [--parent <configured-name|scope-id>] [--as <key>]", args[i])
			}
			if req.Name != "" {
				return fmt.Errorf("seed takes one name, got %q and %q", req.Name, args[i])
			}
			req.Name = args[i]
		}
	}
	if req.Name == "" {
		return fmt.Errorf("usage: cockpit scope seed <name> [--parent <configured-name|scope-id>] [--as <key>]")
	}
	res, err := cockpit.New(cockpit.Start{}).ScopeSeed(ctx, req)
	if err != nil { // also when it is opened but committing failed: the error says not to seed it again
		return err
	}
	fmt.Printf("opened scope %q\n  %s\n", res.Name, res.ID)
	fmt.Printf("  signed by %s (keyid %s)\n", graphicOnly(res.Key), shortKeyID(res.KeyID))
	if res.Parent != "" {
		fmt.Printf("  under parent %s — `cockpit scope seal %s` records its head there\n", res.Parent, res.Name)
	} else {
		fmt.Printf("  with no parent, so it cannot be sealed. A seal records this scope's head in a\n" +
			"  parent chain, which is what makes a later rewind detectable; a scope that wants one\n" +
			"  must name its parent at birth, because the seed covers it.\n")
	}
	fmt.Printf("\nAdd it to .kton/cockpit.config.json so claims may name it:\n")
	fmt.Printf("  %s\n", res.ConfigLine)
	return nil
}

// scopeSeal records the scope's current head in its parent. Repeatable on purpose: see
// cockpit.ScopeSeal.
func scopeSeal(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("usage: cockpit scope seal <configured-scope-name>")
	}
	res, err := cockpit.New(cockpit.Start{}).ScopeSeal(ctx, cockpit.ScopeSealRequest{Name: args[0]})
	if res != nil {
		for _, w := range res.Warnings {
			fmt.Fprintf(os.Stderr, "warning: %s\n", w)
		}
	}
	if err != nil {
		return err
	}
	fmt.Printf("sealed %q at %s\n", res.Name, graphicOnly(res.Head))
	fmt.Printf("  %d claim(s) are now fixed: a chain rewound behind this head no longer matches what\n"+
		"  the parent carries.\n", res.ChainLength)
	fmt.Printf("  recorded in parent %s as %s\n", graphicOnly(res.Parent), graphicOnly(res.ClaimID))
	return nil
}

// scopeRead judges a scope somebody sent, against THIS repository's trust configuration, without
// letting any of it into this repository's own registry (cockpit.ScopeRead).
func scopeRead(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("usage: cockpit scope read <received-scope-file.nekton.jsonl>")
	}
	res, err := cockpit.New(cockpit.Start{}).ScopeRead(ctx, cockpit.ScopeReadRequest{File: args[0]})
	if err != nil {
		return err
	}
	fmt.Println(graphicOnly(res.Line))
	fmt.Printf("\nnothing was ingested: this file was read where it lies and the copy is gone.\n")
	return nil
}

func shortKeyID(id string) string {
	if len(id) > 16 {
		return id[:16]
	}
	return id
}
