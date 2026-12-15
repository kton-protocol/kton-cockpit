package cockpit

import (
	"context"
	"encoding/hex"
	"os"
	"slices"
	"strings"
	"testing"

	"kton.dev/plankton/core"

	"github.com/kton-protocol/kton-cockpit/cockpit/testrepo"
)

// keyIDOfPub is the keyid of a public key given in hex, as a signature names it.
func keyIDOfPub(t *testing.T, pubHex string) string {
	t.Helper()
	b, err := hex.DecodeString(strings.TrimSpace(pubHex))
	if err != nil {
		t.Fatal(err)
	}
	return core.KeyIDHex(b)
}

// twoWritersScope is a repository with a configured scope "review", seeded with the checkout's key, and
// lane-a in the keyring and a trust tier: two keys that can sign into the one scope. It returns the scope
// and the keyids of the checkout's key and lane-a's.
func twoWritersScope(t *testing.T) (r *testrepo.Repo, scope, own, lane string) {
	t.Helper()
	r = testrepo.New(t)
	ring := t.TempDir()
	lanePub := keyringKey(t, ring, "lane-a")
	r.Write(t, ".kton/keys/lanes/lane-a-claims.pub", lanePub+"\n")
	scope = r.SeedScope(t, "review-2026-12")
	raw := testrepo.DefaultConfig()
	raw.Claims.Scopes = map[string]string{"review": scope}
	r.SetKeyring(t, ring)
	raw.Trust.Tiers = append(raw.Trust.Tiers, "lanes")
	r.WriteConfig(t, raw)
	r.Use(t)
	ownPub, err := os.ReadFile(strings.TrimSuffix(r.Key(testrepo.SessionID+"-claims"), ".key") + ".pub")
	if err != nil {
		t.Fatal(err)
	}
	return r, scope, keyIDOfPub(t, string(ownPub)), keyIDOfPub(t, lanePub)
}

func sayAsIn(t *testing.T, subject, as string) *SayResult {
	t.Helper()
	out, err := New(Start{}).Say(context.Background(), SayRequest{Subject: subject, Template: "working-on", Scope: "review", As: as,
		Fields: map[string]string{"step": "review"}})
	if err != nil {
		t.Fatalf("say --as %q: %v", as, err)
	}
	if out.Chain == nil {
		t.Fatalf("say --as %q: no chain position", as)
	}
	return out
}

// Two keys signing into one scope alternately: each claim that chains onto the other key's head says so,
// naming that key, and is still signed and stored; the same key again says nothing, and neither does the
// first claim onto the seed (SPEC §8.5, another writer's head).
func TestSay_AHeadAnotherKeySignedIsNamedAndTheClaimStillStored(t *testing.T) {
	r, scope, own, lane := twoWritersScope(t)
	subject := "sha256:" + strings.Repeat("d", 64)

	first := sayAsIn(t, subject, "")
	if first.Chain.Prev != scope || first.Chain.Warning != "" || first.Chain.HeadSigner != "" {
		t.Fatalf("the first claim chains onto the seed and names no writer: %+v", first.Chain)
	}
	again := sayAsIn(t, subject, "")
	if again.Chain.Warning != "" {
		t.Errorf("the same key twice: want no warning, got %q", again.Chain.Warning)
	}
	if again.Chain.HeadSigner != own {
		t.Errorf("headSigner: want the checkout's keyid %s, got %q", own, again.Chain.HeadSigner)
	}

	byLane := sayAsIn(t, subject, "lane-a")
	if byLane.Chain.Prev != again.ClaimID || byLane.Chain.HeadSigner != own ||
		!strings.Contains(byLane.Chain.Warning, "keyid "+own) || !strings.Contains(byLane.Chain.Warning, "scope review:") ||
		!strings.Contains(byLane.Chain.Warning, "a child scope per writer") {
		t.Errorf("lane-a onto the checkout's head: want a warning naming %s: %+v", own, byLane.Chain)
	}
	back := sayAsIn(t, subject, "")
	if back.Chain.Prev != byLane.ClaimID || back.Chain.HeadSigner != lane || !strings.Contains(back.Chain.Warning, "keyid "+lane) {
		t.Errorf("the checkout onto lane-a's head: want a warning naming %s: %+v", lane, back.Chain)
	}

	// Nothing was refused: every claim is in the chain, the last one its tip.
	if tip, length, _ := r.ScopeHead(t, scope); tip != back.ClaimID || length != 4 {
		t.Errorf("want all four claims chained, tip %s: tip=%s length=%d", back.ClaimID, tip, length)
	}
}

