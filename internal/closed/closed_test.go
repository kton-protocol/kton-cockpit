package closed_test

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	nregistry "kton.dev/nekton/registry"
	"kton.dev/plankton/core"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/cockpit/source"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/closed"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/testrepo"
)

// These hold ADR-023's judgment of a close: who may close a scope, which of a scope's closes and reopens
// decides, and what voids a close. Every one is read through the kernel from a repository built the way
// an operator builds one, and each guard has a test that fails without it.

const none = "sha256:0000000000000000000000000000000000000000000000000000000000000000"

// scopes is a repository with a parent scope and a scope "dryrun" under it, and two claims in dryrun.
func scopes(t *testing.T) (r *testrepo.Repo, parent, child string) {
	t.Helper()
	r = testrepo.New(t)
	parent, child = r.ClosableScopes(t)
	say(t, "dryrun", "one")
	say(t, "dryrun", "two")
	return r, parent, child
}

func say(t *testing.T, scope, step string) string {
	t.Helper()
	out, err := cockpit.New(cockpit.Start{}).Say(context.Background(), cockpit.SayRequest{Subject: "urn:example:x", Template: "working-on", Scope: scope,
		Fields: map[string]string{"step": step, "by-session": testrepo.SessionID}})
	if err != nil {
		t.Fatalf("say into %s: %v", scope, err)
	}
	return out.ClaimID
}

func read(t *testing.T, r *testrepo.Repo) *closed.Set {
	t.Helper()
	cfg := r.Config(t)
	set, err := closed.Read(context.Background(), cfg, binaries.New(cfg))
	if err != nil {
		t.Fatal(err)
	}
	return set
}

// state is the one scope in the set, or "" when none is listed.
func state(t *testing.T, r *testrepo.Repo) string {
	t.Helper()
	set := read(t, r)
	if len(set.Scopes) == 0 {
		return ""
	}
	if len(set.Scopes) != 1 {
		t.Fatalf("want one closed scope, got %+v", set.Scopes)
	}
	return set.Scopes[0].State
}

func TestClosed_ACloseByTheCloseTierLeavesTheScopeOut(t *testing.T) {
	r, parent, child := scopes(t)
	if s := state(t, r); s != "" {
		t.Fatalf("nothing is closed yet, got %q", s)
	}
	id := r.ScopeClose(t, "dryrun")
	set := read(t, r)
	if len(set.Effective()) != 1 {
		t.Fatalf("want the scope closed, got %+v", set.Scopes)
	}
	c := set.Effective()[0]
	if c.Seed != child || c.Parent != parent || c.Label != "dryrun" || c.Close.ID != id || c.Records != 2 || c.Close.SignerName != testrepo.SessionID+"-claims" {
		t.Errorf("the close is read wrongly: %+v", c)
	}
	if tip, _, _ := r.ScopeHead(t, child); c.Close.Head != tip {
		t.Errorf("the close names %s, the scope's head is %s", c.Close.Head, tip)
	}

	// A reopen by the same authority loads the scope again, and the latest of the two decides: closing it
	// again is a new close that is the latest.
	r.ScopeReopen(t, "dryrun")
	if s := state(t, r); s != "" {
		t.Fatalf("a reopen loads the scope again, got %q", s)
	}
	r.ScopeClose(t, "dryrun")
	if s := state(t, r); s != closed.Valid {
		t.Fatalf("closed again after the reopen, got %q", s)
	}
}

// A second DSSE signature on a seed in a federated registry makes any key a seed signer. What decides
// who may close is this repository's own tier and pin, never who signed the seed (kton-review C1).
func TestClosed_AKeyThatCoSignedTheSeedMayNotClose(t *testing.T) {
	r, parent, child := scopes(t)
	other := r.NewKey(t, "other")
	r.TrustKey(t, "self", "other") // trusted like any key of the repository, but not a closing one
	cfg := r.Config(t)
	run := binaries.New(cfg)

	// The seed as a second registry holds it, with the other key's signature beside the first.
	seed, err := run.Seed(context.Background(), child)
	if err != nil {
		t.Fatal(err)
	}
	var env core.Envelope
	if err := json.Unmarshal(seed.Envelope, &env); err != nil {
		t.Fatal(err)
	}
	priv, err := run.SigningKey(other)
	if err != nil {
		t.Fatal(err)
	}
	payload, _ := env.PayloadBytes()
	pub := priv.Public().(ed25519.PublicKey)
	env.Signatures = append(env.Signatures, struct {
		KeyID string `json:"keyid"`
		Sig   string `json:"sig"`
	}{core.KeyIDHex(pub), base64.StdEncoding.EncodeToString(ed25519.Sign(priv, core.PAE(env.PayloadType, payload)))})
	peer := testrepo.New(t)
	reg, err := nregistry.Open(filepath.Join(peer.Root, config.Dir, "nekton"))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := reg.Add(env); err != nil {
		t.Fatal(err)
	}
	raw := cfg.Raw
	raw.Federation.Sources = nil
	addSource(t, &raw, "peer", peer.Root)
	r.WriteConfig(t, raw)

	head, parentHead := heads(t, r, child, parent)
	if _, err := run.CloseScope(context.Background(), child, head, parent, parentHead, other); err != nil {
		t.Fatal(err)
	}
	set := read(t, r)
	if len(set.Effective()) != 0 || len(set.Scopes) != 1 || set.Scopes[0].State != closed.InvalidSigner {
		t.Fatalf("a close by a key outside the close tier and not the lead has no effect, got %+v", set.Scopes)
	}
	if set.Scopes[0].Close.SignerName != "other" {
		t.Errorf("the refused close should still say who signed it: %+v", set.Scopes[0].Close)
	}
}

