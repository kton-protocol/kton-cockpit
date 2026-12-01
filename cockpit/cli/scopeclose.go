package cli

// scopeclose.go is the operator's side of ADR-023: closing a scope that is finished, reopening one, and
// listing what this repository reads as closed.
//
// Like a seal, a close is a claim written without a template into the scope's parent, reachable only
// from here and never from the claim ceiling a session writes against. Writing one is not deciding
// that it counts: every reader judges it again against its own configuration (internal/closed), so what
// is checked here is only that this repository's own key could close the scope and that the scope is
// in a state a close can name, which keeps a close that could never be valid from being written.

import (
	"context"
	"fmt"
	"strings"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/closed"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/index"
)

// scopeClose is `cockpit scope close <scope>` and, with closing false, `cockpit scope reopen <scope>`.
// <scope> is a name this repository configures or a seed id.
func scopeClose(ctx context.Context, args []string, closing bool) error {
	verb := map[bool]string{true: "close", false: "reopen"}[closing]
	if len(args) != 1 {
		return fmt.Errorf("usage: cockpit scope %s <configured-scope-name|seed-id>", verb)
	}
	cfg, err := config.Load(ctx, ".")
	if err != nil {
		return err
	}
	child, err := resolveScopeRef(cfg, args[0])
	if err != nil {
		return err
	}
	if child == "" {
		return fmt.Errorf("usage: cockpit scope %s <configured-scope-name|seed-id>", verb)
	}

	r := binaries.New(cfg)
	if err := cockpit.UnlockKeys(r, cfg.NektonKey); err != nil {
		return err
	}
	// From reading the heads until the claim is stored, as seal and say do.
	unlock, err := r.LockClaims()
	if err != nil {
		return err
	}
	locked := true
	release := func() {
		if locked {
			locked = false
			unlock()
		}
	}
	defer release()

	seed, err := r.Seed(ctx, child)
	if err != nil {
		return err
	}
	if seed.Parent == "" {
		return fmt.Errorf("scope %q (%s) names no parent, so a %s has nowhere to be recorded: it is a claim in the parent's chain,\n"+
			"  and a seed covers its parent, so this cannot be added afterwards", args[0], child, verb)
	}
	keyID, err := r.SignerKeyID(ctx, cfg.NektonKey)
	if err != nil {
		return err
	}
	if !closed.Authorized(cfg, child, keyID) {
		return &cockpit.Refusal{Code: "scope.close-unauthorized", Clause: "ADR-023 D1",
			Reason: fmt.Sprintf("this checkout's signing key (%s) is not in the %q trust tier and is not the lead pinned for %s in claims.leads, "+
				"so a %s it signed would count for no reader. Close from a checkout whose key is, or pin this key", keyID, config.CloseTier, args[0], verb)}
	}
	set, err := closed.Read(ctx, cfg, index.Open(cfg))
	if err != nil {
		return err
	}
	var now *closed.Scope
	for i := range set.Scopes {
		if closed.Hex(set.Scopes[i].Seed) == closed.Hex(child) && set.Scopes[i].State != closed.InvalidSigner {
			now = &set.Scopes[i]
		}
	}
	st, err := r.ScopeState(ctx, child)
	if err != nil {
		return err
	}
	parentHead, err := r.Head(ctx, seed.Parent)
	if err != nil {
		return fmt.Errorf("scope %q names parent %s, which this registry does not hold: %w", args[0], seed.Parent, err)
	}

	var id string
	if closing {
		switch {
		case now != nil && now.State == closed.Valid:
			return &cockpit.Refusal{Code: "scope.closed", Clause: "ADR-023 D1", Reason: fmt.Sprintf("%s is closed already (%s)", args[0], now.Close.ID)}
		case !st.Known:
			return fmt.Errorf("no registry this repository reads holds the seed of %s", child)
		case st.Unreadable > 0:
			return fmt.Errorf("%d line(s) of %s's files do not parse, so its head is not known; a close names the whole scope", st.Unreadable, args[0])
		case st.Unresolved > 0:
			return fmt.Errorf("%d claim(s) of %s do not resolve (a predecessor this repository does not hold), so its head may not be its last; a close names the whole scope", st.Unresolved, args[0])
		case len(st.Heads) != 1:
			return fmt.Errorf("%s has %d heads (a branch); a close names one head, so it would leave the others unsaid. Settle the branch first (`cockpit ask scope` shows them)", args[0], len(st.Heads))
		}
		if id, err = r.CloseScope(ctx, child, st.Heads[0], seed.Parent, parentHead.Heads[0], cfg.NektonKey); err != nil {
			return err
		}
	} else {
		if now == nil || now.State != closed.Valid {
			why := "it is not closed"
			if now != nil {
				why = "its close is void (" + now.Why + "), so it is loaded already"
			}
			return fmt.Errorf("%s: nothing to reopen: %s", args[0], why)
		}
		if id, err = r.ReopenScope(ctx, child, seed.Parent, parentHead.Heads[0], cfg.NektonKey); err != nil {
			return err
		}
	}
	release()
	if _, err := cockpit.PersistStrict(ctx, cfg, []string{config.Rel("nekton")}, "scope: "+verb+" "+args[0]); err != nil {
		return fmt.Errorf("the %s was recorded but committing it failed: %w", verb, err)
	}
	if closing {
		fmt.Printf("closed %q at %s\n", args[0], graphicOnly(st.Heads[0]))
		fmt.Printf("  %d claim(s) are left out of every view that reads this repository's registries; `cockpit scope list --closed` shows it.\n", st.ChainLen)
	} else {
		fmt.Printf("reopened %q: it is loaded again\n", args[0])
	}
	fmt.Printf("  recorded in parent %s as %s\n", graphicOnly(seed.Parent), graphicOnly(id))
	return nil
}

// scopeList is `cockpit scope list --closed [--json]`: every closed scope the registries hold, each
// with who closed it, when, at which head, under which parent, how many claims it holds and whether
// the close counts.
func scopeList(ctx context.Context, args []string) error {
	asJSON := hasFlag(args, "--json")
	if !hasFlag(args, "--closed") {
		return fmt.Errorf("usage: cockpit scope list --closed [--json]")
	}
	cfg, err := config.Load(ctx, ".")
	if err != nil {
		return err
	}
	set, err := closed.Read(ctx, cfg, index.Open(cfg))
	if err != nil {
		return err
	}
	if asJSON {
		out := set.Scopes
		if out == nil {
			out = []closed.Scope{}
		}
		return printJSON(map[string]any{"closed": out})
	}
	if len(set.Scopes) == 0 {
		fmt.Println("no scope is closed")
		return nil
	}
	fmt.Printf("%d closed scope(s):\n", len(set.Scopes))
	for _, c := range set.Scopes {
		name := c.Label
		if name == "" {
			name = "(unnamed)"
		}
		line := fmt.Sprintf("  %s  %s  %s", graphicOnly(name), graphicOnly(c.Seed), c.State)
		if c.Why != "" {
			line += ": " + graphicOnly(c.Why)
		}
		fmt.Println(line)
		by := c.Close.SignerName
		if by == "" {
			by = c.Close.Signer
		}
		fmt.Printf("    closed by %s at %s, head %s\n", graphicOnly(strings.TrimSpace(by)), graphicOnly(c.Close.When), graphicOnly(c.Close.Head))
		fmt.Printf("    %d claim(s), parent %s, close claim %s\n", c.Records, graphicOnly(c.Parent), graphicOnly(c.Close.ID))
	}
	return nil
}