// A batch of three claims into a scope after another writer: one warning, on the first claim, which chains
// onto the other's head; the two after it chain onto the batch's own.
func TestSayBatch_AnotherWritersHeadIsNamedOncePerScope(t *testing.T) {
	r, scope, own, _ := twoWritersScope(t)
	subject := "sha256:" + strings.Repeat("e", 64)
	head := sayAsIn(t, subject, "")

	one := func(step string) SayRequest {
		return SayRequest{Subject: subject, Template: "working-on", Scope: "review", As: "lane-a", Fields: map[string]string{"step": step}}
	}
	res, err := New(Start{}).SayBatch(context.Background(), SayBatchRequest{Claims: []SayRequest{one("a"), one("b"), one("c")}})
	if err != nil {
		t.Fatal(err)
	}
	var warned []int
	for i, c := range res.Claims {
		if c.Chain != nil && c.Chain.Warning != "" {
			warned = append(warned, i)
		}
	}
	if len(warned) != 1 || warned[0] != 0 {
		t.Fatalf("want exactly one warning, on the first claim: %v", warned)
	}
	c0 := res.Claims[0].Chain
	if c0.Prev != head.ClaimID || c0.HeadSigner != own || !strings.Contains(c0.Warning, "keyid "+own) {
		t.Errorf("the first claim chains onto the checkout's head and names it: %+v", c0)
	}
	if tip, length, _ := r.ScopeHead(t, scope); tip != res.Claims[2].ClaimID || length != 4 {
		t.Errorf("want the batch stored and chained: tip=%s length=%d", tip, length)
	}
}

// The case the dry run met: the head is another checkout's claim, held only by that checkout's registry (a
// federation source here), so the claim is held waiting for it. The warning names the keyid the other writer's
// record declares, as declared and not verified (no trusted key verifies it), and says the predecessor it
// waits for is that writer's.
func TestSay_AHeldClaimSaysItWaitsOnTheOtherWritersHead(t *testing.T) {
	_, theirs, scope, head := sourceHeldScope(t)
	theirPub, err := os.ReadFile(strings.TrimSuffix(theirs.Key(testrepo.SessionID+"-claims"), ".key") + ".pub")
	if err != nil {
		t.Fatal(err)
	}
	theirID := keyIDOfPub(t, string(theirPub))
	subj := "sha256:" + strings.Repeat("b", 64)
	res, err := New(Start{}).Say(context.Background(), SayRequest{Subject: subj, Template: "working-on", Scope: "review",
		Fields: map[string]string{"step": "mine", "by-session": "s"}})
	if err != nil {
		t.Fatal(err)
	}
	if res.WaitingOn != scope || res.Chain == nil || res.Chain.Prev != head {
		t.Fatalf("want the claim held, chained onto the source's head: %+v", res)
	}
	// Their key is in no trust tier here: no key verifies the head, so headSigner names none, and the warning
	// names their keyid only as the record declares it, not verified (kton-review on #696).
	if res.Chain.HeadSigner != "" {
		t.Errorf("headSigner names only a verified key; an untrusted writer's declared keyid %s is none: got %q", theirID, res.Chain.HeadSigner)
	}
	if !strings.Contains(res.Chain.Warning, "another key (declared keyid "+theirID+", not verified)") ||
		!strings.Contains(res.Chain.Warning, "waits for its predecessor "+head+", the other writer's") {
		t.Errorf("want a warning naming the other writer's declared keyid, not verified, and the predecessor it waits for: %+v", res.Chain)
	}

	b, err := New(Start{}).SayBatch(context.Background(), SayBatchRequest{Claims: []SayRequest{
		{Subject: subj, Template: "working-on", Scope: "review", Fields: map[string]string{"step": "x", "by-session": "s"}}}})
	if err != nil {
		t.Fatal(err)
	}
	// The claim above is now the head, ours: the batch chains onto it and names no other writer.
	if w := b.Claims[0].Chain.Warning; w != "" {
		t.Errorf("a batch onto our own held claim: want no warning, got %q", w)
	}
}