func TestClosed_APinnedLeadMayClose(t *testing.T) {
	r, parent, child := scopes(t)
	lead := r.NewKey(t, "lead")
	r.TrustKey(t, "self", "lead")
	cfg := r.Config(t)
	head, parentHead := heads(t, r, child, parent)
	run := binaries.New(cfg)

	// Not yet pinned: no effect.
	if _, err := run.CloseScope(context.Background(), child, head, parent, parentHead, lead); err != nil {
		t.Fatal(err)
	}
	if s := state(t, r); s != closed.InvalidSigner {
		t.Fatalf("an unpinned key's close has no effect, got %q", s)
	}
	// Pinned for that scope by name: the same claim counts.
	raw := cfg.Raw
	raw.Claims.Leads = map[string]string{"dryrun": filepath.Join(r.Keys, "lead.pub")}
	r.WriteConfig(t, raw)
	if s := state(t, r); s != closed.Valid {
		t.Fatalf("a close by the pinned lead is valid, got %q", s)
	}
	// Pinned for another scope: no effect on this one.
	raw.Claims.Leads = map[string]string{"commons": filepath.Join(r.Keys, "lead.pub")}
	r.WriteConfig(t, raw)
	if s := state(t, r); s != closed.InvalidSigner {
		t.Fatalf("the lead of another scope may not close this one, got %q", s)
	}
}

// A reopen by a key that may not close does not load the scope again.
func TestClosed_AReopenByAnotherKeyHasNoEffect(t *testing.T) {
	r, parent, child := scopes(t)
	other := r.NewKey(t, "other")
	r.TrustKey(t, "self", "other")
	r.ScopeClose(t, "dryrun")
	cfg := r.Config(t)
	_, parentHead := heads(t, r, child, parent)
	if _, err := binaries.New(cfg).ReopenScope(context.Background(), child, parent, parentHead, other); err != nil {
		t.Fatal(err)
	}
	if s := state(t, r); s != closed.Valid {
		t.Fatalf("a reopen by a key outside the close tier must not load the scope, got %q", s)
	}
}

// Whatever comes after the close voids it: the scope is loaded again and says why (kton-review C2, C3).
func TestClosed_WhatComesAfterTheCloseVoidsIt(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(t *testing.T, r *testrepo.Repo, child, head string)
		why    string
	}{
		{"a record after the close", func(t *testing.T, r *testrepo.Repo, child, head string) {
			r.ChainClaimDirectly(t, "urn:example:x", child, head, "late")
		}, "head is"},
		{"a branch behind the closing head", func(t *testing.T, r *testrepo.Repo, child, head string) {
			r.ChainClaimDirectly(t, "urn:example:x", child, child, "fork") // chained onto the seed, beside the chain
		}, "heads"},
		{"a record whose predecessor is not held", func(t *testing.T, r *testrepo.Repo, child, head string) {
			r.ChainClaimDirectly(t, "urn:example:x", child, none, "orphan")
		}, "do not resolve"},
		{"a line that does not parse", func(t *testing.T, r *testrepo.Repo, child, head string) {
			p := filepath.Join(r.Root, config.Dir, "nekton", "objects", "scope", strings.TrimPrefix(child, "sha256:")+".nekton.jsonl")
			f, err := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0o644)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			if _, err := f.WriteString("{not json\n"); err != nil {
				t.Fatal(err)
			}
		}, "do not parse"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, _, child := scopes(t)
			r.ScopeClose(t, "dryrun")
			if s := state(t, r); s != closed.Valid {
				t.Fatalf("closed before the change, got %q", s)
			}
			head, _, _ := r.ScopeHead(t, child)
			tc.change(t, r, child, head)
			set := read(t, r)
			if len(set.Effective()) != 0 {
				t.Fatalf("the scope must be loaded again, got %+v", set.Scopes)
			}
			if len(set.Scopes) != 1 || set.Scopes[0].State != closed.Void || !strings.Contains(set.Scopes[0].Why, tc.why) {
				t.Fatalf("want a void close saying %q, got %+v", tc.why, set.Scopes)
			}
		})
	}
}

