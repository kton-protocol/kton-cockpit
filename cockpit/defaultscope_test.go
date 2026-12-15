package cockpit

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
	"github.com/kton-protocol/kton-cockpit/internal/binaries"
	"github.com/kton-protocol/kton-cockpit/internal/config"
)

// branchScopeRepo is a repository with claims.defaultScope "branch" when on, used by the cockpit.
func branchScopeRepo(t *testing.T, on bool, edit ...func(*config.Raw)) *testrepo.Repo {
	t.Helper()
	r := testrepo.New(t)
	raw := testrepo.DefaultConfig()
	if on {
		raw.Claims.DefaultScope = config.DefaultScopeBranch
	}
	for _, e := range edit {
		e(&raw)
	}
	r.WriteConfig(t, raw)
	gitIn(t, r.Root, "commit", "--quiet", "--allow-empty", "-am", "the rule")
	r.Use(t)
	return r
}

func branchSay(t *testing.T, step, as string) (*SayResult, error) {
	t.Helper()
	return New(Start{}).Say(context.Background(), SayRequest{Subject: "urn:example:x", Template: "working-on", As: as,
		Fields: map[string]string{"step": step}})
}

// branchScopeBy is the scope named name that the key at keyPath seeded in r's registry, "" when none.
func branchScopeBy(t *testing.T, r *testrepo.Repo, name, keyPath string) string {
	t.Helper()
	id, err := binaries.New(r.Config(t)).OwnScope(context.Background(), name, keyPath)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// nektonFiles lists the files of r's claim registry with their sizes, to see that nothing was written.
func nektonFiles(t *testing.T, r *testrepo.Repo) string {
	t.Helper()
	var out []string
	filepath.Walk(filepath.Join(r.Root, ".kton", "nekton"), func(p string, fi os.FileInfo, err error) error {
		if err == nil && !fi.IsDir() {
			out = append(out, fmt.Sprintf("%s %d", p, fi.Size()))
		}
		return nil
	})
	sort.Strings(out)
	return strings.Join(out, "\n")
}

// Without the switch a claim that names no scope stands on its own, as before ADR-031.
func TestDefaultScope_OffLeavesAClaimUnscoped(t *testing.T) {
	r := branchScopeRepo(t, false)
	out, err := branchSay(t, "a", "")
	if err != nil {
		t.Fatal(err)
	}
	if out.Chain != nil {
		t.Errorf("the rule is off: want no chain, got %+v", out.Chain)
	}
	if id := branchScopeBy(t, r, "branch/main", r.Key(testrepo.SessionID+"-claims")); id != "" {
		t.Errorf("the rule is off: no branch scope may be seeded, got %s", id)
	}
}

// With the switch the first claim that names no scope seeds branch/<b> with the signing key and chains onto
// it, seed and claim in one commit; the next chains onto that claim and seeds nothing (ADR-031 items 2, 3).
func TestDefaultScope_TheFirstSaySeedsTheBranchScopeAndTheNextChainsOntoIt(t *testing.T) {
	r := branchScopeRepo(t, true)
	before := gitIn(t, r.Root, "rev-list", "--count", "HEAD")
	first, err := branchSay(t, "a", "")
	if err != nil {
		t.Fatal(err)
	}
	id := branchScopeBy(t, r, "branch/main", r.Key(testrepo.SessionID+"-claims"))
	if id == "" || first.Chain == nil || first.Chain.Scope != id || first.Chain.Prev != id || !first.Chain.Seeded || first.Chain.Branch != "main" {
		t.Fatalf("want the claim chained onto the new seed of branch/main %s, seeded: %+v", id, first.Chain)
	}
	if after := gitIn(t, r.Root, "rev-list", "--count", "HEAD"); after != plusOne(before) {
		t.Errorf("want the seed and the claim in one commit: %s commits before, %s after", before, after)
	}
	if !r.OriginContains(t, r.HeadSHA(t)) {
		t.Error("the seed and the claim were not pushed")
	}
	second, err := branchSay(t, "b", "")
	if err != nil {
		t.Fatal(err)
	}
	if second.Chain == nil || second.Chain.Scope != id || second.Chain.Prev != first.ClaimID || second.Chain.Seeded || second.Chain.Branch != "main" {
		t.Errorf("want the second claim chained onto the first, nothing seeded: %+v", second.Chain)
	}
	if tip, n, _ := r.ScopeHead(t, id); tip != second.ClaimID || n != 2 {
		t.Errorf("want the scope's head the second claim of two, got %s (%d)", tip, n)
	}
}

func plusOne(n string) string {
	i, _ := strconv.Atoi(n)
	return strconv.Itoa(i + 1)
}

// Two keys on one branch that never shared a seed each open their own branch/<b>: both scopes carry the
// name, and neither key writes into the other's (ADR-031 item 2). The keyring key says first, so the
// checkout's key finds no seed of its own.
func TestDefaultScope_TwoKeysOnOneBranchOpenTwoScopesOfOneName(t *testing.T) {
	ring := t.TempDir()
	pub := keyringKey(t, ring, "user-b")
	r := branchScopeRepo(t, true, func(raw *config.Raw) { raw.Trust.Tiers = append(raw.Trust.Tiers, "peers") })
	r.Write(t, ".kton/keys/peers/user-b-claims.pub", pub+"\n")
	r.SetKeyring(t, ring)

	b, err := branchSay(t, "b", "user-b")
	if err != nil {
		t.Fatal(err)
	}
	a, err := branchSay(t, "a", "")
	if err != nil {
		t.Fatal(err)
	}
	idB := branchScopeBy(t, r, "branch/main", filepath.Join(ring, "user-b-claims.key"))
	idA := branchScopeBy(t, r, "branch/main", r.Key(testrepo.SessionID+"-claims"))
	if idA == "" || idB == "" || idA == idB {
		t.Fatalf("want two scopes named branch/main, one per key: %q %q", idA, idB)
	}
	if b.Chain == nil || b.Chain.Scope != idB || !b.Chain.Seeded || a.Chain == nil || a.Chain.Scope != idA || !a.Chain.Seeded {
		t.Errorf("want each key's claim in its own seeded scope: %+v %+v", b.Chain, a.Chain)
	}
	if a.Chain.Warning != "" || b.Chain.Warning != "" {
		t.Errorf("one writer per scope: no other-writer line expected: %q %q", a.Chain.Warning, b.Chain.Warning)
	}
}

// An explicit scope always wins: the claim goes there, and no branch scope is opened (ADR-031 item 6).
func TestDefaultScope_AnExplicitScopeWins(t *testing.T) {
	var notes string
	r := branchScopeRepo(t, true)
	notes = r.SeedScope(t, "notes")
	raw := r.Config(t).Raw
	raw.Claims.Scopes = map[string]string{"notes": notes}
	r.WriteConfig(t, raw)
	out, err := New(Start{}).Say(context.Background(), SayRequest{Subject: "urn:example:x", Template: "working-on", Scope: "notes",
		Fields: map[string]string{"step": "a"}})
	if err != nil {
		t.Fatal(err)
	}
	if out.Chain == nil || out.Chain.Scope != notes || out.Chain.Seeded || out.Chain.Branch != "" {
		t.Errorf("want the claim in notes, nothing about a branch: %+v", out.Chain)
	}
	if id := branchScopeBy(t, r, "branch/main", r.Key(testrepo.SessionID+"-claims")); id != "" {
		t.Errorf("an explicit scope opened branch/main %s", id)
	}
}

// A detached HEAD is refused as scope.nobranch with ui-design's words, before anything is signed: no
// record, no commit (ADR-031 item 4). A batch is refused the same way.
func TestDefaultScope_ADetachedHeadIsRefusedAndNothingIsWritten(t *testing.T) {
	r := branchScopeRepo(t, true)
	gitIn(t, r.Root, "checkout", "--quiet", "--detach")
	head, files, status := r.HeadSHA(t), nektonFiles(t, r), gitIn(t, r.Root, "status", "--porcelain")
	_, err := branchSay(t, "a", "")
	const want = "Not on a branch (detached HEAD): name a scope with --scope <name>, or check out a branch."
	if ref := asRefusal(t, err); ref.Code != "scope.nobranch" || ref.Reason != want || len(ref.Stored) != 0 {
		t.Errorf("want scope.nobranch %q, got %+v", want, ref)
	}
	_, err = New(Start{}).SayBatch(context.Background(), SayBatchRequest{Claims: []SayRequest{
		{Subject: "urn:example:x", Template: "working-on", Fields: map[string]string{"step": "b"}}}})
	if refusalCode(err) != "scope.nobranch" {
		t.Errorf("a batch on a detached HEAD: want scope.nobranch, got %v", err)
	}
	if r.HeadSHA(t) != head || nektonFiles(t, r) != files || gitIn(t, r.Root, "status", "--porcelain") != status {
		t.Error("a refused say wrote something")
	}
	// With a scope named, a detached checkout says as before (a CI job names --scope).
	notes := r.SeedScope(t, "notes")
	raw := r.Config(t).Raw
	raw.Claims.Scopes = map[string]string{"notes": notes}
	r.WriteConfig(t, raw)
	if _, err := New(Start{}).Say(context.Background(), SayRequest{Subject: "urn:example:x", Template: "working-on", Scope: "notes",
		Fields: map[string]string{"step": "c"}}); err != nil && refusalCode(err) == "scope.nobranch" {
		t.Errorf("an explicit scope on a detached HEAD was refused: %v", err)
	}
}

// A backend without branches (local) refuses the rule as scope.nobranch, never falling back to unscoped.
func TestDefaultScope_ALocalRepositoryHasNoBranch(t *testing.T) {
	r := testrepo.NewLocal(t)
	raw := r.Config(t).Raw
	raw.Claims.DefaultScope = config.DefaultScopeBranch
	r.WriteConfig(t, raw)
	r.Use(t)
	files := nektonFiles(t, r)
	_, err := branchSay(t, "a", "")
	if ref := asRefusal(t, err); ref.Code != "scope.nobranch" || !strings.HasPrefix(ref.Reason, "Not on a branch (") {
		t.Errorf("want scope.nobranch, got %+v", ref)
	}
	if nektonFiles(t, r) != files {
		t.Error("a refused say wrote something")
	}
}

// A branch/<b> entry in claims.scopes pins the branch's scope: it is taken first, nothing is seeded.
func TestDefaultScope_AConfiguredEntryPinsTheBranchsScope(t *testing.T) {
	r := branchScopeRepo(t, true)
	pinned := r.SeedScope(t, "publish")
	raw := r.Config(t).Raw
	raw.Claims.Scopes = map[string]string{"branch/main": pinned}
	r.WriteConfig(t, raw)
	out, err := branchSay(t, "a", "")
	if err != nil {
		t.Fatal(err)
	}
	if out.Chain == nil || out.Chain.Scope != pinned || out.Chain.Seeded || out.Chain.Branch != "main" {
		t.Errorf("want the claim in the configured scope, nothing seeded: %+v", out.Chain)
	}
	if id := branchScopeBy(t, r, "branch/main", r.Key(testrepo.SessionID+"-claims")); id != "" {
		t.Errorf("a pinned branch scope was seeded again: %s", id)
	}
}

// A batch resolves the default once per signing key: the first claim seeds, the next chains onto it, and
// only the first says seeded (SPEC §8.9).
func TestDefaultScope_ABatchTakesTheDefault(t *testing.T) {
	r := branchScopeRepo(t, true)
	one := func(step string) SayRequest {
		return SayRequest{Subject: "urn:example:x", Template: "working-on", Fields: map[string]string{"step": step}}
	}
	out, err := New(Start{}).SayBatch(context.Background(), SayBatchRequest{Claims: []SayRequest{one("a"), one("b")}})
	if err != nil {
		t.Fatal(err)
	}
	id := branchScopeBy(t, r, "branch/main", r.Key(testrepo.SessionID+"-claims"))
	a, b := out.Claims[0].Chain, out.Claims[1].Chain
	if id == "" || a == nil || b == nil || a.Scope != id || b.Scope != id || a.Prev != id || b.Prev != out.Claims[0].ClaimID {
		t.Fatalf("want both claims chained in branch/main %s: %+v %+v", id, a, b)
	}
	if !a.Seeded || b.Seeded || a.Branch != "main" || b.Branch != "main" {
		t.Errorf("want seeded on the first claim only: %+v %+v", a, b)
	}
	again, err := New(Start{}).SayBatch(context.Background(), SayBatchRequest{Claims: []SayRequest{one("c")}})
	if err != nil {
		t.Fatal(err)
	}
	if c := again.Claims[0].Chain; c == nil || c.Scope != id || c.Prev != out.Claims[1].ClaimID || c.Seeded {
		t.Errorf("want the next batch chained onto the last claim, nothing seeded: %+v", c)
	}
}

// DefaultScope opens the branch's scope ahead of a first claim and commits the seed; asked again, it finds
// it (ADR-031 item 6). With the rule off it answers nothing and does nothing.
func TestDefaultScope_TheGoAPIOpensTheScopeAheadOfAClaim(t *testing.T) {
	r := branchScopeRepo(t, true)
	c := New(Start{})
	ds, err := c.DefaultScope(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	if ds.Rule != "branch" || ds.Branch != "main" || ds.Name != "branch/main" || !ds.Seeded || ds.ID != branchScopeBy(t, r, "branch/main", r.Key(testrepo.SessionID+"-claims")) {
		t.Fatalf("want branch/main seeded: %+v", ds)
	}
	if !r.OriginContains(t, r.HeadSHA(t)) || gitIn(t, r.Root, "status", "--porcelain") != "" {
		t.Error("the seed was not committed and pushed")
	}
	again, err := c.DefaultScope(context.Background(), "")
	if err != nil || again.Seeded || again.ID != ds.ID {
		t.Errorf("asked again: want the same scope, not seeded: %+v %v", again, err)
	}
	out, err := branchSay(t, "a", "")
	if err != nil || out.Chain == nil || out.Chain.Scope != ds.ID || out.Chain.Seeded {
		t.Errorf("the claim after: want it in the opened scope, not seeded: %+v %v", out, err)
	}

	off := branchScopeRepo(t, false)
	ds, err = New(Start{Dir: off.Root}).DefaultScope(context.Background(), "")
	if err != nil || ds != (DefaultScope{}) {
		t.Errorf("the rule off: want nothing, got %+v %v", ds, err)
	}
}

// scope seed and scope seal name the scope they write into, and take no default: no branch scope is
// opened by them (ADR-031 item 6).
func TestDefaultScope_ScopeSeedAndSealTakeNoDefault(t *testing.T) {
	r := branchScopeRepo(t, true)
	c := New(Start{})
	ctx := context.Background()
	parent, err := c.ScopeSeed(ctx, ScopeSeedRequest{Name: "shared"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.ScopeSeed(ctx, ScopeSeedRequest{Name: "mine", Parent: parent.ID}); err != nil {
		t.Fatal(err)
	}
	seal, err := c.ScopeSeal(ctx, ScopeSealRequest{Name: "mine"})
	if err != nil {
		t.Fatal(err)
	}
	if seal.Parent != parent.ID {
		t.Errorf("the seal went into %s, not the parent %s", seal.Parent, parent.ID)
	}
	if id := branchScopeBy(t, r, "branch/main", r.Key(testrepo.SessionID+"-claims")); id != "" {
		t.Errorf("scope seed or seal opened branch/main %s", id)
	}
}

// A keyring key with no seed of its own on the branch joins the one the checkout's key opened, as an
// installation's scope is found (SPEC §8.7): the lookup order is the signing key's seed, then the checkout's.
// Its claim chains onto the checkout key's head, so it carries the other-writer line (ADR-031 item 2, kept as
// drafted by MH 15.12.).
func TestDefaultScope_AKeyringKeyJoinsTheCheckoutsBranchScope(t *testing.T) {
	ring := t.TempDir()
	pub := keyringKey(t, ring, "user-b")
	r := branchScopeRepo(t, true, func(raw *config.Raw) { raw.Trust.Tiers = append(raw.Trust.Tiers, "peers") })
	r.Write(t, ".kton/keys/peers/user-b-claims.pub", pub+"\n")
	r.SetKeyring(t, ring)
	a, err := branchSay(t, "a", "")
	if err != nil {
		t.Fatal(err)
	}
	b, err := branchSay(t, "b", "user-b")
	if err != nil {
		t.Fatal(err)
	}
	if b.Chain == nil || a.Chain == nil || b.Chain.Scope != a.Chain.Scope || b.Chain.Seeded || b.Chain.Prev != a.ClaimID {
		t.Errorf("want user-b's claim chained onto the checkout's in its branch scope: %+v %+v", a.Chain, b.Chain)
	}
	if id := branchScopeBy(t, r, "branch/main", filepath.Join(ring, "user-b-claims.key")); id != "" {
		t.Errorf("user-b seeded a scope of its own: %s", id)
	}
	if b.Chain == nil || b.Chain.HeadSigner == "" || !strings.Contains(b.Chain.Warning, "its head "+a.ClaimID+" was signed by keyid "+b.Chain.HeadSigner+", not by the key signing now") {
		t.Errorf("want user-b's claim to carry the other-writer line naming the checkout's head: %+v", b.Chain)
	}
}

// A keyring key that opened its own branch scope before the checkout's key had one keeps writing into its own:
// the signing key's seed is looked up before the checkout key's (ADR-031 item 2; kton-review F1 on #652).
func TestDefaultScope_AKeyringKeyKeepsItsOwnBranchScope(t *testing.T) {
	ring := t.TempDir()
	pub := keyringKey(t, ring, "user-b")
	r := branchScopeRepo(t, true, func(raw *config.Raw) { raw.Trust.Tiers = append(raw.Trust.Tiers, "peers") })
	r.Write(t, ".kton/keys/peers/user-b-claims.pub", pub+"\n")
	r.SetKeyring(t, ring)
	b1, err := branchSay(t, "b1", "user-b")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := branchSay(t, "a", ""); err != nil {
		t.Fatal(err)
	}
	b2, err := branchSay(t, "b2", "user-b")
	if err != nil {
		t.Fatal(err)
	}
	if b1.Chain == nil || b2.Chain == nil || b2.Chain.Scope != b1.Chain.Scope || b2.Chain.Prev != b1.ClaimID || b2.Chain.Warning != "" {
		t.Errorf("want user-b's second claim chained onto its first in its own branch scope, no warning: %+v %+v", b1.Chain, b2.Chain)
	}
}

// A seed DefaultScope made and could not commit is answered with the scope AND an error that says so (the
// scope is opened; the next write commits it).
func TestDefaultScope_ASeedThatCannotBeCommittedIsSaid(t *testing.T) {
	r := branchScopeRepo(t, true)
	hook := filepath.Join(r.Root, ".git", "hooks", "pre-commit")
	os.MkdirAll(filepath.Dir(hook), 0o755)
	if err := os.WriteFile(hook, []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	ds, err := New(Start{}).DefaultScope(context.Background(), "")
	if err == nil || !strings.Contains(err.Error(), "is opened and in the store") {
		t.Fatalf("want the commit's failure said, got %v", err)
	}
	if !ds.Seeded || ds.ID == "" || ds.ID != branchScopeBy(t, r, "branch/main", r.Key(testrepo.SessionID+"-claims")) {
		t.Errorf("want the opened scope answered with the error: %+v", ds)
	}
	os.Remove(hook)
	out, err := branchSay(t, "a", "")
	if err != nil || out.Chain == nil || out.Chain.Scope != ds.ID || out.Chain.Seeded {
		t.Errorf("the next write finds the opened scope: %+v %v", out, err)
	}
	if gitIn(t, r.Root, "status", "--porcelain") != "" {
		t.Error("the next write did not commit the seed")
	}
}

// claims.defaultScope takes one value; any other is refused when the configuration loads.
func TestDefaultScope_AnotherValueIsRefusedAtLoad(t *testing.T) {
	r := testrepo.New(t)
	raw := testrepo.DefaultConfig()
	raw.Claims.DefaultScope = "main"
	r.WriteConfig(t, raw)
	if _, err := config.Load(context.Background(), r.Root); err == nil || !strings.Contains(err.Error(), "claims.defaultScope") {
		t.Errorf("want claims.defaultScope \"main\" refused, got %v", err)
	}
}

// A scope the cockpit seeds keeps no store root above it: it writes through the kernel's Registry.Add, so
// the store holds no objects/.root and the scope's context walk ends at its seed (SPEC §9.6; kton-review on
// #657).
func TestScope_ACockpitSeededScopeHasNoRootAbove(t *testing.T) {
	r := branchScopeRepo(t, true)
	out, err := branchSay(t, "a", "")
	if err != nil || out.Chain == nil || !out.Chain.Seeded {
		t.Fatalf("want the first say to seed the branch scope: %+v %v", out, err)
	}
	if _, err := os.Stat(filepath.Join(r.Root, ".kton", "nekton", "objects", ".root")); !os.IsNotExist(err) {
		t.Errorf("the cockpit's store holds a root: %v", err)
	}
	v := askSeal(t, out.Chain.Scope)
	if v.Parent != "" || len(v.Context) != 0 {
		t.Errorf("want no parent and no context above a cockpit-seeded scope, got parent %q context %+v", v.Parent, v.Context)
	}
}