// The pattern the warning names: a child scope per writer, opened with scope seed --parent (and --as for
// a keyring key), each writer saying into its own. Neither names another writer, and each child names the
// shared scope as its parent, which is how a reader finds them together (SPEC §8.5).
func TestSay_AChildScopePerWriterNamesNoOtherWriter(t *testing.T) {
	_, scope, _, _ := twoWritersScope(t)
	ctx := context.Background()
	mine, err := New(Start{}).ScopeSeed(ctx, ScopeSeedRequest{Name: "review-mh", Parent: "review"})
	if err != nil {
		t.Fatal(err)
	}
	theirs, err := New(Start{}).ScopeSeed(ctx, ScopeSeedRequest{Name: "review-lane-a", Parent: "review", As: "lane-a"})
	if err != nil {
		t.Fatal(err)
	}
	if mine.Parent != scope || theirs.Parent != scope {
		t.Fatalf("want both children under %s: %s %s", scope, mine.Parent, theirs.Parent)
	}
	subject := "sha256:" + strings.Repeat("9", 64)
	say := func(name, as string) *ChainPosition {
		out, err := New(Start{}).Say(ctx, SayRequest{Subject: subject, Template: "working-on", Scope: name, As: as,
			Fields: map[string]string{"step": "review"}})
		if err != nil {
			t.Fatalf("say into %s as %q: %v", name, as, err)
		}
		return out.Chain
	}
	for range 2 {
		if c := say("review-mh", ""); c == nil || c.Scope != mine.ID || c.Warning != "" {
			t.Errorf("the checkout into its own child: %+v", c)
		}
		if c := say("review-lane-a", "lane-a"); c == nil || c.Scope != theirs.ID || c.Warning != "" {
			t.Errorf("lane-a into its own child: %+v", c)
		}
	}
}

// A batch onto the head of another writer whose key is in no trust tier: no key verifies the head, so
// headSigner names none, and the batch's one warning names the keyid the head declares, as declared and not
// verified (kton-review on #701).
func TestSayBatch_AnUntrustedWritersHeadIsNamedByItsDeclaredKeyID(t *testing.T) {
	r, _, _, lane := twoWritersScope(t)
	subject := "sha256:" + strings.Repeat("f", 64)
	theirs := sayAsIn(t, subject, "lane-a")
	// lane-a stays in the keyring but leaves the trust tiers: its claim is the head, and no trusted key signed it.
	raw := r.Config(t).Raw
	raw.Trust.Tiers = slices.DeleteFunc(raw.Trust.Tiers, func(tier string) bool { return tier == "lanes" })
	r.WriteConfig(t, raw)

	one := func(step string) SayRequest {
		return SayRequest{Subject: subject, Template: "working-on", Scope: "review", Fields: map[string]string{"step": step}}
	}
	res, err := New(Start{}).SayBatch(context.Background(), SayBatchRequest{Claims: []SayRequest{one("a"), one("b")}})
	if err != nil {
		t.Fatal(err)
	}
	c0 := res.Claims[0].Chain
	if c0 == nil || c0.Prev != theirs.ClaimID || res.Claims[0].WaitingOn != "" {
		t.Fatalf("the batch chains onto lane-a's head, which the own registry holds: %+v", res.Claims[0])
	}
	if c0.HeadSigner != "" {
		t.Errorf("headSigner names only a verified key; the untrusted writer's declared keyid %s is none: got %q", lane, c0.HeadSigner)
	}
	if !strings.Contains(c0.Warning, "another key (declared keyid "+lane+", not verified)") {
		t.Errorf("want the warning naming lane-a's declared keyid, not verified: %+v", c0)
	}
	if w := res.Claims[1].Chain.Warning; w != "" {
		t.Errorf("the second claim chains onto the batch's own: want no warning, got %q", w)
	}
}

// A batch held waiting for another writer's head, which only a federation source holds: the held claim's
// warning, rewritten to say what it waits for, still names the keyid the head declares, as declared and not
// verified (kton-review on #701).
func TestSayBatch_AHeldClaimsWarningNamesTheDeclaredKeyID(t *testing.T) {
	_, theirs, scope, head := sourceHeldScope(t)
	theirPub, err := os.ReadFile(strings.TrimSuffix(theirs.Key(testrepo.SessionID+"-claims"), ".key") + ".pub")
	if err != nil {
		t.Fatal(err)
	}
	theirID := keyIDOfPub(t, string(theirPub))
	subj := "sha256:" + strings.Repeat("c", 64)
	b, err := New(Start{}).SayBatch(context.Background(), SayBatchRequest{Claims: []SayRequest{
		{Subject: subj, Template: "working-on", Scope: "review", Fields: map[string]string{"step": "x", "by-session": "s"}}}})
	if err != nil {
		t.Fatal(err)
	}
	c := b.Claims[0]
	if c.WaitingOn != scope || c.Chain == nil || c.Chain.Prev != head {
		t.Fatalf("want the claim held, chained onto the source's head: %+v", c)
	}
	if c.Chain.HeadSigner != "" {
		t.Errorf("headSigner names only a verified key; an untrusted writer's declared keyid %s is none: got %q", theirID, c.Chain.HeadSigner)
	}
	if !strings.Contains(c.Chain.Warning, "another key (declared keyid "+theirID+", not verified)") ||
		!strings.Contains(c.Chain.Warning, "waits for its predecessor "+head+", the other writer's") {
		t.Errorf("want the held claim's warning naming the other writer's declared keyid, not verified, and the predecessor it waits for: %+v", c.Chain)
	}
}