// A record that reaches the scope from another registry voids the close as one written here does.
func TestClosed_ARecordFromAFederationSourceVoidsIt(t *testing.T) {
	r, _, child := scopes(t)
	r.ScopeClose(t, "dryrun")
	head, _, _ := r.ScopeHead(t, child)

	peer := testrepo.New(t)
	peerScopes := filepath.Join(peer.Root, config.Dir, "nekton", "objects", "scope")
	if err := os.MkdirAll(peerScopes, 0o755); err != nil {
		t.Fatal(err)
	}
	// The peer holds the scope as ours does, and chains one more claim onto its head.
	file := strings.TrimPrefix(child, "sha256:") + ".nekton.jsonl"
	b, err := os.ReadFile(filepath.Join(r.Root, config.Dir, "nekton", "objects", "scope", file))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(peerScopes, file), b, 0o644); err != nil {
		t.Fatal(err)
	}
	peer.ChainClaimDirectly(t, "urn:example:x", child, head, "from-the-peer")

	raw := r.Config(t).Raw
	addSource(t, &raw, "peer", peer.Root)
	r.WriteConfig(t, raw)
	set := read(t, r)
	if len(set.Effective()) != 0 || len(set.Scopes) != 1 || set.Scopes[0].State != closed.Void {
		t.Fatalf("a record from a source must void the close, got %+v", set.Scopes)
	}
}

// A close counts where the scope's seed says it belongs: in its parent's chain. The same claim in
// another scope, signed by the same key, says nothing about this one.
func TestClosed_ACloseNotChainedIntoTheParentHasNoEffect(t *testing.T) {
	r, _, child := scopes(t)
	elsewhere := r.SeedScope(t, "elsewhere")
	head, elsewhereHead := heads(t, r, child, elsewhere)
	cfg := r.Config(t)
	if _, err := binaries.New(cfg).CloseScope(context.Background(), child, head, elsewhere, elsewhereHead, cfg.NektonKey); err != nil {
		t.Fatal(err)
	}
	set := read(t, r)
	if len(set.Effective()) != 0 || len(set.Scopes) != 1 || !strings.Contains(set.Scopes[0].Why, "parent") {
		t.Fatalf("a close chained into another scope than the parent has no effect, got %+v", set.Scopes)
	}
}

// A close names the whole scope, so one that cannot is not written.
func TestClosed_ScopeCloseRefusesWhatItCannotName(t *testing.T) {
	r, _, child := scopes(t)
	head, _, _ := r.ScopeHead(t, child)
	r.ChainClaimDirectly(t, "urn:example:x", child, child, "fork")
	out, code := r.Cockpit(t, "scope", "close", "dryrun")
	if code == 0 || !strings.Contains(out, "heads") {
		t.Fatalf("closing a branched scope must be refused, got %d: %s", code, out)
	}
	_ = head
	if s := state(t, r); s != "" {
		t.Fatalf("nothing was written, got %q", s)
	}

	r2, _, _ := scopes(t)
	other := r2.NewKey(t, "other")
	r2.WriteIdentity(t, config.Identity{SessionID: testrepo.SessionID, PlanktonKey: r2.Key(testrepo.SessionID), NektonKey: other})
	out, code = r2.Cockpit(t, "scope", "close", "dryrun")
	if code != 2 || !strings.Contains(out, `not in the "close" trust tier`) {
		t.Fatalf("a key that could not close must be refused before it signs, got %d: %s", code, out)
	}
}

func TestClosed_SayIntoAClosedScopeIsRefusedAndStoresNothing(t *testing.T) {
	r, parent, child := scopes(t)
	r.ScopeClose(t, "dryrun")
	tipBefore, lenBefore, _ := r.ScopeHead(t, child)
	parentBefore, _, _ := r.ScopeHead(t, parent)
	_, err := cockpit.New(cockpit.Start{}).Say(context.Background(), cockpit.SayRequest{Subject: "urn:example:x", Template: "working-on", Scope: "dryrun",
		Fields: map[string]string{"step": "late", "by-session": testrepo.SessionID}})
	var ref *cockpit.Refusal
	if !errors.As(err, &ref) || ref.Code != "scope.closed" {
		t.Fatalf("want scope.closed, got %v", err)
	}
	if tip, n, _ := r.ScopeHead(t, child); tip != tipBefore || n != lenBefore {
		t.Fatalf("a refused claim stored something: %s/%d -> %s/%d", tipBefore, lenBefore, tip, n)
	}
	// A batch is refused as a whole, naming the claim, and stores nothing of it either.
	one := cockpit.SayRequest{Subject: "urn:example:x", Template: "working-on", Scope: "commons", Fields: map[string]string{"step": "a", "by-session": testrepo.SessionID}}
	two := cockpit.SayRequest{Subject: "urn:example:x", Template: "working-on", Scope: "dryrun", Fields: map[string]string{"step": "b", "by-session": testrepo.SessionID}}
	_, err = cockpit.New(cockpit.Start{}).SayBatch(context.Background(), cockpit.SayBatchRequest{Claims: []cockpit.SayRequest{one, two}})
	if !errors.As(err, &ref) || ref.Code != "scope.closed" {
		t.Fatalf("a batch with a claim into a closed scope: want scope.closed, got %v", err)
	}
	if tip, n, _ := r.ScopeHead(t, child); tip != tipBefore || n != lenBefore {
		t.Fatalf("a refused batch stored something in the closed scope: %s/%d", tip, n)
	}
	if tip, _, _ := r.ScopeHead(t, parent); tip != parentBefore {
		t.Fatalf("a refused batch stored its other claim: the parent moved to %s", tip)
	}
	// Reopened, it takes claims again.
	r.ScopeReopen(t, "dryrun")
	say(t, "dryrun", "after-the-reopen")
}

func TestClosed_AskThatNamesAClosedScopeIsRefused(t *testing.T) {
	r, _, child := scopes(t)
	for _, in := range []cockpit.AskRequest{
		{Query: "scope", Ref: "dryrun"},
		{Query: "scope", Ref: child},
		{Query: "about", Ref: child},
		{Query: "about", Ref: none, Filter: &cockpit.AskFilter{Scope: child}},
	} {
		if _, err := cockpit.New(cockpit.Start{}).Ask(context.Background(), in); err != nil {
			t.Fatalf("open scope, %+v: %v", in, err)
		}
	}
	r.ScopeClose(t, "dryrun")
	for _, in := range []cockpit.AskRequest{
		{Query: "scope", Ref: "dryrun"},
		{Query: "scope", Ref: child},
		{Query: "about", Ref: child},
		{Query: "about", Ref: none, Filter: &cockpit.AskFilter{Scope: child}},
	} {
		_, err := cockpit.New(cockpit.Start{}).Ask(context.Background(), in)
		var ref *cockpit.Refusal
		if !errors.As(err, &ref) || ref.Code != "scope.closed" || !strings.Contains(ref.Reason, child) || !strings.Contains(ref.Reason, "--with-closed") {
			t.Errorf("%+v: want scope.closed naming the scope and how to load it, got %v", in, err)
		}
	}
	// Nothing about another scope changes.
	if _, err := cockpit.New(cockpit.Start{}).Ask(context.Background(), cockpit.AskRequest{Query: "scope", Ref: "commons"}); err != nil {
		t.Errorf("an open scope is still answered: %v", err)
	}
}

func TestClosed_ScopeListNamesWhoWhenWhereAndWhetherItCounts(t *testing.T) {
	r, parent, child := scopes(t)
	id := r.ScopeClose(t, "dryrun")
	out, _, code := r.CockpitSplit(t, "scope", "list", "--closed", "--json")
	if code != 0 {
		t.Fatalf("scope list exited %d", code)
	}
	var got struct {
		Closed []closed.Scope `json:"closed"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil || len(got.Closed) != 1 {
		t.Fatalf("scope list --closed --json: %v\n%s", err, out)
	}
	c := got.Closed[0]
	if c.Seed != child || c.Label != "dryrun" || c.Parent != parent || c.Close.ID != id || c.Close.Signer == "" || c.Close.When == "" || c.Close.Head == "" || c.Records != 2 || c.State != "valid" {
		t.Errorf("the listing is incomplete: %+v", c)
	}
	text, code := r.Cockpit(t, "scope", "list", "--closed")
	if code != 0 || !strings.Contains(text, "dryrun") || !strings.Contains(text, "valid") || !strings.Contains(text, "2 claim(s)") {
		t.Errorf("the text listing: %d\n%s", code, text)
	}
}

// heads are the heads a close of child under parent names and chains after.
func heads(t *testing.T, r *testrepo.Repo, child, parent string) (head, parentHead string) {
	t.Helper()
	head, _, _ = r.ScopeHead(t, child)
	parentHead, _, _ = r.ScopeHead(t, parent)
	return head, parentHead
}

func addSource(t *testing.T, raw *config.Raw, name, dir string) {
	t.Helper()
	b, _ := json.Marshal(map[string]string{"name": name, "kind": "dir", "path": dir})
	var s source.Spec
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatal(err)
	}
	raw.Federation.Sources = append(raw.Federation.Sources, s)
}
